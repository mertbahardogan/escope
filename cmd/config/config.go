package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/spf13/cobra"
)

var (
	cfgHost        string
	cfgDisplayName string
	cfgUsername    string
	cfgPassword    string
	cfgSecure      bool
	cfgAlias       string
	clearConfig    bool
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Save or clear Elasticsearch connections",
	Long:  "Save a connection and optional display name in the host config file, keyed by alias. Use --display-name with an existing alias to change only its label. Use an HTTP or HTTPS URL without embedded credentials. The default connection timeout is five seconds.",
	Example: `  escope config --alias catalog --host http://localhost:19200 --display-name "Product catalog"
  escope config --alias catalog --display-name "Search catalog"`,
	SilenceErrors: true,
	Args:          cobra.NoArgs,
	RunE: func(cmdx *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		if clearConfig {
			if err := configService.ClearConfig(); err != nil {
				return fmt.Errorf("failed to clear config: %w", err)
			}
			fmt.Println("Connection config cleared.")
			return nil
		}

		if strings.TrimSpace(cfgAlias) == "" || strings.ContainsAny(cfgAlias, "\r\n") {
			return fmt.Errorf("specify --alias to name this connection")
		}

		displayName := strings.TrimSpace(cfgDisplayName)
		if strings.ContainsAny(displayName, "\r\n") {
			return fmt.Errorf("display name must fit on one line")
		}
		if cmdx.Flags().Changed(constants.DisplayNameFlag) && !cmdx.Flags().Changed("host") && !cmdx.Flags().Changed("username") && !cmdx.Flags().Changed("password") && !cmdx.Flags().Changed("secure") {
			cfg, err := config.Load()
			if err != nil {
				return fmt.Errorf("failed to load configuration: %w", err)
			}
			existing, ok := cfg.Hosts[cfgAlias]
			if !ok {
				return fmt.Errorf("specify --host to add a new connection")
			}
			existing.DisplayName = displayName
			cfg.Hosts[cfgAlias] = existing
			if err = config.Save(cfg); err != nil {
				return fmt.Errorf("failed to update display name: %w", err)
			}
			fmt.Printf("Display name updated for '%s'.\n", cfgAlias)
			return nil
		}
		if !cmdx.Flags().Changed(constants.DisplayNameFlag) {
			if previous, err := config.LoadHost(cfgAlias); err == nil {
				displayName = previous.DisplayName
			}
		}
		c := config.ConnectionConfig{
			DisplayName: displayName,
			Host:        cfgHost,
			Username:    cfgUsername,
			Password:    cfgPassword,
			Secure:      cfgSecure,
		}

		fmt.Println(constants.MsgConnectionTesting)
		if err := configService.SaveHost(cfgAlias, c); err != nil {
			return err
		}
		fmt.Println(constants.MsgConnectionTestPassed)

		aliases, _ := configService.ListHosts()
		if len(aliases) == 1 {
			fmt.Printf("Host '%s' saved successfully and set as active host.\n", cfgAlias)
		} else {
			fmt.Printf("Host '%s' saved successfully.\n", cfgAlias)
		}
		return nil
	},
}

var configGetCmd = &cobra.Command{
	Use:     "get [alias]",
	Short:   "Show saved connection configuration for a specific host",
	Long:    "Read a connection from the host config file by alias.",
	Example: "  escope config get prod",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		var alias string
		if len(args) > 0 {
			alias = args[0]
		} else {
			aliases, err := configService.ListHosts()
			if err != nil {
				return fmt.Errorf("failed to list hosts: %w", err)
			}

			if len(aliases) == 0 {
				fmt.Println("No hosts configured.")
				return nil
			}

			if len(aliases) == 1 {
				alias = aliases[0]
			} else {
				fmt.Println("Multiple hosts configured. Please specify an alias:")
				for _, a := range aliases {
					fmt.Printf("  - %s\n", a)
				}
				return nil
			}
		}

		savedConfig, err := configService.LoadHost(alias)
		if err != nil {
			return fmt.Errorf("cannot load host %q: %w", alias, err)
		}

		fmt.Printf("Configuration for host '%s':\n", alias)
		if savedConfig.DisplayName != "" {
			fmt.Printf("Display name: %s\n", savedConfig.DisplayName)
		}
		fmt.Printf(constants.MsgHostLabel+"\n", savedConfig.Host)

		if savedConfig.Secure {
			fmt.Printf(constants.MsgUsernameLabel+"\n", savedConfig.Username)
			if savedConfig.Password != "" {
				fmt.Printf(constants.MsgPasswordLabel+"\n", constants.MsgPasswordHidden)
			} else {
				fmt.Printf(constants.MsgPasswordLabel+"\n", constants.MsgPasswordNotSet)
			}
		}

		fmt.Printf(constants.MsgSecureLabel+"\n", savedConfig.Secure)
		return nil
	},
}

