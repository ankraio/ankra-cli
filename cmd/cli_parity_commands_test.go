package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ankra/internal/client"
)

// The commands that give the CLI the operations MCP already had
// (ankra-hq41xb.4): alert definitions and triggers, etcd membership, the
// rolling OS patch lane, typed storage writes and the billing standing and
// wallet. Each runs through rootCmd against a recording mock.

type cliParityMock struct {
	alertRules       []client.AlertRule
	listOptions      *client.ListAlertRulesOptions
	createdBodies    []map[string]any
	deletedAlerts    []string
	testedAlerts     []string
	alertTestResult  *client.AlertRuleTestResult
	alertTestError   error
	lastTestReads    []string
	alertLastTest    *client.AlertRuleLastTest
	alertLastError   error
	enabledCalls     map[string]bool
	snoozeMinutes    int
	alertRulesError  error
	etcdProviders    []string
	removedMembers   []string
	etcdError        error
	policyUpdates    []client.OSPatchPolicyUpdate
	nodePolicyCalls  []client.NodeOSPolicyRequest
	appliedManifests []map[string]any
	deletedResources []client.DeleteResourceRequest
	volumePhase      string
	standing         *client.BillingStanding
	wallet           *client.Wallet
	walletError      error
}

func (m *cliParityMock) GetCluster(name string) (client.ClusterListItem, error) {
	return client.ClusterListItem{ID: testClusterID, Name: name}, nil
}

func (m *cliParityMock) ListAlertRules(options client.ListAlertRulesOptions) (*client.AlertRuleList, error) {
	m.listOptions = &options
	if m.alertRulesError != nil {
		return nil, m.alertRulesError
	}
	return &client.AlertRuleList{Items: m.alertRules,
		Pagination: client.Pagination{Page: 1, TotalPages: 1, TotalCount: len(m.alertRules)}}, nil
}

func (m *cliParityMock) CreateAlertRule(definition map[string]any) (*client.AlertRule, error) {
	m.createdBodies = append(m.createdBodies, definition)
	name, _ := definition["name"].(string)
	return &client.AlertRule{ID: "alert-1", Name: name}, nil
}

func (m *cliParityMock) DeleteAlertRule(alertID string) (*client.AlertRuleDeleteResult, error) {
	m.deletedAlerts = append(m.deletedAlerts, alertID)
	return &client.AlertRuleDeleteResult{Success: true}, nil
}

func (m *cliParityMock) TestAlertRule(ctx context.Context, alertID string) (*client.AlertRuleTestResult, error) {
	m.testedAlerts = append(m.testedAlerts, alertID)
	if m.alertTestError != nil {
		return nil, m.alertTestError
	}
	return m.alertTestResult, nil
}

func (m *cliParityMock) SetAlertRuleEnabled(alertID string, enabled bool) (*client.AlertRule, error) {
	if m.enabledCalls == nil {
		m.enabledCalls = map[string]bool{}
	}
	m.enabledCalls[alertID] = enabled
	return &client.AlertRule{ID: alertID, Name: "disk", Enabled: enabled}, nil
}

func (m *cliParityMock) SnoozeAlertTrigger(alertID string, triggerID string, durationMinutes int, notes string) (map[string]any, error) {
	m.snoozeMinutes = durationMinutes
	return map[string]any{"id": triggerID}, nil
}

func (m *cliParityMock) GetEtcdMembers(ctx context.Context, provider string, clusterID string, nodeID string) (*client.NodeMaintenanceResult, error) {
	m.etcdProviders = append(m.etcdProviders, provider)
	if m.etcdError != nil {
		return nil, m.etcdError
	}
	return &client.NodeMaintenanceResult{OperationID: "operation-1", Status: "success", Completed: true,
		Report: map[string]any{"members": []any{}}}, nil
}

func (m *cliParityMock) RemoveEtcdMember(ctx context.Context, provider string, clusterID string, nodeID string, memberID string) (*client.NodeMaintenanceResult, error) {
	m.etcdProviders = append(m.etcdProviders, provider)
	m.removedMembers = append(m.removedMembers, memberID)
	return &client.NodeMaintenanceResult{OperationID: "operation-2", Status: "success", Completed: true}, nil
}

func (m *cliParityMock) SetOSPatchPolicy(ctx context.Context, provider string, clusterID string, update client.OSPatchPolicyUpdate) (map[string]any, error) {
	m.policyUpdates = append(m.policyUpdates, update)
	return map[string]any{"enabled": true}, nil
}

func (m *cliParityMock) ApplyNodeOSPolicy(ctx context.Context, provider string, clusterID string, request client.NodeOSPolicyRequest) (*client.NodeMaintenanceResult, error) {
	m.nodePolicyCalls = append(m.nodePolicyCalls, request)
	return &client.NodeMaintenanceResult{OperationID: "operation-3", Status: "running"}, nil
}

func (m *cliParityMock) ApplyResource(clusterID string, request client.ApplyResourceRequest) (*client.ResourceMutationResponse, error) {
	m.appliedManifests = append(m.appliedManifests, request.Manifest)
	return &client.ResourceMutationResponse{Status: "success"}, nil
}

func (m *cliParityMock) DeleteResource(clusterID string, request client.DeleteResourceRequest) (*client.ResourceMutationResponse, error) {
	m.deletedResources = append(m.deletedResources, request)
	return &client.ResourceMutationResponse{Status: "success"}, nil
}

func (m *cliParityMock) GetResources(clusterID string, request client.GetResourcesRequest) (*client.GetResourcesResponse, error) {
	response := &client.GetResourcesResponse{}
	for _, item := range request.ResourceRequests {
		name := item.Name
		response.ResourceResponses = append(response.ResourceResponses, client.ResourceResponseItem{
			Status: "success", Kind: item.Kind, Name: &name,
			Items: []interface{}{map[string]interface{}{
				"status": map[string]interface{}{"phase": m.volumePhase},
				"spec":   map[string]interface{}{"claimRef": map[string]interface{}{"namespace": "prod", "name": "data-db-0"}},
			}},
		})
	}
	return response, nil
}

