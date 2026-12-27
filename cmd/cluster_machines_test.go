package cmd

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	machinesPath   = "/api/v1/clusters/hetzner/" + testClusterID + "/machine-inventory"
	goneMachineID  = "0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	twinMachineID  = "0b7c4d42-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	presentID      = "0b7c4d43-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	unlistedID     = "0b7c4d44-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	machinesReport = `{"operation_id":"op-1","status":"success","completed":true,"report":{"rows_total":5,"rows_listed":4,"node_list":"fresh",
		"rows":[{"name":"worker-3","resource_id":"` + goneMachineID + `","role":"worker","node_group":"pool","machine_id":"4711","classification":"phantom","reason":"the provider answers 404"},
		{"name":"worker-1","resource_id":"` + presentID + `","role":"worker","machine_id":"4712","classification":"consistent","reason":""},
		{"name":"twin","resource_id":"` + twinMachineID + `","role":"worker","classification":"gone_kept"},
		{"name":"twin","resource_id":"0b7c4d45-5f6a-4b8c-9d0e-1f2a3b4c5d6e","role":"worker","classification":"a_word_of_tomorrow"}],
		"retirable_resource_ids":["` + goneMachineID + `","` + twinMachineID + `","` + unlistedID + `"],"nodes_without_row":["stray-node"]}}`
)

func retiredReport(rows string) string {
	return `{"operation_id":"op-2","status":"success","completed":true,"report":{"requested":1,"rows":[` + rows + `]}}`
}

