package ui

import (
	"fmt"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/models"
)

type CheckFormatter struct{}

func NewCheckFormatter() *CheckFormatter {
	return &CheckFormatter{}
}

func (f *CheckFormatter) FormatCheckReport(
	clusterHealth *models.ClusterInfo,
	nodeHealths []models.CheckNodeHealth,
	shardHealth *models.ShardHealth,
	shardWarnings *models.ShardWarnings,
	indexHealths []models.IndexHealth,
	resourceUsage *models.ResourceUsage,
	performance *models.Performance,
	nodeBreakdown *models.NodeBreakdown,
	segmentWarnings *models.SegmentWarnings,
	scaleWarnings *models.ScaleWarnings,
	indicesWithoutAlias []string,
) string {
	title := "ESCOPE CLUSTER ANALYSIS"

	var sections []ReportSection

	criticalIssues := f.getCriticalIssues(clusterHealth, shardHealth, shardWarnings, resourceUsage)
	if len(criticalIssues) > 0 {
		sections = append(sections, ReportSection{
			Title: "CRITICAL ISSUES: " + fmt.Sprintf("%d", len(criticalIssues)),
			Items: criticalIssues,
		})
	}

	warningIssues := f.getWarningIssues(clusterHealth, shardHealth, shardWarnings, indexHealths, nodeHealths, resourceUsage, segmentWarnings, scaleWarnings)
	if len(warningIssues) > 0 {
		sections = append(sections, ReportSection{
			Title: "WARNING ISSUES: " + fmt.Sprintf("%d", len(warningIssues)),
			Items: warningIssues,
		})
	}

	// CPU Performance Metrics
	var cpuItems []string
	if resourceUsage != nil {
		cpuItems = append(cpuItems, "Average CPU Usage: "+fmt.Sprintf("%.1f%%", resourceUsage.CPUUsage))
		cpuItems = append(cpuItems, "CPU Usage Min: "+fmt.Sprintf("%.1f%% - %s", resourceUsage.CPUUsageMin, resourceUsage.CPUUsageMinNode))
		cpuItems = append(cpuItems, "CPU Usage Max: "+fmt.Sprintf("%.1f%% - %s", resourceUsage.CPUUsageMax, resourceUsage.CPUUsageMaxNode))
	}
	if len(cpuItems) > 0 {
		sections = append(sections, ReportSection{
			Title: "CPU METRICS",
			Items: cpuItems,
		})
	}

	// Memory Performance Metrics
	var memoryItems []string
	if resourceUsage != nil {
		memoryItems = append(memoryItems, "Average JVM heap usage: "+fmt.Sprintf("%.1f%%", resourceUsage.HeapUsage))
		memoryItems = append(memoryItems, "JVM heap usage min: "+fmt.Sprintf("%.1f%% - %s", resourceUsage.HeapUsageMin, resourceUsage.HeapUsageMinNode))
		memoryItems = append(memoryItems, "JVM heap usage max: "+fmt.Sprintf("%.1f%% - %s", resourceUsage.HeapUsageMax, resourceUsage.HeapUsageMaxNode))
	}
	if len(memoryItems) > 0 {
		sections = append(sections, ReportSection{
			Title: "JVM HEAP METRICS",
			Items: memoryItems,
		})
	}

	// General Performance Metrics (Index/Query times)
	var performanceItems []string
	if performance != nil && performance.IndexTotal > 0 {
		avgIndexTime := float64(performance.IndexTimeInMillis) / float64(performance.IndexTotal)
		performanceItems = append(performanceItems, "Average Index Time: "+fmt.Sprintf("%.1fms", avgIndexTime))
	}
	if performance != nil && performance.QueryTotal > 0 {
		avgQueryTime := float64(performance.QueryTimeInMillis) / float64(performance.QueryTotal)
		performanceItems = append(performanceItems, "Average Query Time: "+fmt.Sprintf("%.1fms", avgQueryTime))
	}
	if len(performanceItems) > 0 {
		sections = append(sections, ReportSection{
			Title: "PERFORMANCE METRICS",
			Items: performanceItems,
		})
	}

	if len(indicesWithoutAlias) > 0 {
		aliasInfoItems := make([]string, 0, 1+len(indicesWithoutAlias))
		aliasInfoItems = append(aliasInfoItems, fmt.Sprintf("Total: %d", len(indicesWithoutAlias)))
		aliasInfoItems = append(aliasInfoItems, indicesWithoutAlias...)
		sections = append(sections, ReportSection{
			Title: "INDICES WITHOUT ALIAS",
			Items: aliasInfoItems,
		})
	}

	recommendations := f.getCategorizedRecommendations(clusterHealth, shardWarnings, indexHealths, nodeHealths, resourceUsage, segmentWarnings)

	if len(recommendations["SHARD"]) > 0 {
		sections = append(sections, ReportSection{
			Title: "SHARD:",
			Items: recommendations["SHARD"],
		})
	}

	if len(recommendations["INDEX"]) > 0 {
		sections = append(sections, ReportSection{
			Title: "INDEX",
			Items: recommendations["INDEX"],
		})
	}

	if len(recommendations["NODE"]) > 0 {
		sections = append(sections, ReportSection{
			Title: "NODE:",
			Items: recommendations["NODE"],
		})
	}

	if len(recommendations["GENERAL"]) > 0 {
		sections = append(sections, ReportSection{
			Title: "GENERAL",
			Items: recommendations["GENERAL"],
		})
	}

	if scaleWarnings != nil && len(scaleWarnings.OverScaledIndices) > 0 {
		scaleItems := f.formatScaleAnalysis(scaleWarnings)
		sections = append(sections, ReportSection{
			Title: "SCALE ANALYSIS",
			Items: scaleItems,
		})
	}

	formatter := NewGenericTableFormatter()
	return formatter.FormatReport(title, sections)
}

