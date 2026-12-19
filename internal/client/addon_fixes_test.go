package client

import (
	"net/http"
	"testing"
)

const addonFixSettingFixture = `{"production_level": "together", "non_production_level": "ankra_runs_it",
    "maintenance_window": null, "severity_floor": "high", "production_rehearsal_hours": 24,
    "max_upgrades_per_cluster_per_day": 2, "is_default": false, "updated_at": "2026-12-19T10:00:00Z",
    "updated_by": "Ada", "defaults": {"production_level": "together", "non_production_level": "together",
    "maintenance_window": null, "severity_floor": "high", "production_rehearsal_hours": 24,
    "max_upgrades_per_cluster_per_day": 2},
    "effective": {"production": {"level": "together", "rule": "organisation_class_level"},
                  "non_production": {"level": "ankra_runs_it", "rule": "organisation_class_level"}}}`

func TestGetAddonFixSettingDecodesTheSettingAndSendsNoScope(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, addonFixSettingFixture, &recorded)
	apiClient.SetSecurityProjectScope(CostProjectScopeAll)
	setting, requestError := apiClient.GetAddonFixSetting()
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodGet || recorded.path != "/api/v1/org/security/addon-autofix-policy" || recorded.query != "" {
		t.Fatalf("request = %+v", recorded)
	}
	if setting.NonProductionLevel != AddonFixLevelAnkraRunsIt || setting.MaintenanceWindow != nil ||
		setting.Effective.NonProduction.Level != AddonFixLevelAnkraRunsIt || setting.Defaults.NonProductionLevel != AddonFixLevelTogether {
		t.Fatalf("setting = %+v", setting)
	}
}

func TestUpdateAddonFixSettingSendsTheWholeSettingWithANullWindow(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, addonFixSettingFixture, &recorded)
	if _, requestError := apiClient.UpdateAddonFixSetting(AddonFixPolicy{ProductionLevel: "together",
		NonProductionLevel: "ankra_runs_it", SeverityFloor: "high", ProductionRehearsalHours: 24,
		MaxUpgradesPerClusterPerDay: 2}, ""); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	window, hasWindow := recorded.body["maintenance_window"]
	if recorded.method != http.MethodPut || !hasWindow || window != nil || len(recorded.body) != 6 {
		t.Fatalf("request = %+v; want a PUT of all six fields with the window as null and no reason", recorded)
	}
	if _, requestError := apiClient.UpdateAddonFixSetting(AddonFixPolicy{}, "Staging may patch itself"); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.body["reason"] != "Staging may patch itself" {
		t.Fatalf("request = %+v; want the reason in the body", recorded)
	}
}

func TestAddonFixRemovalsCarryTheReasonInTheBody(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"cluster_id": "c1", "override": null,
        "effective": {"level": "together"}, "holds": []}`, &recorded)
	if _, requestError := apiClient.RemoveAddonFixClusterOverride("c1", "Back to the column"); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodDelete || recorded.path != "/api/v1/org/security/addon-autofix-policy/clusters/c1" ||
		recorded.body["reason"] != "Back to the column" {
		t.Fatalf("override removal = %+v", recorded)
	}
	apiClient = newTerminalRecordingTestServer(t, http.StatusOK, `{"id": "h1", "chart_name": "cert-manager"}`, &recorded)
	if _, requestError := apiClient.RemoveAddonFixHold("h1", "Let it be patched"); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodDelete || recorded.path != "/api/v1/org/security/addon-autofix-policy/holds/h1" ||
		recorded.body["reason"] != "Let it be patched" {
		t.Fatalf("hold removal = %+v", recorded)
	}
}

func TestGetAddonFixTrialSendsTheWindowAndFillsEmptyLists(t *testing.T) {
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, `{"from_day": "2026-12-13", "to_day": "2026-12-19",
        "cluster_id": null, "recording_since": null, "last_judged_at": null}`, &recorded)
	trial, requestError := apiClient.GetAddonFixTrial(AddonFixTrialOptions{Day: "2026-12-19", Days: 7, ClusterID: "c1"})
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.path != "/api/v1/org/security/addon-autofix-shadow" || recorded.query != "cluster_id=c1&day=2026-12-19&days=7" {
		t.Fatalf("request = %+v", recorded)
	}
	if trial.WouldUpgrade == nil || trial.WouldWait == nil || trial.TrialClusterIDs == nil {
		t.Fatalf("trial = %+v; want empty lists, not nil", trial)
	}
}
