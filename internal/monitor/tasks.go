package monitor

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
)

type ActiveTask struct {
	Pattern, PatternSummary string `json:"-"`
	ID, Parent, Kind, Label string
	RequestID               string `json:",omitempty"`
	Start                   int64
	RunningMS               float64
	Indices                 []string `json:",omitempty"`
	Shard                   string   `json:",omitempty"`
	Summary                 string   `json:",omitempty"`
	Fingerprint             string   `json:",omitempty"`
}

type QueryActivity struct {
	Pattern        string `json:",omitempty"`
	PatternSummary string `json:",omitempty"`
	ID, Summary    string
	Fingerprint    string `json:",omitempty"`
	Indices        []string
	Shards         int
	RunningMS      float64
}

type QuerySnapshot struct {
	At    int64
	Total int
	Rows  []QueryActivity `json:",omitempty"`
}

type NodeTasks struct {
	Name    string
	Tasks   []*ActiveTask
	Queries QuerySnapshot
}

type TaskCapture struct {
	At    int64
	Nodes map[string]*NodeTasks
}

func LoadTasks(ctx context.Context, client *elasticsearch.Client) (*TaskCapture, error) {
	if client == nil {
		return nil, errors.New(constants.TasksUnavailable)
	}
	rows, err := elastic.DetailedTasks(ctx, client)
	if err != nil {
		return nil, errors.New(constants.TasksUnavailable)
	}
	return parseTasks(rows, time.Now().UnixMilli()), nil
}

func taskKind(action, kind string) (string, string) {
	base, phase, _ := strings.Cut(action, "[")
	switch base {
	case constants.TaskSearchAction:
		switch {
		case strings.HasPrefix(phase, constants.TaskQueryPhase):
			return constants.TaskSearch, "Shard query"
		case strings.HasPrefix(phase, constants.TaskFetchPhase):
			return constants.TaskSearch, "Fetch results"
		case phase != "":
			return constants.TaskSearch, taskLabel(strings.TrimRight(strings.ReplaceAll(phase, "/", " "), "]"))
		default:
			return constants.TaskSearch, "Coordinate search"
		}
	case constants.TaskNodeStats:
		return constants.TaskBackground, "Node statistics"
	case constants.TaskNodeInfo:
		return constants.TaskBackground, "Node information"
	case constants.TaskIndexStats:
		return constants.TaskBackground, "Index statistics"
	case constants.TaskMultiSearchAction:
		return constants.TaskOther, "Multi-search"
	case constants.TaskQueryAction:
		return constants.TaskSearch, "ES|QL"
	case constants.TaskReindexAction:
		return constants.TaskWrite, "Reindex"
	case constants.TaskBulkAction:
		return constants.TaskWrite, "Bulk indexing"
	}
	if action == constants.TaskHealthAction {
		return constants.TaskBackground, "Health monitor"
	}
	label := taskLabel(base[strings.LastIndexAny(base, "/:")+1:])
	switch {
	case kind == constants.TaskPersistent || strings.Contains(action, constants.TaskMonitor):
		return constants.TaskBackground, label
	case strings.HasPrefix(action, constants.TaskWritePrefix):
		return constants.TaskWrite, label
	default:
		return constants.TaskOther, label
	}
}

func taskTargets(description string) ([]string, string) {
	prefix, _, _ := strings.Cut(description, constants.TaskSourcePrefix)
	if _, tail, ok := strings.Cut(prefix, constants.TaskShardPrefix); ok {
		index, tail, ok := strings.Cut(tail, "][")
		if shard, _, end := strings.Cut(tail, "]]"); ok && end && index != "" {
			return []string{taskText(index)}, taskText(shard)
		}
	}
	for _, key := range []string{constants.IndicesField, constants.IndexField} {
		if _, tail, ok := strings.Cut(prefix, key+"["); ok {
			if names, _, ok := strings.Cut(tail, "]"); ok {
				if names == "" && key == constants.IndicesField {
					return []string{constants.TaskAllIndices}, ""
				}
				var indices []string
				for _, name := range strings.Split(names, ",") {
					if name = taskText(name); name != "" {
						indices = append(indices, name)
					}
				}
				return indices, ""
			}
		}
	}
	return nil, ""
}

