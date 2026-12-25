package cluster

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/spf13/cobra"
)

func TestRecurringHistoryRanksClustersIndependently(t *testing.T) {
	list := make([]*target, 0, 2)
	for _, name := range []string{"catalog", "events"} {
		var task atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Elastic-Product", "Elasticsearch")
			switch {
			case r.URL.Path == "/_cat/tasks":
				fmt.Fprintf(w, `[{"task_id":"a:%d","action":"indices:data/read/search","description":"indices[%s], source[{\"query\":{\"match_all\":{}}}]","running_time_ns":"250000000"}]`, task.Add(1), name)
			case strings.HasPrefix(r.URL.Path, "/_nodes/") && !strings.Contains(r.URL.Path, "hot_threads"):
				fmt.Fprintf(w, `{"cluster_name":%q,"nodes":{"a":{"name":"east","process":{"cpu":{"percent":86}}}}}`, name)
			default:
				t.Error("unexpected request", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()
		list = append(list, &target{Alias: name, client: elastic.NewClient(server.URL, "", "", false)})
	}
	var sample sampling
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	sample.flags(cmd)
	if err := cmd.Flags().Set("samples", "2"); err != nil {
		t.Fatal(err)
	}
	sample.interval = time.Millisecond
	var buf strings.Builder
	cmd.SetOut(&buf)
	groupBy := constants.QueryExact
	run := func(minCPU int, asJSON, asCSV bool) string {
		buf.Reset()
		if err := queryHistory(cmd, list, sample, "", groupBy, minCPU, true, asJSON, asCSV); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	var reports []queryHistoryReport
	if err := json.Unmarshal([]byte(run(constants.HighCPUThreshold, true, false)), &reports); err != nil || len(reports) != 2 {
		t.Fatal(reports, err)
	}
	for _, r := range reports {
		if len(r.Rows) != 1 || r.Rows[0].Requests != 2 || len(r.Rows[0].Targets) != 1 || r.Rows[0].Targets[0] != r.Alias {
			t.Fatal(r)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(run(85, false, true))).ReadAll()
	if err != nil || len(rows) != 3 || !strings.Contains(strings.Join(rows[1], " "), "Match all") {
		t.Fatal(rows, err)
	}
	groupBy = constants.QueryPattern
	if text := run(80, false, false); !strings.Contains(text, "Recurring query patterns") || !strings.Contains(text, "Variants") {
		t.Fatal(text)
	}
	rows, err = csv.NewReader(strings.NewReader(run(95, false, true))).ReadAll()
	if err != nil || len(rows) != 3 || !strings.Contains(strings.Join(rows[1], " "), constants.QueryPattern) {
		t.Fatal(rows, err)
	}
	if text := run(95, false, false); !strings.Contains(text, "No node reached") || strings.Contains(text, "Match all") {
		t.Fatal(text)
	}
	if err := queryHistory(cmd, list, sample, "", constants.QueryExact, 101, true, false, false); err == nil {
		t.Fatal("accepted invalid CPU threshold")
	}
}
