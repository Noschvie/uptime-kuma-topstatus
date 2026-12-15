// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
)

type fakeKuma struct {
	m           uptimekuma.Metrics
	ok          bool
	lastSuccess time.Time
	lastError   string
}

func (f fakeKuma) Latest() (uptimekuma.Metrics, bool) { return f.m, f.ok }
func (f fakeKuma) State() (time.Time, string)         { return f.lastSuccess, f.lastError }

type fakeMQTT struct{ s mqtt.Status }

func (f fakeMQTT) Status() mqtt.Status { return f.s }

var vienna = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		panic(err)
	}
	return loc
}()

func get(t *testing.T, h http.Handler, target string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func mustContain(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("body does not contain %q", p)
		}
	}
}

func TestUptimePage(t *testing.T) {
	v := New(Options{
		Version: "v2026.12.15",
		UptimeKuma: fakeKuma{
			m:           uptimekuma.Metrics{Timestamp: "09:30:00", UP: 7, DOWN: 1, MAINTENANCE: 0, PENDING: 0},
			ok:          true,
			lastSuccess: time.Date(2026, 12, 15, 8, 30, 0, 0, time.UTC),
		},
		MQTT:     fakeMQTT{mqtt.Status{Connected: true, Status: "connected"}},
		Location: vienna,
	})
	res, body := get(t, v, "/")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	mustContain(t, body,
		"<title>Uptime Kuma · Uptime Kuma Topstatus</title>",
		`hx-trigger="tks:metrics_update from:body"`,
		`hx-trigger="tks:mqtt_status from:body"`,
		"MQTT online",
		"Last update: 15.12.2026, 09:30:00", // local time
		"Metrics time: 09:30:00",
		`<p class="number total">8</p>`,
		`<p class="number uptime">87.5%</p>`,
		`style="width: 87.5%;"`,
		`<p class="status-value">7</p>`,
		`<span class="status-percent">12.5%</span>`,
		`<span class="status-percent">0.0%</span>`,
		`aria-current="page"`,
		"Uptime Kuma Topstatus v2026.12.15",
	)
	// every static file is linked with its content hash
	for _, name := range []string{"viewer.css", "viewer.js", "theme.js", "htmx.min.js", "favicon.ico"} {
		if !regexp.MustCompile(`/static/` + regexp.QuoteMeta(name) + `\?h=[0-9a-f]{12}"`).MatchString(body) {
			t.Errorf("no hashed link to %s", name)
		}
	}
}

func TestUptimeFragmentWithoutData(t *testing.T) {
	v := New(Options{
		UptimeKuma: fakeKuma{lastError: "Uptime Kuma returned 401"},
		MQTT:       fakeMQTT{mqtt.Status{Status: "error"}},
	})
	res, body := get(t, v, "/ui/uptime")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	if strings.Contains(body, "<html") {
		t.Error("fragment contains the page layout")
	}
	if !strings.HasPrefix(body, `<section id="uptime"`) {
		t.Errorf("fragment starts with %.40q", body)
	}
	mustContain(t, body,
		"Waiting for data…",
		"Last poll failed: Uptime Kuma returned 401",
		`<p class="number total">0</p>`,
		`<p class="number uptime">0%</p>`,
		`<span class="status-percent">0%</span>`,
	)
	if strings.Contains(body, "Metrics time") {
		t.Error("metrics time shown without data")
	}
}

func TestFragmentsEscapeErrors(t *testing.T) {
	v := New(Options{UptimeKuma: fakeKuma{lastError: `<script>alert(1)</script>`}})
	_, body := get(t, v, "/ui/uptime")
	if strings.Contains(body, "<script>") {
		t.Error("error message not escaped")
	}
}

func TestMQTTFragment(t *testing.T) {
	for _, tc := range []struct {
		status mqtt.Status
		want   string
	}{
		{mqtt.Status{Connected: true, Status: "connected"}, `class="badge on"`},
		{mqtt.Status{Status: "reconnecting"}, "MQTT offline"},
	} {
		_, body := get(t, New(Options{MQTT: fakeMQTT{tc.status}}), "/ui/mqtt")
		mustContain(t, body, `id="mqtt-badge"`, tc.want, `title="MQTT: `+tc.status.Status+`"`)
	}
}

func TestMissingComponents(t *testing.T) {
	v := New(Options{})
	res, body := get(t, v, "/")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	mustContain(t, body, "MQTT offline", "Uptime Kuma poller not available")
}

func TestStatic(t *testing.T) {
	v := New(Options{})
	hash := v.hashes["viewer.css"]

	res, body := get(t, v, "/static/viewer.css?h="+hash)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "--accent") {
		t.Fatalf("status %d", res.StatusCode)
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("hashed URL: Cache-Control %q", cc)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type %q", ct)
	}

	res, _ = get(t, v, "/static/viewer.css?h=old")
	if cc := res.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("outdated hash: Cache-Control %q", cc)
	}

	for _, target := range []string{"/static/", "/static/missing.js", "/static/layout.templ", "/ui/unknown"} {
		if res, _ := get(t, v, target); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", target, res.StatusCode)
		}
	}
}

func TestPercent(t *testing.T) {
	for _, tc := range []struct {
		n, total      int
		card, trimmed string
	}{
		{0, 0, "0", "0"},
		{1, 3, "33.3", "33.3"},
		{2, 3, "66.7", "66.7"},
		{5, 5, "100.0", "100"},
		{0, 5, "0.0", "0"},
	} {
		c := statusCard{Value: tc.n, Total: tc.total}
		if got := c.Percent(); got != tc.card {
			t.Errorf("card %d/%d = %s, want %s", tc.n, tc.total, got, tc.card)
		}
		if got := trimmedPercent(tc.n, tc.total); got != tc.trimmed {
			t.Errorf("uptime %d/%d = %s, want %s", tc.n, tc.total, got, tc.trimmed)
		}
	}
}

