package cmd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/jedib0t/go-pretty/v6/text"
)

//go:generate go run ../tools/genmockadapter -dir .

// baseMock owns stateless defaults once; narrow doubles define only their handlers.
type baseMock struct{}

func (m baseMock) SetOrganisationOverride(string) {}

// The sessions lane is absent on the base mock so every existing chat test
// keeps exercising the legacy StreamChat path it scripts.
func (m baseMock) CreateChatSession(client.CreateChatSessionRequest) (*client.ChatSession, error) {
	return nil, client.ErrChatSessionsUnavailable
}

func (m baseMock) SubmitChatTurn(string, client.ChatRequest) (*client.SubmitChatTurnResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StreamChatSessionEvents(string, int64) (<-chan client.ChatStreamEvent, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelChatSession(string) error { return errors.New("not implemented") }

func (m baseMock) RegenerateChatTitle(string) error { return errors.New("not implemented") }

func (m baseMock) OrganisationOverride() string { return "" }

func (m baseMock) SetProjectOverride(string) {}

func (m baseMock) ProjectOverride() string { return "" }

func (m baseMock) SetCostProjectScope(string) {}

func (m baseMock) SetSecurityProjectScope(string) {}

func (m baseMock) StartBoxCommand(ctx context.Context, box uuid.UUID, command client.BoxCommand) (uuid.UUID, error) {
	return uuid.Nil, errors.New("not implemented")
}

func (m baseMock) ControlBoxCommand(ctx context.Context, box, run uuid.UUID, control client.BoxCommandControl) error {
	return errors.New("not implemented")
}

func (m baseMock) StreamBoxCommand(ctx context.Context, box, run uuid.UUID, offsets client.WorkspaceRunOffsets, attached func(), consume func(client.WorkspaceRunEvent) error) error {
	return errors.New("not implemented")
}

func (m baseMock) ListBoxes(ctx context.Context, query client.BoxQuery) (*client.BoxList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateBox(ctx context.Context, input client.BoxCreate, key string) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBox(ctx context.Context, id uuid.UUID) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteBox(ctx context.Context, id uuid.UUID) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PauseBox(ctx context.Context, id uuid.UUID) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResumeBox(ctx context.Context, id uuid.UUID) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResizeBox(ctx context.Context, id uuid.UUID, size string) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateBox(ctx context.Context, id uuid.UUID, change client.BoxChange) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ForkBox(ctx context.Context, id uuid.UUID, name string, count int, key string) (*client.BoxFork, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListBoxPorts(ctx context.Context, id uuid.UUID) (*client.BoxPortList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PublishBoxPort(ctx context.Context, id uuid.UUID, port int, access string) (*client.BoxPort, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnpublishBoxPort(ctx context.Context, id uuid.UUID, port int) error {
	return errors.New("not implemented")
}

func (m baseMock) ListBoxSnapshots(ctx context.Context, id uuid.UUID) (*client.BoxSnapshotList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveBoxSnapshot(ctx context.Context, id uuid.UUID, name string) (*client.BoxSnapshot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteBoxSnapshot(ctx context.Context, id uuid.UUID, snapshotID uuid.UUID) (*client.BoxSnapshot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestoreBoxSnapshot(ctx context.Context, id uuid.UUID, snapshotID uuid.UUID) (*client.BoxResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBoxHistory(ctx context.Context, id uuid.UUID, cursor string, limit int) (*client.BoxHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBoxUsage(ctx context.Context, id uuid.UUID) (*client.BoxUsage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProjects() ([]client.ProjectSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCurrentProject() (*client.ProjectSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProject(string) (*client.ProjectSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateProject(client.CreateProjectRequest) (*client.ProjectSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProject(string, client.UpdateProjectRequest) (*client.ProjectSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteProject(string) (*client.DeleteProjectResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SwitchProject(string) (*client.SwitchProjectResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProjectMembers(string) ([]client.ProjectMember, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MoveResourceToProject(client.ProjectMoveRequest) (*client.ProjectMoveResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProjectShowback(int) (*client.ProjectShowback, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudZonePool(context.Context, string, []string, bool) (*client.UpdateUpcloudZonePoolResult, bool, error) {
	return nil, false, nil
}

func (m baseMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCluster(name string) (client.ClusterListItem, error) {
	return client.ClusterListItem{}, errors.New("not implemented")
}

func (m baseMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return client.ClusterListItem{}, errors.New("not implemented")
}

func (m baseMock) GetClusterGitopsStatus(clusterID string) (*client.ClusterGitopsStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterGitopsConflicts(context.Context, string) (*client.GitopsConflictList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResolveClusterGitopsConflict(context.Context, string, string, string) (*client.GitopsConflictResolution, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResolveAllClusterGitopsConflicts(context.Context, string, string) (*client.GitopsConflictResolution, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterGitopsPreservedPaths(context.Context, string) (*client.GitopsPreservedPathList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CompleteClusterGitopsPreservedDiff(context.Context, string, string) (*client.GitopsPreservedDiffPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResolveClusterGitopsPreservedPath(context.Context, string, client.GitopsPreservedPathDecision) (*client.GitopsPreservedPathResolution, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteCluster(ctx context.Context, name string) error {
	return errors.New("not implemented")
}

func (m baseMock) TriggerReconcile(ctx context.Context, clusterID string) (*client.TriggerReconcileResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProvisionCluster(ctx context.Context, clusterID string) (*client.ProvisionClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MoveCluster(ctx context.Context, clusterID string, destinationOrganisationID string) (*client.MoveClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartZoneMove(ctx context.Context, sourceClusterID string, request client.ZoneMoveRequest) (*client.ZoneMove, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetZoneMove(ctx context.Context, sourceClusterID string) (*client.ZoneMove, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AdvanceZoneMove(ctx context.Context, sourceClusterID string, action client.ZoneMoveAction) (*client.ZoneMove, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetClusterEnvironment(context.Context, string, string, string, string) (*client.ClusterEnvironmentResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RenameCluster(context.Context, string, string) (*client.ClusterRenameResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetClusterDescription(context.Context, string, string) (*client.ClusterDescriptionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionCluster(ctx context.Context, clusterID string) (*client.DeprovisionClusterResult, error) {
	return nil, errors.New("not implemented")
}

// GetDeprovisionVolumes answers a cluster without persistent volumes, so a
// deprovision test that is not about volumes needs no acknowledgement.
func (m baseMock) GetDeprovisionVolumes(kind, clusterID string) (*client.DeprovisionVolumes, error) {
	return &client.DeprovisionVolumes{ClusterID: clusterID, State: "none"}, nil
}

func (m baseMock) RollToClusterResourceVersion(ctx context.Context, clusterID, versionID string) (*client.RollToClusterResourceVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApplyCluster(ctx context.Context, clusterReq client.CreateImportClusterRequest, wait bool) (*client.ImportResponse, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ValidateCluster(ctx context.Context, spec client.CreateResourceSpec, strictSecrets bool, clusterID string) (*client.ValidateClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateStackDrafts(ctx context.Context, clusterID string, stacks []client.Stack, replace bool) (*client.StackDraftsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterKubeToken(ctx context.Context, clusterID string) (*client.KubeToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterAccessGrants(ctx context.Context, clusterID string) (*client.ListClusterAccessGrantsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateClusterAccessGrant(ctx context.Context, clusterID string, request client.CreateClusterAccessGrantRequest) (*client.CreateClusterAccessGrantResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteClusterAccessGrant(ctx context.Context, clusterID string, grantID string) (*client.DeleteClusterAccessGrantResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ElevateClusterAccess(ctx context.Context, clusterID string, request client.ElevateClusterAccessRequest) (*client.CreateClusterAccessGrantResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterAccessPolicy(ctx context.Context) (*client.ClusterAccessPolicyRead, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProposeClusterAccessPolicy(ctx context.Context, request client.ProposeClusterAccessPolicyRequest) (*client.ClusterAccessPolicyProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterAccessPolicyProposal(ctx context.Context, proposalID string) (*client.ClusterAccessPolicyProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterAccessPolicyProposals(ctx context.Context, status string) (*client.ClusterAccessPolicyProposalList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfiles(page, pageSize int, search string, category string) (*client.StackProfileListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExportStackProfileIac(profileID string, version int) (*client.StackProfileIacExport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ImportStackProfile(importRequest client.ImportStackProfileRequest) (*client.CreateStackProfileResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateChartServiceProfile(chartRequest client.ChartServiceProfileRequest) (*client.CreateStackProfileResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ImportStackProfileAsDraft(importRequest client.ImportStackProfileDraftRequest) (*client.ImportStackProfileDraftResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfile(profileID string) (*client.StackProfileDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InstantiateStackProfile(ctx context.Context, clusterID string, instantiateRequest client.InstantiateStackProfileRequest) (*client.InstantiateStackProfileResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AdoptStackProfile(ctx context.Context, clusterID string, adoptRequest client.AdoptStackProfileRequest) (*client.AdoptStackProfileResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateStackProfileDraft(request client.CreateStackProfileDraftRequest) (*client.StackProfileDraft, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfileDrafts() ([]client.StackProfileDraftSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDraft(draftID string) (*client.StackProfileDraft, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateStackProfileDraft(draftID string, request client.UpdateStackProfileDraftRequest) (*client.StackProfileDraft, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackProfileDraft(draftID string) (*client.DeleteStackProfileDraftResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PublishStackProfileDraft(draftID string, request client.PublishStackProfileDraftRequest) (*client.PublishStackProfileDraftResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ValidateStackProfileDraft(requestContext context.Context, draftID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RebaseStackProfileDraft(requestContext context.Context, draftID string, rebaseRequest client.RebaseStackProfileDraftRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SubmitStackProfileSuggestion(requestContext context.Context, draftID string, title string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateStackProfile(requestContext context.Context, createRequest client.CreateStackProfileFromStackRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateStackProfile(requestContext context.Context, profileID string, updateRequest client.UpdateStackProfileRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackProfile(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveStackProfileVersion(requestContext context.Context, profileID string, saveRequest client.SaveStackProfileVersionRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetStackProfileCurrentVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiffStackProfileVersions(requestContext context.Context, profileID string, fromVersion int, toVersion int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprecateStackProfileVersion(requestContext context.Context, profileID string, version int, deprecateRequest client.DeprecateStackProfileVersionRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UndeprecateStackProfileVersion(requestContext context.Context, profileID string, version int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfileInstantiations(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfileShares(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateStackProfileShare(requestContext context.Context, profileID string, organisationSlug string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetStackProfilePlacement(requestContext context.Context, profileID string, setRequest client.SetStackProfilePlacementRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PlanStackProfilePlacement(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackProfileShare(requestContext context.Context, profileID string, shareID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfileSuggestions(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApproveStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string, approveRequest client.ApproveStackProfileSuggestionRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RejectStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string, note string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) WithdrawStackProfileSuggestion(requestContext context.Context, profileID string, suggestionID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackProfileDemos(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) LaunchStackProfileDemo(requestContext context.Context, profileID string, launchRequest client.LaunchStackProfileDemoRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDemoDetail(requestContext context.Context, profileID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDemoLogs(requestContext context.Context, profileID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopStackProfileDemo(requestContext context.Context, profileID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileLogo(requestContext context.Context, profileID string) (*client.StackProfileLogo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PutStackProfileLogo(requestContext context.Context, profileID string, content []byte, contentType string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackProfileLogo(requestContext context.Context, profileID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationEnvironments(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TakeOverApplicationCustomDomainDNS(requestContext context.Context, applicationID string, dnsID string, confirmation string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreviewApplicationPromotion(requestContext context.Context, applicationID string, query url.Values) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartApplicationPromotion(requestContext context.Context, applicationID string, promotion map[string]string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationRollbackTargets(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationRollbacks(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartApplicationRollback(requestContext context.Context, applicationID string, clusterID string, imageTag string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationAIConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationAIConfig(requestContext context.Context, applicationID string, configuration json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResetApplicationAIConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationOverviewLayout(requestContext context.Context, applicationID string) (*client.ApplicationOverviewLayout, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationOverviewLayoutVersions(requestContext context.Context, applicationID string, cursor string, limit int) (*client.ApplicationOverviewLayoutVersions, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveApplicationOverviewLayoutVersion(requestContext context.Context, applicationID string, content string, baseRevisionID *string) (*client.ApplicationOverviewLayout, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PutBackApplicationOverviewLayoutVersion(requestContext context.Context, applicationID string, revisionID string, baseRevisionID *string) (*client.ApplicationOverviewLayout, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UseAnkraApplicationOverviewLayout(requestContext context.Context, applicationID string, baseRevisionID *string) (*client.ApplicationOverviewLayout, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PublishApplicationAddon(requestContext context.Context, applicationID string, publishRequest client.PublishApplicationAddonRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationPublishedAddon(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationEnvSecrets(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationEnvSecret(requestContext context.Context, applicationID string, secretKey string, value string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteApplicationEnvSecret(requestContext context.Context, applicationID string, secretKey string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApplyApplicationEnvSecrets(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationAutoDeploy(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationAutoDeploy(requestContext context.Context, applicationID string, enabled bool) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationAutoDeploy(requestContext context.Context, applicationID string, autoDeployRequest client.SetApplicationAutoDeployRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationAlerts(requestContext context.Context, applicationID string, environmentID string) (*client.ApplicationAlertList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateApplicationAlert(requestContext context.Context, applicationID string, alertRequest client.ApplicationAlertRequest) (*client.ApplicationAlert, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationAlert(requestContext context.Context, applicationID string, alertID string, alertRequest client.ApplicationAlertRequest) (*client.ApplicationAlert, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteApplicationAlert(requestContext context.Context, applicationID string, alertID string) (*client.ApplicationAlertDeleteResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationSavedLogSearches(requestContext context.Context, applicationID string) (*client.SavedLogSearches, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveApplicationLogSearch(requestContext context.Context, applicationID string, searchRequest client.SavedLogSearchRequest) (*client.SavedLogSearch, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReplaceApplicationSavedLogSearch(requestContext context.Context, applicationID string, searchID string, searchRequest client.SavedLogSearchRequest) (*client.SavedLogSearch, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteApplicationSavedLogSearch(requestContext context.Context, applicationID string, searchID string) error {
	return errors.New("not implemented")
}

func (m baseMock) StartApplicationPlatformBuild(requestContext context.Context, applicationID string, request client.StartApplicationPlatformBuildRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConvertApplicationPipeline(requestContext context.Context, applicationID string, keepWorkflows bool) (*client.PipelineConversion, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConvertCIConfiguration(requestContext context.Context, request client.CIConversionRequest) (*client.CIConversion, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetGitHubActionCompatibility(requestContext context.Context) (*client.GitHubActionCompatibilityList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationPlatformBuilds(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationPlatformBuild(requestContext context.Context, applicationID string, buildID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationPlatformBuildRequest(requestContext context.Context, applicationID string, buildRequestID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationSettings(requestContext context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationSettings(requestContext context.Context, ciRunnerLabel *string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetManifestAddon(requestContext context.Context, addonID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiffManifestAddon(requestContext context.Context, addonID string, toVersion string, fromVersion string, paths []string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InstallManifestAddon(requestContext context.Context, addonID string, installRequest client.InstallManifestAddonRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnpublishManifestAddon(requestContext context.Context, addonID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteManifestAddon(requestContext context.Context, addonID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateApplication(requestContext context.Context, applicationRequest client.CreateApplicationRequest) (*client.CreateApplicationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ImportClaudeDesignApplication(context.Context, client.ImportClaudeDesignRequest) (*client.ImportClaudeDesignResponse, error) {
	return nil, nil
}

func (m baseMock) PreviewGithubImport(context.Context, string, string) (*client.GithubImportResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ImportGithubApplications(context.Context, client.ImportGithubRequest) (*client.GithubImportResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationsRaw(requestContext context.Context, page int, pageSize int, search string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationRaw(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationOnboardingStop(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationJobs(requestContext context.Context, applicationID string, page int, pageSize int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RetryApplication(requestContext context.Context, applicationID string, retryRequest client.RetryApplicationRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReconcileApplication(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteApplication(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeployApplication(requestContext context.Context, applicationID string, deployRequest client.DeployApplicationRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDeployments(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationInstallations(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveApplicationDeployment(requestContext context.Context, applicationID string, removeRequest client.RemoveApplicationDeploymentRequest) (*client.RemoveApplicationDeploymentResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListApplicationDataMigrationRuns(requestContext context.Context, applicationID string) (*client.DataMigrationRunList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDataMigrationRun(requestContext context.Context, applicationID string, runID string) (*client.DataMigrationRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RollbackApplicationDataMigrationRun(requestContext context.Context, applicationID string, runID string) (*client.DataMigrationRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationChartVersions(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationExistingPlatform(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationWorkflowRuns(requestContext context.Context, applicationID string, status string, page int, pageSize int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationWorkflowRunJobs(requestContext context.Context, applicationID string, runID int64) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RerunApplicationWorkflowRun(requestContext context.Context, applicationID string, runID int64) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationPullRequestReviews(requestContext context.Context, applicationID string, limit int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeApplicationWorkflow(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationBranches(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationBranchFiles(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationFiles(requestContext context.Context, applicationID string, filesRequest client.UpdateApplicationFilesRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationPublishReadiness(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationContainerSecurity(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationCodeSecurity(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDemos(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CheckApplicationDemoBuild(requestContext context.Context, applicationID string, branch string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeployApplicationDemo(requestContext context.Context, applicationID string, demoRequest client.DeployApplicationDemoRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopApplicationDemo(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDemoDetail(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDemoLogs(requestContext context.Context, applicationID string, workspaceID string, podName string, tailLines int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationDemoConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationDemoConfig(requestContext context.Context, applicationID string, configuration json.RawMessage) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}
func (m baseMock) RotateApplicationDemoProtection(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return json.RawMessage(`{"username":"preview","password":"minted-once","rotated_at":"2026-09-23T10:00:00Z","detail":"shown once"}`), nil
}

func (m baseMock) FixApplicationDemo(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FixApplicationBuild(requestContext context.Context, applicationID string, branch string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationImageRegistry(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateApplicationImageRegistry(requestContext context.Context, applicationID string, registryRequest client.UpdateApplicationImageRegistryRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterAddonListing(clusterID string) (client.ClusterAddonListing, error) {
	return client.ClusterAddonListing{}, errors.New("not implemented")
}

func (m baseMock) ListAvailableAddons(clusterID string) ([]client.AvailableAddon, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAddonSettings(clusterID, addonName string) (*client.GetAddonSettingsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAddonSettings(ctx context.Context, clusterID, addonName string, settings client.AddonSettings) (*client.UpdateAddonSettingsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAddonByName(clusterID, addonName string) (*client.ClusterAddonListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UninstallAddon(ctx context.Context, clusterID, addonResourceID string, deletePermanently bool) (*client.UninstallAddonResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPowerSchedules(clusterID string) (*client.PowerScheduleListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePowerSchedule(clusterID string, request client.PowerScheduleRequest) (*client.PowerScheduleListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdatePowerSchedule(clusterID, scheduleID string, request client.PowerScheduleRequest) (*client.PowerScheduleListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeletePowerSchedule(clusterID, scheduleID string) (*client.DeletePowerScheduleResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPowerScheduleNodeLocalStorage(clusterID string) (*client.PowerScheduleNodeLocalStorage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListBackupVaults() (*client.BackupVaultListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDisasterRecoveryPairs(clusterID string) (*client.DisasterRecoveryPairList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDisasterRecoveryPair(pairID string) (*client.DisasterRecoveryPair, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDisasterRecoveryPair(request client.CreateDisasterRecoveryPairRequest) (*client.DisasterRecoveryPair, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteDisasterRecoveryPair(pairID string) error {
	return errors.New("not implemented")
}

func (m baseMock) SyncDisasterRecoveryStandby(pairID string) (*client.DisasterRecoverySync, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FailOverDisasterRecoveryPair(pairID string,
	request client.DisasterRecoveryFailoverRequest) (*client.DisasterRecoveryFailover, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDisasterRecoveryFailovers(pairID string) (*client.DisasterRecoveryFailoverList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBackupVault(vaultID string) (*client.BackupVault, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBackupVaultContents(vaultID string,
	request client.BackupVaultContentsRequest) (*client.BackupVaultContents, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateBackupVault(request client.CreateBackupVaultRequest) (*client.BackupVault, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProvisionBackupVault(request client.ProvisionBackupVaultRequest) (*client.BackupVault, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) VerifyBackupVault(vaultID string) (*client.BackupVault, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteBackupVault(vaultID string, destroyProviderResources bool) error {
	return errors.New("not implemented")
}

func (m baseMock) ListObjectStorageBuckets() (*client.ObjectStorageBucketListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetObjectStorageBucket(bucketID string) (*client.ObjectStorageBucket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateObjectStorageBucket(request client.CreateObjectStorageBucketRequest) (*client.ObjectStorageBucket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteObjectStorageBucket(bucketID string, destroyProviderResources bool) error {
	return errors.New("not implemented")
}

func (m baseMock) CreateBackupVaultImport(vaultID string, request client.CreateBackupVaultImportRequest) (*client.CreateBackupVaultImportResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CompleteBackupVaultImport(vaultID string, importID string) (*client.BackupVaultImport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestoreBackupVaultImport(vaultID string, importID string, request client.RestoreBackupVaultImportRequest) (*client.BackupVaultImport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBackupVaultImport(vaultID string, importID string) (*client.BackupVaultImport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListBackupVaultImports(string) (*client.BackupVaultImportListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteBackupVaultImport(string, string) error {
	return errors.New("not implemented")
}

func (m baseMock) UploadPresignedObject(context.Context, client.BackupVaultImportUpload, client.UploadBody, int64) error {
	return errors.New("not implemented")
}

func (m baseMock) ListStackRestorePoints(string, string, client.ListRestorePointsOptions) (*client.RestorePointListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisationRestorePoints(client.ListRestorePointsOptions) (*client.RestorePointListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackRestorePoint(string, string, string) (*client.RestorePoint, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateStackRestorePoint(string, string, client.CreateRestorePointRequest) (*client.CreateRestorePointResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStackRestorePoint(string, string, string) (*client.DeleteRestorePointResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestoreStackRestorePoint(string, string, string, client.RestoreRestorePointRequest) (*client.RestoreRestorePointResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProtectStack(string, string, client.ProtectStackRequest) (*client.StackProtection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationBackups(string) (*client.ApplicationBackups, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProtectApplicationDeployment(string, string,
	client.ProtectApplicationDeploymentRequest) (*client.StackProtection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateApplicationRestorePoint(string, string,
	client.CreateRestorePointRequest) (*client.CreateRestorePointResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnprotectStack(string, string, client.UnprotectStackRequest) (*client.StackProtection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackDataAssets(string, string) (*client.StackDataInventory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterBackups(string, client.ClusterBackupsOptions) (*client.ClusterBackupsPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListRuns(client.ListRunsOptions) (*client.RunListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetRun(string) (*client.Run, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelRun(string) (*client.Run, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RetryRun(string) (*client.Run, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListExecutions(opts client.ListExecutionsOptions) (client.ExecutionListResponse, error) {
	return client.ExecutionListResponse{}, errors.New("not implemented")
}

func (m baseMock) GetExecution(executionID string) (client.ExecutionDetail, error) {
	return client.ExecutionDetail{}, errors.New("not implemented")
}

func (m baseMock) GetExecutionResult(executionID string) (client.ExecutionResultResponse, error) {
	return client.ExecutionResultResponse{}, errors.New("not implemented")
}

func (m baseMock) EnrichExecutionDetailWithDrift(detail *client.ExecutionDetail) error {
	return nil
}

func (m baseMock) ListDecisions(filter client.DecisionListFilter) (*client.DecisionProposalList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDecision(decisionID string) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDecisionActivity(decisionID string) (*client.DecisionActivity, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApproveDecision(decisionID string, note *string, planHash string) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAsideDecision(decisionID string, note *string) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) HoldDecision(decisionID string, note *string) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReleaseDecision(decisionID string, note *string) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExecuteDecision(decisionID string, options client.DecisionExecuteOptions) (*client.DecisionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListExecutionSteps(executionID string) ([]client.ExecutionStep, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterAddonValues(ctx context.Context, clusterID, addonName string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) GetClusterIaC(ctx context.Context, clusterID string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) ListHelmAddonDefinitions(context.Context) ([]client.HelmAddonDefinition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmAddonDefinition(context.Context, string) (*client.HelmAddonDefinitionDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHelmAddonDefinition(context.Context, client.HelmAddonDefinitionWrite) (*client.HelmAddonDefinition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHelmAddonDefinition(context.Context, string, client.HelmAddonDefinitionWrite) (*client.HelmAddonDefinition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteHelmAddonDefinition(context.Context, string) error {
	return errors.New("not implemented")
}

func (m baseMock) LinkHelmAddonChart(context.Context, string, client.HelmAddonChartLinkRequest) (*client.HelmAddonChartLink, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnlinkHelmAddonChart(context.Context, string, client.HelmAddonChartLinkRequest) error {
	return errors.New("not implemented")
}

func (m baseMock) ListHelmAddonCatalog(context.Context, client.HelmAddonCatalogOptions) (*client.HelmAddonCatalogPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmAddonCatalogEntry(context.Context, string) (*client.HelmAddonCatalogDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDatasourceCredentials(context.Context) ([]client.Credential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDatasourceCredential(context.Context, client.CreateDatasourceCredentialRequest) (*client.CreateDatasourceCredentialResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityEvidenceDestinations(context.Context) ([]client.SecurityEvidenceDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSecurityEvidenceDestination(context.Context, client.CreateSecurityEvidenceDestinationRequest) (*client.SecurityEvidenceDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeSecurityEvidenceDestination(context.Context, string) (*client.SecurityEvidenceDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityEvidenceDeliveries(context.Context, string, int) ([]client.SecurityEvidenceDelivery, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SendSecurityEvidence(context.Context, client.SendSecurityEvidenceRequest) (*client.SecurityEvidenceDelivery, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SubmitSecurityEvidenceDelivery(context.Context, string) (*client.SecurityEvidenceDelivery, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceCredentialFamilies(context.Context, client.ServicePageOptions) (*client.ServiceCredentialFamilyPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateServiceCredentialFamily(context.Context, string) (*client.ServiceCredentialFamily, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceCredentialFamily(context.Context, string) (*client.ServiceCredentialFamily, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceCredentialValues(context.Context, string, client.ServicePageOptions) (*client.ServiceCredentialValuePage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddServiceCredentialValue(context.Context, string, string, *string) (*client.ServiceCredentialRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceCredentialGrants(context.Context, string, client.ServicePageOptions) (*client.ServiceCredentialGrantPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) IssueServiceCredentialGrant(context.Context, client.IssueServiceCredentialGrantRequest) (*client.ServiceCredentialGrant, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeServiceCredentialGrant(context.Context, string) error {
	return errors.New("not implemented")
}

func (m baseMock) PatchClusterStackPartial(ctx context.Context, clusterID, stackName string, body client.PatchStackRequest) (*client.PatchStackResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterManifestConfiguration(ctx context.Context, clusterID, manifestName string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) DisconnectManifest(ctx context.Context, clusterID, stackName, manifestName string) (*client.DisconnectManifestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisationVariables(ctx context.Context) (*client.OrganisationVariablesListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOrganisationVariable(ctx context.Context, name, value, description string, isSecret bool) (*client.OrganisationVariableResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOrganisationVariable(ctx context.Context, name string, value *string, description string, isSecret *bool) (*client.OrganisationVariableResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevealOrganisationVariable(ctx context.Context, name string) (*client.OrganisationVariableValue, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteOrganisationVariable(ctx context.Context, name string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListClusterVariables(ctx context.Context, clusterID string) (*client.ClusterVariablesListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateClusterVariable(ctx context.Context, clusterID, name, value, description string) (*client.ClusterVariableResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateClusterVariable(ctx context.Context, clusterID, name, value, description string) (*client.ClusterVariableResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteClusterVariable(ctx context.Context, clusterID, name string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListCloudflareCredentials(ctx context.Context) (*client.CloudflareCredentialsListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) VerifyCloudflareToken(ctx context.Context, apiToken, accountID string) (*client.CloudflareVerification, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConnectCloudflareCredential(ctx context.Context, name, apiToken, accountID string) (*client.CloudflareVerification, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCloudflareDomains(ctx context.Context, credentialName, domainName string) (*client.CloudflareDomainsListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCloudflareRecords(ctx context.Context, credentialName, domainID, nameFilter, typeFilter string) (*client.CloudflareRecordsListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateCloudflareRecord(ctx context.Context, credentialName, domainID string, input client.CreateCloudflareRecordInput) (*client.CloudflareRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateCloudflareRecord(ctx context.Context, credentialName, domainID, recordID string, input client.UpdateCloudflareRecordInput) (*client.CloudflareRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteCloudflareRecord(ctx context.Context, credentialName, domainID, recordID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListDNSDomains(ctx context.Context) (*client.DNSDomainsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterDNSZoneRecords(ctx context.Context, clusterID, cursor string) (*client.ClusterDNSZoneRecordsPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAvuraDomains(ctx context.Context) (*client.AvuraDomainsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAvuraRecords(ctx context.Context, domainID string) (*client.AvuraRecordsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAvuraRecord(ctx context.Context, domainID string, input client.CreateAvuraRecordInput) (*client.AvuraRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAvuraRecord(ctx context.Context, domainID, recordID, content string, ttl *int) (*client.AvuraRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAvuraRecord(ctx context.Context, domainID, recordID string) error {
	return errors.New("not implemented")
}

func (m baseMock) VerifyOrganisationCustomDNSZones(ctx context.Context) (*client.CustomDNSZoneVerificationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationDnsZone(ctx context.Context) (*client.DnsZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCloudDNSZones(ctx context.Context) (*client.CloudDNSZones, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCloudDNSAccess(ctx context.Context, zoneID string) (*client.CloudDNSAccessPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateCloudDNSAccess(ctx context.Context, zoneID string, policy client.CloudDNSAccessPolicy) (*client.CloudDNSAccessPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetZoneWAF(ctx context.Context, zone string) (*client.WAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateZoneWAF(ctx context.Context, zone string, policy client.WAFPolicy) (*client.WAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InheritZoneWAF(ctx context.Context, zone string) (*client.WAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetHostnameWAF(ctx context.Context, zone string, hostname string, policy client.WAFPolicy) (*client.WAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveHostnameWAF(ctx context.Context, zone string, hostname string) (*client.WAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListZoneWAFRules(ctx context.Context, zone string) (*client.WAFRules, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateZoneWAFRule(ctx context.Context, zone string, input client.WAFRuleInput) (*client.WAFRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateZoneWAFRule(ctx context.Context, zone string, ruleID string, input client.WAFRuleInput) (*client.WAFRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteZoneWAFRule(ctx context.Context, zone string, ruleID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListZoneWAFEvents(ctx context.Context, zone string, query client.WAFEventQuery) (*client.WAFEventPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListZoneWAFHistory(ctx context.Context, zone string, query client.WAFHistoryQuery) (*client.WAFHistoryPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProjectWAF(ctx context.Context, project string) (*client.ProjectWAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetProjectWAF(ctx context.Context, project string, policy client.WAFPolicy) (*client.ProjectWAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InheritProjectWAF(ctx context.Context, project string) (*client.ProjectWAFSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProjectWAFRules(ctx context.Context, project string) (*client.WAFRules, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateProjectWAFRule(ctx context.Context, project string, input client.WAFRuleInput) (*client.WAFRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProjectWAFRule(ctx context.Context, project string, ruleID string, input client.WAFRuleInput) (*client.WAFRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteProjectWAFRule(ctx context.Context, project string, ruleID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListOrganisationDnsRecords(ctx context.Context) (*client.DnsRecordsListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOrganisationDnsRecord(ctx context.Context, name, recordType, content string, ttl *int) (*client.DnsRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOrganisationDnsRecord(ctx context.Context, recordID, content string, ttl *int) (*client.DnsRecord, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteOrganisationDnsRecord(ctx context.Context, recordID string) error {
	return errors.New("not implemented")
}

func (m baseMock) PublishCanvasPublication(ctx context.Context, request client.CanvasPublicationRequest) (*client.CanvasPublicationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCanvasPublications(ctx context.Context, cursor string, limit int) (*client.CanvasPublicationsListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnpublishCanvasPublication(ctx context.Context, publicationID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListPagesSites(ctx context.Context) (*client.PagesSiteList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPagesUsage(ctx context.Context) (*client.PagesUsage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPagesSiteTraffic(ctx context.Context, siteName string, days int) (*client.PagesSiteTraffic, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPagesTraffic(ctx context.Context, days int) (*client.PagesTrafficList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) WritePagesSiteTrafficCSV(ctx context.Context, siteName string, days int, out io.Writer) error {
	return errors.New("not implemented")
}

func (m baseMock) ReadPagesPage(ctx context.Context, pageURL string) (*client.PagesPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePagesSite(ctx context.Context, name string) (*client.PagesSite, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPagesSite(ctx context.Context, siteName string) (*client.PagesSiteDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeletePagesSite(ctx context.Context, siteName string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListPagesDeployments(ctx context.Context, siteName string, limit int) (*client.PagesDeploymentList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FindPagesDeployment(ctx context.Context, siteName string, deploymentID string) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeployPagesArchive(ctx context.Context, siteName string, alias string, archive []byte) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePagesDeployment(ctx context.Context, siteName string, request client.PagesDeploymentRequest) (*client.PagesCreatedDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FinalizePagesDeployment(ctx context.Context, siteName string, deploymentID string) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPagesAlias(ctx context.Context, siteName string, alias string, deploymentID string) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReleasePagesDeployment(ctx context.Context, siteName string, deploymentID string, request client.PagesReleaseRequest) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ErasePagesDeployment(ctx context.Context, siteName string, deploymentID string) error {
	return errors.New("not implemented")
}

func (m baseMock) GetPagesGitSource(ctx context.Context, siteName string) (*client.PagesGitSource, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConnectPagesGitSource(ctx context.Context, siteName string, request client.PagesGitSourceRequest) (*client.PagesGitSource, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DisconnectPagesGitSource(ctx context.Context, siteName string) error {
	return errors.New("not implemented")
}

func (m baseMock) RollbackPagesAlias(ctx context.Context, siteName string, alias string, expectedDeploymentID string) (*client.PagesDeployment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPagesSiteAccess(ctx context.Context, siteName string, request client.PagesSiteAccessRequest) (*client.PagesSiteAccessChange, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPagesSiteHeaders(ctx context.Context, siteName string) (*client.PagesSiteHeaders, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPagesSiteHeaders(ctx context.Context, siteName string, request client.PagesSiteHeadersRequest) (*client.PagesSiteHeaders, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPagesSiteNetworks(ctx context.Context, siteName string, networks []string) (*client.PagesSiteAccess, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevealPagesSitePassword(ctx context.Context, siteName string) (*client.PagesSitePassword, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPagesCustomDomains(ctx context.Context, siteName string) (*client.PagesCustomDomainList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddPagesCustomDomain(ctx context.Context, siteName string, hostname string) (*client.PagesCustomDomain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) VerifyPagesCustomDomain(ctx context.Context, siteName string, hostname string) (*client.PagesCustomDomain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemovePagesCustomDomain(ctx context.Context, siteName string, hostname string) error {
	return errors.New("not implemented")
}

func (m baseMock) SetPagesPrimaryCustomDomain(ctx context.Context, siteName string, hostname string) (*client.PagesCustomDomain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ClearPagesPrimaryCustomDomain(ctx context.Context, siteName string, hostname string) error {
	return errors.New("not implemented")
}

func (m baseMock) GetPagesSharing(ctx context.Context, siteName string) (*client.PagesSharing, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddPagesGrants(ctx context.Context, siteName string, request client.PagesAddGrantsRequest) (*client.PagesAddGrantsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemovePagesGrant(ctx context.Context, siteName string, grantID string) error {
	return errors.New("not implemented")
}

func (m baseMock) GetPagesSiteHistory(ctx context.Context, siteName string, limit int) (*client.PagesSiteHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPagesShareCandidates(ctx context.Context, query string) (*client.PagesShareCandidates, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPagesRules(ctx context.Context) (*client.PagesRulesAnswer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPagesRule(ctx context.Context, request client.PagesRuleRequest) (*client.PagesRulesAnswer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisationRoles(ctx context.Context) ([]client.PagesOrganisationRole, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisationClusterDnsZones(ctx context.Context) (*client.DnsClusterZonesListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationDomain(ctx context.Context) (*client.OrganisationDomain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetOrganisationDomain(ctx context.Context, rootDomain string) (*client.OrganisationDomain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationPreviewSettings(ctx context.Context) (*client.OrganisationPreviewSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOrganisationPreviewSettings(ctx context.Context,
	changes map[string]any) (*client.OrganisationPreviewSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListRelatedRepositories(ctx context.Context,
	installationID string) ([]client.RelatedRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateRelatedRepository(ctx context.Context, installationID string, repoFullName string,
	relatedRepoFullName string) (*client.RelatedRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteRelatedRepository(ctx context.Context, relatedRepositoryID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListSCMBindings(ctx context.Context) ([]client.SCMBinding, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PutSCMRepositoryRule(ctx context.Context, provider string, bindingExternalID string,
	rule client.SCMRepositoryRuleWrite) (*client.SCMRepositoryRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteSCMRepositoryRule(ctx context.Context, provider string, bindingExternalID string,
	repoFullName string) (*client.SCMRepositoryRuleDeleted, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSCMBindingRepositories(ctx context.Context, provider string,
	bindingExternalID string) ([]client.SCMBindingRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationCISettings(ctx context.Context) (*client.OrganisationCISettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOrganisationCISettings(ctx context.Context,
	changes map[string]any) (*client.OrganisationCISettings, error) {
	return nil, errors.New("not implemented")
}

// GetOrganisationCICapacity answers as a platform that predates the capacity
// read, so a test that does not stub it sees the settings alone.
func (m baseMock) GetOrganisationCICapacity(ctx context.Context) (*client.OrganisationCICapacity, error) {
	return nil, client.ErrCICapacityUnavailable
}

// GetOrganisationCIGPUs answers as a platform that predates the GPU figures.
func (m baseMock) GetOrganisationCIGPUs(ctx context.Context) ([]client.OrganisationCIMemberGPUs, error) {
	return nil, client.ErrCIGPUsUnavailable
}

func (m baseMock) ListOIDCTrustPolicies(context.Context) ([]client.OIDCTrustPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOIDCTrustPolicy(context.Context, client.OIDCTrustPolicyRequest) (*client.OIDCTrustPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteOIDCTrustPolicy(context.Context, string) error {
	return errors.New("not implemented")
}

// The CI pool reads answer as a platform that predates the pool routes, so a
// test that does not stub them sees ErrCIPoolUnavailable.
func (m baseMock) GetOrganisationCIPool(ctx context.Context) (*client.OrganisationCIPool, error) {
	return nil, client.ErrCIPoolUnavailable
}

func (m baseMock) SetOrganisationCIPoolMember(ctx context.Context, clusterID string,
	weight *int, priority *int) (*client.OrganisationCIPool, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveOrganisationCIPoolMember(ctx context.Context,
	clusterID string) (*client.OrganisationCIPool, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MCPCatalog(ctx context.Context) (*client.MCPCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMCPServers(ctx context.Context) ([]client.MCPServerListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMCPServer(ctx context.Context, serverID string) (*client.MCPServer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateMCPServer(ctx context.Context, request client.CreateMCPServerRequest) (*client.MCPServer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateMCPServer(ctx context.Context, serverID string, update client.MCPServerUpdate) (*client.MCPServer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteMCPServer(ctx context.Context, serverID string) (*client.MCPServerActionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetMCPServerEnabled(ctx context.Context, serverID string, enabled bool) (*client.MCPServerActionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMCPServerHealth(ctx context.Context, serverID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMCPServerTools(ctx context.Context, serverID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMCPToolGrants(ctx context.Context, serverID string) ([]client.MCPToolGrant, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GrantMCPTool(ctx context.Context, serverID, toolName, role string) (*client.MCPToolGrant, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeMCPToolGrant(ctx context.Context, serverID, toolName, role string) (*client.MCPToolGrantRevokeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSecretSlot(ctx context.Context, label, value string) (*client.SecretSlot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSecretSlotWith(ctx context.Context, request client.SecretSlotCreateRequest) (*client.SecretSlot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReplaceSecretSlot(ctx context.Context, slotID string, request client.SecretSlotReplaceRequest) (*client.SecretSlot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecretSlots(ctx context.Context) (*client.SecretSlotListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteSecretSlot(ctx context.Context, slotID string) (*client.SecretSlotDeleteResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AdoptSecretSlot(ctx context.Context, request client.SecretSlotAdoptRequest) (*client.SecretSlot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSupportTicket(ctx context.Context, req client.CreateSupportTicketRequest) (*client.SupportTicket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReviewSupportTicket(ctx context.Context, req client.ReviewSupportTicketRequest) (*client.SupportTicketReview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSupportTickets(ctx context.Context, opts client.ListSupportTicketsOptions) (*client.SupportTicketListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSupportTicket(ctx context.Context, ticketID string) (*client.SupportTicket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CommentSupportTicket(ctx context.Context, ticketID, comment string) (*client.SupportTicket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CloseSupportTicket(ctx context.Context, ticketID string) (*client.SupportTicket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UploadSupportAttachment(ctx context.Context, ticketID, filePath string) (*client.SupportTicket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelExecution(ctx context.Context, executionID string) (*client.CancelExecutionResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelExecutionStep(ctx context.Context, executionID, stepID string) (*client.CancelStepResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) BatchCancelExecutions(ctx context.Context, executionIDs []string) (*client.BatchCancelExecutionsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RetryExecution(ctx context.Context, executionID string) (*client.ExecutionSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSopsConfig() (*client.SopsConfigResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EncryptYAML(yamlContent string, encryptedPaths []string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) DecryptYAML(encryptedYaml string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) ListClusterManifests(clusterID string) ([]client.ClusterManifestListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterStacks(clusterID string) ([]client.ClusterStackListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackManifestView(ctx context.Context, clusterID, stackName string) (*client.ClusterStackListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterStackDocuments(clusterID string) ([]client.ClusterStackDocument, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeployClusterStackDraft(ctx context.Context, clusterID string, document client.ClusterStackDocument) (*client.StackWriteResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterStackDraft(ctx context.Context, clusterID string, draftID string) (client.ClusterStackDocument, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiscardClusterStackDraft(ctx context.Context, clusterID string, draftID string, force bool) (*client.StackDraftDiscardResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PromoteClusterStackDraft(ctx context.Context, clusterID string, document client.ClusterStackDocument) (*client.PatchStackResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteStack(ctx context.Context, clusterID, stackName string) (*client.DeleteStackResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RenameStack(ctx context.Context, clusterID, stackName, newName string) (*client.RenameStackResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RedeployStack(ctx context.Context, clusterID, stackName string, force bool) (*client.RedeployStackResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UninstallStack(ctx context.Context, clusterID, stackName string) (*client.StackInstallationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InstallStack(ctx context.Context, clusterID, stackName string) (*client.StackInstallationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackHistory(clusterID, stackName string) (*client.GetStackHistoryResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackAddonResourceID(clusterID, stackName, addonName string) (string, error) {
	return "", errors.New("not implemented")
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func (m baseMock) CloneStackToCluster(ctx context.Context, targetClusterID string, cloneReq client.CloneStackToClusterRequest) (*client.CloneStackToClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisations() ([]client.OrganisationSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SwitchOrganisation(orgID string) (*client.SwitchOrganisationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOrganisation(name string, country *string) (*client.CreateOrganisationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisation(orgID string) (*client.OrganisationFull, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) InviteUserToOrganisation(inviteReq client.InviteUserRequest) (*client.InviteUserResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateRoleAssignment(client.CreateRoleAssignmentRequest) (*client.RoleAssignment, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateMemberRole(client.UpdateMemberRoleRequest) (*client.UpdateMemberRoleResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveUserFromOrganisation(removeReq client.RemoveUserRequest) (*client.RemoveUserResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrganisationUsers(orgID string) ([]client.OrganisationUser, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCredentials(provider *string) ([]client.Credential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ValidateCredentialName(name string) (*client.CredentialValidationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteCredential(ctx context.Context, credentialID, organisationID string) (*client.DeleteCredentialResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCredential(credentialID string) (*client.CredentialDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCredentialRepositories(credentialID string) (*client.CredentialRepositoryCoverage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCredentialAnkraCloudAccount(credentialID string) (*client.CredentialAnkraCloudAccountRead, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterCustomDNSZones(clusterID string) ([]client.CustomDNSZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddClusterCustomDNSZone(clusterID string, zone string, credentialName string, provider string) (*client.CustomDNSZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveClusterCustomDNSZone(clusterID string, zone string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) ListOrganisationCustomDNSZones() ([]client.OrganisationCustomDNSZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddOrganisationCustomDNSZone(zone string, credentialName string, provider string) (*client.OrganisationCustomDNSZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveOrganisationCustomDNSZone(zone string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) ListDNSCredentials() ([]client.DNSCredentialSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDNSCredential(name string, webhookProviderURL string) (*client.CreateDNSCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAPITokens() ([]client.APIToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityOverview(client.SecurityOverviewOptions) (*client.SecurityOverview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityFindings(client.SecurityFindingsOptions) (*client.SecurityFindingList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityFinding(string) (*client.SecurityFindingDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityAdvisory(string) (*client.SecurityAdvisory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FindSecurityImageFixCandidates(context.Context, client.SecurityImageFixCandidatesOptions) (*client.SecurityImageFixCandidates, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) FindSecurityImageDeclarations(context.Context, client.SecurityImageDeclarationsOptions) (*client.SecurityImageDeclarations, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityClusters(client.SecurityClustersOptions) (*client.SecurityClusterList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityClusterAccessPosture(string) (*client.SecurityClusterAccessPosture, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityNamespaces(client.SecurityNamespacesOptions) (*client.SecurityNamespaceList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityPods(client.SecurityPodsOptions) (*client.SecurityPodList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterSecurityStacks(string) (*client.SecurityClusterStackList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackSecurity(string, string) (*client.SecurityStackPosture, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStackSecurityWorkloads(string, string) (*client.SecurityStackWorkloadList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPodSecurity(string, string, string) (*client.SecurityPodPosture, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecuritySBOMComponents(client.SecuritySBOMComponentsOptions) (*client.SecuritySBOMComponentList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecuritySBOMImages(client.SecuritySBOMImagesOptions) (*client.SecuritySBOMImageList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecuritySBOMImage(client.SecuritySBOMImageOptions) (*client.SecuritySBOMImageDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecuritySBOMComponent(client.SecuritySBOMComponentOptions) (*client.SecuritySBOMComponentDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecuritySBOMContainers(client.SecuritySBOMContainersOptions) (*client.SecuritySBOMContainerList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecuritySBOMImageFindings(client.SecuritySBOMImageFindingsOptions) (*client.SecuritySBOMImageFindingList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExportSecuritySBOMImage(client.SecuritySBOMExportOptions) (*client.SecuritySBOMExport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityFindingOccurrences(client.SecurityOccurrencesOptions) (*client.SecurityOccurrenceList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityWorkloads(client.SecurityFindingsOptions) (*client.SecurityWorkloadList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityDispositions(client.SecurityDispositionsOptions) (*client.SecurityDispositionList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreviewSecurityDisposition(client.SecurityDispositionPreviewRequest) (*client.SecurityDispositionPreview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSecurityDisposition(client.SecurityDispositionCreateRequest) (*client.SecurityDispositionMutation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateSecurityDisposition(string, client.SecurityDispositionUpdateRequest) (*client.SecurityDisposition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeSecurityDisposition(string, client.SecurityDispositionRevokeRequest) (*client.SecurityDisposition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityComplianceOverview() (*client.SecurityComplianceOverview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityComplianceFrameworks() (*client.SecurityComplianceFrameworkList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetSecurityComplianceFrameworkEnabled(string, bool) (*client.SecurityComplianceFramework, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityComplianceFrameworkReport(string, string) (*client.SecurityComplianceFrameworkReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExportSecurityComplianceReport(client.SecurityComplianceExportOptions) (*client.SecurityComplianceExport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityClusterBenchmarks(string) (*client.SecurityClusterBenchmarks, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityBenchmarkResources(client.SecurityBenchmarkResourcesOptions) (*client.SecurityBenchmarkResources, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityClusterPolicyViolations(string) (*client.SecurityClusterPolicyViolations, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityClusterNetworkExposure(string) (*client.SecurityClusterNetworkExposure, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetSecurityPolicyMode(string, string) (*client.SecurityPolicyModeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EnableSecurityBaseline(string) (*client.SecurityBaselineResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityAddonPosture(string, string) (*client.SecurityAddonPosture, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityHistory(string, int) (*client.SecurityHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationSecurityHistory(client.SecurityDashboardOptions) (*client.OrganisationSecurityHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityFixPerformance(client.SecurityDashboardOptions) (*client.SecurityFixPerformance, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecuritySettings() (*client.SecuritySettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateSecuritySettings(client.SecuritySettingsUpdate) (*client.SecuritySettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetTerminalRecordingSettings() (*client.TerminalRecordingSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateTerminalRecordingSettings(client.TerminalRecordingSettingsUpdate) (*client.TerminalRecordingSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterTerminalRecording(string) (*client.ClusterTerminalRecording, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateClusterTerminalRecording(string, client.ClusterTerminalRecordingUpdate) (*client.ClusterTerminalRecording, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAddonFixSetting() (*client.AddonFixSetting, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PatchAddonFixSetting(client.AddonFixSettingPatch) (*client.AddonFixSetting, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAddonFixCluster(string) (*client.AddonFixCluster, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAddonFixClusterOverride(string, client.AddonFixOverrideUpdate) (*client.AddonFixCluster, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveAddonFixClusterOverride(string, string) (*client.AddonFixCluster, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAddonFixHolds(string) (*client.AddonFixHoldsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAddonFixHold(client.AddonFixHoldCreate) (*client.AddonFixHoldResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveAddonFixHold(string, string) (*client.AddonFixHold, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAddonFixTrial(client.AddonFixTrialOptions) (*client.AddonFixTrial, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityReportSchedule(string) (*client.SecurityReportScheduleStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetSecurityReportSchedule(string, client.SecurityReportScheduleRequest) (*client.SecurityReportScheduleStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SendSecurityReportNow(string) (*client.SecurityReportSendNowResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationSecurityVersions(context.Context, string, string) (*client.ApplicationSecurityVersions, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSlackInstallURL(context.Context) (*client.SlackInstallURL, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSlackStatus(context.Context) (*client.SlackStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationBranchBuilds(context.Context, string) (*client.ApplicationBranchBuilds, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAPIToken(client.CreateAPITokenRequest) (*client.CreateAPITokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeAPIToken(tokenID string) (*client.RevokeAPITokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAPIToken(tokenID string) (*client.DeleteAPITokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateAPIToken(tokenID string, overlapHours *int) (*client.RotateTokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateServiceToken(tokenID string, overlapHours *int) (*client.RotateTokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeServiceToken(tokenID string) (*client.RevokeAPITokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteServiceToken(tokenID string) (*client.DeleteAPITokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceTokens() ([]client.ServiceToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateServiceToken(client.CreateServiceTokenRequest) (*client.CreateServiceTokenResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StreamChat(clusterID *string, chatReq client.ChatRequest) (<-chan client.ChatStreamEvent, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmChatAction(request client.ConfirmChatActionRequest) (*client.ConfirmChatActionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPendingChatActions(conversationID string) (*client.PendingChatActionsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListChatHistory(clusterID *string, limit, offset int) (*client.ListConversationsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetChatConversation(conversationID string) (*client.ChatConversation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteChatConversation(conversationID string) (*client.DeleteConversationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAgentRuns(taskID string, statuses []string, limit int) (*client.AgentRunListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentRun(runID string) (*client.AgentRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentRunTranscript(runID string, since int64, limit int) (*client.AgentRunTranscript, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelAgentRun(runID string) (*client.CancelAgentRunResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterHealth(clusterID string, includeAI bool) (*client.ClusterHealth, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAIProviderStatus() (*client.AIProviderStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAIProvider(provider string) (*client.AIProviderStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveAnthropicKey(apiKey string) (*client.AIAnthropicStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAnthropicKey() (*client.AIAnthropicStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveOpenRouterKey(apiKey string) (*client.AIAnthropicStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteOpenRouterKey() (*client.AIAnthropicStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SaveOpenAICompatible(baseURL, apiKey, model string) (*client.AIOpenAICompatibleStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteOpenAICompatible() (*client.AIOpenAICompatibleStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIModels() ([]client.AICatalogModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAIModel(request client.AIModelRequest) (*client.AICatalogModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAIModel(reference string, request client.AIModelRequest) (*client.AICatalogModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAIModel(reference string) error {
	return errors.New("not implemented")
}

func (m baseMock) ResetAIModels() ([]client.AICatalogModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIEndpoints() ([]client.AIEndpoint, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAIEndpoint(name, baseURL, apiKey string) (*client.AIEndpoint, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAIEndpoint(endpointID, name, baseURL, apiKey string) (*client.AIEndpoint, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAIEndpoint(endpointID string) error {
	return errors.New("not implemented")
}

func (m baseMock) DiscoverEndpointModels(endpointID string) ([]string, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAILaneModels() ([]client.AILaneModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAILaneModel(lane string, modelKey string) ([]client.AILaneModel, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPersonalAIKeys() (*client.PersonalAIKeyListing, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddPersonalAIKey(request client.AddPersonalAIKeyRequest) (*client.PersonalAIKey, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReorderPersonalAIKeys(keyIDs []string) (*client.PersonalAIKeyList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RenamePersonalAIKey(keyID string, label string) (*client.PersonalAIKey, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeletePersonalAIKey(keyID string) error {
	return errors.New("not implemented")
}

func (m baseMock) TestPersonalAIKey(keyID string) (*client.PersonalAIKeyTestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPersonalAIKeysPolicy() (*client.PersonalAIKeysPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPersonalAIKeysPolicy(allowed bool) (*client.PersonalAIKeysPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCharts(page, pageSize int, onlySubscribed bool) (*client.ListChartsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SearchCharts(query string) ([]client.ChartItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetChartDetails(chartName, repositoryURL string) (*client.ChartDetails, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetChartDefaultValues(repositoryName, chartName, chartVersion string) (*client.GetChartDefaultValuesResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TemplateChart(request client.TemplateChartRequest) (*client.TemplateChartResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPods(clusterID string, opts *client.ListPodsOptions) (*client.ListPodsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetResources(clusterID string, req client.GetResourcesRequest) (*client.GetResourcesResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StreamPodLogs(ctx context.Context, clusterID string, opts client.PodLogOptions, writer io.Writer) error {
	return errors.New("not implemented")
}

func (m baseMock) ListHelmReleases(clusterID string, opts *client.HelmReleasesOptions) (*client.HelmReleasesResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UninstallHelmRelease(clusterID, releaseName, namespace string) (*client.UninstallHelmReleaseResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteResource(clusterID string, req client.DeleteResourceRequest) (*client.ResourceMutationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PatchResource(clusterID string, req client.PatchResourceRequest) (*client.ResourceMutationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmReleaseDetail(clusterID, namespace, releaseName string, revealValues bool) (*client.HelmReleaseDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmReleaseHistory(clusterID, namespace, releaseName string, limit int) (*client.HelmReleaseHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RollbackHelmRelease(clusterID, namespace, releaseName string, req client.RollbackHelmReleaseRequest) (*client.HelmReleaseMutationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeHelmRelease(clusterID, namespace, releaseName string, req client.UpgradeHelmReleaseRequest) (*client.HelmReleaseMutationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) QueryPrometheusInstant(clusterID, query string, timeoutSeconds int) (*client.PrometheusQueryResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) QueryPrometheusRange(clusterID string, opts client.PrometheusRangeOptions) (*client.PrometheusQueryResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHelmRegistries(opts *client.ListHelmRegistriesOptions) (*client.ListHelmRegistriesResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmRegistry(registryName string, page, pageSize int) (*client.GetHelmRegistryResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHelmRegistry(req client.CreateHelmRegistryRequest) (*client.CreateHelmRegistryResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHelmRegistry(registryName string, readJobInterval *int) error {
	return errors.New("not implemented")
}

func (m baseMock) DeleteHelmRegistry(registryName string) (*client.DeleteHelmRegistryResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SyncHelmRegistry(registryName string) (*client.SyncHelmRegistryResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHelmRegistrySyncJobs(registryName string, page, pageSize int) (*client.ListRegistrySyncJobsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHelmRegistryCredentials() (*client.ListHelmCredentialsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHelmRegistryCredential(req client.CreateHelmCredentialRequest) (*client.CreateHelmCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHelmRegistryCredential(credentialName string) (*client.GetHelmCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHelmRegistryCredential(credentialName string, req client.UpdateHelmCredentialRequest) error {
	return errors.New("not implemented")
}

func (m baseMock) DeleteHelmRegistryCredential(credentialName string) (*client.DeleteHelmCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterAgent(clusterID string) (*client.AgentInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentToken(clusterID string) (*client.AgentToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GenerateAgentToken(ctx context.Context, clusterID string) (*client.AgentToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetClusterAgentAutoUpgrade(context.Context, string, bool, string) (*client.AgentSettingsResult, error) {
	return &client.AgentSettingsResult{Success: true, Message: "Cluster agent settings updated successfully"}, nil
}

func (m baseMock) UpgradeClusterAgent(ctx context.Context, clusterID string, request client.AgentUpgradeRequest) (*client.UpgradeAgentResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentCISettings(ctx context.Context, clusterID string) (*client.AgentCISettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAgentCISettings(ctx context.Context, clusterID string,
	update client.AgentCISettingsUpdate) (*client.AgentCISettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentResources(ctx context.Context, clusterID string) (*client.AgentResources, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAgentResources(ctx context.Context, clusterID string,
	update client.AgentResourcesUpdate) (*client.AgentResources, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAgentCINodes(ctx context.Context, clusterID string) (*client.AgentCINodeList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UndegradeAgentCINode(ctx context.Context, clusterID string, nodeName string,
	holdOffMinutes *int) (*client.AgentCINodeUndegradeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAgentTolerations(ctx context.Context, clusterID string) (*client.AgentTolerations, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReplaceAgentTolerations(ctx context.Context, clusterID string,
	tolerations []client.AgentToleration) (*client.AgentTolerations, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterHostedLogs(context.Context, string) (*client.ClusterHostedLogs, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetClusterHostedLogShipping(context.Context, string, bool) (*client.ClusterHostedLogs, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterGatewayAPI(context.Context, string, string) (*client.GatewayAPIStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EnableClusterGatewayAPI(context.Context, string, string) (*client.GatewayAPIEnableResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetControlPlaneHeal(context.Context, string) (*client.ControlPlaneHeal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetControlPlaneHeal(context.Context, string, bool) (*client.ControlPlaneHeal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWorkerSelfHeal(context.Context, string) (*client.WorkerSelfHeal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetWorkerSelfHeal(context.Context, string, bool) (*client.WorkerSelfHeal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterBaseline(context.Context, string) (*client.ClusterBaseline, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TakeHeldPlatformUpdate(context.Context, string, string, string) (*client.HeldPlatformUpdateTake, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterMetricsSource(context.Context, string) (*client.ClusterMetricsSource, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterDNSTokenRotation(context.Context, string) (*client.ClusterDNSTokenRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateClusterDNSToken(string) (*client.ClusterDNSTokenRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokePreviousClusterDNSToken(string) (*client.ClusterDNSTokenRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetK3sDisabledComponents(context.Context, string, string) (*client.K3sDisabledComponents, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetK3sDisabledComponents(context.Context, string, string, []string) (*client.K3sDisabledComponents, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudGatewayPlans(context.Context, string) (*client.UpcloudGatewayPlans, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetUpcloudGatewayPlan(context.Context, string, string) (*client.UpcloudGatewayPlanChange, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudLoadBalancerPlans(context.Context, string) ([]client.UpcloudLoadBalancerPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudClusterLoadBalancerPlan(context.Context, string) (*client.UpcloudClusterLoadBalancerPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetUpcloudClusterLoadBalancerPlan(context.Context, string, string) (*client.UpcloudLoadBalancerPlanChange, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudZones(context.Context, string) ([]client.UpcloudZone, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetOvhGatewayModel(context.Context, string, string) (*client.OvhGatewayModelChange, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConvergeHetznerExternalCloudProvider(context.Context, string) (*client.HetznerExternalCloudProviderConvergence, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStateSnapshotRetention(context.Context, string) (*client.StateSnapshotRetention, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetLatestStateSnapshot(string, string) (*client.LatestStateSnapshotResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStateSnapshots(context.Context, string, string, int) (*client.StateSnapshotList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetStateSnapshotRetention(context.Context, string, int) (*client.StateSnapshotRetention, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationProvenancePolicy(context.Context) (*client.OrganisationProvenancePolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetOrganisationProvenancePolicy(context.Context, *string) (*client.OrganisationProvenancePolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationProvenancePolicy(context.Context, string) (*client.ApplicationProvenancePolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationProvenancePolicy(context.Context, string, *string) (*client.ApplicationProvenancePolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) VerifyApplicationProvenance(context.Context, string, []string) (*client.ProvenanceVerification, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CheckApplicationProvenanceEnvironment(context.Context, string, string) (*client.ProvenanceEnvironmentCheck, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationProvenanceChecks(context.Context, string) (*client.ApplicationProvenanceChecks, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProvenanceKeys(context.Context) (*client.ProvenanceSigningKeys, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateProvenanceKey(context.Context) (*client.ProvenanceSigningKey, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeProvenanceKey(context.Context, string, string) (*client.ProvenanceSigningKey, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHetznerCluster(req client.CreateHetznerClusterRequest) (*client.CreateHetznerClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightHetznerCluster(request client.CreateHetznerClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionHetznerCluster(clusterID string, options client.DeprovisionOptions) (*client.DeprovisionHetznerClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopHetznerCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartHetznerCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleHetznerWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpgradePreflight(kind, clusterID, targetVersion string) (*client.UpgradePreflightReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetUpdateChannel(kind, clusterID, channel string) (*client.UpdateChannelResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpgradeRecommendation(kind, clusterID string) (*client.UpgradeRecommendation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EstimateUpgradeRehearsal(clusterID, targetVersion string) (*client.UpgradeRehearsalEstimateResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartUpgradeRehearsal(clusterID, targetVersion, consentReason string) (*client.UpgradeRehearsalStartResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpgradeRehearsals(clusterID string) (*client.UpgradeRehearsalListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpgradeRehearsal(clusterID, rehearsalID string) (*client.UpgradeRehearsalResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelUpgradeRehearsal(clusterID, rehearsalID string) (*client.UpgradeRehearsalResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpgradeRehearsalReport(clusterID, rehearsalID string) (*client.UpgradeRehearsalReportResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpgradeRehearsalReportMarkdown(ctx context.Context, clusterID, rehearsalID string) (string, error) {
	return "", errors.New("not implemented")
}

func (m baseMock) UpgradeHetznerK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetOvhNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOvhNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetUpcloudNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) AddHetznerNodeGroup(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleHetznerNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteHetznerNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) RemoveNodeGroupNode(ctx context.Context, kind, clusterID, groupName, node string, drainOptions client.DrainOptions, wait bool) (*client.RemoveNodeGroupNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateNodeGroupNewNodeSettings(ctx context.Context, kind, clusterID, groupName string, request client.NodeGroupNewNodeSettingsRequest) (*client.NodeGroupNewNodeSettingsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeHetznerControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeHetznerControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) HetznerNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReadClusterNodeCapabilities(ctx context.Context, clusterID string) (*client.ClusterNodeCapabilitiesResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReadClusterNodes(ctx context.Context, clusterID string) (*client.ClusterNodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReadClusterNode(ctx context.Context, clusterID string, node string) (*client.ClusterNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartClusterNode(ctx context.Context, clusterID string, node string) (*client.ClusterNodeRestartResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReadClusterNodeConsole(ctx context.Context, clusterID string, node string) (*client.ClusterNodeConsoleResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseNodeOfCluster(ctx context.Context, clusterID string, node string) (*client.ClusterNodeDiagnosisResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseClusterNode(ctx context.Context, provider, clusterID, nodeID string) (*client.NodeDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) OvhNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) OvhNodeConsoleLog(ctx context.Context, clusterID, nodeID string) (*client.NodeConsoleLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetNodeKubeletConfig(clusterID, nodeName string) (*client.NodeKubeletConfig, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpcloudNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DigitaloceanNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScalewayNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayBastionInstanceType(context.Context, string, string, bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetScalewayBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetScalewayBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartHetznerClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerBastionInstanceType(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetHetznerBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseHetznerBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerCredentials() ([]client.HetznerCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHetznerCredential(req client.CreateHetznerCredentialRequest) (*client.CreateHetznerCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSSHKeyCredentials() ([]client.HetznerCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSSHKeyCredential(req client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrgSSHKeyCredentials() ([]client.SSHKeyCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOrgSSHKeyCredential(request client.CreateSSHKeyCredentialRequest) (*client.CreatedSSHKeyCredential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOvhCluster(req client.CreateOvhClusterRequest) (*client.CreateOvhClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightOvhCluster(request client.CreateOvhClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionOvhCluster(clusterID string, options client.DeprovisionOptions) (*client.DeprovisionOvhClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopOvhCluster(clusterID string, options client.StopClusterOptions) (*client.StopOvhClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartOvhCluster(clusterID string, options client.StartClusterOptions) (*client.StartOvhClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOvhClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncOvhClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHetznerClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncHetznerClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncUpcloudClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhAccessInfo(clusterID string) (*client.ClusterAccessInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleOvhWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeOvhK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhRegions(credentialID string, withDetails bool) (*client.OvhRegionListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhFlavors(context.Context, string, string) (*client.OvhFlavorList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudPlans(context.Context, string, string) ([]client.UpcloudPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudClusterPlans(context.Context, string) ([]client.UpcloudPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerLocations(credentialID string) ([]client.HetznerLocation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerClusterServerTypes(clusterID string) ([]client.HetznerServerType, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHetznerServerTypes(credentialID, location string) ([]client.HetznerServerType, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListK3sVersions() (*client.ListVersionsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListKubeadmVersions() (*client.ListVersionsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListClusterMeshes() ([]client.ClusterMesh, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterMesh(string) (*client.ClusterMesh, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateClusterMesh(string) (*client.ClusterMesh, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteClusterMesh(string) error {
	return errors.New("not implemented")
}

func (m baseMock) MakeClusterMeshReady(string, string, string) (*client.ClusterMeshMakeReadyResult, error) {
	return &client.ClusterMeshMakeReadyResult{}, nil
}

func (m baseMock) JoinClusterMesh(string, string) error {
	return errors.New("not implemented")
}

func (m baseMock) LeaveClusterMesh(string, string) error {
	return errors.New("not implemented")
}

func (m baseMock) CheckClusterMeshReadiness([]string) (map[string]client.ClusterMeshReadiness, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePlayground(string) (*client.CreatePlaygroundResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPlaygroundPlans() (*client.PlaygroundPlanCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResizePlayground(string, string) (*client.ResizePlaygroundResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResizePlaygroundDisk(string, int) (*client.ResizePlaygroundResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListLimitRequests() (*client.LimitRequestList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SubmitLimitRequest(string, int64, string) (*client.LimitRequest, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPlaygroundStatus(string) (*client.PlaygroundStatus, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DestroyPlayground(string) (*client.DestroyPlaygroundResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddOvhNodeGroup(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleOvhNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateOvhNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateOvhNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateOvhNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteOvhNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetOvhControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeOvhControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeOvhControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartOvhClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOvhBastionInstanceType(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetOvhBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateOvhBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseOvhBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhCredentials() ([]client.OvhCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOvhCredential(req client.CreateOvhCredentialRequest) (*client.CreateOvhCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOvhSSHKeyCredentials() ([]client.OvhCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateOvhSSHKeyCredential(req client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateUpcloudCluster(req client.CreateUpcloudClusterRequest) (*client.CreateUpcloudClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightUpcloudCluster(request client.CreateUpcloudClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionUpcloudCluster(clusterID string, options client.DeprovisionOptions) (*client.DeprovisionUpcloudClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopUpcloudCluster(clusterID string, options client.StopClusterOptions) (*client.StopUpcloudClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartUpcloudCluster(clusterID string, options client.StartClusterOptions) (*client.StartUpcloudClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleUpcloudWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeUpcloudK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddUpcloudNodeGroup(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleUpcloudNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteUpcloudNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetUpcloudControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeUpcloudControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeUpcloudControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartUpcloudClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudBastionInstanceType(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetUpcloudBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetUpcloudBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseUpcloudBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudCredentials() ([]client.UpcloudCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateUpcloudCredential(req client.CreateUpcloudCredentialRequest) (*client.CreateUpcloudCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListUpcloudSSHKeyCredentials() ([]client.UpcloudCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateUpcloudSSHKeyCredential(req client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDigitaloceanCluster(req client.CreateDigitaloceanClusterRequest) (*client.CreateDigitaloceanClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightDigitaloceanCluster(request client.CreateDigitaloceanClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionDigitaloceanCluster(clusterID string, options client.DeprovisionOptions) (*client.DeprovisionDigitaloceanClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopDigitaloceanCluster(clusterID string, options client.StopClusterOptions) (*client.StopDigitaloceanClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartDigitaloceanCluster(clusterID string, options client.StartClusterOptions) (*client.StartDigitaloceanClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleDigitaloceanWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeDigitaloceanK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddDigitaloceanNodeGroup(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleDigitaloceanNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, req client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteDigitaloceanNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeDigitaloceanControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeDigitaloceanControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartDigitaloceanClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanBastionInstanceType(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseDigitaloceanBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDigitaloceanClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncDigitaloceanClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanRegions(credentialID string) ([]client.DigitaloceanRegion, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanClusterSizes(clusterID string) ([]client.DigitaloceanSize, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanSizes(credentialID, region string) ([]client.DigitaloceanSize, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanCredentials() ([]client.DigitaloceanCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDigitaloceanCredential(req client.CreateDigitaloceanCredentialRequest) (*client.CreateDigitaloceanCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDigitaloceanSSHKeyCredentials() ([]client.DigitaloceanCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateDigitaloceanSSHKeyCredential(req client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopScalewayCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartScalewayCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetScalewayClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartScalewayClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateScalewayCluster(request client.CreateScalewayClusterRequest) (*client.CreateScalewayClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightScalewayCluster(request client.CreateScalewayClusterRequest) (*client.ScalewayPreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionScalewayCluster(clusterID string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetScalewayWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleScalewayWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetScalewayK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeScalewayK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddScalewayNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleScalewayNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteScalewayNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetScalewayNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetScalewayControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeScalewayControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeScalewayControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetScalewayClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateScalewayClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncScalewayClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayCredentials() ([]client.ScalewayCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateScalewayCredential(request client.CreateScalewayCredentialRequest) (*client.CreateScalewayCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewaySSHKeyCredentials() ([]client.ScalewayCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateScalewaySSHKeyCredential(request client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayLocations(credentialID string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayInstanceTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayClusterInstanceTypes(clusterID string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayClusterGatewayTypes(clusterID string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayGatewayTypes(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListScalewayNetworks(credentialID, region, zone string) (*client.ScalewayCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.CreateAnkraCloudClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightAnkraCloudCluster(request client.CreateAnkraCloudClusterRequest) (*client.AnkraCloudPreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionAnkraCloudCluster(clusterID string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopAnkraCloudCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartAnkraCloudCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleAnkraCloudWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudQuotas(clusterID string) (*client.ClusterQuotaReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudAccountQuotas(credentialID string) (*client.ClusterQuotaReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCredentialQuotas(provider, credentialID string) (*client.ClusterQuotaReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOvhQuotaTiers(credentialID, region string) (*client.OvhQuotaTierReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RequestOvhQuotaIncrease(ctx context.Context, credentialID string, request client.QuotaIncreaseRequest) (*client.QuotaIncreaseOutcome, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCredentialCapacity(provider, credentialID string) (*client.CredentialCapacity, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterQuotas(kind, clusterID string) (*client.ClusterQuotaReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudQuotaRequests(credentialID string, limit int) (*client.AnkraCloudQuotaRequestPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAnkraCloudQuotaRequestForAccount(request client.CreateAnkraCloudQuotaRequest) (*client.AnkraCloudQuotaRequest, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) WithdrawAnkraCloudQuotaRequest(credentialID string, requestID string) (*client.AnkraCloudQuotaRequest, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeAnkraCloudK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddAnkraCloudNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleAnkraCloudNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteAnkraCloudNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeAnkraCloudControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeAnkraCloudControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartAnkraCloudClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncAnkraCloudClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudZones(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudPlans(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudTemplates(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudNetworks(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudPricing(credentialID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudClusterPlans(clusterID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudCPUPools(credentialID, zone string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudClusterCPUPools(clusterID string) (*client.AnkraCloudCatalogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AnkraCloudNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudBastionInstanceType(ctx context.Context, clusterID, plan string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAnkraCloudBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAnkraCloudBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseAnkraCloudBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAnkraCloudCredentials() ([]client.Credential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAnkraCloudCredential(createRequest client.CreateAnkraCloudCredentialRequest) (*client.CreateAnkraCloudCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTransIPCredentials() ([]client.Credential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateTransIPCredential(createRequest client.CreateTransIPCredentialRequest) (*client.CreateTransIPCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAwsCluster(request client.CreateAwsClusterRequest) (*client.CreateAwsClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightAwsCluster(request client.CreateAwsClusterRequest) (*client.AwsPreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionAwsCluster(clusterID string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopAwsCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartAwsCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleAwsWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeAwsK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddAwsNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleAwsNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAwsNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAwsNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateAwsNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteAwsNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAwsNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAwsNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAwsControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeAwsControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeAwsControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartAwsClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AwsNodeCloudInitLog(clusterID, nodeID string) (*client.NodeCloudInitLogResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAwsBastionInstanceType(context.Context, string, string, bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetAwsBastionAllowedIPs(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAwsBastionAllowedIPs(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseAwsBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAwsClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncAwsClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsAccessInfo(clusterID string) (*client.AwsAccessInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProviderClusterAccessInfo(provider, clusterID string) (*client.ProviderClusterAccessInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListStandaloneVMs(provider, clusterID string) (*client.StandaloneVMList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddStandaloneVM(ctx context.Context, provider, clusterID string, request client.AddStandaloneVMRequest, wait bool) (*client.AddStandaloneVMResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) RemoveStandaloneVM(ctx context.Context, provider, clusterID, vmID string, wait bool) (*client.RemoveStandaloneVMResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ResizeStandaloneVM(ctx context.Context, provider, clusterID, vmID, instanceType string, wait bool) (*client.ResizeStandaloneVMResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) AbandonNodeGroupResize(ctx context.Context, provider, clusterID, groupName string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ListAwsRegions(credentialID string) (*client.AwsRegionsCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsInstanceTypes(credentialID, region string) (*client.AwsInstanceTypesCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsVpcs(credentialID, region string) (*client.AwsVpcsCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsSubnets(credentialID, region, vpcID string) (*client.AwsSubnetsCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsAvailabilityZones(credentialID, region string) (*client.AwsAvailabilityZonesCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsImages(credentialID, region string) (*client.AwsImagesCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsPricing(credentialID, region string) (*client.AwsPricingCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsClusterInstanceTypes(clusterID string) (*client.AwsInstanceTypesCatalog, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAwsCredentials() ([]client.Credential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAwsOnboarding(scope string) (*client.AwsOnboardingResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAwsRoleCredential(request client.AwsRoleCredentialCreateRequest) (*client.AwsCredentialCreateResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAwsKeysCredential(request client.AwsKeysCredentialCreateRequest) (*client.AwsCredentialCreateResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateProxmoxCluster(request client.CreateProxmoxClusterRequest) (*client.CreateProxmoxClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightProxmoxCluster(request client.CreateProxmoxClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionProxmoxCluster(clusterID string, _ client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopProxmoxCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartProxmoxCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProxmoxWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleProxmoxWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProxmoxK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeProxmoxK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddProxmoxNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleProxmoxNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteProxmoxNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetProxmoxNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetProxmoxControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeProxmoxControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeProxmoxControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProxmoxClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartProxmoxClusterNode(clusterID, nodeID string) (*client.RestartNodeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxBastionInstanceType(context.Context, string, string, bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetProxmoxBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseProxmoxBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseScalewayBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetProxmoxClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncProxmoxClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxNodes(credentialID string) ([]client.ProxmoxNode, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxStorages(credentialID, node string) ([]client.ProxmoxStorage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxBridges(credentialID, node string) ([]client.ProxmoxBridge, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxTemplates(credentialID, node string) ([]client.ProxmoxTemplate, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxSizes() ([]client.ProxmoxSize, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxLeftBehindVMs(clusterID string) (*client.ProxmoxLeftBehindVMs, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListProxmoxCredentials() ([]client.ProxmoxCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateProxmoxCredential(request client.CreateProxmoxCredentialRequest) (*client.CreateProxmoxCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxCredentialTailscale(credentialID string, settings *client.ProxmoxTailscale) error {
	return errors.New("not implemented")
}

func (m baseMock) GetProxmoxCredentialLoadBalancer(credentialID string) (*client.ProxmoxLoadBalancerState, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxCredentialLoadBalancer(credentialID string, settings *client.ProxmoxLoadBalancer) error {
	return errors.New("not implemented")
}

func (m baseMock) EnsureProxmoxCredentialInfrastructure(ctx context.Context, credentialID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListProxmoxSSHKeyCredentials() ([]client.ProxmoxCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateProxmoxSSHKeyCredential(request client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateMorpheusCluster(request client.CreateMorpheusClusterRequest) (*client.CreateMorpheusClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreflightMorpheusCluster(request client.CreateMorpheusClusterRequest) (*client.CreatePreflightResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionMorpheusCluster(clusterID string, options client.DeprovisionOptions) (*client.ProviderDeprovisionClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopMorpheusCluster(clusterID string, options client.StopClusterOptions) (*client.ProviderStopClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartMorpheusCluster(clusterID string, options client.StartClusterOptions) (*client.ProviderStartClusterResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMorpheusWorkerCount(clusterID string) (*client.WorkerCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleMorpheusWorkers(clusterID string, workerCount int, drainOptions client.DrainOptions) (*client.ScaleWorkersResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMorpheusK8sVersion(clusterID string) (*client.K8sVersionInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeMorpheusK8sVersion(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddMorpheusNodeGroup(ctx context.Context, clusterID string, request client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ScaleMorpheusNodeGroup(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusNodeGroupInstanceType(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) DeleteMorpheusNodeGroup(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetMorpheusNodeGroupAutoscaling(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusNodeGroupAutoscaling(ctx context.Context, clusterID, groupName string, request client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetMorpheusControlPlane(clusterID string) (*client.ControlPlaneInfo, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeMorpheusControlPlaneCount(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeMorpheusControlPlaneInstanceType(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusClusterNodes(clusterID string) (*client.NodeListResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMorpheusClusterNode(clusterID, nodeID string) (*client.NodeDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusBastionInstanceType(context.Context, string, string, bool) (*client.UpdateBastionInstanceTypeResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetMorpheusBastionHealth(clusterID string) (*client.BastionHealthResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiagnoseMorpheusBastion(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetMorpheusClusterSSHKeys(clusterID string) (*client.ClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusClusterSSHKeys(clusterID string, sshKeyCredentialIDs []string) (*client.UpdateClusterSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResyncMorpheusClusterSSHKeys(clusterID string) (*client.ResyncSSHKeysResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusGroups(credentialID string) ([]client.MorpheusGroup, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusClouds(credentialID string) ([]client.MorpheusCloud, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusPlacementPlans(credentialID string, cloudID, groupID, layoutID int64) ([]client.MorpheusPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusClusterProvisionablePlans(clusterID string) ([]client.MorpheusPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusVirtualImages(credentialID, filterType, phrase string) ([]client.MorpheusVirtualImage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusPlans(credentialID string) ([]client.MorpheusPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusLayouts(credentialID string) ([]client.MorpheusLayout, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusNetworks(credentialID string) ([]client.MorpheusNetwork, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusCredentials() ([]client.MorpheusCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateMorpheusCredential(request client.CreateMorpheusCredentialRequest) (*client.CreateMorpheusCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListMorpheusSSHKeyCredentials() ([]client.MorpheusCredentialListItem, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateMorpheusSSHKeyCredential(request client.CreateSSHKeyCredentialRequest) (*client.CreateSSHKeyCredentialResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateManagedCluster(provider client.ManagedK8sProvider, request client.CreateManagedClusterRequest) (*client.CreateManagedClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeprovisionManagedCluster(provider client.ManagedK8sProvider, clusterID string, force bool) (*client.DeprovisionManagedClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DisconnectManagedCluster(provider client.ManagedK8sProvider, clusterID string, force bool) (*client.DeprovisionManagedClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddManagedNodePool(provider client.ManagedK8sProvider, clusterID string, request client.AddManagedNodePoolRequest) (*client.AddManagedNodePoolResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ScaleManagedNodePool(provider client.ManagedK8sProvider, clusterID, nodePoolName string, count int) (*client.ScaleManagedNodePoolResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteManagedNodePool(provider client.ManagedK8sProvider, clusterID, nodePoolName string) (*client.DeleteManagedNodePoolResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateManagedNodePool(provider client.ManagedK8sProvider, clusterID, nodePoolName string, request client.UpdateManagedNodePoolRequest) (*client.UpdateManagedNodePoolResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpgradeManagedK8sVersion(provider client.ManagedK8sProvider, clusterID, version string) (*client.UpgradeManagedK8sVersionResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StopManagedCluster(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterLifecycleResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartManagedCluster(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterLifecycleResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListManagedClusterNodes(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterNodesResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RestartManagedClusterNode(provider client.ManagedK8sProvider, clusterID string, nodeName string) (*client.ManagedClusterNodeRestartResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetManagedClusterNodeConsole(provider client.ManagedK8sProvider, clusterID string, nodeName string) (*client.ManagedClusterNodeConsoleResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DiscoverManagedClusters(provider client.ManagedK8sProvider, credentialID string) (*client.DiscoverManagedClustersResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ImportManagedCluster(provider client.ManagedK8sProvider, request client.ImportManagedClusterRequest) (*client.ImportManagedClusterResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ChangeManagedControlPlane(provider client.ManagedK8sProvider, clusterID string, request client.ChangeManagedControlPlaneRequest) (*client.ChangeManagedControlPlaneResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetManagedAPIFirewall(provider client.ManagedK8sProvider, clusterID string, firewall client.ManagedAPIFirewall) (*client.ManagedAPIFirewallResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetManagedClusterStatus(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterStatusResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetManagedOptions(provider client.ManagedK8sProvider, credentialID, region string) (*client.ManagedOptionsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EnableClusterDNSZone(clusterID string) (*client.ClusterDNSZoneResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterDNSZone(clusterID string) (*client.ClusterDNSZoneResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterProviderIncidents(clusterID string) (*client.ProviderIncidentsResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetNamespaceInventory(clusterID string, options client.NamespaceInventoryOptions) (*client.NamespaceInventory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetNamespaceStackPlan(ctx context.Context, clusterID string, request client.NamespaceStackPlanRequest) (*client.NamespaceStackPlan, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TakeOverNamespaceStacks(ctx context.Context, clusterID string, request client.NamespaceStackTakeOverRequest) (*client.NamespaceStackTakeOver, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreviewHelmReleaseUpgrade(ctx context.Context, clusterID, namespace, releaseName string, request client.HelmUpgradePreviewRequest) (*client.HelmUpgradePreview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAlertmanagerSilences(clusterID string, state string, location client.AlertmanagerLocation) (*client.AlertmanagerSilenceList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAlertmanagerSilence(clusterID string, request client.CreateAlertmanagerSilenceRequest) (*client.AlertmanagerSilenceCreated, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExpireAlertmanagerSilence(clusterID string, silenceID string, location client.AlertmanagerLocation) (*client.AlertmanagerSilenceExpired, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAlertRules(options client.ListAlertRulesOptions) (*client.AlertRuleList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAlertRule(alertID string) (*client.AlertRuleDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAlertRule(definition map[string]any) (*client.AlertRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAlertRule(alertID string, changes map[string]any) (*client.AlertRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAlertRule(alertID string) (*client.AlertRuleDeleteResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TestAlertRule(ctx context.Context, alertID string) (*client.AlertRuleTestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAlertRuleLastTest(alertID string) (*client.AlertRuleLastTest, error) {
	return &client.AlertRuleLastTest{}, nil
}

func (m baseMock) SetAlertRuleEnabled(alertID string, enabled bool) (*client.AlertRule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AcknowledgeAlertTrigger(alertID string, triggerID string, notes string) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAlertFirings(alertID string, options client.ListAlertFiringsOptions) (*client.AlertFiringList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAlertDeliverySummary() (*client.AlertDeliverySummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListOrgNotifications(options client.ListOrgNotificationsOptions) (*client.OrgNotificationList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetNeedsYou() (*client.NeedsYou, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SnoozeAlertTrigger(alertID string, triggerID string, durationMinutes int, notes string) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetEtcdMembers(ctx context.Context, provider string, clusterID string, nodeID string) (*client.NodeMaintenanceResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveEtcdMember(ctx context.Context, provider string, clusterID string, nodeID string, memberID string) (*client.NodeMaintenanceResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOSPatchStatus(provider string, clusterID string) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PlanOSPatches(ctx context.Context, provider string, clusterID string) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RunOSPatches(ctx context.Context, provider string, clusterID string, request client.OSPatchRunRequest) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetOSPatchPolicy(ctx context.Context, provider string, clusterID string, update client.OSPatchPolicyUpdate) (map[string]any, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApplyNodeOSPolicy(ctx context.Context, provider string, clusterID string, request client.NodeOSPolicyRequest) (*client.NodeMaintenanceResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBillingStanding() (*client.BillingStanding, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWallet() (*client.Wallet, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApplyResource(clusterID string, request client.ApplyResourceRequest) (*client.ResourceMutationResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAlertDestinations(options client.ListAlertDestinationsOptions) (*client.AlertDestinationList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAlertIngestCredentials() (*client.AlertIngestCredentialList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RebindAlertIngestCredential(string, client.RebindAlertIngestCredentialRequest) (*client.AlertIngestCredential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAlertIngestCredential(client.CreateAlertIngestCredentialRequest) (*client.CreatedAlertIngestCredential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateAlertIngestCredential(string, *int) (*client.RotatedAlertIngestCredential, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAlertIngestCredential(string) (*client.DeleteAlertIngestCredentialResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAISpendCap() (*client.AISpendCap, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAISpendCap(client.AISpendCapUpdate) (*client.AISpendCap, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHostedLogsBilling(context.Context) (*client.HostedLogsBilling, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateHostedLogsBilling(context.Context, client.HostedLogsBillingUpdate) (*client.HostedLogsBilling, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAuditLogs(context.Context, client.AuditLogFilters) (*client.AuditLogTrail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ExportAuditLogs(context.Context, client.AuditLogFilters, string, io.Writer) (*client.AuditLogExportResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAlertDestination(destinationID string) (*client.AlertDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAlertDestination(request client.CreateAlertDestinationRequest) (*client.AlertDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAlertDestination(destinationID string, request client.UpdateAlertDestinationRequest) (*client.AlertDestination, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAlertDestination(destinationID string) (*client.DeleteAlertDestinationResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TestAlertDestination(destinationID string) (*client.AlertDestinationTestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TestAlertDestinationURL(request client.TestAlertDestinationURLRequest) (*client.AlertDestinationTestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSlackChannels() (*client.SlackChannelList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTeamsChannels() (*client.TeamsChannelList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListNotificationRoutes() (*client.NotificationRouteList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateNotificationRoute(request client.CreateNotificationRouteRequest) (*client.NotificationRoute, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateNotificationRoute(routeID string, request client.UpdateNotificationRouteRequest) (*client.NotificationRoute, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteNotificationRoute(routeID string) error {
	return errors.New("not implemented")
}

func (m baseMock) TestNotificationRoute(routeID string) (*client.NotificationRouteTestResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreviewNotificationRoutes(request client.PreviewNotificationRoutesRequest) (*client.NotificationRoutePreview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DisableClusterDNSZone(clusterID string) (*client.ClusterDNSZoneResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineRuns(ctx context.Context, selector client.PipelineSelector, options client.ListPipelineRunsOptions) (*client.PipelineRunList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineBranches(ctx context.Context, selector client.PipelineSelector, options client.ListPipelineBranchesOptions) (*client.PipelineBranchList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePipelineRun(ctx context.Context, selector client.PipelineSelector, request client.CreatePipelineRunRequest) (*client.CreatePipelineRunResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineRun(ctx context.Context, selector client.PipelineSelector, runID string) (*client.PipelineRunDetail, error) {
	return nil, errors.New("not implemented")
}

// GetPipelineRunTimeSaved answers as a platform older than the route does, so
// every mock-driven `pipeline get` prints what it printed before the read.
func (m baseMock) GetPipelineRunTimeSaved(ctx context.Context, selector client.PipelineSelector, runID string) (*client.PipelineRunTimeSaved, error) {
	return nil, client.ErrPipelineTimeSavedUnavailable
}

// GetPipelineRunTestEnvironments answers as a platform older than the route
// does, so every mock-driven `pipeline get` and `pipeline tests` prints what
// it printed before the read.
func (m baseMock) GetPipelineRunTestEnvironments(ctx context.Context, selector client.PipelineSelector, runID string) (*client.PipelineRunTestEnvironments, error) {
	return nil, client.ErrPipelineTestEnvironmentsUnavailable
}

func (m baseMock) GetPipelineTimeSavedSummary(ctx context.Context, selector client.PipelineSelector, window string) (*client.PipelineTimeSavedSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineOutcomeHistory(ctx context.Context, selector client.PipelineSelector, window string) (*client.PipelineOutcomeHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RerunPipelineRun(ctx context.Context, selector client.PipelineSelector, runID string, failedOnly bool, fullRun bool) (*client.CreatePipelineRunResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelPipelineRun(ctx context.Context, selector client.PipelineSelector, runID string, force bool) (*client.PipelineRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StreamPipelineStepLogs(ctx context.Context, selector client.PipelineSelector, runID string, stepID string, options client.StepLogStreamOptions) (<-chan client.PipelineLogEvent, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineArtifacts(ctx context.Context, selector client.PipelineSelector, runID string, options client.ListPipelineArtifactsOptions) (*client.PipelineArtifactList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DownloadPipelineArtifact(ctx context.Context, selector client.PipelineSelector, artifactID string, destination io.Writer) error {
	return errors.New("not implemented")
}

func (m baseMock) ListPipelineFindings(ctx context.Context, selector client.PipelineSelector, runID string) (*client.PipelineFindingList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineRunTests(ctx context.Context, selector client.PipelineSelector, runID string, slowest int) (*client.PipelineRunTests, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineTestHistory(ctx context.Context, selector client.PipelineSelector, testKey string, options client.PipelineTestHistoryOptions) (*client.PipelineTestHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineTestTimings(ctx context.Context, selector client.PipelineSelector, stage string, options client.PipelineTestTimingsOptions) (*client.PipelineTestTimings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineTestQuarantine(ctx context.Context, selector client.PipelineSelector) (*client.PipelineTestQuarantineView, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineTestQuarantineSettings(ctx context.Context, selector client.PipelineSelector, update client.PipelineTestQuarantineSettingsUpdate) (*client.PipelineTestQuarantineSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineTestQuarantineCandidates(ctx context.Context, selector client.PipelineSelector, limit int) (*client.PipelineTestQuarantineCandidates, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) QuarantinePipelineTest(ctx context.Context, selector client.PipelineSelector, request client.QuarantinePipelineTestRequest) (*client.PipelineTestQuarantine, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReleasePipelineTestQuarantine(ctx context.Context, selector client.PipelineSelector, quarantineID string, reason string) (*client.PipelineTestQuarantine, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineDefinition(ctx context.Context, selector client.PipelineSelector) (*client.PipelineDefinition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PutPipelineDefinition(ctx context.Context, selector client.PipelineSelector, specYAML string) (*client.PipelineDefinition, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ValidatePipelineDefinition(ctx context.Context, selector client.PipelineSelector, specYAML string, changedFiles []string) (*client.PipelineValidation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineDefinitionApproval(ctx context.Context, definitionID string) (*client.PipelineDefinitionApproval, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ApprovePipelineDefinition(ctx context.Context, definitionID string) (*client.PipelineDefinitionApproval, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationAutonomy(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationAutonomy(ctx context.Context, applicationID string, environmentID string, layer map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationAutonomyPause(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PauseApplicationAutonomy(ctx context.Context, applicationID string, reason string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResumeApplicationAutonomy(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationAutoFixBuilds(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationAutoFixBuilds(ctx context.Context, applicationID string, enabled bool) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationSetupAutoMerge(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationSetupAutoMerge(ctx context.Context, applicationID string, enabled *bool) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationSetupPullRequest(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MergeApplicationSetupPullRequest(ctx context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationDatabaseBackup(ctx context.Context, applicationID string, enabled bool) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EstimateApplicationCost(ctx context.Context, applicationID string, change map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineAuthorityRequests(ctx context.Context, options client.ListPipelineAuthorityRequestsOptions) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineAuthorityRequest(ctx context.Context, requestID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DismissPipelineAuthorityRequest(ctx context.Context, requestID string, reason string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelinePolicy(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdatePipelinePolicy(ctx context.Context, changes map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineCaches(ctx context.Context, selector client.PipelineSelector, cursor string, limit int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ClearPipelineCache(ctx context.Context, selector client.PipelineSelector, path string, trust string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWorkspaceProfilesDocument(ctx context.Context, repositoryID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PutWorkspaceProfiles(ctx context.Context, repositoryID string, profiles map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListPipelineSchedules(ctx context.Context, selector client.PipelineSelector) (*client.PipelineScheduleList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreatePipelineSchedule(ctx context.Context, selector client.PipelineSelector, request client.CreatePipelineScheduleRequest) (*client.PipelineSchedule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdatePipelineSchedule(ctx context.Context, selector client.PipelineSelector, scheduleID string, request client.UpdatePipelineScheduleRequest) (*client.PipelineSchedule, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeletePipelineSchedule(ctx context.Context, selector client.PipelineSelector, scheduleID string) error {
	return errors.New("not implemented")
}

func (m baseMock) GetPipelineMergeTrain(ctx context.Context, selector client.PipelineSelector) (*client.PipelineMergeTrain, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineMergeTrainSettings(ctx context.Context, selector client.PipelineSelector, request client.SetPipelineMergeTrainSettingsRequest) (*client.PipelineMergeTrainSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EnqueuePipelineMergeTrain(ctx context.Context, selector client.PipelineSelector, request client.EnqueuePipelineMergeTrainRequest) (*client.PipelineMergeTrainEntry, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DequeuePipelineMergeTrain(ctx context.Context, selector client.PipelineSelector, entryID string) (*client.PipelineMergeTrainEntry, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MovePipelineMergeTrainToFront(ctx context.Context, selector client.PipelineSelector, entryID string) (*client.PipelineMergeTrainEntry, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpWorkspace(ctx context.Context, request client.WorkspaceUpRequest) (*client.Workspace, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) ListWorkspaces(ctx context.Context, options client.ListWorkspacesOptions) (*client.WorkspaceList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWorkspace(ctx context.Context, workspaceID string) (*client.Workspace, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteWorkspace(ctx context.Context, workspaceID string) (*client.Workspace, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWorkspaceProfiles(ctx context.Context, repositoryID string) (*client.WorkspaceProfiles, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateWorkspaceBundle(ctx context.Context, workspaceID string, sha256Hex string, sizeBytes int64) (*client.WorkspaceBundleUpload, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartWorkspaceRun(ctx context.Context, workspaceID string, request client.WorkspaceRunRequest) (*client.WorkspaceRunStarted, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetWorkspaceRun(ctx context.Context, workspaceID string, runID string) (*client.WorkspaceRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelWorkspaceRun(ctx context.Context, workspaceID string, runID string) (*client.WorkspaceRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateWorkspaceRunExport(ctx context.Context, workspaceID string, runID string, request client.WorkspaceRunExportRequest) (*client.WorkspaceRunExport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StreamWorkspaceRun(ctx context.Context, workspaceID string, runID string, offsets client.WorkspaceRunOffsets) (<-chan client.WorkspaceRunEvent, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UploadPresigned(ctx context.Context, uploadURL string, body io.Reader, size int64) error {
	return errors.New("not implemented")
}

func (m baseMock) DownloadPresigned(ctx context.Context, downloadURL string, writer io.Writer) error {
	return errors.New("not implemented")
}

func (m baseMock) ListPipelineRepositories(ctx context.Context, options client.ListPipelineRepositoriesOptions) (*client.PipelineRepositoryList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetPipelineRepository(ctx context.Context, repositoryID string) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConnectPipelineRepository(ctx context.Context, request client.ConnectPipelineRepositoryRequest) (*client.ConnectPipelineRepositoryResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DisconnectPipelineRepository(ctx context.Context, repositoryID string) error {
	return errors.New("not implemented")
}

func (m baseMock) SetPipelineRepositoryCluster(ctx context.Context, repositoryID string,
	clusterID string) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineRepositoryWorkspacesOnly(ctx context.Context, repositoryID string,
	isWorkspacesOnly bool) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineRepositoryAutomaticInfrastructureRerun(ctx context.Context, repositoryID string,
	isOn bool) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineRepositoryActionCache(ctx context.Context, repositoryID string,
	isOn bool) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetPipelineRepositoryCarProof(ctx context.Context, repositoryID string,
	carProof string) (*client.PipelineRepository, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListEnvironments(ctx context.Context) (*client.EnvironmentList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateHostJoinToken(ctx context.Context, environmentName string, request client.CreateHostJoinTokenRequest) (*client.HostJoinToken, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListHostTargets(ctx context.Context, environmentName string) (*client.HostTargetList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetHostTarget(ctx context.Context, hostTargetID string) (*client.HostTarget, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeHostTarget(ctx context.Context, hostTargetID string) (*client.HostTarget, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListDeployments(ctx context.Context, options client.ListDeploymentsOptions) (*client.DeploymentList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetDeployment(ctx context.Context, deploymentID string) (*client.Deployment, error) {
	return nil, errors.New("not implemented")
}

type clusterListMock struct {
	clusters []client.ClusterListItem
}

func (m *clusterListMock) ListClusters(page int, pageSize int) (*client.ClusterListResponse, error) {
	return &client.ClusterListResponse{
		Result: m.clusters,
		Pagination: client.Pagination{
			TotalCount: len(m.clusters),
			TotalPages: 1,
			Page:       1,
			PageSize:   25,
		},
	}, nil
}

type clusterGetMock struct {
	cluster client.ClusterListItem
}

func (m *clusterGetMock) GetCluster(name string) (client.ClusterListItem, error) {
	if m.cluster.Name == name {
		return m.cluster, nil
	}
	return client.ClusterListItem{}, errors.New("cluster not found")
}

type orgListMock struct {
	organisations []client.OrganisationSummary
}

func (m *orgListMock) ListOrganisations() ([]client.OrganisationSummary, error) {
	return m.organisations, nil
}

type credentialsListMock struct {
	credentials []client.Credential
}

func (m *credentialsListMock) ListCredentials(provider *string) ([]client.Credential, error) {
	if provider != nil && *provider != "" {
		var filtered []client.Credential
		for _, cred := range m.credentials {
			if cred.Provider == *provider {
				filtered = append(filtered, cred)
			}
		}
		return filtered, nil
	}
	return m.credentials, nil
}

func setMockClient(t *testing.T, mock any) {
	t.Helper()
	originalClient := apiClient
	originalToken := apiToken
	originalBaseURL := baseURL
	apiClient = adaptMockClient(mock)
	apiToken = "test-token"
	baseURL = "https://test.ankra.app"
	t.Setenv("ANKRA_API_TOKEN", "test-token")
	t.Cleanup(func() {
		apiClient = adaptMockClient(originalClient)
		apiToken = originalToken
		baseURL = originalBaseURL
	})
}

func TestClusterListCommand(t *testing.T) {
	mock := &clusterListMock{
		clusters: []client.ClusterListItem{
			{
				ID:            "cluster-id-1",
				Name:          "production-cluster",
				KubeVersion:   "1.28.0",
				Nodes:         3,
				ControlPlanes: 1,
				State:         "online",
				Kind:          "imported",
				CreatedAt:     "2024-01-01T00:00:00Z",
			},
			{
				ID:            "cluster-id-2",
				Name:          "staging-cluster",
				KubeVersion:   "1.27.0",
				Nodes:         2,
				ControlPlanes: 1,
				State:         "offline",
				Kind:          "imported",
				CreatedAt:     "2024-02-01T00:00:00Z",
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "list")
	})

	if !strings.Contains(stdoutOutput, "production-cluster") {
		t.Errorf("expected output to contain 'production-cluster', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "staging-cluster") {
		t.Errorf("expected output to contain 'staging-cluster', got: %s", stdoutOutput)
	}
}

func TestClusterListEmptyCommand(t *testing.T) {
	mock := &clusterListMock{
		clusters: []client.ClusterListItem{},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "list")
	})

	if !strings.Contains(stdoutOutput, "No clusters found") {
		t.Errorf("expected 'No clusters found' message, got: %s", stdoutOutput)
	}
}

func TestClusterInfoCommand(t *testing.T) {
	mock := &clusterGetMock{
		cluster: client.ClusterListItem{
			ID:          testClusterID,
			Name:        "my-cluster",
			Environment: "production",
			KubeVersion: "1.28.0",
			State:       "online",
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "info", "my-cluster")
	})

	if !strings.Contains(stdoutOutput, "my-cluster") {
		t.Errorf("expected output to contain 'my-cluster', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "production") {
		t.Errorf("expected output to contain 'production', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "1.28.0") {
		t.Errorf("expected output to contain '1.28.0', got: %s", stdoutOutput)
	}
}

func TestClusterInfoNetworkSectionCommand(t *testing.T) {
	mock := &clusterGetMock{
		cluster: client.ClusterListItem{
			ID:          testClusterID,
			Name:        "my-cluster",
			Environment: "production",
			KubeVersion: "1.28.0",
			State:       "online",
			Network: &client.ClusterNetwork{
				Provider:     "digitalocean",
				VPCID:        "3f2a1b0c-1111-2222-3333-444455556666",
				IPRange:      "10.116.0.0/20",
				NATGatewayID: "nat-gateway-id",
				EgressIP:     "203.0.113.10",
				Bastion: &client.ClusterNetworkBastion{
					ID:        "bastion-droplet-id",
					PublicIP:  "198.51.100.7",
					PrivateIP: "10.116.0.5",
				},
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "info", "my-cluster")
	})

	for _, expected := range []string{
		"Network (digitalocean):",
		"VPC ID: 3f2a1b0c-1111-2222-3333-444455556666",
		"IP Range: 10.116.0.0/20",
		"NAT Gateway ID: nat-gateway-id",
		"Egress IP: 203.0.113.10",
		"Bastion: bastion-droplet-id (public 198.51.100.7, private 10.116.0.5)",
	} {
		if !strings.Contains(stdoutOutput, expected) {
			t.Errorf("expected output to contain %q, got: %s", expected, stdoutOutput)
		}
	}
}

func TestClusterInfoWithoutNetworkOmitsSection(t *testing.T) {
	mock := &clusterGetMock{
		cluster: client.ClusterListItem{
			ID:    testClusterID,
			Name:  "my-cluster",
			State: "online",
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "info", "my-cluster")
	})

	if strings.Contains(stdoutOutput, "Network") {
		t.Errorf("expected no Network section for a cluster without network identifiers, got: %s", stdoutOutput)
	}
}

func TestClusterInfoNotFoundCommand(t *testing.T) {
	mock := &clusterGetMock{
		cluster: client.ClusterListItem{
			Name: "existing-cluster",
		},
	}
	setMockClient(t, mock)

	output, err := executeCommand("cluster", "info", "nonexistent-cluster")
	if err == nil {
		t.Fatalf("expected non-zero exit for nonexistent cluster; output=%s", output)
	}
	if !strings.Contains(err.Error(), "nonexistent-cluster") {
		t.Errorf("expected returned error to mention cluster name, got: %v", err)
	}
}

func TestOrgListCommand(t *testing.T) {
	orgName := "Ankra Inc"
	orgRole := "admin"
	orgStatus := "active"
	mock := &orgListMock{
		organisations: []client.OrganisationSummary{
			{
				OrganisationID: "org-id-1",
				Name:           &orgName,
				Role:           &orgRole,
				Status:         &orgStatus,
				UserCurrent:    true,
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("org", "list")
	})

	if !strings.Contains(stdoutOutput, "Ankra Inc") {
		t.Errorf("expected output to contain 'Ankra Inc', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "org-id-1") {
		t.Errorf("expected output to contain 'org-id-1', got: %s", stdoutOutput)
	}
}

func TestOrgListEmptyCommand(t *testing.T) {
	mock := &orgListMock{
		organisations: []client.OrganisationSummary{},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("org", "list")
	})

	if !strings.Contains(stdoutOutput, "No organisations found") {
		t.Errorf("expected 'No organisations found' message, got: %s", stdoutOutput)
	}
}

func TestCredentialsListCommand(t *testing.T) {
	mock := &credentialsListMock{
		credentials: []client.Credential{
			{
				ID:           "cred-id-1",
				Name:         "github-deploy-key",
				Provider:     "github",
				ClusterCount: 2,
				CreatedAt:    "2024-01-15T00:00:00Z",
			},
			{
				ID:           "cred-id-2",
				Name:         "gitlab-token",
				Provider:     "gitlab",
				ClusterCount: 1,
				CreatedAt:    "2024-03-01T00:00:00Z",
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "list")
	})

	if !strings.Contains(stdoutOutput, "github-deploy-key") {
		t.Errorf("expected output to contain 'github-deploy-key', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "gitlab-token") {
		t.Errorf("expected output to contain 'gitlab-token', got: %s", stdoutOutput)
	}
}

func TestCredentialsListEmptyCommand(t *testing.T) {
	mock := &credentialsListMock{
		credentials: []client.Credential{},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "list")
	})

	if !strings.Contains(stdoutOutput, "No credentials found") {
		t.Errorf("expected 'No credentials found' message, got: %s", stdoutOutput)
	}
}

func TestHelpCommandDoesNotError(t *testing.T) {
	_, err := executeCommand("--help")
	if err != nil {
		t.Errorf("expected no error for --help, got: %v", err)
	}
}

func TestClusterHelpCommandDoesNotError(t *testing.T) {
	_, err := executeCommand("cluster", "--help")
	if err != nil {
		t.Errorf("expected no error for cluster --help, got: %v", err)
	}
}

func writeSelectedClusterJSON(t *testing.T) {
	t.Helper()
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)
	ankraDir := filepath.Join(tempDir, ".ankra")
	if err := os.MkdirAll(ankraDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(client.ClusterListItem{ID: testClusterID, Name: "test-cluster"})
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ankraDir, "selected.json"), data, 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

type clusterAddonsListMock struct {
	addons         []client.ClusterAddonListItem
	advisoryStale  bool
	advisoryReadAt *time.Time
}

func (m *clusterAddonsListMock) ListClusterAddonListing(clusterID string) (client.ClusterAddonListing, error) {
	return client.ClusterAddonListing{
		Addons:                      m.addons,
		SecurityAdvisoriesStale:     m.advisoryStale,
		SecurityAdvisoriesCheckedAt: m.advisoryReadAt,
	}, nil
}

func TestClusterAddonsListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &clusterAddonsListMock{
		addons: []client.ClusterAddonListItem{
			{
				Name:         "nginx-ingress",
				ChartName:    "ingress-nginx",
				ChartVersion: "4.11.0",
				RegistryURL:  "https://kubernetes.github.io/ingress-nginx",
				Namespace:    "ingress-nginx",
				CreatedAt:    timePtr(time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)),
				UpdatedAt:    timePtr(time.Date(2024, 3, 2, 12, 0, 0, 0, time.UTC)),
				ThroughAnkra: true,
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "addons", "list")
	})

	if !strings.Contains(stdoutOutput, "nginx-ingress") {
		t.Errorf("expected output to contain 'nginx-ingress', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ingress-nginx") {
		t.Errorf("expected output to contain 'ingress-nginx', got: %s", stdoutOutput)
	}
}

// TestClusterAddonsListShowsSecurityUpdates pins the Security column and the
// detail section: the addon the platform judged affected names its advisory
// and the chart version that fixes it, a judged clean addon reads ok, and an
// addon the platform could not judge reads unknown rather than ok.
func TestClusterAddonsListShowsSecurityUpdates(t *testing.T) {
	writeSelectedClusterJSON(t)
	fixedVersion := "1.20.3"
	upgradeChartVersion := "v1.20.3"
	mock := &clusterAddonsListMock{
		addons: []client.ClusterAddonListItem{
			{
				Name: "cert-manager", ChartName: "cert-manager", ChartVersion: "1.20.0",
				RegistryURL: "https://charts.jetstack.io", Namespace: "cert-manager", ThroughAnkra: true,
				SecurityAdvisoryStatus: client.SecurityAdvisoryStatusChecked,
				SecurityAdvisories: []client.AddonSecurityAdvisory{{
					AdvisoryID:          "GHSA-8rvj-mm4h-c258",
					Severity:            "high",
					Summary:             "Direct ACME Challenge resources can bypass Issuer DNS01 solver policy",
					URL:                 "https://github.com/cert-manager/cert-manager/security/advisories/GHSA-8rvj-mm4h-c258",
					AffectedVersion:     "1.20.0",
					FixedVersion:        &fixedVersion,
					UpgradeChartVersion: &upgradeChartVersion,
				}},
				SecurityUpgradeChartVersion: &upgradeChartVersion,
			},
			{
				Name: "traefik", ChartName: "traefik", ChartVersion: "39.0.7",
				RegistryURL: "https://traefik.github.io/charts", Namespace: "traefik", ThroughAnkra: true,
				SecurityAdvisoryStatus: client.SecurityAdvisoryStatusChecked,
			},
			{
				Name: "kyverno", ChartName: "kyverno", ChartVersion: "3.8.2",
				RegistryURL: "https://kyverno.github.io/kyverno", Namespace: "kyverno", ThroughAnkra: true,
				SecurityAdvisoryStatus: client.SecurityAdvisoryStatusUnknown,
			},
		},
	}
	setMockClient(t, mock)

	listing := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "addons", "list")
	})
	for _, expected := range []string{"SECURITY", "update: GHSA-8rvj-mm4h-c258 (high) -> v1.20.3", " ok ", "unknown",
		"1 addon has a security update available"} {
		if !strings.Contains(listing, expected) {
			t.Errorf("listing is missing %q:\n%s", expected, listing)
		}
	}

	details := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "addons", "list", "cert-manager")
	})
	for _, expected := range []string{"Security update available:", "GHSA-8rvj-mm4h-c258 (high)", "Fixed in:  1.20.3",
		"ankra cluster addons upgrade cert-manager --chart-version v1.20.3 --cluster test-cluster"} {
		if !strings.Contains(details, expected) {
			t.Errorf("details are missing %q:\n%s", expected, details)
		}
	}
}

type clusterFlagOverrideMock struct {
	requestedClusterID string
}

func (m *clusterFlagOverrideMock) GetCluster(name string) (client.ClusterListItem, error) {
	if name == "other-cluster" {
		return client.ClusterListItem{ID: "other-cluster-id", Name: "other-cluster"}, nil
	}
	return client.ClusterListItem{}, errors.New("cluster not found")
}

func (m *clusterFlagOverrideMock) ListClusterAddonListing(clusterID string) (client.ClusterAddonListing, error) {
	m.requestedClusterID = clusterID
	return client.ClusterAddonListing{Addons: []client.ClusterAddonListItem{}}, nil
}

func TestClusterFlagOverridesSelectedCluster(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &clusterFlagOverrideMock{}
	setMockClient(t, mock)
	t.Cleanup(func() { _ = clusterCmd.PersistentFlags().Set(activeClusterFlagName, "") })

	_ = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "addons", "list", "--cluster", "other-cluster")
	})

	if mock.requestedClusterID != "other-cluster-id" {
		t.Errorf("expected --cluster to target other-cluster-id (overriding the selected cluster), got %q", mock.requestedClusterID)
	}
}

type clusterManifestsListMock struct {
	manifests []client.ClusterManifestListItem
}

func (m *clusterManifestsListMock) ListClusterManifests(clusterID string) ([]client.ClusterManifestListItem, error) {
	return m.manifests, nil
}

func TestClusterManifestsListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	yamlBody := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\n  namespace: default\n"
	mock := &clusterManifestsListMock{
		manifests: []client.ClusterManifestListItem{
			{
				Name:           "cm-manifest",
				ManifestBase64: base64.StdEncoding.EncodeToString([]byte(yamlBody)),
				State:          "up",
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "manifests", "list")
	})

	if !strings.Contains(stdoutOutput, "cm-manifest") {
		t.Errorf("expected output to contain 'cm-manifest', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ConfigMap") {
		t.Errorf("expected output to contain 'ConfigMap', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "default") {
		t.Errorf("expected output to contain 'default', got: %s", stdoutOutput)
	}
}

type clusterStacksListMock struct {
	stacks []client.ClusterStackListItem
}

func (m *clusterStacksListMock) ListClusterStacks(clusterID string) ([]client.ClusterStackListItem, error) {
	return m.stacks, nil
}

func TestClusterStacksListCommand(t *testing.T) {
	t.Setenv("COLUMNS", "120") // Keep the full name and description on one line each.
	writeSelectedClusterJSON(t)
	mock := &clusterStacksListMock{
		stacks: []client.ClusterStackListItem{
			{
				Name:        "production-stack",
				Description: "Main workloads",
				State:       "up",
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "stacks", "list")
	})

	if !strings.Contains(stdoutOutput, "production-stack") {
		t.Errorf("expected output to contain 'production-stack', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "Main workloads") {
		t.Errorf("expected output to contain 'Main workloads', got: %s", stdoutOutput)
	}
}

// TestClusterStacksListShowsApplicationMembers pins the detail view for a
// stack whose only member is an Ankra application. It used to render as
// "Manifests 0 / Addons 0" with no third line, which reads as an empty
// stack and has sent people looking for a stack that was never broken.
func TestClusterStacksListShowsApplicationMembers(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &clusterStacksListMock{
		stacks: []client.ClusterStackListItem{
			{
				Name:        "deploy-website",
				Description: "Website deployment",
				State:       "up",
				Applications: []client.StackApplication{
					{
						Name:                       "website",
						Namespace:                  "website",
						PlatformApplicationID:      "application-uuid-1",
						PlatformApplicationVersion: "v7",
						State:                      "up",
					},
				},
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "stacks", "list", "deploy-website")
	})

	if !strings.Contains(stdoutOutput, "Applications: 1") {
		t.Errorf("expected an application count in the detail view, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "website") {
		t.Errorf("expected the application name in the detail view, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "application-uuid-1:v7") {
		t.Errorf("expected the application reference in the detail view, got: %s", stdoutOutput)
	}
}

type clusterOperationsListMock struct {
	executions  []client.ExecutionSummary
	lastOptions client.ListExecutionsOptions
}

func (m *clusterOperationsListMock) ListExecutions(opts client.ListExecutionsOptions) (client.ExecutionListResponse, error) {
	m.lastOptions = opts
	return client.ExecutionListResponse{Result: m.executions}, nil
}

// TestClusterOperationsListIncludeInternalFlag pins that --include-internal
// reaches the client as IncludeInternalExecutions and that the default
// listing leaves it off, so the platform's internal maintenance executions
// stay hidden unless asked for.
func TestClusterOperationsListIncludeInternalFlag(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &clusterOperationsListMock{}
	setMockClient(t, mock)

	_ = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list")
	})
	if mock.lastOptions.IncludeInternalExecutions {
		t.Fatalf("default listing must not include internal executions, got options %+v", mock.lastOptions)
	}

	_ = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list", "--include-internal")
	})
	if !mock.lastOptions.IncludeInternalExecutions {
		t.Fatalf("--include-internal did not reach the client, got options %+v", mock.lastOptions)
	}
}

// TestClusterOperationsListIncludePipelineStepsFlag pins that
// --include-pipeline-steps reaches the client as IncludePipelineSteps and
// that the default listing leaves it off, so a CI cluster's operations list
// only the changes made to the cluster unless its pipeline steps are asked
// for.
func TestClusterOperationsListIncludePipelineStepsFlag(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &clusterOperationsListMock{}
	setMockClient(t, mock)

	_ = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list")
	})
	if mock.lastOptions.IncludePipelineSteps {
		t.Fatalf("default listing must not include pipeline steps, got options %+v", mock.lastOptions)
	}

	_ = captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list", "--include-pipeline-steps")
	})
	if !mock.lastOptions.IncludePipelineSteps {
		t.Fatalf("--include-pipeline-steps did not reach the client, got options %+v", mock.lastOptions)
	}
}

func TestClusterOperationsListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	createdAt := "2024-04-01T10:00:00Z"
	updatedAt := "2024-04-01T10:05:00Z"
	mock := &clusterOperationsListMock{
		executions: []client.ExecutionSummary{
			{
				ID:          "execution-uuid-1",
				Name:        "sync_cluster",
				DisplayName: "sync-cluster",
				Type:        "write",
				Status:      "success",
				StepSummary: client.StepSummary{Total: 1, Succeeded: 1},
				CreatedAt:   &createdAt,
				UpdatedAt:   &updatedAt,
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "operations", "list")
	})

	if !strings.Contains(stdoutOutput, "execution-uuid-1") {
		t.Errorf("expected output to contain 'execution-uuid-1', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "sync-cluster") {
		t.Errorf("expected output to contain 'sync-cluster', got: %s", stdoutOutput)
	}
}

type clusterAgentStatusMock struct {
	agent *client.AgentInfo
}

func (m *clusterAgentStatusMock) GetClusterAgent(clusterID string) (*client.AgentInfo, error) {
	return m.agent, nil
}

func TestClusterAgentStatusCommand(t *testing.T) {
	// The status word is wrapped in ANSI color codes whenever go-pretty
	// enables colors (its unix detection is unconditional and only NO_COLOR
	// turns it off), which would break the plain-text assertions below.
	// Colors stay disabled for the rest of the test binary on purpose: every
	// assertion in this package expects plain text.
	text.DisableColors()

	agentVersion := "2.5.1"
	staleCheckin := "2024-05-01T08:00:00Z"
	freshCheckin := time.Now().UTC().Add(-10 * time.Second).Format(time.RFC3339)
	online := true
	offline := false

	cases := []struct {
		name           string
		agent          *client.AgentInfo
		expectedStatus string
	}{
		{
			name: "platform_reports_online",
			agent: &client.AgentInfo{
				AgentVersion: &agentVersion,
				CreatedAt:    "2024-01-10T00:00:00Z",
				CheckedInAt:  &staleCheckin,
				IsOnline:     &online,
			},
			expectedStatus: "Status:     connected",
		},
		{
			name: "platform_reports_offline_despite_checkin",
			agent: &client.AgentInfo{
				AgentVersion: &agentVersion,
				CreatedAt:    "2024-01-10T00:00:00Z",
				CheckedInAt:  &freshCheckin,
				IsOnline:     &offline,
			},
			expectedStatus: "not connected (stale check-in)",
		},
		{
			name: "fallback_fresh_checkin_is_connected",
			agent: &client.AgentInfo{
				AgentVersion: &agentVersion,
				CreatedAt:    "2024-01-10T00:00:00Z",
				CheckedInAt:  &freshCheckin,
			},
			expectedStatus: "Status:     connected",
		},
		{
			name: "fallback_stale_checkin_is_not_connected",
			agent: &client.AgentInfo{
				AgentVersion: &agentVersion,
				CreatedAt:    "2024-01-10T00:00:00Z",
				CheckedInAt:  &staleCheckin,
			},
			expectedStatus: "not connected (stale check-in)",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			setMockClient(t, &clusterAgentStatusMock{agent: testCase.agent})

			stdoutOutput := stripANSICodes(captureStdout(t, func() {
				_, _ = executeCommand("cluster", "agent", "status")
			}))

			if !strings.Contains(stdoutOutput, "test-cluster") {
				t.Errorf("expected output to contain 'test-cluster', got: %s", stdoutOutput)
			}
			if !strings.Contains(stdoutOutput, "2.5.1") {
				t.Errorf("expected output to contain '2.5.1', got: %s", stdoutOutput)
			}
			if !strings.Contains(stdoutOutput, testCase.expectedStatus) {
				t.Errorf("expected output to contain %q, got: %s", testCase.expectedStatus, stdoutOutput)
			}
		})
	}
}

type helmRegistriesListMock struct {
	registries []client.HelmRegistryListItem
	lastOpts   *client.ListHelmRegistriesOptions
}

func (m *helmRegistriesListMock) ListHelmRegistries(opts *client.ListHelmRegistriesOptions) (*client.ListHelmRegistriesResponse, error) {
	m.lastOpts = opts
	return &client.ListHelmRegistriesResponse{
		Result: m.registries,
		Pagination: client.Pagination{
			TotalCount: len(m.registries),
			TotalPages: 1,
			Page:       1,
			PageSize:   20,
		},
	}, nil
}

type helmRegistryCredentialsListMock struct {
	credentials []client.HelmCredentialListItem
}

func (m *helmRegistryCredentialsListMock) ListHelmRegistryCredentials() (*client.ListHelmCredentialsResponse, error) {
	return &client.ListHelmCredentialsResponse{
		Credentials: m.credentials,
		TotalCount:  len(m.credentials),
	}, nil
}

func TestHelmRegistriesListCommand(t *testing.T) {
	created1 := "2024-01-01T00:00:00Z"
	created2 := "2024-02-01T00:00:00Z"
	mock := &helmRegistriesListMock{
		registries: []client.HelmRegistryListItem{
			{
				Name:       "oci-production",
				URL:        "oci://registry.example.com/charts",
				CreatedAt:  &created1,
				ChartCount: 5,
			},
			{
				Name:       "github-charts",
				URL:        "https://github.com/org/charts",
				CreatedAt:  &created2,
				ChartCount: 10,
				IsGlobal:   true,
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("helm", "registries", "list")
	})

	if !strings.Contains(stdoutOutput, "oci-production") {
		t.Errorf("expected output to contain 'oci-production', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "github-charts") {
		t.Errorf("expected output to contain 'github-charts', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "Page 1 of 1 (total 2)") {
		t.Errorf("expected pagination footer, got: %s", stdoutOutput)
	}
}

func TestHelmRegistriesListEmptyCommand(t *testing.T) {
	mock := &helmRegistriesListMock{
		registries: []client.HelmRegistryListItem{},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("helm", "registries", "list")
	})

	if !strings.Contains(stdoutOutput, "No Helm registries found.") {
		t.Errorf("expected 'No Helm registries found.' message, got: %s", stdoutOutput)
	}
}

func TestHelmRegistriesListFlagsForwarded(t *testing.T) {
	mock := &helmRegistriesListMock{
		registries: []client.HelmRegistryListItem{},
	}
	setMockClient(t, mock)
	// rootCmd is shared across tests, so restore flag defaults to avoid
	// leaking values into later "helm registries list" invocations.
	t.Cleanup(func() {
		flags := helmRegistriesListCmd.Flags()
		_ = flags.Set("page", "1")
		_ = flags.Set("page-size", "20")
		_ = flags.Set("search", "")
		_ = flags.Set("sort-by", "")
		_ = flags.Set("sort-order", "")
	})

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("helm", "registries", "list",
			"--page", "3", "--page-size", "50", "--search", "bitnami",
			"--sort-by", "chart_count", "--sort-order", "desc")
	})

	if mock.lastOpts == nil {
		t.Fatal("expected ListHelmRegistries to receive options")
	}
	if mock.lastOpts.Page != 3 || mock.lastOpts.PageSize != 50 ||
		mock.lastOpts.Search != "bitnami" ||
		mock.lastOpts.SortBy != "chart_count" || mock.lastOpts.SortOrder != "desc" {
		t.Errorf("unexpected options forwarded: %+v", mock.lastOpts)
	}
	if !strings.Contains(stdoutOutput, "No Helm registries found matching 'bitnami'.") {
		t.Errorf("expected search-aware empty message, got: %s", stdoutOutput)
	}
}

func TestHelmCredentialsListCommand(t *testing.T) {
	mock := &helmRegistryCredentialsListMock{
		credentials: []client.HelmCredentialListItem{
			{
				Name:      "registry-pull-secret",
				CreatedAt: "2024-01-15T00:00:00Z",
			},
			{
				Name:      "github-helm-token",
				CreatedAt: "2024-03-01T00:00:00Z",
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("helm", "credentials", "list")
	})

	if !strings.Contains(stdoutOutput, "registry-pull-secret") {
		t.Errorf("expected output to contain 'registry-pull-secret', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "github-helm-token") {
		t.Errorf("expected output to contain 'github-helm-token', got: %s", stdoutOutput)
	}
}

type chartsListMock struct {
	charts []client.ChartItem
}

func (m *chartsListMock) ListCharts(page, pageSize int, onlySubscribed bool) (*client.ListChartsResponse, error) {
	return &client.ListChartsResponse{
		Charts: m.charts,
		Pagination: client.Pagination{
			TotalCount: len(m.charts),
			Page:       1,
			PageSize:   pageSize,
			TotalPages: 1,
		},
	}, nil
}

type chartsSearchMock struct {
	charts []client.ChartItem
}

func (m *chartsSearchMock) SearchCharts(query string) ([]client.ChartItem, error) {
	return m.charts, nil
}

type tokensListMock struct {
	tokens []client.APIToken
}

func (m *tokensListMock) ListAPITokens() ([]client.APIToken, error) {
	return m.tokens, nil
}

type orgSwitchMock struct {
}

func (m *orgSwitchMock) ListOrganisations() ([]client.OrganisationSummary, error) {
	orgName := "Switchable Org"
	orgSlug := "switchable-org"
	return []client.OrganisationSummary{
		{
			OrganisationID: "org-switch-target",
			Name:           &orgName,
			Slug:           &orgSlug,
		},
	}, nil
}

func (m *orgSwitchMock) SwitchOrganisation(orgID string) (*client.SwitchOrganisationResponse, error) {
	return &client.SwitchOrganisationResponse{Success: true, Message: "Switched."}, nil
}

type orgCreateOnlyMock struct {
}

func (m *orgCreateOnlyMock) CreateOrganisation(name string, country *string) (*client.CreateOrganisationResponse, error) {
	return &client.CreateOrganisationResponse{
		OrganisationID: "new-org-created-id",
		Message:        "Organisation created.",
	}, nil
}

type credentialGetMock struct {
	detail      *client.CredentialDetail
	list        []client.Credential
	requestedID string
}

func (m *credentialGetMock) GetCredential(credentialID string) (*client.CredentialDetail, error) {
	m.requestedID = credentialID
	return m.detail, nil
}

func (m *credentialGetMock) ListCredentials(provider *string) ([]client.Credential, error) {
	return m.list, nil
}

func TestChartsListCommand(t *testing.T) {
	mock := &chartsListMock{
		charts: []client.ChartItem{
			{Name: "nginx-chart", Version: "1.0.0", RepositoryName: "repo-a", Description: "Nginx"},
			{Name: "redis-chart", Version: "2.1.0", RepositoryName: "repo-b", Description: "Redis"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("charts", "list")
	})

	if !strings.Contains(stdoutOutput, "nginx-chart") {
		t.Errorf("expected output to contain 'nginx-chart', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "redis-chart") {
		t.Errorf("expected output to contain 'redis-chart', got: %s", stdoutOutput)
	}
}

func TestChartsSearchCommand(t *testing.T) {
	mock := &chartsSearchMock{
		charts: []client.ChartItem{
			{Name: "prometheus-stack", Version: "45.0.0", RepositoryName: "prom", Description: "Prometheus"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("charts", "search", "prom")
	})

	if !strings.Contains(stdoutOutput, "prometheus-stack") {
		t.Errorf("expected output to contain 'prometheus-stack', got: %s", stdoutOutput)
	}
}

func TestTokensListCommand(t *testing.T) {
	mock := &tokensListMock{
		tokens: []client.APIToken{
			{ID: "token-id-1", Name: "ci-token", CreatedAt: "2024-06-01T12:00:00Z", ExpiresAt: "2025-06-01T12:00:00Z", Revoked: false},
			{ID: "token-id-2", Name: "local-dev", CreatedAt: "2024-07-01T12:00:00Z", ExpiresAt: "2025-07-01T12:00:00Z", Revoked: false},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("tokens", "list")
	})

	if !strings.Contains(stdoutOutput, "ci-token") {
		t.Errorf("expected output to contain 'ci-token', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "local-dev") {
		t.Errorf("expected output to contain 'local-dev', got: %s", stdoutOutput)
	}
}

func TestTokensListEmptyCommand(t *testing.T) {
	mock := &tokensListMock{tokens: []client.APIToken{}}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("tokens", "list")
	})

	if !strings.Contains(stdoutOutput, "No API tokens found") {
		t.Errorf("expected 'No API tokens found' message, got: %s", stdoutOutput)
	}
}

func TestOrgSwitchCommand(t *testing.T) {
	// The switch persists ~/.ankra/organisation.json; keep it out of the real home.
	t.Setenv("HOME", t.TempDir())
	mock := &orgSwitchMock{}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("org", "switch", "org-switch-target")
	})

	if !strings.Contains(stdoutOutput, "Switched to organisation") {
		t.Errorf("expected success message for org switch, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "Switchable Org") {
		t.Errorf("expected organisation name in output, got: %s", stdoutOutput)
	}
}

func TestOrgSwitchBySlugCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mock := &orgSwitchMock{}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("org", "switch", "switchable-org")
	})

	if !strings.Contains(stdoutOutput, "Switched to organisation") {
		t.Errorf("expected success message for org switch by slug, got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "org-switch-target") {
		t.Errorf("expected resolved organisation ID in output, got: %s", stdoutOutput)
	}
}

func TestOrgCreateCommand(t *testing.T) {
	mock := &orgCreateOnlyMock{}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("org", "create", "Fresh Org")
	})

	if !strings.Contains(stdoutOutput, "new-org-created-id") {
		t.Errorf("expected organisation ID in output, got: %s", stdoutOutput)
	}
}

func TestCredentialsGetCommand(t *testing.T) {
	const credentialUUID = "0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f"
	mock := &credentialGetMock{
		detail: &client.CredentialDetail{
			ID:             credentialUUID,
			Name:           "github-app-cred",
			Provider:       "github",
			CreatedAt:      "2024-03-15T10:00:00Z",
			OrganisationID: "org-1",
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "get", credentialUUID)
	})

	if !strings.Contains(stdoutOutput, "github-app-cred") {
		t.Errorf("expected credential name in output, got: %s", stdoutOutput)
	}
	if mock.requestedID != credentialUUID {
		t.Errorf("expected a UUID arg to be passed through unchanged, got %q", mock.requestedID)
	}
}

func TestCredentialsGetByNameResolvesToID(t *testing.T) {
	const credentialUUID = "0b7c4d0c-5f6a-4b8c-9d0e-1f2a3b4c5d6f"
	mock := &credentialGetMock{
		detail: &client.CredentialDetail{
			ID:             credentialUUID,
			Name:           "mash",
			Provider:       "hetzner",
			CreatedAt:      "2024-03-15T10:00:00Z",
			OrganisationID: "org-1",
		},
		list: []client.Credential{
			{ID: credentialUUID, Name: "mash", Provider: "hetzner"},
			{ID: "99999999-2222-4333-8444-555555555555", Name: "other", Provider: "ovh"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "get", "mash")
	})

	if !strings.Contains(stdoutOutput, "mash") {
		t.Errorf("expected credential name in output, got: %s", stdoutOutput)
	}
	if mock.requestedID != credentialUUID {
		t.Errorf("expected name 'mash' to resolve to %q, got %q", credentialUUID, mock.requestedID)
	}
}

type hetznerCredentialsListMock struct {
	creds []client.HetznerCredentialListItem
}

func (m *hetznerCredentialsListMock) ListHetznerCredentials() ([]client.HetznerCredentialListItem, error) {
	return m.creds, nil
}

func TestHetznerCredentialsListCommand(t *testing.T) {
	mock := &hetznerCredentialsListMock{
		creds: []client.HetznerCredentialListItem{
			{ID: "hz-cred-1", Name: "hetzner-prod-api", Available: true, CreatedAt: "2024-01-10T00:00:00Z"},
			{ID: "hz-cred-2", Name: "hetzner-staging-api", Available: true, CreatedAt: "2024-02-10T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "hetzner", "list")
	})

	if !strings.Contains(stdoutOutput, "hetzner-prod-api") {
		t.Errorf("expected output to contain 'hetzner-prod-api', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "hetzner-staging-api") {
		t.Errorf("expected output to contain 'hetzner-staging-api', got: %s", stdoutOutput)
	}
}

type sshKeyCredentialsListMock struct {
	creds []client.HetznerCredentialListItem
}

func (m *sshKeyCredentialsListMock) ListSSHKeyCredentials() ([]client.HetznerCredentialListItem, error) {
	return m.creds, nil
}

func TestHetznerSSHKeyListCommand(t *testing.T) {
	mock := &sshKeyCredentialsListMock{
		creds: []client.HetznerCredentialListItem{
			{ID: "ssh-1", Name: "deploy-key-main", Available: true, CreatedAt: "2024-03-01T00:00:00Z"},
			{ID: "ssh-2", Name: "ci-runner-key", Available: true, CreatedAt: "2024-03-15T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "hetzner", "ssh-key", "list")
	})

	if !strings.Contains(stdoutOutput, "deploy-key-main") {
		t.Errorf("expected output to contain 'deploy-key-main', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ci-runner-key") {
		t.Errorf("expected output to contain 'ci-runner-key', got: %s", stdoutOutput)
	}
}

type ovhCredentialsListMock struct {
	creds []client.OvhCredentialListItem
}

func (m *ovhCredentialsListMock) ListOvhCredentials() ([]client.OvhCredentialListItem, error) {
	return m.creds, nil
}

func TestOvhCredentialsListCommand(t *testing.T) {
	mock := &ovhCredentialsListMock{
		creds: []client.OvhCredentialListItem{
			{ID: "ovh-cred-1", Name: "ovh-eu-west", Available: true, CreatedAt: "2024-04-01T00:00:00Z"},
			{ID: "ovh-cred-2", Name: "ovh-ca-central", Available: true, CreatedAt: "2024-05-01T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "ovh", "list")
	})

	if !strings.Contains(stdoutOutput, "ovh-eu-west") {
		t.Errorf("expected output to contain 'ovh-eu-west', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ovh-ca-central") {
		t.Errorf("expected output to contain 'ovh-ca-central', got: %s", stdoutOutput)
	}
}

type upcloudCredentialsListMock struct {
	creds []client.UpcloudCredentialListItem
}

func (m *upcloudCredentialsListMock) ListUpcloudCredentials() ([]client.UpcloudCredentialListItem, error) {
	return m.creds, nil
}

func TestUpcloudCredentialsListCommand(t *testing.T) {
	mock := &upcloudCredentialsListMock{
		creds: []client.UpcloudCredentialListItem{
			{ID: "uc-cred-1", Name: "upcloud-helsinki", Available: true, CreatedAt: "2024-06-01T00:00:00Z"},
			{ID: "uc-cred-2", Name: "upcloud-london", Available: true, CreatedAt: "2024-06-15T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "upcloud", "list")
	})

	if !strings.Contains(stdoutOutput, "upcloud-helsinki") {
		t.Errorf("expected output to contain 'upcloud-helsinki', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "upcloud-london") {
		t.Errorf("expected output to contain 'upcloud-london', got: %s", stdoutOutput)
	}
}

type proxmoxCredentialsListMock struct {
	creds []client.ProxmoxCredentialListItem
}

func (m *proxmoxCredentialsListMock) ListProxmoxCredentials() ([]client.ProxmoxCredentialListItem, error) {
	return m.creds, nil
}

func TestProxmoxCredentialsListCommand(t *testing.T) {
	mock := &proxmoxCredentialsListMock{
		creds: []client.ProxmoxCredentialListItem{
			{ID: "pve-cred-1", Name: "proxmox-lab", Available: true, CreatedAt: "2026-06-01T00:00:00Z"},
			{ID: "pve-cred-2", Name: "proxmox-dc", Available: true, CreatedAt: "2026-06-15T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "proxmox", "list")
	})

	if !strings.Contains(stdoutOutput, "proxmox-lab") {
		t.Errorf("expected output to contain 'proxmox-lab', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "proxmox-dc") {
		t.Errorf("expected output to contain 'proxmox-dc', got: %s", stdoutOutput)
	}
}

type morpheusCredentialsListMock struct {
	creds []client.MorpheusCredentialListItem
}

func (m *morpheusCredentialsListMock) ListMorpheusCredentials() ([]client.MorpheusCredentialListItem, error) {
	return m.creds, nil
}

func TestMorpheusCredentialsListCommand(t *testing.T) {
	mock := &morpheusCredentialsListMock{
		creds: []client.MorpheusCredentialListItem{
			{ID: "morpheus-cred-1", Name: "morpheus-prod", Available: true, CreatedAt: "2026-06-01T00:00:00Z"},
			{ID: "morpheus-cred-2", Name: "morpheus-dev", Available: true, CreatedAt: "2026-06-15T00:00:00Z"},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("credentials", "morpheus", "list")
	})

	if !strings.Contains(stdoutOutput, "morpheus-prod") {
		t.Errorf("expected output to contain 'morpheus-prod', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "morpheus-dev") {
		t.Errorf("expected output to contain 'morpheus-dev', got: %s", stdoutOutput)
	}
}

type hetznerNodeGroupsListMock struct {
	result *client.NodeGroupListResult
}

func (m *hetznerNodeGroupsListMock) ListHetznerNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return m.result, nil
}

func TestClusterHetznerNodeGroupListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &hetznerNodeGroupsListMock{
		result: &client.NodeGroupListResult{
			NodeGroups: []client.NodeGroupInfo{
				{Name: "workers", InstanceType: "cx33", Count: 2, Labels: map[string]string{"role": "worker"}},
				{Name: "extra-pool", InstanceType: "cx43", Count: 1},
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "hetzner", "node-group", "list", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "workers") {
		t.Errorf("expected output to contain 'workers', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "extra-pool") {
		t.Errorf("expected output to contain 'extra-pool', got: %s", stdoutOutput)
	}
}

type ovhNodeGroupsListMock struct {
	result *client.NodeGroupListResult
}

func (m *ovhNodeGroupsListMock) ListOvhNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return m.result, nil
}

func TestClusterOvhNodeGroupListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &ovhNodeGroupsListMock{
		result: &client.NodeGroupListResult{
			NodeGroups: []client.NodeGroupInfo{
				{Name: "ovh-default", InstanceType: "b2-7", Count: 3},
				{Name: "ovh-gpu", InstanceType: "r2-15", Count: 1},
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "ovh", "node-group", "list", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "ovh-default") {
		t.Errorf("expected output to contain 'ovh-default', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "ovh-gpu") {
		t.Errorf("expected output to contain 'ovh-gpu', got: %s", stdoutOutput)
	}
}

type upcloudNodeGroupsListMock struct {
	result *client.NodeGroupListResult
}

func (m *upcloudNodeGroupsListMock) ListUpcloudNodeGroups(clusterID string) (*client.NodeGroupListResult, error) {
	return m.result, nil
}

func TestClusterUpcloudNodeGroupListCommand(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := &upcloudNodeGroupsListMock{
		result: &client.NodeGroupListResult{
			NodeGroups: []client.NodeGroupInfo{
				{Name: "uc-workers", InstanceType: "2xCPU-4GB", Count: 4},
				{Name: "uc-memory", InstanceType: "4xCPU-8GB", Count: 2},
			},
		},
	}
	setMockClient(t, mock)

	stdoutOutput := captureStdout(t, func() {
		_, _ = executeCommand("cluster", "upcloud", "node-group", "list", testClusterID)
	})

	if !strings.Contains(stdoutOutput, "uc-workers") {
		t.Errorf("expected output to contain 'uc-workers', got: %s", stdoutOutput)
	}
	if !strings.Contains(stdoutOutput, "uc-memory") {
		t.Errorf("expected output to contain 'uc-memory', got: %s", stdoutOutput)
	}
}

func (m baseMock) UpdateHetznerNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateHetznerNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateUpcloudNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateDigitaloceanNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateProxmoxNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusNodeGroupLabels(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) UpdateMorpheusNodeGroupTaints(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error) {
	return nil, false, errors.New("not implemented")
}

func (m baseMock) GetApplicationRegistryRobot(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateRegistryRobot(requestContext context.Context, robotRequest client.CreateRegistryRobotRequest) (*client.RegistryRobotWithSecret, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListRegistryRobots(requestContext context.Context) (*client.RegistryRobotList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetRegistryRobot(requestContext context.Context, robotName string) (*client.RegistryRobot, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RotateRegistryRobotSecret(requestContext context.Context, robotName string) (*client.RegistryRobotWithSecret, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateRegistryRobotProjects(requestContext context.Context, robotName string, updateRequest client.UpdateRegistryRobotProjectsRequest) (*client.RegistryRobotProjectsUpdated, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteRegistryRobot(requestContext context.Context, robotName string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListRegistryProjects(requestContext context.Context) (*client.RegistryProjectList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListIntegratedRegistryProjects(requestContext context.Context, registryName string,
	adminCredentialName string) (*client.RegistryProjectList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateRegistryProject(requestContext context.Context, projectName string, isPublic bool) (*client.RegistryProject, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetRegistryProjectVisibility(requestContext context.Context, projectName string, isPublic bool) (*client.RegistryProject, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteRegistryProject(requestContext context.Context, projectName string) error {
	return errors.New("not implemented")
}

func (m baseMock) GetRegistryStorage(requestContext context.Context) (*client.RegistryStorage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListRegistryStorageRepositories(requestContext context.Context) (*client.RegistryStorageRepositories, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListRegistryImages(requestContext context.Context, query client.RegistryImagesQuery) (*client.RegistryImagePage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetRegistryRetention(requestContext context.Context) (*client.RegistryRetention, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateRegistryRetention(requestContext context.Context, update client.RegistryRetentionUpdate) (*client.RegistryRetentionUpdateResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RunRegistryRetention(requestContext context.Context) (*client.RegistryRetentionRun, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetRegistryRetentionRun(requestContext context.Context) (*client.RegistryRetentionRunOutcomes, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetRegistryStorageAddon(requestContext context.Context) (*client.RegistryStorageAddon, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateRegistryStorageAddon(requestContext context.Context, blocks int, expectedVersion string) (*client.RegistryStorageAddonUpdateResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EnsureApplicationRegistryRobot(requestContext context.Context, applicationID string, robotRequest client.EnsureApplicationRegistryRobotRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeApplicationRegistryRobot(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetApplicationRepositoryCredential(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationRepositoryCredential(requestContext context.Context, applicationID string, credentialRequest client.SetApplicationRepositoryCredentialRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) MoveApplicationRepository(requestContext context.Context, applicationID string, moveRequest client.MoveApplicationRepositoryRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RenameApplicationImage(requestContext context.Context, applicationID string, renameRequest client.RenameApplicationImageRequest) (*client.ApplicationImageRenameAnswer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetApplicationTrackedBranch(requestContext context.Context, applicationID string, branchRequest client.SetApplicationTrackedBranchRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTickets(filter client.TicketListFilter) (*client.TicketListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetTicket(ticketID string) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTicketEvents(ticketID string, limit int) (*client.TicketEventListResponse, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CommentOnTicket(ticketID string, body string) (*client.TicketEvent, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) TransitionTicket(ticketID string, status string, note string) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DecideTicket(ticketID string, decision client.TicketDecision) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTicketProjectChannels() (*client.TicketProjectChannelsList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetTicketProjectChannels(string, client.SetTicketProjectChannelsRequest) (*client.SetTicketProjectChannelsResult, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveTicketProjectChannels(string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListTicketLinks(ticketID string) (*client.TicketLinkList, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AddTicketLink(ticketID string, link client.TicketLinkRequest) (*client.TicketLink, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RemoveTicketLink(holderTicketID string, linkID string) error {
	return errors.New("not implemented")
}

func (m baseMock) NestTicket(ticketID string, request client.TicketNestRequest) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DetachTicket(ticketID string, reason string) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CloseTicket(ticketID string, request client.TicketCloseRequest) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartTicketCodingAgent(ticketID string, request client.TicketCodingAgentRequest) (*client.TicketCodingAgentStart, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateTicket(request client.TicketCreateRequest) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSubTicket(parentTicketID string, request client.TicketCreateRequest) (*client.Ticket, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetBoardIdentity() (*client.BoardIdentity, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProvisionBoardIdentity(roleSlug string) (*client.BoardIdentity, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeBoardIdentity() (*client.BoardIdentity, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAIPauseState() (*client.AIPauseState, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAIPause(paused bool, reason string) (*client.AIPauseOutcome, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAIAutonomyState() (*client.AIAutonomyState, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAIAutonomyPause(paused bool, reason string) (*client.AIAutonomyOutcome, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAIRemediationPolicy() (*client.AIRemediationPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetAIRemediationSlackWebhook(slackWebhookID *string, reason string) (*client.AIRemediationPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIMemories(limit int) ([]client.AIMemory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ClearAIMemories() (int, error) {
	return 0, errors.New("not implemented")
}

func (m baseMock) ListAITasks(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAITask(ctx context.Context, taskID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateAITask(ctx context.Context, definition map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateAITask(ctx context.Context, taskID string, changes map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteAITask(ctx context.Context, taskID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ControlAITask(ctx context.Context, taskID string, action string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ReapplyAITaskTemplate(ctx context.Context, taskID string, force bool) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAITaskRuns(ctx context.Context, taskID string, limit int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAITaskTemplates(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) HireAITaskTemplate(ctx context.Context, templateID string, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIConditions(ctx context.Context, chronicOnly bool, limit int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetAICondition(ctx context.Context, conditionID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIPlaybooks(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AdoptAIPlaybook(ctx context.Context, playbookID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RetireAIPlaybook(ctx context.Context, playbookID string, reason string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListAIEngineeringHandoffs(ctx context.Context, status string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) AcknowledgeAIEngineeringHandoff(ctx context.Context, handoffID string, trackerReference string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (baseMock) ListAzureCredentials() ([]client.AzureCredentialListItem, error) {
	return nil, nil
}

func (baseMock) CreateAzureCredential(client.CreateAzureCredentialRequest) (*client.CreateAzureCredentialResponse, error) {
	return &client.CreateAzureCredentialResponse{Success: true}, nil
}

func (m baseMock) ListDebugPodImages(clusterID string) (*client.DebugPodImagesResponse, error) {
	return &client.DebugPodImagesResponse{}, nil
}

func (m baseMock) CreateDebugPod(clusterID string, request client.CreateDebugPodRequest) (*client.DebugPodResponse, error) {
	return &client.DebugPodResponse{}, nil
}

func (m baseMock) ListDebugPods(clusterID string, namespace string) (*client.ListDebugPodsResponse, error) {
	return &client.ListDebugPodsResponse{}, nil
}

func (m baseMock) DeleteDebugPod(clusterID string, namespace string, podName string) (*client.DeleteDebugPodResponse, error) {
	return &client.DeleteDebugPodResponse{Status: "success"}, nil
}

func (m baseMock) GetTerminalSession(sessionID string) (*client.TerminalSession, error) {
	return &client.TerminalSession{}, nil
}

func (m baseMock) GetTerminalTranscript(sessionID string, afterSequence int, limit int) (*client.TerminalTranscriptPage, error) {
	return &client.TerminalTranscriptPage{}, nil
}

func (m baseMock) OpenPodTerminal(ctx context.Context, clusterID string, request client.PodTerminalRequest) (client.PodTerminal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetFleetCloudCost() (*client.FleetCloudCost, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetFleetCostTrend(days int) (*client.FleetCostTrend, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetNamespaceCostHistory(clusterID string, days int, granularity string) (*client.NamespaceCostHistory, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetObjectCost(kind string, pathSegments ...string) (*client.ObjectCostProjection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCostEvents(days int) (*client.CostEvents, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCostReconciliation(month string) (*client.CostReconciliation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCloudSavings() (*client.CloudSavings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCloudLedger() (*client.CloudLedger, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCloudWaste() (*client.CloudWaste, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCloudWasteCredentialErrors() ([]client.CloudWasteCredentialError, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCostAutopilot() (*client.CostAutopilotPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateCostAutopilot(update client.CostAutopilotPolicyUpdate) (*client.CostAutopilotPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetCostAutopilotOverride(clusterID string, request client.CostAutopilotOverrideRequest) (*client.CostAutopilotCluster, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ClearCostAutopilotOverride(clusterID string) (*client.CostAutopilotCluster, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterCost(clusterID string) (*client.ClusterCost, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetCostSettings() (*client.CostSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateCostSettings(settings client.CostSettings) (*client.CostSettings, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCostBudgets() (*client.CostBudgets, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateCostBudget(write client.CostBudgetWrite) (*client.CostBudget, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateCostBudget(budgetID string, write client.CostBudgetWrite) (*client.CostBudget, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteCostBudget(budgetID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ListServicePackages(context.Context, client.ServicePageOptions) (*client.ServicePackagePage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServicePackage(context.Context, string) (*client.ServicePackageDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceProfilePin(context.Context, string, string) (*client.ServiceProfilePin, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDemoConnectionProposal(ctx context.Context, profileID string, workspaceID string) (*client.StackProfileDemoConnectionProposal, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ProbeStackProfileDemoConnection(ctx context.Context, profileID string, workspaceID string, connection client.ServicePackageConnection) (*client.StackProfileDemoConnectionProbe, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDemoConnectionProbe(ctx context.Context, profileID string, workspaceID string, probeID string) (*client.StackProfileDemoConnectionProbe, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetStackProfileDemoCollisionCheck(ctx context.Context, profileID string, workspaceID string) (*client.StackProfileDemoCollisionCheck, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PublishServicePackage(context.Context, json.RawMessage) (*client.ServicePackageDetail, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceClusterPolicy(context.Context, string) (*client.ServiceClusterPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetServiceClusterPolicy(context.Context, string, client.ServiceClusterPolicyRequest) (*client.ServiceClusterPolicy, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceConsumers(context.Context, string, client.ServicePageOptions) (*client.ServiceConsumerPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceConsumer(context.Context, string) (*client.ServiceConsumer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) BindServiceConsumer(context.Context, client.ServiceConsumerRequest) (*client.ServiceConsumer, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UnbindServiceConsumer(context.Context, string, int64) error {
	return errors.New("not implemented")
}

func (m baseMock) PrepareServiceReview(context.Context, client.ServiceReviewRequest) (*client.ServiceReview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceReviews(context.Context, client.ServicePageOptions) (*client.ServiceReviewPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceReview(context.Context, string) (*client.ServiceReviewSummary, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceReview(context.Context, string, string) (*client.ServiceReview, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceInstances(context.Context, client.ServiceInstanceListOptions) (*client.ServiceInstancePage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetOrganisationUsage(context.Context, client.UsageOptions) (*client.UsageReport, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceInstance(context.Context, string) (*client.ServiceInstance, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConnectServiceConsumer(context.Context, string, client.ServiceInstanceConsumerRequest) (*client.ServiceInstance, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PrepareServiceRetirement(context.Context, string, client.ServiceRetirementRequest) (*client.ServiceRetirement, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListServiceRetirements(context.Context, string, client.ServiceRetirementListOptions) (*client.ServiceRetirementPage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceRetirement(context.Context, string, string) (*client.ServiceRetirement, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceRetirement(context.Context, string, string, string) (*client.ServiceRetirement, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PrepareServiceDisconnection(context.Context, string, client.ServiceDisconnectionRequest) (*client.ServiceDisconnection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceDisconnection(context.Context, string, string, string) (*client.ServiceDisconnection, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PrepareServiceOwnerCredentialRotation(context.Context, string, client.ServiceOwnerCredentialRotationRequest) (*client.ServiceOwnerCredentialRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceOwnerCredentialRotation(context.Context, string, string, string) (*client.ServiceOwnerCredentialRotation, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PrepareServiceReconfiguration(context.Context, string, client.ServiceReconfigurationRequest) (*client.ServiceReconfiguration, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceReconfiguration(context.Context, string, string, string) (*client.ServiceReconfiguration, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PrepareServiceUpgrade(context.Context, string, client.ServiceUpgradeRequest) (*client.ServiceUpgrade, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ConfirmServiceUpgrade(context.Context, string, string, string) (*client.ServiceUpgrade, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServicePostgreSQLParameters(context.Context, string) (*client.ServicePostgreSQLParameters, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetServiceSettings(context.Context, string) (*client.ServiceSettings, error) {
	return nil, errors.New("not implemented")
}

// TestClusterAgentStatusSecurityUpgradeNote pins the security-upgrade note: it
// shows only when the platform says the upgrade is required. An agent already
// on the scoped grant, and an answer the platform could not decide (nil), show
// nothing - nil is not "no upgrade needed", but it is not "required" either.
func TestClusterAgentStatusSecurityUpgradeNote(t *testing.T) {
	text.DisableColors()

	agentVersion := "2.1.1190"
	online := true
	required := true
	notRequired := false

	cases := []struct {
		name       string
		required   *bool
		expectNote bool
	}{
		{name: "required", required: &required, expectNote: true},
		{name: "not_required", required: &notRequired, expectNote: false},
		{name: "undecided", required: nil, expectNote: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			setMockClient(t, &clusterAgentStatusMock{agent: &client.AgentInfo{
				AgentVersion:            &agentVersion,
				CreatedAt:               "2024-01-10T00:00:00Z",
				IsOnline:                &online,
				SecurityUpgradeRequired: testCase.required,
			}})

			stdoutOutput := stripANSICodes(captureStdout(t, func() {
				_, _ = executeCommand("cluster", "agent", "status")
			}))

			hasNote := strings.Contains(stdoutOutput, "Security upgrade: required")
			if hasNote != testCase.expectNote {
				t.Errorf("security upgrade note shown = %v, want %v; output: %s", hasNote, testCase.expectNote, stdoutOutput)
			}
			if testCase.expectNote && !strings.Contains(stdoutOutput, "ankra cluster agent upgrade") {
				t.Errorf("expected the upgrade command beside the note, got: %s", stdoutOutput)
			}
		})
	}
}

// The security note prints the upgrade command once: not when the upgrade
// block below it already does, and not while an upgrade is running.
func TestClusterAgentStatusSecurityNoteNeverRepeatsTheUpgradeCommand(t *testing.T) {
	text.DisableColors()
	agentVersion := "2.1.1190"
	latest := "2.1.1229"
	online := true
	required := true
	cases := []struct {
		name             string
		upgradeAvailable bool
		upgrading        bool
		wantCommands     int
		wantRunning      bool
	}{
		{name: "upgrade_available", upgradeAvailable: true, wantCommands: 1},
		{name: "no_upgrade_listed", upgradeAvailable: false, wantCommands: 1},
		{name: "upgrading", upgradeAvailable: false, upgrading: true, wantCommands: 0, wantRunning: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			setMockClient(t, &clusterAgentStatusMock{agent: &client.AgentInfo{
				AgentVersion: &agentVersion, LatestAgentVersion: &latest, CreatedAt: "2024-01-10T00:00:00Z",
				IsOnline: &online, SecurityUpgradeRequired: &required,
				UpgradeAvailable: testCase.upgradeAvailable, Upgrading: testCase.upgrading,
			}})
			stdoutOutput := stripANSICodes(captureStdout(t, func() {
				_, _ = executeCommand("cluster", "agent", "status")
			}))
			if count := strings.Count(stdoutOutput, "ankra cluster agent upgrade"); count != testCase.wantCommands {
				t.Errorf("upgrade command printed %d times, want %d:\n%s", count, testCase.wantCommands, stdoutOutput)
			}
			if testCase.wantRunning != strings.Contains(stdoutOutput, "An upgrade is running now.") {
				t.Errorf("running note = %v, want %v:\n%s", !testCase.wantRunning, testCase.wantRunning, stdoutOutput)
			}
		})
	}
}

func (m baseMock) GetProfileSummary(context.Context, string, int) (json.RawMessage, error) {
	return nil, nil
}
func (m baseMock) GetProfileSummaryEvidence(context.Context, string, int, string) (json.RawMessage, error) {
	return nil, nil
}
func (m baseMock) GetProfileSummaryGeneration(context.Context, string) (json.RawMessage, error) {
	return nil, nil
}
func (m baseMock) EditProfileSummaryCandidate(context.Context, string, client.ProfileSummaryCandidateRequest) (json.RawMessage, error) {
	return nil, nil
}
func (m baseMock) ReviewProfileSummary(context.Context, string, client.ProfileSummaryReviewRequest) (json.RawMessage, error) {
	return nil, nil
}
func (m baseMock) WithdrawProfileSummary(context.Context, string, int, client.ProfileSummaryWithdrawalRequest) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) GetProfileSummaryStatus(context.Context, string, int) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) GetDraftSummaryStatus(context.Context, string, int) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) GenerateProfileSummary(context.Context, string, int, client.ProfileSummaryAdmissionRequest) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) GenerateDraftSummary(context.Context, string, client.ProfileSummaryAdmissionRequest) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) CancelProfileSummaryGeneration(context.Context, string) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) PreviewProfileSummaryPolicy(context.Context, client.ProfileSummaryRouting) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) GetProfileSummaryPolicy(context.Context) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) ApproveProfileSummaryPolicy(context.Context, client.ProfileSummaryPolicyApprovalRequest) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) RevokeProfileSummaryPolicy(context.Context, client.ProfileSummaryPolicyRevocationRequest) (json.RawMessage, error) {
	return nil, nil
}

func (m baseMock) StartProfileRuntimeQualification(context.Context, string) (*client.ProfileRuntimeQualification, error) {
	return nil, nil
}
func (m baseMock) GetProfileRuntimeQualification(context.Context, string) (*client.ProfileRuntimeQualification, error) {
	return nil, nil
}
func (m baseMock) CancelProfileRuntimeQualification(context.Context, string) (*client.ProfileRuntimeQualification, error) {
	return nil, nil
}

func (m baseMock) ListSecurityRemediations(ctx context.Context, options client.SecurityRemediationsOptions) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityRemediation(ctx context.Context, runID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) StartSecurityRemediations(ctx context.Context, findingID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CancelSecurityRemediation(ctx context.Context, runID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetSecurityFindingRebuildPlan(ctx context.Context, findingID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RebuildSecurityFinding(ctx context.Context, findingID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListSecurityCodeDispositions(ctx context.Context, options client.SecurityCodeDispositionsOptions) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) CreateSecurityCodeDisposition(ctx context.Context, request client.SecurityCodeDispositionRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) PreviewSecurityCodeDisposition(ctx context.Context, request client.SecurityCodeDispositionRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) RevokeSecurityCodeDisposition(ctx context.Context, dispositionID string, reason string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCostRateCards(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) SetCostRateCard(ctx context.Context, request client.CostRateCardRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) DeleteCostRateCard(ctx context.Context, credentialID string) error {
	return errors.New("not implemented")
}

func (m baseMock) ResolveCloudWasteFinding(ctx context.Context, findingID string, request client.CloudWasteResolveRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ResolveCloudWasteBatch(ctx context.Context, request client.CloudWasteResolveRequest) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetResolvedCloudWaste(ctx context.Context, days int) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetClusterCostEstimate(ctx context.Context, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) EstimateClusterCost(ctx context.Context, clusterID string, draft map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListCloudWaste(ctx context.Context, clusterID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetTicketDeskSettings(ctx context.Context) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateTicketDeskSettings(ctx context.Context, changes map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) GetTicketBoardSummary(ctx context.Context, filter client.TicketSummaryFilter) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) ListTicketChanges(ctx context.Context, ticketID string) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}

func (m baseMock) UpdateTicket(ctx context.Context, ticketID string, changes map[string]any) (json.RawMessage, error) {
	return nil, errors.New("not implemented")
}
