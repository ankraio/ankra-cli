package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type managedQuotaMock struct {
	report         *client.ClusterQuotaReport
	readError      error
	readCredential string
	createRequests []client.CreateAnkraCloudQuotaRequest
	createError    error
	requests       []client.AnkraCloudQuotaRequest
	listedLimit    int
	listCredential string
	withdrawnIDs   []string
	withdrawError  error
}

func (mock *managedQuotaMock) GetAnkraCloudAccountQuotas(credentialID string) (*client.ClusterQuotaReport, error) {
	mock.readCredential = credentialID
	return mock.report, mock.readError
}

func (mock *managedQuotaMock) CreateAnkraCloudQuotaRequestForAccount(request client.CreateAnkraCloudQuotaRequest) (*client.AnkraCloudQuotaRequest, error) {
	mock.createRequests = append(mock.createRequests, request)
	if mock.createError != nil {
		return nil, mock.createError
	}
	return &client.AnkraCloudQuotaRequest{ID: "request-1", State: client.AnkraCloudQuotaRequestStatePending, Limits: request.Limits, Reason: request.Reason}, nil
}

func (mock *managedQuotaMock) ListAnkraCloudQuotaRequests(credentialID string, limit int) (*client.AnkraCloudQuotaRequestPage, error) {
	mock.listCredential = credentialID
	mock.listedLimit = limit
	return &client.AnkraCloudQuotaRequestPage{Items: mock.requests}, nil
}

func (mock *managedQuotaMock) WithdrawAnkraCloudQuotaRequest(credentialID string, requestID string) (*client.AnkraCloudQuotaRequest, error) {
	mock.withdrawnIDs = append(mock.withdrawnIDs, requestID)
	if mock.withdrawError != nil {
		return nil, mock.withdrawError
	}
	return &client.AnkraCloudQuotaRequest{ID: requestID, State: client.AnkraCloudQuotaRequestStateWithdrawn,
		Limits: map[string]int{"cores": 16}, Reason: "production cluster"}, nil
}

func runManagedQuotaCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	return runManagedQuotaCommandWithInput(t, mock, "", arguments...)
}

func runManagedQuotaCommandWithInput(t *testing.T, mock any, input string, arguments ...string) (string, error) {
	t.Helper()
	var runError error
	var cobraOutput string
	standardOutput := captureStdout(t, func() {
		cobraOutput, runError = runConfirmCommand(t, mock, input, []*cobra.Command{
			managedCmd, managedQuotaCmd, managedQuotaRequestCmd, managedQuotaRequestsCmd, managedQuotaRequestWithdrawCmd,
		}, append([]string{"cluster", "managed", "quota"}, arguments...)...)
	})
	return standardOutput + cobraOutput, runError
}

func accountQuotaReport() *client.ClusterQuotaReport {
	cores := client.QuotaDimension{Dimension: "vcpus", Unit: "count", Used: quotaFloat(8), Limit: quotaFloat(12),
		Remaining: quotaFloat(4), UtilisationPercent: quotaFloat(66.7), ProviderQuotaName: "cores"}
	return &client.ClusterQuotaReport{
		Provider: "ankracloud", LimitsExposed: true, Dimensions: []client.QuotaDimension{cores},
		Pressured: []client.QuotaDimension{},
		Increase:  client.QuotaIncreasePath{Instructions: "Request a higher limit with `ankra cluster managed quota request`."},
	}
}

func TestManagedQuotaShowsTheAccountUsedAndLimit(t *testing.T) {
	mock := &managedQuotaMock{report: accountQuotaReport()}
	output, runError := runManagedQuotaCommand(t, mock)
	if runError != nil {
		t.Fatalf("quota: %v\n%s", runError, output)
	}
	if mock.readCredential != "" {
		t.Fatalf("credential = %q, want the built-in one (empty)", mock.readCredential)
	}
	for _, fragment := range []string{"Cores", "8", "12", "4", "ankra cluster managed quota request"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output must carry %q, got:\n%s", fragment, output)
		}
	}
}

func TestManagedQuotaStructuredOutputIsTheReport(t *testing.T) {
	mock := &managedQuotaMock{report: accountQuotaReport()}
	output, runError := runManagedQuotaCommand(t, mock, "--provider", "ankracloud_k8s", "--credential-id", "credential-1", "-o", "json")
	if runError != nil {
		t.Fatalf("quota -o json: %v\n%s", runError, output)
	}
	var decoded client.ClusterQuotaReport
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || len(decoded.Dimensions) != 1 {
		t.Fatalf("stdout must be the JSON report: %v\n%s", decodeError, output)
	}
	if mock.readCredential != "credential-1" {
		t.Fatalf("credential = %q, want credential-1", mock.readCredential)
	}
}

func TestManagedQuotaRefusesAnotherProvider(t *testing.T) {
	mock := &managedQuotaMock{report: accountQuotaReport()}
	_, runError := runManagedQuotaCommand(t, mock, "--provider", "doks")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "ankracloud_k8s only") {
		t.Fatalf("error = %v, want a usage error naming ankracloud_k8s", runError)
	}
}

