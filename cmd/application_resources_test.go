package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ankra/internal/client"
)

// testApplicationID is the application id the per-command tests pass where a
// command takes <application-id>. It is a uuid because every id the platform
// issues is one, so these tests exercise the command itself rather than the
// name lookup, which a uuid short-circuits without a listing round-trip.
const testApplicationID = "b7f4c1de-2a03-4d61-9f8e-51c0a6d3e742"

type applicationResourceMock struct {
	payload json.RawMessage
	fail    error

	deployRequest    client.DeployApplicationRequest
	deployCalls      int
	demoRequest      client.DeployApplicationDemoRequest
	demoCalls        int
	filesRequest     client.UpdateApplicationFilesRequest
	filesCalls       int
	deploymentsAppID string
	workflowRunID    int64
	deleteCalls      int

	// clusters is the organisation's cluster listing, which a --cluster
	// NAME is resolved against; an id short-circuits without reading it.
	clusters          []client.ClusterListItem
	clusterListCalls  int
	platformClusterID string
}

func (mock *applicationResourceMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	mock.clusterListCalls++
	return &client.ClusterListResponse{
		Result:     mock.clusters,
		Pagination: client.Pagination{TotalPages: 1, Page: page, PageSize: pageSize},
	}, nil
}

func (mock *applicationResourceMock) GetApplicationExistingPlatform(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	mock.platformClusterID = clusterID
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) GetApplicationDeployments(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	mock.deploymentsAppID = applicationID
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) DeployApplication(requestContext context.Context, applicationID string, deployRequest client.DeployApplicationRequest) (json.RawMessage, error) {
	mock.deployCalls++
	mock.deployRequest = deployRequest
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) DeployApplicationDemo(requestContext context.Context, applicationID string, demoRequest client.DeployApplicationDemoRequest) (json.RawMessage, error) {
	mock.demoCalls++
	mock.demoRequest = demoRequest
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) UpdateApplicationFiles(requestContext context.Context, applicationID string, filesRequest client.UpdateApplicationFilesRequest) (json.RawMessage, error) {
	mock.filesCalls++
	mock.filesRequest = filesRequest
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) GetApplicationWorkflowRunJobs(requestContext context.Context, applicationID string, runID int64) (json.RawMessage, error) {
	mock.workflowRunID = runID
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func (mock *applicationResourceMock) DeleteApplication(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	mock.deleteCalls++
	if mock.fail != nil {
		return nil, mock.fail
	}
	return mock.payload, nil
}

func runApplicationCommand(t *testing.T, mockClient any, arguments ...string) (string, error) {
	t.Helper()
	return runApplicationCommandWithInput(t, mockClient, "", arguments...)
}

func runApplicationCommandWithInput(t *testing.T, mockClient any, input string, arguments ...string) (string, error) {
	t.Helper()
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetIn(strings.NewReader(input))
	applicationCommand.SetArgs(arguments)
	executeError := applicationCommand.Execute()
	return output.String(), executeError
}

func TestApplicationResourceCommandsRegistered(t *testing.T) {
	applicationCommand := newApplicationCommand()
	registered := map[string]bool{}
	for _, subcommand := range applicationCommand.Commands() {
		registered[subcommand.Name()] = true
	}
	for _, expected := range []string{
		"add", "get", "list", "jobs", "retry", "reconcile", "delete", "deploy", "remove",
		"deployments", "installations", "chart-versions", "platform",
		"workflow-runs", "workflow-run-jobs", "rerun-workflow",
		"pull-request-reviews", "upgrade-workflow", "branches", "branch-files",
		"files", "publish-readiness", "container-security", "code-security",
		"demo",
	} {
		if !registered[expected] {
			t.Errorf("subcommand %q is not registered", expected)
		}
	}
}

// applicationRetryMock records what a retry stated.
type applicationRetryMock struct {
	applicationResourceMock
	retryRequests []client.RetryApplicationRequest
}

func (mock *applicationRetryMock) RetryApplication(requestContext context.Context, applicationID string, retryRequest client.RetryApplicationRequest) (json.RawMessage, error) {
	mock.retryRequests = append(mock.retryRequests, retryRequest)
	return json.RawMessage(`{"application_id":"` + applicationID + `"}`), nil
}

func TestApplicationRetrySaysWhoRunsTheDatabase(t *testing.T) {
	for _, example := range []struct {
		name      string
		arguments []string
		stated    string
	}{
		{"nothing stated", nil, ""},
		{"a database the owner has", []string{"--database", "own"}, "own"},
		{"one Ankra creates", []string{"--database", "ankra"}, "ankra"},
	} {
		t.Run(example.name, func(t *testing.T) {
			mockClient := &applicationRetryMock{}
			output, executeError := runApplicationCommand(t, mockClient, append([]string{"retry", testApplicationID}, example.arguments...)...)
			if executeError != nil {
				t.Fatalf("retry error = %v", executeError)
			}
			if len(mockClient.retryRequests) != 1 || mockClient.retryRequests[0].DatabasePreference != example.stated {
				t.Errorf("retry requests = %+v, want one stating %q", mockClient.retryRequests, example.stated)
			}
			if !strings.Contains(output, testApplicationID) {
				t.Errorf("output does not carry the answer: %q", output)
			}
		})
	}
}

func TestApplicationRetryRefusesAnotherDatabaseAnswer(t *testing.T) {
	for _, stated := range []string{"neon", "OWN", ""} {
		mockClient := &applicationRetryMock{}
		_, executeError := runApplicationCommand(t, mockClient, "retry", testApplicationID, "--database", stated)
		if executeError == nil || !strings.Contains(executeError.Error(), "use own for a database you already have") {
			t.Errorf("--database %q error = %v, want the two answers named", stated, executeError)
		}
		if code := exitCodeFor(executeError); code != exitUsage {
			t.Errorf("--database %q exits with %d, want %d: nothing was sent, so a script must not try again", stated, code, exitUsage)
		}
		if len(mockClient.retryRequests) != 0 {
			t.Errorf("--database %q reached the platform: %+v", stated, mockClient.retryRequests)
		}
	}
}

func TestApplicationSubresourceRendersJSON(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"deployments":[{"cluster_id":"c1"}]}`)}
	output, executeError := runApplicationCommand(t, mockClient, "deployments", testApplicationID)
	if executeError != nil {
		t.Fatalf("deployments error = %v", executeError)
	}
	if mockClient.deploymentsAppID != testApplicationID {
		t.Errorf("application id = %q, want %s", mockClient.deploymentsAppID, testApplicationID)
	}
	if !strings.Contains(output, "\"cluster_id\": \"c1\"") {
		t.Errorf("output is not indented JSON: %q", output)
	}
}

func TestApplicationSubresourceRendersYAML(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"ready":true}`)}
	output, executeError := runApplicationCommand(t, mockClient, "deployments", testApplicationID, "-o", "yaml")
	if executeError != nil {
		t.Fatalf("deployments error = %v", executeError)
	}
	if !strings.Contains(output, "ready: true") {
		t.Errorf("output is not YAML: %q", output)
	}
}

