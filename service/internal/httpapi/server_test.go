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
)

func TestHealth(t *testing.T) {
	logger, err := logging.NewLogger()
	if err != nil {
		t.Fatal(err)
	}
	checker := health.NewChecker("test")
	handler := NewHandler(logger, checker)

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
