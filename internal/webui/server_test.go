package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func get(t *testing.T, handler http.Handler, path string, status int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
	if rec.Code != status {
		t.Fatalf("%s returned %d, want %d: %s", path, rec.Code, status, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "private") {
		t.Fatal("unexpected connection information in response")
	}
	return rec.Body.String()
}

func TestEmbeddedDashboard(t *testing.T) {
	app := Handler(nil, time.Second, constants.WebHost, Access{})
	for _, path := range []string{"/", "/style.css", "/signals.css", "/pressure.css", "/pressure.js", "/issues.js", "/logo.svg", "/app.js", "/routes.js", "/caches.js", "/graph.js", "/ui.js", "/model.js", "/details.js", "/metrics.js", "/overview.js", "/tools.js", "/tools.css", "/workbench.js", "/history.js", "/operations.js", "/diagnostics.js", "/index-tools.js", "/hot-threads.js", "/thread-model.js", "/threads.css", "/thread-history.js", "/tasks.js", "/tasks.css", "/recurring.js"} {
		if get(t, app, path, http.StatusOK) == "" {
			t.Errorf("%s empty", path)
		}
	}
	if got := get(t, app, constants.WebClusterPath, http.StatusOK); strings.TrimSpace(got) != "[]" {
		t.Fatalf("unexpected cluster list: %s", got)
	}
	for _, path := range []string{"/api/clusters/-1", "/api/clusters/0", "/api/clusters/arbitrary", "/server.go"} {
		get(t, app, path, http.StatusNotFound)
	}
	for _, tc := range []struct {
		method, host, site string
		status             int
	}{
		{"POST", "localhost:8080", "same-origin", http.StatusMethodNotAllowed},
		{"GET", "example.com:8080", "same-origin", http.StatusForbidden},
		{"GET", "127.0.0.1:8080", "cross-site", http.StatusForbidden},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.host+constants.WebClusterPath, nil)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d", tc.method, tc.host, w.Code)
		}
	}
}

func TestCacheMetrics(t *testing.T) {
	var stats map[string]any
	err := json.Unmarshal([]byte(`{"nodes":{"a":{"name":"east",
		"os":{"mem":{"total_in_bytes":8000,"adjusted_total_in_bytes":7000,"free_in_bytes":0},"cgroup":{"memory":{"limit_in_bytes":"4096"}}},
		"jvm":{"uptime_in_millis":3000,"mem":{"heap_max_in_bytes":2048}},
		"fs":{"io_stats":{"total":{"read_kilobytes":94,"read_operations":16}}},
		"indices":{"query_cache":{"evictions":8,"hit_count":5,"miss_count":2,"memory_size_in_bytes":123},
		"request_cache":{"evictions":0},"fielddata":{"evictions":2},
		"dense_vector":{"value_count":12,"off_heap":{"total_size_bytes":678,"total_vex_size_bytes":42}}}},
		"b":{"name":"west","os":{"mem":{"total_in_bytes":8000},"cgroup":{"memory":{"limit_in_bytes":"max"}}}}},
		"indices":{"products":{"total":{"dense_vector":{"value_count":24,"off_heap":{"total_size_bytes":1356}}}}}}`), &stats)
	if err != nil {
		t.Fatal(err)
	}
	nodes := monitor.NodeActivity(stats)
	east, west := nodes["east"], nodes["west"]
	if *east.RAMBytes != 4096 || *east.FreeBytes != 0 || *east.HeapMaxBytes != 2048 || *east.ReadKB != 94 || *east.ReadOps != 16 || *east.UptimeMS != 3000 {
		t.Fatal("incorrect memory or disk counters")
	}
	if *east.QueryCache.Evictions != 8 || *east.QueryCache.Hits != 5 || *east.QueryCache.Misses != 2 || *east.QueryCache.Bytes != 123 ||
		*east.RequestCache.Evictions != 0 || *east.FieldData.Evictions != 2 || east.FieldData.Hits != nil {
		t.Fatal("incorrect Elasticsearch cache counters")
	}
	if *west.RAMBytes != 8000 || west.FreeBytes != nil || west.Vectors != nil || west.ReadKB != nil || west.QueryCache != nil {
		t.Fatal("missing counters must stay unavailable")
	}
	files := monitor.IndexTraffic(stats)["products"].Vectors
	if *east.Vectors.Count != 12 || *east.Vectors.GraphBytes != 42 || *files.FileBytes != 1356 || *files.Count != 24 || files.GraphBytes != nil {
		t.Fatal("incorrect per-node or index vector totals")
	}
}

