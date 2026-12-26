package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	addonFixPolicyPath     = "/api/v1/org/security/addon-autofix-policy"
	addonFixClusterPath    = addonFixPolicyPath + "/clusters/" + testClusterID
	addonFixHoldsPath      = addonFixPolicyPath + "/holds"
	addonFixHoldID         = "6f1c2f9e-0b7a-4d3e-9c1a-2b3c4d5e6f70"
	addonFixTrialPath      = "/api/v1/org/security/addon-autofix-shadow"
	addonFixSettingFixture = `{"production_level": "together", "non_production_level": "together",
        "maintenance_window": {"days": ["sat", "sun"], "start_hour_utc": 2, "duration_hours": 4},
        "severity_floor": "high", "production_rehearsal_hours": 24, "max_upgrades_per_cluster_per_day": 2,
        "is_default": false, "updated_at": "2026-12-19T10:00:00Z", "updated_by": "Ada",
        "defaults": {"production_level": "together", "non_production_level": "together", "maintenance_window": null,
            "severity_floor": "high", "production_rehearsal_hours": 24, "max_upgrades_per_cluster_per_day": 2},
        "effective": {"production": {"level": "together", "rule": "organisation_class_level"},
            "non_production": {"level": "together", "rule": "organisation_class_level"}},
        "added_later": "kept"}`
	// addonFixClusterFixture is a cluster with no override on a column that
	// gives ankra_runs_it: what a removal leaves.
	addonFixClusterFixture = `{"cluster_id": "` + testClusterID + `", "override": null,
        "effective": {"level": "ankra_runs_it", "rule": "organisation_class_level", "class": "non_production",
            "purpose": "confirmed_non_production", "class_level": "ankra_runs_it", "cluster_override": null,
            "is_override_clamped": false}, "holds": [], "added_later": "kept"}`
	// addonFixStricterClusterFixture is the same cluster held at together by
	// its own override, under that ankra_runs_it column.
	addonFixStricterClusterFixture = `{"cluster_id": "` + testClusterID + `",
        "override": {"level": "together", "updated_at": "2026-12-18T10:00:00Z", "updated_by": "Ada"},
        "effective": {"level": "together", "rule": "cluster_override", "class": "non_production",
            "purpose": "confirmed_non_production", "class_level": "ankra_runs_it", "cluster_override": "together",
            "is_override_clamped": false},
        "holds": [{"id": "` + addonFixHoldID + `", "cluster_id": null, "chart_name": "cert-manager",
            "reason": "We pin it", "created_at": "2026-12-18T09:00:00Z", "created_by": "Ada"}],
        "added_later": "kept"}`
	addonFixHoldFixture = `{"id": "` + addonFixHoldID + `", "cluster_id": null, "chart_name": "cert-manager",
        "reason": "We pin it", "created_at": "2026-12-18T09:00:00Z", "created_by": "Ada", "added_later": "kept"}`
	addonFixHoldsFixture  = `{"holds": [` + addonFixHoldFixture + `], "added_later": "kept"}`
	addonFixReasonRefusal = `{"detail": "Say in one line why", "error_code": "ADDON_AUTOFIX_REASON_REQUIRED"}`
)

// addonFixPromptsInteractive makes the prompts see a terminal (or none).
func addonFixPromptsInteractive(t *testing.T, isInteractive bool) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return isInteractive }
	t.Cleanup(func() { promptIsInteractive = previous })
}

// requireNoClaimThatAnkraUpgradesToday fails when output says Ankra
// upgrades add-ons on its own now: at ankra_runs_it the clusters are in a
// trial that records what Ankra would have done and changes nothing, so the
// CLI may say what the level lets Ankra do once automatic upgrades start,
// never that it does it today.
func requireNoClaimThatAnkraUpgradesToday(t *testing.T, output string) {
	t.Helper()
	for _, claim := range []string{"Ankra upgrades", "Ankra then upgrades", "After this, Ankra"} {
		if strings.Contains(output, claim) {
			t.Fatalf("the output says %q, but Ankra upgrades no add-on on its own yet:\n%s", claim, output)
		}
	}
}

