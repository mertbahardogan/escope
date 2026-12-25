package node

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/cmd/cluster"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var nodeGCCmd = &cobra.Command{
	Use:           "gc",
	Short:         "Show garbage collection information for nodes",
	SilenceErrors: true,
	Long:          "Show JVM garbage collection statistics for all nodes or details for one named node. Add --samples and --interval for a shared CPU, heap and GC pressure chart per node with sampled net heap changes during GC intervals. The first sample establishes a baseline. Hot threads and queries default to each node’s peak CPU. Use --at longest for the longest sampled search or give a chart column with --at.",
	Example:       "  escope node gc --name data-node-1\n  escope node gc --samples 12 --interval 5s --at peak",
	Args:          cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		gcService := services.NewGCService(client)
		formatter := ui.NewGCFormatter()

		nodeName, _ := cmd.Flags().GetString("name")

		if nodeName != "" {
			gcInfo, err := util.ExecuteWithTimeout(func(ctx context.Context) (*models.GCInfo, error) {
				return gcService.GetGCInfoForNode(ctx, nodeName)
			})
			if err != nil {
				return err
			}
			output := formatter.FormatGCDetails(*gcInfo)
			fmt.Print(output)
		} else {
			gcInfos, err := util.ExecuteWithTimeout(gcService.GetGCInfo)
			if err != nil {
				return err
			}

			output := formatter.FormatGCTable(gcInfos)
			fmt.Print(output)
		}
		return nil
	},
}

func init() {
	cluster.EnableJVMSampling(nodeGCCmd)
	nodeCmd.AddCommand(nodeGCCmd)
	nodeGCCmd.Flags().String("name", "", "Show detailed GC info for specific node")
}
