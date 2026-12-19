// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var allKeys = []string{
	"LOG_FORMAT", "LOG_LEVEL", "TZ", "WEB_HOST", "WEB_PORT",
	"MQTT_BROKER", "MQTT_PORT", "MQTT_USERNAME", "MQTT_PASSWORD", "MQTT_KEEPALIVE", "MQTT_TOPIC",
	"MQTT_LWT_TOPIC", "MQTT_CLIENT_ID",
	"UPTIME_KUMA_URL", "UPTIME_KUMA_USERNAME", "UPTIME_KUMA_PASSWORD", "POLL_INTERVAL",
	"TASMOTA_LINE_OPTION", "TASMOTA_TELEPERIOD", "TASMOTA_HIGHLIGHT", "TASMOTA_HIGHLIGHT_COLOR",
	"TASMOTA_LOW_UPTIME_COLOR", "TASMOTA_BROADCAST_THROTTLE_MS",
	"PFSENSE_CONFIG_FILE", "PFSENSE_INSTANCES", "PFSENSE_ENABLED", "PFSENSE_NAME", "PFSENSE_BASE_URL",
	"PFSENSE_API_KEY", "PFSENSE_POLL_INTERVAL_SECONDS", "PFSENSE_TIMEOUT_MS", "PFSENSE_CA_CERT_PATH",
	"PFSENSE_TLS_INSECURE", "PFSENSE_MAIN_API_KEY",
	"LOXONE_CONFIG_FILE", "LOXONE_TIMEOUT_MS", "LOXONE_CA_CERT_PATH", "LOXONE_TLS_INSECURE",
	"LOXONE_WOHNHAUS_PASSWORD", "LOXONE_WERKSTATT_PASSWORD",
	"DDNS_HOSTNAME", "WAN_PFSENSE_INSTANCE", "PFSENSE_WAN_INTERFACE", "WAN_MONITOR_INTERVAL",
	"DDNS_SYNC_TIMEOUT", "WAN_PUBLIC_IP_URL", "DDNS_DNS_SERVER", "WAN_STATE_FILE", "WAN_HISTORY_MAX", "WAN_MQTT_TOPIC",
}

// required are the variables without default.
var required = map[string]string{
	"MQTT_BROKER":          "broker.example.com",
	"MQTT_USERNAME":        "user",
	"MQTT_PASSWORD":        "secret",
	"MQTT_TOPIC":           "neunzehn/UptimeKumaTopstatus/metrics",
	"UPTIME_KUMA_URL":      "https://kuma.example.com/metrics",
	"UPTIME_KUMA_USERNAME": "kuma",
	"UPTIME_KUMA_PASSWORD": "kuma-secret",
}

// load runs Load in an empty working directory (no .env) with only the
// required and the given variables set. A value "-" unsets the variable.
func load(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	for _, key := range allKeys {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	t.Chdir(t.TempDir())
	for key, value := range required {
		t.Setenv(key, value)
	}
	for key, value := range env {
		if value == "-" {
			os.Unsetenv(key)
			continue
		}
		t.Setenv(key, value)
	}
	return Load()
}

func TestDefaults(t *testing.T) {
	cfg, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Web.Port != 5000 || cfg.Web.Host != "0.0.0.0" || cfg.MQTT.Port != 1883 || cfg.MQTT.Keepalive != 60 ||
		cfg.MQTT.LWTTopic != "neunzehn/UptimeKumaTopstatus/status" ||
		!strings.HasPrefix(cfg.MQTT.ClientID, "uptime-kuma-topstatus-") ||
		cfg.UptimeKuma.PollInterval != 30*time.Second || cfg.LogFormat != "json" {
		t.Fatalf("unexpected defaults %+v", cfg)
	}
	if cfg.Tasmota != (TasmotaConfig{LineOption: 2, Teleperiod: 600, Highlight: 10, HighlightColor: "darkorange",
		LowUptimeColor: "lime", BroadcastThrottle: 2 * time.Second}) {
		t.Fatalf("unexpected Tasmota defaults %+v", cfg.Tasmota)
	}
	if len(cfg.Pfsense.Instances) != 0 {
		t.Fatalf("pfSense must be off by default: %+v", cfg.Pfsense)
	}
	if len(cfg.Loxone.Sites) != 0 || len(cfg.Loxone.Miniservers) != 0 {
		t.Fatalf("Loxone must be off by default: %+v", cfg.Loxone)
	}
}

func TestMissingRequiredVariables(t *testing.T) {
	_, err := load(t, map[string]string{"MQTT_BROKER": "-", "UPTIME_KUMA_PASSWORD": ""})
	if err == nil || !strings.Contains(err.Error(), "MQTT_BROKER, UPTIME_KUMA_PASSWORD") {
		t.Fatalf("expected missing variables, got %v", err)
	}
}

func TestInvalidValuesStopTheStart(t *testing.T) {
	if _, err := load(t, map[string]string{"MQTT_KEEPALIVE": "70000"}); err == nil ||
		!strings.Contains(err.Error(), "MQTT_KEEPALIVE") {
		t.Errorf("MQTT_KEEPALIVE=70000: expected an error, got %v", err)
	}
	for key, value := range map[string]string{
		"WEB_PORT":                      "70000",
		"MQTT_PORT":                     "abc",
		"MQTT_KEEPALIVE":                "0",
		"POLL_INTERVAL":                 "-5",
		"LOG_FORMAT":                    "xml",
		"TASMOTA_TELEPERIOD":            "0",
		"TASMOTA_BROADCAST_THROTTLE_MS": "-1",
		"PFSENSE_ENABLED":               "yes",
		"PFSENSE_TLS_INSECURE":          "1",
		"PFSENSE_TIMEOUT_MS":            "0",
	} {
		if _, err := load(t, map[string]string{key: value}); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: expected an error naming the variable, got %v", key, value, err)
		}
	}
}