func TestSecurityAddonFixesSaysAnkraRunsItIsATrialToday(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixPolicyPath: strings.Replace(
		addonFixSettingFixture, `"non_production_level": "together"`, `"non_production_level": "ankra_runs_it"`, 1)})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "get")
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Non-production clusters: ankra_runs_it - Ankra is to upgrade add-ons on its own; " +
		"today it records what it would have done and changes nothing"})
	requireNoClaimThatAnkraUpgradesToday(t, stdout)
	if len(recorder.seen()) != 1 {
		t.Fatalf("get sent %d requests", len(recorder.seen()))
	}
	for _, path := range [][]string{{"security", "addon-fixes"}, {"security", "addon-fixes", "set"},
		{"security", "addon-fixes", "cluster", "set"}, {"security", "addon-fixes", "cluster", "clear"},
		{"security", "addon-fixes", "holds", "remove"}} {
		command, _, findError := rootCmd.Find(path)
		if findError != nil {
			t.Fatalf("%q: %v", path, findError)
		}
		help := strings.Join(strings.Fields(command.Long), " ")
		requireNoClaimThatAnkraUpgradesToday(t, help)
		if !strings.Contains(help, "changes nothing") {
			t.Errorf("%q --help does not say ankra_runs_it changes nothing today:\n%s", path, help)
		}
	}
}

// requireNoWrite fails when any request but a GET was sent.
func requireNoWrite(t *testing.T, recorder *organisationParityServer, what string) {
	t.Helper()
	for _, request := range recorder.seen() {
		if request.method != http.MethodGet {
			t.Fatalf("%s sent %s %s", what, request.method, request.path)
		}
	}
}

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

func TestSecurityAddonFixesSetPatchesOnlyTheNamedFields(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PATCH " + addonFixPolicyPath: addonFixSettingFixture})
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--max-upgrades-per-day", "1"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := recorder.last(t)
	if request.method != http.MethodPatch || len(request.body) != 1 || request.body["max_upgrades_per_cluster_per_day"] != 1.0 {
		t.Fatalf("the write = %s %s; want a PATCH of the cap alone, so a field changed since the read is not written back",
			request.method, request.raw)
	}
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--window-days", "Saturday,sun,SAT", "--window-start-hour", "0", "--window-hours", "12",
		"--rehearsal-hours", "720", "--severity-floor", "HIGH"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request = recorder.last(t)
	window, _ := request.body["maintenance_window"].(map[string]any)
	days, _ := json.Marshal(window["days"])
	if len(request.body) != 3 || string(days) != `["sat","sun"]` || window["start_hour_utc"] != 0.0 ||
		window["duration_hours"] != 12.0 || request.body["production_rehearsal_hours"] != 720.0 ||
		request.body["severity_floor"] != "high" {
		t.Fatalf("the PATCH = %s; want the window (days read as the platform reads them), the rehearsal and the floor", request.raw)
	}
}

func TestSecurityAddonFixesSetClearsTheWindowAsNull(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PATCH " + addonFixPolicyPath: addonFixSettingFixture})
	if _, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set", "--clear-window"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	request := recorder.last(t)
	if window, isPresent := request.body["maintenance_window"]; request.method != http.MethodPatch || !isPresent ||
		window != nil || len(request.body) != 1 {
		t.Fatalf("the write = %s %s; want a PATCH of maintenance_window null alone", request.method, request.raw)
	}
}

func TestSecurityAddonFixesRaisingAColumnNeedsAReasonAndConfirmation(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PATCH " + addonFixPolicyPath: addonFixSettingFixture})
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
	requireNoWrite(t, recorder, "a raise nobody confirmed")

	addonFixPromptsInteractive(t, true)
	_, stderr, runError := runOrganisationParityCommand(t, "n\n", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it", "--reason", "Staging may patch itself")
	if exitCodeFor(runError) != exitCancelled {
		t.Fatalf("a declined raise must exit %d, got %v (exit %d)", exitCancelled, runError, exitCodeFor(runError))
	}
	assertContainsAll(t, stderr, []string{"lets Ankra upgrade add-ons on its own (ankra_runs_it) on non-production clusters",
		"once automatic upgrades start; today it records what it would have done and changes nothing",
		"Let Ankra upgrade add-ons on its own? [y/N]"})
	requireNoClaimThatAnkraUpgradesToday(t, stderr)
	requireNoWrite(t, recorder, "a declined raise")

	if _, _, runError := runOrganisationParityCommand(t, "y\n", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it", "--reason", "Staging may patch itself"); runError != nil {
		t.Fatalf("a confirmed raise failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodPatch || len(request.body) != 2 ||
		request.body["non_production_level"] != "ankra_runs_it" || request.body["reason"] != "Staging may patch itself" {
		t.Fatalf("the confirmed raise = %s %s", request.method, request.raw)
	}
}

func TestSecurityAddonFixesSetSaysTheSettingChangedWhenAReasonComesBackUnasked(t *testing.T) {
	// The read says the column already lets Ankra run it, so the CLI asks
	// for no reason; someone lowered it before the write landed.
	alreadyRunning := strings.Replace(addonFixSettingFixture, `"non_production_level": "together"`,
		`"non_production_level": "ankra_runs_it"`, 1)
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: alreadyRunning, "PATCH " + addonFixPolicyPath: addonFixReasonRefusal})
	recorder.statuses["PATCH "+addonFixPolicyPath] = http.StatusUnprocessableEntity
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
		"--non-production-level", "ankra_runs_it")
	if runError == nil || exitCodeFor(runError) != exitError ||
		!strings.Contains(runError.Error(), "the setting changed since it was read") ||
		!strings.Contains(runError.Error(), "Run it again") || strings.Contains(runError.Error(), "with --reason") {
		t.Fatalf("an unasked-for reason refusal must say the setting changed (exit %d), got %v (exit %d)", exitError,
			runError, exitCodeFor(runError))
	}
}

