package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func post(t *testing.T, app http.Handler, action string, body toolRequest, status int) string {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/tools/"+action, strings.NewReader(string(data)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != status || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("action %s returned %d, want %d, response %s", action, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}

func TestToolAccessWithoutClusters(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := Handler(nil, time.Second, constants.WebHost, Access{})
	post(t, app, hosts, toolRequest{}, http.StatusOK)
	post(t, app, defaults, toolRequest{}, http.StatusOK)
	post(t, app, mapping, toolRequest{}, http.StatusBadRequest)
	post(t, app, clearHosts, toolRequest{}, http.StatusBadRequest)
	body := toolRequest{Fields: calculator.DefaultFields()}
	if got := post(t, app, calculate, body, http.StatusOK); !strings.Contains(got, "PageCacheCoversHotPct") {
		t.Fatal("missing cache fit")
	}
	for _, bad := range []string{"NaN", "-1", "Inf", "50000000"} {
		body.Fields[2] = bad
		post(t, app, calculate, body, http.StatusBadRequest)
	}
	post(t, app, calculate, toolRequest{Fields: []string{"0"}}, http.StatusBadRequest)
	if files, err := os.ReadDir(home); err != nil || len(files) != 0 {
		t.Fatalf("unexpected writes: %v %v", files, err)
	}
}

func TestToolSessions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const host = "https://cluster.example:9200"
	cfg := config.HostConfig{Sessions: map[string]config.HostSessionData{host + "/": {DefaultIndex: "orders"}}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	app := Handler([]Cluster{{Host: host}, {Host: host + "/"}, {Host: "https://other.example"}}, time.Second, constants.WebHost, Access{})
	q := toolRequest{Fields: calculator.DefaultFields()}
	post(t, app, clearHosts, toolRequest{}, http.StatusBadRequest)
	post(t, app, savePlan, q, http.StatusOK)
	q.Cluster = 1
	if got := post(t, app, session, q, http.StatusOK); !strings.Contains(got, "orders") || !strings.Contains(got, "10000000") {
		t.Fatal(got)
	}
	if got := post(t, app, session, toolRequest{Cluster: 2}, http.StatusOK); strings.Contains(got, "orders") {
		t.Fatal("session crossed host boundary")
	}
	post(t, app, setIndex, q, http.StatusOK)
	if state, ok := config.GetHostSession(host); !ok || state.DefaultIndex != "" || state.Calculator == nil {
		t.Fatalf("lost snapshot: %v", state)
	}
	q.Index = "new-index"
	post(t, app, setIndex, q, http.StatusOK)
	post(t, app, clearPlan, q, http.StatusOK)
	cfg, err := config.Load()
	if err != nil || len(cfg.Sessions) != 1 || cfg.Sessions[host].DefaultIndex != q.Index || cfg.Sessions[host].Calculator != nil {
		t.Errorf("unexpected state: %v %v", cfg.Sessions, err)
	}
}

func TestIndexTools(t *testing.T) {
	responses := map[string]string{
		"/orders/_mapping":       `{"orders":{"mappings":{"properties":{"title":{"type":"text","analyzer":"english","search_analyzer":"standard","fields":{"exact":{"type":"keyword","normalizer":"lowercase"}}}}}}}`,
		"/orders/_disk_usage":    `{"_shards":{"total":3,"successful":2,"failed":1},"orders":{"store_size_in_bytes":200,"all_fields":{"total_in_bytes":170},"fields":{"title":{"total_in_bytes":110,"inverted_index":{"total_in_bytes":100},"norms_in_bytes":10},"tag":{"total_in_bytes":60,"doc_values_in_bytes":60}}}}`,
		"/orders/_settings":      `{"orders":{"settings":{"index":{"number_of_shards":"2"}}}}`,
		"/orders/_count":         `{"count":17}`,
		"/orders/_search":        `{"aggregations":{"nested_scope":{"field_cardinality":{"value":6}}}}`,
		"/orders/_analyze":       `{"tokens":[{"token":"hello","position":0,"type":"word","start_offset":0,"end_offset":5}]}`,
		"/orders/_termvectors/1": `{"found":true,"term_vectors":{"title":{"terms":{"search":{"term_freq":4}}}}}`,
	}
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/orders/_disk_usage" && (r.Method != http.MethodPost || r.URL.Query().Get("run_expensive_tasks") != "true") {
			t.Errorf("wrong disk usage request: %s %s", r.Method, r.URL)
		}
		if r.URL.Path == "/orders/_analyze" {
			var query map[string]string
			if json.Unmarshal(body, &query) != nil || query["text"] != "hello" || len(query) != 2 ||
				(query["tokenizer"] != "standard" && query["field"] != "title" && query["normalizer"] != "lowercase" && query["analyzer"] != "standard") {
				t.Errorf("wrong analyze request: %s", body)
			}
		}
		if r.URL.Path == "/orders/_count" && (!strings.Contains(string(body), "term") || !strings.Contains(string(body), "nested")) {
			t.Errorf("wrong count request: %s", body)
		}
		if r.URL.Path == "/orders/_search" && !strings.Contains(string(body), "nested_scope") {
			t.Errorf("wrong cardinality request: %s", body)
		}
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		response, ok := responses[r.URL.Path]
		if !ok {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, response)
	}))
	defer es.Close()
	c := SavedCluster("prod", config.ConnectionConfig{Host: es.URL})
	app := Handler([]Cluster{c}, time.Second, constants.WebHost, Access{})
	q := toolRequest{Index: "orders", Field: "items.name", Value: "sample", Nested: true, Document: "1", Fields: []string{"title"}, Analyzer: "standard", Mode: constants.TokenizerField, Text: "hello"}
	for action, want := range map[string]string{mapping: "english", settings: "number_of_shards", exists: "17", cardinality: "6", analyze: "hello", vectors: `"term_freq":4`} {
		if got := post(t, app, action, q, http.StatusOK); !strings.Contains(got, want) {
			t.Errorf("%s: %s", action, got)
		}
	}
	mapped := post(t, app, mapping, q, http.StatusOK)
	for _, want := range []string{"title.exact", "lowercase", `"SearchAnalyzer":"standard"`, `"SourceIndex":"orders"`} {
		if !strings.Contains(mapped, want) {
			t.Errorf("missing %s in mapping: %s", want, mapped)
		}
	}
	for mode, name := range map[string]string{constants.AnalyzeField: "title", constants.AnalyzerField: "standard", constants.NormalizerField: "lowercase"} {
		q.Mode, q.Analyzer = mode, name
		post(t, app, analyze, q, http.StatusOK)
	}
	post(t, app, analyze, toolRequest{Text: "hello", Analyzer: "title", Mode: constants.AnalyzeField}, http.StatusBadRequest)
	post(t, app, diskUsage, q, http.StatusBadRequest)
	q.Confirm = true
	got := post(t, app, diskUsage, q, http.StatusOK)
	for _, want := range []string{`"failed":1`, `"store_size_in_bytes":200`, `"doc_values_in_bytes":60`, `"total_in_bytes":100`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in disk usage: %s", want, got)
		}
	}
	q.Document = "../"
	post(t, app, vectors, q, http.StatusBadRequest)
	for _, q.Index = range []string{"*", "../_cluster", "orders?q", "orders,other", "_all"} {
		post(t, app, mapping, q, http.StatusBadRequest)
		post(t, app, diskUsage, q, http.StatusBadRequest)
		post(t, app, analyze, q, http.StatusBadRequest)
	}
}