func TestApplicationDeployRequiresCluster(t *testing.T) {
	mockClient := &applicationResourceMock{}
	_, executeError := runApplicationCommand(t, mockClient, "deploy", testApplicationID)
	if executeError == nil {
		t.Fatal("expected missing --cluster to fail")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if mockClient.deployCalls != 0 {
		t.Errorf("DeployApplication calls = %d, want 0", mockClient.deployCalls)
	}
}

func TestApplicationDeployMapsRequest(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"status":"queued"}`)}
	_, executeError := runApplicationCommand(t, mockClient,
		"deploy", testApplicationID,
		"--cluster", testClusterID,
		"--namespace", "prod",
		"--mode", "high_availability",
		"--set", "replicas=3",
		"--set", "image.tag=v2",
	)
	if executeError != nil {
		t.Fatalf("deploy error = %v", executeError)
	}
	if mockClient.deployCalls != 1 {
		t.Fatalf("DeployApplication calls = %d, want 1", mockClient.deployCalls)
	}
	request := mockClient.deployRequest
	if request.ClusterID != testClusterID || request.Namespace != "prod" || request.DeployMode != "high_availability" {
		t.Errorf("deploy request = %+v", request)
	}
	if request.Inputs["replicas"] != "3" || request.Inputs["image.tag"] != "v2" {
		t.Errorf("deploy inputs = %+v", request.Inputs)
	}
}

// TestApplicationDeployResolvesAClusterName pins --cluster to what every other
// cluster-scoped command takes: the cluster's name, resolved to its id before
// the deploy is asked for. Forwarded verbatim, a name reached the deploy
// route's uuid column and came back as a bare 500 (ankra-8zh5fg: `--cluster
// moyai-dev`, 2026-10-09).
func TestApplicationDeployResolvesAClusterName(t *testing.T) {
	mockClient := &applicationResourceMock{
		payload:  json.RawMessage(`{"status":"queued"}`),
		clusters: []client.ClusterListItem{{ID: testClusterID, Name: "moyai-dev"}},
	}
	_, executeError := runApplicationCommand(t, mockClient, "deploy", testApplicationID, "--cluster", "moyai-dev")
	if executeError != nil {
		t.Fatalf("deploy error = %v", executeError)
	}
	if mockClient.deployCalls != 1 || mockClient.deployRequest.ClusterID != testClusterID {
		t.Fatalf("DeployApplication calls = %d with cluster %q, want 1 with %s",
			mockClient.deployCalls, mockClient.deployRequest.ClusterID, testClusterID)
	}
}

// TestApplicationDeployPassesAClusterIDWithoutAListing keeps a scripted caller
// that already holds the id at one request: an id is not looked up.
func TestApplicationDeployPassesAClusterIDWithoutAListing(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"status":"queued"}`)}
	if _, executeError := runApplicationCommand(t, mockClient, "deploy", testApplicationID,
		"--cluster", testClusterID); executeError != nil {
		t.Fatalf("deploy error = %v", executeError)
	}
	if mockClient.clusterListCalls != 0 {
		t.Errorf("ListClusters calls = %d, want 0 for an id", mockClient.clusterListCalls)
	}
	if mockClient.deployRequest.ClusterID != testClusterID {
		t.Errorf("deploy cluster = %q, want %s", mockClient.deployRequest.ClusterID, testClusterID)
	}
}

// TestApplicationDeployRefusesAnUnknownClusterName answers a name no cluster
// carries - "production" on 2026-11-04 was an environment, not a cluster -
// with the not-found exit code and never asks for the deploy.
func TestApplicationDeployRefusesAnUnknownClusterName(t *testing.T) {
	mockClient := &applicationResourceMock{
		clusters: []client.ClusterListItem{{ID: testClusterID, Name: "moyai-dev"}},
	}
	_, executeError := runApplicationCommand(t, mockClient, "deploy", testApplicationID, "--cluster", "production")
	if exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitNotFound, executeError)
	}
	if !strings.Contains(executeError.Error(), `cluster "production" not found`) ||
		!strings.Contains(executeError.Error(), "ankra cluster list") {
		t.Errorf("error = %q, want it to name the cluster and say how to find one", executeError)
	}
	if mockClient.deployCalls != 0 {
		t.Errorf("DeployApplication calls = %d, want 0", mockClient.deployCalls)
	}
}

// TestApplicationPlatformResolvesAClusterName gives the platform detection the
// same --cluster as deploy: a name is resolved, where it used to reach the
// route as a non-uuid and come back as "could not check".
func TestApplicationPlatformResolvesAClusterName(t *testing.T) {
	mockClient := &applicationResourceMock{
		payload:  json.RawMessage(`{"existing_platform":null,"error":null}`),
		clusters: []client.ClusterListItem{{ID: testClusterID, Name: "moyai-dev"}},
	}
	if _, executeError := runApplicationCommand(t, mockClient, "platform", testApplicationID,
		"--cluster", "moyai-dev"); executeError != nil {
		t.Fatalf("platform error = %v", executeError)
	}
	if mockClient.platformClusterID != testClusterID {
		t.Errorf("platform cluster = %q, want %s", mockClient.platformClusterID, testClusterID)
	}
}

func TestApplicationDeployRejectsInvalidMode(t *testing.T) {
	mockClient := &applicationResourceMock{}
	_, executeError := runApplicationCommand(t, mockClient, "deploy", testApplicationID, "--cluster", "c1", "--mode", "turbo")
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
	}
	if mockClient.deployCalls != 0 {
		t.Errorf("DeployApplication calls = %d, want 0", mockClient.deployCalls)
	}
}

func TestApplicationDemoDeployOnlySendsSetFlags(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"workspace_id":"w1"}`)}
	_, executeError := runApplicationCommand(t, mockClient, "demo", "deploy", testApplicationID, "--branch", "feature/x")
	if executeError != nil {
		t.Fatalf("demo deploy error = %v", executeError)
	}
	if mockClient.demoCalls != 1 {
		t.Fatalf("DeployApplicationDemo calls = %d, want 1", mockClient.demoCalls)
	}
	request := mockClient.demoRequest
	if request.Branch == nil || *request.Branch != "feature/x" {
		t.Errorf("branch = %v, want feature/x", request.Branch)
	}
	if request.PRNumber != nil || request.ImageTag != nil || request.TTLHours != nil || request.ContainerPort != nil {
		t.Errorf("unset flags were sent: %+v", request)
	}
}

