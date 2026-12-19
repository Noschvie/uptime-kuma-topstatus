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

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pfsense.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPfsenseConfigFile(t *testing.T) {
	path := writeConfigFile(t, `{
		"instances": [
			{"id": "main", "name": " Main ", "baseUrl": "https://fw.example.com:8443", "apiKeyEnv": "PFSENSE_MAIN_API_KEY"},
			{"id": "second_2", "name": "Second", "baseUrl": "https://fw2.example.com", "apiKeyEnv": "UNSET_KEY",
			 "enabled": false, "caCertPath": "/certs/ca.pem", "timeoutMs": "2500", "pollIntervalSeconds": 1.5,
			 "tlsInsecureSkipVerify": true, "unknownField": 1}
		]
	}`)
	cfg, err := load(t, map[string]string{
		"PFSENSE_CONFIG_FILE":  path,
		"PFSENSE_MAIN_API_KEY": "key-1",
		"PFSENSE_CA_CERT_PATH": "/certs/default.pem",
		"PFSENSE_TIMEOUT_MS":   "4000",
		// ignored when a config file is set
		"PFSENSE_ENABLED": "true",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []PfsenseInstance{
		{ID: "main", Name: "Main", BaseURL: "https://fw.example.com:8443", APIKey: "key-1", Enabled: true,
			CACertPath: "/certs/default.pem", Timeout: 4 * time.Second, PollInterval: 60 * time.Second},
		{ID: "second_2", Name: "Second", BaseURL: "https://fw2.example.com", APIKey: "", Enabled: false,
			CACertPath: "/certs/ca.pem", InsecureSkipVerify: true, Timeout: 2500 * time.Millisecond,
			PollInterval: 1500 * time.Millisecond},
	}
	if len(cfg.Pfsense.Instances) != len(want) {
		t.Fatalf("got %d instances", len(cfg.Pfsense.Instances))
	}
	for i := range want {
		if cfg.Pfsense.Instances[i] != want[i] {
			t.Errorf("instance %d:\n got %+v\nwant %+v", i, cfg.Pfsense.Instances[i], want[i])
		}
	}
}

func TestPfsenseInsecureDefault(t *testing.T) {
	path := writeConfigFile(t, `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K"}]}`)
	cfg, err := load(t, map[string]string{"PFSENSE_CONFIG_FILE": path, "PFSENSE_TLS_INSECURE": "true"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Pfsense.Instances[0].InsecureSkipVerify {
		t.Fatal("PFSENSE_TLS_INSECURE=true must apply to instances without tlsInsecureSkipVerify")
	}
}

func TestPfsenseInstancesVariable(t *testing.T) {
	cfg, err := load(t, map[string]string{
		"PFSENSE_INSTANCES": `[{"id": "env", "name": "Env", "baseUrl": "https://env", "apiKeyEnv": "PFSENSE_MAIN_API_KEY"}]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Pfsense.Instances) != 1 || cfg.Pfsense.Instances[0].ID != "env" || cfg.Pfsense.Instances[0].InsecureSkipVerify {
		t.Fatalf("unexpected instances %+v", cfg.Pfsense.Instances)
	}
}

func TestPfsenseLegacyVariables(t *testing.T) {
	cfg, err := load(t, map[string]string{
		"PFSENSE_ENABLED":               "TRUE",
		"PFSENSE_BASE_URL":              "https://legacy",
		"PFSENSE_API_KEY":               "legacy-key",
		"PFSENSE_POLL_INTERVAL_SECONDS": "120",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := PfsenseInstance{ID: "pfsense-main", Name: "pfSense Main", BaseURL: "https://legacy", APIKey: "legacy-key",
		Enabled: true, Timeout: 5 * time.Second, PollInterval: 2 * time.Minute}
	if len(cfg.Pfsense.Instances) != 1 || cfg.Pfsense.Instances[0] != want {
		t.Fatalf("got %+v, want %+v", cfg.Pfsense.Instances, want)
	}
}

func TestPfsenseInvalidConfig(t *testing.T) {
	tests := []struct {
		name, content, wantErr string
	}{
		{"not JSON", `{`, "unable to load pfSense config"},
		{"no instances", `{}`, `"instances" array`},
		{"instances not an array", `{"instances": {}}`, "unable to load pfSense config"},
		{"entry not an object", `{"instances": [1]}`, "entry 1 must be an object"},
		{"missing id", `{"instances": [{"name": "A", "baseUrl": "https://a", "apiKeyEnv": "K"}]}`, "entry 1 must have a unique ID"},
		{"invalid id", `{"instances": [{"id": "a b", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K"}]}`, "entry 1 must have a unique ID"},
		{"duplicate id", `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K"},
			{"id": "a", "name": "B", "baseUrl": "https://b", "apiKeyEnv": "K"}]}`, "entry 2 must have a unique ID"},
		{"empty name", `{"instances": [{"id": "a", "name": " ", "baseUrl": "https://a", "apiKeyEnv": "K"}]}`, `"a" must have a name`},
		{"missing baseUrl", `{"instances": [{"id": "a", "name": "A", "apiKeyEnv": "K"}]}`, `"a" must have a baseUrl`},
		{"lowercase apiKeyEnv", `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "key"}]}`, "apiKeyEnv"},
		{"zero poll interval", `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K", "pollIntervalSeconds": 0}]}`, "invalid polling interval"},
		{"negative timeout", `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K", "timeoutMs": -1}]}`, "invalid polling interval"},
		{"non-numeric timeout", `{"instances": [{"id": "a", "name": "A", "baseUrl": "https://a", "apiKeyEnv": "K", "timeoutMs": "fast"}]}`, "entry 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.content)
			_, err := load(t, map[string]string{"PFSENSE_CONFIG_FILE": path})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}

	if _, err := load(t, map[string]string{"PFSENSE_CONFIG_FILE": "/does/not/exist.json"}); err == nil {
		t.Fatal("a missing config file must stop the start")
	}
	if _, err := load(t, map[string]string{"PFSENSE_INSTANCES": `{"id": "a"}`}); err == nil ||
		!strings.Contains(err.Error(), "PFSENSE_INSTANCES") {
		t.Fatalf("PFSENSE_INSTANCES must be an array, got %v", err)
	}
}

func TestRepositoryConfigFile(t *testing.T) {
	// config/pfsense.json of the repository must stay loadable
	path, err := filepath.Abs("../../../config/pfsense.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := load(t, map[string]string{"PFSENSE_CONFIG_FILE": path}); err != nil {
		t.Fatal(err)
	}
}
