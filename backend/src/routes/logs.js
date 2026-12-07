// logs.js
// Logs-API Routes

import express from 'express';
import fs from 'fs';
import path from 'path';

import { CONSTANTS } from '../config/constants.js';

// Logging
function tailLines(text, maxLines) {
    const lines = text.split('\n');
    const start = Math.max(0, lines.length - maxLines);
    return lines.slice(start).filter(l => l.trim());
}

function createLogsRouter(deps) {
    const router = express.Router();
    const {LOG_FILE} = deps;

    // Logs abrufen
    router.get('/', async (req, res) => {
        const lines = Math.min(parseInt(req.query.lines || '100', 10), 2000);

        try {
            if (!LOG_FILE) throw new Error('Log-Pfad nicht konfiguriert');

            const data = await fs.promises.readFile(LOG_FILE, 'utf8');
            const logLines = tailLines ? tailLines(data, lines) : data.split('\n').slice(-lines);

            res.json({
                success: true,
                source: 'file',
                logs: logLines,
                count: logLines.length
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

export {createLogsRouter};