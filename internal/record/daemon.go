package record

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/util"
)

func blockSeparator() string {
	return strings.Repeat("=", constants.RecordBlockSeparatorWidth)
}

func formatLocalTimestamp(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02 15:04:05 MST")
}

func recordSamplerBannerLine(intervalSec int) string {
	return fmt.Sprintf(constants.RecordLogPreambleFmt,
		intervalSec,
		constants.RecordSectionHotThreads,
		constants.RecordSectionShardActivity,
		constants.RecordSectionNodeActivity,
		constants.RecordSectionPressure,
		constants.JVMField,
		constants.RecordSectionVectorCache,
	)
}

func writeLogHeader(w io.Writer, clusterAlias string, intervalSec int) error {
	ver, _ := config.GetInstalledVersion()
	if ver == constants.EmptyString {
		ver = constants.MsgRecordVersionUnknown
	}
	clusterLabel := clusterAlias
	if clusterLabel == constants.EmptyString {
		clusterLabel = constants.MsgRecordClusterAliasNone
	}
	if _, err := fmt.Fprintf(w, "# ESCOPE Record Log #\nescope_version: %s\ncluster: %s\nstarted_local: %s\n",
		ver, clusterLabel, formatLocalTimestamp(time.Now())); err != nil {
		return err
	}
	if _, err := fmt.Fprint(w, recordSamplerBannerLine(intervalSec)); err != nil {
		return err
	}
	return nil
}

func formatRecordSampleError(section string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf(constants.RecordSampleErrDeadlineFmt, section, err)
	}
	return fmt.Sprintf(constants.RecordSampleErrGenericFmt, section, err)
}

func writeTickHeader(w io.Writer, t time.Time) error {
	_, err := fmt.Fprintf(w, "\n%s\n"+constants.RecordTickPrefix+"%s\n%s\n",
		blockSeparator(),
		formatLocalTimestamp(t),
		blockSeparator())
	return err
}

func writeSection(w io.Writer, title, body string) error {
	_, err := fmt.Fprintf(w, "--- %s ---\n%s\n", title, body)
	return err
}

func appendLogFooter(logPath string) error {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "\n%s\nstopped_local: %s\n%s\n",
		blockSeparator(),
		formatLocalTimestamp(time.Now()),
		blockSeparator())
	return err
}

type shardAssignments map[string][]string

func fetchShardActivity(ctx context.Context, client *elasticsearch.Client, prev shardAssignments) (string, shardAssignments, error) {
	w := elastic.NewClientWrapper(client)
	data, err := w.GetShards(ctx)
	if err != nil {
		return "", prev, err
	}
	shards, ok := data[constants.EmptyString].([]map[string]interface{})
	if !ok {
		return "", prev, fmt.Errorf("unexpected shards response shape")
	}

	return shardChanges(shards, prev)
}

func shardChanges(shards []map[string]any, prev shardAssignments) (string, shardAssignments, error) {
	counts := map[string]int{}
	next := make(shardAssignments, len(shards))
	var b strings.Builder
	for _, s := range shards {
		st := util.GetStringField(s, constants.StateField)
		if st != constants.EmptyString {
			counts[st]++
		}
		idx := util.GetStringField(s, constants.IndexField)
		sh := util.GetStringField(s, constants.ShardField)
		pr := util.GetStringField(s, constants.PrirepField)
		node := util.GetStringField(s, constants.ShardRowNodeField)
		key := fmt.Sprintf(constants.RecordShardKeyFmt, idx, sh, pr)
		next[key] = append(next[key], st+"@"+node)
	}

	for _, copies := range next {
		slices.Sort(copies)
	}

	fmt.Fprintf(&b, "summary relocating=%d initializing=%d unassigned=%d started=%d\n",
		counts[constants.ShardStateRelocating],
		counts[constants.ShardStateInitializing],
		counts[constants.ShardStateUnassigned],
		counts[constants.ShardStateStarted])

	if prev == nil {
		fmt.Fprintf(&b, "assignment_changes: (baseline — deltas on next sample)\n")
		return b.String(), next, nil
	}

	fmt.Fprintf(&b, "assignment_changes:\n")
	changed := 0
	for k, cur := range next {
		old, ok := prev[k]
		if !slices.Equal(old, cur) {
			if ok {
				fmt.Fprintf(&b, "  %s: %s -> %s\n", k, strings.Join(old, ", "), strings.Join(cur, ", "))
			} else {
				fmt.Fprintf(&b, "  %s: (new) %s\n", k, strings.Join(cur, ", "))
			}
			changed++
		}
	}
	for k, old := range prev {
		if _, ok := next[k]; !ok {
			fmt.Fprintf(&b, "  %s: removed (was %s)\n", k, strings.Join(old, ", "))
			changed++
		}
	}
	if changed == 0 {
		fmt.Fprintf(&b, "  (no changes)\n")
	}
	return b.String(), next, nil
}

