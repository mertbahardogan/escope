package monitor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
)

type JVMCapture struct {
	Sample                JVMSample
	Threads               string
	JVMError, ThreadError error
}

func CaptureJVM(ctx context.Context, client *elasticsearch.Client) JVMCapture {
	return captureJVM(ctx, client, true)
}

func CaptureQueries(ctx context.Context, client *elasticsearch.Client) JVMCapture {
	return captureJVM(ctx, client, false)
}

func captureJVM(ctx context.Context, client *elasticsearch.Client, threads bool) JVMCapture {
	var c JVMCapture
	if client == nil {
		c.Sample, c.JVMError = LoadJVM(ctx, client)
		c.ThreadError = c.JVMError
		return c
	}
	var wg sync.WaitGroup
	var tasks *TaskCapture
	wg.Add(1)
	go func() {
		defer wg.Done()
		tasks, _ = LoadTasks(ctx, client)
	}()
	if threads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Threads, c.ThreadError = HotThreads(ctx, client, "", constants.CPUField)
		}()
	}
	c.Sample, c.JVMError = LoadJVM(ctx, client)
	wg.Wait()
	if tasks != nil {
		for id, n := range c.Sample.Nodes {
			if found := tasks.Nodes[id]; found != nil {
				queries := found.Queries
				n.Queries = &queries
				c.Sample.Nodes[id] = n
			}
		}
	}
	return c
}

func (r *JVMReport) AttachThreads(raw string) {
	if raw == "" {
		return
	}
	report := ParseThreads(raw)
	if report.Message == constants.UnrecognizedThreads {
		return
	}
	byID := make(map[string]*ThreadReport)
	for _, id := range report.Nodes {
		byID[id] = &ThreadReport{Interval: report.Interval, Rows: []Thread{}}
	}
	for _, row := range report.Rows {
		if node := byID[row.NodeID]; node != nil && row.Mode == constants.CPUField {
			node.Rows = append(node.Rows, row)
		}
	}
	for i := range r.Nodes {
		n := &r.Nodes[i]
		n.HotThreads = byID[n.NodeID]
	}
}

func ValidateJVMSelection(at string) error {
	if at == "" || at == constants.JVMPeak || at == constants.JVMLongest {
		return nil
	}
	if n, err := strconv.Atoi(at); err == nil && n > 0 && n <= constants.JVMHistoryLimit {
		return nil
	}
	if t, err := time.Parse(time.TimeOnly, at); err == nil && t.Format(time.TimeOnly) == at {
		return nil
	}
	if _, err := time.Parse(time.RFC3339Nano, at); err == nil {
		return nil
	}
	return fmt.Errorf("--at requires peak, longest, a chart column from 1 to %d, HH:MM:SS or an RFC3339 timestamp", constants.JVMHistoryLimit)
}

func (h JVMHistory) Selected(at string) ([]JVMReport, error) {
	if err := ValidateJVMSelection(at); err != nil {
		return nil, err
	}
	if at != "" && at != constants.JVMPeak && at != constants.JVMLongest {
		if col, err := strconv.Atoi(at); err == nil {
			if col > len(h) {
				return nil, fmt.Errorf("chart column %d is outside the %d retained samples", col, len(h))
			}
			return h[col-1 : col], nil
		}
		stamp, err := time.Parse(time.RFC3339Nano, at)
		var match []JVMReport
		for _, sample := range h {
			t := time.UnixMilli(sample.At)
			if err == nil && t.Equal(stamp) || err != nil && t.Format(time.TimeOnly) == at {
				match = append(match, sample)
			}
		}
		if len(match) == 0 {
			return nil, fmt.Errorf("no retained JVM sample at %s", at)
		}
		if len(match) > 1 {
			return nil, errors.New("multiple samples at this time, choose a chart column or RFC3339 timestamp with milliseconds")
		}
		return match, nil
	}
	peaks := make(map[string]int)
	highest := make(map[string]float64)
	for i, s := range h {
		for _, n := range s.Nodes {
			value := n.CPU
			if at == constants.JVMLongest {
				if n.Queries == nil || len(n.Queries.Rows) == 0 {
					continue
				}
				value = &n.Queries.Rows[0].RunningMS
			}
			if value != nil && *value >= highest[n.NodeID] {
				highest[n.NodeID] = *value
				peaks[n.NodeID] = i
			}
		}
	}
	var selected []JVMReport
	for i, s := range h {
		nodes := slices.DeleteFunc(slices.Clone(s.Nodes), func(n JVMReading) bool {
			index, ok := peaks[n.NodeID]
			return !ok || index != i
		})
		if len(nodes) > 0 {
			s.Nodes = nodes
			s.leaders()
			selected = append(selected, s)
		}
	}
	return selected, nil
}