func (f *CheckFormatter) getCriticalIssues(clusterHealth *models.ClusterInfo, shardHealth *models.ShardHealth, shardWarnings *models.ShardWarnings, resourceUsage *models.ResourceUsage) []string {
	var issues []string

	if clusterHealth.UnassignedShards > 0 && (shardWarnings == nil || shardWarnings.UnassignedShards == 0) {
		issues = append(issues, fmt.Sprintf("Unassigned Shards: %d", clusterHealth.UnassignedShards))
	}

	if shardHealth != nil && shardHealth.UnassignedShards > 0 && clusterHealth.UnassignedShards == 0 && (shardWarnings == nil || shardWarnings.UnassignedShards == 0) {
		issues = append(issues, fmt.Sprintf("Unassigned Shards: %d", shardHealth.UnassignedShards))
	}

	if clusterHealth.DelayedUnassignedShards > 0 {
		issues = append(issues, fmt.Sprintf("Delayed Unassigned Shards: %d", clusterHealth.DelayedUnassignedShards))
	}

	if resourceUsage != nil && resourceUsage.DiskTotal > 0 {
		diskUsed := resourceUsage.DiskTotal - resourceUsage.DiskAvailable
		diskPercent := float64(diskUsed) * 100 / float64(resourceUsage.DiskTotal)
		if diskPercent > 85 {
			issues = append(issues, fmt.Sprintf("High Disk Usage: %.1f%%", diskPercent))
		}
	}

	if clusterHealth.TimedOut {
		issues = append(issues, "Cluster health check timed out")
	}

	if shardWarnings != nil {
		issues = append(issues, shardWarnings.CriticalIssues...)
	}

	return issues
}

func (f *CheckFormatter) getWarningIssues(clusterHealth *models.ClusterInfo, shardHealth *models.ShardHealth, shardWarnings *models.ShardWarnings, indexHealths []models.IndexHealth, nodeHealths []models.CheckNodeHealth, resourceUsage *models.ResourceUsage, segmentWarnings *models.SegmentWarnings, scaleWarnings *models.ScaleWarnings) []string {
	var issues []string

	if clusterHealth.RelocatingShards > 0 && (shardWarnings == nil || shardWarnings.RelocatingShards == 0) {
		issues = append(issues, fmt.Sprintf("Relocating Shards: %d", clusterHealth.RelocatingShards))
	}

	if clusterHealth.InitializingShards > 0 && (shardWarnings == nil || shardWarnings.InitializingShards == 0) {
		issues = append(issues, fmt.Sprintf("Initializing Shards: %d", clusterHealth.InitializingShards))
	}

	if shardHealth != nil && shardHealth.RelocatingShards > 0 && clusterHealth.RelocatingShards == 0 && (shardWarnings == nil || shardWarnings.RelocatingShards == 0) {
		issues = append(issues, fmt.Sprintf("Relocating Shards: %d", shardHealth.RelocatingShards))
	}

	if clusterHealth.NumberOfPendingTasks > 0 {
		issues = append(issues, fmt.Sprintf("Pending Tasks: %d", clusterHealth.NumberOfPendingTasks))
	}

	if clusterHealth.NumberOfInFlightFetch > 0 {
		issues = append(issues, fmt.Sprintf("In Flight Fetch: %d", clusterHealth.NumberOfInFlightFetch))
	}

	if clusterHealth.TaskMaxWaitingInQueueMillis > 1000 {
		issues = append(issues, fmt.Sprintf("Task Max Waiting: %dms", clusterHealth.TaskMaxWaitingInQueueMillis))
	}

	if clusterHealth.ActiveShardsPercentAsNumber < 100.0 {
		issues = append(issues, fmt.Sprintf("Active Shards Percent: %.1f%%", clusterHealth.ActiveShardsPercentAsNumber))
	}

	yellowIndices := 0
	for _, idx := range indexHealths {
		if idx.Health == constants.HealthYellow {
			yellowIndices++
		}
	}
	if yellowIndices > 0 {
		issues = append(issues, fmt.Sprintf("Yellow Indices: %d", yellowIndices))
	}

	for _, node := range nodeHealths {
		if node.HeapUsage > 75 {
			issues = append(issues, fmt.Sprintf("High Heap Usage: %s (%.1f%%)", node.Name, node.HeapUsage))
		}
	}

	if resourceUsage != nil && resourceUsage.HeapUsage > 75 {
		issues = append(issues, fmt.Sprintf("High Heap Usage: %.1f%%", resourceUsage.HeapUsage))
	}

	if shardWarnings != nil {
		issues = append(issues, shardWarnings.WarningIssues...)
	}

	if segmentWarnings != nil {
		if segmentWarnings.HighSegmentIndices > 0 {
			issues = append(issues, fmt.Sprintf("High Segment Count: %d indices with high segment counts (threshold varies by cluster size)", segmentWarnings.HighSegmentIndices))
		}
		if segmentWarnings.SmallSegmentIndices > 0 {
			issues = append(issues, fmt.Sprintf("Small Segments: %d indices with estimated average segment size <1 MiB", segmentWarnings.SmallSegmentIndices))
		}
	}

	if scaleWarnings != nil && len(scaleWarnings.OverScaledIndices) > 0 {
		issues = append(issues, fmt.Sprintf("Scale Issues: %d indices", len(scaleWarnings.OverScaledIndices)))
	}

	return issues
}

