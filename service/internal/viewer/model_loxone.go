// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package viewer

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/uptime-kuma-topstatus/internal/loxone"
)

type loxoneView struct {
	Available bool
	Enabled   bool
	Sites     []loxoneSiteView
	Counts    []loxoneCount
	Filter    string
	Sort      string
	Direction string
}

type loxoneCount struct {
	Severity string
	Label    string
	Value    int
}

type loxoneSiteView struct {
	ID              string
	Name            string
	Location        string
	Severity        string
	SeverityLabel   string
	MiniserverCount string
	MessageCount    int
	OnlineCount     int
	TotalCount      int
	Firmware        string
	LastContact     string
	ContactSort     string
}

type loxoneDashboardView struct {
	Available bool
	Found     bool
	Site      loxoneSiteView
	Servers   []loxoneServerView
}

type loxoneServerView struct {
	Name               string
	Status             string
	StatusLabel        string
	Severity           string
	LastSuccess        string
	ResponseTime       string
	LastError          string
	ErrorLabel         string
	Stale              bool
	Identity           []metricView
	Metrics            []loxoneMetricView
	Messages           []loxoneMessageView
	HasMessageCenter   bool
	MessageCenterKnown bool
	HistorySince       string
	Charts             []loxoneChartView
}

type loxoneMessageView struct {
	SeverityClass string
	Title         string
	Device        string
	Room          string
	Since         string
}

type loxoneMetricView struct {
	Label   string
	Value   string
	Warning bool
}

type loxoneChartView struct {
	Label     string
	Unit      string
	Segments  []string
	Dots      []loxoneChartDot
	Threshold string
}

type loxoneChartDot struct {
	X     string
	Y     string
	Value string
	Class string
}

type LoxoneMonitor interface {
	Enabled() bool
	Sites() []loxone.Site
	History(id string) ([]loxone.HistoryPoint, bool)
}

func (v *Viewer) loxoneOverview(query map[string][]string) loxoneView {
	result := loxoneView{
		Available: v.o.Loxone != nil,
		Enabled:   v.o.Loxone != nil && v.o.Loxone.Enabled(),
		Filter:    queryValue(query, "status", ""),
		Sort:      queryValue(query, "sort", "status"),
		Direction: queryValue(query, "dir", "desc"),
		Counts: []loxoneCount{
			{Severity: loxone.SeverityError, Label: "Error"},
			{Severity: loxone.SeverityWarning, Label: "Warning"},
			{Severity: loxone.SeverityInfo, Label: "Info"},
			{Severity: loxone.SeverityOK, Label: "OK"},
		},
	}
	switch result.Sort {
	case "status", "name", "location", "servers", "messages", "firmware", "contact":
	default:
		result.Sort = "status"
	}
	if result.Direction != "asc" && result.Direction != "desc" {
		result.Direction = "desc"
	}
	if result.Filter != loxone.SeverityError && result.Filter != loxone.SeverityWarning &&
		result.Filter != loxone.SeverityInfo && result.Filter != loxone.SeverityOK {
		result.Filter = ""
	}
	if v.o.Loxone == nil {
		return result
	}
	for _, site := range v.o.Loxone.Sites() {
		siteView := v.loxoneSiteView(site)
		for i := range result.Counts {
			if site.Severity == result.Counts[i].Severity {
				result.Counts[i].Value++
			}
		}
		if result.Filter == "" || site.Severity == result.Filter {
			result.Sites = append(result.Sites, siteView)
		}
	}
	sort.SliceStable(result.Sites, func(i, j int) bool {
		a, b := result.Sites[i], result.Sites[j]
		less := false
		switch result.Sort {
		case "name":
			less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case "location":
			less = strings.ToLower(a.Location) < strings.ToLower(b.Location)
		case "servers":
			less = a.OnlineCount < b.OnlineCount
			if a.OnlineCount == b.OnlineCount {
				less = a.TotalCount < b.TotalCount
			}
		case "messages":
			less = a.MessageCount < b.MessageCount
		case "firmware":
			less = strings.ToLower(a.Firmware) < strings.ToLower(b.Firmware)
		case "contact":
			less = a.ContactSort < b.ContactSort
		default:
			less = severityRank(a.Severity) < severityRank(b.Severity)
		}
		if result.Direction == "desc" {
			less = !less
		}
		if a.SortKey(result.Sort) == b.SortKey(result.Sort) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return less
	})
	return result
}

func (v *Viewer) loxoneSiteView(site loxone.Site) loxoneSiteView {
	location := deref(site.Location)
	firmware := deref(site.Firmware)
	return loxoneSiteView{
		ID: site.ID, Name: site.Name, Location: valueOrDash(location),
		Severity: site.Severity, SeverityLabel: severityLabel(site.Severity),
		MiniserverCount: fmt.Sprintf("%d/%d", site.OnlineCount, site.MiniserverCount),
		MessageCount:    site.MessageCount, OnlineCount: site.OnlineCount, TotalCount: site.MiniserverCount,
		Firmware:    valueOrDash(firmware),
		LastContact: v.formatTime(site.LastContact, "No contact yet"), ContactSort: deref(site.LastContact),
	}
}

