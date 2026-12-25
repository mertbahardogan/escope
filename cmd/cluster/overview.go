package cluster

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

const (
	defaultInterval = 5 * time.Second
	defaultSamples  = 1
	missing         = constants.DashString
)

type sampling struct {
	count    int
	interval time.Duration
}

func (s *sampling) flags(cmd *cobra.Command) {
	cmd.Flags().IntVar(&s.count, "samples", defaultSamples, "Number of samples")
	cmd.Flags().DurationVar(&s.interval, "interval", defaultInterval, "Delay between samples")
}

func (s sampling) run(ctx context.Context, read func() error) error {
	if s.count < 1 || s.interval <= 0 {
		return errors.New("samples and interval must be positive")
	}
	for i := range s.count {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.interval):
			}
		}
		if err := read(); err != nil {
			return err
		}
	}
	return nil
}

type target struct {
	jvm                monitor.JVMTracker
	Alias, DisplayName string
	Snapshot           *monitor.Snapshot
	Pressure           monitor.PressureTotals
	Error              string `json:",omitempty"`
	client             *elasticsearch.Client
	traffic            services.TrafficWindow
	previous           *monitor.Snapshot
	pressureHistory    monitor.PressureHistory
}

func targets(cmd *cobra.Command, all bool) ([]*target, error) {
	if !all {
		alias, _ := cmd.Flags().GetString("alias")
		if alias == "" {
			alias, _ = connection.GetActiveHost()
		}
		conf := connection.GetSavedConfig(alias)
		if conf.Host != connection.CurrentHost() {
			alias = ""
			conf.DisplayName = ""
		}
		return []*target{{Alias: alias, DisplayName: cmp.Or(conf.DisplayName, alias), client: connection.GetClient()}}, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	var list []*target
	for _, alias := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		c := cfg.Hosts[alias]
		t := &target{Alias: alias, DisplayName: cmp.Or(c.DisplayName, alias)}
		if config.ValidHost(c.Host) {
			t.client = elastic.NewClient(c.Host, c.Username, c.Password, c.Secure)
		}
		list = append(list, t)
	}
	if len(list) == 0 {
		return nil, errors.New("no saved connections")
	}
	return list, nil
}

func (t *target) read() error {
	if t.client == nil {
		t.Error = "missing Elasticsearch host"
		return errors.New(t.Error)
	}
	snap, err := util.ExecuteWithTimeout(func(ctx context.Context) (*monitor.Snapshot, error) {
		return monitor.Collect(ctx, elastic.NewClientWrapper(t.client), &t.traffic)
	})
	t.previous, t.Snapshot = t.Snapshot, snap
	t.Error = ""
	if err != nil {
		t.Error = err.Error()
	}
	return err
}

func percent(v float64) string { return fmt.Sprintf("%.1f%%", v) }
func count(n int) string       { return strconv.Itoa(n) }
func (t *target) row() []string {
	s := t.Snapshot
	if s == nil {
		return append([]string{missing, t.DisplayName, t.Alias, missing, "Unavailable", missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing, missing}, ui.JVMOverview(nil)...)
	}
	h := s.Health
	peak, average, node := missing, missing, missing
	if st := s.Stats; st != nil && st.CPUReportingNodes > 0 {
		peak, average, node = percent(st.MaxCPUPercent), percent(st.AvgCPUPercent), st.MaxCPUNode
	} else {
		var sum, maximum float64
		n := 0
		for _, item := range s.Nodes {
			name := item.Name
			cpu, err := util.ParsePercentString(item.CPUPercent)
			if err != nil || cpu < 0 {
				continue
			}
			if n == 0 || cpu > maximum || cpu == maximum && name < node {
				maximum = cpu
				node = name
			}
			sum += cpu
			n++
		}
		if n > 0 {
			peak = percent(maximum)
			average = percent(sum / float64(n))
		}
	}
	cachePeak, cacheNode := missing, missing
	if cache := s.VectorCache; cache != nil && cache.MaxSearchPercent != nil {
		cachePeak, cacheNode = ui.FormatCachePercent(cache.MaxSearchPercent), cache.MaxSearchNode
	}
	heap, mem, disk := missing, missing, missing
	if st := s.Stats; st != nil {
		if st.TotalHeapBytes > 0 {
			heap = percent(st.HeapUsagePercent)
		}
		if st.TotalMemoryBytes > 0 {
			mem = percent(st.MemoryUsagePercent)
		}
		if st.TotalDiskBytes > 0 {
			disk = percent(st.DiskUsagePercent)
		}
	}
	search, writes := missing, missing
	if before := t.previous; before != nil && s.ClusterUUID == before.ClusterUUID && s.At > before.At {
		elapsed := float64(s.At-before.At) / float64(time.Second/time.Millisecond)
		var queries, indexed float64
		var gotQueries, gotWrites bool
		for name, now := range s.Traffic {
			old := before.Traffic[name]
			if now.Queries != nil && old.Queries != nil && *now.Queries >= *old.Queries {
				queries += *now.Queries - *old.Queries
				gotQueries = true
			}
			if now.Writes != nil && old.Writes != nil && *now.Writes >= *old.Writes {
				indexed += *now.Writes - *old.Writes
				gotWrites = true
			}
		}
		if gotQueries {
			search = fmt.Sprintf("%.2f", queries/elapsed)
		}
		if gotWrites {
			writes = fmt.Sprintf("%.2f", indexed/elapsed)
		}
	}
	return append([]string{time.UnixMilli(s.At).Format(time.RFC3339), cmp.Or(t.DisplayName, h.ClusterName), t.Alias, h.ClusterName, h.Status, count(h.NumberOfNodes), peak, node, average, cachePeak, cacheNode, heap, mem, disk, count(h.UnassignedShards), search, writes, ui.Counter(t.Pressure.NewRejections), ui.Counter(t.Pressure.NewTrips), ui.Counter(t.Pressure.TotalRejections), ui.Counter(t.Pressure.TotalTrips), ui.PressureOverview(t.Pressure.MaxQueue, t.Pressure.FirstQueue), ui.PressureOverview(t.Pressure.MaxBreaker, t.Pressure.FirstBreaker)}, ui.JVMOverview(s.JVM)...)
}

