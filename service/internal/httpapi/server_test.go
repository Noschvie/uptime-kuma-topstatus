// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/health"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/loxone"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
	"github.com/noschvie/uptime-kuma-topstatus/internal/wan"
)

type fakePfsense struct{ snapshots []pfsense.Snapshot }

func (f fakePfsense) Enabled() bool                 { return len(f.snapshots) > 0 }
func (f fakePfsense) Snapshots() []pfsense.Snapshot { return f.snapshots }

func TestPfsenseDevices(t *testing.T) {
	get := func(deps Deps) (int, map[string]any) {
		rec := httptest.NewRecorder()
		NewHandler(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/pfsense/devices", nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return rec.Code, body
	}
	deps := Deps{Logger: testLogger(t), Checker: health.NewChecker("test")}

	if code, body := get(deps); code != http.StatusServiceUnavailable || body["success"] != false ||
		body["error"] != "pfSense collector not ready" || len(body["devices"].([]any)) != 0 {
		t.Fatalf("without collector: %d %v", code, body)
	}

	deps.Pfsense = fakePfsense{}
	if code, body := get(deps); code != http.StatusOK || body["enabled"] != false || len(body["devices"].([]any)) != 0 {
		t.Fatalf("no instances: %d %v", code, body)
	}

	deps.Pfsense = fakePfsense{[]pfsense.Snapshot{{ID: "main", Name: "Main", Enabled: true, Status: pfsense.StatusOnline}}}
	code, body := get(deps)
	devices := body["devices"].([]any)
	if code != http.StatusOK || body["success"] != true || body["enabled"] != true || len(devices) != 1 ||
		devices[0].(map[string]any)["id"] != "main" || devices[0].(map[string]any)["status"] != "online" {
		t.Fatalf("with instance: %d %v", code, body)
	}
	if _, err := time.Parse(time.RFC3339, body["timestamp"].(string)); err != nil {
		t.Fatalf("timestamp: %v", err)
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

func TestLoxoneAPI(t *testing.T) {
	handler := NewHandler(Deps{Logger: testLogger(t), Checker: health.NewChecker("test")})
	get := func(target string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return rec.Code, body
	}
	if code, body := get("/api/loxone/sites"); code != http.StatusServiceUnavailable ||
		body["enabled"] != false || body["error"] != "Loxone monitor not ready" {
		t.Fatalf("without monitor: %d %v", code, body)
	}

	cpu := 12.5
	snapshot := loxone.Snapshot{
		ID: "ms-home", SiteID: "home", Name: "Kitchen", Status: loxone.StatusOnline,
		Severity: loxone.SeverityOK, Metrics: loxone.Metrics{CPUPercent: &cpu},
	}
	point := loxone.HistoryPoint{Time: "2026-12-17T09:00:00Z", Reachable: true, CPUPercent: &cpu}
	handler = NewHandler(Deps{
		Logger: testLogger(t), Checker: health.NewChecker("test"),
		Loxone: fakeLoxone{enabled: true, sites: []loxone.Site{{
			ID: "home", Name: "Home", Severity: loxone.SeverityOK, MiniserverCount: 1, OnlineCount: 1,
			Miniservers: []loxone.Snapshot{snapshot},
		}}, history: map[string][]loxone.HistoryPoint{"ms-home": {point}}},
	})
	if code, body := get("/api/loxone/sites"); code != http.StatusOK ||
		body["success"] != true || body["enabled"] != true || len(body["sites"].([]any)) != 1 {
		t.Fatalf("sites response: %d %v", code, body)
	}
	if code, body := get("/api/loxone/miniservers/ms-home/history"); code != http.StatusOK ||
		body["success"] != true || body["count"] != float64(1) {
		t.Fatalf("history response: %d %v", code, body)
	}
	if code, body := get("/api/loxone/miniservers/missing/history"); code != http.StatusNotFound ||
		body["error"] != "Miniserver not found" {
		t.Fatalf("unknown history response: %d %v", code, body)
	}
}

type fakeKuma struct {
	latest  *uptimekuma.Metrics
	history []uptimekuma.HistoryEntry
}

func (f fakeKuma) Latest() (uptimekuma.Metrics, bool) {
	if f.latest == nil {
		return uptimekuma.Metrics{}, false
	}
	return *f.latest, true
}

func (f fakeKuma) History() []uptimekuma.HistoryEntry { return f.history }

func TestMetrics(t *testing.T) {
	get := func(deps Deps, path string) (int, string) {
		rec := httptest.NewRecorder()
		NewHandler(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String()
	}
	deps := Deps{Logger: testLogger(t), Checker: health.NewChecker("test")}

	if code, _ := get(deps, "/api/metrics"); code != http.StatusServiceUnavailable {
		t.Fatalf("without MQTT: %d", code)
	}
	if code, body := get(deps, "/api/metrics/history"); code != http.StatusOK || body != `{"count":0,"history":[]}`+"\n" {
		t.Fatalf("history without poller: %d %s", code, body)
	}

	deps.MQTT = fakeMQTT{mqtt.Status{Status: mqtt.StateReconnecting}}
	deps.UptimeKuma = fakeKuma{}
	if code, body := get(deps, "/api/metrics"); code != http.StatusOK ||
		body != `{"connected":false,"metrics":{},"mqtt_status":"Offline"}`+"\n" {
		t.Fatalf("before the first poll: %d %s", code, body)
	}

	m := uptimekuma.Metrics{Timestamp: "10:11:12", UP: 5, DOWN: 1}
	deps.MQTT = fakeMQTT{mqtt.Status{Connected: true, Status: mqtt.StateConnected}}
	deps.UptimeKuma = fakeKuma{latest: &m, history: []uptimekuma.HistoryEntry{{Metrics: m, FullTimestamp: "2026-12-15T10:11:12Z"}}}
	if code, body := get(deps, "/api/metrics"); code != http.StatusOK ||
		body != `{"connected":true,"metrics":{"Timestamp":"10:11:12","UP":5,"DOWN":1,"MAINTENANCE":0,"PENDING":0},"mqtt_status":"Online"}`+"\n" {
		t.Fatalf("with result: %d %s", code, body)
	}
	if code, body := get(deps, "/api/metrics/history"); code != http.StatusOK ||
		body != `{"count":1,"history":[{"Timestamp":"10:11:12","UP":5,"DOWN":1,"MAINTENANCE":0,"PENDING":0,"fullTimestamp":"2026-12-15T10:11:12Z"}]}`+"\n" {
		t.Fatalf("history: %d %s", code, body)
	}
}

func testLogger(t *testing.T) *logging.Logger {
	t.Helper()
	logger, err := logging.NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	return logger
}

type fakeMQTT struct{ status mqtt.Status }

func (f fakeMQTT) Status() mqtt.Status { return f.status }

func TestMQTTStatus(t *testing.T) {
	get := func(deps Deps) (int, string) {
		rec := httptest.NewRecorder()
		NewHandler(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mqtt/status", nil))
		return rec.Code, rec.Body.String()
	}
	deps := Deps{Logger: testLogger(t), Checker: health.NewChecker("test")}

	if code, body := get(deps); code != http.StatusServiceUnavailable ||
		body != `{"connected":false,"error":"MQTT Service not ready","success":false}`+"\n" {
		t.Fatalf("without MQTT: %d %s", code, body)
	}

	deps.MQTT = fakeMQTT{mqtt.Status{Connected: true, Status: mqtt.StateConnected}}
	if code, body := get(deps); code != http.StatusOK ||
		body != `{"success":true,"connected":true,"status":"connected"}`+"\n" {
		t.Fatalf("connected: %d %s", code, body)
	}

	deps.MQTT = fakeMQTT{mqtt.Status{Status: mqtt.StateError, Error: "connection refused"}}
	if code, body := get(deps); code != http.StatusOK ||
		body != `{"success":true,"connected":false,"status":"error","error":"connection refused"}`+"\n" {
		t.Fatalf("error: %d %s", code, body)
	}
}

func TestHealth(t *testing.T) {
	checker := health.NewChecker("test")
	handler := NewHandler(Deps{Logger: testLogger(t), Checker: checker})

	get := func() (int, health.Report) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
		var report health.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		return rec.Code, report
	}

	if code, report := get(); code != http.StatusServiceUnavailable || report.Status != health.StatusStarting {
		t.Fatalf("before start: %d %+v", code, report)
	}
	checker.SetReady()
	if code, report := get(); code != http.StatusOK || report.Status != health.StatusOK {
		t.Fatalf("after start: %d %+v", code, report)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/health: %d", rec.Code)
	}
}

func TestViewerRoutes(t *testing.T) {
	viewerHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "viewer "+r.URL.Path)
	})
	handler := NewHandler(Deps{Logger: testLogger(t), Checker: health.NewChecker("test"), Viewer: viewerHandler})
	for _, tc := range []struct {
		target string
		code   int
		body   string
	}{
		{"/", http.StatusOK, "viewer /"},
		{"/ui/uptime", http.StatusOK, "viewer /ui/uptime"},
		{"/static/viewer.css", http.StatusOK, "viewer /static/viewer.css"},
		{"/api/metrics/history", http.StatusOK, `{"count":0,"history":[]}` + "\n"},
		{"/unknown", http.StatusNotFound, ""},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if rec.Code != tc.code || (tc.body != "" && rec.Body.String() != tc.body) {
			t.Errorf("%s: %d %q", tc.target, rec.Code, rec.Body.String())
		}
	}
}

type fakeTasmota struct{ devices []tasmota.Device }

func (f fakeTasmota) Devices() []tasmota.Device { return f.devices }
func (f fakeTasmota) Device(hostname string) (tasmota.Device, bool) {
	for _, d := range f.devices {
		if d.Hostname == hostname {
			return d, true
		}
	}
	return tasmota.Device{}, false
}

func TestTasmota(t *testing.T) {
	get := func(deps Deps, target string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		NewHandler(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v %s", target, err, rec.Body.String())
		}
		return rec.Code, body
	}
	deps := Deps{Logger: testLogger(t), Checker: health.NewChecker("test")}

	if code, body := get(deps, "/api/tasmota/devices"); code != http.StatusServiceUnavailable || body["success"] != false {
		t.Fatalf("without monitor: %d %v", code, body)
	}

	deps.MQTT = fakeMQTT{mqtt.Status{Connected: true, Status: mqtt.StateConnected}}
	deps.Tasmota = fakeTasmota{[]tasmota.Device{{Hostname: "plug-1", IPAddress: "10.0.0.5", Uptime: "1T00:00:00", UptimeSec: 86400}}}

	code, body := get(deps, "/api/tasmota/devices")
	devices, _ := body["devices"].([]any)
	if code != http.StatusOK || body["count"] != float64(1) || len(devices) != 1 || body["timestamp"] == nil {
		t.Fatalf("devices: %d %v", code, body)
	}
	if d := devices[0].(map[string]any); d["hostname"] != "plug-1" || d["ipaddress"] != "10.0.0.5" || d["uptimeSec"] != float64(86400) {
		t.Fatalf("device JSON: %v", d)
	}

	if code, body := get(deps, "/api/tasmota/status"); code != http.StatusOK || body["connected"] != true || body["deviceCount"] != float64(1) {
		t.Fatalf("status: %d %v", code, body)
	}
	if code, body := get(deps, "/api/tasmota/device/plug-1"); code != http.StatusOK || body["device"] == nil {
		t.Fatalf("device: %d %v", code, body)
	}
	if code, body := get(deps, "/api/tasmota/device/missing"); code != http.StatusNotFound || body["error"] != "Device not found" {
		t.Fatalf("missing device: %d %v", code, body)
	}
}

type fakeWAN struct{ limit *int }

func (f fakeWAN) Status() wan.Status {
	ip := "203.0.113.10"
	return wan.Status{Enabled: true, Hostname: "home.duckdns.org", Sync: wan.SyncSynchronized,
		PublicIP: wan.Source{Status: wan.SourceOnline, IP: &ip}}
}

func (f fakeWAN) History(limit int) wan.History {
	*f.limit = limit
	return wan.History{Records: []wan.SyncRecord{{ID: 2, NewIP: "203.0.113.10"}}, Events: []wan.Event{}}
}

func TestWAN(t *testing.T) {
	get := func(deps Deps, target string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		NewHandler(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v %s", target, err, rec.Body.String())
		}
		return rec.Code, body
	}
	deps := Deps{Logger: testLogger(t), Checker: health.NewChecker("test")}
	if code, body := get(deps, "/api/wan/status"); code != http.StatusServiceUnavailable || body["success"] != false {
		t.Fatalf("without monitor: %d %v", code, body)
	}

	var limit int
	deps.WAN = fakeWAN{&limit}
	code, body := get(deps, "/api/wan/status")
	status, _ := body["status"].(map[string]any)
	if code != http.StatusOK || status["sync"] != "synchronized" || status["publicIp"].(map[string]any)["ip"] != "203.0.113.10" {
		t.Fatalf("status: %d %v", code, body)
	}

	code, body = get(deps, "/api/wan/history")
	if code != http.StatusOK || limit != 100 || len(body["syncRecords"].([]any)) != 1 || body["events"] == nil {
		t.Fatalf("history: %d %v (limit %d)", code, body, limit)
	}
	if code, _ = get(deps, "/api/wan/history?limit=0"); code != http.StatusOK || limit != 0 {
		t.Fatalf("limit=0: %d %d", code, limit)
	}
	if code, _ = get(deps, "/api/wan/history?limit=x"); code != http.StatusBadRequest {
		t.Fatalf("invalid limit: %d", code)
	}
}
