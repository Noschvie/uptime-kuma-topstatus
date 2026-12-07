// ./src/server.js
// Uptime-Kuma Topstatus - Node.js Version

import cors from 'cors';
import fs from 'fs';
import winston from 'winston';
import dotenv from 'dotenv';
dotenv.config();

import { Server } from 'socket.io';
import http from 'http';
import express from 'express';
import path from 'path';
import bodyParser from 'body-parser';
import { fileURLToPath } from 'url';

import { CONSTANTS } from './config/constants.js';
import { MqttService } from './services/mqttService.js';
import { TasmotaMonitor } from './services/tasmota-monitor.js'
import { UptimeKumaTopstatus } from './services/uptimeKumaTopstatus.js';
import { PfsenseMonitor } from './services/pfsenseCollector.js';
import { createApiRouter } from './routes/api.js';

// __dirname in ESM
const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

// Express App
const app = express();

// ============================================
// LOGGING SETUP
// ============================================

const LOG_DIR = path.join(__dirname, 'logs');
if (!fs.existsSync(LOG_DIR)) {
    fs.mkdirSync(LOG_DIR, { recursive: true });
}

const effectiveTimeZone = CONSTANTS.DEFAULT_TIME_ZONE;
const effectiveLocale = CONSTANTS.LOG_LOCALE;

const customFormat = winston.format.printf(({ timestamp, level, message, ...meta }) => {
    const metaStr = Object.keys(meta).length ? JSON.stringify(meta) : '';
    return `${timestamp} - ${level.toUpperCase().padEnd(5)} - ${message} ${metaStr}`;
});

const timestampFormat = winston.format(info => {
    const date = new Date();
    const parts = new Intl.DateTimeFormat(effectiveLocale, {
        timeZone: effectiveTimeZone,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hour12: false
    }).formatToParts(date);

    const pick = type => parts.find(p => p.type === type)?.value ?? '00';
    const yyyy = pick('year');
    const mm = pick('month');
    const dd = pick('day');
    const hh = pick('hour');
    const min = pick('minute');
    const ss = pick('second');
    const ms = String(date.getMilliseconds()).padStart(3, '0');

    info.timestamp = `${yyyy}-${mm}-${dd} ${hh}:${min}:${ss}.${ms}`;
    return info;
});

const logger = winston.createLogger({
    level: process.env.LOG_LEVEL || 'debug',
    format: winston.format.combine(
        timestampFormat(),
        customFormat
    ),
    transports: [
        new winston.transports.File({
            filename: path.join(LOG_DIR, 'app.log'),
            level: 'debug',
            maxsize: 10485760,
            maxFiles: 5,
            tailable: true
        }),
        new winston.transports.File({
            filename: path.join(LOG_DIR, 'error.log'),
            level: 'error',
            maxsize: 10485760,
            maxFiles: 5
        }),
        new winston.transports.Console({
            level: process.env.NODE_ENV === 'production' ? 'info' : 'debug',
            format: winston.format.combine(
                winston.format.colorize(),
                timestampFormat(),
                customFormat
            )
        })
    ]
});

// Console override
console.log = (...args) => logger.info(args.join(' '));
console.error = (...args) => logger.error(args.join(' '));
console.warn = (...args) => logger.warn(args.join(' '));
console.debug = (...args) => logger.debug(args.join(' '));

logger.info('Logging initialisiert', {
    logDir: LOG_DIR,
    timezone: effectiveTimeZone
});

// ============================================
// CONFIGURATION
// ============================================

const requiredEnvVars = [
    'MQTT_BROKER',
    'MQTT_USERNAME',
    'MQTT_PASSWORD',
    'MQTT_TOPIC',
    'UPTIME_KUMA_URL',
    'UPTIME_KUMA_USERNAME',
    'UPTIME_KUMA_PASSWORD'
];

const missingVars = requiredEnvVars.filter(varName => !process.env[varName]);
if (missingVars.length > 0) {
    logger.error(`Missing required environment variables: ${missingVars.join(', ')}`);
    process.exit(1);
}

