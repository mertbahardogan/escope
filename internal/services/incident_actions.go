package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/interfaces"
)

const (
	SettingNumberOfReplicas = "index.number_of_replicas"
	SettingRefreshInterval  = "index.refresh_interval"
	maxIncidentReplicas     = 10
)

type IncidentIndexSettings struct {
	Index            string `json:"index"`
	NumberOfReplicas string `json:"number_of_replicas"`
	RefreshInterval  string `json:"refresh_interval"`
}

type IncidentSettings struct {
	Index            string                  `json:"index"`
	IsAlias          bool                    `json:"is_alias"`
	NumberOfReplicas string                  `json:"number_of_replicas"`
	RefreshInterval  string                  `json:"refresh_interval"`
	BackingIndices   []IncidentIndexSettings `json:"backing_indices"`
}

type IncidentApplyResult struct {
	Acknowledged bool              `json:"acknowledged"`
	Outcome      string            `json:"outcome"`
	Message      string            `json:"message,omitempty"`
	Settings     *IncidentSettings `json:"settings,omitempty"`
}

func GetIncidentSettings(ctx context.Context, client interfaces.ElasticClient, indexName string) (*IncidentSettings, error) {
	rows, err := NewIndexService(client).GetIndexSettings(ctx, indexName)
	if err != nil {
		return nil, err
	}
	byIndex := make(map[string]*IncidentIndexSettings)
	for _, r := range rows {
		src := strings.TrimSpace(r.SourceIndex)
		if src == "" {
			src = indexName
		}
		entry, ok := byIndex[src]
		if !ok {
			entry = &IncidentIndexSettings{
				Index:            src,
				NumberOfReplicas: "1",
				RefreshInterval:  "1s",
			}
			byIndex[src] = entry
		}
		switch r.Key {
		case SettingNumberOfReplicas:
			entry.NumberOfReplicas = r.Value
		case SettingRefreshInterval:
			entry.RefreshInterval = r.Value
		}
	}
	if len(byIndex) == 0 {
		byIndex[indexName] = &IncidentIndexSettings{
			Index:            indexName,
			NumberOfReplicas: "1",
			RefreshInterval:  "1s",
		}
	}
	names := make([]string, 0, len(byIndex))
	for name := range byIndex {
		names = append(names, name)
	}
	sort.Strings(names)
	backing := make([]IncidentIndexSettings, 0, len(names))
	for _, name := range names {
		backing = append(backing, *byIndex[name])
	}
	first := backing[0]
	return &IncidentSettings{
		Index:            indexName,
		IsAlias:          len(backing) > 1 || first.Index != indexName,
		NumberOfReplicas: first.NumberOfReplicas,
		RefreshInterval:  first.RefreshInterval,
		BackingIndices:   backing,
	}, nil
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

func sameIndexSet(resolved []IncidentIndexSettings, expected []string) bool {
	if len(expected) == 0 {
		return true
	}
	got := make([]string, 0, len(resolved))
	for _, b := range resolved {
		got = append(got, b.Index)
	}
	want := make([]string, len(expected))
	copy(want, expected)
	sort.Strings(got)
	sort.Strings(want)
	return slices.Equal(got, want)
}

func ApplyIncidentSetting(ctx context.Context, client interfaces.ElasticClient, indexName, key, value string, expectedIndices []string) (*IncidentApplyResult, error) {
	typed, err := ValidateIncidentSetting(key, value)
	if err != nil {
		return nil, err
	}
	current, err := GetIncidentSettings(ctx, client, indexName)
	if err != nil {
		return nil, fmt.Errorf("could not verify target indices before update: %w", err)
	}
	if !sameIndexSet(current.BackingIndices, expectedIndices) {
		return nil, fmt.Errorf("target backing indices changed since preview; reload current settings and confirm again")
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
	respBytes, readErr := io.ReadAll(res.Body)
	if readErr != nil {
		refreshed, _ := GetIncidentSettings(ctx, client, indexName)
		return &IncidentApplyResult{
			Acknowledged: false,
			Outcome:      "uncertain",
			Message:      "response body could not be read; verify current settings",
			Settings:     refreshed,
		}, nil
	}
	if res.IsError() {
		return nil, fmt.Errorf("settings update failed (%d): %s", res.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	trimmed := strings.TrimSpace(string(respBytes))
	if trimmed == "" {
		refreshed, _ := GetIncidentSettings(ctx, client, indexName)
		return &IncidentApplyResult{
			Acknowledged: false,
			Outcome:      "uncertain",
			Message:      "empty response body; acknowledgment missing",
			Settings:     refreshed,
		}, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		refreshed, _ := GetIncidentSettings(ctx, client, indexName)
		return &IncidentApplyResult{
			Acknowledged: false,
			Outcome:      "uncertain",
			Message:      "malformed JSON response; acknowledgment missing",
			Settings:     refreshed,
		}, nil
	}
	ack, hasAck := parsed["acknowledged"].(bool)
	refreshed, _ := GetIncidentSettings(ctx, client, indexName)
	if !hasAck {
		return &IncidentApplyResult{
			Acknowledged: false,
			Outcome:      "uncertain",
			Message:      "acknowledged field missing from response",
			Settings:     refreshed,
		}, nil
	}
	if !ack {
		return &IncidentApplyResult{
			Acknowledged: false,
			Outcome:      "not_acknowledged",
			Message:      "Elasticsearch returned acknowledged: false",
			Settings:     refreshed,
		}, nil
	}
	return &IncidentApplyResult{
		Acknowledged: true,
		Outcome:      "acknowledged",
		Settings:     refreshed,
	}, nil
}
