package monitor

import (
	"context"
	"errors"
	"sync"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
)

type response struct {
	data map[string]any
	err  error
}

type sources struct {
	interfaces.ElasticClient
	health, stats, nodes, nodeStats, indices, indexStats, shards response
}

func fetch(ctx context.Context, client interfaces.ElasticClient) *sources {
	s := &sources{ElasticClient: client}
	var wg sync.WaitGroup
	read := func(dest *response, key string, call func(context.Context) (map[string]any, error)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dest.data, dest.err = call(ctx)
			if dest.err == nil && dest.data[key] == nil {
				dest.err = errors.New(constants.MissingMetrics)
			}
			if dest.err != nil {
				dest.data = nil
			}
		}()
	}
	read(&s.health, constants.StatusField, client.GetClusterHealth)
	read(&s.stats, constants.IndicesField, client.GetClusterStats)
	read(&s.nodes, constants.NodesField, client.GetNodesInfo)
	read(&s.nodeStats, constants.NodesField, client.GetNodesStats)
	read(&s.indices, constants.EmptyString, client.GetIndices)
	read(&s.shards, constants.EmptyString, client.GetShards)
	read(&s.indexStats, constants.IndicesField, client.GetLuceneStats)
	wg.Wait()
	return s
}

func (s *sources) GetClusterHealth(context.Context) (map[string]any, error) {
	return s.health.data, s.health.err
}

func (s *sources) GetClusterStats(context.Context) (map[string]any, error) {
	return s.stats.data, s.stats.err
}

func (s *sources) GetNodes(context.Context) (map[string]any, error) {
	return s.nodes.data, s.nodes.err
}

func (s *sources) GetNodesInfo(ctx context.Context) (map[string]any, error) {
	return s.GetNodes(ctx)
}

func (s *sources) GetNodesStats(context.Context) (map[string]any, error) {
	return s.nodeStats.data, s.nodeStats.err
}

func (s *sources) GetIndices(context.Context) (map[string]any, error) {
	return s.indices.data, s.indices.err
}

func (s *sources) GetIndexStats(context.Context, string) (map[string]any, error) {
	return s.indexStats.data, s.indexStats.err
}

func (s *sources) GetShards(context.Context) (map[string]any, error) {
	return s.shards.data, s.shards.err
}
