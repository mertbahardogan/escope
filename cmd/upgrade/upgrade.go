package upgrade

import (
	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/upgrade"
	"github.com/spf13/cobra"
)

var upgradeCmd = &cobra.Command{
	Use:     "upgrade",
	Short:   "Upgrade escope to the latest version",
	Long:    "Check for updates and upgrade escope using go install. The installed version is stored in the host config file for the application.",
	Example: "  escope upgrade",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return upgrade.CheckAndUpgrade()
	},
}

func init() {
	core.RootCmd.AddCommand(upgradeCmd)
}
