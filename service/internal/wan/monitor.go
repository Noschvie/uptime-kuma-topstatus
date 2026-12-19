// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package wan monitors the public IPv4 address and the Dynamic DNS record
// (#3): it polls the WAN address reported by pfSense, the public address
// seen by an external service and the A record of the DDNS hostname,
// detects public IP changes, tracks whether and when the record follows
// and keeps the history in a state file. It is read-only: it never
// triggers a DDNS update or changes the firewall.
package wan

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// Synchronization states.
const (
	SyncUnknown      = "unknown"      // nothing verified yet
	SyncSynchronized = "synchronized" // DNS record matches the public IP
	SyncPending      = "pending"      // mismatch within DDNS_SYNC_TIMEOUT
	SyncDelayed      = "delayed"      // mismatch beyond DDNS_SYNC_TIMEOUT
	SyncFailed       = "failed"       // public IP or DNS lookup failed: not verifiable
)

// States of a source.
const (
	SourceUnknown     = "unknown"
	SourceOnline      = "online"
	SourceUnavailable = "unavailable"
	SourceDisabled    = "disabled"
)

// Results of a sync record.
const (
	ResultPending      = "pending"
	ResultSynchronized = "synchronized"
	// ResultSuperseded: the public IP changed again before the record
	// followed.
	ResultSuperseded = "superseded"
)

// Triggers of a sync record.
const (
	TriggerIPChange = "ip_change" // the public IP changed
	TriggerMismatch = "mismatch"  // a mismatch without an observed change (e.g. at the first start)
)

// Event types.
const (
	EventPublicIPChanged   = "public_ip_changed"
	EventWANIPChanged      = "wan_ip_changed"
	EventDNSIPChanged      = "dns_ip_changed"
	EventSyncCompleted     = "sync_completed"
	EventSyncDelayed       = "sync_delayed"
	EventSourceUnavailable = "source_unavailable"
	EventSourceRecovered   = "source_recovered"
)

// Source names in events.
const (
	SourcePfsense = "pfsense_wan"
	SourcePublic  = "public_ip"
	SourceDNS     = "dns"
)

// pendingInterval is the polling interval while a synchronization is
// pending, so its duration is measured more finely than every 5 minutes.
const pendingInterval = time.Minute

// Source is the state of one of the three addresses. IP is the last valid
// value: a failed request does not overwrite it.
type Source struct {
	Status      string   `json:"status"`
	IP          *string  `json:"ip"`
	Addresses   []string `json:"addresses,omitempty"` // DNS: all A records
	Server      string   `json:"server,omitempty"`    // DNS: the name server that answered
	LastSuccess *string  `json:"lastSuccess"`
	LastError   *string  `json:"lastError"`
	LastChange  *string  `json:"lastChange"`
}

// SyncRecord is one synchronization: from the detection of a public IP
// change (or of a mismatch) until the DNS record shows the new address.
type SyncRecord struct {
	ID              int64    `json:"id"`
	Trigger         string   `json:"trigger"`
	DetectedAt      string   `json:"detectedAt"`
	PreviousIP      *string  `json:"previousIp"`
	NewIP           string   `json:"newIp"`
	Result          string   `json:"result"`
	Delayed         bool     `json:"delayed"` // exceeded DDNS_SYNC_TIMEOUT
	SyncedAt        *string  `json:"syncedAt"`
	DurationSeconds *float64 `json:"durationSeconds"`
}

// Event is an entry of the history (and later a notification).
type Event struct {
	ID              int64    `json:"id"`
	Time            string   `json:"time"`
	Type            string   `json:"type"`
	Source          string   `json:"source,omitempty"`
	Message         string   `json:"message"`
	PreviousIP      *string  `json:"previousIp,omitempty"`
	NewIP           *string  `json:"newIp,omitempty"`
	RecordID        int64    `json:"recordId,omitempty"`
	DurationSeconds *float64 `json:"durationSeconds,omitempty"`
}