func TestSecurityAddonFixesSetSaysAPlatformWithoutPatchDoesNotTakeIt(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "PATCH " + addonFixPolicyPath: ``})
	recorder.statuses["PATCH "+addonFixPolicyPath] = http.StatusMethodNotAllowed
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set", "--max-upgrades-per-day", "1")
	if runError == nil || exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "does not take") ||
		!strings.Contains(runError.Error(), "nothing was changed") {
		t.Fatalf("a platform without PATCH must say so (exit %d), got %v (exit %d)", exitError, runError, exitCodeFor(runError))
	}
}

func TestSecurityAddonFixesRefusesBadFlagsBeforeSending(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath: addonFixSettingFixture, "GET " + addonFixHoldsPath: addonFixHoldsFixture,
		"GET " + addonFixClusterPath: addonFixStricterClusterFixture})
	tooLong := strings.Repeat("x", 501)
	for _, arguments := range [][]string{
		{"security", "addon-fixes", "set"},
		{"security", "addon-fixes", "set", "--production-level", "always"},
		{"security", "addon-fixes", "set", "--window-days", "sat"},
		{"security", "addon-fixes", "set", "--clear-window", "--window-days", "sat", "--window-start-hour", "2", "--window-hours", "4"},
		{"security", "addon-fixes", "set", "--severity-floor", "medium"},
		{"security", "addon-fixes", "set", "--rehearsal-hours", "23"},
		{"security", "addon-fixes", "set", "--rehearsal-hours", "721"},
		{"security", "addon-fixes", "set", "--max-upgrades-per-day", "0"},
		{"security", "addon-fixes", "set", "--max-upgrades-per-day", "11"},
		{"security", "addon-fixes", "set", "--window-days", "funday", "--window-start-hour", "2", "--window-hours", "4"},
		{"security", "addon-fixes", "set", "--window-days", "satan", "--window-start-hour", "2", "--window-hours", "4"},
		{"security", "addon-fixes", "set", "--window-days", "mond", "--window-start-hour", "2", "--window-hours", "4"},
		{"security", "addon-fixes", "set", "--window-days", "sat", "--window-start-hour", "24", "--window-hours", "4"},
		{"security", "addon-fixes", "set", "--window-days", "sat", "--window-start-hour", "2", "--window-hours", "0"},
		{"security", "addon-fixes", "set", "--window-days", "sat", "--window-start-hour", "2", "--window-hours", "13"},
		{"security", "addon-fixes", "set", "--max-upgrades-per-day", "1", "--reason", "two\nlines"},
		{"security", "addon-fixes", "set", "--max-upgrades-per-day", "1", "--reason", tooLong},
		{"security", "addon-fixes", "cluster", "set", "together", "--cluster", testClusterID, "--reason", "a\u2028b"},
		{"security", "addon-fixes", "cluster", "clear", "--cluster", testClusterID},
		{"security", "addon-fixes", "cluster", "clear", "--cluster", testClusterID, "--reason", tooLong, "--yes"},
		{"security", "addon-fixes", "holds", "add", "cert-manager", "--reason", strings.Repeat("x", 1001)},
		{"security", "addon-fixes", "holds", "remove", addonFixHoldID},
		{"security", "addon-fixes", "holds", "remove", "hold-1", "--reason", "Let it be patched", "--yes"},
		{"security", "addon-fixes", "trial", "--days", "40"},
		{"security", "addon-fixes", "trial", "--day", "2026-13-01"},
		{"security", "addon-fixes", "trial", "--day", "yesterday"},
	} {
		_, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage {
			t.Errorf("%q: error = %v (exit %d), want a usage error", arguments, runError, exitCodeFor(runError))
		}
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("a refused command sent %d requests: %+v", len(requests), requests)
	}
}

