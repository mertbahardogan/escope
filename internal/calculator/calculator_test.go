package calculator

import (
	"math"
	"testing"
)

func TestCompute_defaultHomeJS(t *testing.T) {
	const writeTotalRPS = 500.0 / 60.0
	in := Inputs{
		DataNodes:          3,
		DedicatedMasters:   0,
		Shards:             3,
		ReplicasPerShard:   2,
		GBSize:             90,
		Documents:          10_000_000,
		ReadRPS:            3000.0 / 60.0,
		WriteRPS:           writeTotalRPS,
		RAMGiBPerDataNode:  64,
		DiskGiBPerDataNode: 2000,
	}
	res := Compute(in)

	wantBytes := int64(270 << 30)
	if res.ClusterBytes != wantBytes {
		t.Fatalf("ClusterBytes: got %d want %d", res.ClusterBytes, wantBytes)
	}
	if math.Abs(res.GBPerPrimaryShard-30) > 1e-9 {
		t.Fatalf("GBPerPrimaryShard: got %v want 30", res.GBPerPrimaryShard)
	}
	if res.SizeWarning != SizeWarningNone {
		t.Fatalf("SizeWarning: got %s want %s", res.SizeWarning, SizeWarningNone)
	}
	denom := float64(3*2 + 3)
	wantRead := (3000.0 / 60.0) / denom
	if math.Abs(res.ReadPerPiece-wantRead) > 1e-9 {
		t.Fatalf("ReadPerPiece: got %v want %v", res.ReadPerPiece, wantRead)
	}
	if math.Abs(res.WritePerShard-writeTotalRPS/3.0) > 1e-9 {
		t.Fatalf("WritePerShard: got %v", res.WritePerShard)
	}
	if !res.HasExpectedNodes {
		t.Fatal("expected successful allocation for default scenario")
	}
	if res.PrimarySlotsFilled != 3 || res.ReplicaSlotsFilled != 6 {
		t.Fatalf("allocation counts: prim %d rep %d", res.PrimarySlotsFilled, res.ReplicaSlotsFilled)
	}
}

func TestMessages_needsShard(t *testing.T) {
	res := Compute(Inputs{DataNodes: 3, Shards: 0, ReplicasPerShard: 1})
	if len(res.Messages) == 0 {
		t.Fatal("expected message for zero shards")
	}
}

func TestReplicaAllocation_noSameShardOnNode(t *testing.T) {
	res := Compute(Inputs{
		DataNodes: 3, DedicatedMasters: 0, Shards: 3, ReplicasPerShard: 2, GBSize: 90,
	})
	for node, pieces := range res.Allocation {
		seen := map[string]bool{}
		for _, p := range pieces {
			key := p.Shard
			if seen[key] {
				t.Fatalf("node %d has duplicate shard %s", node, key)
			}
			seen[key] = true
		}
	}
}

func TestNodeResourceViews_heapDetailAndCover(t *testing.T) {
	in := Inputs{
		DataNodes:          2,
		Shards:             2,
		ReplicasPerShard:   1,
		GBSize:             40,
		Documents:          100,
		ReadRPS:            10,
		WriteRPS:           10,
		RAMGiBPerDataNode:  64,
		DiskGiBPerDataNode: 500,
	}
	res := Compute(in)
	rows := NodeSummaries(in, res.Allocation)
	views := NodeResourceViews(in, rows)
	if len(views) != 2 {
		t.Fatalf("views len %d", len(views))
	}
	for _, v := range views {
		if v.DiskUsePct < 0 || v.DiskUsePct > 100 {
			t.Fatalf("disk pct %v", v.DiskUsePct)
		}
		sum := v.FieldDataGiB + v.QueryBufferGiB + v.IndexBufferGiB + v.HeapAvailGiB
		if math.Abs(sum-v.HeapCapGiB) > 1e-6 {
			t.Fatalf("heap detail sum %v vs cap %v", sum, v.HeapCapGiB)
		}
		if v.PageCacheCoversHotPct < 0 || v.PageCacheCoversHotPct > 100 {
			t.Fatalf("cover pct %v", v.PageCacheCoversHotPct)
		}
	}
}

func TestFractionalGiBPlanning(t *testing.T) {
	input := Inputs{GBSize: 0.25, DataNodes: 2, Shards: 1, ReplicasPerShard: 1, RAMGiBPerDataNode: 8, DiskGiBPerDataNode: 2}
	parsed, msg := ParseFields(input.Fields())
	if msg != "" || parsed != input {
		t.Fatalf("fields round trip: %+v %s", parsed, msg)
	}
	result := Compute(input)
	if result.ClusterBytes != 1<<29 || result.ExpectedMinNodes != 2 {
		t.Fatalf("result: %+v", result)
	}
	for _, node := range NodeResourceViews(input, NodeSummaries(input, result.Allocation)) {
		if node.DataGiB != 0.25 || node.DiskUsePct != 12.5 {
			t.Fatalf("usage: %+v", node)
		}
	}
}

func TestAllocationKeepsReplicasSeparateAndBalanced(t *testing.T) {
	for nodes := 1; nodes <= 8; nodes++ {
		for shards := 1; shards <= 12; shards++ {
			for replicas := 0; replicas <= nodes+1; replicas++ {
				alloc, p, r := allocatePieces(nodes, shards, replicas)
				copies := min(replicas+1, nodes)
				if len(alloc) != nodes || p != shards || r != shards*(copies-1) {
					t.Fatalf("allocation for %d nodes %d shards %d replicas: got %d primary, %d replicas", nodes, shards, replicas, p, r)
				}
				counts := make(map[string]int)
				for _, pieces := range alloc {
					if len(pieces) < shards*copies/nodes || len(pieces) > (shards*copies+nodes-1)/nodes {
						t.Fatalf("unbalanced allocation for %d nodes %d shards %d replicas: %v", nodes, shards, replicas, alloc)
					}
					seen := make(map[string]bool)
					for _, piece := range pieces {
						if seen[piece.Shard] {
							t.Fatalf("duplicate shard on node: %v", pieces)
						}
						seen[piece.Shard] = true
						counts[piece.Shard]++
					}
				}
				for shard, count := range counts {
					if count != copies {
						t.Fatalf("%s: got %d copies, expected %d", shard, count, copies)
					}
				}
			}
		}
	}
}

func TestRejectInvalidPlansBeforeRendering(t *testing.T) {
	for position, value := range map[int]string{0: "-1", 1: "1000000000", 2: "99999999", 3: "999999999", 4: "NaN", 6: "+Inf", 7: "-2", 8: "oops", 9: "-1"} {
		fields := DefaultFields()
		fields[position] = value
		if _, msg := ParseFields(fields); msg == "" {
			t.Fatalf("accepted %s for field %d", value, position)
		}
	}
}
