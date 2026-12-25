package ui

import (
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func TestPressureHistoryShowsPastSourcesAfterRecovery(t *testing.T) {
	var history monitor.PressureHistory
	var prev monitor.PressureSample
	for i, value := range []float64{100, 109, 109} {
		s := monitor.PressureSample{At: int64(i+1) * 1000, Nodes: map[string]monitor.PressureNode{
			"node": {Name: "east", BreakerTrips: map[string]float64{"parent": value, "request": 0}},
		}}
		history.Add(s.Compare(prev, constants.PressureMetric, "", ""))
		prev = s
	}
	result := FormatPressureHistory(history, "Test", "")
	for _, part := range []string{"0 new", "109 lifetime", "parent", "-█▁", "Last rise"} {
		if !strings.Contains(result, part) {
			t.Error(result)
		}
	}
}

func TestPressureUsageHistory(t *testing.T) {
	var history monitor.PressureHistory
	limit := 100.0
	for i, queued := range []float64{80, 97, 0} {
		r := monitor.PressureReading{Node: "east", NodeID: "x", Source: "search", Metric: constants.QueueUsageMetric, Queue: &queued, QueueSize: &limit, UsagePercent: &queued}
		history.Add(monitor.PressureReport{At: int64(i+1) * 1000, Metric: r.Metric, Readings: []monitor.PressureReading{r}, PressureTotals: monitor.PressureTotals{MaxQueue: &r}})
	}
	result := FormatPressureHistory(history, "Test", "")
	for _, part := range []string{"east / search", "0 / 100", "97.0% critical", "Usage history", "Peak at"} {
		if !strings.Contains(result, part) {
			t.Error(result)
		}
	}
}

func TestPressureHistoryReportsTimeToLimit(t *testing.T) {
	var history monitor.PressureHistory
	limit := 100.0
	for i, usage := range []float64{20, 30, 40, 50} {
		r := monitor.PressureReading{NodeID: "east", Node: "catalog-a", Source: "write", Metric: constants.QueueUsageMetric, Queue: &usage, QueueSize: &limit, UsagePercent: &usage}
		history.Add(monitor.PressureReport{At: int64(i+1) * 5000, Metric: r.Metric, Readings: []monitor.PressureReading{r}})
	}
	result := FormatPressureHistory(history, "Catalog", "")
	for _, want := range []string{"Queue to limit · catalog-a / write", "↑ ~25s", "over 4 samples", "To limit"} {
		if !strings.Contains(result, want) {
			t.Error(result)
		}
	}
	if strings.Contains(FormatPressureHistory(history[:3], "Catalog", ""), "To limit") {
		t.Fatal("drew a premature estimate")
	}
}
