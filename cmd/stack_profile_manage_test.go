package cmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// stackProfileManageMock records the owner-lifecycle calls the new commands
// make and answers each with a fixed payload.
type stackProfileManageMock struct {
	payload  json.RawMessage
	versions map[int]json.RawMessage

	createRequest       *client.CreateStackProfileFromStackRequest
	updateProfileID     string
	updateRequest       *client.UpdateStackProfileRequest
	deleteCalls         int
	saveRequest         *client.SaveStackProfileVersionRequest
	currentVersion      int
	versionRequested    int
	diffFrom            int
	diffTo              int
	deprecateRequest    *client.DeprecateStackProfileVersionRequest
	deprecatedVersion   int
	deprecateCalls      int
	undeprecatedVersion int
	undeprecateCalls    int
	profileDetail       *client.StackProfileDetail
	instantiationCalls  int
	shareSlug           string
	shareRemovedID      string
	shareListCalls      int
	approveRequest      *client.ApproveStackProfileSuggestionRequest
	rejectNote          string
	withdrawCalls       int
	launchRequest       *client.LaunchStackProfileDemoRequest
	demoStopped         string
	logo                *client.StackProfileLogo
	logoPutType         string
	logoClearCalls      int
	validatedDraftID    string
	rebaseRequest       *client.RebaseStackProfileDraftRequest
	rebaseDraft         *client.StackProfileDraft
	rebaseReadError     error
	rebaseReadID        string
	suggestionTitle     string
}

func (mock *stackProfileManageMock) answer() (json.RawMessage, error) {
	if mock.payload != nil {
		return mock.payload, nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func (mock *stackProfileManageMock) CreateStackProfile(requestContext context.Context, createRequest client.CreateStackProfileFromStackRequest) (json.RawMessage, error) {
	mock.createRequest = &createRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) UpdateStackProfile(requestContext context.Context, profileID string, updateRequest client.UpdateStackProfileRequest) (json.RawMessage, error) {
	mock.updateProfileID = profileID
	mock.updateRequest = &updateRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) DeleteStackProfile(requestContext context.Context, profileID string) (json.RawMessage, error) {
	mock.deleteCalls++
	return mock.answer()
}

func (mock *stackProfileManageMock) SaveStackProfileVersion(requestContext context.Context, profileID string, saveRequest client.SaveStackProfileVersionRequest) (json.RawMessage, error) {
	mock.saveRequest = &saveRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) SetStackProfileCurrentVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	mock.currentVersion = version
	return mock.answer()
}

func (mock *stackProfileManageMock) GetStackProfileVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	mock.versionRequested = version
	if payload, ok := mock.versions[version]; ok {
		return payload, nil
	}
	return mock.answer()
}

func (mock *stackProfileManageMock) DiffStackProfileVersions(requestContext context.Context, profileID string, fromVersion int, toVersion int) (json.RawMessage, error) {
	mock.diffFrom = fromVersion
	mock.diffTo = toVersion
	return mock.answer()
}

func (mock *stackProfileManageMock) DeprecateStackProfileVersion(requestContext context.Context, profileID string, version int, deprecateRequest client.DeprecateStackProfileVersionRequest) (json.RawMessage, error) {
	mock.deprecateCalls++
	mock.deprecatedVersion = version
	mock.deprecateRequest = &deprecateRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) UndeprecateStackProfileVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	mock.undeprecateCalls++
	mock.undeprecatedVersion = version
	return mock.answer()
}

func (mock *stackProfileManageMock) GetStackProfile(profileID string) (*client.StackProfileDetail, error) {
	return mock.profileDetail, nil
}

func (mock *stackProfileManageMock) ListStackProfileInstantiations(requestContext context.Context, profileID string) (json.RawMessage, error) {
	mock.instantiationCalls++
	return mock.answer()
}

func (mock *stackProfileManageMock) ListStackProfileShares(requestContext context.Context, profileID string) (json.RawMessage, error) {
	mock.shareListCalls++
	return mock.answer()
}

func (mock *stackProfileManageMock) CreateStackProfileShare(requestContext context.Context, profileID string, organisationSlug string) (json.RawMessage, error) {
	mock.shareSlug = organisationSlug
	return mock.answer()
}

func (mock *stackProfileManageMock) DeleteStackProfileShare(requestContext context.Context, profileID string, shareID string) (json.RawMessage, error) {
	mock.shareRemovedID = shareID
	return mock.answer()
}

func (mock *stackProfileManageMock) ListStackProfileSuggestions(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return mock.answer()
}

func (mock *stackProfileManageMock) GetStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string) (json.RawMessage, error) {
	return mock.answer()
}

