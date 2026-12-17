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

	"github.com/noschvie/uptime-kuma-topstatus/internal/loxone"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
	"github.com/noschvie/uptime-kuma-topstatus/internal/wan"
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
		`<span class="status-detail">online</span>`,
		`Last update: <span class="num">15.12.2026, 09:30:00</span>`, // local time
		`Metrics time: <span class="num">09:30:00</span>`,
		`<p class="number total">8</p>`,
		`<p class="number uptime">87.5%</p>`,
		`style="width: 87.5%;"`,
		`<p class="status-value">7</p>`,
		`<div class="status-card up active">`, `<div class="status-card maintenance">`,
		`<span class="status-percent">12.5%</span>`,
		`<span class="status-percent">0.0%</span>`,
		`aria-current="page"`,
		`<span class="status-version" title="Uptime Kuma Topstatus">v2026.12.15</span>`,
		`<a class="tb-group" href="/" aria-current="page">Uptime Kuma</a>`,
		`<a class="dr-item" href="/" aria-current="page">Uptime Kuma</a>`,
		`<span class="ph-title">Uptime Kuma</span>`,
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
		"<strong>Last poll failed</strong>Uptime Kuma returned 401",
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
		{mqtt.Status{Connected: true, Status: "connected"}, `class="status-segment on"`},
		{mqtt.Status{Status: "reconnecting"}, `<span class="status-detail">offline</span>`},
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
	mustContain(t, body, `<span class="status-detail">offline</span>`, "Uptime Kuma poller not available")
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
		`<a class="tb-group" href="/pfsense" aria-current="page">pfSense</a>`,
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

type fakeLoxone struct {
	enabled bool
	sites   []loxone.Site
	history map[string][]loxone.HistoryPoint
}

func (f fakeLoxone) Enabled() bool        { return f.enabled }
func (f fakeLoxone) Sites() []loxone.Site { return f.sites }
func (f fakeLoxone) History(id string) ([]loxone.HistoryPoint, bool) {
	history, ok := f.history[id]
	return history, ok
}

func TestLoxonePagesAndLiveFragments(t *testing.T) {
	cpu, heap, temp, response := 23.5, 60.6, 48.0, 38.0
	firmware, project, location, serial, model, name := "15.3.2", "2026-12-12", "Wien", "504F94ABCDEF", "Gen 2", "Kitchen"
	lastSuccess := "2026-12-17T09:00:00Z"
	site := loxone.Site{
		ID: "home", Name: "Wohnhaus", Location: &location, Severity: loxone.SeverityWarning,
		MiniserverCount: 1, OnlineCount: 1, MessageCount: 1, Firmware: &firmware, LastContact: &lastSuccess,
		Miniservers: []loxone.Snapshot{{
			ID: "ms-home", SiteID: "home", Name: "Kitchen", Status: loxone.StatusOnline,
			Severity: loxone.SeverityWarning, LastSuccess: &lastSuccess, ResponseTimeMs: &response,
			CPUWarnPercent: 90, TemperatureWarnC: 70,
			Identity: loxone.Identity{MiniserverName: &name, SerialNumber: &serial, Model: &model,
				Firmware: &firmware, ProjectName: ptr("Haus"), Location: &location, ProjectVersion: &project},
			Metrics:          loxone.Metrics{CPUPercent: &cpu, HeapPercent: &heap, TemperatureC: &temp},
			Messages:         []loxone.Message{{Severity: 3, Title: `Batterie schwach <script>alert(1)</script>`, Device: ptr("Fensterkontakt"), Room: &location}},
			HasMessageCenter: true, MessageCenterKnown: true,
		}},
	}
	history := []loxone.HistoryPoint{
		{Time: "2026-12-17T08:59:00Z", Reachable: true, CPUPercent: &cpu, HeapPercent: &heap, TemperatureC: &temp, ResponseTimeMs: &response},
		{Time: "2026-12-17T09:00:00Z", Reachable: false},
	}
	monitor := fakeLoxone{enabled: true, sites: []loxone.Site{site}, history: map[string][]loxone.HistoryPoint{"ms-home": history}}
	v := New(Options{Loxone: monitor, Location: vienna})

	res, body := get(t, v, "/loxone")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("overview status %d", res.StatusCode)
	}
	mustContain(t, body,
		"<title>Loxone · Uptime Kuma Topstatus</title>",
		`<a class="tb-group" href="/loxone" aria-current="page">Loxone</a>`,
		`hx-trigger="tks:loxone_sites_update from:body"`,
		"Site overview", "Wohnhaus", "Wien", "15.3.2",
		`href="/loxone?status=warning"`, `hx-get="/ui/loxone?status=warning"`,
	)
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("overview exposed a Message Center title")
	}
	if strings.Contains(body, "Miniserver") || strings.Contains(body, "sort=servers") {
		t.Fatal("overview still shows the Miniserver column")
	}

	res, body = get(t, v, "/loxone/home")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status %d", res.StatusCode)
	}
	mustContain(t, body,
		"<title>Loxone · Wohnhaus · Uptime Kuma Topstatus</title>", "Kitchen", "Gen 2", "504F94ABCDEF",
		"CPU", "23.5%", "61%", "48 °C", "Batterie",
		"Batterie schwach &lt;script&gt;alert(1)&lt;/script&gt;", "Fensterkontakt", "History 24 h",
		`class="chart-error"`, `hx-get="/ui/loxone/home"`,
	)
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("dashboard rendered unescaped Message Center content")
	}

	res, body = get(t, v, "/ui/loxone?status=warning")
	if res.StatusCode != http.StatusOK || strings.Contains(body, "<html") {
		t.Fatalf("overview fragment status=%d body=%s", res.StatusCode, body)
	}
	mustContain(t, body, `<section id="loxone"`, "Wohnhaus", `href="/loxone"`)
	res, body = get(t, v, "/ui/loxone?sort=messages&dir=asc")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("sorted overview status=%d", res.StatusCode)
	}
	mustContain(t, body, `aria-sort="ascending"`, `href="/loxone?sort=messages&amp;dir=desc"`)
	res, body = get(t, v, "/ui/loxone/home")
	if res.StatusCode != http.StatusOK || strings.Contains(body, "<html") {
		t.Fatalf("dashboard fragment status=%d body=%s", res.StatusCode, body)
	}
	mustContain(t, body, `<section id="loxone-site"`, "Open messages")
	if res, _ := get(t, v, "/loxone/missing"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown site: %d", res.StatusCode)
	}
}