// Status is the current state for the API, the WebSocket and the GUI.
type Status struct {
	Enabled            bool        `json:"enabled"`
	Hostname           string      `json:"hostname"`
	Interface          string      `json:"interface"`
	PfsenseInstance    string      `json:"pfsenseInstance"`
	IntervalSeconds    int         `json:"intervalSeconds"`
	SyncTimeoutSeconds int         `json:"syncTimeoutSeconds"`
	CheckedAt          *string     `json:"checkedAt"`
	Sync               string      `json:"sync"`
	SyncMessage        string      `json:"syncMessage"`
	SyncSince          *string     `json:"syncSince"`
	PfsenseWAN         Source      `json:"pfsenseWan"`
	PublicIP           Source      `json:"publicIp"`
	DNS                Source      `json:"dns"`
	Current            *SyncRecord `json:"current"`    // the pending synchronization
	LastChange         *SyncRecord `json:"lastChange"` // the last public IP change
	LastSync           *SyncRecord `json:"lastSync"`   // the last completed synchronization
}

// History is the stored history, newest first.
type History struct {
	Records []SyncRecord `json:"syncRecords"`
	Events  []Event      `json:"events"`
}

// WANSource reads the WAN address from pfSense.
type WANSource interface {
	InterfaceIPv4(ctx context.Context, iface string) (string, error)
}

// PublicSource returns the public IPv4 address.
type PublicSource interface {
	PublicIPv4(ctx context.Context) (string, error)
}

// DNSSource resolves the DDNS hostname.
type DNSSource interface {
	LookupIPv4(ctx context.Context) (DNSResult, error)
}

// Options of the monitor.
type Options struct {
	Config config.WANConfig
	Logger *logging.Logger
	// Pfsense is nil when no instance is configured (WAN_PFSENSE_INSTANCE).
	Pfsense WANSource
	// Public and DNS default to api.ipify.org and the DNS lookup.
	Public PublicSource
	DNS    DNSSource
	// OnUpdate is called with the status after every poll.
	OnUpdate func(Status)
	// OnEvent is called with every new event (notifications).
	OnEvent func(Event)
	Now     func() time.Time
}

// Monitor polls the three addresses. Use New, then Run.
type Monitor struct {
	o Options

	pollMu sync.Mutex // one poll at a time
	mu     sync.RWMutex
	state  persisted
	// checkedAt and syncMessage are not persisted.
	checkedAt   *string
	syncMessage string
}

// New returns a monitor with the history of the state file.
func New(o Options) *Monitor {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Config.Enabled {
		if o.Public == nil {
			o.Public = NewPublicIPFetcher(o.Config.PublicIPURL)
		}
		if o.DNS == nil {
			o.DNS = NewDNSLookup(o.Config.Hostname, o.Config.DNSServer)
		}
	}
	m := &Monitor{o: o}
	m.state = persisted{
		Version: stateVersion, Hostname: o.Config.Hostname, NextID: 1,
		Pfsense: Source{Status: SourceUnknown}, Public: Source{Status: SourceUnknown}, DNS: Source{Status: SourceUnknown},
		Sync: SyncUnknown, Records: []SyncRecord{}, Events: []Event{},
	}
	if o.Pfsense == nil {
		m.state.Pfsense.Status = SourceDisabled
	}
	if !o.Config.Enabled {
		return m
	}

	p, err := loadState(o.Config.StateFile)
	switch {
	case err != nil:
		o.Logger.Warn("WAN monitor starts without history", "error", err)
	case p == nil:
		o.Logger.Info("WAN monitor starts without history (no state file yet)", "file", o.Config.StateFile)
	case p.Hostname != o.Config.Hostname:
		// Another hostname: the history (and the pending record) do not
		// apply, the last public IP still does.
		o.Logger.Info("DDNS hostname changed, WAN history kept but synchronization restarted",
			"previous", p.Hostname, "hostname", o.Config.Hostname)
		m.restore(p)
		m.state.DNS = Source{Status: SourceUnknown}
		m.state.Sync, m.state.SyncSince = SyncUnknown, nil
		for i := range m.state.Records {
			if m.state.Records[i].Result == ResultPending {
				m.state.Records[i].Result = ResultSuperseded
			}
		}
	default:
		m.restore(p)
		o.Logger.Info("WAN monitor history loaded", "records", len(p.Records), "events", len(p.Events))
	}
	return m
}

