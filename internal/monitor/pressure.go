package monitor

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/util"
)

type PressureNode struct {
	Name          string
	UptimeMS      *float64
	ThreadPools   map[string]ThreadPool
	BreakerTrips  map[string]float64
	BreakerMemory map[string]BreakerMemory `json:",omitempty"`
}

type PressureSample struct {
	At          int64
	ClusterName string
	ClusterUUID string `json:",omitempty"`
	Nodes       map[string]PressureNode
	FailedNodes int    `json:",omitempty"`
	Error       string `json:",omitempty"`
}

type PressureReading struct {
	Forecast                                                      *UsageProjection `json:",omitempty"`
	reset                                                         bool
	NodeID, Node, Metric, Source                                  string
	New, Lifetime, Queue, QueueSize                               *float64
	EstimatedBytes, UsedBytes, LimitBytes, Overhead, UsagePercent *float64
}

func (r PressureReading) IsQueue() bool {
	return r.Metric == constants.RejectionsMetric || r.Metric == constants.QueueUsageMetric
}

type PressureTotals struct {
	FirstQueue, FirstBreaker                             *PressureReading `json:",omitempty"`
	MissingQueueLimits                                   int              `json:",omitempty"`
	MaxQueue, MaxBreaker                                 *PressureReading
	NewRejections, NewTrips, TotalRejections, TotalTrips *float64
}

type PressureReport struct {
	Pinned      bool `json:",omitempty"`
	Metric      string
	At          int64
	ClusterName string
	Error       string `json:",omitempty"`
	FailedNodes int    `json:",omitempty"`
	PressureTotals
	Readings []PressureReading
}

func IsPressureMetric(metric string) bool {
	return metric == constants.QueueUsageMetric || metric == constants.BreakerMemoryMetric || metric == constants.PressureMetric || metric == constants.RejectionsMetric || metric == constants.BreakerTripsMetric
}

func usagePercent(used, limit *float64) *float64 {
	if used == nil || *used < 0 || limit == nil || *limit <= 0 {
		return nil
	}
	percent := *used * constants.HundredMultiplier / *limit
	return &percent
}

func pressureCounters(node, info map[string]any) (map[string]ThreadPool, map[string]float64, map[string]BreakerMemory) {
	pools := make(map[string]ThreadPool)
	for name, raw := range object(node, constants.ThreadPoolField) {
		stats, _ := raw.(map[string]any)
		queue, rejected := field(stats, constants.QueueField), field(stats, constants.RejectedField)
		if queue != nil || rejected != nil {
			size := field(info, constants.ThreadPoolField, name, constants.QueueSizeField)
			pools[name] = ThreadPool{Queue: queue, Rejected: rejected, QueueSize: size, UsagePercent: usagePercent(queue, size)}
		}
	}
	trips := make(map[string]float64)
	memory := make(map[string]BreakerMemory)
	for name, raw := range object(node, constants.BreakersField) {
		stats, _ := raw.(map[string]any)
		if n := field(stats, constants.TrippedField); n != nil {
			trips[name] = *n
		}
		m := BreakerMemory{EstimatedBytes: field(stats, constants.BreakerEstimatedBytesField), LimitBytes: field(stats, constants.BreakerLimitBytesField), Overhead: field(stats, constants.BreakerOverheadField)}
		if m.EstimatedBytes != nil && *m.EstimatedBytes >= 0 {
			m.UsedBytes = m.EstimatedBytes
			if m.Overhead != nil && *m.Overhead >= 0 {
				adjusted := math.Trunc(*m.EstimatedBytes * *m.Overhead)
				m.UsedBytes = &adjusted
			}
			m.UsagePercent = usagePercent(m.UsedBytes, m.LimitBytes)
		}
		if m.EstimatedBytes != nil || m.LimitBytes != nil {
			memory[name] = m
		}
	}
	return pools, trips, memory
}

