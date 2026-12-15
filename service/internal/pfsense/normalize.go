// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package pfsense

import (
	"errors"
	"math"
	"time"
)

// Metrics are the system values of GET /api/v2/status/system.
type Metrics struct {
	TemperatureC       *float64   `json:"temperatureC"`
	CPUUsagePercent    *float64   `json:"cpuUsagePercent"`
	MemoryUsagePercent *float64   `json:"memoryUsagePercent"`
	SwapUsagePercent   *float64   `json:"swapUsagePercent"`
	DiskUsagePercent   *float64   `json:"diskUsagePercent"`
	MbufUsagePercent   *float64   `json:"mbufUsagePercent"`
	CPULoadAverage     []*float64 `json:"cpuLoadAverage"` // 1, 5, 15 minutes; null if absent
	CPUModel           *string    `json:"cpuModel"`
	CPUCount           *int       `json:"cpuCount"`
}

// Package is an installed package of GET /api/v2/system/packages.
type Package struct {
	Name             string  `json:"name"`
	Version          string  `json:"version"`
	AvailableVersion *string `json:"available_version"`
	UpdateAvailable  bool    `json:"update_available"`
}

// PackageData is the result of a successful package check.
type PackageData struct {
	Timestamp        string    `json:"timestamp"`
	PackagesTotal    int       `json:"packages_total"`
	UpdatesAvailable int       `json:"updates_available"`
	Packages         []Package `json:"packages"`
}

// errInvalid marks a response that is not what the API documents; the
// message becomes "pfSense API returned an invalid response: ...".
type errInvalid struct{ msg string }

func (e errInvalid) Error() string { return e.msg }

func invalid(msg string) error { return errInvalid{msg} }

func isInvalid(err error) bool {
	var e errInvalid
	return errors.As(err, &e)
}

// nullableNumber returns finite JSON numbers, else nil.
func nullableNumber(v any) *float64 {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// normalizeMetrics accepts the API envelope {"code":200,"data":{...}} and,
// as the Node.js implementation, a flat object.
func normalizeMetrics(body any) (*Metrics, error) {
	obj, ok := body.(map[string]any)
	if !ok {
		return nil, invalid("Invalid pfSense API response")
	}
	data := obj
	if inner, has := obj["data"]; has {
		data, ok = inner.(map[string]any)
		if !ok {
			return nil, invalid("Invalid pfSense API response data")
		}
	}

	m := &Metrics{
		TemperatureC:       nullableNumber(data["temp_c"]),
		CPUUsagePercent:    nullableNumber(data["cpu_usage"]),
		MemoryUsagePercent: nullableNumber(data["mem_usage"]),
		SwapUsagePercent:   nullableNumber(data["swap_usage"]),
		DiskUsagePercent:   nullableNumber(data["disk_usage"]),
		MbufUsagePercent:   nullableNumber(data["mbuf_usage"]),
	}
	if load, ok := data["cpu_load_avg"].([]any); ok && len(load) == 3 {
		m.CPULoadAverage = []*float64{nullableNumber(load[0]), nullableNumber(load[1]), nullableNumber(load[2])}
	}
	if model, ok := data["cpu_model"].(string); ok {
		m.CPUModel = &model
	}
	if count := nullableNumber(data["cpu_count"]); count != nil && *count == math.Trunc(*count) &&
		math.Abs(*count) <= 1<<53 {
		n := int(*count)
		m.CPUCount = &n
	}
	return m, nil
}

// normalizePackages validates the package list strictly: an incomplete
// response is an error instead of "no updates".
func normalizePackages(body any, now time.Time) (*PackageData, error) {
	obj, ok := body.(map[string]any)
	if !ok {
		return nil, invalid("Invalid pfSense packages response data")
	}
	if code, has := obj["code"]; has && code != float64(200) {
		return nil, invalid("Invalid pfSense packages response data")
	}
	if id, has := obj["response_id"]; has && id != "SUCCESS" {
		return nil, invalid("Invalid pfSense packages response data")
	}
	list, ok := obj["data"].([]any)
	if !ok {
		return nil, invalid("Invalid pfSense packages response data")
	}

	packages := make([]Package, 0, len(list))
	seen := make(map[string]bool, len(list))
	updates := 0
	for _, item := range list {
		p, ok := item.(map[string]any)
		if !ok {
			return nil, invalid("Invalid or incomplete pfSense package metadata")
		}
		name, okName := p["name"].(string)
		installed, okInstalled := p["installed_version"].(string)
		update, okUpdate := p["update_available"].(bool)
		if !okName || blank(name) || !okInstalled || blank(installed) || !okUpdate {
			return nil, invalid("Invalid or incomplete pfSense package metadata")
		}
		var available *string
		if latest, has := p["latest_version"]; has {
			s, ok := latest.(string)
			if !ok || blank(s) {
				return nil, invalid("Invalid or incomplete pfSense package metadata")
			}
			available = &s
		}
		if seen[name] {
			return nil, invalid("Duplicate packages in pfSense API response")
		}
		seen[name] = true
		if update {
			updates++
		}
		packages = append(packages, Package{Name: name, Version: installed, AvailableVersion: available, UpdateAvailable: update})
	}

	return &PackageData{
		Timestamp:        isoTime(now),
		PackagesTotal:    len(packages),
		UpdatesAvailable: updates,
		Packages:         packages,
	}, nil
}

func blank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}

// isoTime formats like JavaScript's toISOString (UTC, milliseconds).
func isoTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