func (s loxoneSiteView) SortKey(sort string) string {
	switch sort {
	case "status":
		return s.Severity
	case "name":
		return strings.ToLower(s.Name)
	case "location":
		return strings.ToLower(s.Location)
	case "servers":
		return s.MiniserverCount
	case "messages":
		return strconv.Itoa(s.MessageCount)
	case "firmware":
		return strings.ToLower(s.Firmware)
	case "contact":
		return s.ContactSort
	default:
		return ""
	}
}

func (v *Viewer) loxoneDashboard(siteID string) loxoneDashboardView {
	result := loxoneDashboardView{Available: v.o.Loxone != nil}
	if v.o.Loxone == nil {
		return result
	}
	for _, site := range v.o.Loxone.Sites() {
		if site.ID != siteID {
			continue
		}
		result.Found = true
		result.Site = v.loxoneSiteView(site)
		for _, snapshot := range site.Miniservers {
			result.Servers = append(result.Servers, v.loxoneServer(snapshot))
		}
	}
	return result
}

func (v *Viewer) loxoneServer(snapshot loxone.Snapshot) loxoneServerView {
	result := loxoneServerView{
		Name: snapshot.Name, Status: snapshot.Status, StatusLabel: loxoneStatusLabel(snapshot.Status),
		Severity: snapshot.Severity, LastSuccess: v.formatTime(snapshot.LastSuccess, "No successful poll yet"),
		ResponseTime: number(snapshot.ResponseTimeMs, " ms"), LastError: deref(snapshot.LastError),
		Stale:            snapshot.LastSuccess != nil && snapshot.Status != loxone.StatusOnline,
		ErrorLabel:       "Last error",
		HasMessageCenter: snapshot.HasMessageCenter, MessageCenterKnown: snapshot.MessageCenterKnown,
		Identity: []metricView{
			{"Model", deref(snapshot.Identity.Model)},
			{"Serial number", deref(snapshot.Identity.SerialNumber)},
			{"Firmware", deref(snapshot.Identity.Firmware)},
			{"Project", deref(snapshot.Identity.ProjectName)},
			{"Project version", deref(snapshot.Identity.ProjectVersion)},
		},
		Metrics: []loxoneMetricView{
			{Label: "CPU", Value: number(snapshot.Metrics.CPUPercent, "%"),
				Warning: snapshot.Metrics.CPUPercent != nil && *snapshot.Metrics.CPUPercent > snapshot.CPUWarnPercent},
			{Label: "Memory", Value: wholeNumber(snapshot.Metrics.HeapPercent, "%")},
			{Label: "Bus errors", Value: busErrorValue(snapshot.Metrics.BusErrorsDelta),
				Warning: snapshot.Metrics.BusErrorsDelta != nil && *snapshot.Metrics.BusErrorsDelta > 0},
			{Label: "Tasks", Value: number(snapshot.Metrics.Tasks, "")},
		},
	}
	history := []loxone.HistoryPoint{}
	if v.o.Loxone != nil {
		history, _ = v.o.Loxone.History(snapshot.ID)
	}
	// The Miniserver documents no temperature webservice; the tile and the
	// chart are shown only once a temperature has been read.
	hasTemperature := snapshot.Metrics.TemperatureC != nil
	for _, point := range history {
		if point.TemperatureC != nil {
			hasTemperature = true
			break
		}
	}
	if hasTemperature {
		temperature := loxoneMetricView{Label: "Temperature", Value: number(snapshot.Metrics.TemperatureC, " °C"),
			Warning: snapshot.Metrics.TemperatureC != nil && *snapshot.Metrics.TemperatureC > snapshot.TemperatureWarnC}
		result.Metrics = slices.Insert(result.Metrics, 2, temperature)
	}
	if result.Stale {
		result.ErrorLabel = "Stale values"
	}
	if result.Name == "" {
		result.Name = deref(snapshot.Identity.ProjectName)
	}
	if result.Name == "" {
		result.Name = snapshot.ID
	}
	for _, message := range snapshot.Messages {
		class := "info"
		if message.Severity >= 3 {
			class = "bad"
		} else if message.Severity == 2 {
			class = "warn"
		}
		result.Messages = append(result.Messages, loxoneMessageView{
			SeverityClass: class, Title: message.Title, Device: deref(message.Device),
			Room: deref(message.Room), Since: v.localTime(deref(message.Since)),
		})
	}
	if len(history) > 0 {
		result.HistorySince = v.formatTime(&history[0].Time, "")
	}
	result.Charts = []loxoneChartView{
		makeLoxoneChart("CPU", "%", 1, history, v.localTime, func(p loxone.HistoryPoint) *float64 { return p.CPUPercent }, 100, &snapshot.CPUWarnPercent),
		makeLoxoneChart("Memory", "%", 0, history, v.localTime, func(p loxone.HistoryPoint) *float64 { return p.HeapPercent }, 100, nil),
	}
	if hasTemperature {
		result.Charts = append(result.Charts,
			makeLoxoneChart("Temperature", "°C", 1, history, v.localTime, func(p loxone.HistoryPoint) *float64 { return p.TemperatureC }, 100, &snapshot.TemperatureWarnC))
	}
	result.Charts = append(result.Charts,
		makeLoxoneChart("Response time", "ms", 1, history, v.localTime, func(p loxone.HistoryPoint) *float64 { return p.ResponseTimeMs }, 1000, nil))
	return result
}

