package shard

import (
	"fmt"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/cmd/sort"
	"github.com/mertbahardogan/escope/cmd/system"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"

	"github.com/spf13/cobra"
)

var shardCmd = &cobra.Command{
	Use:                "shard",
	Short:              "Show shard usage and unassigned shard info",
	Long:               "List primary and replica shards with their allocation state, node and store size.",
	Example:            "  escope shard --alias prod",
	SilenceErrors:      true,
	DisableSuggestions: true,
	Args:               cobra.ExactArgs(0),
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		shardService := services.NewShardService(client)

		shards, err := util.ExecuteWithTimeout(shardService.GetAllShardInfos)
		if err != nil {
			return err
		}

		var filteredShards []models.ShardInfo
		for _, s := range shards {
			if !util.IsSystemIndex(s.Index) {
				filteredShards = append(filteredShards, s)
			}
		}

		headers := []string{"Shard", "Type", "State", "Size", "Node IP", "Index"}
		rows := make([][]string, 0, len(filteredShards))

		for _, s := range filteredShards {
			typeStr := util.ConvertShardName(s.Prirep)
			row := []string{
				s.Shard,
				typeStr,
				s.State,
				s.Store,
				s.IP,
				s.Index,
			}
			rows = append(rows, row)
		}

		formatter := ui.NewGenericTableFormatter()
		fmt.Print(formatter.FormatTable(headers, rows))
		fmt.Printf("Total: %d shards\n", len(filteredShards))
		return nil
	},
}

func init() {
	core.RootCmd.AddCommand(shardCmd)

	system.NewSystemCommand(shardCmd, "shard")
	sort.NewSortCommand(shardCmd, "shard")
}
