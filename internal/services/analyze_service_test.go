package services

import (
	"context"
	"testing"

	"github.com/mertbahardogan/escope/internal/interfaces"
)

type analysisSource struct {
	interfaces.ElasticClient
	mapping           map[string]any
	index, name, mode string
}

func (s *analysisSource) GetIndexMapping(context.Context, string) (map[string]any, error) {
	return s.mapping, nil
}

func (s *analysisSource) GetAnalyze(_ context.Context, index, name, text, mode string) (map[string]any, error) {
	s.index, s.name, s.mode = index, name, mode
	return map[string]any{}, nil
}

func TestSearchAnalysisFromMapping(t *testing.T) {
	source := &analysisSource{mapping: metricsJSON(t, `{"example-v1":{"mappings":{"properties":{"sku":{"type":"text","search_analyzer":"expanded_search"},"code":{"type":"keyword","normalizer":"folded"},"body":{"type":"text"}}}}}`)}
	service := NewAnalyzeService(source)
	for _, tc := range []struct{ field, mode, name string }{{"sku", "analyzer", "expanded_search"}, {"code", "normalizer", "folded"}, {"body", "field", "body"}} {
		_, err := service.AnalyzeText(t.Context(), "example", tc.field, "Laptop", "search")
		if err != nil || source.index != "example-v1" || source.name != tc.name || source.mode != tc.mode {
			t.Fatal(tc, err, source)
		}
	}
	source.mapping["example-v2"] = source.mapping["example-v1"]
	if _, err := service.AnalyzeText(t.Context(), "example", "sku", "Laptop", "search"); err == nil {
		t.Fatal("ambiguous alias")
	}
}
