// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoxoneConfigFile(t *testing.T) {
	path := writeConfigFile(t, `{
		"sites": [{"id":"home","name":" Haus "}],
		"miniservers": [
			{"id":"ms1","site":"home","baseUrl":"https://192.168.10.77","username":"reader","passwordEnv":"LOXONE_WOHNHAUS_PASSWORD"},
			{"id":"ms2","site":"home","name":"Garage","baseUrl":"http://192.168.10.78","username":"reader","passwordEnv":"LOXONE_WERKSTATT_PASSWORD","allowHttp":true,"enabled":false,
			 "timeoutMs":2500,"pollIntervalSeconds":30,"offlineAfterMinutes":10,"cpuWarnPercent":80,"temperatureWarnC":65}
		]
	}`)
	cfg, err := load(t, map[string]string{
		"LOXONE_CONFIG_FILE": path, "LOXONE_WOHNHAUS_PASSWORD": "home-secret",
		"LOXONE_WERKSTATT_PASSWORD": "work-secret", "LOXONE_TIMEOUT_MS": "4000",
		"LOXONE_CA_CERT_PATH": "/certs/loxone.pem", "LOXONE_TLS_INSECURE": "true",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Loxone.Sites) != 1 || cfg.Loxone.Sites[0] != (LoxoneSite{ID: "home", Name: "Haus"}) {
		t.Fatalf("unexpected sites: %+v", cfg.Loxone.Sites)
	}
	want := []LoxoneMiniserver{
		{
			ID: "ms1", Site: "home", BaseURL: "https://192.168.10.77", Username: "reader",
			Password: "home-secret", Enabled: true, Timeout: 4 * time.Second, PollInterval: time.Minute,
			CACertPath: "/certs/loxone.pem", InsecureSkipVerify: true,
			OfflineAfter: 15 * time.Minute, CPUWarnPercent: 90, TemperatureWarnC: 70,
		},
		{
			ID: "ms2", Site: "home", Name: "Garage", BaseURL: "http://192.168.10.78", Username: "reader",
			Password: "work-secret", Enabled: false, Timeout: 2500 * time.Millisecond, PollInterval: 30 * time.Second,
			CACertPath: "/certs/loxone.pem", InsecureSkipVerify: true, AllowHTTP: true,
			OfflineAfter: 10 * time.Minute, CPUWarnPercent: 80, TemperatureWarnC: 65,
		},
	}
	if len(cfg.Loxone.Miniservers) != len(want) {
		t.Fatalf("got %d Miniservers", len(cfg.Loxone.Miniservers))
	}
	for i := range want {
		if cfg.Loxone.Miniservers[i] != want[i] {
			t.Errorf("miniserver %d:\n got %+v\nwant %+v", i, cfg.Loxone.Miniservers[i], want[i])
		}
	}
}

func TestLoxoneConfigRejectsInvalidOrUnsafeEntries(t *testing.T) {
	valid := `{"sites":[{"id":"home"}],"miniservers":[{"id":"ms","site":"home","baseUrl":"https://192.168.1.4","username":"reader","passwordEnv":"LOXONE_PASSWORD"}]}`
	tests := []struct {
		name, content, wantError string
	}{
		{"missing arrays", `{}`, `"sites" and "miniservers"`},
		{"duplicate site", `{"sites":[{"id":"home"},{"id":"home"}],"miniservers":[]}`, "unique ID"},
		{"unknown site", `{"sites":[],"miniservers":[{"id":"ms","site":"missing"}]}`, "unknown site"},
		{"public address", strings.Replace(valid, "192.168.1.4", "203.0.113.1", 1), "private LAN address"},
		{"http without opt-in", strings.Replace(valid, "https://", "http://", 1), "allowHttp=true"},
		{"invalid port", strings.Replace(valid, "192.168.1.4", "192.168.1.4:70000", 1), "valid TCP port"},
		{"missing password", valid, "requires a non-empty LOXONE_PASSWORD"},
		{"invalid CPU threshold", strings.Replace(valid, `"passwordEnv":"LOXONE_PASSWORD"`, `"passwordEnv":"LOXONE_PASSWORD","cpuWarnPercent":101`, 1), "invalid polling interval"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOXONE_PASSWORD", "")
			path := writeConfigFile(t, tt.content)
			env := map[string]string{"LOXONE_CONFIG_FILE": path}
			if tt.name != "missing password" {
				env["LOXONE_PASSWORD"] = "test-password"
			}
			_, err := load(t, env)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected error containing %q, got %v", tt.wantError, err)
			}
		})
	}
}

func TestLoxoneRepositoryConfigFile(t *testing.T) {
	path := writeConfigFile(t, `{"sites":[],"miniservers":[]}`)
	_, err := load(t, map[string]string{"LOXONE_CONFIG_FILE": path})
	if err != nil {
		t.Fatal(err)
	}
}
