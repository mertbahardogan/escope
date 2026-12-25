package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestPutHostSessionRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	host := "http://localhost:9200"
	data := HostSessionData{
		DefaultIndex: "my-index",
		Calculator: &CalculatorSession{
			Fields: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"},
			Focus:  2,
			Scroll: 1,
		},
	}
	if err := PutHostSession(host, data); err != nil {
		t.Fatal(err)
	}
	got, ok := GetHostSession(host)
	if !ok {
		t.Fatal("expected session")
	}
	if got.DefaultIndex != "my-index" {
		t.Fatal(got.DefaultIndex)
	}
	if got.Calculator == nil || len(got.Calculator.Fields) != 9 {
		t.Fatal("calculator")
	}
	if err := ClearCalculator(host); err != nil {
		t.Fatal(err)
	}
	got, ok = GetHostSession(host)
	if !ok {
		t.Fatal("need default index still")
	}
	if got.DefaultIndex != "my-index" || got.Calculator != nil {
		t.Fatalf("%+v", got)
	}
	if err := ClearDefaultIndex(host); err != nil {
		t.Fatal(err)
	}
	if _, ok := GetHostSession(host); ok {
		t.Fatal("expected no session")
	}

	// file exists
	path := filepath.Join(tmp, constants.ConfigFilePath)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestSaveHostPreservesUnreadableConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const invalid = "hosts: [unfinished"
	path, err := configFilePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(invalid), constants.PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	if err := SaveHost("another", ConnectionConfig{Host: "http://localhost:9200"}); err == nil {
		t.Fatal("expected YAML error")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != invalid {
		t.Fatal("original file was overwritten")
	}
}

func TestTimeoutDefaultsAndClear(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, n := range []int{0, -1, 10} {
		if err := SetConnectionTimeout(n); err != nil {
			t.Fatal(err)
		}
		got, err := GetConnectionTimeout()
		want := n
		if want <= 0 {
			want = constants.DefaultTimeout
		}
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	if got, err := GetConnectionTimeout(); err != nil || got != constants.DefaultTimeout {
		t.Fatal(got, err)
	}
}