func TestClusterMachinesInventory(t *testing.T) {
	recorder := newUpgradesPlatform(t, map[string]string{"POST " + machinesPath: machinesReport})
	stdout, _, runError := runUpgradesCommand(t, "cluster", "machines", "inventory", testClusterID)
	if runError != nil {
		t.Fatalf("inventory failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"worker-3", "4711", "gone at the provider", "the provider answers 404", "as expected",
		"a_word_of_tomorrow", "Showing 4 of 5 machines.", "stray-node", "3 can be retired"})
	if strings.Contains(stdout, "could not be read") {
		t.Fatalf("a fresh node list was called unreadable:\n%s", stdout)
	}

	for answer, exit := range map[string]int{
		`{"operation_id":"op-1","status":"running","completed":false}`:                               exitWaitTimeout,
		`{"operation_id":"op-1","status":"failed","completed":true,"error_excerpt":"no credential"}`: exitError,
		`{"operation_id":"op-1","status":"success","completed":true}`:                                exitError,
	} {
		recorder.responses["POST "+machinesPath] = answer
		for _, output := range [][]string{nil, {"-o", "json"}} {
			_, _, runError = runUpgradesCommand(t, append([]string{"cluster", "machines", "inventory", testClusterID}, output...)...)
			requireUpgradesExit(t, runError, exit)
		}
	}

	recorder.responses["POST "+machinesPath] = `{"completed":true,"report":{"node_list":"unknown","rows":[]}}`
	stdout, _, runError = runUpgradesCommand(t, "cluster", "machines", "inventory", testClusterID)
	if runError != nil {
		t.Fatalf("inventory failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"no machine on record", "node list could not be read"})
}

func TestClusterMachinesRetireAsksAndSendsTheRecords(t *testing.T) {
	retirePath := machinesPath + "/retire"
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + machinesPath: machinesReport,
		"POST " + retirePath:   retiredReport(`{"name":"worker-3","resource_id":"` + goneMachineID + `","retired":true,"reason":"gone"}`),
	})
	retire := []string{"cluster", "machines", "retire", testClusterID, "worker-3"}

	answerPrompts(t, "n\n")
	_, stderr, runError := runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"worker-3", "cannot be undone"})
	if len(requestsTo(recorder, "POST", retirePath)) != 0 {
		t.Fatal("a declined retirement was sent")
	}

	answerPrompts(t, "y\n")
	stdout, _, runError := runUpgradesCommand(t, append(retire, goneMachineID)...)
	if runError != nil {
		t.Fatalf("retire failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"Retired the record of worker-3."})
	sent, _ := requestsTo(recorder, "POST", retirePath)[0].body["resource_ids"].([]any)
	if !slices.Equal(sent, []any{goneMachineID}) {
		t.Fatalf("resource_ids = %v, want the one record once", sent)
	}

	recorder.responses["POST "+retirePath] = retiredReport(`{"resource_id":"` + unlistedID + `","retired":true}`)
	if _, _, runError = runUpgradesCommand(t, "cluster", "machines", "retire", testClusterID, unlistedID, "--yes"); runError != nil {
		t.Fatalf("a retirable record the report does not list: %v", runError)
	}
}

func TestClusterMachinesRetireRefusesBeforeItSends(t *testing.T) {
	promptsNotInteractive(t)
	retirePath := machinesPath + "/retire"
	recorder := newUpgradesPlatform(t, map[string]string{"POST " + machinesPath: machinesReport})
	for machine, exit := range map[string]int{
		"worker-1": exitBlocked, "worker-9": exitNotFound, "twin": exitUsage,
	} {
		_, _, runError := runUpgradesCommand(t, "cluster", "machines", "retire", testClusterID, "worker-3", machine, "--yes")
		requireUpgradesExit(t, runError, exit)
	}
	_, _, runError := runUpgradesCommand(t, "cluster", "machines", "retire", testClusterID, "worker-3")
	requireUpgradesExit(t, runError, exitUsage)

	recorder.responses["POST "+machinesPath] = `{"operation_id":"op-1","completed":false}`
	_, _, runError = runUpgradesCommand(t, "cluster", "machines", "retire", testClusterID, "worker-3", "--yes")
	requireUpgradesExit(t, runError, exitWaitTimeout)
	assertContainsAll(t, runError.Error(), []string{"nothing was retired"})
	if len(requestsTo(recorder, "POST", retirePath)) != 0 {
		t.Fatal("a refused retirement was sent")
	}
}

func TestClusterMachinesRetireSaysWhatWasNotRetired(t *testing.T) {
	retirePath := machinesPath + "/retire"
	recorder := newUpgradesPlatform(t, map[string]string{"POST " + machinesPath: machinesReport})
	retire := []string{"cluster", "machines", "retire", testClusterID, "worker-3", "--yes"}
	for answer, want := range map[string]string{
		retiredReport(`{"resource_id":"` + goneMachineID + `","retired":false,"reason":"the provider still has the machine"}`): "the provider still has the machine",
		retiredReport(`{"resource_id":"` + goneMachineID + `"}`):                                                               "did not say what became of it",
		retiredReport(``): "did not say what became of it",
	} {
		recorder.responses["POST "+retirePath] = answer
		for _, output := range [][]string{nil, {"-o", "json"}} {
			_, _, runError := runUpgradesCommand(t, append(retire, output...)...)
			requireUpgradesExit(t, runError, exitBlocked)
			assertContainsAll(t, runError.Error(), []string{"1 of 1 machines not retired", want})
		}
	}

	recorder.responses["POST "+retirePath] = `{"operation_id":"op-2","completed":false}`
	_, _, runError := runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitWaitTimeout)

	recorder.statuses["POST "+retirePath] = http.StatusInternalServerError
	recorder.responses["POST "+retirePath] = `{"detail":"Internal server error"}`
	_, _, runError = runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"the outcome is unknown", "ankra cluster machines inventory"})

	recorder.statuses["POST "+retirePath] = http.StatusConflict
	recorder.responses["POST "+retirePath] = `{"detail":"A machine row retirement is already running for this cluster."}`
	_, _, runError = runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitError)
	if strings.Contains(runError.Error(), "outcome is unknown") {
		t.Fatalf("a refusal is a known outcome: %v", runError)
	}
}
