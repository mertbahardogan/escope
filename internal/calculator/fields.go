package calculator

import (
	"math"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/models"
)

func DefaultFields() []string {
	return []string{
		"3",
		"0",
		"3",
		"2",
		"90",
		"10000000",
		"50",
		"50",
		"64",
		"2000",
		"0",
		strconv.Itoa(Int8Bits),
		strconv.Itoa(DefaultM),
		"1",
		strconv.Itoa(DefaultReserveGiB),
		"0",
	}
}

func (seed Inputs) Fields() []string {
	included := "0"
	if seed.IncludesVectors {
		included = "1"
	}
	return []string{
		strconv.Itoa(seed.DataNodes),
		strconv.Itoa(seed.DedicatedMasters),
		strconv.Itoa(seed.Shards),
		strconv.Itoa(seed.ReplicasPerShard),
		formatFloatTrim(seed.GBSize),
		strconv.FormatInt(seed.Documents, 10),
		formatFloatTrim(seed.ReadRPS),
		formatFloatTrim(seed.WriteRPS),
		formatFloatTrim(seed.RAMGiBPerDataNode),
		formatFloatTrim(seed.DiskGiBPerDataNode),
		strconv.Itoa(seed.Dimensions),
		strconv.Itoa(seed.Bits),
		strconv.Itoa(seed.M),
		strconv.Itoa(seed.VectorsPerDoc),
		formatFloatTrim(seed.ReserveGiB),
		included,
	}
}

func formatFloatTrim(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func ParseFields(s []string) (Inputs, string) {
	var in Inputs
	if len(s) == DimensionsField {
		s = append(s[:len(s):len(s)], DefaultFields()[DimensionsField:]...)
	}
	if len(s) != FieldCount {
		return in, "invalid calculator field count"
	}
	var err error

	parseInt := func(i int) (int, error) {
		v := strings.TrimSpace(s[i])
		if v == "" {
			return 0, nil
		}
		return strconv.Atoi(v)
	}
	parseI64 := func(i int) (int64, error) {
		v := strings.TrimSpace(s[i])
		if v == "" {
			return 0, nil
		}
		return strconv.ParseInt(v, 10, 64)
	}
	parseF := func(i int) (float64, error) {
		v := strings.TrimSpace(s[i])
		if v == "" {
			return 0, nil
		}
		return strconv.ParseFloat(v, 64)
	}

	if in.DataNodes, err = parseInt(0); err != nil {
		return in, "invalid data nodes"
	}
	if in.DedicatedMasters, err = parseInt(1); err != nil {
		return in, "invalid dedicated masters"
	}
	if in.Shards, err = parseInt(2); err != nil {
		return in, "invalid primary shards"
	}
	if in.ReplicasPerShard, err = parseInt(3); err != nil {
		return in, "invalid replicas per shard"
	}
	if in.GBSize, err = parseF(4); err != nil {
		return in, "invalid GiB size"
	}
	if in.Documents, err = parseI64(5); err != nil {
		return in, "invalid documents"
	}
	if in.ReadRPS, err = parseF(6); err != nil {
		return in, "invalid read rps"
	}
	if in.WriteRPS, err = parseF(7); err != nil {
		return in, "invalid write rps"
	}
	if in.RAMGiBPerDataNode, err = parseF(8); err != nil {
		return in, "invalid RAM per data node"
	}
	if in.DiskGiBPerDataNode, err = parseF(9); err != nil {
		return in, "invalid disk per data node"
	}

	if in.Dimensions, err = parseInt(DimensionsField); err != nil {
		return in, "invalid dimensions"
	}
	if in.Bits, err = parseInt(QuantizationField); err != nil {
		return in, "invalid quantization"
	}
	if in.M, err = parseInt(ConnectionsField); err != nil {
		return in, "invalid HNSW M"
	}
	if in.VectorsPerDoc, err = parseInt(VectorsField); err != nil {
		return in, "invalid vectors per document"
	}
	if in.ReserveGiB, err = parseF(ReserveField); err != nil {
		return in, "invalid memory reserve"
	}
	included, err := parseInt(IncludesVectorsField)
	if err != nil || included < 0 || included > 1 {
		return in, "invalid primary size mode"
	}
	in.IncludesVectors = included == 1
	return in.validated()
}

func (in Inputs) validated() (Inputs, string) {
	if msg := in.validateKNN(); msg != "" {
		return in, msg
	}
	for _, v := range []float64{in.ReserveGiB, in.GBSize, in.ReadRPS, in.WriteRPS, in.DiskGiBPerDataNode, in.RAMGiBPerDataNode} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return Inputs{}, "values must be finite and non-negative"
		}
	}
	if min(in.DataNodes, in.DedicatedMasters, in.Shards, in.ReplicasPerShard) < 0 || in.Documents < 0 {
		return Inputs{}, "values must be non-negative"
	}
	if max(in.DataNodes, in.DedicatedMasters, in.Shards, in.ReplicasPerShard) > constants.MaxCalculatorEntries || in.Shards > constants.MaxCalculatorEntries/(1+in.ReplicasPerShard) {
		return Inputs{}, "too many nodes or shard copies to display"
	}
	if in.primaryPlan().FullGiB*(1+float64(in.ReplicasPerShard))*constants.BytesInGB >= math.MaxInt64 {
		return Inputs{}, "total store exceeds the supported byte range"
	}
	if in.RAMGiBPerDataNode < 1 {
		in.RAMGiBPerDataNode = 1
	}
	if in.DiskGiBPerDataNode < 1 {
		in.DiskGiBPerDataNode = 1
	}
	return in, ""
}

func FromStats(st *models.ClusterStats) *Inputs {
	replicas := 0
	if st.PrimaryShards > 0 {
		replicas = st.TotalShards/st.PrimaryShards - 1
	}
	if replicas < 0 {
		replicas = 0
	}

	gbSize := 0.0
	if st.TotalShards > 0 && st.UsedDiskBytes > 0 {
		primaryBytes := float64(st.UsedDiskBytes) * float64(st.PrimaryShards) / float64(st.TotalShards)
		gbSize = primaryBytes / constants.BytesInGB
	}

	perNode := func(dataBytes, totalBytes int64, fallback float64) float64 {
		if dataBytes > 0 && st.DataNodes > 0 {
			return float64(dataBytes) / float64(st.DataNodes) / constants.BytesInGB
		}
		if totalBytes > 0 && st.TotalNodes > 0 {
			return float64(totalBytes) / float64(st.TotalNodes) / constants.BytesInGB
		}
		return fallback
	}

	return &Inputs{
		Bits: Int8Bits, M: DefaultM, VectorsPerDoc: 1, ReserveGiB: DefaultReserveGiB, IncludesVectors: true,
		DataNodes:          st.DataNodes,
		DedicatedMasters:   st.DedicatedMasters,
		Shards:             st.PrimaryShards,
		ReplicasPerShard:   replicas,
		GBSize:             gbSize,
		Documents:          st.TotalDocuments,
		ReadRPS:            3000.0 / 60.0,
		WriteRPS:           500.0 / 60.0,
		RAMGiBPerDataNode:  perNode(st.DataMemoryBytes, st.TotalMemoryBytes, 64),
		DiskGiBPerDataNode: perNode(st.DataDiskBytes, st.TotalDiskBytes, 2000),
	}
}