func (f *CheckFormatter) getCategorizedRecommendations(clusterHealth *models.ClusterInfo, shardWarnings *models.ShardWarnings, indexHealths []models.IndexHealth, nodeHealths []models.CheckNodeHealth, resourceUsage *models.ResourceUsage, segmentWarnings *models.SegmentWarnings) map[string][]string {
	recommendations := make(map[string][]string)
	recommendations[constants.RecommendationCategoryShard] = []string{}
	recommendations[constants.RecommendationCategoryIndex] = []string{}
	recommendations[constants.RecommendationCategoryNode] = []string{}
	recommendations[constants.RecommendationCategoryGeneral] = []string{}

	if clusterHealth.UnassignedShards > 0 && (shardWarnings == nil || shardWarnings.UnassignedShards == 0) {
		recommendations[constants.RecommendationCategoryShard] = append(recommendations[constants.RecommendationCategoryShard], fmt.Sprintf("Investigate unassigned shards (%d) - check cluster allocation settings", clusterHealth.UnassignedShards))
	}
	if clusterHealth.RelocatingShards > 0 {
		recommendations[constants.RecommendationCategoryShard] = append(recommendations[constants.RecommendationCategoryShard], fmt.Sprintf("Monitor shard relocation progress (%d) - ensure completion", clusterHealth.RelocatingShards))
	}

	yellowIndices := 0
	for _, idx := range indexHealths {
		if idx.Health == constants.HealthYellow {
			yellowIndices++
		}
	}
	if yellowIndices > 0 {
		recommendations[constants.RecommendationCategoryIndex] = append(recommendations[constants.RecommendationCategoryIndex], fmt.Sprintf("Review yellow indices (%d) - check replica settings and node availability", yellowIndices))
	}
	if resourceUsage != nil && resourceUsage.DiskTotal > 0 {
		diskUsed := resourceUsage.DiskTotal - resourceUsage.DiskAvailable
		diskPercent := float64(diskUsed) * 100 / float64(resourceUsage.DiskTotal)
		if diskPercent > 85 {
			recommendations[constants.RecommendationCategoryIndex] = append(recommendations[constants.RecommendationCategoryIndex], "Consider index lifecycle management for disk usage optimization")
		}
	}

	if segmentWarnings != nil {
		if segmentWarnings.HighSegmentIndices > 0 {
			recommendations[constants.RecommendationCategoryIndex] = append(recommendations[constants.RecommendationCategoryIndex], fmt.Sprintf("Review merge pressure on %d indices with high segment counts. Only consider force merging read-only indices.", segmentWarnings.HighSegmentIndices))
		}
		if segmentWarnings.SmallSegmentIndices > 0 {
			recommendations[constants.RecommendationCategoryIndex] = append(recommendations[constants.RecommendationCategoryIndex], fmt.Sprintf("Review refresh intervals and merge activity for %d indices with small segments (<1 MiB estimated average)", segmentWarnings.SmallSegmentIndices))
		}
		if segmentWarnings.LargeSegmentIndices > 0 {
			recommendations[constants.RecommendationCategoryIndex] = append(recommendations[constants.RecommendationCategoryIndex], fmt.Sprintf("Check merge duration on %d indices with large estimated segment sizes (>1 GiB)", segmentWarnings.LargeSegmentIndices))
		}
	}

	for _, node := range nodeHealths {
		if node.HeapUsage > 75 {
			recommendations[constants.RecommendationCategoryNode] = append(recommendations[constants.RecommendationCategoryNode], fmt.Sprintf("Consider heap tuning for %s - current usage %.1f%% (threshold: 75%%)", node.Name, node.HeapUsage))
		}
	}
	if resourceUsage != nil && resourceUsage.HeapUsage > 75 {
		recommendations[constants.RecommendationCategoryNode] = append(recommendations[constants.RecommendationCategoryNode], fmt.Sprintf("Monitor cluster heap usage - current %.1f%% (threshold: 75%%)", resourceUsage.HeapUsage))
	}

	if shardWarnings != nil {
		for _, rec := range shardWarnings.Recommendations {
			if rec == constants.MsgShardHealthy && (clusterHealth.UnassignedShards > 0 || clusterHealth.InitializingShards > 0 || clusterHealth.RelocatingShards > 0) {
				continue
			}
			recommendations[constants.RecommendationCategoryGeneral] = append(recommendations[constants.RecommendationCategoryGeneral], rec)
		}
	}

	return recommendations
}

