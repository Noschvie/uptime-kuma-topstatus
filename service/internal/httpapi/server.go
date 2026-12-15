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
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
)

// Deps are the components the routes read from. A nil component answers
// 503, as the Node.js routes did before the service was created.
type Deps struct {
	Logger  *logging.Logger
	Checker *health.Checker
	MQTT    MQTTStatus
}

// MQTTStatus is the part of the MQTT client the routes use.
type MQTTStatus interface {
	Status() mqtt.Status
}

// NewServer returns the HTTP server on WEB_HOST:WEB_PORT.
func NewServer(cfg *config.Config, deps Deps) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf("%s:%d", cfg.Web.Host, cfg.Web.Port),
		Handler:           NewHandler(deps),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

// NewHandler returns the routes of the server.
func NewHandler(deps Deps) http.Handler {
	logger := deps.Logger
	mux := http.NewServeMux()

	// GET /api/health: 200 when started and every component is ready, else 503
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		report := deps.Checker.Report()
		status := http.StatusOK
		if !report.Healthy() {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, logger, status, report)
	})

	// GET /api/mqtt/status: {"success": true, "connected": ..., "status": ...}
	mux.HandleFunc("GET /api/mqtt/status", func(w http.ResponseWriter, r *http.Request) {
		if deps.MQTT == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{
				"success": false, "error": "MQTT Service not ready", "connected": false,
			})
			return
		}
		writeJSON(w, logger, http.StatusOK, struct {
			Success bool `json:"success"`
			mqtt.Status
		}{true, deps.MQTT.Status()})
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
