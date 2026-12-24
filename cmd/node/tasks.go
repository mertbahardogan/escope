package node

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

func init() {
	var name string
	var queries bool
	cmd := &cobra.Command{
		Use:           "tasks",
		Short:         "Show active Elasticsearch tasks and searches by node",
		Long:          "Read _cat/tasks?detailed=true and group active operations by node. Use --queries to group local shard work by search request and show the longest running searches first. Elapsed time includes waiting. Short searches can finish between samples.",
		Example:       "  escope node tasks\n  escope node tasks --name catalog-a --queries",
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			capture, err := util.ExecuteWithTimeout(func(ctx context.Context) (*monitor.TaskCapture, error) {
				return monitor.LoadTasks(ctx, connection.GetClient())
			})
			if err != nil {
				return err
			}
			output, err := ui.FormatTasks(capture, name, queries)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), output)
			return err
		},
	}
	cmd.Flags().StringVar(&name, constants.NameField, "", "Filter by node name or ID")
	cmd.Flags().BoolVar(&queries, constants.TaskQueriesFlag, false, "Group searches by request and show their target indices")
	nodeCmd.AddCommand(cmd)
}