func TestSecurityAddonFixesClusterClearNamesAMissingClusterFirst(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{})
	for _, arguments := range [][]string{
		{"security", "addon-fixes", "cluster", "clear", "--reason", "Back to the column"},
		{"security", "addon-fixes", "cluster", "clear"},
	} {
		_, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--cluster is required") {
			t.Fatalf("%q with no terminal must say --cluster is required first (exit %d), got %v (exit %d)", arguments,
				exitUsage, runError, exitCodeFor(runError))
		}
	}
	if requests := recorder.seen(); len(requests) != 0 {
		t.Fatalf("a refused clear sent %d requests", len(requests))
	}
}

func TestSecurityAddonFixesSetNamesTheProductionLevelFirstWhenBothAreWrong(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{})
	for range 20 {
		_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "set",
			"--non-production-level", "sometimes", "--production-level", "always")
		if runError == nil || !strings.Contains(runError.Error(), "--production-level") {
			t.Fatalf("two wrong levels must name --production-level first, every time, got %v", runError)
		}
	}
}

func TestSecurityAddonFixesHoldsRemoveOfANonIDPointsToTheList(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{})
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "remove", "cert-manager",
		"--reason", "Let it be patched")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "holds list") {
		t.Fatalf("a hold id that is not one must exit %d pointing to holds list, got %v", exitUsage, runError)
	}
}

func TestSecurityAddonFixesRemovalsConfirmAndSendTheirReason(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixClusterPath:                         addonFixStricterClusterFixture,
		"DELETE " + addonFixClusterPath:                      addonFixClusterFixture,
		"GET " + addonFixHoldsPath:                           addonFixHoldsFixture,
		"DELETE " + addonFixHoldsPath + "/" + addonFixHoldID: addonFixHoldFixture,
	})
	for _, arguments := range [][]string{
		{"security", "addon-fixes", "cluster", "clear", "--cluster", testClusterID, "--reason", "Back to the column"},
		{"security", "addon-fixes", "holds", "remove", addonFixHoldID, "--reason", "Let it be patched"},
	} {
		_, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") {
			t.Fatalf("%q with no terminal and no --yes must exit %d naming --yes, got %v (exit %d)", arguments, exitUsage,
				runError, exitCodeFor(runError))
		}
	}
	requireNoWrite(t, recorder, "a removal with no terminal and no --yes")

	addonFixPromptsInteractive(t, true)
	_, stderr, runError := runOrganisationParityCommand(t, "n\n", "security", "addon-fixes", "cluster", "clear",
		"--cluster", testClusterID, "--reason", "Back to the column")
	if exitCodeFor(runError) != exitCancelled {
		t.Fatalf("a declined clear must exit %d, got %v (exit %d)", exitCancelled, runError, exitCodeFor(runError))
	}
	assertContainsAll(t, stderr, []string{"removes the override of cluster " + testClusterID + " (together)",
		"non-production gives ankra_runs_it", "That lets Ankra upgrade this cluster's add-ons on its own",
		"once automatic upgrades start; today it records what it would have done and changes nothing", "Remove the override? [y/N]"})
	requireNoClaimThatAnkraUpgradesToday(t, stderr)
	_, stderr, runError = runOrganisationParityCommand(t, "n\n", "security", "addon-fixes", "holds", "remove",
		addonFixHoldID, "--reason", "Let it be patched")
	if exitCodeFor(runError) != exitCancelled {
		t.Fatalf("a declined hold removal must exit %d, got %v (exit %d)", exitCancelled, runError, exitCodeFor(runError))
	}
	assertContainsAll(t, stderr, []string{"removes the hold on chart cert-manager across the organisation",
		"Ankra may then upgrade it on its own", "once automatic upgrades start", "Remove the hold? [y/N]"})
	requireNoClaimThatAnkraUpgradesToday(t, stderr)
	requireNoWrite(t, recorder, "a declined removal")

	stdout, _, runError := runOrganisationParityCommand(t, "y\n", "security", "addon-fixes", "cluster", "clear",
		"--cluster", testClusterID, "--reason", "Back to the column")
	if runError != nil {
		t.Fatalf("clear failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodDelete || request.body["reason"] != "Back to the column" {
		t.Fatalf("the override removal = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"Override:  none",
		"ankra_runs_it - Ankra is to upgrade add-ons on its own; today it records what it would have done and changes nothing",
		"No chart is held."})
	requireNoClaimThatAnkraUpgradesToday(t, stdout)
	stdout, _, runError = runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "remove", addonFixHoldID,
		"--reason", "Let it be patched", "--yes")
	if runError != nil {
		t.Fatalf("remove failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodDelete || request.body["reason"] != "Let it be patched" {
		t.Fatalf("the hold removal = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"The hold on chart cert-manager across the organisation is removed."})
}

func TestSecurityAddonFixesHoldsRemoveOfAnUnknownHoldIsNotFound(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixHoldsPath: `{"holds": []}`})
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "remove", addonFixHoldID,
		"--reason", "Let it be patched", "--yes")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "holds list") {
		t.Fatalf("an unknown hold must exit %d pointing to holds list, got %v (exit %d)", exitNotFound, runError,
			exitCodeFor(runError))
	}
	requireNoWrite(t, recorder, "the removal of an unknown hold")
}

