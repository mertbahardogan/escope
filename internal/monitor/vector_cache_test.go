package monitor

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mertbahardogan/escope/internal/elastic"
)

const vectorNodeSample = `{"_nodes":{"failed":0},"nodes":{
 "a":{"name":"small","os":{"mem":{"total_in_bytes":8000},"cgroup":{"memory":{"limit_in_bytes":"2000"}}},"jvm":{"mem":{"heap_max_in_bytes":1000}},
 "indices":{"dense_vector":{"value_count":15},"indices":{
 "books":{"store":{"size_in_bytes":2200},"dense_vector":{"value_count":10,"off_heap":{"total_size_bytes":2100,"total_vec_size_bytes":1600,"total_veq_size_bytes":400,"total_vex_size_bytes":100}}},
 "images":{"store":{"size_in_bytes":850},"dense_vector":{"value_count":5,"off_heap":{"total_size_bytes":700,"total_vec_size_bytes":600,"total_vex_size_bytes":100}}},
 "logs":{"store":{"size_in_bytes":99999},"dense_vector":{"value_count":0}}}}},
 "b":{"name":"large","os":{"mem":{"total_in_bytes":8000}},"jvm":{"mem":{"heap_max_in_bytes":1000}},
 "indices":{"dense_vector":{"value_count":10},"indices":{
 "books":{"store":{"size_in_bytes":2250},"dense_vector":{"value_count":10,"off_heap":{"total_size_bytes":2120,"total_vec_size_bytes":1600,"total_veq_size_bytes":400,"total_vex_size_bytes":120}}}}}},
 "c":{"name":"empty","indices":{"dense_vector":{"value_count":0},"indices":{"logs":{"store":{"size_in_bytes":88888}}}}}
}}`

const vectorFieldSample = `{"indices":{"books":{"total":{"dense_vector":{"off_heap":{"fielddata":{"embedding":{"vec_size_bytes":3200,"veq_size_bytes":800,"vex_size_bytes":220}}}}}}}}`

