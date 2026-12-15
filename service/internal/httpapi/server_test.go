// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/noschvie/uptime-kuma-topstatus/internal/health"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
)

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
