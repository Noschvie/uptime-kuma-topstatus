// ============================================================================
// BACKEND: tasmota-monitor.js
// ============================================================================

import EventEmitter from 'events';

import { MqttService } from './mqttService.js';

// Konstanten
const DELIMITER = '\u0001';
const STATE_TOPIC_SUFFIX = 'STATE';
const DISCOVERY_PREFIX = 'tasmota/discovery/';
const DISCOVERY_SUFFIX = '/config';
const DEFAULT_CACHE_MAX_AGE = 1000; // 1 Sekunde
const DEFAULT_CLEANUP_INTERVAL = 60000; // 1 Minute

/**
 * Custom Error für Tasmota-spezifische Fehler
 */
class TasmotaError extends Error {
    constructor(message, code, details = {}) {
        super(message);
        this.name = 'TasmotaError';
        this.code = code;
        this.details = details;
    }
}

/**
 * Datenklasse für ein Tasmota-Gerät
 */
class TasmotaDevice {
    constructor(data) {
        this.hostname = data.hostname;
        this.ipaddress = data.ipaddress;
        this.uptime = data.uptime;
        this.devicename = data.devicename || '';
        this.version = data.version || '';
        this.lastSeen = data.lastSeen;
        this.uptimeSec = data.uptimeSec || 0;
        this.highlightColor = data.highlightColor || null;
    }

    /**
     * Prüft ob Gerät online ist
     */
    isOnline(teleperiod) {
        const now = Math.floor(Date.now() / 1000);
        return this.lastSeen > (now - teleperiod);
    }

    /**
     * Prüft ob Gerät kürzlich neu gestartet wurde
     */
    isRecentlyRebooted(teleperiod) {
        return this.uptimeSec < teleperiod;
    }

    /**
     * Serialisierung für API
     */
    toJSON() {
        return {
            hostname: this.hostname,
            ipaddress: this.ipaddress,
            uptime: this.uptime,
            devicename: this.devicename,
            version: this.version,
            lastSeen: this.lastSeen,
            uptimeSec: this.uptimeSec,
            highlightColor: this.highlightColor,
            isOnline: this.isOnline(600), // Default teleperiod
            isRecentlyRebooted: this.isRecentlyRebooted(600)
        };
    }
}

/**
 * Monitor für Tasmota-Geräte über MQTT Discovery Protocol
 *
 * @class
 * @extends EventEmitter
 *
 * @fires TasmotaMonitor#device-discovered - Neues Gerät entdeckt
 * @fires TasmotaMonitor#device-update - Gerät aktualisiert
 * @fires TasmotaMonitor#devices-cleaned - Offline-Geräte entfernt
 * @fires TasmotaMonitor#error - Fehler aufgetreten
 * @fires TasmotaMonitor#shutdown - Monitor wurde heruntergefahren
 * @fires TasmotaMonitor#subscribed - Topics erfolgreich subscribed
 *
 * @example
 * const monitor = new TasmotaMonitor(mqttService, {
 *   lineOption: 2,
 *   lineTeleperiod: 600
 * }, logger);
 *
 * monitor.on('device-discovered', (device) => {
 *   console.log('Neues Gerät:', device.hostname);
 * });
 *
 * await monitor.subscribe();
 */
