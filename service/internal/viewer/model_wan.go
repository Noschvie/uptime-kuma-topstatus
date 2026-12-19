// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"fmt"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/wan"
)

// WANMonitor is the part of the WAN and DDNS monitor the viewer uses.
type WANMonitor interface {
	Status() wan.Status
	History(limit int) wan.History
}

// wanHistoryRows is the number of sync records and events shown.
const wanHistoryRows = 20

// wanView is the WAN / DDNS tab.
type wanView struct {
	Available   bool // false without a monitor
	Enabled     bool // DDNS_HOSTNAME set
	Hostname    string
	Sync        string // CSS class of the pill
	SyncLabel   string
	SyncMessage string
	SyncSince   string
	CheckedAt   string
	Settings    string
	Sources     []wanSourceView
	Summary     []metricView
	Records     []wanRecordView
	Events      []wanEventView
}

// wanSourceView is the tile of one address.
type wanSourceView struct {
	Label       string
	Detail      string
	Status      string // CSS class
	StatusLabel string
	IP          string
	LastSuccess string
	LastChange  string
	Error       string
}

type wanRecordView struct {
	DetectedAt string
	Trigger    string
	PreviousIP string
	NewIP      string
	Result     string // CSS class
	ResultText string
	SyncedAt   string
	Duration   string
}

type wanEventView struct {
	Time    string
	Kind    string // CSS class: online, unavailable or ""
	Label   string
	Message string
}

// syncPills maps a sync state to the pill class and label.
var syncPills = map[string][2]string{
	wan.SyncSynchronized: {"online", "Synchronized"},
	wan.SyncPending:      {"pending", "Pending"},
	wan.SyncDelayed:      {"unavailable", "Delayed"},
	wan.SyncFailed:       {"unavailable", "Failed"},
	wan.SyncUnknown:      {"", "Unknown"},
}

var sourcePills = map[string][2]string{
	wan.SourceOnline:      {"online", "Online"},
	wan.SourceUnavailable: {"unavailable", "Unavailable"},
	wan.SourceDisabled:    {"disabled", "Not configured"},
	wan.SourceUnknown:     {"", "Waiting"},
}

var eventLabels = map[string]string{
	wan.EventPublicIPChanged:   "Public IP changed",
	wan.EventWANIPChanged:      "WAN IP changed",
	wan.EventDNSIPChanged:      "DNS record changed",
	wan.EventSyncCompleted:     "Sync completed",
	wan.EventSyncDelayed:       "Sync delayed",
	wan.EventSourceUnavailable: "Source unavailable",
	wan.EventSourceRecovered:   "Source recovered",
}

var eventKinds = map[string]string{
	wan.EventSyncCompleted:     "online",
	wan.EventSourceRecovered:   "online",
	wan.EventSyncDelayed:       "unavailable",
	wan.EventSourceUnavailable: "unavailable",
	wan.EventPublicIPChanged:   "pending",
}

func pill(m map[string][2]string, key string) (string, string) {
	if p, ok := m[key]; ok {
		return p[0], p[1]
	}
	return "", key
}

