package services

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/util"
)

type CheckService interface {
	GetClusterHealthCheck(ctx context.Context) (*models.ClusterInfo, error)
	GetNodeHealthCheck(ctx context.Context) ([]models.CheckNodeHealth, error)
	GetShardHealthCheck(ctx context.Context) (*models.ShardHealth, error)
	GetShardWarningsCheck(ctx context.Context) (*models.ShardWarnings, error)
	GetIndexHealthCheck(ctx context.Context) ([]models.IndexHealth, error)
	GetResourceUsageCheck(ctx context.Context) (*models.ResourceUsage, error)
	GetPerformanceCheck(ctx context.Context) (*models.Performance, error)
	GetNodeBreakdown(ctx context.Context) (*models.NodeBreakdown, error)
	GetSegmentWarningsCheck(ctx context.Context) (*models.SegmentWarnings, error)
	GetScaleWarningsCheck(ctx context.Context) (*models.ScaleWarnings, error)
	GetIndicesWithoutAliasInfo(ctx context.Context) ([]string, error)
}

type checkService struct {
	traffic         *TrafficWindow
	cluster         string
	client          interfaces.ElasticClient
	nodeService     NodeService
	segmentsService SegmentsService
}

type indexTrafficRates struct {
	searchRate float64
	indexRate  float64
}

func NewCheckService(client interfaces.ElasticClient) CheckService {
	return NewCheckServiceWithTraffic(client, &TrafficWindow{}, constants.EmptyString)
}

func NewCheckServiceWithTraffic(client interfaces.ElasticClient, traffic *TrafficWindow, cluster string) CheckService {
	return &checkService{
		traffic: traffic, cluster: cluster,
		client:          client,
		nodeService:     NewNodeService(client),
		segmentsService: NewSegmentsService(client),
	}
}

func (s *checkService) GetClusterHealthCheck(ctx context.Context) (*models.ClusterInfo, error) {
	healthData, err := s.client.GetClusterHealth(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrClusterHealthRequestFailed, err)
	}

	health := &models.ClusterInfo{
		Timestamp: time.Now(),
	}

	if clusterName, ok := healthData[constants.ClusterNameField].(string); ok {
		health.ClusterName = clusterName
	}

	if status, ok := healthData[constants.StatusField].(string); ok {
		health.Status = status
	}

	if numberOfNodes, ok := healthData[constants.NumberOfNodesField].(float64); ok {
		health.NumberOfNodes = int(numberOfNodes)
	}

	if activePrimaryShards, ok := healthData[constants.ActivePrimaryShardsField].(float64); ok {
		health.ActivePrimaryShards = int(activePrimaryShards)
	}

	if activeShards, ok := healthData[constants.ActiveShardsField].(float64); ok {
		health.ActiveShards = int(activeShards)
	}

	if unassignedShards, ok := healthData[constants.UnassignedShardsField].(float64); ok {
		health.UnassignedShards = int(unassignedShards)
	}

	if relocatingShards, ok := healthData[constants.RelocatingShardsField].(float64); ok {
		health.RelocatingShards = int(relocatingShards)
	}

	if initializingShards, ok := healthData[constants.InitializingShardsField].(float64); ok {
		health.InitializingShards = int(initializingShards)
	}

	if delayedUnassignedShards, ok := healthData[constants.DelayedUnassignedShardsField].(float64); ok {
		health.DelayedUnassignedShards = int(delayedUnassignedShards)
	}

	if numberOfPendingTasks, ok := healthData[constants.NumberOfPendingTasksField].(float64); ok {
		health.NumberOfPendingTasks = int(numberOfPendingTasks)
	}

	if numberOfInFlightFetch, ok := healthData[constants.NumberOfInFlightFetchField].(float64); ok {
		health.NumberOfInFlightFetch = int(numberOfInFlightFetch)
	}

	if taskMaxWaitingInQueueMillis, ok := healthData[constants.TaskMaxWaitingInQueueField].(float64); ok {
		health.TaskMaxWaitingInQueueMillis = int(taskMaxWaitingInQueueMillis)
	}

	if activeShardsPercentAsNumber, ok := healthData[constants.ActiveShardsPercentField].(float64); ok {
		health.ActiveShardsPercentAsNumber = activeShardsPercentAsNumber
	}

	if timedOut, ok := healthData[constants.TimedOutField].(bool); ok {
		health.TimedOut = timedOut
	}

	return health, nil
}

