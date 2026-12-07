// src/routes/api.js

import express from 'express';

import {createMqttRouter} from './mqtt.js';
import {createTasmotaRouter} from './tasmota.js';
import {createMetricsRouter} from './metrics.js';
import {createLogsRouter} from './logs.js';
import {createPfsenseRouter} from './pfsense.js';

function createApiRouter({ config, getMqttService, getTasmotaMonitor, getUptimeKuma, getPfsenseCollector }) {
    const router = express.Router();

    // pfSense system status
    router.use('/pfsense', createPfsenseRouter({ getPfsenseCollector }));
    // Tasmota device integration
    router.use('/tasmota', createTasmotaRouter({ getMqttService, getTasmotaMonitor }));
    // MQTT broker communication
    router.use('/mqtt', createMqttRouter({ getMqttService }));
    // Metrics
    router.use('/metrics', createMetricsRouter({ getMqttService, getUptimeKuma }));
    // Logs
    router.use('/logs', createLogsRouter({ config }));

    // ========================================
    // HEALTH CHECK
    // ========================================

    /**
     * GET /api/health
     * Health Check Endpoint
     */
    router.get('/health', (req, res) => {
        const mqttService = getMqttService();
        const tasmotaMonitor = getTasmotaMonitor();

        const health = {
            status: 'ok',
            timestamp: new Date().toISOString(),
            services: {
                mqtt: mqttService ? 'ready' : 'not_ready',
                tasmota: tasmotaMonitor ? 'ready' : 'not_ready'
            }
        };

        if (mqttService) {
            const mqttStatus = mqttService.getStatus();
            health.services.mqttConnected = mqttStatus.connected;
        }

        if (tasmotaMonitor) {
            health.services.tasmotaDevices = tasmotaMonitor.getDevices().length;
        }

        const isStatusOk = health.services.mqtt === 'ready' && health.services.tasmota === 'ready';
        const httpStatus = isStatusOk ? 200 : 503;

        res.status(httpStatus).json(health);
    });

    return router;
}

export {createApiRouter};