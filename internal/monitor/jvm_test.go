package monitor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
)

func jvmTestSample(at int64, cpu, heap, count, ms float64) JVMSample {
	up := float64(at)
	maximum := 100.0
	return JVMSample{ClusterName: "catalog", ClusterUUID: "first", At: at, Nodes: map[string]JVMNode{
		"id": {Name: fixtureEast, CPU: &cpu, Heap: &heap, UptimeMS: &up, HeapMaxBytes: &maximum, Collectors: map[string]Collector{"young": {Count: &count, TimeMS: &ms}}},
	}}
}

func TestJVMTracksDistinctCPUAndPostGCLows(t *testing.T) {
	var tracker JVMTracker
	first := tracker.Observe(jvmTestSample(1000, 80, 80, 5, 2000), "")
	if first.MaxGC != nil || first.SustainedCPU != nil || len(first.Nodes[0].HeapLows) != 0 {
		t.Fatal(first)
	}
	next := tracker.Observe(jvmTestSample(2000, 90, 44, 6, 2250), "")
	if *next.MaxGC.GCPercent != 25 || next.SustainedCPU != nil {
		t.Fatal(next)
	}
	third := tracker.Observe(jvmTestSample(4000, 95, 40, 6, 2250), "")
	if third.SustainedCPU == nil || third.SustainedCPU.HighSince != 1000 || third.SustainedCPU.HighSamples != 3 || *third.MaxGC.GCPercent != 0 {
		t.Fatal(third)
	}
	if next.Nodes[0].HeapLows[0] != 44 || third.Nodes[0].HeapLows[0] != 40 {
		t.Fatal("expected the sampled low without modifying earlier samples")
	}
	hot := tracker.Observe(jvmTestSample(6000, 76, 48, 10, 3250), "")
	if hot.SustainedCPU != nil || *hot.MaxGC.GCPercent != 50 || *hot.MaxGC.Collections != 4 || hot.RisingHeap != nil {
		t.Fatal(hot)
	}
	rising := tracker.Observe(jvmTestSample(7000, 5, 54, 11, 3360), "")
	if rising.RisingHeap == nil || !slices.Equal(rising.RisingHeap.HeapLows, []float64{40, 48, 54}) {
		t.Fatal(rising.Nodes)
	}
	still := tracker.Observe(jvmTestSample(8000, 5, 80, 11, 3360), "")
	if still.RisingHeap == nil || still.RisingHeap.HeapLows[2] != 54 {
		t.Fatal(still)
	}
	if got := tracker.Observe(jvmTestSample(9000, 5, 33, 12, 3460), ""); got.RisingHeap != nil {
		t.Fatal(got)
	}
}