func (mock *stackProfileManageMock) ApproveStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string, approveRequest client.ApproveStackProfileSuggestionRequest) (json.RawMessage, error) {
	mock.approveRequest = &approveRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) RejectStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string, note string) (json.RawMessage, error) {
	mock.rejectNote = note
	return mock.answer()
}

func (mock *stackProfileManageMock) WithdrawStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string) (json.RawMessage, error) {
	mock.withdrawCalls++
	return mock.answer()
}

func (mock *stackProfileManageMock) ListStackProfileDemos(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return mock.answer()
}

func (mock *stackProfileManageMock) LaunchStackProfileDemo(requestContext context.Context, profileID string, launchRequest client.LaunchStackProfileDemoRequest) (json.RawMessage, error) {
	mock.launchRequest = &launchRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) StopStackProfileDemo(requestContext context.Context, profileID string, workspaceID string) (json.RawMessage, error) {
	mock.demoStopped = workspaceID
	return mock.answer()
}

func (mock *stackProfileManageMock) GetStackProfileLogo(requestContext context.Context, profileID string) (*client.StackProfileLogo, error) {
	return mock.logo, nil
}

func (mock *stackProfileManageMock) PutStackProfileLogo(requestContext context.Context, profileID string, content []byte, contentType string) (json.RawMessage, error) {
	mock.logoPutType = contentType
	return mock.answer()
}

func (mock *stackProfileManageMock) DeleteStackProfileLogo(requestContext context.Context, profileID string) (json.RawMessage, error) {
	mock.logoClearCalls++
	return mock.answer()
}

func (mock *stackProfileManageMock) ValidateStackProfileDraft(requestContext context.Context, draftID string) (json.RawMessage, error) {
	mock.validatedDraftID = draftID
	return mock.answer()
}

func (mock *stackProfileManageMock) GetStackProfileDraft(draftID string) (*client.StackProfileDraft, error) {
	mock.rebaseReadID = draftID
	return mock.rebaseDraft, mock.rebaseReadError
}

func (mock *stackProfileManageMock) RebaseStackProfileDraft(requestContext context.Context, draftID string, rebaseRequest client.RebaseStackProfileDraftRequest) (json.RawMessage, error) {
	mock.rebaseRequest = &rebaseRequest
	return mock.answer()
}

func (mock *stackProfileManageMock) SubmitStackProfileSuggestion(requestContext context.Context, draftID string, title string) (json.RawMessage, error) {
	mock.suggestionTitle = title
	return mock.answer()
}

// resetStackProfileCommandFlags returns package-var commands' sticky flags
// (including slice flags) to their defaults between tests.
func resetStackProfileCommandFlags(t *testing.T, commands ...*cobra.Command) {
	t.Helper()
	for _, command := range commands {
		command.Flags().VisitAll(func(flag *pflag.Flag) {
			if sliceValue, ok := flag.Value.(pflag.SliceValue); ok {
				_ = sliceValue.Replace([]string{})
			} else {
				_ = flag.Value.Set(flag.DefValue)
			}
			flag.Changed = false
		})
	}
}

func runStackProfilesCommand(t *testing.T, mock any, input string, arguments ...string) (string, error) {
	t.Helper()
	setMockClient(t, mock)
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	rootCmd.SetErr(&output)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(append([]string{"stack-profiles"}, arguments...))
	executeError := rootCmd.Execute()
	return output.String(), executeError
}

func TestStackProfilesCreateRequiresNameAndStack(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesCreateCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "create"); executeError == nil {
		t.Fatal("expected an error without --name")
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "create", "--name", "postgres-ha"); executeError == nil {
		t.Fatal("expected an error without --stack")
	}
	if mock.createRequest != nil {
		t.Fatal("expected no create call on usage errors")
	}
}

func TestStackProfilesCreateMapsRequest(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesCreateCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "create",
		"--name", "postgres-ha", "--stack", "postgres", "--cluster", testClusterUUID,
		"--description", "Production PostgreSQL", "--category", "database",
		"--tag", "postgresql", "--tag", "ha", "--visibility", "public",
		"--changelog", "first cut")
	if executeError != nil {
		t.Fatalf("create failed: %v", executeError)
	}
	request := mock.createRequest
	if request == nil {
		t.Fatal("expected a create call")
	}
	if request.Name != "postgres-ha" || request.StackName != "postgres" ||
		request.SourceClusterID != testClusterUUID || request.Category != "database" {
		t.Errorf("request = %+v", request)
	}
	if request.Description == nil || *request.Description != "Production PostgreSQL" {
		t.Errorf("description = %v", request.Description)
	}
	if request.Visibility == nil || *request.Visibility != "public" {
		t.Errorf("visibility = %v", request.Visibility)
	}
	if len(request.Tags) != 2 || request.Tags[0] != "postgresql" || request.Tags[1] != "ha" {
		t.Errorf("tags = %v", request.Tags)
	}
	if !request.IncludeAddonConfigurations {
		t.Error("expected include_addon_configurations to default true")
	}
}

