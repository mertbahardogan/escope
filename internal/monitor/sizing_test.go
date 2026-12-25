package monitor

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
)

func sampleStats(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLoadIndexSizing(t *testing.T) {
	const mapping = `{"inventory":{"mappings":{"properties":{
 "title":{"type":"text"},
 "detail":{"type":"nested","properties":{"embedding":{"type":"dense_vector","dims":128}}},
 "image":{"type":"dense_vector","dims":256,"index_options":{"type":"bbq_hnsw","m":32}},
 "stored":{"type":"dense_vector","dims":32,"index":false}
 }}}}`
	const defaults = `{"inventory":{"mappings":{"detail.embedding":{"mapping":{"embedding":{"type":"dense_vector","index":true,"index_options":{"type":"int4_hnsw","m":24}}}}}}}`
	const nodes = `{"nodes":{
 "a":{"name":"small","roles":["data"],"os":{"mem":{"total_in_bytes":8589934592},"cgroup":{"memory":{"limit_in_bytes":"2147483648"}}},"jvm":{"mem":{"heap_max_in_bytes":1073741824}}},
 "b":{"name":"large","roles":["data"],"os":{"mem":{"total_in_bytes":8589934592}},"jvm":{"mem":{"heap_max_in_bytes":1073741824}}}
 }}`
	const stats = `{"indices":{"inventory":{
 "primaries":{"store":{"size_in_bytes":2147483648},"docs":{"count":3000}},
 "total":{"dense_vector":{"value_count":10000,"off_heap":{"fielddata":{
 "detail.embedding":{"vec_size_bytes":1100000,"veq_size_bytes":100000,"vex_size_bytes":30000},
 "image":{"vec_size_bytes":5000000,"veb_size_bytes":50000,"vex_size_bytes":20000}
 }}}},
 "shards":{"0":[
 {"routing":{"node":"a","state":"STARTED"},"store":{"size_in_bytes":2147483648},"dense_vector":{"value_count":5000}},
 {"routing":{"node":"b","state":"STARTED"},"store":{"size_in_bytes":2147483648},"dense_vector":{"value_count":5000}}
 ]}
 }}}`
	responses := map[string]string{
		"/_cluster/stats": "{}", "/_cluster/health": `{"status":"green","number_of_nodes":2,"number_of_data_nodes":2}`,
		"/_nodes/stats":   nodes,
		"/items/_mapping": mapping, "/items/_mapping/field/*": defaults,
		"/items/_stats":    stats,
		"/items/_settings": `{"inventory":{"settings":{"index":{"number_of_shards":"1","number_of_replicas":"1"}}}}`,
	}
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		if r.URL.Path == "/items/_mapping/field/*" && r.URL.Query().Get("include_defaults") != "true" {
			t.Error("mapping defaults missing")
		}
		if r.URL.Path == "/items/_stats" && r.URL.Query().Get("level") != "shards" {
			t.Error("shard routing missing")
		}
		body, ok := responses[r.URL.Path]
		if !ok {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		_, _ = io.WriteString(w, body)
	}))
	defer es.Close()
	client := elastic.NewClientWrapper(elastic.NewClient(es.URL, "", "", false))
	p, err := LoadIndexSizing(t.Context(), client, "items", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	checkIndexSizing(t, p)
}

func TestVectorTypesAndAlias(t *testing.T) {
	mapping := sampleStats(t, `{"a":{"mappings":{"properties":{
 "f":{"type":"dense_vector","dims":512,"index_options":{"type":"hnsw"}},
 "other":{"type":"dense_vector","dims":512,"element_type":"byte","index_options":{"type":"hnsw"}},
 "flat":{"type":"dense_vector","dims":512,"index_options":{"type":"int8_flat"}},
 "disk":{"type":"dense_vector","dims":512,"index_options":{"type":"bbq_disk"}},
 "missing":{"type":"dense_vector","dims":512}}}},
 "b":{"mappings":{"properties":{"f":{"type":"dense_vector","dims":1024,"index_options":{"type":"int8_hnsw","m":48}}}}}}`)
	p := IndexSizing{Vectors: vectorFields(mapping, nil)}
	for _, v := range p.Vectors {
		if v.Supported != (v.Path == "f") {
			t.Error(v)
		}
	}
	if p.selectField("f") == nil {
		t.Fatal("ambiguous alias")
	}
	if err := p.selectField("a/f"); err != nil || p.Inputs.M != 16 || p.Inputs.Bits != calculator.FloatBits {
		t.Fatal(p.Inputs, err)
	}
	if err := p.selectField("b/f"); err != nil || p.Inputs.M != 48 || p.Inputs.Bits != calculator.Int8Bits || p.Inputs.Dimensions != 1024 {
		t.Fatal(p.Inputs, err)
	}
}

func TestMissingMeasurements(t *testing.T) {
	seed := calculator.Inputs{Shards: 1, Documents: 1000}
	vectors := []VectorField{{Index: "i", Path: "v", Supported: true, Bits: calculator.Int8Bits, Dimensions: 128, M: 16}}
	stats := sampleStats(t, `{"indices":{"i":{"shards":{"0":[{"routing":{"node":"n","state":"STARTED"},"dense_vector":{"value_count":10},"store":{"size_in_bytes":50000}}]}}}}`)
	nodes := sampleStats(t, `{"nodes":{"n":{"os":{"mem":{"total_in_bytes":1073741824}},"jvm":{"mem":{"heap_max_in_bytes":536870912}}}}}`)
	p := IndexSizing{Inputs: seed, Vectors: vectors}
	p.assess(stats, nodes, nil)
	if p.SearchFit != fitYes || *p.Nodes[0].SearchBytes != 2080 || len(p.Warnings) == 0 {
		t.Fatal(p)
	}
	p = IndexSizing{Inputs: seed, Vectors: vectors}
	p.assess(stats, nil, nil)
	if p.SearchFit != fitUnknown || p.FullFit != fitUnknown {
		t.Fatal(p)
	}
	seed.ReplicasPerShard = 1
	p = IndexSizing{Inputs: seed, Vectors: vectors}
	p.assess(stats, nodes, nil)
	if p.FullFit != fitUnknown || p.SearchFit != fitUnknown {
		t.Fatal(p)
	}
}

func checkIndexSizing(t *testing.T, p *IndexSizing) {
	t.Helper()
	if len(p.Vectors) != 3 || p.Selected != "inventory/detail.embedding" || p.Vectors[2].Supported || p.Vectors[2].Kind != unindexed {
		t.Fatal(p.Vectors, p.Selected)
	}
	in, msg := calculator.ParseFields(p.Fields)
	if msg != "" || in.Dimensions != 128 || in.M != 24 || in.Bits != calculator.Int4Bits || in.GBSize != 2 || !in.IncludesVectors || in.Documents != 3000 {
		t.Fatal(in, msg)
	}
	if p.FullFit != fitNo || p.SearchFit != fitYes || len(p.Nodes) != 2 || *p.Nodes[1].RAM != 2*constants.BytesInGB || *p.Nodes[1].SearchBytes != 100000 || p.Nodes[0].FullFit != fitYes || p.Nodes[1].FullFit != fitNo || p.ReserveGiB != 0.2 {
		t.Fatal(p)
	}
	if err := p.selectField("image"); err != nil || p.Inputs.Bits != calculator.BBQBits || p.Inputs.M != 32 || p.Inputs.Dimensions != 256 {
		t.Fatal(err, p.Inputs)
	}
	if err := p.selectField("stored"); err == nil {
		t.Fatal("accepted unindexed vector")
	}
}
