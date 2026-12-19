// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package wan

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// fake is a source whose answer the test sets.
type fake struct {
	mu  sync.Mutex
	ip  string
	err error
}

func (f *fake) set(ip string, err error) {
	f.mu.Lock()
	f.ip, f.err = ip, err
	f.mu.Unlock()
}

func (f *fake) get() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ip, f.err
}

func (f *fake) InterfaceIPv4(context.Context, string) (string, error) { return f.get() }
func (f *fake) PublicIPv4(context.Context) (string, error)            { return f.get() }
func (f *fake) LookupIPv4(context.Context) (DNSResult, error) {
	ip, err := f.get()
	if err != nil {
		return DNSResult{}, err
	}
	return DNSResult{Addresses: []string{ip}, Server: "ns1.example.org:53"}, nil
}

type harness struct {
	t                *testing.T
	m                *Monitor
	wan, public, dns *fake
	now              time.Time
	events           []Event
	file             string
}

func newHarness(t *testing.T, file string) *harness {
	t.Helper()
	if file == "" {
		file = filepath.Join(t.TempDir(), "data", "wan.json")
	}
	h := &harness{t: t, wan: &fake{ip: "192.168.8.2"}, public: &fake{ip: "203.0.113.10"}, dns: &fake{ip: "203.0.113.10"},
		now: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC), file: file}
	h.m = New(Options{
		Config: config.WANConfig{
			Enabled: true, Hostname: "home.duckdns.org", Interface: "wan", PfsenseInstance: "pfsense-main",
			Interval: 5 * time.Minute, SyncTimeout: 15 * time.Minute, StateFile: file, MaxHistory: 50,
		},
		Logger:  logging.New(&bytes.Buffer{}, "debug"),
		Pfsense: h.wan, Public: h.public, DNS: h.dns,
		OnEvent: func(e Event) { h.events = append(h.events, e) },
		Now:     func() time.Time { return h.now },
	})
	return h
}

func (h *harness) poll(after time.Duration) Status {
	h.now = h.now.Add(after)
	h.events = nil
	return h.m.Poll(context.Background())
}

func (h *harness) eventTypes() string {
	var types []string
	for _, e := range h.events {
		types = append(types, e.Type)
	}
	return strings.Join(types, ",")
}

func TestFirstPollSynchronized(t *testing.T) {
	h := newHarness(t, "")
	s := h.poll(0)
	if s.Sync != SyncSynchronized || *s.PublicIP.IP != "203.0.113.10" || *s.DNS.IP != "203.0.113.10" ||
		*s.PfsenseWAN.IP != "192.168.8.2" || s.DNS.Server != "ns1.example.org:53" {
		t.Fatalf("unexpected status: %+v", s)
	}
	if len(h.events) != 0 || s.Current != nil || s.LastChange != nil {
		t.Fatalf("no events or records expected on the first poll: %v %+v", h.eventTypes(), s)
	}
}

func TestIPChangeAndSynchronization(t *testing.T) {
	h := newHarness(t, "")
	h.poll(0)

	h.public.set("198.51.100.7", nil)
	s := h.poll(5 * time.Minute)
	if s.Sync != SyncPending || s.Current == nil || s.Current.NewIP != "198.51.100.7" ||
		*s.Current.PreviousIP != "203.0.113.10" || s.Current.Trigger != TriggerIPChange {
		t.Fatalf("expected a pending sync: %+v", s)
	}
	if h.eventTypes() != EventPublicIPChanged {
		t.Fatalf("events: %s", h.eventTypes())
	}
	if got := h.m.nextInterval(s); got != time.Minute {
		t.Fatalf("pending interval %v", got)
	}

	h.dns.set("198.51.100.7", nil)
	s = h.poll(3 * time.Minute)
	if s.Sync != SyncSynchronized || s.Current != nil || s.LastSync == nil || *s.LastSync.DurationSeconds != 180 ||
		s.LastChange == nil || s.LastChange.Result != ResultSynchronized || s.LastSync.Delayed {
		t.Fatalf("expected the sync to complete after 180 s: %+v", s)
	}
	if h.eventTypes() != EventDNSIPChanged+","+EventSyncCompleted {
		t.Fatalf("events: %s", h.eventTypes())
	}
	if h.events[1].DurationSeconds == nil || *h.events[1].DurationSeconds != 180 {
		t.Fatalf("event duration: %+v", h.events[1])
	}
}