func (f *CheckFormatter) formatScaleAnalysis(scaleWarnings *models.ScaleWarnings) []string {
	var items []string

	// Format all as warnings (no severity grouping)
	for _, idx := range scaleWarnings.OverScaledIndices {
		items = f.appendScaleItem(items, idx)
	}

	return items
}

func (f *CheckFormatter) appendScaleItem(items []string, idx models.OverScaledIndex) []string {
	var scaleState string
	switch idx.WarningType {
	case constants.WarningTypeOverScaled:
		scaleState = constants.ScaleStateOverScaled
	case constants.WarningTypeUnderScaled:
		scaleState = constants.ScaleStateUnderScaled
	case constants.WarningTypeOverReplicated:
		scaleState = constants.ScaleStateOverReplicated
	case constants.WarningTypeUnderReplicated:
		scaleState = constants.ScaleStateUnderReplicated
	default:
		scaleState = "UNKNOWN"
	}

	items = append(items, fmt.Sprintf("• %s - %s [WARNING]", idx.Name, scaleState))

	// Current configuration
	items = append(items, fmt.Sprintf("  Current: %dP-%dR (%d total shards)",
		idx.PrimaryShards, idx.ReplicaShards, idx.TotalShards))

	// Show size and doc count if available
	if idx.IndexSize > 0 {
		sizeGB := float64(idx.IndexSize) / float64(constants.BytesInGB)
		items = append(items, fmt.Sprintf("  Size: %.2f GB", sizeGB))

		// Show per-shard size
		if idx.PrimaryShards > 0 {
			perShardGB := sizeGB / float64(idx.PrimaryShards)
			items = append(items, fmt.Sprintf("  Per Shard: %.2f GB", perShardGB))
		}
	}
	if idx.DocCount > 0 {
		items = append(items, fmt.Sprintf("  Documents: %s", f.formatNumber(idx.DocCount)))
	}

	// Show traffic if available
	if idx.SearchRate > 0 || idx.IndexRate > 0 {
		items = append(items, fmt.Sprintf("  Traffic: %.1f search/s, %.1f index/s",
			idx.SearchRate, idx.IndexRate))
	}

	// Show recommendation
	if idx.Recommendation.Recommended > 0 {
		confidenceLabel := "LOW"
		if idx.Recommendation.Confidence >= constants.HighConfidence {
			confidenceLabel = "HIGH"
		} else if idx.Recommendation.Confidence >= constants.MediumConfidence {
			confidenceLabel = "MEDIUM"
		}

		items = append(items, fmt.Sprintf("  Recommended: %d primary shards (range: %d-%d) [%s confidence]",
			idx.Recommendation.Recommended,
			idx.Recommendation.MinAcceptable,
			idx.Recommendation.MaxAcceptable,
			confidenceLabel))

		if idx.Recommendation.Reasoning != "" {
			items = append(items, fmt.Sprintf("  Reason: %s", idx.Recommendation.Reasoning))
		}
	}

	items = append(items, "")

	return items
}

func (f *CheckFormatter) formatNumber(n int64) string {
	switch {
	case n >= 1000000000:
		return fmt.Sprintf("%.2fB", float64(n)/1000000000)
	case n >= 1000000:
		return fmt.Sprintf("%.2fM", float64(n)/1000000)
	case n >= 1000:
		return fmt.Sprintf("%.2fK", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}
