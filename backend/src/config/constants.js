// constants.js

// Zentrale Konstanten für das gesamte Projekt
export const CONSTANTS = {
    // MQTT Defaults

    // System Status
    SYSTEM_STATUS: {
        ONLINE: 'Online',
        OFFLINE: 'Offline',
        UNKNOWN: 'Unknown'
    },
    // Status Payloads
    STATE: {
        ON: 'ON',
        OFF: 'OFF'
    },

    // Zeitformate / Zonen
    DEFAULT_TIME_ZONE: process.env.TZ || 'Europe/Vienna',

    // Lokalisierung für Logging
    LOG_LOCALE: process.env.LANG ? process.env.LANG.split('.')[0].replace('_', '-') : 'de-DE'
};
