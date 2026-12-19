// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package pfsense polls pfSense firewalls through the pfSense REST API
// package (v2): system metrics (/api/v2/status/system) and installed
// packages with available updates (/api/v2/system/packages), each with its
// own status, so a failing package check does not hide the metrics. It
// replaces backend/src/services/pfsenseCollector.js; the snapshot keeps its
// JSON field names.
package pfsense

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// API paths of the pfSense REST API package.
const (
	SystemPath   = "/api/v2/status/system"
	PackagesPath = "/api/v2/system/packages"

	maxBodyBytes = 4 << 20
)

// States of a check.
const (
	StatusOnline      = "online"
	StatusUnavailable = "unavailable"
	StatusDisabled    = "disabled"
)

const disabledMessage = "pfSense integration is disabled"

// PackageUpdates is the state of the package check. Data is the last
// successful result and stays when a later check fails (then Status is
// unavailable and the dashboard marks the data as stale).
type PackageUpdates struct {
	Status      string       `json:"status"`
	LastSuccess *string      `json:"lastSuccess"`
	LastError   *string      `json:"lastError"`
	Data        *PackageData `json:"data"`
}

// Snapshot is the state of one firewall. Its pointers are never modified
// after they are stored, so a snapshot can be shared without copying.
type Snapshot struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Hostname       *string        `json:"hostname"`
	Enabled        bool           `json:"enabled"`
	Status         string         `json:"status"`
	LastSuccess    *string        `json:"lastSuccess"`
	LastError      *string        `json:"lastError"`
	Metrics        *Metrics       `json:"metrics"`
	PackageUpdates PackageUpdates `json:"packageUpdates"`
}

// Collector polls one firewall.
type Collector struct {
	cfg    config.PfsenseInstance
	logger *logging.Logger
	client *http.Client
	now    func() time.Time

	mu       sync.RWMutex
	snapshot Snapshot
	pollMu   sync.Mutex // one poll at a time
}

// NewCollector returns the collector of an instance. It fails when the CA
// certificate cannot be read, as the Node.js implementation did at start.
func NewCollector(cfg config.PfsenseInstance, logger *logging.Logger) (*Collector, error) {
	c := &Collector{cfg: cfg, logger: logger, now: time.Now}
	c.snapshot = Snapshot{
		ID:       cfg.ID,
		Name:     cfg.Name,
		Hostname: hostname(cfg.BaseURL),
		Enabled:  cfg.Enabled,
		Status:   StatusUnavailable,
		PackageUpdates: PackageUpdates{
			Status: StatusUnavailable,
		},
	}
	if !cfg.Enabled {
		msg := disabledMessage
		c.snapshot.Status, c.snapshot.LastError = StatusDisabled, &msg
		c.snapshot.PackageUpdates.Status, c.snapshot.PackageUpdates.LastError = StatusDisabled, &msg
		return c, nil
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case cfg.InsecureSkipVerify:
		tlsConfig.InsecureSkipVerify = true
		logger.Warn("pfSense TLS certificate verification is disabled (tlsInsecureSkipVerify / PFSENSE_TLS_INSECURE)",
			"id", cfg.ID)
	case cfg.CACertPath != "":
		pem, err := os.ReadFile(cfg.CACertPath)
		if err != nil {
			return nil, fmt.Errorf("pfSense instance %q: reading CA certificate: %w", cfg.ID, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("pfSense instance %q: no PEM certificate in %s", cfg.ID, cfg.CACertPath)
		}
		tlsConfig.RootCAs = pool
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	c.client = &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout,
		// No redirects, as Node.js (maxRedirects: 0): a redirect answers
		// with its HTTP status.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return c, nil
}

func hostname(baseURL string) *string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return nil
	}
	return &u.Host
}

// Snapshot returns the current state.
func (c *Collector) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.snapshot
}

// Run polls at once and then PollInterval after the end of each poll until
// ctx ends; onUpdate is called after every poll. A disabled instance
// returns at once.
func (c *Collector) Run(ctx context.Context, onUpdate func()) {
	if !c.cfg.Enabled {
		return
	}
	defer c.client.CloseIdleConnections()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			c.Poll(ctx)
			if ctx.Err() != nil {
				return
			}
			if onUpdate != nil {
				onUpdate()
			}
			timer.Reset(c.cfg.PollInterval)
		}
	}
}

// Poll queries metrics and packages concurrently and returns the new state.
func (c *Collector) Poll(ctx context.Context) Snapshot {
	if !c.cfg.Enabled {
		return c.Snapshot()
	}
	c.pollMu.Lock()
	defer c.pollMu.Unlock()

	if msg := c.configProblem(); msg != "" {
		c.recordFailure(msg, nil)
		c.recordPackageFailure(msg, nil)
		return c.Snapshot()
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		body, details, err := c.get(ctx, SystemPath)
		var m *Metrics
		if err == nil {
			m, err = normalizeMetrics(body)
		}
		if err != nil {
			c.recordFailure(failureMessage(err), details)
			return
		}
		now := isoTime(c.now())
		c.mu.Lock()
		c.snapshot.Status, c.snapshot.LastSuccess, c.snapshot.LastError, c.snapshot.Metrics = StatusOnline, &now, nil, m
		c.mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		body, details, err := c.get(ctx, PackagesPath)
		var data *PackageData
		if err == nil {
			data, err = normalizePackages(body, c.now())
		}
		if err != nil {
			c.recordPackageFailure(failureMessage(err), details)
			return
		}
		c.mu.Lock()
		c.snapshot.PackageUpdates = PackageUpdates{Status: StatusOnline, LastSuccess: &data.Timestamp, Data: data}
		c.mu.Unlock()
	}()
	wg.Wait()
	return c.Snapshot()
}

