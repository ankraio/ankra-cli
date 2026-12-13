package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestPipelineRepositoriesConnectRequiresProviderOwnerName(t *testing.T) {
	mockClient := &pipelineLaneMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect")
	if executeError == nil {
		t.Fatal("expected --provider/--owner/--name to be required")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if mockClient.connectRepositoryCalls != 0 {
		t.Errorf("ConnectPipelineRepository calls = %d, want 0", mockClient.connectRepositoryCalls)
	}
}

func TestPipelineRepositoriesConnectHappyPathPrintsRepositoryAndDefinition(t *testing.T) {
	mockClient := &pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
		PipelineRepository: client.PipelineRepository{
			ID: "repo-1", Provider: "github", Owner: "acme", Name: "webapp", DefaultBranch: "main",
		},
		Definition: client.PipelineRepositoryDefinitionOutcome{
			Status: "recorded", Detail: "Recorded the committed .ankra/pipeline.yaml as the pipeline definition of record.",
		},
	}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp", "--credential", "github-app")
	if executeError != nil {
		t.Fatalf("connect error = %v", executeError)
	}
	if mockClient.connectRepositoryRequest.Provider != "github" ||
		mockClient.connectRepositoryRequest.Owner != "acme" ||
		mockClient.connectRepositoryRequest.Name != "webapp" ||
		mockClient.connectRepositoryRequest.CredentialName != "github-app" {
		t.Errorf("request = %+v", mockClient.connectRepositoryRequest)
	}
	if !strings.Contains(output, "repo-1") || !strings.Contains(output, "acme/webapp") {
		t.Errorf("output = %q, want it to name the repository and its id", output)
	}
	if !strings.Contains(output, "recorded") {
		t.Errorf("output = %q, want the definition status", output)
	}
}

// TestPipelineRepositoriesConnectNormalisesBitbucketAlias pins that
// --provider bitbucket - the name a person types - reaches the wire as
// "bitbucket_cloud" (enginekit/pipelinerun.ProviderBitbucketCloud), the only
// value the server's provider vocabulary accepts for Bitbucket.
func TestPipelineRepositoriesConnectNormalisesBitbucketAlias(t *testing.T) {
	mockClient := &pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
		PipelineRepository: client.PipelineRepository{ID: "repo-1", Provider: "bitbucket_cloud", Owner: "acme", Name: "webapp"},
	}}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "bitbucket", "--owner", "acme", "--name", "webapp")
	if executeError != nil {
		t.Fatalf("connect error = %v", executeError)
	}
	if mockClient.connectRepositoryRequest.Provider != "bitbucket_cloud" {
		t.Errorf("provider = %q, want the wire value bitbucket_cloud", mockClient.connectRepositoryRequest.Provider)
	}
}

// TestPipelineRepositoriesConnectAlreadyConnectedNamesTheExistingID pins that
// a duplicate connect is reported as an error carrying the server's own
// sentence (which already names the existing id) rather than a rewritten
// one, plus a hint that points at the existing repository.
func TestPipelineRepositoriesConnectAlreadyConnectedNamesTheExistingID(t *testing.T) {
	mockClient := &pipelineLaneMock{connectRepositoryError: &client.PipelineRepositoryAlreadyConnectedError{
		Detail:       "This repository is already connected to pipelines (repository repo-existing)",
		RepositoryID: "repo-existing",
	}}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp")
	if executeError == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(executeError.Error(), "already connected to pipelines") {
		t.Errorf("error = %q, want the server's sentence verbatim", executeError.Error())
	}
	if !strings.Contains(executeError.Error(), "repo-existing") {
		t.Errorf("error = %q, want it to name the existing repository id", executeError.Error())
	}
}

func TestPipelineRepositoriesListEmpty(t *testing.T) {
	mockClient := &pipelineLaneMock{listRepositoriesResult: &client.PipelineRepositoryList{Repositories: []client.PipelineRepository{}}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "list")
	if executeError != nil {
		t.Fatalf("list error = %v", executeError)
	}
	if !strings.Contains(output, "No pipeline repositories connected") {
		t.Errorf("output = %q", output)
	}
}

func TestPipelineRepositoriesListRendersTableAndPassesFilters(t *testing.T) {
	mockClient := &pipelineLaneMock{listRepositoriesResult: &client.PipelineRepositoryList{Repositories: []client.PipelineRepository{
		{ID: "repo-1", Provider: "github", Owner: "acme", Name: "webapp", DefaultBranch: "main", CreatedAt: "2026-09-01T00:00:00Z"},
	}}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "list", "--provider", "github", "--limit", "5")
	if executeError != nil {
		t.Fatalf("list error = %v", executeError)
	}
	if !strings.Contains(output, "repo-1") || !strings.Contains(output, "acme/webapp") {
		t.Errorf("output = %q", output)
	}
	if mockClient.listRepositoriesOptions.Provider != "github" || mockClient.listRepositoriesOptions.Limit != 5 {
		t.Errorf("list options = %+v", mockClient.listRepositoriesOptions)
	}
}

func TestPipelineRepositoriesListNormalisesBitbucketFilter(t *testing.T) {
	mockClient := &pipelineLaneMock{listRepositoriesResult: &client.PipelineRepositoryList{Repositories: []client.PipelineRepository{}}}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "list", "--provider", "bitbucket")
	if executeError != nil {
		t.Fatalf("list error = %v", executeError)
	}
	if mockClient.listRepositoriesOptions.Provider != "bitbucket_cloud" {
		t.Errorf("provider filter = %q, want the wire value bitbucket_cloud", mockClient.listRepositoriesOptions.Provider)
	}
}

func TestPipelineRepositoriesGetRequiresAUUID(t *testing.T) {
	mockClient := &pipelineLaneMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "get", "acme/webapp")
	if executeError == nil {
		t.Fatal("expected a non-uuid argument to be refused")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if !strings.Contains(executeError.Error(), "there is no lookup by owner/name") {
		t.Errorf("error = %q, want it to explain the gap", executeError.Error())
	}
	if mockClient.getRepositoryID != "" {
		t.Errorf("GetPipelineRepository was called with %q despite the refusal", mockClient.getRepositoryID)
	}
}