func (s *checkService) GetNodeHealthCheck(ctx context.Context) ([]models.CheckNodeHealth, error) {
	nodesData, err := s.client.GetNodesStats(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrNodesStatsRequestFailed, err)
	}

	var nodeHealths []models.CheckNodeHealth
	if nodes, ok := nodesData[constants.NodesField].(map[string]interface{}); ok {
		for nodeID, nodeData := range nodes {
			if node, ok := nodeData.(map[string]interface{}); ok {
				health := parseNodeHealth(nodeID, node)
				nodeHealths = append(nodeHealths, health)
			}
		}
	}

	return nodeHealths, nil
}

func catRows(response map[string]any) []map[string]any {
	switch rows := response[constants.EmptyString].(type) {
	case []map[string]any:
		return rows
	case []any:
		result := make([]map[string]any, 0, len(rows))
		for _, value := range rows {
			if row, ok := value.(map[string]any); ok {
				result = append(result, row)
			}
		}
		return result
	}
	return nil
}

func (s *checkService) GetShardHealthCheck(ctx context.Context) (*models.ShardHealth, error) {
	shardsData, err := s.client.GetShards(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrShardsRequestFailed, err)
	}

	health := &models.ShardHealth{
		Timestamp: time.Now(),
	}

	for _, shard := range catRows(shardsData) {
		state := util.GetStringField(shard, constants.StateField)
		switch state {
		case constants.ShardStateStarted:
			health.StartedShards++
		case constants.ShardStateInitializing:
			health.InitializingShards++
		case constants.ShardStateRelocating:
			health.RelocatingShards++
		case constants.ShardStateUnassigned:
			health.UnassignedShards++
		}
	}

	return health, nil
}

func (s *checkService) GetShardWarningsCheck(ctx context.Context) (*models.ShardWarnings, error) {
	shardsData, err := s.client.GetShards(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrFailedToGetShardInfo, err)
	}

	shardsList := catRows(shardsData)

	warnings := &models.ShardWarnings{
		Recommendations: make([]string, 0),
		CriticalIssues:  make([]string, 0),
		WarningIssues:   make([]string, 0),
	}

	nodeShardCounts := make(map[string]int)
	for _, shard := range shardsList {
		state := util.GetStringField(shard, constants.StateField)
		node := util.GetStringField(shard, constants.ShardRowNodeField)
		ip := util.GetStringField(shard, constants.IPField)

		switch state {
		case constants.ShardStateUnassigned:
			warnings.UnassignedShards++
		case constants.ShardStateRelocating:
			warnings.RelocatingShards++
		case constants.ShardStateInitializing:
			warnings.InitializingShards++
		case constants.ShardStateStarted:
			if node != constants.EmptyString && node != constants.DashString {
				nodeShardCounts[node]++
			} else if ip != constants.EmptyString && ip != constants.DashString {
				nodeShardCounts[ip]++
			}
		}
	}

	if warnings.UnassignedShards > 0 {
		warnings.CriticalIssues = append(warnings.CriticalIssues,
			fmt.Sprintf(constants.MsgUnassignedShards, warnings.UnassignedShards))
		warnings.Recommendations = append(warnings.Recommendations,
			fmt.Sprintf(constants.MsgInvestigateUnassigned, warnings.UnassignedShards))
	}

	if warnings.RelocatingShards > 0 {
		warnings.WarningIssues = append(warnings.WarningIssues,
			fmt.Sprintf(constants.MsgRelocatingShards, warnings.RelocatingShards))
	}

	if warnings.InitializingShards > 0 {
		warnings.WarningIssues = append(warnings.WarningIssues,
			fmt.Sprintf(constants.MsgInitializingShards, warnings.InitializingShards))
	}

	if len(nodeShardCounts) > 1 {
		var counts []int
		for _, count := range nodeShardCounts {
			counts = append(counts, count)
		}

		minShards := counts[0]
		maxShards := counts[0]
		for _, count := range counts {
			if count < minShards {
				minShards = count
			}
			if count > maxShards {
				maxShards = count
			}
		}

		if maxShards > 0 {
			warnings.UnbalancedRatio = float64(minShards) / float64(maxShards)

			if warnings.UnbalancedRatio < constants.BalanceRatioThreshold {
				warnings.UnbalancedShards = true
				warnings.WarningIssues = append(warnings.WarningIssues,
					fmt.Sprintf(constants.MsgShardUnbalanced, warnings.UnbalancedRatio))
				warnings.Recommendations = append(warnings.Recommendations,
					constants.MsgConsiderRebalancing)
			}
		}
	}

	if len(warnings.CriticalIssues) == 0 && len(warnings.WarningIssues) == 0 {
		warnings.Recommendations = append(warnings.Recommendations, constants.MsgShardHealthy)
	}

	return warnings, nil
}

