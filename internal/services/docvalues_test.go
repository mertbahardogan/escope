package services

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/elastic/go-elasticsearch/v8"
)

type fakeDocValueClient struct {
	mapping map[string]any
	search  map[string]any
	body    []byte
}

func (f *fakeDocValueClient) GetClusterHealth(context.Context) (map[string]any, error) { return nil, nil }
func (f *fakeDocValueClient) GetClusterStats(context.Context) (map[string]any, error)  { return nil, nil }
func (f *fakeDocValueClient) GetNodes(context.Context) (map[string]any, error)         { return nil, nil }
func (f *fakeDocValueClient) GetNodesInfo(context.Context) (map[string]any, error)     { return nil, nil }
func (f *fakeDocValueClient) GetNodesStats(context.Context) (map[string]any, error)    { return nil, nil }
func (f *fakeDocValueClient) GetIndices(context.Context) (map[string]any, error)       { return nil, nil }
func (f *fakeDocValueClient) GetIndicesWithSort(context.Context, string, string) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetIndexStats(context.Context, string) (map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetShards(context.Context) (map[string]any, error) { return nil, nil }
func (f *fakeDocValueClient) GetShardsWithSort(context.Context, string, string) ([]map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetLuceneStats(context.Context) (map[string]any, error) { return nil, nil }
func (f *fakeDocValueClient) GetSegments(context.Context) (map[string]any, error)    { return nil, nil }
func (f *fakeDocValueClient) GetTermvectors(context.Context, string, string, []string) (map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetAnalyze(context.Context, string, string, string, string) (map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetDiskUsage(context.Context, string) (map[string]json.RawMessage, error) {
	return nil, nil
}
func (f *fakeDocValueClient) GetIndexMapping(context.Context, string) (map[string]any, error) {
	return f.mapping, nil
}
func (f *fakeDocValueClient) GetIndexSettings(context.Context, string) (map[string]any, error) {
	return nil, nil
}
func (f *fakeDocValueClient) CountWithBody(context.Context, string, []byte) (int64, error) {
	return 0, nil
}
func (f *fakeDocValueClient) SearchWithBody(_ context.Context, _ string, body []byte) (map[string]any, error) {
	f.body = body
	return f.search, nil
}
func (f *fakeDocValueClient) Ping(context.Context) error        { return nil }
func (f *fakeDocValueClient) GetClient() *elasticsearch.Client { return nil }

func TestInspectDocValuesSourceDisabled(t *testing.T) {
	client := &fakeDocValueClient{
		mapping: map[string]any{
			"events_no_source": map[string]any{
				"mappings": map[string]any{
					"_source": map[string]any{"enabled": false},
					"properties": map[string]any{
						"status":  map[string]any{"type": "keyword"},
						"message": map[string]any{"type": "text"},
						"price":   map[string]any{"type": "double"},
					},
				},
			},
		},
		search: map[string]any{
			"hits": map[string]any{
				"total": map[string]any{"value": float64(2)},
				"hits": []any{
					map[string]any{
						"_id": "1",
						"fields": map[string]any{
							"status": []any{"ok"},
							"price":  []any{float64(19.5)},
						},
					},
				},
			},
		},
	}

	got, err := InspectDocValues(t.Context(), client, "events_no_source", nil, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.SourceEnabled {
		t.Fatal("expected source_enabled to be false")
	}
	if got.TotalHits != 2 || len(got.Documents) != 1 {
		t.Fatalf("unexpected hits: total=%d docs=%d", got.TotalHits, len(got.Documents))
	}
	if len(got.SelectedFields) != 2 || got.SelectedFields[0] != "price" || got.SelectedFields[1] != "status" {
		t.Fatalf("unexpected selected fields: %v", got.SelectedFields)
	}
	var req map[string]any
	if err := json.Unmarshal(client.body, &req); err != nil {
		t.Fatal(err)
	}
	if src, ok := req["_source"].(bool); !ok || src {
		t.Fatalf("expected _source:false in search body, got %s", string(client.body))
	}
}
