// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mqtt is the broker connection (paho autopaho, MQTT 5, as in
// smart-irrigation-service). It replaces backend/src/services/mqttService.js:
//
//   - last will: "Offline" (QoS 1, retained) on MQTT_LWT_TOPIC
//   - after every connect: "Online" (QoS 1, retained) on MQTT_LWT_TOPIC
//   - on shutdown: "Offline" (QoS 1, retained) before the disconnect
//
// The payloads follow the Tasmota LWT convention (Online/Offline). The
// Node.js implementation sent "offline" in lower case. The connection is
// established and kept in the background (retry every 5 seconds); the
// subscriptions are renewed after every connect.
package mqtt

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/noschvie/uptime-kuma-topstatus/internal/config"
	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
)

// Payloads on the LWT topic, as Tasmota's LWT (the Node.js implementation
// published "Online" on connect but "offline" as last will and on shutdown).
const (
	PayloadOnline  = "Online"
	PayloadOffline = "Offline"
)

// Connection states reported by Status, as in the Node.js implementation.
const (
	StateDisconnected = "disconnected"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateError        = "error"
)

// Timeouts of broker operations.
const (
	PublishTimeout    = 10 * time.Second
	subscribeTimeout  = 10 * time.Second
	disconnectTimeout = 2 * time.Second
	connectTimeout    = 30 * time.Second
)

// connectRetryDelay is the pause between connect attempts (a variable for
// the tests).
var connectRetryDelay = 5 * time.Second

// ErrNotConnected is returned by Publish and Subscribe without a connection.
var ErrNotConnected = errors.New("MQTT not connected")

