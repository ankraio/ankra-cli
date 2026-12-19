package client

import (
	"encoding/json"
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
                  "non_production": {"level": "ankra_runs_it", "rule": "organisation_class_level"}},
    "added_later": {"kept": true}}`

// requireRawDocument fails unless value kept the response body it was
// decoded from, members the struct does not declare included.
func requireRawDocument(t *testing.T, value interface{ ResponseDocument() RawDocument }, body string) {
	t.Helper()
	var kept, sent any
	if decodeError := json.Unmarshal(value.ResponseDocument().RawJSON(), &kept); decodeError != nil {
		t.Fatalf("no response document was kept: %v", decodeError)
	}
	_ = json.Unmarshal([]byte(body), &sent)
	keptJSON, _ := json.Marshal(kept)
	sentJSON, _ := json.Marshal(sent)
	if string(keptJSON) != string(sentJSON) {
		t.Fatalf("kept document = %s, want %s", keptJSON, sentJSON)
	}
}

func TestGetAddonFixSettingDecodesTheSettingKeepsTheDocumentAndSendsNoScope(t *testing.T) {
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
	requireRawDocument(t, setting, addonFixSettingFixture)
}

func TestPatchAddonFixSettingSendsOnlyTheNamedFields(t *testing.T) {
	upgrades := 1
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, addonFixSettingFixture, &recorded)
	saved, requestError := apiClient.PatchAddonFixSetting(AddonFixSettingPatch{MaxUpgradesPerClusterPerDay: &upgrades})
	if requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodPatch || recorded.path != "/api/v1/org/security/addon-autofix-policy" ||
		len(recorded.body) != 1 || recorded.body["max_upgrades_per_cluster_per_day"] != 1.0 {
		t.Fatalf("request = %+v; want a PATCH of the cap alone", recorded)
	}
	requireRawDocument(t, saved, addonFixSettingFixture)

	level := AddonFixLevelAnkraRunsIt
	recorded = terminalRecordingRequest{}
	if _, requestError := apiClient.PatchAddonFixSetting(AddonFixSettingPatch{NonProductionLevel: &level,
		ClearMaintenanceWindow: true, Reason: " Staging may patch itself "}); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	window, hasWindow := recorded.body["maintenance_window"]
	if len(recorded.body) != 3 || recorded.body["non_production_level"] != AddonFixLevelAnkraRunsIt || !hasWindow ||
		window != nil || recorded.body["reason"] != "Staging may patch itself" {
		t.Fatalf("request = %+v; want the level, the window as null and the reason, nothing else", recorded)
	}

	recorded = terminalRecordingRequest{}
	if _, requestError := apiClient.PatchAddonFixSetting(AddonFixSettingPatch{MaintenanceWindow: &AddonFixMaintenanceWindow{
		Days: []string{"sat"}, StartHourUTC: 2, DurationHours: 4}}); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if sent, isObject := recorded.body["maintenance_window"].(map[string]any); !isObject || len(recorded.body) != 1 ||
		sent["start_hour_utc"] != 2.0 || sent["duration_hours"] != 4.0 {
		t.Fatalf("request = %+v; want the window alone", recorded)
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
	recorded = terminalRecordingRequest{}
	apiClient = newTerminalRecordingTestServer(t, http.StatusOK, `{"id": "h1", "chart_name": "cert-manager"}`, &recorded)
	if _, requestError := apiClient.RemoveAddonFixHold("h1", "Let it be patched"); requestError != nil {
		t.Fatalf("unexpected error: %v", requestError)
	}
	if recorded.method != http.MethodDelete || recorded.path != "/api/v1/org/security/addon-autofix-policy/holds/h1" ||
		recorded.body["reason"] != "Let it be patched" {
		t.Fatalf("hold removal = %+v", recorded)
	}
}

func TestCreateAddonFixHoldTellsANewHoldFromOneAlreadyThere(t *testing.T) {
	const hold = `{"id": "h1", "cluster_id": null, "chart_name": "cert-manager", "reason": null,
        "created_at": "2026-12-19T10:00:00Z", "created_by": "Ada"}`
	for _, test := range []struct {
		status    int
		isCreated bool
	}{{http.StatusCreated, true}, {http.StatusOK, false}} {
		var recorded terminalRecordingRequest
		apiClient := newTerminalRecordingTestServer(t, test.status, hold, &recorded)
		result, requestError := apiClient.CreateAddonFixHold(AddonFixHoldCreate{ChartName: "cert-manager", Reason: "We pin it"})
		if requestError != nil {
			t.Fatalf("status %d: unexpected error: %v", test.status, requestError)
		}
		if recorded.method != http.MethodPost || recorded.path != "/api/v1/org/security/addon-autofix-policy/holds" ||
			recorded.body["chart_name"] != "cert-manager" || recorded.body["reason"] != "We pin it" {
			t.Fatalf("request = %+v", recorded)
		}
		if result.IsCreated != test.isCreated || result.ID != "h1" {
			t.Fatalf("status %d: result = %+v, want IsCreated %v", test.status, result, test.isCreated)
		}
		requireRawDocument(t, result, hold)
	}
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusForbidden,
		`{"detail": "permission_denied", "permission": "security.manage", "scope_type": "organisation"}`, &recorded)
	if _, requestError := apiClient.CreateAddonFixHold(AddonFixHoldCreate{ChartName: "cert-manager"}); requestError == nil {
		t.Fatal("a refused hold answered no error")
	}
}

func TestGetAddonFixTrialSendsTheWindowKeepsTheDocumentAndFillsEmptyLists(t *testing.T) {
	const trialFixture = `{"from_day": "2026-12-13", "to_day": "2026-12-19",
        "cluster_id": null, "recording_since": null, "last_judged_at": null}`
	var recorded terminalRecordingRequest
	apiClient := newTerminalRecordingTestServer(t, http.StatusOK, trialFixture, &recorded)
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
	requireRawDocument(t, trial, trialFixture)
}
