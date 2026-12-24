package monitor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
)

func pressureSample(at int64, id string, uptime, search, write, request float64) PressureSample {
	queue := 4.0
	return PressureSample{At: at, ClusterName: "catalog", Nodes: map[string]PressureNode{
		id: {Name: "data", UptimeMS: &uptime, ThreadPools: map[string]ThreadPool{
			fixtureSearch: {Queue: &queue, Rejected: &search}, fixtureWrite: {Rejected: &write},
		}, BreakerTrips: map[string]float64{"request": request}},
	}}
}

func TestPressureCountersAreComparedIndividually(t *testing.T) {
	prev := pressureSample(1000, "a", 5000, 8, 13, 4)
	s := pressureSample(2000, "a", 6000, 17, 1, 6)
	first := prev.Compare(PressureSample{}, constants.PressureMetric, "", "")
	if first.NewRejections != nil || first.NewTrips != nil || *first.TotalRejections != 21 || *first.TotalTrips != 4 {
		t.Fatal(first)
	}
	r := s.Compare(prev, constants.PressureMetric, "", "")
	if len(r.Readings) != 3 || *r.NewRejections != 9 || *r.NewTrips != 2 || *r.TotalRejections != 18 {
		t.Fatal(r)
	}
	reset := s.Compare(prev, constants.RejectionsMetric, "data", fixtureWrite)
	if len(reset.Readings) != 1 || reset.NewRejections != nil || reset.Readings[0].New != nil {
		t.Fatal(reset)
	}
	filtered := s.Compare(prev, constants.RejectionsMetric, "a", fixtureSearch)
	if len(filtered.Readings) != 1 || *filtered.Readings[0].New != 9 || *filtered.Readings[0].Queue != 4 || filtered.TotalTrips != nil {
		t.Fatal(filtered)
	}
	quiet := s.Compare(pressureSample(1500, "a", 5500, 17, 1, 6), constants.BreakerTripsMetric, "", "")
	if len(quiet.Readings) != 1 || *quiet.NewTrips != 0 || quiet.NewRejections != nil {
		t.Fatal(quiet)
	}
}

func TestPressureRequiresComparableSamples(t *testing.T) {
	s := pressureSample(2000, "a", 6000, 17, 21, 6)
	errSample := pressureSample(1000, "a", 5000, 1, 0, 2)
	errSample.Error = "unavailable"
	other := pressureSample(1000, "a", 5000, 1, 0, 2)
	other.ClusterUUID = "replaced"
	for _, prev := range []PressureSample{
		errSample, other, pressureSample(1000, "b", 5000, 1, 0, 2),
		pressureSample(1000, "a", 6500, 1, 0, 2), pressureSample(3000, "a", 4000, 1, 0, 2),
	} {
		r := s.Compare(prev, constants.PressureMetric, "", "")
		if r.NewTrips != nil || r.NewRejections != nil || len(r.Readings) != 3 {
			t.Fatal(prev, r)
		}
	}
}

func TestPressureHistoryBoundsAndClusterIsolation(t *testing.T) {
	var h PressureHistory
	for i := range constants.PressureHistoryLimit + 1 {
		h.Add(PressureReport{At: int64(i), ClusterName: "catalog"})
	}
	if len(h) != constants.PressureHistoryLimit || h[0].At != 1 {
		t.Fatal(len(h), h[0])
	}
	h.Add(PressureReport{ClusterName: "events"})
	if len(h) != 1 {
		t.Fatal(len(h))
	}
}

