package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// `ankra services upgrade` runs here against the in-memory platform of
// managed_services_test.go, through the real client, so every test sees the
// exact requests a real platform would receive.

// The platform's own sentences, which the CLI must print as sent.
const (
	fakeUpgradeDisruption = "The one instance is unavailable while it restarts."
	fakeUpgradeEffect     = "The service's data and credentials stay as they are."
	fakeUpgradeRefusal    = "The service already runs the newest version of its package"
	fakeOlderPackageID    = "a5e62beb-0000-4000-8000-000000000090"
)

// servePrepareUpgrade answers an upgrade prepare the way the platform does: a
// review with a fresh id, digest and expiry, refusing a request without the
// generation.
func (platform *fakeServicesPlatform) servePrepareUpgrade(writer http.ResponseWriter, bodyBytes []byte) {
	t := platform.t
	var body client.ServiceUpgradeRequest
	if decodeError := json.Unmarshal(bodyBytes, &body); decodeError != nil || body.ExpectedGeneration < 1 {
		fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Invalid service admission request"})
		return
	}
	if platform.upgradeRefusal != "" {
		fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": platform.upgradeRefusal})
		return
	}
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	if platform.upgrades == nil {
		platform.upgrades = map[string]map[string]any{}
	}
	id := fmt.Sprintf("e1000000-0000-4000-8000-%012d", len(platform.upgrades)+1)
	plan := map[string]any{"schema_version": 1, "instance_id": fakeServiceInstanceID, "organisation_id": "o", "actor_id": "a",
		"name": "orders-db", "cluster_id": fakeServiceClusterID, "generation": body.ExpectedGeneration, "stack_resource_id": "s",
		"stack_name": "orders-db", "profile_id": "p", "rollback": false,
		"from": map[string]any{"package_version": "1.0.0", "profile_version": 1, "engine": "postgresql", "engine_version": "18.5",
			"image": "postgresql:18.5", "chart_version": "0.3.1"},
		"to": map[string]any{"package_version": "1.1.0", "profile_version": 3, "engine": "postgresql", "engine_version": "18.6",
			"image": "postgresql:18.6", "chart_version": "0.3.1"},
		"changelog": []any{map[string]any{"profile_version": 2, "changelog": nil},
			map[string]any{"profile_version": 3, "changelog": "PostgreSQL 18.6."}},
		"disruption": map[string]any{"instances": 1, "tier": "standard", "restart": "single_instance", "summary": fakeUpgradeDisruption},
		"consumers": []any{map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication,
			"cluster_id": fakeServiceClusterID, "namespace": "orders"}},
		"backups":                map[string]any{"policy": "declared", "enabled": true, "vault": "eu-vault", "schedule": "0 3 * * *"},
		"recorded_inputs_digest": "sha256:inputs", "effects": []any{fakeUpgradeEffect}, "expires_at": "2026-12-12T10:10:00Z"}
	upgrade := map[string]any{"id": id, "instance_id": fakeServiceInstanceID, "plan": plan,
		"digest": "sha256:" + strings.Repeat("f", 64), "state": "pending", "created_at": "2026-12-12T10:00:00Z",
		"expires_at": "2026-12-12T10:10:00Z", "confirmed_at": nil, "operation_id": nil, "warnings": []any{},
		"backup_observation": map[string]any{"state": "protected", "reason": "", "last_complete_restore_point_at": "2026-12-12T03:04:00Z",
			"stale": false, "not_capturing": false}}
	if platform.upgradeEdit != nil {
		platform.upgradeEdit(upgrade, plan)
	}
	platform.upgrades[id] = upgrade
	fakeServiceJSON(t, writer, http.StatusOK, upgrade)
}

// serveConfirmUpgrade answers a confirmation with the upgrade confirmed and
// the operation its stack write started, refusing a digest that is not the
// reviewed one.
func (platform *fakeServicesPlatform) serveConfirmUpgrade(writer http.ResponseWriter, id string, bodyBytes []byte) {
	t := platform.t
	var body struct{ Digest string }
	_ = json.Unmarshal(bodyBytes, &body)
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	stored, known := platform.upgrades[id]
	switch {
	case !known:
		fakeServiceJSON(t, writer, http.StatusNotFound, map[string]any{"detail": "Service upgrade not found"})
		return
	case platform.upgradeConfirmStatus != 0:
		fakeServiceJSON(t, writer, platform.upgradeConfirmStatus, map[string]any{"detail": "Service upgrade has changed; review the upgrade again"})
		return
	case body.Digest != stored["digest"]:
		fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "Service upgrade has changed; review the upgrade again"})
		return
	}
	confirmed := map[string]any{"state": "confirmed", "confirmed_at": "2026-12-12T10:01:00Z",
		"operation_id": "f0000000-0000-4000-8000-000000000051", "warnings": []any{"The stack was changed by hand."}}
	for key, value := range stored {
		if _, isSet := confirmed[key]; !isSet || stored["confirm_as_is"] != nil {
			confirmed[key] = value
		}
	}
	fakeServiceJSON(t, writer, http.StatusOK, confirmed)
}