const config = {
    mqtt: {
        broker: process.env.MQTT_BROKER,
        username: process.env.MQTT_USERNAME,
        password: process.env.MQTT_PASSWORD,
        port: parseInt(process.env.MQTT_PORT || '1883'),
        keepalive: parseInt(process.env.MQTT_KEEPALIVE || '60'),
        topic: process.env.MQTT_TOPIC,
        lwtTopic: 'neunzehn/UptimeKumaTopstatus/status',
        clientId: `uptime-kuma-topstatus-${Date.now()}`,
        qos: 0
    },
    uptimeKuma: {
        url: process.env.UPTIME_KUMA_URL,
        username: process.env.UPTIME_KUMA_USERNAME,
        password: process.env.UPTIME_KUMA_PASSWORD
    },
    web: {
        port: parseInt(process.env.WEB_PORT || '5000', 10)
    },
    tasmota: {
        lineOption: parseInt(process.env.TASMOTA_LINE_OPTION || '2', 10),
        lineTeleperiod: parseInt(process.env.TASMOTA_TELEPERIOD || '600', 10),
        lineHighlight: parseInt(process.env.TASMOTA_HIGHLIGHT || '10', 10),
        lineHighlightColor: process.env.TASMOTA_HIGHLIGHT_COLOR || 'darkorange',
        lineLowUptimeColor: process.env.TASMOTA_LOW_UPTIME_COLOR || 'lime',
        broadcastThrottleMs: parseInt(process.env.TASMOTA_BROADCAST_THROTTLE_MS || '2000', 10)
    },
    pfsense: loadPfsenseConfig(),
    pollInterval: parseInt(process.env.POLL_INTERVAL || '30', 10) * 1000,
    useProductionServer: (process.env.USE_PRODUCTION_SERVER || 'false').toLowerCase() === 'true'
};

function loadPfsenseConfig() {
    const defaultTimeoutMs = parseInt(process.env.PFSENSE_TIMEOUT_MS || '5000', 10);
    const defaultCaCertPath = process.env.PFSENSE_CA_CERT_PATH || '';
    const configFilePath = process.env.PFSENSE_CONFIG_FILE;
    const instancesJson = process.env.PFSENSE_INSTANCES;
    let instanceConfigs;
    let configSource;

    if (configFilePath) {
        let fileConfig;
        try {
            fileConfig = JSON.parse(fs.readFileSync(configFilePath).toString());
        } catch (error) {
            throw new Error(`Unable to load pfSense config from "${configFilePath}": ${error.message}`);
        }
        if (!fileConfig || typeof fileConfig !== 'object' || Array.isArray(fileConfig) ||
            !Array.isArray(fileConfig.instances)) {
            throw new Error(`Unable to load pfSense config from "${configFilePath}": must contain an object with an "instances" array`);
        }
        instanceConfigs = fileConfig.instances;
        configSource = `PFSENSE_CONFIG_FILE (${configFilePath})`;
    } else if (instancesJson) {
        try {
            instanceConfigs = JSON.parse(instancesJson);
        } catch (error) {
            throw new Error(`PFSENSE_INSTANCES must contain valid JSON: ${error.message}`);
        }
        configSource = 'PFSENSE_INSTANCES';
    }

    if (instanceConfigs !== undefined) {
        if (!Array.isArray(instanceConfigs)) {
            throw new Error(`${configSource} must contain a JSON array of instances`);
        }

        const ids = new Set();
        const normalizedInstances = instanceConfigs.map((instance, index) => {
            if (!instance || typeof instance !== 'object' || Array.isArray(instance)) {
                throw new Error(`${configSource} entry ${index + 1} must be an object`);
            }

            const { id, name, baseUrl, apiKeyEnv } = instance;
            if (typeof id !== 'string' || !/^[a-zA-Z0-9_-]+$/.test(id) || ids.has(id)) {
                throw new Error(`${configSource} entry ${index + 1} must have a unique ID using letters, numbers, "_" or "-"`);
            }
            if (typeof name !== 'string' || !name.trim()) {
                throw new Error(`${configSource} entry "${id}" must have a name`);
            }
            if (typeof baseUrl !== 'string' || !baseUrl.trim()) {
                throw new Error(`${configSource} entry "${id}" must have a baseUrl`);
            }
            if (typeof apiKeyEnv !== 'string' || !/^[A-Z_][A-Z0-9_]*$/.test(apiKeyEnv)) {
                throw new Error(`${configSource} entry "${id}" must have an apiKeyEnv environment variable name`);
            }
            ids.add(id);

            const pollIntervalSeconds = Number(instance.pollIntervalSeconds ?? 60);
            const timeoutMs = Number(instance.timeoutMs ?? defaultTimeoutMs);
            if (!Number.isFinite(pollIntervalSeconds) || pollIntervalSeconds <= 0 ||
                !Number.isFinite(timeoutMs) || timeoutMs <= 0) {
                throw new Error(`${configSource} entry "${id}" has an invalid polling interval or timeout`);
            }

            return {
                id,
                name: name.trim(),
                baseUrl: baseUrl.trim(),
                apiKey: process.env[apiKeyEnv] || '',
                enabled: instance.enabled !== false,
                caCertPath: instance.caCertPath || defaultCaCertPath,
                timeoutMs,
                pollIntervalMs: pollIntervalSeconds * 1000
            };
        });

        return { instances: normalizedInstances };
    }

    const enabled = (process.env.PFSENSE_ENABLED || 'false').toLowerCase() === 'true';
    const instances = enabled ? [{
        id: 'pfsense-main',
        name: process.env.PFSENSE_NAME || 'pfSense Main',
        baseUrl: process.env.PFSENSE_BASE_URL || '',
        apiKey: process.env.PFSENSE_API_KEY || '',
        enabled: true,
        caCertPath: defaultCaCertPath,
        timeoutMs: defaultTimeoutMs,
        pollIntervalMs: parseInt(process.env.PFSENSE_POLL_INTERVAL_SECONDS || '60', 10) * 1000
    }] : [];

    return { instances };
}

