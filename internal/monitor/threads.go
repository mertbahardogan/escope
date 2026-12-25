package monitor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/mertbahardogan/escope/internal/constants"
)

var ErrThreadMode = errors.New("choose cpu, wait, block or mem")

func HotThreads(ctx context.Context, client *elasticsearch.Client, node, mode string) (string, error) {
	api := client.Nodes.HotThreads
	var options []func(*esapi.NodesHotThreadsRequest)
	if node != "" {
		options = append(options, api.WithNodeID(node))
	}
	switch mode {
	case constants.CPUField:
		options = append(options, api.WithSort(constants.CPUField))
	case "", constants.HotThreadsWait, constants.HotThreadsBlock, constants.MemField:
	default:
		return "", ErrThreadMode
	}
	if mode != "" {
		options = append(options, api.WithDocumentType(mode))
	}
	return fetchHotThreadsText(ctx, client, options...)
}

func fetchHotThreadsText(ctx context.Context, client *elasticsearch.Client, options ...func(*esapi.NodesHotThreadsRequest)) (string, error) {
	defaults := []func(*esapi.NodesHotThreadsRequest){
		client.Nodes.HotThreads.WithContext(ctx),
		client.Nodes.HotThreads.WithTimeout(time.Duration(constants.RecordHotThreadsServerTimeoutSecs) * time.Second),
		client.Nodes.HotThreads.WithThreads(constants.RecordHotThreadsThreadCount),
		client.Nodes.HotThreads.WithSnapshots(constants.RecordHotThreadsSnapshotCount),
		client.Nodes.HotThreads.WithInterval(time.Duration(constants.RecordHotThreadsIntervalMillis) * time.Millisecond),
		client.Nodes.HotThreads.WithIgnoreIdleThreads(true),
	}
	res, err := client.Nodes.HotThreads(append(defaults, options...)...)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(res.Body)
		return "", fmt.Errorf("hot_threads: %s: %s", res.Status(), string(b))
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

type Thread struct {
	Node     string  `json:"node"`
	NodeID   string  `json:"nodeID"`
	Session  string  `json:"session"`
	Name     string  `json:"name"`
	Mode     string  `json:"mode"`
	Label    string  `json:"label"`
	Worker   string  `json:"worker,omitempty"`
	Hint     string  `json:"hint"`
	Frame    string  `json:"frame,omitempty"`
	Value    float64 `json:"value"`
	Other    float64 `json:"other,omitempty"`
	Idle     float64 `json:"idle,omitempty"`
	Interval string  `json:"interval,omitempty"`
	Elapsed  string  `json:"elapsed,omitempty"`
}

type ThreadReport struct {
	Nodes    []string `json:"nodes"`
	Rows     []Thread `json:"rows"`
	Interval string   `json:"interval,omitempty"`
	Message  string   `json:"message,omitempty"`
}

var (
	header     = regexp.MustCompile(`^\{([^}]+)\}(?:\{([^}]+)\})?(?:\{([^}]+)\})?`)
	interval   = regexp.MustCompile(`interval=([^,\s:]+)`)
	usage      = regexp.MustCompile(`(?i)^([\d.]+)%\s*(?:\[cpu=([\d.]+)%,\s*(other|idle)=([\d.]+)%\])?\s*(?:\((\S+) out of (\S+)\))?\s*(cpu|wait|block) usage by thread '(.+)'$`)
	allocation = regexp.MustCompile(`(?i)^([\d.]+)\s*([kmgtp]?b) memory allocated by thread '(.+)'$`)
	shared     = regexp.MustCompile(`^(\d+)/\d+ snapshots? sharing`)
	pool       = regexp.MustCompile(`\[([^\]]+)\]\[T#(\d+)\]`)
)

var activities = []struct {
	pattern     *regexp.Regexp
	label, hint string
}{
	{regexp.MustCompile(`(?i)^(?:GC Thread#|G1 (?:Conc#|Main Marker|Refine#|Service)|ZWorker#|Shenandoah GC|GarbageCollectorMXBean\.gc)|java\.lang\.System\.gc\(`), "Garbage collection", "Compare heap changes and collector time with CPU usage in this interval."},
	{regexp.MustCompile(`(?i)Aggregator|\.aggregations\.|BucketCollector|GlobalOrdinals`), "Aggregation", "Check search slow logs for large bucket counts and high-cardinality fields."},
	{regexp.MustCompile(`(?i)SegmentMerger|MergeScheduler|IndexWriter\.merge|\.mergeMiddle|\[merge\]`), "Segment merge", "Lucene is combining segments. Compare segment counts, indexing rate and disk load."},
	{regexp.MustCompile(`(?i)\.recovery\.|PeerRecovery|RecoverySource|RecoveryTarget|\[recovery\]`), "Shard recovery", "Check relocating or initializing shards and the disk load on both nodes."},
	{regexp.MustCompile(`(?i)\.snapshot[s]?\.|\.repositories\.|\[snapshot\]`), "Snapshot I/O", "Check for a running backup or restore and compare repository throughput."},
	{regexp.MustCompile(`(?i)\.refresh|RefreshListeners|\.openIfChanged|\[refresh\]`), "Index refresh", "Check the refresh interval and how often clients request an immediate refresh."},
	{regexp.MustCompile(`(?i)\.flush|Translog\.sync|\.fsync|\[flush\]`), "Flush to disk", "Compare write latency with disk load and flush frequency."},
	{regexp.MustCompile(`(?i)\.ingest\.|IngestService|GrokProcessor|\[ingest\]`), "Ingest pipeline", "Check processor timings and expensive parsing or scripts in ingest pipelines."},
	{regexp.MustCompile(`(?i)\.script\.|\.painless\.`), "Script execution", "Check scripted queries, runtime fields and pipeline scripts."},
	{regexp.MustCompile(`(?i)\.bulk\.|IndexWriter\.|DocumentsWriter|InternalEngine\.index|\[(?:write|bulk|index)(?:_coordination)?\]`), "Indexing", "Compare write latency and indexing rate. Review bulk request sizes and concurrency."},
	{regexp.MustCompile(`(?i)\.search\.|IndexSearcher|QueryPhase|\[search(?:_[\w]+)?\]`), "Search", "Review slow searches, query filters and the number of shards each search touches."},
	{regexp.MustCompile(`(?i)ClusterApplier|MasterService|\[cluster(?:ApplierService|Service)\]`), "Cluster state", "Check pending cluster tasks and changes to index metadata or shard allocation."},
	{regexp.MustCompile(`(?i)\.transport\.|\.netty\.|\[(?:transport_worker|http_server_worker)\]`), "Network transport", "Compare request volume and network throughput. Transport workers often spend time idle."},
}

func describe(t *Thread, frames []string) {
	t.Label = "JVM thread"
	t.Hint = "Compare CPU usage and activity across consecutive samples."
	if match := pool.FindStringSubmatch(t.Name); match != nil {
		t.Label, t.Worker = match[1], match[2]
	}
	for _, line := range append(frames, t.Name) {
		for _, a := range activities {
			if a.pattern.MatchString(line) {
				t.Label, t.Hint = a.label, a.hint
				if line != t.Name {
					method, _, _ := strings.Cut(line, "(")
					parts := strings.Split(method[strings.LastIndex(method, "/")+1:], ".")
					t.Frame = strings.Join(parts[max(0, len(parts)-2):], ".")
				}
				return
			}
		}
	}
}

func ParseThreads(raw string) ThreadReport {
	report := ThreadReport{Rows: []Thread{}, Nodes: []string{}}
	var base Thread
	var current *Thread
	var frames []string
	var best int
	var collect bool
	finish := func() {
		if current != nil {
			describe(current, frames)
		}
		current = nil
		best = 0
		frames = nil
		collect = false
	}
	for line := range strings.SplitSeq(raw, "\n") {
		part := strings.TrimSpace(line)
		if part == "" {
			continue
		}
		if name, ok := strings.CutPrefix(part, ":::"); ok {
			finish()
			name = strings.TrimSpace(name)
			base = Thread{Node: strings.SplitN(name, " {", 2)[0]}
			if h := header.FindStringSubmatch(name); h != nil {
				base.Node, base.NodeID, base.Session = h[1], h[2], h[3]
			}
			report.Nodes = append(report.Nodes, cmp.Or(base.NodeID, base.Node))
			continue
		}
		if strings.HasPrefix(part, "Hot threads at ") {
			finish()
			if m := interval.FindStringSubmatch(part); m != nil {
				report.Interval = m[1]
				base.Interval = m[1]
			}
			continue
		}
		t := base
		if values := usage.FindStringSubmatch(part); values != nil {
			n, err := strconv.ParseFloat(cmp.Or(values[2], values[1]), 64)
			if err != nil {
				continue
			}
			t.Value, t.Elapsed, t.Interval, t.Mode, t.Name = n, values[5], cmp.Or(values[6], base.Interval), strings.ToLower(values[7]), values[8]
			extra, _ := strconv.ParseFloat(values[4], 64)
			if strings.EqualFold(values[3], "idle") {
				t.Idle = extra
			} else {
				t.Other = extra
			}
		} else if mem := allocation.FindStringSubmatch(part); mem != nil {
			n, err := strconv.ParseFloat(mem[1], 64)
			if err != nil {
				continue
			}
			unit := strings.ToLower(mem[2])
			t.Value = n * math.Pow(constants.BytesInKB, float64(strings.IndexByte("bkmgtp", unit[0])))
			t.Mode, t.Name = constants.MemField, mem[3]
		} else {
			if current != nil {
				count := 0
				if part == "unique snapshot" {
					count = 1
				} else if m := shared.FindStringSubmatch(part); m != nil {
					count, _ = strconv.Atoi(m[1])
				}
				if count > 0 {
					collect = count > best
					if collect {
						best = count
						frames = nil
					}
				} else if collect {
					frames = append(frames, part)
				}
			}
			continue
		}
		finish()
		report.Rows = append(report.Rows, t)
		current = &report.Rows[len(report.Rows)-1]
	}
	finish()
	slices.SortStableFunc(report.Rows, func(a, b Thread) int { return cmp.Compare(b.Value, a.Value) })
	if len(report.Rows) == 0 {
		switch {
		case strings.TrimSpace(raw) == "":
			report.Message = "No sample returned."
		case !strings.Contains(raw, "Hot threads at ") || strings.Contains(raw, "by thread"):
			report.Message = constants.UnrecognizedThreads
		default:
			report.Message = "No active threads."
		}
	}
	return report
}
