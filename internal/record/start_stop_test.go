package record

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/spf13/cobra"
)

const (
	samplerHost  = "https://search.example.org"
	samplerAlias = "catalog"
)

func recordingCommand() *cobra.Command {
	root := &cobra.Command{}
	flags := root.PersistentFlags()
	flags.StringP("alias", "a", "", "")
	flags.StringP("host", "H", "", "")
	flags.StringP("username", "u", "", "")
	flags.StringP("password", "p", "", "")
	flags.Bool("secure", false, "")
	cmd := &cobra.Command{}
	cmd.Flags().Int("interval", constants.RecordIntervalSeconds, "")
	root.AddCommand(cmd)
	return cmd
}

func TestDaemonConnectionFromPrivateInput(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(connection.ClearConfig)
	if err := config.SaveHost(samplerAlias, config.ConnectionConfig{Host: samplerHost}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-H", samplerHost, "-u", "reader", "-p", "test pass", "--secure"},
		{"-a", samplerAlias},
		{},
	} {
		connection.ClearConfig()
		cmd := recordingCommand()
		var pipe bytes.Buffer
		if err := json.NewEncoder(&pipe).Encode(args); err != nil {
			t.Fatal(err)
		}
		cmd.SetIn(&pipe)
		if err := ApplyDaemonConnection(cmd); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(daemonChildPersistentArgs(cmd), args) {
			t.Error("sampler flags did not round trip")
		}
		alias, host := clusterLogIdentity(cmd)
		wantAlias := samplerAlias
		if slices.Contains(args, "-H") {
			wantAlias = ""
		}
		if alias != wantAlias || host != samplerHost {
			t.Fatalf("log identity %q %q", alias, host)
		}
	}
	for _, input := range []string{"{", `["--unknown"]`, `["-H","bad-url"]`} {
		cmd := recordingCommand()
		cmd.SetIn(strings.NewReader(input))
		if err := ApplyDaemonConnection(cmd); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestRecordingGuards(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(connection.ClearConfig)
	if err := config.SaveHost(samplerAlias, config.ConnectionConfig{Host: samplerHost}); err != nil {
		t.Fatal(err)
	}
	cmd := recordingCommand()
	start := DashboardStarter(cmd)
	if err := start(samplerAlias, "https://changed.example.org", 0); err == nil || err.Error() != constants.WebBadHost {
		t.Fatalf("stale dashboard started recording: %v", err)
	}
	for _, interval := range []int{0, constants.RecordIntervalMaxSeconds + 1} {
		if err := start(samplerAlias, samplerHost, interval); err == nil || !strings.Contains(err.Error(), "--interval") {
			t.Fatalf("invalid interval: %v", err)
		}
	}
	path, err := DefaultLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = writeSession(&Session{PID: os.Getpid(), LogPath: path}); err != nil {
		t.Fatal(err)
	}
	if err = StartRecording(cmd); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("duplicate start: %v", err)
	}
	status, err := RecordingStatus()
	if err != nil || status.PID != os.Getpid() || status.Active == "" {
		t.Fatalf("status %+v, %v", status, err)
	}
	if err = StopRecording(); err != nil {
		t.Fatal(err)
	}
	if err = StopRecording(); err == nil {
		t.Fatal("no session was active")
	}
}
