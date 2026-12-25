package services

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/util"
)

type IndexService interface {
	GetAllIndexInfos(ctx context.Context) ([]models.IndexInfo, error)
	GetLuceneStats(ctx context.Context) ([]models.LuceneStats, error)
	GetIndexRates(ctx context.Context) (map[string]models.IndexDetailInfo, error)
	GetIndexDetailInfo(ctx context.Context, indexName string) (*models.IndexDetailInfo, error)
	GetIndexMapping(ctx context.Context, indexName string) ([]models.FieldMapping, error)
	GetDiskUsage(ctx context.Context, index string) (*models.DiskUsage, error)
	GetIndexSettings(ctx context.Context, indexName string) ([]models.IndexSettingInfo, error)
	MergeCalculatorInputsFromIndex(ctx context.Context, indexName string, in *calculator.Inputs) error
	CountDocumentsByFieldQuery(ctx context.Context, indexName, field, value string, nested bool) (int64, error)
	FieldValueCardinality(ctx context.Context, indexName, field string, nested bool) (int64, error)
}

type indexService struct {
	client interfaces.ElasticClient
	cache  *models.IndexStatsCache
}

func NewIndexService(client interfaces.ElasticClient) IndexService {
	return &indexService{
		client: client,
		cache:  models.NewIndexStatsCache(),
	}
}

func (s *indexService) GetAllIndexInfos(ctx context.Context) ([]models.IndexInfo, error) {
	indicesData, err := s.client.GetIndices(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndicesRequestFailed2, err)
	}

	var indices []models.IndexInfo
	if indicesList, ok := indicesData[constants.EmptyString].([]map[string]interface{}); ok {
		for _, idx := range indicesList {
			index := models.IndexInfo{
				Alias:     util.GetStringField(idx, constants.AliasField),
				Name:      util.GetStringField(idx, constants.IndexField),
				Health:    util.GetStringField(idx, constants.HealthField),
				Status:    util.GetStringField(idx, constants.StatusField),
				DocsCount: util.GetStringField(idx, constants.DocsCountField),
				StoreSize: util.GetStringField(idx, constants.StoreSizeField),
				Primary:   util.GetStringField(idx, constants.PrimaryField),
				Replica:   util.GetStringField(idx, constants.ReplicaField),
			}
			indices = append(indices, index)
		}
	}

	return indices, nil
}

func (s *indexService) GetLuceneStats(ctx context.Context) ([]models.LuceneStats, error) {
	return NewLuceneService(s.client).GetLuceneStats(ctx)
}

func (s *indexService) GetIndexRates(ctx context.Context) (map[string]models.IndexDetailInfo, error) {
	stats, err := s.client.GetLuceneStats(ctx)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndexStatsRequestFailed, err)
	}
	now := time.Now()
	result := make(map[string]models.IndexDetailInfo)
	for name, total := range parseIndexStatsData(stats) {
		sample := models.IndexStatsSnapshot{IndexName: name, Timestamp: now}
		addTraffic(&sample, total)
		result[name] = s.detail(sample)
	}
	return result, nil
}

func addTraffic(sample *models.IndexStatsSnapshot, total map[string]any) {
	queries, queryTime, writes, writeTime := extractTrafficMetrics(total)
	sample.QueryTotal += int64(queries)
	sample.QueryTime += int64(queryTime)
	sample.IndexTotal += int64(writes)
	sample.IndexTime += int64(writeTime)
}

func (s *indexService) GetIndexDetailInfo(ctx context.Context, indexName string) (*models.IndexDetailInfo, error) {
	stats, err := s.client.GetIndexStats(ctx, indexName)
	if err != nil {
		return nil, fmt.Errorf(constants.ErrIndexStatsRequestFailed, err)
	}
	indices := parseIndexStatsData(stats)
	if len(indices) == 0 {
		return nil, fmt.Errorf("index %q not found", indexName)
	}
	sample := models.IndexStatsSnapshot{IndexName: indexName, Timestamp: time.Now()}
	for _, total := range indices {
		addTraffic(&sample, total)
	}
	detail := s.detail(sample)
	return &detail, nil
}

