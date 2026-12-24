package services

import (
	"context"
	"fmt"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/util"
)

type MonitoringService struct {
	checks CheckService
}

type MonitoringResult struct {
	Duration           time.Duration
	SampleCount        int
	ClusterHealthTrend []models.ClusterInfo
	NodeHealthTrend    []models.CheckNodeHealth
	ShardHealthTrend   []models.ShardHealth
	IndexHealthTrend   []models.IndexHealth
	ResourceTrend      []models.ResourceUsage
	PerformanceTrend   []models.Performance
	Issues             []MonitoringIssue
	Recommendations    []string
}

type MonitoringIssue struct {
	Type        string
	Severity    string
	Description string
	Occurrences int
	FirstSeen   time.Time
	LastSeen    time.Time
}

func NewMonitoringService(checks CheckService) *MonitoringService {
	return &MonitoringService{
		checks: checks,
	}
}

func (s *MonitoringService) MonitorCluster(ctx context.Context, duration time.Duration,
	interval time.Duration,
) (*MonitoringResult, error) {
	if duration <= 0 || interval <= 0 {
		return nil, fmt.Errorf("monitoring duration and interval must be positive")
	}
	if interval > duration {
		interval = duration / constants.DefaultInterval
		if interval < time.Duration(constants.MinInterval)*time.Second {
			interval = time.Duration(constants.MinInterval) * time.Second
		}
		fmt.Printf("Warning: Interval adjusted to %v (duration was too short)\n", interval)
	}

	result := &MonitoringResult{
		Duration:    duration,
		SampleCount: 0,
	}

	checkService := s.checks
	timer := time.NewTimer(0)
	defer timer.Stop()
	sampleCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	endTime, _ := sampleCtx.Deadline()

	fmt.Printf("Starting cluster monitoring for %v (sampling every %v)\n", duration, interval)
	fmt.Printf("Monitoring will complete at %s\n\n", endTime.Format("15:04:05"))

	for {
		select {
		case <-sampleCtx.Done():
			goto monitoringComplete
		case <-timer.C:
			timer.Reset(interval)
			if time.Now().After(endTime) {
				goto monitoringComplete
			}

			clusterHealth, err := checkService.GetClusterHealthCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get cluster health at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			nodeHealths, err := checkService.GetNodeHealthCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get node health at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			shardHealth, err := checkService.GetShardHealthCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get shard health at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			indexHealths, err := checkService.GetIndexHealthCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get index health at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			resourceUsage, err := checkService.GetResourceUsageCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get resource usage at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			performance, err := checkService.GetPerformanceCheck(sampleCtx)
			if err != nil {
				if sampleCtx.Err() != nil {
					goto monitoringComplete
				}
				fmt.Printf("Warning: Failed to get performance stats at %s: %v\n", time.Now().Format("15:04:05"), err)
				continue
			}

			result.ClusterHealthTrend = append(result.ClusterHealthTrend, *clusterHealth)
			result.NodeHealthTrend = append(result.NodeHealthTrend, nodeHealths...)
			result.ShardHealthTrend = append(result.ShardHealthTrend, *shardHealth)
			result.IndexHealthTrend = append(result.IndexHealthTrend, indexHealths...)
			if resourceUsage != nil {
				result.ResourceTrend = append(result.ResourceTrend, *resourceUsage)
			}
			if performance != nil {
				result.PerformanceTrend = append(result.PerformanceTrend, *performance)
			}

			result.SampleCount++

			fmt.Printf("Sample %d collected at %s\n",
				result.SampleCount, time.Now().Format("15:04:05"))

			if clusterHealth.Status == constants.HealthRed {
				fmt.Printf("!!! CRITICAL: Cluster status is RED at %s\n", time.Now().Format("15:04:05"))
			}
			if clusterHealth.UnassignedShards > 0 {
				fmt.Printf("!!! WARNING: %d unassigned shards detected at %s\n",
					clusterHealth.UnassignedShards, time.Now().Format("15:04:05"))
			}
		}
	}

monitoringComplete:
	if err := ctx.Err(); err != nil {
		return result, err
	}
	fmt.Printf("\nMonitoring completed. Collected %d samples over %v\n", result.SampleCount, duration)

	s.analyzeTrends(result)

	return result, nil
}