class TasmotaMonitor extends EventEmitter {
    /**
     * @param {MqttService} mqttService - MQTT service instance
     * @param {Object} config - Konfiguration
     * @param {number} [config.lineOption=2] - Display-Option (1=letzte N, 2=alle sortiert)
     * @param {number} [config.lineCnt=10] - Anzahl anzuzeigender Geräte bei Option 1
     * @param {number} [config.lineTeleperiod=600] - Timeout in Sekunden für Offline-Geräte
     * @param {number} [config.lineHighlight=10] - Highlight-Zeitfenster in Sekunden
     * @param {string} [config.lineHighlightColor='yellow'] - Farbe für kürzlich aktive Geräte
     * @param {string} [config.lineLowUptimeColor='lime'] - Farbe für neu gestartete Geräte
     * @param {number} [config.cacheMaxAge=1000] - Cache-Gültigkeitsdauer in ms
     * @param {number} [config.cleanupInterval=60000] - Cleanup-Intervall in ms
     * @param {Object} [logger=console] - Logger-Instanz (winston oder console)
     */
    constructor(mqttService, config = {}, logger = console) {
        super();

        // Validierung
        if (!mqttService) {
            throw new TasmotaError(
                'MqttService ist erforderlich',
                'INVALID_MQTT_SERVICE'
            );
        }

        this.mqttService = mqttService;
        this.logger = logger;
        this.config = this._validateConfig(config);

        // Datenspeicher (Maps für O(1) Lookups)
        this.devicesByHostname = new Map();
        this.devicesByTopic = new Map();

        // Legacy Arrays für Kompatibilität (werden deprecated)
        this.listBuffer = [];
        this.listConfig = [];

        // State-Topic für Auto-Subscribe
        this.mqttState = '';

        // Cache
        this.devicesCache = null;
        this.cacheTimestamp = 0;

        // Intervals
        this.cleanupInterval = null;

        // Metrics
        this.metrics = {
            messagesReceived: 0,
            devicesDiscovered: 0,
            devicesUpdated: 0,
            errors: 0,
            lastUpdate: null
        };

        // State
        this.isSubscribed = false;
        this._lastBroadcast = 0;

        // Message Handler registrieren
        this._registerMessageHandler();

        this.logger.info('TasmotaMonitor initialisiert', { config: this.config });
    }

    /**
     * Validiert und merged Konfiguration mit Defaults
     * @private
     */
    _validateConfig(config) {
        const defaults = {
            lineOption: 2,
            lineCnt: 10,
            lineTeleperiod: 600,
            lineHighlight: 10,
            lineHighlightColor: 'yellow',
            lineLowUptimeColor: 'lime',
            cacheMaxAge: DEFAULT_CACHE_MAX_AGE,
            cleanupInterval: DEFAULT_CLEANUP_INTERVAL
        };

        const merged = { ...defaults, ...config };

        // Validierung
        if (![1, 2].includes(merged.lineOption)) {
            throw new TasmotaError(
                'lineOption muss 1 oder 2 sein',
                'INVALID_CONFIG',
                { lineOption: merged.lineOption }
            );
        }

        if (merged.lineTeleperiod < 60) {
            throw new TasmotaError(
                'lineTeleperiod muss mindestens 60 Sekunden sein',
                'INVALID_CONFIG',
                { lineTeleperiod: merged.lineTeleperiod }
            );
        }

        if (merged.lineCnt < 1) {
            throw new TasmotaError(
                'lineCnt muss mindestens 1 sein',
                'INVALID_CONFIG',
                { lineCnt: merged.lineCnt }
            );
        }

        return merged;
    }

    /**
     * Subscribt MQTT Topics und startet Monitoring
     * @returns {Promise<void>}
     */
    async subscribe() {
        try {
            // Prüfe ob MqttService verbunden ist
            const status = this.mqttService.getStatus();
            if (!status.connected) {
                throw new TasmotaError(
                    'MQTT Service nicht verbunden',
                    'MQTT_NOT_CONNECTED'
                );
            }

            if (this.isSubscribed) {
                this.logger.warn('Bereits subscribed');
                return;
            }

            // Discovery Topic subscriben
            const discoveryTopic = `${DISCOVERY_PREFIX}+${DISCOVERY_SUFFIX}`;

            await this.mqttService.subscribe(discoveryTopic, { qos: 0 });

            this.logger.info(`✅ Subscribed: ${discoveryTopic}`);

            // Cleanup-Interval starten
            this.startCleanupInterval();

            this.isSubscribed = true;
            this.emit('subscribed', { topic: discoveryTopic });
        } catch (error) {
            const tasmotaError = new TasmotaError(
                'Subscribe fehlgeschlagen',
                'SUBSCRIBE_ERROR',
                { originalError: error.message }
            );
            this.emit('error', tasmotaError);
            throw tasmotaError;
        }
    }