func (m *cliParityMock) GetBillingStanding() (*client.BillingStanding, error) {
	return m.standing, nil
}

func (m *cliParityMock) GetWallet() (*client.Wallet, error) {
	return m.wallet, m.walletError
}

// runParityCommand runs the command at args through rootCmd with input on
// stdin, its flags (and the cluster flags) reset before and after.
func runParityCommand(t *testing.T, mock *cliParityMock, input string, args ...string) (string, error) {
	t.Helper()
	withTempHome(t)
	if found, _, findError := rootCmd.Find(args); findError == nil {
		resetTreeFlags(t, found)
		t.Cleanup(func() { resetTreeFlags(t, found) })
	}
	return runWithInput(t, mock, input, args...)
}

func TestAlertsRulesListSendsTheFiltersAndRendersEachDefinition(t *testing.T) {
	mock := &cliParityMock{alertRules: []client.AlertRule{{ID: "alert-1", Name: "node-disk", Severity: "critical", Enabled: true}}}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "list", "--enabled", "--severity", "critical")
	if runError != nil {
		t.Fatalf("list failed: %v\n%s", runError, output)
	}
	if mock.listOptions == nil || mock.listOptions.Enabled == nil || !*mock.listOptions.Enabled || mock.listOptions.Severity != "critical" {
		t.Fatalf("list options = %+v, want enabled and severity critical", mock.listOptions)
	}
	if !strings.Contains(output, "node-disk") || !strings.Contains(output, "alert-1") {
		t.Errorf("the definition is not listed:\n%s", output)
	}
}

func TestAlertsRulesListWithoutThePermissionExitsSeven(t *testing.T) {
	mock := &cliParityMock{alertRulesError: &client.PermissionDeniedError{Permission: "alerts.read"}}
	_, runError := runParityCommand(t, mock, "", "alerts", "rules", "list")
	if exitCodeFor(runError) != exitForbidden {
		t.Fatalf("exit code = %d (%v), want %d", exitCodeFor(runError), runError, exitForbidden)
	}
}

func TestAlertsRulesCreateSendsTheFileAsTheBody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alert.yaml")
	document := "name: node-disk\nenabled: true\nrules:\n  - name: disk\n    resource_type: node\n    conditions: []\n"
	if writeError := os.WriteFile(path, []byte(document), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &cliParityMock{}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "create", "-f", path, "-o", "json")
	if runError != nil {
		t.Fatalf("create failed: %v\n%s", runError, output)
	}
	if len(mock.createdBodies) != 1 || mock.createdBodies[0]["name"] != "node-disk" || mock.createdBodies[0]["rules"] == nil {
		t.Fatalf("create body = %+v", mock.createdBodies)
	}
	var created map[string]any
	if decodeError := json.Unmarshal([]byte(output), &created); decodeError != nil || created["id"] != "alert-1" {
		t.Errorf("-o json is not the created definition: %v\n%s", decodeError, output)
	}
}

func TestAlertsRulesCreateRefusesADefinitionWithoutAName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alert.json")
	if writeError := os.WriteFile(path, []byte(`{"enabled": true}`), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "", "alerts", "rules", "create", "-f", path)
	if exitCodeFor(runError) != exitUsage || len(mock.createdBodies) != 0 {
		t.Fatalf("exit %d (%v) with %d creates, want a usage error and nothing sent", exitCodeFor(runError), runError, len(mock.createdBodies))
	}
}

func TestAlertsRulesDeleteDeclinedSendsNothing(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "n\n", "alerts", "rules", "delete", "alert-1")
	if !errors.Is(runError, errCancelled) || len(mock.deletedAlerts) != 0 {
		t.Fatalf("decline: error %v, deletes %v; want errCancelled and none", runError, mock.deletedAlerts)
	}
	_, runError = runParityCommand(t, mock, "", "alerts", "rules", "delete", "alert-1", "--yes")
	if runError != nil || len(mock.deletedAlerts) != 1 {
		t.Fatalf("--yes: error %v, deletes %v", runError, mock.deletedAlerts)
	}
}

func alertTestOutcome(name string, statusCode int, failure string) client.AlertRuleTestOutcome {
	outcome := client.AlertRuleTestOutcome{DestinationID: "place-" + name, DestinationName: name,
		Success: statusCode >= 200 && statusCode < 300}
	if statusCode != 0 {
		outcome.StatusCode = &statusCode
	}
	if failure != "" {
		outcome.Error = &failure
	}
	return outcome
}

func TestAlertsRulesTestDeclinedSendsNothing(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "n\n", "alerts", "rules", "test", "alert-1")
	if !errors.Is(runError, errCancelled) || len(mock.testedAlerts) != 0 {
		t.Fatalf("decline: error %v, tests %v; want errCancelled and none", runError, mock.testedAlerts)
	}
}

func TestAlertsRulesTestSaysWhatEachPlaceAnswered(t *testing.T) {
	kept := true
	mock := &cliParityMock{alertTestResult: &client.AlertRuleTestResult{
		Success: true, NotificationsSent: 2,
		Results: []client.AlertRuleTestOutcome{alertTestOutcome("#platform", 200, ""), alertTestOutcome("Pager relay", 204, "")},
		Skipped: []client.AlertRuleTestSkipped{
			{DestinationID: "place-old", DestinationName: "#old", Reason: "disabled"},
			{DestinationID: "place-new", DestinationName: "", Reason: "a reason this CLI does not know"},
		},
		Recorded: &kept,
	}}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
	if runError != nil {
		t.Fatalf("a test every place accepted must succeed: %v", runError)
	}
	if len(mock.testedAlerts) != 1 || mock.testedAlerts[0] != "alert-1" {
		t.Fatalf("tests sent = %v, want one of alert-1", mock.testedAlerts)
	}
	for _, want := range []string{
		"#platform accepted the test (HTTP 200).",
		"Pager relay accepted the test (HTTP 204).",
		"#old was not sent the test: it is switched off.",
		"place-new was not sent the test.",
		"Ankra kept this result as the alert's last test.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "a reason this CLI does not know") {
		t.Errorf("a reason the CLI does not know must not be printed as words:\n%s", output)
	}
}

