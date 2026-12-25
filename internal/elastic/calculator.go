package elastic

import (
	"context"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
)

const (
	indexPrefix        = constants.IndicesField + ".*."
	primaryPrefix      = indexPrefix + constants.PrimariesField + "."
	copyPrefix         = indexPrefix + constants.ShardsField + ".*."
	fieldMappingPrefix = "*." + constants.MappingsField + ".*." + constants.MappingField + ".*."
	allMappedFields    = "*"
	nodePrefix         = constants.NodesField + ".*."
	nodeIndexPrefix    = nodePrefix + constants.IndicesField + "." + indexPrefix
)

func CalculatorStats(ctx context.Context, client *elasticsearch.Client, index string) (map[string]any, error) {
	api := client.Indices.Stats
	res, err := api(api.WithIndex(index), api.WithContext(ctx), api.WithLevel(constants.ShardsField),
		api.WithFilterPath(
			primaryPrefix+constants.DocsField+"."+constants.CountField,
			primaryPrefix+constants.StoreField+"."+constants.SizeInBytesField,
			primaryPrefix+constants.DenseVectorField+"."+constants.ValueCountField,
			indexPrefix+constants.TotalField+"."+constants.DenseVectorField,
			copyPrefix+constants.RoutingField, copyPrefix+constants.DocsField+"."+constants.CountField, copyPrefix+constants.StoreField+"."+constants.SizeInBytesField,
			copyPrefix+constants.DenseVectorField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}

func VectorDefaults(ctx context.Context, client *elasticsearch.Client, index string) (map[string]any, error) {
	api := client.Indices.GetFieldMapping
	res, err := api([]string{allMappedFields}, api.WithContext(ctx), api.WithIndex(index), api.WithIncludeDefaults(true),
		api.WithFilterPath(fieldMappingPrefix+constants.DimensionsField, fieldMappingPrefix+constants.IndexField, fieldMappingPrefix+constants.IndexOptionsField, fieldMappingPrefix+constants.ElementTypeField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}

func VectorNodeStats(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	api := client.Nodes.Stats
	res, err := api(api.WithContext(ctx), api.WithLevel(constants.IndicesField),
		api.WithMetric(constants.IndicesField, constants.OSField, constants.JVMField),
		api.WithIndexMetric(constants.StoreField, constants.DenseVectorField),
		api.WithFilterPath(
			constants.ClusterNameField, constants.NodeResultsField+"."+constants.FailedField,
			nodePrefix+constants.NameField, nodePrefix+constants.RolesField,
			nodePrefix+constants.OSField+"."+constants.MemField,
			nodePrefix+constants.OSField+"."+constants.CgroupField+"."+constants.MemoryField+"."+constants.LimitInBytesField,
			nodePrefix+constants.JVMField+"."+constants.MemField+"."+constants.HeapMaxInBytesField,
			nodePrefix+constants.IndicesField+"."+constants.DenseVectorField+"."+constants.ValueCountField,
			nodeIndexPrefix+constants.StoreField+"."+constants.SizeInBytesField,
			nodeIndexPrefix+constants.DenseVectorField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}

func VectorFieldStats(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	api := client.Indices.Stats
	res, err := api(api.WithContext(ctx), api.WithMetric(constants.DenseVectorField),
		api.WithFilterPath(indexPrefix+constants.TotalField+"."+constants.DenseVectorField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}

func VectorMappings(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	return VectorDefaults(ctx, client, allMappedFields)
}
