package monitor

import (
	"math"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
)

func cacheSeries(values ...float64) []*float64 {
	var points []*float64
	for _, v := range values {
		if math.IsNaN(v) {
			points = append(points, nil)
		} else {
			points = append(points, &v)
		}
	}
	return points
}

func TestCacheForecastUsesActualTimesAndEarliestNode(t *testing.T) {
	var h CacheHistory
	for _, minute := range []int64{0, 2, 3, 5} {
		east, west := 40+float64(minute)*6, 90+float64(minute)*0.5
		h.Add(CacheSample{At: minute * time.Minute.Milliseconds(), MaxSearchNode: fixtureWest, MaxSearchPercent: &west, Nodes: []CacheReading{
			{ID: "west-id", Name: fixtureWest, SearchPercent: &west}, {ID: "east-id", Name: fixtureEast, SearchPercent: &east},
		}})
	}
	f := h.Forecast()
	if f.FirstNode != fixtureEast || f.FirstID != "east-id" || len(f.Nodes) != 2 || f.Nodes["east-id"].Samples != 4 || f.Nodes["east-id"].PointsPerHour != 360 || f.Nodes["east-id"].SecondsToFull != 300 {
		t.Fatal(f)
	}
	if f.Nodes["west-id"].SecondsToFull != 900 {
		t.Fatal(f)
	}
	h[3].Nodes[0].ID = fixtureReplacement
	if f := h.Forecast(); len(f.Nodes) != 1 || f.FirstNode != fixtureEast {
		t.Fatal(f)
	}
	h.Add(CacheSample{At: 6 * time.Minute.Milliseconds(), Error: "missing"})
	if f := h.Forecast(); len(f.Nodes) > 0 {
		t.Fatal(f)
	}
}

func TestCacheForecastRequiresSustainedGrowth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		points []*float64
		times  []int64
	}{
		{"warmup", cacheSeries(51, 54, 57), nil},
		{"unchanged", cacheSeries(50, 50, 50, 50), nil},
		{"noise", cacheSeries(50, 51, 50, 52, 51, 52), nil},
		{"single jump", cacheSeries(10, 10, 10, 94), nil},
		{"two flat intervals", cacheSeries(10, 12, 13, 15, 15, 15), nil},
		{"drop", cacheSeries(50, 60, 70, 80, 60), nil},
		{"missing then recovery", cacheSeries(10, 20, 30, 40, math.NaN(), 50, 60, 70), nil},
		{"last missing", cacheSeries(10, 20, 30, 40, math.NaN()), nil},
		{"invalid", cacheSeries(-1, 0, 1, 2), nil},
		{"duplicate time", cacheSeries(20, 30, 40, 50), []int64{0, 1, 1, 2}},
		{"out of order", cacheSeries(20, 30, 40, 50), []int64{0, 2, 1, 3}},
		{fixtureOutage, cacheSeries(10, 11, 12, 13, 14), []int64{0, 10, 20, 30, 3600}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.times == nil {
				for i := range tc.points {
					tc.times = append(tc.times, int64(i)*time.Second.Milliseconds())
				}
			}
			w := CacheWindow{Times: tc.times, Values: map[string][]*float64{"a": tc.points}}
			if f := w.Forecast(); f.FirstID != "" || len(f.Nodes) > 0 {
				t.Fatal(f)
			}
		})
	}
}

func TestCacheForecastLimitStaircaseAndWindow(t *testing.T) {
	w := CacheWindow{Times: []int64{0, 1000, 2000, 3000, 4000}, Values: map[string][]*float64{
		"stairs": cacheSeries(30, 40, 40, 50, 60),
		"full":   cacheSeries(100, 100, 100, 100, 100),
		"over":   cacheSeries(101, 103, 105, 107, 109),
	}}
	f := w.Forecast()
	if f.FirstID != "full" || len(f.Nodes) != 3 || f.Nodes["over"].SecondsToFull != 0 || f.Nodes["over"].PointsPerHour <= 0 || f.Nodes["stairs"].SecondsToFull <= 0 {
		t.Fatal(f)
	}
	var history CacheHistory
	for i := range constants.CacheForecastWindow + 1 {
		value := float64(i)
		history.Add(CacheSample{At: int64(i) * time.Second.Milliseconds(), ClusterName: "catalog", Nodes: []CacheReading{{ID: "a", SearchPercent: &value}}})
	}
	if f := history.Forecast(); f.Nodes["a"].Samples != constants.CacheForecastWindow {
		t.Fatal(f)
	}
	history.Add(CacheSample{At: 20000, ClusterName: "events", Nodes: []CacheReading{{ID: "a", SearchPercent: cacheSeries(50)[0]}}})
	if f := history.Forecast(); len(f.Nodes) > 0 {
		t.Fatal(f)
	}
}

func TestExhaustedBudgetWithoutPercentageOverridesLaterForecast(t *testing.T) {
	var h CacheHistory
	for i := range 4 {
		v := float64(i)
		report := VectorCache{Nodes: []VectorCacheNode{
			{ID: "a", CacheNode: CacheNode{Name: "growing", SearchPercent: &v}},
			{ID: "b", CacheNode: CacheNode{Name: "no-budget", SearchShortfall: 1024}},
		}}
		h.Add(report.Sample(int64(i)*10000, ""))
	}
	f := h.Forecast()
	if f.FirstNode != "no-budget" || f.Nodes["b"].SecondsToFull != 0 || f.Nodes["a"].SecondsToFull <= 0 {
		t.Fatal(f)
	}
}
