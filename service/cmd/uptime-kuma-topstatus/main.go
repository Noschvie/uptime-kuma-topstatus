// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command uptime-kuma-topstatus is the Go service of Uptime Kuma Topstatus:
// configuration, logging, the MQTT connection, the Uptime Kuma poller, the
// pfSense collector, the Tasmota device list, the WAN and DDNS monitor, the
// REST API, the WebSocket
// (GET /ws), the web GUI (templ + htmx) and the graceful shutdown.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/health"
	"github.com/noschvie/uptime-kuma-topstatus/internal/httpapi"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/loxone"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
	"github.com/noschvie/uptime-kuma-topstatus/internal/viewer"
	"github.com/noschvie/uptime-kuma-topstatus/internal/wan"
	"github.com/noschvie/uptime-kuma-topstatus/internal/ws"
)

// Version is set at build time via -ldflags
var Version = "dev"

// shutdownTimeout bounds the graceful shutdown (the Node.js implementation
// forced the exit after 10 s; docker compose waits stop_grace_period).
const shutdownTimeout = 10 * time.Second

// mqttStartWait bounds the wait for the broker before the first poll.
const mqttStartWait = 10 * time.Second

func main() {
	// Handle subcommands first
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(Version)
			os.Exit(0)
		case "healthcheck":
			// Docker HEALTHCHECK: the distroless image has no shell or curl
			os.Exit(healthcheck())
		}
	}

	// The image may set APP_VERSION from the image tag; a version baked in
	// via -ldflags takes precedence.
	if v := os.Getenv("APP_VERSION"); Version == "dev" && v != "" {
		Version = v
	}

	os.Exit(run())
}

