package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

const breakerLabel = "Breaker"

func Counter(v *float64) string {
	if v == nil {
		return constants.DashString
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func pressureCapacity(r monitor.PressureReading) string {
	if r.IsQueue() {
		limit := Counter(r.QueueSize)
		if r.QueueSize != nil && *r.QueueSize < 0 {
			limit = "unbounded"
		}
		return Counter(r.Queue) + " / " + limit
	}
	limit := cacheSize(r.LimitBytes)
	if r.LimitBytes != nil && *r.LimitBytes < 0 {
		limit = "unlimited"
	}
	return cacheSize(r.UsedBytes) + " / " + limit
}

func usageLabel(v *float64) string {
	if v == nil {
		return constants.DashString
	}
	label := fmt.Sprintf("%.1f%%", *v)
	switch {
	case *v >= constants.PressureCriticalPercent:
		return label + " critical"
	case *v >= constants.PressureWarningPercent:
		return label + " warning"
	}
	return label
}

func PressurePeak(r *monitor.PressureReading) string {
	if r == nil {
		return constants.DashString
	}
	return fmt.Sprintf("%s · %s / %s · %s", usageLabel(r.UsagePercent), r.Node, r.Source, pressureCapacity(*r))
}

func pressureETA(p *monitor.UsageProjection) string {
	if p == nil {
		return constants.DashString
	}
	if p.SecondsToFull == 0 {
		return "At limit"
	}
	return "↑ " + usageETA(*p)
}

func PressureOverview(peak, first *monitor.PressureReading) string {
	label := PressurePeak(peak)
	if first == nil {
		return label
	}
	if peak == nil || first.NodeID != peak.NodeID || first.Source != peak.Source {
		label += " · " + first.Node + " / " + first.Source
	}
	return label + " " + pressureETA(first.Forecast)
}

type pressureTrend struct {
	monitor.PressureReading
	window *float64
	last   int64
	trend  cacheTrend
}

func usageSparkline(trend cacheTrend) string {
	low, high := 0.0, max(float64(constants.HundredMultiplier), counterValue(trend.peak))
	trend.low, trend.peak = &low, &high
	return trend.sparkline()
}

func pressureOrder(v *float64) float64 {
	if v == nil {
		return -1
	}
	return *v
}

func counterValue(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func FormatPressureHistory(samples monitor.PressureHistory, label, source string) string {
	if len(samples) == 0 {
		return "No request pressure samples in this recording.\n"
	}
	current := samples.Forecast()
	both := current.Pinned && current.Metric == constants.PressureMetric
	usage := both || current.Metric == constants.QueueUsageMetric || current.Metric == constants.BreakerMemoryMetric
	var out strings.Builder
	window := fmt.Sprintf("%d samples", len(samples))
	if len(samples) == 1 {
		window = "1 sample"
	}
	fmt.Fprintf(&out, "%s · %s · %s\n", cmp.Or(label, current.ClusterName), time.UnixMilli(current.At).Format(time.RFC3339), window)
	if current.Error != "" {
		fmt.Fprintln(&out, current.Error)
	}
	if current.FailedNodes > 0 {
		fmt.Fprintf(&out, "Partial results, %d nodes failed to report.\n", current.FailedNodes)
	}
	trends := pressureTrends(samples, current, usage)
	if len(trends) == 0 {
		if current.Error == "" && current.Pinned {
			fmt.Fprintln(&out, "No comparable usage percentages for the selected pools or breakers.")
		} else if current.Error == "" {
			fmt.Fprintln(&out, "No matching pools or breakers reported.")
		}
		return out.String()
	}
	slices.SortStableFunc(trends, func(a, b *pressureTrend) int {
		if usage {
			return cmp.Or(cmp.Compare(pressureOrder(b.UsagePercent), pressureOrder(a.UsagePercent)), cmp.Compare(pressureOrder(b.trend.peak), pressureOrder(a.trend.peak)))
		}
		return cmp.Or(cmp.Compare(counterValue(b.New), counterValue(a.New)), cmp.Compare(pressureOrder(b.UsagePercent), pressureOrder(a.UsagePercent)), cmp.Compare(counterValue(b.window), counterValue(a.window)),
			cmp.Compare(counterValue(b.Queue), counterValue(a.Queue)), cmp.Compare(counterValue(b.Lifetime), counterValue(a.Lifetime)))
	})
	showForecast := pressureSummary(&out, current)
	rows := pressureRows(samples, trends, source, current.Pinned, usage, both, showForecast)
	if len(rows) > 0 {
		headers := []string{"Node", "Metric", "Pool / breaker", "New", "Window", "Peak", "Used / limit", "Usage", "Lifetime", "Last rise", "History"}
		if usage {
			headers = []string{"Node", "Pool", "Queued / limit", "Usage", "Peak", "Peak at", "New rejections", "Usage history"}
			if both {
				headers = []string{"Metric", "Node", "Pool / breaker", "Used / limit", "Usage", "Peak", "Peak at", "New events", "Usage history"}
			} else if current.Metric == constants.BreakerMemoryMetric {
				headers[1], headers[2], headers[6] = breakerLabel, "Used / limit", "New trips"
			}
		}
		if showForecast {
			headers = append(headers, "To limit")
		}
		out.WriteString(NewGenericTableFormatter().FormatTable(headers, rows))
	}
	if idle := len(trends) - len(rows); idle > 0 {
		fmt.Fprintf(&out, "%d quiet sources hidden. Use --source to inspect one.\n", idle)
	}
	return out.String()
}

func pressureTrends(samples monitor.PressureHistory, current monitor.PressureReport, usage bool) []*pressureTrend {
	end := len(samples) - 1
	bySource := make(map[[3]string]*pressureTrend)
	var trends []*pressureTrend
	for i, s := range samples {
		if i == end {
			s = current
		}
		for _, r := range s.Readings {
			key := [3]string{r.NodeID, r.Metric, r.Source}
			t := bySource[key]
			if t == nil {
				t = &pressureTrend{PressureReading: monitor.PressureReading{NodeID: r.NodeID, Node: r.Node, Metric: r.Metric, Source: r.Source}, trend: cacheTrend{values: make([]*float64, len(samples))}}
				bySource[key] = t
				trends = append(trends, t)
			}
			if i == end {
				t.PressureReading = r
			}
			if usage {
				t.trend.add(i, r.UsagePercent)
			} else {
				t.trend.add(i, r.New)
			}
			if r.New != nil {
				if t.window == nil {
					t.window = new(float64)
				}
				*t.window += *r.New
				if *r.New > 0 {
					t.last = s.At
				}
			}
		}
	}
	return trends
}

func pressureRows(samples monitor.PressureHistory, trends []*pressureTrend, source string, pinned, usage, both, showForecast bool) [][]string {
	var rows [][]string
	for _, r := range trends {
		if usage {
			if !pinned && source == "" && r.trend.peak == nil && r.last == 0 && r.IsQueue() && r.QueueSize != nil && *r.QueueSize <= 0 && counterValue(r.Queue) == 0 {
				continue
			}
			at := constants.DashString
			if r.trend.peak != nil {
				at = time.UnixMilli(samples[r.trend.at].At).Format(time.TimeOnly)
			}
			row := []string{r.Node, r.Source, pressureCapacity(r.PressureReading), usageLabel(r.UsagePercent), usageLabel(r.trend.peak), at, Counter(r.New), usageSparkline(r.trend)}
			if both {
				kind := breakerLabel
				if r.IsQueue() {
					kind = "Queue"
				}
				row = append([]string{kind}, row...)
			}
			if showForecast {
				row = append(row, pressureETA(r.Forecast))
			}
			rows = append(rows, row)
			continue
		}
		if !pinned && source == "" && r.last == 0 && counterValue(r.Queue) == 0 && counterValue(r.UsedBytes) == 0 && counterValue(r.Lifetime) == 0 {
			continue
		}
		last := constants.DashString
		if r.last > 0 {
			last = time.UnixMilli(r.last).Format(time.TimeOnly)
		}
		row := []string{r.Node, r.Metric, r.Source, Counter(r.New), Counter(r.window), Counter(r.trend.peak), pressureCapacity(r.PressureReading), usageLabel(r.UsagePercent), Counter(r.Lifetime), last, r.trend.sparkline()}
		if showForecast {
			row = append(row, pressureETA(r.Forecast))
		}
		rows = append(rows, row)
	}
	return rows
}

func pressureSummary(out *strings.Builder, current monitor.PressureReport) bool {
	if current.MissingQueueLimits > 0 {
		fmt.Fprintf(out, "Queue limits missing for %d pools.\n", current.MissingQueueLimits)
	}
	if !current.Pinned && current.MaxQueue != nil {
		fmt.Fprintln(out, "Max queue · "+PressurePeak(current.MaxQueue))
	}
	if !current.Pinned && current.MaxBreaker != nil {
		fmt.Fprintln(out, "Max breaker memory · "+PressurePeak(current.MaxBreaker))
	}
	if !current.Pinned && current.TotalRejections != nil {
		fmt.Fprintf(out, "Thread pool rejections · %s new · %s lifetime\n", Counter(current.NewRejections), Counter(current.TotalRejections))
	}
	if !current.Pinned && current.TotalTrips != nil {
		fmt.Fprintf(out, "Circuit breaker trips · %s new · %s lifetime\n", Counter(current.NewTrips), Counter(current.TotalTrips))
	}
	showForecast := current.FirstQueue != nil || current.FirstBreaker != nil
	for _, first := range []*monitor.PressureReading{current.FirstQueue, current.FirstBreaker} {
		if first == nil {
			continue
		}
		kind := breakerLabel
		if first.IsQueue() {
			kind = "Queue"
		}
		p := first.Forecast
		fmt.Fprintf(out, "%s to limit · %s / %s · %s · %s", kind, first.Node, first.Source, usageLabel(first.UsagePercent), pressureETA(p))
		if p.SecondsToFull > 0 {
			fmt.Fprintf(out, " at +%.3g percentage points/min over %d samples", p.PointsPerHour/time.Hour.Minutes(), p.Samples)
		}
		fmt.Fprintln(out)
	}
	return showForecast
}
