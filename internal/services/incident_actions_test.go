package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elastic/go-elasticsearch/v8"
)

type fakeSettingsClient struct {
	settings map[string]any
	es       *elasticsearch.Client
}

func (f *fakeSettingsClient) GetClusterHealth(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetClusterStats(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetNodes(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetNodesInfo(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetNodesStats(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetIndices(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetIndicesWithSort(context.Context, string, string) ([]map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetIndexStats(context.Context, string) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetShards(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetShardsWithSort(context.Context, string, string) ([]map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetLuceneStats(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetSegments(context.Context) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetTermvectors(context.Context, string, string, []string) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetAnalyze(context.Context, string, string, string, string) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetDiskUsage(context.Context, string) (map[string]json.RawMessage, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetIndexMapping(context.Context, string) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) GetIndexSettings(context.Context, string) (map[string]any, error) {
	return f.settings, nil
}

func (f *fakeSettingsClient) CountWithBody(context.Context, string, []byte) (int64, error) {
	return 0, nil
}

func (f *fakeSettingsClient) SearchWithBody(context.Context, string, []byte) (map[string]any, error) {
	return nil, nil
}

func (f *fakeSettingsClient) Ping(context.Context) error {
	return nil
}

func (f *fakeSettingsClient) GetClient() *elasticsearch.Client {
	return f.es
}

func TestValidateIncidentSetting(t *testing.T) {
	if v, err := ValidateIncidentSetting(SettingNumberOfReplicas, "0"); err != nil || v != 0 {
		t.Fatalf("got %v, %v", v, err)
	}
	if _, err := ValidateIncidentSetting(SettingNumberOfReplicas, "99"); err == nil {
		t.Fatal("expected error for replicas > 10")
	}
	if v, err := ValidateIncidentSetting(SettingRefreshInterval, "-1"); err != nil || v != "-1" {
		t.Fatalf("got %v, %v", v, err)
	}
	if _, err := ValidateIncidentSetting("index.blocks.write", "true"); err == nil {
		t.Fatal("expected error for removed blocks.write setting")
	}
	if _, err := ValidateIncidentSetting("index.unknown", "1"); err == nil {
		t.Fatal("expected error for unsupported setting")
	}
}

func TestGetIncidentSettingsAliasBackingIndices(t *testing.T) {
	client := &fakeSettingsClient{
		settings: map[string]any{
			"orders-a": map[string]any{
				"settings": map[string]any{
					"index": map[string]any{
						"number_of_replicas": "2",
						"refresh_interval":   "30s",
					},
				},
			},
			"orders-b": map[string]any{
				"settings": map[string]any{
					"index": map[string]any{
						"number_of_replicas": "0",
					},
				},
			},
		},
	}

	got, err := GetIncidentSettings(t.Context(), client, "orders")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.IsAlias || len(got.BackingIndices) != 2 {
		t.Fatalf("expected alias with 2 backing indices, got %+v", got)
	}
	if got.BackingIndices[0].Index != "orders-a" || got.BackingIndices[0].NumberOfReplicas != "2" || got.BackingIndices[0].RefreshInterval != "30s" {
		t.Fatalf("unexpected orders-a settings: %+v", got.BackingIndices[0])
	}
	if got.BackingIndices[1].Index != "orders-b" || got.BackingIndices[1].NumberOfReplicas != "0" || got.BackingIndices[1].RefreshInterval != "1s" {
		t.Fatalf("unexpected orders-b settings: %+v", got.BackingIndices[1])
	}
}

func TestApplyIncidentSettingAcknowledgmentAndExpectedSet(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		expected    []string
		wantAck     bool
		wantOutcome string
		wantErr     bool
	}{
		{name: "acknowledged", body: `{"acknowledged":true}`, expected: []string{"orders"}, wantAck: true, wantOutcome: "acknowledged"},
		{name: "negative", body: `{"acknowledged":false}`, expected: []string{"orders"}, wantAck: false, wantOutcome: "not_acknowledged"},
		{name: "empty", body: ``, expected: []string{"orders"}, wantAck: false, wantOutcome: "uncertain"},
		{name: "malformed", body: `{bad`, expected: []string{"orders"}, wantAck: false, wantOutcome: "uncertain"},
		{name: "missing field", body: `{}`, expected: []string{"orders"}, wantAck: false, wantOutcome: "uncertain"},
		{name: "changed backing set", body: `{"acknowledged":true}`, expected: []string{"other"}, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Elastic-Product", "Elasticsearch")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			es, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{srv.URL}})
			if err != nil {
				t.Fatal(err)
			}
			client := &fakeSettingsClient{
				es: es,
				settings: map[string]any{
					"orders": map[string]any{
						"settings": map[string]any{
							"index": map[string]any{"number_of_replicas": "1"},
						},
					},
				},
			}
			res, err := ApplyIncidentSetting(t.Context(), client, "orders", SettingNumberOfReplicas, "0", tc.expected)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "changed") {
					t.Fatalf("expected backing-set mismatch error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.Acknowledged != tc.wantAck || res.Outcome != tc.wantOutcome {
				t.Fatalf("got ack=%v outcome=%q, want ack=%v outcome=%q", res.Acknowledged, res.Outcome, tc.wantAck, tc.wantOutcome)
			}
		})
	}
}
