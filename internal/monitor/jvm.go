package monitor

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/util"
)

type Collector struct {
	Count, TimeMS *float64
}

type JVMNode struct {
	Queries                                                                 *QuerySnapshot `json:",omitempty"`
	Name                                                                    string
	CPU, ProcessAt, Heap, HeapUsedBytes, HeapMaxBytes, OldPercent, UptimeMS *float64
	Collectors                                                              map[string]Collector
}

type JVMSample struct {
	At                       int64
	ClusterName, ClusterUUID string
	Nodes                    map[string]JVMNode
	FailedNodes              int
	Error                    string `json:",omitempty"`
}

type JVMReading struct {
	Queries                                            *QuerySnapshot `json:",omitempty"`
	HotThreads                                         *ThreadReport  `json:",omitempty"`
	NodeID, Node                                       string
	CPU, Heap, OldPercent                              *float64
	HeapUsedBytes, GCHeapDeltaBytes, GCHeapDeltaPoints *float64
	HighSamples                                        int
	HighSince                                          int64
	SustainedCPU                                       bool
	ElapsedMS, Collections, GCTimeMS, GCPercent        *float64
	Collectors                                         map[string]Collector `json:",omitempty"`
	HeapLows                                           []float64            `json:",omitempty"`
	RisingHeap                                         bool
}

type JVMReport struct {
	At                              int64
	ClusterName                     string
	Error                           string `json:",omitempty"`
	FailedNodes                     int    `json:",omitempty"`
	Nodes                           []JVMReading
	SustainedCPU, RisingHeap, MaxGC *JVMReading `json:",omitempty"`
}

func jvmSample(data map[string]any, at int64) JVMSample {
	s := JVMSample{At: at, ClusterName: util.GetStringField(data, constants.ClusterNameField), Nodes: make(map[string]JVMNode)}
	if failed := field(data, constants.NodeResultsField, constants.FailedField); failed != nil {
		s.FailedNodes = int(*failed)
	}
	for id, raw := range object(data, constants.NodesField) {
		node, _ := raw.(map[string]any)
		jvm := object(node, constants.JVMField)
		mem := object(jvm, constants.MemField)
		old := object(mem, constants.PoolsField, constants.GCOld)
		n := JVMNode{
			Name:          util.GetStringField(node, constants.NameField),
			ProcessAt:     field(node, constants.ProcessField, constants.TimestampField),
			CPU:           field(node, constants.ProcessField, constants.CPUField, constants.PercentField),
			Heap:          field(mem, constants.HeapUsedPercentField),
			HeapUsedBytes: field(mem, constants.HeapUsedInBytesField),
			HeapMaxBytes:  field(mem, constants.HeapMaxInBytesField),
			OldPercent:    usagePercent(field(old, constants.UsedInBytesField), field(old, constants.MaxInBytesField)),
			UptimeMS:      field(jvm, constants.JVMUptimeField), Collectors: make(map[string]Collector),
		}
		if n.CPU != nil && *n.CPU < 0 {
			n.CPU = nil
		}
		if n.Heap != nil && *n.Heap < 0 {
			n.Heap = nil
		}
		for name, raw := range object(jvm, constants.GCField, constants.CollectorsField) {
			c, _ := raw.(map[string]any)
			n.Collectors[name] = Collector{Count: field(c, constants.CollectionCountField), TimeMS: field(c, constants.CollectionTimeInMillisField)}
		}
		s.Nodes[id] = n
	}
	return s
}

func LoadJVM(ctx context.Context, client *elasticsearch.Client) (JVMSample, error) {
	var raw map[string]any
	var err error
	if client == nil {
		err = errors.New("missing Elasticsearch host")
	} else {
		raw, err = elastic.JVMNodeStats(ctx, client)
	}
	s := jvmSample(raw, time.Now().UnixMilli())
	if err == nil && len(s.Nodes) == 0 {
		err = errors.New("no JVM statistics available")
	}
	if err != nil {
		s.Error = err.Error()
	}
	return s, err
}

type jvmRun struct {
	last           JVMNode
	highSamples    int
	highSince      int64
	lows           []float64
	lastCollection int64
}

type JVMTracker struct {
	mu            sync.Mutex
	cluster, uuid string
	at            int64
	runs          map[string]jvmRun
}

func (t *JVMTracker) Snapshot(s *Snapshot) {
	if s == nil {
		t.Observe(JVMSample{}, "")
		return
	}
	report := t.Observe(s.jvm, "")
	s.JVM = &report
}

func (t *JVMTracker) Observe(s JVMSample, node string) JVMReport {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := JVMReport{At: s.At, ClusterName: s.ClusterName, Error: s.Error, FailedNodes: s.FailedNodes, Nodes: []JVMReading{}}
	if t.cluster != s.ClusterName || t.uuid != s.ClusterUUID || s.At < t.at || s.At-t.at > constants.JVMMaxGap.Milliseconds() || s.Error != "" {
		t.runs = nil
	}
	t.at, t.cluster, t.uuid = s.At, s.ClusterName, s.ClusterUUID
	if s.Error != "" {
		return result
	}
	next := make(map[string]jvmRun)
	for id, n := range s.Nodes {
		if id == "" || node != "" && node != id && node != n.Name {
			continue
		}
		run := t.runs[id]
		if n.Name != run.last.Name || n.UptimeMS != nil && run.last.UptimeMS != nil && *n.UptimeMS < *run.last.UptimeMS {
			run = jvmRun{}
		}
		r := run.observe(s.At, id, n)
		r.Queries = n.Queries
		next[id] = run
		result.Nodes = append(result.Nodes, r)
	}
	t.runs = next
	slices.SortFunc(result.Nodes, func(a, b JVMReading) int {
		return cmp.Or(cmp.Compare(a.Node, b.Node), cmp.Compare(a.NodeID, b.NodeID))
	})
	result.leaders()
	return result
}

