package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/record"
	"github.com/spf13/pflag"
)

const (
	testAlias    = "east"
	testLabel    = "Bookstore"
	testNode     = "data-east"
	testIndex    = "books"
	threadSample = `::: {data-east}{east}{session}{192.0.2.1}
   Hot threads at 2026-01-02T10:06:25.000, interval=500ms, busiestThreads=3, ignoreIdleThreads=true:
   90.0% [cpu=88.0%, other=2.0%] (450ms out of 500ms) cpu usage by thread 'elasticsearch[data-east][search][T#2]'
     unique snapshot
       org.apache.lucene.search.IndexSearcher.search(Unknown Source)
`
)

func fixtureCluster(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(connection.ClearConfig)
	data, err := os.ReadFile("testdata/cluster.json")
	if err != nil {
		t.Fatal(err)
	}
	var responses map[string]json.RawMessage
	if err := json.Unmarshal(data, &responses); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/hot_threads"):
			_, _ = io.WriteString(w, threadSample)
			return
		case strings.HasPrefix(path, "/_nodes/"):
			path = "/_nodes"
		case strings.Contains(path, "/_stats"):
			path = "/_stats"
		case path == "/*/_mapping/field/*":
			path = "/books/_mapping/field/*"
		case path == "/_mapping":
			path = "/books/_mapping"
		}
		body, ok := responses[path]
		if !ok {
			t.Errorf("unhandled request %s %s", r.Method, path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func executeCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := core.RootCmd
	root.SetArgs(args)
	defer root.SetArgs(nil)
	out, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout := os.Stdout
	selected, _, err := root.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	selected.SetContext(t.Context())
	os.Stdout = out
	defer func() { os.Stdout = stdout }()
	cmd, runErr := root.ExecuteContextC(t.Context())
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Changed {
			if err := f.Value.Set(f.DefValue); err != nil {
				t.Fatal(err)
			}
			f.Changed = false
		}
	})
	connection.ClearConfig()
	data, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(data), runErr
}

func expectCommand(t *testing.T, command, want string) string {
	t.Helper()
	out, err := executeCommand(t, strings.Fields(command)...)
	if err != nil || !strings.Contains(out, want) {
		t.Errorf("%s: expected %q, error %v, output %.480s", command, want, err, out)
	}
	return out
}

func TestConnectionLifecycle(t *testing.T) {
	host := fixtureCluster(t)
	expectCommand(t, "config list", "No hosts")
	expectCommand(t, "config current", "No active")
	expectCommand(t, "config --host "+host+" --alias east --secure --username reader --password test-pass", "active host")
	expectCommand(t, "config --alias east --display-name Bookstore", "Display name updated")
	if out := expectCommand(t, "config get", testLabel); strings.Contains(out, "test-pass") || !strings.Contains(out, "reader") {
		t.Fatal("connection display failed to preserve the user or hide the password")
	}
	expectCommand(t, "config --host "+host+" --alias west", "saved successfully")
	expectCommand(t, "config get", "Multiple hosts")
	expectCommand(t, "config list", "west")
	expectCommand(t, "config switch west", "Switched")
	expectCommand(t, "config current", "west")
	expectCommand(t, "config timeout 23", "23 seconds")
	expectCommand(t, "config timeout", "23 seconds")
	expectCommand(t, "config delete west", "deleted")
	expectCommand(t, "config switch east", testAlias)
	expectCommand(t, "index use books", testIndex)
	expectCommand(t, "index use", testIndex)
	expectCommand(t, "index mapping", "embedding")
	expectCommand(t, "index use --clear", "Cleared")
	expectCommand(t, "index use", "No index")
	expectCommand(t, "config clear", "cleared")
	expectCommand(t, "config get", "No hosts")
}

