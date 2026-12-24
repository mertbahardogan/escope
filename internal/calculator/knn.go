package calculator

import (
	"math"

	"github.com/mertbahardogan/escope/internal/constants"
)

const (
	DimensionsField = 10 + iota
	QuantizationField
	ConnectionsField
	VectorsField
	ReserveField
	IncludesVectorsField
	FieldCount
)

const (
	FloatBits           = 0
	Int8Bits            = 8
	Int4Bits            = 4
	BBQBits             = 1
	DefaultM            = 16
	MaxDimensions       = 4096
	MaxConnections      = 512
	DefaultDimensions   = 768
	DefaultReserveGiB   = 2
	minBBQDimensions    = 64
	floatBytes          = 4
	connectionBytes     = 4
	intOverhead         = 16
	binaryOverhead      = 14
	binaryAlignmentBits = 64
	bytesPerWord        = 8
	heapLimitGiB        = 31
	heapFraction        = 0.5
)

var Quantization = map[int]string{FloatBits: "none", Int8Bits: constants.Int8Encoding, Int4Bits: constants.Int4Encoding, BBQBits: constants.BinaryEncoding}

type KNNPlan struct {
	RawGiB, QuantizedGiB, GraphGiB                    float64
	SearchGiB, FullGiB                                float64
	PeakCopies                                        int
	SearchPerNodeGiB, FullPerNodeGiB, CachePerNodeGiB float64
	RAMForSearchGiB, RAMForAllGiB                     float64
	SearchFits, AllFits                               bool
}

func (in Inputs) validateKNN() string {
	if in.Dimensions < 0 || in.Dimensions > MaxDimensions {
		return "dimensions must be between 0 and 4096"
	}
	if in.Dimensions == 0 {
		return ""
	}
	if in.Documents <= 0 || in.VectorsPerDoc <= 0 || in.Shards <= 0 || in.DataNodes <= 0 {
		return "kNN requires documents, vectors per document, shards and data nodes"
	}
	if in.M < 1 || in.M > MaxConnections {
		return "HNSW M must be between 1 and 512"
	}
	if _, ok := Quantization[in.Bits]; !ok {
		return "choose none, int8, int4 or bbq quantization"
	}
	if in.Bits == Int4Bits && in.Dimensions%2 != 0 {
		return "int4 requires an even number of dimensions"
	}
	if in.Bits == BBQBits && in.Dimensions < minBBQDimensions {
		return "bbq requires at least 64 dimensions"
	}
	return ""
}

func (in Inputs) primaryPlan() KNNPlan {
	p := KNNPlan{FullGiB: in.GBSize}
	if in.Dimensions == 0 {
		return p
	}
	scale := float64(in.Documents) * float64(in.VectorsPerDoc) / constants.BytesInGB
	p.RawGiB = scale * float64(in.Dimensions*floatBytes)
	p.GraphGiB = scale * float64(in.M*connectionBytes)
	switch in.Bits {
	case Int8Bits:
		p.QuantizedGiB = scale * float64(in.Dimensions+intOverhead)
	case Int4Bits:
		p.QuantizedGiB = scale * float64(in.Dimensions/2+intOverhead)
	case BBQBits:
		words := (in.Dimensions + binaryAlignmentBits - 1) / binaryAlignmentBits
		p.QuantizedGiB = scale * float64(words*bytesPerWord+binaryOverhead)
	}
	p.SearchGiB = p.GraphGiB + p.QuantizedGiB
	if in.Bits == FloatBits {
		p.SearchGiB += p.RawGiB
	}
	files := p.GraphGiB + p.RawGiB + p.QuantizedGiB
	if in.IncludesVectors {
		p.FullGiB = max(in.GBSize, files)
	} else {
		p.FullGiB += files
	}
	return p
}

func (in Inputs) reserve() float64 {
	if in.Dimensions == 0 {
		return 0
	}
	return in.ReserveGiB
}

func (in Inputs) cacheBudget() float64 {
	ram := max(in.RAMGiBPerDataNode, 1)
	return max(0, ram-min(ram*heapFraction, heapLimitGiB)-in.reserve())
}

func (in Inputs) requiredRAM(cache float64) float64 {
	nonHeap := cache + in.reserve()
	return math.Ceil(min(nonHeap/(1-heapFraction), nonHeap+heapLimitGiB))
}

func (in Inputs) knnPlan(out Result) *KNNPlan {
	p := in.primaryPlan()
	for _, pieces := range out.Allocation {
		p.PeakCopies = max(p.PeakCopies, len(pieces))
	}
	peak := float64(p.PeakCopies) / float64(in.Shards)
	p.SearchPerNodeGiB = p.SearchGiB * peak
	p.FullPerNodeGiB = p.FullGiB * peak
	p.CachePerNodeGiB = in.cacheBudget()
	p.RAMForSearchGiB = in.requiredRAM(p.SearchPerNodeGiB)
	p.RAMForAllGiB = in.requiredRAM(p.FullPerNodeGiB)
	p.SearchFits = out.HasExpectedNodes && p.CachePerNodeGiB >= p.SearchPerNodeGiB
	p.AllFits = out.HasExpectedNodes && p.CachePerNodeGiB >= p.FullPerNodeGiB
	copies := float64(1 + in.ReplicasPerShard)
	p.RawGiB *= copies
	p.GraphGiB *= copies
	p.QuantizedGiB *= copies
	p.SearchGiB *= copies
	p.FullGiB *= copies
	return &p
}

func SearchBytesPerVector(dimensions, bits, m int) float64 {
	in := Inputs{Dimensions: dimensions, Bits: bits, M: m, Documents: 1, VectorsPerDoc: 1}
	return in.primaryPlan().SearchGiB * constants.BytesInGB
}