func (s *checkService) GetIndexHealthCheck(ctx context.Context) ([]models.IndexHealth, error) {
	indicesData, err := s.client.GetIndices(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndicesRequestFailed, err)
	}

	var indexHealths []models.IndexHealth
	for _, index := range catRows(indicesData) {
		health := models.IndexHealth{
			Timestamp: time.Now(),
			Name:      util.GetStringField(index, constants.IndexField),
			Health:    util.GetStringField(index, constants.HealthField),
			Status:    util.GetStringField(index, constants.StatusField),
			Docs:      util.GetStringField(index, constants.DocsCountField),
			Size:      util.GetStringField(index, constants.StoreSizeField),
			Alias:     util.GetStringField(index, constants.AliasField),
		}
		indexHealths = append(indexHealths, health)
	}

	return indexHealths, nil
}

func (s *checkService) GetResourceUsageCheck(ctx context.Context) (*models.ResourceUsage, error) {
	nodesData, err := s.client.GetNodesStats(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrNodesStatsRequestFailed, err)
	}

	usage := &models.ResourceUsage{
		Timestamp: time.Now(),
	}

	type nodeMetric struct {
		cpuUsage  float64
		heapUsage float64
		nodeName  string
		nodeIP    string
	}

	var nodeMetrics []nodeMetric

	if nodes, ok := nodesData[constants.NodesField].(map[string]interface{}); ok {
		for _, nodeData := range nodes {
			if node, ok := nodeData.(map[string]interface{}); ok {
				isDataNode := false
				if rolesData, ok := node[constants.RolesField].([]interface{}); ok {
					for _, role := range rolesData {
						if roleStr, ok := role.(string); ok {
							if models.IsDataRole(roleStr) {
								isDataNode = true
								break
							}
						}
					}
				}

				if !isDataNode {
					continue
				}

				metric := nodeMetric{
					nodeName: util.GetStringField(node, constants.NameField),
					nodeIP:   util.GetStringField(node, constants.IPField),
				}

				if os, ok := node[constants.OSField].(map[string]interface{}); ok {
					if cpu, ok := os[constants.CPUField].(map[string]interface{}); ok {
						if percent, ok := cpu[constants.PercentField].(float64); ok {
							usage.CPUUsage += percent
							metric.cpuUsage = percent
						}
					}
				}

				if jvm, ok := node[constants.JVMField].(map[string]interface{}); ok {
					if mem, ok := jvm[constants.MemField].(map[string]interface{}); ok {
						if heapUsed, ok := mem[constants.HeapUsedPercentField].(float64); ok {
							usage.HeapUsage += heapUsed
							metric.heapUsage = heapUsed
						}
					}
				}

				if fs, ok := node[constants.FSField].(map[string]interface{}); ok {
					if total, ok := fs[constants.TotalField].(map[string]interface{}); ok {
						if totalBytes, ok := total[constants.TotalInBytesField].(float64); ok {
							usage.DiskTotal += int64(totalBytes)
						}
						if availableBytes, ok := total[constants.AvailableInBytesField].(float64); ok {
							usage.DiskAvailable += int64(availableBytes)
						}
					}
				}

				nodeMetrics = append(nodeMetrics, metric)
				usage.NodeCount = len(nodeMetrics) // Only count data nodes
			}
		}
	}

	dataNodeCount := len(nodeMetrics)
	if dataNodeCount > 0 {
		usage.CPUUsage /= float64(dataNodeCount)
		usage.HeapUsage /= float64(dataNodeCount)

		// Find min/max CPU nodes
		if len(nodeMetrics) > 0 {
			minCPUNode := nodeMetrics[0]
			maxCPUNode := nodeMetrics[0]
			minHeapNode := nodeMetrics[0]
			maxHeapNode := nodeMetrics[0]

			for _, metric := range nodeMetrics {
				if metric.cpuUsage < minCPUNode.cpuUsage {
					minCPUNode = metric
				}
				if metric.cpuUsage > maxCPUNode.cpuUsage {
					maxCPUNode = metric
				}
				if metric.heapUsage < minHeapNode.heapUsage {
					minHeapNode = metric
				}
				if metric.heapUsage > maxHeapNode.heapUsage {
					maxHeapNode = metric
				}
			}

			usage.CPUUsageMin = minCPUNode.cpuUsage
			usage.CPUUsageMax = maxCPUNode.cpuUsage
			usage.CPUUsageMinNode = fmt.Sprintf("%s - %s", minCPUNode.nodeName, minCPUNode.nodeIP)
			usage.CPUUsageMaxNode = fmt.Sprintf("%s - %s", maxCPUNode.nodeName, maxCPUNode.nodeIP)

			usage.HeapUsageMin = minHeapNode.heapUsage
			usage.HeapUsageMax = maxHeapNode.heapUsage
			usage.HeapUsageMinNode = fmt.Sprintf("%s - %s", minHeapNode.nodeName, minHeapNode.nodeIP)
			usage.HeapUsageMaxNode = fmt.Sprintf("%s - %s", maxHeapNode.nodeName, maxHeapNode.nodeIP)
		}
	}

	return usage, nil
}