func (m *Monitor) restore(p *persisted) {
	pfStatus := m.state.Pfsense.Status
	m.state = *p
	m.state.Version, m.state.Hostname = stateVersion, m.o.Config.Hostname
	if m.state.NextID < 1 {
		m.state.NextID = 1
	}
	if m.state.Records == nil {
		m.state.Records = []SyncRecord{}
	}
	if m.state.Events == nil {
		m.state.Events = []Event{}
	}
	if pfStatus == SourceDisabled {
		m.state.Pfsense = Source{Status: SourceDisabled}
	}
}

// Enabled reports whether the monitor runs (DDNS_HOSTNAME set).
func (m *Monitor) Enabled() bool { return m.o.Config.Enabled }

// Run polls at once and then every WAN_MONITOR_INTERVAL (every minute while
// a synchronization is pending) until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	if !m.o.Config.Enabled {
		return
	}
	m.o.Logger.Info("WAN monitoring started", "hostname", m.o.Config.Hostname,
		"interval", m.o.Config.Interval.String(), "syncTimeout", m.o.Config.SyncTimeout.String())
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			m.o.Logger.Info("WAN monitoring stopped")
			return
		case <-timer.C:
			status := m.Poll(ctx)
			if ctx.Err() != nil {
				return
			}
			timer.Reset(m.nextInterval(status))
		}
	}
}

func (m *Monitor) nextInterval(s Status) time.Duration {
	if (s.Sync == SyncPending || s.Sync == SyncDelayed) && m.o.Config.Interval > pendingInterval {
		return pendingInterval
	}
	return m.o.Config.Interval
}

// observation is the result of the three requests of a poll.
type observation struct {
	wanIP, publicIP string
	dns             DNSResult
	wanErr, pubErr  error
	dnsErr          error
}

// Poll collects the three addresses once, updates the state, stores it and
// returns the new status.
func (m *Monitor) Poll(ctx context.Context) Status {
	if !m.o.Config.Enabled {
		return m.Status()
	}
	m.pollMu.Lock()
	defer m.pollMu.Unlock()

	var obs observation
	var wg sync.WaitGroup
	if m.o.Pfsense != nil {
		wg.Go(func() { obs.wanIP, obs.wanErr = m.o.Pfsense.InterfaceIPv4(ctx, m.o.Config.Interface) })
	}
	wg.Go(func() { obs.publicIP, obs.pubErr = m.o.Public.PublicIPv4(ctx) })
	wg.Go(func() { obs.dns, obs.dnsErr = m.o.DNS.LookupIPv4(ctx) })
	wg.Wait()
	if ctx.Err() != nil {
		// Shutdown: a cancelled request is no observation.
		return m.Status()
	}

	m.mu.Lock()
	events := m.apply(obs, m.o.Now())
	snapshot := m.state
	snapshot.Records = slices.Clone(m.state.Records)
	snapshot.Events = slices.Clone(m.state.Events)
	m.mu.Unlock()

	if err := saveState(m.o.Config.StateFile, &snapshot); err != nil {
		m.o.Logger.Warn("saving the WAN state failed", "error", err)
	}
	for _, e := range events {
		m.o.Logger.Info("WAN event", "type", e.Type, "message", e.Message)
		if m.o.OnEvent != nil {
			m.o.OnEvent(e)
		}
	}
	status := m.Status()
	if m.o.OnUpdate != nil {
		m.o.OnUpdate(status)
	}
	return status
}