    /**
     * Registriert MQTT Message Handler
     * @private
     */
    _registerMessageHandler() {
        // this.mqttService.onMessage((topic, messageBuffer) => {
        //     try {
        //         // Metrics
        //         this.metrics.messagesReceived++;
        //         this.metrics.lastUpdate = new Date();
        //
        //         // Nur Discovery-Messages verarbeiten
        //         if (!topic.startsWith(DISCOVERY_PREFIX) || !topic.endsWith(DISCOVERY_SUFFIX)) {
        //             return;
        //         }
        //
        //         // Message parsen
        //         const message = messageBuffer.toString();
        //         const payload = JSON.parse(message);
        //
        //         this.logger.debug('MQTT Message empfangen', {
        //             topic,
        //             payload: payload
        //         });
        //
        //     } catch (error) {
        //         this.metrics.errors++;
        //         this.logger.error('Fehler beim Verarbeiten der MQTT Message', {
        //             topic,
        //             error: error.message,
        //             stack: error.stack
        //         });
        //         this.emit('error', new TasmotaError(
        //             'Message-Verarbeitung fehlgeschlagen',
        //             'MESSAGE_PROCESSING_ERROR',
        //             { topic, error: error.message }
        //         ));
        //     }
        // });

        this.mqttService.onMessage((topic, message) => {
            this.handleMessage(topic, message);
        });

        this.logger.info('✅ Message Handler registriert');
    }

    /**
     * Haupt-Message-Handler
     * @param {string} topic - MQTT Topic
     * @param {Buffer} message - MQTT Message
     */
    handleMessage(topic, message) {
        this.metrics.messagesReceived++;

        try {
            if (topic.startsWith(DISCOVERY_PREFIX) && topic.endsWith(DISCOVERY_SUFFIX)) {
                this.handleDiscoveryData(topic, message);
            } else if (topic.includes(`/${STATE_TOPIC_SUFFIX}`)) {
                this.handleStateData(topic, message);
            }
        } catch (error) {
            this.metrics.errors++;
            this.logger.error('Message Handler Fehler:', error);
            this.emit('error', error);
        }
    }

    /**
     * Verarbeitet Discovery-Daten
     * @param {string} discoveryTopic - MQTT Discovery Topic
     * @param {Buffer} data - JSON Discovery Payload
     */
    handleDiscoveryData(discoveryTopic, data) {
        try {
            const config = JSON.parse(data.toString());

            // Validierung
            if (!config.t || !config.hn) {
                throw new TasmotaError(
                    'Ungültige Discovery-Daten: Fehlende Pflichtfelder (t, hn)',
                    'INVALID_DISCOVERY_DATA',
                    { config }
                );
            }

            const topic = config.t;
            const hostname = config.hn;
            const ipaddress = config.ip || 'unknown';
            const devicename = config.dn || '';
            const version = config.sw || '';

            // In Map speichern
            this.devicesByTopic.set(topic, {
                topic,
                hostname,
                ipaddress,
                devicename,
                version
            });

            // Legacy Array (für Kompatibilität)
            const line = `${topic}${DELIMITER}${hostname}${DELIMITER}${ipaddress}${DELIMITER}${devicename}${DELIMITER}${version}`;
            const topicDelim = `${topic}${DELIMITER}`;
            this.listConfig = this.listConfig.filter(item => !item.startsWith(topicDelim));
            this.listConfig.push(line);

            this.metrics.devicesDiscovered++;
            this.metrics.lastUpdate = new Date();

            this.logger.info('Gerät entdeckt:', { topic, hostname, ipaddress });
            this.emit('device-discovered', { topic, hostname, ipaddress, devicename, version });

            // Auto-Subscribe auf STATE Topic
            if (!this.mqttState && config.tp && config.tp[2]) {
                const teleTopic = config.tp[2];
                this.mqttState = `${teleTopic}/#`;

                this.mqttService.subscribe(this.mqttState, { qos: 0 })
                    .then(() => {
                        this.logger.info(`✅ Subscribed STATE: ${this.mqttState}`);
                    })
                    .catch((err) => {
                        this.logger.error('STATE Subscribe Fehler:', err);
                        this.emit('error', new TasmotaError(
                            'STATE Subscribe fehlgeschlagen',
                            'STATE_SUBSCRIBE_ERROR',
                            { originalError: err }
                        ));
                    });
            }
        } catch (error) {
            this.metrics.errors++;

            if (error instanceof SyntaxError) {
                const parseError = new TasmotaError(
                    'JSON Parse Fehler in Discovery-Daten',
                    'JSON_PARSE_ERROR',
                    { originalError: error.message }
                );
                this.logger.error('Discovery Parse Fehler:', parseError);
                this.emit('error', parseError);
            } else {
                this.logger.error('Discovery Fehler:', error);
                this.emit('error', error);
            }
        }
    }

