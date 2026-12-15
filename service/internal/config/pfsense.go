// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
	"time"
)

// PfsenseConfig lists the monitored pfSense instances.
type PfsenseConfig struct {
	Instances []PfsenseInstance
}

// PfsenseInstance is one pfSense firewall polled via its REST API.
type PfsenseInstance struct {
	ID      string
	Name    string
	BaseURL string
	APIKey  string // value of the variable named by apiKeyEnv
	Enabled bool
	// CACertPath is a PEM file with the CA of the firewall's certificate.
	// Empty means the system trust store.
	CACertPath string
	// InsecureSkipVerify disables TLS certificate verification. It has to be
	// enabled explicitly (tlsInsecureSkipVerify or PFSENSE_TLS_INSECURE);
	// the Node.js implementation disabled it whenever no CA was configured.
	InsecureSkipVerify bool
	Timeout            time.Duration
	PollInterval       time.Duration
}

// pfsenseFile is the format of config/pfsense.json.
type pfsenseFile struct {
	Instances *[]json.RawMessage `json:"instances"`
}

// pfsenseEntry is one entry of the instances array. Numbers may also be
// given as numeric strings, as Number() accepted them in Node.js.
type pfsenseEntry struct {
	ID                    *string      `json:"id"`
	Name                  *string      `json:"name"`
	BaseURL               *string      `json:"baseUrl"`
	APIKeyEnv             *string      `json:"apiKeyEnv"`
	Enabled               *bool        `json:"enabled"`
	CACertPath            string       `json:"caCertPath"`
	TLSInsecureSkipVerify *bool        `json:"tlsInsecureSkipVerify"`
	TimeoutMs             *json.Number `json:"timeoutMs"`
	PollIntervalSeconds   *json.Number `json:"pollIntervalSeconds"`
}

var (
	pfsenseIDPattern     = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	pfsenseAPIKeyPattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// loadPfsense reads the instances from PFSENSE_CONFIG_FILE, else from the
// PFSENSE_INSTANCES JSON variable, else the legacy single-instance variables
// (PFSENSE_ENABLED, PFSENSE_BASE_URL, ...).
func loadPfsense(v *validator) (PfsenseConfig, error) {
	defaultTimeout := v.greaterThan("PFSENSE_TIMEOUT_MS", 5000, 0)
	defaultCACertPath := v.str("PFSENSE_CA_CERT_PATH", "")
	defaultInsecure := v.boolean("PFSENSE_TLS_INSECURE", false)
	if v.err != nil {
		return PfsenseConfig{}, v.err
	}

	defaults := pfsenseDefaults{
		timeoutMs:  float64(defaultTimeout),
		caCertPath: defaultCACertPath,
		insecure:   defaultInsecure,
	}

	if path := os.Getenv("PFSENSE_CONFIG_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return PfsenseConfig{}, fmt.Errorf("unable to load pfSense config from %q: %w", path, err)
		}
		var file pfsenseFile
		if err := json.Unmarshal(data, &file); err != nil {
			return PfsenseConfig{}, fmt.Errorf("unable to load pfSense config from %q: %w", path, err)
		}
		if file.Instances == nil {
			return PfsenseConfig{}, fmt.Errorf("unable to load pfSense config from %q: must contain an object with an \"instances\" array", path)
		}
		return parsePfsenseInstances(*file.Instances, fmt.Sprintf("PFSENSE_CONFIG_FILE (%s)", path), defaults)
	}

	if raw := os.Getenv("PFSENSE_INSTANCES"); raw != "" {
		var entries []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return PfsenseConfig{}, fmt.Errorf("PFSENSE_INSTANCES must contain a valid JSON array of instances: %w", err)
		}
		return parsePfsenseInstances(entries, "PFSENSE_INSTANCES", defaults)
	}

	enabled := v.boolean("PFSENSE_ENABLED", false)
	pollSeconds := v.greaterThan("PFSENSE_POLL_INTERVAL_SECONDS", 60, 0)
	if v.err != nil {
		return PfsenseConfig{}, v.err
	}
	if !enabled {
		return PfsenseConfig{Instances: []PfsenseInstance{}}, nil
	}
	return PfsenseConfig{Instances: []PfsenseInstance{{
		ID:                 "pfsense-main",
		Name:               v.str("PFSENSE_NAME", "pfSense Main"),
		BaseURL:            os.Getenv("PFSENSE_BASE_URL"),
		APIKey:             os.Getenv("PFSENSE_API_KEY"),
		Enabled:            true,
		CACertPath:         defaultCACertPath,
		InsecureSkipVerify: defaultInsecure,
		Timeout:            time.Duration(defaultTimeout) * time.Millisecond,
		PollInterval:       time.Duration(pollSeconds) * time.Second,
	}}}, nil
}

