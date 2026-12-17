// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

const testMessageCenterID = "123e4567-e89b-12d3-a456-426614174000"

func testCollector(t *testing.T, handler http.Handler) (*Collector, *atomic.Bool) {
	t.Helper()
	unauthorized := &atomic.Bool{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read-only", http.StatusMethodNotAllowed)
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "reader" || password != "test-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if unauthorized.Load() {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	cfg := config.LoxoneMiniserver{
		ID: "ms-home", Site: "home", BaseURL: "https://192.168.10.77",
		Username: "reader", Password: "test-secret", Enabled: true,
		Timeout: 2 * time.Second, PollInterval: time.Minute, OfflineAfter: time.Minute,
		CPUWarnPercent: 90, TemperatureWarnC: 70, InsecureSkipVerify: true,
	}
	collector, err := NewCollector(cfg, logging.New(&strings.Builder{}, "error"))
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // test server has a self-signed certificate
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	collector.client = &http.Client{Transport: transport, Timeout: cfg.Timeout}
	t.Cleanup(transport.CloseIdleConnections)
	return collector, unauthorized
}

func TestCollectorPollAndHistory(t *testing.T) {
	var mu sync.Mutex
	busCounts := map[string]int{}
	collector, _ := testCollector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case cpuPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":"23.5"}}`)
		case heapPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":{"used":5000,"total":10000}}}`)
		case tasksPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":412}}`)
		case temperaturePath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":"48"}}`)
		case firmwarePath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":"15.3.2"}}`)
		case projectPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":"2026-12-12"}}`)
		case identityPath:
			fmt.Fprint(w, `{"msInfo":{"msName":"Kitchen","serialNr":"504F94ABCDEF","msType":"Miniserver Gen 2","projectName":"Haus","projectLocation":"Wien"},"controls":{"`+testMessageCenterID+`":{"name":"Message Center","type":"MessageCenter"}},"large":{"unused":[1,2,3]}}`)
		case "/jdev/sps/io/" + testMessageCenterID + "/getEntries/2":
			fmt.Fprint(w, `{"LL":{"code":"200","value":{"entries":[{"severity":3,"title":"Batterie schwach","device":"Fensterkontakt","room":"Bad","since":"2026-12-15T08:10:00Z"},{"severity":1,"title":"Info","open":false}]}}}`)
		default:
			if strings.HasPrefix(r.URL.Path, "/jdev/bus/") {
				mu.Lock()
				busCounts[r.URL.Path]++
				value := busCounts[r.URL.Path]
				mu.Unlock()
				fmt.Fprintf(w, `{"LL":{"code":"200","value":%d}}`, value)
				return
			}
			http.NotFound(w, r)
		}
	}))

	first := collector.Poll(context.Background())
	if first.Status != StatusOnline || first.Name != "Kitchen" ||
		first.Identity.SerialNumber == nil || *first.Identity.SerialNumber != "504F94ABCDEF" ||
		first.Identity.Firmware == nil || *first.Identity.Firmware != "15.3.2" ||
		first.Identity.ProjectVersion == nil || *first.Identity.ProjectVersion != "2026-12-12" ||
		first.Metrics.CPUPercent == nil || *first.Metrics.CPUPercent != 23.5 ||
		first.Metrics.HeapPercent == nil || *first.Metrics.HeapPercent != 50 ||
		first.Metrics.Tasks == nil || *first.Metrics.Tasks != 412 ||
		!first.HasMessageCenter || !first.MessageCenterKnown || len(first.Messages) != 1 ||
		first.Messages[0].Severity != 3 || first.Severity != SeverityError {
		t.Fatalf("unexpected first snapshot: %+v", first)
	}
	if first.ResponseTimeMs == nil || *first.ResponseTimeMs < 0 {
		t.Fatalf("missing response time: %+v", first.ResponseTimeMs)
	}

	second := collector.Poll(context.Background())
	if second.Metrics.BusErrorsDelta == nil || *second.Metrics.BusErrorsDelta != 4 {
		t.Fatalf("bus error delta = %v, want 4", second.Metrics.BusErrorsDelta)
	}
	history := collector.History()
	if len(history) != 2 || !history[0].Reachable || !history[1].Reachable {
		t.Fatalf("unexpected history: %+v", history)
	}
}

