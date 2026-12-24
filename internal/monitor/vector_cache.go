package monitor

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
)

type VectorCache struct {
	ClusterName        string `json:"-"`
	Nodes              []VectorCacheNode
	MaxSearchPercent   *float64
	MaxSearchNode      string
	Indices            int
	ReserveGiB         float64
	SearchFit, FullFit string
	Warnings           []string
}

type VectorCacheNode struct {
	CacheNode
	ID      string
	Roles   []string `json:"-"`
	Indices []VectorContribution
}

type VectorContribution struct {
	Index                   string
	SearchBytes, StoreBytes *float64
}

func (v *VectorStats) populated() bool {
	return v != nil && (positive(v.Count) || positive(v.FileBytes))
}

func (s *Snapshot) hasVectors() bool {
	for _, activity := range s.Activity {
		if activity.Vectors.populated() {
			return true
		}
	}
	for _, index := range s.Traffic {
		if index.Vectors.populated() {
			return true
		}
	}
	return false
}

func LoadVectorCache(ctx context.Context, client interfaces.ElasticClient, reserve *float64) (*VectorCache, error) {
	return loadVectorCache(ctx, client, reserve, nil)
}

func loadVectorCache(ctx context.Context, client interfaces.ElasticClient, reserve *float64, stats map[string]any) (*VectorCache, error) {
	if err := validateReserve(reserve); err != nil {
		return nil, err
	}
	es := client.GetClient()
	data, err := elastic.VectorNodeStats(ctx, es)
	if err != nil {
		return nil, err
	}
	nodes := object(data, constants.NodesField)
	if len(nodes) == 0 {
		return nil, errors.New("no per-node vector statistics available")
	}
	needFields, needMappings := false, false
	for id := range nodes {
		for _, raw := range object(nodes, id, constants.IndicesField, constants.IndicesField) {
			local, _ := raw.(map[string]any)
			v := vectorFiles(local)
			if v.populated() {
				needFields = needFields || positive(v.QuantizedBytes) || positive(v.BinaryBytes)
				needMappings = needMappings || !positive(v.FileBytes)
			}
		}
	}
	if needFields && stats == nil {
		stats, _ = elastic.VectorFieldStats(ctx, es)
	}
	var mappings map[string]any
	if needMappings {
		mappings, _ = elastic.VectorMappings(ctx, es)
	}
	return sharedFit(data, stats, mappings, reserve), nil
}

func positive(n *float64) bool { return n != nil && *n > 0 }

func mappedSearch(index string, mappings map[string]any, count *float64) *float64 {
	if !positive(count) {
		return nil
	}
	var bytes *float64
	for path, raw := range object(mappings, index, constants.MappingsField) {
		entry, _ := raw.(map[string]any)
		for _, item := range object(entry, constants.MappingField) {
			params, _ := item.(map[string]any)
			if field(params, constants.DimensionsField) == nil {
				continue
			}
			v := readVector(index, path, params, nil)
			if v.Kind == unindexed {
				continue
			}
			if bytes != nil || !v.Supported {
				return nil
			}
			size := *count * calculator.SearchBytesPerVector(v.Dimensions, v.Bits, v.M)
			bytes = &size
		}
	}
	return bytes
}

func localSearch(v *VectorStats, fields map[string]any) (*float64, bool) {
	if !positive(v.FileBytes) || v.GraphBytes == nil || v.DataBytes == nil {
		return nil, false
	}
	search := *v.GraphBytes
	if positive(v.QuantizedBytes) {
		search += *v.QuantizedBytes
	}
	if positive(v.BinaryBytes) {
		search += *v.BinaryBytes
	}
	if search+*v.DataBytes != *v.FileBytes {
		return nil, false
	}
	if !positive(v.QuantizedBytes) && !positive(v.BinaryBytes) {
		return v.FileBytes, false
	}
	if *v.DataBytes == 0 {
		return &search, false
	}
	var raw, originals float64
	for _, item := range fields {
		f, _ := item.(map[string]any)
		size := field(f, constants.VectorFieldDataBytes)
		if !positive(size) {
			continue
		}
		if positive(field(f, constants.VectorFieldScalarBytes)) || positive(field(f, constants.VectorFieldBinaryBytes)) {
			originals += *size
		} else {
			raw += *size
		}
	}
	if originals == 0 {
		return nil, false
	}
	search += *v.DataBytes * raw / (raw + originals)
	return &search, raw > 0
}

func addBytes(total, value *float64) *float64 {
	if total == nil || value == nil {
		return nil
	}
	*total += *value
	return total
}

func cachePressure(n VectorCacheNode) float64 {
	if n.SearchPercent != nil {
		return *n.SearchPercent
	}
	if n.SearchShortfall > 0 {
		return math.Inf(1)
	}
	return -1
}

