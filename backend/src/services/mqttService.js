// src/services/mqttService.js
// MQTT Runtime State + Lifecycle

import mqtt from 'mqtt';
import {CONSTANTS} from "../config/constants.js";

// ============================================
// MQTT SERVICE
// ============================================

class MqttService {
    constructor(config, logger, io) {
        this.config = config;
        this.logger = logger;
        this.io = io;
        this.client = null;
        this.isConnected = false;
        this.status = 'disconnected';
        this.connectionPromise = null;
        this.eventHandlers = new Map();
    }

    /**
     * Event Handler registrieren
     */
    on(event, handler) {
        if (!this.eventHandlers.has(event)) {
            this.eventHandlers.set(event, []);
        }
        this.eventHandlers.get(event).push(handler);
    }

    /**
     * Event emittieren
     */
    emit(event, ...args) {
        const handlers = this.eventHandlers.get(event) || [];
        handlers.forEach(handler => handler(...args));
    }

    /**
     * MQTT Verbindung herstellen
     */
    async connect() {
        // Verhindere mehrfache parallele Connects
        if (this.connectionPromise) {
            return this.connectionPromise;
        }

        this.connectionPromise = new Promise((resolve, reject) => {
            this.logger.info('Connecting to MQTT broker', {
                broker: this.config.broker
            });

            const mqttUrl = `mqtt://${this.config.broker}:${this.config.port}`;

            this.client = mqtt.connect(mqttUrl, {
                username: this.config.username,
                password: this.config.password,
                port: this.config.port,
                keepalive: this.config.keepalive,
                clientId: this.config.clientId,
                will: {
                    topic: this.config.lwtTopic,
                    payload: 'offline',
                    qos: 1,
                    retain: true
                }
            });

            // Event: Connect
            this.client.on('connect', () => {
                this.logger.info('✅ MQTT connected successfully');
                this.isConnected = true;
                this.status = 'connected';

                // LWT setzen
                this.client.publish(
                    this.config.lwtTopic,
                    CONSTANTS.SYSTEM_STATUS.ONLINE,
                    { qos: 1, retain: true }
                );

                // WebSocket Notification
                this.io.emit('mqtt_status', { status: 'connected' });

                // Custom Event
                this.emit('connected', this.client);

                resolve(this.client);
            });

            // Event: Error
            this.client.on('error', (error) => {
                this.logger.error('MQTT connection error', {
                    error: error.message
                });
                this.status = 'error';
                this.io.emit('mqtt_status', {
                    status: 'error',
                    error: error.message
                });

                this.emit('error', error);
                reject(error);
            });

            // Event: Disconnect
            this.client.on('disconnect', () => {
                this.logger.warn('⚠️ MQTT disconnected');
                this.isConnected = false;
                this.status = 'disconnected';
                this.io.emit('mqtt_status', { status: 'disconnected' });

                this.emit('disconnected');
            });

            // Event: Reconnect
            this.client.on('reconnect', () => {
                this.logger.info('🔄 MQTT reconnecting...');
                this.status = 'reconnecting';

                this.emit('reconnecting');
            });

            // Event: Offline
            this.client.on('offline', () => {
                this.logger.warn('⚠️ MQTT offline');
                this.isConnected = false;
                this.status = 'offline';

                this.emit('offline');
            });
        });

        return this.connectionPromise;
    }

    /**
     * MQTT Verbindung trennen
     */
    async disconnect() {
        if (!this.client) {
            return;
        }

        return new Promise((resolve) => {
            this.logger.info('Disconnecting from MQTT broker...');

            // LWT auf offline setzen
            this.client.publish(
                this.config.lwtTopic,
                'offline',
                { qos: 1, retain: true },
                () => {
                    this.client.end(false, () => {
                        this.logger.info('MQTT disconnected');
                        this.isConnected = false;
                        this.status = 'disconnected';
                        this.client = null;
                        this.connectionPromise = null;
                        resolve();
                    });
                }
            );
        });
    }

    /**
     * Message publishen
     */
    async publish(topic, payload, options = {}) {
        if (!this.isConnected) {
            throw new Error('MQTT not connected');
        }

        return new Promise((resolve, reject) => {
            const opts = { qos: 0, retain: false, ...options };

            this.client.publish(topic, payload, opts, (err) => {
                if (err) {
                    this.logger.error('MQTT publish failed', {
                        topic,
                        error: err.message
                    });
                    reject(err);
                } else {
                    this.logger.debug('MQTT publish successful', { topic });
                    resolve();
                }
            });
        });
    }

    /**
     * Topic subscriben
     */
    async subscribe(topic, options = {}) {
        if (!this.isConnected) {
            throw new Error('MQTT not connected');
        }

        return new Promise((resolve, reject) => {
            const opts = { qos: 0, ...options };

            this.client.subscribe(topic, opts, (err) => {
                if (err) {
                    this.logger.error('MQTT subscribe failed', {
                        topic,
                        error: err.message
                    });
                    reject(err);
                } else {
                    this.logger.debug('MQTT subscribed', { topic });
                    resolve();
                }
            });
        });
    }

    /**
     * Message Handler registrieren
     */
    onMessage(handler) {
        if (!this.client) {
            throw new Error('MQTT client not initialized');
        }

        this.client.on('message', handler);
        // this.logger.info('✅ Message handler erfolgreich registriert');
    }

    /**
     * Getter für Client
     */
    getClient() {
        return this.client;
    }

    /**
     * Getter für Status
     */
    getStatus() {
        return {
            connected: this.isConnected,
            status: this.status
        };
    }
}

export { MqttService };