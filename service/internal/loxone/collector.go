// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

const (
	cpuPath         = "/jdev/sys/cpu"
	heapPath        = "/jdev/sys/heap"
	tasksPath       = "/jdev/sys/numtasks"
	temperaturePath = "/jdev/sys/temperature"
	firmwarePath    = "/jdev/cfg/version"
	projectPath     = "/jdev/sps/LoxAPPversion3"
	identityPath    = "/data/LoxAPP3.json"
	maxResponseSize = 8 << 20
	historyWindow   = 24 * time.Hour
)

var busPaths = []string{
	"/jdev/bus/receiveerrors",
	"/jdev/bus/frameerrors",
	"/jdev/bus/overruns",
	"/jdev/bus/parityerrors",
}

type endpointResult struct {
	value      any
	responseMs float64
	err        error
	status     int
}

// Collector polls one Miniserver. Each collector serializes its own polls.
type Collector struct {
	cfg    config.LoxoneMiniserver
	logger *logging.Logger
	client *http.Client
	now    func() time.Time

	mu                sync.RWMutex
	snapshot          Snapshot
	history           []HistoryPoint
	pollMu            sync.Mutex
	endpointMu        sync.Mutex
	disabledEndpoints map[string]time.Time
	busCounters       map[string]int64
	nextFirmware      time.Time
	nextProject       time.Time
	nextMessages      time.Time
	projectVersion    string
	messageCenterID   string
	rooms             map[string]string
	// startedAt is when the collector was created: until OfflineAfter has
	// passed, a Miniserver that never answered is a warning, not an error.
	startedAt time.Time
}

