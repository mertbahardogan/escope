package monitor

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/util"
)

type Snapshot struct {
	jvm           JVMSample
	JVM           *JVMReport `json:",omitempty"`
	ClusterUUID   string
	At            int64
	Health        *models.ClusterInfo
	Stats         *models.ClusterStats
	Nodes         []models.NodeInfo
	Activity      map[string]Activity
	VectorCache   *VectorCache `json:",omitempty"`
	GC            []models.GCInfo
	Resources     *models.ResourceUsage
	Indices       []models.IndexInfo
	Shards        []models.ShardInfo
	Lucene        []models.LuceneStats
	Traffic       map[string]traffic
	Balance       *models.BalanceAnalysis
	Scale         *models.ScaleWarnings
	Segments      *models.SegmentWarnings
	SegmentRows   []models.SegmentInfo
	ShardWarnings *models.ShardWarnings
	SystemIndices map[string]bool
	Thresholds    thresholds
	Unavailable   []string
}

type thresholds struct {
	GCWarningPercent, GCCriticalPercent                                         int
	PressureWarningPercent, PressureCriticalPercent                             int
	SmallSegmentThreshold, LargeSegmentThreshold                                int64
	HighCPUThreshold, HighHeapThreshold, HighMemoryThreshold, HighDiskThreshold int
	HighSegmentThreshold, SlowQueryMS, SlowIndexMS                              int
}

type ThreadPool struct {
	Queue, Rejected, QueueSize, UsagePercent *float64
}

type BreakerMemory struct {
	EstimatedBytes, LimitBytes, Overhead, UsedBytes, UsagePercent *float64
}

type Activity struct {
	BreakerMemory                       map[string]BreakerMemory `json:",omitempty"`
	ThreadPools                         map[string]ThreadPool    `json:",omitempty"`
	BreakerTrips                        map[string]float64       `json:",omitempty"`
	CPU, Load, StoreBytes               *float64
	RAMBytes, FreeBytes, HeapMaxBytes   *float64
	ReadKB, ReadOps, UptimeMS           *float64
	QueryCache, RequestCache, FieldData *CacheStats
	Vectors                             *VectorStats
}

type traffic struct {
	Queries, QueryTime, Writes, WriteTime *float64
	Vectors                               *VectorStats `json:",omitempty"`
}

type CacheStats struct {
	Bytes, Hits, Misses, Evictions *float64
}

type VectorStats struct {
	Count, FileBytes, GraphBytes, DataBytes, QuantizedBytes, BinaryBytes *float64
}

func vectorFiles(indices map[string]any) *VectorStats {
	vectors, _ := indices[constants.DenseVectorField].(map[string]any)
	if vectors == nil {
		return nil
	}
	files, _ := vectors[constants.OffHeapField].(map[string]any)
	return &VectorStats{
		Count:          field(vectors, constants.ValueCountField),
		FileBytes:      field(files, constants.TotalSizeBytesField),
		GraphBytes:     field(files, constants.VectorGraphBytesField),
		DataBytes:      field(files, constants.VectorDataBytesField),
		QuantizedBytes: field(files, constants.VectorQuantizedBytesField),
		BinaryBytes:    field(files, constants.VectorBinaryBytesField),
	}
}

func cacheMetrics(indices map[string]any, key string) *CacheStats {
	cache, _ := indices[key].(map[string]any)
	if cache == nil {
		return nil
	}
	return &CacheStats{
		Bytes:     field(cache, constants.MemorySizeInBytesField),
		Hits:      field(cache, constants.HitCountField),
		Misses:    field(cache, constants.MissCountField),
		Evictions: field(cache, constants.EvictionsField),
	}
}

