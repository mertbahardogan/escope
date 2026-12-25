package monitor

import (
	"slices"

	"github.com/mertbahardogan/escope/internal/constants"
)

func (w CacheWindow) PressureForecast() map[string]UsageProjection {
	forecast := make(map[string]UsageProjection)
	if len(w.Times) == 0 || len(w.Times) > constants.CacheForecastWindow {
		return forecast
	}
	maxGap := forecastGap(w.Times)
	for id, values := range w.Values {
		if id == "" || len(values) != len(w.Times) {
			continue
		}
		if p, ok := projectUsage(w.Times, values, maxGap, false); ok {
			forecast[id] = p
		}
	}
	return forecast
}

func (r PressureReading) key() [3]string {
	return [3]string{r.NodeID, r.Metric, r.Source}
}

func sameLimit(a, b *float64) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (h *PressureHistory) AddForecast(r PressureReport) PressureReport {
	h.Add(r)
	if excess := len(*h) - constants.CacheForecastWindow; excess > 0 {
		clear((*h)[:excess])
		*h = (*h)[excess:]
	}
	return h.Forecast()
}

func (h PressureHistory) Forecast() PressureReport {
	if len(h) == 0 {
		return PressureReport{}
	}
	h = h[max(0, len(h)-constants.CacheForecastWindow):]
	current := h[len(h)-1]
	if current.Error != "" {
		return current
	}
	current.FirstQueue, current.FirstBreaker = nil, nil
	current.Readings = slices.Clone(current.Readings)
	times := make([]int64, len(h))
	for i, report := range h {
		times[i] = report.At
	}
	maxGap := forecastGap(times)
	type series struct {
		row    *PressureReading
		values []*float64
	}
	active := make(map[[3]string]series)
	for i := range current.Readings {
		r := &current.Readings[i]
		r.Forecast = nil
		if r.NodeID != "" && r.UsagePercent != nil && *r.UsagePercent > 0 {
			active[r.key()] = series{r, make([]*float64, len(h))}
		}
	}
	for i, report := range h {
		if report.Error != "" || report.ClusterName != current.ClusterName {
			continue
		}
		for _, r := range report.Readings {
			s, ok := active[r.key()]
			if !ok || !sameLimit(r.QueueSize, s.row.QueueSize) || !sameLimit(r.LimitBytes, s.row.LimitBytes) || !sameLimit(r.Overhead, s.row.Overhead) {
				continue
			}
			if r.reset && i > 0 {
				s.values[i-1] = nil
			}
			s.values[i] = r.UsagePercent
		}
	}
	for i := range current.Readings {
		r := &current.Readings[i]
		s, ok := active[r.key()]
		if !ok {
			continue
		}
		p, ok := projectUsage(times, s.values, maxGap, false)
		if !ok {
			continue
		}
		r.Forecast = &p
		first := &current.FirstBreaker
		if r.IsQueue() {
			first = &current.FirstQueue
		}
		best := *first
		if best == nil || p.SecondsToFull < best.Forecast.SecondsToFull ||
			p.SecondsToFull == best.Forecast.SecondsToFull && *r.UsagePercent > *best.UsagePercent {
			*first = r
		}
	}
	return current
}
