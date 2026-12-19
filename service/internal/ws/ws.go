// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ws is the WebSocket endpoint (GET /ws) that replaces Socket.IO.
// It follows the hub of smart-irrigation-service: it only broadcasts, every
// event goes as one JSON text message {"type": "...", "data": {...}} to
// every connected client, and messages from clients are ignored. A new
// client first receives the current state (Options.Initial), so the
// request_mqtt_status round trip of Socket.IO is no longer needed.
//
// Events (the Socket.IO event names of the Node.js implementation):
//
//	metrics_update          Uptime Kuma result
//	metrics_history         {"history": [...]}, on connect
//	mqtt_status             {"connected", "status", "error"}
//	pfsense_devices_update  {"devices": [...], "timestamp"}
//	tasmota_devices_update  {"devices": [...], "count", "timestamp"}
//	wan_status_update       WAN and DDNS status (package wan), if enabled
//	loxone_sites_update     Loxone sites and Miniserver state
package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// Event types.
const (
	TypeMetricsUpdate        = "metrics_update"
	TypeMetricsHistory       = "metrics_history"
	TypeMQTTStatus           = "mqtt_status"
	TypePfsenseDevicesUpdate = "pfsense_devices_update"
	TypeTasmotaDevicesUpdate = "tasmota_devices_update"
	TypeWANStatusUpdate      = "wan_status_update"
	TypeLoxoneSitesUpdate    = "loxone_sites_update"
)

// Message is one event.
type Message struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// queue is the number of messages buffered per client; a client that falls
// further behind is disconnected. A variable for the tests.
var queue = 64

// writeTimeout limits one write to a client.
var writeTimeout = 10 * time.Second

type client struct {
	send chan []byte
	conn *websocket.Conn
}

// Options of the hub.
type Options struct {
	Logger *logging.Logger
	// Initial returns the messages a new client receives first.
	Initial func() []Message
	// OriginPatterns are the hosts allowed to open a connection from a page
	// of another origin (see websocket.AcceptOptions). Same-origin requests
	// are always accepted.
	OriginPatterns []string
}

// Hub accepts WebSocket clients and broadcasts to them.
type Hub struct {
	o Options

	mu      sync.Mutex
	clients map[*client]struct{}
	closed  bool
	wg      sync.WaitGroup
}

// NewHub returns a hub without clients.
func NewHub(o Options) *Hub {
	return &Hub{o: o, clients: map[*client]struct{}{}}
}

// Clients returns the number of connected clients.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Broadcast sends an event to every client. It never blocks.
func (h *Hub) Broadcast(typ string, data any) {
	b, err := json.Marshal(Message{Type: typ, Data: data})
	if err != nil {
		h.o.Logger.Error("WebSocket message not encoded", "type", typ, "error", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		h.enqueue(c, b)
	}
}

// enqueue queues b for c, or drops a client that is too slow; h.mu must be
// held.
func (h *Hub) enqueue(c *client, b []byte) {
	select {
	case c.send <- b:
	default:
		h.o.Logger.Warn("WebSocket client too slow, disconnected")
		h.remove(c)
		go c.conn.Close(websocket.StatusPolicyViolation, "too slow")
	}
}

// remove drops c; h.mu must be held.
func (h *Hub) remove(c *client) {
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
}

// ServeHTTP upgrades the request to a WebSocket connection.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.o.OriginPatterns})
	if err != nil {
		h.o.Logger.Debug("WebSocket upgrade rejected", "remote", r.RemoteAddr, "error", err)
		return
	}

	// The current state, encoded before the hub is locked (Initial reads
	// other components).
	var initial [][]byte
	if h.o.Initial != nil {
		for _, m := range h.o.Initial() {
			b, err := json.Marshal(m)
			if err != nil {
				h.o.Logger.Error("WebSocket message not encoded", "type", m.Type, "error", err)
				continue
			}
			initial = append(initial, b)
		}
	}

	c := &client{send: make(chan []byte, queue+len(initial)), conn: conn}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close(websocket.StatusGoingAway, "shutting down")
		return
	}
	h.clients[c] = struct{}{}
	// Queued in the same lock as the registration: no broadcast can come
	// before the state it updates.
	for _, b := range initial {
		c.send <- b
	}
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()
	h.o.Logger.Info("Web client connected", "remote", r.RemoteAddr)

	// Reading detects the close of the client; its messages are read and
	// ignored (CloseRead would close the connection on the first one).
	conn.SetReadLimit(4096)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	defer func() {
		h.mu.Lock()
		h.remove(c)
		h.mu.Unlock()
		_ = conn.CloseNow()
		h.o.Logger.Info("Web client disconnected", "remote", r.RemoteAddr)
	}()
	for {
		select {
		case b, ok := <-c.send:
			if !ok {
				_ = conn.Close(websocket.StatusGoingAway, "")
				return
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// Close disconnects every client and rejects new ones. http.Server's
// Shutdown does not close hijacked connections, so call it before.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for c := range h.clients {
		h.remove(c)
	}
	h.mu.Unlock()
	h.wg.Wait()
}
