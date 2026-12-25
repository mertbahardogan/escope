package cluster

import (
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/spf13/cobra"
)

type queryHistoryReport struct {
	Alias, DisplayName, Cluster string
	Error                       string `json:",omitempty"`
	monitor.QueryRecurrence
}

func queryHistory(cmd *cobra.Command, list []*target, sample sampling, node, groupBy string, minCPU int, all, asJSON, asCSV bool) error {
	if err := monitor.ValidateQueryGroup(groupBy); err != nil {
		return err
	}
	if minCPU < 0 || minCPU > constants.HundredMultiplier {
		return errors.New(constants.QueryMinCPUError)
	}
	if !cmd.Flags().Changed("samples") {
		sample.count = constants.QueryHistorySamples
	}
	if sample.count < constants.QueryRepeatMinimum {
		return fmt.Errorf("recurring queries need at least %d samples", constants.QueryRepeatMinimum)
	}
	histories := make([]monitor.JVMHistory, len(list))
	reports := make([]queryHistoryReport, len(list))
	w := cmd.OutOrStdout()
	if !asJSON && !asCSV {
		fmt.Fprintf(w, "Sampling CPU and active searches · %d readings · %s interval\n", sample.count, sample.interval)
	}
	err := sample.run(cmd.Context(), func() error {
		captures := captureJVMClusters(cmd.Context(), list, queriesOnly)
		if err := cmd.Context().Err(); err != nil {
			return err
		}
		for i, t := range list {
			s := captures[i].Sample
			if err := captures[i].JVMError; err != nil {
				if !all {
					return err
				}
				reports[i].Error = err.Error()
				continue
			}
			reports[i].Cluster = s.ClusterName
			histories[i].Add(t.jvm.Observe(s, node))
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i, t := range list {
		r := &reports[i]
		r.Alias = t.Alias
		r.DisplayName = cmp.Or(t.DisplayName, r.Cluster, t.Alias)
		r.QueryRecurrence = histories[i].GroupQueries(minCPU, groupBy)
		if !asCSV && !asJSON {
			fmt.Fprintln(w, r.DisplayName)
			if r.Error != "" {
				fmt.Fprintln(w, r.Error)
			}
			if r.Samples > 0 {
				fmt.Fprint(w, ui.FormatRecurringQueries(r.QueryRecurrence))
			}
		}
	}
	if asJSON {
		return json.NewEncoder(w).Encode(reports)
	}
	if !asCSV {
		return nil
	}
	writer := csv.NewWriter(w)
	headers := []string{"Display name", "Alias", "Cluster", "Error", "Min CPU %", "Samples", "High CPU samples", "Captured samples", "Fingerprint", "Query", "Matching samples", "Distinct requests", "Nodes", "Indices", "Request targets", "Peak CPU %", "Longest elapsed ms", "Last seen", "Group by", "Variant count", "Exact fingerprints", "Missing patterns"}
	if err := writer.Write(headers); err != nil {
		return err
	}
	for _, r := range reports {
		base := []string{r.DisplayName, r.Alias, r.Cluster, r.Error, count(r.MinCPU), count(r.Samples), count(r.HighSamples), count(r.CapturedSamples)}
		metadata := []string{r.GroupBy, "", "", count(r.MissingPatterns)}
		if len(r.Rows) == 0 {
			base = append(base, make([]string, len(headers)-len(base)-len(metadata))...)
			if err := writer.Write(append(base, metadata...)); err != nil {
				return err
			}
		}
		for _, q := range r.Rows {
			duration := ""
			if q.LongestMS >= 0 {
				duration = strconv.FormatFloat(q.LongestMS, 'f', -1, 64)
			}
			variants := q.Variants
			if r.GroupBy == constants.QueryExact {
				variants = []string{q.Fingerprint}
			}
			row := slices.Clone(base)
			row = append(row, q.Fingerprint, q.Summary, count(q.Samples), count(q.Requests), strings.Join(q.Nodes, ", "), strings.Join(q.Indices, ", "), strings.Join(q.Targets, ", "), ui.Counter(&q.PeakCPU), duration, time.UnixMilli(q.LastAt).Format(time.RFC3339Nano), r.GroupBy, count(len(variants)), strings.Join(variants, ", "), count(r.MissingPatterns))
			if err := writer.Write(row); err != nil {
				return err
			}
		}
	}
	writer.Flush()
	return writer.Error()
}