func TestApplicationFilesReadsLocalFile(t *testing.T) {
	localPath := filepath.Join(t.TempDir(), "Dockerfile")
	if writeError := os.WriteFile(localPath, []byte("FROM scratch\n"), 0o600); writeError != nil {
		t.Fatalf("write fixture: %v", writeError)
	}
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"committed":true}`)}
	_, executeError := runApplicationCommand(t, mockClient,
		"files", testApplicationID,
		"--file", "Dockerfile="+localPath,
		"--delete", "old/path.yaml",
		"--message", "Update image",
	)
	if executeError != nil {
		t.Fatalf("files error = %v", executeError)
	}
	if mockClient.filesCalls != 1 {
		t.Fatalf("UpdateApplicationFiles calls = %d, want 1", mockClient.filesCalls)
	}
	request := mockClient.filesRequest
	if len(request.Files) != 1 || request.Files[0].Path != "Dockerfile" || request.Files[0].Content != "FROM scratch\n" {
		t.Errorf("files = %+v", request.Files)
	}
	if len(request.DeletedPaths) != 1 || request.DeletedPaths[0] != "old/path.yaml" {
		t.Errorf("deleted paths = %+v", request.DeletedPaths)
	}
	if request.CommitMessage != "Update image" {
		t.Errorf("commit message = %q", request.CommitMessage)
	}
}

func TestApplicationFilesMissingLocalFile(t *testing.T) {
	mockClient := &applicationResourceMock{}
	_, executeError := runApplicationCommand(t, mockClient,
		"files", testApplicationID,
		"--file", "Dockerfile="+filepath.Join(t.TempDir(), "missing"),
	)
	if exitCodeFor(executeError) != exitNotFound {
		t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitNotFound, executeError)
	}
	if mockClient.filesCalls != 0 {
		t.Errorf("UpdateApplicationFiles calls = %d, want 0", mockClient.filesCalls)
	}
}

func TestApplicationFilesRequiresChange(t *testing.T) {
	mockClient := &applicationResourceMock{}
	_, executeError := runApplicationCommand(t, mockClient, "files", testApplicationID)
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
	}
}

func TestApplicationWorkflowRunJobsParsesRunID(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"jobs":[]}`)}
	_, executeError := runApplicationCommand(t, mockClient, "workflow-run-jobs", testApplicationID, "12345")
	if executeError != nil {
		t.Fatalf("workflow-run-jobs error = %v", executeError)
	}
	if mockClient.workflowRunID != 12345 {
		t.Errorf("run id = %d, want 12345", mockClient.workflowRunID)
	}
}