// apply updates the state with an observation (m.mu held) and returns the
// new events.
func (m *Monitor) apply(obs observation, now time.Time) []Event {
	ts := isoTime(now)
	var events []Event
	add := func(e Event) {
		e.ID, e.Time = m.nextID(), ts
		events = append(events, e)
	}

	// pfSense WAN address: informational, it does not affect the sync.
	if m.o.Pfsense != nil {
		m.updateSource(&m.state.Pfsense, SourcePfsense, "pfSense WAN address", obs.wanIP, nil, "", obs.wanErr, ts, add,
			func(prev *string, ip string) {
				if prev == nil {
					return
				}
				add(Event{Type: EventWANIPChanged, Source: SourcePfsense, PreviousIP: prev, NewIP: &ip,
					Message: fmt.Sprintf("pfSense WAN address changed from %s to %s", *prev, ip)})
			})
	}

	// Public IP: a change opens a sync record.
	m.updateSource(&m.state.Public, SourcePublic, "Public IP", obs.publicIP, nil, "", obs.pubErr, ts, add,
		func(prev *string, ip string) {
			if prev == nil {
				return // first value ever: no change
			}
			add(Event{Type: EventPublicIPChanged, Source: SourcePublic, PreviousIP: prev, NewIP: &ip,
				Message: fmt.Sprintf("Public IP changed from %s to %s", *prev, ip)})
			m.supersedePending(ts)
			m.state.Records = append(m.state.Records, SyncRecord{
				ID: m.nextID(), Trigger: TriggerIPChange, DetectedAt: ts, PreviousIP: prev, NewIP: ip, Result: ResultPending,
			})
		})

	// DNS record
	var dnsIP string
	if obs.dnsErr == nil && len(obs.dns.Addresses) > 0 {
		dnsIP = obs.dns.Addresses[0]
		if obs.pubErr == nil && slices.Contains(obs.dns.Addresses, obs.publicIP) {
			dnsIP = obs.publicIP
		}
	}
	m.updateSource(&m.state.DNS, SourceDNS, "DNS record", dnsIP, obs.dns.Addresses, obs.dns.Server, obs.dnsErr, ts, add,
		func(prev *string, ip string) {
			if prev == nil {
				return
			}
			add(Event{Type: EventDNSIPChanged, Source: SourceDNS, PreviousIP: prev, NewIP: &ip,
				Message: fmt.Sprintf("DNS record of %s changed from %s to %s", m.o.Config.Hostname, *prev, ip)})
		})

	m.evaluateSync(obs, now, ts, add)
	m.checkedAt = &ts
	m.state.Events = append(m.state.Events, events...)
	m.trim()
	return events
}

// updateSource stores a result. A failure keeps the last valid IP and
// reports the transition to unavailable once; changed is called when a new
// valid IP differs from the stored one.
func (m *Monitor) updateSource(s *Source, name, label, ip string, addrs []string, server string, err error, ts string,
	add func(Event), changed func(prev *string, ip string)) {
	if err != nil || ip == "" {
		msg := "no address"
		if err != nil {
			msg = err.Error()
		}
		if s.Status != SourceUnavailable {
			add(Event{Type: EventSourceUnavailable, Source: name, Message: fmt.Sprintf("%s unavailable: %s", label, msg)})
		}
		s.Status, s.LastError = SourceUnavailable, &msg
		return
	}
	if s.Status == SourceUnavailable {
		add(Event{Type: EventSourceRecovered, Source: name, Message: label + " available again"})
	}
	prev := s.IP
	if prev == nil || *prev != ip {
		changed(prev, ip)
		s.LastChange = &ts
	}
	s.Status, s.IP, s.LastSuccess, s.LastError = SourceOnline, &ip, &ts, nil
	s.Addresses, s.Server = addrs, server
}

// evaluateSync compares the public IP with the DNS record.
func (m *Monitor) evaluateSync(obs observation, now time.Time, ts string, add func(Event)) {
	setSync := func(state, msg string) {
		if m.state.Sync != state {
			m.state.Sync, m.state.SyncSince = state, &ts
		}
		m.syncMessage = msg
	}

	// Without both values of this poll the sync cannot be verified; a
	// pending record stays pending (no false result).
	if obs.pubErr != nil || obs.dnsErr != nil {
		var failed []string
		if obs.pubErr != nil {
			failed = append(failed, "public IP")
		}
		if obs.dnsErr != nil {
			failed = append(failed, "DNS record")
		}
		setSync(SyncFailed, "Not verifiable: "+strings.Join(failed, " and ")+" unavailable")
		return
	}

	public := obs.publicIP
	pending := m.pendingRecord()
	if slices.Contains(obs.dns.Addresses, public) {
		if pending != nil {
			d := now.Sub(parseTime(pending.DetectedAt)).Seconds()
			pending.Result, pending.SyncedAt, pending.DurationSeconds = ResultSynchronized, &ts, &d
			add(Event{Type: EventSyncCompleted, Source: SourceDNS, NewIP: &public, RecordID: pending.ID, DurationSeconds: &d,
				Message: fmt.Sprintf("DNS record of %s shows %s after %s", m.o.Config.Hostname, public, formatDuration(d))})
		}
		setSync(SyncSynchronized, "DNS record matches the public IP")
		return
	}

	if pending == nil || pending.NewIP != public {
		// A mismatch without an observed change, e.g. at the first start
		// or after the record was changed elsewhere.
		m.supersedePending(ts)
		m.state.Records = append(m.state.Records, SyncRecord{
			ID: m.nextID(), Trigger: TriggerMismatch, DetectedAt: ts, PreviousIP: m.state.DNS.IP, NewIP: public, Result: ResultPending,
		})
		pending = m.pendingRecord()
	}
	elapsed := now.Sub(parseTime(pending.DetectedAt))
	if elapsed > m.o.Config.SyncTimeout {
		if !pending.Delayed {
			pending.Delayed = true
			add(Event{Type: EventSyncDelayed, Source: SourceDNS, NewIP: &public, RecordID: pending.ID,
				Message: fmt.Sprintf("DNS record of %s still shows %s instead of %s after %s",
					m.o.Config.Hostname, strings.Join(obs.dns.Addresses, ", "), public, formatDuration(elapsed.Seconds()))})
		}
		setSync(SyncDelayed, fmt.Sprintf("DNS record differs from the public IP for %s", formatDuration(elapsed.Seconds())))
		return
	}
	setSync(SyncPending, fmt.Sprintf("Waiting for the DNS record to show %s", public))
}

