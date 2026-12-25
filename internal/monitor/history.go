package monitor

import (
	"cmp"
	"maps"
	"slices"

	"github.com/mertbahardogan/escope/internal/constants"
)

type (
	workerID struct{ node, session, name, mode string }
	Worker   struct {
		Thread
		Peak                       float64
		Longest, Hot, Last, streak int
	}
)

type History struct {
	Samples int
	workers map[workerID]*Worker
}

func (h *History) Add(report ThreadReport) {
	if h.workers == nil {
		h.workers = make(map[workerID]*Worker)
	}
	h.Samples++
	for _, t := range report.Rows {
		key := workerID{cmp.Or(t.NodeID, t.Node), t.Session, t.Name, t.Mode}
		w := h.workers[key]
		if w == nil {
			w = &Worker{}
			h.workers[key] = w
		}
		if w.Last == h.Samples {
			continue
		}
		if w.Last != h.Samples-1 {
			w.streak = 0
		}
		if t.Mode == constants.CPUField && t.Value >= constants.HighCPUThreshold {
			w.Hot++
			w.streak++
			w.Longest = max(w.Longest, w.streak)
		} else {
			w.streak = 0
		}
		w.Thread = t
		w.Peak = max(w.Peak, t.Value)
		w.Last = h.Samples
	}
}

func (h *History) Ranked() []*Worker {
	result := slices.Collect(maps.Values(h.workers))
	slices.SortFunc(result, func(a, b *Worker) int {
		return cmp.Or(cmp.Compare(b.Hot, a.Hot), cmp.Compare(b.Peak, a.Peak), cmp.Compare(a.Node, b.Node), cmp.Compare(a.Name, b.Name))
	})
	return result
}