func TestManagement(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		if _, password, ok := r.BasicAuth(); !ok || password != "private" {
			t.Error("expected authentication")
		}
	}))
	defer es.Close()
	called := false
	access := Access{Reload: func(cfg config.HostConfig) []Cluster {
		return []Cluster{SavedCluster(cfg.ActiveHost, cfg.Hosts[cfg.ActiveHost])}
	}, StartRecording: func(alias, host string, seconds int) error {
		called = alias == "east" && host == es.URL && seconds == 20
		return nil
	}}
	app := Handler([]Cluster{SavedCluster("west", config.ConnectionConfig{Host: es.URL})}, time.Second, constants.WebHost, access)
	q := toolRequest{Alias: "east", DisplayName: "Orders east", Host: es.URL, Username: "fixture", Password: "private", Secure: true, Seconds: 20}
	post(t, app, saveHost, q, http.StatusOK)
	post(t, app, saveHost, q, http.StatusBadRequest)
	post(t, app, deleteHost, q, http.StatusBadRequest)
	post(t, app, stop, q, http.StatusBadRequest)
	post(t, app, timeout, q, http.StatusOK)
	post(t, app, activeHost, q, http.StatusOK)
	catalogRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/clusters", nil)
	before := httptest.NewRecorder()
	app.ServeHTTP(before, catalogRequest)
	q.Confirm = true
	post(t, app, applyHosts, q, http.StatusOK)
	if got := get(t, app, constants.WebClusterPath, http.StatusOK); !strings.Contains(got, `"displayName":"Orders east"`) {
		t.Fatal(got)
	}
	stale := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/clusters/0", nil)
	stale.Header.Set(constants.WebCatalogHeader, before.Header().Get(constants.WebCatalogHeader))
	response := httptest.NewRecorder()
	app.ServeHTTP(response, stale)
	if response.Code != http.StatusConflict {
		t.Error("stale cluster selection accepted")
	}
	post(t, app, start, q, http.StatusOK)
	if !called {
		t.Error("incorrect recording target")
	}
	post(t, app, deleteHost, q, http.StatusOK)
	if cfg, err := config.Load(); err != nil || len(cfg.Hosts) != 0 || cfg.Config.ConnectionTimeout != q.Seconds {
		t.Errorf("saved config mismatch, error %v", err)
	}
}

