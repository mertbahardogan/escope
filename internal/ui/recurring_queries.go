package ui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func sampleWindow(n int) string {
	if n == 1 {
		return "1 sample"
	}
	return strconv.Itoa(n) + " samples"
}

func FormatRecurringQueries(report monitor.QueryRecurrence) string {
	var out strings.Builder
	patterns := report.GroupBy == constants.QueryPattern
	title := "Recurring queries"
	if patterns {
		title = "Recurring query patterns"
	}
	fmt.Fprintf(&out, "\n%s · CPU ≥ %d%% · %s", title, report.MinCPU, sampleWindow(report.Samples))
	if report.Samples > 0 {
		fmt.Fprintf(&out, " · %s – %s", time.UnixMilli(report.From).Format(jvmClock), time.UnixMilli(report.To).Format(jvmClock))
	}
	fmt.Fprintf(&out, "\nTask data at %d of %d samples meeting the CPU threshold.\n", report.CapturedSamples, report.HighSamples)
	if report.MissingPatterns > 0 {
		fmt.Fprintf(&out, "Observations without pattern data · %d\n", report.MissingPatterns)
	}
	if report.MissingCaptures+report.TruncatedCaptures+report.Unidentified > 0 {
		fmt.Fprintf(&out, "Partial coverage · %d missing node captures · %d capped · %d unidentified search observations\n", report.MissingCaptures, report.TruncatedCaptures, report.Unidentified)
	}
	if len(report.Rows) == 0 {
		switch {
		case report.Samples == 0:
			out.WriteString("No JVM history available.\n")
		case report.HighSamples == 0:
			out.WriteString("No node reached the CPU threshold.\n")
		case report.CapturedSamples == 0 && report.MissingPatterns > 0:
			out.WriteString("Use --group-by exact or capture new samples for pattern grouping.\n")
		case report.CapturedSamples < constants.QueryRepeatMinimum:
			out.WriteString("At least two qualifying samples with task data are needed.\n")
		default:
			out.WriteString("No repeated searches found across the selected samples.\n")
		}
		return out.String()
	}
	var rows [][]string
	for _, r := range report.Rows {
		targets := strings.Join(r.Indices, ", ")
		if len(r.Targets) > 0 {
			if targets != "" {
				targets += " · "
			}
			targets += "Requested " + strings.Join(r.Targets, ", ")
		}
		columns := []string{fmt.Sprintf("%d/%d", r.Samples, report.CapturedSamples), strconv.Itoa(r.Requests), strings.Join(r.Nodes, ", "), cmp.Or(targets, constants.DashString), jvmPercent(&r.PeakCPU), taskElapsed(r.LongestMS), time.UnixMilli(r.LastAt).Format(jvmClock)}
		if patterns {
			columns = append(columns, strconv.Itoa(len(r.Variants)))
		}
		rows = appendTaskRows(rows, columns, r.Summary, r.Fingerprint)
	}
	headers := []string{"Samples", "Requests", "Nodes", "Indices", "Peak CPU", "Longest", "Last seen"}
	if patterns {
		headers = append(headers, "Variants")
	}
	out.WriteString(NewGenericTableFormatter().FormatTable(append(headers, "Query"), rows))
	return out.String()
}