func TestJVMTrackerResetsAndIgnoresDuplicateSamples(t *testing.T) {
	for _, change := range []string{"collector reset", "missing", fixtureRestart, fixtureOutage, fixtureGap, fixtureCluster, fixtureReplacement, "heap limit", "duplicate", "invalid"} {
		t.Run(change, func(t *testing.T) {
			var tracker JVMTracker
			for i := 1; i <= 3; i++ {
				tracker.Observe(jvmTestSample(int64(i*1000), 90, float64(i*10), float64(i), float64(i*100)), "")
			}
			s := jvmTestSample(4000, 90, 40, 4, 400)
			n := s.Nodes["id"]
			switch change {
			case "collector reset":
				*n.Collectors["young"].TimeMS = 1
			case "missing":
				n.Collectors = nil
			case fixtureRestart:
				*n.UptimeMS = 1
			case fixtureOutage:
				tracker.Observe(JVMSample{At: 3500, Error: "offline"}, "")
			case fixtureGap:
				s.At += constants.JVMMaxGap.Milliseconds()
			case fixtureCluster:
				s.ClusterUUID = "new"
			case "heap limit":
				*n.HeapMaxBytes = 200
			case "duplicate":
				*n.UptimeMS = 3000
			case "invalid":
				*n.Collectors["young"].Count = -1
			}
			s.Nodes["id"] = n
			if change == fixtureReplacement {
				delete(s.Nodes, "id")
				s.Nodes["other"] = n
			}
			got := tracker.Observe(s, "")
			if got.RisingHeap != nil || change != "heap limit" && got.MaxGC != nil {
				t.Fatal(got)
			}
			if change == "duplicate" && got.Nodes[0].HighSamples != 3 {
				t.Fatal(got)
			}
			switch change {
			case fixtureRestart, fixtureOutage, fixtureGap, fixtureCluster, fixtureReplacement:
				if got.SustainedCPU != nil {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestJVMMultipleCollectorsAndClusterLeaders(t *testing.T) {
	var tracker JVMTracker
	var report JVMReport
	for i := 1; i <= 4; i++ {
		at := int64(i * 1000)
		s := jvmTestSample(at, 87, 20, float64(i), float64(i*50))
		count, ms := float64(i), float64(i*250)
		s.Nodes["id"].Collectors["concurrent"] = Collector{Count: &count, TimeMS: &ms}
		other := jvmTestSample(at, 10, float64(10*i), float64(i), float64(i*100)).Nodes["id"]
		other.Name = fixtureWest
		s.Nodes["other"] = other
		report = tracker.Observe(s, "")
	}
	if report.SustainedCPU.Node != fixtureEast || report.RisingHeap.Node != fixtureWest || report.MaxGC.Node != fixtureEast || *report.MaxGC.GCPercent != 30 || *report.MaxGC.Collections != 2 {
		t.Fatal(report.Nodes)
	}
}

func TestJVMLoadsElasticsearchProcessAndCollectorCounters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		_, _ = io.WriteString(w, `{"cluster_name":"test","nodes":{"a":{"name":"east","os":{"cpu":{"percent":90}},"process":{"timestamp":1500,"cpu":{"percent":14}},"jvm":{"uptime_in_millis":500,"mem":{"heap_used_percent":23,"heap_used_in_bytes":500,"pools":{"old":{"used_in_bytes":10,"max_in_bytes":50}}},"gc":{"collectors":{"young":{"collection_count":2,"collection_time_in_millis":11},"G1 Concurrent GC":{"collection_count":1,"collection_time_in_millis":7}}}}}}}`)
	}))
	defer server.Close()
	s, err := LoadJVM(context.Background(), elastic.NewClient(server.URL, "", "", false))
	if err != nil {
		t.Fatal(err)
	}
	n := s.Nodes["a"]
	if *n.CPU != 14 || *n.Heap != 23 || *n.HeapUsedBytes != 500 || *n.OldPercent != 20 || *n.UptimeMS != 500 || *n.ProcessAt != 1500 || len(n.Collectors) != 2 {
		t.Fatal(n)
	}
}

func TestGCHeapDeltaUsesComparableCollectionIntervals(t *testing.T) {
	for _, test := range []struct {
		name               string
		count, used, delta float64
		available          bool
	}{
		{"multiple", 4, 45, -30, true},
		{"growth", 2, 86, 11, true},
		{"unchanged", 2, 75, 0, true},
		{"no collection", 1, 50, 0, false},
		{"reset", 0, 44, 0, false},
		{"new max", 2, 40, 0, false},
		{fixtureRestart, 2, 30, 0, false},
		{fixtureGap, 2, 20, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var tracker JVMTracker
			before := jvmTestSample(1000, 20, 75, 1, 0)
			n := before.Nodes["id"]
			used := 75.0
			n.HeapUsedBytes = &used
			before.Nodes["id"] = n
			if r := tracker.Observe(before, "").Nodes[0]; r.GCHeapDeltaBytes != nil {
				t.Fatal(r)
			}
			s := jvmTestSample(2000, 90, test.used, test.count, 300)
			node := s.Nodes["id"]
			node.HeapUsedBytes = &test.used
			switch test.name {
			case "new max":
				*node.HeapMaxBytes = 200
			case fixtureRestart:
				*node.UptimeMS = 10
			case fixtureGap:
				s.At += constants.JVMMaxGap.Milliseconds()
			}
			s.Nodes["id"] = node
			got := tracker.Observe(s, "").Nodes[0]
			if !test.available {
				if got.GCHeapDeltaBytes != nil || got.GCHeapDeltaPoints != nil {
					t.Fatal(got)
				}
			} else if got.GCHeapDeltaBytes == nil || *got.GCHeapDeltaBytes != test.delta || *got.GCHeapDeltaPoints != test.delta {
				t.Fatal(got)
			}
		})
	}
}

func TestJVMCapturesWorkersForTheSameNodeAndRefresh(t *testing.T) {
	const raw = `::: {east}{id}{session}
Hot threads at 2026-01-02T10:06:25.000, interval=500ms:
94.0% [cpu=88.0%, other=6.0%] (470ms out of 500ms) cpu usage by thread 'elasticsearch[east][search][T#4]'
  unique snapshot
    org.apache.lucene.search.IndexSearcher.search(Unknown Source)
::: {west}{other}{session}
Hot threads at 2026-01-02T10:06:25.000, interval=500ms:
99.0% (495ms out of 500ms) cpu usage by thread 'GC Thread#1'
::: {quiet}{quietID}{session}
Hot threads at 2026-01-02T10:06:25.000, interval=500ms:`
	j := JVMReport{Nodes: []JVMReading{{Node: fixtureEast, NodeID: "id"}, {Node: fixtureEast, NodeID: fixtureReplacement}, {Node: "quiet", NodeID: "quietID"}, {Node: fixtureWest, NodeID: "other"}}}
	j.AttachThreads(raw)
	east := j.Nodes[0].HotThreads
	if east == nil || len(east.Rows) != 1 || east.Rows[0].Label != "Search" || east.Rows[0].Frame != "IndexSearcher.search" || east.Rows[0].Value != 88 {
		t.Fatal(east)
	}
	if j.Nodes[1].HotThreads != nil || j.Nodes[2].HotThreads == nil || len(j.Nodes[2].HotThreads.Rows) != 0 || j.Nodes[3].HotThreads.Rows[0].Label != "Garbage collection" {
		t.Fatal(j.Nodes)
	}
}

func TestJVMSelectionUsesNodePeaksAndExactTimes(t *testing.T) {
	var h JVMHistory
	for i, cpu := range []float64{90, 20, 90} {
		west := 100 - cpu
		h.Add(JVMReport{At: int64(i+1) * 1000, Nodes: []JVMReading{{NodeID: fixtureEast, CPU: &cpu}, {NodeID: fixtureWest, CPU: &west}}})
	}
	peak, err := h.Selected("peak")
	if err != nil || len(peak) != 2 || peak[0].At != 2000 || peak[0].Nodes[0].NodeID != fixtureWest || peak[1].At != 3000 || peak[1].Nodes[0].NodeID != fixtureEast || len(h[2].Nodes) != 2 {
		t.Fatal(peak, err)
	}
	for _, at := range []string{"2", time.UnixMilli(2000).Format(time.TimeOnly), "1970-01-01T00:00:02Z"} {
		selected, err := h.Selected(at)
		if err != nil || len(selected) != 1 || selected[0].At != 2000 || len(selected[0].Nodes) != 2 {
			t.Fatal(at, selected, err)
		}
	}
	h[0].Nodes[0].Queries = &QuerySnapshot{Rows: []QueryActivity{{RunningMS: 875}}}
	h[2].Nodes[0].Queries = &QuerySnapshot{Rows: []QueryActivity{{RunningMS: 60}}}
	longest, err := h.Selected("longest")
	if err != nil || len(longest) != 1 || longest[0].At != 1000 || len(longest[0].Nodes) != 1 || longest[0].Nodes[0].NodeID != fixtureEast {
		t.Fatal(longest, err)
	}
	h.Add(JVMReport{At: 3250})
	for _, at := range []string{"0", "123", "garbage", "6", time.UnixMilli(3000).Format(time.TimeOnly), "1970-01-01T00:00:05Z"} {
		if _, err := h.Selected(at); err == nil {
			t.Fatalf("accepted invalid or ambiguous time %q", at)
		}
	}
}

const (
	fixtureEast        = "east"
	fixtureWest        = "west"
	fixtureReplacement = "replacement"
	fixtureRestart     = "restart"
	fixtureOutage      = "outage"
	fixtureGap         = "gap"
	fixtureCluster     = "cluster"
	fixtureSearch      = "search"
	fixtureParent      = "parent"
	fixtureLarge       = "large"
)
