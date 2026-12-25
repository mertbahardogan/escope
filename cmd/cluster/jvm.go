package cluster

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

type jvmReport struct {
	Alias, DisplayName string
	monitor.JVMReport
}

var jvmColumns = []string{"Time", "Display name", "Alias", "Cluster", "Error", "Failed nodes", "Node ID", "Node", "CPU %", "High samples", "Sustained CPU", "Heap %", "Post-GC lows", "Rising heap", "Old generation %", "GC pressure %", "GC time ms", "Interval ms", "Collections", "Heap used bytes", "GC interval heap change bytes", "GC interval heap change pp", "Running queries", "CPU hot threads"}

func (r jvmReport) rows() [][]string {
	base := []string{time.UnixMilli(r.At).Format(time.RFC3339Nano), r.DisplayName, r.Alias, r.ClusterName, r.Error, strconv.Itoa(r.FailedNodes)}
	if len(r.Nodes) == 0 {
		return [][]string{append(base, make([]string, len(jvmColumns)-len(base))...)}
	}
	var rows [][]string
	for _, n := range r.Nodes {
		var workers, queries string
		if n.Queries != nil {
			data, _ := json.Marshal(n.Queries)
			queries = string(data)
		}
		if n.HotThreads != nil {
			data, _ := json.Marshal(n.HotThreads.Rows)
			workers = string(data)
		}
		rows = append(rows, append(base, n.NodeID, n.Node, ui.Counter(n.CPU), strconv.Itoa(n.HighSamples), strconv.FormatBool(n.SustainedCPU), ui.Counter(n.Heap), ui.HeapLows(n), strconv.FormatBool(n.RisingHeap), ui.Counter(n.OldPercent), ui.Counter(n.GCPercent), ui.Counter(n.GCTimeMS), ui.Counter(n.ElapsedMS), ui.Counter(n.Collections), ui.Counter(n.HeapUsedBytes), ui.Counter(n.GCHeapDeltaBytes), ui.Counter(n.GCHeapDeltaPoints), queries, workers))
	}
	return rows
}

type jvmMode int

const (
	metricsOnly jvmMode = iota
	queriesOnly
	allDiagnostics
)

func captureJVMClusters(ctx context.Context, list []*target, mode jvmMode) []monitor.JVMCapture {
	results := make([]monitor.JVMCapture, len(list))
	workers := make(chan struct{}, constants.JVMClusterConcurrency)
	var wg sync.WaitGroup
	for i, t := range list {
		workers <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-workers }()
			timeout, cancel := util.CreateTimeoutContext()
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			switch mode {
			case allDiagnostics:
				results[i] = monitor.CaptureJVM(timeout, t.client)
			case queriesOnly:
				results[i] = monitor.CaptureQueries(timeout, t.client)
			case metricsOnly:
				results[i].Sample, results[i].JVMError = monitor.LoadJVM(timeout, t.client)
			}
		}()
	}
	wg.Wait()
	return results
}

func jvmHistory(cmd *cobra.Command, list []*target, sample sampling, node string, all, asJSON, asCSV bool) error {
	at, _ := cmd.Flags().GetString(constants.JVMAtFlag)
	if err := monitor.ValidateJVMSelection(at); err != nil {
		return err
	}
	if col, err := strconv.Atoi(at); err == nil && col > sample.count {
		return fmt.Errorf("--at %d needs at least %d samples", col, col)
	}
	w := cmd.OutOrStdout()
	writer := csv.NewWriter(w)
	if asCSV {
		if err := writer.Write(jvmColumns); err != nil {
			return err
		}
	}
	histories := make([]monitor.JVMHistory, len(list))
	mode := metricsOnly
	if sample.count > 1 || at != "" {
		mode = allDiagnostics
	}
	remaining := sample.count
	return sample.run(cmd.Context(), func() error {
		remaining--
		reports := make([]jvmReport, 0, len(list))
		captures := captureJVMClusters(cmd.Context(), list, mode)
		if err := cmd.Context().Err(); err != nil {
			return err
		}
		for i, t := range list {
			s, err := captures[i].Sample, captures[i].JVMError
			if err != nil {
				if !all {
					return err
				}
				s.Error = err.Error()
			}
			r := jvmReport{t.Alias, cmp.Or(t.DisplayName, s.ClusterName), t.jvm.Observe(s, node)}
			r.AttachThreads(captures[i].Threads)
			histories[i].Add(r.JVMReport)
			if !asCSV && !asJSON {
				fmt.Fprint(w, ui.FormatJVMHistory(histories[i], r.DisplayName))
				if remaining == 0 && (sample.count > 1 || at != "") {
					charts, err := ui.JVMChartsAt(histories[i], at)
					if err != nil {
						return err
					}
					fmt.Fprint(w, charts)
				}
				continue
			}
			selected := []monitor.JVMReport{r.JVMReport}
			if at != "" {
				if remaining > 0 {
					continue
				}
				selected, err = histories[i].Selected(at)
				if err != nil {
					return err
				}
			}
			for _, point := range selected {
				r.JVMReport = point
				if asJSON {
					reports = append(reports, r)
				} else if err := writer.WriteAll(r.rows()); err != nil {
					return err
				}
			}
		}
		if asJSON && (at == "" || remaining == 0) {
			return json.NewEncoder(w).Encode(reports)
		}
		return nil
	})
}

func EnableJVMSampling(cmd *cobra.Command) {
	var sample sampling
	sample.flags(cmd)
	cmd.Flags().String(constants.JVMAtFlag, "", constants.JVMAtHelp)
	details := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("samples") && !cmd.Flags().Changed("interval") && !cmd.Flags().Changed(constants.JVMAtFlag) {
			return details(cmd, args)
		}
		list, err := targets(cmd, false)
		if err != nil {
			return err
		}
		node, _ := cmd.Flags().GetString("name")
		return jvmHistory(cmd, list, sample, node, false, false, false)
	}
}
