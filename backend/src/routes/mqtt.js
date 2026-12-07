// src/routes/mqtt.js

import express from 'express';

function createMqttRouter({ getMqttService }) {
    const router = express.Router();

    /**
     * GET /api/mqtt/status
     * Liefert MQTT Verbindungsstatus
     */
    router.get('/status', (req, res) => {
        const mqttService = getMqttService();

        if (!mqttService) {
            return res.status(503).json({
                success: false,
                error: 'MQTT Service not ready',
                connected: false
            });
        }

        try {
            const status = mqttService.getStatus();

            res.json({
                success: true,
                ...status
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message,
                connected: false
            });
        }
    });

    return router;
}

export { createMqttRouter };