func TestApplicationWorkflowRunJobsRejectsNonNumericRunID(t *testing.T) {
	mockClient := &applicationResourceMock{}
	_, executeError := runApplicationCommand(t, mockClient, "workflow-run-jobs", testApplicationID, "not-a-number")
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
	}
}

func TestApplicationRejectsInvalidOutputBeforeRequest(t *testing.T) {
	mockClient := &applicationResourceMock{fail: errors.New("should not be called")}
	_, executeError := runApplicationCommand(t, mockClient, "deployments", testApplicationID, "-o", "xml")
	if executeError == nil {
		t.Fatal("expected invalid output format to fail")
	}
	if mockClient.deploymentsAppID != "" {
		t.Errorf("client was called before format validation: %q", mockClient.deploymentsAppID)
	}
}

func TestApplicationDelete_DeclineDoesNotDelete(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"success":true}`)}
	_, executeError := runApplicationCommandWithInput(t, mockClient, "n\n", "delete", testApplicationID)
	if !errors.Is(executeError, errCancelled) {
		t.Fatalf("expected errCancelled on decline, got %v", executeError)
	}
	if got := exitCodeFor(executeError); got != exitCancelled {
		t.Errorf("expected exit code %d, got %d", exitCancelled, got)
	}
	if mockClient.deleteCalls != 0 {
		t.Errorf("expected no delete call on decline, got %d", mockClient.deleteCalls)
	}
}

func TestApplicationDelete_YesFlagProceeds(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"success":true}`)}
	_, executeError := runApplicationCommandWithInput(t, mockClient, "", "delete", testApplicationID, "--yes")
	if executeError != nil {
		t.Fatalf("expected success with --yes, got %v", executeError)
	}
	if mockClient.deleteCalls != 1 {
		t.Errorf("expected one delete call with --yes, got %d", mockClient.deleteCalls)
	}
}

