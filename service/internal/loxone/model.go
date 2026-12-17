// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package loxone

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	StatusOnline       = "online"
	StatusUnreachable  = "unreachable"
	StatusUnauthorized = "unauthorized"
	StatusDisabled     = "disabled"

	SeverityOK      = "ok"
	SeverityInfo    = "info"
	SeverityWarning = "warning"
	SeverityError   = "error"
)

// Snapshot contains normalized, credential-free state for one Miniserver.
type Snapshot struct {
	ID                 string    `json:"id"`
	SiteID             string    `json:"siteId"`
	Name               string    `json:"name"`
	Status             string    `json:"status"`
	Severity           string    `json:"severity"`
	LastSuccess        *string   `json:"lastSuccess"`
	LastError          *string   `json:"lastError"`
	ResponseTimeMs     *float64  `json:"responseTimeMs"`
	CPUWarnPercent     float64   `json:"cpuWarnPercent"`
	TemperatureWarnC   float64   `json:"temperatureWarnC"`
	Identity           Identity  `json:"identity"`
	Metrics            Metrics   `json:"metrics"`
	Messages           []Message `json:"messages"`
	HasMessageCenter   bool      `json:"hasMessageCenter"`
	MessageCenterKnown bool      `json:"messageCenterKnown"`
}

type Identity struct {
	MiniserverName *string `json:"miniserverName"`
	SerialNumber   *string `json:"serialNumber"`
	Model          *string `json:"model"`
	Firmware       *string `json:"firmware"`
	ProjectName    *string `json:"projectName"`
	Location       *string `json:"location"`
	ProjectVersion *string `json:"projectVersion"`
}

type Metrics struct {
	CPUPercent     *float64 `json:"cpuPercent"`
	HeapUsedKB     *float64 `json:"heapUsedKB"`
	HeapTotalKB    *float64 `json:"heapTotalKB"`
	HeapPercent    *float64 `json:"heapPercent"`
	TemperatureC   *float64 `json:"temperatureC"`
	Tasks          *float64 `json:"tasks"`
	BusErrorsDelta *int64   `json:"busErrorsDelta"`
}

type Message struct {
	Severity int     `json:"severity"`
	Title    string  `json:"title"`
	Device   *string `json:"device"`
	Room     *string `json:"room"`
	Since    *string `json:"since"`
}

type HistoryPoint struct {
	Time           string   `json:"time"`
	Reachable      bool     `json:"reachable"`
	CPUPercent     *float64 `json:"cpuPercent"`
	HeapPercent    *float64 `json:"heapPercent"`
	TemperatureC   *float64 `json:"temperatureC"`
	BusErrorsDelta *int64   `json:"busErrorsDelta"`
	ResponseTimeMs *float64 `json:"responseTimeMs"`
}

type Site struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Location        *string    `json:"location"`
	Severity        string     `json:"severity"`
	MiniserverCount int        `json:"miniserverCount"`
	OnlineCount     int        `json:"onlineCount"`
	MessageCount    int        `json:"messageCount"`
	Firmware        *string    `json:"firmware"`
	LastContact     *string    `json:"lastContact"`
	Miniservers     []Snapshot `json:"miniservers"`
}

type siteConfig struct {
	ID   string
	Name string
}

// buildSites combines collector snapshots without exposing configuration secrets.
func buildSites(configs []siteConfig, snapshots []Snapshot) []Site {
	bySite := make(map[string][]Snapshot, len(configs))
	for _, snapshot := range snapshots {
		bySite[snapshot.SiteID] = append(bySite[snapshot.SiteID], snapshot)
	}
	sites := make([]Site, 0, len(configs))
	for _, cfg := range configs {
		miniservers := bySite[cfg.ID]
		site := Site{
			ID: cfg.ID, Name: cfg.Name, Severity: SeverityOK,
			MiniserverCount: len(miniservers), Miniservers: miniservers,
		}
		if site.Name == "" && len(miniservers) > 0 {
			site.Name = miniservers[0].Name
		}
		var oldestFirmware string
		var lastContact time.Time
		for _, ms := range miniservers {
			// A disabled Miniserver is switched off on purpose: it neither
			// counts nor changes the state of the site.
			if ms.Status == StatusDisabled {
				site.MiniserverCount--
				continue
			}
			if ms.Status == StatusOnline {
				site.OnlineCount++
			}
			site.MessageCount += len(ms.Messages)
			if rank(ms.Severity) > rank(site.Severity) {
				site.Severity = ms.Severity
			}
			if site.Location == nil && ms.Identity.Location != nil {
				site.Location = ms.Identity.Location
			}
			if ms.Identity.Firmware != nil && (oldestFirmware == "" || olderFirmware(*ms.Identity.Firmware, oldestFirmware)) {
				oldestFirmware = *ms.Identity.Firmware
			}
			if ms.LastSuccess != nil {
				if stamp, err := time.Parse(time.RFC3339Nano, *ms.LastSuccess); err == nil && stamp.After(lastContact) {
					lastContact = stamp
				}
			}
		}
		if site.Name == "" {
			site.Name = site.ID
		}
		if site.OnlineCount < site.MiniserverCount && site.Severity != SeverityError && site.Severity != SeverityWarning {
			site.Severity = SeverityWarning
		}
		if oldestFirmware != "" {
			site.Firmware = &oldestFirmware
		}
		if !lastContact.IsZero() {
			value := lastContact.UTC().Format(time.RFC3339Nano)
			site.LastContact = &value
		}
		sites = append(sites, site)
	}
	sort.SliceStable(sites, func(i, j int) bool {
		if rank(sites[i].Severity) != rank(sites[j].Severity) {
			return rank(sites[i].Severity) > rank(sites[j].Severity)
		}
		return sites[i].Name < sites[j].Name
	})
	return sites
}

func olderFirmware(a, b string) bool {
	aParts, bParts := versionParts(a), versionParts(b)
	for i := 0; i < len(aParts) && i < len(bParts); i++ {
		if aParts[i] != bParts[i] {
			return aParts[i] < bParts[i]
		}
	}
	if len(aParts) != len(bParts) {
		return len(aParts) < len(bParts)
	}
	return strings.ToLower(a) < strings.ToLower(b)
}

func versionParts(value string) []int {
	var parts []int
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r < '0' || r > '9' }) {
		n, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		parts = append(parts, n)
	}
	return parts
}

func rank(severity string) int {
	switch severity {
	case SeverityError:
		return 4
	case SeverityWarning:
		return 3
	case SeverityInfo:
		return 2
	case SeverityOK:
		return 1
	default:
		return 0
	}
}
