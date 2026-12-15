// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package httpapi is the HTTP server: REST API under /api, later the
// WebSocket endpoint and the embedded frontend.
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/health"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// NewServer returns the HTTP server on WEB_HOST:WEB_PORT.
func NewServer(cfg *config.Config, logger *logging.Logger, checker *health.Checker) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf("%s:%d", cfg.Web.Host, cfg.Web.Port),
		Handler:           NewHandler(logger, checker),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

// NewHandler returns the routes of the server.
func NewHandler(logger *logging.Logger, checker *health.Checker) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		report := checker.Report()
		status := http.StatusOK
		if !report.Healthy() {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, logger, status, report)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, logger *logging.Logger, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Debug("writing response failed", logging.Any("error", err))
	}
}