func TestStackProfilesUpdateSendsOnlyChangedFields(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesUpdateCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "update", "profile-1",
		"--description", "Updated", "--visibility", "organisation")
	if executeError != nil {
		t.Fatalf("update failed: %v", executeError)
	}
	request := mock.updateRequest
	if request == nil {
		t.Fatal("expected an update call")
	}
	if request.Description == nil || *request.Description != "Updated" {
		t.Errorf("description = %v", request.Description)
	}
	if request.Visibility == nil || *request.Visibility != "organisation" {
		t.Errorf("visibility = %v", request.Visibility)
	}
	if request.Name != nil || request.Category != nil || request.LogoURL != nil || request.Tags != nil {
		t.Errorf("unset fields must stay nil: %+v", request)
	}
}

func TestStackProfilesUpdateWithoutFlagsIsUsageError(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesUpdateCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "update", "profile-1"); executeError == nil {
		t.Fatal("expected a usage error with no flags")
	}
	if mock.updateRequest != nil {
		t.Fatal("expected no update call")
	}
}

func TestStackProfilesDeleteConfirmation(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeleteCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "n\n", "delete", "profile-1"); executeError == nil {
		t.Fatal("expected the declined confirmation to error")
	}
	if mock.deleteCalls != 0 {
		t.Fatalf("expected no delete call on decline, got %d", mock.deleteCalls)
	}
	resetStackProfileCommandFlags(t, stackProfilesDeleteCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "delete", "profile-1", "--yes"); executeError != nil {
		t.Fatalf("delete --yes failed: %v", executeError)
	}
	if mock.deleteCalls != 1 {
		t.Fatalf("expected one delete call, got %d", mock.deleteCalls)
	}
}

func TestStackProfilesSaveVersionMapsRequest(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesSaveVersionCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "save-version", "profile-1",
		"--stack", "postgres", "--cluster", testClusterUUID,
		"--channel", "beta", "--changelog", "chart bump")
	if executeError != nil {
		t.Fatalf("save-version failed: %v", executeError)
	}
	request := mock.saveRequest
	if request == nil {
		t.Fatal("expected a save-version call")
	}
	if request.StackName != "postgres" || request.SourceClusterID != testClusterUUID ||
		request.Channel != "beta" {
		t.Errorf("request = %+v", request)
	}
	if request.Changelog == nil || *request.Changelog != "chart bump" {
		t.Errorf("changelog = %v", request.Changelog)
	}
}

func TestStackProfilesSetCurrentVersionParsesPrefixedVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesSetCurrentVersionCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "set-current-version", "profile-1", "v3"); executeError != nil {
		t.Fatalf("set-current-version failed: %v", executeError)
	}
	if mock.currentVersion != 3 {
		t.Errorf("version = %d, want 3", mock.currentVersion)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "set-current-version", "profile-1", "abc"); executeError == nil {
		t.Fatal("expected an error for a malformed version")
	}
}

func TestStackProfilesDiffRequiresRange(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDiffCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "diff", "profile-1"); executeError == nil {
		t.Fatal("expected an error without --from/--to")
	}
	resetStackProfileCommandFlags(t, stackProfilesDiffCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "diff", "profile-1",
		"--from", "v1", "--to", "2"); executeError != nil {
		t.Fatalf("diff failed: %v", executeError)
	}
	if mock.diffFrom != 1 || mock.diffTo != 2 {
		t.Errorf("diff range = %d..%d, want 1..2", mock.diffFrom, mock.diffTo)
	}
}

func TestStackProfilesDeploymentsCallsInstantiations(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(`{"result":[]}`)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deployments", "profile-1", "-o", "json")
	if executeError != nil {
		t.Fatalf("deployments failed: %v", executeError)
	}
	if mock.instantiationCalls != 1 {
		t.Fatalf("expected one instantiations call, got %d", mock.instantiationCalls)
	}
	if !strings.Contains(output, `"result"`) {
		t.Errorf("output = %q", output)
	}
}