func TestCollectorFailureKeepsLastSnapshotAndMarksHistoryGap(t *testing.T) {
	collector, unauthorized := testCollector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == heapPath {
			fmt.Fprint(w, `{"LL":{"code":"200","value":{"used":100,"total":1000}}}`)
			return
		}
		fmt.Fprint(w, `{"LL":{"code":"200","value":1}}`)
	}))
	first := collector.Poll(context.Background())
	if first.Status != StatusOnline {
		t.Fatalf("initial poll: %+v", first)
	}
	unauthorized.Store(true)
	failed := collector.Poll(context.Background())
	if failed.Status != StatusUnauthorized || failed.LastSuccess == nil ||
		*failed.LastSuccess != *first.LastSuccess || failed.Metrics.CPUPercent == nil ||
		failed.LastError == nil || !strings.Contains(*failed.LastError, "authentication rejected") {
		t.Fatalf("failed poll discarded successful state: %+v", failed)
	}
	history := collector.History()
	if len(history) != 2 || history[1].Reachable || history[1].CPUPercent != nil {
		t.Fatalf("failed poll did not create an outage point: %+v", history)
	}
	encoded, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "test-secret") {
		t.Fatal("snapshot exposed the Miniserver password")
	}
}

func TestPrivateDialContextRejectsPublicAddresses(t *testing.T) {
	_, err := privateDialContext(context.Background(), "tcp", "203.0.113.10:443")
	if err == nil || !strings.Contains(err.Error(), "non-private") {
		t.Fatalf("public target was not rejected: %v", err)
	}
}

func TestUnsupportedEndpointsAreDisabledFor24Hours(t *testing.T) {
	var temperatureRequests atomic.Int32
	collector, _ := testCollector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case cpuPath, tasksPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":10}}`)
		case heapPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":{"used":100,"total":1000}}}`)
		case temperaturePath:
			temperatureRequests.Add(1)
			fmt.Fprint(w, `{"LL":{"code":404,"value":"unsupported"}}`)
		case firmwarePath, projectPath:
			fmt.Fprint(w, `{"LL":{"code":"200","value":"1.0"}}`)
		case identityPath:
			fmt.Fprint(w, `{}`)
		default:
			fmt.Fprint(w, `{"LL":{"code":"200","value":0}}`)
		}
	}))
	first := collector.Poll(context.Background())
	second := collector.Poll(context.Background())
	if first.Status != StatusOnline || second.Status != StatusOnline ||
		first.Metrics.TemperatureC != nil || second.Metrics.TemperatureC != nil ||
		first.LastError != nil || second.LastError != nil || temperatureRequests.Load() != 1 {
		t.Fatalf("unsupported temperature endpoint was not handled: first=%+v second=%+v requests=%d",
			first, second, temperatureRequests.Load())
	}
}

func TestSeverityBeforeFirstSuccess(t *testing.T) {
	collector, _ := testCollector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	start := time.Now()
	collector.startedAt = start
	collector.now = func() time.Time { return start.Add(30 * time.Second) }
	if s := collector.Poll(context.Background()); s.Status != StatusUnreachable || s.Severity != SeverityWarning {
		t.Fatalf("within OfflineAfter: %s/%s, want unreachable/warning", s.Status, s.Severity)
	}
	collector.now = func() time.Time { return start.Add(2 * time.Minute) }
	if s := collector.Snapshot(); s.Severity != SeverityError {
		t.Fatalf("after OfflineAfter: %s, want error", s.Severity)
	}
}

func TestPollWithLoxoneResponseFormats(t *testing.T) {
	collector, _ := testCollector(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case cpuPath:
			fmt.Fprint(w, `{"LL":{"control":"dev/sys/cpu","value":"12%","Code":"200"}}`)
		case heapPath:
			fmt.Fprint(w, `{"LL":{"control":"dev/sys/heap","value":"37336kB","Code":"200"}}`)
		case temperaturePath:
			fmt.Fprint(w, `{"LL":{"control":"dev/sys/temperature","value":"","Code":"404"}}`)
		default:
			fmt.Fprint(w, `{"LL":{"value":"0","Code":"200"}}`)
		}
	}))
	s := collector.Poll(context.Background())
	if s.Status != StatusOnline || s.Metrics.CPUPercent == nil || *s.Metrics.CPUPercent != 12 ||
		s.Metrics.HeapUsedKB == nil || *s.Metrics.HeapUsedKB != 37336 || s.Metrics.HeapPercent != nil ||
		s.Metrics.TemperatureC != nil {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
}
