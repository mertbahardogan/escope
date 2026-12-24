package record

import (
	"fmt"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/constants"
	intrec "github.com/mertbahardogan/escope/internal/record"
	"github.com/spf13/cobra"
)

var recordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record hot threads, shard activity, node metrics, request pressure and vector cache demand",
	Long:  "Run a background sampler that appends cluster snapshots to a desktop log. The sampler PID and log path are kept in a separate session file alongside the host config file. Set --interval in seconds when starting the sampler.",
	Example: `  escope record start
  escope record stop`,
}

var recordStartCmd = &cobra.Command{
	Use:     "start",
	Short:   "Start background recording to a desktop log file",
	Long:    "Sample hot threads, query summaries and pattern identifiers, shard activity, node metrics, thread pool rejections, circuit breaker trips and vector page cache percentages at the requested interval in seconds. The sampler PID and log path are stored separately alongside the host config file.",
	Example: "  escope record start --alias prod --interval 30",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return intrec.StartRecording(cmd)
	},
}

var recordStopCmd = &cobra.Command{
	Use:     "stop",
	Short:   "Stop background recording",
	Long:    "Stop the background sampler using its session file. The sampler checks the session once per second. No cluster connection is required.",
	Example: "  escope record stop",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := intrec.StopRecording(); err != nil {
			return err
		}
		fmt.Println("The sampler will finish and close its log shortly.")
		return nil
	},
}

var recordDaemonCmd = &cobra.Command{
	Use:    "daemon",
	Short:  "Internal sampler process (do not run directly)",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := intrec.ApplyDaemonConnection(cmd); err != nil {
			return err
		}
		logPath, err := cmd.Flags().GetString("log")
		if err != nil {
			return err
		}
		if logPath == "" {
			return fmt.Errorf("--log is required")
		}
		intervalSec, err := cmd.Flags().GetInt("interval")
		if err != nil {
			return err
		}
		if err := intrec.ValidateRecordIntervalSeconds(intervalSec); err != nil {
			return err
		}
		return intrec.RunDaemon(logPath, intervalSec)
	},
}

func init() {
	recordStartCmd.Flags().Int("interval", constants.RecordIntervalSeconds, "Sample interval in seconds between ticks")
	recordDaemonCmd.Flags().String("log", "", "Log file path")
	recordDaemonCmd.Flags().Int("interval", constants.RecordIntervalSeconds, "Sample interval in seconds")
	_ = recordDaemonCmd.MarkFlagRequired("log")
	recordCmd.AddCommand(recordStartCmd)
	recordCmd.AddCommand(recordStopCmd)
	recordCmd.AddCommand(recordDaemonCmd)
	core.RootCmd.AddCommand(recordCmd)
}
