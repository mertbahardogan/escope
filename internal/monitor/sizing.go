package monitor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
)

const (
	fitYes              = "Fits"
	fitNo               = "Shortfall"
	fitUnknown          = "Unknown"
	fitNA               = "N/A"
	liveReserveFraction = 0.10
	reservePrecision    = 100
)

type IndexSizing struct {
	Index, Selected    string
	Fields             []string
	Vectors            []VectorField
	Nodes              []CacheNode
	ReserveGiB         float64
	SearchFit, FullFit string
	Warnings           []string
	Inputs             calculator.Inputs    `json:"-"`
	Stats              *models.ClusterStats `json:"-"`
}

type CacheNode struct {
	Name                                       string
	Copies                                     int `json:",omitempty"`
	RAM, Heap, Budget, SearchBytes, StoreBytes *float64
	SearchPercent, FullPercent                 *float64
	SearchRemainingBytes, FullRemainingBytes   *float64
	SearchShortfall, FullShortfall             float64
	SearchFit, FullFit                         string
}

type sizingSource struct {
	interfaces.ElasticClient
	nodes, stats map[string]any
}

func (s sizingSource) GetNodesStats(context.Context) (map[string]any, error) { return s.nodes, nil }
func (s sizingSource) GetIndexStats(context.Context, string) (map[string]any, error) {
	return s.stats, nil
}

func validateReserve(reserve *float64) error {
	if reserve != nil && (*reserve < 0 || *reserve > math.MaxFloat64/constants.BytesInGB || math.IsInf(*reserve, 0) || math.IsNaN(*reserve)) {
		return errors.New("reserve must be finite and non-negative")
	}
	return nil
}

func (n *CacheNode) defaultReserve() float64 {
	if n.RAM == nil {
		return calculator.DefaultReserveGiB
	}
	return min(calculator.DefaultReserveGiB, math.Floor(*n.RAM/constants.BytesInGB*liveReserveFraction*reservePrecision)/reservePrecision)
}

func (n *CacheNode) assess(reserveGiB float64) {
	if n.RAM != nil && *n.RAM > 0 && n.Heap != nil && *n.Heap > 0 {
		budget := max(0, *n.RAM-*n.Heap-reserveGiB*constants.BytesInGB)
		n.Budget = &budget
	}
	n.SearchFit, n.SearchPercent, n.SearchRemainingBytes, n.SearchShortfall = cacheFit(n.SearchBytes, n.Budget)
	n.FullFit, n.FullPercent, n.FullRemainingBytes, n.FullShortfall = cacheFit(n.StoreBytes, n.Budget)
}

