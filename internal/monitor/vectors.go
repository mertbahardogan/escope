package monitor

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
)

const (
	unknown   = "unknown"
	unindexed = "unindexed"
)

type VectorField struct {
	Index, Path, Element, Kind, Quantization string
	Dimensions, M, Bits                      int
	Supported                                bool
	Vectors                                  *float64
	SearchBytes                              *float64
}

func object(data map[string]any, keys ...string) map[string]any {
	for _, key := range keys {
		data, _ = data[key].(map[string]any)
	}
	return data
}

func mappingString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func vectorFields(mapping, defaults map[string]any) []VectorField {
	result := []VectorField{}
	for source, raw := range mapping {
		index, _ := raw.(map[string]any)
		var walk func(map[string]any, string)
		walk = func(properties map[string]any, prefix string) {
			for name, item := range properties {
				property, _ := item.(map[string]any)
				path := prefix + name
				if mappingString(property, constants.TypeField) == constants.DenseVectorField {
					params := object(defaults, source, constants.MappingsField, path, constants.MappingField)
					var resolved map[string]any
					if len(params) == 1 {
						for _, p := range params {
							resolved, _ = p.(map[string]any)
						}
					}
					result = append(result, readVector(source, path, property, resolved))
				}
				for _, key := range []string{constants.PropertiesField, constants.TermVectorFields} {
					if children := object(property, key); len(children) > 0 {
						walk(children, path+".")
					}
				}
			}
		}
		walk(object(index, constants.MappingsField, constants.PropertiesField), "")
	}
	slices.SortFunc(result, func(a, b VectorField) int {
		return cmp.Or(strings.Compare(a.Index, b.Index), strings.Compare(a.Path, b.Path))
	})
	return result
}

func readVector(source, path string, property, defaults map[string]any) VectorField {
	params := make(map[string]any)
	maps.Copy(params, defaults)
	maps.Copy(params, property)
	opts := make(map[string]any)
	maps.Copy(opts, object(defaults, constants.IndexOptionsField))
	maps.Copy(opts, object(property, constants.IndexOptionsField))
	v := VectorField{Index: source, Path: path, Element: cmp.Or(mappingString(params, constants.ElementTypeField), constants.FloatElement), Kind: cmp.Or(mappingString(opts, constants.TypeField), unknown), Quantization: unknown}
	if n := field(params, constants.DimensionsField); n != nil {
		v.Dimensions = int(*n)
	}
	if indexed, ok := params[constants.IndexField].(bool); ok && !indexed {
		v.Kind = unindexed
		v.Quantization = constants.DashString
		return v
	}
	encoding, kind, encoded := strings.Cut(v.Kind, "_")
	if !encoded {
		kind = v.Kind
		encoding = ""
	}
	switch kind {
	case constants.HNSWIndex:
		v.M = calculator.DefaultM
		if n := field(opts, constants.ConnectionsField); n != nil {
			v.M = int(*n)
		}
	case constants.FlatIndex:
	default:
		if v.Kind == constants.DiskBBQIndex {
			v.Quantization = constants.BinaryEncoding
		}
		return v
	}
	switch encoding {
	case "":
		v.Bits = calculator.FloatBits
	case constants.Int8Encoding:
		v.Bits = calculator.Int8Bits
	case constants.Int4Encoding:
		v.Bits = calculator.Int4Bits
	case constants.BinaryEncoding:
		v.Bits = calculator.BBQBits
	default:
		return v
	}
	v.Quantization = calculator.Quantization[v.Bits]
	v.Supported = v.Element == constants.FloatElement && kind == constants.HNSWIndex && v.Dimensions > 0 && v.Dimensions <= calculator.MaxDimensions && v.M > 0 && v.M <= calculator.MaxConnections
	return v
}

func searchBytes(v VectorField, files map[string]any) *float64 {
	if v.Quantization == unknown || v.Kind == constants.DiskBBQIndex || v.Kind == unindexed {
		return nil
	}
	key := constants.VectorFieldDataBytes
	switch v.Bits {
	case calculator.BBQBits:
		key = constants.VectorFieldBinaryBytes
	case calculator.Int4Bits, calculator.Int8Bits:
		key = constants.VectorFieldScalarBytes
	}
	size := field(files, key)
	if size == nil || *size <= 0 {
		return nil
	}
	if graph := field(files, constants.VectorFieldGraphBytes); graph != nil {
		*size += *graph
	} else if strings.HasSuffix(v.Kind, constants.HNSWIndex) {
		return nil
	}
	return size
}

func measuredSearch(index map[string]any, fields []*VectorField) (float64, bool) {
	stats := object(index, constants.TotalField, constants.DenseVectorField)
	offHeap := object(stats, constants.OffHeapField)
	total := 0.0
	complete := true
	for _, v := range fields {
		if v.Kind == unindexed {
			continue
		}
		files := object(offHeap, constants.FieldDataField, v.Path)
		v.SearchBytes = searchBytes(*v, files)
		if len(fields) == 1 {
			v.Vectors = field(index, constants.PrimariesField, constants.DenseVectorField, constants.ValueCountField)
			if v.SearchBytes == nil {
				v.SearchBytes = searchBytes(*v, map[string]any{
					constants.VectorFieldDataBytes:   offHeap[constants.VectorDataBytesField],
					constants.VectorFieldGraphBytes:  offHeap[constants.VectorGraphBytesField],
					constants.VectorFieldScalarBytes: offHeap[constants.VectorQuantizedBytesField],
					constants.VectorFieldBinaryBytes: offHeap[constants.VectorBinaryBytesField],
				})
			}
		}
		if v.SearchBytes == nil {
			complete = false
			continue
		}
		total += *v.SearchBytes
	}
	return total, complete
}
