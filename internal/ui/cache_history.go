package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

const trendBars = "▁▂▃▄▅▆▇█"

type cacheTrend struct {
	id, name  string
	values    []*float64
	peak, low *float64
	at        int
	over      int
}

func (r *cacheTrend) add(i int, v *float64) {
	r.values[i] = v
	if v == nil {
		return
	}
	if r.peak == nil || *v > *r.peak {
		r.peak, r.at = v, i
	}
	if r.low == nil || *v < *r.low {
		r.low = v
	}
	if *v > constants.HundredMultiplier {
		r.over++
	}
}

func (r *cacheTrend) sparkline() string {
	bars := []rune(trendBars)
	var trend strings.Builder
	for _, v := range r.values {
		if v == nil {
			trend.WriteString(constants.DashString)
			continue
		}
		level := 0
		if *r.peak > *r.low {
			level = int(math.Round((*v - *r.low) / (*r.peak - *r.low) * float64(len(bars)-1)))
		}
		trend.WriteRune(bars[level])
	}
	return trend.String()
}

const (
	hoursPerDay = 24
	daysPerYear = 365
)

func usageETA(p monitor.UsageProjection) string {
	switch s := p.SecondsToFull; {
	case s <= 0:
		return "Full now"
	case s < time.Minute.Seconds():
		return fmt.Sprintf("~%ds", max(1, int(math.Round(s))))
	case s < time.Hour.Seconds():
		return fmt.Sprintf("~%.0fm", s/time.Minute.Seconds())
	case s < hoursPerDay*time.Hour.Seconds():
		return fmt.Sprintf("~%.1fh", s/time.Hour.Seconds())
	case s < daysPerYear*hoursPerDay*time.Hour.Seconds():
		return fmt.Sprintf("~%.1fd", s/(hoursPerDay*time.Hour.Seconds()))
	default:
		return ">1y"
	}
}

func FormatCacheHistory(samples monitor.CacheHistory, label, node string) string {
	if len(samples) == 0 {
		return "No vector cache samples in this recording.\n"
	}
	cluster := &cacheTrend{name: "Cluster max", values: make([]*float64, len(samples))}
	byID := make(map[string]*cacheTrend)
	var nodes []*cacheTrend
	for i, s := range samples {
		cluster.add(i, s.MaxSearchPercent)
		for _, n := range s.Nodes {
			if node != "" && n.ID != node && n.Name != node {
				continue
			}
			r := byID[n.ID]
			if r == nil {
				r = &cacheTrend{id: n.ID, values: make([]*float64, len(samples))}
				nodes = append(nodes, r)
				byID[n.ID] = r
			}
			r.name = n.Name
			r.add(i, n.SearchPercent)
		}
	}
	peak := func(r *cacheTrend) float64 {
		if r.peak == nil {
			return -1
		}
		return *r.peak
	}
	slices.SortFunc(nodes, func(a, b *cacheTrend) int {
		return cmp.Or(cmp.Compare(peak(b), peak(a)), strings.Compare(a.name, b.name))
	})
	last := samples[len(samples)-1]
	forecast := samples.Forecast()
	cluster.id = forecast.FirstID
	var out strings.Builder
	fmt.Fprintf(&out, "%s · Vector page cache · %s to %s\n", cmp.Or(label, last.ClusterName, "Cluster"), time.UnixMilli(samples[0].At).Format(time.DateTime), time.UnixMilli(last.At).Format(time.DateTime))
	if cluster.peak != nil {
		fmt.Fprintf(&out, "Peak node %s · Latest peak node %s\n", samples[cluster.at].MaxSearchNode, cmp.Or(last.MaxSearchNode, constants.DashString))
	}
	if p, ok := forecast.Nodes[forecast.FirstID]; ok {
		if p.SecondsToFull > 0 {
			fmt.Fprintf(&out, "First to 100%% · %s in %s at +%.3g percentage points/hour over %d readings\n", forecast.FirstNode, usageETA(p), p.PointsPerHour, p.Samples)
		} else {
			fmt.Fprintf(&out, "Cache budget reached · %s\n", forecast.FirstNode)
		}
	}
	if last.Error != "" {
		fmt.Fprintln(&out, last.Error)
	}
	if node != "" && len(nodes) == 0 {
		fmt.Fprintf(&out, "No readings for node %q.\n", node)
	}
	names := map[string]int{}
	for _, r := range nodes {
		names[r.name]++
	}
	for id, r := range byID {
		if names[r.name] > 1 {
			r.name += " (" + id + ")"
		}
	}
	rows := make([][]string, 0, len(nodes)+1)
	for _, r := range append([]*cacheTrend{cluster}, nodes...) {
		peakTime, over := constants.DashString, constants.DashString
		if r.peak != nil {
			peakTime = time.UnixMilli(samples[r.at].At).Format(time.TimeOnly)
			over = strconv.Itoa(r.over)
		}
		estimate := constants.DashString
		if p, ok := forecast.Nodes[r.id]; ok {
			estimate = usageETA(p)
			if p.PointsPerHour > 0 {
				estimate = "↑ " + estimate
			}
		}
		rows = append(rows, []string{r.name, FormatCachePercent(r.values[len(samples)-1]), FormatCachePercent(r.low), FormatCachePercent(r.peak), peakTime, over, estimate, r.sparkline()})
	}
	out.WriteString(NewGenericTableFormatter().FormatTable([]string{"Scope", "Latest", "Min", "Peak", "Peak time", ">100%", "To 100%", "Trend"}, rows))
	return out.String()
}