func run() int {
	// .env first, so LOG_FORMAT and LOG_LEVEL from it apply to the logger
	config.LoadEnvFile()

	logger, err := logging.NewLogger()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		return 1
	}
	defer logger.Close()

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", logging.Any("error", err))
		return 1
	}

	logger.Info("uptime-kuma-topstatus starting",
		logging.Any("version", Version),
		logging.Any("logFormat", cfg.LogFormat),
		logging.Any("logLevel", cfg.LogLevel),
		logging.Any("mqttBroker", cfg.MQTT.Broker),
		logging.Any("webPort", cfg.Web.Port),
		logging.Any("pfsenseInstances", len(cfg.Pfsense.Instances)),
		logging.Any("wanMonitoring", cfg.WAN.Enabled))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	checker := health.NewChecker(Version)

	pfsenseMonitor, err := pfsense.NewMonitor(cfg.Pfsense, logger)
	if err != nil {
		logger.Error("invalid pfSense configuration", logging.Any("error", err))
		return 1
	}
	loxoneMonitor, err := loxone.NewMonitor(cfg.Loxone, logger)
	if err != nil {
		logger.Error("invalid Loxone configuration", logging.Any("error", err))
		return 1
	}

	// The WebSocket hub (GET /ws) replaces Socket.IO. A new client first
	// gets the current state; the components below broadcast their changes.
	var mqttClient *mqtt.Client
	var kuma *uptimekuma.Poller
	var tasmotaMonitor *tasmota.Monitor
	var wanMonitor *wan.Monitor
	var wanNotifier *wan.Notifier
	hub := ws.NewHub(ws.Options{
		Logger: logger,
		Initial: func() []ws.Message {
			var msgs []ws.Message
			if m, ok := kuma.Latest(); ok {
				msgs = append(msgs, ws.Message{Type: ws.TypeMetricsUpdate, Data: m})
			}
			if history := kuma.History(); len(history) > 0 {
				msgs = append(msgs, ws.Message{Type: ws.TypeMetricsHistory, Data: map[string]any{"history": history}})
			}
			msgs = append(msgs,
				ws.Message{Type: ws.TypePfsenseDevicesUpdate, Data: pfsenseUpdate(pfsenseMonitor.Snapshots())},
				ws.Message{Type: ws.TypeTasmotaDevicesUpdate, Data: tasmotaUpdate(tasmotaMonitor.Devices())},
				ws.Message{Type: ws.TypeMQTTStatus, Data: mqttClient.Status()})
			if loxoneMonitor.Enabled() {
				msgs = append(msgs, ws.Message{Type: ws.TypeLoxoneSitesUpdate, Data: loxoneUpdate(loxoneMonitor.Sites())})
			}
			if wanMonitor.Enabled() {
				msgs = append(msgs, ws.Message{Type: ws.TypeWANStatusUpdate, Data: wanMonitor.Status()})
			}
			return msgs
		},
	})

	// MQTT connects in the background and retries; the service starts also
	// while the broker is unreachable (/api/health reports it).
	mqttClient, err = mqtt.New(mqtt.Options{
		Config: cfg.MQTT,
		Logger: logger,
		OnStatus: func(s mqtt.Status) {
			logger.Debug("MQTT status changed", logging.Any("status", s.Status))
			hub.Broadcast(ws.TypeMQTTStatus, s)
			if s.Connected {
				// WAN events queued while the broker was unreachable
				go wanNotifier.Flush()
			}
		},
	})
	if err != nil {
		logger.Error("invalid MQTT configuration", logging.Any("error", err))
		return 1
	}
	checker.Register("mqtt", func() (bool, map[string]any) {
		connected := mqttClient.Connected()
		return connected, map[string]any{"mqttConnected": connected}
	})
	// Before Start, so OnStatus finds it.
	wanNotifier = &wan.Notifier{MQTT: mqttClient, Topic: cfg.WAN.MQTTTopic, Logger: logger}
	if err := mqttClient.Start(); err != nil {
		logger.Error("failed to start MQTT", logging.Any("error", err))
		return 1
	}

	kuma = uptimekuma.New(uptimekuma.Options{
		Config:   cfg.UptimeKuma,
		Topic:    cfg.MQTT.Topic,
		QoS:      cfg.MQTT.QoS,
		MQTT:     mqttClient,
		Logger:   logger,
		OnUpdate: func(m uptimekuma.Metrics) { hub.Broadcast(ws.TypeMetricsUpdate, m) },
	})
	pollCtx, stopPolling := context.WithCancel(context.Background())
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		// Like Node.js, the first poll waits for the broker, so its result is
		// published; after mqttStartWait the poller starts anyway.
		waitCtx, cancel := context.WithTimeout(pollCtx, mqttStartWait)
		mqttClient.WaitConnected(waitCtx)
		cancel()
		kuma.Run(pollCtx)
	}()

	// Tasmota devices report via MQTT; the subscriptions are sent with
	// every connect.
	tasmotaMonitor = tasmota.New(tasmota.Options{
		Config: cfg.Tasmota,
		MQTT:   mqttClient,
		Logger: logger,
		OnUpdate: func(devices []tasmota.Device) {
			hub.Broadcast(ws.TypeTasmotaDevicesUpdate, tasmotaUpdate(devices))
		},
	})
	if err := tasmotaMonitor.Start(pollCtx); err != nil {
		logger.Error("failed to start the Tasmota monitor", logging.Any("error", err))
		stopPolling()
		return 1
	}

	pfsenseDone := make(chan struct{})
	go func() {
		defer close(pfsenseDone)
		pfsenseMonitor.Run(pollCtx, func(s []pfsense.Snapshot) {
			hub.Broadcast(ws.TypePfsenseDevicesUpdate, pfsenseUpdate(s))
		})
	}()

	loxoneDone := make(chan struct{})
	go func() {
		defer close(loxoneDone)
		loxoneMonitor.Run(pollCtx, func(s []loxone.Site) {
			hub.Broadcast(ws.TypeLoxoneSitesUpdate, loxoneUpdate(s))
		})
	}()

	// WAN and DDNS monitoring (read-only), enabled by DDNS_HOSTNAME. The WAN
	// address is read through the configured pfSense instance; events and
	// the status go to MQTT (WAN_MQTT_TOPIC) for notifications.
	wanOpts := wan.Options{
		Config: cfg.WAN,
		Logger: logger,
		OnUpdate: func(s wan.Status) {
			hub.Broadcast(ws.TypeWANStatusUpdate, s)
			wanNotifier.Status(s)
		},
		OnEvent: func(e wan.Event) { wanNotifier.Event(cfg.WAN.Hostname, e) },
	}
	if cfg.WAN.PfsenseInstance != "" {
		if c := pfsenseMonitor.Collector(cfg.WAN.PfsenseInstance); c != nil {
			wanOpts.Pfsense = c
		}
	}
	wanMonitor = wan.New(wanOpts)
	wanDone := make(chan struct{})
	go func() {
		defer close(wanDone)
		wanMonitor.Run(pollCtx)
	}()

	httpServer := httpapi.NewServer(cfg, httpapi.Deps{
		Logger: logger, Checker: checker, MQTT: mqttClient, UptimeKuma: kuma, Pfsense: pfsenseMonitor,
		Loxone: loxoneMonitor, Tasmota: tasmotaMonitor, WAN: wanMonitor, WebSocket: hub,
		Viewer: viewer.New(viewer.Options{
			Logger: logger, Version: Version, UptimeKuma: kuma, MQTT: mqttClient, Pfsense: pfsenseMonitor,
			Loxone: loxoneMonitor, Tasmota: tasmotaMonitor, WAN: wanMonitor,
		}),
	})

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server starting", logging.Any("address", httpServer.Addr))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	checker.SetReady()
	logger.Info("uptime-kuma-topstatus started")

	exitCode := 0
	select {
	case <-ctx.Done():
		logger.Info("received signal, shutting down gracefully")
	case err := <-serverErr:
		logger.Error("http server error", logging.Any("error", err))
		exitCode = 1
	}
	stop()

	stopPolling()
	<-pollDone
	<-pfsenseDone
	<-loxoneDone
	<-wanDone
	tasmotaMonitor.Close()

	// Shutdown does not close WebSocket connections
	hub.Close()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("error shutting down http server", logging.Any("error", err))
		exitCode = 1
	}
	mqttClient.Close(shutdownCtx)

	logger.Info("graceful shutdown complete")
	return exitCode
}

func loxoneUpdate(sites []loxone.Site) map[string]any {
	return map[string]any{
		"sites": sites, "count": len(sites),
		"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}

// pfsenseUpdate is the data of pfsense_devices_update, as in Node.js.
func pfsenseUpdate(devices []pfsense.Snapshot) map[string]any {
	return map[string]any{
		"devices":   devices,
		"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}

// tasmotaUpdate is the data of tasmota_devices_update, as in Node.js.
func tasmotaUpdate(devices []tasmota.Device) map[string]any {
	return map[string]any{
		"devices":   devices,
		"count":     len(devices),
		"timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}

// healthcheck queries the service's own /api/health endpoint, prints the
// report (Docker keeps it in the health log: docker inspect, .State.Health.Log)
// and returns the process exit code: 0 for HTTP 200, 1 otherwise.
func healthcheck() int {
	port := strings.TrimSpace(os.Getenv("WEB_PORT"))
	if port == "" {
		port = "5000"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/api/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	io.Copy(os.Stdout, resp.Body)
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health status", resp.StatusCode)
		return 1
	}
	return 0
}
