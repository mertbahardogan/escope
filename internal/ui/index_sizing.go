package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/util"
)

func FormatIndexSizing(p *monitor.IndexSizing) string {
	var out strings.Builder
	formatter := NewGenericTableFormatter()
	num := func(n int) string {
		if n <= 0 {
			return constants.DashString
		}
		return strconv.Itoa(n)
	}
	fmt.Fprintf(&out, "Live index · %s · %d documents · %g GiB reserve per node\n", p.Index, p.Inputs.Documents, p.ReserveGiB)
	fmt.Fprintf(&out, "Search cache · %s    Full index · %s\n", p.SearchFit, p.FullFit)
	if len(p.Vectors) == 0 {
		out.WriteString("No dense vector fields found.\n")
	} else {
		fields := make([][]string, 0, len(p.Vectors))
		for _, v := range p.Vectors {
			path := v.Index + "/" + v.Path
			if p.Selected == path {
				path = "› " + path
			}
			count := constants.DashString
			if v.Vectors != nil {
				count = strconv.FormatFloat(*v.Vectors, 'f', 0, 64)
			}
			fields = append(fields, []string{path, v.Element, num(v.Dimensions), v.Kind, v.Quantization, num(v.M), count, cacheSize(v.SearchBytes)})
		}
		out.WriteString(formatter.FormatTable([]string{"Index / field", "Element", "Dims", "Index type", "Quantization", "M", "Primary vectors", "Search files"}, fields))
	}
	if len(p.Nodes) > 0 {
		nodes := make([][]string, 0, len(p.Nodes))
		for _, n := range p.Nodes {
			nodes = append(nodes, []string{n.Name, num(n.Copies), cacheSize(n.RAM), cacheSize(n.Heap), cacheSize(n.Budget), cacheSize(n.SearchBytes), FormatCachePercent(n.SearchPercent), cacheStatus(n.SearchFit, n.SearchRemainingBytes, n.SearchShortfall), cacheSize(n.StoreBytes), FormatCachePercent(n.FullPercent), cacheStatus(n.FullFit, n.FullRemainingBytes, n.FullShortfall)})
		}
		out.WriteString(formatter.FormatTable([]string{"Node", "Copies", "RAM", "Heap", "Budget", "Search est.", "Search %", "Search fit", "Store", "Full %", "Full fit"}, nodes))
	}
	for _, w := range p.Warnings {
		fmt.Fprintln(&out, w)
	}
	out.WriteString("This estimate covers the selected index. Use knn --all-indices for shared page cache fit.\n")
	return out.String()
}

func FormatVectorCacheNodes(p *monitor.VectorCache) string {
	return formatVectorCache(p, "", false)
}

func FormatVectorCache(p *monitor.VectorCache, node string) string {
	return formatVectorCache(p, node, true)
}

func formatVectorCache(p *monitor.VectorCache, node string, details bool) string {
	if p == nil {
		return ""
	}
	var out strings.Builder
	var totals, contributions [][]string
	for _, n := range p.Nodes {
		if node != "" && node != n.Name {
			continue
		}
		totals = append(totals, []string{
			n.Name, strconv.Itoa(len(n.Indices)), cacheSize(n.Budget),
			cacheSize(n.SearchBytes), FormatCachePercent(n.SearchPercent), cacheStatus(n.SearchFit, n.SearchRemainingBytes, n.SearchShortfall),
			cacheSize(n.StoreBytes), FormatCachePercent(n.FullPercent), cacheStatus(n.FullFit, n.FullRemainingBytes, n.FullShortfall),
		})
		if !details {
			continue
		}
		for _, entry := range n.Indices {
			contributions = append(contributions, []string{n.Name, entry.Index, cacheSize(entry.SearchBytes), cacheSize(entry.StoreBytes)})
		}
	}
	if len(totals) > 0 {
		fmt.Fprintf(&out, "Shared page cache · all vector indices · %g GiB reserve per node\n", p.ReserveGiB)
		table := NewGenericTableFormatter()
		out.WriteString(table.FormatTable([]string{"Node", "Indices", "Budget", "Search", "Search %", "Search fit", "Full store", "Full %", "Full fit"}, totals))
		if len(contributions) > 0 {
			out.WriteString(table.FormatTable([]string{"Node", "Local index", "Search", "Full store"}, contributions))
		}
	} else if len(p.Warnings) == 0 {
		out.WriteString("No local vector data reported.\n")
	}
	for _, w := range p.Warnings {
		fmt.Fprintln(&out, w)
	}
	return out.String()
}

const smallestCachePercent = 0.01

func FormatCachePercent(percent *float64) string {
	if percent == nil {
		return constants.DashString
	}
	if *percent > 0 && *percent < smallestCachePercent {
		return "<0.01%"
	}
	return fmt.Sprintf("%.2f%%", *percent)
}

func cacheStatus(status string, remaining *float64, shortfall float64) string {
	if shortfall > 0 {
		return status + " " + util.FormatBytes(int64(shortfall))
	}
	if remaining != nil {
		return status + ", " + cacheSize(remaining) + " left"
	}
	return status
}

func cacheSize(n *float64) string {
	if n == nil {
		return constants.DashString
	}
	switch {
	case *n >= constants.BytesInGB:
		return fmt.Sprintf("%.2f GiB", *n/constants.BytesInGB)
	case *n >= constants.BytesInMB:
		return fmt.Sprintf("%.2f MiB", *n/constants.BytesInMB)
	}
	return util.FormatBytes(int64(*n))
}
