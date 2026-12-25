package ui

import (
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/monitor"
)

func TestFormatVectorCache(t *testing.T) {
	report := &monitor.VectorCache{ReserveGiB: 0.7494, Nodes: []monitor.VectorCacheNode{
		{CacheNode: monitor.CacheNode{Name: "small", SearchFit: "Shortfall", SearchShortfall: 200}, Indices: []monitor.VectorContribution{{Index: "images"}, {Index: "books"}}},
		{CacheNode: monitor.CacheNode{Name: "large", SearchFit: "Fits"}, Indices: []monitor.VectorContribution{{Index: "other"}}},
	}}
	out := FormatVectorCache(report, "small")
	for _, text := range []string{"0.7494 GiB", "small", "Shortfall 200b", "images", "books"} {
		if !strings.Contains(out, text) {
			t.Fatal(out)
		}
	}
	if strings.Contains(out, "large") || strings.Contains(out, "other") {
		t.Fatal(out)
	}
}

func TestVectorCacheNodeSummary(t *testing.T) {
	search, full, remaining := 0.026, 120.0, 2048.0
	report := &monitor.VectorCache{Nodes: []monitor.VectorCacheNode{
		{CacheNode: monitor.CacheNode{
			Name: "data-a", SearchFit: "Fits", SearchPercent: &search, SearchRemainingBytes: &remaining,
			FullFit: "Shortfall", FullPercent: &full, FullShortfall: 200,
		}, Indices: []monitor.VectorContribution{{Index: "images"}}},
	}}
	out := FormatVectorCacheNodes(report)
	for _, text := range []string{"Search %", "0.03%", "2.0kb left", "120.00%", "Shortfall 200b"} {
		if !strings.Contains(out, text) {
			t.Fatal(out)
		}
	}
	if strings.Contains(out, "images") {
		t.Fatal(out)
	}
}

func TestVectorCacheHistory(t *testing.T) {
	low, full, high := 0.0, 100.0, 122.34
	var samples monitor.CacheHistory
	for i, v := range []*float64{&low, nil, &high, &full} {
		s := monitor.CacheSample{At: int64(i+1) * 1000, ClusterName: "Catalog", MaxSearchPercent: v, MaxSearchNode: "east"}
		if v != nil {
			s.Nodes = []monitor.CacheReading{{ID: "old", Name: "east", SearchPercent: v}, {ID: "other", Name: "west", SearchPercent: &low}}
		}
		samples.Add(s)
	}
	out := FormatCacheHistory(samples, "", "old")
	for _, want := range []string{"Catalog", "Cluster max", "100.00%", "0.00%", "122.34%", "▁-█", " 1 ", "east"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in %s", want, out)
		}
	}
	if strings.Contains(out, "west") {
		t.Fatal(out)
	}
	samples.Add(monitor.CacheSample{At: 5000, Nodes: []monitor.CacheReading{{ID: "new", Name: "east", SearchPercent: &low}}})
	out = FormatCacheHistory(samples, "", "east")
	if !strings.Contains(out, "east (new)") || !strings.Contains(out, "east (old)") || !strings.Contains(out, "----▁") {
		t.Fatal(out)
	}
}

func TestCacheHistoryHighlightsFirstToFullEvenWithNodeFilter(t *testing.T) {
	var samples monitor.CacheHistory
	for i := range 4 {
		growing, stable := 40.0+float64(i)*10, 95.0
		samples.Add(monitor.CacheSample{At: int64(i) * 10000, MaxSearchNode: "west", MaxSearchPercent: &stable, Nodes: []monitor.CacheReading{
			{ID: "a", Name: "east", SearchPercent: &growing}, {ID: "b", Name: "west", SearchPercent: &stable},
		}})
	}
	out := FormatCacheHistory(samples, "Catalog", "west")
	if !strings.Contains(out, "First to 100% · east in ~30s") || !strings.Contains(out, "↑ ~30s") || strings.Contains(out, "| east ") {
		t.Fatal(out)
	}
}