func TestDelayedSynchronization(t *testing.T) {
	h := newHarness(t, "")
	h.poll(0)
	h.public.set("198.51.100.7", nil)
	h.poll(time.Minute)
	if s := h.poll(10 * time.Minute); s.Sync != SyncPending {
		t.Fatalf("still within the timeout: %s", s.Sync)
	}
	s := h.poll(6 * time.Minute)
	if s.Sync != SyncDelayed || !s.Current.Delayed || h.eventTypes() != EventSyncDelayed {
		t.Fatalf("expected delayed: %s %v", s.Sync, h.eventTypes())
	}
	// The delay is reported once.
	h.poll(time.Minute)
	if len(h.events) != 0 {
		t.Fatalf("delay reported again: %s", h.eventTypes())
	}
	h.dns.set("198.51.100.7", nil)
	s = h.poll(time.Minute)
	if s.Sync != SyncSynchronized || !s.LastSync.Delayed || *s.LastSync.DurationSeconds != 18*60 {
		t.Fatalf("expected a late sync: %+v", s.LastSync)
	}
}

func TestFailuresKeepValuesAndDoNotSynchronize(t *testing.T) {
	h := newHarness(t, "")
	h.poll(0)
	h.public.set("198.51.100.7", nil)
	h.poll(time.Minute)

	// DNS fails while the record would now match: no sync result.
	h.dns.set("", errors.New("DNS lookup of home.duckdns.org failed: timeout"))
	s := h.poll(time.Minute)
	if s.Sync != SyncFailed || s.Current == nil || s.Current.Result != ResultPending ||
		*s.DNS.IP != "203.0.113.10" || s.DNS.Status != SourceUnavailable || *s.DNS.LastError == "" {
		t.Fatalf("unexpected status: %+v", s)
	}
	if h.eventTypes() != EventSourceUnavailable {
		t.Fatalf("events: %s", h.eventTypes())
	}
	h.poll(time.Minute)
	if len(h.events) != 0 {
		t.Fatalf("unavailable reported again: %s", h.eventTypes())
	}
	// The failure takes longer than the timeout: no delayed alarm without
	// a verified mismatch.
	h.poll(30 * time.Minute)
	if len(h.events) != 0 {
		t.Fatalf("events while DNS is down: %s", h.eventTypes())
	}

	h.dns.set("198.51.100.7", nil)
	s = h.poll(time.Minute)
	if s.Sync != SyncSynchronized || h.eventTypes() != EventSourceRecovered+","+EventDNSIPChanged+","+EventSyncCompleted {
		t.Fatalf("expected recovery and sync: %s %s", s.Sync, h.eventTypes())
	}

	// A failing public IP service keeps the last public IP.
	h.public.set("", errors.New("public IP request failed: timeout"))
	s = h.poll(time.Minute)
	if s.Sync != SyncFailed || *s.PublicIP.IP != "198.51.100.7" || !strings.Contains(s.SyncMessage, "public IP") {
		t.Fatalf("unexpected status: %+v", s)
	}
	// pfSense does not affect the sync.
	h.public.set("198.51.100.7", nil)
	h.wan.set("", errors.New("pfSense API request timed out"))
	if s = h.poll(time.Minute); s.Sync != SyncSynchronized || s.PfsenseWAN.Status != SourceUnavailable {
		t.Fatalf("unexpected status: %+v", s)
	}
}

