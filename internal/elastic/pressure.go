package elastic

import (
	"context"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
)

func PressurePoolInfo(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	api := client.Nodes.Info
	res, err := api(api.WithContext(ctx), api.WithMetric(constants.ThreadPoolField),
		api.WithFilterPath(nodePrefix+constants.ThreadPoolField+".*."+constants.QueueSizeField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}

func PressureNodeStats(ctx context.Context, client *elasticsearch.Client) (map[string]any, error) {
	api := client.Nodes.Stats
	const pool = nodePrefix + constants.ThreadPoolField + ".*."
	const breaker = nodePrefix + constants.BreakersField + ".*."
	res, err := api(api.WithContext(ctx),
		api.WithMetric(constants.ThreadPoolField, constants.BreakerMetric, constants.JVMField),
		api.WithFilterPath(constants.ClusterNameField, constants.NodeResultsField+"."+constants.FailedField,
			nodePrefix+constants.NameField, nodePrefix+constants.JVMField+"."+constants.JVMUptimeField,
			pool+constants.QueueField, pool+constants.RejectedField, breaker+constants.TrippedField,
			breaker+constants.BreakerLimitBytesField, breaker+constants.BreakerEstimatedBytesField, breaker+constants.BreakerOverheadField))
	if err != nil {
		return nil, err
	}
	var data map[string]any
	err = decodeJSONResponse(res, &data)
	return data, err
}
