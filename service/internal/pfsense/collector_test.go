// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package pfsense

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

const apiKey = "secret-key"

const systemBody = `{"code":200,"status":"ok","response_id":"SUCCESS","data":{"temp_c":48.1,"cpu_usage":6.75,"mem_usage":14,"swap_usage":0,"disk_usage":1,"mbuf_usage":null,"cpu_load_avg":[0.21,0.17,0.12],"cpu_model":"Intel Celeron J4125","cpu_count":4}}`

const packagesBody = `{"code":200,"response_id":"SUCCESS","data":[
	{"name":"haproxy","installed_version":"0.61","latest_version":"0.62","update_available":true},
	{"name":"pfBlockerNG-devel","installed_version":"3.2","latest_version":"3.2","update_available":false}]}`

// fakePfsense is a pfSense REST API over TLS. Handlers per path can be
// replaced while it runs.
type fakePfsense struct {
	*httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests atomic.Int32
	caPath   string
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}
}

func newFakePfsense(t *testing.T) *fakePfsense {
	t.Helper()
	f := &fakePfsense{handlers: map[string]http.HandlerFunc{
		SystemPath:   respond(http.StatusOK, systemBody),
		PackagesPath: respond(http.StatusOK, packagesBody),
	}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if r.Header.Get("X-API-Key") != apiKey {
			respond(http.StatusUnauthorized, `{"code":401,"message":"bad key `+r.Header.Get("X-API-Key")+`"}`)(w, r)
			return
		}
		if accept := r.Header.Get("Accept"); accept != "" {
			respond(http.StatusNotAcceptable, `{"code":406}`)(w, r)
			return
		}
		f.mu.Lock()
		h := f.handlers[r.URL.Path]
		f.mu.Unlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.Close)

	f.caPath = filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.Certificate().Raw})
	if err := os.WriteFile(f.caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fakePfsense) set(path string, h http.HandlerFunc) {
	f.mu.Lock()
	f.handlers[path] = h
	f.mu.Unlock()
}

// logBuffer captures the log of a collector.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func newCollector(t *testing.T, inst config.PfsenseInstance) (*Collector, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	logger := logging.New(logs, "debug")
	c, err := NewCollector(inst, logger)
	if err != nil {
		t.Fatal(err)
	}
	return c, logs
}

func instance(f *fakePfsense) config.PfsenseInstance {
	return config.PfsenseInstance{
		ID: "test", Name: "Test", BaseURL: f.URL + "/", APIKey: apiKey, Enabled: true,
		CACertPath: f.caPath, Timeout: 2 * time.Second, PollInterval: 10 * time.Millisecond,
	}
}

func ptr[T any](v T) *T { return &v }

func TestPollCollectsMetricsAndPackages(t *testing.T) {
	f := newFakePfsense(t)
	c, _ := newCollector(t, instance(f))
	s := c.Poll(context.Background())

	if s.Status != StatusOnline || s.LastSuccess == nil || s.LastError != nil {
		t.Fatalf("status %+v", s)
	}
	want := Metrics{
		TemperatureC: ptr(48.1), CPUUsagePercent: ptr(6.75), MemoryUsagePercent: ptr(14.0),
		SwapUsagePercent: ptr(0.0), DiskUsagePercent: ptr(1.0), MbufUsagePercent: nil,
		CPULoadAverage: []*float64{ptr(0.21), ptr(0.17), ptr(0.12)},
		CPUModel:       ptr("Intel Celeron J4125"), CPUCount: ptr(4),
	}
	gotJSON, _ := json.Marshal(s.Metrics)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("metrics\n got %s\nwant %s", gotJSON, wantJSON)
	}

	pu := s.PackageUpdates
	if pu.Status != StatusOnline || pu.LastError != nil || pu.LastSuccess == nil || *pu.LastSuccess != pu.Data.Timestamp {
		t.Fatalf("package updates %+v", pu)
	}
	if _, err := time.Parse(time.RFC3339, pu.Data.Timestamp); err != nil {
		t.Fatal(err)
	}
	pkgJSON, _ := json.Marshal(pu.Data.Packages)
	if string(pkgJSON) != `[{"name":"haproxy","version":"0.61","available_version":"0.62","update_available":true},`+
		`{"name":"pfBlockerNG-devel","version":"3.2","available_version":"3.2","update_available":false}]` {
		t.Fatalf("packages %s", pkgJSON)
	}
	if pu.Data.PackagesTotal != 2 || pu.Data.UpdatesAvailable != 1 {
		t.Fatalf("counts %+v", pu.Data)
	}
	if *s.Hostname != strings.TrimPrefix(f.URL, "https://") {
		t.Fatalf("hostname %s", *s.Hostname)
	}
	if n := f.requests.Load(); n != 2 {
		t.Fatalf("%d requests", n)
	}
}

