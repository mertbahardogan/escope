package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

const (
	jvmPlotSteps    = 10
	jvmPlotSpacing  = 2
	jvmPlotMaxWidth = constants.JVMHistoryLimit
	jvmClock        = "15:04:05"
)

func gcHeapDelta(r monitor.JVMReading) string {
	if r.GCHeapDeltaBytes == nil && r.GCHeapDeltaPoints == nil {
		return constants.DashString
	}
	var values []string
	if r.GCHeapDeltaBytes != nil {
		delta := *r.GCHeapDeltaBytes
		sign := ""
		if delta < 0 {
			sign = "-"
		} else if delta > 0 {
			sign = "+"
		}
		n := math.Abs(delta)
		values = append(values, sign+cacheSize(&n))
	}
	if r.GCHeapDeltaPoints != nil {
		values = append(values, fmt.Sprintf("%+.1f pp", *r.GCHeapDeltaPoints))
	}
	return strings.Join(values, " · ")
}

func jvmPercent(v *float64) string {
	if v == nil {
		return constants.DashString
	}
	return fmt.Sprintf("%.1f%%", *v)
}

func FormatJVMCharts(h monitor.JVMHistory) string {
	if len(h) < 2 {
		return ""
	}
	if len(h) > constants.JVMHistoryLimit {
		h = h[len(h)-constants.JVMHistoryLimit:]
	}
	type series struct {
		name, id string
		values   []*monitor.JVMReading
	}
	byID := make(map[string]*series)
	var charts []*series
	for i, sample := range h {
		for j := range sample.Nodes {
			r := &sample.Nodes[j]
			chart := byID[r.NodeID]
			if chart == nil {
				chart = &series{r.Node, r.NodeID, make([]*monitor.JVMReading, len(h))}
				charts = append(charts, chart)
				byID[r.NodeID] = chart
			}
			chart.values[i] = r
		}
	}
	slices.SortFunc(charts, func(a, b *series) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.id, b.id))
	})
	var out strings.Builder
	for i, chart := range charts {
		label := chart.name
		if i > 0 && charts[i-1].name == label || i+1 < len(charts) && charts[i+1].name == label {
			label += " · " + chart.id
		}
		fmt.Fprintf(&out, "\n%s · %s – %s · %d samples\n", label, time.UnixMilli(h[0].At).Format(jvmClock), time.UnixMilli(h[len(h)-1].At).Format(jvmClock), len(h))
		out.WriteString(jvmPlot(h, chart.values))
	}
	return out.String()
}

func jvmPlot(h monitor.JVMHistory, samples []*monitor.JVMReading) string {
	ceiling := float64(constants.HundredMultiplier)
	for _, r := range samples {
		if r != nil {
			ceiling = max(ceiling, counterValue(r.GCPercent), counterValue(r.CPU), counterValue(r.Heap))
		}
	}
	step := math.Ceil(ceiling / jvmPlotSteps)
	stride := min(jvmPlotSpacing, jvmPlotMaxWidth/len(samples))
	width := (len(samples)-1)*stride + 1
	lines := make([][]rune, jvmPlotSteps+1)
	for i := range lines {
		lines[i] = []rune(strings.Repeat(" ", width))
	}
	markers := []rune(strings.Repeat(" ", width))
	var rows [][]string
	overlap := 0
	for i, r := range samples {
		x := i * stride
		if r == nil {
			markers[x] = '-'
			continue
		}
		put := func(v *float64, symbol rune) {
			if v == nil || *v < 0 {
				return
			}
			line := lines[int(math.Round(*v/step))]
			if line[x] != ' ' {
				symbol = '*'
			}
			line[x] = symbol
		}
		put(r.CPU, 'C')
		put(r.Heap, 'H')
		put(r.GCPercent, 'G')
		if r.CPU != nil && *r.CPU >= constants.HighCPUThreshold && r.GCPercent != nil && *r.GCPercent >= constants.GCPressureWarning {
			overlap++
		}
		if r.Collections == nil {
			markers[x] = '-'
			continue
		}
		if *r.Collections == 0 {
			continue
		}
		markers[x] = '●'
		rows = append(rows, []string{time.UnixMilli(h[i].At).Format(jvmClock), jvmPercent(r.CPU), jvmPercent(r.Heap), jvmPercent(r.GCPercent), Counter(r.Collections), Counter(r.GCTimeMS), gcHeapDelta(*r)})
	}
	var out strings.Builder
	out.WriteString("C CPU   H JVM heap   G GC pressure   * overlap   ● GC interval\n")
	for i := jvmPlotSteps; i >= 0; i-- {
		fmt.Fprintf(&out, "%4.0f%% │%s\n", float64(i)*step, string(lines[i]))
	}
	fmt.Fprintf(&out, "   GC │%s\n", string(markers))
	if overlap > 0 {
		fmt.Fprintf(&out, "High CPU and GC pressure coincided in %d of %d samples.\n", overlap, len(samples))
	}
	if len(rows) > 0 {
		out.WriteString(NewGenericTableFormatter().FormatTable([]string{"Time", "CPU", "Heap", "GC pressure", "GCs", "GC ms", "Net heap change"}, rows))
	}
	return out.String()
}

func JVMChartsAt(h monitor.JVMHistory, at string) (string, error) {
	selected, err := h.Selected(at)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString(FormatJVMCharts(h))
	if report := h.RecurringQueries(constants.HighCPUThreshold); len(report.Rows) > 0 {
		out.WriteString(FormatRecurringQueries(report))
	}
	if len(selected) == 0 && at == constants.JVMLongest {
		out.WriteString("No timed searches captured in this history window.\n")
	} else if len(selected) == 0 && len(h) > 0 && len(h[len(h)-1].Nodes) > 0 {
		out.WriteString("No CPU readings to select a peak.\n")
	}
	for _, point := range selected {
		if len(point.Nodes) == 0 {
			out.WriteString("No node readings for the selected sample.\n")
		}
		column := slices.IndexFunc(h, func(r monitor.JVMReport) bool { return r.At == point.At }) + 1
		for _, n := range point.Nodes {
			fmt.Fprintf(&out, "\nHot threads · %s · Column %d · %s\n", n.Node, column, time.UnixMilli(point.At).Format(time.RFC3339Nano))
			fmt.Fprintf(&out, "CPU %s · Heap %s · GC pressure %s", jvmPercent(n.CPU), jvmPercent(n.Heap), gcLabel(n.GCPercent))
			if n.Collections != nil && *n.Collections > 0 {
				fmt.Fprintf(&out, " · GCs %s · Net heap %s", Counter(n.Collections), gcHeapDelta(n))
			}
			out.WriteByte('\n')
			switch {
			case n.HotThreads == nil:
				out.WriteString("No hot thread capture for this sample.\n")
			case len(n.HotThreads.Rows) == 0:
				out.WriteString("Elasticsearch reported no active threads.\n")
			default:
				var rows [][]string
				for _, worker := range n.HotThreads.Rows {
					name := worker.Name
					if worker.Worker != "" {
						name = "T#" + worker.Worker
					}
					rows = append(rows, []string{worker.Label, name, jvmPercent(&worker.Value), cmp.Or(worker.Interval, constants.DashString), cmp.Or(worker.Frame, constants.DashString)})
				}
				out.WriteString(NewGenericTableFormatter().FormatTable([]string{"Activity", "Worker", "CPU per core", "Interval", "Method"}, rows))
			}
			out.WriteString(FormatQueries(n.Queries))
		}
	}
	return out.String(), nil
}