func TestApplicationDelete_PipedYesProceeds(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"success":true}`)}
	_, executeError := runApplicationCommandWithInput(t, mockClient, "y\n", "delete", testApplicationID)
	if executeError != nil {
		t.Fatalf("expected success with piped y, got %v", executeError)
	}
	if mockClient.deleteCalls != 1 {
		t.Errorf("expected one delete call with piped y, got %d", mockClient.deleteCalls)
	}
}

func TestParseKeyValueFlags(t *testing.T) {
	values, parseError := parseKeyValueFlags([]string{"a=1", "b=x=y"})
	if parseError != nil {
		t.Fatalf("parseKeyValueFlags error = %v", parseError)
	}
	if values["a"] != "1" || values["b"] != "x=y" {
		t.Errorf("values = %+v", values)
	}
	if _, missingError := parseKeyValueFlags([]string{"noequals"}); missingError == nil {
		t.Error("expected error for entry without =")
	}
	if _, emptyKeyError := parseKeyValueFlags([]string{"=value"}); emptyKeyError == nil {
		t.Error("expected error for empty key")
	}
}

// TestApplicationDeployMapsResetInputs pins --reset to the deploy request's
// reset_inputs, in the order given and each once (ankra-rvbvr4.8): the CLI's
// way out of an input the deployment keeps as its own.
func TestApplicationDeployMapsResetInputs(t *testing.T) {
	mockClient := &applicationResourceMock{payload: json.RawMessage(`{"status":"queued"}`)}
	_, executeError := runApplicationCommand(t, mockClient,
		"deploy", testApplicationID, "--cluster", testClusterID,
		"--set", "replicas=2",
		"--reset", "memory_limit", "--reset", " memory_request ", "--reset", "memory_limit",
	)
	if executeError != nil {
		t.Fatalf("deploy error = %v", executeError)
	}
	request := mockClient.deployRequest
	if !reflect.DeepEqual(request.ResetInputs, []string{"memory_limit", "memory_request"}) {
		t.Errorf("reset inputs = %v, want memory_limit then memory_request", request.ResetInputs)
	}
	if request.Inputs["replicas"] != "2" {
		t.Errorf("deploy inputs = %+v", request.Inputs)
	}

	plain := &applicationResourceMock{payload: json.RawMessage(`{"status":"queued"}`)}
	if _, plainError := runApplicationCommand(t, plain, "deploy", testApplicationID,
		"--cluster", testClusterID); plainError != nil || plain.deployRequest.ResetInputs != nil {
		t.Fatalf("a deploy without --reset sent %v (error %v)", plain.deployRequest.ResetInputs, plainError)
	}
}

// TestApplicationDeployRefusesAContradictoryOrBlankReset keeps a reset that
// cannot mean anything off the platform: an input both set and reset, or a
// blank name, is a usage error and nothing is deployed.
func TestApplicationDeployRefusesAContradictoryOrBlankReset(t *testing.T) {
	for _, arguments := range [][]string{
		{"--set", "memory_limit=1Gi", "--reset", "memory_limit"},
		{"--reset", " "},
	} {
		mockClient := &applicationResourceMock{}
		_, executeError := runApplicationCommand(t, mockClient,
			append([]string{"deploy", testApplicationID, "--cluster", testClusterID}, arguments...)...)
		if exitCodeFor(executeError) != exitUsage {
			t.Errorf("%v: exit code = %d, want %d: %v", arguments, exitCodeFor(executeError), exitUsage, executeError)
		}
		if mockClient.deployCalls != 0 {
			t.Errorf("%v: DeployApplication calls = %d, want 0", arguments, mockClient.deployCalls)
		}
	}
}
