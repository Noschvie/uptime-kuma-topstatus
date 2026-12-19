// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package viewer is the web GUI of the service, rendered with templ and
// updated with htmx. It replaces the React frontend (phase 2 of the Go
// migration, #5).
//
// Pages and fragments are rendered on the server. static/viewer.js listens
// on the WebSocket (GET /ws) and turns every message into a DOM event
// "tks:<type>" on <body>; the fragments reload themselves on these events
// (hx-trigger="tks:metrics_update from:body").
package viewer

//go:generate go tool templ generate

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/uptime-kuma-topstatus/internal/logging"
	"github.com/noschvie/uptime-kuma-topstatus/internal/mqtt"
	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
	"github.com/noschvie/uptime-kuma-topstatus/internal/uptimekuma"
)

//go:embed static
var embedded embed.FS

// UptimeKuma is the part of the Uptime Kuma poller the viewer uses.
type UptimeKuma interface {
	Latest() (uptimekuma.Metrics, bool)
	State() (lastSuccess time.Time, lastError string)
}

// PfsenseDevices is the part of the pfSense monitor the viewer uses.
type PfsenseDevices interface {
	Enabled() bool
	Snapshots() []pfsense.Snapshot
}

// TasmotaDevices is the part of the Tasmota monitor the viewer uses.
type TasmotaDevices interface {
	Devices() []tasmota.Device
	LastUpdate() time.Time
}

// MQTTStatus is the part of the MQTT client the viewer uses.
type MQTTStatus interface {
	Status() mqtt.Status
}

// Options are the components the viewer reads from. A nil component is
// shown as not available.
type Options struct {
	Logger     *logging.Logger
	Version    string
	UptimeKuma UptimeKuma
	MQTT       MQTTStatus
	Pfsense    PfsenseDevices
	Tasmota    TasmotaDevices
	WAN        WANMonitor
	Loxone     LoxoneMonitor
	// Location of the times shown; default time.Local (TZ).
	Location *time.Location
}

// Viewer serves the pages, the fragments and the static files.
type Viewer struct {
	o      Options
	static fs.FS
	// hashes of the static files, for cache busting: /static/x?h=<hash>
	hashes map[string]string
	mux    *http.ServeMux
}

// Routes are the patterns the viewer serves; the HTTP server mounts the
// viewer on each of them.
var Routes = []string{"GET /{$}", "GET /pfsense", "GET /tasmota", "GET /wan", "GET /loxone", "GET /loxone/{site}", "GET /ui/", "GET /static/"}

// timeLayout is the format of the times shown (local time).
const timeLayout = "02.01.2006, 15:04:05"

// New returns the viewer.
func New(o Options) *Viewer {
	if o.Location == nil {
		o.Location = time.Local
	}
	static, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err) // the directory is embedded, so this cannot happen
	}
	v := &Viewer{o: o, static: static, hashes: map[string]string{}}
	err = fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		v.hashes[p] = hex.EncodeToString(sum[:6])
		return nil
	})
	if err != nil {
		panic(err)
	}

	v.mux = http.NewServeMux()
	v.mux.HandleFunc("GET /{$}", v.handleUptimePage)
	v.mux.HandleFunc("GET /ui/uptime", v.handleUptimeFragment)
	v.mux.HandleFunc("GET /pfsense", v.handlePfsensePage)
	v.mux.HandleFunc("GET /ui/pfsense", v.handlePfsenseFragment)
	v.mux.HandleFunc("GET /tasmota", v.handleTasmotaPage)
	v.mux.HandleFunc("GET /ui/tasmota", v.handleTasmotaFragment)
	v.mux.HandleFunc("GET /wan", v.handleWANPage)
	v.mux.HandleFunc("GET /ui/wan", v.handleWANFragment)
	v.mux.HandleFunc("GET /loxone", v.handleLoxonePage)
	v.mux.HandleFunc("GET /loxone/{site}", v.handleLoxoneSitePage)
	v.mux.HandleFunc("GET /ui/loxone", v.handleLoxoneFragment)
	v.mux.HandleFunc("GET /ui/loxone/{site}", v.handleLoxoneSiteFragment)
	v.mux.HandleFunc("GET /ui/mqtt", v.handleMQTTFragment)
	v.mux.Handle("GET /static/", http.StripPrefix("/static/", v.staticHandler()))
	return v
}