func makeLoxoneChart(label, unit string, decimals int, history []loxone.HistoryPoint, when func(string) string, value func(loxone.HistoryPoint) *float64, ceiling float64, threshold *float64) loxoneChartView {
	chart := loxoneChartView{Label: label, Unit: unit}
	if len(history) == 0 {
		return chart
	}
	values := make([]*float64, len(history))
	maxValue := 1.0
	for i, point := range history {
		values[i] = value(point)
		if values[i] != nil && *values[i] > maxValue {
			maxValue = *values[i]
		}
	}
	if ceiling > maxValue {
		maxValue = ceiling
	}
	if threshold != nil && *threshold > 0 && *threshold < maxValue {
		y := chartY(*threshold, maxValue)
		chart.Threshold = strconv.Itoa(y)
	}
	width, height := 300.0, 64.0
	var current []string
	step := (len(history) + 119) / 120
	indices := make([]int, 0, len(history)/step+4)
	for i, point := range history {
		include := i%step == 0 || i == len(history)-1
		if i > 0 && point.Reachable != history[i-1].Reachable ||
			i+1 < len(history) && point.Reachable != history[i+1].Reachable {
			include = true
		}
		if i > 0 && (values[i] == nil) != (values[i-1] == nil) ||
			i+1 < len(history) && (values[i] == nil) != (values[i+1] == nil) {
			include = true
		}
		if include {
			indices = append(indices, i)
		}
	}
	for _, i := range indices {
		point := history[i]
		x := 2.0
		if len(history) > 1 {
			x = 2 + float64(i)*(width-4)/float64(len(history)-1)
		}
		if !point.Reachable || values[i] == nil {
			if len(current) > 0 {
				chart.Segments = append(chart.Segments, strings.Join(current, " "))
				current = nil
			}
			if !point.Reachable {
				chart.Dots = append(chart.Dots, loxoneChartDot{
					X: fmt.Sprintf("%.1f", x), Y: fmt.Sprintf("%.1f", height/2), Value: "Outage · " + when(point.Time), Class: "chart-error",
				})
			}
			continue
		}
		y := float64(chartY(*values[i], maxValue))
		current = append(current, fmt.Sprintf("%.1f,%.1f", x, y))
		tooltip := when(point.Time) + " · " + strconv.FormatFloat(*values[i], 'f', decimals, 64) + " " + unit
		chart.Dots = append(chart.Dots, loxoneChartDot{
			X: fmt.Sprintf("%.1f", x), Y: fmt.Sprintf("%.1f", y), Value: tooltip, Class: "chart-dot",
		})
	}
	if len(current) > 0 {
		chart.Segments = append(chart.Segments, strings.Join(current, " "))
	}
	return chart
}

// localTime shows an RFC 3339 time in the time zone of the viewer; a value
// in another format is shown as it is.
func (v *Viewer) localTime(ts string) string {
	if ts == "" {
		return ""
	}
	if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
		return ts
	}
	return v.formatTime(&ts, "")
}

// wholeNumber shows a value rounded to an integer.
func wholeNumber(f *float64, unit string) string {
	if f == nil {
		return "—"
	}
	return strconv.FormatFloat(math.Round(*f), 'f', 0, 64) + unit
}

func chartY(value, maxValue float64) int {
	y := 60 - int(math.Round(value/maxValue*56))
	if y < 2 {
		return 2
	}
	if y > 62 {
		return 62
	}
	return y
}

func queryValue(values map[string][]string, key, fallback string) string {
	if value := values[key]; len(value) > 0 {
		return value[0]
	}
	return fallback
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func busErrorValue(value *int64) string {
	if value == nil {
		return "—"
	}
	return "+" + strconv.FormatInt(*value, 10)
}

func severityLabel(severity string) string {
	switch severity {
	case loxone.SeverityError:
		return "Error"
	case loxone.SeverityWarning:
		return "Warning"
	case loxone.SeverityInfo:
		return "Info"
	default:
		return "OK"
	}
}

func severityRank(severity string) int {
	switch severity {
	case loxone.SeverityError:
		return 4
	case loxone.SeverityWarning:
		return 3
	case loxone.SeverityInfo:
		return 2
	case loxone.SeverityOK:
		return 1
	default:
		return 0
	}
}

func loxoneStatusLabel(status string) string {
	switch status {
	case loxone.StatusOnline:
		return "Online"
	case loxone.StatusUnauthorized:
		return "Sign-in rejected"
	case loxone.StatusDisabled:
		return "Disabled"
	default:
		return "Unreachable"
	}
}
