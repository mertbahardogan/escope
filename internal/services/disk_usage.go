package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/models"
)

func (s *indexService) GetDiskUsage(ctx context.Context, index string) (*models.DiskUsage, error) {
	if index == "" || index == "." || index == ".." || strings.HasPrefix(index, "_") || strings.ContainsAny(index, "*, /\\%?#:\r\n\x00") {
		return nil, fmt.Errorf("specify a single index, alias or data stream for disk analysis")
	}
	raw, err := s.client.GetDiskUsage(ctx, index)
	if err != nil {
		return nil, err
	}
	report := &models.DiskUsage{Indices: make(map[string]models.IndexDiskUsage)}
	if err := json.Unmarshal(raw[constants.DiskUsageShardsField], &report.Shards); err != nil {
		return nil, fmt.Errorf("invalid disk usage shard summary: %w", err)
	}
	delete(raw, constants.DiskUsageShardsField)
	for name, data := range raw {
		var usage models.IndexDiskUsage
		if err := json.Unmarshal(data, &usage); err != nil {
			return nil, fmt.Errorf("invalid disk usage for %s: %w", name, err)
		}
		report.Indices[name] = usage
	}
	return report, nil
}