const fleetDeploymentsPayload = `{"current_version": 2, "result": [
  {"id": "i-1", "target_cluster_id": "0b7c4d0c-1111-1111-1111-111111111111", "cluster_name": "prod-eu", "stack_name": "hello-fleet", "stack_state": "up", "version": 1, "outdated": true, "created_at": "2026-09-10T19:49:37Z"},
  {"id": "i-2", "target_cluster_id": "22222222-2222-2222-2222-222222222222", "cluster_name": "prod-us", "stack_name": "hello-fleet", "stack_state": "up", "version": 2, "outdated": false, "created_at": "2026-09-10T20:03:41Z"}
]}`

func TestStackProfilesDeploymentsRendersFleetTable(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(fleetDeploymentsPayload)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deployments", "profile-1")
	if executeError != nil {
		t.Fatalf("deployments failed: %v", executeError)
	}
	for _, want := range []string{
		"Current version v2",
		"2 deployments across 2 clusters",
		"1 behind v2",
		"prod-eu", "update available (v2)",
		"prod-us", "up to date",
		"rollout <profile> --all --outdated",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, `"result"`) {
		t.Errorf("default output should be a table, got JSON:\n%s", output)
	}

	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	output, executeError = runStackProfilesCommand(t, mock, "", "deployments", "profile-1", "--outdated")
	if executeError != nil {
		t.Fatalf("deployments --outdated failed: %v", executeError)
	}
	if !strings.Contains(output, "prod-eu") || strings.Contains(output, "prod-us") {
		t.Errorf("--outdated should keep only the outdated row:\n%s", output)
	}
}

func TestStackProfilesDeploymentsEmptyFleet(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(`{"current_version": 1, "result": []}`)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deployments", "profile-1")
	if executeError != nil {
		t.Fatalf("deployments failed: %v", executeError)
	}
	if !strings.Contains(output, "No stack has been deployed from this profile yet") {
		t.Errorf("output = %q", output)
	}
}

func encodedProfileVersion(t *testing.T, version int, manifestName string, content string) json.RawMessage {
	t.Helper()
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	return json.RawMessage(`{"version": ` + strconv.Itoa(version) + `, "channel": "stable", "spec": {"stacks": [{"name": "web", "manifests": [{"name": "` + manifestName + `", "manifest_base64": "` + encoded + `"}], "addons": []}]}}`)
}

func TestStackProfilesDiffRendersContentDiff(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDiffCmd)
	mock := &stackProfileManageMock{
		payload: json.RawMessage(`{"changes": [{"key": "stack:web/manifest:web-deployment", "change_type": "modified"}]}`),
		versions: map[int]json.RawMessage{
			1: encodedProfileVersion(t, 1, "web-deployment", "kind: Deployment\nspec:\n  replicas: 2\n  image: nginx:1.27\n"),
			2: encodedProfileVersion(t, 2, "web-deployment", "kind: Deployment\nspec:\n  replicas: 2\n  image: nginx:1.29\n"),
		},
	}
	output, executeError := runStackProfilesCommand(t, mock, "", "diff", "profile-1", "--from", "1", "--to", "2")
	if executeError != nil {
		t.Fatalf("diff failed: %v", executeError)
	}
	for _, want := range []string{
		"--- manifest:web-deployment (v1)",
		"+++ manifest:web-deployment (v2)",
		"-  image: nginx:1.27",
		"+  image: nginx:1.29",
		"1 resource changed, 0 unchanged, v1 -> v2.",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "content_hash") {
		t.Errorf("default output should be a content diff, not the hash payload:\n%s", output)
	}

	resetStackProfileCommandFlags(t, stackProfilesDiffCmd)
	output, executeError = runStackProfilesCommand(t, mock, "", "diff", "profile-1", "--from", "1", "--to", "2", "-o", "json")
	if executeError != nil {
		t.Fatalf("diff -o json failed: %v", executeError)
	}
	if !strings.Contains(output, `"change_type"`) {
		t.Errorf("-o json should return the platform payload:\n%s", output)
	}
}

func TestStackProfilesDiffReportsAddedAndRemovedResources(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDiffCmd)
	mock := &stackProfileManageMock{
		versions: map[int]json.RawMessage{
			1: encodedProfileVersion(t, 1, "old-config", "kind: ConfigMap\n"),
			2: encodedProfileVersion(t, 2, "new-config", "kind: Secret\n"),
		},
	}
	output, executeError := runStackProfilesCommand(t, mock, "", "diff", "profile-1", "--from", "1", "--to", "2")
	if executeError != nil {
		t.Fatalf("diff failed: %v", executeError)
	}
	for _, want := range []string{"+++ /dev/null", "-kind: ConfigMap", "--- /dev/null", "+kind: Secret", "2 resources changed"} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
}