func TestAlertsRulesTestExitsNonZeroWhenAPlaceDidNotAccept(t *testing.T) {
	mock := &cliParityMock{alertTestResult: &client.AlertRuleTestResult{
		Success: false, NotificationsSent: 1, NotificationsFailed: 2,
		Results: []client.AlertRuleTestOutcome{
			alertTestOutcome("#platform", 200, ""),
			alertTestOutcome("#gone", 404, "channel_not_found"),
			alertTestOutcome("Pager relay", 0, "The destination did not answer in time."),
		},
	}}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "2 of 3 places did not accept the test") {
		t.Fatalf("error = %v, want 2 of 3 places did not accept", runError)
	}
	if got := exitCodeFor(runError); got != exitError {
		t.Errorf("exit code = %d, want %d", got, exitError)
	}
	for _, want := range []string{
		"#platform accepted the test (HTTP 200).",
		"#gone did not accept the test (HTTP 404).",
		"Pager relay gave no answer: The destination did not answer in time. It may or may not have received the test.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	// A platform that keeps no tests says nothing about keeping this one, and neither does the CLI.
	if strings.Contains(output, "last test") {
		t.Errorf("nothing was said about keeping the result, so nothing may be printed about it:\n%s", output)
	}
}

func TestAlertsRulesTestSentNowhereIsAFailureThatSaysWhy(t *testing.T) {
	mock := &cliParityMock{alertTestResult: &client.AlertRuleTestResult{
		Success: false, Message: "No webhooks are linked to this alert. Add a webhook in the alert settings first.",
	}}
	_, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "the test was sent nowhere: No webhooks are linked to this alert") {
		t.Fatalf("no place linked: error = %v", runError)
	}
	mock.alertTestResult = &client.AlertRuleTestResult{Success: true,
		Skipped: []client.AlertRuleTestSkipped{{DestinationID: "place-old", DestinationName: "#old", Reason: "disabled"}}}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "every place this alert sends to is switched off") {
		t.Fatalf("every place switched off: error = %v", runError)
	}
	if !strings.Contains(output, "#old was not sent the test: it is switched off.") {
		t.Errorf("the skipped place is still named:\n%s", output)
	}
}

func TestAlertsRulesTestJSONIsThePlatformAnswerEvenOnFailure(t *testing.T) {
	mock := &cliParityMock{alertTestResult: &client.AlertRuleTestResult{
		Success: false, NotificationsFailed: 1, Errors: []string{},
		Results: []client.AlertRuleTestOutcome{alertTestOutcome("#gone", 404, "channel_not_found")},
	}}
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes", "-o", "json")
	if runError == nil {
		t.Fatal("a place that did not accept the test must exit non-zero in JSON too")
	}
	// The runner captures stderr after stdout, so the document is the first value and cobra's error line follows it.
	var decoded map[string]any
	if decodeError := json.NewDecoder(strings.NewReader(output)).Decode(&decoded); decodeError != nil {
		t.Fatalf("the output does not start with the JSON document: %v\n%s", decodeError, output)
	}
	results, _ := decoded["results"].([]any)
	if len(results) != 1 || results[0].(map[string]any)["webhook_name"] != "#gone" {
		t.Errorf("results = %v", decoded["results"])
	}
	// A platform that named no skipped place and said nothing about keeping the test: null, and no recorded key.
	if skipped, present := decoded["skipped"]; !present || skipped != nil {
		t.Errorf("skipped = %v (present %v), want null", skipped, present)
	}
	if _, present := decoded["recorded"]; present {
		t.Errorf("recorded must be absent when the platform did not say: %s", output)
	}
}

