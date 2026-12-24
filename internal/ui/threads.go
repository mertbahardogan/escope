package ui

import (
	"fmt"
	"strconv"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/util"
)

func FormatThreads(history *monitor.History, node string) string {
	headers := []string{"Node", "Activity", "Worker", "Type", "Latest", "Peak", "Method"}
	if history.Samples > 1 {
		headers = append(headers, "Hot CPU", "Longest streak", "Last sample")
	}
	var rows [][]string
	for _, w := range history.Ranked() {
		if node != "" && node != w.Node && node != w.NodeID {
			continue
		}
		format := func(v float64) string {
			if w.Mode == constants.MemField {
				return util.FormatBytes(int64(v))
			}
			return fmt.Sprintf("%.1f%%", v)
		}
		worker := w.Name
		if w.Worker != "" {
			worker = "T#" + w.Worker
		}
		current := constants.DashString
		if w.Last == history.Samples {
			current = format(w.Value)
		}
		row := []string{w.Node, w.Label, worker, w.Mode, current, format(w.Peak), w.Frame}
		if history.Samples > 1 {
			hot, streak := constants.DashString, constants.DashString
			if w.Mode == constants.CPUField {
				hot = strconv.Itoa(w.Hot)
				streak = strconv.Itoa(w.Longest)
			}
			row = append(row, hot, streak, strconv.Itoa(w.Last))
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return "No active threads in the selected samples.\n"
	}
	return NewGenericTableFormatter().FormatTable(headers, rows)
}
