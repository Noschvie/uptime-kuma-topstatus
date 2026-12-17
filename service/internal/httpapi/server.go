// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package httpapi is the HTTP server: REST API under /api, the WebSocket
// endpoint and the web GUI (package viewer).
package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/health"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/loxone"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
	"github.com/noschvie/uptime-kuma-topstatus/internal/viewer"
	"github.com/noschvie/uptime-kuma-topstatus/internal/wan"
)

// Deps are the components the routes read from. A nil component answers
// 503, as the Node.js routes did before the service was created.
type Deps struct {
	Logger     *logging.Logger
	Checker    *health.Checker
	MQTT       MQTTStatus
	UptimeKuma UptimeKumaResults
	Pfsense    PfsenseDevices
	Loxone     LoxoneSites
	Tasmota    TasmotaDevices
	WAN        WANMonitor
	// WebSocket serves GET /ws (live events for the web GUI).
	WebSocket http.Handler
	// Viewer serves the web GUI on viewer.Routes.
	Viewer http.Handler
}

// LoxoneSites is the read-only Loxone monitor interface used by the API.
type LoxoneSites interface {
	Enabled() bool
	Sites() []loxone.Site
	History(id string) ([]loxone.HistoryPoint, bool)
}

// PfsenseDevices is the part of the pfSense monitor the routes use.
type PfsenseDevices interface {
	Enabled() bool
	Snapshots() []pfsense.Snapshot
}

// WANMonitor is the part of the WAN and DDNS monitor the routes use.
type WANMonitor interface {
	Status() wan.Status
	History(limit int) wan.History
}

// TasmotaDevices is the part of the Tasmota monitor the routes use.
type TasmotaDevices interface {
	Devices() []tasmota.Device
	Device(hostname string) (tasmota.Device, bool)
}