logger.info('Tasmota env debug', {
    // envHighlightColor: process.env.TASMOTA_HIGHLIGHT_COLOR,
    // configHighlightColor: config.tasmota.lineHighlightColor,
    tasmotaConfig: config.tasmota
});

logger.info('Configuration loaded', {
    broker: config.mqtt.broker,
    webPort: config.web.port
});

// ============================================
// GLOBAL INSTANCES
// ============================================

let mqttService = null;
let tasmotaMonitor = null;
let uptimeKuma = null;
let pfsenseCollector = null;

// ============================================
// EXPRESS & SOCKET.IO SETUP
// ============================================

const server = http.createServer(app);
const io = new Server(server, {
    cors: {
        origin: "*",
        methods: ["GET", "POST"]
    }
});

app.use(cors());
app.use(express.json());

// Middleware
app.use(bodyParser.json());

// ============================================
// TASMOTA MONITOR SETUP
// ============================================

async function initTasmotaMonitor() {
    if (tasmotaMonitor) {
        logger.warn('Tasmota Monitor bereits initialisiert');
        return;
    }

    try {
        logger.info('Initialisiere Tasmota Monitor...');

        // logger.info('Tasmota monitor config before init', {
        //     lineOption: config.tasmota.lineOption,
        //     lineTeleperiod: config.tasmota.lineTeleperiod,
        //     lineHighlight: config.tasmota.lineHighlight,
        //     lineHighlightColor: config.tasmota.lineHighlightColor,
        //     lineLowUptimeColor: config.tasmota.lineLowUptimeColor
        // });

        tasmotaMonitor = new TasmotaMonitor(
            mqttService,
            config.tasmota,
            logger
        );

        // Event Listener
        tasmotaMonitor.on('device-discovered', /** @param {{ hostname: string, ipaddress: string, devicename: string }} device */ device => {
            logger.info('Tasmota Device discovered', {
                hostname: device.hostname,
                ip: device.ipaddress,
                devicename: device.devicename
            });
            io.emit('tasmota_device_discovered', device);
        });

        tasmotaMonitor.on('device-update', /** @param {{ hostname: string, uptime: string }} device */ device => {
            logger.debug('Tasmota Device updated', {
                hostname: device.hostname,
                uptime: device.uptime
            });

            // Throttled broadcast
            const now = Date.now();
            const throttleMs = config.tasmota.broadcastThrottleMs;

            if (!tasmotaMonitor._lastBroadcast ||
                now - tasmotaMonitor._lastBroadcast > throttleMs) {

                const devices = tasmotaMonitor.getDevices();
                io.emit('tasmota_devices_update', {
                    devices,
                    count: devices.length,
                    timestamp: new Date().toISOString()
                });
                tasmotaMonitor._lastBroadcast = now;
            }
        });

        tasmotaMonitor.on('error', /** @param {{ code?: string, message: string, details?: object }} error */ error => logger.error('Tasmota Monitor Error', {
            code: error.code,
            message: error.message,
            details: error.details
        }));

        // Subscribe starten
        await tasmotaMonitor.subscribe();
        logger.info('Tasmota Monitor erfolgreich gestartet');

    } catch (error) {
        logger.error('Fehler beim Initialisieren des Tasmota Monitors', {
            error: error.message
        });
    }
}

// ============================================
// API ROUTES
// ============================================

// 1. API Routes with Getter functionens
app.use('/api', createApiRouter({
    config,
    getMqttService: () => mqttService,
    getTasmotaMonitor: () => tasmotaMonitor,
    getUptimeKuma: () => uptimeKuma,
    getPfsenseCollector: () => pfsenseCollector
}));

// 2. Static Assets
app.use('/static', express.static(path.join(__dirname, '../../static')));

// 3. React App
app.use(express.static('dist'));
app.get('/*splat', (req, res) => res.sendFile(path.join(__dirname, '../../dist/index.html')));

