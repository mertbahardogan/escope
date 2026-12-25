package cluster

import (
	"testing"

	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func TestOverviewUsesProcessCPU(t *testing.T) {
	osCPU := 3.0
	entry := target{DisplayName: "Catalog", Snapshot: &monitor.Snapshot{
		Health:   &models.ClusterInfo{ClusterName: "catalog-real"},
		Nodes:    []models.NodeInfo{{Name: "a", CPUPercent: "81%"}, {Name: "b", CPUPercent: "19%"}, {Name: "missing", CPUPercent: "-"}},
		Activity: map[string]monitor.Activity{"b": {CPU: &osCPU}},
	}}
	row := entry.row()
	if row[1] != "Catalog" || row[3] != "catalog-real" || row[6] != "81.0%" || row[7] != "a" || row[8] != "50.0%" {
		t.Fatal(row)
	}
	if len(row) != len((&target{}).row()) {
		t.Fatal("inconsistent CSV width")
	}
}

func TestCacheRateResetsAfterNodeRestart(t *testing.T) {
	before, after := 10.0, 30.0
	old := &monitor.Snapshot{At: 1000, Activity: map[string]monitor.Activity{"data": {UptimeMS: &before, ReadOps: &before}}}
	current := &monitor.Snapshot{At: 3000, Activity: map[string]monitor.Activity{"data": {UptimeMS: &after, ReadOps: &after}}}
	memory, _, _ := cacheRows(current, old, "")
	if memory[0][6] != "10.00" {
		t.Fatal(memory)
	}
	current.Activity["data"] = monitor.Activity{UptimeMS: new(float64), ReadOps: &after}
	memory, _, _ = cacheRows(current, old, "")
	if memory[0][6] != missing {
		t.Fatal(memory)
	}
}

func TestOverviewVectorCachePeak(t *testing.T) {
	entry := target{Snapshot: &monitor.Snapshot{Health: &models.ClusterInfo{}}}
	if row := entry.row(); row[9] != missing || row[10] != missing {
		t.Fatal(row)
	}
	peak := 108.312
	entry.Snapshot.VectorCache = &monitor.VectorCache{MaxSearchNode: "data-2", MaxSearchPercent: &peak}
	if row := entry.row(); row[9] != "108.31%" || row[10] != "data-2" {
		t.Fatal(row)
	}
	peak = 0
	if row := entry.row(); row[9] != "0.00%" || row[10] != "data-2" {
		t.Fatal(row)
	}
}

func TestCacheHistoryFilterAndExport(t *testing.T) {
	peak, zero := 125.004, 0.0
	v := monitor.VectorCache{ClusterName: "example", MaxSearchNode: "data-b", MaxSearchPercent: &peak, Nodes: []monitor.VectorCacheNode{
		{ID: "a", CacheNode: monitor.CacheNode{Name: "data-a", SearchPercent: &zero}},
		{ID: "b", CacheNode: monitor.CacheNode{Name: "data-b", SearchPercent: &peak}},
	}}
	for _, node := range []string{"a", "data-a"} {
		report := cacheReport{Alias: "home", CacheSample: v.Sample(1000, node)}
		rows := report.rows()
		if len(rows) != 1 || rows[0][4] != "125.004" || rows[0][5] != "data-b" || rows[0][8] != "data-a" || rows[0][9] != "0" {
			t.Fatal(rows)
		}
	}
	missing := cacheReport{CacheSample: (*monitor.VectorCache)(nil).Sample(2000, "")}
	rows := missing.rows()
	if len(rows) != 1 || len(rows[0]) != 14 || rows[0][4] != "" || rows[0][9] != "" {
		t.Fatal(rows)
	}
}

func TestCacheForecastExport(t *testing.T) {
	r := cacheReport{
		CacheSample: monitor.CacheSample{Nodes: []monitor.CacheReading{{ID: "a"}, {ID: "b"}}},
		Forecast: monitor.CacheForecast{FirstID: "b", FirstNode: "fast", Nodes: map[string]monitor.UsageProjection{
			"b": {Samples: 4, PointsPerHour: 25, SecondsToFull: 1800},
		}},
	}
	rows := r.rows()
	if rows[0][10] != "" || rows[0][11] != "" || rows[0][12] != "fast" || rows[0][13] != "1800" || rows[1][10] != "25" || rows[1][11] != "1800" {
		t.Fatal(rows)
	}
}

func TestPressureForecastExport(t *testing.T) {
	r := pressureReport{PressureReport: monitor.PressureReport{Readings: []monitor.PressureReading{
		{Node: "a", Source: "search", Forecast: &monitor.UsageProjection{PointsPerHour: 1800, SecondsToFull: 12, Samples: 6}},
		{Node: "b", Source: "search"},
		{Node: "c", Source: "write", Forecast: &monitor.UsageProjection{}},
	}}}
	rows := r.rows()
	if len(rows) != 3 || rows[0][19] != "1800" || rows[0][20] != "12" || rows[0][21] != "6" || rows[1][20] != "" || rows[2][20] != "0" || rows[2][19] != "" {
		t.Fatal(rows)
	}
	if len(rows[0]) != len((pressureReport{}).rows()[0]) {
		t.Fatal("inconsistent CSV width")
	}
}