func TestStackProfilesShareLifecycle(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesShareListCmd, stackProfilesShareAddCmd, stackProfilesShareRemoveCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "share", "add", "profile-1", "acme-corp"); executeError != nil {
		t.Fatalf("share add failed: %v", executeError)
	}
	if mock.shareSlug != "acme-corp" {
		t.Errorf("slug = %q", mock.shareSlug)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "share", "list", "profile-1"); executeError != nil {
		t.Fatalf("share list failed: %v", executeError)
	}
	if mock.shareListCalls != 1 {
		t.Errorf("share list calls = %d", mock.shareListCalls)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "share", "remove", "profile-1", "share-9"); executeError != nil {
		t.Fatalf("share remove failed: %v", executeError)
	}
	if mock.shareRemovedID != "share-9" {
		t.Errorf("removed share = %q", mock.shareRemovedID)
	}
}

func TestStackProfilesSuggestionVerbs(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesSuggestionsApproveCmd, stackProfilesSuggestionsRejectCmd,
		stackProfilesSuggestionsWithdrawCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "suggestions", "approve",
		"profile-1", "suggestion-1", "--changelog", "From the community"); executeError != nil {
		t.Fatalf("approve failed: %v", executeError)
	}
	if mock.approveRequest == nil || mock.approveRequest.Channel != "stable" ||
		mock.approveRequest.Changelog == nil || *mock.approveRequest.Changelog != "From the community" {
		t.Errorf("approve request = %+v", mock.approveRequest)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "suggestions", "reject",
		"profile-1", "suggestion-1", "--note", "Conflicts with naming"); executeError != nil {
		t.Fatalf("reject failed: %v", executeError)
	}
	if mock.rejectNote != "Conflicts with naming" {
		t.Errorf("reject note = %q", mock.rejectNote)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "suggestions", "withdraw",
		"profile-1", "suggestion-1"); executeError != nil {
		t.Fatalf("withdraw failed: %v", executeError)
	}
	if mock.withdrawCalls != 1 {
		t.Errorf("withdraw calls = %d", mock.withdrawCalls)
	}
}

func TestStackProfilesDemoLaunchSendsOnlyChangedFields(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDemoLaunchCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "demo", "launch", "profile-1"); executeError != nil {
		t.Fatalf("demo launch failed: %v", executeError)
	}
	if mock.launchRequest == nil || mock.launchRequest.Version != nil || mock.launchRequest.TTLHours != nil {
		t.Errorf("default launch request = %+v", mock.launchRequest)
	}
	resetStackProfileCommandFlags(t, stackProfilesDemoLaunchCmd)
	if _, executeError := runStackProfilesCommand(t, mock, "", "demo", "launch", "profile-1",
		"--version", "v2", "--ttl-hours", "4", "--set", "replicas=1"); executeError != nil {
		t.Fatalf("demo launch with flags failed: %v", executeError)
	}
	request := mock.launchRequest
	if request.Version == nil || *request.Version != 2 || request.TTLHours == nil || *request.TTLHours != 4 {
		t.Errorf("launch request = %+v", request)
	}
	if len(request.Parameters) != 1 || request.Parameters[0].Name != "replicas" || request.Parameters[0].Value != "1" {
		t.Errorf("parameters = %+v", request.Parameters)
	}
}

func TestStackProfilesDemoStop(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDemoStopCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "demo", "stop", "profile-1", "workspace-1"); executeError != nil {
		t.Fatalf("demo stop failed: %v", executeError)
	}
	if mock.demoStopped != "workspace-1" {
		t.Errorf("stopped workspace = %q", mock.demoStopped)
	}
}

func TestStackProfilesLogoGetWritesFile(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesLogoGetCmd)
	outputPath := filepath.Join(t.TempDir(), "logo.png")
	mock := &stackProfileManageMock{logo: &client.StackProfileLogo{
		Content: []byte("png-bytes"), ContentType: "image/png"}}
	if _, executeError := runStackProfilesCommand(t, mock, "", "logo", "get", "profile-1",
		"--output", outputPath); executeError != nil {
		t.Fatalf("logo get failed: %v", executeError)
	}
	written, readError := os.ReadFile(outputPath)
	if readError != nil || string(written) != "png-bytes" {
		t.Fatalf("written = %q, error = %v", written, readError)
	}
}

func TestStackProfilesLogoSetRejectsNonImages(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesLogoSetCmd)
	notAnImage := filepath.Join(t.TempDir(), "notes.txt")
	if writeError := os.WriteFile(notAnImage, []byte("plain text, not an image"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "logo", "set", "profile-1", notAnImage); executeError == nil {
		t.Fatal("expected the non-image upload to be refused")
	}
	if mock.logoPutType != "" {
		t.Fatal("expected no upload call")
	}
}

func TestStackProfilesDraftRebaseReviewedVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfileDraftsRebaseCmd)
	mock := &stackProfileManageMock{rebaseReadError: os.ErrPermission}
	if _, err := runStackProfilesCommand(t, mock, "", "drafts", "rebase", "draft-1", "--expected-version", "4"); err != nil {
		t.Fatal(err)
	}
	if mock.rebaseReadID != "" || mock.rebaseRequest == nil || mock.rebaseRequest.Version != 4 {
		t.Fatalf("read = %q, rebase = %+v", mock.rebaseReadID, mock.rebaseRequest)
	}
}

func TestStackProfilesDraftRebaseInvalidVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfileDraftsRebaseCmd)
	mock := &stackProfileManageMock{rebaseDraft: &client.StackProfileDraft{Version: 7}}
	if _, err := runStackProfilesCommand(t, mock, "", "drafts", "rebase", "draft-1", "--expected-version", "0"); err == nil || mock.rebaseReadID != "" || mock.rebaseRequest != nil {
		t.Fatalf("err = %v, read = %q, rebase = %+v", err, mock.rebaseReadID, mock.rebaseRequest)
	}
}

func TestStackProfilesDraftRebaseRequiresVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfileDraftsRebaseCmd)
	for _, mock := range []*stackProfileManageMock{
		{rebaseReadError: os.ErrPermission},
		{rebaseDraft: &client.StackProfileDraft{}},
	} {
		if _, err := runStackProfilesCommand(t, mock, "", "drafts", "rebase", "draft-1"); err == nil || mock.rebaseRequest != nil {
			t.Fatalf("rebase without a version: err = %v, request = %+v", err, mock.rebaseRequest)
		}
	}
}

func TestStackProfilesDraftVerbTwins(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfileDraftsValidateCmd, stackProfileDraftsRebaseCmd,
		stackProfileDraftsSubmitSuggestionCmd)
	mock := &stackProfileManageMock{rebaseDraft: &client.StackProfileDraft{Version: 7}}
	if _, executeError := runStackProfilesCommand(t, mock, "", "drafts", "validate", "draft-1"); executeError != nil {
		t.Fatalf("drafts validate failed: %v", executeError)
	}
	if mock.validatedDraftID != "draft-1" {
		t.Errorf("validated draft = %q", mock.validatedDraftID)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "drafts", "rebase", "draft-1"); executeError != nil {
		t.Fatalf("drafts rebase failed: %v", executeError)
	}
	if mock.rebaseRequest == nil || mock.rebaseRequest.Strategy != "acknowledge" || mock.rebaseRequest.Version != 7 || mock.rebaseReadID != "draft-1" {
		t.Errorf("rebase request = %+v", mock.rebaseRequest)
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "drafts", "submit-suggestion", "draft-1"); executeError == nil {
		t.Fatal("expected an error without --title")
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "drafts", "submit-suggestion", "draft-1",
		"--title", "Bump replicas"); executeError != nil {
		t.Fatalf("drafts submit-suggestion failed: %v", executeError)
	}
	if mock.suggestionTitle != "Bump replicas" {
		t.Errorf("suggestion title = %q", mock.suggestionTitle)
	}
}

func TestStackProfilesUpdateValidatesOutputBeforeRequest(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesUpdateCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "update", "profile-1",
		"--description", "x", "-o", "bogus"); executeError == nil {
		t.Fatal("expected an invalid -o to error")
	}
	if mock.updateRequest != nil {
		t.Fatal("expected no update call with an invalid output format")
	}
}

func TestStackProfilesDeprecateSendsTheReasonNoteAndReferences(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	output, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "v3",
		"--reason", "cve", "--note", "Fixed in v11; see the advisory.",
		"--reference", "CVE-2026-12345", "--reference", "https://example.test/advisory")
	if executeError != nil {
		t.Fatalf("deprecate failed: %v", executeError)
	}
	request := mock.deprecateRequest
	if request == nil {
		t.Fatal("expected a deprecate call")
	}
	if request.Reason != "cve" {
		t.Errorf("reason = %q, want cve", request.Reason)
	}
	if request.Note != "Fixed in v11; see the advisory." {
		t.Errorf("note = %q", request.Note)
	}
	if len(request.References) != 2 || request.References[1] != "https://example.test/advisory" {
		t.Errorf("references = %v", request.References)
	}
	if mock.deprecatedVersion != 3 {
		t.Errorf("version = %d, want 3", mock.deprecatedVersion)
	}
	if !strings.Contains(output, "Deprecated postgres-ha v3 (CVE).") {
		t.Errorf("output = %q, want the confirmation line", output)
	}
}

