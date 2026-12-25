package record

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/record"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/spf13/cobra"
)

func logName(args []string) (string, error) {
	if len(args) > 0 {
		return args[0], nil
	}
	state, err := record.RecordingStatus()
	if err != nil {
		return "", err
	}
	if len(state.Logs) == 0 {
		return "", fmt.Errorf("no recordings found")
	}
	return state.Logs[0], nil
}

func init() {
	status := &cobra.Command{
		Use: "status", Args: cobra.NoArgs, Short: "Show the active recorder and available logs",
		Long:    "List recordings by modification time, newest first, and show the PID for an active sampler. No connection is required.",
		Example: "  escope record status",
		RunE: func(cmd *cobra.Command, args []string) error {
			state, err := record.RecordingStatus()
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, file := range state.Logs {
				pid := constants.DashString
				if file == state.Active {
					pid = strconv.Itoa(state.PID)
				}
				rows = append(rows, []string{file, pid})
			}
			if len(rows) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No recordings found.")
				return nil
			}
			fmt.Fprint(cmd.OutOrStdout(), ui.NewGenericTableFormatter().FormatTable([]string{"Log", "Active PID"}, rows))
			return nil
		},
	}
	recordCmd.AddCommand(status)
	for _, summary := range []bool{false, true} {
		var node string
		cmd := &cobra.Command{
			Use: "log [filename]", Args: cobra.MaximumNArgs(1), Short: "Read the tail of a recording",
			Long:    "Read the most recent portion of a local recorder log. Defaults to the most recently modified log in escope record status.",
			Example: "  escope record log",
			RunE: func(cmd *cobra.Command, args []string) error {
				name, err := logName(args)
				if err != nil {
					return err
				}
				raw, err := record.LogTail(name)
				if err != nil {
					return err
				}
				if !summary {
					fmt.Fprint(cmd.OutOrStdout(), raw)
					return nil
				}
				var history monitor.History
				marker := "--- " + constants.RecordSectionHotThreads + " ---"
				for _, part := range strings.Split(raw, marker)[1:] {
					sample, _, _ := strings.Cut(part, "\n--- ")
					history.Add(monitor.ParseThreads(sample))
				}
				fmt.Fprint(cmd.OutOrStdout(), ui.FormatThreads(&history, node))
				return nil
			},
		}
		if summary {
			cmd.Use = "hot-threads [filename]"
			cmd.Short = "Rank recurring workers from a recording"
			cmd.Long = "Show CPU peaks and consecutive high readings from the tail of a local recorder log. Defaults to the newest recording. No connection is required."
			cmd.Example = "  escope record hot-threads --node catalog-a"
			cmd.Flags().StringVar(&node, "node", "", "Filter by node name or ID")
		}
		recordCmd.AddCommand(cmd)
	}
	var node string
	cache := &cobra.Command{
		Use:     constants.VectorCacheMetric + " [filename]",
		Args:    cobra.MaximumNArgs(1),
		Short:   "Chart recorded vector page cache demand",
		Long:    "Read the last 60 vector page cache samples from a local recording. Show cluster maxima and per-node trends scaled to each row, oldest first. An up arrow marks sustained growth. Time to 100% uses each node’s recent growth rate and the earliest projected crossing for the cluster. Defaults to the newest recording. No connection is required.",
		Example: "  escope record vector-cache\n  escope record vector-cache --node catalog-b",
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := logName(args)
			if err != nil {
				return err
			}
			history, err := record.VectorCacheHistory(name)
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), ui.FormatCacheHistory(history, "", node))
			return nil
		},
	}
	cache.Flags().StringVar(&node, "node", "", "Filter by node name or ID")
	recordCmd.AddCommand(cache)
	var metric, source, pressureNode string
	var peak bool
	pressure := &cobra.Command{
		Use:     constants.PressureMetric + " [filename]",
		Short:   "Review queue and breaker usage, rejections and trips",
		Long:    "Rank thread pools and circuit breakers by new events and totals across the last 60 recorded samples. Use --metric queue-usage or --metric breaker-memory to chart usage against each limit. Three consecutive increases enable an estimated time to the limit. Use --peak to replay the history of the pool and breaker with the highest percentage in the latest usable sample. The first reading establishes a baseline. Dashes indicate unavailable comparisons. Defaults to the newest recording. No connection is required.",
		Example: "  escope record pressure\n  escope record pressure --peak\n  escope record pressure --metric queue-usage --source write\n  escope record pressure --metric breaker-memory --source parent\n  escope record pressure --metric rejections --source search --node catalog-a",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !monitor.IsPressureMetric(metric) {
				return fmt.Errorf("--metric must be %s", constants.PressureMetricNames)
			}
			name, err := logName(args)
			if err != nil {
				return err
			}
			history, err := record.PressureHistory(name, metric, pressureNode, source)
			if err != nil {
				return err
			}
			if peak {
				history = history.Peaks()
			}
			fmt.Fprint(cmd.OutOrStdout(), ui.FormatPressureHistory(history, "", source))
			return nil
		},
	}
	pressure.Flags().BoolVar(&peak, constants.PressurePeakFlag, false, "Show history for the last observed busiest pool and breaker by usage percentage")
	pressure.Flags().StringVar(&metric, "metric", constants.PressureMetric, constants.PressureMetricsHelp)
	pressure.Flags().StringVar(&pressureNode, "node", "", "Filter by node name or ID")
	pressure.Flags().StringVar(&source, "source", "", constants.PressureSourceHelp)
	recordCmd.AddCommand(pressure)

	var queryNode, groupBy string
	var minCPU int
	queries := &cobra.Command{
		Use:     constants.RecurringQueriesMetric + " [filename]",
		Short:   "Rank repeated searches during high CPU in a recording",
		Long:    "Find searches with distinct request IDs in multiple high CPU samples across nodes. The default grouping matches exact request bodies. Use --group-by pattern to combine searches with different values, filters or date ranges. The report counts distinct exact fingerprints as variants. It uses the latest 60 JVM samples in a local log. Older recordings without pattern data support exact grouping only. Defaults to the newest recording. No connection is required.",
		Example: "  escope record recurring-queries\n  escope record recurring-queries --node catalog-a --min-cpu 70 --group-by pattern",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := monitor.ValidateQueryGroup(groupBy); err != nil {
				return err
			}
			if minCPU < 0 || minCPU > constants.HundredMultiplier {
				return errors.New(constants.QueryMinCPUError)
			}
			name, err := logName(args)
			if err != nil {
				return err
			}
			history, err := record.JVMHistory(name, queryNode)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), ui.FormatRecurringQueries(history.GroupQueries(minCPU, groupBy)))
			return err
		},
	}
	queries.Flags().StringVar(&queryNode, constants.ShardRowNodeField, "", "Filter by node name or ID")
	queries.Flags().StringVar(&groupBy, constants.QueryGroupFlag, constants.QueryExact, constants.QueryGroupHelp)
	queries.Flags().IntVar(&minCPU, constants.QueryMinCPUFlag, constants.HighCPUThreshold, constants.QueryMinCPUHelp)
	recordCmd.AddCommand(queries)

	var jvmNode, jvmAt string
	jvm := &cobra.Command{
		Use:     constants.JVMField + " [filename]",
		Short:   "Replay CPU, heap and garbage collection pressure",
		Long:    "Chart CPU, JVM heap and GC pressure together per node for the last 60 samples. Collection intervals show sampled net heap changes. Show hot threads and queries from each node’s peak CPU or use --at for a chart column or timestamp. Use --at longest to find each node’s longest sampled search. Defaults to the newest recording. No connection is required.",
		Example: "  escope record jvm\n  escope record jvm --node catalog-a --at peak\n  escope record jvm --node catalog-a --at 14:32:10",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := logName(args)
			if err != nil {
				return err
			}
			history, err := record.JVMHistory(name, jvmNode)
			if err != nil {
				return err
			}
			charts, err := ui.JVMChartsAt(history, jvmAt)
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), ui.FormatJVMHistory(history, ""), charts)
			return nil
		},
	}
	jvm.Flags().StringVar(&jvmAt, constants.JVMAtFlag, constants.JVMPeak, constants.JVMAtHelp)
	jvm.Flags().StringVar(&jvmNode, "node", "", "Filter by node name or ID")
	recordCmd.AddCommand(jvm)
}
