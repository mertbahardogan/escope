package monitor

import (
	"strings"
	"testing"
)

func TestParseThreads(t *testing.T) {
	const sample = `::: {data-east}{node-a}{session}{192.0.2.1}
   Hot threads at 2026-01-02T10:06:25.000, interval=500ms, busiestThreads=3, ignoreIdleThreads=true:

   90.0% [cpu=1.0%, other=89.0%] (450ms out of 500ms) cpu usage by thread 'elasticsearch[data-east][search][T#2]'
     unique snapshot
       org.apache.lucene.search.IndexSearcher.search(Unknown Source)

   85.0% [cpu=83.0%, other=2.0%] (425ms out of 500ms) cpu usage by thread 'elasticsearch[data-east][merge][T#7]'
     unique snapshot
       java.base/java.lang.Thread.run(Unknown Source)
     2/3 snapshots sharing following 2 elements
       org.apache.lucene.core@10.1.0/org.apache.lucene.index.SegmentMerger.merge(SegmentMerger.java:105)
       org.apache.lucene.index.IndexWriter.mergeMiddle(Unknown Source)

::: {data-west}{node-b}
   Hot threads at 2026-01-02T10:06:26.000, interval=500ms, busiestThreads=3, ignoreIdleThreads=true:
   2.0% [cpu=2.0%, idle=98.0%] (500ms out of 500ms) cpu usage by thread 'elasticsearch[data-west][transport_worker][T#1]'
     unique snapshot
       io.netty.channel.epoll.Native.epollWait(Native Method)`
	report := ParseThreads(strings.ReplaceAll(sample, "\n", "\r\n"))
	if len(report.Rows) != 3 || len(report.Nodes) != 2 {
		t.Fatal(report)
	}
	merge, transport, search := report.Rows[0], report.Rows[1], report.Rows[2]
	if merge.Value != 83 || merge.Label != "Segment merge" || merge.Node != "data-east" || merge.Frame != "SegmentMerger.merge" || merge.Worker != "7" || merge.Session != "session" {
		t.Fatal(merge)
	}
	if transport.Node != "data-west" || transport.Idle != 98 || transport.Value != 2 || search.Value != 1 || search.Other != 89 {
		t.Fatal(transport, search)
	}
	for _, mode := range []string{"wait", "block", "cpu"} {
		rows := ParseThreads("14.7% (7.3ms out of 50ms) " + mode + " usage by thread 'worker'").Rows
		if len(rows) != 1 || rows[0].Mode != mode || rows[0].Interval != "50ms" || rows[0].Value != 14.7 {
			t.Fatal(rows)
		}
	}
	mem := ParseThreads("500b memory allocated by thread 'worker'\n1.5mb memory allocated by thread 'other'").Rows
	if len(mem) != 2 || mem[0].Value != 1.5*1024*1024 || mem[1].Value != 500 {
		t.Fatal(mem)
	}
	if len(ParseThreads("::: {data-a}{id}\n Hot threads at 2026-01-02, interval=500ms").Rows) != 0 || len(ParseThreads("unknown").Rows) != 0 {
		t.Fatal("unexpected rows")
	}
}

func TestHistoryKeepsPeaksAcrossIdleAndRestart(t *testing.T) {
	var h History
	row := Thread{NodeID: "a", Session: "before", Name: "worker", Mode: "cpu", Value: 83}
	add := func() { h.Add(ThreadReport{Rows: []Thread{row}}) }
	add()
	add()
	h.Add(ThreadReport{})
	row.Value = 98
	add()
	row.Value = 10
	add()
	row.Session = "after"
	row.Value = 99
	add()
	workers := h.Ranked()
	if len(workers) != 2 || workers[0].Peak != 98 || workers[0].Hot != 3 || workers[0].Longest != 2 || workers[0].Value != 10 || workers[0].Last != 5 || workers[1].Longest != 1 {
		t.Fatal(workers)
	}
}