// Status is the connection state, the body of GET /api/mqtt/status and of
// the mqtt_status event.
type Status struct {
	Connected bool   `json:"connected"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

// Handler receives the messages of a subscription. All handlers run in
// order on one goroutine; a slow handler delays the next message but not
// the connection.
type Handler func(topic string, payload []byte)

// Options of the client.
type Options struct {
	Config config.MQTTConfig
	Logger *logging.Logger
	// OnStatus is called on every change of the connection state.
	OnStatus func(Status)
}

type subscription struct {
	filter  string
	qos     byte
	handler Handler
}

type message struct {
	topic   string
	payload []byte
}

// Client is the broker connection. Use New, then Start.
type Client struct {
	o   Options
	url *url.URL

	mu     sync.RWMutex
	cm     *autopaho.ConnectionManager
	cancel context.CancelFunc
	status Status
	closed bool // after Close, late callbacks no longer change the status
	subs   []subscription

	msgs     chan message
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// New returns a client that is not connected. It fails for an invalid
// broker address.
func New(o Options) (*Client, error) {
	u, err := brokerURL(o.Config.Broker, o.Config.Port)
	if err != nil {
		return nil, err
	}
	if o.Config.Keepalive < 0 || o.Config.Keepalive > 65535 {
		return nil, fmt.Errorf("invalid MQTT keepalive %d", o.Config.Keepalive)
	}
	c := &Client{
		o:      o,
		url:    u,
		status: Status{Status: StateDisconnected},
		msgs:   make(chan message, 256),
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go c.dispatch()
	return c, nil
}

// brokerURL accepts a host ("broker.example.com", the Node.js format, with
// MQTT_PORT) or a URL ("mqtt://host:1883", "mqtts://host:8883",
// "ws://host/mqtt").
func brokerURL(broker string, port int) (*url.URL, error) {
	broker = strings.TrimSpace(broker)
	if broker == "" {
		return nil, errors.New("MQTT broker address is empty")
	}
	if !strings.Contains(broker, "://") {
		broker = "mqtt://" + net.JoinHostPort(strings.Trim(broker, "[]"), strconv.Itoa(port))
	}
	u, err := url.Parse(broker)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid MQTT broker address %q", broker)
	}
	switch u.Scheme {
	case "mqtt", "tcp", "mqtts", "ssl", "tls", "ws", "wss":
	default:
		return nil, fmt.Errorf("invalid MQTT broker address %q: unsupported scheme %q", broker, u.Scheme)
	}
	if u.Port() == "" && (u.Scheme == "mqtt" || u.Scheme == "tcp") {
		u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
	}
	return u, nil
}

// Start connects in the background and returns at once; the connection is
// retried until Close.
func (c *Client) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cm != nil {
		return errors.New("MQTT client already started")
	}
	cfg := c.o.Config
	log := c.o.Logger
	connCtx, cancel := context.WithCancel(context.Background())

	acfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{c.url},
		KeepAlive:                     uint16(cfg.Keepalive),
		CleanStartOnInitialConnection: true,
		ConnectRetryDelay:             connectRetryDelay,
		ConnectTimeout:                connectTimeout,
		ConnectUsername:               cfg.Username,
		WillMessage: &paho.WillMessage{
			Topic: cfg.LWTTopic, Payload: []byte(PayloadOffline), QoS: 1, Retain: true,
		},
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			log.Info("MQTT connected", "broker", c.url.Redacted())
			go c.onUp(connCtx, cm)
		},
		OnConnectionDown: func() bool {
			log.Warn("MQTT connection lost")
			c.setStatus(Status{Status: StateReconnecting})
			return true
		},
		OnConnectError: func(err error) {
			log.Warn("MQTT connect failed", "broker", c.url.Redacted(), "error", err)
			c.setStatus(Status{Status: StateError, Error: err.Error()})
		},
		ClientConfig: paho.ClientConfig{
			ClientID: cfg.ClientID,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				func(pr paho.PublishReceived) (bool, error) {
					select {
					case c.msgs <- message{topic: pr.Packet.Topic, payload: pr.Packet.Payload}:
					case <-connCtx.Done():
					}
					return true, nil
				},
			},
			OnClientError: func(err error) { log.Warn("MQTT client error", "error", err) },
			OnServerDisconnect: func(d *paho.Disconnect) {
				log.Warn("MQTT broker closed the connection", "reasonCode", d.ReasonCode)
			},
		},
	}
	if cfg.Username != "" || cfg.Password != "" {
		acfg.ConnectPassword = []byte(cfg.Password)
	}

	cm, err := autopaho.NewConnection(connCtx, acfg)
	if err != nil {
		cancel()
		return err
	}
	c.cm, c.cancel = cm, cancel
	log.Info("MQTT connecting", "broker", c.url.Redacted(), "clientId", cfg.ClientID)
	return nil
}

// onUp renews the subscriptions and publishes Online after every connect.
func (c *Client) onUp(ctx context.Context, cm *autopaho.ConnectionManager) {
	c.mu.RLock()
	subs := append([]subscription(nil), c.subs...)
	c.mu.RUnlock()

	if len(subs) > 0 {
		opts := make([]paho.SubscribeOptions, 0, len(subs))
		for _, s := range subs {
			opts = append(opts, paho.SubscribeOptions{Topic: s.filter, QoS: s.qos})
		}
		sctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
		_, err := cm.Subscribe(sctx, &paho.Subscribe{Subscriptions: opts})
		cancel()
		if err != nil {
			c.o.Logger.Error("MQTT subscribe failed", "error", err)
		}
	}
	if ctx.Err() != nil {
		return
	}

	pctx, cancel := context.WithTimeout(ctx, PublishTimeout)
	_, err := cm.Publish(pctx, &paho.Publish{
		Topic: c.o.Config.LWTTopic, Payload: []byte(PayloadOnline), QoS: 1, Retain: true,
	})
	cancel()
	if err != nil {
		c.o.Logger.Warn("MQTT publish of the online status failed", "topic", c.o.Config.LWTTopic, "error", err)
	}

	c.setStatus(Status{Connected: true, Status: StateConnected})

	// A subscription registered while connecting, e.g. by the handler of a
	// retained message delivered after the subscribe above, saw no
	// connection and was only registered: send it now. (A filter sent twice
	// replaces the broker's subscription; nothing is delivered twice.)
	c.mu.RLock()
	late := append([]subscription(nil), c.subs[len(subs):]...)
	c.mu.RUnlock()
	if len(late) > 0 {
		opts := make([]paho.SubscribeOptions, 0, len(late))
		for _, s := range late {
			opts = append(opts, paho.SubscribeOptions{Topic: s.filter, QoS: s.qos})
		}
		sctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
		_, err := cm.Subscribe(sctx, &paho.Subscribe{Subscriptions: opts})
		cancel()
		if err != nil {
			c.o.Logger.Error("MQTT subscribe failed", "error", err)
		}
	}
}

func (c *Client) setStatus(s Status) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	changed := c.status != s
	c.status = s
	c.mu.Unlock()
	if changed && c.o.OnStatus != nil {
		c.o.OnStatus(s)
	}
}

// Status returns the connection state.
func (c *Client) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.status
}

// Connected reports whether the broker connection is up.
func (c *Client) Connected() bool {
	return c.Status().Connected
}

// WaitConnected waits until the connection is up or ctx ends and reports
// whether it is up.
func (c *Client) WaitConnected(ctx context.Context) bool {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for !c.Connected() {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return true
}

// Subscribe registers handler for the topic filter (with + and #). The
// subscription is sent now when connected and again after every connect.
// Without a connection it is only registered and ErrNotConnected is not
// returned: it is sent with the next connect.
func (c *Client) Subscribe(ctx context.Context, filter string, qos byte, handler Handler) error {
	if err := validFilter(filter); err != nil {
		return err
	}
	c.mu.Lock()
	c.subs = append(c.subs, subscription{filter: filter, qos: qos, handler: handler})
	cm, connected := c.cm, c.status.Connected
	c.mu.Unlock()

	if cm == nil || !connected {
		return nil
	}
	sctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	if _, err := cm.Subscribe(sctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{{Topic: filter, QoS: qos}},
	}); err != nil {
		return fmt.Errorf("MQTT subscribe %s: %w", filter, err)
	}
	c.o.Logger.Debug("MQTT subscribed", "topic", filter)
	return nil
}

// Publish sends a message; for QoS 1 and 2 it waits for the broker's
// acknowledgement.
func (c *Client) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	c.mu.RLock()
	cm, connected := c.cm, c.status.Connected
	c.mu.RUnlock()
	if cm == nil || !connected {
		return ErrNotConnected
	}
	if _, err := cm.Publish(ctx, &paho.Publish{Topic: topic, QoS: qos, Retain: retain, Payload: payload}); err != nil {
		return fmt.Errorf("MQTT publish %s: %w", topic, err)
	}
	return nil
}

// Close publishes "Offline" on the LWT topic (the last will covers only an
// unexpected loss of the connection), disconnects and stops the delivery of
// messages.
func (c *Client) Close(ctx context.Context) {
	if c.Connected() {
		pctx, cancel := context.WithTimeout(ctx, disconnectTimeout)
		if err := c.Publish(pctx, c.o.Config.LWTTopic, []byte(PayloadOffline), 1, true); err != nil {
			c.o.Logger.Warn("MQTT publish of the offline status failed", "error", err)
		}
		cancel()
	}

	c.setStatus(Status{Status: StateDisconnected})
	c.mu.Lock()
	cm, cancel := c.cm, c.cancel
	c.cm, c.cancel = nil, nil
	c.closed = true
	c.mu.Unlock()
	if cm != nil {
		dctx, dcancel := context.WithTimeout(ctx, disconnectTimeout)
		_ = cm.Disconnect(dctx)
		dcancel()
		cancel()
		c.o.Logger.Info("MQTT disconnected")
	}

	c.stopOnce.Do(func() { close(c.stop) })
	<-c.done
}

func (c *Client) dispatch() {
	defer close(c.done)
	for {
		select {
		case m := <-c.msgs:
			c.deliver(m)
		case <-c.stop:
			return
		}
	}
}

func (c *Client) deliver(m message) {
	c.mu.RLock()
	var handlers []Handler
	for _, s := range c.subs {
		if Match(s.filter, m.topic) {
			handlers = append(handlers, s.handler)
		}
	}
	c.mu.RUnlock()

	for _, h := range handlers {
		func() {
			defer func() {
				if r := recover(); r != nil {
					c.o.Logger.Error("MQTT message handler panicked", "topic", m.topic, "panic", r)
				}
			}()
			h(m.topic, m.payload)
		}()
	}
}

// validFilter checks the wildcards of a topic filter.
func validFilter(filter string) error {
	if filter == "" {
		return errors.New("empty MQTT topic filter")
	}
	levels := strings.Split(filter, "/")
	for i, l := range levels {
		switch {
		case l == "#" && i != len(levels)-1:
			return fmt.Errorf("invalid MQTT topic filter %q: # must be the last level", filter)
		case l != "#" && l != "+" && strings.ContainsAny(l, "#+"):
			return fmt.Errorf("invalid MQTT topic filter %q: wildcards must fill a whole level", filter)
		}
	}
	return nil
}

// Match reports whether topic matches the filter (MQTT wildcards + and #).
// Topics starting with $ match only filters that start with $ as well.
func Match(filter, topic string) bool {
	if strings.HasPrefix(topic, "$") && !strings.HasPrefix(filter, "$") {
		return false
	}
	f := strings.Split(filter, "/")
	t := strings.Split(topic, "/")
	for i, level := range f {
		if level == "#" {
			return true
		}
		if i >= len(t) {
			return false
		}
		if level != "+" && level != t[i] {
			return false
		}
	}
	return len(f) == len(t)
}
