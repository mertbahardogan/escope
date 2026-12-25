package monitor

import (
	"math"
	"slices"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
)

type CacheWindow struct {
	Times    []int64
	Values   map[string][]*float64
	NoBudget map[string]bool
}

type UsageProjection struct {
	Samples       int
	PointsPerHour float64
	SecondsToFull float64
}

type CacheForecast struct {
	FirstID   string
	FirstNode string `json:",omitempty"`
	Nodes     map[string]UsageProjection
}

func (h CacheHistory) Forecast() CacheForecast {
	h = h[max(0, len(h)-constants.CacheForecastWindow):]
	window := CacheWindow{Times: make([]int64, len(h)), Values: make(map[string][]*float64), NoBudget: make(map[string]bool)}
	for i, s := range h {
		window.Times[i] = s.At
		if s.Error != "" {
			continue
		}
		for _, n := range s.Nodes {
			if window.Values[n.ID] == nil {
				window.Values[n.ID] = make([]*float64, len(h))
			}
			window.Values[n.ID][i] = n.SearchPercent
			if i == len(h)-1 && n.NoBudget {
				window.NoBudget[n.ID] = true
			}
		}
	}
	forecast := window.Forecast()
	if forecast.FirstID != "" {
		for _, n := range h[len(h)-1].Nodes {
			if n.ID == forecast.FirstID {
				forecast.FirstNode = n.Name
				break
			}
		}
	}
	return forecast
}

func (w CacheWindow) Forecast() CacheForecast {
	result := CacheForecast{Nodes: make(map[string]UsageProjection)}
	if len(w.Times) == 0 || len(w.Times) > constants.CacheForecastWindow {
		return result
	}
	maxGap := forecastGap(w.Times)
	for id, values := range w.Values {
		if id == "" || len(values) != len(w.Times) {
			continue
		}
		projection, ok := projectUsage(w.Times, values, maxGap, true)
		if !ok && !w.NoBudget[id] {
			continue
		}
		result.Nodes[id] = projection
		first := result.Nodes[result.FirstID]
		if result.FirstID == "" || projection.SecondsToFull < first.SecondsToFull || projection.SecondsToFull == first.SecondsToFull && id < result.FirstID {
			result.FirstID = id
		}
	}
	return result
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}

func forecastGap(times []int64) float64 {
	var gaps []float64
	for i := 1; i < len(times); i++ {
		if times[i] > times[i-1] && times[i-1] >= 0 {
			gaps = append(gaps, float64(times[i]-times[i-1]))
		}
	}
	return median(gaps) * constants.CacheForecastGapFactor
}

func projectUsage(times []int64, values []*float64, maxGap float64, allowPlateaus bool) (UsageProjection, bool) {
	last := len(times) - 1
	valid := func(i int) bool {
		v := values[i]
		return times[i] >= 0 && v != nil && *v >= 0 && !math.IsInf(*v, 0)
	}
	if !valid(last) {
		return UsageProjection{}, false
	}
	atLimit := *values[last] >= constants.HundredMultiplier
	start, rises := last, 0
	for start > 0 && valid(start-1) {
		gap := times[start] - times[start-1]
		delta := *values[start] - *values[start-1]
		if gap <= 0 || float64(gap) > maxGap || delta < 0 {
			break
		}
		if delta > 0 {
			rises++
		} else if !allowPlateaus || start < last && *values[start] == *values[start+1] {
			break
		}
		start--
	}
	if rises < constants.CacheForecastRises {
		return UsageProjection{}, atLimit
	}
	var slopes []float64
	for i := start; i < last; i++ {
		for j := i + 1; j <= last; j++ {
			slopes = append(slopes, (*values[j]-*values[i])*float64(time.Hour/time.Millisecond)/float64(times[j]-times[i]))
		}
	}
	rate := median(slopes)
	seconds := max(0, constants.HundredMultiplier-*values[last]) * time.Hour.Seconds() / rate
	if rate <= 0 || math.IsInf(rate, 0) || math.IsInf(seconds, 0) || math.IsNaN(seconds) {
		return UsageProjection{}, atLimit
	}
	return UsageProjection{Samples: last - start + 1, PointsPerHour: rate, SecondsToFull: seconds}, true
}
