// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LoxoneConfig lists sites and the Miniservers monitored at each site.
type LoxoneConfig struct {
	Sites       []LoxoneSite
	Miniservers []LoxoneMiniserver
}

type LoxoneSite struct {
	ID   string
	Name string
}

// LoxoneMiniserver is one read-only Loxone endpoint.
type LoxoneMiniserver struct {
	ID                 string
	Site               string
	Name               string
	BaseURL            string
	Username           string
	Password           string
	Enabled            bool
	Timeout            time.Duration
	PollInterval       time.Duration
	CACertPath         string
	InsecureSkipVerify bool
	AllowHTTP          bool
	OfflineAfter       time.Duration
	CPUWarnPercent     float64
	TemperatureWarnC   float64
}

type loxoneFile struct {
	Sites       *[]json.RawMessage `json:"sites"`
	Miniservers *[]json.RawMessage `json:"miniservers"`
}

type loxoneSiteEntry struct {
	ID   *string `json:"id"`
	Name *string `json:"name"`
}

type loxoneMiniserverEntry struct {
	ID                    *string      `json:"id"`
	Site                  *string      `json:"site"`
	Name                  *string      `json:"name"`
	BaseURL               *string      `json:"baseUrl"`
	Username              *string      `json:"username"`
	PasswordEnv           *string      `json:"passwordEnv"`
	Enabled               *bool        `json:"enabled"`
	TimeoutMs             *json.Number `json:"timeoutMs"`
	PollIntervalSeconds   *json.Number `json:"pollIntervalSeconds"`
	CACertPath            string       `json:"caCertPath"`
	TLSInsecureSkipVerify *bool        `json:"tlsInsecureSkipVerify"`
	AllowHTTP             bool         `json:"allowHttp"`
	OfflineAfterMinutes   *json.Number `json:"offlineAfterMinutes"`
	CPUWarnPercent        *json.Number `json:"cpuWarnPercent"`
	TemperatureWarnC      *json.Number `json:"temperatureWarnC"`
}