// ============================================
// SOCKET.IO HANDLERS
// ============================================

io.on('connection', socket => {
    logger.info('Web client connected', { id: socket.id });

    // Uptime Kuma Data
    if (uptimeKuma) {
        socket.emit('metrics_update', uptimeKuma.latestMetrics);
        const history = uptimeKuma.getMetricsHistory();
        if (history.length > 0) {
            socket.emit('metrics_history', { history });
        }
    }

    if (pfsenseCollector) {
        socket.emit('pfsense_devices_update', {
            devices: pfsenseCollector.getSnapshots(),
            timestamp: new Date().toISOString()
        });
    }

    // MQTT Status
    if (mqttService) {
        socket.emit('mqtt_status', mqttService.getStatus());
    }

    // Event: Client fordert MQTT-Status an (z.B. nach Tab-Wechsel)
    socket.on('request_mqtt_status', () => {
        if (mqttService) {
            const status = mqttService.getStatus();
            socket.emit('mqtt_status', status);
            logger.debug('Sent MQTT status on request', { status });
        }
    });

    // Tasmota Data
    if (tasmotaMonitor) {
        const devices = tasmotaMonitor.getDevices();
        socket.emit('tasmota_devices_update', {
            devices,
            count: devices.length,
            timestamp: new Date().toISOString()
        });
    }

    socket.on('disconnect', () => logger.info('Web client disconnected', { id: socket.id }));
});

// ============================================
// GRACEFUL SHUTDOWN
// ============================================

async function gracefulShutdown(signal) {
    logger.info(`${signal} received, shutting down gracefully...`);

    // Uptime Kuma stoppen
    if (uptimeKuma) {
        uptimeKuma.stopPolling();
    }

    if (pfsenseCollector) {
        pfsenseCollector.stopPolling();
    }

    // Tasmota Monitor stoppen
    if (tasmotaMonitor) {
        tasmotaMonitor.shutdown();
    }

    // MQTT trennen
    if (mqttService) {
        await mqttService.disconnect();
    }

    // HTTP Server schließen
    server.close(() => {
        logger.info('Server closed');
        process.exit(0);
    });

    // Force exit nach 10 Sekunden
    setTimeout(() => {
        logger.error('Forced shutdown after timeout');
        process.exit(1);
    }, 10000);
}

process.on('SIGINT', () => gracefulShutdown('SIGINT'));
process.on('SIGTERM', () => gracefulShutdown('SIGTERM'));

process.on('unhandledRejection', (reason, promise) => logger.error('Unhandled Rejection', { reason, promise }));

process.on('uncaughtException', error => {
    logger.error('Uncaught Exception', {
        error: error.message,
        stack: error.stack
    });
    void gracefulShutdown('UNCAUGHT_EXCEPTION');
});

// ============================================
// START APPLICATION
// ============================================

async function start() {
    try {
        logger.info('=' .repeat(50));
        logger.info('🚀 Starting Uptime-Kuma Topstatus Application');
        logger.info('=' .repeat(50));

        // 1. MQTT Service erstellen
        mqttService = new MqttService(config.mqtt, logger, io);

        // 2. MQTT Service Event Listener
        mqttService.on('connected', async () => {
            logger.info('MQTT connected event received');
            // Tasmota Monitor initialisieren wenn MQTT verbunden
            await initTasmotaMonitor();
        });

        mqttService.on('error', error => logger.error('MQTT error event', { error: error.message }));

        // 3. MQTT verbinden
        await mqttService.connect();

        // 4. UptimeKuma Service erstellen
        uptimeKuma = new UptimeKumaTopstatus(
            mqttService,
            config,
            logger,
            io
        );

        pfsenseCollector = new PfsenseMonitor(config.pfsense, logger);
        pfsenseCollector.on('update', devices => io.emit('pfsense_devices_update', {
            devices,
            timestamp: new Date().toISOString()
        }));

        // 5. HTTP Server starten
        server.listen(config.web.port, '0.0.0.0', () => {
            logger.info('=' .repeat(50));
            logger.info('✅ Server started successfully');
            logger.info(`   HTTP: http://0.0.0.0:${config.web.port}`);
            logger.info('   Uptime Topstatus: Enabled');
            logger.info('   Tasmota Monitor: Enabled');
            logger.info(`   pfSense Monitor: ${config.pfsense.instances.length} instance(s) configured`);
            logger.info('=' .repeat(50));
        });

        await pfsenseCollector.startPolling();

        // 6. UptimeKuma Polling starten
        await uptimeKuma.startPolling();

    } catch (error) {
        logger.error('Fatal error during startup', {
            error: error.message,
            stack: error.stack
        });
        process.exit(1);
    }
}

// Run the application
void start();