// configProblem checks what the Node.js implementation checked before a
// request: base URL and API key present, HTTPS without credentials, query
// or fragment.
func (c *Collector) configProblem() string {
	var missing []string
	if c.cfg.BaseURL == "" {
		missing = append(missing, "base URL")
	}
	if c.cfg.APIKey == "" {
		missing = append(missing, "API key")
	}
	if len(missing) > 0 {
		return fmt.Sprintf("Missing pfSense %s for instance %q", strings.Join(missing, " and "), c.cfg.ID)
	}
	u, err := url.Parse(c.cfg.BaseURL)
	if err != nil || u.Host == "" {
		return "Invalid pfSense base URL"
	}
	if u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "pfSense base URL must use HTTPS without credentials, query, or fragment"
	}
	return ""
}

// requestError is a failed request with the details for the log.
type requestError struct {
	status int
	err    error
}

func (e *requestError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("HTTP %d", e.status)
}

func (e *requestError) Unwrap() error { return e.err }

// get requests a path and decodes the JSON body. details describe the
// request and response for the log, with the API key redacted.
func (c *Collector) get(ctx context.Context, path string) (any, map[string]any, error) {
	requestURL := strings.TrimRight(c.cfg.BaseURL, "/") + path
	details := map[string]any{
		"request": map[string]any{
			"method":    http.MethodGet,
			"url":       safeURL(requestURL),
			"headers":   map[string]string{"X-API-Key": "[REDACTED]"},
			"timeoutMs": c.cfg.Timeout.Milliseconds(),
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, details, &requestError{err: err}
	}
	// No Accept header: pfSense rejected the one axios sent; curl and Go
	// send none.
	req.Header.Set("X-API-Key", c.cfg.APIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		details["error"] = map[string]any{"message": sanitize(err.Error(), c.cfg.APIKey, 0)}
		return nil, details, &requestError{err: err}
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))

	var body any
	decodeErr := json.Unmarshal(raw, &body)
	if decodeErr != nil {
		body = string(raw)
	}
	details["response"] = map[string]any{
		"status":  resp.StatusCode,
		"headers": sanitize(headerMap(resp.Header), c.cfg.APIKey, 0),
		"body":    sanitize(body, c.cfg.APIKey, 0),
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, details, &requestError{status: resp.StatusCode}
	}
	if readErr != nil {
		return nil, details, &requestError{err: readErr}
	}
	if decodeErr != nil {
		return nil, details, invalid("Invalid pfSense API response")
	}
	return body, details, nil
}

func headerMap(h http.Header) map[string]any {
	m := make(map[string]any, len(h))
	for k, v := range h {
		m[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return m
}

func safeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[invalid URL]"
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
	return u.String()
}

func (c *Collector) recordFailure(msg string, details map[string]any) {
	c.mu.Lock()
	c.snapshot.Status, c.snapshot.LastError = StatusUnavailable, &msg
	c.mu.Unlock()
	c.logger.Warn("pfSense poll failed", "id", c.cfg.ID, "message", msg, "details", details)
}

func (c *Collector) recordPackageFailure(msg string, details map[string]any) {
	c.mu.Lock()
	c.snapshot.PackageUpdates.Status, c.snapshot.PackageUpdates.LastError = StatusUnavailable, &msg
	c.mu.Unlock()
	c.logger.Warn("pfSense package poll failed", "id", c.cfg.ID, "message", msg, "details", details)
}

// Monitor polls all configured instances.
type Monitor struct {
	collectors []*Collector
	instances  int
}

// NewMonitor creates the collectors of all instances.
func NewMonitor(cfg config.PfsenseConfig, logger *logging.Logger) (*Monitor, error) {
	m := &Monitor{instances: len(cfg.Instances)}
	for _, inst := range cfg.Instances {
		c, err := NewCollector(inst, logger)
		if err != nil {
			return nil, err
		}
		m.collectors = append(m.collectors, c)
	}
	return m, nil
}

// Enabled reports whether instances are configured (enabled or not).
func (m *Monitor) Enabled() bool { return m.instances > 0 }

// Snapshots returns the state of every instance in configuration order.
func (m *Monitor) Snapshots() []Snapshot {
	out := make([]Snapshot, 0, len(m.collectors))
	for _, c := range m.collectors {
		out = append(out, c.Snapshot())
	}
	return out
}

// Run polls every instance until ctx ends; onUpdate receives all snapshots
// after each poll of any instance.
func (m *Monitor) Run(ctx context.Context, onUpdate func([]Snapshot)) {
	var wg sync.WaitGroup
	for _, c := range m.collectors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Run(ctx, func() {
				if onUpdate != nil {
					onUpdate(m.Snapshots())
				}
			})
		}()
	}
	wg.Wait()
}