func init() {
	var all, asJSON, asCSV, peak bool
	var sample sampling
	var requestedMetric, node, source, groupBy string
	var minCPU int
	cmd := &cobra.Command{
		Use:     "overview",
		Aliases: []string{"history", "list"},
		Args:    cobra.NoArgs,
		Short:   "Compare cluster health, peak CPU, request pressure and vector cache demand",
		Long: `Compare peak and average CPU, memory, shard health and request pressure.
Use --all to compare saved aliases in the host config file. Add --node to
restrict a metric to one node by ID or name.

Recurring searches
  --metric recurring-queries takes six samples by default and ranks searches
  once per cluster. A result needs two distinct requests in at least two polls
  with node CPU at or above --min-cpu (default 80%). Use --min-cpu 0 to
  include all CPU levels. The ranking uses the latest 60 samples.
  --group-by exact matches request bodies. Use --group-by pattern to ignore
  search values, filters and date bounds while comparing operations, fields,
  aggregations and sorting. The Variants column counts distinct exact fingerprints.
  --json includes sightings per node. --csv exports a row per group.

JVM and garbage collection
  --metric jvm or gc plots CPU, heap and GC pressure together. Every column
  represents one sample. The final chart shows hot threads and queries at
  each node’s CPU peak. Use --at peak, longest, a 1-based column, local time
  or an RFC3339 timestamp to select a reading from the latest 60 samples.
  GC intervals show net heap change including concurrent allocations.
  Warnings flag three readings at or above 80% CPU or three rising heap lows
  after separate GC intervals. GC pressure warns at 25% and is critical at 50%.

Thread pools and circuit breakers
  --metric pressure ranks rejections and trips. Select rejections or
  breaker-trips for one type of event. New counts require two comparable
  samples. Use queue-usage or breaker-memory to compare usage with limits.
  Breaker memory includes Elasticsearch overhead. Usage warns at 80% and
  is critical at 95%. After three increases the estimate shows time to limit.
  --peak follows the busiest sources at the first reading per cluster.
  --source filters by name. History and peaks cover the latest 60 samples.

Vector page cache
  --metric vector-cache charts the latest 60 samples for the cluster maximum
  and each node. Trends run oldest to newest, scaled per row. Use at least
  four readings for a time estimate. The cluster forecast follows the first
  node projected to reach 100% of budget. A dash means data is missing or
  growth is not sustained. Use cluster caches --max-vector-cache for details.

JSON and CSV keep all samples for time series unless --at selects one.`,
		Example: `  escope cluster overview --all
  escope cluster history --all --metric jvm --samples 12 --interval 5s
  escope cluster history --metric recurring-queries --samples 12 --interval 2s --min-cpu 75 --group-by pattern
  escope cluster history --alias catalog --metric jvm --node catalog-a --samples 12 --at 4
  escope cluster history --alias catalog --samples 12 --interval 5s --csv
  escope cluster history --all --metric vector-cache --samples 12 --interval 5s
  escope cluster history --alias catalog --metric vector-cache --node catalog-b --samples 6
  escope cluster history --all --peak --samples 12 --interval 5s
  escope cluster history --alias catalog --peak --metric queue-usage --samples 6
  escope cluster history --all --metric pressure --samples 12 --interval 5s
  escope cluster history --all --metric queue-usage --samples 12 --interval 5s
  escope cluster history --metric queue-usage --source search --samples 6
  escope cluster history --metric breaker-memory --source parent --samples 6
  escope cluster history --metric rejections --source search --node catalog-a --samples 6
  escope cluster history --metric breaker-trips --source parent --samples 6
  escope cluster overview --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			metric := requestedMetric
			if peak {
				metric = cmp.Or(metric, constants.PressureMetric)
				if !monitor.IsPressureMetric(metric) {
					return errors.New("--peak supports " + constants.PressureMetricNames)
				}
			}
			if err := validateMetric(cmd, metric, node, source); err != nil {
				return err
			}
			list, err := targets(cmd, all)
			if err != nil {
				return err
			}
			if metric == constants.RecurringQueriesMetric {
				return queryHistory(cmd, list, sample, node, groupBy, minCPU, all, asJSON, asCSV)
			}
			if metric == constants.JVMField || metric == constants.GCField {
				return jvmHistory(cmd, list, sample, node, all, asJSON, asCSV)
			}
			if monitor.IsPressureMetric(metric) {
				return pressureHistory(cmd, list, sample, metric, node, source, all, asJSON, asCSV, peak)
			}
			if metric == constants.VectorCacheMetric {
				return cacheHistory(cmd, list, sample, node, all, asJSON, asCSV)
			}
			headers := []string{"Time", "Display name", "Alias", "Cluster", "Health", "Nodes", "Max CPU", "Peak CPU node", "Avg CPU", "Max vector cache", "Peak cache node", "Heap", "Memory", "Disk", "Unassigned", "Search/s", "Index/s", "New rejections", "New trips", "Lifetime rejections", "Lifetime trips", "Max queue usage", "Max breaker memory", "Sustained CPU", "Heap rising after GC", "Max GC pressure"}
			w := cmd.OutOrStdout()
			csvWriter := csv.NewWriter(w)
			if asCSV {
				if err := csvWriter.Write(headers); err != nil {
					return err
				}
			}
			return sample.run(cmd.Context(), func() error {
				rows := make([][]string, 0, len(list))
				for _, t := range list {
					if err := t.read(); err != nil && !all {
						return err
					}
					t.jvm.Snapshot(t.Snapshot)
					report := t.Snapshot.Pressure().Compare(t.previous.Pressure(), constants.PressureMetric, "", "")
					t.Pressure = t.pressureHistory.AddForecast(report).PressureTotals
					rows = append(rows, t.row())
				}
				if asJSON {
					return json.NewEncoder(w).Encode(list)
				}
				if asCSV {
					return csvWriter.WriteAll(rows)
				}
				fmt.Fprint(w, ui.NewGenericTableFormatter().FormatTable(headers, rows))
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&peak, constants.PressurePeakFlag, false, "Track the initially busiest pool and breaker on each cluster by usage percentage")
	cmd.Flags().String(constants.JVMAtFlag, "", constants.JVMAtHelp+" (--metric jvm or gc)")
	cmd.Flags().StringVar(&groupBy, constants.QueryGroupFlag, constants.QueryExact, constants.QueryGroupHelp)
	cmd.Flags().IntVar(&minCPU, constants.QueryMinCPUFlag, constants.HighCPUThreshold, constants.QueryMinCPUHelp)
	cmd.Flags().StringVar(&requestedMetric, "metric", "", "Chart jvm, recurring-queries, vector-cache or request pressure. "+constants.PressureMetricsHelp)
	cmd.Flags().StringVar(&node, "node", "", "Filter metric history by node name or ID")
	cmd.Flags().StringVar(&source, "source", "", constants.PressureSourceHelp)
	cmd.Flags().BoolVar(&all, "all", false, "Include all saved clusters")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print samples as JSON or a final recurring-query report")
	cmd.Flags().BoolVar(&asCSV, "csv", false, "Export summary or per-node metric rows as CSV")
	cmd.MarkFlagsMutuallyExclusive("json", "csv")
	sample.flags(cmd)
	cmd.Flags().Lookup("samples").Usage = fmt.Sprintf("Number of samples (%d by default for recurring queries)", constants.QueryHistorySamples)
	clusterCmd.AddCommand(cmd)
}

func validateMetric(cmd *cobra.Command, metric, node, source string) error {
	if metric != "" && metric != constants.JVMField && metric != constants.GCField && metric != constants.VectorCacheMetric && metric != constants.RecurringQueriesMetric && !monitor.IsPressureMetric(metric) {
		return errors.New("--metric must be jvm, gc, recurring-queries, vector-cache, " + constants.PressureMetricNames)
	}
	if cmd.Flags().Changed(constants.QueryGroupFlag) && metric != constants.RecurringQueriesMetric {
		return errors.New("--group-by requires --metric recurring-queries")
	}
	if cmd.Flags().Changed(constants.QueryMinCPUFlag) && metric != constants.RecurringQueriesMetric {
		return errors.New("--min-cpu requires --metric recurring-queries")
	}
	if cmd.Flags().Changed(constants.JVMAtFlag) && metric != constants.JVMField && metric != constants.GCField {
		return errors.New("--at requires --metric jvm or gc")
	}
	if node != "" && metric == "" {
		return errors.New("--node requires --metric")
	}
	if source != "" && !monitor.IsPressureMetric(metric) {
		return errors.New("--source requires --metric " + constants.PressureMetricNames)
	}
	return nil
}
