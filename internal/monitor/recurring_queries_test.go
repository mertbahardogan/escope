package monitor

import (
	"slices"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestRecurringQueriesDeduplicateRequestsAndCountHighPolls(t *testing.T) {
	reading := func(id string, cpu float64, rows ...QueryActivity) JVMReading {
		return JVMReading{NodeID: id, Node: "node-" + id, CPU: &cpu, Queries: &QuerySnapshot{Rows: rows, Total: len(rows)}}
	}
	query := func(fp, id, index string, shards int, ms float64) QueryActivity {
		return QueryActivity{Fingerprint: fp, ID: id, Summary: "Range · price", Indices: []string{index}, Shards: shards, RunningMS: ms}
	}
	long := query("single", "a:9", "long", 1, 5000)
	child := query("first", "a:1", "orders-01", 2, 400)
	second := query("second", "a:5", "orders-01", 1, 600)
	h := JVMHistory{
		{At: 1000, Nodes: []JVMReading{
			reading("a", 93, query("first", "a:1", "orders-*", 0, 600), long, second),
			reading("b", 80, child, long, query("once", "a:3", "test", 1, 1), query("once", "a:4", "test", 1, 2)),
		}},
		{At: 2000, Nodes: []JVMReading{reading("a", 79, query("first", "a:2", "cold", 1, 9000))}},
		{At: 3000, Nodes: []JVMReading{
			reading("b", 87, child, query("first", "a:6", "orders-02", 1, 920), query("first", "a:7", "orders-02", 2, 700), long),
			reading("a", 92, query("second", "a:8", "orders-01", 1, 800)),
		}},
		{At: 4000, Nodes: []JVMReading{reading("b", 81)}},
	}
	report := h.RecurringQueries(constants.HighCPUThreshold)
	if report.Samples != 4 || report.HighSamples != 3 || report.CapturedSamples != 3 || report.From != 1000 || report.To != 4000 || len(report.Rows) != 2 {
		t.Fatal(report)
	}
	r := report.Rows[0]
	if r.Fingerprint != "first" || r.Requests != 3 || r.Samples != 2 || r.LongestMS != 920 || r.PeakCPU != 93 || r.LastAt != 3000 {
		t.Fatal(r)
	}
	if !slices.Equal(r.Indices, []string{"orders-01", "orders-02"}) || !slices.Equal(r.Targets, []string{"orders-*"}) || !slices.Equal(r.Nodes, []string{"node-a", "node-b"}) {
		t.Fatal(r)
	}
	if len(r.Sightings) != 3 || r.Sightings[0].NodeID != "b" || r.Sightings[0].Requests != 3 || r.Sightings[0].At != 3000 || r.Sightings[0].CPU != 87 {
		t.Fatal(r.Sightings)
	}
	if report.Rows[1].Requests != 2 || report.Rows[1].Samples != 2 {
		t.Fatal(report.Rows[1])
	}
	if got := h.RecurringQueries(90); len(got.Rows) != 1 || got.Rows[0].Fingerprint != "second" {
		t.Fatal(got)
	}
}

func TestRecurringQueriesUnknownAndExpiredData(t *testing.T) {
	cpu := 99.0
	var h JVMHistory
	for i := range constants.JVMHistoryLimit + 1 {
		n := JVMReading{NodeID: "a", Node: fixtureEast, CPU: &cpu}
		switch i {
		case 0, 1:
			n.Queries = &QuerySnapshot{Total: 1, Rows: []QueryActivity{{ID: string(rune('a' + i)), Fingerprint: "expired"}}}
		case 2, 3:
			n.Queries = &QuerySnapshot{Total: 5, Rows: []QueryActivity{{ID: "a:3"}, {Fingerprint: "unknown"}}}
		default:
			if i > 4 {
				n.CPU = nil
			}
		}
		h = append(h, JVMReport{At: int64(i + 1), Nodes: []JVMReading{n}})
	}
	got := h.RecurringQueries(0)
	if got.From != 2 || got.HighSamples != 4 || got.CapturedSamples != 3 || got.Unidentified != 4 || got.MissingCaptures != 1 || got.TruncatedCaptures != 2 || len(got.Rows) != 0 {
		t.Fatal(got)
	}
}