func TestAlertsRulesTestOnAPlatformWithoutTheRouteSaysNoTestWasSent(t *testing.T) {
	for _, statusCode := range []int{404, 405} {
		mock := &cliParityMock{alertTestError: &client.UnexpectedResponseError{StatusCode: statusCode}}
		_, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
		if runError == nil || !strings.Contains(runError.Error(), "does not send an alert test for the CLI yet") ||
			!strings.Contains(runError.Error(), "No test was sent") {
			t.Fatalf("HTTP %d from the router: error = %v", statusCode, runError)
		}
		if got := exitCodeFor(runError); got != exitError {
			t.Errorf("HTTP %d: exit code = %d, want %d and never the not-found code", statusCode, got, exitError)
		}
	}
	// An answer that never came is never "not sent".
	lost := &cliParityMock{alertTestError: &client.AlertRuleTestUnconfirmedError{Cause: context.DeadlineExceeded}}
	_, lostError := runParityCommand(t, lost, "", "alerts", "rules", "test", "alert-1", "--yes")
	if lostError == nil || !strings.Contains(lostError.Error(), "may or may not have been sent") ||
		strings.Contains(lostError.Error(), "No test was sent") || exitCodeFor(lostError) != exitError {
		t.Fatalf("a lost answer: error = %v, exit %d", lostError, exitCodeFor(lostError))
	}
	// The handler's own 404 names what it did not find: that is the alert, not the route.
	mock := &cliParityMock{alertTestError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Alert not found"}}
	_, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--yes")
	if runError == nil || strings.Contains(runError.Error(), "yet") || exitCodeFor(runError) != exitNotFound {
		t.Fatalf("an alert that does not exist: error = %v, exit %d", runError, exitCodeFor(runError))
	}
}

func (m *cliParityMock) GetAlertRuleLastTest(alertID string) (*client.AlertRuleLastTest, error) {
	m.lastTestReads = append(m.lastTestReads, alertID)
	if m.alertLastError != nil {
		return nil, m.alertLastError
	}
	if m.alertLastTest == nil {
		return &client.AlertRuleLastTest{}, nil
	}
	return m.alertLastTest, nil
}

func TestAlertsRulesTestLastReadsTheRecordAndSendsNothing(t *testing.T) {
	email := "mira@example.test"
	accepted, refused := 200, 500
	mock := &cliParityMock{alertLastTest: &client.AlertRuleLastTest{LastTest: &client.AlertRuleLastTestRecord{
		TestedAt:      "2026-12-23T21:04:11Z",
		TestedByEmail: &email,
		Results: []client.AlertRuleTestOutcome{
			{DestinationID: "w1", DestinationName: "on-call", Success: true, StatusCode: &accepted},
			{DestinationID: "w2", DestinationName: "finance", StatusCode: &refused},
		},
		Skipped: []client.AlertRuleTestSkipped{{DestinationID: "w3", DestinationName: "old-pager", Reason: "disabled"}},
	}}}

	// No --yes and no answer on stdin: a read asks nothing, and a place that refused that test does not fail it.
	output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--last")
	if runError != nil {
		t.Fatalf("reading the last test: %v", runError)
	}
	if len(mock.testedAlerts) != 0 || len(mock.lastTestReads) != 1 || mock.lastTestReads[0] != "alert-1" {
		t.Fatalf("tests sent %v, reads %v; want no test and one read of alert-1", mock.testedAlerts, mock.lastTestReads)
	}
	for _, want := range []string{
		"The last test of this alert on record was sent 2026-12-23T21:04:11Z by mira@example.test.",
		"on-call accepted the test (HTTP 200).",
		"finance did not accept the test (HTTP 500).",
		"old-pager was not sent the test: it is switched off.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "[y/N]") {
		t.Errorf("a read asked for confirmation:\n%s", output)
	}

	structured, structuredError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--last", "-o", "json")
	if structuredError != nil {
		t.Fatal(structuredError)
	}
	var document struct {
		LastTest *struct {
			TestedAt string `json:"tested_at"`
		} `json:"last_test"`
	}
	if decodeError := json.NewDecoder(strings.NewReader(structured)).Decode(&document); decodeError != nil ||
		document.LastTest == nil || document.LastTest.TestedAt != "2026-12-23T21:04:11Z" {
		t.Fatalf("-o json: %v, document %+v from:\n%s", decodeError, document, structured)
	}
}

func TestAlertsRulesTestLastTellsNoRecordFromAPlatformThatKeepsNone(t *testing.T) {
	// None on record is an answer, and the command succeeds.
	none := &cliParityMock{}
	output, runError := runParityCommand(t, none, "", "alerts", "rules", "test", "alert-1", "--last")
	if runError != nil || !strings.Contains(output, "No test of this alert is on record.") {
		t.Fatalf("none on record: error %v, output:\n%s", runError, output)
	}
	// A platform without the read is not an alert with no test on record.
	for _, statusCode := range []int{404, 405} {
		mock := &cliParityMock{alertLastError: &client.UnexpectedResponseError{StatusCode: statusCode}}
		output, runError := runParityCommand(t, mock, "", "alerts", "rules", "test", "alert-1", "--last")
		if runError == nil || !strings.Contains(runError.Error(), "does not keep alert tests yet") ||
			strings.Contains(output, "No test of this alert is on record") || exitCodeFor(runError) != exitError {
			t.Fatalf("HTTP %d from the router: error = %v, exit %d, output:\n%s", statusCode, runError, exitCodeFor(runError), output)
		}
	}
	// An answer that does not say is a failure, and an alert that does not exist keeps the not-found code.
	unreadable := &cliParityMock{alertLastError: client.ErrAlertRuleLastTestUnreadable}
	if _, runError := runParityCommand(t, unreadable, "", "alerts", "rules", "test", "alert-1", "--last"); runError == nil ||
		!errors.Is(runError, client.ErrAlertRuleLastTestUnreadable) {
		t.Fatalf("an answer with no last_test field: error = %v", runError)
	}
	missing := &cliParityMock{alertLastError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Alert not found"}}
	if _, runError := runParityCommand(t, missing, "", "alerts", "rules", "test", "alert-1", "--last"); runError == nil ||
		exitCodeFor(runError) != exitNotFound {
		t.Fatalf("an alert that does not exist: error = %v, exit %d", runError, exitCodeFor(runError))
	}
}

func TestAlertsRulesDisableAndEnableSetTheFlag(t *testing.T) {
	mock := &cliParityMock{}
	if _, runError := runParityCommand(t, mock, "", "alerts", "rules", "disable", "alert-1"); runError != nil {
		t.Fatal(runError)
	}
	if enabled, called := mock.enabledCalls["alert-1"]; !called || enabled {
		t.Fatalf("disable sent %v (called %v), want enabled=false", enabled, called)
	}
	if _, runError := runParityCommand(t, mock, "", "alerts", "rules", "enable", "alert-1"); runError != nil {
		t.Fatal(runError)
	}
	if !mock.enabledCalls["alert-1"] {
		t.Fatal("enable did not send enabled=true")
	}
}

func TestAlertsTriggersSnoozeRefusesANonPositiveDuration(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "", "alerts", "triggers", "snooze", "alert-1", "trigger-1", "--minutes", "0")
	if exitCodeFor(runError) != exitUsage || mock.snoozeMinutes != 0 {
		t.Fatalf("exit %d (%v), snoozed %d; want a usage error and no call", exitCodeFor(runError), runError, mock.snoozeMinutes)
	}
	if _, runError = runParityCommand(t, mock, "", "alerts", "triggers", "snooze", "alert-1", "trigger-1", "--minutes", "90"); runError != nil {
		t.Fatal(runError)
	}
	if mock.snoozeMinutes != 90 {
		t.Fatalf("snoozed %d minutes, want 90", mock.snoozeMinutes)
	}
}

func TestEtcdRemoveConfirmsAndCallsTheProvidersRoute(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "n\n", "cluster", "hetzner", "etcd", "remove", testClusterID, "node-1", "8e9e05c52164694d")
	if !errors.Is(runError, errCancelled) || len(mock.removedMembers) != 0 {
		t.Fatalf("decline: error %v, removals %v; want errCancelled and none", runError, mock.removedMembers)
	}
	output, runError := runParityCommand(t, mock, "", "cluster", "hetzner", "etcd", "remove", testClusterID, "node-1", "8e9e05c52164694d", "--yes")
	if runError != nil {
		t.Fatalf("remove failed: %v\n%s", runError, output)
	}
	if len(mock.removedMembers) != 1 || mock.removedMembers[0] != "8e9e05c52164694d" || mock.etcdProviders[0] != "hetzner" {
		t.Fatalf("removals %v on %v, want the member on hetzner", mock.removedMembers, mock.etcdProviders)
	}
}

