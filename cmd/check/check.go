package check

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var (
	duration string
	interval string
)

var checkCmd = &cobra.Command{
	Use:           "check",
	Short:         "Check cluster health metrics",
	Long:          "Check cluster health, node resources, shard allocation and index performance. Specify a positive duration to collect multiple samples.",
	Example:       "  escope check --duration 5m --interval 10s",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		checkService := services.NewCheckService(client)
		formatter := ui.NewCheckFormatter()

		if duration != "" {
			return runContinuousCheck(cmd.Context(), checkService, formatter)
		}

		return runSingleCheck(checkService, formatter)
	},
}

func runSingleCheck(checkService services.CheckService, formatter *ui.CheckFormatter) error {
	clusterHealth, err := util.ExecuteWithTimeout(checkService.GetClusterHealthCheck)
	if err != nil {
		return fmt.Errorf("cluster health check failed: %w", err)
	}

	var failures []error
	collect := func(err error, operation string) {
		if err != nil {
			failures = append(failures, fmt.Errorf("%s failed: %w", operation, err))
		}
	}

	nodeHealths, err := util.ExecuteWithTimeout(checkService.GetNodeHealthCheck)
	collect(err, "Node health check")

	shardHealth, err := util.ExecuteWithTimeout(checkService.GetShardHealthCheck)
	collect(err, "Shard health check")

	shardWarnings, err := util.ExecuteWithTimeout(checkService.GetShardWarningsCheck)
	collect(err, "Shard warnings check")

	indexHealths, err := util.ExecuteWithTimeout(checkService.GetIndexHealthCheck)
	collect(err, "Index health check")

	resourceUsage, err := util.ExecuteWithTimeout(checkService.GetResourceUsageCheck)
	collect(err, "Resource usage check")

	performance, err := util.ExecuteWithTimeout(checkService.GetPerformanceCheck)
	collect(err, "Performance check")

	nodeBreakdown, err := util.ExecuteWithTimeout(checkService.GetNodeBreakdown)
	collect(err, "Node breakdown check")

	segmentWarnings, err := util.ExecuteWithTimeout(checkService.GetSegmentWarningsCheck)
	collect(err, "Segment warnings check")

	scaleWarnings, err := util.ExecuteWithTimeout(checkService.GetScaleWarningsCheck)
	collect(err, "Scale warnings check")

	indicesWithoutAlias, err := util.ExecuteWithTimeout(checkService.GetIndicesWithoutAliasInfo)
	collect(err, "Indices without alias check")

	output := formatter.FormatCheckReport(
		clusterHealth,
		nodeHealths,
		shardHealth,
		shardWarnings,
		indexHealths,
		resourceUsage,
		performance,
		nodeBreakdown,
		segmentWarnings,
		scaleWarnings,
		indicesWithoutAlias,
	)
	fmt.Print(output)
	return errors.Join(failures...)
}

func runContinuousCheck(ctx context.Context, checkService services.CheckService, formatter *ui.CheckFormatter) error {
	durationTime, err := time.ParseDuration(duration)
	if err != nil {
		return fmt.Errorf("invalid duration: %w", err)
	}

	intervalTime := time.Duration(constants.DefaultInterval) * time.Second
	if interval != "" {
		intervalTime, err = time.ParseDuration(interval)
		if err != nil {
			return fmt.Errorf("invalid interval: %w", err)
		}
	}

	monitoringService := services.NewMonitoringService(checkService)

	result, err := monitoringService.MonitorCluster(ctx, durationTime, intervalTime)
	if err != nil {
		return fmt.Errorf("monitoring failed: %w", err)
	}

	if result.SampleCount == 0 {
		return fmt.Errorf("no samples collected during monitoring period")
	}
	for _, issue := range result.Issues {
		fmt.Printf("%s: %s\n", issue.Severity, issue.Description)
	}
	return runSingleCheck(checkService, formatter)
}

func init() {
	checkCmd.Flags().StringVarP(&duration, "duration", "d", "", "Duration for continuous monitoring (e.g., 1m, 5m, 1h)")
	checkCmd.Flags().StringVarP(&interval, "interval", "i", "",
		"Sampling interval for continuous monitoring (e.g., 5s, 10s, 1m, default: 2s)")

	core.RootCmd.AddCommand(checkCmd)
}
