package elastic

import (
	"context"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/constants"
)

func DetailedTasks(ctx context.Context, client *elasticsearch.Client) ([]map[string]string, error) {
	api := client.Cat.Tasks
	res, err := api(api.WithContext(ctx), api.WithDetailed(true), api.WithFormat(constants.TasksJSON),
		api.WithH(constants.TaskIDField, constants.ParentTaskIDField, constants.ShardRowNodeField,
			constants.ActionField, constants.TypeField, constants.RunningTimeNSField, constants.StartTimeField, constants.DescriptionField))
	if err != nil {
		return nil, err
	}
	var rows []map[string]string
	if err := decodeJSONResponse(res, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}
