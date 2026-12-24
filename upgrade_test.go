package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/config"
)

type releaseResponse struct {
	status int
	body   string
}

func (release releaseResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: release.status, Body: io.NopCloser(strings.NewReader(release.body)), Request: r}, nil
}

func TestUpgradeDoesNotChangeVersionOnFailure(t *testing.T) {
	const current = "1.0.0"
	const command = "upgrade"
	t.Setenv("HOME", t.TempDir())
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	if err := config.SetInstalledVersion(current); err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = releaseResponse{http.StatusOK, `{"tag_name":"v1.0.0"}`}
	expectCommand(t, command, "Already up to date")
	for _, tc := range []struct {
		release releaseResponse
		message string
	}{
		{releaseResponse{http.StatusForbidden, ""}, "API error"},
		{releaseResponse{http.StatusOK, "{"}, "parse error"},
		{releaseResponse{http.StatusOK, "{}"}, "no releases"},
		{releaseResponse{http.StatusOK, `{"tag_name":"v1.1.0"}`}, "upgrading with go install"},
	} {
		http.DefaultTransport = tc.release
		if _, err := executeCommand(t, command); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatalf("expected %q, got %v", tc.message, err)
		}
		if version, err := config.GetInstalledVersion(); err != nil || version != current {
			t.Fatalf("version after failure: %q, %v", version, err)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	install := `#!/bin/sh
test "$#" = 2 && test "$1" = install && test "$2" = github.com/mertbahardogan/escope@latest
`
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(install), 0o700); err != nil {
		t.Fatal(err)
	}
	expectCommand(t, command, "Successfully upgraded to v1.1.0")
	if version, err := config.GetInstalledVersion(); err != nil || version != "v1.1.0" {
		t.Fatalf("version after install: %q, %v", version, err)
	}
}
