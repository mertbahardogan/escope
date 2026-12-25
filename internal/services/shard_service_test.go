package services

import (
	"context"
	"errors"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
)

type shardSource struct {
	interfaces.ElasticClient
	rows []map[string]any
	err  error
}

func (s shardSource) GetShards(context.Context) (map[string]any, error) {
	return map[string]any{constants.EmptyString: s.rows}, s.err
}

func TestShardPlacementWarnings(t *testing.T) {
	const index = "orders"
	const east, west = "192.0.2.1", "192.0.2.2"
	row := func(state, ip, kind string) map[string]any {
		return map[string]any{constants.IndexField: index, constants.StateField: state, constants.IPField: ip, constants.PrirepField: kind}
	}
	rows := []map[string]any{
		row(constants.ShardStateStarted, east, constants.PrimaryShortString),
		row(constants.ShardStateStarted, west, constants.ReplicaShortString),
		row(constants.ShardStateStarted, east, constants.PrimaryShortString),
		row(constants.ShardStateUnassigned, constants.DashString, constants.ReplicaShortString),
		row(constants.ShardStateRelocating, west, constants.PrimaryShortString),
		row(constants.ShardStateInitializing, east, constants.ReplicaShortString),
	}
	service := NewShardService(shardSource{rows: rows})
	d, err := service.GetShardDistribution(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	count := d.IndexDistribution[index]
	if count == nil || count.TotalShards != 3 || count.PrimaryShards != 2 || count.ReplicaShards != 1 || len(count.Nodes) != 2 || d.NodeDistribution[east] != 2 || d.NodeDistribution[west] != 1 {
		t.Fatalf("unexpected shard distribution %+v", d)
	}
	w, err := service.GetShardWarnings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if w.UnassignedShards != 1 || w.InitializingShards != 1 || w.RelocatingShards != 1 || !w.UnbalancedShards || w.UnbalancedRatio != 0.5 || len(w.CriticalIssues) != 1 || len(w.WarningIssues) != 3 {
		t.Fatalf("unexpected warnings %+v", w)
	}
	healthy, err := NewShardService(shardSource{rows: rows[:2]}).GetShardWarnings(t.Context())
	if err != nil || healthy.UnbalancedShards || len(healthy.CriticalIssues)+len(healthy.WarningIssues) != 0 || len(healthy.Recommendations) != 1 || healthy.Recommendations[0] != constants.MsgShardHealthy {
		t.Fatalf("healthy shards: %v %v", healthy, err)
	}
}

func TestUnavailableShardData(t *testing.T) {
	service := NewShardService(shardSource{err: errors.New("unavailable")})
	if d, err := service.GetShardDistribution(t.Context()); err == nil || d != nil {
		t.Error("unavailable distribution reported as empty")
	}
	if w, err := service.GetShardWarnings(t.Context()); err == nil || w != nil {
		t.Error("unavailable shards reported as healthy")
	}
}
