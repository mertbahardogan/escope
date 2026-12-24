package monitor

import (
	"context"
	"fmt"

	"github.com/elastic/go-elasticsearch/v8"
)

func Ping(ctx context.Context, client *elasticsearch.Client) (bool, error) {
	res, err := client.Ping(client.Ping.WithContext(ctx))
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.IsError() {
		return false, fmt.Errorf("connection test returned HTTP %d", res.StatusCode)
	}
	return true, nil
}