// TestServicesUpgradeShowsTheReviewAndConfirmsNothingWithReviewOnly proves
// the review: it is prepared with the generation the single read answered and
// without a target, every part of the plan is shown, a version without a
// changelog says so, nothing is confirmed, and under -o json stdout carries
// the review document alone.
func TestServicesUpgradeShowsTheReviewAndConfirmsNothingWithReviewOnly(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "upgrade", "orders-db", "--review-only")
	if runError != nil {
		t.Fatalf("upgrade --review-only: %v\n%s", runError, stderr)
	}
	prepares := platform.requests(http.MethodPost, "/upgrades")
	if len(prepares) != 1 || prepares[0].body != `{"expected_generation":2}` {
		t.Fatalf("prepares = %+v", prepares)
	}
	for _, phrase := range []string{"Upgrade review e1000000-0000-4000-8000-000000000001 of service \"orders-db\" (generation 2)",
		"1.0.0 -> 1.1.0", "18.5 -> 18.6", "postgresql:18.5 -> postgresql:18.6", "0.3.1 (does not change)", fakeUpgradeDisruption,
		"profile v2: published without saying what it changed", "profile v3: PostgreSQL 18.6.", "namespace orders",
		"into vault eu-vault, schedule 0 3 * * *", "protected, newest complete one 2026-12-12T03:04:00Z", fakeUpgradeEffect,
		"Digest:", "Nothing changed"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the review does not show %q:\n%s", phrase, stdout)
		}
	}
	stdout, stderr, runError = runServicesCommand(t, platform, "", "upgrade", "orders-db", "--review-only", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var document client.ServiceUpgrade
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil || document.Plan.To.PackageVersion != "1.1.0" {
		t.Fatalf("stdout under -o json is not the review alone (%v):\n%s", decodeError, stdout)
	}
	if !strings.Contains(stderr, fakeUpgradeEffect) {
		t.Fatalf("the human review goes to stderr under -o json:\n%s", stderr)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("--review-only confirmed: %+v", confirms)
	}
}

// TestServicesUpgradeNamesItsTarget proves --to: a version is looked up among
// the versions of the package the service runs, by its own publisher; an id
// goes as given; an unknown version, one only another publisher has, an empty
// one and --review-only with --yes are refused before anything is prepared.
func TestServicesUpgradeNamesItsTarget(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.olderPackageVersion, platform.foreignPackagePublisher = true, true
	for _, target := range []string{"0.9.0", fakeOlderPackageID} {
		if _, stderr, runError := runServicesCommand(t, platform, "", "upgrade", "orders-db", "--to", target, "--review-only"); runError != nil {
			t.Fatalf("--to %s: %v\n%s", target, runError, stderr)
		}
	}
	prepares := platform.requests(http.MethodPost, "/upgrades")
	want := `{"expected_generation":2,"target_version_id":"` + fakeOlderPackageID + `"}`
	if len(prepares) != 2 || prepares[0].body != want || prepares[1].body != want {
		t.Fatalf("prepares = %+v, want two with %s", prepares, want)
	}
	for _, refused := range []struct {
		arguments []string
		exitCode  int
		phrase    string
	}{
		{[]string{"--to", "7.7.7"}, exitNotFound, `has no version "7.7.7"`},
		{[]string{"--to", "2.0.0"}, exitNotFound, `has no version "2.0.0"`},
		{[]string{"--to", " "}, exitUsage, "--to takes a version"},
		{[]string{"--review-only", "--yes"}, exitUsage, "--review-only confirms nothing"},
	} {
		_, _, runError := runServicesCommand(t, platform, "", append([]string{"upgrade", "orders-db"}, refused.arguments...)...)
		if exitCodeFor(runError) != refused.exitCode || !strings.Contains(runError.Error(), refused.phrase) {
			t.Errorf("%v = %v (exit %d)", refused.arguments, runError, exitCodeFor(runError))
		}
	}
	if prepares := platform.requests(http.MethodPost, "/upgrades"); len(prepares) != 2 {
		t.Fatalf("a refused target was prepared: %+v", prepares)
	}
}