// ServeHTTP implements http.Handler.
func (v *Viewer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mux.ServeHTTP(w, r)
}

// asset is the URL of a static file, with its content hash so that browsers
// fetch it again after an update.
func (v *Viewer) asset(name string) string {
	if h, ok := v.hashes[name]; ok {
		return "/static/" + name + "?h=" + h
	}
	return "/static/" + name
}

func (v *Viewer) staticHandler() http.Handler {
	files := http.FileServerFS(v.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean(r.URL.Path)
		h, ok := v.hashes[name]
		if !ok {
			http.NotFound(w, r) // also directories: no listings
			return
		}
		if r.URL.Query().Get("h") == h {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		files.ServeHTTP(w, r)
	})
}

func (v *Viewer) layoutData(active string) layoutData {
	return layoutData{
		Version: v.o.Version, Active: active, MQTT: v.mqttView(),
		ShowLoxone: v.o.Loxone != nil && v.o.Loxone.Enabled(), asset: v.asset,
	}
}

func (v *Viewer) handleUptimePage(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, uptimePage(v.layoutData("uptime"), v.uptimeView()))
}

func (v *Viewer) handleUptimeFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, uptimeSection(v.uptimeView()))
}

func (v *Viewer) handlePfsensePage(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, pfsensePage(v.layoutData("pfsense"), v.pfsenseView()))
}

func (v *Viewer) handlePfsenseFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, pfsenseSection(v.pfsenseView()))
}

func (v *Viewer) handleTasmotaPage(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, tasmotaPage(v.layoutData("tasmota"), v.tasmotaView(r.URL.Query())))
}

func (v *Viewer) handleTasmotaFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, tasmotaSection(v.tasmotaView(r.URL.Query())))
}

func (v *Viewer) handleWANPage(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, wanPage(v.layoutData("wan"), v.wanView()))
}

func (v *Viewer) handleWANFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, wanSection(v.wanView()))
}

func (v *Viewer) handleLoxonePage(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, loxonePage(v.layoutData("loxone"), v.loxoneOverview(r.URL.Query())))
}

func (v *Viewer) handleLoxoneFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, loxoneSection(v.loxoneOverview(r.URL.Query())))
}

func (v *Viewer) handleLoxoneSitePage(w http.ResponseWriter, r *http.Request) {
	view := v.loxoneDashboard(r.PathValue("site"))
	if !view.Found {
		http.NotFound(w, r)
		return
	}
	v.render(w, r, loxoneSitePage(v.layoutData("loxone"), view))
}

func (v *Viewer) handleLoxoneSiteFragment(w http.ResponseWriter, r *http.Request) {
	view := v.loxoneDashboard(r.PathValue("site"))
	if !view.Found {
		http.NotFound(w, r)
		return
	}
	v.render(w, r, loxoneSiteSection(view))
}

func (v *Viewer) handleMQTTFragment(w http.ResponseWriter, r *http.Request) {
	v.render(w, r, mqttBadge(v.mqttView()))
}

func (v *Viewer) render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := c.Render(r.Context(), w); err != nil && v.o.Logger != nil {
		v.o.Logger.Debug("rendering page failed", logging.Any("path", r.URL.Path), logging.Any("error", err))
	}
}

func (v *Viewer) mqttView() mqttView {
	if v.o.MQTT == nil {
		return mqttView{Status: "not available"}
	}
	s := v.o.MQTT.Status()
	return mqttView{Connected: s.Connected, Status: s.Status}
}

func (v *Viewer) uptimeView() uptimeView {
	if v.o.UptimeKuma == nil {
		return uptimeView{LastError: "Uptime Kuma poller not available"}
	}
	m, ok := v.o.UptimeKuma.Latest()
	lastSuccess, lastError := v.o.UptimeKuma.State()
	uv := uptimeView{HasData: ok, Metrics: m, LastError: lastError}
	if !lastSuccess.IsZero() {
		uv.LastUpdate = lastSuccess.In(v.o.Location).Format(timeLayout)
	}
	return uv
}
