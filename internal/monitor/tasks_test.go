package monitor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func taskSample(id, parent, action, desc string, ms int) map[string]string {
	node, _, _ := strings.Cut(id, ":")
	return map[string]string{"node": node, "task_id": id, "parent_task_id": parent, "action": action, "description": desc, "running_time_ns": strconv.Itoa(ms * 1000000), "start_time": "1500"}
}

func TestTaskShardsUseTheirOwnNodeAndNearestSearchRequest(t *testing.T) {
	const action = constants.TaskSearchAction
	const phase = action + "[phase/query]"
	const detail = `indices[orders-*,alias], search_type[QUERY_THEN_FETCH], source[{"query":{"bool":{"must":[{"match":{"title":{"query":"private ], source[ value"}}}],"filter":[{"range":{"price":{"gt":40}}}]}},"aggregations":{"b":{"terms":{"field":"brand"}}},"size":0}], routing[private]`
	c := parseTasks([]map[string]string{
		taskSample("samePrefix-A:1", "coord:1", phase, "shardId[[orders-003][1]]", 201),
		taskSample("samePrefix-B:1", "coord:1", phase, "shardId[[orders-004][0]]", 320),
		taskSample("samePrefix-A:2", "coord:1", phase, "shardId[[orders-001][1]]", 470),
		taskSample("samePrefix-A:3", "samePrefix-A:1", action+"[phase/fetch/id]", "", 95),
		taskSample("coord:1", "coord:5", action, detail, 590),
		taskSample("coord:2", "coord:5", action, `indices[reviews], source[{"query":{"term":{"field":"private"}}}]`, 310),
		taskSample("coord:5", "-", constants.TaskMultiSearchAction, "requests[2]: "+detail, 3000),
		taskSample("coord:6", "coord:1", phase, "shardId[[orders-002][0]]", 420),
		taskSample("samePrefix-A:4", "-", constants.TaskHealthAction, "id=health-node", 80000),
		taskSample("samePrefix-A:5", "-", constants.TaskBulkAction, "requests[42], indices[logs, events]", 20),
		taskSample("idle:6", "coord:7", constants.TaskListAction+"[n]", "", 23),
	}, 2000)
	if len(c.Nodes) != 4 || len(c.Nodes["idle"].Tasks) != 0 || c.Nodes["idle"].Queries.At != 2000 {
		t.Fatal(c.Nodes)
	}
	a, b := c.Nodes["samePrefix-A"], c.Nodes["samePrefix-B"]
	if len(a.Tasks) != 5 || a.Tasks[0].ID != "samePrefix-A:2" || a.Tasks[4].Kind != constants.TaskBackground || a.Tasks[0].Start != 1500 {
		t.Fatal(a.Tasks)
	}
	if a.Tasks[3].Label != "Bulk indexing · 42 requests" || !slices.Equal(a.Tasks[3].Indices, []string{"logs", "events"}) {
		t.Fatal(a.Tasks[3])
	}
	if a.Queries.Total != 1 || b.Queries.Total != 1 || c.Nodes["coord"].Queries.Total != 2 {
		t.Fatal(a.Queries, b.Queries, c.Nodes["coord"].Queries)
	}
	query := a.Queries.Rows[0]
	if query.ID != "coord:1" || query.RunningMS != 470 || query.Shards != 2 || !slices.Equal(query.Indices, []string{"orders-001", "orders-003"}) {
		t.Fatal(query)
	}
	if query.Fingerprint == "" || b.Queries.Rows[0].Fingerprint != query.Fingerprint || b.Queries.Rows[0].Indices[0] != "orders-004" || a.Tasks[2].Summary != query.Summary {
		t.Fatal(query, b.Queries, a.Tasks[2])
	}
	if got := c.Nodes["coord"].Queries.Rows[0]; got.Indices[0] != "orders-002" || got.Shards != 1 || got.RunningMS != 590 {
		t.Fatal(got)
	}
	for _, part := range []string{"Match · title", "Range · price", "Terms aggregation · brand", "Size 0"} {
		if !strings.Contains(query.Summary, part) {
			t.Fatal(query)
		}
	}
	encoded, _ := json.Marshal(c)
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "source[") {
		t.Fatal("sensitive search data in task snapshot")
	}
}

func TestMissingQueryParentAndBoundedHistory(t *testing.T) {
	phase := constants.TaskSearchAction + "[phase/query]"
	rows := []map[string]string{
		taskSample("a:1", "b:1", phase, "shardId[[catalog][2]]", 600),
		taskSample("a:2", "b:1", phase, "shardId[[catalog][3]]", 240),
		taskSample("b:2", "-", constants.TaskSearchAction, `indices[unrelated], source[{"query":{"match_all":{}}}]`, 900),
		taskSample("a:3", "a:3", phase, "", 15),
	}
	rows = slices.Grow(rows, constants.TaskMaxQueries)
	for i := range constants.TaskMaxQueries {
		rows = append(rows, taskSample(fmt.Sprintf("a:%d", i+10), "-", constants.TaskSearchAction, "indices[alias], source[truncated", i))
	}
	n := parseTasks(rows, 50).Nodes["a"]
	if n.Queries.Total != constants.TaskMaxQueries+2 || len(n.Queries.Rows) != constants.TaskMaxQueries || len(n.Tasks) != constants.TaskMaxQueries+3 {
		t.Fatal(n.Queries)
	}
	first := n.Queries.Rows[0]
	if first.Summary != constants.TaskMissingQuery || first.ID != "b:1" || first.Shards != 2 || first.Indices[0] != "catalog" || first.Fingerprint != "" {
		t.Fatal(first)
	}
}

func TestTaskQuerySummaryOmitsSearchValues(t *testing.T) {
	for _, tc := range []struct{ body, expect string }{
		{`{"knn":[{"field":"vector","query_vector":[0.5,0.7]}]}`, "kNN · vector"},
		{`{"query":{"script_score":{"query":{"match_all":{}},"script":{"source":"private"}}}}`, "Script score"},
		{`{"query":{"multi_match":{"query":"private","fields":["title","summary"]}}}`, "Multi match · title, summary"},
		{`{"query":{"nested":{"path":"variants","query":{"term":{"variants.color":"private"}}}},"sort":[{"price":"asc"}]}`, "Term · variants.color"},
	} {
		q := describeQuery("source[" + tc.body + "]")
		got, hash := q.Summary, q.Fingerprint
		if hash == "" || !strings.Contains(got, tc.expect) || strings.Contains(got, "private") || strings.Contains(got, "0.5") {
			t.Fatal(got, hash)
		}
	}
}