func (result *JVMReport) leaders() {
	result.SustainedCPU, result.RisingHeap, result.MaxGC = nil, nil, nil
	for i := range result.Nodes {
		r := &result.Nodes[i]
		if r.SustainedCPU && (result.SustainedCPU == nil || r.HighSamples > result.SustainedCPU.HighSamples || r.HighSamples == result.SustainedCPU.HighSamples && *r.CPU > *result.SustainedCPU.CPU) {
			result.SustainedCPU = r
		}
		if r.RisingHeap && (result.RisingHeap == nil || *r.Heap > *result.RisingHeap.Heap) {
			result.RisingHeap = r
		}
		if r.GCPercent != nil && (result.MaxGC == nil || *r.GCPercent > *result.MaxGC.GCPercent) {
			result.MaxGC = r
		}
	}
}

func (run *jvmRun) observe(at int64, id string, n JVMNode) JVMReading {
	r := JVMReading{NodeID: id, Node: n.Name, CPU: n.CPU, Heap: n.Heap, HeapUsedBytes: n.HeapUsedBytes, OldPercent: n.OldPercent}
	last := run.last
	run.last = n
	now, prev := cmp.Or(n.ProcessAt, n.UptimeMS), cmp.Or(last.ProcessAt, last.UptimeMS)
	switch {
	case n.CPU == nil || *n.CPU < constants.HighCPUThreshold:
		run.highSamples, run.highSince = 0, 0
	case run.highSamples == 0 || now != nil && prev != nil && *now < *prev:
		run.highSamples, run.highSince = 1, at
	case now == nil || prev == nil || *now > *prev:
		run.highSamples++
	}
	r.HighSamples, r.HighSince = run.highSamples, run.highSince
	r.SustainedCPU = run.highSamples >= constants.SustainedCPUSamples
	if run.lastCollection > 0 && at-run.lastCollection > constants.JVMMaxAge.Milliseconds() || n.Heap == nil || !sameLimit(n.HeapMaxBytes, last.HeapMaxBytes) {
		run.lows = nil
	}
	if n.UptimeMS == nil || last.UptimeMS == nil || *n.UptimeMS != *last.UptimeMS {
		if !r.gcDeltas(n, last) {
			run.lows = nil
		} else if sameLimit(n.HeapMaxBytes, last.HeapMaxBytes) {
			if *r.Collections > 0 {
				r.gcHeapChange(n, last)
			}
			if n.Heap != nil && *r.Collections > 0 {
				run.lastCollection = at
				run.lows = append(run.lows, *n.Heap)
				run.lows = run.lows[max(0, len(run.lows)-constants.RisingHeapSamples):]
			} else if n.Heap != nil && len(run.lows) > 0 {
				i := len(run.lows) - 1
				run.lows[i] = min(run.lows[i], *n.Heap)
			}
		}
	}
	r.HeapLows = slices.Clone(run.lows)
	r.RisingHeap = len(r.HeapLows) >= constants.RisingHeapSamples
	for i := 1; i < len(r.HeapLows); i++ {
		if r.HeapLows[i] <= r.HeapLows[i-1] {
			r.RisingHeap = false
		}
	}
	return r
}

func (r *JVMReading) gcHeapChange(n, last JVMNode) {
	if n.HeapUsedBytes != nil && last.HeapUsedBytes != nil && *n.HeapUsedBytes >= 0 && *last.HeapUsedBytes >= 0 {
		delta := *n.HeapUsedBytes - *last.HeapUsedBytes
		r.GCHeapDeltaBytes = &delta
		if n.HeapMaxBytes != nil && *n.HeapMaxBytes > 0 {
			points := delta * constants.HundredMultiplier / *n.HeapMaxBytes
			r.GCHeapDeltaPoints = &points
			return
		}
	}
	if n.Heap != nil && last.Heap != nil {
		points := *n.Heap - *last.Heap
		r.GCHeapDeltaPoints = &points
	}
}

func (r *JVMReading) gcDeltas(n, last JVMNode) bool {
	if n.UptimeMS == nil || last.UptimeMS == nil || *n.UptimeMS <= *last.UptimeMS || len(n.Collectors) == 0 || len(n.Collectors) != len(last.Collectors) {
		return false
	}
	delta := func(now, before *float64) *float64 {
		if now == nil || before == nil || *before < 0 || *now < *before {
			return nil
		}
		value := *now - *before
		return &value
	}
	count, ms := 0.0, 0.0
	collectors := make(map[string]Collector)
	for name, current := range n.Collectors {
		old := last.Collectors[name]
		d := Collector{Count: delta(current.Count, old.Count), TimeMS: delta(current.TimeMS, old.TimeMS)}
		if d.Count == nil || d.TimeMS == nil {
			return false
		}
		count += *d.Count
		ms += *d.TimeMS
		collectors[name] = d
	}
	elapsed := *n.UptimeMS - *last.UptimeMS
	r.ElapsedMS, r.Collections, r.GCTimeMS, r.Collectors = &elapsed, &count, &ms, collectors
	r.GCPercent = usagePercent(&ms, &elapsed)
	return true
}

type JVMHistory []JVMReport

func (h *JVMHistory) Add(r JVMReport) {
	if len(*h) > 0 {
		last := (*h)[len(*h)-1]
		if r.ClusterName == "" {
			r.ClusterName = last.ClusterName
		} else if last.ClusterName != "" && last.ClusterName != r.ClusterName {
			*h = nil
		}
	}
	if len(*h) >= constants.JVMHistoryLimit {
		(*h)[0] = JVMReport{}
		*h = (*h)[1:]
	}
	*h = append(*h, r)
}
