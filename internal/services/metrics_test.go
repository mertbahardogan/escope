package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
)

type metricSource struct {
	interfaces.ElasticClient
	stats, settings, nodes map[string]any
}

func (s metricSource) GetClusterHealth(context.Context) (map[string]any, error) {
	return map[string]any{constants.StatusField: constants.HealthGreen}, nil
}

func (s metricSource) GetClusterStats(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}

func (s metricSource) GetNodesInfo(context.Context) (map[string]any, error)  { return s.nodes, nil }
func (s metricSource) GetNodesStats(context.Context) (map[string]any, error) { return s.nodes, nil }
func (s metricSource) GetIndexStats(context.Context, string) (map[string]any, error) {
	return s.stats, nil
}
func (s metricSource) GetLuceneStats(context.Context) (map[string]any, error) { return s.stats, nil }
func (s metricSource) GetIndexSettings(context.Context, string) (map[string]any, error) {
	return s.settings, nil
}

func metricsJSON(t *testing.T, input string) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal([]byte(input), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMixedRolesAndDedicatedMasters(t *testing.T) {
	source := metricSource{nodes: metricsJSON(t, `{"nodes":{
		"a":{"roles":["data","master"],"os":{"mem":{"total_in_bytes":4294967296},"cpu":{"percent":10}}},
		"b":{"roles":["data_hot","data_content"],"os":{"mem":{"total_in_bytes":8589934592},"cpu":{"percent":50}}},
		"c":{"roles":["master"],"os":{"mem":{"total_in_bytes":1073741824},"cpu":{"percent":90}}},
		"d":{"roles":[]}
	}}`)}
	ctx := t.Context()
	stats, err := NewClusterService(source).GetClusterStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seed := calculator.FromStats(stats)
	if seed.DataNodes != 2 || seed.DedicatedMasters != 1 || seed.RAMGiBPerDataNode != 6 {
		t.Fatalf("incorrect sizing inputs: %+v", seed)
	}
	usage, err := NewCheckService(source).GetResourceUsageCheck(ctx)
	if err != nil || usage.NodeCount != 2 || usage.CPUUsage != 30 {
		t.Fatalf("data node usage: %+v %v", usage, err)
	}
	roles, err := NewNodeService(source).GetNodeBreakdown(ctx)
	if err != nil || roles.MasterNodes != 2 || roles.CoordinatingNodes != 1 || roles.DataNodes != 2 {
		t.Fatalf("node counts: %+v %v", roles, err)
	}
}

func TestIndexCountersAndMultiIndexAlias(t *testing.T) {
	source := metricSource{stats: metricsJSON(t, `{"indices":{
		"old":{"total":{"search":{"query_total":10,"query_time_in_millis":50},"segments":{"count":2,"memory_in_bytes":0},"store":{"size_in_bytes":8388608}}},
		"new":{"total":{"search":{"query_total":30,"query_time_in_millis":30},"indexing":{"index_total":4,"index_time_in_millis":10},"segments":{"count":0}}}
	}}`)}
	ctx := t.Context()
	check := NewCheckService(source)
	perf, err := check.GetPerformanceCheck(ctx)
	if err != nil || perf.QueryTotal != 40 || perf.IndexTotal != 4 || perf.QueryTimeInMillis != 80 {
		t.Fatalf("performance: %+v %v", perf, err)
	}
	warnings, err := check.GetSegmentWarningsCheck(ctx)
	if err != nil || warnings.SmallSegmentIndices != 0 {
		t.Fatalf("store and segment memory confused: %+v %v", warnings, err)
	}
	svc := NewIndexService(source)
	detail, err := svc.GetIndexDetailInfo(ctx, "both")
	if err != nil || detail.AvgQueryTime != "2.0 ms" || detail.AvgIndexTime != "2.5 ms" {
		t.Fatalf("alias: %+v %v", detail, err)
	}
	rows, err := svc.GetIndexRates(ctx)
	if err != nil || len(rows) != 2 || rows["old"].AvgQueryTime != "5.0 ms" {
		t.Fatalf("rates: %+v %v", rows, err)
	}
}

func TestIndexSampleDeltas(t *testing.T) {
	s := &indexService{cache: models.NewIndexStatsCache()}
	now := time.Now()
	s.detail(models.IndexStatsSnapshot{IndexName: "a", Timestamp: now, QueryTotal: 10, QueryTime: 20})
	detail := s.detail(models.IndexStatsSnapshot{IndexName: "a", Timestamp: now.Add(time.Second), QueryTotal: 15, QueryTime: 35})
	if detail.SearchRate != "5.0 /s" || detail.AvgQueryTime != "3.0 ms" {
		t.Fatal(detail)
	}
	detail = s.detail(models.IndexStatsSnapshot{IndexName: "a", Timestamp: now.Add(2 * time.Second), QueryTotal: 17, QueryTime: 2})
	if detail.SearchRate != "2.0 /s" || detail.AvgQueryTime != constants.DashString {
		t.Fatal(detail)
	}
}

func TestCalculatorAliasAndEmptyIndex(t *testing.T) {
	s := metricSource{
		settings: metricsJSON(t, `{"second":{"settings":{"index":{"number_of_shards":"2","number_of_replicas":"1"}}},"first":{"settings":{"index":{"number_of_shards":"3","number_of_replicas":"1"}}}}`),
		stats:    metricsJSON(t, `{"indices":{"first":{"primaries":{"store":{"size_in_bytes":0},"docs":{"count":0}}},"second":{"primaries":{"store":{"size_in_bytes":536870912},"docs":{"count":0}}}}}`),
	}
	seed := calculator.Inputs{Documents: 123, GBSize: 14}
	if err := NewIndexService(s).MergeCalculatorInputsFromIndex(t.Context(), "both", &seed); err != nil {
		t.Fatal(err)
	}
	if seed.Shards != 5 || seed.ReplicasPerShard != 1 || seed.Documents != 0 || seed.GBSize != 0.5 {
		t.Fatalf("alias: %+v", seed)
	}
	s.settings = metricsJSON(t, `{"new":{"settings":{"index":{"number_of_shards":"1","number_of_replicas":"0"}}}}`)
	s.stats = metricsJSON(t, `{"indices":{"new":{"primaries":{"store":{"size_in_bytes":0},"docs":{"count":0}}}}}`)
	if err := NewIndexService(s).MergeCalculatorInputsFromIndex(t.Context(), "new", &seed); err != nil || seed.GBSize != 0 {
		t.Fatalf("empty: %+v %v", seed, err)
	}
}

func TestMonitorRejectsNonpositiveTimes(t *testing.T) {
	for _, v := range [][2]time.Duration{{0, time.Second}, {time.Second, 0}, {time.Second, -1}} {
		if _, err := NewMonitoringService(nil).MonitorCluster(t.Context(), v[0], v[1]); err == nil {
			t.Fatalf("accepted %v", v)
		}
	}
}

func TestTrafficWindowUsesElapsedTime(t *testing.T) {
	w := &TrafficWindow{}
	start := time.Now()
	first := metricsJSON(t, `{"indices":{"logs":{"total":{"search":{"query_total":10,"query_time_in_millis":1},"indexing":{"index_total":20}}}}}`)
	second := metricsJSON(t, `{"indices":{"logs":{"total":{"search":{"query_total":30,"query_time_in_millis":2},"indexing":{"index_total":1}}}}}`)
	if len(w.sample("a", start, first)) != 0 {
		t.Fatal("estimated rates without a baseline")
	}
	rates := w.sample("a", start.Add(2*time.Second), second)["logs"]
	if rates.searchRate != 10 || rates.indexRate != 0 {
		t.Fatalf("rates with indexing reset: %+v", rates)
	}
	if len(w.sample("b", start.Add(4*time.Second), second)) != 0 {
		t.Fatal("carried counters into another cluster")
	}
}

func TestMonitoringUsesOnlyNewOperations(t *testing.T) {
	r := MonitoringResult{PerformanceTrend: []models.Performance{
		{QueryTotal: 100000, QueryTimeInMillis: 100000, IndexTotal: 10, IndexTimeInMillis: 50000},
		{QueryTotal: 100001, QueryTimeInMillis: 100500, IndexTotal: 11, IndexTimeInMillis: 50005},
		{QueryTotal: 1, QueryTimeInMillis: 10, IndexTotal: 1, IndexTimeInMillis: 5},
	}}
	NewMonitoringService(nil).analyzePerformanceTrends(&r)
	if len(r.Issues) != 1 || r.Issues[0].Occurrences != 1 || !strings.Contains(r.Issues[0].Description, "Slow searches") {
		t.Fatalf("incorrect interval issues: %+v", r.Issues)
	}
}

type catSource struct {
	interfaces.ElasticClient
}

func (catSource) GetIndices(context.Context) (map[string]any, error) {
	return map[string]any{constants.EmptyString: []map[string]any{{constants.IndexField: "events", constants.HealthField: constants.HealthYellow}}}, nil
}

func (catSource) GetShards(context.Context) (map[string]any, error) {
	return map[string]any{constants.EmptyString: []map[string]any{{constants.StateField: constants.ShardStateUnassigned}, {constants.StateField: constants.ShardStateStarted}}}, nil
}

func TestHealthReportsTypedCatRows(t *testing.T) {
	check := NewCheckService(catSource{})
	indices, err := check.GetIndexHealthCheck(t.Context())
	if err != nil || len(indices) != 1 || indices[0].Health != constants.HealthYellow {
		t.Fatalf("indices: %v %v", indices, err)
	}
	shards, err := check.GetShardHealthCheck(t.Context())
	if err != nil || shards.UnassignedShards != 1 || shards.StartedShards != 1 {
		t.Fatalf("shards: %v %v", shards, err)
	}
}

func TestScaleWarningRespectsMaximumPrimarySize(t *testing.T) {
	stats := metricsJSON(t, `{"indices":{"events":{"primaries":{"store":{"size_in_bytes":644245094400}}}}}`)
	service := &checkService{}
	index := map[string]any{constants.IndexField: "events", constants.PrimaryField: "5", constants.ReplicaField: "1"}
	issue := service.processIndexForScale(index, nil, stats)
	if issue == nil || issue.WarningType != constants.WarningTypeUnderScaled || issue.Recommendation.Recommended < 10 || issue.Recommendation.MinAcceptable < 10 {
		t.Fatalf("expected at least ten primaries for 600 GiB: %+v", issue)
	}
	index[constants.PrimaryField] = "10"
	if issue := service.processIndexForScale(index, nil, stats); issue != nil {
		t.Fatalf("unexpected warning at 60 GiB: %+v", issue)
	}
}

func TestProcessCPUSummary(t *testing.T) {
	s := metricSource{nodes: metricsJSON(t, `{"nodes":{"a":{"name":"A","os":{"cpu":{"percent":95}},"process":{"cpu":{"percent":11}}},"b":{"name":"B","process":{"cpu":{"percent":81}}},"c":{"name":"C","process":{"cpu":{"percent":-1}}}}}`)}
	stats, err := NewClusterService(s).GetClusterStats(t.Context())
	if err != nil || stats.CPUReportingNodes != 2 || stats.AvgCPUPercent != 46 || stats.MaxCPUPercent != 81 || stats.MaxCPUNode != "B" {
		t.Fatal(stats, err)
	}
}