func TestPipelineRepositoriesGetHappyPath(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{getRepositoryResult: &client.PipelineRepository{
		ID: repositoryID, Provider: "github", Owner: "acme", Name: "webapp", DefaultBranch: "main",
	}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "get", repositoryID)
	if executeError != nil {
		t.Fatalf("get error = %v", executeError)
	}
	if mockClient.getRepositoryID != repositoryID {
		t.Errorf("repository id = %q", mockClient.getRepositoryID)
	}
	if !strings.Contains(output, "acme/webapp") || !strings.Contains(output, "Fix suggested:  none") {
		t.Errorf("output = %q", output)
	}
}

func TestPipelineRepositoriesGetNotFound(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{getRepositoryError: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "get", repositoryID)
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Fatalf("error = %v, want the sentinel text verbatim", executeError)
	}
}

func TestPipelineRepositoriesGetShowsApplicationAndCICluster(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	applicationID := "app-1"
	clusterID := "cluster-1"
	mockClient := &pipelineLaneMock{getRepositoryResult: &client.PipelineRepository{
		ID: repositoryID, Provider: "github", Owner: "acme", Name: "webapp", DefaultBranch: "main",
		ApplicationID: &applicationID, ClusterID: &clusterID,
	}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "get", repositoryID)
	if executeError != nil {
		t.Fatalf("get error = %v", executeError)
	}
	if !strings.Contains(output, applicationID) || !strings.Contains(output, clusterID) {
		t.Errorf("output = %q, want it to show the application and CI cluster", output)
	}
}

func TestPipelineRepositoriesListShowsCICluster(t *testing.T) {
	clusterID := "cluster-1"
	mockClient := &pipelineLaneMock{listRepositoriesResult: &client.PipelineRepositoryList{Repositories: []client.PipelineRepository{
		{ID: "repo-1", Provider: "github", Owner: "acme", Name: "webapp", DefaultBranch: "main", ClusterID: &clusterID},
	}}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "list")
	if executeError != nil {
		t.Fatalf("list error = %v", executeError)
	}
	if !strings.Contains(output, clusterID) {
		t.Errorf("output = %q, want the CI cluster column populated", output)
	}
}

// TestPipelineRepositoriesConnectPassesApplicationAndCluster pins that
// --application/--cluster (cluster PR #2509) reach the request unmodified
// when --cluster is already an id.
func TestPipelineRepositoriesConnectPassesApplicationAndCluster(t *testing.T) {
	applicationID := "app-1"
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	mockClient := &pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
		PipelineRepository: client.PipelineRepository{
			ID: "repo-1", Provider: "github", Owner: "acme", Name: "webapp",
			ApplicationID: &applicationID, ClusterID: &clusterID,
		},
	}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp",
		"--application", applicationID, "--cluster", clusterID)
	if executeError != nil {
		t.Fatalf("connect error = %v", executeError)
	}
	if mockClient.connectRepositoryRequest.ApplicationID != applicationID ||
		mockClient.connectRepositoryRequest.ClusterID != clusterID {
		t.Errorf("request = %+v", mockClient.connectRepositoryRequest)
	}
	if !strings.Contains(output, applicationID) || !strings.Contains(output, clusterID) {
		t.Errorf("output = %q, want it to show the linked application and CI cluster", output)
	}
}

// TestPipelineRepositoriesConnectResolvesAClusterName pins that --cluster
// takes a cluster name the way set-cluster does: the platform takes only an
// id, and a name sent raw was answered "Cluster not found in this
// organisation" (ankra-594qvm).
func TestPipelineRepositoriesConnectResolvesAClusterName(t *testing.T) {
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	mockClient := &pipelineConnectClusterNameMock{
		pipelineLaneMock: pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
			PipelineRepository: client.PipelineRepository{
				ID: "repo-1", Provider: "github", Owner: "acme", Name: "webapp", ClusterID: &clusterID,
			},
		}},
		clusters: []client.ClusterListItem{{ID: clusterID, Name: "mac-mini"}},
	}
	if _, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp", "--cluster", "mac-mini"); executeError != nil {
		t.Fatalf("connect error = %v", executeError)
	}
	if mockClient.connectRepositoryRequest.ClusterID != clusterID {
		t.Errorf("sent cluster %q, want the resolved id %q", mockClient.connectRepositoryRequest.ClusterID, clusterID)
	}
}

// A cluster name that matches no cluster is refused before anything is
// connected, with the not-found exit code the id path would also give.
func TestPipelineRepositoriesConnectUnknownClusterNameConnectsNothing(t *testing.T) {
	mockClient := &pipelineConnectClusterNameMock{
		clusters: []client.ClusterListItem{{ID: "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e", Name: "mac-mini"}},
	}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp", "--cluster", "no-such-cluster")
	if executeError == nil || exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("error = %v (exit %d), want a not-found error", executeError, exitCodeFor(executeError))
	}
	if mockClient.connectRepositoryCalls != 0 {
		t.Errorf("ConnectPipelineRepository calls = %d, want 0", mockClient.connectRepositoryCalls)
	}
}

// pipelineConnectClusterNameMock serves a cluster listing so connect can
// resolve a --cluster name.
type pipelineConnectClusterNameMock struct {
	pipelineLaneMock

	clusters []client.ClusterListItem
}

func (m *pipelineConnectClusterNameMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	response := &client.ClusterListResponse{Result: m.clusters}
	response.Pagination.TotalPages = 1
	return response, nil
}

