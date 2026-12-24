package calculator

import (
	"math"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestVectorFileSizes(t *testing.T) {
	for _, tt := range []struct{ bits, dims, encoded int }{
		{FloatBits, 128, 0}, {Int8Bits, 128, 144}, {Int4Bits, 128, 80}, {BBQBits, 64, 22}, {BBQBits, 128, 30}, {BBQBits, 129, 38},
	} {
		in := Inputs{DataNodes: 3, Shards: 2, ReplicasPerShard: 1, Documents: 100, VectorsPerDoc: 2, Dimensions: tt.dims, Bits: tt.bits, M: 16, RAMGiBPerDataNode: 64}
		result := Compute(in)
		p := result.KNN
		const copies = 400
		raw := float64(copies * tt.dims * 4)
		graph := float64(copies * 64)
		quantized := float64(copies * tt.encoded)
		search := graph + quantized
		if tt.bits == FloatBits {
			search += raw
		}
		if p.RawGiB*constants.BytesInGB != raw || p.QuantizedGiB*constants.BytesInGB != quantized || p.GraphGiB*constants.BytesInGB != graph || p.SearchGiB*constants.BytesInGB != search || float64(result.ClusterBytes) != raw+graph+quantized {
			t.Fatalf("%+v: %+v", tt, p)
		}
		if p.PeakCopies != 2 || p.FullPerNodeGiB != p.FullGiB/2 || !p.AllFits {
			t.Fatal(p)
		}
		rows := NodeSummaries(in, result.Allocation)
		if rows[0].BytesAll != result.ClusterBytes/2 {
			t.Fatal(rows)
		}
	}
}

func TestKNNCacheTargets(t *testing.T) {
	in := Inputs{DataNodes: 1, Shards: 1, GBSize: 90, Documents: 1 << 20, Dimensions: 1024, M: 16, VectorsPerDoc: 1, Bits: Int8Bits, ReserveGiB: 2, RAMGiBPerDataNode: 64}
	p := Compute(in).KNN
	if !p.SearchFits || p.AllFits || p.CachePerNodeGiB != 31 || p.RAMForSearchGiB != 7 || p.RAMForAllGiB != 129 {
		t.Fatal(p)
	}
	in.IncludesVectors = true
	p = Compute(in).KNN
	if p.FullGiB != 90 || p.RAMForAllGiB != 123 {
		t.Fatal(p)
	}
	in.RAMGiBPerDataNode = p.RAMForAllGiB
	if !Compute(in).KNN.AllFits {
		t.Fatal("full cache should fit")
	}
	in.ReplicasPerShard = 1
	p = Compute(in).KNN
	if p.SearchFits || p.AllFits {
		t.Fatal("unplaced replicas counted as fitting")
	}
	in.Dimensions = 0
	result := Compute(in)
	views := NodeResourceViews(in, NodeSummaries(in, result.Allocation))
	if result.KNN != nil || views[0].OSPageCacheGiB != in.RAMGiBPerDataNode-31 {
		t.Fatal("disabled kNN changed cache sizing")
	}
}

func TestKNNInputs(t *testing.T) {
	fields := DefaultFields()
	fields[DimensionsField] = "768"
	in, msg := ParseFields(fields)
	if msg != "" {
		t.Fatal(msg)
	}
	if again, msg := ParseFields(in.Fields()); msg != "" || again != in {
		t.Fatal(again, msg)
	}
	for _, change := range []func(*Inputs){
		func(x *Inputs) { x.Dimensions = 4097 },
		func(x *Inputs) { x.Dimensions = 65; x.Bits = Int4Bits },
		func(x *Inputs) { x.Dimensions = 63; x.Bits = BBQBits },
		func(x *Inputs) { x.Bits = 3 },
		func(x *Inputs) { x.VectorsPerDoc = 0 },
		func(x *Inputs) { x.M = 513 },
		func(x *Inputs) { x.Documents = math.MaxInt64 },
		func(x *Inputs) { x.ReserveGiB = math.NaN() },
	} {
		invalid := in
		change(&invalid)
		if _, msg := ParseFields(invalid.Fields()); msg == "" {
			t.Fatal("accepted invalid input", invalid)
		}
	}
}
