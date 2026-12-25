package monitor

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/mertbahardogan/escope/internal/constants"
)

type QuerySighting struct {
	Variants         []string `json:",omitempty"`
	At               int64
	NodeID, Node     string
	CPU, LongestMS   float64
	Requests         int
	Indices, Targets []string `json:",omitempty"`
}

type RecurringQuery struct {
	Variants                []string `json:",omitempty"`
	Fingerprint, Summary    string
	Samples, Requests       int
	PeakCPU, LongestMS      float64
	LastAt                  int64
	Nodes, Indices, Targets []string
	Sightings               []QuerySighting
}

type QueryRecurrence struct {
	GroupBy                                          string
	MissingPatterns                                  int
	MinCPU, Samples, HighSamples, CapturedSamples    int
	MissingCaptures, TruncatedCaptures, Unidentified int
	From, To                                         int64
	Rows                                             []RecurringQuery
}

type queryRun struct {
	RecurringQuery
	requests         map[string]bool
	variants         map[string]bool
	nodes            map[string]string
	indices, targets map[string]bool
}

func (run *queryRun) observe(at int64, n JVMReading, rows []QueryActivity) {
	hit := QuerySighting{At: at, NodeID: n.NodeID, Node: n.Node, CPU: *n.CPU, LongestMS: constants.TaskUnknownTime}
	ids := make(map[string]bool)
	variants := make(map[string]bool)
	indices, targets := make(map[string]bool), make(map[string]bool)
	for _, q := range rows {
		if run.variants != nil {
			run.variants[q.Fingerprint], variants[q.Fingerprint] = true, true
		}
		run.requests[q.ID] = true
		ids[q.ID] = true
		hit.LongestMS = max(hit.LongestMS, q.RunningMS)
		for _, name := range q.Indices {
			if q.Shards > 0 {
				indices[name], run.indices[name] = true, true
			} else {
				targets[name], run.targets[name] = true, true
			}
		}
	}
	hit.Variants = slices.Sorted(maps.Keys(variants))
	hit.Indices = slices.Sorted(maps.Keys(indices))
	hit.Targets = slices.Sorted(maps.Keys(targets))
	hit.Requests = len(ids)
	run.Sightings = append(run.Sightings, hit)
	run.nodes[n.NodeID] = n.Node
	run.PeakCPU = max(run.PeakCPU, *n.CPU)
	run.LongestMS = max(run.LongestMS, hit.LongestMS)
	if run.Samples == 0 || run.LastAt != at {
		run.Samples++
		run.LastAt = at
	}
}

func ValidateQueryGroup(group string) error {
	if group != constants.QueryExact && group != constants.QueryPattern {
		return errors.New(constants.QueryGroupError)
	}
	return nil
}

func (r *QueryRecurrence) groupRows(rows []QueryActivity) map[string][]QueryActivity {
	grouped := make(map[string][]QueryActivity)
	for _, q := range rows {
		if q.Fingerprint == "" || q.ID == "" {
			r.Unidentified++
			continue
		}
		key := q.Fingerprint
		if r.GroupBy == constants.QueryPattern {
			if q.Pattern == "" {
				r.MissingPatterns++
				continue
			}
			key = q.Pattern
			q.Summary = cmp.Or(q.PatternSummary, q.Summary)
		}
		grouped[key] = append(grouped[key], q)
	}
	return grouped
}

func (h JVMHistory) RecurringQueries(minCPU int) QueryRecurrence {
	return h.GroupQueries(minCPU, constants.QueryExact)
}

func (h JVMHistory) GroupQueries(minCPU int, groupBy string) QueryRecurrence {
	if len(h) > constants.JVMHistoryLimit {
		h = h[len(h)-constants.JVMHistoryLimit:]
	}
	report := QueryRecurrence{GroupBy: groupBy, MinCPU: minCPU, Samples: len(h), Rows: []RecurringQuery{}}
	if len(h) == 0 {
		return report
	}
	report.From, report.To = h[0].At, h[len(h)-1].At
	runs := make(map[string]*queryRun)
	for _, sample := range h {
		high, captured := false, false
		for _, n := range sample.Nodes {
			if n.CPU == nil || *n.CPU < float64(minCPU) || n.NodeID == "" {
				continue
			}
			high = true
			if n.Queries == nil {
				report.MissingCaptures++
				continue
			}
			groups := report.groupRows(n.Queries.Rows)
			if groupBy != constants.QueryPattern || len(n.Queries.Rows) == 0 || len(groups) > 0 {
				captured = true
			}
			if n.Queries.Total > len(n.Queries.Rows) {
				report.TruncatedCaptures++
			}
			for key, rows := range groups {
				run := runs[key]
				if run == nil {
					run = &queryRun{
						RecurringQuery: RecurringQuery{Fingerprint: key, Summary: rows[0].Summary, LongestMS: constants.TaskUnknownTime},
						requests:       make(map[string]bool), nodes: make(map[string]string),
						indices: make(map[string]bool), targets: make(map[string]bool),
					}
					if groupBy == constants.QueryPattern {
						run.variants = make(map[string]bool)
					}
					runs[key] = run
				}
				run.observe(sample.At, n, rows)
			}
		}
		if high {
			report.HighSamples++
		}
		if captured {
			report.CapturedSamples++
		}
	}
	for _, run := range runs {
		if run.Samples < constants.QueryRepeatMinimum || len(run.requests) < constants.QueryRepeatMinimum {
			continue
		}
		run.Requests = len(run.requests)
		run.Variants = slices.Sorted(maps.Keys(run.variants))
		run.Nodes = slices.Sorted(maps.Values(run.nodes))
		run.Indices = slices.Sorted(maps.Keys(run.indices))
		for name := range run.indices {
			delete(run.targets, name)
		}
		run.Targets = slices.Sorted(maps.Keys(run.targets))
		slices.SortFunc(run.Sightings, func(a, b QuerySighting) int {
			return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.NodeID, b.NodeID))
		})
		report.Rows = append(report.Rows, run.RecurringQuery)
	}
	slices.SortFunc(report.Rows, func(a, b RecurringQuery) int {
		return cmp.Or(cmp.Compare(b.Samples, a.Samples), cmp.Compare(b.Requests, a.Requests), cmp.Compare(b.PeakCPU, a.PeakCPU), cmp.Compare(b.LongestMS, a.LongestMS), cmp.Compare(a.Fingerprint, b.Fingerprint))
	})
	return report
}