var (
	loxoneIDPattern       = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	loxonePasswordPattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

func loadLoxone(v *validator) (LoxoneConfig, error) {
	timeoutMs := v.greaterThan("LOXONE_TIMEOUT_MS", 5000, 0)
	defaultCACertPath := v.str("LOXONE_CA_CERT_PATH", "")
	defaultInsecure := v.boolean("LOXONE_TLS_INSECURE", false)
	if v.err != nil {
		return LoxoneConfig{}, v.err
	}

	path := os.Getenv("LOXONE_CONFIG_FILE")
	if path == "" {
		return LoxoneConfig{Sites: []LoxoneSite{}, Miniservers: []LoxoneMiniserver{}}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return LoxoneConfig{}, fmt.Errorf("unable to load Loxone config from %q: %w", path, err)
	}
	var file loxoneFile
	if err := json.Unmarshal(data, &file); err != nil {
		return LoxoneConfig{}, fmt.Errorf("unable to load Loxone config from %q: %w", path, err)
	}
	if file.Sites == nil || file.Miniservers == nil {
		return LoxoneConfig{}, fmt.Errorf("unable to load Loxone config from %q: must contain \"sites\" and \"miniservers\" arrays", path)
	}

	source := fmt.Sprintf("LOXONE_CONFIG_FILE (%s)", path)
	sites := make([]LoxoneSite, 0, len(*file.Sites))
	siteIDs := make(map[string]bool, len(*file.Sites))
	for i, raw := range *file.Sites {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return LoxoneConfig{}, fmt.Errorf("%s site %d must be an object", source, i+1)
		}
		var entry loxoneSiteEntry
		if err := json.Unmarshal(trimmed, &entry); err != nil {
			return LoxoneConfig{}, fmt.Errorf("%s site %d: %w", source, i+1, err)
		}
		if entry.ID == nil || !loxoneIDPattern.MatchString(*entry.ID) || siteIDs[*entry.ID] {
			return LoxoneConfig{}, fmt.Errorf("%s site %d must have a unique ID using letters, numbers, \"_\" or \"-\"", source, i+1)
		}
		name := ""
		if entry.Name != nil {
			name = strings.TrimSpace(*entry.Name)
		}
		sites = append(sites, LoxoneSite{ID: *entry.ID, Name: name})
		siteIDs[*entry.ID] = true
	}

	miniservers := make([]LoxoneMiniserver, 0, len(*file.Miniservers))
	miniserverIDs := make(map[string]bool, len(*file.Miniservers))
	for i, raw := range *file.Miniservers {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %d must be an object", source, i+1)
		}
		var entry loxoneMiniserverEntry
		if err := json.Unmarshal(trimmed, &entry); err != nil {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %d: %w", source, i+1, err)
		}
		if entry.ID == nil || !loxoneIDPattern.MatchString(*entry.ID) || miniserverIDs[*entry.ID] {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %d must have a unique ID using letters, numbers, \"_\" or \"-\"", source, i+1)
		}
		id := *entry.ID
		if entry.Site == nil || !siteIDs[*entry.Site] {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q references an unknown site", source, id)
		}
		if entry.BaseURL == nil || strings.TrimSpace(*entry.BaseURL) == "" {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q must have a baseUrl", source, id)
		}
		if entry.Username == nil || strings.TrimSpace(*entry.Username) == "" {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q must have a username", source, id)
		}
		if entry.PasswordEnv == nil || !loxonePasswordPattern.MatchString(*entry.PasswordEnv) {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q must have a passwordEnv environment variable name", source, id)
		}
		password, ok := os.LookupEnv(*entry.PasswordEnv)
		if !ok || password == "" {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q requires a non-empty %s environment variable", source, id, *entry.PasswordEnv)
		}
		baseURL := strings.TrimSpace(*entry.BaseURL)
		if err := validateLoxoneBaseURL(baseURL, entry.AllowHTTP); err != nil {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q: %w", source, id, err)
		}

		pollSeconds, ok1 := positiveNumber(entry.PollIntervalSeconds, 60)
		instanceTimeoutMs, ok2 := positiveNumber(entry.TimeoutMs, float64(timeoutMs))
		offlineMinutes, ok3 := positiveNumber(entry.OfflineAfterMinutes, 15)
		cpuWarnPercent, ok4 := positiveNumber(entry.CPUWarnPercent, 90)
		temperatureWarnC, ok5 := positiveNumber(entry.TemperatureWarnC, 70)
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || cpuWarnPercent > 100 ||
			pollSeconds > float64((1<<63-1)/int64(time.Second)) ||
			instanceTimeoutMs > float64((1<<63-1)/int64(time.Millisecond)) ||
			offlineMinutes > float64((1<<63-1)/int64(time.Minute)) {
			return LoxoneConfig{}, fmt.Errorf("%s miniserver %q has an invalid polling interval, timeout, or threshold", source, id)
		}

		caCertPath := entry.CACertPath
		if caCertPath == "" {
			caCertPath = defaultCACertPath
		}
		insecure := defaultInsecure
		if entry.TLSInsecureSkipVerify != nil {
			insecure = *entry.TLSInsecureSkipVerify
		}
		enabled := entry.Enabled == nil || *entry.Enabled
		miniservers = append(miniservers, LoxoneMiniserver{
			ID: id, Site: *entry.Site, Name: optionalTrimmed(entry.Name), BaseURL: baseURL,
			Username: strings.TrimSpace(*entry.Username), Password: password, Enabled: enabled,
			Timeout:      time.Duration(instanceTimeoutMs * float64(time.Millisecond)),
			PollInterval: time.Duration(pollSeconds * float64(time.Second)), CACertPath: caCertPath,
			InsecureSkipVerify: insecure, AllowHTTP: entry.AllowHTTP,
			OfflineAfter:   time.Duration(offlineMinutes * float64(time.Minute)),
			CPUWarnPercent: cpuWarnPercent, TemperatureWarnC: temperatureWarnC,
		})
		miniserverIDs[id] = true
	}
	return LoxoneConfig{Sites: sites, Miniservers: miniservers}, nil
}

func optionalTrimmed(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func validateLoxoneBaseURL(raw string, allowHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") {
		return fmt.Errorf("baseUrl must be an origin URL without credentials, path, query, or fragment")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && allowHTTP) {
		return fmt.Errorf("baseUrl must use HTTPS (HTTP requires allowHttp=true)")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("baseUrl must use a valid TCP port")
		}
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if ip := net.ParseIP(host); ip != nil && !loxonePrivateIP(ip) {
		return fmt.Errorf("baseUrl must use a private LAN address")
	}
	return nil
}

func loxonePrivateIP(ip net.IP) bool {
	return ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
}
