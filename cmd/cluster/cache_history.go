package cluster

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

type cacheReport struct {
	Alias, DisplayName string
	monitor.CacheSample
	Forecast monitor.CacheForecast
}

func (r cacheReport) rows() [][]string {
	decimal := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	base := []string{time.UnixMilli(r.At).Format(time.RFC3339Nano), r.DisplayName, r.Alias, r.ClusterName, decimal(r.MaxSearchPercent), r.MaxSearchNode, r.Error}
	estimate := func(id string) (string, string) {
		p, ok := r.Forecast.Nodes[id]
		if !ok {
			return "", ""
		}
		if p.Samples == 0 {
			return "", decimal(&p.SecondsToFull)
		}
		return decimal(&p.PointsPerHour), decimal(&p.SecondsToFull)
	}
	_, firstSeconds := estimate(r.Forecast.FirstID)
	rows := make([][]string, 0, len(r.Nodes))
	for _, n := range r.Nodes {
		rate, seconds := estimate(n.ID)
		rows = append(rows, append(base, n.ID, n.Name, decimal(n.SearchPercent), rate, seconds, r.Forecast.FirstNode, firstSeconds))
	}
	if len(rows) == 0 {
		rows = append(rows, append(base, "", "", "", "", "", r.Forecast.FirstNode, firstSeconds))
	}
	return rows
}

func (t *target) cacheSample() (cacheReport, error) {
	var cache *monitor.VectorCache
	var err error
	if t.client == nil {
		err = errors.New("missing Elasticsearch host")
	} else {
		cache, err = util.ExecuteWithTimeout(func(ctx context.Context) (*monitor.VectorCache, error) {
			return monitor.LoadVectorCache(ctx, elastic.NewClientWrapper(t.client), nil)
		})
	}
	s := cache.Sample(time.Now().UnixMilli(), "")
	if err != nil {
		s.Error = err.Error()
	}
	return cacheReport{Alias: t.Alias, DisplayName: cmp.Or(t.DisplayName, s.ClusterName), CacheSample: s}, err
}

func cacheHistory(cmd *cobra.Command, list []*target, sample sampling, node string, all, asJSON, asCSV bool) error {
	w := cmd.OutOrStdout()
	csvWriter := csv.NewWriter(w)
	if asCSV {
		if err := csvWriter.Write([]string{"Time", "Display name", "Alias", "Cluster", "Max vector cache %", "Peak cache node", "Error", "Node ID", "Node", "Vector cache %", "Growth pp/hour", "Seconds to 100%", "First node to 100%", "Cluster seconds to 100%"}); err != nil {
			return err
		}
	}
	histories := make([]monitor.CacheHistory, len(list))
	return sample.run(cmd.Context(), func() error {
		reports := make([]cacheReport, 0, len(list))
		for i, t := range list {
			report, err := t.cacheSample()
			if err != nil && !all {
				return err
			}
			histories[i].Add(report.CacheSample)
			if asCSV || asJSON {
				report.Forecast = histories[i].Forecast()
				if node != "" {
					report.Nodes = slices.DeleteFunc(slices.Clone(report.Nodes), func(n monitor.CacheReading) bool {
						if n.Name == node || n.ID == node {
							return false
						}
						if n.ID != report.Forecast.FirstID {
							delete(report.Forecast.Nodes, n.ID)
						}
						return true
					})
				}
			}
			switch {
			case asCSV:
				if err := csvWriter.WriteAll(report.rows()); err != nil {
					return err
				}
			case asJSON:
				reports = append(reports, report)
			default:
				fmt.Fprint(w, ui.FormatCacheHistory(histories[i], report.DisplayName, node))
			}
		}
		if asJSON {
			return json.NewEncoder(w).Encode(reports)
		}
		return nil
	})
}