func TestSecurityAddonFixesClusterClearOfAClusterWithNoOverrideChangesNothing(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixClusterPath: addonFixClusterFixture})
	stdout, stderr, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "clear",
		"--cluster", testClusterID, "--reason", "Back to the column", "--yes")
	if runError != nil {
		t.Fatalf("clear failed: %v", runError)
	}
	requireNoWrite(t, recorder, "clearing a cluster with no override")
	assertContainsAll(t, stderr, []string{"has no override", "Nothing was changed."})
	assertContainsAll(t, stdout, []string{"Override:  none"})
}

func TestSecurityAddonFixesClusterSetToAnkraRunsItNeedsAReasonAndConfirmation(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixClusterPath: addonFixStricterClusterFixture, "PUT " + addonFixClusterPath: addonFixClusterFixture})
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "set", "ankra_runs_it",
		"--cluster", testClusterID, "--yes")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--reason") {
		t.Fatalf("a raise without --reason must exit %d naming --reason before it is sent, got %v (exit %d)", exitUsage,
			runError, exitCodeFor(runError))
	}
	_, _, runError = runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "set", "ankra_runs_it",
		"--cluster", testClusterID, "--reason", "Staging may patch itself")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") {
		t.Fatalf("a raise with no terminal and no --yes must exit %d naming --yes, got %v (exit %d)", exitUsage,
			runError, exitCodeFor(runError))
	}
	addonFixPromptsInteractive(t, true)
	_, stderr, runError := runOrganisationParityCommand(t, "n\n", "security", "addon-fixes", "cluster", "set",
		"ankra_runs_it", "--cluster", testClusterID, "--reason", "Staging may patch itself")
	if exitCodeFor(runError) != exitCancelled {
		t.Fatalf("a declined raise must exit %d, got %v (exit %d)", exitCancelled, runError, exitCodeFor(runError))
	}
	assertContainsAll(t, stderr, []string{"lets Ankra upgrade the add-ons of cluster " + testClusterID + " on its own",
		"once automatic upgrades start; today it records what it would have done and changes nothing",
		"Let Ankra upgrade this cluster's add-ons on its own? [y/N]"})
	requireNoClaimThatAnkraUpgradesToday(t, stderr)
	requireNoWrite(t, recorder, "an unconfirmed raise of a cluster")

	if _, _, runError := runOrganisationParityCommand(t, "y\n", "security", "addon-fixes", "cluster", "set",
		"ankra_runs_it", "--cluster", testClusterID, "--reason", "Staging may patch itself"); runError != nil {
		t.Fatalf("a confirmed raise failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodPut || request.body["level"] != "ankra_runs_it" ||
		request.body["reason"] != "Staging may patch itself" {
		t.Fatalf("the confirmed raise = %s %s", request.method, request.raw)
	}
}

func TestSecurityAddonFixesClusterSetSaysTheSettingChangedWhenAReasonComesBackUnasked(t *testing.T) {
	// The read says the column gives together, so ankra_runs_it is clamped
	// and needs no reason; someone raised the column before the write.
	clamped := strings.Replace(addonFixStricterClusterFixture, `"class_level": "ankra_runs_it"`, `"class_level": "together"`, 1)
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixClusterPath: clamped, "PUT " + addonFixClusterPath: addonFixReasonRefusal})
	recorder.statuses["PUT "+addonFixClusterPath] = http.StatusUnprocessableEntity
	_, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "set", "ankra_runs_it",
		"--cluster", testClusterID)
	if runError == nil || exitCodeFor(runError) != exitError ||
		!strings.Contains(runError.Error(), "the setting changed since it was read") || strings.Contains(runError.Error(), "with --reason") {
		t.Fatalf("an unasked-for reason refusal must say the setting changed (exit %d), got %v (exit %d)", exitError,
			runError, exitCodeFor(runError))
	}
	if request := recorder.last(t); request.method != http.MethodPut || request.body["level"] != "ankra_runs_it" {
		t.Fatalf("a clamped ankra_runs_it was not sent: %+v", request)
	}
}

