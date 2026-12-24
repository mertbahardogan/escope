package index

import (
	"fmt"

	"github.com/mertbahardogan/escope/internal/indexsession"
	"github.com/spf13/cobra"
)

var useClear bool

var useCmd = &cobra.Command{
	Use:                "use [index-or-alias]",
	Short:              "Remember index/alias for detail subcommands",
	Args:               cobra.MaximumNArgs(1),
	SilenceErrors:      true,
	DisableSuggestions: true,
	Long: `Stores the index or alias in the host config file, keyed by Elasticsearch host URL. Commands like
mapping, settings, analyzer, exists, and cardinality can omit --name/-n when a default is set.

With no arguments: print the current selection. --clear removes default_index for this host (calculator block, if any, is kept).`,
	Example: `  escope index use --help

  escope index use
  escope index use my-index
  escope index use --clear`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if useClear && len(args) > 0 {
			return fmt.Errorf("do not pass an index name with --clear")
		}
		if useClear {
			if err := indexsession.Clear(); err != nil {
				return err
			}
			fmt.Println("Cleared selected index for this host.")
			return nil
		}
		if len(args) == 0 {
			msg, err := indexsession.DescribeCurrent()
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		}
		if err := indexsession.WriteSelectedIndex(args[0]); err != nil {
			return err
		}
		fmt.Printf("Selected index for detail commands: %s\n", args[0])
		return nil
	},
}

func init() {
	indexCmd.AddCommand(useCmd)
	useCmd.Flags().BoolVar(&useClear, "clear", false, "Clear default index")
}
