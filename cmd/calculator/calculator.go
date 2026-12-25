package calculator

import (
	"fmt"
	"os"
	"strings"

	"github.com/mertbahardogan/escope/cmd/core"
	escalc "github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/calculatorsession"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/indexsession"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/ui/tui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var (
	fromCluster  bool
	fromSnapshot bool
	clearSession bool
)

var calculatorCmd = &cobra.Command{
	Use:     "calculator",
	Aliases: []string{"calc"},
	Short:   "Interactive cluster sizing calculator; save with ctrl+s",
	Long: "Interactive sizing calculator: edit numeric inputs, summary tables, shard/replica placement,\n" +
		"per-data-node RAM chart (JVM vs OS cache, heap detail), and utilization hints.\n" +
		"Throughput is in rps (requests/s); the first field is data nodes (total = data + dedicated masters).\n" +
		"Set dimensions for kNN estimates. Use left/right to change quantization and whether the primary size includes vectors.\n" +
		"Page-cache vs data coverage is derived from RAM/disk per node and data on each node.\n\n" +
		"Field values, focus, and scroll are stored in the host config file under sessions keyed by host URL\n" +
		"(same host key as `escope index use` default index).\n" +
		"Nothing is written automatically: press ctrl+s to save. With no flags, the last saved snapshot for this host is restored when present; otherwise built-in default numbers are used.\n" +
		"--index loads live cache fit and mapped vector fields. Choose one with --field for the editable HNSW model.\n" +
		"--from-cluster pre-fills from the live cluster (and refines with 'escope index use' default index when set).\n" +
		"--snapshot loads only from a stored snapshot and exits with an error if none exists for this host.\n" +
		"--clear (or the single argument clear) removes the calculator snapshot for the current host (or the host entry if no default index).\n\n" +
		"Use only one of --clear, --snapshot and --from-cluster.",
	Example: `  escope calculator --help

  escope calculator

  escope calculator --from-cluster
  escope calculator from-cluster
  escope calculator --index example-v1 --field embedding

  escope calculator --snapshot

  escope calculator --clear
  escope calculator clear`,
	Args:          cobra.MaximumNArgs(1),
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		fc, fs, clr := parseCalculatorRunFlags(cmd, args)
		idx, _ := cmd.Flags().GetString(constants.IndexField)
		selected, _ := cmd.Flags().GetString(constants.CalculatorFieldFlag)
		fc = fc || idx != "" || selected != ""
		if len(args) > 0 && !strings.EqualFold(args[0], "clear") && !strings.EqualFold(args[0], "from-cluster") {
			return fmt.Errorf("unknown calculator option %q", args[0])
		}
		if clr && (fc || fs) || fc && fs {
			return fmt.Errorf("use only one of --clear, --snapshot and --from-cluster")
		}
		if clr {
			if err := calculatorsession.Clear(); err != nil {
				return err
			}
			fmt.Println("Cleared saved snapshot.")
			return nil
		}

		var seed *escalc.Inputs
		var liveStats *models.ClusterStats
		var live *monitor.IndexSizing
		if fc {
			in, st, report, err := loadSeedFromLiveCluster(idx, selected)
			if err != nil {
				return fmt.Errorf("failed to load cluster stats: %w", err)
			}
			seed, liveStats, live = in, st, report
		}

		header := buildCalculatorHeader(cmd, liveStats)
		if live != nil {
			if stat, err := os.Stdout.Stat(); err == nil && stat.Mode()&os.ModeCharDevice == 0 {
				fmt.Fprint(cmd.OutOrStdout(), ui.FormatIndexSizing(live))
				return nil
			}
			if header == nil {
				header = &tui.CalculatorHeader{}
			}
			header.Index = live
		}
		return tui.RunCalculatorTUI(seed, fs, header)
	},
}

func parseCalculatorRunFlags(cmd *cobra.Command, args []string) (fromCluster, fromSnapshot, clearSession bool) {
	fromCluster, _ = cmd.Flags().GetBool("from-cluster")
	fromSnapshot, _ = cmd.Flags().GetBool("snapshot")
	clearSession, _ = cmd.Flags().GetBool("clear")
	if len(args) == 1 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "clear":
			clearSession = true
		case "from-cluster":
			fromCluster = true
		}
	}
	return fromCluster, fromSnapshot, clearSession
}

func indexSizing(idx, selected string, reserve *float64) (*monitor.IndexSizing, error) {
	ctx, cancel := util.CreateTimeoutContext()
	defer cancel()
	return monitor.LoadIndexSizing(ctx, elastic.NewClientWrapper(connection.GetClient()), idx, selected, reserve)
}

func loadSeedFromLiveCluster(idx, selected string) (*escalc.Inputs, *models.ClusterStats, *monitor.IndexSizing, error) {
	explicit := idx != "" || selected != ""
	if idx == "" {
		idx, _ = indexsession.ReadSelectedIndex()
	}
	if idx != "" || explicit {
		p, err := indexSizing(idx, selected, nil)
		if err == nil {
			return &p.Inputs, p.Stats, p, nil
		}
		if explicit {
			return nil, nil, nil, err
		}
		fmt.Fprintf(os.Stderr, "calculator: could not apply default index %q (using cluster-wide stats): %v\n", idx, err)
	}
	client := elastic.NewClientWrapper(connection.GetClient())
	stats, err := util.ExecuteWithTimeout(services.NewClusterService(client).GetClusterStats)
	if err != nil {
		return nil, nil, nil, err
	}
	return escalc.FromStats(stats), stats, nil, nil
}

func buildCalculatorHeader(cmd *cobra.Command, st *models.ClusterStats) *tui.CalculatorHeader {
	flags := cmd.Root().PersistentFlags()
	alias, _ := flags.GetString("alias")
	if alias == "" && !flags.Changed("host") {
		alias, _ = config.GetActiveHost()
	}
	if alias == "" {
		return nil
	}
	status := ""
	if st != nil && st.Status != "" {
		status = st.Status
	} else {
		client := elastic.NewClientWrapper(connection.GetClient())
		svc := services.NewClusterService(client)
		h, err := util.ExecuteWithTimeout(svc.GetClusterHealth)
		if err == nil && h != nil {
			status = h.Status
		}
	}
	return &tui.CalculatorHeader{HostAlias: alias, Status: status}
}

func init() {
	calculatorCmd.Flags().String(constants.IndexField, "", "Load a live index or alias and its vector mappings")
	calculatorCmd.Flags().String(constants.CalculatorFieldFlag, "", "Mapped HNSW field for the editable model (path or index/path)")
	calculatorCmd.Flags().BoolVar(&fromCluster, "from-cluster", false,
		"Pre-fill from live cluster stats; optional default index from 'escope index use' refines shards, size, and docs")
	calculatorCmd.Flags().BoolVar(&fromSnapshot, "snapshot", false,
		"Load inputs only from stored snapshot for this host; fails if none exists")
	calculatorCmd.Flags().BoolVar(&clearSession, "clear", false,
		"Remove calculator snapshot for the current host; does not start the interactive session")
	core.RootCmd.AddCommand(calculatorCmd)
}
