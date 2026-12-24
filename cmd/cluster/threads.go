package cluster

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

func NewThreadsCommand() *cobra.Command {
	var node, mode string
	var sample sampling
	cmd := &cobra.Command{
		Use:     "hot-threads",
		Aliases: []string{"threads"},
		Args:    cobra.NoArgs,
		Short:   "Rank hot threads across a cluster or on one node",
		Long:    "Read Elasticsearch hot threads and identify the work in the most frequent stack sample. CPU measures a single core. Repeated samples show peaks, readings at or above 80% CPU and the longest consecutive streak. Use escope record hot-threads for saved history.",
		Example: `  escope cluster hot-threads --alias catalog
  escope node hot-threads --node catalog-a --samples 5 --interval 2s
  escope hot-threads --type mem`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := connection.GetClient()
			id := ""
			if node != "" {
				info, err := util.ExecuteWithTimeout(elastic.NewClientWrapper(client).GetNodesInfo)
				if err != nil {
					return err
				}
				nodes, _ := info[constants.NodesField].(map[string]any)
				for key, raw := range nodes {
					fields, _ := raw.(map[string]any)
					if key == node || fields[constants.NameField] == node {
						id = key
						break
					}
				}
				if id == "" {
					return fmt.Errorf("unknown node %q", node)
				}
			}
			var history monitor.History
			return sample.run(cmd.Context(), func() error {
				raw, err := util.ExecuteWithTimeout(func(ctx context.Context) (string, error) { return monitor.HotThreads(ctx, client, id, mode) })
				if err != nil {
					return err
				}
				report := monitor.ParseThreads(raw)
				history.Add(report)
				if len(report.Rows) == 0 && history.Samples == 1 {
					fmt.Fprintln(cmd.OutOrStdout(), report.Message)
				} else {
					fmt.Fprint(cmd.OutOrStdout(), ui.FormatThreads(&history, ""))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "Node name or ID (default all nodes)")
	cmd.Flags().StringVar(&mode, "type", constants.CPUField, "Measurement (cpu, wait, block, mem)")
	sample.flags(cmd)
	return cmd
}

func init() {
	core.RootCmd.AddCommand(NewThreadsCommand())
	clusterCmd.AddCommand(NewThreadsCommand())
}
