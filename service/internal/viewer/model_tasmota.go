// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"cmp"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/noschvie/uptime-kuma-topstatus/internal/tasmota"
)

// tasmotaView is the Tasmota tab.
type tasmotaView struct {
	Available  bool // false without a monitor
	Devices    []tasmotaRow
	LastUpdate string // local time of the last STATE message
	Sort       string
	Desc       bool
}

// tasmotaRow is one line of the device table.
type tasmotaRow struct {
	DeviceName string
	Version    string
	Hostname   string
	IPAddress  string
	WebUI      templ.SafeURL // http://<ip>/ when the address is an IP
	Uptime     string
}

// tasmotaColumn is a sortable column of the table.
type tasmotaColumn struct {
	Key, Label string
	Numeric    bool // right-aligned
}

var tasmotaColumns = []tasmotaColumn{
	{Key: "name", Label: "Device name"},
	{Key: "version", Label: "Version"},
	{Key: "hostname", Label: "Hostname"},
	{Key: "ip", Label: "IP address"},
	{Key: "uptime", Label: "Uptime", Numeric: true},
}

// tasmotaSort reads ?sort= and ?dir= (default: host name, ascending).
func tasmotaSort(q url.Values) (string, bool) {
	key := q.Get("sort")
	if !slices.ContainsFunc(tasmotaColumns, func(c tasmotaColumn) bool { return c.Key == key }) {
		key = "hostname"
	}
	return key, q.Get("dir") == "desc"
}

func (v tasmotaView) CountText() string {
	return "Devices: " + strconv.Itoa(len(v.Devices))
}

// query is the sort query of the current view.
func (v tasmotaView) query() string {
	return sortQuery(v.Sort, v.Desc)
}

// FragmentURL reloads the table with the current sorting.
func (v tasmotaView) FragmentURL() string {
	return "/ui/tasmota?" + v.query()
}

// SortLink is the page URL that sorts by the column: ascending, or
// descending when the column is sorted ascending already.
func (v tasmotaView) SortLink(c tasmotaColumn) string {
	return sortQuery(c.Key, v.Sort == c.Key && !v.Desc)
}

// AriaSort is the aria-sort value of a column header.
func (v tasmotaView) AriaSort(c tasmotaColumn) string {
	switch {
	case v.Sort != c.Key:
		return "none"
	case v.Desc:
		return "descending"
	default:
		return "ascending"
	}
}

func sortQuery(key string, desc bool) string {
	dir := "asc"
	if desc {
		dir = "desc"
	}
	return "sort=" + url.QueryEscape(key) + "&dir=" + dir
}

func (v *Viewer) tasmotaView(q url.Values) tasmotaView {
	key, desc := tasmotaSort(q)
	tv := tasmotaView{Sort: key, Desc: desc}
	if v.o.Tasmota == nil {
		return tv
	}
	tv.Available = true
	if t := v.o.Tasmota.LastUpdate(); !t.IsZero() {
		tv.LastUpdate = t.In(v.o.Location).Format(timeLayout)
	}
	devices := v.o.Tasmota.Devices()
	sortDevices(devices, key, desc)
	for _, d := range devices {
		row := tasmotaRow{
			DeviceName: d.DeviceName,
			Version:    d.Version,
			Hostname:   d.Hostname,
			IPAddress:  d.IPAddress,
			Uptime:     d.Uptime,
		}
		// Only a parsed address becomes a link, so the discovery message
		// cannot inject a URL.
		if addr, err := netip.ParseAddr(d.IPAddress); err == nil {
			host := addr.String()
			if addr.Is6() {
				host = "[" + host + "]"
			}
			row.WebUI = templ.SafeURL("http://" + host + "/")
		}
		tv.Devices = append(tv.Devices, row)
	}
	return tv
}

// sortDevices sorts by the column; ties by host name.
func sortDevices(devices []tasmota.Device, key string, desc bool) {
	slices.SortStableFunc(devices, func(a, b tasmota.Device) int {
		var c int
		switch key {
		case "name":
			c = compareText(a.DeviceName, b.DeviceName)
		case "version":
			c = compareVersion(a.Version, b.Version)
		case "ip":
			c = compareIP(a.IPAddress, b.IPAddress)
		case "uptime":
			c = cmp.Compare(a.UptimeSec, b.UptimeSec)
		}
		if desc {
			c = -c
		}
		if c == 0 {
			c = compareText(a.Hostname, b.Hostname)
		}
		return c
	})
}

func compareText(a, b string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
}

// compareIP orders IP addresses numerically; anything else after them.
func compareIP(a, b string) int {
	pa, errA := netip.ParseAddr(a)
	pb, errB := netip.ParseAddr(b)
	switch {
	case errA == nil && errB == nil:
		return pa.Compare(pb)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return compareText(a, b)
}

// compareVersion orders versions like 9.5.0 < 14.2.0 < 16.0.0.7 by their
// numeric parts.
func compareVersion(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		var c int
		if errA == nil && errB == nil {
			c = cmp.Compare(na, nb)
		} else {
			c = compareText(pa[i], pb[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(pa), len(pb))
}