func NewCollector(cfg config.LoxoneMiniserver, logger *logging.Logger) (*Collector, error) {
	c := &Collector{
		cfg: cfg, logger: logger, now: time.Now, startedAt: time.Now(),
		disabledEndpoints: make(map[string]time.Time),
		busCounters:       make(map[string]int64),
		snapshot: Snapshot{
			ID: cfg.ID, SiteID: cfg.Site, Name: cfg.Name, Status: StatusUnreachable,
			Severity: SeverityWarning, Messages: []Message{}, CPUWarnPercent: cfg.CPUWarnPercent,
			TemperatureWarnC: cfg.TemperatureWarnC,
		},
	}
	if !cfg.Enabled {
		c.snapshot.Status, c.snapshot.Severity = StatusDisabled, SeverityInfo
		return c, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case cfg.InsecureSkipVerify:
		tlsConfig.InsecureSkipVerify = true
		if logger != nil {
			logger.Warn("Loxone TLS certificate verification is disabled (tlsInsecureSkipVerify / LOXONE_TLS_INSECURE)", "id", cfg.ID)
		}
	case cfg.CACertPath != "":
		pem, err := os.ReadFile(cfg.CACertPath)
		if err != nil {
			return nil, fmt.Errorf("Loxone miniserver %q: reading CA certificate: %w", cfg.ID, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("Loxone miniserver %q: no PEM certificate in %s", cfg.ID, cfg.CACertPath)
		}
		tlsConfig.RootCAs = pool
	}
	if strings.HasPrefix(strings.ToLower(cfg.BaseURL), "http://") && logger != nil {
		logger.Warn("Loxone HTTP enabled; Basic Auth credentials are sent without TLS", "id", cfg.ID)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = tlsConfig
	transport.DialContext = privateDialContext
	// One keep-alive connection per Miniserver: the requests of a poll run
	// one after the other and share the TLS session.
	transport.MaxConnsPerHost = 1
	transport.MaxIdleConnsPerHost = 1
	c.client = &http.Client{
		Transport:     transport,
		Timeout:       cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return c, nil
}

func privateDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, addr := range resolved {
			ips = append(ips, addr.IP)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("Loxone host has no IP addresses")
	}
	for _, ip := range ips {
		if !configPrivateIP(ip) {
			return nil, fmt.Errorf("Loxone host resolves to a non-private IP address")
		}
	}
	dialer := &net.Dialer{}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func configPrivateIP(ip net.IP) bool {
	return ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
}

func (c *Collector) Snapshot() Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snapshot := c.snapshot
	snapshot.Messages = append([]Message(nil), c.snapshot.Messages...)
	snapshot.Severity = c.severity(snapshot)
	return snapshot
}

func (c *Collector) History() []HistoryPoint {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return append([]HistoryPoint(nil), c.history...)
}

func (c *Collector) Run(ctx context.Context, onUpdate func()) {
	if !c.cfg.Enabled {
		return
	}
	defer c.client.CloseIdleConnections()
	for {
		if ctx.Err() != nil {
			return
		}
		c.Poll(ctx)
		if onUpdate != nil {
			onUpdate()
		}
		timer := time.NewTimer(c.cfg.PollInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
		}
	}
}

// Poll refreshes system values and any slower-changing identity and message data.
func (c *Collector) Poll(ctx context.Context) Snapshot {
	if !c.cfg.Enabled {
		return c.Snapshot()
	}
	c.pollMu.Lock()
	defer c.pollMu.Unlock()

	now := c.now()
	paths := []string{cpuPath, heapPath, tasksPath, temperaturePath}
	paths = append(paths, busPaths...)
	results := c.fetchPaths(ctx, paths, now)
	cpu, cpuErr := numericEndpoint(results[cpuPath])
	if cpuErr == nil && (cpu == nil || *cpu < 0 || *cpu > 100) {
		cpuErr = errors.New("invalid Loxone CPU percentage")
	}
	// The heap is shown when it can be read; its format is not documented,
	// so it does not decide whether the Miniserver is reachable.
	heapUsed, heapTotal, _ := heapEndpoint(results[heapPath])
	unauthorized := false
	for _, result := range results {
		if result.status == http.StatusUnauthorized || result.status == http.StatusForbidden {
			unauthorized = true
			break
		}
	}
	if unauthorized || cpuErr != nil {
		err := cpuErr
		if err == nil {
			err = errors.New("required system values unavailable")
		}
		if unauthorized {
			c.recordFailure(now, err, true, nil)
		} else {
			c.recordFailure(now, err, false, nil)
		}
		return c.Snapshot()
	}

	metrics := Metrics{CPUPercent: cpu, HeapUsedKB: heapUsed, HeapTotalKB: heapTotal}
	if heapUsed != nil && heapTotal != nil && *heapTotal > 0 {
		percent := *heapUsed / *heapTotal * 100
		if !math.IsNaN(percent) && !math.IsInf(percent, 0) {
			metrics.HeapPercent = &percent
		}
	}
	if value, err := numericResult(results[tasksPath]); err == nil {
		metrics.Tasks = value
	}
	if value, err := numericResult(results[temperaturePath]); err == nil {
		metrics.TemperatureC = value
	}
	var totalDelta int64
	deltaKnown := true
	for _, path := range busPaths {
		value, err := numericResult(results[path])
		if err != nil || value == nil || *value < 0 || *value != math.Trunc(*value) || *value > 1<<53 {
			deltaKnown = false
			continue
		}
		counter := int64(*value)
		if previous, ok := c.busCounters[path]; ok {
			if counter >= previous {
				totalDelta += counter - previous
			}
		} else {
			deltaKnown = false
		}
		c.busCounters[path] = counter
	}
	if deltaKnown {
		metrics.BusErrorsDelta = &totalDelta
	}

	responseMs := results[cpuPath].responseMs
	snapshot := c.Snapshot()
	snapshot.Status = StatusOnline
	snapshot.LastSuccess = timePointer(now)
	snapshot.LastError = nil
	snapshot.ResponseTimeMs = &responseMs
	snapshot.Metrics = metrics
	partialError := optionalFailure(results, paths)
	if partialError != "" {
		snapshot.LastError = &partialError
	}
	if err := c.refreshSlowData(ctx, now, &snapshot); err != nil && snapshot.LastError == nil {
		message := err.Error()
		snapshot.LastError = &message
	}
	snapshot.Severity = c.severity(snapshot)
	c.store(snapshot, HistoryPoint{
		Time: now.UTC().Format(time.RFC3339Nano), Reachable: true,
		CPUPercent: metrics.CPUPercent, HeapPercent: metrics.HeapPercent,
		TemperatureC: metrics.TemperatureC, BusErrorsDelta: metrics.BusErrorsDelta,
		ResponseTimeMs: snapshot.ResponseTimeMs,
	})
	return c.Snapshot()
}

// fetchPaths requests the paths one after the other over the keep-alive
// connection; a Miniserver handles few parallel connections.
func (c *Collector) fetchPaths(ctx context.Context, paths []string, now time.Time) map[string]endpointResult {
	results := make(map[string]endpointResult, len(paths))
	for _, path := range paths {
		c.endpointMu.Lock()
		until, disabled := c.disabledEndpoints[path]
		c.endpointMu.Unlock()
		if disabled && now.Before(until) {
			results[path] = endpointResult{
				err:    &apiError{status: http.StatusNotFound, err: errors.New("endpoint temporarily disabled after HTTP 400/404")},
				status: http.StatusNotFound,
			}
			continue
		}
		results[path] = c.requestValue(ctx, path)
		if ctx.Err() != nil {
			break
		}
	}
	return results
}

func (c *Collector) requestValue(ctx context.Context, path string) endpointResult {
	body, responseMs, status, err := c.request(ctx, path, maxResponseSize)
	result := endpointResult{responseMs: responseMs, status: status, err: err}
	if err != nil {
		return result
	}
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		result.err = fmt.Errorf("invalid Loxone response")
		return result
	}
	result.value, result.err = loxoneValue(decoded)
	var endpointErr *apiError
	if errors.As(result.err, &endpointErr) {
		result.status = endpointErr.status
		c.disableUnsupportedEndpoint(path, result.status, c.now())
	}
	return result
}

func (c *Collector) disableUnsupportedEndpoint(path string, status int, now time.Time) {
	if path == cpuPath || path == heapPath ||
		(status != http.StatusNotFound && status != http.StatusBadRequest) {
		return
	}
	c.endpointMu.Lock()
	c.disabledEndpoints[path] = now.Add(24 * time.Hour)
	c.endpointMu.Unlock()
}

func (c *Collector) request(ctx context.Context, path string, limit int64) ([]byte, float64, int, error) {
	now := c.now()
	c.endpointMu.Lock()
	until, disabled := c.disabledEndpoints[path]
	c.endpointMu.Unlock()
	if disabled && now.Before(until) {
		return nil, 0, http.StatusNotFound, &apiError{status: http.StatusNotFound, err: errors.New("endpoint temporarily disabled after HTTP 400/404")}
	}
	requestURL := strings.TrimRight(c.cfg.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, 0, 0, err
	}
	req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	started := time.Now()
	resp, err := c.client.Do(req)
	elapsed := float64(time.Since(started)) / float64(time.Millisecond)
	if err != nil {
		return nil, elapsed, 0, fmt.Errorf("request failed: %s", safeError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		c.disableUnsupportedEndpoint(path, resp.StatusCode, now)
		return nil, elapsed, resp.StatusCode, &apiError{status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, elapsed, resp.StatusCode, fmt.Errorf("reading response failed")
	}
	if int64(len(body)) > limit {
		return nil, elapsed, resp.StatusCode, fmt.Errorf("Loxone response exceeds size limit")
	}
	return body, elapsed, resp.StatusCode, nil
}

func safeError(err error) string {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.Error()
	}
	return err.Error()
}

func numericEndpoint(result endpointResult) (*float64, error) {
	if result.err != nil {
		return nil, result.err
	}
	value := numberValue(result.value)
	if value == nil {
		return nil, fmt.Errorf("invalid numeric Loxone value")
	}
	return value, nil
}

func numericResult(result endpointResult) (*float64, error) {
	return numericEndpoint(result)
}

func heapEndpoint(result endpointResult) (*float64, *float64, error) {
	if result.err != nil {
		return nil, nil, result.err
	}
	used, total := normalizeHeap(result.value)
	if used == nil || *used < 0 {
		return nil, nil, fmt.Errorf("invalid Loxone heap value")
	}
	if total != nil && (*total <= 0 || *used > *total) {
		return used, nil, nil
	}
	return used, total, nil
}

func optionalFailure(results map[string]endpointResult, paths []string) string {
	for _, path := range paths {
		if path == cpuPath {
			continue
		}
		if err := results[path].err; err != nil {
			var apiErr *apiError
			if errors.As(err, &apiErr) && (apiErr.status == http.StatusBadRequest || apiErr.status == http.StatusNotFound) {
				continue
			}
			return "Some Loxone values could not be read"
		}
	}
	return ""
}

func (c *Collector) recordFailure(now time.Time, err error, unauthorized bool, optional *string) {
	message := "Loxone poll failed"
	if err != nil {
		if unauthorized {
			message = "Loxone authentication rejected (HTTP 401/403)"
		} else {
			message += ": " + safeError(err)
		}
	}
	c.mu.Lock()
	if unauthorized {
		c.snapshot.Status = StatusUnauthorized
	} else {
		c.snapshot.Status = StatusUnreachable
	}
	status := c.snapshot.Status
	c.snapshot.LastError = &message
	if optional != nil {
		c.snapshot.LastError = optional
	}
	c.snapshot.Severity = c.severity(c.snapshot)
	point := HistoryPoint{Time: now.UTC().Format(time.RFC3339Nano), Reachable: false}
	c.appendHistoryLocked(point, now)
	c.mu.Unlock()
	if c.logger != nil {
		c.logger.Warn("Loxone poll failed", "id", c.cfg.ID, "status", status, "message", message)
	}
}

func (c *Collector) refreshSlowData(ctx context.Context, now time.Time, snapshot *Snapshot) error {
	var firstErr error
	if c.nextFirmware.IsZero() || !now.Before(c.nextFirmware) {
		result := c.requestValue(ctx, firmwarePath)
		if result.err != nil {
			c.nextFirmware = now.Add(time.Hour)
			if unsupportedEndpoint(result.err) {
				c.nextFirmware = now.Add(24 * time.Hour)
			} else {
				firstErr = fmt.Errorf("firmware information unavailable")
			}
		} else {
			if value := stringEndpoint(result.value); value != "" {
				snapshot.Identity.Firmware = &value
			}
			c.nextFirmware = now.Add(time.Hour)
		}
	}
	if c.nextProject.IsZero() || !now.Before(c.nextProject) {
		result := c.requestValue(ctx, projectPath)
		if result.err != nil {
			c.nextProject = now.Add(5 * time.Minute)
			if unsupportedEndpoint(result.err) {
				c.nextProject = now.Add(24 * time.Hour)
			} else if firstErr == nil {
				firstErr = fmt.Errorf("project version unavailable")
			}
			if snapshot.Identity.SerialNumber == nil {
				if err := c.refreshIdentity(ctx, snapshot); err != nil && firstErr == nil && !unsupportedEndpoint(err) {
					firstErr = err
				}
			}
		} else {
			version := stringEndpoint(result.value)
			changed := c.projectVersion != "" && version != "" && version != c.projectVersion
			if version != "" {
				c.projectVersion = version
				snapshot.Identity.ProjectVersion = &version
			}
			c.nextProject = now.Add(5 * time.Minute)
			if changed || snapshot.Identity.SerialNumber == nil {
				if err := c.refreshIdentity(ctx, snapshot); err != nil && firstErr == nil && !unsupportedEndpoint(err) {
					firstErr = err
				}
			}
		}
	}
	if c.nextMessages.IsZero() || !now.Before(c.nextMessages) {
		if c.messageCenterID != "" {
			result := c.requestValue(ctx, "/jdev/sps/io/"+url.PathEscape(c.messageCenterID)+"/getEntries/2")
			if result.err != nil {
				if unsupportedEndpoint(result.err) {
					// requestValue disabled the endpoint for 24 h
					snapshot.Messages = []Message{}
					snapshot.HasMessageCenter = false
				} else if firstErr == nil {
					firstErr = fmt.Errorf("Message Center unavailable")
				}
			} else {
				messages, err := normalizeMessages(result.value, c.rooms)
				if err != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("invalid Message Center response")
					}
				} else {
					sort.SliceStable(messages, func(i, j int) bool { return messages[i].Severity > messages[j].Severity })
					snapshot.Messages = messages
					snapshot.HasMessageCenter = true
				}
			}
		} else {
			snapshot.Messages = []Message{}
			snapshot.HasMessageCenter = false
		}
		c.nextMessages = now.Add(5 * time.Minute)
	}
	return firstErr
}