func (s *MonitoringService) analyzeTrends(result *MonitoringResult) {
	s.analyzeClusterHealthTrend(result)

	s.analyzeResourceTrends(result)

	s.analyzePerformanceTrends(result)

	s.generateRecommendations(result)
}

func (s *MonitoringService) analyzeClusterHealthTrend(result *MonitoringResult) {
	if len(result.ClusterHealthTrend) == 0 {
		return
	}

	redCount := 0
	yellowCount := 0
	greenCount := 0
	unassignedShardsTotal := 0

	for _, health := range result.ClusterHealthTrend {
		switch health.Status {
		case constants.HealthRed:
			redCount++
		case constants.HealthYellow:
			yellowCount++
		case constants.HealthGreen:
			greenCount++
		}
		unassignedShardsTotal += health.UnassignedShards
	}

	if redCount > 0 {
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:        "Cluster Status",
			Severity:    constants.SeverityCritical,
			Description: fmt.Sprintf("Cluster was RED in %d/%d samples", redCount, result.SampleCount),
			Occurrences: redCount,
			FirstSeen:   result.ClusterHealthTrend[0].Timestamp,
			LastSeen:    result.ClusterHealthTrend[len(result.ClusterHealthTrend)-1].Timestamp,
		})
	}

	if yellowCount > result.SampleCount/2 {
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:        "Cluster Status",
			Severity:    constants.SeverityWarning,
			Description: fmt.Sprintf("Cluster was YELLOW in %d/%d samples (>50%%)", yellowCount, result.SampleCount),
			Occurrences: yellowCount,
			FirstSeen:   result.ClusterHealthTrend[0].Timestamp,
			LastSeen:    result.ClusterHealthTrend[len(result.ClusterHealthTrend)-1].Timestamp,
		})
	}

	if unassignedShardsTotal > 0 {
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:        "Shard Assignment",
			Severity:    constants.SeverityWarning,
			Description: fmt.Sprintf("Total unassigned shards across samples: %d", unassignedShardsTotal),
			Occurrences: unassignedShardsTotal,
			FirstSeen:   result.ClusterHealthTrend[0].Timestamp,
			LastSeen:    result.ClusterHealthTrend[len(result.ClusterHealthTrend)-1].Timestamp,
		})
	}
}

func (s *MonitoringService) analyzeResourceTrends(result *MonitoringResult) {
	if len(result.ResourceTrend) == 0 {
		return
	}

	highHeapSamples := 0
	maxHeapUsage := 0.0
	for _, resource := range result.ResourceTrend {
		if resource.HeapUsage > 80 {
			highHeapSamples++
		}
		if resource.HeapUsage > maxHeapUsage {
			maxHeapUsage = resource.HeapUsage
		}
	}

	if highHeapSamples > result.SampleCount/3 {
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:     "Resource Usage",
			Severity: constants.SeverityWarning,
			Description: fmt.Sprintf("High heap usage (>80%%) in %d/%d samples, max: %.1f%%",
				highHeapSamples, result.SampleCount, maxHeapUsage),
			Occurrences: highHeapSamples,
			FirstSeen:   result.ResourceTrend[0].Timestamp,
			LastSeen:    result.ResourceTrend[len(result.ResourceTrend)-1].Timestamp,
		})
	}

	highDiskSamples := 0
	for _, resource := range result.ResourceTrend {
		diskUsed := resource.DiskTotal - resource.DiskAvailable
		diskPercent := util.CalculatePercentage(diskUsed, resource.DiskTotal)
		if diskPercent > 85 {
			highDiskSamples++
		}
	}

	if highDiskSamples > 0 {
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:     "Resource Usage",
			Severity: constants.SeverityWarning,
			Description: fmt.Sprintf("High disk usage (>85%%) in %d/%d samples",
				highDiskSamples, result.SampleCount),
			Occurrences: highDiskSamples,
			FirstSeen:   result.ResourceTrend[0].Timestamp,
			LastSeen:    result.ResourceTrend[len(result.ResourceTrend)-1].Timestamp,
		})
	}
}