func TestEnvFile(t *testing.T) {
	for _, key := range allKeys {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	content := "# comment\nMQTT_BROKER=from-file\nMQTT_USERNAME=\"quoted\"\nMQTT_PASSWORD='single'\n" +
		"MQTT_TOPIC=t\nUPTIME_KUMA_URL=u\nUPTIME_KUMA_USERNAME=n\nUPTIME_KUMA_PASSWORD=p\nWEB_PORT=6000\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEB_PORT", "7000") // the environment wins over .env

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MQTT.Broker != "from-file" || cfg.MQTT.Username != "quoted" || cfg.MQTT.Password != "single" ||
		cfg.Web.Port != 7000 {
		t.Fatalf("unexpected config from .env: %+v", cfg)
	}
}

func TestWANConfig(t *testing.T) {
	cfg, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WAN.Enabled {
		t.Fatal("WAN monitoring must be disabled without DDNS_HOSTNAME")
	}
	if cfg.WAN.Interval != 5*time.Minute || cfg.WAN.SyncTimeout != 15*time.Minute ||
		cfg.WAN.Interface != "wan" || cfg.WAN.PublicIPURL != "https://api.ipify.org" ||
		cfg.WAN.StateFile != "data/wan-monitor.json" || cfg.WAN.MaxHistory != 500 ||
		cfg.WAN.MQTTTopic != "neunzehn/UptimeKumaTopstatus/wan" {
		t.Fatalf("unexpected defaults: %+v", cfg.WAN)
	}

	cfg, err = load(t, map[string]string{
		"DDNS_HOSTNAME": "home.duckdns.org.", "WAN_MONITOR_INTERVAL": "60", "DDNS_SYNC_TIMEOUT": "600",
		"PFSENSE_ENABLED": "true", "PFSENSE_BASE_URL": "https://fw.example.com", "WAN_PFSENSE_INSTANCE": "pfsense-main",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.WAN.Enabled || cfg.WAN.Hostname != "home.duckdns.org" || cfg.WAN.Interval != time.Minute ||
		cfg.WAN.SyncTimeout != 10*time.Minute || cfg.WAN.PfsenseInstance != "pfsense-main" {
		t.Fatalf("unexpected config: %+v", cfg.WAN)
	}

	_, err = load(t, map[string]string{"DDNS_HOSTNAME": "home.duckdns.org", "WAN_PFSENSE_INSTANCE": "nope"})
	if err == nil || !strings.Contains(err.Error(), "WAN_PFSENSE_INSTANCE") {
		t.Fatalf("expected an error for an unknown instance, got %v", err)
	}
	_, err = load(t, map[string]string{"WAN_MONITOR_INTERVAL": "0"})
	if err == nil {
		t.Fatal("expected an error for WAN_MONITOR_INTERVAL=0")
	}
}
