package elastic

import (
	"context"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
)

func JVMNodeStats(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	api := client.Nodes.Stats
	const process = nodePrefix + constants.ProcessField + "."
	const jvm = nodePrefix + constants.JVMField + "."
	const mem = jvm + constants.MemField + "."
	res, err := api(api.WithContext(ctx), api.WithMetric(constants.ProcessField, constants.JVMField),
		api.WithFilterPath(constants.ClusterNameField, constants.NodeResultsField+"."+constants.FailedField,
			nodePrefix+constants.NameField, process+constants.TimestampField, process+constants.CPUField+"."+constants.PercentField,
			jvm+constants.JVMUptimeField, mem+constants.HeapUsedPercentField, mem+constants.HeapUsedInBytesField, mem+constants.HeapMaxInBytesField,
			mem+constants.PoolsField+"."+constants.GCOld, jvm+constants.GCField+"."+constants.CollectorsField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}