func (s *indexService) detail(sample models.IndexStatsSnapshot) models.IndexDetailInfo {
	prev, exists := s.cache.GetSnapshot(sample.IndexName)
	snapshot := sample
	s.cache.SetSnapshot(&snapshot)
	elapsed := 0.0
	if exists {
		elapsed = sample.Timestamp.Sub(prev.Timestamp).Seconds()
		sample.QueryTotal -= prev.QueryTotal
		sample.QueryTime -= prev.QueryTime
		sample.IndexTotal -= prev.IndexTotal
		sample.IndexTime -= prev.IndexTime
	}
	metrics := func(count, millis int64) (string, string) {
		rate, latency := constants.DashString, constants.DashString
		if elapsed > 0 && count >= 0 {
			rate = s.formatRate(float64(count) / elapsed)
		}
		if count > 0 && millis >= 0 {
			latency = fmt.Sprintf(constants.TimeFormatMS, float64(millis)/float64(count))
		}
		return rate, latency
	}
	detail := models.IndexDetailInfo{Name: sample.IndexName}
	detail.SearchRate, detail.AvgQueryTime = metrics(sample.QueryTotal, sample.QueryTime)
	detail.IndexRate, detail.AvgIndexTime = metrics(sample.IndexTotal, sample.IndexTime)
	return detail
}

func parseShardReplicaFromSettings(settings []models.IndexSettingInfo) (int, int, error) {
	shards, replicas := 0, -1
	for _, setting := range settings {
		if setting.Key != constants.PrimaryShardCountSetting && setting.Key != constants.ReplicaCountSetting {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(setting.Value))
		if err != nil || n < 0 {
			return 0, 0, fmt.Errorf("invalid %s setting", setting.Key)
		}
		switch {
		case setting.Key == constants.PrimaryShardCountSetting:
			shards += n
		case replicas >= 0 && replicas != n:
			return 0, 0, fmt.Errorf("indices have different replica counts")
		default:
			replicas = n
		}
	}
	if shards == 0 {
		return 0, 0, fmt.Errorf("could not read %s from settings", constants.PrimaryShardCountSetting)
	}
	return shards, max(0, replicas), nil
}

func (s *indexService) MergeCalculatorInputsFromIndex(ctx context.Context, indexName string, in *calculator.Inputs) error {
	if in == nil {
		return fmt.Errorf("nil inputs")
	}
	indexName = strings.TrimSpace(indexName)
	if indexName == "" {
		return fmt.Errorf("empty index name")
	}
	settings, err := s.GetIndexSettings(ctx, indexName)
	if err != nil {
		return err
	}
	pri, rep, err := parseShardReplicaFromSettings(settings)
	if err != nil {
		return err
	}
	statsData, err := s.client.GetIndexStats(ctx, indexName)
	if err != nil {
		return err
	}
	sizeBytes, docs := PrimaryStoreBytesAndDocCountFromIndexStats(statsData)
	in.Shards = pri
	in.ReplicasPerShard = rep
	in.GBSize = float64(sizeBytes) / constants.BytesInGB
	in.Documents = docs
	return nil
}

func (s *indexService) formatRate(rate float64) string {
	switch {
	case rate >= constants.ThousandDivisor:
		return fmt.Sprintf(constants.RateFormatK, rate/constants.ThousandDivisor)
	case rate >= 1:
		return fmt.Sprintf(constants.RateFormat, rate)
	default:
		return fmt.Sprintf(constants.RateFormat2, rate)
	}
}

func (s *indexService) GetIndexMapping(ctx context.Context, indexName string) ([]models.FieldMapping, error) {
	mappingData, err := s.client.GetIndexMapping(ctx, indexName)
	if err != nil {
		return nil, fmt.Errorf("mapping request failed: %w", err)
	}

	var fields []models.FieldMapping

	// Iterate through index mappings (response format: {indexName: {mappings: {...}}})
	for source, indexData := range mappingData {
		if indexMap, ok := indexData.(map[string]interface{}); ok {
			if mappings, ok := indexMap["mappings"].(map[string]interface{}); ok {
				if properties, ok := mappings["properties"].(map[string]interface{}); ok {
					mapped := extractFields(properties, "", 0)
					for i := range mapped {
						mapped[i].SourceIndex = source
					}
					fields = append(fields, mapped...)
				}
			}
		}
	}

	return fields, nil
}