func TestManagedQuotaExplainsAnOrganisationNotAdmitted(t *testing.T) {
	mock := &managedQuotaMock{readError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Not Found"}}
	_, runError := runManagedQuotaCommand(t, mock)
	if runError == nil || exitCodeFor(runError) != exitNotFound ||
		!strings.Contains(runError.Error(), "not turned on for this organisation") || !strings.Contains(runError.Error(), ankraCloudQuotaConsoleURL) {
		t.Fatalf("error = %v, want the not-admitted sentence with the console page", runError)
	}
}

func TestManagedQuotaRequestFilesTheLimitsAndPrintsItsStatus(t *testing.T) {
	mock := &managedQuotaMock{}
	output, runError := runManagedQuotaCommand(t, mock, "request", "--cores", "16", "--memory-gb", "32", "--reason", "production cluster")
	if runError != nil {
		t.Fatalf("quota request: %v\n%s", runError, output)
	}
	if len(mock.createRequests) != 1 {
		t.Fatalf("create calls = %d, want 1", len(mock.createRequests))
	}
	sent := mock.createRequests[0]
	if len(sent.Limits) != 2 || sent.Limits["cores"] != 16 || sent.Limits["memory_mebibytes"] != 32768 || sent.Reason != "production cluster" {
		t.Fatalf("request = %+v, want cores 16 and memory 32768 MiB with the reason", sent)
	}
	for _, fragment := range []string{"request-1 is pending", "Cores 16", "Memory 32 GiB", "ankra cluster managed quota requests"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output must carry %q, got:\n%s", fragment, output)
		}
	}
}

func TestManagedQuotaRequestSendsADefaultReason(t *testing.T) {
	mock := &managedQuotaMock{}
	if output, runError := runManagedQuotaCommand(t, mock, "request", "--servers", "12"); runError != nil {
		t.Fatalf("quota request: %v\n%s", runError, output)
	}
	if mock.createRequests[0].Reason != ankraCloudQuotaDefaultReason || mock.createRequests[0].Limits["servers"] != 12 {
		t.Fatalf("request = %+v", mock.createRequests[0])
	}
}

func TestManagedQuotaRequestNeedsALimit(t *testing.T) {
	mock := &managedQuotaMock{}
	_, runError := runManagedQuotaCommand(t, mock, "request", "--reason", "more")
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--cores") || len(mock.createRequests) != 0 {
		t.Fatalf("error = %v, want a usage error listing the limit flags and nothing sent", runError)
	}
}

func TestManagedQuotaRequestRefusesAValueBelowOne(t *testing.T) {
	mock := &managedQuotaMock{}
	_, runError := runManagedQuotaCommand(t, mock, "request", "--cores", "0")
	if runError == nil || exitCodeFor(runError) != exitUsage || len(mock.createRequests) != 0 {
		t.Fatalf("error = %v, want a usage error and nothing sent", runError)
	}
}

func TestManagedQuotaRequestsListsStateAndDecision(t *testing.T) {
	staffReason := "approved for the production cluster"
	mock := &managedQuotaMock{requests: []client.AnkraCloudQuotaRequest{
		{ID: "request-1", State: "approved", Limits: map[string]int{"cores": 16}, StaffReason: &staffReason},
	}}
	output, runError := runManagedQuotaCommand(t, mock, "requests", "--limit", "5")
	if runError != nil {
		t.Fatalf("quota requests: %v\n%s", runError, output)
	}
	if mock.listedLimit != 5 {
		t.Fatalf("limit = %d, want 5", mock.listedLimit)
	}
	for _, fragment := range []string{"request-1", "approved", "Cores 16", staffReason} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output must carry %q, got:\n%s", fragment, output)
		}
	}
}

func TestManagedQuotaRequestWithdrawAsksFirst(t *testing.T) {
	mock := &managedQuotaMock{}
	output, runError := runManagedQuotaCommandWithInput(t, mock, "y\n", "request", "withdraw", "request-1")
	if runError != nil {
		t.Fatalf("withdraw: %v\n%s", runError, output)
	}
	if len(mock.withdrawnIDs) != 1 || mock.withdrawnIDs[0] != "request-1" {
		t.Fatalf("withdrawn = %v, want request-1", mock.withdrawnIDs)
	}
	for _, fragment := range []string{"Withdraw Ankra Cloud quota request request-1? [y/N]", "request-1 is withdrawn"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output must carry %q, got:\n%s", fragment, output)
		}
	}
}

func TestManagedQuotaRequestWithdrawDeclinedSendsNothing(t *testing.T) {
	mock := &managedQuotaMock{}
	_, runError := runManagedQuotaCommandWithInput(t, mock, "n\n", "request", "withdraw", "request-1")
	if !errors.Is(runError, errCancelled) || exitCodeFor(runError) != exitCancelled || len(mock.withdrawnIDs) != 0 {
		t.Fatalf("error = %v, withdrawn = %v; want errCancelled and nothing sent", runError, mock.withdrawnIDs)
	}
}

func TestManagedQuotaRequestWithdrawYesSkipsThePrompt(t *testing.T) {
	mock := &managedQuotaMock{}
	output, runError := runManagedQuotaCommand(t, mock, "request", "withdraw", "request-1", "--yes", "-o", "json")
	if runError != nil {
		t.Fatalf("withdraw --yes: %v\n%s", runError, output)
	}
	var decoded client.AnkraCloudQuotaRequest
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || decoded.State != "withdrawn" {
		t.Fatalf("stdout must be the withdrawn request as JSON: %v\n%s", decodeError, output)
	}
}

func TestManagedQuotaRequestWithdrawUnknownRequestIsNotFound(t *testing.T) {
	mock := &managedQuotaMock{withdrawError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Quota request not found"}}
	_, runError := runManagedQuotaCommand(t, mock, "request", "withdraw", "request-9", "--yes")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra cluster managed quota requests") {
		t.Fatalf("error = %v, want not found pointing at the list", runError)
	}
}

func TestManagedQuotaRequestWithdrawKeepsTheConflictSentence(t *testing.T) {
	mock := &managedQuotaMock{withdrawError: client.NewUnexpectedResponseError(409, "Only a pending quota request can be withdrawn")}
	_, runError := runManagedQuotaCommand(t, mock, "request", "withdraw", "request-1", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "Only a pending quota request can be withdrawn") {
		t.Fatalf("error = %v, want the platform's conflict sentence", runError)
	}
}
