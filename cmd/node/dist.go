package node

import (
	"fmt"

	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var nodeDistCmd = &cobra.Command{
	Use:           "dist",
	Short:         "Show node distribution analysis",
	Long:          "Compare shard placement and load across nodes in the selected cluster.",
	Example:       "  escope node dist",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		nodeService := services.NewNodeService(client)

		shardService := services.NewShardService(client)
		shards, err := util.ExecuteWithTimeout(shardService.GetAllShardInfos)
		if err != nil {
			return err
		}

		nodeNameToIP := make(map[string]string)
		for _, shard := range shards {
			if shard.Node != "" && shard.IP != "" && shard.IP != constants.DashString {
				nodeNameToIP[shard.Node] = shard.IP
			}
		}

		nodeStats, err := util.ExecuteWithTimeout(nodeService.GetNodeStats)
		if err != nil {
			return err
		}

		balance, err := util.ExecuteWithTimeout(nodeService.AnalyzeNodeBalance)
		if err != nil {
			return err
		}
		if len(nodeStats) > 0 {
			headers := []string{"Primary", "Replica", "Total", "Indices", "IP", "Name"}
			rows := make([][]string, 0, len(nodeStats))

			for _, stat := range nodeStats {
				nodeName := stat.NodeIP
				nodeIP := nodeNameToIP[nodeName]

				row := []string{
					fmt.Sprintf("%d", stat.PrimaryShards),
					fmt.Sprintf("%d", stat.ReplicaShards),
					fmt.Sprintf("%d", stat.TotalShards),
					fmt.Sprintf("%d", stat.IndexCount),
					nodeIP,
					nodeName,
				}
				rows = append(rows, row)
			}

			formatter := ui.NewGenericTableFormatter()
			fmt.Print(formatter.FormatTable(headers, rows))
			fmt.Println()

			fmt.Printf("Balance Analysis:\n")

			mostLoadedNodeName := balance.MostLoadedNode
			leastLoadedNodeName := balance.LeastLoadedNode
			mostLoadedNodeIP := nodeNameToIP[mostLoadedNodeName]
			leastLoadedNodeIP := nodeNameToIP[leastLoadedNodeName]

			fmt.Printf("Most loaded node: %s - %s (%d shards)\n", mostLoadedNodeName, mostLoadedNodeIP, balance.MaxShards)
			fmt.Printf("Least loaded node: %s - %s (%d shards)\n", leastLoadedNodeName, leastLoadedNodeIP, balance.MinShards)
			fmt.Printf("Balance ratio: %.1f%%\n", balance.BalanceRatio*100)
			fmt.Printf("Status: %s\n", balance.Recommendation)
		} else {
			fmt.Printf("No node statistics available\n")
		}
		return nil
	},
}