var configClearCmd = &cobra.Command{
	Use:     "clear",
	Short:   "Clear saved connection configuration",
	Long:    "Remove the host config file, including saved aliases, settings and sessions keyed by host URL.",
	Example: "  escope config clear",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		if err := configService.ClearConfig(); err != nil {
			return fmt.Errorf("failed to clear config: %w", err)
		}
		fmt.Println("All configurations cleared.")
		return nil
	},
}

var configSwitchCmd = &cobra.Command{
	Use:     "switch <alias>",
	Short:   "Switch to a specific host alias",
	Long:    "Change the active connection by alias in the host config file.",
	Example: "  escope config switch prod",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()
		alias := args[0]

		if err := configService.SetActiveHost(alias); err != nil {
			return fmt.Errorf("failed to switch to host '%s': %w", alias, err)
		}

		fmt.Printf("Switched to host '%s'.\n", alias)
		return nil
	},
}

var configCurrentCmd = &cobra.Command{
	Use:     "current",
	Short:   "Show currently active host",
	Long:    "Show the active alias from the host config file.",
	Example: "  escope config current",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		activeHost, err := configService.GetActiveHost()
		if err != nil {
			return fmt.Errorf("failed to get active host: %w", err)
		}

		if activeHost == "" {
			fmt.Println("No active host set.")
			fmt.Println("Use 'escope config switch <alias>' to set an active host.")
			return nil
		}

		fmt.Printf("Active host alias: %s\n", activeHost)
		return nil
	},
}

var configListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List all configured hosts",
	Long:    "List connection aliases from the host config file.",
	Example: "  escope config list",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		aliases, err := configService.ListHosts()
		if err != nil {
			return fmt.Errorf("failed to list hosts: %w", err)
		}

		if len(aliases) == 0 {
			fmt.Println("No hosts configured.")
			fmt.Println("Use 'escope config --alias <name> --host <url>' to add a host.")
			return nil
		}

		fmt.Println("Configured hosts:")
		for _, alias := range aliases {
			fmt.Printf("  - %s\n", alias)
		}
		return nil
	},
}

var configDeleteCmd = &cobra.Command{
	Use:     "delete <alias>",
	Short:   "Delete a specific host by alias",
	Long:    "Remove a connection by alias from the host config file.",
	Example: "  escope config delete prod",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()
		alias := args[0]

		if err := configService.DeleteHost(alias); err != nil {
			return fmt.Errorf("failed to delete host '%s': %w", alias, err)
		}
		fmt.Printf("Host '%s' deleted successfully.\n", alias)
		return nil
	},
}

var configTimeoutCmd = &cobra.Command{
	Use:     "timeout [seconds]",
	Short:   "Set or get connection timeout",
	Long:    "Read or set the application timeout in seconds in the host config file.",
	Example: "  escope config timeout 30",
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		configService := services.NewConfigService()

		if len(args) == 0 {
			timeout, err := configService.GetConnectionTimeout()
			if err != nil {
				return fmt.Errorf("failed to get connection timeout: %w", err)
			}
			fmt.Printf("Current connection timeout: %d seconds\n", timeout)
			return nil
		}

		timeoutStr := args[0]
		timeout, err := strconv.Atoi(timeoutStr)
		if err != nil {
			return fmt.Errorf("invalid timeout value '%s'. Must be a number", timeoutStr)
		}

		if timeout <= 0 {
			return fmt.Errorf("timeout must be greater than 0")
		}

		if err := configService.SetConnectionTimeout(timeout); err != nil {
			return fmt.Errorf("failed to set connection timeout: %w", err)
		}

		fmt.Printf("Connection timeout set to %d seconds.\n", timeout)
		return nil
	},
}

func init() {
	configCmd.Flags().StringVar(&cfgDisplayName, constants.DisplayNameFlag, "", "Dashboard display name for this alias")
	configCmd.Flags().StringVar(&cfgHost, "host", "", "Elasticsearch host address (required)")
	configCmd.Flags().StringVar(&cfgUsername, "username", "", "Username (required in secure mode)")
	configCmd.Flags().StringVar(&cfgPassword, "password", "", "Password (required in secure mode)")
	configCmd.Flags().BoolVar(&cfgSecure, "secure", false, "Connect with username and password (default: false)")
	configCmd.Flags().StringVar(&cfgAlias, "alias", "", "Host alias name (required)")
	configCmd.Flags().BoolVar(&clearConfig, "clear", false, "Clear saved connection config")

	configCmd.AddCommand(configGetCmd)
	configCmd.AddCommand(configClearCmd)
	configCmd.AddCommand(configSwitchCmd)
	configCmd.AddCommand(configCurrentCmd)
	configCmd.AddCommand(configListCmd)
	configCmd.AddCommand(configDeleteCmd)
	configCmd.AddCommand(configTimeoutCmd)
	core.RootCmd.AddCommand(configCmd)
}