func LoadPressure(ctx context.Context, client *elasticsearch.Client) (PressureSample, error) {
	var raw map[string]any
	var err error
	if client == nil {
		err = errors.New("missing Elasticsearch host")
	} else {
		raw, err = elastic.PressureNodeStats(ctx, client)
	}
	s := PressureSample{At: time.Now().UnixMilli(), ClusterName: util.GetStringField(raw, constants.ClusterNameField), Nodes: map[string]PressureNode{}}
	if n := field(raw, constants.NodeResultsField, constants.FailedField); n != nil {
		s.FailedNodes = int(*n)
	}
	var info map[string]any
	if err == nil {
		info, _ = elastic.PressurePoolInfo(ctx, client)
	}
	for id, value := range object(raw, constants.NodesField) {
		node, _ := value.(map[string]any)
		pools, trips, memory := pressureCounters(node, object(info, constants.NodesField, id))
		s.Nodes[id] = PressureNode{Name: util.GetStringField(node, constants.NameField), UptimeMS: field(node, constants.JVMField, constants.JVMUptimeField), ThreadPools: pools, BreakerTrips: trips, BreakerMemory: memory}
	}
	if err == nil && len(s.Nodes) == 0 {
		err = errors.New("no node pressure statistics available")
	}
	if err != nil {
		s.Error = err.Error()
	}
	return s, err
}

func (s *Snapshot) Pressure() PressureSample {
	if s == nil {
		return PressureSample{}
	}
	sample := PressureSample{At: s.At, ClusterName: s.Health.ClusterName, ClusterUUID: s.ClusterUUID, Nodes: make(map[string]PressureNode)}
	for _, n := range s.Nodes {
		a, ok := s.Activity[n.Name]
		if !ok {
			sample.FailedNodes++
			continue
		}
		sample.Nodes[n.ID] = PressureNode{Name: n.Name, UptimeMS: a.UptimeMS, ThreadPools: a.ThreadPools, BreakerTrips: a.BreakerTrips, BreakerMemory: a.BreakerMemory}
	}
	return sample
}

func addCounter(sum **float64, v *float64) {
	if v == nil {
		return
	}
	if *sum == nil {
		*sum = new(float64)
	}
	**sum += *v
}

func (s PressureSample) Compare(prev PressureSample, metric, node, source string) PressureReport {
	report := PressureReport{At: s.At, Metric: metric, ClusterName: s.ClusterName, Error: s.Error, FailedNodes: s.FailedNodes, Readings: []PressureReading{}}
	if s.Error != "" {
		return report
	}
	filter := metric
	switch metric {
	case constants.QueueUsageMetric:
		filter = constants.RejectionsMetric
	case constants.BreakerMemoryMetric:
		filter = constants.BreakerTripsMetric
	}
	comparable := s.At > prev.At && prev.Error == "" && s.ClusterName == prev.ClusterName && s.ClusterUUID == prev.ClusterUUID
	for id, n := range s.Nodes {
		if node != "" && id != node && n.Name != node {
			continue
		}
		old := prev.Nodes[id]
		reset := !comparable || id == "" || n.Name != old.Name || n.UptimeMS != nil && old.UptimeMS != nil && *n.UptimeMS < *old.UptimeMS
		if reset {
			old = PressureNode{}
		}
		report.compareNode(id, n, old, reset, source, filter)
	}
	slices.SortFunc(report.Readings, func(a, b PressureReading) int {
		return cmp.Or(cmp.Compare(a.Node, b.Node), cmp.Compare(a.NodeID, b.NodeID), cmp.Compare(a.Metric, b.Metric), cmp.Compare(a.Source, b.Source))
	})
	for _, r := range report.Readings {
		if r.UsagePercent == nil {
			continue
		}
		if r.IsQueue() {
			if report.MaxQueue == nil || *r.UsagePercent > *report.MaxQueue.UsagePercent {
				report.MaxQueue = &r
			}
		} else if report.MaxBreaker == nil || *r.UsagePercent > *report.MaxBreaker.UsagePercent {
			report.MaxBreaker = &r
		}
	}
	return report
}

type PressurePeaks struct {
	cluster        string
	queue, breaker *PressureReading
}

