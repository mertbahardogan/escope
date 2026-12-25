package record

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestRecordingLogScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := DefaultLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(strings.Repeat("x", constants.RecordLogTailBytes)+"tail"), constants.PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path, filepath.Join(filepath.Dir(path), "escope_link.log")); err != nil {
		t.Fatal(err)
	}
	status, err := RecordingStatus()
	if err != nil || status.Active != "" || len(status.Logs) != 1 || status.Logs[0] != filepath.Base(path) {
		t.Fatalf("status: %v %v", status, err)
	}
	for _, name := range []string{path, "escope_link.log", "../escope_any.log", "notes.log"} {
		if _, err = LogTail(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	tail, err := LogTail(filepath.Base(path))
	if err != nil || len(tail) != constants.RecordLogTailBytes || !strings.HasSuffix(tail, "tail") {
		t.Errorf("invalid tail: %d bytes %v", len(tail), err)
	}
}

func TestReadCacheHistory(t *testing.T) {
	var b strings.Builder
	if err := writeSection(&b, constants.RecordSectionNodeActivity, "[]"); err != nil {
		t.Fatal(err)
	}
	if history, err := readCacheHistory(strings.NewReader(b.String())); err != nil || len(history) != 0 {
		t.Fatalf("old log: %v %v", history, err)
	}
	const extra = 3
	for i := 1; i <= constants.CacheHistoryLimit+extra; i++ {
		line := fmt.Sprintf(`{"At":%d,"MaxSearchNode":"east","MaxSearchPercent":115,"Nodes":[{"ID":"a","Name":"east","SearchPercent":115}]}`, i)
		if err := writeSection(&b, constants.RecordSectionVectorCache, line); err != nil {
			t.Fatal(err)
		}
	}
	b.WriteString("--- " + constants.RecordSectionVectorCache + " ---\n{\"At\":1")
	h, err := readCacheHistory(strings.NewReader(b.String()))
	if err != nil || len(h) != constants.CacheHistoryLimit || h[0].At != extra+1 || *h[0].Nodes[0].SearchPercent != 115 {
		t.Fatalf("recorded cache samples: %v %v", h, err)
	}
}

func TestReadPressureHistory(t *testing.T) {
	var log strings.Builder
	add := func(body string) {
		t.Helper()
		if err := writeSection(&log, constants.RecordSectionPressure, body); err != nil {
			t.Fatal(err)
		}
	}
	sample := func(at, count int) {
		add(fmt.Sprintf(`{"At":%d,"Nodes":{"a":{"Name":"east","BreakerTrips":{"request":%d,"parent":10}}}}`, at, count))
	}
	sample(1, 11)
	sample(2, 17)
	add("invalid")
	sample(3, 22)
	add(`{"At":4,"Error":"unavailable"}`)
	sample(5, 30)
	log.WriteString("--- " + constants.RecordSectionPressure + " ---\n{")
	h, err := readPressureHistory(strings.NewReader(log.String()), constants.BreakerTripsMetric, "east", "request")
	if err != nil || len(h) != 5 || len(h[1].Readings) != 1 || *h[1].NewTrips != 6 || h[2].NewTrips != nil || h[4].NewTrips != nil {
		t.Fatalf("recorded pressure samples %v %v", h, err)
	}
}

func TestReadJVMHistory(t *testing.T) {
	var log strings.Builder
	for i := 1; i <= 4; i++ {
		at := i * 1000
		body := fmt.Sprintf(`{"At":%d,"Nodes":{"a":{"Name":"east","CPU":84,"UptimeMS":%d,"Heap":%d,"Collectors":{"young":{"Count":%d,"TimeMS":%d}}}}}`, at, at, i*10, i, i*400)
		if err := writeSection(&log, constants.JVMField, body); err != nil {
			t.Fatal(err)
		}
	}
	h, err := readJVMHistory(strings.NewReader(log.String()), "east")
	if err != nil || len(h) != 4 || h[3].SustainedCPU == nil || h[3].RisingHeap == nil || *h[3].MaxGC.GCPercent != 40 || h[3].MaxGC.GCHeapDeltaBytes != nil || *h[3].MaxGC.GCHeapDeltaPoints != 10 {
		t.Fatal(h, err)
	}
}

func TestJVMTickCapturesDoNotCrossMissingSections(t *testing.T) {
	var log strings.Builder
	const sample = `::: {east}{node-a}{session}
Hot threads at 2026-01-02T10:06:25.000, interval=500ms:
92.0% (460ms out of 500ms) cpu usage by thread 'elasticsearch[east][search][T#3]'`
	for i := range 5 {
		if err := writeTickHeader(&log, time.Unix(int64(i+1), 0)); err != nil {
			t.Fatal(err)
		}
		if i == 0 || i == 1 || i == 3 {
			if err := writeSection(&log, constants.RecordSectionHotThreads, sample); err != nil {
				t.Fatal(err)
			}
		}
		if i == 1 {
			continue
		}
		if err := writeSection(&log, constants.RecordSectionPressure, "{}"); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"At":%d,"Nodes":{"node-a":{"Name":"east","CPU":87}}}`, (i+1)*1000)
		if i == 0 {
			body = `{"At":1000,"Nodes":{"node-a":{"Name":"east","CPU":87,"Queries":{"At":980,"Total":1,"Rows":[{"ID":"x:1","Indices":["orders"],"Summary":"Range · price"}]}}}}`
		}
		if i == 3 {
			body = "broken"
		}
		if err := writeSection(&log, constants.JVMField, body); err != nil {
			t.Fatal(err)
		}
	}
	h, err := readJVMHistory(strings.NewReader(log.String()), "east")
	if err != nil || len(h) != 3 {
		t.Fatal(h, err)
	}
	if queries := h[0].Nodes[0].Queries; queries == nil || queries.Rows[0].Indices[0] != "orders" || h[1].Nodes[0].Queries != nil || h[2].Nodes[0].Queries != nil {
		t.Fatal(h)
	}
	if h[0].Nodes[0].HotThreads.Rows[0].Label != "Search" || h[1].Nodes[0].HotThreads != nil || h[2].Nodes[0].HotThreads != nil {
		t.Fatal(h)
	}
}

func TestReplayKeepsQueriesWhenFinalSampleFails(t *testing.T) {
	var log strings.Builder
	for _, sample := range []string{
		`{"At":1,"ClusterName":"catalog","Nodes":{"a":{"Name":"east","CPU":89,"Queries":{"Total":1,"Rows":[{"ID":"a:1","Fingerprint":"v1","Pattern":"shape"}]}}}}`,
		`{"At":2,"Error":"timeout"}`,
		`{"At":3,"ClusterName":"catalog","Nodes":{"b":{"Name":"west","CPU":93,"Queries":{"Total":1,"Rows":[{"ID":"a:2","Fingerprint":"v2","Pattern":"shape"}]}}}}`,
		`{"At":4,"Error":"canceled"}`,
	} {
		if err := writeSection(&log, constants.JVMField, sample); err != nil {
			t.Fatal(err)
		}
	}
	h, err := readJVMHistory(strings.NewReader(log.String()), "")
	if err != nil || len(h) != 4 || h[3].ClusterName != "catalog" || h[3].Error == "" {
		t.Fatal(h, err)
	}
	r := h.GroupQueries(constants.HighCPUThreshold, constants.QueryPattern)
	if r.HighSamples != 2 || len(r.Rows) != 1 || len(r.Rows[0].Variants) != 2 {
		t.Fatal(r)
	}
}

func TestNewestRecordingByModificationTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := DefaultLogPath()
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"escope_20260101_1200.log", "escope_12345.log"} {
		file := filepath.Join(filepath.Dir(path), name)
		if err := os.WriteFile(file, nil, constants.PrivateFileMode); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(int64(i+1), 0)
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	s, err := RecordingStatus()
	if err != nil || len(s.Logs) != 2 || s.Logs[0] != "escope_12345.log" {
		t.Fatal(s, err)
	}
}