func TestEtcdMembersWithoutCredentialsExitsSix(t *testing.T) {
	mock := &cliParityMock{etcdError: client.ErrUnauthorized}
	_, runError := runParityCommand(t, mock, "", "cluster", "ovh", "etcd", "members", testClusterID, "node-1")
	if exitCodeFor(runError) != exitAuth {
		t.Fatalf("exit code = %d (%v), want %d", exitCodeFor(runError), runError, exitAuth)
	}
}

func TestNodeMaintenanceCommandsFollowTheProvidersLanes(t *testing.T) {
	for _, testCase := range []struct {
		path      []string
		mustExist bool
	}{
		{[]string{"cluster", "hetzner", "etcd", "members"}, true},
		{[]string{"cluster", "scaleway", "os-patches", "run"}, true},
		{[]string{"cluster", "proxmox", "os-patches", "node-policy"}, true},
		{[]string{"cluster", "proxmox", "etcd"}, false},
		{[]string{"cluster", "proxmox", "os-patches", "run"}, false},
		{[]string{"cluster", "scaleway", "os-patches", "node-policy"}, true},
	} {
		found, remaining, findError := rootCmd.Find(testCase.path)
		exists := findError == nil && len(remaining) == 0 && found.Name() == testCase.path[len(testCase.path)-1]
		if exists != testCase.mustExist {
			t.Errorf("%s exists = %v, want %v", strings.Join(testCase.path, " "), exists, testCase.mustExist)
		}
	}
}

func TestOSPatchPolicySetSendsOnlyTheNamedSettings(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "", "cluster", "hetzner", "os-patches", "policy", "set", testClusterID,
		"--enable", "--window-days", "sat,sun", "--window-start-hour", "2")
	if runError != nil {
		t.Fatal(runError)
	}
	if len(mock.policyUpdates) != 1 {
		t.Fatalf("policy updates = %d, want 1", len(mock.policyUpdates))
	}
	update := mock.policyUpdates[0]
	if update.Enabled == nil || !*update.Enabled || update.WindowStartHourUTC == nil || *update.WindowStartHourUTC != 2 ||
		strings.Join(update.WindowDays, ",") != "sat,sun" {
		t.Errorf("update = %+v", update)
	}
	if update.CadenceDays != nil || update.WindowDurationHours != nil || update.IncludeStatefulNodes != nil {
		t.Errorf("a setting that was not named was sent: %+v", update)
	}

	_, runError = runParityCommand(t, mock, "", "cluster", "hetzner", "os-patches", "policy", "set", testClusterID)
	if exitCodeFor(runError) != exitUsage || len(mock.policyUpdates) != 1 {
		t.Fatalf("no flags: exit %d (%v), want a usage error and nothing sent", exitCodeFor(runError), runError)
	}
}

func TestNodeOSPolicyNeedsATargetAndConfirms(t *testing.T) {
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "", "cluster", "hetzner", "os-patches", "node-policy", testClusterID, "--yes")
	if exitCodeFor(runError) != exitUsage || len(mock.nodePolicyCalls) != 0 {
		t.Fatalf("no target: exit %d (%v), want a usage error and nothing sent", exitCodeFor(runError), runError)
	}
	output, runError := runParityCommand(t, mock, "", "cluster", "hetzner", "os-patches", "node-policy", testClusterID,
		"--all-nodes", "--revert", "--yes")
	if runError != nil {
		t.Fatalf("node-policy failed: %v\n%s", runError, output)
	}
	if len(mock.nodePolicyCalls) != 1 || !mock.nodePolicyCalls[0].AllNodes || !mock.nodePolicyCalls[0].Revert {
		t.Fatalf("node policy calls = %+v", mock.nodePolicyCalls)
	}
	if !strings.Contains(output, "Still running") {
		t.Errorf("an unfinished run should say how to follow it:\n%s", output)
	}
}

// Scaleway's nodes take the policy through the managed Public Gateway, which
// has no operating system, so its node-policy has no --include-bastion and a
// request with no node names the targets that remain.
func TestScalewayNodeOSPolicyCoversTheNodesOnly(t *testing.T) {
	command, _, findError := rootCmd.Find([]string{"cluster", "scaleway", "os-patches", "node-policy"})
	if findError != nil {
		t.Fatalf("locating scaleway node-policy: %v", findError)
	}
	if command.Flags().Lookup("include-bastion") != nil {
		t.Fatal("scaleway node-policy must not offer --include-bastion: the gateway takes no policy")
	}
	mock := &cliParityMock{}
	_, runError := runParityCommand(t, mock, "", "cluster", "scaleway", "os-patches", "node-policy", testClusterID, "--yes")
	if exitCodeFor(runError) != exitUsage || len(mock.nodePolicyCalls) != 0 ||
		strings.Contains(runError.Error(), "include-bastion") {
		t.Fatalf("no target: exit %d (%v), want a usage error naming --node and --all-nodes only", exitCodeFor(runError), runError)
	}
	output, runError := runParityCommand(t, mock, "", "cluster", "scaleway", "os-patches", "node-policy", testClusterID,
		"--all-nodes", "--yes")
	if runError != nil {
		t.Fatalf("node-policy failed: %v\n%s", runError, output)
	}
	if len(mock.nodePolicyCalls) != 1 || !mock.nodePolicyCalls[0].AllNodes || mock.nodePolicyCalls[0].IncludeBastion {
		t.Fatalf("node policy calls = %+v", mock.nodePolicyCalls)
	}
}