func (p *PressurePeaks) Select(r PressureReport) PressureReport {
	if r.ClusterName != "" && p.cluster != r.ClusterName {
		*p = PressurePeaks{cluster: r.ClusterName}
	}
	if p.queue == nil {
		p.queue = r.MaxQueue
	}
	if p.breaker == nil {
		p.breaker = r.MaxBreaker
	}
	peaks := []*PressureReading{p.queue, p.breaker}
	selected := make([]PressureReading, 0, len(peaks))
	for _, peak := range peaks {
		if peak == nil {
			continue
		}
		reading := PressureReading{NodeID: peak.NodeID, Node: peak.Node, Metric: peak.Metric, Source: peak.Source}
		for _, candidate := range r.Readings {
			if candidate.NodeID == peak.NodeID && candidate.Metric == peak.Metric && candidate.Source == peak.Source {
				reading = candidate
				break
			}
		}
		if r.Metric == constants.PressureMetric {
			if reading.IsQueue() {
				reading.Metric = constants.QueueUsageMetric
			} else {
				reading.Metric = constants.BreakerMemoryMetric
			}
		}
		selected = append(selected, reading)
	}
	r.Readings = selected
	r.Pinned = true
	return r
}

type PressureHistory []PressureReport

func (h PressureHistory) Peaks() PressureHistory {
	var peaks PressurePeaks
	selected := make(PressureHistory, len(h))
	for i := len(h) - 1; i >= 0; i-- {
		selected[i] = peaks.Select(h[i])
	}
	return selected
}

func (h *PressureHistory) Add(r PressureReport) {
	if len(*h) > 0 {
		last := (*h)[len(*h)-1]
		if r.ClusterName == "" {
			r.ClusterName = last.ClusterName
		}
		if last.ClusterName != "" && last.ClusterName != r.ClusterName {
			*h = nil
		}
	}
	if len(*h) == constants.PressureHistoryLimit {
		*h = (*h)[1:]
	}
	*h = append(*h, r)
}

func (report *PressureReport) compareNode(id string, n, old PressureNode, reset bool, source, filter string) {
	metric := report.Metric
	add := func(kind, name string, now, before *float64) {
		if source != "" && name != source || filter != constants.PressureMetric && filter != kind {
			return
		}
		row := PressureReading{reset: reset, NodeID: id, Node: n.Name, Metric: kind, Source: name, Lifetime: now}
		if metric != constants.PressureMetric {
			row.Metric = metric
		}
		if now != nil && before != nil && *now >= *before {
			delta := *now - *before
			row.New = &delta
		}
		if kind == constants.RejectionsMetric {
			pool := n.ThreadPools[name]
			if pool.Queue != nil && pool.QueueSize == nil {
				report.MissingQueueLimits++
			}
			row.Queue, row.QueueSize, row.UsagePercent = pool.Queue, pool.QueueSize, pool.UsagePercent
			addCounter(&report.NewRejections, row.New)
			addCounter(&report.TotalRejections, now)
		} else {
			memory := n.BreakerMemory[name]
			row.EstimatedBytes, row.UsedBytes, row.LimitBytes, row.Overhead, row.UsagePercent = memory.EstimatedBytes, memory.UsedBytes, memory.LimitBytes, memory.Overhead, memory.UsagePercent
			addCounter(&report.NewTrips, row.New)
			addCounter(&report.TotalTrips, now)
		}
		report.Readings = append(report.Readings, row)
	}
	for name, pool := range n.ThreadPools {
		add(constants.RejectionsMetric, name, pool.Rejected, old.ThreadPools[name].Rejected)
	}
	addBreaker := func(name string, count *float64) {
		var before *float64
		if v, ok := old.BreakerTrips[name]; ok {
			before = &v
		}
		add(constants.BreakerTripsMetric, name, count, before)
	}
	for name, count := range n.BreakerTrips {
		addBreaker(name, &count)
	}
	for name := range n.BreakerMemory {
		if _, ok := n.BreakerTrips[name]; !ok {
			addBreaker(name, nil)
		}
	}
}
