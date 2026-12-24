package shard

import (
	"fmt"

	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var distributionCmd = &cobra.Command{
	Use:                "dist",
	Short:              "Show shard distribution analysis across nodes",
	Long:               "Compare shard counts and storage across Elasticsearch nodes.",
	Example:            "  escope shard dist",
	Args:               cobra.NoArgs,
	SilenceErrors:      true,
	DisableSuggestions: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		shardService := services.NewShardService(client)
		nodeService := services.NewNodeService(client)

		shards, err := util.ExecuteWithTimeout(shardService.GetAllShardInfos)
		if err != nil {
			return err
		}

		nodesInfo, err := util.ExecuteWithTimeout(nodeService.GetNodesInfo)
		if err != nil {
			return err
		}
		ipToName := make(map[string]string)
		for _, node := range nodesInfo {
			ipToName[node.IP] = node.Name
		}
		nodeShards := make(map[string][]models.ShardInfo)
		for _, s := range shards {
			if s.State != "STARTED" || s.IP == constants.DashString || util.IsSystemIndex(s.Index) {
				continue
			}
			nodeShards[s.IP] = append(nodeShards[s.IP], s)
		}

		var nodeIPs []string
		for ip := range nodeShards {
			nodeIPs = append(nodeIPs, ip)
		}
		util.SortStrings(nodeIPs, util.Ascending)

		headers := []string{"Shards", "Index", "IP", "Node Name"}
		formatter := ui.NewGenericTableFormatter()

		var allShards []models.ShardInfo
		for _, nodeIP := range nodeIPs {
			shardsForNode := nodeShards[nodeIP]
			util.SortShardsByTypeAndIndex(shardsForNode)
			allShards = append(allShards, shardsForNode...)
		}

		var tableRows [][]string
		var lastIP string
		for _, s := range allShards {
			if lastIP != "" && lastIP != s.IP {
				separatorRow := []string{"---", "---", "---", "---"}
				tableRows = append(tableRows, separatorRow)
			}
			lastIP = s.IP

			shardType := "Primary-" + s.Shard
			if s.Prirep == "r" {
				shardType = "Replica-" + s.Shard
			}

			nodeName := ipToName[s.IP]
			if nodeName == "" {
				nodeName = "unknown"
			}
			row := []string{
				shardType,
				s.Index,
				s.IP,
				nodeName,
			}
			tableRows = append(tableRows, row)
		}
		fmt.Print(formatter.FormatTable(headers, tableRows))
		return nil
	},
}

func init() {
	shardCmd.AddCommand(distributionCmd)
}