func TestSecurityAddonFixesClusterGetSaysTheOverrideTheLevelAndTheHolds(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixClusterPath: addonFixStricterClusterFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "cluster", "get",
		"--cluster", testClusterID)
	if runError != nil {
		t.Fatalf("cluster get failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodGet || request.path != addonFixClusterPath {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"Cluster:   " + testClusterID, "Override:  together",
		"Its add-ons get: together - Ankra prepares the upgrade", "column non_production, which gives ankra_runs_it",
		"1 hold:", "cert-manager", "across the organisation", "We pin it", addonFixHoldID})
}

func TestSecurityAddonFixesHoldsListShowsEachHold(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixHoldsPath: addonFixHoldsFixture})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "list",
		"--cluster", testClusterID)
	if runError != nil {
		t.Fatalf("holds list failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodGet || request.query != "cluster_id="+testClusterID {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"1 hold:", "cert-manager", "across the organisation", "We pin it", addonFixHoldID})
}

func TestSecurityAddonFixesHoldsAddSaysWhetherTheHoldIsNew(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"POST " + addonFixHoldsPath: addonFixHoldFixture})
	recorder.statuses["POST "+addonFixHoldsPath] = http.StatusCreated
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "add", "cert-manager",
		"--reason", "We pin it", "--cluster", testClusterID)
	if runError != nil {
		t.Fatalf("holds add failed: %v", runError)
	}
	if request := recorder.last(t); request.method != http.MethodPost || request.body["chart_name"] != "cert-manager" ||
		request.body["reason"] != "We pin it" || request.body["cluster_id"] != testClusterID {
		t.Fatalf("the hold = %s %s", request.method, request.raw)
	}
	assertContainsAll(t, stdout, []string{"Chart cert-manager is held from automatic upgrades across the organisation (hold " +
		addonFixHoldID + ")."})

	recorder.statuses["POST "+addonFixHoldsPath] = http.StatusOK
	stdout, _, runError = runOrganisationParityCommand(t, "", "security", "addon-fixes", "holds", "add", "cert-manager")
	if runError != nil {
		t.Fatalf("holds add failed: %v", runError)
	}
	if strings.Contains(stdout, " is held") || !strings.Contains(stdout, "was already held") ||
		!strings.Contains(stdout, "nothing was changed") {
		t.Fatalf("a hold already there must say so, got:\n%s", stdout)
	}
}