func extractFields(properties map[string]interface{}, prefix string, depth int) []models.FieldMapping {
	var fields []models.FieldMapping

	for fieldName, fieldData := range properties {
		path := fieldName
		if prefix != "" {
			path = prefix + "." + fieldName
		}

		if fieldMap, ok := fieldData.(map[string]interface{}); ok {
			field := models.FieldMapping{
				Path:           path,
				Name:           fieldName,
				Type:           getStringOrDefault(fieldMap, "type"),
				Analyzer:       getStringOrDefault(fieldMap, constants.AnalyzerField),
				SearchAnalyzer: getStringOrDefault(fieldMap, constants.SearchAnalyzerField),
				Normalizer:     getStringOrDefault(fieldMap, constants.NormalizerField),
				Index:          getBoolAsString(fieldMap, "index", "true"),
				Store:          getBoolAsString(fieldMap, "store", "false"),
				Depth:          depth,
			}

			// Handle nested properties
			if nestedProps, ok := fieldMap["properties"].(map[string]interface{}); ok {
				// Add parent field with type "object" if no type specified
				if field.Type == "-" {
					field.Type = "object"
				}
				fields = append(fields, field)
				// Recursively extract nested fields
				nestedFields := extractFields(nestedProps, path, depth+1)
				fields = append(fields, nestedFields...)
			} else {
				fields = append(fields, field)
			}
			if multi, ok := fieldMap[constants.TermVectorFields].(map[string]interface{}); ok {
				fields = append(fields, extractFields(multi, path, depth+1)...)
			}
		}
	}

	return fields
}

func getStringOrDefault(m map[string]interface{}, key string) string {
	if val, ok := m[key].(string); ok {
		return val
	}
	return constants.DashString
}

func getBoolAsString(m map[string]interface{}, key, defaultVal string) string {
	if val, ok := m[key].(bool); ok {
		if val {
			return "true"
		}
		return "false"
	}
	return defaultVal
}

func (s *indexService) GetIndexSettings(ctx context.Context, indexName string) ([]models.IndexSettingInfo, error) {
	settingsData, err := s.client.GetIndexSettings(ctx, indexName)
	if err != nil {
		return nil, fmt.Errorf("settings request failed: %w", err)
	}

	var settings []models.IndexSettingInfo

	// Iterate through index settings (response format: {indexName: {settings: {...}}})
	for source, indexData := range settingsData {
		if indexMap, ok := indexData.(map[string]interface{}); ok {
			if settingsMap, ok := indexMap["settings"].(map[string]interface{}); ok {
				rows := flattenSettings(settingsMap, "")
				for i := range rows {
					rows[i].SourceIndex = source
				}
				settings = append(settings, rows...)
			}
		}
	}

	slices.SortFunc(settings, func(a, b models.IndexSettingInfo) int {
		if a.SourceIndex != b.SourceIndex {
			return strings.Compare(a.SourceIndex, b.SourceIndex)
		}
		return strings.Compare(a.Key, b.Key)
	})
	return settings, nil
}

func flattenSettings(data map[string]interface{}, prefix string) []models.IndexSettingInfo {
	var settings []models.IndexSettingInfo

	for key, value := range data {
		fullKey := key
		if prefix != "" {
			fullKey = prefix + "." + key
		}

		switch v := value.(type) {
		case map[string]interface{}:
			// Recursively flatten nested settings
			nestedSettings := flattenSettings(v, fullKey)
			settings = append(settings, nestedSettings...)
		case string:
			settings = append(settings, models.IndexSettingInfo{Key: fullKey, Value: v})
		case float64:
			settings = append(settings, models.IndexSettingInfo{Key: fullKey, Value: fmt.Sprintf("%v", v)})
		case bool:
			settings = append(settings, models.IndexSettingInfo{Key: fullKey, Value: fmt.Sprintf("%v", v)})
		default:
			settings = append(settings, models.IndexSettingInfo{Key: fullKey, Value: fmt.Sprintf("%v", v)})
		}
	}

	return settings
}

func nestedPathFromField(field string) (string, error) {
	i := strings.Index(field, ".")
	if i <= 0 {
		return "", fmt.Errorf("nested mode requires a dotted field path (e.g. parent.child), got %q", field)
	}
	return field[:i], nil
}