// TestServiceUpgradeTargetNeedsTheRunningVersionInTheCatalogue proves a
// version is not guessed at when the catalogue no longer lists the one the
// service runs.
func TestServiceUpgradeTargetNeedsTheRunningVersionInTheCatalogue(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	if _, _, runError := runServicesCommand(t, platform, "", "list"); runError != nil {
		t.Fatal(runError)
	}
	_, resolveError := resolveServiceUpgradeTarget(t.Context(), client.ServiceInstance{Name: "orders-db", PackageVersionID: "withdrawn"}, "1.0.0")
	if exitCodeFor(resolveError) != exitNotFound || !strings.Contains(resolveError.Error(), "pass the id") {
		t.Fatalf("a service on an unlisted version = %v", resolveError)
	}
}

// TestServicesUpgradeConfirmsOnlyWithAYes proves the confirmation: without a
// terminal and without --yes nothing is confirmed and it exits 4; a declined
// prompt exits 4 and says the service is unavailable meanwhile; --yes
// confirms the reviewed digest once, and the receipt carries the warning and
// the operation to follow.
func TestServicesUpgradeConfirmsOnlyWithAYes(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "upgrade", "orders-db")
	if exitCodeFor(runError) != exitCancelled || !strings.Contains(runError.Error(), "needs a yes") {
		t.Fatalf("no terminal and no --yes = %v", runError)
	}
	interactivePrompt(t)
	_, stderr, runError := runServicesCommand(t, platform, "n\n", "upgrade", "orders-db")
	if !errors.Is(runError, errCancelled) || !strings.Contains(stderr, `Upgrade service "orders-db" from 1.0.0 to 1.1.0`) ||
		!strings.Contains(stderr, "It is unavailable while it restarts.") || !strings.Contains(stderr, "the service stays on its version") {
		t.Fatalf("a declined prompt = %v\n%s", runError, stderr)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("nothing is confirmed without a yes: %+v", confirms)
	}
	stdout, _, runError := runServicesCommand(t, platform, "", "upgrade", "orders-db", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 1 || confirms[0].body != `{"digest":"sha256:`+strings.Repeat("f", 64)+`"}` {
		t.Fatalf("confirms = %+v", confirms)
	}
	for _, phrase := range []string{"from 1.0.0 to 1.1.0 is confirmed", "The stack was changed by hand.",
		"ankra cluster operations list f0000000-0000-4000-8000-000000000051 --watch"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the receipt does not show %q:\n%s", phrase, stdout)
		}
	}
	stdout, _, runError = runServicesCommand(t, platform, "", "upgrade", "orders-db", "--yes", "-o", "json")
	var document client.ServiceUpgrade
	if decodeError := json.Unmarshal([]byte(stdout), &document); runError != nil || decodeError != nil || document.State != client.ServiceUpgradeConfirmed {
		t.Fatalf("stdout under -o json is not the confirmed upgrade (%v, %v):\n%s", runError, decodeError, stdout)
	}
}

// TestServicesUpgradeSaysWhatAFailureChanged proves the failures: a refused
// prepare and a refused confirmation changed nothing, in the platform's
// words; a server error may have started the upgrade and never says nothing
// changed; a review without a digest is not confirmed; an answer that does
// not record the confirmation is not read as one.
func TestServicesUpgradeSaysWhatAFailureChanged(t *testing.T) {
	refused := newFakeServicesPlatform(t)
	refused.upgradeRefusal = fakeUpgradeRefusal
	if _, _, runError := runServicesCommand(t, refused, "", "upgrade", "orders-db", "--yes"); runError == nil ||
		!strings.Contains(runError.Error(), fakeUpgradeRefusal) || !strings.Contains(runError.Error(), "nothing changed") {
		t.Fatalf("a refused prepare = %v", runError)
	}
	for status, phrase := range map[int]string{http.StatusConflict: "nothing changed: the platform refused the confirmation",
		http.StatusForbidden: "nothing changed", http.StatusInternalServerError: "the upgrade may have started"} {
		platform := newFakeServicesPlatform(t)
		platform.upgradeConfirmStatus = status
		_, _, runError := runServicesCommand(t, platform, "", "upgrade", "orders-db", "--yes")
		if runError == nil || !strings.Contains(runError.Error(), phrase) ||
			(status == http.StatusInternalServerError && strings.Contains(runError.Error(), "nothing changed")) {
			t.Errorf("a confirmation answered %d = %v", status, runError)
		}
	}
	noDigest := newFakeServicesPlatform(t)
	noDigest.upgradeEdit = func(upgrade map[string]any, _ map[string]any) { upgrade["digest"] = "" }
	if _, _, runError := runServicesCommand(t, noDigest, "", "upgrade", "orders-db", "--yes"); runError == nil ||
		!strings.Contains(runError.Error(), "carries no digest") || len(noDigest.requests(http.MethodPost, "/confirm")) != 0 {
		t.Fatalf("a review without a digest = %v", runError)
	}
	unrecorded := newFakeServicesPlatform(t)
	unrecorded.upgradeEdit = func(upgrade map[string]any, _ map[string]any) { upgrade["confirm_as_is"] = true }
	if _, _, runError := runServicesCommand(t, unrecorded, "", "upgrade", "orders-db", "--yes"); runError == nil ||
		!strings.Contains(runError.Error(), "without recording it as confirmed") {
		t.Fatalf("an unrecorded confirmation = %v", runError)
	}
}

