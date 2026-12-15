// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package uptimekuma polls the /metrics endpoint of Uptime Kuma, counts the
// monitors per state and publishes the counts to MQTT_TOPIC. It replaces
// backend/src/services/uptimeKumaTopstatus.js.
package uptimekuma

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// Limits of a request.
const (
	requestTimeout = 30 * time.Second
	maxBodyBytes   = 16 << 20
	publishTimeout = 10 * time.Second
	// MaxHistory is the number of results kept for the dashboard.
	MaxHistory = 100
)

// Metrics is the payload published to MQTT_TOPIC and sent to the
// dashboard, with the field names of the Node.js implementation.
type Metrics struct {
	Timestamp   string `json:"Timestamp"` // local time HH:MM:SS
	UP          int    `json:"UP"`
	DOWN        int    `json:"DOWN"`
	MAINTENANCE int    `json:"MAINTENANCE"`
	PENDING     int    `json:"PENDING"`
}

// HistoryEntry is a result of the history, with its full time.
type HistoryEntry struct {
	Metrics
	FullTimestamp string `json:"fullTimestamp"` // RFC 3339, UTC
}

// Publisher is the part of the MQTT client the poller uses.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	Connected() bool
}

// Options of the poller.
type Options struct {
	Config config.UptimeKumaConfig
	// Topic and QoS of the MQTT messages.
	Topic  string
	QoS    byte
	MQTT   Publisher
	Logger *logging.Logger
	// OnUpdate is called with every new result (e.g. for the WebSocket).
	OnUpdate func(Metrics)
	// Client and Now may be replaced in tests.
	Client *http.Client
	Now    func() time.Time
}

// Poller polls Uptime Kuma. Use New, then Run.
type Poller struct {
	o Options

	mu          sync.RWMutex
	latest      *Metrics
	history     []HistoryEntry
	lastSuccess time.Time
	lastError   string
}

// New returns a poller.
func New(o Options) *Poller {
	if o.Client == nil {
		o.Client = &http.Client{Timeout: requestTimeout}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Poller{o: o}
}

// Run polls at once and then PollInterval after the end of each poll,
// until ctx is cancelled.
func (p *Poller) Run(ctx context.Context) {
	p.o.Logger.Info("Uptime Kuma polling started", "interval", p.o.Config.PollInterval.String())
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			p.o.Logger.Info("Uptime Kuma polling stopped")
			return
		case <-timer.C:
			if err := p.Poll(ctx); err != nil && ctx.Err() == nil {
				p.o.Logger.Warn("Uptime Kuma poll failed", "error", err)
			}
			timer.Reset(p.o.Config.PollInterval)
		}
	}
}

// Poll fetches the metrics once, keeps the result and publishes it.
//
// Unlike the Node.js implementation, the result is kept and sent to the
// dashboard also while MQTT is disconnected; only the MQTT message is
// skipped then.
func (p *Poller) Poll(ctx context.Context) error {
	counts, err := p.fetch(ctx)
	if err != nil {
		p.mu.Lock()
		p.lastError = err.Error()
		p.mu.Unlock()
		return err
	}
	if counts.Unknown > 0 {
		p.o.Logger.Warn("Uptime Kuma monitors with unknown status ignored", "count", counts.Unknown)
	}

	now := p.o.Now()
	m := Metrics{
		Timestamp:   now.Format("15:04:05"),
		UP:          counts.Up,
		DOWN:        counts.Down,
		MAINTENANCE: counts.Maintenance,
		PENDING:     counts.Pending,
	}
	p.o.Logger.Info("Processed Uptime Kuma metrics",
		"up", m.UP, "down", m.DOWN, "maintenance", m.MAINTENANCE, "pending", m.PENDING)

	p.mu.Lock()
	p.latest = &m
	p.history = append(p.history, HistoryEntry{Metrics: m, FullTimestamp: now.UTC().Format(time.RFC3339Nano)})
	if len(p.history) > MaxHistory {
		p.history = append([]HistoryEntry(nil), p.history[len(p.history)-MaxHistory:]...)
	}
	p.lastSuccess = now
	p.lastError = ""
	p.mu.Unlock()

	if p.o.OnUpdate != nil {
		p.o.OnUpdate(m)
	}
	return p.publish(ctx, m)
}

func (p *Poller) fetch(ctx context.Context) (Counts, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.o.Config.URL, nil)
	if err != nil {
		return Counts{}, fmt.Errorf("invalid UPTIME_KUMA_URL: %w", err)
	}
	if p.o.Config.Username != "" || p.o.Config.Password != "" {
		req.SetBasicAuth(p.o.Config.Username, p.o.Config.Password)
	}
	req.Header.Set("Accept", "text/plain")

	start := p.o.Now()
	resp, err := p.o.Client.Do(req)
	if err != nil {
		return Counts{}, fmt.Errorf("Uptime Kuma request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return Counts{}, fmt.Errorf("Uptime Kuma answered HTTP %d", resp.StatusCode)
	}
	counts, err := ParseCounts(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return Counts{}, err
	}
	p.o.Logger.Debug("Uptime Kuma request completed", "duration", p.o.Now().Sub(start).String())
	return counts, nil
}

func (p *Poller) publish(ctx context.Context, m Metrics) error {
	if p.o.MQTT == nil || !p.o.MQTT.Connected() {
		p.o.Logger.Warn("Cannot publish Uptime Kuma metrics: MQTT not connected")
		return nil
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if err := p.o.MQTT.Publish(pctx, p.o.Topic, payload, p.o.QoS, false); err != nil {
		return fmt.Errorf("publishing Uptime Kuma metrics: %w", err)
	}
	p.o.Logger.Debug("Published Uptime Kuma metrics", "topic", p.o.Topic)
	return nil
}

// Latest returns the last result; ok is false before the first success.
func (p *Poller) Latest() (Metrics, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.latest == nil {
		return Metrics{}, false
	}
	return *p.latest, true
}

// History returns a copy of the last MaxHistory results, oldest first.
func (p *Poller) History() []HistoryEntry {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]HistoryEntry{}, p.history...)
}

// State is the poller's health: the time of the last successful poll and
// the error of the last poll, if it failed.
func (p *Poller) State() (lastSuccess time.Time, lastError string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.lastSuccess, p.lastError
}