func TestNoWebUpgrade(t *testing.T) {
	app := Handler([]Cluster{{Alias: "local"}}, time.Second, constants.WebHost, Access{})
	for _, action := range []string{"version", "latest", "install"} {
		post(t, app, action, toolRequest{Confirm: true}, http.StatusBadRequest)
	}
}

func TestKNNPlanMatchesCLI(t *testing.T) {
	app := Handler(nil, time.Second, constants.WebHost, Access{})
	fields := calculator.DefaultFields()
	fields[calculator.DimensionsField] = "768"
	fields[calculator.QuantizationField] = "4"
	data := post(t, app, calculate, toolRequest{Fields: fields}, http.StatusOK)
	var payload struct{ Result calculator.Result }
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatal(err)
	}
	in, msg := calculator.ParseFields(fields)
	if msg != "" || payload.Result.KNN == nil || *payload.Result.KNN != *calculator.Compute(in).KNN {
		t.Fatal(payload.Result, msg)
	}
	fields[calculator.DimensionsField] = "767"
	if !strings.Contains(post(t, app, calculate, toolRequest{Fields: fields}, http.StatusBadRequest), "even") {
		t.Fatal("missing dimension validation")
	}
}

func TestCacheForecastUsesOnlyHistoricalReadings(t *testing.T) {
	app := Handler([]Cluster{{Alias: "main"}}, time.Second, constants.WebHost, Access{})
	a, b, c, d := 10.0, 20.0, 30.0, 40.0
	w := &monitor.CacheWindow{Times: []int64{0, 10000, 20000, 30000}, Values: map[string][]*float64{"node-a": {&a, &b, &c, &d}}}
	body := toolRequest{Window: w}
	raw := post(t, app, cacheForecast, body, http.StatusOK)
	var forecast monitor.CacheForecast
	if err := json.Unmarshal([]byte(raw), &forecast); err != nil || forecast.FirstID != "node-a" || forecast.Nodes["node-a"].SecondsToFull != 60 {
		t.Fatal(raw, err)
	}
	w.Values["node-a"] = []*float64{nil}
	post(t, app, cacheForecast, body, http.StatusBadRequest)
	w.Times = make([]int64, constants.CacheForecastWindow+1)
	w.Values = nil
	post(t, app, cacheForecast, body, http.StatusBadRequest)
}

func TestPressureForecastUsesOnlyHistoricalReadings(t *testing.T) {
	app := Handler([]Cluster{{Alias: "main"}}, time.Second, constants.WebHost, Access{})
	a, b, c, d := 20.0, 30.0, 40.0, 50.0
	w := &monitor.CacheWindow{Times: []int64{0, 5000, 10000, 15000}, Values: map[string][]*float64{
		"4": {&a, &b, &c, &d}, "5": {&a, &b, &b, &d}, "6": {&a, nil, &c, &d},
	}}
	body := toolRequest{Window: w}
	raw := post(t, app, pressureForecast, body, http.StatusOK)
	var forecast map[string]monitor.UsageProjection
	if err := json.Unmarshal([]byte(raw), &forecast); err != nil || len(forecast) != 1 || forecast["4"].SecondsToFull != 25 {
		t.Fatal(raw, err)
	}
	w.Values["4"] = []*float64{nil}
	post(t, app, pressureForecast, body, http.StatusBadRequest)
}

