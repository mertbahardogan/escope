package monitor

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/util"
)

type patternPart struct {
	Op       string
	Fields   []string
	Children queryPattern
}

type queryPattern []patternPart

type patternBuilder struct {
	incomplete bool
}

func compareParts(a, b patternPart) int {
	if order := strings.Compare(a.Op, b.Op); order != 0 {
		return order
	}
	if order := slices.Compare(a.Fields, b.Fields); order != 0 {
		return order
	}
	return slices.CompareFunc(a.Children, b.Children, compareParts)
}

func (p queryPattern) normalized() queryPattern {
	slices.SortFunc(p, compareParts)
	return p
}

func (p queryPattern) describe(parts *queryParts) {
	for _, part := range p {
		label := taskLabel(part.Op)
		switch part.Op {
		case constants.QueryKNN:
			label = "kNN"
		case constants.QuerySort:
			label = "Sort"
		case constants.QueryMust:
			label = ""
		}
		parts.add(label, strings.Join(part.Fields, ", "))
		part.Children.describe(parts)
	}
}

func patternFields(kind string, body map[string]any) []string {
	var fields []string
	switch kind {
	case constants.QueryNested:
		fields = append(fields, util.GetStringField(body, constants.PathField))
	case constants.QueryKNN, constants.QueryExists:
		fields = append(fields, util.GetStringField(body, constants.AnalyzeField))
	case constants.QueryMultiMatch, constants.QueryCombinedFields, constants.QueryString, constants.QuerySimpleString:
		list, _ := body[constants.TermVectorFields].([]any)
		for _, item := range list {
			if name, ok := item.(string); ok {
				fields = append(fields, name)
			}
		}
		if field := util.GetStringField(body, constants.QueryDefaultField); field != "" {
			fields = append(fields, field)
		}
	case constants.QueryStandard, constants.QueryScript, constants.QueryConstantScore, constants.QueryFunctionScore, constants.QueryScriptScore, constants.QueryDisMax:
	default:
		for name := range body {
			if name != constants.QueryBoost && name != constants.QueryName && name != constants.QueryFilter {
				fields = append(fields, name)
			}
		}
	}
	slices.Sort(fields)
	return fields
}

func (builder *patternBuilder) clauses(raw any, depth int) queryPattern {
	if raw == nil {
		return nil
	}
	if depth > constants.TaskMaxDepth {
		builder.incomplete = true
		return nil
	}
	var parts queryPattern
	if list, ok := raw.([]any); ok {
		for _, child := range list {
			parts = append(parts, builder.clauses(child, depth+1)...)
		}
		return parts.normalized()
	}
	clause, _ := raw.(map[string]any)
	for kind := range clause {
		body := object(clause, kind)
		switch kind {
		case constants.QueryMatchAll, constants.QueryFilter, constants.QueryPostFilter:
			continue
		case constants.QueryBool:
			must := builder.clauses(body[constants.QueryMust], depth+1)
			should := builder.clauses(body[constants.QueryShould], depth+1)
			if len(should) == 0 && len(must) <= 1 {
				parts = append(parts, must...)
				continue
			}
			if len(must) > 0 {
				parts = append(parts, patternPart{Op: constants.QueryMust, Children: must})
			}
			if len(should) > 0 {
				parts = append(parts, patternPart{Op: constants.QueryShould, Children: should})
			}
		default:
			part := patternPart{Op: kind, Fields: patternFields(kind, body)}
			switch kind {
			case constants.QueryNested, constants.QueryStandard, constants.QueryFunctionScore, constants.QueryScriptScore:
				part.Children = builder.clauses(body[constants.QueryField], depth+1)
			case constants.QueryDisMax:
				part.Children = builder.clauses(body[constants.TaskQueriesFlag], depth+1)
			}
			parts = append(parts, part)
		}
	}
	return parts.normalized()
}

func (builder *patternBuilder) aggregations(source map[string]any, depth int) queryPattern {
	if depth > constants.TaskMaxDepth {
		builder.incomplete = true
		return nil
	}
	var parts queryPattern
	for _, key := range []string{constants.QueryAggregations, constants.QueryAggs} {
		for _, raw := range object(source, key) {
			agg, _ := raw.(map[string]any)
			for kind := range agg {
				if kind == constants.QueryAggs || kind == constants.QueryAggregations || kind == constants.QueryMeta {
					continue
				}
				options := object(agg, kind)
				field := util.GetStringField(options, constants.AnalyzeField)
				if kind == constants.QueryNested {
					field = util.GetStringField(options, constants.PathField)
				}
				parts = append(parts, patternPart{Op: kind + " aggregation", Fields: []string{field}, Children: builder.aggregations(agg, depth+1)})
			}
		}
	}
	return parts.normalized()
}

func (builder *patternBuilder) sortFields(raw any, depth int) queryPattern {
	var parts queryPattern
	if list, ok := raw.([]any); ok {
		if depth > 0 {
			builder.incomplete = true
			return nil
		}
		for _, item := range list {
			parts = append(parts, builder.sortFields(item, depth+1)...)
		}
		return parts
	}
	if field, ok := raw.(string); ok {
		raw = map[string]any{field: nil}
	}
	fields, _ := raw.(map[string]any)
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		order, _ := fields[field].(string)
		if order == "" {
			order = util.GetStringField(object(fields, field), constants.QueryOrder)
		}
		if order == "" && field == constants.QueryScore {
			order = constants.QueryDesc
		}
		if order != constants.QueryDesc {
			order = constants.QueryAsc
		}
		parts = append(parts, patternPart{Op: constants.QuerySort, Fields: []string{field + " " + order}})
	}
	return parts
}

func describePattern(body map[string]any) (string, string) {
	var builder patternBuilder
	parts := builder.clauses(body[constants.QueryField], 0)
	parts = append(parts, builder.clauses(body[constants.QueryRetriever], 0)...)
	if knn, ok := body[constants.QueryKNN]; ok {
		list, ok := knn.([]any)
		if !ok {
			list = []any{knn}
		}
		for _, item := range list {
			part, _ := item.(map[string]any)
			parts = append(parts, patternPart{Op: constants.QueryKNN, Fields: patternFields(constants.QueryKNN, part)})
		}
	}
	parts = append(parts, builder.aggregations(body, 0)...)
	parts = append(parts, builder.sortFields(body[constants.QuerySort], 0)...)
	if builder.incomplete {
		return "", ""
	}
	if len(parts) == 0 {
		parts = queryPattern{{Op: constants.SearchField}}
	}
	data, _ := json.Marshal(parts)
	var summary queryParts
	parts.describe(&summary)
	return queryFingerprint(append([]byte(constants.QueryPatternVersion), data...)), taskText(strings.Join(summary, constants.TaskClauseSeparator))
}
