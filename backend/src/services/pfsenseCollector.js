import { EventEmitter } from 'node:events';
import fs from 'node:fs';
import https from 'node:https';
import axios from 'axios';

const API_PATH = '/api/v2/status/system';
const SENSITIVE_FIELD = /api.?key|authorization|password|token|secret|credential|cookie/i;
const MAX_LOG_BODY_LENGTH = 2000;

function sanitizeForLog(value, apiKey, depth = 0) {
    if (typeof value === 'string') {
        const redacted = apiKey ? value.split(apiKey).join('[REDACTED]') : value;
        return redacted.length > MAX_LOG_BODY_LENGTH
            ? `${redacted.slice(0, MAX_LOG_BODY_LENGTH)}… [truncated]`
            : redacted;
    }

    if (Array.isArray(value)) {
        return value.slice(0, 50).map(item => sanitizeForLog(item, apiKey, depth + 1));
    }

    if (value && typeof value === 'object' && depth < 5) {
        return Object.fromEntries(Object.entries(value).slice(0, 50).map(([key, item]) => [
            key,
            SENSITIVE_FIELD.test(key) ? '[REDACTED]' : sanitizeForLog(item, apiKey, depth + 1)
        ]));
    }

    return value;
}

function getSafeUrl(url) {
    try {
        const safeUrl = new URL(url);
        safeUrl.username = '';
        safeUrl.password = '';
        safeUrl.search = '';
        safeUrl.hash = '';
        return safeUrl.toString();
    } catch {
        return '[invalid URL]';
    }
}

function getFailureMessage(error, response) {
    if (response && !error.response) {
        return `pfSense API returned an invalid response: ${error.message}`;
    }
    if (error.response) {
        return `pfSense API returned HTTP ${error.response.status}`;
    }

    const messages = {
        ECONNABORTED: 'pfSense API request timed out',
        ETIMEDOUT: 'pfSense API request timed out',
        ENOTFOUND: 'Could not resolve the pfSense hostname',
        EAI_AGAIN: 'Temporary DNS lookup failure for the pfSense hostname',
        ECONNREFUSED: 'pfSense connection was refused',
        ECONNRESET: 'pfSense connection was reset',
        ENETUNREACH: 'pfSense network is unreachable',
        EHOSTUNREACH: 'pfSense host is unreachable'
    };

    if (messages[error.code]) {
        return messages[error.code];
    }
    if (/CERT|TLS|SSL/i.test(error.code || '')) {
        return 'pfSense TLS certificate validation failed';
    }

    return `pfSense API request failed${error.code ? ` (${error.code})` : ''}`;
}

function nullableNumber(value) {
    return typeof value === 'number' && Number.isFinite(value) ? value : null;
}

function normalizeMetrics(data) {
    if (!data || typeof data !== 'object' || Array.isArray(data)) {
        throw new Error('Invalid pfSense API response');
    }

    const metrics = Object.hasOwn(data, 'data') ? data.data : data;
    if (!metrics || typeof metrics !== 'object' || Array.isArray(metrics)) {
        throw new Error('Invalid pfSense API response data');
    }

    return {
        temperatureC: nullableNumber(metrics.temp_c),
        cpuUsagePercent: nullableNumber(metrics.cpu_usage),
        memoryUsagePercent: nullableNumber(metrics.mem_usage),
        swapUsagePercent: nullableNumber(metrics.swap_usage),
        diskUsagePercent: nullableNumber(metrics.disk_usage),
        mbufUsagePercent: nullableNumber(metrics.mbuf_usage),
        cpuLoadAverage: Array.isArray(metrics.cpu_load_avg) && metrics.cpu_load_avg.length === 3
            ? metrics.cpu_load_avg.map(nullableNumber)
            : null,
        cpuModel: typeof metrics.cpu_model === 'string' ? metrics.cpu_model : null,
        cpuCount: Number.isInteger(metrics.cpu_count) ? metrics.cpu_count : null
    };
}

class PfsenseCollector extends EventEmitter {
    constructor(config, logger) {
        super();
        this.config = config;
        this.logger = logger;
        this.timer = null;
        this.polling = false;
        this.running = false;
        this.snapshot = {
            id: config.id,
            name: config.name,
            hostname: this._getHostname(),
            enabled: config.enabled,
            status: config.enabled ? 'unavailable' : 'disabled',
            lastSuccess: null,
            lastError: config.enabled ? null : 'pfSense integration is disabled',
            metrics: null
        };

        if (config.enabled && config.caCertPath) {
            this.httpsAgent = new https.Agent({
                ca: fs.readFileSync(config.caCertPath).toString(),
                rejectUnauthorized: true
            });
        } else if (config.enabled) {
            this.httpsAgent = new https.Agent({ rejectUnauthorized: false });
            this.logger.warn('pfSense TLS certificate verification is disabled because no CA certificate is configured', {
                id: config.id
            });
        }
    }