func TestSupersededAndMismatch(t *testing.T) {
	h := newHarness(t, "")
	h.poll(0)
	h.public.set("198.51.100.7", nil)
	h.poll(time.Minute)
	h.public.set("198.51.100.8", nil)
	s := h.poll(time.Minute)
	hist := h.m.History(0)
	if s.Current.NewIP != "198.51.100.8" || hist.Records[1].Result != ResultSuperseded {
		t.Fatalf("expected the first record superseded: %+v", hist.Records)
	}

	// A record changed elsewhere: mismatch without an IP change.
	h2 := newHarness(t, "")
	h2.dns.set("192.0.2.1", nil)
	s = h2.poll(0)
	if s.Sync != SyncPending || s.Current == nil || s.Current.Trigger != TriggerMismatch || s.LastChange != nil {
		t.Fatalf("expected a mismatch record: %+v", s)
	}
}

func TestHistorySurvivesRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "wan.json")
	h := newHarness(t, file)
	h.poll(0)
	h.public.set("198.51.100.7", nil)
	h.poll(time.Minute)

	// Restart: the pending record and the last values are restored.
	h2 := newHarness(t, file)
	h2.now = h.now
	before := h2.m.Status()
	if before.Current == nil || *before.PublicIP.IP != "198.51.100.7" {
		t.Fatalf("state not restored: %+v", before)
	}
	h2.public.set("198.51.100.7", nil)
	h2.dns.set("198.51.100.7", nil)
	s := h2.poll(2 * time.Minute)
	if s.Sync != SyncSynchronized || *s.LastSync.DurationSeconds != 120 {
		t.Fatalf("sync after restart: %+v", s.LastSync)
	}

	// A change while the service was down is detected after the start.
	h3 := newHarness(t, file)
	h3.now = h2.now
	h3.public.set("198.51.100.9", nil)
	h3.dns.set("198.51.100.7", nil)
	s = h3.poll(time.Hour)
	if s.Current == nil || s.Current.Trigger != TriggerIPChange || *s.Current.PreviousIP != "198.51.100.7" {
		t.Fatalf("change while down not detected: %+v", s.Current)
	}
	if ids := h3.m.History(0).Events; ids[0].ID <= ids[len(ids)-1].ID {
		t.Fatalf("IDs not continued: %+v", ids)
	}
}

func TestCorruptStateFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "wan.json")
	os.WriteFile(file, []byte("{not json"), 0o644)
	h := newHarness(t, file)
	if s := h.poll(0); s.Sync != SyncSynchronized {
		t.Fatalf("unexpected status: %+v", s)
	}
	if _, err := os.Stat(file + ".corrupt"); err != nil {
		t.Fatalf("corrupt file not kept: %v", err)
	}
	if _, err := loadState(file); err != nil {
		t.Fatalf("new state file not readable: %v", err)
	}
}

func TestHistoryIsTrimmed(t *testing.T) {
	h := newHarness(t, "")
	h.m.o.Config.MaxHistory = 3
	h.poll(0)
	for i := range 6 {
		ip := "198.51.100." + string(rune('1'+i))
		h.public.set(ip, nil)
		h.dns.set(ip, nil)
		h.poll(time.Minute)
	}
	hist := h.m.History(0)
	if len(hist.Records) != 3 || len(hist.Events) != 3 {
		t.Fatalf("history not trimmed: %d records, %d events", len(hist.Records), len(hist.Events))
	}
	if hist.Records[0].NewIP != "198.51.100.6" {
		t.Fatalf("newest record first expected: %+v", hist.Records[0])
	}
	if got := h.m.History(1); len(got.Records) != 1 || len(got.Events) != 1 {
		t.Fatalf("limit ignored: %+v", got)
	}
}

func TestDisabled(t *testing.T) {
	m := New(Options{Config: config.WANConfig{}, Logger: logging.New(&bytes.Buffer{}, "info")})
	if m.Enabled() || m.Poll(context.Background()).Enabled {
		t.Fatal("expected a disabled monitor")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.Run(ctx)
}

func TestFormatDuration(t *testing.T) {
	for in, want := range map[float64]string{42: "42s", 185: "3m 5s", 3720: "1h 2m"} {
		if got := formatDuration(in); got != want {
			t.Errorf("formatDuration(%v) = %q, want %q", in, got, want)
		}
	}
}