func TestPipelineRepositoriesConnectApplicationNotFound(t *testing.T) {
	mockClient := &pipelineLaneMock{connectRepositoryError: errors.New("Application not found in this organisation")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp", "--application", "00000000-0000-0000-0000-000000000000")
	if executeError == nil || executeError.Error() != "Application not found in this organisation" {
		t.Fatalf("error = %v, want the sentinel text verbatim", executeError)
	}
}

func TestPipelineRepositoriesConnectClusterCannotRunPipelines(t *testing.T) {
	mockClient := &pipelineLaneMock{connectRepositoryError: errors.New("This cluster's agent cannot run pipeline steps")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "webapp", "--cluster", "00000000-0000-0000-0000-000000000000")
	if executeError == nil || executeError.Error() != "This cluster's agent cannot run pipeline steps" {
		t.Fatalf("error = %v, want the sentinel text verbatim", executeError)
	}
}

func TestPipelineRepositoriesDisconnectRequiresAUUID(t *testing.T) {
	mockClient := &pipelineLaneMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "disconnect", "acme/webapp", "--yes")
	if executeError == nil {
		t.Fatal("expected a non-uuid argument to be refused")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if mockClient.disconnectRepositoryCalls != 0 {
		t.Errorf("DisconnectPipelineRepository calls = %d, want 0", mockClient.disconnectRepositoryCalls)
	}
}

func TestPipelineRepositoriesDisconnectHappyPathWithYes(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "disconnect", repositoryID, "--yes")
	if executeError != nil {
		t.Fatalf("disconnect error = %v", executeError)
	}
	if mockClient.disconnectRepositoryID != repositoryID || mockClient.disconnectRepositoryCalls != 1 {
		t.Errorf("disconnect id = %q, calls = %d", mockClient.disconnectRepositoryID, mockClient.disconnectRepositoryCalls)
	}
	if !strings.Contains(output, repositoryID) || !strings.Contains(output, "disconnected") {
		t.Errorf("output = %q", output)
	}
}

// TestPipelineRepositoriesDisconnectDeclinedConfirmationDoesNotCall pins that
// disconnect is a destructive command that confirms first
// (CLAUDE.md "Destructive commands confirm first"), matching
// TestPipelineSchedulesDeleteConfirms's pattern for the sibling delete.
func TestPipelineRepositoriesDisconnectDeclinedConfirmationDoesNotCall(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{}
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	pipelineCommand := newPipelineCommand()
	var output bytes.Buffer
	pipelineCommand.SetOut(&output)
	pipelineCommand.SetErr(&output)
	pipelineCommand.SetIn(strings.NewReader("n\n"))
	pipelineCommand.SetArgs([]string{"repositories", "disconnect", repositoryID})
	executeError := pipelineCommand.Execute()
	if executeError == nil || exitCodeFor(executeError) != exitCancelled {
		t.Fatalf("declined disconnect error = %v", executeError)
	}
	if mockClient.disconnectRepositoryCalls != 0 {
		t.Errorf("DisconnectPipelineRepository was called despite the decline")
	}
}

// TestPipelineRepositoriesDisconnectHasLiveRun pins that the 409
// "queued or running" refusal (cluster PR #2509) is reported verbatim with a
// non-zero exit, not swallowed as a soft success.
func TestPipelineRepositoriesDisconnectHasLiveRun(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{
		disconnectRepositoryError: errors.New("This repository has a pipeline run that is queued or running"),
	}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "disconnect", repositoryID, "--yes")
	if executeError == nil || executeError.Error() != "This repository has a pipeline run that is queued or running" {
		t.Fatalf("error = %v, want the sentinel text verbatim", executeError)
	}
}

func TestPipelineRepositoriesDisconnectNotFound(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{disconnectRepositoryError: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "disconnect", repositoryID, "--yes")
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Fatalf("error = %v, want the sentinel text verbatim", executeError)
	}
}

// TestPipelineRepositoriesDisconnectStructuredOutputStaysCleanOfThePrompt
// pins the Ankra AI review finding on this PR (cmd/pipeline_repositories.go,
// commit cb02d17464eb): confirmPrompt must write to stderr, not stdout, so
// that '--format json' without '--yes' still leaves stdout as one parseable
// document instead of the prompt text followed by the JSON.
func TestPipelineRepositoriesDisconnectStructuredOutputStaysCleanOfThePrompt(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineLaneMock{}
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	pipelineCommand := newPipelineCommand()
	var stdout, stderr bytes.Buffer
	pipelineCommand.SetOut(&stdout)
	pipelineCommand.SetErr(&stderr)
	pipelineCommand.SetIn(strings.NewReader("y\n"))
	pipelineCommand.SetArgs([]string{"repositories", "disconnect", repositoryID, "--output", "json"})
	if executeError := pipelineCommand.Execute(); executeError != nil {
		t.Fatalf("disconnect error = %v", executeError)
	}
	if !json.Valid(stdout.Bytes()) {
		t.Fatalf("stdout = %q, want it to be exactly one valid JSON document with no prompt text mixed in", stdout.String())
	}
	if !strings.Contains(stderr.String(), "[y/N]") {
		t.Errorf("stderr = %q, want the confirmation prompt", stderr.String())
	}
	if mockClient.disconnectRepositoryCalls != 1 {
		t.Errorf("DisconnectPipelineRepository calls = %d, want 1", mockClient.disconnectRepositoryCalls)
	}
}

func TestPipelineRepositoriesSetClusterResolvesTheNameAndSendsIt(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	clusterID := "4b1f0f8e-9c1a-4c2f-9e6f-2a1d8b3c4d5e"
	mockClient := &pipelineSetClusterMock{
		clusters: []client.ClusterListItem{{ID: clusterID, Name: "ci-hel1-b"}},
		result: &client.PipelineRepository{ID: repositoryID, Provider: "github", Owner: "acme", Name: "webapp",
			DefaultBranch: "main", ClusterID: &clusterID},
	}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-cluster", repositoryID,
		"--cluster", "ci-hel1-b")
	if executeError != nil {
		t.Fatalf("set-cluster error = %v", executeError)
	}
	if mockClient.repositoryID != repositoryID || mockClient.clusterID != clusterID {
		t.Errorf("sent repository %q cluster %q", mockClient.repositoryID, mockClient.clusterID)
	}
	if !strings.Contains(output, clusterID) {
		t.Errorf("output = %q, want the repository's new CI cluster", output)
	}
}

