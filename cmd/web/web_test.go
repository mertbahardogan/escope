package web

import (
	"testing"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
)

func TestSavedConnections(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	empty, err := connections(webCmd)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected no clusters without configuration, got %v", err)
	}
	hosts := config.HostConfig{
		ActiveHost: "west",
		Hosts: map[string]config.ConnectionConfig{
			"east":    {DisplayName: "Orders east", Host: "http://localhost:9200"},
			"west":    {Host: "http://localhost:9201"},
			"invalid": {Host: "bad host"},
		},
	}
	if err := config.Save(hosts); err != nil {
		t.Fatal(err)
	}
	all, err := connections(webCmd)
	if err != nil || len(all) != 3 || all[0].Alias != "west" || all[1].Alias != "east" || all[1].DisplayName != "Orders east" || all[2].Client != nil {
		t.Fatalf("expected active alias first and invalid connection isolated: %v", err)
	}
	if all[0].Client == nil || all[1].Client == nil || all[0].Client == all[1].Client {
		t.Fatal("expected independent clients")
	}
	flags := core.RootCmd.PersistentFlags()
	if err := flags.Set("alias", "east"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = flags.Set("alias", ""); flags.Lookup("alias").Changed = false; connection.ClearConfig() })
	one, err := connections(webCmd)
	if err != nil || len(one) != 1 || one[0].Alias != "east" || one[0].DisplayName != "Orders east" || connection.CurrentHost() != hosts.Hosts["east"].Host {
		t.Fatalf("expected only the selected alias: %v", err)
	}
	active, err := config.GetActiveHost()
	if err != nil || active != "west" {
		t.Fatal("saved active host changed")
	}
}
