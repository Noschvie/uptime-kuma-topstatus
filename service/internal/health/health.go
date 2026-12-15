// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package health builds the report of GET /api/health. Components (MQTT,
// Tasmota monitor, pollers) register a check; the report is healthy when the
// service has finished starting and every check is ready. The JSON shape
// keeps the fields of the Node.js implementation (status, timestamp,
// services) and adds version and uptime.
package health

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Status values of the report and of a single service.
const (
	StatusOK       = "ok"
	StatusStarting = "starting"
	StatusFail     = "fail"

	ServiceReady    = "ready"
	ServiceNotReady = "not_ready"
)

// CheckFunc reports whether a component is ready. Details are added to the
// report next to the component's status, e.g. {"mqttConnected": true}.
type CheckFunc func() (ready bool, details map[string]any)

// Report is the body of GET /api/health.
type Report struct {
	Status        string         `json:"status"`
	Timestamp     string         `json:"timestamp"`
	Version       string         `json:"version"`
	UptimeSeconds int64          `json:"uptimeSeconds"`
	Services      map[string]any `json:"services"`
}

// Healthy reports whether the HTTP status is 200 (else 503).
func (r Report) Healthy() bool {
	return r.Status == StatusOK
}

type check struct {
	name string
	fn   CheckFunc
}

// Checker collects the checks of all components.
type Checker struct {
	version string
	start   time.Time
	now     func() time.Time
	ready   atomic.Bool

	mu     sync.RWMutex
	checks []check
}

// NewChecker returns a checker that reports "starting" until SetReady.
func NewChecker(version string) *Checker {
	return &Checker{version: version, start: time.Now(), now: time.Now}
}

// Register adds the check of a component. Registering a name again
// replaces its check.
func (c *Checker) Register(name string, fn CheckFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.checks {
		if c.checks[i].name == name {
			c.checks[i].fn = fn
			return
		}
	}
	c.checks = append(c.checks, check{name: name, fn: fn})
	sort.Slice(c.checks, func(i, j int) bool { return c.checks[i].name < c.checks[j].name })
}

// SetReady marks the end of the start (all components started).
func (c *Checker) SetReady() {
	c.ready.Store(true)
}

// Report evaluates all checks.
func (c *Checker) Report() Report {
	now := c.now()
	report := Report{
		Status:        StatusOK,
		Timestamp:     now.UTC().Format(time.RFC3339Nano),
		Version:       c.version,
		UptimeSeconds: int64(now.Sub(c.start).Seconds()),
		Services:      map[string]any{},
	}

	c.mu.RLock()
	checks := append([]check(nil), c.checks...)
	c.mu.RUnlock()

	for _, ch := range checks {
		ready, details := ch.fn()
		if ready {
			report.Services[ch.name] = ServiceReady
		} else {
			report.Services[ch.name] = ServiceNotReady
			report.Status = StatusFail
		}
		for k, v := range details {
			report.Services[k] = v
		}
	}

	if !c.ready.Load() {
		report.Status = StatusStarting
	}
	return report
}