    _getHostname() {
        if (!this.config.baseUrl) {
            return null;
        }

        try {
            return new URL(this.config.baseUrl).host;
        } catch {
            return null;
        }
    }

    getSnapshot() {
        return {
            ...this.snapshot,
            metrics: this.snapshot.metrics
                ? { ...this.snapshot.metrics, cpuLoadAverage: this.snapshot.metrics.cpuLoadAverage?.slice() ?? null }
                : null
        };
    }

    async poll() {
        if (!this.config.enabled || this.polling) {
            return this.getSnapshot();
        }

        this.polling = true;
        let requestUrl = null;
        let response = null;
        try {
            const missingConfiguration = [
                !this.config.baseUrl && 'base URL',
                !this.config.apiKey && 'API key'
            ].filter(Boolean);
            if (missingConfiguration.length > 0) {
                this._recordFailure(
                    `Missing pfSense ${missingConfiguration.join(' and ')} for instance "${this.config.id}"`
                );
                return this.getSnapshot();
            }

            const baseUrl = new URL(this.config.baseUrl);
            if (baseUrl.protocol !== 'https:') {
                this._recordFailure('pfSense base URL must use HTTPS');
                return this.getSnapshot();
            }

            requestUrl = `${this.config.baseUrl.replace(/\/+$/, '')}${API_PATH}`;
            response = await axios.get(requestUrl, {
                headers: new axios.AxiosHeaders({
                    'X-API-Key': this.config.apiKey,
                    // pfSense rejects Axios's default Accept header; curl succeeds without one.
                    Accept: null
                }),
                timeout: this.config.timeoutMs,
                httpsAgent: this.httpsAgent,
                maxRedirects: 0
            });

            this.snapshot = {
                ...this.snapshot,
                status: 'online',
                lastSuccess: new Date().toISOString(),
                lastError: null,
                metrics: normalizeMetrics(response.data)
            };
        } catch (error) {
            const failedResponse = error.response || response;
            const message = getFailureMessage(error, failedResponse);

            const responseHeaders = failedResponse?.headers
                ? sanitizeForLog(Object.fromEntries(Object.entries(failedResponse.headers)), this.config.apiKey)
                : null;
            this._recordFailure(message, {
                request: {
                    method: 'GET',
                    url: sanitizeForLog(getSafeUrl(requestUrl || this.config.baseUrl), this.config.apiKey),
                    headers: { 'X-API-Key': '[REDACTED]' },
                    timeoutMs: this.config.timeoutMs
                },
                response: failedResponse ? {
                    status: failedResponse.status,
                    statusText: failedResponse.statusText,
                    headers: responseHeaders,
                    body: sanitizeForLog(failedResponse.data, this.config.apiKey)
                } : null,
                error: {
                    code: error.code || null,
                    message: sanitizeForLog(error.message, this.config.apiKey)
                }
            });
        } finally {
            this.polling = false;
            this.emit('update', this.getSnapshot());
        }

        return this.getSnapshot();
    }

    _recordFailure(message, details = {}) {
        this.snapshot = { ...this.snapshot, status: 'unavailable', lastError: message };
        this.logger.warn('pfSense poll failed', { id: this.config.id, message, ...details });
    }

    async startPolling() {
        if (!this.config.enabled || this.running) {
            return;
        }

        this.running = true;
        const run = async () => {
            await this.poll();
            if (this.running) {
                this.timer = setTimeout(run, this.config.pollIntervalMs);
            }
        };

        await run();
    }

    stopPolling() {
        this.running = false;
        if (this.timer) {
            clearTimeout(this.timer);
            this.timer = null;
        }

        this.httpsAgent?.destroy();
    }
}

class PfsenseMonitor extends EventEmitter {
    constructor(config, logger) {
        super();
        this.config = config;
        this.collectors = config.instances.map(instance => {
            const collector = new PfsenseCollector(instance, logger);
            collector.on('update', () => this.emit('update', this.getSnapshots()));
            return collector;
        });
    }

    getSnapshots() {
        return this.collectors.map(collector => collector.getSnapshot());
    }

    async startPolling() {
        await Promise.all(this.collectors.map(collector => collector.startPolling()));
    }

    stopPolling() {
        this.collectors.forEach(collector => collector.stopPolling());
    }
}

export { PfsenseMonitor };