func memoryLimit(os map[string]any) *float64 {
	total := field(os, constants.MemField, constants.TotalInBytesField)
	if total == nil || *total <= 0 {
		return nil
	}
	cgroup, _ := os[constants.CgroupField].(map[string]any)
	memory, _ := cgroup[constants.MemoryField].(map[string]any)
	limit := field(memory, constants.LimitInBytesField)
	if raw, ok := memory[constants.LimitInBytesField].(string); ok {
		if n, err := strconv.ParseUint(raw, 10, 64); err == nil {
			bytes := float64(n)
			limit = &bytes
		}
	}
	for _, cap := range []*float64{field(os, constants.MemField, constants.AdjustedTotalInBytesField), limit} {
		if cap != nil && *cap > 0 && *cap < *total {
			total = cap
		}
	}
	return total
}

func field(data map[string]any, path ...string) *float64 {
	var value any = data
	for _, key := range path {
		obj, _ := value.(map[string]any)
		value = obj[key]
	}
	n, ok := value.(float64)
	if !ok {
		return nil
	}
	return &n
}

func NodeActivity(data map[string]any) map[string]Activity {
	return nodeActivity(data, nil)
}

func nodeActivity(data, info map[string]any) map[string]Activity {
	nodes, _ := data[constants.NodesField].(map[string]any)
	result := make(map[string]Activity, len(nodes))
	for id, raw := range nodes {
		node, _ := raw.(map[string]any)
		os, _ := node[constants.OSField].(map[string]any)
		indices, _ := node[constants.IndicesField].(map[string]any)
		pools, trips, memory := pressureCounters(node, object(info, constants.NodesField, id))
		result[util.GetStringField(node, constants.NameField)] = Activity{
			ThreadPools:   pools,
			BreakerTrips:  trips,
			BreakerMemory: memory,
			StoreBytes:    field(indices, constants.StoreField, constants.SizeInBytesField),
			CPU:           field(os, constants.CPUField, constants.PercentField),
			Load:          field(os, constants.CPUField, constants.LoadAverageField, constants.LoadMinuteField),
			RAMBytes:      memoryLimit(os),
			FreeBytes:     field(os, constants.MemField, constants.FreeInBytesField),
			HeapMaxBytes:  field(node, constants.JVMField, constants.MemField, constants.HeapMaxInBytesField),
			UptimeMS:      field(node, constants.JVMField, constants.JVMUptimeField),
			ReadKB:        field(node, constants.FSField, constants.IOStatsField, constants.TotalField, constants.ReadKilobytesField),
			ReadOps:       field(node, constants.FSField, constants.IOStatsField, constants.TotalField, constants.ReadOperationsField),
			Vectors:       vectorFiles(indices),
			QueryCache:    cacheMetrics(indices, constants.QueryCacheField),
			RequestCache:  cacheMetrics(indices, constants.RequestCacheField),
			FieldData:     cacheMetrics(indices, constants.FieldDataField),
		}
	}
	return result
}

func IndexTraffic(data map[string]any) map[string]traffic {
	indices, _ := data[constants.IndicesField].(map[string]any)
	result := make(map[string]traffic, len(indices))
	for name, raw := range indices {
		index, _ := raw.(map[string]any)
		total, _ := index[constants.TotalField].(map[string]any)
		result[name] = traffic{
			Vectors:   vectorFiles(total),
			Queries:   field(total, constants.SearchField, constants.QueryTotalField),
			QueryTime: field(total, constants.SearchField, constants.QueryTimeInMillisField),
			Writes:    field(total, constants.IndexingField, constants.IndexTotalField),
			WriteTime: field(total, constants.IndexingField, constants.IndexTimeInMillisField),
		}
	}
	return result
}