func (s *checkService) GetPerformanceCheck(ctx context.Context) (*models.Performance, error) {
	stats, err := s.client.GetLuceneStats(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndexStatsRequestFailed, err)
	}
	performance := &models.Performance{Timestamp: time.Now()}
	s.traffic.sample(s.cluster, performance.Timestamp, stats)
	for _, total := range parseIndexStatsData(stats) {
		queries, queryTime, writes, writeTime := extractTrafficMetrics(total)
		performance.QueryTotal += int64(queries)
		performance.QueryTimeInMillis += int64(queryTime)
		performance.IndexTotal += int64(writes)
		performance.IndexTimeInMillis += int64(writeTime)
	}
	return performance, nil
}

func (s *checkService) GetNodeBreakdown(ctx context.Context) (*models.NodeBreakdown, error) {
	return s.nodeService.GetNodeBreakdown(ctx)
}

func (s *checkService) GetSegmentWarningsCheck(ctx context.Context) (*models.SegmentWarnings, error) {
	segments, err := s.segmentsService.GetSegmentsInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrFailedToGetSegmentsInfo, err)
	}

	thresholds, err := config.GetThresholdsForCluster(ctx, s.client)
	if err != nil {
		thresholds = &config.DynamicThresholds{
			HighSegmentThreshold:  constants.HighSegmentThreshold,
			SmallSegmentThreshold: constants.SmallSegmentThreshold,
			LargeSegmentThreshold: constants.LargeSegmentThreshold,
		}
	}

	warnings := &models.SegmentWarnings{}

	for _, seg := range segments {
		if util.IsSystemIndex(seg.Index) {
			continue
		}

		if seg.SegmentCount > thresholds.HighSegmentThreshold {
			warnings.HighSegmentIndices++
		}

		if seg.SegmentCount <= 0 || seg.StoreBytes <= 0 {
			continue
		}
		averageSize := seg.StoreBytes / int64(seg.SegmentCount)

		if averageSize < thresholds.SmallSegmentThreshold {
			warnings.SmallSegmentIndices++
		}
		if averageSize > thresholds.LargeSegmentThreshold {
			warnings.LargeSegmentIndices++
		}
	}

	return warnings, nil
}

