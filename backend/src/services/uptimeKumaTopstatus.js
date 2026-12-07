// ./services/uptimeKumaTopstatus.js

import axios from 'axios';

// ============================================
// UPTIME KUMA CLASS
// ============================================

class UptimeKumaTopstatus {
    static STATUS_DOWN = '0';
    static STATUS_UP = '1';
    static STATUS_PENDING = '2';
    static STATUS_MAINTENANCE = '3';

    constructor(mqttService, config, logger, io) {
        this.mqttService = mqttService;
        this.config = config;
        this.logger = logger;
        this.io = io;
        this.latestMetrics = {};
        this.metricsHistory = [];
        this.maxHistoryLength = 100;
    }

    _updateMetrics(metrics) {
        this.latestMetrics = metrics;
        this.metricsHistory.push({
            ...metrics,
            fullTimestamp: new Date().toISOString()
        });

        if (this.metricsHistory.length > this.maxHistoryLength) {
            this.metricsHistory.shift();
        }
    }

    getMetricsHistory() {
        return this.metricsHistory;
    }

    async _publishToMqtt(metrics) {
        if (!this.mqttService.isConnected) {
            this.logger.warn('Cannot publish: MQTT not connected');
            return false;
        }

        try {
            this.logger.info('Publishing metrics to MQTT', {
                topic: this.config.mqtt.topic,
                metrics
            });

            await this.mqttService.publish(
                this.config.mqtt.topic,
                JSON.stringify(metrics),
                { qos: this.config.mqtt.qos }
            );

            this._updateMetrics(metrics);
            this.io.emit('metrics_update', metrics);
            return true;

        } catch (error) {
            this.logger.error('Error publishing to MQTT', {
                error: error.message
            });
            return false;
        }
    }

    async process() {
        const response = await this._makeHttpRequest();
        if (!response) {
            return;
        }

        const metrics = this._processMetrics(response.data);
        if (!metrics) {
            this.logger.warn("No metrics found in response");
            return;
        }

        await this._publishToMqtt(metrics);
    }

    async _makeHttpRequest() {
        try {
            const startTime = Date.now();

            const response = await axios.get(this.config.uptimeKuma.url, {
                auth: {
                    username: this.config.uptimeKuma.username,
                    password: this.config.uptimeKuma.password
                },
                headers: {
                    'Content-Type': 'text; charset=utf-8'
                },
                timeout: 30000
            });

            const elapsedTime = (Date.now() - startTime) / 1000;
            this.logger.debug('Uptime Kuma request completed', {
                duration: elapsedTime.toFixed(4) + 's'
            });

            return response;
        } catch (error) {
            if (error.code === 'ECONNABORTED') {
                this.logger.warn('Uptime Kuma request timeout (30s)');
            } else {
                this.logger.error('Uptime Kuma request error', {
                    error: error.message
                });
            }
            return null;
        }
    }

    _processMetrics(responseText) {
        const now = new Date();
        const timestamp = now.toTimeString().split(' ')[0];

        const metrics = {
            Timestamp: timestamp,
            UP: 0,
            DOWN: 0,
            MAINTENANCE: 0,
            PENDING: 0
        };

        const lines = responseText.split('\n');

        for (const line of lines) {
            if (!line.includes('monitor_status{')) {
                continue;
            }

            const status = line.slice(-1);

            if (status === UptimeKumaTopstatus.STATUS_DOWN) {
                metrics.DOWN++;
            } else if (status === UptimeKumaTopstatus.STATUS_UP) {
                metrics.UP++;
            } else if (status === UptimeKumaTopstatus.STATUS_PENDING) {
                metrics.PENDING++;
            } else if (status === UptimeKumaTopstatus.STATUS_MAINTENANCE) {
                metrics.MAINTENANCE++;
            }
        }

        this.logger.info('Processed Uptime Kuma metrics', { metrics });
        return metrics;
    }

    async startPolling() {
        this.logger.info('Starting polling loop', {
            interval: this.config.pollInterval / 1000 + 's'
        });

        const poll = async () => {
            await this.process();
            this.pollTimeout = setTimeout(poll, this.config.pollInterval);
        };

        await poll();
    }

    stopPolling() {
        if (this.pollTimeout) {
            clearTimeout(this.pollTimeout);
            this.pollTimeout = null;
        }
    }
}

export { UptimeKumaTopstatus };