// TestServicesUpgradeShowsARollbackAndWhatItCannotKnow proves a rollback is
// named as one in the review, the question and the receipt; that a backup
// policy that could not be read is not shown as none; and that a receipt
// without an operation says how the deploy follows.
func TestServicesUpgradeShowsARollbackAndWhatItCannotKnow(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.upgradeEdit = func(upgrade map[string]any, plan map[string]any) {
		plan["rollback"], plan["from"], plan["to"] = true, plan["to"], plan["from"]
		plan["backups"] = map[string]any{"policy": "unreadable", "enabled": false, "vault": "", "schedule": ""}
		plan["consumers"] = []any{}
		plan["protection"] = map[string]any{"outcome": "unprotected", "reason": "no_vault", "vault": ""}
		plan["disruption"] = map[string]any{"instances": 1, "tier": "standard", "restart": "unknown", "summary": "See the changes."}
		upgrade["backup_observation"] = map[string]any{"state": "unknown", "reason": "The cluster did not answer.",
			"last_complete_restore_point_at": nil, "stale": false, "not_capturing": false}
	}
	interactivePrompt(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "y\n", "upgrade", "orders-db")
	if runError != nil {
		t.Fatalf("a rollback: %v\n%s", runError, stderr)
	}
	for _, phrase := range []string{"Rollback review", "1.1.0 -> 1.0.0", "Undoes:", "none connected", "could not be read",
		"unknown: The cluster did not answer.", "NOT backed up: the organisation has no verified backup vault", "The rollback of service"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the rollback does not show %q:\n%s", phrase, stdout)
		}
	}
	if !strings.Contains(stderr, `Roll back service "orders-db" from 1.1.0 to 1.0.0`) ||
		!strings.Contains(stderr, "cannot say whether it stays available") {
		t.Fatalf("the question = %s", stderr)
	}
	var receipt strings.Builder
	printServiceUpgradeReceipt(&receipt, client.ServiceUpgrade{})
	if !strings.Contains(receipt.String(), "once the cluster can take an operation") {
		t.Fatalf("a receipt without an operation = %s", receipt.String())
	}
}

// TestServiceUpgradeBackupLines pins how each backup state reads, so that
// unknown, none and turned off stay three different answers.
func TestServiceUpgradeBackupLines(t *testing.T) {
	for want, backups := range map[string]client.ServiceUpgradeBackups{
		"none: the service's stack declares no backup policy":  {Policy: "absent"},
		"unknown: the stack's backup policy could not be read": {Policy: "unreadable"},
		"turned off in the stack's backup policy":              {Policy: "declared"},
		"into vault unknown, schedule daily":                   {Policy: "declared", Enabled: true, Schedule: "daily"},
	} {
		if got := serviceUpgradeBackupPolicy(backups); got != want {
			t.Errorf("%+v reads %q, want %q", backups, got, want)
		}
	}
	observation := &client.ServiceUpgradeBackupObservation{State: "unprotected", Stale: true, NotCapturing: true}
	if got := serviceUpgradeRestorePoint(observation); got != "unprotected, no complete one yet, older than its schedule allows, not being taken now" {
		t.Errorf("restore points read %q", got)
	}
	if got := serviceUpgradeRestorePoint(nil); !strings.HasPrefix(got, "unknown: ") {
		t.Errorf("no observation reads %q", got)
	}
	for want, protection := range map[string]*client.ServiceUpgradeProtection{
		"":                              nil,
		"backed up into vault eu-vault": {Outcome: "protected", Vault: "eu-vault"},
		"NOT backed up: the service runs on a playground":                                                             {Outcome: "off_playground"},
		"NOT backed up: backups are not enabled for the organisation":                                                 {Outcome: "backups_not_enabled"},
		"NOT backed up: the organisation has more than one verified backup vault, and none is chosen for the service": {Outcome: "unprotected", Reason: "many_vaults"},
		"NOT backed up": {Outcome: "unprotected"},
		"paused later":  {Outcome: "paused", Reason: "later"},
	} {
		if got := serviceUpgradeProtection(protection); got != want {
			t.Errorf("protection %+v reads %q, want %q", protection, got, want)
		}
	}
	if got := serviceUpgradeMove("", "18.6"); got != "unknown -> 18.6" {
		t.Errorf("an unknown side reads %q", got)
	}
}