type pfsenseDefaults struct {
	timeoutMs  float64
	caCertPath string
	insecure   bool
}

func parsePfsenseInstances(entries []json.RawMessage, source string, defaults pfsenseDefaults) (PfsenseConfig, error) {
	ids := make(map[string]bool)
	instances := make([]PfsenseInstance, 0, len(entries))

	for i, raw := range entries {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return PfsenseConfig{}, fmt.Errorf("%s entry %d must be an object", source, i+1)
		}
		var e pfsenseEntry
		if err := json.Unmarshal(trimmed, &e); err != nil {
			return PfsenseConfig{}, fmt.Errorf("%s entry %d: %w", source, i+1, err)
		}

		if e.ID == nil || !pfsenseIDPattern.MatchString(*e.ID) || ids[*e.ID] {
			return PfsenseConfig{}, fmt.Errorf("%s entry %d must have a unique ID using letters, numbers, \"_\" or \"-\"", source, i+1)
		}
		id := *e.ID
		if e.Name == nil || strings.TrimSpace(*e.Name) == "" {
			return PfsenseConfig{}, fmt.Errorf("%s entry %q must have a name", source, id)
		}
		if e.BaseURL == nil || strings.TrimSpace(*e.BaseURL) == "" {
			return PfsenseConfig{}, fmt.Errorf("%s entry %q must have a baseUrl", source, id)
		}
		if e.APIKeyEnv == nil || !pfsenseAPIKeyPattern.MatchString(*e.APIKeyEnv) {
			return PfsenseConfig{}, fmt.Errorf("%s entry %q must have an apiKeyEnv environment variable name", source, id)
		}
		ids[id] = true

		pollSeconds, ok1 := positiveNumber(e.PollIntervalSeconds, 60)
		timeoutMs, ok2 := positiveNumber(e.TimeoutMs, defaults.timeoutMs)
		if !ok1 || !ok2 {
			return PfsenseConfig{}, fmt.Errorf("%s entry %q has an invalid polling interval or timeout", source, id)
		}

		caCertPath := e.CACertPath
		if caCertPath == "" {
			caCertPath = defaults.caCertPath
		}
		insecure := defaults.insecure
		if e.TLSInsecureSkipVerify != nil {
			insecure = *e.TLSInsecureSkipVerify
		}

		instances = append(instances, PfsenseInstance{
			ID:                 id,
			Name:               strings.TrimSpace(*e.Name),
			BaseURL:            strings.TrimSpace(*e.BaseURL),
			APIKey:             os.Getenv(*e.APIKeyEnv),
			Enabled:            e.Enabled == nil || *e.Enabled,
			CACertPath:         caCertPath,
			InsecureSkipVerify: insecure,
			Timeout:            time.Duration(timeoutMs * float64(time.Millisecond)),
			PollInterval:       time.Duration(pollSeconds * float64(time.Second)),
		})
	}
	return PfsenseConfig{Instances: instances}, nil
}

// positiveNumber returns the number, or def when it is absent; ok is false
// for a value that is not a finite number > 0.
func positiveNumber(n *json.Number, def float64) (float64, bool) {
	if n == nil {
		return def, true
	}
	f, err := n.Float64()
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, false
	}
	return f, true
}
