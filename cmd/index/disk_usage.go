package index

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var diskUsageCmd = &cobra.Command{
	Use:     "disk-usage",
	Short:   "Estimate disk usage by field",
	Long:    "Run Elasticsearch _disk_usage with run_expensive_tasks=true. This can consume substantial CPU and disk I/O on every matching shard. Use --name or the default index or alias saved in the host config file for the current host URL.",
	Example: "  escope index disk-usage --name orders",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		flagName, _ := cmd.Flags().GetString(constants.NameField)
		target := resolveIndexName(flagName)
		if target == "" {
			return indexNameRequired()
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), constants.DiskUsageTimeoutSeconds*time.Second)
		defer cancel()
		client := elastic.NewClientWrapper(connection.GetClient())
		report, err := services.NewIndexService(client).GetDiskUsage(ctx, target)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "Shards  %d/%d successful, %d failed\n", report.Shards.Successful, report.Shards.Total, report.Shards.Failed)
		headers := []string{"Field", "Total", "Inverted", "Stored", "Doc values", "Skipper", "Points", "Norms", "Term vectors", "kNN", "Bloom"}
		formatter := ui.NewGenericTableFormatter()
		size := util.FormatBytes
		for _, name := range slices.Sorted(maps.Keys(report.Indices)) {
			index := report.Indices[name]
			fmt.Fprintf(out, "\n%s  Store %s  Estimated fields %s\n", name, size(index.Store), size(index.AllFields.Total))
			fields := slices.SortedFunc(maps.Keys(index.Fields), func(a, b string) int {
				if order := cmp.Compare(index.Fields[b].Total, index.Fields[a].Total); order != 0 {
					return order
				}
				return strings.Compare(a, b)
			})
			rows := make([][]string, 0, len(fields))
			for _, field := range fields {
				f := index.Fields[field]
				rows = append(rows, []string{field, size(f.Total), size(f.Inverted.Total), size(f.Stored), size(f.DocValues), size(f.Skipper), size(f.Points), size(f.Norms), size(f.TermVectors), size(f.KNN), size(f.Bloom)})
			}
			fmt.Fprint(out, formatter.FormatTable(headers, rows))
		}
		return nil
	},
}

func init() {
	diskUsageCmd.Flags().StringP(constants.NameField, "n", "", "Index, alias or data stream to analyze")
	indexCmd.AddCommand(diskUsageCmd)
}