// An empty --cluster clears the override: the client is asked for no cluster,
// which it sends as an explicit null.
func TestPipelineRepositoriesSetClusterWithAnEmptyValueClearsIt(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	mockClient := &pipelineSetClusterMock{result: &client.PipelineRepository{ID: repositoryID}}
	if _, executeError := runPipelineCommand(t, mockClient, "repositories", "set-cluster", repositoryID,
		"--cluster", ""); executeError != nil {
		t.Fatalf("set-cluster error = %v", executeError)
	}
	if !mockClient.called || mockClient.clusterID != "" {
		t.Errorf("expected a clearing call, got called=%v cluster=%q", mockClient.called, mockClient.clusterID)
	}
}

func TestPipelineRepositoriesSetClusterRequiresTheFlagAndAUUID(t *testing.T) {
	mockClient := &pipelineSetClusterMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-cluster",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("expected a usage error without --cluster, got %v", executeError)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-cluster", "acme/webapp",
		"--cluster", "x")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("expected a usage error for a non-id repository, got %v", executeError)
	}
	if mockClient.called {
		t.Error("nothing is sent for a refused invocation")
	}
}

// pipelineSetClusterMock records the repository cluster change.
type pipelineSetClusterMock struct {
	clusters     []client.ClusterListItem
	result       *client.PipelineRepository
	called       bool
	repositoryID string
	clusterID    string
}

func (m *pipelineSetClusterMock) SetPipelineRepositoryCluster(ctx context.Context, repositoryID string,
	clusterID string) (*client.PipelineRepository, error) {
	m.called = true
	m.repositoryID = repositoryID
	m.clusterID = clusterID
	return m.result, nil
}

func (m *pipelineSetClusterMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	response := &client.ClusterListResponse{Result: m.clusters}
	response.Pagination.TotalPages = 1
	return response, nil
}

// --workspaces-only reaches the wire, and the result says the repository is
// connected for Workspaces alone.
func TestPipelineRepositoriesConnectWorkspacesOnlySendsTheModeAndSaysSo(t *testing.T) {
	isWorkspacesOnly := true
	mockClient := &pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
		PipelineRepository: client.PipelineRepository{
			ID: "repo-1", Provider: "github", Owner: "acme", Name: "agent", DefaultBranch: "main",
			WorkspacesOnly: &isWorkspacesOnly,
		},
		Definition: client.PipelineRepositoryDefinitionOutcome{Status: "workspaces_only", Detail: "not read"},
	}}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "agent", "--credential", "github-app", "--workspaces-only")
	if executeError != nil {
		t.Fatalf("connect error = %v", executeError)
	}
	if !mockClient.connectRepositoryRequest.WorkspacesOnly {
		t.Errorf("request = %+v, want workspaces_only", mockClient.connectRepositoryRequest)
	}
	if !strings.Contains(output, "workspaces only") || mockClient.disconnectRepositoryCalls != 0 {
		t.Errorf("output = %q after %d disconnects, want the mode and no disconnect", output,
			mockClient.disconnectRepositoryCalls)
	}
}

// A connect without the flag never names the member, so the body is what it
// always was.
func TestConnectPipelineRepositoryRequestLeavesWorkspacesOnlyOutWhenFalse(t *testing.T) {
	body, marshalError := json.Marshal(client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "a", Name: "b"})
	if marshalError != nil || strings.Contains(string(body), "workspaces_only") {
		t.Fatalf("body = %s (%v), want no workspaces_only member", body, marshalError)
	}
}

// A platform that predates the mode ignores the member and connects an
// ordinary pipeline repository; the CLI disconnects it again and fails rather
// than leave a repository whose pushes start runs.
func TestPipelineRepositoriesConnectWorkspacesOnlyUndoesAConnectThePlatformDidNotHonour(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		workspacesOnly *bool
	}{
		{name: "the platform predates the mode", workspacesOnly: nil},
		{name: "the platform answered false", workspacesOnly: new(bool)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			mockClient := &pipelineLaneMock{connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
				PipelineRepository: client.PipelineRepository{ID: "repo-1", Provider: "github", Owner: "acme",
					Name: "agent", WorkspacesOnly: testCase.workspacesOnly},
			}}
			_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
				"--provider", "github", "--owner", "acme", "--name", "agent", "--workspaces-only")
			if executeError == nil || !strings.Contains(executeError.Error(), "disconnected again") {
				t.Errorf("error = %v, want the connect refused as disconnected again", executeError)
			}
			if mockClient.disconnectRepositoryCalls != 1 || mockClient.disconnectRepositoryID != "repo-1" {
				t.Errorf("disconnects = %d of %q, want one of repo-1", mockClient.disconnectRepositoryCalls,
					mockClient.disconnectRepositoryID)
			}
		})
	}
}

// When the undo itself fails, the error names the repository to disconnect.
func TestPipelineRepositoriesConnectWorkspacesOnlyNamesTheRepositoryWhenTheUndoFails(t *testing.T) {
	mockClient := &pipelineLaneMock{
		connectRepositoryResult: &client.ConnectPipelineRepositoryResult{
			PipelineRepository: client.PipelineRepository{ID: "repo-1", Owner: "acme", Name: "agent"},
		},
		disconnectRepositoryError: errors.New("boom"),
	}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "connect",
		"--provider", "github", "--owner", "acme", "--name", "agent", "--workspaces-only")
	if executeError == nil || !strings.Contains(executeError.Error(), "ankra pipeline repositories disconnect repo-1") {
		t.Errorf("error = %v, want the disconnect command for repo-1", executeError)
	}
}

// pipelineSetModeMock records the repository mode change.
type pipelineSetModeMock struct {
	called           bool
	repositoryID     string
	isWorkspacesOnly bool
	answered         *bool
	err              error
}

