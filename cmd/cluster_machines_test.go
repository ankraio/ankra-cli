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

func TestClusterMachinesInventoryDoesNotGuessFromAnUnreadableNodeList(t *testing.T) {
	rows := `"rows":[{"name":"worker-1","resource_id":"` + presentID + `","role":"worker","classification":"consistent"},
		{"name":"worker-4","resource_id":"r-4","role":"worker","node":"unknown","classification":"consistent","reason":"the node list cannot say"},
		{"name":"worker-2","resource_id":"r-2","role":"worker","classification":"no_node"},
		{"name":"bastion-1","resource_id":"r-3","role":"bastion","node":"not_applicable","classification":"consistent"},
		{"name":"worker-3","resource_id":"` + goneMachineID + `","role":"worker","classification":"phantom"}],"retirable_resource_ids":["` + goneMachineID + `"]}}`
	recorder := newUpgradesPlatform(t, map[string]string{"POST " + machinesPath: `{"completed":true,"report":{"node_list":"unknown",` + rows})
	found := func() map[string]string {
		stdout, _, runError := runUpgradesCommand(t, "cluster", "machines", "inventory", testClusterID)
		if runError != nil {
			t.Fatalf("inventory failed: %v", runError)
		}
		assertContainsAll(t, stdout, []string{"1 can be retired"})
		lines := map[string]string{}
		for _, line := range strings.Split(stdout, "\n") {
			for _, name := range []string{"worker-1", "worker-2", "worker-3", "worker-4", "bastion-1"} {
				if strings.Contains(line, name) {
					lines[name] = line
				}
			}
		}
		return lines
	}
	unread := found()
	recorder.responses["POST "+machinesPath] = `{"completed":true,"report":{"node_list":"fresh",` + rows
	fresh := found()
	for name, want := range map[string][2]string{
		"worker-1":  {"not known", "as expected"},
		"worker-2":  {"not known", "runs, but is not a node"},
		"worker-3":  {"gone at the provider", "gone at the provider"},
		"worker-4":  {"not known", "not known"},
		"bastion-1": {"as expected", "as expected"},
	} {
		if !strings.Contains(unread[name], want[0]) || !strings.Contains(fresh[name], want[1]) {
			t.Errorf("%s: unreadable list %q, fresh list %q, want %v", name, unread[name], fresh[name], want)
		}
	}
}

func TestClusterMachinesRetireThatFailsPartWaySaysWhatBecameOfEachRecord(t *testing.T) {
	report := `"report":{"rows":[{"resource_id":"` + goneMachineID + `","retired":true},{"resource_id":"` + twinMachineID + `","retired":false,"reason":"the provider still has the machine"}]}`
	recorder := newUpgradesPlatform(t, map[string]string{
		"POST " + machinesPath:             machinesReport,
		"POST " + machinesPath + "/retire": `{"operation_id":"op-2","status":"failed","completed":true,"error_excerpt":"the run stopped",` + report + `}`,
	})
	retire := []string{"cluster", "machines", "retire", testClusterID, "worker-3", twinMachineID, unlistedID, "--yes"}
	stdout, _, runError := runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"the retirement failed: the run stopped"})
	assertContainsAll(t, stdout, []string{"Retired the record of worker-3.", "twin: not retired, the provider still has the machine", unlistedID + ": not known"})

	stdout, _, runError = runUpgradesCommand(t, append(retire, "-o", "json")...)
	requireUpgradesExit(t, runError, exitError)
	if strings.Contains(stdout, "Retired the record") {
		t.Fatalf("-o json carries prose:\n%s", stdout)
	}

	recorder.responses["POST "+machinesPath+"/retire"] = `{"operation_id":"op-2","status":"failed","completed":true,"error_excerpt":"no credential"}`
	stdout, _, runError = runUpgradesCommand(t, retire...)
	requireUpgradesExit(t, runError, exitError)
	if stdout != "" {
		t.Fatalf("a run without a report printed %q", stdout)
	}
}