func coerceTermQueryValue(s string) interface{} {
	trim := strings.TrimSpace(s)
	switch {
	case strings.EqualFold(trim, "true"):
		return true
	case strings.EqualFold(trim, "false"):
		return false
	}
	if i, err := strconv.ParseInt(trim, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(trim, 64); err == nil {
		return f
	}
	return trim
}

func buildFieldQueryCountBody(field string, nested bool, value string) ([]byte, error) {
	if strings.TrimSpace(value) == "" {
		return buildExistsOnlyCountBody(field, nested)
	}
	return buildTermCountBody(field, nested, value)
}

func buildExistsOnlyCountBody(field string, nested bool) ([]byte, error) {
	var body map[string]interface{}
	if !nested {
		body = map[string]interface{}{
			"query": map[string]interface{}{
				"exists": map[string]interface{}{"field": field},
			},
		}
	} else {
		path, err := nestedPathFromField(field)
		if err != nil {
			return nil, err
		}
		body = map[string]interface{}{
			"query": map[string]interface{}{
				"nested": map[string]interface{}{
					"path": path,
					"query": map[string]interface{}{
						"exists": map[string]interface{}{"field": field},
					},
				},
			},
		}
	}
	return json.Marshal(body)
}

func buildTermCountBody(field string, nested bool, valueStr string) ([]byte, error) {
	val := coerceTermQueryValue(valueStr)
	termQ := map[string]interface{}{
		"term": map[string]interface{}{
			field: val,
		},
	}
	if !nested {
		return json.Marshal(map[string]interface{}{"query": termQ})
	}
	path, err := nestedPathFromField(field)
	if err != nil {
		return nil, err
	}
	body := map[string]interface{}{
		"query": map[string]interface{}{
			"nested": map[string]interface{}{
				"path":  path,
				"query": termQ,
			},
		},
	}
	return json.Marshal(body)
}

func buildFieldCardinalitySearchBody(field string, nested bool) ([]byte, error) {
	const aggRoot = "field_cardinality"
	const nestedAgg = "nested_scope"

	var body map[string]interface{}
	if !nested {
		body = map[string]interface{}{
			"size":             0,
			"track_total_hits": false,
			"aggs": map[string]interface{}{
				aggRoot: map[string]interface{}{
					"cardinality": map[string]interface{}{"field": field},
				},
			},
		}
	} else {
		path, err := nestedPathFromField(field)
		if err != nil {
			return nil, err
		}
		body = map[string]interface{}{
			"size":             0,
			"track_total_hits": false,
			"aggs": map[string]interface{}{
				nestedAgg: map[string]interface{}{
					"nested": map[string]interface{}{"path": path},
					"aggs": map[string]interface{}{
						aggRoot: map[string]interface{}{
							"cardinality": map[string]interface{}{"field": field},
						},
					},
				},
			},
		}
	}
	return json.Marshal(body)
}

func extractCardinalityValue(resp map[string]interface{}, nested bool) (int64, error) {
	aggs, ok := resp["aggregations"].(map[string]interface{})
	if !ok {
		return 0, fmt.Errorf("no aggregations in search response")
	}

	var bucket map[string]interface{}
	if nested {
		na, ok := aggs["nested_scope"].(map[string]interface{})
		if !ok {
			return 0, fmt.Errorf("missing nested aggregation in response")
		}
		bucket = na
	} else {
		bucket = aggs
	}

	fa, ok := bucket["field_cardinality"].(map[string]interface{})
	if !ok {
		return 0, fmt.Errorf("missing cardinality aggregation in response")
	}
	v, ok := fa["value"].(float64)
	if !ok {
		return 0, fmt.Errorf("unexpected cardinality value type")
	}
	return int64(v), nil
}

func (s *indexService) CountDocumentsByFieldQuery(ctx context.Context, indexName, field, value string, nested bool) (int64, error) {
	if strings.TrimSpace(field) == "" {
		return 0, fmt.Errorf("field name is required")
	}
	body, err := buildFieldQueryCountBody(field, nested, value)
	if err != nil {
		return 0, err
	}
	count, err := s.client.CountWithBody(ctx, indexName, body)
	if err != nil {
		return 0, fmt.Errorf("field query count failed: %w", err)
	}
	return count, nil
}

func (s *indexService) FieldValueCardinality(ctx context.Context, indexName, field string, nested bool) (int64, error) {
	if strings.TrimSpace(field) == "" {
		return 0, fmt.Errorf("field name is required")
	}
	body, err := buildFieldCardinalitySearchBody(field, nested)
	if err != nil {
		return 0, err
	}
	resp, err := s.client.SearchWithBody(ctx, indexName, body)
	if err != nil {
		return 0, fmt.Errorf("field cardinality request failed: %w", err)
	}
	val, err := extractCardinalityValue(resp, nested)
	if err != nil {
		return 0, err
	}
	return val, nil
}