func TestSnapshotJSON(t *testing.T) {
	c, _ := newCollector(t, config.PfsenseInstance{ID: "off", Name: "Off", BaseURL: "https://fw.example:8443"})
	b, _ := json.Marshal(c.Snapshot())
	want := `{"id":"off","name":"Off","hostname":"fw.example:8443","enabled":false,"status":"disabled","lastSuccess":null,` +
		`"lastError":"pfSense integration is disabled","metrics":null,"packageUpdates":{"status":"disabled","lastSuccess":null,` +
		`"lastError":"pfSense integration is disabled","data":null}}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
	if s := c.Poll(context.Background()); s.Status != StatusDisabled {
		t.Fatalf("a disabled instance must not poll: %+v", s)
	}
}

func TestFlatResponseAndInvalidEnvelope(t *testing.T) {
	f := newFakePfsense(t)
	c, _ := newCollector(t, instance(f))

	f.set(SystemPath, respond(http.StatusOK, `{"temp_c":40,"mbuf_usage":null}`))
	s := c.Poll(context.Background())
	if s.Status != StatusOnline || *s.Metrics.TemperatureC != 40 || s.Metrics.MbufUsagePercent != nil {
		t.Fatalf("flat response %+v", s)
	}

	f.set(SystemPath, respond(http.StatusOK, `{"code":200,"data":null}`))
	s = c.Poll(context.Background())
	if s.Status != StatusUnavailable || !strings.Contains(*s.LastError, "Invalid pfSense API response data") {
		t.Fatalf("invalid envelope %+v", s)
	}
	if s.Metrics == nil {
		t.Fatal("the last metrics must be kept")
	}
}

func TestEmptyPackagesAndMissingLatestVersion(t *testing.T) {
	f := newFakePfsense(t)
	c, _ := newCollector(t, instance(f))
	for _, data := range []string{`[]`, `[{"name":"pkg","installed_version":"1","update_available":true}]`} {
		f.set(PackagesPath, respond(http.StatusOK, `{"data":`+data+`}`))
		pu := c.Poll(context.Background()).PackageUpdates
		if pu.Status != StatusOnline {
			t.Fatalf("%s: %+v", data, pu)
		}
		if data != `[]` && pu.Data.Packages[0].AvailableVersion != nil {
			t.Fatalf("available_version must be null: %+v", pu.Data.Packages[0])
		}
	}
}

func TestInvalidPackageResponses(t *testing.T) {
	for _, body := range []string{
		`null`, `{"data":null}`, `{"code":500,"data":[]}`, `{"response_id":"ERROR","data":[]}`,
		`{"data":[{"name":"pkg","installed_version":"1","update_available":"false"}]}`,
		`{"data":[{"name":"pkg","installed_version":"1","latest_version":"","update_available":false}]}`,
		`{"data":[{"name":"pkg","update_available":false}]}`,
		`{"data":[{"name":" ","installed_version":"1","update_available":false}]}`,
		`{"data":[` + `{"name":"a","installed_version":"1","update_available":false},` +
			`{"name":"a","installed_version":"2","update_available":false}]}`,
		`not json`,
	} {
		f := newFakePfsense(t)
		f.set(PackagesPath, respond(http.StatusOK, body))
		c, logs := newCollector(t, instance(f))
		s := c.Poll(context.Background())
		pu := s.PackageUpdates
		if s.Status != StatusOnline || pu.Status != StatusUnavailable || pu.Data != nil || pu.LastSuccess != nil ||
			!strings.Contains(strings.ToLower(*pu.LastError), "invalid response") {
			t.Errorf("%s: %+v / %+v", body, s, pu)
		}
		if !strings.Contains(logs.String(), "pfSense package poll failed") {
			t.Errorf("%s: failure not logged", body)
		}
	}
}

func TestPackageFailureKeepsLastResultAndRecoversIndependently(t *testing.T) {
	f := newFakePfsense(t)
	c, logs := newCollector(t, instance(f))
	first := c.Poll(context.Background())

	f.set(PackagesPath, respond(http.StatusUnauthorized, `{"api_key":"`+apiKey+`","message":"key `+apiKey+` rejected"}`))
	failed := c.Poll(context.Background())
	if failed.Status != StatusOnline || failed.PackageUpdates.Status != StatusUnavailable ||
		!strings.Contains(*failed.PackageUpdates.LastError, "HTTP 401") ||
		failed.PackageUpdates.Data != first.PackageUpdates.Data ||
		*failed.PackageUpdates.LastSuccess != *first.PackageUpdates.LastSuccess {
		t.Fatalf("failed %+v", failed.PackageUpdates)
	}
	if strings.Contains(logs.String(), apiKey) {
		t.Fatalf("the API key leaked into the log:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "[REDACTED]") {
		t.Fatal("the response details must be logged")
	}

	f.set(PackagesPath, respond(http.StatusOK, packagesBody))
	f.set(SystemPath, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Write([]byte(systemBody))
	})
	inst := instance(f)
	inst.Timeout = 100 * time.Millisecond
	c.cfg = inst
	c.client.Timeout = inst.Timeout
	recovered := c.Poll(context.Background())
	if recovered.Status != StatusUnavailable || !strings.Contains(*recovered.LastError, "timed out") {
		t.Fatalf("system %+v", recovered)
	}
	if recovered.PackageUpdates.Status != StatusOnline || recovered.PackageUpdates.LastError != nil {
		t.Fatalf("packages %+v", recovered.PackageUpdates)
	}
}

func TestConnectionFailures(t *testing.T) {
	// refused: a closed port
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().String()
	l.Close()

	for _, tt := range []struct{ baseURL, want string }{
		{"https://" + closed, "refused"},
	} {
		c, _ := newCollector(t, config.PfsenseInstance{ID: "x", Name: "X", BaseURL: tt.baseURL, APIKey: apiKey,
			Enabled: true, Timeout: 2 * time.Second, PollInterval: time.Minute})
		s := c.Poll(context.Background())
		if s.Status != StatusUnavailable || s.PackageUpdates.Status != StatusUnavailable ||
			!strings.Contains(*s.PackageUpdates.LastError, tt.want) || s.PackageUpdates.Data != nil {
			t.Errorf("%s: %+v / %+v", tt.baseURL, s, s.PackageUpdates)
		}
	}
}

func TestFailureMessage(t *testing.T) {
	wrap := func(err error) error { return &requestError{err: fmt.Errorf("get: %w", err)} }
	for _, tt := range []struct {
		err  error
		want string
	}{
		{&requestError{status: 503}, "pfSense API returned HTTP 503"},
		{invalid("Invalid pfSense API response"), "pfSense API returned an invalid response: Invalid pfSense API response"},
		{wrap(context.DeadlineExceeded), "pfSense API request timed out"},
		{wrap(&net.DNSError{Err: "no such host", Name: "fw", IsNotFound: true}), "Could not resolve the pfSense hostname"},
		{wrap(&net.DNSError{Err: "server misbehaving", Name: "fw", IsTemporary: true}), "Temporary DNS lookup failure for the pfSense hostname"},
		{wrap(syscall.ECONNREFUSED), "pfSense connection was refused"},
		{wrap(syscall.ECONNRESET), "pfSense connection was reset"},
		{wrap(syscall.ENETUNREACH), "pfSense network is unreachable"},
		{wrap(syscall.EHOSTUNREACH), "pfSense host is unreachable"},
		{wrap(x509.UnknownAuthorityError{}), "pfSense TLS certificate validation failed"},
		{wrap(errors.New("something else")), "pfSense API request failed"},
	} {
		if got := failureMessage(tt.err); got != tt.want {
			t.Errorf("%v: got %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestTLSVerification(t *testing.T) {
	f := newFakePfsense(t)

	// System trust store: the test certificate is not trusted
	inst := instance(f)
	inst.CACertPath = ""
	c, _ := newCollector(t, inst)
	if s := c.Poll(context.Background()); s.Status != StatusUnavailable ||
		*s.LastError != "pfSense TLS certificate validation failed" {
		t.Fatalf("untrusted certificate: %+v", s)
	}
	if f.requests.Load() != 0 {
		t.Fatal("no request may reach the server over an untrusted connection")
	}

	// Explicit opt-in
	inst.InsecureSkipVerify = true
	c, logs := newCollector(t, inst)
	if s := c.Poll(context.Background()); s.Status != StatusOnline {
		t.Fatalf("insecure: %+v", s)
	}
	if !strings.Contains(logs.String(), "verification is disabled") {
		t.Fatal("skipping the verification must be logged")
	}

	// Unreadable CA file stops the start
	inst = instance(f)
	inst.CACertPath = filepath.Join(t.TempDir(), "missing.pem")
	if _, err := NewCollector(inst, logging.New(&logBuffer{}, "info")); err == nil {
		t.Fatal("a missing CA file must fail")
	}
	empty := filepath.Join(t.TempDir(), "empty.pem")
	os.WriteFile(empty, []byte("no pem"), 0o600)
	inst.CACertPath = empty
	if _, err := NewCollector(inst, logging.New(&logBuffer{}, "info")); err == nil {
		t.Fatal("a CA file without certificate must fail")
	}
}

func TestInvalidConfigurationMakesNoRequest(t *testing.T) {
	f := newFakePfsense(t)
	for _, tt := range []struct{ baseURL, key, want string }{
		{"not a URL", apiKey, "Invalid pfSense base URL"},
		{"http://pfsense.example.test", apiKey, "must use HTTPS"},
		{"https://user:password@pfsense.example.test", apiKey, "must use HTTPS"},
		{"https://pfsense.example.test?x=1", apiKey, "must use HTTPS"},
		{"https://pfsense.example.test#f", apiKey, "must use HTTPS"},
		{"", "", `Missing pfSense base URL and API key for instance "test"`},
		{f.URL, "", "Missing pfSense API key"},
	} {
		inst := instance(f)
		inst.BaseURL, inst.APIKey = tt.baseURL, tt.key
		c, _ := newCollector(t, inst)
		s := c.Poll(context.Background())
		if s.Status != StatusUnavailable || s.PackageUpdates.Status != StatusUnavailable ||
			!strings.Contains(*s.LastError, tt.want) || !strings.Contains(*s.PackageUpdates.LastError, tt.want) {
			t.Errorf("%q: %+v", tt.baseURL, s)
		}
	}
	if n := f.requests.Load(); n != 0 {
		t.Fatalf("%d requests for invalid configurations", n)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	f := newFakePfsense(t)
	f.set(SystemPath, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	c, _ := newCollector(t, instance(f))
	if s := c.Poll(context.Background()); *s.LastError != "pfSense API returned HTTP 302" {
		t.Fatalf("%+v", s)
	}
}

func TestMonitorRun(t *testing.T) {
	f := newFakePfsense(t)
	on := instance(f)
	off := config.PfsenseInstance{ID: "off", Name: "Off"}
	m, err := NewMonitor(config.PfsenseConfig{Instances: []config.PfsenseInstance{on, off}}, logging.New(&logBuffer{}, "info"))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Enabled() {
		t.Fatal("instances are configured")
	}

	ctx, cancel := context.WithCancel(context.Background())
	var updates atomic.Int32
	done := make(chan struct{})
	go func() {
		m.Run(ctx, func(s []Snapshot) {
			if len(s) == 2 && s[0].Status == StatusOnline && s[1].Status == StatusDisabled {
				updates.Add(1)
			}
		})
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for updates.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatal("no repeated updates")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}

	empty, _ := NewMonitor(config.PfsenseConfig{}, logging.New(&logBuffer{}, "info"))
	if empty.Enabled() || len(empty.Snapshots()) != 0 {
		t.Fatal("no instances")
	}
}

func TestSanitize(t *testing.T) {
	got := sanitize(map[string]any{
		"api_key": "x", "Authorization": "Bearer y", "message": "key " + apiKey + " bad",
		"nested": map[string]any{"list": []any{apiKey, 1.0}},
		"long":   strings.Repeat("a", 2100),
	}, apiKey, 0).(map[string]any)
	if got["api_key"] != "[REDACTED]" || got["Authorization"] != "[REDACTED]" || got["message"] != "key [REDACTED] bad" {
		t.Fatalf("%v", got)
	}
	if l := got["nested"].(map[string]any)["list"].([]any); l[0] != "[REDACTED]" || l[1] != 1.0 {
		t.Fatalf("%v", l)
	}
	if s := got["long"].(string); !strings.HasSuffix(s, "… [truncated]") || len(s) > 2100 {
		t.Fatalf("long string not truncated: %d", len(s))
	}
	deep := any("x")
	for range 7 {
		deep = map[string]any{"d": deep}
	}
	b, _ := json.Marshal(sanitize(deep, "", 0))
	if !strings.Contains(string(b), "[truncated]") {
		t.Fatalf("deep value not truncated: %s", b)
	}
}

func TestInterfaceIPv4(t *testing.T) {
	f := newFakePfsense(t)
	f.mu.Lock()
	f.handlers[InterfacesPath] = respond(http.StatusOK, `{"code":200,"data":[
		{"name":"lan","descr":"LAN","hwif":"igb1","ipaddr":"10.0.0.1"},
		{"name":"wan","descr":"WAN","hwif":"igb0","ipaddr":"192.168.8.2"},
		{"name":"opt1","descr":"VPN","hwif":"ovpns1","ipaddr":""}]}`)
	f.mu.Unlock()
	c, logs := newCollector(t, instance(f))

	for _, iface := range []string{"wan", "WAN", "igb0"} {
		if ip, err := c.InterfaceIPv4(context.Background(), iface); err != nil || ip != "192.168.8.2" {
			t.Fatalf("%s: got %q, %v", iface, ip, err)
		}
	}
	if _, err := c.InterfaceIPv4(context.Background(), "vpn"); err == nil || !strings.Contains(err.Error(), "no IPv4") {
		t.Fatalf("expected no IPv4, got %v", err)
	}
	if _, err := c.InterfaceIPv4(context.Background(), "opt9"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found, got %v", err)
	}

	f.mu.Lock()
	f.handlers[InterfacesPath] = respond(http.StatusForbidden, `{"code":403}`)
	f.mu.Unlock()
	_, err := c.InterfaceIPv4(context.Background(), "wan")
	if err == nil || err.Error() != "pfSense API returned HTTP 403" {
		t.Fatalf("unexpected error %v", err)
	}
	if strings.Contains(logs.String(), apiKey) {
		t.Fatal("API key in the log")
	}

	if m, err := NewMonitor(config.PfsenseConfig{Instances: []config.PfsenseInstance{instance(f)}},
		logging.New(&logBuffer{}, "info")); err != nil || m.Collector("test") == nil || m.Collector("x") != nil {
		t.Fatalf("Monitor.Collector: %v", err)
	}
}