func (s *checkService) GetScaleWarningsCheck(ctx context.Context) (*models.ScaleWarnings, error) {
	indicesData, err := s.client.GetIndices(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndicesRequestFailed, err)
	}

	warnings := &models.ScaleWarnings{
		OverScaledIndices: make([]models.OverScaledIndex, 0),
		WarningIssues:     make([]string, 0),
	}

	allStatsData, err := s.client.GetIndexStats(ctx, constants.EmptyString)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndexStatsRequestFailed, err)
	}

	trafficRatesMap := s.traffic.sample(s.cluster, time.Now(), allStatsData)

	for _, index := range catRows(indicesData) {
		if overScaledIdx := s.processIndexForScale(index, trafficRatesMap, allStatsData); overScaledIdx != nil {
			warnings.OverScaledIndices = append(warnings.OverScaledIndices, *overScaledIdx)
			warnings.WarningIssues = append(warnings.WarningIssues, overScaledIdx.WarningMessage)
		}
	}

	return warnings, nil
}

// calculateSmartRecommendation uses hybrid scoring to recommend optimal shard count
func (s *checkService) calculateSmartRecommendation(indexSize int64, trafficRate float64, docCount int64) models.ShardRecommendation {
	sizeBasedShards := int(math.Ceil(float64(indexSize) / constants.MaxPrimaryShardBytes))
	trafficBasedShards := s.calculateShardsByTraffic(trafficRate)
	docBasedShards := s.calculateShardsByDocCount(docCount)
	trafficWeight := constants.TrafficWeight
	if trafficRate <= 0 {
		trafficWeight = 0
	}
	weighted := float64(sizeBasedShards)*constants.SizeWeight + float64(trafficBasedShards)*trafficWeight + float64(docBasedShards)*constants.DocCountWeight
	recommended := max(sizeBasedShards, int(math.Round(weighted/(constants.SizeWeight+trafficWeight+constants.DocCountWeight))))
	minAcceptable := max(sizeBasedShards, int(math.Ceil(float64(recommended)*(1-constants.AcceptableRangeFlexibility))))
	maxAcceptable := int(math.Floor(float64(recommended) * (1 + constants.AcceptableRangeFlexibility)))
	confidence := s.calculateConfidence(indexSize, trafficRate, docCount)

	// Build reasoning
	reasoning := s.buildRecommendationReasoning(
		sizeBasedShards,
		trafficBasedShards,
		docBasedShards,
		indexSize,
		trafficRate,
		docCount,
	)

	return models.ShardRecommendation{
		Recommended:   recommended,
		MinAcceptable: minAcceptable,
		MaxAcceptable: maxAcceptable,
		Confidence:    confidence,
		Reasoning:     reasoning,
	}
}

func (s *checkService) calculateShardsByTraffic(trafficRate float64) int {
	if trafficRate == 0 {
		return 1 // Default to 1 shard for no traffic
	}

	// Use existing traffic-based logic but more conservative
	switch {
	case trafficRate < constants.LowRateThreshold:
		return 1
	case trafficRate < constants.MediumRateThreshold:
		return 2
	case trafficRate < constants.HighRateThreshold:
		return 4
	case trafficRate < constants.VeryHighRateThreshold:
		return 8
	}

	return 12
}

func (s *checkService) calculateShardsByDocCount(docCount int64) int {
	if docCount == 0 {
		return 1
	}

	// Calculate shards based on optimal docs per shard (10M docs)
	optimalShards := int(math.Ceil(float64(docCount) / float64(constants.OptimalDocsPerShard)))

	if optimalShards < 1 {
		optimalShards = 1
	}

	return optimalShards
}

func (s *checkService) calculateConfidence(indexSize int64, trafficRate float64, docCount int64) float64 {
	confidence := 0.0

	// Size data is most reliable
	if indexSize > 0 {
		confidence += 0.5
	}

	// Traffic data adds confidence
	if trafficRate > 0 {
		confidence += 0.3
	}

	// Document count adds confidence
	if docCount > 0 {
		confidence += 0.2
	}

	return confidence
}

