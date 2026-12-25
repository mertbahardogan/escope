package ui

import (
	"strings"
	"testing"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/models"
)

func TestPartialCheckAndUnassignedShards(t *testing.T) {
	formatter := NewCheckFormatter()
	cluster := &models.ClusterInfo{UnassignedShards: 1}
	for _, shards := range []*models.ShardHealth{nil, {UnassignedShards: 1}} {
		report := formatter.FormatCheckReport(cluster, nil, shards, nil, nil, nil, nil, nil, nil, nil, nil)
		if strings.Count(report, "Unassigned Shards: 1") != 1 || strings.Contains(report, "within acceptable ranges") {
			t.Fatalf("misleading partial report: %s", report)
		}
	}
	warnings := &models.ShardWarnings{UnassignedShards: 1, CriticalIssues: []string{constants.MsgUnassignedShards}}
	if issues := formatter.getCriticalIssues(cluster, &models.ShardHealth{UnassignedShards: 1}, warnings, nil); len(issues) != 1 {
		t.Fatalf("duplicate alerts: %v", issues)
	}
}