func LoadIndexSizing(ctx context.Context, client interfaces.ElasticClient, index, selected string, reserve *float64) (*IndexSizing, error) {
	if index == "" {
		return nil, errors.New("select an index for live sizing")
	}
	if err := validateReserve(reserve); err != nil {
		return nil, err
	}
	source := sizingSource{ElasticClient: client}
	var err error
	source.nodes, err = client.GetNodesStats(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := services.NewClusterService(source).GetClusterStats(ctx)
	if err != nil {
		return nil, err
	}
	source.stats, err = elastic.CalculatorStats(ctx, client.GetClient(), index)
	if err != nil {
		return nil, err
	}
	seed := calculator.FromStats(stats)
	if err := services.NewIndexService(source).MergeCalculatorInputsFromIndex(ctx, index, seed); err != nil {
		return nil, err
	}
	mapping, err := client.GetIndexMapping(ctx, index)
	if err != nil {
		return nil, fmt.Errorf("cannot read mapping for %q: %w", index, err)
	}
	plan := &IndexSizing{Index: index, Stats: stats, Inputs: *seed, Vectors: vectorFields(mapping, nil)}
	for _, v := range plan.Vectors {
		if v.Kind == unknown || v.Dimensions == 0 {
			defaults, err := elastic.VectorDefaults(ctx, client.GetClient(), index)
			if err == nil {
				plan.Vectors = vectorFields(mapping, defaults)
			} else {
				plan.Warnings = append(plan.Warnings, "Elasticsearch could not resolve omitted mapping defaults. Unspecified settings are marked unknown.")
			}
			break
		}
	}
	plan.assess(source.stats, source.nodes, reserve)
	if err := plan.selectField(selected); err != nil {
		return nil, err
	}
	return plan, nil
}

func (p *IndexSizing) selectField(selected string) error {
	var match *VectorField
	for i := range p.Vectors {
		v := &p.Vectors[i]
		if !v.Supported {
			continue
		}
		if selected == "" {
			match = v
			break
		}
		if selected == v.Path || selected == v.Index+"/"+v.Path {
			if match != nil {
				return fmt.Errorf("multiple fields match %q, use index/field", selected)
			}
			match = v
		}
	}
	if match == nil && selected != "" {
		return fmt.Errorf("no supported float HNSW field %q in %s", selected, p.Index)
	}
	in := &p.Inputs
	in.Dimensions = 0
	in.IncludesVectors = true
	in.ReserveGiB = p.ReserveGiB
	if match != nil {
		p.Selected = match.Index + "/" + match.Path
		in.Bits, in.M = match.Bits, match.M
		in.Dimensions = match.Dimensions
	}
	p.Fields = in.Fields()
	return nil
}

func cacheNode(id string, info map[string]any) *CacheNode {
	return &CacheNode{
		Name:       cmp.Or(mappingString(info, constants.NameField), id),
		RAM:        memoryLimit(object(info, constants.OSField)),
		Heap:       field(info, constants.JVMField, constants.MemField, constants.HeapMaxInBytesField),
		StoreBytes: new(float64), SearchBytes: new(float64),
	}
}

type searchEstimate struct {
	bytes                 float64
	count                 *float64
	measured              bool
	vectors               []*VectorField
	usedMapping, usedDocs bool
}

func (e *searchEstimate) addCopy(n *CacheNode, shard map[string]any) {
	n.Copies++
	if size := field(shard, constants.StoreField, constants.SizeInBytesField); size != nil && n.StoreBytes != nil {
		*n.StoreBytes += *size
	} else {
		n.StoreBytes = nil
	}
	if n.SearchBytes == nil || len(e.vectors) == 0 {
		return
	}
	values := field(shard, constants.DenseVectorField, constants.ValueCountField)
	if values != nil && *values == 0 {
		return
	}
	if e.measured && e.count != nil && *e.count > 0 && values != nil {
		*n.SearchBytes += e.bytes * (*values / *e.count)
		return
	}
	if len(e.vectors) == 1 && e.vectors[0].Supported && values != nil {
		v := e.vectors[0]
		*n.SearchBytes += *values * calculator.SearchBytesPerVector(v.Dimensions, v.Bits, v.M)
		e.usedMapping = true
		return
	}
	docs := field(shard, constants.DocsField, constants.CountField)
	if docs == nil {
		n.SearchBytes = nil
		return
	}
	for _, v := range e.vectors {
		if !v.Supported {
			n.SearchBytes = nil
			return
		}
		*n.SearchBytes += *docs * calculator.SearchBytesPerVector(v.Dimensions, v.Bits, v.M)
	}
	e.usedDocs = true
}

func (p *IndexSizing) assess(stats, nodes map[string]any, reserve *float64) {
	byIndex := map[string][]*VectorField{}
	indexed := false
	for i := range p.Vectors {
		v := &p.Vectors[i]
		byIndex[v.Index] = append(byIndex[v.Index], v)
		if v.Kind != unindexed {
			indexed = true
		}
	}
	nodeStats := object(nodes, constants.NodesField)
	placed := map[string]*CacheNode{}
	complete, estimated, assumed := true, false, false
	copies := 0
	p.ReserveGiB = calculator.DefaultReserveGiB
	for index, raw := range object(stats, constants.IndicesField) {
		data, _ := raw.(map[string]any)
		vectors := byIndex[index]
		measured, known := measuredSearch(data, vectors)
		count := field(data, constants.TotalField, constants.DenseVectorField, constants.ValueCountField)
		e := searchEstimate{bytes: measured, count: count, measured: known, vectors: vectors}
		for _, shards := range object(data, constants.ShardsField) {
			placements, _ := shards.([]any)
			for _, item := range placements {
				shard, _ := item.(map[string]any)
				routing := object(shard, constants.RoutingField)
				id := mappingString(routing, constants.ShardRowNodeField)
				if id == "" || mappingString(routing, constants.StateField) != constants.ShardStateStarted {
					complete = false
					continue
				}
				copies++
				n := placed[id]
				if n == nil {
					n = cacheNode(id, object(nodeStats, id))
					placed[id] = n
					p.ReserveGiB = min(p.ReserveGiB, n.defaultReserve())
				}
				e.addCopy(n, shard)
			}
		}
		estimated = estimated || e.usedMapping
		assumed = assumed || e.usedDocs
	}
	if reserve != nil {
		p.ReserveGiB = *reserve
	}
	complete = complete && copies > 0 && copies == p.Inputs.Shards*(p.Inputs.ReplicasPerShard+1)
	if !complete {
		p.Warnings = append(p.Warnings, "Some shard copies are unassigned, relocating or missing statistics. Cluster fit is unknown.")
	}
	if estimated {
		p.Warnings = append(p.Warnings, "Some vector file sizes are unavailable. Search estimates use mapped HNSW settings and shard vector counts.")
	}
	if assumed {
		p.Warnings = append(p.Warnings, "Vector statistics are incomplete. Search estimates assume one vector per mapped field per Lucene document.")
	}
	if len(p.Vectors) > 0 && !slices.ContainsFunc(p.Vectors, func(v VectorField) bool { return v.Supported }) {
		p.Warnings = append(p.Warnings, "No indexed float HNSW field is available for the editable projection.")
	}
	if len(p.Vectors) > 0 && p.Inputs.Documents == 0 {
		p.Warnings = append(p.Warnings, "The index is empty. Enter a document count to model future vectors.")
	}
	p.SearchFit, p.FullFit = fitYes, fitYes
	for _, n := range placed {
		if !indexed {
			n.SearchBytes = nil
		}
		n.assess(p.ReserveGiB)
		if !indexed {
			n.SearchFit = fitNA
		}
		p.SearchFit = combineFit(p.SearchFit, n.SearchFit)
		p.FullFit = combineFit(p.FullFit, n.FullFit)
		p.Nodes = append(p.Nodes, *n)
	}
	slices.SortFunc(p.Nodes, func(a, b CacheNode) int { return strings.Compare(a.Name, b.Name) })
	if !complete {
		p.SearchFit, p.FullFit = fitUnknown, fitUnknown
	}
	if !indexed {
		p.SearchFit = fitNA
	}
	if complete && p.SearchFit == fitUnknown {
		p.Warnings = append(p.Warnings, "Search fit requires vector file sizes or a supported HNSW mapping with shard counts, plus RAM and heap statistics.")
	}
}

func cacheFit(needed, budget *float64) (status string, percent, remaining *float64, shortfall float64) {
	if needed == nil || budget == nil {
		return fitUnknown, nil, nil, 0
	}
	if *budget > 0 {
		pct := *needed / *budget * constants.HundredMultiplier
		percent = &pct
	}
	if *needed > *budget {
		return fitNo, percent, new(float64), math.Ceil(*needed - *budget)
	}
	left := math.Floor(*budget - *needed)
	return fitYes, percent, &left, 0
}

func combineFit(a, b string) string {
	if a == fitNo || b == fitNo {
		return fitNo
	}
	if a == fitUnknown || b == fitUnknown {
		return fitUnknown
	}
	return b
}