func (m *pipelineSetModeMock) SetPipelineRepositoryWorkspacesOnly(ctx context.Context, repositoryID string,
	isWorkspacesOnly bool) (*client.PipelineRepository, error) {
	m.called, m.repositoryID, m.isWorkspacesOnly = true, repositoryID, isWorkspacesOnly
	if m.err != nil {
		return nil, m.err
	}
	answered := m.answered
	if answered == nil {
		answered = &isWorkspacesOnly
	}
	return &client.PipelineRepository{ID: repositoryID, Owner: "acme", Name: "agent", WorkspacesOnly: answered}, nil
}

func TestPipelineRepositoriesSetModeSendsEachMode(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	for _, testCase := range []struct {
		mode       string
		want       bool
		wantOutput string
	}{
		{mode: "workspaces-only", want: true, wantOutput: "workspaces only"},
		{mode: "pipelines", want: false, wantOutput: "pipelines"},
	} {
		mockClient := &pipelineSetModeMock{}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-mode", repositoryID, testCase.mode)
		if executeError != nil {
			t.Fatalf("set-mode %s error = %v", testCase.mode, executeError)
		}
		if !mockClient.called || mockClient.repositoryID != repositoryID || mockClient.isWorkspacesOnly != testCase.want {
			t.Errorf("set-mode %s sent %+v", testCase.mode, mockClient)
		}
		if !strings.Contains(output, "Mode:           "+testCase.wantOutput) {
			t.Errorf("set-mode %s output = %q", testCase.mode, output)
		}
	}
}

func TestPipelineRepositoriesSetModeRefusesAnUnknownModeOrAnID(t *testing.T) {
	mockClient := &pipelineSetModeMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-mode",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "sometimes")
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("unknown mode: error = %v, want a usage error", executeError)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-mode", "acme/agent", "pipelines")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("owner/name: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
}

// A platform that answers without the mode applied (one that predates it
// would refuse the body; this guards a silent no-op) fails the command.
func TestPipelineRepositoriesSetModeFailsWhenTheModeWasNotApplied(t *testing.T) {
	mockClient := &pipelineSetModeMock{answered: new(bool)}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-mode",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "workspaces-only")
	if executeError == nil || !strings.Contains(executeError.Error(), "without applying the mode") {
		t.Errorf("error = %v, want the unapplied mode reported", executeError)
	}
}

// pipelineSetAutomaticRerunMock records the automatic re-run change and the
// repository read.
type pipelineSetAutomaticRerunMock struct {
	called       bool
	repositoryID string
	isOn         bool
	answered     *bool
	isUnreported bool
	err          error
}

func (m *pipelineSetAutomaticRerunMock) SetPipelineRepositoryAutomaticInfrastructureRerun(ctx context.Context,
	repositoryID string, isOn bool) (*client.PipelineRepository, error) {
	m.called, m.repositoryID, m.isOn = true, repositoryID, isOn
	if m.err != nil {
		return nil, m.err
	}
	answered := m.answered
	if answered == nil && !m.isUnreported {
		answered = &isOn
	}
	return &client.PipelineRepository{ID: repositoryID, Owner: "acme", Name: "cluster",
		AutomaticInfrastructureRerun: answered}, nil
}

func TestPipelineRepositoriesSetAutomaticRerunSendsEachValue(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	for _, testCase := range []struct {
		value          string
		want           bool
		wantLine       string
		isSentenceWant bool
	}{
		{value: "on", want: true, wantLine: "Auto re-run:    on", isSentenceWant: true},
		{value: "off", want: false, wantLine: "Auto re-run:    off"},
		{value: "ON", want: true, wantLine: "Auto re-run:    on", isSentenceWant: true},
	} {
		mockClient := &pipelineSetAutomaticRerunMock{}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun",
			repositoryID, testCase.value)
		if executeError != nil {
			t.Fatalf("set-automatic-rerun %s error = %v", testCase.value, executeError)
		}
		if !mockClient.called || mockClient.repositoryID != repositoryID || mockClient.isOn != testCase.want {
			t.Errorf("set-automatic-rerun %s sent %+v", testCase.value, mockClient)
		}
		if !strings.Contains(output, testCase.wantLine) {
			t.Errorf("set-automatic-rerun %s output = %q, want %q", testCase.value, output, testCase.wantLine)
		}
		if strings.Contains(output, pipelineAutomaticRerunOnSentence) != testCase.isSentenceWant {
			t.Errorf("set-automatic-rerun %s output = %q, sentence wanted %v", testCase.value, output,
				testCase.isSentenceWant)
		}
	}
}

func TestPipelineRepositoriesSetAutomaticInfrastructureRerunAliasWorks(t *testing.T) {
	mockClient := &pipelineSetAutomaticRerunMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-infrastructure-rerun",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "on")
	if executeError != nil || !mockClient.called || !mockClient.isOn {
		t.Errorf("alias: error = %v mock = %+v", executeError, mockClient)
	}
}

func TestPipelineRepositoriesSetAutomaticRerunRefusesAnUnknownValueOrAnID(t *testing.T) {
	mockClient := &pipelineSetAutomaticRerunMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "sometimes")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("unknown value: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun", "acme/cluster", "on")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("owner/name: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
}

func TestPipelineRepositoriesSetAutomaticRerunFailsWhenNotStored(t *testing.T) {
	for _, mockClient := range []*pipelineSetAutomaticRerunMock{
		{answered: new(bool)},
		{isUnreported: true},
	} {
		_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun",
			"3fa85f64-5717-4562-b3fc-2c963f66afa6", "on")
		if executeError == nil || !strings.Contains(executeError.Error(), "without storing the automatic re-run") {
			t.Errorf("error = %v, want the unstored setting reported", executeError)
		}
	}
}