type fakePfsense struct {
	enabled   bool
	snapshots []pfsense.Snapshot
}

func (f fakePfsense) Enabled() bool                 { return f.enabled }
func (f fakePfsense) Snapshots() []pfsense.Snapshot { return f.snapshots }

func ptr[T any](v T) *T { return &v }

func TestPfsensePage(t *testing.T) {
	online := pfsense.Snapshot{
		ID: "fw1", Name: "Main firewall", Hostname: ptr("fw.example.lan"), Enabled: true,
		Status: pfsense.StatusOnline, LastSuccess: ptr("2026-12-15T08:30:00.000Z"),
		Metrics: &pfsense.Metrics{
			TemperatureC: ptr(48.5), CPUUsagePercent: ptr(12.0), MemoryUsagePercent: nil,
			CPULoadAverage: []*float64{ptr(0.25), nil, ptr(0.1)},
			CPUModel:       ptr("Intel(R) Atom"), CPUCount: ptr(4),
		},
		PackageUpdates: pfsense.PackageUpdates{
			Status: pfsense.StatusOnline, LastSuccess: ptr("2026-12-15T08:00:00Z"),
			Data: &pfsense.PackageData{PackagesTotal: 7, UpdatesAvailable: 1, Packages: []pfsense.Package{
				{Name: "pfSense-pkg-acme", Version: "1.0", AvailableVersion: ptr("1.1"), UpdateAvailable: true},
				{Name: "pfSense-pkg-ntopng", Version: "2.0"},
			}},
		},
	}
	stale := pfsense.Snapshot{
		ID: "fw2", Name: "Branch", Status: pfsense.StatusUnavailable, LastError: ptr("connection refused"),
		PackageUpdates: pfsense.PackageUpdates{
			Status: pfsense.StatusUnavailable, LastError: ptr("timeout"),
			Data: &pfsense.PackageData{PackagesTotal: 3},
		},
	}
	v := New(Options{Pfsense: fakePfsense{true, []pfsense.Snapshot{online, stale}}, Location: vienna})

	res, body := get(t, v, "/pfsense")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	mustContain(t, body,
		"<title>pfSense · Uptime Kuma Topstatus</title>",
		`<a href="/pfsense" class="tab active" aria-current="page">pfSense</a>`,
		`hx-trigger="tks:pfsense_devices_update from:body"`,
		"2 configured instances",
		"<h3>Main firewall</h3>", "fw.example.lan",
		`<span class="pill online">`,
		"<strong>48.5°C</strong>", "<strong>12%</strong>", "<strong>—</strong>",
		"<strong>0.25 / — / 0.1</strong>",
		"Intel(R) Atom · 4 CPUs",
		"Last successful update: 15.12.2026, 09:30:00",
		"<strong>pfSense-pkg-acme</strong>", "Installed: 1.0 · Available: 1.1",
		"Last successful package check: 15.12.2026, 09:00:00",
		// second device: unavailable, stale package data
		"Firewall system status",
		"connection refused",
		"Package update check unavailable: timeout",
		"Showing results from the last successful check, not the current status.",
		"Last successful update: No data yet",
		"Last successful package check: No successful check yet",
	)
	if strings.Contains(body, "pfSense-pkg-ntopng") {
		t.Error("package without update listed")
	}
	if strings.Contains(body, "No package updates available.") {
		t.Error("stale data reported as current")
	}
}

func TestPfsenseFragmentStates(t *testing.T) {
	_, body := get(t, New(Options{}), "/ui/pfsense")
	if !strings.HasPrefix(body, `<section id="pfsense"`) {
		t.Errorf("fragment starts with %.40q", body)
	}
	mustContain(t, body, "pfSense collector not available", "0 configured instances")

	_, body = get(t, New(Options{Pfsense: fakePfsense{}}), "/ui/pfsense")
	mustContain(t, body, "pfSense monitoring is disabled.")

	one := pfsense.Snapshot{Name: "One", Status: pfsense.StatusUnavailable}
	_, body = get(t, New(Options{Pfsense: fakePfsense{true, []pfsense.Snapshot{one}}}), "/ui/pfsense")
	mustContain(t, body, "1 configured instance<", "Package update check unavailable.")

	msg := "pfSense integration is disabled"
	disabled := pfsense.Snapshot{
		Name: "Off", Status: pfsense.StatusDisabled, LastError: &msg,
		PackageUpdates: pfsense.PackageUpdates{Status: pfsense.StatusDisabled, LastError: &msg},
	}
	current := pfsense.Snapshot{
		Name: "Current", Status: pfsense.StatusOnline,
		PackageUpdates: pfsense.PackageUpdates{Status: pfsense.StatusOnline, Data: &pfsense.PackageData{PackagesTotal: 2}},
	}
	_, body = get(t, New(Options{Pfsense: fakePfsense{true, []pfsense.Snapshot{disabled, current}}}), "/ui/pfsense")
	mustContain(t, body, "2 configured instances", `<span class="pill disabled">`,
		"Package monitoring is disabled.", "No package updates available.")
	if strings.Count(body, "Package update check unavailable") != 0 {
		t.Error("disabled or current check reported as unavailable")
	}
}