func TestAllVectorIndicesShareOneLocalBudget(t *testing.T) {
	var calls atomic.Int32
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		switch r.URL.Path {
		case "/_nodes/stats/indices,os,jvm/store,dense_vector":
			if r.URL.Query().Get("level") != "indices" || r.URL.Query().Get("filter_path") == "" {
				t.Error("expected filtered local statistics by index")
			}
			_, _ = io.WriteString(w, vectorNodeSample)
		case "/_stats/dense_vector":
			_, _ = io.WriteString(w, vectorFieldSample)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer es.Close()
	client := elastic.NewClientWrapper(elastic.NewClient(es.URL, "", "", false))
	p, err := LoadVectorCache(t.Context(), client, nil)
	if err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
	if p.Indices != 2 || len(p.Nodes) != 2 || p.SearchFit != fitNo || p.FullFit != fitNo || len(p.Warnings) != 0 {
		t.Fatal(p)
	}
	a, b := p.Nodes[0], p.Nodes[1]
	if a.ID != "a" || *a.Budget != 1000 || *a.SearchBytes != 1200 || *a.StoreBytes != 3050 || a.SearchShortfall != 200 || a.FullShortfall != 2050 {
		t.Fatal(a)
	}
	if len(a.Indices) != 2 || a.Indices[0].Index != "images" || *a.Indices[0].SearchBytes != 700 || *a.Indices[1].SearchBytes != 500 {
		t.Fatal(a.Indices)
	}
	if b.ID != "b" || *b.Budget != 7000 || len(b.Indices) != 1 || *b.SearchBytes != 520 || *b.StoreBytes != 2250 || b.SearchFit != fitYes || b.FullFit != fitYes {
		t.Fatal(b)
	}
}

func TestSharedCachePartialStatistics(t *testing.T) {
	data := sampleStats(t, vectorNodeSample)
	missing := sharedFit(data, nil, nil, nil)
	if missing.SearchFit != fitUnknown || missing.FullFit != fitNo || missing.Nodes[0].SearchBytes != nil || missing.Nodes[0].SearchShortfall != 0 {
		t.Fatal(missing)
	}
	info := object(data, "nodes", "a")
	delete(info, "jvm")
	partial := sharedFit(data, sampleStats(t, vectorFieldSample), nil, nil)
	if partial.SearchFit != fitUnknown || partial.FullFit != fitUnknown {
		t.Fatal(partial)
	}
	delete(object(data, "nodes"), "a")
	object(data, "_nodes")["failed"] = float64(1)
	partial = sharedFit(data, sampleStats(t, vectorFieldSample), nil, nil)
	if partial.SearchFit != fitUnknown || partial.Nodes[0].SearchFit != fitYes || len(partial.Warnings) == 0 {
		t.Fatal(partial)
	}
	object(data, "_nodes")["failed"] = float64(0)
	delete(object(data, "nodes", "b", "indices"), "indices")
	partial = sharedFit(data, sampleStats(t, vectorFieldSample), nil, nil)
	if partial.SearchFit != fitUnknown || partial.Nodes[0].SearchBytes != nil {
		t.Fatal(partial)
	}
}

func TestSharedCacheMixedEncodingsAndFallback(t *testing.T) {
	data := sampleStats(t, `{"nodes":{"a":{"os":{"mem":{"total_in_bytes":1073741824}},"jvm":{"mem":{"heap_max_in_bytes":536870912}},
 "indices":{"indices":{
 "mixed":{"store":{"size_in_bytes":1000},"dense_vector":{"value_count":4,"off_heap":{"total_size_bytes":620,"total_vec_size_bytes":500,"total_vex_size_bytes":60,"total_veb_size_bytes":60}}},
 "mapped":{"store":{"size_in_bytes":5000},"dense_vector":{"value_count":10}}}}}}}`)
	stats := sampleStats(t, `{"indices":{"mixed":{"total":{"dense_vector":{"off_heap":{"fielddata":{
  "raw":{"vec_size_bytes":200},"binary":{"vec_size_bytes":800,"veb_size_bytes":120}}}}}}}}`)
	mapping := sampleStats(t, `{"mapped":{"mappings":{"embedding":{"mapping":{"embedding":{"dims":128,"index_options":{"type":"int8_hnsw","m":16}}}}}}}`)
	p := sharedFit(data, stats, mapping, nil)
	if p.ReserveGiB != 0.1 || *p.Nodes[0].SearchBytes != 220+2080 || p.SearchFit != fitYes || len(p.Warnings) != 2 {
		t.Fatal(p)
	}
	reserve := 0.5
	p = sharedFit(data, stats, mapping, &reserve)
	if *p.Nodes[0].Budget != 0 || p.Nodes[0].SearchShortfall != 2300 || p.Nodes[0].FullShortfall != 6000 {
		t.Fatal(p)
	}
	p = sharedFit(data, stats, nil, nil)
	if p.SearchFit != fitUnknown || p.FullFit != fitYes {
		t.Fatal(p)
	}
}

func TestCacheUsage(t *testing.T) {
	budget := 1000.0
	for _, tc := range []struct {
		need, percent, remaining, short float64
		status                          string
	}{
		{0, 0, 1000, 0, fitYes},
		{125, 12.5, 875, 0, fitYes},
		{1000, 100, 0, 0, fitYes},
		{1250, 125, 0, 250, fitNo},
	} {
		status, percent, remaining, short := cacheFit(&tc.need, &budget)
		if status != tc.status || percent == nil || *percent != tc.percent || remaining == nil || *remaining != tc.remaining || short != tc.short {
			t.Fatal(tc, status, percent, remaining, short)
		}
	}
	status, percent, remaining, short := cacheFit(&budget, new(float64))
	if status != fitNo || percent != nil || remaining == nil || *remaining != 0 || short != budget {
		t.Fatal(status, percent, remaining, short)
	}
	for _, missing := range [][2]*float64{{nil, &budget}, {&budget, nil}} {
		status, percent, remaining, short = cacheFit(missing[0], missing[1])
		if status != fitUnknown || percent != nil || remaining != nil || short != 0 {
			t.Fatal(status, percent, remaining, short)
		}
	}
}

func TestVectorCacheRanksDemandIncludingEmptyDataNodes(t *testing.T) {
	data := sampleStats(t, vectorNodeSample)
	empty := object(data, "nodes", "c")
	empty["roles"] = []any{"data_hot"}
	empty["os"] = sampleStats(t, `{"mem":{"total_in_bytes":2000}}`)
	empty["jvm"] = object(data, "nodes", "a", "jvm")
	object(data, "nodes", "a", "os", "cgroup", "memory")["limit_in_bytes"] = "4000"
	object(data, "nodes", "b", "os", "mem")["total_in_bytes"] = float64(2000)
	object(data, "nodes")["master"] = sampleStats(t, `{"roles":["master"],"indices":{"dense_vector":{"value_count":0}}}`)
	p := sharedFit(data, sampleStats(t, vectorFieldSample), nil, nil)
	if len(p.Nodes) != 3 || p.SearchFit != fitYes || p.MaxSearchNode != fixtureLarge || p.MaxSearchPercent == nil || *p.MaxSearchPercent != 52 {
		t.Fatal(p)
	}
	b, a, c := p.Nodes[0], p.Nodes[1], p.Nodes[2]
	if b.ID != "b" || *b.SearchPercent != 52 || *b.SearchRemainingBytes != 480 || *b.FullPercent != 225 || b.FullShortfall != 1250 {
		t.Fatal(b)
	}
	if a.ID != "a" || *a.SearchPercent != 40 || *a.SearchRemainingBytes != 1800 || *a.FullRemainingBytes != 0 {
		t.Fatal(a)
	}
	if c.ID != "c" || *c.SearchPercent != 0 || *c.SearchRemainingBytes != 1000 || len(c.Indices) != 0 {
		t.Fatal(c)
	}
}

func TestMaxVectorCacheUsesReportingNodesAndBreaksTiesByName(t *testing.T) {
	data := sampleStats(t, vectorNodeSample)
	fields := sampleStats(t, vectorFieldSample)
	small := object(data, "nodes", "a")
	large := object(data, "nodes", "b")
	object(small, "os", "cgroup", "memory")["limit_in_bytes"] = "1000"
	p := sharedFit(data, fields, nil, nil)
	if p.Nodes[0].Budget == nil || *p.Nodes[0].Budget != 0 || p.MaxSearchNode != fixtureLarge || p.MaxSearchPercent == nil || *p.MaxSearchPercent != *p.Nodes[1].SearchPercent {
		t.Fatal(p)
	}
	delete(large, "jvm")
	p = sharedFit(data, fields, nil, nil)
	if p.MaxSearchPercent != nil || p.MaxSearchNode != "" {
		t.Fatal(p)
	}
	object(small, "os", "cgroup", "memory")["limit_in_bytes"] = "3400"
	object(large, "os", "mem")["total_in_bytes"] = float64(2040)
	large["jvm"] = small["jvm"]
	p = sharedFit(data, fields, nil, nil)
	if p.MaxSearchNode != fixtureLarge || p.MaxSearchPercent == nil || *p.MaxSearchPercent != 50 {
		t.Fatal(p)
	}
}
