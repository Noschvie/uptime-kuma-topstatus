// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the service configuration from the environment (and
// an optional .env file) and the pfSense instances from config/pfsense.json.
// Variable names and defaults are those of the Node.js implementation
// (backend/src/server.js), so existing .env files keep working.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all service configuration.
type Config struct {
	// Logging
	LogFormat string // "json" or "text"
	LogLevel  string // "debug", "info", "warn", "error"

	// Timezone
	TZ string

	Web        WebConfig
	MQTT       MQTTConfig
	UptimeKuma UptimeKumaConfig
	Tasmota    TasmotaConfig
	Pfsense    PfsenseConfig
	Loxone     LoxoneConfig
	WAN        WANConfig
}

// WebConfig is the HTTP server (REST API, WebSocket, frontend).
type WebConfig struct {
	Host string
	Port int
}

// MQTTConfig is the MQTT broker connection.
type MQTTConfig struct {
	Broker    string
	Port      int
	Username  string
	Password  string
	Keepalive int // seconds
	Topic     string
	LWTTopic  string
	ClientID  string
	QoS       byte
}

// UptimeKumaConfig is the Uptime Kuma /metrics endpoint and its polling.
type UptimeKumaConfig struct {
	URL          string
	Username     string
	Password     string
	PollInterval time.Duration
}

// TasmotaConfig controls the Tasmota device list.
type TasmotaConfig struct {
	LineOption        int
	Teleperiod        int // seconds
	Highlight         int
	HighlightColor    string
	LowUptimeColor    string
	BroadcastThrottle time.Duration
}

// WANConfig is the WAN and Dynamic DNS monitoring. It is enabled when
// DDNS_HOSTNAME is set.
type WANConfig struct {
	Enabled  bool
	Hostname string // DDNS_HOSTNAME, fully qualified
	// PfsenseInstance is the ID of the pfSense instance (config/pfsense.json)
	// whose WAN address is read; empty skips the pfSense WAN address.
	PfsenseInstance string
	Interface       string // PFSENSE_WAN_INTERFACE: name, description or hwif
	Interval        time.Duration
	SyncTimeout     time.Duration
	PublicIPURL     string
	// DNSServer is queried for the A record (host or host:port); empty
	// means the authoritative name servers of the hostname's zone.
	DNSServer  string
	StateFile  string
	MaxHistory int
	// MQTTTopic is the base topic: events on <topic>/event, the status
	// (retained) on <topic>/status.
	MQTTTopic string
}

// requiredEnvVars must be set, as in the Node.js implementation.
var requiredEnvVars = []string{
	"MQTT_BROKER",
	"MQTT_USERNAME",
	"MQTT_PASSWORD",
	"MQTT_TOPIC",
	"UPTIME_KUMA_URL",
	"UPTIME_KUMA_USERNAME",
	"UPTIME_KUMA_PASSWORD",
}

// LoadEnvFile loads .env from the current working directory into the
// environment, if it exists. Variables already set in the environment take
// precedence. main calls it before the logger reads LOG_FORMAT and LOG_LEVEL;
// calling it again is harmless.
func LoadEnvFile() {
	readEnvFile(".env")
}

