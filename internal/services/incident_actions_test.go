package services

import "testing"

func TestValidateIncidentSetting(t *testing.T) {
	if v, err := ValidateIncidentSetting(SettingNumberOfReplicas, "0"); err != nil || v != 0 {
		t.Fatalf("got %v, %v", v, err)
	}
	if _, err := ValidateIncidentSetting(SettingNumberOfReplicas, "99"); err == nil {
		t.Fatal("expected error for replicas > 10")
	}
	if v, err := ValidateIncidentSetting(SettingRefreshInterval, "-1"); err != nil || v != "-1" {
		t.Fatalf("got %v, %v", v, err)
	}
	if _, err := ValidateIncidentSetting("index.blocks.write", "true"); err == nil {
		t.Fatal("expected error for removed blocks.write setting")
	}
	if _, err := ValidateIncidentSetting("index.unknown", "1"); err == nil {
		t.Fatal("expected error for unsupported setting")
	}
}
