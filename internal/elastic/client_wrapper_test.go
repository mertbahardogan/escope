package elastic

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestFailedResponsesAreNotMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		switch r.URL.Path {
		case "/error/_mapping":
			_, _ = w.Write([]byte(`{"error":{"mappings":{"properties":{}}}}`))
		case "/_cat/shards":
			http.Error(w, "Unavailable", http.StatusBadRequest)
		default:
			http.Error(w, `{"error":{"reason":"missing permission"},"status":403}`, http.StatusForbidden)
		}
	}))
	defer server.Close()
	client := NewClientWrapper(NewClient(server.URL, "", "", false))
	ctx := t.Context()
	if _, err := client.GetClusterHealth(ctx); err == nil || !strings.Contains(err.Error(), "missing permission") {
		t.Fatalf("health error: %v", err)
	}
	if _, err := client.GetShards(ctx); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("shard error: %v", err)
	}
	if err := client.Ping(ctx); err == nil {
		t.Fatal("failed ping was reported as successful")
	}
	if _, err := client.GetIndexMapping(ctx, "error"); err != nil {
		t.Fatalf("index named error: %v", err)
	}
}

func TestIndexAnalysisRequests(t *testing.T) {
	const index, field, text = "products-v1", "sku", "Café-\"Laptop\"\nAB"
	for _, tc := range []struct {
		mode, name, target string
	}{
		{constants.AnalyzeField, field, index},
		{constants.NormalizerField, "folded", index},
		{constants.AnalyzerField, "standard", ""},
		{constants.TokenizerField, "sku_parts", index},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				wantPath := "/_analyze"
				if tc.target != "" {
					wantPath = "/" + tc.target + wantPath
				}
				if r.URL.Path != wantPath {
					t.Errorf("analysis path %q, want %q", r.URL.Path, wantPath)
				}
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if !maps.Equal(body, map[string]string{tc.mode: tc.name, constants.AnalyzeTextField: text}) {
					t.Errorf("unexpected analysis request %v", body)
				}
				_, _ = w.Write([]byte(`{"tokens":[{"token":"cafe"}]}`))
			}))
			defer server.Close()
			client := NewClientWrapper(NewClient(server.URL, "", "", false))
			result, err := client.GetAnalyze(t.Context(), tc.target, tc.name, text, tc.mode)
			if err != nil || len(result) == 0 {
				t.Fatalf("analysis response %v, %v", result, err)
			}
		})
	}
}

func TestInvalidAnalysisFailsBeforeRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected analysis request to %s", r.URL)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	client := NewClientWrapper(NewClient(server.URL, "", "", false))
	for _, mode := range []string{constants.NormalizerField, constants.AnalyzeField, "unknown"} {
		if _, err := client.GetAnalyze(t.Context(), "", "name", "sample", mode); err == nil {
			t.Errorf("accepted invalid %q analysis without an index", mode)
		}
	}
}

func TestDiskUsageRunsExpensiveTasks(t *testing.T) {
	const index = "example-v1"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		if r.URL.Path != "/"+index+"/_disk_usage" || r.Method != http.MethodPost || r.URL.Query().Get("run_expensive_tasks") != "true" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"_shards":{"failed":0},"example-v1":{"store_size_in_bytes":100}}`))
	}))
	defer server.Close()
	client := NewClientWrapper(NewClient(server.URL, "", "", false))
	result, err := client.GetDiskUsage(t.Context(), index)
	if err != nil || result[index] == nil || result[constants.DiskUsageShardsField] == nil {
		t.Fatalf("disk usage response %s, %v", result, err)
	}
}

func TestIndexAliasesSortAfterJoiningCatResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		switch r.URL.Path {
		case "/_cat/indices":
			if sort := r.URL.Query().Get("s"); sort != constants.IndexField {
				t.Errorf("unexpected server sort %q", sort)
			}
			_, _ = w.Write([]byte(`[{"index":"a"},{"index":"b"},{"index":"c"}]`))
		case "/_cat/aliases":
			_, _ = w.Write([]byte(`[{"index":"a","alias":"logs"},{"index":"c","alias":"events"},{"index":"a","alias":"all"}]`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := NewClientWrapper(NewClient(server.URL, "", "", false))
	for order, want := range map[string][]string{
		"asc":  {constants.DashString, "events", "logs,all"},
		"desc": {"logs,all", "events", constants.DashString},
	} {
		rows, err := client.GetIndicesWithSort(t.Context(), constants.AliasField, order)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(rows))
		for i, row := range rows {
			got[i], _ = row[constants.AliasField].(string)
		}
		if !slices.Equal(got, want) {
			t.Errorf("aliases sorted %s: got %v, want %v", order, got, want)
		}
	}
}