func TestLiveDashboard(t *testing.T) {
	const node = `{"nodes":{"id":{"name":"first","ip":"10.0.0.1","roles":["data"],
		"jvm":{"uptime_in_millis":24000,"mem":{"heap_used_percent":91,"heap_used_in_bytes":91,"heap_max_in_bytes":100,
		"pools":{"old":{"used_in_bytes":50,"max_in_bytes":90}}},
		"gc":{"collectors":{"young":{"collection_count":12,"collection_time_in_millis":72}}}},
		"os":{"available_processors":24,"allocated_processors":12,"cpu":{"percent":19,"load_average":{"1m":1.2}},"mem":{"used_percent":50}},
		"process":{"cpu":{"percent":12}},"fs":{"total":{"total_in_bytes":1000,"available_in_bytes":50}}}}}`
	responses := map[string]string{
		"/_cat/tasks":         `[{"task_id":"id:7","parent_task_id":"-","node":"first","action":"indices:data/read/search","running_time_ns":"78000000","description":"indices[orders], source[{\"query\":{\"match\":{\"title\":\"private\"}}}]"}]`,
		"/_nodes/hot_threads": "sample hot threads",
		"/_cluster/health":    `{"cluster_name":"example","status":"yellow","number_of_nodes":1,"unassigned_shards":1}`,
		"/_cluster/stats":     `{"nodes":{"versions":["8.17.2"]},"indices":{"count":1,"docs":{"count":100}}}`,
		"/_nodes":             node, "/_nodes/stats": node,
		"/_cat/indices": `[{"index":"orders","pri":"1","rep":"1","docs.count":"100","health":"yellow"}]`,
		"/_cat/aliases": `[{"index":"orders","alias":"active"}]`,
		"/_cat/shards": `[{"index":"orders","node":"first","prirep":"p","docs":"100","state":"STARTED","shard":"0"},
			{"index":"orders","state":"UNASSIGNED","prirep":"r","shard":"0"}]`,
		"/_stats": `{"indices":{"orders":{"total":{"search":{"query_total":27,"query_time_in_millis":96},
			"indexing":{"index_total":12},"segments":{"count":41,"terms_memory_in_bytes":1024}}}}}`,
	}
	var mu sync.Mutex
	hits := make(map[string]int)
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "private-user" || pass != "private-password" {
			t.Error("connection did not use the selected credentials")
		}
		mu.Lock()
		hits[r.URL.Path]++
		body, ok := responses[r.URL.Path]
		mu.Unlock()
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		if !ok {
			http.Error(w, `{"status":403,"error":"private"}`, http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	defer es.Close()
	c := SavedCluster("work", config.ConnectionConfig{Host: es.URL, Username: "private-user", Password: "private-password", Secure: true})
	app := Handler([]Cluster{{Alias: "offline"}, c}, time.Second, constants.WebHost, Access{})
	if got := strings.TrimSpace(get(t, app, constants.WebClusterPath, http.StatusOK)); got != `[{"alias":"offline"},{"alias":"work"}]` {
		t.Fatalf("unexpected aliases %s", got)
	}
	get(t, app, "/api/clusters/0", http.StatusBadGateway)
	read := func() monitor.Snapshot {
		var snap monitor.Snapshot
		if err := json.Unmarshal([]byte(get(t, app, "/api/clusters/1", http.StatusOK)), &snap); err != nil {
			t.Fatal(err)
		}
		return snap
	}
	if body := get(t, app, constants.WebClusterPath+"/1"+constants.WebHotThreadsPath, http.StatusOK); !strings.Contains(body, "sample hot threads") {
		t.Fatal("no hot threads")
	}
	const tasksPath = constants.WebClusterPath + "/1" + constants.WebTasksPath
	var captured monitor.TaskCapture
	if err := json.Unmarshal([]byte(get(t, app, tasksPath, http.StatusOK)), &captured); err != nil || captured.Nodes["id"] == nil || captured.Nodes["id"].Queries.Total != 1 || captured.Nodes["id"].Tasks[0].Summary != "Match · title" {
		t.Fatal(captured, err)
	}
	s := read()
	checkDashboardSnapshot(t, s)
	mu.Lock()
	for path := range responses {
		if hits[path] != 1 {
			t.Errorf("expected one call to %s, got %d", path, hits[path])
		}
	}
	delete(responses, "/_stats")
	delete(responses, "/_cat/tasks")
	mu.Unlock()
	get(t, app, tasksPath, http.StatusBadGateway)
	if s = read(); len(s.Unavailable) != 1 || len(s.Lucene) != 0 || len(s.Nodes) != 1 {
		t.Fatalf("expected partial metrics, got %+v", s)
	}
	mu.Lock()
	delete(responses, "/_cluster/health")
	mu.Unlock()
	get(t, app, "/api/clusters/1", http.StatusBadGateway)
}

func TestTimeout(t *testing.T) {
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer es.Close()
	c := SavedCluster("slow", config.ConnectionConfig{Host: es.URL})
	get(t, Handler([]Cluster{c}, time.Millisecond, constants.WebHost, Access{}), constants.WebClusterPath+"/0", http.StatusGatewayTimeout)
}

func TestNetworkBinding(t *testing.T) {
	const address = "192.168.1.36"
	app := Handler(nil, time.Second, address, Access{})
	for host, want := range map[string]int{address: http.StatusOK, "192.168.1.37": http.StatusForbidden, "localhost": http.StatusForbidden} {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+":8080"+constants.WebClusterPath, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("host %s: got %d, want %d", host, w.Code, want)
		}
	}
}

func TestSelectedNodeThreads(t *testing.T) {
	const route = "/api/clusters/0/hot-threads"
	const nodeID = "o-cS1w_6T2W2aC8wi"
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_nodes/"+nodeID+"/hot_threads" {
			t.Errorf("unexpected sample target %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("ignore_idle_threads") != "true" || q.Get("interval") != "500ms" {
			t.Errorf("incorrect sampling parameters %s", q)
		}
		if (q.Get("type") == "cpu") != (q.Get("sort") == "cpu") {
			t.Errorf("incorrect CPU sort %s", q)
		}
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		_, _ = io.WriteString(w, q.Get("type"))
	}))
	defer es.Close()
	c := SavedCluster("cluster", config.ConnectionConfig{Host: es.URL})
	app := Handler([]Cluster{c}, time.Second, constants.WebHost, Access{})
	for _, mode := range []string{"cpu", "wait", "block", "mem"} {
		got := get(t, app, route+"?node="+nodeID+"&type="+mode, http.StatusOK)
		if strings.TrimSpace(got) != `"`+mode+`"` {
			t.Errorf("unexpected report %s", got)
		}
	}
	for _, errInvalid := range []string{"node=", "node=a,b", "node=*", "node=_all", "node=_local", "node=_master", "node=../test", "node=a&node=b", "type=invalid"} {
		get(t, app, route+"?"+errInvalid, http.StatusBadRequest)
	}
}

