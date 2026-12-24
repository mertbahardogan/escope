package connection

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/spf13/cobra"
)

const (
	activeAlias = "east"
	otherAlias  = "west"
	activeURL   = "https://east.example.org:9200"
	otherURL    = "https://west.example.org:9200"
	directURL   = "http://direct.example.org:9200"
	unsafeURL   = "https://user:private-value@east.example.org"
)

func applyFlags(t *testing.T, args ...string) error {
	t.Helper()
	root := &cobra.Command{}
	flags := root.PersistentFlags()
	for _, name := range []string{"alias", "host", "username", "password"} {
		flags.String(name, "", "")
	}
	flags.Bool("secure", false, "")
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	child := &cobra.Command{}
	root.AddCommand(child)
	return ApplyPersistentConnection(child)
}

func TestConnectionPrecedence(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(ClearConfig)
	active := Config{Host: activeURL, DisplayName: "East"}
	other := Config{Host: otherURL, Username: "saved", Password: "stored", Secure: true}
	direct := Config{Host: directURL, Username: "override", Password: "input", Secure: true}
	hosts := map[string]config.ConnectionConfig{
		activeAlias: config.ConnectionConfig(active),
		otherAlias:  config.ConnectionConfig(other),
	}
	if err := config.Save(config.HostConfig{Hosts: hosts, ActiveHost: activeAlias}); err != nil {
		t.Fatal(err)
	}
	if host, ok := SessionHostURL(); !ok || host != activeURL {
		t.Fatalf("expected session to use active host, got %q", host)
	}
	for _, tc := range []struct {
		name string
		args []string
		want Config
	}{
		{"active host", nil, active},
		{"direct host overrides active", []string{"--host", directURL, "--username", direct.Username, "--password", direct.Password, "--secure"}, direct},
		{"alias overrides flags", []string{"--alias", otherAlias, "--host", directURL, "--username", direct.Username}, other},
		{"direct host clears saved credentials", []string{"--host", directURL}, Config{Host: directURL}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := client
			if err := applyFlags(t, tc.args...); err != nil {
				t.Fatal(err)
			}
			if conf != tc.want {
				t.Errorf("unexpected connection settings for %q", CurrentHost())
			}
			if host, ok := SessionHostURL(); !ok || host != tc.want.Host {
				t.Errorf("unexpected session host %q", host)
			}
			if current := GetClient(); current == nil || current == previous || current != GetClient() {
				t.Error("expected a fresh client reused for the selected host")
			}
		})
	}
}

func TestConnectionSelectionErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(ClearConfig)
	if err := applyFlags(t); err == nil || !strings.Contains(err.Error(), constants.ErrNoConfigurationFound) {
		t.Fatalf("empty configuration: %v", err)
	}
	if GetClient() != nil || NewRecordSamplerClient() != nil {
		t.Fatal("unexpected client without a host")
	}
	for _, tc := range []struct {
		name, active string
		args         []string
		want         string
	}{
		{"no active alias", "", nil, "no active host"},
		{"removed active alias", otherAlias, nil, "not found"},
		{"unknown alias with direct host", activeAlias, []string{"--alias", otherAlias, "--host", directURL}, "cannot load host alias"},
		{"invalid active URL", activeAlias, nil, constants.WebBadHost},
		{"invalid saved URL", activeAlias, []string{"--alias", activeAlias}, constants.WebBadHost},
		{"invalid direct URL", activeAlias, []string{"--host", unsafeURL}, constants.WebBadHost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hosts := map[string]config.ConnectionConfig{activeAlias: {Host: unsafeURL}}
			if err := config.Save(config.HostConfig{Hosts: hosts, ActiveHost: tc.active}); err != nil {
				t.Fatal(err)
			}
			err := applyFlags(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("unexpected error: %v", err)
			}
			if CurrentHost() != "" {
				t.Error("failed selection activated a host")
			}
		})
	}
}

func TestPingAuthentication(t *testing.T) {
	const user, password, timeout = "reader", "test-only", 3
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		if r.Method != http.MethodHead {
			t.Errorf("unexpected request method %s", r.Method)
		}
		if u, p, ok := r.BasicAuth(); !ok || u != user || p != password {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	cfg := Config{Host: server.URL, Secure: true, Username: user, Password: password}
	if err := TestConnection(cfg, timeout); err != nil {
		t.Fatal(err)
	}
	cfg.Password = "invalid"
	if err := TestConnection(cfg, timeout); err == nil || !strings.Contains(err.Error(), http.StatusText(http.StatusUnauthorized)) {
		t.Fatalf("expected HTTP authentication error, got %v", err)
	}
	for _, host := range []string{"", unsafeURL} {
		if err := TestConnection(Config{Host: host}, timeout); err == nil {
			t.Error("ping accepted invalid URL")
		}
	}
}
