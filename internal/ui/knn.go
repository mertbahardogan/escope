package ui

import (
	"fmt"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/util"
)

func KNNRows(in calculator.Inputs, result calculator.Result) [][]string {
	p := result.KNN
	if p == nil {
		return nil
	}
	size := func(v float64) string {
		if v >= 1 {
			return fmt.Sprintf("%.2f GiB", v)
		}
		return util.FormatBytes(int64(v * constants.BytesInGB))
	}
	rows := [][]string{
		{"HNSW", fmt.Sprintf("%d dimensions, %s, M=%d", in.Dimensions, calculator.Quantization[in.Bits], in.M)},
		{"Raw vectors · all copies", size(p.RawGiB)},
		{"Quantized vectors · all copies", size(p.QuantizedGiB)},
		{"HNSW graph · all copies", size(p.GraphGiB)},
		{"Search cache · cluster", size(p.SearchGiB)},
		{"Full store · cluster", size(p.FullGiB)},
	}
	if !result.HasExpectedNodes {
		return append(rows, []string{"Placement", "Add data nodes to place all copies"})
	}
	fit := func(ok bool) string {
		if ok {
			return "fits"
		}
		return "shortfall"
	}
	return append(rows, [][]string{
		{"Page cache budget / node", size(p.CachePerNodeGiB)},
		{"Search cache · busiest node", size(p.SearchPerNodeGiB) + " · " + fit(p.SearchFits)},
		{"Full cache · busiest node", size(p.FullPerNodeGiB) + " · " + fit(p.AllFits)},
		{"RAM / node for search", fmt.Sprintf("%.0f GiB", p.RAMForSearchGiB)},
		{"RAM / node for all data", fmt.Sprintf("%.0f GiB", p.RAMForAllGiB)},
	}...)
}
