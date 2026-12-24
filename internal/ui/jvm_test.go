package ui

import (
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func TestJVMHistoryHighlightsIncidentsAndPreservesBriefPeaks(t *testing.T) {
	var h monitor.JVMHistory
	for i := range constants.JVMHistoryLimit {
		cpu, gc := 86.0, 0.0
		if i == 1 {
			gc = 100
		}
		if i == constants.JVMHistoryLimit-1 {
			gc = constants.GCPressureCritical
		}
		n := monitor.JVMReading{
			Node: "data-east", NodeID: "east", CPU: &cpu, HighSamples: i + 1, SustainedCPU: true,
			GCPercent: &gc, HeapLows: []float64{35, 42, 51}, RisingHeap: true,
		}
		h.Add(monitor.JVMReport{Nodes: []monitor.JVMReading{{Node: "data-west", NodeID: "west"}, n}, SustainedCPU: &n, RisingHeap: &n, MaxGC: &n})
	}
	got := FormatJVMHistory(h, "Products")
	for _, want := range []string{"Sustained CPU", "Heap rising after GC", "35% → 42% → 51%", "50.0% critical █" + strings.Repeat("▁", jvmTrendWidth-2) + "▅"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Index(got, "data-west") < strings.Index(got, "data-east") {
		t.Fatal(got)
	}
	signals := JVMOverview(&h[len(h)-1])
	for i, want := range []string{"86% × 60", "35% → 42% → 51%", "50.0% critical"} {
		if !strings.Contains(signals[i], want) {
			t.Fatal(signals)
		}
	}
}

func TestJVMChartComparesEachNodeAndShowsCollectionIntervals(t *testing.T) {
	var h monitor.JVMHistory
	for i := range 4 {
		cpu, heap, gc := 90.0, 60.0, 0.0
		count, ms := 0.0, 0.0
		n := monitor.JVMReading{NodeID: "east", Node: "east", CPU: &cpu, Heap: &heap, GCPercent: &gc, Collections: &count, GCTimeMS: &ms}
		if i == 1 || i == 3 {
			delta := -20.0
			gc = 55
			if i == 3 {
				delta = 5
				gc = 10
			}
			count = 2
			ms = gc * 10
			bytes := delta * constants.BytesInMB
			n.GCHeapDeltaPoints, n.GCHeapDeltaBytes = &delta, &bytes
		}
		s := monitor.JVMReport{At: int64(i+1) * 1000, Nodes: []monitor.JVMReading{n}}
		if i != 2 {
			s.Nodes = append(s.Nodes, monitor.JVMReading{NodeID: "west", Node: "west", Heap: &heap})
		}
		h.Add(s)
	}
	if FormatJVMCharts(h[:1]) != "" {
		t.Fatal("expected two or more samples")
	}
	plot := FormatJVMCharts(h)
	east, west, ok := strings.Cut(plot, "west ·")
	if !ok || strings.Contains(west, "Net heap change") {
		t.Fatal(plot)
	}
	for _, want := range []string{"C CPU   H JVM heap   G GC pressure", "90% │C C C C", "GC │  ●   ●", "High CPU and GC pressure coincided in 1", "-20.00 MiB · -20.0 pp", "+5.00 MiB · +5.0 pp"} {
		if !strings.Contains(east, want) {
			t.Fatalf("missing %q in %s", want, plot)
		}
	}
}

func TestJVMChartIncludesOnlyTheSelectedWorkers(t *testing.T) {
	var h monitor.JVMHistory
	for i, cpu := range []float64{42, 97, 25, 12} {
		gc := 34.0
		r := monitor.JVMReading{Node: "east", NodeID: "a", CPU: &cpu, GCPercent: &gc}
		if i == 1 {
			r.Queries = &monitor.QuerySnapshot{At: 2000, Total: 1, Rows: []monitor.QueryActivity{{ID: "node:4", Summary: "Range · price", RunningMS: 810, Shards: 2, Indices: []string{"orders-v1"}}}}
		}
		if i < 3 {
			r.HotThreads = &monitor.ThreadReport{}
		}
		if i < 2 {
			r.HotThreads.Rows = []monitor.Thread{{Label: []string{"Indexing", "Search"}[i], Worker: "8", Value: 93, Interval: "500ms"}}
		}
		h.Add(monitor.JVMReport{At: int64(i+1) * 1000, Nodes: []monitor.JVMReading{r}})
	}
	got, err := JVMChartsAt(h, "peak")
	for _, expected := range []string{"Hot threads · east · Column 2", "GC pressure 34.0% warning", "Search", "T#8", "93.0%", "500ms", "orders-v1", "Range · price", "810ms"} {
		if err != nil || !strings.Contains(got, expected) || strings.Contains(got, "Indexing") {
			t.Fatal(got, err)
		}
	}
	for _, test := range []struct{ at, expect string }{{"1", "Indexing"}, {"3", "no active threads"}, {"4", "No hot thread capture"}} {
		got, err = JVMChartsAt(h, test.at)
		if err != nil || !strings.Contains(got, test.expect) || strings.Contains(got, "orders-v1") || strings.Contains(got, "Search") {
			t.Fatal(got, err)
		}
	}
}