func (c *Collector) refreshIdentity(ctx context.Context, snapshot *Snapshot) error {
	body, _, _, err := c.request(ctx, identityPath, maxResponseSize)
	if err != nil {
		return fmt.Errorf("LoxAPP3.json unavailable: %w", err)
	}
	info, err := decodeStructure(bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid LoxAPP3.json")
	}
	identity, messageCenterID := info.Identity, info.MessageCenterID
	c.rooms = info.Rooms
	identity.Firmware = snapshot.Identity.Firmware
	identity.ProjectVersion = snapshot.Identity.ProjectVersion
	snapshot.Identity = identity
	if c.cfg.Name == "" && identity.MiniserverName != nil {
		snapshot.Name = *identity.MiniserverName
	}
	c.messageCenterID = messageCenterID
	snapshot.MessageCenterKnown = true
	return nil
}

func unsupportedEndpoint(err error) bool {
	var endpointErr *apiError
	return errors.As(err, &endpointErr) &&
		(endpointErr.status == http.StatusBadRequest || endpointErr.status == http.StatusNotFound)
}

func stringEndpoint(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case map[string]any:
		for _, key := range []string{"version", "projectVersion", "value"} {
			if nested, ok := v[key]; ok {
				if value := stringEndpoint(nested); value != "" {
					return value
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func (c *Collector) store(snapshot Snapshot, point HistoryPoint) {
	c.mu.Lock()
	c.snapshot = snapshot
	c.appendHistoryLocked(point, c.now())
	c.mu.Unlock()
}

func (c *Collector) appendHistoryLocked(point HistoryPoint, now time.Time) {
	c.history = append(c.history, point)
	cutoff := now.Add(-historyWindow)
	first := 0
	for first < len(c.history) {
		stamp, err := time.Parse(time.RFC3339Nano, c.history[first].Time)
		if err != nil || !stamp.Before(cutoff) {
			break
		}
		first++
	}
	if first > 0 {
		c.history = append([]HistoryPoint(nil), c.history[first:]...)
	}
}

// severity is the traffic light of a Miniserver (design, chapter 5.1).
func (c *Collector) severity(snapshot Snapshot) string {
	if snapshot.Status == StatusDisabled {
		return SeverityInfo
	}
	if snapshot.Status == StatusUnauthorized {
		return SeverityError
	}
	now := c.now()
	// No successful poll for longer than OfflineAfter is an error; since the
	// start counts when there was none yet.
	lastContact := c.startedAt
	if snapshot.LastSuccess != nil {
		if timestamp, err := time.Parse(time.RFC3339Nano, *snapshot.LastSuccess); err == nil {
			lastContact = timestamp
		}
	}
	if now.Sub(lastContact) > c.cfg.OfflineAfter {
		return SeverityError
	}
	if snapshot.Status != StatusOnline {
		return SeverityWarning
	}
	maxSeverity := -1
	for _, message := range snapshot.Messages {
		if message.Severity > maxSeverity {
			maxSeverity = message.Severity
		}
	}
	if maxSeverity >= 3 {
		return SeverityError
	}
	if maxSeverity == 2 ||
		snapshot.Metrics.CPUPercent != nil && *snapshot.Metrics.CPUPercent > c.cfg.CPUWarnPercent ||
		snapshot.Metrics.TemperatureC != nil && *snapshot.Metrics.TemperatureC > c.cfg.TemperatureWarnC ||
		snapshot.Metrics.BusErrorsDelta != nil && *snapshot.Metrics.BusErrorsDelta > 0 ||
		snapshot.LastError != nil {
		return SeverityWarning
	}
	if maxSeverity >= 0 {
		return SeverityInfo
	}
	return SeverityOK
}

// Monitor manages independent Miniserver collectors.
type Source interface {
	Snapshot() Snapshot
	History() []HistoryPoint
}

type Monitor struct {
	sources    []Source
	collectors []*Collector
	sites      []siteConfig
	enabled    bool
}

func NewMonitor(cfg config.LoxoneConfig, logger *logging.Logger) (*Monitor, error) {
	m := &Monitor{enabled: len(cfg.Miniservers) > 0}
	for _, site := range cfg.Sites {
		m.sites = append(m.sites, siteConfig{ID: site.ID, Name: site.Name})
	}
	for _, instance := range cfg.Miniservers {
		collector, err := NewCollector(instance, logger)
		if err != nil {
			return nil, err
		}
		m.collectors = append(m.collectors, collector)
		m.sources = append(m.sources, collector)
	}
	return m, nil
}

func (m *Monitor) Enabled() bool { return m.enabled }

func (m *Monitor) Snapshots() []Snapshot {
	out := make([]Snapshot, 0, len(m.sources))
	for _, source := range m.sources {
		out = append(out, source.Snapshot())
	}
	return out
}

func (m *Monitor) Sites() []Site {
	return buildSites(m.sites, m.Snapshots())
}

func (m *Monitor) History(id string) ([]HistoryPoint, bool) {
	for _, collector := range m.collectors {
		if collector.cfg.ID == id {
			return collector.History(), true
		}
	}
	return nil, false
}

func (m *Monitor) Run(ctx context.Context, onUpdate func([]Site)) {
	var wg sync.WaitGroup
	for _, collector := range m.collectors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			collector.Run(ctx, func() {
				if onUpdate != nil {
					onUpdate(m.Sites())
				}
			})
		}()
	}
	wg.Wait()
}

func timePointer(t time.Time) *string {
	value := t.UTC().Format(time.RFC3339Nano)
	return &value
}