    /**
     * Verarbeitet STATE-Daten
     * @param {string} fullTopic - MQTT STATE Topic
     * @param {Buffer} data - JSON STATE Payload
     */
    handleStateData(fullTopic, data) {
        try {
            const parsedTopic = this._parseStateTopic(fullTopic);
            if (!parsedTopic) {
                return; // Nicht unser Topic
            }

            const { topic } = parsedTopic;
            const deviceConfig = this.devicesByTopic.get(topic);

            if (!deviceConfig) {
                this.logger.debug(`Kein Config für Topic: ${topic}`);
                return;
            }

            const state = JSON.parse(data.toString());
            if (!state || !state.Uptime) {
                return; // Keine gültigen State-Daten
            }

            let hostname = deviceConfig.hostname;
            let ipaddress = deviceConfig.ipaddress;

            // Hostname/IP aus STATE überschreiben falls vorhanden
            if (state.Hostname) {
                hostname = state.Hostname;
                ipaddress = state.IPAddress || ipaddress;
            }

            const uptime = state.Uptime;
            const lastSeen = Math.floor(Date.now() / 1000);
            const uptimeSec = this._parseUptimeSeconds(uptime);

            // Device-Objekt erstellen/aktualisieren
            const device = new TasmotaDevice({
                hostname,
                ipaddress,
                uptime,
                lastSeen,
                devicename: deviceConfig.devicename,
                version: deviceConfig.version,
                uptimeSec,
                highlightColor: null // Wird später berechnet
            });

            // In Map speichern
            this.devicesByHostname.set(hostname, device);

            // Legacy Array aktualisieren
            const line = `${hostname}${DELIMITER}${ipaddress}${DELIMITER}${uptime}${DELIMITER}${lastSeen}${DELIMITER}${deviceConfig.devicename}${DELIMITER}${deviceConfig.version}`;
            const hostnameDelim = `${hostname}${DELIMITER}`;
            this.listBuffer = this.listBuffer.filter(item => !item.startsWith(hostnameDelim));
            this.listBuffer.push(line);

            // Cache invalidieren
            this.devicesCache = null;

            this.metrics.devicesUpdated++;
            this.metrics.lastUpdate = new Date();

            this.logger.debug('Gerät aktualisiert:', { hostname, uptime, lastSeen });
            this.emit('device-update', device.toJSON());

        } catch (error) {
            this.metrics.errors++;

            if (error instanceof SyntaxError) {
                const parseError = new TasmotaError(
                    'JSON Parse Fehler in STATE-Daten',
                    'JSON_PARSE_ERROR',
                    { originalError: error.message }
                );
                this.logger.error('STATE Parse Fehler:', parseError);
                this.emit('error', parseError);
            } else {
                this.logger.error('STATE Fehler:', error);
                this.emit('error', error);
            }
        }
    }

