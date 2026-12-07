// metrics.js
// Metrics API Routes

import express from "express";
import {CONSTANTS} from "../config/constants.js";

// Logging
function tailLines(text, maxLines) {
    const lines = text.split('\n');
    const start = Math.max(0, lines.length - maxLines);
    return lines.slice(start).filter(l => l.trim());
}

function createMetricsRouter({ getMqttService, getUptimeKuma }) {
    const router = express.Router();

    // Metrics
    router.get('/', (req, res) => {
        const mqttService = getMqttService();
        const uptimeKuma = getUptimeKuma();

        if (!mqttService) {
            return res.status(503).json({ error: 'MQTT Service nicht verfügbar' });
        }

        const metrics = uptimeKuma ? uptimeKuma.latestMetrics : {};
        const mqttStatus = mqttService.isConnected ? CONSTANTS.SYSTEM_STATUS.ONLINE : CONSTANTS.SYSTEM_STATUS.OFFLINE;
        const isConnected = mqttService.isConnected;

        res.json({
            metrics: metrics,
            mqtt_status: mqttStatus,
            connected: isConnected
        });
    });

    router.get('/history', (req, res) => {
        const uptimeKuma = getUptimeKuma();

        if (!uptimeKuma) {
            return res.json({ history: [] });
        }

        const history = uptimeKuma.getMetricsHistory();
        res.json({
            history: history,
            count: history.length
        });
    });

    return router;
}

export { createMetricsRouter };