func parseTasks(rows []map[string]string, at int64) *TaskCapture {
	out := &TaskCapture{At: at, Nodes: make(map[string]*NodeTasks)}
	byID := make(map[string]*ActiveTask)
	for _, row := range rows {
		id := row[constants.TaskIDField]
		nodeID, _, ok := strings.Cut(id, ":")
		if !ok || nodeID == "" || byID[id] != nil {
			continue
		}
		node := out.Nodes[nodeID]
		if node == nil {
			node = &NodeTasks{Name: taskText(row[constants.ShardRowNodeField]), Tasks: []*ActiveTask{}, Queries: QuerySnapshot{At: at}}
			out.Nodes[nodeID] = node
		}
		action := row[constants.ActionField]
		if strings.HasPrefix(action, constants.TaskListAction) {
			continue
		}
		t := &ActiveTask{ID: id, Parent: row[constants.ParentTaskIDField], RunningMS: constants.TaskUnknownTime}
		t.Start, _ = strconv.ParseInt(row[constants.StartTimeField], 10, 64)
		if ns, err := strconv.ParseInt(row[constants.RunningTimeNSField], 10, 64); err == nil && ns >= 0 {
			t.RunningMS = float64(ns) / float64(time.Millisecond)
		}
		t.Kind, t.Label = taskKind(action, row[constants.TypeField])
		description := row[constants.DescriptionField]
		if action == constants.TaskMultiSearchAction || strings.HasPrefix(action, constants.TaskBulkAction) {
			if tail, ok := strings.CutPrefix(description, constants.TaskRequestPrefix); ok {
				if count, _, ok := strings.Cut(tail, "]"); ok {
					if n, err := strconv.Atoi(count); err == nil && n > 0 {
						t.Label += " · " + strconv.Itoa(n) + " requests"
					}
				}
			}
		}
		if action != constants.TaskMultiSearchAction {
			t.Indices, t.Shard = taskTargets(description)
			if t.Kind == constants.TaskSearch {
				query := describeQuery(description)
				t.Summary, t.Fingerprint = query.Summary, query.Fingerprint
				t.Pattern, t.PatternSummary = query.Pattern, query.PatternSummary
			}
		}
		byID[id] = t
		node.Tasks = append(node.Tasks, t)
	}
	for _, t := range byID {
		if t.Kind != constants.TaskSearch {
			continue
		}
		parent, id := searchParent(t, byID)
		t.RequestID = id
		t.Summary, t.Fingerprint = parent.Summary, parent.Fingerprint
		t.Pattern, t.PatternSummary = parent.Pattern, parent.PatternSummary
		if len(t.Indices) == 0 {
			t.Indices = parent.Indices
		}
	}
	for _, node := range out.Nodes {
		slices.SortFunc(node.Tasks, func(a, b *ActiveTask) int {
			if (a.Kind == constants.TaskBackground) != (b.Kind == constants.TaskBackground) {
				if a.Kind == constants.TaskBackground {
					return 1
				}
				return -1
			}
			return cmp.Or(cmp.Compare(b.RunningMS, a.RunningMS), cmp.Compare(a.ID, b.ID))
		})
		node.Queries.Rows = nodeQueries(node.Tasks)
		node.Queries.Total = len(node.Queries.Rows)
		if node.Queries.Total > constants.TaskMaxQueries {
			node.Queries.Rows = slices.Clone(node.Queries.Rows[:constants.TaskMaxQueries])
		}
	}
	return out
}

func searchParent(t *ActiveTask, byID map[string]*ActiveTask) (*ActiveTask, string) {
	root := t
	for range constants.TaskIDDepth {
		if root.RequestID != "" {
			return root, root.RequestID
		}
		if root.Summary != "" || root.Parent == "" || root.Parent == constants.DashString {
			break
		}
		parent := byID[root.Parent]
		if parent == nil {
			if root.Shard != "" {
				return root, root.Parent
			}
			break
		}
		if parent.Kind != constants.TaskSearch || parent == t {
			break
		}
		root = parent
	}
	return root, root.ID
}

func nodeQueries(tasks []*ActiveTask) []QueryActivity {
	type group struct {
		QueryActivity
		shards  map[string]bool
		indices map[string]bool
	}
	groups := make(map[string]*group)
	for _, t := range tasks {
		if t.Kind != constants.TaskSearch {
			continue
		}
		id := t.RequestID
		q := groups[id]
		if q == nil {
			q = &group{
				QueryActivity: QueryActivity{
					ID: id, Summary: cmp.Or(t.Summary, constants.TaskMissingQuery), Fingerprint: t.Fingerprint,
					Pattern: t.Pattern, PatternSummary: t.PatternSummary,
					Indices: t.Indices, RunningMS: t.RunningMS,
				},
				shards: map[string]bool{}, indices: map[string]bool{},
			}
			groups[id] = q
		}
		if t.Shard != "" {
			for _, idx := range t.Indices {
				q.indices[idx] = true
				q.shards[idx+":"+t.Shard] = true
			}
		}
		q.RunningMS = max(q.RunningMS, t.RunningMS)
	}
	queries := make([]QueryActivity, 0, len(groups))
	for _, q := range groups {
		if len(q.indices) > 0 {
			q.Indices = slices.Sorted(maps.Keys(q.indices))
			q.Shards = len(q.shards)
		}
		queries = append(queries, q.QueryActivity)
	}
	slices.SortFunc(queries, func(a, b QueryActivity) int {
		return cmp.Or(cmp.Compare(b.RunningMS, a.RunningMS), cmp.Compare(a.ID, b.ID))
	})
	return queries
}