func TestStorageClassCreateAppliesTheManifestFromFlags(t *testing.T) {
	mock := &cliParityMock{}
	output, runError := runParityCommand(t, mock, "", "cluster", "storage-classes", "create", "fast",
		"--provisioner", "csi.hetzner.cloud", "--reclaim-policy", "Retain", "--parameter", "fsType=ext4", "--default",
		"--cluster", "prod")
	if runError != nil {
		t.Fatalf("create failed: %v\n%s", runError, output)
	}
	if len(mock.appliedManifests) != 1 {
		t.Fatalf("applied %d manifests, want 1", len(mock.appliedManifests))
	}
	manifest := mock.appliedManifests[0]
	parameters, _ := manifest["parameters"].(map[string]any)
	metadata, _ := manifest["metadata"].(map[string]any)
	if manifest["kind"] != "StorageClass" || manifest["provisioner"] != "csi.hetzner.cloud" ||
		manifest["reclaimPolicy"] != "Retain" || parameters["fsType"] != "ext4" || metadata["annotations"] == nil {
		t.Errorf("manifest = %+v", manifest)
	}

	_, runError = runParityCommand(t, mock, "", "cluster", "storage-classes", "create", "slow",
		"--provisioner", "csi.hetzner.cloud", "--reclaim-policy", "Keep", "--cluster", "prod")
	if exitCodeFor(runError) != exitUsage || len(mock.appliedManifests) != 1 {
		t.Fatalf("bad reclaim policy: exit %d (%v), want a usage error and nothing applied", exitCodeFor(runError), runError)
	}
}

func TestPersistentVolumeDeleteRefusesABoundVolumeUnlessForced(t *testing.T) {
	mock := &cliParityMock{volumePhase: "Bound"}
	_, runError := runParityCommand(t, mock, "", "cluster", "persistent-volumes", "delete", "pvc-1", "--yes", "--cluster", "prod")
	if exitCodeFor(runError) != exitBlocked || len(mock.deletedResources) != 0 {
		t.Fatalf("bound: exit %d (%v) with %d deletes, want exit %d and none", exitCodeFor(runError), runError, len(mock.deletedResources), exitBlocked)
	}
	if !strings.Contains(runError.Error(), "prod/data-db-0") {
		t.Errorf("the refusal should name the claim: %v", runError)
	}
	_, runError = runParityCommand(t, mock, "", "cluster", "persistent-volumes", "delete", "pvc-1", "--yes", "--force", "--cluster", "prod")
	if runError != nil || len(mock.deletedResources) != 1 || mock.deletedResources[0].Kind != "PersistentVolume" {
		t.Fatalf("--force: error %v, deletes %+v", runError, mock.deletedResources)
	}
}

func TestPersistentVolumeDeleteDeletesAReleasedVolume(t *testing.T) {
	mock := &cliParityMock{volumePhase: "Released"}
	_, runError := runParityCommand(t, mock, "", "cluster", "persistent-volumes", "delete", "pvc-1", "--yes", "--cluster", "prod")
	if runError != nil || len(mock.deletedResources) != 1 {
		t.Fatalf("released: error %v, deletes %+v", runError, mock.deletedResources)
	}
}

func TestOrgBillingStandingRendersTheStateAndJSON(t *testing.T) {
	mock := &cliParityMock{standing: &client.BillingStanding{State: "restricted", Restricted: true,
		GatedActions: []string{"create_cluster"}}}
	output, runError := runParityCommand(t, mock, "", "org", "billing", "standing")
	if runError != nil {
		t.Fatal(runError)
	}
	if !strings.Contains(output, "restricted") || !strings.Contains(output, "create_cluster") {
		t.Errorf("standing output:\n%s", output)
	}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "standing", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || decoded["state"] != "restricted" {
		t.Errorf("-o json: %v\n%s", decodeError, output)
	}
}

func TestOrgBillingWalletWithoutThePermissionExitsSeven(t *testing.T) {
	mock := &cliParityMock{walletError: &client.PermissionDeniedError{Permission: "billing.read"}}
	_, runError := runParityCommand(t, mock, "", "org", "billing", "wallet")
	if exitCodeFor(runError) != exitForbidden {
		t.Fatalf("exit code = %d (%v), want %d", exitCodeFor(runError), runError, exitForbidden)
	}
}