func (s *checkService) buildRecommendationReasoning(
	sizeShards, trafficShards, docShards int,
	indexSize int64, trafficRate float64, docCount int64,
) string {
	var reasons []string

	if indexSize > 0 {
		sizeGB := float64(indexSize) / float64(constants.BytesInGB)
		reasons = append(reasons, fmt.Sprintf("%.1f GiB of data → %d shards", sizeGB, sizeShards))
	}

	if trafficRate > 0 {
		reasons = append(reasons, fmt.Sprintf("%.1f ops/s → %d shards", trafficRate, trafficShards))
	}

	if docCount > 0 {
		reasons = append(reasons, fmt.Sprintf("%d documents → %d shards", docCount, docShards))
	}

	if len(reasons) == 0 {
		return "Minimal data available"
	}

	return "Based on " + strings.Join(reasons, ", ")
}

func (s *checkService) processIndexForScale(
	index map[string]interface{},
	trafficRatesMap map[string]indexTrafficRates,
	allStatsData map[string]interface{},
) *models.OverScaledIndex {
	indexName := util.GetStringField(index, constants.IndexField)
	if util.IsSystemIndex(indexName) {
		return nil
	}
	primaryShards := util.GetIntField(index, constants.PrimaryField)
	replicaShards := util.GetIntField(index, constants.ReplicaField)

	indexSize, docCount := getIndexSizeAndDocCount(indexName, allStatsData)
	if primaryShards <= 0 || indexSize < constants.MinIndexSizeForCheck || float64(indexSize)/float64(primaryShards) <= constants.MaxPrimaryShardBytes {
		return nil
	}
	rates := trafficRatesMap[indexName]
	recommendation := s.calculateSmartRecommendation(indexSize, rates.searchRate+rates.indexRate, docCount)
	warningMessage := fmt.Sprintf(
		"%s has %d primary shards (recommended: %d, acceptable range: %d-%d) [%s confidence] - %s",
		indexName, primaryShards, recommendation.Recommended,
		recommendation.MinAcceptable, recommendation.MaxAcceptable,
		s.confidenceLabel(recommendation.Confidence), recommendation.Reasoning,
	)

	return &models.OverScaledIndex{
		Name:           indexName,
		PrimaryShards:  primaryShards,
		ReplicaShards:  replicaShards,
		TotalShards:    primaryShards * (replicaShards + 1),
		IndexSize:      indexSize,
		DocCount:       docCount,
		SearchRate:     rates.searchRate,
		IndexRate:      rates.indexRate,
		WarningType:    constants.WarningTypeUnderScaled,
		WarningMessage: warningMessage,
		Recommendation: recommendation,
		Severity:       constants.SeverityWarning,
	}
}

func (s *checkService) confidenceLabel(confidence float64) string {
	if confidence >= constants.HighConfidence {
		return "HIGH"
	} else if confidence >= constants.MediumConfidence {
		return "MEDIUM"
	}
	return "LOW"
}

func parseNodeHealth(nodeID string, node map[string]interface{}) models.CheckNodeHealth {
	health := models.CheckNodeHealth{
		Timestamp: time.Now(),
		NodeID:    nodeID,
	}

	if name, ok := node[constants.NameField].(string); ok {
		health.Name = name
	}

	if os, ok := node[constants.OSField].(map[string]interface{}); ok {
		if cpu, ok := os[constants.CPUField].(map[string]interface{}); ok {
			if percent, ok := cpu[constants.PercentField].(float64); ok {
				health.CPUUsage = percent
			}
		}
	}

	if jvm, ok := node[constants.JVMField].(map[string]interface{}); ok {
		if mem, ok := jvm[constants.MemField].(map[string]interface{}); ok {
			if heapUsed, ok := mem[constants.HeapUsedPercentField].(float64); ok {
				health.HeapUsage = heapUsed
			}
		}
	}

	return health
}

func (s *checkService) GetIndicesWithoutAliasInfo(ctx context.Context) ([]string, error) {
	indicesData, err := s.client.GetIndices(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndicesRequestFailed, err)
	}

	var indicesWithoutAlias []string

	for _, index := range catRows(indicesData) {
		indexName := util.GetStringField(index, constants.IndexField)
		alias := util.GetStringField(index, constants.AliasField)

		if util.IsSystemIndex(indexName) {
			continue
		}

		if alias == constants.EmptyString || alias == constants.DashString {
			indicesWithoutAlias = append(indicesWithoutAlias, indexName)
		}
	}

	return indicesWithoutAlias, nil
}
