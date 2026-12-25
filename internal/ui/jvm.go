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

const jvmTrendWidth = 12

func gcLabel(p *float64) string {
	if p == nil {
		return constants.DashString
	}
	label := fmt.Sprintf("%.1f%%", *p)
	switch {
	case *p >= constants.GCPressureCritical:
		return label + " critical"
	case *p >= constants.GCPressureWarning:
		return label + " warning"
	}
	return label
}

func HeapLows(r monitor.JVMReading) string {
	if len(r.HeapLows) == 0 {
		return constants.DashString
	}
	var parts []string
	for _, v := range r.HeapLows {
		parts = append(parts, Counter(&v)+"%")
	}
	return strings.Join(parts, " → ")
}

func JVMOverview(report *monitor.JVMReport) []string {
	cpu, heap, gc := constants.DashString, constants.DashString, constants.DashString
	if report != nil {
		if r := report.SustainedCPU; r != nil {
			cpu = fmt.Sprintf("%s · %.0f%% × %d", r.Node, *r.CPU, r.HighSamples)
		}
		if r := report.RisingHeap; r != nil {
			heap = r.Node + " · " + HeapLows(*r)
		}
		if r := report.MaxGC; r != nil {
			gc = r.Node + " · " + gcLabel(r.GCPercent)
		}
	}
	return []string{cpu, heap, gc}
}

func jvmPriority(r monitor.JVMReading) int {
	switch {
	case r.SustainedCPU || r.GCPercent != nil && *r.GCPercent >= constants.GCPressureCritical:
		return 0
	case r.RisingHeap || r.GCPercent != nil && *r.GCPercent >= constants.GCPressureWarning:
		return 1
	case r.CPU != nil && *r.CPU >= constants.HighCPUThreshold || r.Heap != nil && *r.Heap > constants.HighHeapThreshold:
		return 2
	default:
		return 3
	}
}

func FormatJVMHistory(h monitor.JVMHistory, label string) string {
	if len(h) == 0 {
		return "No JVM samples in this recording.\n"
	}
	current := h[len(h)-1]
	var out strings.Builder
	fmt.Fprintf(&out, "%s · %s\n", cmp.Or(label, current.ClusterName), time.UnixMilli(current.At).Format(time.RFC3339))
	if current.Error != "" {
		fmt.Fprintln(&out, current.Error)
		return out.String()
	}
	if current.FailedNodes > 0 {
		fmt.Fprintf(&out, "Partial results, %d nodes failed to report.\n", current.FailedNodes)
	}
	if len(current.Nodes) == 0 {
		return out.String() + "No matching nodes reported.\n"
	}
	type trends struct{ cpu, heap, gc cacheTrend }
	history := make(map[string]*trends)
	for i, s := range h {
		for _, r := range s.Nodes {
			t := history[r.NodeID]
			if t == nil {
				t = &trends{}
				for _, v := range []*cacheTrend{&t.cpu, &t.heap, &t.gc} {
					v.values = make([]*float64, len(h))
				}
				history[r.NodeID] = t
			}
			t.cpu.add(i, r.CPU)
			t.heap.add(i, r.Heap)
			t.gc.add(i, r.GCPercent)
		}
	}
	withTrend := func(label string, t cacheTrend) string {
		if len(h) < 2 || t.peak == nil {
			return label
		}
		if len(t.values) > jvmTrendWidth {
			bars := make([]*float64, jvmTrendWidth)
			for i, v := range t.values {
				slot := i * jvmTrendWidth / len(t.values)
				if v != nil && (bars[slot] == nil || *v > *bars[slot]) {
					bars[slot] = v
				}
			}
			t.values = bars
		}
		return label + " " + usageSparkline(t)
	}
	nodes := slices.Clone(current.Nodes)
	slices.SortStableFunc(nodes, func(a, b monitor.JVMReading) int {
		return cmp.Or(cmp.Compare(jvmPriority(a), jvmPriority(b)), cmp.Compare(counterValue(b.GCPercent), counterValue(a.GCPercent)), cmp.Compare(b.HighSamples, a.HighSamples))
	})
	headers := []string{"Node", "CPU", "Heap", "GC pressure", "Signal"}
	var rows, intervals [][]string
	for _, r := range nodes {
		var alerts []string
		if r.SustainedCPU {
			alerts = append(alerts, "Sustained CPU")
		} else if r.HighSamples > 0 {
			alerts = append(alerts, "High CPU")
		}
		if r.RisingHeap {
			alerts = append(alerts, "Heap rising after GC")
		} else if r.Heap != nil && *r.Heap > constants.HighHeapThreshold {
			alerts = append(alerts, "High heap")
		}
		if len(alerts) == 0 && r.GCPercent != nil && *r.GCPercent >= constants.GCPressureWarning {
			alerts = append(alerts, "High GC pressure")
		}
		t := history[r.NodeID]
		run := constants.DashString
		if r.CPU != nil {
			run = strconv.Itoa(r.HighSamples)
		}
		rows = append(rows, []string{r.Node, withTrend(jvmPercent(r.CPU), t.cpu), withTrend(jvmPercent(r.Heap), t.heap), withTrend(gcLabel(r.GCPercent), t.gc), cmp.Or(strings.Join(alerts, ", "), constants.DashString)})
		intervals = append(intervals, []string{r.Node, run, HeapLows(r), jvmPercent(r.OldPercent), Counter(r.Collections), Counter(r.GCTimeMS), Counter(r.ElapsedMS), gcHeapDelta(r)})
	}
	formatter := NewGenericTableFormatter()
	out.WriteString(formatter.FormatTable(headers, rows))
	out.WriteString(formatter.FormatTable([]string{"Node", "High CPU samples", "Post-GC lows", "Old gen", "GCs", "GC ms", "Interval ms", "Net heap after GC"}, intervals))
	if len(nodes) == 1 && len(nodes[0].Collectors) > 0 {
		rows = nil
		for name, c := range nodes[0].Collectors {
			rows = append(rows, []string{name, Counter(c.Count), Counter(c.TimeMS)})
		}
		slices.SortFunc(rows, func(a, b []string) int { return cmp.Compare(a[0], b[0]) })
		out.WriteString(formatter.FormatTable([]string{"Collector", "Collections", "Time (ms)"}, rows))
	}
	return out.String()
}