// The wallet states one balance, Credit left, which has already taken off the
// Ankra Cloud usage not invoiced yet. That usage is a row of its own, a cost and
// not a second balance, and a figure that is old or missing is named, never
// shown as no usage. The platform's note is printed only when it says more than
// the rows: when Ankra Cloud usage is missing from a wallet that still holds
// credit. The figures are made up: EUR 76.08 in the wallet, EUR 14.03 of Ankra
// Cloud usage not invoiced yet, EUR 62.05 left.
func TestOrgBillingWalletStatesOneBalance(t *testing.T) {
	spendable := int64(62_050_000)
	mock := &cliParityMock{wallet: &client.Wallet{
		Present: true, State: "funded", BalanceMicros: 76_080_000, BalanceDisplay: "€76.08",
		NetPositionMicros: 76_080_000, NetPositionDisplay: "€76.08",
		SpendableMicros: &spendable, SpendableDisplay: "€62.05", LowCreditStage: "none",
		SpendableNote: "Credit left after €14.03 of Ankra Cloud usage that is drawn from the wallet when its Ankra Cloud " +
			"invoice is finalised.",
		CloudUsage:         &client.WalletCloudUsage{Status: "current", HeldMicros: 14_030_000, HeldDisplay: "€14.03"},
		SpendPerDayDisplay: "€4.10",
		Runway:             &client.WalletRunway{State: "lasting", Hours: 363, RunsOutAt: strPtrCmd("2027-01-16T07:12:45.123456789Z")},
		Lots:               []client.WalletLot{{RemainingMicros: 76_080_000}},
	}}
	output, runError := runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "€62.05")
	for _, want := range []string{"Ankra Cloud, not invoiced yet", "€14.03, taken off Credit left", "€4.10",
		"2027-01-16 07:12 UTC", "funded"} {
		if !strings.Contains(output, want) {
			t.Errorf("wallet output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "drawn from the wallet") || strings.Contains(output, "07:12:45") {
		t.Errorf("a current Ankra Cloud figure: no note that only repeats the rows, and Runs out to the minute:\n%s", output)
	}

	mock.wallet.CloudUsage = &client.WalletCloudUsage{Status: "stale", HeldMicros: 14_030_000, HeldDisplay: "€14.03"}
	mock.wallet.SpendableNote = "Credit left after €14.03 of Ankra Cloud usage measured at 2027-01-01 09:00 UTC; " +
		"Ankra Cloud usage since then is not counted yet, so the credit left can be lower."
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "€62.05")
	for _, want := range []string{"€14.03 (not current), taken off Credit left", "the credit left can be lower"} {
		if !strings.Contains(output, want) {
			t.Errorf("an old Ankra Cloud figure: wallet output lacks %q:\n%s", want, output)
		}
	}

	unreported := int64(76_080_000)
	mock.wallet.SpendableMicros, mock.wallet.SpendableDisplay = &unreported, "€76.08"
	mock.wallet.CloudUsage = &client.WalletCloudUsage{Status: "unknown", HeldDisplay: "€0.00"}
	mock.wallet.SpendableNote = "Ankra Cloud has not reported its usage yet, so Ankra Cloud usage not drawn from the " +
		"wallet is not counted and the credit left can be lower."
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "€76.08")
	for _, want := range []string{"not reported yet, not counted", "Ankra Cloud has not reported its usage yet"} {
		if !strings.Contains(output, want) {
			t.Errorf("a missing Ankra Cloud figure: wallet output lacks %q:\n%s", want, output)
		}
	}

	// A wallet no credit holds anything of cannot go lower: Ankra Cloud draws
	// only what a credit can pay.
	empty := int64(0)
	mock.wallet.SpendableMicros, mock.wallet.SpendableDisplay = &empty, "€0.00"
	mock.wallet.NetPositionMicros, mock.wallet.NetPositionDisplay = 0, "€0.00"
	mock.wallet.Lots = []client.WalletLot{{RemainingMicros: 0}}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "€0.00")
	if strings.Contains(output, "can be lower") {
		t.Errorf("an empty wallet cannot go lower:\n%s", output)
	}

	mock.wallet = &client.Wallet{Present: true, State: "grace", BalanceDisplay: "€0.00",
		NetPositionMicros: -3_200_000, NetPositionDisplay: "€-3.20"}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "-€3.20")
	if strings.Contains(output, "Ankra Cloud") || strings.Contains(output, "Expires") || !strings.Contains(output, "grace") {
		t.Errorf("a platform from before the spendable balance states its net position as the credit left:\n%s", output)
	}
}

// assertOneWalletBalance fails when the wallet table states more than one
// balance: every euro amount in the table must be Credit left (exactly once,
// showing credit, and labelled as frozen when it is), Spend per day, or the
// Ankra Cloud usage Credit left has already taken off. Any other row with an amount, whatever it is called, is a
// second balance.
func assertOneWalletBalance(t *testing.T, output, credit string) {
	t.Helper()
	creditRows := 0
	for _, line := range strings.Split(output, "\n") {
		cells := strings.Split(line, "│")
		if len(cells) < 4 {
			continue
		}
		label, value := strings.TrimSpace(cells[1]), strings.TrimSpace(cells[2])
		switch label {
		case "Credit left", "Credit, frozen and not usable":
			creditRows++
			if value != credit {
				t.Errorf("%s shows %q, want %q:\n%s", label, value, credit, output)
			}
		case "Spend per day", "Ankra Cloud, not invoiced yet":
		default:
			if strings.Contains(value, "€") {
				t.Errorf("the row %q states an amount, %q, beside Credit left: a second balance:\n%s", label, value, output)
			}
		}
	}
	if creditRows != 1 {
		t.Errorf("the wallet table should state Credit left once, and states it %d times:\n%s", creditRows, output)
	}
}

