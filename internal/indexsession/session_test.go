package indexsession

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
)

const (
	catalogHost = "https://catalog.example.org:9200"
	eventsHost  = "https://events.example.org:9200"
	catalogName = "products-v1"
	eventsName  = "events-v1"
)

func TestDefaultIndexIsScopedToHost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(connection.ClearConfig)
	if err := config.SaveHost("catalog", config.ConnectionConfig{Host: catalogHost}); err != nil {
		t.Fatal(err)
	}
	calculator := &config.CalculatorSession{Fields: []string{"8", "1000"}, Focus: 1}
	if err := config.PutHostSession(catalogHost+"/", config.HostSessionData{Calculator: calculator}); err != nil {
		t.Fatal(err)
	}
	if err := WriteSelectedIndex("  " + catalogName + "  "); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.GetHostSession(catalogHost + "/"); ok {
		t.Fatal("duplicate session key survived the write")
	}
	connection.SetConfig(connection.Config{Host: eventsHost})
	if index, ok := ReadSelectedIndex(); ok || index != "" {
		t.Fatalf("new host inherited %q", index)
	}
	if err := WriteSelectedIndex(eventsName); err != nil {
		t.Fatal(err)
	}
	connection.SetConfig(connection.Config{Host: catalogHost + "/"})
	if index, ok := ReadSelectedIndex(); !ok || index != catalogName {
		t.Fatalf("expected saved catalog index, got %q", index)
	}
	if message, err := DescribeCurrent(); err != nil || !strings.Contains(message, catalogName) || !strings.Contains(message, catalogHost) {
		t.Fatalf("unexpected selection %q, %v", message, err)
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	session, ok := config.GetHostSession(catalogHost)
	if !ok || session.DefaultIndex != "" || !reflect.DeepEqual(session.Calculator, calculator) {
		t.Fatalf("clear changed the calculator or kept the index: %+v", session)
	}
	if message, err := DescribeCurrent(); err != nil || !strings.Contains(message, "No index selected") {
		t.Fatalf("unexpected cleared state %q, %v", message, err)
	}
	connection.SetConfig(connection.Config{Host: eventsHost})
	if index, ok := ReadSelectedIndex(); !ok || index != eventsName {
		t.Fatalf("other session lost its index, got %q", index)
	}
}

func TestDefaultIndexWithoutHostOrName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(connection.ClearConfig)
	if err := WriteSelectedIndex(catalogName); err == nil {
		t.Error("saved an index without a host")
	}
	if index, ok := ReadSelectedIndex(); ok || index != "" {
		t.Errorf("read %q without a host", index)
	}
	if _, err := DescribeCurrent(); err == nil {
		t.Error("described a missing host")
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	connection.SetConfig(connection.Config{Host: catalogHost})
	if err := WriteSelectedIndex("  "); err == nil {
		t.Error("saved a blank index")
	}
	if _, ok := config.GetHostSession(catalogHost); ok {
		t.Error("invalid selection created a session")
	}
}