func Collect(ctx context.Context, client interfaces.ElasticClient, traffic *services.TrafficWindow) (*Snapshot, error) {
	s := fetch(ctx, client)
	uuid, _ := s.stats.data[constants.ClusterUUIDField].(string)
	check := services.NewCheckServiceWithTraffic(s, traffic, uuid)
	health, err := check.GetClusterHealthCheck(ctx)
	if err != nil || (health.Status != constants.HealthGreen && health.Status != constants.HealthYellow && health.Status != constants.HealthRed) {
		return nil, errors.New(constants.ClusterUnavailable)
	}
	out := &Snapshot{Health: health, At: time.Now().UnixMilli()}
	for _, src := range []struct {
		label string
		err   error
	}{
		{"cluster statistics", s.stats.err},
		{"node information", s.nodes.err},
		{"node statistics", s.nodeStats.err},
		{"index list and aliases", s.indices.err},
		{"shard allocation", s.shards.err},
		{"index statistics", s.indexStats.err},
	} {
		if src.err != nil {
			out.Unavailable = append(out.Unavailable, src.label)
		}
	}

	if s.nodes.err != nil && s.nodeStats.err == nil {
		s.nodes = s.nodeStats
	}
	nodes := services.NewNodeService(s)
	out.ClusterUUID = uuid
	out.Stats, _ = services.NewClusterService(s).GetClusterStats(ctx)
	if s.nodeStats.err == nil {
		out.Nodes, _ = nodes.GetNodesInfo(ctx)
	} else if s.nodes.err == nil {
		infoOnly := *s
		infoOnly.nodeStats = response{}
		out.Nodes, _ = services.NewNodeService(&infoOnly).GetNodesInfo(ctx)
	}
	out.Activity = nodeActivity(s.nodeStats.data, s.nodes.data)
	out.jvm = jvmSample(s.nodeStats.data, out.At)
	out.jvm.ClusterName, out.jvm.ClusterUUID = health.ClusterName, uuid
	out.Resources, _ = check.GetResourceUsageCheck(ctx)
	out.GC, _ = services.NewGCService(s).GetGCInfo(ctx)
	out.Shards, _ = services.NewShardService(s).GetAllShardInfos(ctx)
	out.Balance, _ = nodes.AnalyzeNodeBalance(ctx)
	out.Indices, _ = services.NewIndexService(s).GetAllIndexInfos(ctx)
	out.Traffic = IndexTraffic(s.indexStats.data)
	if out.hasVectors() {
		out.VectorCache, err = loadVectorCache(ctx, client, nil, s.indexStats.data)
		if err != nil {
			out.Unavailable = append(out.Unavailable, "shared vector cache")
		}
	} else if empty := sharedFit(s.nodeStats.data, nil, nil, nil); len(empty.Nodes) > 0 {
		out.VectorCache = empty
	}
	out.Lucene, _ = services.NewLuceneService(s).GetLuceneStats(ctx)
	out.ShardWarnings, _ = check.GetShardWarningsCheck(ctx)
	out.SegmentRows, _ = services.NewSegmentsService(s).GetSegmentsInfo(ctx)
	out.SystemIndices = make(map[string]bool)
	for _, idx := range out.Indices {
		if util.IsSystemIndex(idx.Name) {
			out.SystemIndices[idx.Name] = true
		}
	}
	for _, shard := range out.Shards {
		if util.IsSystemIndex(shard.Index) {
			out.SystemIndices[shard.Index] = true
		}
	}
	out.Segments, _ = check.GetSegmentWarningsCheck(ctx)
	if s.indexStats.err == nil && s.indices.err == nil {
		out.Scale, _ = check.GetScaleWarningsCheck(ctx)
	}
	dynamic, err := config.GetThresholdsForCluster(ctx, s)
	if err != nil {
		return nil, err
	}
	out.Thresholds = thresholds{
		GCWarningPercent: constants.GCPressureWarning, GCCriticalPercent: constants.GCPressureCritical,
		PressureWarningPercent: constants.PressureWarningPercent, PressureCriticalPercent: constants.PressureCriticalPercent,
		HighCPUThreshold: constants.HighCPUThreshold, HighHeapThreshold: constants.HighHeapThreshold,
		HighMemoryThreshold: constants.HighMemoryThreshold, HighDiskThreshold: constants.HighDiskThreshold,
		HighSegmentThreshold: dynamic.HighSegmentThreshold, SmallSegmentThreshold: dynamic.SmallSegmentThreshold, LargeSegmentThreshold: dynamic.LargeSegmentThreshold,
		SlowQueryMS: constants.SlowQueryMillis, SlowIndexMS: constants.SlowIndexMillis,
	}
	return out, nil
}
