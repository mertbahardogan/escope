package cluster

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

type pressureReport struct {
	Alias, DisplayName string
	monitor.PressureReport
}

func (r pressureReport) rows() [][]string {
	decimal := func(n *float64) string {
		if n == nil {
			return ""
		}
		return ui.Counter(n)
	}
	base := []string{time.UnixMilli(r.At).Format(time.RFC3339Nano), r.DisplayName, r.Alias, r.ClusterName, r.Error, strconv.Itoa(r.FailedNodes)}
	rows := make([][]string, 0, len(r.Readings))
	for _, v := range r.Readings {
		var rate, seconds, samples string
		if p := v.Forecast; p != nil {
			seconds = decimal(&p.SecondsToFull)
			if p.Samples > 0 {
				rate = decimal(&p.PointsPerHour)
				samples = strconv.Itoa(p.Samples)
			}
		}
		rows = append(rows, append(base, v.NodeID, v.Node, v.Metric, v.Source, decimal(v.New), decimal(v.Lifetime), decimal(v.Queue), decimal(v.QueueSize), decimal(v.EstimatedBytes), decimal(v.Overhead), decimal(v.UsedBytes), decimal(v.LimitBytes), decimal(v.UsagePercent), rate, seconds, samples))
	}
	if len(rows) == 0 {
		rows = append(rows, append(base, "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", ""))
	}
	return rows
}

func pressureHistory(cmd *cobra.Command, list []*target, sample sampling, metric, node, source string, all, asJSON, asCSV, peak bool) error {
	w := cmd.OutOrStdout()
	writer := csv.NewWriter(w)
	if asCSV {
		if err := writer.Write([]string{"Time", "Display name", "Alias", "Cluster", "Error", "Failed nodes", "Node ID", "Node", "Metric", "Pool / breaker", "New", "Lifetime", "Queued", "Queue limit", "Estimated bytes", "Overhead", "Used bytes", "Limit bytes", "Usage %", "Growth pp/h", "Seconds to limit", "Trend samples"}); err != nil {
			return err
		}
	}
	histories := make([]monitor.PressureHistory, len(list))
	previous := make([]monitor.PressureSample, len(list))
	peaks := make([]monitor.PressurePeaks, len(list))
	return sample.run(cmd.Context(), func() error {
		reports := make([]pressureReport, 0, len(list))
		for i, t := range list {
			s, err := util.ExecuteWithTimeout(func(ctx context.Context) (monitor.PressureSample, error) {
				return monitor.LoadPressure(ctx, t.client)
			})
			if err != nil && !all {
				return err
			}
			r := pressureReport{t.Alias, cmp.Or(t.DisplayName, s.ClusterName), s.Compare(previous[i], metric, node, source)}
			if peak {
				r.PressureReport = peaks[i].Select(r.PressureReport)
			}
			previous[i] = s
			if asJSON || asCSV {
				r.PressureReport = histories[i].AddForecast(r.PressureReport)
			}
			switch {
			case asJSON:
				reports = append(reports, r)
			case asCSV:
				if err := writer.WriteAll(r.rows()); err != nil {
					return err
				}
			default:
				histories[i].Add(r.PressureReport)
				fmt.Fprint(w, ui.FormatPressureHistory(histories[i], r.DisplayName, source))
			}
		}
		if asJSON {
			return json.NewEncoder(w).Encode(reports)
		}
		return nil
	})
}
