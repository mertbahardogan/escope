package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/record"
	"github.com/mertbahardogan/escope/internal/webui"
	"github.com/spf13/cobra"
)

var (
	port uint16
	bind string
)

var webCmd = &cobra.Command{
	Use:     "web",
	Aliases: []string{"webui"},
	Short:   "Explore Elasticsearch clusters in a local web dashboard",
	Long:    "Explore all aliases in the host config file on one graph, or limit the dashboard to --alias or --host. The dashboard listens on loopback by default. Only use --bind on a trusted private network. Anyone who can reach the dashboard can view data and use all management tools. Connections are keyed by alias in the host config file. Default indices and calculator snapshots use the host URL. Recording uses a separate PID and log file session. History stays in the browser. With no saved hosts, add your first connection from the dashboard.",
	Example: `  escope web
  escope web --alias prod --port 9090
  escope web --host http://localhost:9200
  escope web --bind 192.168.1.10`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ip := net.ParseIP(bind)
		if ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
			return errors.New(constants.WebInvalidBind)
		}
		targets, err := connections(cmd)
		if err != nil {
			return err
		}
		access := webui.Access{}
		timeout := constants.DefaultTimeout
		if configured, err := config.GetConnectionTimeout(); err == nil && configured > 0 {
			timeout = configured
		}
		if !cmd.Flags().Changed("alias") && !cmd.Flags().Changed("host") {
			access.Reload = savedClusters
		}
		access.StartRecording = record.DashboardStarter(cmd)
		return serve(cmd, ip, webui.Handler(targets, time.Duration(timeout)*time.Second, ip.String(), access))
	},
}

func connections(cmd *cobra.Command) ([]webui.Cluster, error) {
	flags := cmd.Root().PersistentFlags()
	alias, _ := flags.GetString("alias")
	host, _ := flags.GetString("host")
	if alias != "" || host != "" {
		if err := connection.ApplyPersistentConnection(cmd); err != nil {
			return nil, err
		}
		displayName := ""
		if alias == "" {
			alias = constants.WebDirectHost
		} else {
			displayName = connection.GetSavedConfig(alias).DisplayName
		}
		return []webui.Cluster{{Alias: alias, DisplayName: displayName, Host: connection.CurrentHost(), Client: connection.GetClient()}}, nil
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return savedClusters(cfg), nil
}

func savedClusters(cfg config.HostConfig) []webui.Cluster {
	names := make([]string, 0, len(cfg.Hosts))
	for name := range cfg.Hosts {
		names = append(names, name)
	}
	slices.Sort(names)
	if active := slices.Index(names, cfg.ActiveHost); active > 0 {
		copy(names[1:active+1], names[:active])
		names[0] = cfg.ActiveHost
	}
	targets := make([]webui.Cluster, 0, len(names))
	for _, name := range names {
		targets = append(targets, webui.SavedCluster(name, cfg.Hosts[name]))
	}
	return targets
}

func serve(cmd *cobra.Command, ip net.IP, handler http.Handler) error {
	listener, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(int(port))))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: constants.WebHeaderTimeoutSeconds * time.Second,
		IdleTimeout:       constants.WebIdleTimeoutSeconds * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	if !ip.IsLoopback() {
		cmd.Println(constants.WebNetworkWarning)
	}
	fmt.Fprintf(cmd.OutOrStdout(), constants.WebStartFormat, listener.Addr())
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), constants.WebShutdownSeconds*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func init() {
	webCmd.Flags().StringVar(&bind, constants.WebBindFlag, constants.WebHost, "Local IP to listen on (use a private IP only on a trusted network)")
	webCmd.Flags().Uint16Var(&port, constants.WebPortFlag, constants.WebPort, "Local HTTP port (0 selects a free port)")
	core.RootCmd.AddCommand(webCmd)
}