func TestRecurringQueriesFromBrowserHistory(t *testing.T) {
	app := Handler([]Cluster{{Alias: "catalog"}}, time.Second, constants.WebHost, Access{})
	minCPU := 80
	q := toolRequest{MinCPU: &minCPU}
	for i, cpu := range []float64{80, 81, 2} {
		row := monitor.QueryActivity{ID: strconv.Itoa(i), Fingerprint: "abcd", Pattern: "shape", Summary: "Match · title", Indices: []string{"products"}, Shards: 2}
		n := monitor.JVMReading{NodeID: "n-1", Node: "east", CPU: &cpu, Queries: &monitor.QuerySnapshot{Total: 1, Rows: []monitor.QueryActivity{row}}}
		q.QueryHistory = append(q.QueryHistory, monitor.JVMReport{At: int64(i + 1), Nodes: []monitor.JVMReading{n}})
	}
	var got monitor.QueryRecurrence
	body := post(t, app, constants.RecurringQueriesMetric, q, http.StatusOK)
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Rows) != 1 || got.Rows[0].Requests != 2 || got.HighSamples != 2 {
		t.Fatal(got, err)
	}
	q.GroupBy = constants.QueryPattern
	q.QueryHistory[1].Nodes[0].Queries.Rows[0].Fingerprint = "other"
	body = post(t, app, constants.RecurringQueriesMetric, q, http.StatusOK)
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.Rows) != 1 || got.Rows[0].Fingerprint != "shape" || len(got.Rows[0].Variants) != 2 || got.GroupBy != q.GroupBy {
		t.Fatal(got, err)
	}
	q.GroupBy = "unsupported"
	post(t, app, constants.RecurringQueriesMetric, q, http.StatusBadRequest)
	q.GroupBy = constants.QueryExact
	minCPU = 101
	post(t, app, constants.RecurringQueriesMetric, q, http.StatusBadRequest)
	minCPU = 80
	q.QueryHistory[1].At = q.QueryHistory[0].At
	post(t, app, constants.RecurringQueriesMetric, q, http.StatusBadRequest)
	q.QueryHistory = make(monitor.JVMHistory, constants.JVMHistoryLimit+1)
	post(t, app, constants.RecurringQueriesMetric, q, http.StatusBadRequest)
}

func TestCredentialFreeEndpointAndDocValues(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"https://user:secret@east.example:19200/es/?foo=bar#frag", "https://east.example:19200/es"},
		{"http://west.example:19201/", "http://west.example:19201"},
		{"not-a-url", ""},
		{"", ""},
	} {
		if got := credentialFreeEndpoint(tc.raw); got != tc.want {
			t.Errorf("credentialFreeEndpoint(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	es := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		switch r.URL.Path {
		case "/orders/_mapping", "/prefix-a/orders/_mapping":
			_, _ = io.WriteString(w, `{"orders":{"mappings":{"_source":{"enabled":false},"properties":{"status":{"type":"keyword"}}}}}`)
		case "/orders/_search", "/prefix-a/orders/_search":
			_, _ = io.WriteString(w, `{"hits":{"total":{"value":1},"hits":[{"_id":"1","fields":{"status":["ok"]}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer es.Close()

	c1 := SavedCluster("east", config.ConnectionConfig{Host: es.URL + "/prefix-a/", Username: "private-a", Password: "private-password-a", Secure: true})
	c1.Host = strings.Replace(es.URL, "://", "://private-a:private-password-a@", 1) + "/prefix-a/?q=1#frag"
	c2 := SavedCluster("west", config.ConnectionConfig{Host: es.URL})
	app := Handler([]Cluster{c1, c2}, time.Second, constants.WebHost, Access{})

	for _, tc := range []struct {
		cluster int
		want    string
	}{
		{0, es.URL + "/prefix-a"},
		{1, es.URL},
	} {
		raw := post(t, app, docValues, toolRequest{Cluster: tc.cluster, Index: "orders", Size: 5}, http.StatusOK)
		var got struct {
			Endpoint string `json:"endpoint"`
			Index    string `json:"index"`
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		if got.Endpoint != tc.want {
			t.Errorf("cluster %d endpoint = %q, want %q", tc.cluster, got.Endpoint, tc.want)
		}
		if got.Index != "orders" {
			t.Errorf("cluster %d index = %q, want orders", tc.cluster, got.Index)
		}
	}
}