func TestPipelineRepositoriesSetAutomaticRerunPassesThePlatformError(t *testing.T) {
	mockClient := &pipelineSetAutomaticRerunMock{err: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "off")
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Errorf("error = %v, want the platform's error verbatim", executeError)
	}
}

func TestPipelineRepositoriesSetAutomaticRerunStructuredOutputCarriesTheField(t *testing.T) {
	mockClient := &pipelineSetAutomaticRerunMock{}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-automatic-rerun",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "on", "--output", "json")
	if executeError != nil {
		t.Fatalf("error = %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output %q is not JSON: %v", output, decodeError)
	}
	if decoded["automatic_infrastructure_rerun"] != true {
		t.Errorf("automatic_infrastructure_rerun = %v, want true", decoded["automatic_infrastructure_rerun"])
	}
}

func TestPipelineRepositoriesGetShowsTheAutomaticRerun(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	isOn := true
	for _, testCase := range []struct {
		value    *bool
		wantLine string
	}{
		{value: &isOn, wantLine: "Auto re-run:    on"},
		{value: new(bool), wantLine: "Auto re-run:    off"},
		{value: nil, wantLine: "Auto re-run:    -"},
	} {
		mockClient := &pipelineLaneMock{getRepositoryResult: &client.PipelineRepository{
			ID: repositoryID, Provider: "github", Owner: "acme", Name: "cluster", DefaultBranch: "main",
			AutomaticInfrastructureRerun: testCase.value,
		}}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "get", repositoryID)
		if executeError != nil {
			t.Fatalf("get error = %v", executeError)
		}
		if !strings.Contains(output, testCase.wantLine) {
			t.Errorf("output = %q, want %q", output, testCase.wantLine)
		}
	}
}

// pipelineSetActionCacheMock records the action cache change.
type pipelineSetActionCacheMock struct {
	called       bool
	repositoryID string
	isOn         bool
	answered     *bool
	isUnreported bool
	err          error
}

func (m *pipelineSetActionCacheMock) SetPipelineRepositoryActionCache(ctx context.Context,
	repositoryID string, isOn bool) (*client.PipelineRepository, error) {
	m.called, m.repositoryID, m.isOn = true, repositoryID, isOn
	if m.err != nil {
		return nil, m.err
	}
	answered := m.answered
	if answered == nil && !m.isUnreported {
		answered = &isOn
	}
	return &client.PipelineRepository{ID: repositoryID, Owner: "acme", Name: "cluster", ActionCache: answered}, nil
}

func TestPipelineRepositoriesSetActionCacheSendsEachValue(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	for _, testCase := range []struct {
		value          string
		want           bool
		wantLine       string
		isSentenceWant bool
	}{
		{value: "on", want: true, wantLine: "Action cache:   on", isSentenceWant: true},
		{value: "off", want: false, wantLine: "Action cache:   off"},
		{value: "On", want: true, wantLine: "Action cache:   on", isSentenceWant: true},
	} {
		mockClient := &pipelineSetActionCacheMock{}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-action-cache",
			repositoryID, testCase.value)
		if executeError != nil {
			t.Fatalf("set-action-cache %s error = %v", testCase.value, executeError)
		}
		if !mockClient.called || mockClient.repositoryID != repositoryID || mockClient.isOn != testCase.want {
			t.Errorf("set-action-cache %s sent %+v", testCase.value, mockClient)
		}
		if !strings.Contains(output, testCase.wantLine) {
			t.Errorf("set-action-cache %s output = %q, want %q", testCase.value, output, testCase.wantLine)
		}
		if strings.Contains(output, pipelineActionCacheOnSentence) != testCase.isSentenceWant {
			t.Errorf("set-action-cache %s output = %q, sentence wanted %v", testCase.value, output,
				testCase.isSentenceWant)
		}
	}
}

func TestPipelineRepositoriesSetActionCacheRefusesAnUnknownValueOrAnID(t *testing.T) {
	mockClient := &pipelineSetActionCacheMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-action-cache",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "maybe")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("unknown value: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-action-cache", "acme/cluster", "on")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("owner/name: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
}

func TestPipelineRepositoriesSetActionCacheFailsWhenNotStored(t *testing.T) {
	for _, mockClient := range []*pipelineSetActionCacheMock{
		{answered: new(bool)},
		{isUnreported: true},
	} {
		_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-action-cache",
			"3fa85f64-5717-4562-b3fc-2c963f66afa6", "on")
		if executeError == nil || !strings.Contains(executeError.Error(), "without storing the action cache") {
			t.Errorf("error = %v, want the unstored setting reported", executeError)
		}
	}
}

func TestPipelineRepositoriesSetActionCachePassesThePlatformError(t *testing.T) {
	mockClient := &pipelineSetActionCacheMock{err: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-action-cache",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "off")
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Errorf("error = %v, want the platform's error verbatim", executeError)
	}
}

func TestPipelineRepositoriesSetActionCacheStructuredOutputCarriesTheField(t *testing.T) {
	mockClient := &pipelineSetActionCacheMock{}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-action-cache",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "on", "--output", "json")
	if executeError != nil {
		t.Fatalf("error = %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output %q is not JSON: %v", output, decodeError)
	}
	if decoded["action_cache"] != true {
		t.Errorf("action_cache = %v, want true", decoded["action_cache"])
	}
}

// pipelineSetCarProofMock records the car proof change.
type pipelineSetCarProofMock struct {
	called        bool
	repositoryID  string
	carProof      string
	answered      *string
	isUnreported  bool
	isActionCache *bool
	err           error
}

func (m *pipelineSetCarProofMock) SetPipelineRepositoryCarProof(ctx context.Context,
	repositoryID string, carProof string) (*client.PipelineRepository, error) {
	m.called, m.repositoryID, m.carProof = true, repositoryID, carProof
	if m.err != nil {
		return nil, m.err
	}
	answered := m.answered
	if answered == nil && !m.isUnreported {
		answered = &carProof
	}
	return &client.PipelineRepository{ID: repositoryID, Owner: "acme", Name: "cluster", CarProof: answered,
		ActionCache: m.isActionCache}, nil
}