func TestDiagnosticCommands(t *testing.T) {
	host := fixtureCluster(t)
	if err := config.SaveHost(testAlias, config.ConnectionConfig{Host: host, DisplayName: testLabel}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, want string }{
		{"cluster ping", "successful"},
		{"cluster", "shop"},
		{"check", testNode},
		{"check --duration 300ms --interval 100ms", "Monitoring"},
		{"cluster overview", testNode},
		{"cluster overview --all --json", testLabel},
		{"cluster history --samples 2 --interval 1ms --csv", "Max CPU"},
		{"cluster caches", testNode},
		{"cluster caches --node data-east --samples 2 --interval 1ms", testIndex},
		{"cluster caches --max-vector-cache", testNode},
		{"cluster history --samples 2 --interval 1ms --metric jvm", testNode},
		{"cluster history --samples 2 --interval 1ms --metric jvm --at longest --json", testNode},
		{"cluster history --samples 2 --interval 1ms --metric gc --csv", testNode},
		{"cluster history --samples 2 --interval 1ms --metric recurring-queries --group-by pattern --min-cpu 0", "patterns"},
		{"cluster history --samples 2 --interval 1ms --metric pressure --peak", testNode},
		{"cluster history --samples 2 --interval 1ms --metric breaker-memory --source parent --csv", "parent"},
		{"cluster history --samples 2 --interval 1ms --metric rejections --node data-east --json", "search"},
		{"cluster history --samples 2 --interval 1ms --metric vector-cache", testNode},
		{"cluster history --samples 2 --interval 1ms --metric vector-cache --csv", testNode},
		{"cluster history --samples 2 --interval 1ms --metric vector-cache --json", testNode},
		{"hot-threads", testNode},
		{"node hot-threads --node data-east --samples 2 --interval 1ms", testNode},
		{"node", testNode},
		{"node --metric vector-cache --role all", testNode},
		{"node gc", testNode},
		{"node gc --name data-east", "Heap Pressure:  High"},
		{"node dist", testNode},
		{"node tasks --name data-east", testIndex},
		{"node tasks --queries", testIndex},
		{"index", "library"},
		{"index --name books", "Search Rate"},
		{"index sort alias asc", "library"},
		{"index system", ".audit"},
		{"index mapping --name books", "author.name"},
		{"index analyzer --name books", "folded"},
		{"index settings --name books", "folded"},
		{"index disk-usage --name books", "title"},
		{"index exists --name books --field title", "32"},
		{"index exists --name books --field author.name --nested --value Ann", "Yes"},
		{"index cardinality --name books --field title.raw", "23"},
		{"index cardinality --name books --field author.name --nested", "19"},
		{"analyze title Atlas --type field --index books", "atlas"},
		{"analyze title Atlas --type search --index books", "atlas"},
		{"termvectors books 1 --fields title", "atlas"},
		{"termvectors books 1 atlas", "title"},
		{"termvectors books 1 missing", "NOT FOUND"},
		{"shard", testIndex},
		{"shard sort size desc", testIndex},
		{"shard dist", testIndex},
		{"shard system", ".audit"},
		{"segments", testIndex},
		{"lucene", testIndex},
		{"lucene --name books", testIndex},
		{"calculator knn --dimensions 768 --quantization int4 --m 32", "768"},
		{"calculator knn --index books --field embedding --dimensions 512", "512"},
		{"calculator knn --all-indices --reserve-gib 0", testNode},
		{"calculator --clear", "Cleared"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			expectCommand(t, tc.command, tc.want)
		})
	}
}

func TestRecordAndReplayCommands(t *testing.T) {
	host := fixtureCluster(t)
	connection.SetConfig(connection.Config{Host: host})
	path, err := record.DefaultLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = record.RunDaemon(path, 60); err != nil {
		t.Fatal(err)
	}
	connection.ClearConfig()
	expectCommand(t, "record status", "escope_")
	expectCommand(t, "record log", "stopped_local:")
	expectCommand(t, "record hot-threads --node data-east", testNode)
	expectCommand(t, "record jvm --at peak", testNode)
	expectCommand(t, "record vector-cache", testNode)
	expectCommand(t, "record pressure --peak", "parent")
	expectCommand(t, "record pressure --source search --metric queue-usage", "search")
	expectCommand(t, "record recurring-queries --min-cpu 0", "Task data at 1 of 1")
}
