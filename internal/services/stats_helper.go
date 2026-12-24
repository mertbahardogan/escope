package services

import (
	"sync"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
)

func parseIndexStatsData(statsData map[string]interface{}) map[string]map[string]interface{} {
	result := make(map[string]map[string]interface{})

	indices, ok := statsData[constants.IndicesField].(map[string]interface{})
	if !ok {
		return result
	}

	for indexName, indexData := range indices {
		if index, ok := indexData.(map[string]interface{}); ok {
			if total, ok := index[constants.TotalField].(map[string]interface{}); ok {
				result[indexName] = total
			}
		}
	}

	return result
}

func getSegmentsData(total map[string]interface{}) (map[string]interface{}, bool) {
	segments, ok := total[constants.SegmentsField].(map[string]interface{})
	return segments, ok
}

func getIndexingData(total map[string]interface{}) (map[string]interface{}, bool) {
	indexing, ok := total[constants.IndexingField].(map[string]interface{})
	return indexing, ok
}

func getSearchData(total map[string]interface{}) (map[string]interface{}, bool) {
	search, ok := total[constants.SearchField].(map[string]interface{})
	return search, ok
}

func extractTrafficMetrics(total map[string]interface{}) (queryTotal, queryTime, indexTotal, indexTime float64) {
	if search, ok := getSearchData(total); ok {
		if qt, ok := search[constants.QueryTotalField].(float64); ok {
			queryTotal = qt
		}
		if qtm, ok := search[constants.QueryTimeInMillisField].(float64); ok {
			queryTime = qtm
		}
	}

	if indexing, ok := getIndexingData(total); ok {
		if it, ok := indexing[constants.IndexTotalField].(float64); ok {
			indexTotal = it
		}
		if itm, ok := indexing[constants.IndexTimeInMillisField].(float64); ok {
			indexTime = itm
		}
	}

	return
}

type trafficCount struct {
	queries, writes float64
}

type TrafficWindow struct {
	mu       sync.Mutex
	cluster  string
	at       time.Time
	previous map[string]trafficCount
	latest   map[string]indexTrafficRates
}

func (w *TrafficWindow) sample(cluster string, at time.Time, stats map[string]any) map[string]indexTrafficRates {
	w.mu.Lock()
	defer w.mu.Unlock()

	elapsed := at.Sub(w.at)
	if !w.at.IsZero() && elapsed <= 0 {
		return nil
	}
	if w.cluster == cluster && elapsed < time.Second {
		return w.latest
	}
	rates := make(map[string]indexTrafficRates)
	current := make(map[string]trafficCount)
	for name, total := range parseIndexStatsData(stats) {
		queries, _, writes, _ := extractTrafficMetrics(total)
		current[name] = trafficCount{queries, writes}
		if prev, ok := w.previous[name]; ok && cluster == w.cluster {
			rates[name] = indexTrafficRates{
				searchRate: max(0, queries-prev.queries) / elapsed.Seconds(),
				indexRate:  max(0, writes-prev.writes) / elapsed.Seconds(),
			}
		}
	}
	w.cluster, w.at, w.previous, w.latest = cluster, at, current, rates
	return rates
}

// getIndexSizeAndDocCount extracts index size and document count from stats data
func getIndexSizeAndDocCount(indexName string, allStatsData map[string]interface{}) (int64, int64) {
	if allStatsData == nil {
		return 0, 0
	}

	indices, ok := allStatsData[constants.IndicesField].(map[string]interface{})
	if !ok {
		return 0, 0
	}

	indexData, ok := indices[indexName].(map[string]interface{})
	if !ok {
		return 0, 0
	}

	var indexSize int64
	var docCount int64

	if primaries, ok := indexData["primaries"].(map[string]interface{}); ok {
		if store, ok := primaries[constants.StoreField].(map[string]interface{}); ok {
			if sizeInBytes, ok := store["size_in_bytes"].(float64); ok {
				indexSize = int64(sizeInBytes)
			}
		}
		if docs, ok := primaries[constants.DocsField].(map[string]interface{}); ok {
			if count, ok := docs[constants.CountField].(float64); ok {
				docCount = int64(count)
			}
		}
	}

	return indexSize, docCount
}

// PrimaryStoreBytesAndDocCountFromIndexStats sums primaries store size and doc count across indices
// in an Indices.Stats response (supports a single index or an alias that resolves to one or more indices).
func PrimaryStoreBytesAndDocCountFromIndexStats(statsData map[string]interface{}) (sizeBytes int64, docCount int64) {
	if statsData == nil {
		return 0, 0
	}
	indices, ok := statsData[constants.IndicesField].(map[string]interface{})
	if !ok {
		return 0, 0
	}
	for _, raw := range indices {
		indexData, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		primaries, ok := indexData["primaries"].(map[string]interface{})
		if !ok {
			continue
		}
		if store, ok := primaries[constants.StoreField].(map[string]interface{}); ok {
			if sizeInBytes, ok := store["size_in_bytes"].(float64); ok {
				sizeBytes += int64(sizeInBytes)
			}
		}
		if docs, ok := primaries[constants.DocsField].(map[string]interface{}); ok {
			if count, ok := docs[constants.CountField].(float64); ok {
				docCount += int64(count)
			}
		}
	}
	return sizeBytes, docCount
}
