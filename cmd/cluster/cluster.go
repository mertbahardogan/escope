package cluster

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/ui/tui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var clusterCmd = &cobra.Command{
	Use:           "cluster",
	Short:         "Show detailed cluster health information",
	Long:          "Show cluster health, node resources, shard allocation and a ranked CPU hot-thread sample.",
	Example:       "  escope cluster --alias prod",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		clusterService := services.NewClusterService(client)

		if err := tui.RunClusterTUI(clusterService); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Hot threads")
		raw, err := util.ExecuteWithTimeout(func(ctx context.Context) (string, error) {
			return monitor.HotThreads(ctx, connection.GetClient(), "", constants.CPUField)
		})
		if err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), constants.HotThreadsUnavailable)
			return nil
		}
		var history monitor.History
		history.Add(monitor.ParseThreads(raw))
		fmt.Fprint(cmd.OutOrStdout(), ui.FormatThreads(&history, ""))
		return nil
	},
}

func init() {
	core.RootCmd.AddCommand(clusterCmd)
	clusterCmd.AddCommand(&cobra.Command{
		Use:     "ping",
		Args:    cobra.NoArgs,
		Short:   "Test the Elasticsearch connection",
		Long:    "Check that the selected Elasticsearch host responds to a ping with the current connection settings.",
		Example: "  escope cluster ping --alias catalog",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := util.ExecuteWithTimeout(func(ctx context.Context) (bool, error) { return monitor.Ping(ctx, connection.GetClient()) })
			if err == nil {
				fmt.Fprintln(cmd.OutOrStdout(), "Connection successful.")
			}
			return err
		},
	})
}