// TestSecurityAddonFixesJSONPrintsThePlatformsAnswerAsItIs runs every
// command with -o json against answers carrying members the CLI does not
// declare: each must come out as sent.
func TestSecurityAddonFixesJSONPrintsThePlatformsAnswerAsItIs(t *testing.T) {
	trial := `{"from_day": "2026-12-19", "to_day": "2026-12-19", "cluster_id": null, "recording_since": "2026-12-14",
        "last_judged_at": "2026-12-19T09:50:00Z", "trial_cluster_ids": ["` + testClusterID + `"],
        "would_upgrade": [{"id": "r1", "day": "2026-12-19", "cluster_id": "` + testClusterID + `", "cluster_name": "staging",
            "cluster_class": "non_production", "addon_resource_id": "a1", "addon_name": "traefik", "chart_name": "traefik",
            "from_chart_version": "39.0.0", "to_chart_version": "39.0.1", "outcome": "would_upgrade",
            "reason_code": "all_clear", "reason": "Every check was clear.", "summary": "s", "waits_for": null,
            "runs_at": null, "clears": {"findings": 1, "critical": 0, "high": 1, "known_exploited": 0, "is_complete": true},
            "finding_ids": ["f1"], "first_recorded_at": "2026-12-18T09:50:00Z", "evaluated_at": "2026-12-19T09:50:00Z",
            "decided_at": "2026-12-19T09:50:00Z"}],
        "would_upgrade_is_capped": false, "would_wait": [], "would_wait_is_capped": false, "added_later": "kept"}`
	newOrganisationParityServer(t, map[string]string{
		"GET " + addonFixPolicyPath:                          addonFixSettingFixture,
		"PATCH " + addonFixPolicyPath:                        addonFixSettingFixture,
		"GET " + addonFixClusterPath:                         addonFixStricterClusterFixture,
		"PUT " + addonFixClusterPath:                         addonFixStricterClusterFixture,
		"DELETE " + addonFixClusterPath:                      addonFixClusterFixture,
		"GET " + addonFixHoldsPath:                           addonFixHoldsFixture,
		"POST " + addonFixHoldsPath:                          addonFixHoldFixture,
		"DELETE " + addonFixHoldsPath + "/" + addonFixHoldID: addonFixHoldFixture,
		"GET " + addonFixTrialPath:                           trial,
	})
	for _, test := range []struct {
		arguments []string
		answer    string
	}{
		{[]string{"get"}, addonFixSettingFixture},
		{[]string{"set", "--max-upgrades-per-day", "1"}, addonFixSettingFixture},
		{[]string{"cluster", "get", "--cluster", testClusterID}, addonFixStricterClusterFixture},
		{[]string{"cluster", "set", "you_run_it", "--cluster", testClusterID}, addonFixStricterClusterFixture},
		{[]string{"cluster", "clear", "--cluster", testClusterID, "--reason", "Back to the column", "--yes"}, addonFixClusterFixture},
		{[]string{"holds", "list"}, addonFixHoldsFixture},
		{[]string{"holds", "add", "cert-manager"}, addonFixHoldFixture},
		{[]string{"holds", "remove", addonFixHoldID, "--reason", "Let it be patched", "--yes"}, addonFixHoldFixture},
		{[]string{"trial"}, trial},
	} {
		arguments := append(append([]string{"security", "addon-fixes"}, test.arguments...), "-o", "json")
		stdout, _, runError := runOrganisationParityCommand(t, "", arguments...)
		if runError != nil {
			t.Errorf("%q failed: %v", test.arguments, runError)
			continue
		}
		var printed, answered any
		if decodeError := json.Unmarshal([]byte(stdout), &printed); decodeError != nil {
			t.Errorf("%q: stdout is not JSON: %v\n%s", test.arguments, decodeError, stdout)
			continue
		}
		_ = json.Unmarshal([]byte(test.answer), &answered)
		printedJSON, _ := json.Marshal(printed)
		answeredJSON, _ := json.Marshal(answered)
		if string(printedJSON) != string(answeredJSON) {
			t.Errorf("%q -o json printed\n%s\nwant the platform's answer\n%s", test.arguments, printedJSON, answeredJSON)
		}
	}
}

// addonFixTrialRecord is one trial record of a move on the test cluster:
// the add-on (its resource id and name), the release, the day and when the
// lane judged it.
func addonFixTrialRecord(addon string, version string, day string, evaluatedAt string, reason string) string {
	return `{"day": "` + day + `", "cluster_id": "` + testClusterID + `", "cluster_name": "staging",
        "addon_resource_id": "res-` + addon + `", "addon_name": "` + addon + `", "chart_name": "` + addon + `",
        "to_chart_version": "` + version + `", "reason": "` + reason + `", "evaluated_at": "` + evaluatedAt + `"}`
}

func TestSecurityAddonFixesTrialShowsEachMoveOnceAndAWaitWhileItIsHeld(t *testing.T) {
	// cert-manager waited every day and still does (today's record is at the
	// last judging, written with an offset); loki last waited on the 17th, so
	// the lane let it go; traefik waited on the 17th and was upgraded on the
	// 18th.
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixTrialPath: `{
        "from_day": "2026-12-13", "to_day": "2026-12-19", "cluster_id": null, "recording_since": "2026-12-14",
        "last_judged_at": "2026-12-19T09:50:00Z", "trial_cluster_ids": ["` + testClusterID + `"],
        "would_upgrade": [` + addonFixTrialRecord("traefik", "39.0.1", "2026-12-18", "2026-12-18T09:50:00Z", "Every check was clear.") + `],
        "would_upgrade_is_capped": false,
        "would_wait": [
            ` + addonFixTrialRecord("cert-manager", "1.16.2", "2026-12-19", "2026-12-19T10:50:00+01:00", "Outside the window today.") + `,
            ` + addonFixTrialRecord("cert-manager", "1.16.2", "2026-12-18", "2026-12-18T09:50:00Z", "Outside the window yesterday.") + `,
            ` + addonFixTrialRecord("cert-manager", "1.16.2", "2026-12-17", "2026-12-17T09:50:00Z", "Outside the window before.") + `,
            ` + addonFixTrialRecord("loki", "6.1.0", "2026-12-17", "2026-12-17T09:50:00Z", "Waits for a person.") + `,
            ` + addonFixTrialRecord("traefik", "39.0.1", "2026-12-17", "2026-12-17T09:50:00Z", "Rehearsal pending.") + `],
        "would_wait_is_capped": true}`})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "trial", "--days", "7")
	if runError != nil {
		t.Fatalf("trial failed: %v", runError)
	}
	if request := recorder.last(t); request.query != "days=7" {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"2026-12-13 to 2026-12-19 (a trial: nothing was changed)",
		"Would have upgraded: 1", "traefik", "39.0.1", "Every check was clear.",
		"Would have waited: 1", "cert-manager", "Outside the window today.",
		"1 move that waited before the last judging is no longer held"})
	for _, unwanted := range []string{"Outside the window yesterday.", "Outside the window before.", "loki",
		"Waits for a person.", "Rehearsal pending.", "judges none", "not judged", "cut at the platform's cap", "past day"} {
		if strings.Contains(stdout, unwanted) {
			t.Fatalf("the trial said %q:\n%s", unwanted, stdout)
		}
	}
}

