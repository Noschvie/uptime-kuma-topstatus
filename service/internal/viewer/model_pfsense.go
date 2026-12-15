// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/pfsense"
)

// pfsenseView is the pfSense tab.
type pfsenseView struct {
	Available bool // false without a monitor
	Enabled   bool
	Devices   []deviceView
}

func (v pfsenseView) InstancesText() string {
	if len(v.Devices) == 1 {
		return "1 configured instance"
	}
	return strconv.Itoa(len(v.Devices)) + " configured instances"
}

// deviceView is the card of one firewall.
type deviceView struct {
	Name        string
	Hostname    string
	Status      string // online, unavailable, disabled: CSS class
	StatusLabel string
	LastError   string
	Metrics     []metricView // empty before the first success
	SystemInfo  string
	LastSuccess string
	Packages    packagesView
}

type metricView struct {
	Label string
	Value string
}

// packagesView is the package update section of a card.
type packagesView struct {
	Status      string // online, unavailable, disabled: CSS class
	StatusLabel string
	Error       string // check unavailable, with the last error
	Disabled    bool
	HasData     bool
	Stale       bool // data of an earlier check, the last one failed
	Total       int
	Available   int
	Updates     []pfsense.Package // packages with an update
	LastCheck   string
}

var statusLabels = map[string]string{
	pfsense.StatusOnline:      "Online",
	pfsense.StatusUnavailable: "Unavailable",
	pfsense.StatusDisabled:    "Disabled",
}

func (v *Viewer) pfsenseView() pfsenseView {
	if v.o.Pfsense == nil {
		return pfsenseView{}
	}
	pv := pfsenseView{Available: true, Enabled: v.o.Pfsense.Enabled()}
	for _, s := range v.o.Pfsense.Snapshots() {
		pv.Devices = append(pv.Devices, v.deviceView(s))
	}
	return pv
}

func (v *Viewer) deviceView(s pfsense.Snapshot) deviceView {
	d := deviceView{
		Name:        s.Name,
		Hostname:    deref(s.Hostname),
		Status:      s.Status,
		StatusLabel: statusLabels[s.Status],
		LastError:   deref(s.LastError),
		LastSuccess: v.formatTime(s.LastSuccess, "No data yet"),
		Packages:    v.packagesView(s.PackageUpdates),
	}
	if d.Hostname == "" {
		d.Hostname = "Firewall system status"
	}
	if d.StatusLabel == "" {
		d.StatusLabel = s.Status
	}
	if m := s.Metrics; m != nil {
		load := make([]string, len(m.CPULoadAverage))
		for i, l := range m.CPULoadAverage {
			load[i] = number(l, "")
		}
		loadText := "—"
		if len(load) > 0 {
			loadText = strings.Join(load, " / ")
		}
		d.Metrics = []metricView{
			{"System temperature", number(m.TemperatureC, "°C")},
			{"CPU usage", number(m.CPUUsagePercent, "%")},
			{"Memory usage", number(m.MemoryUsagePercent, "%")},
			{"CPU load average (1 / 5 / 15 min)", loadText},
		}
		d.SystemInfo = deref(m.CPUModel)
		if d.SystemInfo == "" {
			d.SystemInfo = "CPU model unavailable"
		}
		if m.CPUCount != nil && *m.CPUCount > 0 {
			d.SystemInfo += " · " + strconv.Itoa(*m.CPUCount) + " CPUs"
		}
	}
	return d
}

func (v *Viewer) packagesView(p pfsense.PackageUpdates) packagesView {
	pv := packagesView{
		Disabled:  p.Status == pfsense.StatusDisabled,
		LastCheck: v.formatTime(p.LastSuccess, "No successful check yet"),
	}
	current := p.Status == pfsense.StatusOnline && p.Data != nil
	switch {
	case current:
		pv.Status, pv.StatusLabel = pfsense.StatusOnline, "Available"
	case pv.Disabled:
		pv.Status, pv.StatusLabel = pfsense.StatusDisabled, "Disabled"
	default:
		pv.Status, pv.StatusLabel = pfsense.StatusUnavailable, "Unavailable"
		pv.Error = "Package update check unavailable."
		if e := deref(p.LastError); e != "" {
			pv.Error = "Package update check unavailable: " + e
		}
	}
	if p.Data != nil {
		pv.HasData, pv.Stale = true, !current
		pv.Total, pv.Available = p.Data.PackagesTotal, p.Data.UpdatesAvailable
		for _, pkg := range p.Data.Packages {
			if pkg.UpdateAvailable {
				pv.Updates = append(pv.Updates, pkg)
			}
		}
	}
	return pv
}

// formatTime shows an RFC 3339 time of the collector in local time.
func (v *Viewer) formatTime(ts *string, missing string) string {
	if ts == nil || *ts == "" {
		return missing
	}
	t, err := time.Parse(time.RFC3339Nano, *ts)
	if err != nil {
		return "Unknown"
	}
	return t.In(v.o.Location).Format(timeLayout)
}

// number formats a metric as JavaScript did in the React dashboard
// (45.3, 12); a missing value is "—".
func number(f *float64, unit string) string {
	if f == nil {
		return "—"
	}
	return strconv.FormatFloat(*f, 'f', -1, 64) + unit
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func availableVersion(p pfsense.Package) string {
	if p.AvailableVersion == nil || *p.AvailableVersion == "" {
		return "Unknown"
	}
	return *p.AvailableVersion
}