// Load reads the configuration from the environment (after .env) and
// validates it. An empty variable means its default. The first invalid value
// is returned as error.
func Load() (*Config, error) {
	readEnvFile(".env")

	var missing []string
	for _, key := range requiredEnvVars {
		if os.Getenv(key) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	v := &validator{}
	cfg := &Config{
		LogFormat: v.oneOf("LOG_FORMAT", "json", "json", "text"),
		LogLevel:  v.str("LOG_LEVEL", "info"),
		TZ:        v.str("TZ", "UTC"),

		Web: WebConfig{
			Host: v.str("WEB_HOST", "0.0.0.0"),
			Port: v.port("WEB_PORT", 5000),
		},
		MQTT: MQTTConfig{
			Broker:    v.str("MQTT_BROKER", ""),
			Port:      v.port("MQTT_PORT", 1883),
			Username:  v.str("MQTT_USERNAME", ""),
			Password:  v.str("MQTT_PASSWORD", ""),
			Keepalive: v.greaterThan("MQTT_KEEPALIVE", 60, 0),
			Topic:     v.str("MQTT_TOPIC", ""),
			LWTTopic:  v.str("MQTT_LWT_TOPIC", "neunzehn/UptimeKumaTopstatus/status"),
			ClientID:  v.str("MQTT_CLIENT_ID", fmt.Sprintf("uptime-kuma-topstatus-%d", time.Now().UnixMilli())),
			QoS:       0,
		},
		UptimeKuma: UptimeKumaConfig{
			URL:          v.str("UPTIME_KUMA_URL", ""),
			Username:     v.str("UPTIME_KUMA_USERNAME", ""),
			Password:     v.str("UPTIME_KUMA_PASSWORD", ""),
			PollInterval: time.Duration(v.greaterThan("POLL_INTERVAL", 30, 0)) * time.Second,
		},
		Tasmota: TasmotaConfig{
			LineOption:        v.nonNegative("TASMOTA_LINE_OPTION", 2),
			Teleperiod:        v.greaterThan("TASMOTA_TELEPERIOD", 600, 0),
			Highlight:         v.nonNegative("TASMOTA_HIGHLIGHT", 10),
			HighlightColor:    v.str("TASMOTA_HIGHLIGHT_COLOR", "darkorange"),
			LowUptimeColor:    v.str("TASMOTA_LOW_UPTIME_COLOR", "lime"),
			BroadcastThrottle: time.Duration(v.nonNegative("TASMOTA_BROADCAST_THROTTLE_MS", 2000)) * time.Millisecond,
		},
	}
	cfg.WAN = WANConfig{
		Hostname:        strings.TrimSuffix(strings.TrimSpace(v.str("DDNS_HOSTNAME", "")), "."),
		PfsenseInstance: strings.TrimSpace(v.str("WAN_PFSENSE_INSTANCE", "")),
		Interface:       strings.TrimSpace(v.str("PFSENSE_WAN_INTERFACE", "wan")),
		Interval:        time.Duration(v.greaterThan("WAN_MONITOR_INTERVAL", 300, 0)) * time.Second,
		SyncTimeout:     time.Duration(v.greaterThan("DDNS_SYNC_TIMEOUT", 900, 0)) * time.Second,
		PublicIPURL:     v.str("WAN_PUBLIC_IP_URL", "https://api.ipify.org"),
		DNSServer:       strings.TrimSpace(v.str("DDNS_DNS_SERVER", "")),
		StateFile:       v.str("WAN_STATE_FILE", "data/wan-monitor.json"),
		MaxHistory:      v.greaterThan("WAN_HISTORY_MAX", 500, 0),
		MQTTTopic:       strings.TrimSuffix(v.str("WAN_MQTT_TOPIC", "neunzehn/UptimeKumaTopstatus/wan"), "/"),
	}
	cfg.WAN.Enabled = cfg.WAN.Hostname != ""
	if v.err == nil && cfg.MQTT.Keepalive > 65535 {
		v.fail("MQTT_KEEPALIVE must be <= 65535, got: %d", cfg.MQTT.Keepalive)
	}
	if v.err != nil {
		return nil, v.err
	}

	pfsense, err := loadPfsense(v)
	if err != nil {
		return nil, err
	}
	cfg.Pfsense = pfsense

	loxone, err := loadLoxone(v)
	if err != nil {
		return nil, err
	}
	cfg.Loxone = loxone

	if id := cfg.WAN.PfsenseInstance; cfg.WAN.Enabled && id != "" {
		found := false
		for _, inst := range pfsense.Instances {
			found = found || inst.ID == id
		}
		if !found {
			return nil, fmt.Errorf("WAN_PFSENSE_INSTANCE: no pfSense instance with ID %q", id)
		}
	}
	return cfg, nil
}

// validator reads variables and keeps the first error.
type validator struct {
	err error
}

func (v *validator) fail(format string, args ...any) {
	if v.err == nil {
		v.err = fmt.Errorf(format, args...)
	}
}

// str returns the variable, or def when it is unset or empty.
func (v *validator) str(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

func (v *validator) oneOf(key, def string, allowed ...string) string {
	value := v.str(key, def)
	for _, a := range allowed {
		if value == a {
			return value
		}
	}
	v.fail("invalid %s: %s (must be one of %s)", key, value, strings.Join(allowed, ", "))
	return def
}

func (v *validator) integer(key string, def int) (int, string, bool) {
	raw := v.str(key, strconv.Itoa(def))
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	return n, raw, err == nil
}

func (v *validator) port(key string, def int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n < 1 || n > 65535 {
		v.fail("%s must be a valid port (1-65535), got: %s", key, raw)
	}
	return n
}

func (v *validator) greaterThan(key string, def, min int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n <= min {
		v.fail("%s must be > %d, got: %s", key, min, raw)
	}
	return n
}

func (v *validator) nonNegative(key string, def int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n < 0 {
		v.fail("%s must be >= 0, got: %s", key, raw)
	}
	return n
}

// boolean accepts "true" and "false" in any case. The Node.js implementation
// compared toLowerCase() === 'true', so anything else meant false there; here
// it is an error instead of silently disabling a feature.
func (v *validator) boolean(key string, def bool) bool {
	switch value := strings.ToLower(v.str(key, strconv.FormatBool(def))); value {
	case "true":
		return true
	case "false":
		return false
	default:
		v.fail("%s: expected boolean value (true or false), got: %s", key, value)
		return def
	}
}

// readEnvFile reads a .env file and sets environment variables
// (simple implementation, only handles KEY=VALUE lines)
func readEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		return // .env file is optional
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			// Remove quotes if present
			if len(value) >= 2 && ((strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
				(strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'"))) {
				value = value[1 : len(value)-1]
			}
			// Only set if not already in environment (an empty value counts as set)
			if _, set := os.LookupEnv(key); !set {
				os.Setenv(key, value)
			}
		}
	}
}
