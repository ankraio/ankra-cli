package cmd

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	upgradeParityPrefix = "/api/v1/clusters/hetzner/" + testClusterID
	upgradeParityPlanID = "0b7c4d31-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	upgradeParityPlan   = `{"id":"` + upgradeParityPlanID + `","status":"running","message":"Step 1 of 2 is running.","from_version":"v1.34.2","target_version":"v1.36.5",
		"hop_count":2,"created_by":{"name":"Ada"},"created_at":"2026-12-26T10:00:00Z",
		"hops":[{"index":1,"status":"rolled_back","planned_version":"v1.35.9","version":"v1.35.10","execution_id":"op-7","outcome_detail":"worker-2 was not ready"},
		{"index":2,"status":"pending","planned_version":"v1.36.5"}]}`
	upgradeParityBlockedPreflight = `{"target_version":"v1.35.9","distribution":"k3s","verdict":"blocked","blocks":1,"warnings":0,
		"checks":[{"check":"restore_points","status":"block","message":"no snapshot in 24 h","overridable_with_force":false}]}`
	upgradeParityBudgetPreflight = `{"target_version":"v1.35.9","distribution":"k3s","verdict":"blocked","blocks":1,"warnings":0,
		"checks":[{"check":"pod_disruption_budgets","status":"block","message":"shop/web allows none","overridable_with_force":true}]}`
	restoreParitySnapshotID = "0b7c4d32-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
)

func requireUpgradesExit(t *testing.T, runError error, expected int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != expected {
		t.Fatalf("expected exit %d, got %v (exit %d)", expected, runError, exitCodeFor(runError))
	}
}

// newUpgradesPlatform is a fake platform with one Hetzner cluster, which is
// also the selected one.
func newUpgradesPlatform(t *testing.T, responses map[string]string) *clusterParityServer {
	t.Helper()
	responses["GET /api/v1/clusters"] = clusterParityListing
	return newClusterParityServer(t, responses)
}

// answerPrompts makes prompts interactive and answers the next one with typed.
func answerPrompts(t *testing.T, typed string) {
	t.Helper()
	previousInteractive, previousPrompt := promptIsInteractive, confirmationAnswer
	promptIsInteractive = func(io.Reader) bool { return true }
	confirmationAnswer = typed
	t.Cleanup(func() { promptIsInteractive, confirmationAnswer = previousInteractive, previousPrompt })
}

var confirmationAnswer string

func runUpgradesCommand(t *testing.T, arguments ...string) (string, string, error) {
	t.Helper()
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(confirmationAnswer))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	rootCmd.SetArgs(arguments)
	commands := clusterTreeCommands()
	resetTreeFlags(t, commands...)
	t.Cleanup(func() { resetTreeFlags(t, commands...) })
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

func requestsTo(recorder *clusterParityServer, method string, path string) []clusterParityRequest {
	matching := []clusterParityRequest{}
	for _, request := range recorder.seen() {
		if request.method == method && request.path == path {
			matching = append(matching, request)
		}
	}
	return matching
}

func TestUpgradePlanPreview(t *testing.T) {
	path := upgradeParityPrefix + "/upgrade-plans/preview"
	recorder := newUpgradesPlatform(t, map[string]string{"GET " + path: `{"from_version":"v1.34.2","target_version":"v1.36.5","message":"Two steps.",
		"hops":[{"index":1,"version":"v1.35.9","starts_at":"2027-01-15T02:00:00Z","preflight":{"verdict":"ready","target_version":"v1.35.9","warnings":1,"checks":[]}},
		{"index":2,"version":"v1.36.5","live_checks_deferred":true}],
		"estimate":{"description":"about 40 minutes"},"window":{"window_description":"Mon-Thu 02:00-06:00 UTC"},
		"removed_apis":{"check":"removed_apis","status":"pass","message":"none in use"},"refusal":null}`})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "upgrade", "plan", "preview", testClusterID, "v1.36.5", "--at", "2027-01-15T02:00:00Z")
	if runError != nil {
		t.Fatalf("preview failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"from v1.34.2 to v1.36.5", "ready, 0 blocking, 1 warnings", "run when the step starts",
		"about 40 minutes", "Mon-Thu 02:00-06:00 UTC", "none in use"})
	if query := requestsTo(recorder, "GET", path)[0].query; query != "start=at&start_at=2027-01-15T02%3A00%3A00Z&target_version=v1.36.5" {
		t.Fatalf("unexpected query %q", query)
	}

	recorder.responses["GET "+path] = `{"target_version":"v1.33.0","hops":[],"refusal":{"kind":"downgrade","detail":"Kubernetes cannot be downgraded"}}`
	_, _, runError = runUpgradesCommand(t, "cluster", "upgrade", "plan", "preview", testClusterID, "v1.33.0")
	requireUpgradesExit(t, runError, exitBlocked)

	sent := len(recorder.seen())
	for _, flags := range [][]string{{"--at", "tomorrow"}, {"--at", "2027-01-15T02:00:00Z", "--in-window"}} {
		_, _, runError = runUpgradesCommand(t, append([]string{"cluster", "upgrade", "plan", "preview", testClusterID, "v1.36.5"}, flags...)...)
		requireUpgradesExit(t, runError, exitUsage)
	}
	if len(recorder.seen()) != sent {
		t.Fatal("a usage error must send nothing")
	}
}

func TestUpgradePlanCreateShowsThePlanAndAsks(t *testing.T) {
	previewPath, createPath := upgradeParityPrefix+"/upgrade-plans/preview", upgradeParityPrefix+"/upgrade-plans"
	recorder := newUpgradesPlatform(t, map[string]string{
		"GET " + previewPath: `{"from_version":"v1.34.2","target_version":"v1.36.5","hops":[{"index":1,"version":"v1.35.9"}],"refusal":null}`,
		"POST " + createPath: upgradeParityPlan,
	})
	recorder.statuses["POST "+createPath] = http.StatusCreated
	create := []string{"cluster", "upgrade", "plan", "create", testClusterID, "v1.36.5", "--in-window", "--pause-between-steps"}

	answerPrompts(t, "n\n")
	_, stderr, runError := runUpgradesCommand(t, create...)
	requireUpgradesExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"v1.35.9", "cannot be downgraded"})
	if len(requestsTo(recorder, "POST", createPath)) != 0 {
		t.Fatal("a declined plan must not be created")
	}

	answerPrompts(t, "y\n")
	stdout, _, runError := runUpgradesCommand(t, create...)
	if runError != nil {
		t.Fatalf("create failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{upgradeParityPlanID, "Step 1 of 2 is running.", "rolled back", "v1.35.10", "op-7", "worker-2 was not ready"})
	body := requestsTo(recorder, "POST", createPath)[0].body
	start, _ := body["start"].(map[string]any)
	if body["target_version"] != "v1.36.5" || start["mode"] != "window" || body["pause_between_hops"] != true || body["force_drain"] != nil {
		t.Fatalf("unexpected body: %+v", body)
	}

	recorder.responses["GET "+previewPath] = `{"target_version":"v1.36.5","hops":[],"refusal":{"kind":"preflight","detail":"a check blocks","preflight":` + upgradeParityBudgetPreflight + `}}`
	_, _, runError = runUpgradesCommand(t, create...)
	requireUpgradesExit(t, runError, exitBlocked)
	if _, _, runError = runUpgradesCommand(t, append(create, "--force-drain")...); runError != nil {
		t.Fatalf("--force-drain goes past a PodDisruptionBudget block: %v", runError)
	}
	recorder.responses["GET "+previewPath] = `{"target_version":"v1.36.5","hops":[],"refusal":{"kind":"preflight","detail":"a check blocks","preflight":` + upgradeParityBlockedPreflight + `}}`
	_, _, runError = runUpgradesCommand(t, append(create, "--force-drain")...)
	requireUpgradesExit(t, runError, exitBlocked)
	if created := requestsTo(recorder, "POST", createPath); len(created) != 2 || created[1].body["force_drain"] != true {
		t.Fatalf("unexpected creates: %+v", created)
	}
}

func TestUpgradePlanCreateRefusals(t *testing.T) {
	promptsNotInteractive(t)
	createPath := upgradeParityPrefix + "/upgrade-plans"
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + createPath: `{"kind":"preflight_blocked","detail":"A check blocks this upgrade.","preflight":` + upgradeParityBlockedPreflight + `}`})
	recorder.statuses["POST "+createPath] = http.StatusConflict
	_, _, runError := runUpgradesCommand(t, "cluster", "upgrade", "plan", "create", testClusterID, "v1.36.5")
	requireUpgradesExit(t, runError, exitUsage)
	if len(requestsTo(recorder, "POST", createPath)) != 0 {
		t.Fatal("nothing may be created unconfirmed")
	}
	_, stderr, runError := runUpgradesCommand(t, "cluster", "upgrade", "plan", "create", testClusterID, "v1.36.5", "--yes")
	requireUpgradesExit(t, runError, exitBlocked)
	assertContainsAll(t, stderr, []string{"no snapshot in 24 h"})
	assertContainsAll(t, runError.Error(), []string{"A check blocks this upgrade."})

	delete(recorder.responses, "POST "+createPath)
	_, _, runError = runUpgradesCommand(t, "cluster", "upgrade", "plan", "create", testClusterID, "v1.36.5", "--yes")
	requireUpgradesExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"does not offer upgrade plans to your organisation"})
}

func TestUpgradePlanListGetPauseResumeCancel(t *testing.T) {
	promptsNotInteractive(t)
	plansPath := upgradeParityPrefix + "/upgrade-plans"
	planPath := plansPath + "/" + upgradeParityPlanID
	recorder := newUpgradesPlatform(t, map[string]string{
		"GET " + plansPath:             `{"plans":[` + upgradeParityPlan + `],"limit":1,"truncated":true}`,
		"GET " + planPath:              upgradeParityPlan,
		"POST " + planPath + "/pause":  upgradeParityPlan,
		"POST " + planPath + "/resume": upgradeParityPlan,
		"POST " + planPath + "/cancel": upgradeParityPlan,
	})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "upgrade", "plan", "list", testClusterID, "--limit", "1")
	if runError != nil {
		t.Fatalf("list failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{upgradeParityPlanID, "running", "Ada", "There are more plans"})
	if query := requestsTo(recorder, "GET", plansPath)[0].query; query != "limit=1" {
		t.Fatalf("unexpected query %q", query)
	}
	for _, arguments := range [][]string{{"get"}, {"pause"}, {"resume"}, {"resume", "--accept-failed-check", "--yes"}, {"cancel", "--yes"}} {
		full := append([]string{"cluster", "upgrade", "plan", arguments[0], testClusterID, upgradeParityPlanID}, arguments[1:]...)
		if _, _, runError = runUpgradesCommand(t, full...); runError != nil {
			t.Fatalf("%v failed: %v", arguments, runError)
		}
	}
	resumes := requestsTo(recorder, "POST", planPath+"/resume")
	if len(resumes) != 2 || len(resumes[0].body) != 0 || resumes[1].body["accept_failed_check"] != true {
		t.Fatalf("unexpected resumes: %+v", resumes)
	}
	writes := func() int {
		count := 0
		for _, request := range recorder.seen() {
			if request.method != http.MethodGet {
				count++
			}
		}
		return count
	}
	sent := writes()
	for _, arguments := range [][]string{{"cancel"}, {"resume", "--accept-failed-check"}, {"resume", "--force-drain"}} {
		full := append([]string{"cluster", "upgrade", "plan", arguments[0], testClusterID, upgradeParityPlanID}, arguments[1:]...)
		_, _, runError = runUpgradesCommand(t, full...)
		requireUpgradesExit(t, runError, exitUsage)
	}
	_, _, runError = runUpgradesCommand(t, "cluster", "upgrade", "plan", "get", testClusterID, "latest")
	requireUpgradesExit(t, runError, exitUsage)
	if writes() != sent {
		t.Fatal("an unconfirmed change or a usage error must change nothing")
	}
}

func TestUpgradePlanResumePastAFailureAsks(t *testing.T) {
	promptsNotInteractive(t)
	planPath := upgradeParityPrefix + "/upgrade-plans/" + upgradeParityPlanID
	pausedPlan := func(reason string) string {
		return `{"id":"` + upgradeParityPlanID + `","status":"paused","status_reason":"` + reason + `","status_detail":"worker-2 was not ready","hops":[]}`
	}
	resume := []string{"cluster", "upgrade", "plan", "resume", testClusterID, upgradeParityPlanID}
	for reason, consequence := range map[string]string{
		"hop_failed":      "runs the step that failed again",
		"verify_failed":   "runs the step whose check failed again",
		"hop_rolled_back": "starts the step that was rolled back again",
		"rollback_failed": "starts the step whose rollback failed again",
	} {
		recorder := newUpgradesPlatform(t, map[string]string{
			"GET " + planPath:              pausedPlan(reason),
			"POST " + planPath + "/resume": upgradeParityPlan,
		})
		_, _, runError := runUpgradesCommand(t, resume...)
		requireUpgradesExit(t, runError, exitUsage)
		assertContainsAll(t, runError.Error(), []string{consequence, "worker-2 was not ready"})
		if len(requestsTo(recorder, "POST", planPath+"/resume")) != 0 {
			t.Fatalf("%s: an unconfirmed resume was sent", reason)
		}
		if _, _, runError = runUpgradesCommand(t, append(resume, "--yes")...); runError != nil {
			t.Fatalf("%s: resume --yes failed: %v", reason, runError)
		}
	}
	recorder := newUpgradesPlatform(t, map[string]string{
		"GET " + planPath:              pausedPlan("requested"),
		"POST " + planPath + "/resume": upgradeParityPlan,
	})
	if _, _, runError := runUpgradesCommand(t, resume...); runError != nil {
		t.Fatalf("a plan a person paused goes on without a question: %v", runError)
	}
	recorder.responses["GET "+planPath] = pausedPlan("a_reason_of_tomorrow")
	_, _, runError := runUpgradesCommand(t, resume...)
	requireUpgradesExit(t, runError, exitUsage)
	assertContainsAll(t, runError.Error(), []string{"a reason this CLI does not know (a_reason_of_tomorrow)"})
	recorder.responses["GET "+planPath] = `{"detail":"Upgrade plan not found"}`
	recorder.statuses["GET "+planPath] = http.StatusNotFound
	_, _, runError = runUpgradesCommand(t, resume...)
	requireUpgradesExit(t, runError, exitNotFound)
	if len(requestsTo(recorder, "POST", planPath+"/resume")) != 1 {
		t.Fatal("a plan that could not be read must not be resumed")
	}
}

func TestUpgradePolicyAsksBeforeAutomaticPatches(t *testing.T) {
	path := upgradeParityPrefix + "/k8s-upgrade-policy"
	recorder := newUpgradesPlatform(t, map[string]string{"PUT " + path: `{"automatic_patch_upgrades":true}`})
	turnOn := []string{"cluster", "upgrade", "policy", "set", testClusterID, "--automatic-patches", "on"}
	promptsNotInteractive(t)
	_, _, runError := runUpgradesCommand(t, turnOn...)
	requireUpgradesExit(t, runError, exitUsage)
	assertContainsAll(t, runError.Error(), []string{"by itself in the upgrade window", "drains its nodes"})
	answerPrompts(t, "n\n")
	_, _, runError = runUpgradesCommand(t, turnOn...)
	requireUpgradesExit(t, runError, exitCancelled)
	if len(requestsTo(recorder, "PUT", path)) != 0 {
		t.Fatal("an unconfirmed switch was sent")
	}
	if _, _, runError = runUpgradesCommand(t, append(turnOn, "--yes")...); runError != nil {
		t.Fatalf("set --yes failed: %v", runError)
	}
	if changes := requestsTo(recorder, "PUT", path); len(changes) != 1 || changes[0].body["automatic_patch_upgrades"] != true {
		t.Fatalf("unexpected changes: %+v", changes)
	}
}

func TestUpgradePolicyGetAndSet(t *testing.T) {
	path := upgradeParityPrefix + "/k8s-upgrade-policy"
	answer := `{"automatic_patch_upgrades":true,"window":{"days":["mon","tue"],"start_hour_utc":2,"duration_hours":4},"window_description":"Mon, Tue 02:00-06:00 UTC",
		"window_source":"default","window_open_now":false,"next_window_opens_utc":"2026-12-28T02:00:00Z",
		"last_automatic_patch":{"at":"2026-12-21T02:10:00Z","status":"succeeded","detail":null},"message":"The policy is stored."}`
	recorder := newUpgradesPlatform(t, map[string]string{"GET " + path: answer, "PUT " + path: answer})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "upgrade", "policy", "get", testClusterID)
	if runError != nil {
		t.Fatalf("get failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Mon, Tue 02:00-06:00 UTC (default)", "2026-12-28T02:00:00Z", "upgrades: on", "succeeded at 2026-12-21T02:10:00Z"})

	for _, flags := range [][]string{
		{"--window-days", "SAT,sun"},
		{"--automatic-patches", "off"},
		{"--automatic-patches", "default", "--default-window"},
	} {
		if _, _, runError = runUpgradesCommand(t, append([]string{"cluster", "upgrade", "policy", "set", testClusterID}, flags...)...); runError != nil {
			t.Fatalf("set %v failed: %v", flags, runError)
		}
	}
	changes := requestsTo(recorder, "PUT", path)
	window, _ := changes[0].body["window"].(map[string]any)
	days, _ := window["days"].([]any)
	if len(days) != 2 || days[0] != "sat" || window["start_hour_utc"] != float64(2) || window["duration_hours"] != float64(4) {
		t.Fatalf("a window flag left out must keep its value: %+v", changes[0].body)
	}
	if _, isSent := changes[0].body["automatic_patch_upgrades"]; isSent {
		t.Fatalf("what was left out must not be sent: %+v", changes[0].body)
	}
	if changes[1].body["automatic_patch_upgrades"] != false || len(changes[1].body) != 1 {
		t.Fatalf("unexpected body: %+v", changes[1].body)
	}
	for _, member := range []string{"automatic_patch_upgrades", "window"} {
		if value, isSent := changes[2].body[member]; !isSent || value != nil {
			t.Fatalf("a default is sent as null: %+v", changes[2].body)
		}
	}
	for _, flags := range [][]string{{}, {"--automatic-patches", "yes"}, {"--default-window", "--window-start", "3"}} {
		_, _, runError = runUpgradesCommand(t, append([]string{"cluster", "upgrade", "policy", "set", testClusterID}, flags...)...)
		requireUpgradesExit(t, runError, exitUsage)
	}
	recorder.responses["PUT "+path] = `{"detail":"The window must be 1 to 24 hours long."}`
	recorder.statuses["PUT "+path] = http.StatusConflict
	_, _, runError = runUpgradesCommand(t, "cluster", "upgrade", "policy", "set", testClusterID, "--window-hours", "30")
	requireUpgradesExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"1 to 24 hours"})
}

func TestStateRestorePlanAndStatus(t *testing.T) {
	planPath := upgradeParityPrefix + "/state-snapshots/" + restoreParitySnapshotID + "/restore-plan"
	statusPath := upgradeParityPrefix + "/state-restores/" + restoreParitySnapshotID
	recorder := newUpgradesPlatform(t, map[string]string{
		"GET " + planPath: `{"cluster_name":"demo","restorable":false,"refusals":[{"code":"operation_active","message":"An operation is running."}],
			"data_loss_from":"2026-12-26T04:00:00Z","changes_lost_hours":6,"summary":"Restoring goes back 6 hours.","statements":["Secrets go back too."],
			"servers":[{"node":"cp-1","release":"v1.34.2+k3s1"}],"downtime_estimate_seconds":300,
			"volumes_orphaned":null,"volumes_orphaned_unknown_reason":"the cluster did not answer"}`,
		"GET " + statusPath: `{"id":"r1","snapshot_id":"s1","undo_snapshot_id":"s2","status":"failed","phase":"start_etcd","data_loss_from":"a","data_loss_to":"b",
			"failure_reason":"etcd did not start","blocked_until":"2026-12-26T12:00:00Z","started_at":"c",
			"nodes_removed":[{"name":"worker-9","reason":"its server is gone"}]}`,
	})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "state-snapshots", "restore-plan", restoreParitySnapshotID)
	if runError != nil {
		t.Fatalf("restore-plan failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"goes back 6 hours", "Secrets go back too.", "2026-12-26T04:00:00Z is lost (6 hours)", "5 minutes", "cp-1",
		"is not known: the cluster did not answer", "would be refused now", "An operation is running.", "cannot start the restore"})
	if strings.Contains(stdout, "No volume") {
		t.Fatal("volumes the platform could not tell must not read as none")
	}
	recorder.responses["GET "+planPath] = `{"restorable":true,"summary":"s","volumes_orphaned":[{"name":"pv-1","claim":"shop/data"}],"volumes_orphaned_count":3}`
	stdout, _, runError = runUpgradesCommand(t, "cluster", "state-snapshots", "restore-plan", restoreParitySnapshotID)
	if runError != nil {
		t.Fatalf("restore-plan failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"3 volumes would lose", "pv-1 (shop/data)", "and 2 more"})

	stdout, _, runError = runUpgradesCommand(t, "cluster", "state-snapshots", "restore-status", restoreParitySnapshotID)
	if runError != nil {
		t.Fatalf("restore-status failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"failed (step: start_etcd)", "etcd did not start", "until 2026-12-26T12:00:00Z", "Removed node worker-9", "s2"})
	_, _, runError = runUpgradesCommand(t, "cluster", "state-snapshots", "restore-plan", "newest")
	requireUpgradesExit(t, runError, exitUsage)
	for _, request := range recorder.seen() {
		if request.method != http.MethodGet {
			t.Fatalf("these commands only read: %+v", request)
		}
	}
}

func TestBastionHardenIsOnTheProvidersThatServeIt(t *testing.T) {
	for provider, hasHarden := range map[string]bool{
		"hetzner": true, "upcloud": true, "digitalocean": true, "ankracloud": true, "aws": true,
		"ovh": false, "scaleway": false, "proxmox": false, "morpheus": false,
	} {
		command, _, findError := rootCmd.Find([]string{"cluster", provider, "bastion", "harden"})
		if isFound := findError == nil && command.Name() == "harden"; isFound != hasHarden {
			t.Errorf("%s bastion harden: found %t, want %t", provider, isFound, hasHarden)
		}
	}
}

func TestBastionHarden(t *testing.T) {
	path := upgradeParityPrefix + "/bastion/harden"
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + path: `{"operation_id":"op-1","status":"success","completed":true,"report":{"applied":true,"fully_effective":true,"fresh_connection_check":{"passed":true}}}`})
	harden := []string{"cluster", "hetzner", "bastion", "harden", testClusterID}

	answerPrompts(t, "n\n")
	_, stderr, runError := runUpgradesCommand(t, harden...)
	requireUpgradesExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"without a working key is locked out"})
	if len(requestsTo(recorder, "POST", path)) != 0 {
		t.Fatal("a declined hardening must send nothing")
	}

	stdout, _, runError := runUpgradesCommand(t, append(harden, "--action", "disable_password_auth,tighten_auth_limits", "--acknowledge-password-lockout", "--yes")...)
	if runError != nil || !strings.Contains(stdout, "Changed the bastion") {
		t.Fatalf("harden failed: %v %q", runError, stdout)
	}
	body := requestsTo(recorder, "POST", path)[0].body
	if actions, _ := body["actions"].([]any); len(actions) != 2 || body["acknowledge_password_lockout"] != true {
		t.Fatalf("unexpected body: %+v", body)
	}
	if _, _, runError = runUpgradesCommand(t, append(harden, "--yes")...); runError != nil {
		t.Fatalf("harden failed: %v", runError)
	}
	if body = requestsTo(recorder, "POST", path)[1].body; len(body) != 0 {
		t.Fatalf("no action means the whole set, sent as no list: %+v", body)
	}

	sent := len(recorder.seen())
	for _, action := range []string{"disable_everything", "revert_hardening,restrict_root_login", "repair_private_default_route,restrict_root_login"} {
		_, _, runError = runUpgradesCommand(t, append(harden, "--action", action, "--yes")...)
		requireUpgradesExit(t, runError, exitUsage)
	}
	if len(recorder.seen()) != sent {
		t.Fatal("a usage error must send nothing")
	}

	for name, scenario := range map[string]struct {
		answer   string
		exitCode int
		says     string
	}{
		"refused":            {`{"completed":true,"report":{"applied":false,"refused":true,"refusal_reason":"password logins in the last 7 days"}}`, exitBlocked, "password logins"},
		"rolled back":        {`{"completed":true,"report":{"applied":false,"validation":{"passed":false,"detail":"bad line 3"}}}`, exitError, "bad line 3"},
		"failed":             {`{"completed":true,"error_excerpt":"no route to host"}`, exitError, "no route to host"},
		"no report":          {`{"operation_id":"op-2","completed":true}`, exitError, "op-2"},
		"still running":      {`{"operation_id":"op-3","completed":false}`, exitWaitTimeout, "op-3"},
		"connection failed":  {`{"completed":true,"report":{"applied":true,"fresh_connection_check":{"passed":false,"detail":"timed out"}}}`, exitError, "timed out"},
		"partly in effect":   {`{"completed":true,"report":{"applied":true,"fully_effective":false,"fresh_connection_check":{"passed":true}}}`, exitError, "partly"},
		"check not reported": {`{"completed":true,"report":{"applied":true,"fully_effective":true}}`, exitError, "did not say whether a new SSH connection works"},
		"effect not known":   {`{"completed":true,"report":{"applied":true,"fresh_connection_check":{"passed":true}}}`, exitError, "did not say whether all of it"},
		"refused, with json": {`{"completed":true,"report":{"refused":true,"refusal_reason":"held"}}`, exitBlocked, "held"},
	} {
		t.Run(name, func(t *testing.T) {
			recorder.responses["POST "+path] = scenario.answer
			arguments := append(append([]string{}, harden...), "--yes")
			if strings.HasSuffix(name, "json") {
				arguments = append(arguments, "-o", "json")
			}
			_, _, runError := runUpgradesCommand(t, arguments...)
			requireUpgradesExit(t, runError, scenario.exitCode)
			assertContainsAll(t, runError.Error(), []string{scenario.says})
		})
	}
}

func TestBastionRepairPrivateRoute(t *testing.T) {
	path := upgradeParityPrefix + "/bastion/harden"
	recorder := newUpgradesPlatform(t, map[string]string{"POST " + path: ""})
	for outcome, scenario := range map[string]struct {
		isApplied string
		exitCode  int
		says      string
	}{
		"healthy":         {"false", 0, "needs no repair"},
		"converged":       {"true", 0, "Repaired the private default route"},
		"applies_at_boot": {"true", exitError, "until the bastion restarts"},
		"not_converged":   {"true", exitError, "is not repaired"},
		"unknown":         {"false", exitError, "is not known"},
		"":                {"false", exitError, "is not known"},
	} {
		t.Run(outcome, func(t *testing.T) {
			recorder.responses["POST "+path] = `{"completed":true,"report":{"applied":` + scenario.isApplied + `,"private_route":{"outcome":"` + outcome + `"}}}`
			stdout, _, runError := runUpgradesCommand(t, "cluster", "hetzner", "bastion", "harden", testClusterID, "--action", "repair_private_default_route", "--yes")
			if scenario.exitCode == 0 {
				if runError != nil {
					t.Fatalf("expected success, got %v", runError)
				}
				assertContainsAll(t, stdout, []string{scenario.says})
				return
			}
			requireUpgradesExit(t, runError, scenario.exitCode)
			assertContainsAll(t, runError.Error(), []string{scenario.says})
		})
	}
}

func TestStacksMap(t *testing.T) {
	path := "/api/v1/clusters/" + testClusterID + "/namespace-stack-map"
	recorder := newUpgradesPlatform(t, map[string]string{"GET " + path: `{"namespaces":["shop"],"summary":{"nodes":12,"edges":9},
		"stacks":[{"name":"shop","deploy_wave":2,"reason":"they serve one application","members":[
			{"name":"web","kind":"manifest","namespace":"shop","parents":[{"name":"cache","kind":"addon"}]},{"name":"cache","kind":"addon","namespace":"shop","parents":[]}]}],
		"groups":[{"name":"web","status":"not_carried","reason":"a controller makes them","nodes":["a","b"]}],
		"questions":[{"question":"Is StorageClass fast in place?","proposed":"yes"}],"not_read":[{"api_version":"v1","kind":"Secret","reason":"forbidden"}]}`})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "stacks", "map", "--namespace", "shop,billing", "--stack", "shop")
	if runError != nil {
		t.Fatalf("map failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"12 objects, 9 connections", "deploy wave 2", "they serve one application", "cache",
		"web (2 objects, not carried): a controller makes them", "the map assumes: yes", "forbidden"})
	if query := requestsTo(recorder, "GET", path)[0].query; query != "include_graph=false&namespace=shop&namespace=billing&stack=shop" {
		t.Fatalf("unexpected query %q", query)
	}
	recorder.responses["GET "+path] = `{"namespaces":["shop"],"stacks":[],"not_read":[{"api_version":"apps/v1","kind":"Deployment","reason":"forbidden"}]}`
	stdout, _, runError = runUpgradesCommand(t, "cluster", "stacks", "map", "--namespace", "shop")
	if runError != nil {
		t.Fatalf("map failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"no Stack from what could be read", "there may be more"})
	for _, flags := range [][]string{{}, {"--namespace", "shop", "--graph"}} {
		_, _, runError = runUpgradesCommand(t, append([]string{"cluster", "stacks", "map"}, flags...)...)
		requireUpgradesExit(t, runError, exitUsage)
	}
	delete(recorder.responses, "GET "+path)
	_, _, runError = runUpgradesCommand(t, "cluster", "stacks", "map", "--namespace", "shop")
	requireUpgradesExit(t, runError, exitNotFound)
}

func TestStacksCreateProfiles(t *testing.T) {
	planPath := "/api/v1/clusters/" + testClusterID + "/namespace-stack-plan"
	profilesPath := "/api/v1/clusters/" + testClusterID + "/namespace-stack-profiles"
	plan := `{"plan_digest":"sha256:one","ready":true,"namespaces":["shop"],"stacks":[{"name":"shop"},{"name":"cache"}],
		"parameters":[{"id":"hostname/shop","kind":"hostname","value":"shop.example.com","accepted":true}],"questions":[]}`
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + planPath: plan,
		"POST " + profilesPath: `{"profiles":[
			{"stack":"shop","name":"web-shop","outcome":"created","draft_id":"d1","existing_profile_id":"p1","parameters":[{"name":"db_password","type":"secret","required":true}],
			 "waits_outside":[{"name":"cache","kind":"addon"}],"warnings":["check the hostname"]},
			{"stack":"cache","name":"cache","outcome":"created","draft_id":"d2","parameters":[],"waits_outside":[],"warnings":[]}]}`,
	})
	create := []string{"cluster", "stacks", "create-profiles", "--namespace", "shop", "--parameter", "hostname/shop", "--name", "shop=web-shop"}

	answerPrompts(t, "n\n")
	_, stderr, runError := runUpgradesCommand(t, create...)
	requireUpgradesExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"2 stack profile drafts", "shop, cache", "sha256:one", "shop.example.com"})
	if len(requestsTo(recorder, "POST", profilesPath)) != 0 {
		t.Fatal("a declined write must send nothing")
	}

	stdout, _, runError := runUpgradesCommand(t, append(create, "--yes", "--plan-digest", "sha256:one")...)
	if runError != nil {
		t.Fatalf("create-profiles failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"draft d1 of profile web-shop, as its next version", "db_password (secret)", "waiting for addon cache", "check the hostname"})
	body := requestsTo(recorder, "POST", profilesPath)[0].body
	names, _ := body["profile_names"].(map[string]any)
	answers, _ := body["answers"].(map[string]any)
	parameters, _ := answers["parameters"].([]any)
	if body["plan_digest"] != "sha256:one" || names["shop"] != "web-shop" || len(parameters) != 1 || parameters[0] != "hostname/shop" {
		t.Fatalf("unexpected body: %+v", body)
	}

	for _, scenario := range []struct {
		extra    []string
		exitCode int
	}{
		{[]string{"--yes"}, exitUsage},
		{[]string{"--yes", "--plan-digest", "sha256:other"}, exitBlocked},
		{[]string{"--yes", "--plan-digest", "sha256:one", "--name", "absent=x"}, exitUsage},
		{[]string{"--yes", "--plan-digest", "sha256:one", "--name", "shop"}, exitUsage},
	} {
		_, _, runError = runUpgradesCommand(t, append(append([]string{}, create...), scenario.extra...)...)
		requireUpgradesExit(t, runError, scenario.exitCode)
	}
	if writes := requestsTo(recorder, "POST", profilesPath); len(writes) != 1 {
		t.Fatalf("a refused run must write nothing: %+v", writes)
	}

	recorder.responses["POST "+profilesPath] = `{"detail":"Written.","profiles":[{"stack":"shop","name":"web-shop","outcome":"created","draft_id":"d1"}]}`
	stdout, _, runError = runUpgradesCommand(t, append(create, "--yes", "--plan-digest", "sha256:one")...)
	if runError != nil || !strings.Contains(stdout, "Written.") {
		t.Fatalf("a detail beside drafts that were all written is a note, got %v", runError)
	}

	recorder.statuses["POST "+profilesPath] = http.StatusInternalServerError
	recorder.responses["POST "+profilesPath] = `{"detail":"The write stopped.","profiles":[
		{"stack":"shop","name":"web-shop","outcome":"created","draft_id":"d1"},{"stack":"cache","name":"cache","outcome":"not_attempted","failure":"The write stopped before it."}]}`
	stdout, _, runError = runUpgradesCommand(t, append(create, "--yes", "--plan-digest", "sha256:one")...)
	requireUpgradesExit(t, runError, exitError)
	assertContainsAll(t, stdout, []string{"draft d1", "Stack cache: not written. The write stopped before it."})
	assertContainsAll(t, runError.Error(), []string{"wrote 1 of 2"})

	recorder.responses["POST "+profilesPath] = `{"profiles":[{"stack":"shop","outcome":"failed","failure":"Treat it as not written."}]}`
	stdout, _, _ = runUpgradesCommand(t, append(create, "--yes", "--plan-digest", "sha256:one")...)
	assertContainsAll(t, stdout, []string{"Stack shop: writing failed. Treat it as not written."})
}

func TestUpgradesWritesWithAnUnreadableAnswerAreNotFailures(t *testing.T) {
	promptsNotInteractive(t)
	planPath := upgradeParityPrefix + "/upgrade-plans/" + upgradeParityPlanID
	stacksPath := "/api/v1/clusters/" + testClusterID + "/namespace-stack-"
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + upgradeParityPrefix + "/upgrade-plans":     "",
		"POST " + planPath + "/pause":                        "",
		"POST " + planPath + "/resume":                       "",
		"POST " + planPath + "/cancel":                       "",
		"PUT " + upgradeParityPrefix + "/k8s-upgrade-policy": "",
		"POST " + upgradeParityPrefix + "/bastion/harden":    "",
		"POST " + stacksPath + "plan":                        `{"plan_digest":"sha256:one","ready":true,"stacks":[{"name":"shop"}]}`,
		"POST " + stacksPath + "profiles":                    "",
		"GET " + planPath:                                    "",
	})
	for _, scenario := range []struct {
		arguments []string
		check     string
	}{
		{[]string{"upgrade", "plan", "create", testClusterID, "v1.36.5", "--yes"}, "ankra cluster upgrade plan list"},
		{[]string{"upgrade", "plan", "pause", testClusterID, upgradeParityPlanID}, "ankra cluster upgrade plan get"},
		{[]string{"upgrade", "plan", "resume", testClusterID, upgradeParityPlanID, "--yes"}, "ankra cluster upgrade plan get"},
		{[]string{"upgrade", "plan", "cancel", testClusterID, upgradeParityPlanID, "--yes"}, "ankra cluster upgrade plan get"},
		{[]string{"upgrade", "policy", "set", testClusterID, "--default-window"}, "ankra cluster upgrade policy get"},
		{[]string{"hetzner", "bastion", "harden", testClusterID, "--yes"}, "ankra cluster operations list"},
		{[]string{"stacks", "create-profiles", "--namespace", "shop", "--yes", "--plan-digest", "sha256:one"}, "ankra stack-profiles drafts list"},
	} {
		_, _, runError := runUpgradesCommand(t, append([]string{"cluster"}, scenario.arguments...)...)
		requireUpgradesExit(t, runError, exitError)
		assertContainsAll(t, runError.Error(), []string{"may or may not have been done", scenario.check})
	}
	_, _, runError := runUpgradesCommand(t, "cluster", "upgrade", "plan", "get", testClusterID, upgradeParityPlanID)
	if runError == nil || strings.Contains(runError.Error(), "may or may not") || len(requestsTo(recorder, "GET", planPath)) != 1 {
		t.Fatalf("a read changes nothing, so its outcome is not in doubt: %v", runError)
	}
}
