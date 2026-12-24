package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
)

func TestCaptureJVMClustersPairsWorkersAndKeepsMetricsOnThreadFailure(t *testing.T) {
	started := make(chan struct{}, 6)
	release := make(chan struct{})
	list := make([]*target, 0, 2)
	for _, name := range []string{"catalog", "events"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			started <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			if r.URL.Path == "/_cat/tasks" {
				if r.URL.Query().Get("detailed") != "true" || r.URL.Query().Get("format") != "json" {
					t.Error(r.URL)
				}
				if name == "catalog" {
					fmt.Fprint(w, `[{"task_id":"id:1","action":"indices:data/read/search","description":"indices[orders]"}]`)
				} else {
					http.Error(w, "denied", http.StatusForbidden)
				}
				return
			}
			if strings.HasSuffix(r.URL.Path, "/hot_threads") {
				if name == "events" {
					http.Error(w, "unavailable", http.StatusForbidden)
					return
				}
				fmt.Fprintf(w, `::: {%s}{id}{session}
Hot threads at 2026-01-02T10:06:25.000, interval=500ms:
93.0%% (465ms out of 500ms) cpu usage by thread 'elasticsearch[%s][search][T#1]'`, name, name)
				return
			}
			fmt.Fprintf(w, `{"cluster_name":%q,"nodes":{"id":{"name":%q,"process":{"cpu":{"percent":98}},"jvm":{"mem":{"heap_used_percent":33}}}}}`, name, name)
		}))
		defer server.Close()
		list = append(list, &target{client: elastic.NewClient(server.URL, "", "", false)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan []monitor.JVMCapture, 1)
	go func() { done <- captureJVMClusters(ctx, list, allDiagnostics) }()
	for range 6 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("JVM and thread requests did not run together")
		}
	}
	close(release)
	captures := <-done
	checkJVMCaptures(t, captures, list)
}

func checkJVMCaptures(t *testing.T, captures []monitor.JVMCapture, list []*target) {
	t.Helper()
	for i, c := range captures {
		if c.JVMError != nil || len(c.Sample.Nodes) != 1 {
			t.Fatal(c)
		}
		r := jvmReport{JVMReport: list[i].jvm.Observe(c.Sample, "")}
		r.AttachThreads(c.Threads)
		rows := r.rows()
		if len(rows) != 1 || len(rows[0]) != len(jvmColumns) {
			t.Fatal(rows)
		}
		workers := rows[0][len(jvmColumns)-1]
		switch i {
		case 0:
			if r.Nodes[0].Queries == nil || !strings.Contains(rows[0][len(jvmColumns)-2], "orders") || c.ThreadError != nil || !json.Valid([]byte(workers)) || !strings.Contains(workers, "Search") || !strings.Contains(workers, "catalog") {
				t.Fatal(c, workers)
			}
		case 1:
			if r.Nodes[0].Queries != nil || c.ThreadError == nil || r.Nodes[0].HotThreads != nil || workers != "" || *r.Nodes[0].CPU != 98 {
				t.Fatal(c, workers)
			}
		}
	}
}
