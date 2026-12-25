package monitor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/util"
)

func taskText(value string) string {
	var text strings.Builder
	for _, r := range value {
		if text.Len() >= constants.TaskSummaryLimit {
			text.WriteRune('…')
			break
		}
		if unicode.IsPrint(r) {
			text.WriteRune(r)
		}
	}
	return strings.TrimSpace(text.String())
}

func taskLabel(value string) string {
	words := []rune(strings.ReplaceAll(value, "_", " "))
	if len(words) > 0 {
		words[0] = unicode.ToUpper(words[0])
	}
	return string(words)
}

type queryParts []string

func (p *queryParts) add(label, field string) {
	if label == "" || len(*p) >= constants.TaskMaxClauses {
		return
	}
	if field != "" {
		label += " · " + field
	}
	*p = append(*p, label)
}

func (p *queryParts) clauses(raw any, depth int) {
	if depth >= constants.TaskMaxDepth || len(*p) >= constants.TaskMaxClauses {
		return
	}
	if list, ok := raw.([]any); ok {
		for _, item := range list {
			p.clauses(item, depth+1)
		}
		return
	}
	clause, _ := raw.(map[string]any)
	for _, kind := range slices.Sorted(maps.Keys(clause)) {
		body := object(clause, kind)
		label := taskLabel(kind)
		var field string
		switch kind {
		case constants.QueryBool:
			for _, key := range []string{constants.QueryMust, constants.QueryFilter, constants.QueryShould, constants.QueryMustNot} {
				p.clauses(body[key], depth+1)
			}
			continue
		case constants.QueryKNN, constants.QueryExists:
			field = util.GetStringField(body, constants.AnalyzeField)
			if kind == constants.QueryKNN {
				label = "kNN"
			}
		case constants.QueryScriptScore, constants.QueryFunctionScore, constants.QueryConstantScore:
			p.add(label, "")
			p.clauses(body[constants.QueryField], depth+1)
			p.clauses(body[constants.QueryFilter], depth+1)
			continue
		case constants.QueryMultiMatch, constants.QueryCombinedFields, constants.QueryString, constants.QuerySimpleString:
			var names []string
			fields, _ := body[constants.TermVectorFields].([]any)
			for _, item := range fields {
				if name, ok := item.(string); ok {
					names = append(names, name)
				}
			}
			field = strings.Join(names, ", ")
		case constants.QueryNested:
			p.add(label, util.GetStringField(body, constants.PathField))
			p.clauses(body[constants.QueryField], depth+1)
			continue
		case constants.QueryMatchAll, constants.QueryScript:
		default:
			for _, key := range slices.Sorted(maps.Keys(body)) {
				if key != constants.QueryBoost && key != constants.QueryName && key != constants.QueryValue && key != constants.QueryField {
					field = key
					break
				}
			}
		}
		p.add(label, field)
	}
}

func (p *queryParts) aggregations(source map[string]any, depth int) {
	if depth >= constants.TaskMaxDepth || len(*p) >= constants.TaskMaxClauses {
		return
	}
	for _, key := range []string{constants.QueryAggregations, constants.QueryAggs} {
		aggs := object(source, key)
		for _, name := range slices.Sorted(maps.Keys(aggs)) {
			agg := object(aggs, name)
			for _, kind := range slices.Sorted(maps.Keys(agg)) {
				if kind != constants.QueryAggregations && kind != constants.QueryAggs && kind != constants.QueryMeta {
					p.add(taskLabel(kind)+" aggregation", util.GetStringField(object(agg, kind), constants.AnalyzeField))
				}
			}
			p.aggregations(agg, depth+1)
		}
	}
}

func queryFingerprint(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:constants.TaskFingerprintBytes])
}

func describeQuery(description string) QueryActivity {
	_, source, found := strings.Cut(description, constants.TaskSourcePrefix)
	if !found {
		return QueryActivity{}
	}
	decoder := json.NewDecoder(strings.NewReader(source))
	var body map[string]any
	if decoder.Decode(&body) != nil || body == nil {
		return QueryActivity{}
	}
	q := QueryActivity{Fingerprint: queryFingerprint([]byte(source[:decoder.InputOffset()]))}
	q.Pattern, q.PatternSummary = describePattern(body)
	var parts queryParts
	parts.clauses(body[constants.QueryField], 0)
	parts.clauses(body[constants.QueryPostFilter], 0)
	parts.clauses(body[constants.QueryRetriever], 0)
	if knn, ok := body[constants.QueryKNN]; ok {
		if list, ok := knn.([]any); ok {
			for _, v := range list {
				parts.clauses(map[string]any{constants.QueryKNN: v}, 0)
			}
		} else {
			parts.clauses(map[string]any{constants.QueryKNN: knn}, 0)
		}
	}
	parts.aggregations(body, 0)
	if len(parts) == 0 {
		if body[constants.QueryField] == nil && body[constants.QueryKNN] == nil {
			parts.add("Match all", "")
		} else {
			parts.add(constants.TaskSearch, "")
		}
	}
	if sort, ok := body[constants.QuerySort].([]any); ok {
		for _, raw := range sort {
			switch item := raw.(type) {
			case string:
				parts.add("Sort", item)
			case map[string]any:
				for _, field := range slices.Sorted(maps.Keys(item)) {
					parts.add("Sort", field)
				}
			}
		}
	}
	if size, ok := body[constants.QuerySize].(float64); ok {
		parts.add(fmt.Sprintf("Size %.0f", size), "")
	}
	q.Summary = taskText(strings.Join(parts, constants.TaskClauseSeparator))
	if q.PatternSummary == q.Summary {
		q.PatternSummary = ""
	}
	return q
}