func sharedFit(data, stats, mappings map[string]any, reserve *float64) *VectorCache {
	p := &VectorCache{ReserveGiB: calculator.DefaultReserveGiB, SearchFit: fitYes, FullFit: fitYes}
	p.ClusterName, _ = data[constants.ClusterNameField].(string)
	names := map[string]bool{}
	incomplete := positive(field(data, constants.NodeResultsField, constants.FailedField))
	estimated, mixed := false, false
	emptyReserve := p.ReserveGiB
	nodes := object(data, constants.NodesField)
	for id := range nodes {
		info := object(nodes, id)
		n := VectorCacheNode{ID: id, CacheNode: *cacheNode(id, info)}
		roles, _ := info[constants.RolesField].([]any)
		for _, value := range roles {
			if role, ok := value.(string); ok {
				n.Roles = append(n.Roles, role)
			}
		}
		indices := object(info, constants.IndicesField)
		count := field(indices, constants.DenseVectorField, constants.ValueCountField)
		var localCount float64
		for index, raw := range object(indices, constants.IndicesField) {
			local, _ := raw.(map[string]any)
			v := vectorFiles(local)
			if !v.populated() {
				continue
			}
			if v.Count != nil {
				localCount += *v.Count
			}
			names[index] = true
			fields := object(stats, constants.IndicesField, index, constants.TotalField, constants.DenseVectorField, constants.OffHeapField, constants.FieldDataField)
			search, blended := localSearch(v, fields)
			mixed = mixed || blended
			if search == nil && !positive(v.FileBytes) {
				search = mappedSearch(index, mappings, v.Count)
				estimated = estimated || search != nil
			}
			store := field(local, constants.StoreField, constants.SizeInBytesField)
			n.SearchBytes = addBytes(n.SearchBytes, search)
			n.StoreBytes = addBytes(n.StoreBytes, store)
			n.Indices = append(n.Indices, VectorContribution{Index: index, SearchBytes: search, StoreBytes: store})
		}
		if count != nil && *count != localCount {
			incomplete = true
			n.SearchBytes, n.StoreBytes = nil, nil
		} else if len(n.Indices) == 0 {
			if count == nil || !slices.ContainsFunc(n.Roles, models.IsDataRole) {
				continue
			}
			emptyReserve = min(emptyReserve, n.defaultReserve())
			n.Indices = []VectorContribution{}
		}
		slices.SortFunc(n.Indices, func(a, b VectorContribution) int {
			if (a.SearchBytes == nil) != (b.SearchBytes == nil) {
				if a.SearchBytes == nil {
					return 1
				}
				return -1
			}
			if a.SearchBytes != nil && *a.SearchBytes != *b.SearchBytes {
				return cmp.Compare(*b.SearchBytes, *a.SearchBytes)
			}
			return strings.Compare(a.Index, b.Index)
		})
		p.Nodes = append(p.Nodes, n)
		if len(n.Indices) > 0 {
			p.ReserveGiB = min(p.ReserveGiB, n.defaultReserve())
		}
	}
	for index, raw := range object(stats, constants.IndicesField) {
		info, _ := raw.(map[string]any)
		if !names[index] && vectorFiles(object(info, constants.TotalField)).populated() {
			incomplete = true
			break
		}
	}
	p.Indices = len(names)
	if p.Indices == 0 {
		p.ReserveGiB = emptyReserve
	}
	if reserve != nil {
		p.ReserveGiB = *reserve
	}
	p.assessNodes(estimated, mixed, incomplete)
	return p
}

func (p *VectorCache) assessNodes(estimated, mixed, incomplete bool) {
	for i := range p.Nodes {
		n := &p.Nodes[i]
		n.assess(p.ReserveGiB)
		if pct := n.SearchPercent; pct != nil && (p.MaxSearchPercent == nil || *pct > *p.MaxSearchPercent || *pct == *p.MaxSearchPercent && n.Name < p.MaxSearchNode) {
			p.MaxSearchPercent, p.MaxSearchNode = pct, n.Name
		}
		p.SearchFit = combineFit(p.SearchFit, n.SearchFit)
		p.FullFit = combineFit(p.FullFit, n.FullFit)
	}
	slices.SortFunc(p.Nodes, func(a, b VectorCacheNode) int {
		return cmp.Or(cmp.Compare(cachePressure(b), cachePressure(a)), cmp.Compare(b.SearchShortfall, a.SearchShortfall), cmp.Compare(b.FullShortfall, a.FullShortfall), strings.Compare(a.Name, b.Name))
	})
	if estimated {
		p.Warnings = append(p.Warnings, "Some search sizes use HNSW mappings and local vector counts because file sizes are unavailable.")
	}
	if mixed {
		p.Warnings = append(p.Warnings, "For indices mixing raw and quantized fields, raw search bytes use the index-wide field proportions.")
	}
	if incomplete {
		p.Warnings = append(p.Warnings, "Some nodes or local index statistics are missing.")
		p.SearchFit, p.FullFit = combineFit(p.SearchFit, fitUnknown), combineFit(p.FullFit, fitUnknown)
	} else if len(p.Nodes) == 0 {
		p.SearchFit, p.FullFit = fitNA, fitNA
	}
	if slices.ContainsFunc(p.Nodes, func(n VectorCacheNode) bool { return n.SearchFit == fitUnknown || n.FullFit == fitUnknown }) {
		p.Warnings = append(p.Warnings, "Some estimates are unknown because vector files, store sizes, RAM or maximum heap statistics are incomplete.")
	}
}