    /**
     * Parsed STATE Topic
     * @private
     */
    _parseStateTopic(fullTopic) {
        const parts = fullTopic.split('/');

        if (parts[parts.length - 1] !== STATE_TOPIC_SUFFIX) {
            return null;
        }

        return {
            topic: parts[1],
            device: parts[1]
        };
    }

    /**
     * Parsed Uptime-String zu Sekunden
     * @private
     */
    _parseUptimeSeconds(uptimeStr) {
        try {
            const normalized = uptimeStr.replace('T', ':');
            const parts = normalized.split(':').map(Number);

            if (parts.length !== 4) {
                throw new Error('Ungültiges Uptime-Format');
            }

            const [days, hours, minutes, seconds] = parts;
            return (days * 86400) + (hours * 3600) + (minutes * 60) + seconds;
        } catch (error) {
            this.logger.warn('Fehler beim Parsen der Uptime:', uptimeStr, error);
            return 0;
        }
    }

    /**
     * Gibt Liste aller aktiven Geräte zurück
     * @param {boolean} [forceRefresh=false] - Cache ignorieren
     * @returns {Array<Object>} Array von Device-Objekten
     */
    getDevices(forceRefresh = false) {
        const now = Date.now();

        // Cache verwenden wenn noch gültig
        if (!forceRefresh &&
            this.devicesCache &&
            (now - this.cacheTimestamp) < this.config.cacheMaxAge) {
            return this.devicesCache;
        }

        // Neu berechnen
        const devices = this._computeDevices();

        // Cache aktualisieren
        this.devicesCache = devices;
        this.cacheTimestamp = now;

        return devices;
    }

    /**
     * Berechnet Device-Liste
     * @private
     */
    _computeDevices() {
        const now = Math.floor(Date.now() / 1000);
        const timeWindow = now - this.config.lineTeleperiod;

        // Nur online Geräte
        const devices = Array.from(this.devicesByHostname.values())
            .filter(device => device.lastSeen > timeWindow)
            .map(device => this._enhanceDevice(device, now));

        // Sortierung je nach Option
        if (this.config.lineOption === 2) {
            devices.sort((a, b) => a.hostname.localeCompare(b.hostname));
        } else if (this.config.lineOption === 1) {
            // Nur letzte N
            return devices.slice(-this.config.lineCnt);
        }

        return devices;
    }

    /**
     * Fügt Highlight-Informationen hinzu
     * @private
     */
    _enhanceDevice(device, now) {
        let highlightColor = null;

        if (device.lastSeen >= (now - this.config.lineHighlight)) {
            highlightColor = this.config.lineHighlightColor;
        } else if (device.uptimeSec < this.config.lineTeleperiod) {
            highlightColor = this.config.lineLowUptimeColor;
        }

        // this.logger.debug('Enhanced device highlight color', {
        //     hostname: device.hostname,
        //     lastSeen: device.lastSeen,
        //     uptimeSec: device.uptimeSec,
        //     lineHighlight: this.config.lineHighlight,
        //     lineHighlightColor: this.config.lineHighlightColor,
        //     lineLowUptimeColor: this.config.lineLowUptimeColor,
        //     resolvedHighlightColor: highlightColor
        // });

        return {
            ...device.toJSON(),
            highlightColor
        };
    }

    /**
     * Startet automatisches Cleanup
     * @param {number} [intervalMs] - Interval in Millisekunden
     */
    startCleanupInterval(intervalMs) {
        const interval = intervalMs || this.config.cleanupInterval;

        if (this.cleanupInterval) {
            clearInterval(this.cleanupInterval);
        }

        this.cleanupInterval = setInterval(() => {
            const before = this.devicesByHostname.size;
            this._cleanupOfflineDevices();
            const after = this.devicesByHostname.size;

            if (before !== after) {
                const removed = before - after;
                this.logger.debug(`Cleanup: ${removed} offline devices entfernt`);
                this.emit('devices-cleaned', { removed, before, after });
            }
        }, interval);

        this.logger.info(`Cleanup-Interval gestartet: ${interval}ms`);
    }