func (v *Viewer) wanView() wanView {
	if v.o.WAN == nil {
		return wanView{}
	}
	s := v.o.WAN.Status()
	wv := wanView{Available: true, Enabled: s.Enabled, Hostname: s.Hostname}
	if !s.Enabled {
		return wv
	}
	wv.Sync, wv.SyncLabel = pill(syncPills, s.Sync)
	wv.SyncMessage = s.SyncMessage
	if s.SyncSince != nil {
		wv.SyncSince = v.formatTime(s.SyncSince, "")
	}
	wv.CheckedAt = v.formatTime(s.CheckedAt, "Not checked yet")
	wv.Settings = fmt.Sprintf("Checked every %s (every minute while pending) · delayed after %s",
		humanSeconds(s.IntervalSeconds), humanSeconds(s.SyncTimeoutSeconds))

	pfDetail := "Interface " + s.Interface
	if s.PfsenseInstance != "" {
		pfDetail = s.PfsenseInstance + " · interface " + s.Interface
	}
	wv.Sources = []wanSourceView{
		v.wanSource("pfSense WAN IP", pfDetail, s.PfsenseWAN),
		v.wanSource("Public IP", "As seen from the internet", s.PublicIP),
		// Only the hostname, so the subtitle fits on one line; the name
		// server stays in /api/wan/status.
		v.wanSource("Dynamic DNS IP", s.Hostname, s.DNS),
	}

	lastChange, lastSync, duration := "None recorded", "None recorded", "—"
	if s.LastChange != nil {
		lastChange = v.formatTime(&s.LastChange.DetectedAt, "")
	}
	if s.LastSync != nil {
		lastSync = v.formatTime(s.LastSync.SyncedAt, "")
		duration = durationText(s.LastSync.DurationSeconds)
	}
	wv.Summary = []metricView{
		{"Last public IP change", lastChange},
		{"Last synchronization", lastSync},
		{"Synchronization duration", duration},
	}
	if c := s.Current; c != nil {
		wv.Summary = append(wv.Summary, metricView{"Waiting since", v.formatTime(&c.DetectedAt, "")})
	}

	h := v.o.WAN.History(wanHistoryRows)
	for _, r := range h.Records {
		wv.Records = append(wv.Records, v.wanRecord(r))
	}
	for _, e := range h.Events {
		kind := eventKinds[e.Type]
		label := eventLabels[e.Type]
		if label == "" {
			label = e.Type
		}
		wv.Events = append(wv.Events, wanEventView{
			Time: v.formatTime(&e.Time, ""), Kind: kind, Label: label, Message: e.Message,
		})
	}
	return wv
}

func (v *Viewer) wanSource(label, detail string, src wan.Source) wanSourceView {
	sv := wanSourceView{
		Label: label, Detail: detail,
		IP:          deref(src.IP),
		LastSuccess: v.formatTime(src.LastSuccess, "—"),
		LastChange:  v.formatTime(src.LastChange, "—"),
		Error:       deref(src.LastError),
	}
	sv.Status, sv.StatusLabel = pill(sourcePills, src.Status)
	if sv.IP == "" {
		sv.IP = "—"
	}
	if src.Status == wan.SourceDisabled {
		sv.Detail = "Set WAN_PFSENSE_INSTANCE to show the WAN address"
	}
	return sv
}

func (v *Viewer) wanRecord(r wan.SyncRecord) wanRecordView {
	rv := wanRecordView{
		DetectedAt: v.formatTime(&r.DetectedAt, ""),
		Trigger:    "IP change",
		PreviousIP: deref(r.PreviousIP),
		NewIP:      r.NewIP,
		SyncedAt:   v.formatTime(r.SyncedAt, "—"),
		Duration:   durationText(r.DurationSeconds),
	}
	if r.Trigger == wan.TriggerMismatch {
		rv.Trigger = "Mismatch"
	}
	if rv.PreviousIP == "" {
		rv.PreviousIP = "—"
	}
	switch r.Result {
	case wan.ResultSynchronized:
		rv.Result, rv.ResultText = "online", "Synchronized"
		if r.Delayed {
			rv.Result, rv.ResultText = "pending", "Synchronized late"
		}
	case wan.ResultPending:
		rv.Result, rv.ResultText = "pending", "Pending"
		if r.Delayed {
			rv.Result, rv.ResultText = "unavailable", "Delayed"
		}
	case wan.ResultSuperseded:
		rv.Result, rv.ResultText = "", "Superseded"
	default:
		rv.ResultText = r.Result
	}
	return rv
}

// durationText renders seconds as "42s", "3m 5s" or "1h 2m".
func durationText(seconds *float64) string {
	if seconds == nil {
		return "—"
	}
	d := time.Duration(*seconds * float64(time.Second)).Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func humanSeconds(n int) string {
	if n%60 == 0 && n >= 60 {
		return fmt.Sprintf("%d min", n/60)
	}
	return fmt.Sprintf("%d s", n)
}

// noticeKind is the notice colour of a sync state (the CSS class of its pill).
func noticeKind(pill string) string {
	switch pill {
	case "online":
		return "good"
	case "pending":
		return "warn"
	case "unavailable":
		return "bad"
	}
	return "info"
}
