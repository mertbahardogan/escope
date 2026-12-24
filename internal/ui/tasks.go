package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func taskElapsed(ms float64) string {
	if ms < 0 {
		return constants.DashString
	}
	d := time.Duration(ms * float64(time.Millisecond))
	if d >= time.Minute {
		return d.Round(time.Second).String()
	}
	if d < time.Millisecond {
		return "<1ms"
	}
	return d.Round(time.Millisecond).String()
}

func appendTaskRows(rows [][]string, columns []string, summary, fingerprint string) [][]string {
	parts := strings.Split(cmp.Or(summary, constants.DashString), constants.TaskClauseSeparator)
	if fingerprint != "" {
		parts = append(parts, "#"+fingerprint)
	}
	for i, part := range parts {
		if i > 0 {
			columns = make([]string, len(columns))
		}
		rows = append(rows, append(columns, part))
	}
	return rows
}

func FormatQueries(q *monitor.QuerySnapshot) string {
	if q == nil {
		return "No query capture for this sample.\n"
	}
	if q.Total == 0 {
		return "No active searches observed at this sample.\n"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Queries · %s · %d active", time.UnixMilli(q.At).Format(jvmClock), q.Total)
	if len(q.Rows) < q.Total {
		fmt.Fprintf(&out, " · %d longest running", len(q.Rows))
	}
	out.WriteByte('\n')
	var rows [][]string
	for _, r := range q.Rows {
		shards := constants.DashString
		if r.Shards > 0 {
			shards = strconv.Itoa(r.Shards)
		}
		columns := []string{taskElapsed(r.RunningMS), cmp.Or(strings.Join(r.Indices, ", "), constants.DashString), shards, r.ID}
		rows = appendTaskRows(rows, columns, r.Summary, r.Fingerprint)
	}
	out.WriteString(NewGenericTableFormatter().FormatTable([]string{"Elapsed", "Indices / targets", "Shards", "Request ID", "Query"}, rows))
	return out.String()
}

func FormatTasks(c *monitor.TaskCapture, node string, queries bool) (string, error) {
	var out strings.Builder
	ids := slices.Sorted(maps.Keys(c.Nodes))
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(c.Nodes[a].Name, c.Nodes[b].Name) })
	for _, id := range ids {
		n := c.Nodes[id]
		if node != "" && node != id && node != n.Name {
			continue
		}
		fmt.Fprintf(&out, "\n%s · %s · %s\n", n.Name, id, time.UnixMilli(c.At).Format(jvmClock))
		if queries {
			out.WriteString(FormatQueries(&n.Queries))
			continue
		}
		if len(n.Tasks) == 0 {
			out.WriteString("No active tasks observed.\n")
			continue
		}
		var rows [][]string
		for _, t := range n.Tasks {
			started := constants.DashString
			if t.Start > 0 {
				started = time.UnixMilli(t.Start).Format(jvmClock)
			}
			_, taskID, _ := strings.Cut(t.ID, ":")
			columns := []string{taskID, t.Kind, t.Label, started, taskElapsed(t.RunningMS), cmp.Or(strings.Join(t.Indices, ", "), constants.DashString), cmp.Or(t.Shard, constants.DashString)}
			rows = appendTaskRows(rows, columns, t.Summary, t.Fingerprint)
		}
		out.WriteString(NewGenericTableFormatter().FormatTable([]string{"Task", "Group", "Operation", "Started", "Elapsed", "Indices / targets", "Shard", "Query"}, rows))
	}
	if out.Len() == 0 {
		if node != "" {
			return "", fmt.Errorf("no task sample for node %q", node)
		}
		return "No active tasks observed.\n", nil
	}
	return out.String(), nil
}
