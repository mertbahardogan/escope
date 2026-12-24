package monitor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func patternSample(body string) QueryActivity {
	return describeQuery("indices[orders-*], source[" + body + "]")
}

func TestPatternsIgnoreSearchValuesFiltersAndDateBounds(t *testing.T) {
	a := patternSample(`{"query":{"bool":{"must":[{"match":{"title":"private-a"}}],"filter":[{"range":{"ts":{"gte":"now-1d"}}},{"term":{"owner":"red"}}]}},"aggs":{"top":{"terms":{"field":"brand"}}},"sort":[{"price":"desc"}]}`)
	b := patternSample(`{"sort":[{"price":{"order":"desc"}}],"query":{"bool":{"filter":{"terms":{"status":["active","new"]}},"must":{"match":{"title":{"query":"private-b"}}}}},"aggregations":{"another":{"terms":{"field":"brand"}}},"post_filter":{"term":{"region":"private-c"}}}`)
	c := patternSample(`{"query":{"match":{"title":"coffee"}},"aggs":{"brands":{"terms":{"field":"brand"}}},"sort":[{"price":"desc"}]}`)
	if a.Fingerprint == b.Fingerprint || a.Pattern == "" || a.Pattern != b.Pattern || b.Pattern != c.Pattern {
		t.Fatal(a, b, c)
	}
	if a.PatternSummary != "Match · title  /  Terms aggregation · brand  /  Sort · price desc" {
		t.Fatal(a.PatternSummary)
	}
	d := patternSample(`{"query":{"range":{"@timestamp":{"gt":"now-4h"}}}}`)
	e := patternSample(`{"query":{"range":{"@timestamp":{"gte":"2026","lt":"now"}}}}`)
	if d.Pattern == "" || d.Pattern != e.Pattern {
		t.Fatal(d, e)
	}
	data, _ := json.Marshal([]QueryActivity{a, b, c, d, e})
	for _, private := range []string{"private-", "now-", "active", "coffee", "2026"} {
		if strings.Contains(string(data), private) {
			t.Fatal("query values must not be retained")
		}
	}
}

func TestPatternsKeepFieldsOperationsAndNesting(t *testing.T) {
	seen := make(map[string]bool)
	for _, s := range []string{
		`{"query":{"match":{"title":"a"}}}`,
		`{"query":{"match":{"name":"a"}}}`,
		`{"query":{"term":{"title":{"value":"a"}}}}`,
		`{"query":{"nested":{"path":"items","query":{"match":{"title":"a"}}}}}`,
		`{"aggs":{"top":{"terms":{"field":"brand"}}}}`,
		`{"aggs":{"top":{"terms":{"field":"region"}}}}`,
		`{"aggs":{"top":{"terms":{"field":"brand"},"aggs":{"counts":{"avg":{"field":"amount"}}}}}}`,
		`{"aggs":{"top":{"terms":{"field":"brand"}},"counts":{"avg":{"field":"amount"}}}}`,
		`{"sort":[{"value":"desc"}]}`, `{"sort":[{"value":"asc"}]}`,
		`{"knn":{"field":"v1","query_vector":[1,2]}}`, `{"knn":[{"field":"v2","query_vector":[1,2]}]}`,
	} {
		q := patternSample(s)
		if seen[q.Pattern] || q.Pattern == "" {
			t.Fatal(s, q)
		}
		seen[q.Pattern] = true
	}
}

func TestPatternVariantsCrossNodesWithoutInflatingCounts(t *testing.T) {
	a := patternSample(`{"query":{"match":{"title":"one"}}}`)
	b := patternSample(`{"query":{"match":{"title":"two"}}}`)
	a.ID, b.ID = "e:1", "e:2"
	a.Shards, b.Shards = 1, 1
	a.Indices, b.Indices = []string{"orders-01"}, []string{"orders-02"}
	legacy := QueryActivity{ID: "e:3", Summary: a.Summary, Fingerprint: "legacy"}
	cpu := 85.0
	node := func(id string, rows ...QueryActivity) JVMReading {
		return JVMReading{Node: id, NodeID: id, CPU: &cpu, Queries: &QuerySnapshot{Rows: rows, Total: len(rows)}}
	}
	old := JVMHistory{{At: 1, Nodes: []JVMReading{node("a", legacy)}}}
	if r := old.GroupQueries(constants.HighCPUThreshold, constants.QueryPattern); r.CapturedSamples != 0 || r.MissingPatterns != 1 {
		t.Fatal(r)
	}
	h := JVMHistory{{At: 1, Nodes: []JVMReading{node("a", a), node("b", a, legacy)}}, {At: 2, Nodes: []JVMReading{node("b", b)}}}
	if exact := h.RecurringQueries(constants.HighCPUThreshold); len(exact.Rows) != 0 {
		t.Fatal(exact)
	}
	report := h.GroupQueries(constants.HighCPUThreshold, constants.QueryPattern)
	if report.MissingPatterns != 1 || len(report.Rows) != 1 {
		t.Fatal(report)
	}
	r := report.Rows[0]
	if r.Fingerprint != a.Pattern || r.Samples != 2 || r.Requests != 2 || len(r.Nodes) != 2 || len(r.Variants) != 2 || !slices.Contains(r.Variants, b.Fingerprint) || len(r.Indices) != 2 {
		t.Fatal(r)
	}
}

func TestPatternsHandleOrderAndDepth(t *testing.T) {
	a := patternSample(`{"query":{"bool":{"must":[{"match":{"title":"hello"}},{"match":{"body":"world"}}]}},"sort":["_score"]}`)
	b := patternSample(`{"query":{"bool":{"must":[{"match":{"body":"changed"}},{"match":{"title":"new"}}]}},"sort":[{"_score":"desc"}]}`)
	if a.Pattern == "" || a.Pattern != b.Pattern {
		t.Fatal(a, b)
	}
	deep := `{"match":{"title":"text"}}`
	for range constants.TaskMaxDepth + 1 {
		deep = `{"nested":{"path":"path","query":` + deep + `}}`
	}
	q := patternSample(`{"query":` + deep + `}`)
	if q.Fingerprint == "" || q.Pattern != "" {
		t.Fatal(q)
	}
}