func (m *Monitor) pendingRecord() *SyncRecord {
	for i := len(m.state.Records) - 1; i >= 0; i-- {
		if m.state.Records[i].Result == ResultPending {
			return &m.state.Records[i]
		}
	}
	return nil
}

func (m *Monitor) supersedePending(ts string) {
	for i := range m.state.Records {
		if m.state.Records[i].Result == ResultPending {
			m.state.Records[i].Result = ResultSuperseded
		}
	}
}

func (m *Monitor) nextID() int64 {
	id := m.state.NextID
	m.state.NextID++
	return id
}

// trim keeps the newest WAN_HISTORY_MAX records and events; a pending
// record is never dropped.
func (m *Monitor) trim() {
	max := m.o.Config.MaxHistory
	if max <= 0 {
		return
	}
	if n := len(m.state.Events); n > max {
		m.state.Events = slices.Clone(m.state.Events[n-max:])
	}
	for len(m.state.Records) > max {
		i := 0
		if m.state.Records[0].Result == ResultPending && len(m.state.Records) > 1 {
			i = 1
		}
		m.state.Records = slices.Delete(m.state.Records, i, i+1)
	}
}

// Status returns the current state.
func (m *Monitor) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := Status{
		Enabled:            m.o.Config.Enabled,
		Hostname:           m.o.Config.Hostname,
		Interface:          m.o.Config.Interface,
		PfsenseInstance:    m.o.Config.PfsenseInstance,
		IntervalSeconds:    int(m.o.Config.Interval.Seconds()),
		SyncTimeoutSeconds: int(m.o.Config.SyncTimeout.Seconds()),
		CheckedAt:          m.checkedAt,
		Sync:               m.state.Sync,
		SyncMessage:        m.syncMessage,
		SyncSince:          m.state.SyncSince,
		PfsenseWAN:         m.state.Pfsense,
		PublicIP:           m.state.Public,
		DNS:                m.state.DNS,
	}
	for i := len(m.state.Records) - 1; i >= 0; i-- {
		r := m.state.Records[i]
		if r.Result == ResultPending && s.Current == nil {
			s.Current = &r
		}
		if r.Trigger == TriggerIPChange && s.LastChange == nil {
			s.LastChange = &r
		}
		if r.Result == ResultSynchronized && s.LastSync == nil {
			s.LastSync = &r
		}
	}
	return s
}

// History returns up to limit records and events, newest first; limit <= 0
// means all.
func (m *Monitor) History(limit int) History {
	m.mu.RLock()
	defer m.mu.RUnlock()
	records := slices.Clone(m.state.Records)
	events := slices.Clone(m.state.Events)
	slices.Reverse(records)
	slices.Reverse(events)
	if limit > 0 {
		records = records[:min(limit, len(records))]
		events = events[:min(limit, len(events))]
	}
	return History{Records: records, Events: events}
}

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// formatDuration renders seconds as "42s", "3m 5s" or "1h 2m".
func formatDuration(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second)).Round(time.Second)
	h, mi, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, mi)
	case mi > 0:
		return fmt.Sprintf("%dm %ds", mi, s)
	}
	return fmt.Sprintf("%ds", s)
}