func TestNodePressureCounters(t *testing.T) {
	var stats map[string]any
	if err := json.Unmarshal([]byte(`{"nodes":{"n":{"name":"east","thread_pool":{"search":{"queue":4,"rejected":15},"write":{"queue":0}},"breakers":{"request":{"tripped":3},"fielddata":{"tripped":0}}}}}`), &stats); err != nil {
		t.Fatal(err)
	}
	activity := monitor.NodeActivity(stats)["east"]
	search := activity.ThreadPools["search"]
	if *search.Queue != 4 || *search.Rejected != 15 || *activity.ThreadPools["write"].Queue != 0 || activity.ThreadPools["write"].Rejected != nil {
		t.Fatalf("unexpected thread pool stats %+v", activity.ThreadPools)
	}
	if len(activity.BreakerTrips) != 2 || activity.BreakerTrips["request"] != 3 || activity.BreakerTrips["fielddata"] != 0 {
		t.Fatalf("unexpected breaker stats %+v", activity.BreakerTrips)
	}
}

func checkDashboardSnapshot(t *testing.T, s monitor.Snapshot) {
	t.Helper()
	if len(s.Unavailable) > 0 || s.Health.Status != "yellow" || s.Stats.TotalDocuments != 100 || len(s.Nodes) != 1 || s.Nodes[0].ID != "id" || s.Nodes[0].HeapPercent != "91%" || s.Nodes[0].DiskPercent != "95%" {
		t.Fatalf("invalid cluster sample: %+v", s)
	}
	if s.Nodes[0].AvailableProcessors != 24 || s.Nodes[0].AllocatedProcessors != 12 {
		t.Fatal("missing processor counts from node information")
	}
	if *s.Activity["first"].Load != 1.2 || s.GC[0].OldGeneration.Max != 90 || s.GC[0].YoungGC.AvgTime != 6 || s.GC[0].Performance.Frequency != .5 ||
		s.Indices[0].Alias != "active" || s.Lucene[0].SegmentCount != 41 || *s.Traffic["orders"].Queries != 27 ||
		s.Shards[0].Docs != "100" || s.Shards[1].State != constants.ShardStateUnassigned {
		t.Fatal("missing node, GC, index, traffic or shard metrics")
	}
}