func TestStackProfilesDeprecateAcceptsTheHyphenatedReasonSpelling(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	output, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "3",
		"--reason", "critical-bug")
	if executeError != nil {
		t.Fatalf("deprecate failed: %v", executeError)
	}
	if mock.deprecateRequest == nil || mock.deprecateRequest.Reason != "critical_bug" {
		t.Fatalf("reason = %+v, want the snake_case critical_bug on the wire", mock.deprecateRequest)
	}
	if !strings.Contains(output, "Deprecated postgres-ha v3 (critical bug).") {
		t.Errorf("output = %q, want the human label", output)
	}
}

func TestStackProfilesDeprecateOmitsAnEmptyNoteAndReferenceList(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "v2",
		"--reason", "incompatibility"); executeError != nil {
		t.Fatalf("deprecate failed: %v", executeError)
	}
	request := mock.deprecateRequest
	if request == nil {
		t.Fatal("expected a deprecate call")
	}
	if request.Note != "" || len(request.References) != 0 {
		t.Errorf("request = %+v, want no note and no references", request)
	}
}

func TestStackProfilesDeprecateRejectsAnUnknownReason(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "v3",
		"--reason", "just-because")
	if executeError == nil {
		t.Fatal("expected an unknown reason to be refused")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	for _, want := range []string{"incompatibility", "critical-bug", "cve"} {
		if !strings.Contains(executeError.Error(), want) {
			t.Errorf("error = %q, want it to list %q", executeError, want)
		}
	}
	if mock.deprecateCalls != 0 {
		t.Errorf("expected no API call on a usage error, got %d", mock.deprecateCalls)
	}
}

func TestStackProfilesDeprecateRequiresAReason(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "v3")
	if executeError == nil {
		t.Fatal("expected a missing --reason to be refused")
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Errorf("exit code = %d, want %d", exitCodeFor(executeError), exitUsage)
	}
	if mock.deprecateCalls != 0 {
		t.Errorf("expected no API call without a reason, got %d", mock.deprecateCalls)
	}
}

func TestStackProfilesDeprecateRejectsAMalformedVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{}
	_, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "latest",
		"--reason", "cve")
	if executeError == nil {
		t.Fatal("expected a malformed version to be refused")
	}
	if mock.deprecateCalls != 0 {
		t.Errorf("expected no API call on a malformed version, got %d", mock.deprecateCalls)
	}
}

func TestStackProfilesDeprecatePrintsTheReturnedSummaryAsJSON(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeprecateCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(`{"version":3,"deprecation":{"reason":"cve"}}`)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deprecate", "postgres-ha", "v3",
		"--reason", "cve", "-o", "json")
	if executeError != nil {
		t.Fatalf("deprecate -o json failed: %v", executeError)
	}
	if !strings.Contains(output, `"deprecation"`) {
		t.Errorf("output = %q, want the returned version summary", output)
	}
	if strings.Contains(output, "Deprecated postgres-ha") {
		t.Errorf("output = %q, want structured output only", output)
	}
}

func TestStackProfilesUndeprecateLiftsTheDeprecation(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesUndeprecateCmd)
	mock := &stackProfileManageMock{}
	output, executeError := runStackProfilesCommand(t, mock, "", "undeprecate", "postgres-ha", "v3")
	if executeError != nil {
		t.Fatalf("undeprecate failed: %v", executeError)
	}
	if mock.undeprecateCalls != 1 || mock.undeprecatedVersion != 3 {
		t.Fatalf("undeprecate calls = %d, version = %d", mock.undeprecateCalls, mock.undeprecatedVersion)
	}
	if !strings.Contains(output, "Version 3 of postgres-ha is no longer deprecated.") {
		t.Errorf("output = %q, want the confirmation line", output)
	}
}

func TestStackProfilesUndeprecateRejectsAMalformedVersion(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesUndeprecateCmd)
	mock := &stackProfileManageMock{}
	if _, executeError := runStackProfilesCommand(t, mock, "", "undeprecate", "postgres-ha", "newest"); executeError == nil {
		t.Fatal("expected a malformed version to be refused")
	}
	if mock.undeprecateCalls != 0 {
		t.Errorf("expected no API call on a malformed version, got %d", mock.undeprecateCalls)
	}
}