func TestLoxoneNavigationHiddenWithoutConfiguration(t *testing.T) {
	_, body := get(t, New(Options{}), "/")
	if strings.Contains(body, `href="/loxone"`) {
		t.Fatal("Loxone navigation shown without configuration")
	}
	_, body = get(t, New(Options{Loxone: fakeLoxone{}}), "/")
	if strings.Contains(body, `href="/loxone"`) {
		t.Fatal("Loxone navigation shown without configured Miniservers")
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

type fakeTasmota struct {
	devices    []tasmota.Device
	lastUpdate time.Time
}

func (f fakeTasmota) Devices() []tasmota.Device {
	return append([]tasmota.Device(nil), f.devices...)
}
func (f fakeTasmota) LastUpdate() time.Time { return f.lastUpdate }

var tasmotaDevices = fakeTasmota{
	devices: []tasmota.Device{
		{Hostname: "tasmota-02C2E4-0740", IPAddress: "192.168.1.92", DeviceName: "Wäschetrockner", Version: "16.0.0.7", Uptime: "8T15:20:15", UptimeSec: 746415},
		{Hostname: "plug-b", IPAddress: "192.168.1.100", DeviceName: "Lampe", Version: "9.5.0", Uptime: "0T00:05:00", UptimeSec: 300},
		{Hostname: "Alpha", IPAddress: "unknown", DeviceName: "<b>Bad</b>", Version: "14.2.0", Uptime: "1T00:00:00", UptimeSec: 86400},
	},
	lastUpdate: time.Date(2026, 12, 15, 13, 21, 33, 0, time.UTC),
}

func rowOrder(body string, names ...string) []int {
	var pos []int
	for _, n := range names {
		pos = append(pos, strings.Index(body, n))
	}
	return pos
}

func increasing(pos []int) bool {
	for i := range pos {
		if pos[i] < 0 || (i > 0 && pos[i] <= pos[i-1]) {
			return false
		}
	}
	return true
}

func TestTasmotaPage(t *testing.T) {
	v := New(Options{Tasmota: tasmotaDevices, Location: vienna})
	res, body := get(t, v, "/tasmota")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	mustContain(t, body,
		"<title>Tasmota · Uptime Kuma Topstatus</title>",
		`<a class="tb-group" href="/tasmota" aria-current="page">Tasmota</a>`,
		`hx-trigger="tks:tasmota_devices_update from:body, every 60s"`,
		`hx-get="/ui/tasmota?sort=hostname&amp;dir=asc"`,
		"Devices: 3",
		`Last update: <span class="num">15.12.2026, 14:21:33</span>`,
		// IP address as link to the web UI
		`<a href="http://192.168.1.92/" target="_blank" rel="noopener noreferrer"`,
		">192.168.1.92</a>",
		"<td>unknown</td>", // no link without an IP address
		"<td>Wäschetrockner</td>", "<td>16.0.0.7</td>", `<td class="numeric">8T15:20:15</td>`,
		"&lt;b&gt;Bad&lt;/b&gt;",
		`aria-sort="ascending"`,
	)
	// default: host name, case-insensitive
	if !increasing(rowOrder(body, "<td>Alpha</td>", "<td>plug-b</td>", "<td>tasmota-02C2E4-0740</td>")) {
		t.Error("not sorted by host name")
	}
}

func TestTasmotaSorting(t *testing.T) {
	v := New(Options{Tasmota: tasmotaDevices})
	for _, tc := range []struct {
		query string
		order []string
	}{
		{"sort=uptime&dir=desc", []string{"8T15:20:15", "1T00:00:00", "0T00:05:00"}},
		{"sort=uptime&dir=asc", []string{"0T00:05:00", "1T00:00:00", "8T15:20:15"}},
		{"sort=ip&dir=asc", []string{">192.168.1.92<", ">192.168.1.100<", "<td>unknown</td>"}},
		{"sort=version&dir=asc", []string{"<td>9.5.0</td>", "<td>14.2.0</td>", "<td>16.0.0.7</td>"}},
		{"sort=name&dir=desc", []string{"<td>Wäschetrockner</td>", "<td>Lampe</td>", "<td>&lt;b&gt;Bad"}},
		{"sort=bogus&dir=sideways", []string{"<td>Alpha</td>", "<td>plug-b</td>"}},
	} {
		_, body := get(t, v, "/ui/tasmota?"+tc.query)
		if !strings.HasPrefix(body, `<section id="tasmota"`) {
			t.Fatalf("%s: fragment starts with %.40q", tc.query, body)
		}
		if !increasing(rowOrder(body, tc.order...)) {
			t.Errorf("%s: wrong order", tc.query)
		}
	}

	// the sorted column links to the other direction
	_, body := get(t, v, "/ui/tasmota?sort=uptime&dir=asc")
	mustContain(t, body,
		`hx-get="/ui/tasmota?sort=uptime&amp;dir=desc"`,
		`hx-push-url="/tasmota?sort=uptime&amp;dir=desc"`,
		`hx-get="/ui/tasmota?sort=hostname&amp;dir=asc"`,
		`hx-get="/ui/tasmota?sort=uptime&amp;dir=asc"`, // reload keeps the sorting
	)
}

func TestTasmotaEmpty(t *testing.T) {
	_, body := get(t, New(Options{}), "/ui/tasmota")
	mustContain(t, body, "Tasmota monitor not available", "Devices: 0", "Waiting for data…")

	_, body = get(t, New(Options{Tasmota: fakeTasmota{}}), "/ui/tasmota")
	mustContain(t, body, "No Tasmota device has reported within the teleperiod.")
	if strings.Contains(body, "not available") {
		t.Error("monitor reported as not available")
	}
}

type fakeWAN struct {
	s wan.Status
	h wan.History
}

func (f fakeWAN) Status() wan.Status      { return f.s }
func (f fakeWAN) History(int) wan.History { return f.h }

func TestWANPage(t *testing.T) {
	synced := wan.SyncRecord{ID: 4, Trigger: wan.TriggerIPChange, DetectedAt: "2026-12-15T12:00:00.000Z",
		PreviousIP: ptr("203.0.113.10"), NewIP: "198.51.100.7", Result: wan.ResultSynchronized,
		SyncedAt: ptr("2026-12-15T12:03:05.000Z"), DurationSeconds: ptr(185.0)}
	late := wan.SyncRecord{ID: 2, Trigger: wan.TriggerMismatch, DetectedAt: "2026-12-14T08:00:00.000Z",
		NewIP: "203.0.113.10", Result: wan.ResultSynchronized, Delayed: true,
		SyncedAt: ptr("2026-12-14T09:02:00.000Z"), DurationSeconds: ptr(3720.0)}
	f := fakeWAN{
		s: wan.Status{
			Enabled: true, Hostname: "home.duckdns.org", Interface: "wan", PfsenseInstance: "pfsense-main",
			IntervalSeconds: 300, SyncTimeoutSeconds: 900,
			CheckedAt: ptr("2026-12-15T12:05:00.000Z"), Sync: wan.SyncSynchronized,
			SyncMessage: "DNS record matches the public IP", SyncSince: ptr("2026-12-15T12:03:05.000Z"),
			PfsenseWAN: wan.Source{Status: wan.SourceOnline, IP: ptr("192.168.8.2")},
			PublicIP:   wan.Source{Status: wan.SourceOnline, IP: ptr("198.51.100.7"), LastChange: ptr("2026-12-15T12:00:00.000Z")},
			DNS: wan.Source{Status: wan.SourceUnavailable, IP: ptr("198.51.100.7"), Server: "ns1.duckdns.org:53",
				LastError: ptr("DNS lookup of home.duckdns.org failed: <timeout>")},
			LastChange: &synced, LastSync: &synced,
		},
		h: wan.History{
			Records: []wan.SyncRecord{synced, late},
			Events: []wan.Event{{ID: 5, Time: "2026-12-15T12:03:05.000Z", Type: wan.EventSyncCompleted,
				Message: "DNS record of home.duckdns.org shows 198.51.100.7 after 3m 5s"}},
		},
	}
	res, body := get(t, New(Options{WAN: f, Location: vienna}), "/wan")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	mustContain(t, body,
		"<title>WAN / DDNS · Uptime Kuma Topstatus</title>",
		`<a class="tb-group" href="/wan" aria-current="page">WAN / DDNS</a>`,
		`hx-trigger="tks:wan_status_update from:body"`,
		"home.duckdns.org · last check: 15.12.2026, 13:05:00",
		"Synchronized",
		"pfsense-main · interface wan",
		`<p class="device-host">home.duckdns.org</p>`,
		`<p class="wan-ip">192.168.8.2</p>`,
		"DNS lookup of home.duckdns.org failed: &lt;timeout&gt;",
		"3m 5s", "1h 2m", "Synchronized late", "Mismatch",
		"Checked every 5 min (every minute while pending) · delayed after 15 min",
		"Sync completed",
	)
	if strings.Contains(body, "A record of") || strings.Contains(body, "ns1.duckdns.org") {
		t.Error("DNS subtitle must show the hostname only")
	}
}

func TestWANDisabled(t *testing.T) {
	_, body := get(t, New(Options{}), "/ui/wan")
	mustContain(t, body, "WAN monitor not available")
	_, body = get(t, New(Options{WAN: fakeWAN{}}), "/ui/wan")
	mustContain(t, body, "Set DDNS_HOSTNAME")
	_, body = get(t, New(Options{WAN: fakeWAN{s: wan.Status{Enabled: true, Hostname: "x.duckdns.org",
		Sync: wan.SyncUnknown, PfsenseWAN: wan.Source{Status: wan.SourceDisabled}}}}), "/ui/wan")
	mustContain(t, body, "Set WAN_PFSENSE_INSTANCE", "No public IP change recorded yet.", "No events yet.", "Not checked yet")
}

// The fonts are declared with hashed URLs, so browsers cache them; plain
// URLs were fetched again on every navigation and made the page flicker.
func TestFontsUseHashedURLs(t *testing.T) {
	v := New(Options{})
	_, body := get(t, v, "/")
	for _, name := range []string{"geist-latin.woff2", "geist-mono-latin.woff2"} {
		hashed := "/static/" + name + "?h=" + v.hashes[name]
		mustContain(t, body, `<link rel="preload" href="`+hashed+`"`, `src:url("`+hashed+`")`)
	}
	_, css := get(t, v, "/static/viewer.css")
	if strings.Contains(css, "woff2") {
		t.Error("viewer.css still references a font file by its plain URL")
	}
}

func TestLoxoneDashboardHidesMissingTemperature(t *testing.T) {
	cpu, heap := 12.0, 57.3
	lastSuccess := "2026-12-17T09:00:00Z"
	site := loxone.Site{
		ID: "home", Name: "Wohnhaus", MiniserverCount: 1, OnlineCount: 1,
		Miniservers: []loxone.Snapshot{{
			ID: "ms-home", SiteID: "home", Name: "Kitchen", Status: loxone.StatusOnline,
			LastSuccess: &lastSuccess, CPUWarnPercent: 90, TemperatureWarnC: 70,
			Metrics: loxone.Metrics{CPUPercent: &cpu, HeapPercent: &heap},
		}},
	}
	history := []loxone.HistoryPoint{{Time: lastSuccess, Reachable: true, CPUPercent: &cpu, HeapPercent: &heap}}
	monitor := fakeLoxone{enabled: true, sites: []loxone.Site{site}, history: map[string][]loxone.HistoryPoint{"ms-home": history}}
	v := New(Options{Loxone: monitor, Location: vienna})

	res, body := get(t, v, "/loxone/home")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status %d", res.StatusCode)
	}
	mustContain(t, body, "57%", "57 %")
	if strings.Contains(body, "Temperature") {
		t.Fatal("dashboard shows a temperature the Miniserver did not deliver")
	}
	if strings.Contains(body, "57.3") {
		t.Fatal("memory value is not rounded")
	}
}
