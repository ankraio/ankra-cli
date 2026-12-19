package cmd

import (
	"net/http"
	"strings"
	"testing"
)

const (
	addonFixPolicyPath     = "/api/v1/org/security/addon-autofix-policy"
	addonFixSettingFixture = `{"production_level": "together", "non_production_level": "together",
        "maintenance_window": {"days": ["sat", "sun"], "start_hour_utc": 2, "duration_hours": 4},
        "severity_floor": "high", "production_rehearsal_hours": 24, "max_upgrades_per_cluster_per_day": 2,
        "is_default": false, "updated_at": "2026-12-19T10:00:00Z", "updated_by": "Ada",
        "defaults": {"production_level": "together", "non_production_level": "together", "maintenance_window": null,
            "severity_floor": "high", "production_rehearsal_hours": 24, "max_upgrades_per_cluster_per_day": 2},
        "effective": {"production": {"level": "together", "rule": "organisation_class_level"},
            "non_production": {"level": "together", "rule": "organisation_class_level"}}}`
	addonFixClusterFixture = `{"cluster_id": "` + testClusterID + `", "override": null,
        "effective": {"level": "ankra_runs_it", "rule": "organisation_class_level", "class": "non_production",
            "purpose": "confirmed_non_production", "class_level": "ankra_runs_it", "cluster_override": null,
            "is_override_clamped": false}, "holds": []}`
)

func TestSecurityAddonFixesGetSaysEachColumnAndTheLimits(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixPolicyPath: addonFixSettingFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodGet || request.path != addonFixPolicyPath || request.query != "" {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{
		"Production clusters:     together", "Non-production clusters: together",
		"not confirmed as non-production reads the production column",
		"sat, sun from 02:00 UTC for 4 hours", "Severity floor:          high", "24 hours", "2 automatic upgrades per cluster",
		"by Ada",
	})
}

func TestSecurityAddonFixesSetChangesOnlyTheNamedFields(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PUT " + addonFixPolicyPath: addonFixSettingFixture})
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--max-upgrades-per-day", "1"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := recorder.last(t)
	window, _ := request.body["maintenance_window"].(map[string]any)
	if request.method != http.MethodPut || request.body["max_upgrades_per_cluster_per_day"] != 1.0 ||
		request.body["production_level"] != "together" || request.body["non_production_level"] != "together" ||
		window["start_hour_utc"] != 2.0 || request.body["production_rehearsal_hours"] != 24.0 {
		t.Fatalf("the PUT = %+v; want the stored setting with only the cap changed", request.body)
	}
}

func TestSecurityAddonFixesSetClearsTheWindowAsNull(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PUT " + addonFixPolicyPath: addonFixSettingFixture})
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set", "--clear-window"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := recorder.last(t)
	if window, isPresent := request.body["maintenance_window"]; !isPresent || window != nil {
		t.Fatalf("the PUT = %+v; want maintenance_window null", request.body)
	}
}

func TestSecurityAddonFixesRaisingAColumnNeedsConfirmation(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PUT " + addonFixPolicyPath: addonFixSettingFixture})
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it", "--yes")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--reason") {
		t.Fatalf("a raise without --reason must exit %d naming --reason, got %v (exit %d)", exitUsage, runError,
			exitCodeFor(runError))
	}
	_, _, runError = runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it", "--reason", "Staging may patch itself")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") {
		t.Fatalf("raising without a terminal or --yes must exit %d naming --yes, got %v (exit %d)", exitUsage, runError,
			exitCodeFor(runError))
	}
	for _, request := range recorder.seen() {
		if request.method == http.MethodPut {
			t.Fatal("a raise nobody confirmed was sent")
		}
	}
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it", "--reason", "Staging may patch itself", "--yes"); runError != nil {
		t.Fatalf("a confirmed raise failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodPut || request.body["non_production_level"] != "ankra_runs_it" ||
		request.body["reason"] != "Staging may patch itself" {
		t.Fatalf("the confirmed raise = %+v", request)
	}
}