// deprecatedProfileDetail is a two-version profile whose v1 was withdrawn
// for a CVE, as `get` reads it.
func deprecatedProfileDetail(note *string) *client.StackProfileDetail {
	return &client.StackProfileDetail{
		Profile: client.StackProfileSummary{
			ID: "profile-1", Name: "postgres-ha", Category: "database",
			Visibility: "organisation", LatestVersion: 2, CurrentVersion: 2,
		},
		Versions: []client.StackProfileVersionSummary{
			{
				ID: "version-1", Version: 1, Channel: "stable", CreatedAt: "2026-09-10T19:49:37Z",
				Deprecation: &client.StackProfileVersionDeprecation{
					Reason:       "cve",
					Note:         note,
					References:   []string{"CVE-2026-12345"},
					DeprecatedAt: "2026-09-21T22:10:00.123456Z",
				},
			},
			{ID: "version-2", Version: 2, Channel: "stable", CreatedAt: "2026-09-11T08:00:00Z"},
		},
	}
}

func TestStackProfilesGetShowsDeprecatedVersionsInTheStatusColumn(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesGetCmd)
	note := "Fixed in v11; see the advisory."
	mock := &stackProfileManageMock{profileDetail: deprecatedProfileDetail(&note)}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("stack-profiles", "get", "postgres-ha"); executeError != nil {
			t.Fatalf("get failed: %v", executeError)
		}
	})

	for _, want := range []string{"STATUS", "deprecated: CVE - Fixed in v11; see the advisory."} {
		if !strings.Contains(output, want) {
			t.Errorf("output = %q, want %q", output, want)
		}
	}
}

func TestStackProfilesGetShowsADashForVersionsThatAreNotDeprecated(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesGetCmd)
	mock := &stackProfileManageMock{profileDetail: deprecatedProfileDetail(nil)}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("stack-profiles", "get", "postgres-ha"); executeError != nil {
			t.Fatalf("get failed: %v", executeError)
		}
	})

	if !strings.Contains(output, "deprecated: CVE") {
		t.Errorf("output = %q, want the reason without a note", output)
	}
	if strings.Contains(output, "deprecated: CVE -") {
		t.Errorf("output = %q, want no note separator when there is no note", output)
	}
	if !strings.Contains(output, "│ -") {
		t.Errorf("output = %q, want a dash for the version that is still fit to deploy", output)
	}
}

func TestStackProfileVersionStatusCellTruncatesALongNote(t *testing.T) {
	note := strings.Repeat("a", 120)
	cell := stackProfileVersionStatusCell(&client.StackProfileVersionDeprecation{Reason: "critical_bug", Note: &note})
	if !strings.HasPrefix(cell, "deprecated: critical bug - ") {
		t.Fatalf("cell = %q", cell)
	}
	if len([]rune(cell)) != len([]rune("deprecated: critical bug - "))+60 {
		t.Errorf("cell = %q, want the note cut at 60 runes", cell)
	}
}

const fleetDeprecatedDeploymentsPayload = `{"current_version": 3, "result": [
  {"id": "i-1", "target_cluster_id": "0b7c4d0c-1111-1111-1111-111111111111", "cluster_name": "prod-eu", "stack_name": "hello-fleet", "stack_state": "up", "version": 1, "outdated": true, "deprecated": true, "created_at": "2026-09-10T19:49:37Z"},
  {"id": "i-2", "target_cluster_id": "22222222-2222-2222-2222-222222222222", "cluster_name": "prod-us", "stack_name": "hello-fleet", "stack_state": "up", "version": 3, "outdated": false, "deprecated": false, "created_at": "2026-09-10T20:03:41Z"}
]}`

func TestStackProfilesDeploymentsShowsDeprecatedAheadOfOutdated(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(fleetDeprecatedDeploymentsPayload)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deployments", "profile-1")
	if executeError != nil {
		t.Fatalf("deployments failed: %v", executeError)
	}
	if !strings.Contains(output, "deprecated") {
		t.Errorf("output = %q, want the deprecated status", output)
	}
	if strings.Contains(output, "update available") {
		t.Errorf("output = %q, want deprecated to take precedence over outdated", output)
	}
	if !strings.Contains(output, "1 on a deprecated version") {
		t.Errorf("output = %q, want the deprecated count in the summary line", output)
	}
}

func TestStackProfilesDeploymentsOmitsTheDeprecatedCountWhenThereIsNone(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesDeploymentsCmd)
	mock := &stackProfileManageMock{payload: json.RawMessage(fleetDeploymentsPayload)}
	output, executeError := runStackProfilesCommand(t, mock, "", "deployments", "profile-1")
	if executeError != nil {
		t.Fatalf("deployments failed: %v", executeError)
	}
	if strings.Contains(output, "on a deprecated version") {
		t.Errorf("output = %q, want no deprecated count when no deployment is on one", output)
	}
}
