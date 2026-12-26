package services

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mertbahardogan/escope/internal/interfaces"
)

const (
	defaultDocValueSampleSize = 10
	maxDocValueSampleSize     = 50
	defaultAutoDocValueFields = 12
)

var nonDocValueTypes = map[string]bool{
	"text":               true,
	"match_only_text":    true,
	"search_as_you_type": true,
	"dense_vector":       true,
	"nested":             true,
	"object":             true,
	"binary":             true,
	"annotated-text":     true,
	"completion":         true,
	"percolator":         true,
	"rank_feature":       true,
	"rank_features":      true,
	"token_count":        true,
	"shape":              true,
	"geo_shape":          true,
}

type DocValueField struct {
	Path      string `json:"path"`
	Type      string `json:"type"`
	DocValues bool   `json:"doc_values"`
	Nested    bool   `json:"nested,omitempty"`
}

type DocValueRecord struct {
	ID     string         `json:"id"`
	Fields map[string]any `json:"fields"`
}

type DocValueSample struct {
	Index           string           `json:"index"`
	SourceEnabled   bool             `json:"source_enabled"`
	TotalHits       int64            `json:"total_hits"`
	AvailableFields []DocValueField  `json:"available_fields"`
	SelectedFields  []string         `json:"selected_fields"`
	Documents       []DocValueRecord `json:"documents"`
	Query           string           `json:"query"`
}

func InspectDocValues(ctx context.Context, client interfaces.ElasticClient, indexName string, requestedFields []string, size int) (*DocValueSample, error) {
	if size <= 0 {
		size = defaultDocValueSampleSize
	}
	if size > maxDocValueSampleSize {
		size = maxDocValueSampleSize
	}

	rawMapping, err := client.GetIndexMapping(ctx, indexName)
	if err != nil {
		return nil, fmt.Errorf("mapping request failed: %w", err)
	}

	sourceEnabled, available := parseDocValueMapping(rawMapping)
	selected := cleanFieldList(requestedFields)
	if len(selected) == 0 {
		for _, f := range available {
			if f.DocValues {
				selected = append(selected, f.Path)
				if len(selected) >= defaultAutoDocValueFields {
					break
				}
			}
		}
	}

	queryMap := map[string]any{
		"size":    size,
		"_source": false,
		"query":   map[string]any{"match_all": map[string]any{}},
	}
	if len(selected) > 0 {
		queryMap["docvalue_fields"] = selected
	}
	body, err := json.MarshalIndent(queryMap, "", "  ")
	if err != nil {
		return nil, err
	}

	sample := &DocValueSample{
		Index:           indexName,
		SourceEnabled:   sourceEnabled,
		AvailableFields: available,
		SelectedFields:  selected,
		Documents:       []DocValueRecord{},
		Query:           string(body),
	}

	compactBody, err := json.Marshal(queryMap)
	if err != nil {
		return nil, err
	}
	resp, err := client.SearchWithBody(ctx, indexName, compactBody)
	if err != nil {
		return nil, fmt.Errorf("docvalue search failed: %w", err)
	}

	hitsObj, _ := resp["hits"].(map[string]any)
	sample.TotalHits = parseTotalHits(hitsObj["total"])
	if rawHits, ok := hitsObj["hits"].([]any); ok {
		for _, item := range rawHits {
			hit, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rec := DocValueRecord{
				ID:     fmt.Sprint(hit["_id"]),
				Fields: map[string]any{},
			}
			if fieldsMap, ok := hit["fields"].(map[string]any); ok {
				rec.Fields = fieldsMap
			}
			sample.Documents = append(sample.Documents, rec)
		}
	}
	return sample, nil
}

func cleanFieldList(fields []string) []string {
	seen := make(map[string]bool, len(fields))
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func parseTotalHits(total any) int64 {
	switch v := total.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case map[string]any:
		if n, ok := v["value"].(float64); ok {
			return int64(n)
		}
	}
	return 0
}

func parseDocValueMapping(raw map[string]any) (bool, []DocValueField) {
	sourceEnabled := true
	seen := make(map[string]DocValueField)

	for _, entry := range raw {
		idxMap, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		mappings, ok := idxMap["mappings"].(map[string]any)
		if !ok {
			continue
		}
		if src, ok := mappings["_source"].(map[string]any); ok {
			if enabled, ok := src["enabled"].(bool); ok && !enabled {
				sourceEnabled = false
			}
		}
		if props, ok := mappings["properties"].(map[string]any); ok {
			walkDocValueProps("", props, false, seen)
		}
	}

	fields := make([]DocValueField, 0, len(seen))
	for _, f := range seen {
		fields = append(fields, f)
	}
	sort.Slice(fields, func(i, j int) bool {
		if fields[i].DocValues != fields[j].DocValues {
			return fields[i].DocValues
		}
		return fields[i].Path < fields[j].Path
	})
	return sourceEnabled, fields
}

func walkDocValueProps(prefix string, props map[string]any, inNested bool, out map[string]DocValueField) {
	for name, rawProp := range props {
		prop, ok := rawProp.(map[string]any)
		if !ok {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		fieldType, _ := prop["type"].(string)
		childNested := inNested || fieldType == "nested"
		if subProps, ok := prop["properties"].(map[string]any); ok && len(subProps) > 0 {
			walkDocValueProps(path, subProps, childNested, out)
		} else if fieldType != "" {
			dv := !childNested && !nonDocValueTypes[fieldType]
			if !childNested {
				if explicit, ok := prop["doc_values"].(bool); ok {
					dv = explicit
				}
			}
			existing, exists := out[path]
			if !exists || (dv && !existing.DocValues) {
				out[path] = DocValueField{
					Path:      path,
					Type:      fieldType,
					DocValues: dv,
					Nested:    childNested,
				}
			}
		}
		if multi, ok := prop["fields"].(map[string]any); ok && len(multi) > 0 {
			walkDocValueProps(path, multi, childNested, out)
		}
	}
}
