package main

import (
	"bytes"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestCommandExitStatus(t *testing.T) {
	if flag.Arg(0) == "escope" {
		os.Args = flag.Args()
		main()
		return
	}
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"reason":"missing test index"},"status":404}`))
	}))
	defer server.Close()
	history := func(metric, option, value string) []string {
		return []string{"cluster", "history", "--host", server.URL, "--metric", metric, "--" + option, value}
	}
	for _, tc := range []struct {
		args    []string
		message string
	}{
		{[]string{"node", "--host", "http://%zz"}, "invalid Elasticsearch address"},
		{[]string{"config", "--host", "http://user:secret@localhost", "--alias", "bad"}, "invalid Elasticsearch address"},
		{[]string{"--bad-flag"}, "unknown flag"},
		{[]string{"record", "start", "--interval", "0", "--host", server.URL}, "--interval"},
		{[]string{"record", "stop"}, "no active session"},
		{[]string{"calculator", "knn", "--all-indices", "--index", "books", "--host", server.URL}, "all-indices"},
		{[]string{"calculator", "knn", "--all-indices", "--reserve-gib", "-1", "--host", server.URL}, "reserve must be"},
		{[]string{"calculator", "--clear", "--snapshot", "--host", server.URL}, "use only one"},
		{[]string{"check", "--duration", "1s", "--interval", "0s", "--host", server.URL}, "must be positive"},
		{history(constants.RecurringQueriesMetric, constants.QueryMinCPUFlag, "101"), constants.QueryMinCPUError},
		{history(constants.RecurringQueriesMetric, constants.QueryGroupFlag, "unknown"), constants.QueryGroupError},
		{history(constants.JVMField, constants.QueryGroupFlag, constants.QueryPattern), "--group-by requires"},
		{history(constants.VectorCacheMetric, constants.JVMAtFlag, "2"), "--at requires"},
		{history(constants.RecurringQueriesMetric, "source", "write"), "--source requires"},
		{[]string{"index", "mapping", "--name", "missing", "--host", server.URL}, "missing test index"},
	} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{"-test.run=^TestCommandExitStatus$", "--", "escope"}, tc.args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(stderr.String(), tc.message) {
			t.Errorf("%v: %v, stderr %q", tc.args, err, stderr.String())
		}
	}
}
