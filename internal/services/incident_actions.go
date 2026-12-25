package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/interfaces"
)

const (
	SettingNumberOfReplicas = "index.number_of_replicas"
	SettingRefreshInterval  = "index.refresh_interval"
	maxIncidentReplicas     = 10
)

type IncidentSettings struct {
	Index            string `json:"index"`
	NumberOfReplicas string `json:"number_of_replicas"`
	RefreshInterval  string `json:"refresh_interval"`
}

func GetIncidentSettings(ctx context.Context, client interfaces.ElasticClient, indexName string) (*IncidentSettings, error) {
	rows, err := NewIndexService(client).GetIndexSettings(ctx, indexName)
	if err != nil {
		return nil, err
	}
	out := &IncidentSettings{
		Index:            indexName,
		NumberOfReplicas: "1",
		RefreshInterval:  "1s",
	}
	for _, r := range rows {
		switch r.Key {
		case SettingNumberOfReplicas:
			out.NumberOfReplicas = r.Value
		case SettingRefreshInterval:
			out.RefreshInterval = r.Value
		}
	}
	return out, nil
}

func ValidateIncidentSetting(key, value string) (any, error) {
	trimmed := strings.TrimSpace(value)
	switch key {
	case SettingNumberOfReplicas:
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 || n > maxIncidentReplicas {
			return nil, fmt.Errorf("number_of_replicas must be an integer between 0 and %d", maxIncidentReplicas)
		}
		return n, nil
	case SettingRefreshInterval:
		if trimmed == "" || len(trimmed) > 16 || strings.ContainsAny(trimmed, " \t\n\r\"'\\") {
			return nil, fmt.Errorf("invalid refresh_interval value")
		}
		return trimmed, nil
	default:
		return nil, fmt.Errorf("unsupported incident setting %q", key)
	}
}

func ApplyIncidentSetting(ctx context.Context, client interfaces.ElasticClient, indexName, key, value string) (map[string]any, error) {
	typed, err := ValidateIncidentSetting(key, value)
	if err != nil {
		return nil, err
	}
	es := client.GetClient()
	if es == nil {
		return nil, fmt.Errorf("elasticsearch client unavailable")
	}
	payload := map[string]any{key: typed}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	res, err := es.Indices.PutSettings(
		bytes.NewReader(body),
		es.Indices.PutSettings.WithContext(ctx),
		es.Indices.PutSettings.WithIndex(indexName),
	)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	respBytes, _ := io.ReadAll(res.Body)
	if res.IsError() {
		return nil, fmt.Errorf("settings update failed (%d): %s", res.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out map[string]any
	if len(respBytes) > 0 {
		_ = json.Unmarshal(respBytes, &out)
	}
	if out == nil {
		out = map[string]any{"acknowledged": true}
	}
	return out, nil
}