func TestPipelineRepositoriesSetCarProofSendsEachValue(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	isOn := true
	for _, testCase := range []struct {
		value    string
		want     string
		wantLine string
	}{
		{value: "auto", want: "auto", wantLine: "Car proof:      auto"},
		{value: "declared", want: "declared", wantLine: "Car proof:      declared"},
		{value: "off", want: "off", wantLine: "Car proof:      off"},
		{value: " AUTO ", want: "auto", wantLine: "Car proof:      auto"},
	} {
		mockClient := &pipelineSetCarProofMock{isActionCache: &isOn}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
			repositoryID, testCase.value)
		if executeError != nil {
			t.Fatalf("set-car-proof %s error = %v", testCase.value, executeError)
		}
		if !mockClient.called || mockClient.repositoryID != repositoryID || mockClient.carProof != testCase.want {
			t.Errorf("set-car-proof %s sent %+v", testCase.value, mockClient)
		}
		if !strings.Contains(output, testCase.wantLine) {
			t.Errorf("set-car-proof %s output = %q, want %q", testCase.value, output, testCase.wantLine)
		}
		if strings.Contains(output, pipelineCarProofNeedsActionCacheSentence) {
			t.Errorf("set-car-proof %s output = %q, want no action cache warning", testCase.value, output)
		}
	}
}

func TestPipelineRepositoriesSetCarProofWarnsWhileTheActionCacheIsOff(t *testing.T) {
	mockClient := &pipelineSetCarProofMock{isActionCache: new(bool)}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "auto")
	if executeError != nil {
		t.Fatalf("error = %v", executeError)
	}
	if !strings.Contains(output, pipelineCarProofNeedsActionCacheSentence) {
		t.Errorf("output = %q, want the action cache warning", output)
	}
	mockClient = &pipelineSetCarProofMock{isActionCache: new(bool)}
	output, executeError = runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "off")
	if executeError != nil || strings.Contains(output, pipelineCarProofNeedsActionCacheSentence) {
		t.Errorf("off: error = %v output = %q, want no warning", executeError, output)
	}
}

func TestPipelineRepositoriesSetCarProofRefusesAnUnknownValueOrAnID(t *testing.T) {
	mockClient := &pipelineSetCarProofMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "always")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("unknown value: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-car-proof", "acme/cluster", "auto")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("owner/name: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
}

func TestPipelineRepositoriesSetCarProofFailsWhenNotStored(t *testing.T) {
	declared := "declared"
	for _, mockClient := range []*pipelineSetCarProofMock{
		{answered: &declared},
		{isUnreported: true},
	} {
		_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
			"3fa85f64-5717-4562-b3fc-2c963f66afa6", "auto")
		if executeError == nil || !strings.Contains(executeError.Error(), "without storing the car proof") {
			t.Errorf("error = %v, want the unstored setting reported", executeError)
		}
	}
}

func TestPipelineRepositoriesSetCarProofPassesThePlatformError(t *testing.T) {
	mockClient := &pipelineSetCarProofMock{err: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "off")
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Errorf("error = %v, want the platform's error verbatim", executeError)
	}
}

func TestPipelineRepositoriesSetCarProofStructuredOutputCarriesTheField(t *testing.T) {
	isOn := true
	mockClient := &pipelineSetCarProofMock{isActionCache: &isOn}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-car-proof",
		"3fa85f64-5717-4562-b3fc-2c963f66afa6", "auto", "--output", "json")
	if executeError != nil {
		t.Fatalf("error = %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output %q is not JSON: %v", output, decodeError)
	}
	if decoded["car_proof"] != "auto" || decoded["action_cache"] != true {
		t.Errorf("car_proof = %v action_cache = %v, want auto and true", decoded["car_proof"], decoded["action_cache"])
	}
}

func TestPipelineRepositoriesGetShowsTheActionCacheAndCarProof(t *testing.T) {
	repositoryID := "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	isOn := true
	auto := "auto"
	for _, testCase := range []struct {
		actionCache   *bool
		carProof      *string
		wantLines     []string
		wantJSONField map[string]any
	}{
		{actionCache: &isOn, carProof: &auto,
			wantLines:     []string{"Action cache:   on", "Car proof:      auto"},
			wantJSONField: map[string]any{"action_cache": true, "car_proof": "auto"}},
		{actionCache: new(bool), carProof: nil,
			wantLines:     []string{"Action cache:   off", "Car proof:      -"},
			wantJSONField: map[string]any{"action_cache": false}},
		{actionCache: nil, carProof: nil,
			wantLines:     []string{"Action cache:   -", "Car proof:      -"},
			wantJSONField: map[string]any{}},
	} {
		repository := &client.PipelineRepository{
			ID: repositoryID, Provider: "github", Owner: "acme", Name: "cluster", DefaultBranch: "main",
			ActionCache: testCase.actionCache, CarProof: testCase.carProof,
		}
		output, executeError := runPipelineCommand(t, &pipelineLaneMock{getRepositoryResult: repository},
			"repositories", "get", repositoryID)
		if executeError != nil {
			t.Fatalf("get error = %v", executeError)
		}
		for _, wantLine := range testCase.wantLines {
			if !strings.Contains(output, wantLine) {
				t.Errorf("output = %q, want %q", output, wantLine)
			}
		}
		output, executeError = runPipelineCommand(t, &pipelineLaneMock{getRepositoryResult: repository},
			"repositories", "get", repositoryID, "-o", "json")
		if executeError != nil {
			t.Fatalf("get -o json error = %v", executeError)
		}
		var decoded map[string]any
		if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
			t.Fatalf("output %q is not JSON: %v", output, decodeError)
		}
		for field, want := range testCase.wantJSONField {
			if decoded[field] != want {
				t.Errorf("%s = %v, want %v", field, decoded[field], want)
			}
		}
		if testCase.carProof == nil {
			if _, isPresent := decoded["car_proof"]; isPresent {
				t.Errorf("car_proof present in %q, want it left out when unknown", output)
			}
		}
	}
}