func TestSecurityAddonFixesTrialOfAPastDayShowsWhatItRecordedThen(t *testing.T) {
	recorder := newOrganisationParityServer(t, map[string]string{"GET " + addonFixTrialPath: `{
        "from_day": "2026-11-30", "to_day": "2026-12-01", "cluster_id": null, "recording_since": "2026-11-20",
        "last_judged_at": "2026-12-19T09:50:00Z", "trial_cluster_ids": [],
        "would_upgrade": [], "would_upgrade_is_capped": false,
        "would_wait": [
            ` + addonFixTrialRecord("cert-manager", "1.16.2", "2026-12-01", "2026-12-01T09:50:00Z", "Outside the window on the 1st.") + `,
            ` + addonFixTrialRecord("cert-manager", "1.16.2", "2026-11-30", "2026-11-30T09:50:00Z", "Outside the window on the 30th.") + `,
            ` + addonFixTrialRecord("loki", "6.1.0", "2026-11-30", "2026-11-30T09:50:00Z", "Waits for a person.") + `],
        "would_wait_is_capped": true}`})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "trial", "--day", "2026-12-01",
		"--days", "2")
	if runError != nil {
		t.Fatalf("trial failed: %v", runError)
	}
	if request := recorder.last(t); request.query != "day=2026-12-01&days=2" {
		t.Fatalf("request = %+v", request)
	}
	assertContainsAll(t, stdout, []string{"2026-12-01 is a past day: this is what the trial recorded it would have done then",
		"Would have upgraded: 0", "Would have waited: 2", "cert-manager", "Outside the window on the 1st.", "loki",
		"Waits for a person.", "The list is cut at the platform's cap"})
	for _, unwanted := range []string{"Outside the window on the 30th.", "no longer held", "judges none", "not judged",
		"Last judged"} {
		if strings.Contains(stdout, unwanted) {
			t.Fatalf("the trial of a past day said %q:\n%s", unwanted, stdout)
		}
	}
}

func TestSecurityAddonFixesTrialSaysWhatItCannotKnowBeforeTheFirstJudging(t *testing.T) {
	newOrganisationParityServer(t, map[string]string{"GET " + addonFixTrialPath: `{
        "from_day": "2026-12-19", "to_day": "2026-12-19", "cluster_id": null, "recording_since": null,
        "last_judged_at": null, "trial_cluster_ids": [],
        "would_upgrade": [{"day": "2026-12-19", "cluster_name": "staging", "addon_name": "", "chart_name": "traefik",
            "to_chart_version": "39.0.1", "reason": "Every check was clear."}],
        "would_upgrade_is_capped": true,
        "would_wait": [{"day": "2026-12-19", "cluster_name": "staging", "addon_name": "loki", "to_chart_version": "6.1.0",
             "reason": "Waits for a person.", "evaluated_at": "2026-12-19T09:50:00Z"}],
        "would_wait_is_capped": false}`})
	stdout, _, runError := runOrganisationParityCommand(t, "", "security", "addon-fixes", "trial")
	if runError != nil {
		t.Fatalf("trial failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"The trial has recorded nothing here yet.",
		"Ankra has not judged the organisation yet", "an empty list does not mean nothing is waiting",
		"Ankra judges none of the clusters this covers",
		"Would have upgraded: 1", "traefik", "The list is cut at the platform's cap",
		"Would have waited: not known until Ankra has judged the organisation"})
	for _, unwanted := range []string{"Would have waited: 0", "Would have waited: 1", "loki", "Last judged"} {
		if strings.Contains(stdout, unwanted) {
			t.Fatalf("the trial said %q before any judging:\n%s", unwanted, stdout)
		}
	}
}