func fetchNodeActivity(ctx context.Context, client *elasticsearch.Client) (string, error) {
	res, err := client.Cat.Nodes(
		client.Cat.Nodes.WithContext(ctx),
		client.Cat.Nodes.WithFormat("json"),
		client.Cat.Nodes.WithH("name", "heap.percent", "ram.percent", "cpu", "load_1m", "node.role", "disk.used_percent"),
	)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(res.Body)
		return "", fmt.Errorf("cat nodes: %s: %s", res.Status(), string(b))
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func sampleTickContextDuration() time.Duration {
	d := time.Duration(constants.RecordTickTimeoutSeconds) * time.Second
	if n, err := config.GetConnectionTimeout(); err == nil && n > 0 {
		cfg := time.Duration(n) * time.Second
		if cfg > d {
			d = cfg
		}
	}
	return d
}

func watchSession(ctx context.Context, cancel context.CancelFunc, logPath string) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			session, err := readSession()
			if err != nil || session.PID != os.Getpid() || session.LogPath != logPath {
				cancel()
				return
			}
		}
	}
}

func RunDaemon(logPath string, intervalSec int) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go watchSession(ctx, cancel, logPath)

	client := connection.NewRecordSamplerClient()
	if client == nil {
		return errors.New(constants.ErrRecordClientUnavailable)
	}

	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	tickDur := time.Duration(intervalSec) * time.Second
	ticker := time.NewTicker(tickDur)
	defer ticker.Stop()

	var prev shardAssignments

	sample := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tickCtx, c2 := context.WithTimeout(ctx, sampleTickContextDuration())
		defer c2()
		t := time.Now()
		if err := writeTickHeader(f, t); err != nil {
			return err
		}
		capture := monitor.CaptureJVM(tickCtx, client)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ht := capture.Threads
		if capture.ThreadError != nil {
			ht = formatRecordSampleError(constants.RecordSectionHotThreads, capture.ThreadError)
		}
		if err := writeSection(f, constants.RecordSectionHotThreads, ht); err != nil {
			return err
		}
		shardText, next, err := fetchShardActivity(tickCtx, client, prev)
		if err != nil {
			shardText = formatRecordSampleError(constants.RecordSectionShardActivity, err)
			next = prev
		}
		prev = next
		if err := writeSection(f, constants.RecordSectionShardActivity, shardText); err != nil {
			return err
		}
		nodeText, err := fetchNodeActivity(tickCtx, client)
		if err != nil {
			nodeText = formatRecordSampleError(constants.RecordSectionNodeActivity, err)
		}
		if err := writeSection(f, constants.RecordSectionNodeActivity, nodeText); err != nil {
			return err
		}
		pressure, err := monitor.LoadPressure(tickCtx, client)
		if err != nil {
			pressure.Error = formatRecordSampleError(constants.RecordSectionPressure, err)
		}
		data, err := json.Marshal(pressure)
		if err != nil {
			return err
		}
		if err := writeSection(f, constants.RecordSectionPressure, string(data)); err != nil {
			return err
		}
		jvm := capture.Sample
		if capture.JVMError != nil {
			jvm.Error = formatRecordSampleError(constants.JVMField, capture.JVMError)
		}
		data, err = json.Marshal(jvm)
		if err != nil {
			return err
		}
		if err := writeSection(f, constants.JVMField, string(data)); err != nil {
			return err
		}
		cache, err := monitor.LoadVectorCache(tickCtx, elastic.NewClientWrapper(client), nil)
		sample := cache.Sample(t.UnixMilli(), "")
		if err != nil {
			sample.Error = formatRecordSampleError(constants.RecordSectionVectorCache, err)
		}
		data, err = json.Marshal(sample)
		if err != nil {
			return err
		}
		if err := writeSection(f, constants.RecordSectionVectorCache, string(data)); err != nil {
			return err
		}
		return f.Sync()
	}

	if err := sample(); err != nil {
		if ctx.Err() != nil {
			return appendLogFooter(logPath)
		}
		fmt.Fprintf(f, constants.RecordErrFirstSampleFmt+"\n", err)
		_ = f.Sync()
	}

	for {
		select {
		case <-ctx.Done():
			return appendLogFooter(logPath)
		case <-ticker.C:
			if err := sample(); err != nil {
				if ctx.Err() != nil {
					return appendLogFooter(logPath)
				}
				fmt.Fprintf(f, constants.RecordErrLaterSampleFmt+"\n", err)
				_ = f.Sync()
			}
		}
	}
}