// pipelineSetContinuousFailureFixMock records the continuous-failure fix change.
type pipelineSetContinuousFailureFixMock struct {
	called       bool
	repositoryID string
	value        string
	answered     *string
	isUnreported bool
	err          error
}

func (m *pipelineSetContinuousFailureFixMock) SetPipelineRepositoryContinuousFailureFix(ctx context.Context,
	repositoryID string, value string) (*client.PipelineRepository, error) {
	m.called, m.repositoryID, m.value = true, repositoryID, value
	if m.err != nil {
		return nil, m.err
	}
	answered := m.answered
	if answered == nil && !m.isUnreported {
		answered = &value
	}
	return &client.PipelineRepository{ID: repositoryID, Owner: "ankraio", Name: "cluster",
		ContinuousFailureFix: answered}, nil
}

func TestPipelineRepositoriesSetContinuousFailureFixSendsEachValue(t *testing.T) {
	repositoryID := "7627b292-5193-4a5f-a864-6b51116038be"
	for _, testCase := range []struct {
		value string
		want  string
	}{
		{value: "off", want: "off"},
		{value: "suggest", want: "suggest"},
		{value: "suggest_and_validate", want: "suggest_and_validate"},
		{value: " Suggest-And-Validate ", want: "suggest_and_validate"},
	} {
		mockClient := &pipelineSetContinuousFailureFixMock{}
		output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
			repositoryID, testCase.value)
		if executeError != nil {
			t.Fatalf("set-continuous-failure-fix %s error = %v", testCase.value, executeError)
		}
		if !mockClient.called || mockClient.repositoryID != repositoryID || mockClient.value != testCase.want {
			t.Errorf("set-continuous-failure-fix %s sent %+v", testCase.value, mockClient)
		}
		if !strings.Contains(output, "Failure fix:    "+testCase.want) {
			t.Errorf("set-continuous-failure-fix %s output = %q", testCase.value, output)
		}
	}
}

func TestPipelineRepositoriesSetContinuousFailureFixRefusesAnUnknownValueOrAnID(t *testing.T) {
	mockClient := &pipelineSetContinuousFailureFixMock{}
	_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
		"7627b292-5193-4a5f-a864-6b51116038be", "always")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("unknown value: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
	_, executeError = runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
		"ankraio/cluster", "suggest")
	if exitCodeFor(executeError) != exitUsage || mockClient.called {
		t.Errorf("owner/name: error = %v called=%v, want a usage error and no call", executeError, mockClient.called)
	}
}

func TestPipelineRepositoriesSetContinuousFailureFixFailsWhenNotStored(t *testing.T) {
	off := "off"
	for _, mockClient := range []*pipelineSetContinuousFailureFixMock{{answered: &off}, {isUnreported: true}} {
		_, executeError := runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
			"7627b292-5193-4a5f-a864-6b51116038be", "suggest")
		if executeError == nil || !strings.Contains(executeError.Error(), "without storing the continuous-failure fix") {
			t.Errorf("error = %v, want the unstored setting reported", executeError)
		}
	}
	failing := &pipelineSetContinuousFailureFixMock{err: errors.New("Pipeline repository not found")}
	_, executeError := runPipelineCommand(t, failing, "repositories", "set-continuous-failure-fix",
		"7627b292-5193-4a5f-a864-6b51116038be", "suggest")
	if executeError == nil || executeError.Error() != "Pipeline repository not found" {
		t.Errorf("error = %v, want the platform's error verbatim", executeError)
	}
}

func TestPipelineRepositoriesSetContinuousFailureFixStructuredOutputCarriesTheField(t *testing.T) {
	mockClient := &pipelineSetContinuousFailureFixMock{}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
		"7627b292-5193-4a5f-a864-6b51116038be", "suggest", "--output", "json")
	if executeError != nil {
		t.Fatalf("error = %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output %q is not JSON: %v", output, decodeError)
	}
	if decoded["continuous_failure_fix"] != "suggest" {
		t.Errorf("continuous_failure_fix = %v, want suggest", decoded["continuous_failure_fix"])
	}
}

func TestPipelineFixSuggestionLineSaysWhatAnkraDid(t *testing.T) {
	number := int64(9401)
	for name, testCase := range map[string]struct {
		repository client.PipelineRepository
		want       string
	}{
		"none": {repository: client.PipelineRepository{}, want: "none"},
		"unreadable": {repository: client.PipelineRepository{FixSuggestionUnavailable: "could not be read"},
			want: "unknown (could not be read)"},
		"opened": {repository: client.PipelineRepository{FixSuggestion: &client.PipelineFixSuggestion{
			StepKey: "go-test", Branch: "main", PullRequestNumber: &number,
			PullRequestURL: "https://github.com/ankraio/cluster/pull/9401"}},
			want: "PR #9401 for go-test on main (https://github.com/ankraio/cluster/pull/9401)"},
		"held": {repository: client.PipelineRepository{FixSuggestion: &client.PipelineFixSuggestion{
			StepKey: "lint", Branch: "main", State: "held", Reason: "no application"}},
			want: "held for lint on main: no application"},
	} {
		repository := testCase.repository
		if line := pipelineFixSuggestionLine(&repository); line != testCase.want {
			t.Errorf("%s: got %q, want %q", name, line, testCase.want)
		}
	}
}

func TestOnlyTheRepositoryReadPrintsTheFixSuggestionLine(t *testing.T) {
	mockClient := &pipelineSetContinuousFailureFixMock{}
	output, executeError := runPipelineCommand(t, mockClient, "repositories", "set-continuous-failure-fix",
		"7627b292-5193-4a5f-a864-6b51116038be", "suggest")
	if executeError != nil || strings.Contains(output, "Fix suggested") {
		t.Fatalf("a PATCH answer carries no suggestion, so no line is printed: %v %q", executeError, output)
	}
}