func TestSecurityAddonFixesSetRefusesBadFlagsBeforeSending(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixPolicyPath: addonFixSettingFixture})
	for _, arguments := range [][]string{
		{"security", "addon-fixes", "set"},
		{"security", "addon-fixes", "set", "--production-level", "always"},
		{"security", "addon-fixes", "set", "--window-days", "sat"},
		{"security", "addon-fixes", "set", "--clear-window", "--window-days", "sat", "--window-start-hour", "2", "--window-hours", "4"},
		{"security", "addon-fixes", "cluster", "clear", "--cluster", testClusterID},
		{"security", "addon-fixes", "holds", "remove", "hold-1"},
		{"security", "addon-fixes", "trial", "--days", "40"},
	} {
		_, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%v: error = %v (exit %d), want a usage error", arguments, runError, exitCodeFor(runError))
		}
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("a refused command sent %d requests: %+v", len(requests), requests)
	}
}

func TestSecurityAddonFixesRemovalsSendTheirReason(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"DELETE " + addonFixPolicyPath + "/clusters/" + testClusterID: addonFixClusterFixture,
		"DELETE " + addonFixPolicyPath + "/holds/hold-1":              `{"id": "hold-1", "cluster_id": null, "chart_name": "cert-manager"}`,
	})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "clear",
		"--cluster", testClusterID, "--reason", "Back to the column")
	if runError != nil {
		t.Fatalf("clear failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodDelete || request.body["reason"] != "Back to the column" {
		t.Fatalf("the override removal = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"Override:  none", "Ankra upgrades add-ons on its own", "No chart is held."})
	stdout, _, runError = runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "remove", "hold-1",
		"--reason", "Let it be patched")
	if runError != nil {
		t.Fatalf("remove failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodDelete || request.body["reason"] != "Let it be patched" {
		t.Fatalf("the hold removal = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"The hold on chart cert-manager across the organisation is removed."})
}

func TestSecurityAddonFixesClusterSetAsksForTheReasonTheRaiseNeeds(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"PUT " + addonFixPolicyPath + "/clusters/" + testClusterID: `{"detail": "Say in one line why", "error_code": "ADDON_AUTOFIX_REASON_REQUIRED"}`,
	})
	recorder.statuses["PUT "+addonFixPolicyPath+"/clusters/"+testClusterID] = http.StatusUnprocessableEntity
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "set", "ankra_runs_it",
		"--cluster", testClusterID)
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--reason") {
		t.Fatalf("a refusal for want of a reason must exit %d naming --reason, got %v (exit %d)", exitUsage, runError,
			exitCodeFor(runError))
	}
}

func TestSecurityAddonFixesTrialSaysWhatTheLaneWouldHaveDone(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET /api/v1/org/security/addon-autofix-shadow": `{
        "from_day": "2026-12-13", "to_day": "2026-12-19", "cluster_id": null, "recording_since": "2026-12-14",
        "last_judged_at": "2026-12-19T09:50:00Z", "trial_cluster_ids": ["` + testClusterID + `"],
        "would_upgrade": [{"day": "2026-12-19", "cluster_name": "staging", "addon_name": "traefik",
            "to_chart_version": "39.0.1", "reason": "Every check was clear."}], "would_upgrade_is_capped": false,
        "would_wait": [], "would_wait_is_capped": false}`})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "trial", "--days", "7")
	if runError != nil {
		t.Fatalf("trial failed: %v", runError)
	}
	if request := recorder.last(t); request.query != "days=7" {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"2026-12-13 to 2026-12-19 (a trial: nothing was changed)",
		"Would have upgraded: 1", "traefik", "39.0.1", "Every check was clear.", "Would have waited: 0"})
	if strings.Contains(stdout, "judges none") {
		t.Fatalf("a trial with a judged cluster said it judges none:\n%s", stdout)
	}
}