    /**
     * Entfernt offline Geräte
     * @private
     */
    _cleanupOfflineDevices() {
        const now = Math.floor(Date.now() / 1000);
        const timeWindow = now - this.config.lineTeleperiod;

        // Map aufräumen
        for (const [hostname, device] of this.devicesByHostname.entries()) {
            if (device.lastSeen <= timeWindow) {
                this.devicesByHostname.delete(hostname);
                this.logger.debug(`Offline device entfernt: ${hostname}`);
            }
        }

        // Legacy Array aufräumen
        this.listBuffer = this.listBuffer.filter(item => {
            const parts = item.split(DELIMITER);
            const lastSeen = parseInt(parts[3]);
            return lastSeen > timeWindow;
        });

        // Cache invalidieren
        this.devicesCache = null;
    }

    /**
     * Gibt Metrics zurück
     * @returns {Object} Metrics-Objekt
     */
    getMetrics() {
        return {
            ...this.metrics,
            activeDevices: this.devicesByHostname.size,
            onlineDevices: this.getDevices().length,
            configuredTopics: this.devicesByTopic.size,
            cacheAge: this.devicesCache ? Date.now() - this.cacheTimestamp : null
        };
    }

    /**
     * Setzt Metrics zurück
     */
    resetMetrics() {
        this.metrics = {
            messagesReceived: 0,
            devicesDiscovered: 0,
            devicesUpdated: 0,
            errors: 0,
            lastUpdate: new Date()
        };

        this.logger.info('Metrics zurückgesetzt');
    }

    /**
     * Gibt ein bestimmtes Gerät zurück
     * @param {string} hostname - Hostname des Geräts
     * @returns {Object|null} Device-Objekt oder null
     */
    getDevice(hostname) {
        const device = this.devicesByHostname.get(hostname);

        if (!device) {
            return null;
        }

        const now = Math.floor(Date.now() / 1000);
        return this._enhanceDevice(device, now);
    }

    /**
     * Prüft ob ein Gerät online ist
     * @param {string} hostname - Hostname des Geräts
     * @returns {boolean}
     */
    isDeviceOnline(hostname) {
        const device = this.devicesByHostname.get(hostname);

        if (!device) {
            return false;
        }

        return device.isOnline(this.config.lineTeleperiod);
    }

    /**
     * Herunterfahren und Cleanup
     */
    shutdown() {
        this.logger.info('Fahre TasmotaMonitor herunter...');

        // Cleanup-Interval stoppen
        if (this.cleanupInterval) {
            clearInterval(this.cleanupInterval);
            this.cleanupInterval = null;
        }

        // Cache leeren
        this.devicesCache = null;
        this.devicesByHostname.clear();
        this.devicesByTopic.clear();

        this.isSubscribed = false;

        this.emit('shutdown');
        this.removeAllListeners();

        this.logger.info('TasmotaMonitor heruntergefahren');
    }

    /**
     * Factory-Methode für Tests
     * @static
     */
    static createForTesting(config = {}) {
        const mockMqttService = {
            getStatus: () => ({ connected: true, status: 'connected' }),
            subscribe: jest.fn(() => Promise.resolve()),
            onMessage: jest.fn()
        };

        return new TasmotaMonitor(mockMqttService, config);
    }

    /**
     * Gibt internen State zurück (nur für Tests)
     * @private
     */
    _getInternalState() {
        return {
            listBuffer: [...this.listBuffer],
            listConfig: [...this.listConfig],
            devicesByHostname: new Map(this.devicesByHostname),
            devicesByTopic: new Map(this.devicesByTopic),
            metrics: { ...this.metrics },
            isSubscribed: this.isSubscribed
        };
    }
}

export { TasmotaMonitor, TasmotaDevice, TasmotaError };