func TestPressureLimitsFromElasticsearch(t *testing.T) {
	const stats = `{"cluster_name":"store","nodes":{
		"a":{"name":"east","thread_pool":{"search":{"queue":80,"rejected":0},"merge":{"queue":300}},
			"breakers":{"parent":{"estimated_size_in_bytes":750,"limit_size_in_bytes":1000,"overhead":1,"tripped":1},
				"inflight_requests":{"estimated_size_in_bytes":48,"limit_size_in_bytes":100,"overhead":2}}},
		"b":{"name":"west","thread_pool":{"search":{"queue":9,"rejected":7},"write":{"queue":0}},
			"breakers":{"request":{"estimated_size_in_bytes":30,"limit_size_in_bytes":-1,"tripped":0}}}
	}}`
	const info = `{"nodes":{
		"b":{"thread_pool":{"search":{"queue_size":10},"write":{"queue_size":0}}},
		"a":{"thread_pool":{"search":{"queue_size":100},"merge":{"queue_size":-1}}}
	}}`
	for _, unavailable := range []bool{false, true} {
		es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			w.Header().Set("Content-Type", "application/json")
			fields := r.URL.Query().Get("filter_path")
			switch {
			case strings.HasPrefix(r.URL.Path, "/_nodes/stats/"):
				for _, field := range []string{constants.BreakerOverheadField, constants.BreakerEstimatedBytesField, constants.BreakerLimitBytesField, constants.TrippedField, constants.RejectedField, constants.QueueField} {
					if !strings.Contains(fields, field) {
						t.Errorf("missing %s in %s", field, fields)
					}
				}
				_, _ = io.WriteString(w, stats)
			case r.URL.Path == "/_nodes/thread_pool":
				if !strings.Contains(fields, constants.QueueSizeField) {
					t.Error(fields)
				}
				if unavailable {
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, `{"error":"denied"}`)
					return
				}
				_, _ = io.WriteString(w, info)
			default:
				t.Errorf("unexpected endpoint %s", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		s, err := LoadPressure(context.Background(), elastic.NewClient(es.URL, "", "", false))
		es.Close()
		if err != nil {
			t.Fatal(err)
		}
		r := s.Compare(PressureSample{}, constants.PressureMetric, "", "")
		if r.MaxBreaker == nil || r.MaxBreaker.Source != "inflight_requests" || *r.MaxBreaker.UsagePercent != 96 || *r.MaxBreaker.UsedBytes != 96 || *r.MaxBreaker.EstimatedBytes != 48 || r.MaxBreaker.New != nil {
			t.Fatalf("unexpected peak breaker %+v", r.MaxBreaker)
		}
		if r.NewRejections != nil || *r.TotalRejections != 7 || *r.TotalTrips != 1 {
			t.Fatal(r.PressureTotals)
		}
		if unavailable {
			if r.MaxQueue != nil || r.MissingQueueLimits == 0 || *s.Nodes["a"].ThreadPools[fixtureSearch].Queue != 80 {
				t.Fatal(r)
			}
			continue
		}
		checkPressureLimits(t, s, r)
	}
}

func TestSnapshotPressureUsesNodeIDAndExistingStats(t *testing.T) {
	data := map[string]any{"nodes": map[string]any{"a": map[string]any{
		"name": fixtureEast, "thread_pool": map[string]any{fixtureSearch: map[string]any{"queue": float64(3)}},
		"breakers": map[string]any{"request": map[string]any{"limit_size_in_bytes": float64(50), "estimated_size_in_bytes": float64(60)}},
	}}}
	info := map[string]any{"nodes": map[string]any{"a": map[string]any{"thread_pool": map[string]any{fixtureSearch: map[string]any{"queue_size": float64(4)}}}}}
	a := nodeActivity(data, info)[fixtureEast]
	if *a.ThreadPools[fixtureSearch].UsagePercent != 75 || *a.BreakerMemory["request"].UsagePercent != 120 {
		t.Fatal(a)
	}
}

func pressureLeaders(at int64, eastUsage, westUsage float64) PressureReport {
	s := PressureSample{At: at, ClusterName: "catalog", Nodes: map[string]PressureNode{
		"e": {Name: fixtureEast, ThreadPools: map[string]ThreadPool{fixtureSearch: {UsagePercent: &eastUsage}, fixtureWrite: {UsagePercent: &westUsage}}},
		"w": {
			Name: fixtureWest, ThreadPools: map[string]ThreadPool{fixtureSearch: {UsagePercent: &westUsage}},
			BreakerMemory: map[string]BreakerMemory{"request": {UsagePercent: &eastUsage}, fixtureParent: {UsagePercent: &westUsage}},
		},
	}}
	return s.Compare(PressureSample{}, constants.PressureMetric, "", "")
}

func TestPressurePeakSelection(t *testing.T) {
	before, after := pressureLeaders(1000, 91, 10), pressureLeaders(2000, 5, 96)
	var live PressurePeaks
	first := live.Select(before)
	second := live.Select(after)
	if !first.Pinned || len(first.Readings) != 2 || first.Readings[0].NodeID != "e" || first.Readings[0].Source != fixtureSearch || first.Readings[1].NodeID != "w" || first.Readings[1].Source != "request" {
		t.Fatal(first)
	}
	if first.Readings[0].Metric != constants.QueueUsageMetric || first.Readings[1].Metric != constants.BreakerMemoryMetric {
		t.Fatal(first.Readings)
	}
	for i, r := range second.Readings {
		if r.NodeID != first.Readings[i].NodeID || r.Source != first.Readings[i].Source || *r.UsagePercent != 5 {
			t.Fatal(second)
		}
	}
	history := PressureHistory{before, after}
	replay := history.Peaks()
	if len(replay[0].Readings) != 2 || replay[0].Readings[0].Source != fixtureWrite || replay[0].Readings[1].Source != fixtureParent || *replay[0].Readings[0].UsagePercent != 10 || *replay[1].Readings[0].UsagePercent != 96 {
		t.Fatal(replay)
	}
	if len(history[0].Readings) != 5 {
		t.Fatal("peak filter mutated original samples")
	}
}

func TestPressurePeakSelectionKeepsNodeIdentity(t *testing.T) {
	var live PressurePeaks
	if got := live.Select(PressureReport{ClusterName: "catalog"}); len(got.Readings) != 0 {
		t.Fatal(got)
	}
	first := live.Select(pressureLeaders(1000, 0, 0))
	if first.Readings[0].NodeID != "e" || first.Readings[0].Source != fixtureSearch || first.Readings[1].Source != fixtureParent {
		t.Fatal(first)
	}
	next := pressureLeaders(2000, 99, 20)
	for i := range next.Readings {
		if next.Readings[i].NodeID == "e" {
			next.Readings[i].NodeID = fixtureReplacement
		}
	}
	gap := live.Select(next)
	if gap.Readings[0].UsagePercent != nil || gap.Readings[0].NodeID != "e" || *gap.Readings[1].UsagePercent != 20 {
		t.Fatal(gap)
	}
	next = pressureLeaders(3000, 1, 95)
	next.ClusterName = "another"
	if got := live.Select(next); got.Readings[0].Source != fixtureWrite {
		t.Fatal(got)
	}
}

func risingPressure(at int64) PressureSample {
	seconds := float64(at) / 1000
	limit, steady := 100.0, 90.0
	queue, breaker := 10+2*seconds, 20+seconds
	return PressureSample{At: at, ClusterName: "catalog", ClusterUUID: "id", Nodes: map[string]PressureNode{
		"a": {
			Name: fixtureEast, UptimeMS: &seconds, ThreadPools: map[string]ThreadPool{
				fixtureSearch: {Queue: &steady, QueueSize: &limit, UsagePercent: &steady},
				fixtureWrite:  {Queue: &queue, QueueSize: &limit, UsagePercent: &queue},
			},
			BreakerMemory: map[string]BreakerMemory{fixtureParent: {UsedBytes: &steady, LimitBytes: &limit, UsagePercent: &steady}},
		},
		"b": {Name: fixtureWest, BreakerMemory: map[string]BreakerMemory{
			"request": {UsedBytes: &breaker, LimitBytes: &limit, UsagePercent: &breaker},
		}},
	}}
}

func TestPressureForecastProjectsSourcesIndependentlyOfMaxima(t *testing.T) {
	var h PressureHistory
	var prev PressureSample
	for _, at := range []int64{1000, 5000, 11000, 15000} {
		s := risingPressure(at)
		h.Add(s.Compare(prev, constants.PressureMetric, "", ""))
		prev = s
	}
	if f := h[:3].Forecast(); f.FirstQueue != nil || f.FirstBreaker != nil {
		t.Fatal("forecast before three increases")
	}
	f := h.Forecast()
	if f.MaxQueue.Source != fixtureSearch || f.FirstQueue == nil || f.FirstQueue.Source != fixtureWrite || f.FirstQueue.NodeID != "a" || f.FirstQueue.Forecast.SecondsToFull != 30 || f.FirstQueue.Forecast.PointsPerHour != 7200 {
		t.Fatal(f.FirstQueue)
	}
	if f.MaxBreaker.Source != fixtureParent || f.FirstBreaker == nil || f.FirstBreaker.Source != "request" || f.FirstBreaker.Node != fixtureWest || f.FirstBreaker.Forecast.SecondsToFull != 65 || f.FirstBreaker.Forecast.Samples != 4 {
		t.Fatal(f.FirstBreaker)
	}
	if pinned := h.Peaks().Forecast(); pinned.FirstQueue != nil || pinned.FirstBreaker != nil {
		t.Fatal("pinned history must exclude forecasts for other sources")
	}
	for _, r := range h[len(h)-1].Readings {
		if r.Forecast != nil {
			t.Fatal("forecast mutated history")
		}
	}
}

func TestPressureForecastDropsDiscontinuousSeries(t *testing.T) {
	for _, change := range []string{"flat", "drop", "missing", "restarted", "replaced", fixtureOutage, fixtureCluster, fixtureGap, "limit", "overhead"} {
		t.Run(change, func(t *testing.T) {
			var h PressureHistory
			var prev PressureSample
			for _, at := range []int64{1000, 2000, 3000, 4000, 5000} {
				s := risingPressure(at)
				if at == 4000 {
					a, b := s.Nodes["a"], s.Nodes["b"]
					switch change {
					case "drop":
						*a.ThreadPools[fixtureWrite].UsagePercent = 1
					case "flat":
						*a.ThreadPools[fixtureWrite].UsagePercent = 16
					case "missing":
						delete(a.ThreadPools, fixtureWrite)
					case "restarted":
						*a.UptimeMS = 0
					case "replaced":
						delete(s.Nodes, "a")
						s.Nodes["new"] = a
					case fixtureOutage:
						s.Error = "offline"
					case fixtureCluster:
						s.ClusterUUID = "another"
					case fixtureGap:
						s.At = 20000
					case "limit":
						*a.ThreadPools[fixtureWrite].QueueSize = 200
					case "overhead":
						m := b.BreakerMemory["request"]
						overhead := 1.2
						m.Overhead = &overhead
						b.BreakerMemory["request"] = m
					}
				}
				h.Add(s.Compare(prev, constants.PressureMetric, "", ""))
				prev = s
			}
			f := h.Forecast()
			if change == "overhead" {
				if f.FirstBreaker != nil || f.FirstQueue == nil {
					t.Fatal(f)
				}
			} else if f.FirstQueue != nil {
				t.Fatal(f.FirstQueue)
			}
		})
	}
}

func TestPressureProjectionStopsAtPlateauOrLongGap(t *testing.T) {
	w := CacheWindow{Times: []int64{0, 1000, 2000, 3000, 4000}, Values: map[string][]*float64{
		"steady": cacheSeries(12, 14, 16, 18, 18), "spike": cacheSeries(1, 1, 1, 1, 99),
		"full": cacheSeries(100, 100, 100, 100, 100), "rising": cacheSeries(20, 30, 40, 50, 60),
	}}
	p := w.PressureForecast()
	if len(p) != 2 || p["full"].SecondsToFull != 0 || p["rising"].SecondsToFull != 4 {
		t.Fatal(p)
	}
	w.Times[4] = 60000
	if _, ok := w.PressureForecast()["rising"]; ok {
		t.Fatal("bridged a long gap")
	}
}

func checkPressureLimits(t *testing.T, s PressureSample, r PressureReport) {
	t.Helper()
	if r.MaxQueue == nil || r.MaxQueue.Node != fixtureWest || *r.MaxQueue.UsagePercent != 90 || *r.MaxQueue.QueueSize != 10 {
		t.Fatalf("unexpected peak queue %+v", r.MaxQueue)
	}
	if s.Nodes["b"].ThreadPools[fixtureWrite].UsagePercent != nil || s.Nodes["a"].ThreadPools["merge"].UsagePercent != nil || s.Nodes["b"].BreakerMemory["request"].UsagePercent != nil {
		t.Fatal(s)
	}
	q := s.Compare(PressureSample{}, constants.QueueUsageMetric, "a", fixtureSearch)
	if len(q.Readings) != 1 || *q.MaxQueue.UsagePercent != 80 || q.MaxBreaker != nil || *q.TotalRejections != 0 {
		t.Fatal(q)
	}
	m := s.Compare(PressureSample{}, constants.BreakerMemoryMetric, fixtureEast, fixtureParent)
	if len(m.Readings) != 1 || *m.MaxBreaker.UsagePercent != 75 || m.MaxQueue != nil || *m.TotalTrips != 1 {
		t.Fatal(m)
	}
}

const fixtureWrite = "write"