func (s *MonitoringService) analyzePerformanceTrends(result *MonitoringResult) {
	intervals := len(result.PerformanceTrend) - 1
	if intervals <= 0 {
		return
	}
	slowIndexSamples := 0
	totalIndexTime := int64(0)
	totalIndexCount := int64(0)

	for i, perf := range result.PerformanceTrend[1:] {
		prev := result.PerformanceTrend[i]
		count := perf.IndexTotal - prev.IndexTotal
		elapsed := perf.IndexTimeInMillis - prev.IndexTimeInMillis
		if count > 0 && elapsed >= 0 {
			if float64(elapsed)/float64(count) > constants.SlowIndexMillis {
				slowIndexSamples++
			}
			totalIndexTime += elapsed
			totalIndexCount += count
		}
	}

	if slowIndexSamples > 0 && totalIndexCount > 0 {
		overallAvgIndexTime := float64(totalIndexTime) / float64(totalIndexCount)
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:     "Performance",
			Severity: constants.SeverityWarning,
			Description: fmt.Sprintf("Slow indexing (>%dms avg) in %d/%d intervals, overall avg: %.1fms",
				constants.SlowIndexMillis, slowIndexSamples, intervals, overallAvgIndexTime),
			Occurrences: slowIndexSamples,
			FirstSeen:   result.PerformanceTrend[0].Timestamp,
			LastSeen:    result.PerformanceTrend[len(result.PerformanceTrend)-1].Timestamp,
		})
	}

	slowSearchSamples := 0
	totalSearchTime := int64(0)
	totalSearchCount := int64(0)

	for i, perf := range result.PerformanceTrend[1:] {
		prev := result.PerformanceTrend[i]
		count := perf.QueryTotal - prev.QueryTotal
		elapsed := perf.QueryTimeInMillis - prev.QueryTimeInMillis
		if count > 0 && elapsed >= 0 {
			if float64(elapsed)/float64(count) > constants.SlowQueryMillis {
				slowSearchSamples++
			}
			totalSearchTime += elapsed
			totalSearchCount += count
		}
	}

	if slowSearchSamples > 0 && totalSearchCount > 0 {
		overallAvgSearchTime := float64(totalSearchTime) / float64(totalSearchCount)
		result.Issues = append(result.Issues, MonitoringIssue{
			Type:     "Performance",
			Severity: constants.SeverityWarning,
			Description: fmt.Sprintf("Slow searches (>%dms avg) in %d/%d intervals, overall avg: %.1fms",
				constants.SlowQueryMillis, slowSearchSamples, intervals, overallAvgSearchTime),
			Occurrences: slowSearchSamples,
			FirstSeen:   result.PerformanceTrend[0].Timestamp,
			LastSeen:    result.PerformanceTrend[len(result.PerformanceTrend)-1].Timestamp,
		})
	}
}

func (s *MonitoringService) generateRecommendations(result *MonitoringResult) {
	for _, issue := range result.Issues {
		switch issue.Type {
		case "Cluster Status":
			switch issue.Severity {
			case "CRITICAL":
				result.Recommendations = append(result.Recommendations,
					"Investigate cluster RED status immediately - check node failures and shard allocation")
			case "WARNING":
				result.Recommendations = append(result.Recommendations,
					"Monitor cluster status - consider rebalancing if YELLOW persists")
			}
		case "Shard Assignment":
			result.Recommendations = append(result.Recommendations,
				"Review shard allocation and node capacity - unassigned shards indicate resource constraints")
		case "Resource Usage":
			if issue.Description[:4] == "High" {
				result.Recommendations = append(result.Recommendations,
					"Review resource allocation and consider scaling up nodes or optimizing usage")
			}
		case "Performance":
			if issue.Description[:4] == "Slow" {
				result.Recommendations = append(result.Recommendations,
					"Investigate performance bottlenecks - check indexing patterns and query optimization")
			}
		}
	}

	if len(result.Issues) == 0 {
		result.Recommendations = append(result.Recommendations,
			"Cluster is performing well - continue monitoring for trends")
	} else {
		result.Recommendations = append(result.Recommendations,
			"Schedule regular health checks and monitor identified issues")
	}
}