// UptimeKumaResults is the part of the Uptime Kuma poller the routes use.
type UptimeKumaResults interface {
	Latest() (uptimekuma.Metrics, bool)
	History() []uptimekuma.HistoryEntry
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

	// GET /api/metrics: last Uptime Kuma result and MQTT state, as Node.js:
	// {"metrics": {...} or {}, "mqtt_status": "Online"|"Offline", "connected": bool}
	mux.HandleFunc("GET /api/metrics", func(w http.ResponseWriter, r *http.Request) {
		if deps.MQTT == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{"error": "MQTT Service nicht verfügbar"})
			return
		}
		var metrics any = struct{}{}
		if deps.UptimeKuma != nil {
			if m, ok := deps.UptimeKuma.Latest(); ok {
				metrics = m
			}
		}
		connected := deps.MQTT.Status().Connected
		mqttStatus := "Offline"
		if connected {
			mqttStatus = "Online"
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"metrics": metrics, "mqtt_status": mqttStatus, "connected": connected,
		})
	})

	// GET /api/metrics/history: {"history": [...], "count": n}
	mux.HandleFunc("GET /api/metrics/history", func(w http.ResponseWriter, r *http.Request) {
		history := []uptimekuma.HistoryEntry{}
		if deps.UptimeKuma != nil {
			history = deps.UptimeKuma.History()
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{"history": history, "count": len(history)})
	})

	if deps.WebSocket != nil {
		mux.Handle("GET /ws", deps.WebSocket)
	}
	if deps.Viewer != nil {
		for _, pattern := range viewer.Routes {
			mux.Handle(pattern, deps.Viewer)
		}
	}

	// GET /api/pfsense/devices: {"success", "enabled", "devices", "timestamp"}
	mux.HandleFunc("GET /api/pfsense/devices", func(w http.ResponseWriter, r *http.Request) {
		if deps.Pfsense == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{
				"success": false, "error": "pfSense collector not ready", "devices": []pfsense.Snapshot{},
			})
			return
		}
		devices := deps.Pfsense.Snapshots()
		if devices == nil {
			devices = []pfsense.Snapshot{}
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"success":   true,
			"enabled":   deps.Pfsense.Enabled(),
			"devices":   devices,
			"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	})

	// GET /api/loxone/sites: credential-free site summaries and snapshots.
	mux.HandleFunc("GET /api/loxone/sites", func(w http.ResponseWriter, r *http.Request) {
		if deps.Loxone == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{
				"success": false, "error": "Loxone monitor not ready", "enabled": false, "sites": []loxone.Site{},
			})
			return
		}
		sites := deps.Loxone.Sites()
		if sites == nil {
			sites = []loxone.Site{}
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"success": true, "enabled": deps.Loxone.Enabled(), "sites": sites,
			"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	})

	// GET /api/loxone/miniservers/{id}/history: one Miniserver's 24-hour ring buffer.
	mux.HandleFunc("GET /api/loxone/miniservers/{id}/history", func(w http.ResponseWriter, r *http.Request) {
		if deps.Loxone == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "Loxone monitor not ready"})
			return
		}
		history, ok := deps.Loxone.History(r.PathValue("id"))
		if !ok {
			writeJSON(w, logger, http.StatusNotFound, map[string]any{"success": false, "error": "Miniserver not found"})
			return
		}
		if history == nil {
			history = []loxone.HistoryPoint{}
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"success": true, "id": r.PathValue("id"), "history": history, "count": len(history),
		})
	})

	// GET /api/tasmota/devices: {"success", "count", "devices", "timestamp"}
	mux.HandleFunc("GET /api/tasmota/devices", func(w http.ResponseWriter, r *http.Request) {
		if deps.Tasmota == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{
				"success": false, "error": "Tasmota Monitor not ready", "devices": []tasmota.Device{},
			})
			return
		}
		devices := deps.Tasmota.Devices()
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"success":   true,
			"count":     len(devices),
			"devices":   devices,
			"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	})

	// GET /api/tasmota/status: {"success", "connected", "deviceCount", "mqtt"}
	mux.HandleFunc("GET /api/tasmota/status", func(w http.ResponseWriter, r *http.Request) {
		status := mqtt.Status{Status: mqtt.StateDisconnected}
		if deps.MQTT != nil {
			status = deps.MQTT.Status()
		}
		count := 0
		if deps.Tasmota != nil {
			count = len(deps.Tasmota.Devices())
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{
			"success": true, "connected": status.Connected, "deviceCount": count, "mqtt": status,
		})
	})

	// GET /api/tasmota/device/{hostname}: {"success", "device"}, 404 if not listed
	mux.HandleFunc("GET /api/tasmota/device/{hostname}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Tasmota == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "Tasmota Monitor not ready"})
			return
		}
		device, ok := deps.Tasmota.Device(r.PathValue("hostname"))
		if !ok {
			writeJSON(w, logger, http.StatusNotFound, map[string]any{"success": false, "error": "Device not found"})
			return
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{"success": true, "device": device})
	})

	// GET /api/wan/status: {"success", "status"}; status.enabled is false
	// without DDNS_HOSTNAME
	mux.HandleFunc("GET /api/wan/status", func(w http.ResponseWriter, r *http.Request) {
		if deps.WAN == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "WAN monitor not ready"})
			return
		}
		writeJSON(w, logger, http.StatusOK, map[string]any{"success": true, "status": deps.WAN.Status()})
	})

	// GET /api/wan/history?limit=n: {"success", "syncRecords", "events"},
	// newest first (default limit 100)
	mux.HandleFunc("GET /api/wan/history", func(w http.ResponseWriter, r *http.Request) {
		if deps.WAN == nil {
			writeJSON(w, logger, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "WAN monitor not ready"})
			return
		}
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				writeJSON(w, logger, http.StatusBadRequest, map[string]any{"success": false, "error": "limit must be a number >= 0 (0 = all)"})
				return
			}
			limit = n
		}
		h := deps.WAN.History(limit)
		writeJSON(w, logger, http.StatusOK, map[string]any{"success": true, "syncRecords": h.Records, "events": h.Events})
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
