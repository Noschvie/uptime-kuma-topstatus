// src/routes/tasmota.js

import express from 'express';

/**
 * Erstellt Router mit Tasmota-Endpoints
 * @param {Function} getMqttService - Getter für MqttService
 * @param {Function} getTasmotaMonitor - Getter für TasmotaMonitor
 */
function createTasmotaRouter({ getMqttService, getTasmotaMonitor }) {
    const router = express.Router();

    /**
     * GET /api/tasmota/devices
     * Liefert alle Tasmota-Geräte
     */
    router.get('/devices', (req, res) => {
        const tasmotaMonitor = getTasmotaMonitor();

        if (!tasmotaMonitor) {
            return res.status(503).json({
                success: false,
                error: 'Tasmota Monitor not ready',
                devices: []
            });
        }

        try {
            const forceRefresh = req.query.refresh === 'true';
            const devices = tasmotaMonitor.getDevices(forceRefresh);

            res.json({
                success: true,
                count: devices.length,
                devices: devices,
                timestamp: new Date().toISOString()
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message,
                devices: []
            });
        }
    });

    /**
     * GET /api/tasmota/status
     * Liefert MQTT und Device Status
     */
    router.get('/status', (req, res) => {
        const mqttService = getMqttService();
        const tasmotaMonitor = getTasmotaMonitor();

        try {
            const mqttStatus = mqttService ? mqttService.getStatus() : { connected: false };
            const deviceCount = tasmotaMonitor ? tasmotaMonitor.getDevices().length : 0;

            res.json({
                success: true,
                connected: mqttStatus.connected,
                deviceCount: deviceCount,
                mqtt: mqttStatus
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message,
                connected: false,
                deviceCount: 0
            });
        }
    });

    /**
     * GET /api/tasmota/device/:hostname
     * Liefert einzelnes Gerät
     */
    router.get('/device/:hostname', (req, res) => {
        const tasmotaMonitor = getTasmotaMonitor();

        if (!tasmotaMonitor) {
            return res.status(503).json({
                success: false,
                error: 'Tasmota Monitor not ready'
            });
        }

        try {
            const { hostname } = req.params;
            const device = tasmotaMonitor.getDevice(hostname);

            if (!device) {
                return res.status(404).json({
                    success: false,
                    error: 'Device not found'
                });
            }

            res.json({
                success: true,
                device: device
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message
            });
        }
    });

    /**
     * GET /api/tasmota/metrics
     * Liefert Monitoring-Metriken
     */
    router.get('/metrics', (req, res) => {
        const tasmotaMonitor = getTasmotaMonitor();

        if (!tasmotaMonitor) {
            return res.status(503).json({
                success: false,
                error: 'Tasmota Monitor not ready'
            });
        }

        try {
            const metrics = tasmotaMonitor.getMetrics();

            res.json({
                success: true,
                metrics: metrics
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message
            });
        }
    });

    return router;
}

export { createTasmotaRouter };