// When the credit left expires is said in days, never as an amount, as the
// Plan and billing page says it: the run-out time says when the credit ends by
// expiring, credit the spend does not reach is named without an amount, and
// credit Ankra Cloud usage has already used is not credit that can expire. The
// State row follows the low-credit stage: EUR 59 that expires in two days is
// low though it is well over EUR 5.
func TestOrgBillingWalletNamesWhenTheCreditExpires(t *testing.T) {
	spendable := int64(59_000_000)
	mock := &cliParityMock{wallet: &client.Wallet{
		Present: true, State: "funded", NetPositionMicros: 59_000_000, NetPositionDisplay: "€59.00",
		SpendableMicros: &spendable, SpendableDisplay: "€59.00", SpendPerDayDisplay: "€0.50", LowCreditStage: "first",
		Runway: &client.WalletRunway{State: "lasting", Hours: 48, RunsOutAt: strPtrCmd("2027-01-03T12:00:00Z"), EndsBy: strPtrCmd("expiry"),
			LapsesMicros: 58_000_000, LapsesDisplay: "€58.00"},
		Lots: []client.WalletLot{{RemainingMicros: 59_000_000, ExpiresAt: strPtrCmd("2027-01-03T12:00:00Z")}},
	}}
	output, runError := runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil {
		t.Fatal(runError)
	}
	assertOneWalletBalance(t, output, "€59.00")
	for _, want := range []string{"2027-01-03 12:00 UTC (when the last of it expires)",
		"2027-01-03; some of it expires unspent at this spend", "low"} {
		if !strings.Contains(output, want) {
			t.Errorf("wallet output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "€58.00") || strings.Contains(output, "funded") {
		t.Errorf("no amount that expires, and the State row follows the low-credit stage:\n%s", output)
	}

	parts := int64(60_000_000)
	mock.wallet = &client.Wallet{Present: true, State: "funded", NetPositionMicros: 60_000_000, NetPositionDisplay: "€60.00",
		SpendableMicros: &parts, SpendableDisplay: "€60.00", LowCreditStage: "none",
		Lots: []client.WalletLot{{RemainingMicros: 30_000_000}, {RemainingMicros: 20_000_000, ExpiresAt: strPtrCmd("2027-02-10T00:00:00Z")},
			{RemainingMicros: 10_000_000, ExpiresAt: strPtrCmd("2027-01-05T00:00:00")}}}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil || !strings.Contains(output, "some of it in parts, 2027-01-05 to 2027-02-10, soonest spent first") {
		t.Errorf("credit that expires in parts (%v):\n%s", runError, output)
	}

	held := int64(48_000_000)
	mock.wallet.SpendableMicros, mock.wallet.SpendableDisplay = &held, "€48.00"
	mock.wallet.CloudUsage = &client.WalletCloudUsage{Status: "current", HeldMicros: 12_000_000, HeldDisplay: "€12.00"}
	mock.wallet.Lots = []client.WalletLot{{RemainingMicros: 10_000_000, ExpiresAt: strPtrCmd("2027-01-05T00:00:00Z")},
		{RemainingMicros: 50_000_000}}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil || strings.Contains(output, "Expires") {
		t.Errorf("credit Ankra Cloud usage has used up does not expire (%v):\n%s", runError, output)
	}

	frozen := int64(20_000_000)
	mock.wallet = &client.Wallet{Present: true, State: "frozen", NetPositionMicros: 20_000_000, NetPositionDisplay: "€20.00",
		SpendableMicros: &frozen, SpendableDisplay: "€20.00", LowCreditStage: "none", FrozenReason: strPtrCmd("payment_dispute"),
		Lots: []client.WalletLot{{RemainingMicros: 5_000_000, ExpiresAt: strPtrCmd("2027-01-05T00:00:00Z")}, {RemainingMicros: 15_000_000}}}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil || !strings.Contains(output, "2027-01-05, part of it ") || strings.Contains(output, "spent first") {
		t.Errorf("frozen credit is not spent, so no part of it is spent first (%v):\n%s", runError, output)
	}
	assertOneWalletBalance(t, output, "€20.00")
	if !strings.Contains(output, "Credit, frozen and not usable") || strings.Contains(output, "Credit left") {
		t.Errorf("frozen credit is not credit the organisation can spend:\n%s", output)
	}

	overdrawn := int64(4_000_000)
	mock.wallet = &client.Wallet{Present: true, State: "grace", NetPositionMicros: 4_000_000, NetPositionDisplay: "€4.00",
		SpendableMicros: &overdrawn, SpendableDisplay: "€4.00", OverdraftMicros: 1_000_000, LowCreditStage: "none",
		Lots: []client.WalletLot{{RemainingMicros: 5_000_000, ExpiresAt: strPtrCmd("2027-01-05T00:00:00Z")}}}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "wallet")
	if runError != nil || strings.Contains(output, "Expires") {
		t.Errorf("a wallet past zero says nothing of when a credit expires, as the page does (%v):\n%s", runError, output)
	}
}

// The State row reads the wallet as the Plan and billing page does
// (ankra-frontend organisationWallet.ts shownState).
func TestWalletShownStateFollowsThePlanAndBillingPage(t *testing.T) {
	zero, below := int64(0), int64(-2_000_000)
	for _, check := range []struct {
		name   string
		wallet client.Wallet
		want   string
	}{
		{"a stage worked out while Ankra Cloud's usage is missing keeps the warning",
			client.Wallet{State: "low", LowCreditStage: "none", CloudUsage: &client.WalletCloudUsage{Status: "unknown"}}, "low"},
		{"an old Ankra Cloud figure keeps the platform's state",
			client.Wallet{State: "funded", LowCreditStage: "none", CloudUsage: &client.WalletCloudUsage{Status: "stale"}}, "funded"},
		{"a low net that lasts for weeks", client.Wallet{State: "low", LowCreditStage: "none"}, "funded"},
		{"runs out within a week", client.Wallet{State: "funded", LowCreditStage: "first"}, "low"},
		{"Ankra Cloud usage holds all of a prepaid organisation's credit",
			client.Wallet{State: "funded", LowCreditStage: "final", SpendableMicros: &zero}, "cloud_held"},
		{"Ankra Cloud usage holds all of an invoiced organisation's credit",
			client.Wallet{State: "funded", LowCreditStage: "none", SpendableMicros: &below}, "none_left"},
		{"a platform from before the stage", client.Wallet{State: "low", SpendableMicros: &zero}, "low"},
		{"grace", client.Wallet{State: "grace", LowCreditStage: "none"}, "grace"},
		{"frozen", client.Wallet{State: "frozen", LowCreditStage: "final"}, "frozen"},
		{"uncredited", client.Wallet{State: "uncredited", LowCreditStage: "none"}, "uncredited"},
	} {
		if got := check.wallet.ShownState(); got != check.want {
			t.Errorf("%s: ShownState = %s, want %s", check.name, got, check.want)
		}
	}
}

// `billing standing` says what `billing wallet` says about the wallet: the
// platform's funded and low rungs go by a EUR 5 floor, so they are re-read
// from the wallet, and the platform's state stays, with a line that says so,
// when the wallet cannot be read.
func TestOrgBillingStandingReadsTheWalletStateAsTheWalletDoes(t *testing.T) {
	mock := &cliParityMock{standing: &client.BillingStanding{State: "ok", WalletState: "funded"},
		wallet: &client.Wallet{Present: true, State: "funded", LowCreditStage: "first"}}
	output, runError := runParityCommand(t, mock, "", "org", "billing", "standing")
	if runError != nil || !strings.Contains(output, "│ Wallet     │ low") {
		t.Errorf("standing should read low with the wallet (%v):\n%s", runError, output)
	}
	mock.wallet, mock.walletError = nil, &client.PermissionDeniedError{Permission: "billing.read"}
	output, runError = runParityCommand(t, mock, "", "org", "billing", "standing")
	if runError != nil || !strings.Contains(output, "funded") || !strings.Contains(output, "The wallet could not be read") {
		t.Errorf("standing keeps the platform's state without the wallet, and says it could not read it (%v):\n%s", runError, output)
	}
}

// A Cloud usage status this version does not know is said to be unknown, not
// printed as if it were a figure.
func TestWalletCloudUsageCellNamesAnUnknownStatus(t *testing.T) {
	cell := walletCloudUsageCell(client.WalletCloudUsage{Status: "paused", HeldMicros: 5_000_000, HeldDisplay: "€5.00"})
	if want := `not known: the platform answers "paused", which this version of ankra does not know`; cell != want {
		t.Fatalf("cell = %q, want %q", cell, want)
	}
}
