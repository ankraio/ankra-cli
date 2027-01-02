package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

const applicationsAPIPath = "/api/v1/org/applications"

// DeployApplicationRequest mirrors the platform deploy_application body.
type DeployApplicationRequest struct {
	ClusterID  string            `json:"cluster_id"`
	Namespace  string            `json:"namespace,omitempty"`
	DeployMode string            `json:"deploy_mode,omitempty"`
	Inputs     map[string]string `json:"inputs,omitempty"`
	// ResetInputs names inputs the deployment hands back to the repository:
	// each stops being its own value and follows the default in
	// .ankra/ankra.yaml from this deploy on (the deploy form's "Use repository
	// default"). The platform refuses, by name, an input with no default or one
	// Inputs also sets.
	ResetInputs []string `json:"reset_inputs,omitempty"`
	// PrepareDatabase consents that the platform sets up the CloudNativePG
	// operator the application's database needs when the cluster has none
	// (it installs Ankra's cloudnative-pg profile, then deploys). It needs
	// stacks.write on the cluster. A server without the field ignores it.
	PrepareDatabase bool `json:"prepare_database,omitempty"`
	// EnvironmentName names the environment the deployment belongs to.
	EnvironmentName string `json:"environment_name,omitempty"`
	// FollowBranches is the branch rule the new deployment's environment
	// follows from the start; the platform requires EnvironmentName with it.
	FollowBranches []string `json:"follow_branches,omitempty"`
}

// ApplicationFileUpdate mirrors a single FileUpdate entry.
type ApplicationFileUpdate struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// UpdateApplicationFilesRequest mirrors the update_application_files body.
type UpdateApplicationFilesRequest struct {
	Files         []ApplicationFileUpdate `json:"files"`
	DeletedPaths  []string                `json:"deleted_paths,omitempty"`
	CommitMessage string                  `json:"commit_message,omitempty"`
}

// DeployApplicationDemoRequest mirrors the deploy-demo body. Every field is
// optional; only the flags the user set are sent.
type DeployApplicationDemoRequest struct {
	Branch        *string `json:"branch,omitempty"`
	PRNumber      *int    `json:"pr_number,omitempty"`
	ImageTag      *string `json:"image_tag,omitempty"`
	TTLHours      *int    `json:"ttl_hours,omitempty"`
	ContainerPort *int    `json:"container_port,omitempty"`
	// Components selects which of a monorepo's components the demo runs,
	// each with optional overrides; omitted deploys every recorded
	// component. EntryComponent names the one that owns the demo host's
	// root path; omitted applies the backend's entry heuristic.
	Components     []DeployApplicationDemoComponent `json:"components,omitempty"`
	EntryComponent *string                          `json:"entry_component,omitempty"`
}

// DeployApplicationDemoComponent is one components[] entry of the deploy-demo
// body: a selected component plus the overrides that apply to it alone.
type DeployApplicationDemoComponent struct {
	Name          string  `json:"name"`
	ImageTag      *string `json:"image_tag,omitempty"`
	ContainerPort *int    `json:"container_port,omitempty"`
	IngressPath   *string `json:"ingress_path,omitempty"`
}

// UpdateApplicationImageRegistryRequest mirrors the image-registry body. The
// key is always sent: an explicit null is how the declaration is cleared and
// the application handed back to the organisation's own registry project, so
// the pointer must survive marshalling rather than being omitted.
type UpdateApplicationImageRegistryRequest struct {
	ImageRegistry *ApplicationImageRegistry `json:"image_registry"`
}

// ApplicationImageRegistry is the declared registry an application publishes
// to and Ankra reads its images back from.
type ApplicationImageRegistry struct {
	URL                  string `json:"url"`
	CredentialName       string `json:"credential_name,omitempty"`
	APIURL               string `json:"api_url,omitempty"`
	PullSecretName       string `json:"pull_secret_name,omitempty"`
	UsernameSecretName   string `json:"username_secret_name,omitempty"`
	PasswordSecretName   string `json:"password_secret_name,omitempty"`
	ManageActionsSecrets bool   `json:"manage_actions_secrets,omitempty"`
	// AdminCredentialName names a registry credential with project
	// administrator rights on the declared project, which is what lets Ankra
	// mint and rotate the application's own push robot on a registry the
	// organisation operates.
	AdminCredentialName string `json:"admin_credential_name,omitempty"`
	// FlatRepositories publishes monorepo components as <project>/<component>
	// instead of <project>/<app>/<component>, matching a registry laid out
	// flat before Ankra.
	FlatRepositories bool `json:"flat_repositories,omitempty"`
	// ComponentRepositories names a component's repository inside the project
	// outright, keyed by component name.
	ComponentRepositories map[string]string `json:"component_repositories,omitempty"`
	// ProjectPublic asks for the project to be public when Ankra creates it:
	// a declared project the registry does not have yet is created with the
	// admin credential. An existing project is left as it is.
	ProjectPublic bool `json:"project_public,omitempty"`
}

// MoveApplicationRepositoryRequest mirrors the repository-move request body:
// the repository's new owner and name.
type MoveApplicationRepositoryRequest struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// SetApplicationRepositoryCredentialRequest mirrors the repository-credential
// body: the GitHub credential the application's repository calls ride on.
type SetApplicationRepositoryCredentialRequest struct {
	CredentialName string `json:"credential_name"`
}

// SetApplicationTrackedBranchRequest mirrors the tracked-branch body: the
// branch of the application's repository it should follow.
type SetApplicationTrackedBranchRequest struct {
	Branch string `json:"branch"`
}

// EnsureApplicationRegistryRobotRequest mirrors the registry-robot body:
// rotate refreshes the secret of a robot that already backs the application.
type EnsureApplicationRegistryRobotRequest struct {
	Rotate bool `json:"rotate"`
}

// applicationResourceRequest performs a bearer-authenticated request against
// an application subresource and returns the raw JSON body on success. The
// FastAPI `detail` string is surfaced as the error message on non-200 so the
// CLI can print the backend's human-readable reason, and the HTTP status is
// preserved for exit-code classification.
func (client *Client) applicationResourceRequest(
	requestContext context.Context,
	method string,
	path string,
	query url.Values,
	requestBody any,
) (json.RawMessage, error) {
	var bodyReader io.Reader
	if requestBody != nil {
		encoded, marshalError := json.Marshal(requestBody)
		if marshalError != nil {
			return nil, fmt.Errorf("marshal request: %w", marshalError)
		}
		bodyReader = bytes.NewReader(encoded)
	}
	requestURL := client.BaseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	request, requestError := http.NewRequestWithContext(requestContext, method, requestURL, bodyReader)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Authorization", "Bearer "+client.Token)
	if requestBody != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, sendError := client.HTTP.Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)

	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if response.StatusCode != http.StatusOK {
		if permissionDenied := PermissionDeniedFromResponse(response.StatusCode, responseBody); permissionDenied != nil {
			return nil, permissionDenied
		}
		message := detailFromBody(responseBody)
		if message == "" {
			message = "application request failed"
		}
		unexpected := newUnexpectedResponseError(
			message,
			response.StatusCode,
			redactedBodyForError(responseBody, 500),
		)
		if decoded, isAPIError := DecodeAPIErrorBody(responseBody); isAPIError {
			unexpected.ErrorCode = decoded.ErrorCode
		}
		return nil, unexpected
	}
	return json.RawMessage(responseBody), nil
}

// DeployDatabaseSetupRequiredErrorCode is the error_code of the platform's
// deploy refusal that asks for consent to set the application's database
// operator up (prepare_database).
const DeployDatabaseSetupRequiredErrorCode = "database_setup_required"

func applicationPath(applicationID string, suffix string) string {
	return applicationsAPIPath + "/" + applicationID + suffix
}

// --- lifecycle reads / writes ---

func (client *Client) ListApplicationsRaw(requestContext context.Context, page int, pageSize int, search string) (json.RawMessage, error) {
	query := url.Values{}
	if page > 0 {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	if search != "" {
		query.Set("search", search)
	}
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationsAPIPath, query, nil)
}

func (client *Client) GetApplicationRaw(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, ""), nil, nil)
}

// GetApplicationOnboardingStop reads where the application's onboarding
// stands and, when it has stopped, the platform's one stop record: the
// cause, who acts next and what they do (GET
// /api/v1/org/applications/{id}/onboarding-stop). A platform that predates
// the route answers 404 or 405, which IsOnboardingStopNotServed reports.
func (client *Client) GetApplicationOnboardingStop(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/onboarding-stop"), nil, nil)
}

// IsOnboardingStopNotServed reports an onboarding stop read that a platform
// without the route answered: a 404 or a 405. It says nothing about the
// onboarding, so a caller shows no record rather than an error or an empty
// one.
func IsOnboardingStopNotServed(readError error) bool {
	var unexpected *UnexpectedResponseError
	if !errors.As(readError, &unexpected) {
		return false
	}
	return unexpected.StatusCode == http.StatusNotFound || unexpected.StatusCode == http.StatusMethodNotAllowed
}

func (client *Client) GetApplicationJobs(requestContext context.Context, applicationID string, page int, pageSize int) (json.RawMessage, error) {
	query := url.Values{}
	if page > 0 {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/jobs"), query, nil)
}

// RetryApplicationRequest is what a setup retry may state about the
// application. An empty field is left out and leaves what the platform has on
// record as it is.
type RetryApplicationRequest struct {
	// DatabasePreference is who runs the application's database: "own" when it
	// uses one its owner already has, "ankra" when Ankra creates it.
	DatabasePreference string `json:"database_preference,omitempty"`
}

// RetryApplication runs the application's setup again. A retry that states
// nothing sends no body, as every CLI before this field did.
func (client *Client) RetryApplication(requestContext context.Context, applicationID string, retryRequest RetryApplicationRequest) (json.RawMessage, error) {
	if retryRequest == (RetryApplicationRequest{}) {
		return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/retry"), nil, nil)
	}
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/retry"), nil, retryRequest)
}

func (client *Client) ReconcileApplication(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/reconcile"), nil, nil)
}

func (client *Client) DeleteApplication(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodDelete, applicationPath(applicationID, ""), nil, nil)
}

func (client *Client) DeployApplication(requestContext context.Context, applicationID string, deployRequest DeployApplicationRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/deploy"), nil, deployRequest)
}

// --- deployment / installation / chart reads ---

func (client *Client) GetApplicationDeployments(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/deployments"), nil, nil)
}

func (client *Client) GetApplicationInstallations(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/installations"), nil, nil)
}

func (client *Client) GetApplicationChartVersions(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/chart-versions"), nil, nil)
}

func (client *Client) GetApplicationExistingPlatform(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet,
		applicationPath(applicationID, "/deploy/clusters/"+clusterID+"/platform"), nil, nil)
}

// --- workflow (CI/CD) reads / writes ---

func (client *Client) GetApplicationWorkflowRuns(requestContext context.Context, applicationID string, status string, page int, pageSize int) (json.RawMessage, error) {
	query := url.Values{}
	if status != "" {
		query.Set("status", status)
	}
	if page > 0 {
		query.Set("page", strconv.Itoa(page))
	}
	if pageSize > 0 {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/workflow-runs"), query, nil)
}

func (client *Client) GetApplicationWorkflowRunJobs(requestContext context.Context, applicationID string, runID int64) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet,
		applicationPath(applicationID, "/workflow-runs/"+strconv.FormatInt(runID, 10)+"/jobs"), nil, nil)
}

func (client *Client) RerunApplicationWorkflowRun(requestContext context.Context, applicationID string, runID int64) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost,
		applicationPath(applicationID, "/workflow-runs/"+strconv.FormatInt(runID, 10)+"/rerun"), nil, nil)
}

func (client *Client) GetApplicationPullRequestReviews(requestContext context.Context, applicationID string, limit int) (json.RawMessage, error) {
	query := url.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/pull-request-reviews"), query, nil)
}

func (client *Client) UpgradeApplicationWorkflow(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/upgrade-workflow"), nil, nil)
}

// --- repository files ---

func (client *Client) GetApplicationBranches(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/branches"), nil, nil)
}

func (client *Client) GetApplicationBranchFiles(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/branch-files"), nil, nil)
}

func (client *Client) UpdateApplicationFiles(requestContext context.Context, applicationID string, filesRequest UpdateApplicationFilesRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPatch, applicationPath(applicationID, "/files"), nil, filesRequest)
}

// --- security / publishing ---

func (client *Client) GetApplicationPublishReadiness(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/publish-readiness"), nil, nil)
}

func (client *Client) GetApplicationContainerSecurity(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/container-security"), nil, nil)
}

func (client *Client) GetApplicationCodeSecurity(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/code-security"), nil, nil)
}

// --- demos ---

func (client *Client) GetApplicationDemos(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/demos"), nil, nil)
}

func (client *Client) CheckApplicationDemoBuild(requestContext context.Context, applicationID string, branch string) (json.RawMessage, error) {
	query := url.Values{}
	query.Set("branch", branch)
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/demos/build"), query, nil)
}

func (client *Client) DeployApplicationDemo(requestContext context.Context, applicationID string, demoRequest DeployApplicationDemoRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/demos"), nil, demoRequest)
}

func (client *Client) StopApplicationDemo(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodDelete, applicationPath(applicationID, "/demos/"+workspaceID), nil, nil)
}

func (client *Client) GetApplicationDemoDetail(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/demos/"+workspaceID+"/detail"), nil, nil)
}

// GetApplicationDemoLogs fetches a bounded log tail. An empty podName lets
// the backend pick the demo's own pod, which is the single-component case;
// a multi-component demo has one pod per component and must name the one it
// wants. The tail parameter is `tail_lines` — the endpoint ignores anything
// else, so a demo's tail size silently defaulted while the CLI sent `tail`.
func (client *Client) GetApplicationDemoLogs(requestContext context.Context, applicationID string, workspaceID string, podName string, tailLines int) (json.RawMessage, error) {
	query := url.Values{}
	if tailLines > 0 {
		query.Set("tail_lines", strconv.Itoa(tailLines))
	}
	if podName != "" {
		query.Set("pod", podName)
	}
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/demos/"+workspaceID+"/logs"), query, nil)
}

func (client *Client) GetApplicationDemoConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/demo-config"), nil, nil)
}

func (client *Client) UpdateApplicationDemoConfig(requestContext context.Context, applicationID string, configuration json.RawMessage) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/demo-config"), nil, configuration)
}

// RotateApplicationDemoProtection mints a new password for the
// application's protected demos; the answer carries it exactly once.
func (client *Client) RotateApplicationDemoProtection(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/demo-config/protection/rotate"), nil, nil)
}

func (client *Client) FixApplicationDemo(requestContext context.Context, applicationID string, workspaceID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/demos/"+workspaceID+"/fix"), nil, nil)
}

// --- image registry ---

func (client *Client) GetApplicationImageRegistry(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/image-registry"), nil, nil)
}

func (client *Client) UpdateApplicationImageRegistry(requestContext context.Context, applicationID string, registryRequest UpdateApplicationImageRegistryRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/image-registry"), nil, registryRequest)
}

// --- registry robot ---

func (client *Client) GetApplicationRegistryRobot(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/registry-robot"), nil, nil)
}

func (client *Client) EnsureApplicationRegistryRobot(requestContext context.Context, applicationID string, robotRequest EnsureApplicationRegistryRobotRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/registry-robot"), nil, robotRequest)
}

func (client *Client) RevokeApplicationRegistryRobot(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodDelete, applicationPath(applicationID, "/registry-robot"), nil, nil)
}

// --- repository credential ---

func (client *Client) GetApplicationRepositoryCredential(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/repository-credential"), nil, nil)
}

func (client *Client) SetApplicationRepositoryCredential(requestContext context.Context, applicationID string, credentialRequest SetApplicationRepositoryCredentialRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/repository-credential"), nil, credentialRequest)
}

// --- repository move ---

// MoveApplicationRepository points the application at its GitHub repository's
// new owner and name. The platform refuses (409) unless GitHub answers that the
// application's current repository now has that name.
func (client *Client) MoveApplicationRepository(requestContext context.Context, applicationID string, moveRequest MoveApplicationRepositoryRequest) (json.RawMessage, error) {
	return client.requestDocument(requestContext, http.MethodPost, applicationPath(applicationID, "/repository-move"), moveRequest)
}

// --- tracked branch ---

func (client *Client) SetApplicationTrackedBranch(requestContext context.Context, applicationID string, branchRequest SetApplicationTrackedBranchRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/tracked-branch"), nil, branchRequest)
}

// --- AI lane configuration ---

func (client *Client) GetApplicationAIConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/ai-config"), nil, nil)
}

func (client *Client) UpdateApplicationAIConfig(requestContext context.Context, applicationID string, configuration json.RawMessage) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/ai-config"), nil, configuration)
}

func (client *Client) ResetApplicationAIConfig(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodDelete, applicationPath(applicationID, "/ai-config"), nil, nil)
}

// --- promotion ---

func (client *Client) GetApplicationEnvironments(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/environments"), nil, nil)
}

func (client *Client) PreviewApplicationPromotion(requestContext context.Context, applicationID string, query url.Values) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/promotions/preview"), query, nil)
}

func (client *Client) StartApplicationPromotion(requestContext context.Context, applicationID string, promotion map[string]string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/promotions"), nil, promotion)
}

// --- rollback ---

// GetApplicationRollbackTargets reads what the application's deployment on a
// cluster could be rolled back to.
func (client *Client) GetApplicationRollbackTargets(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/rollback-targets"),
		url.Values{"cluster_id": []string{clusterID}}, nil)
}

// ListApplicationRollbacks reads the recorded rollbacks of the application's
// deployment on a cluster, newest first.
func (client *Client) ListApplicationRollbacks(requestContext context.Context, applicationID string, clusterID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/rollbacks"),
		url.Values{"cluster_id": []string{clusterID}}, nil)
}

// StartApplicationRollback puts a previously published image tag back on the
// application's deployment on a cluster and answers the rollback record.
func (client *Client) StartApplicationRollback(requestContext context.Context, applicationID string, clusterID string, imageTag string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/rollbacks"), nil,
		map[string]string{"cluster_id": clusterID, "image_tag": imageTag})
}

// --- catalog publishing ---

// PublishApplicationAddonRequest mirrors the publish-addon body; every field
// is optional and defaults from the application's descriptor.
type PublishApplicationAddonRequest struct {
	Version     string `json:"version,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Changelog   string `json:"changelog,omitempty"`
}

func (client *Client) PublishApplicationAddon(requestContext context.Context, applicationID string, publishRequest PublishApplicationAddonRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost, applicationPath(applicationID, "/publish-addon"), nil, publishRequest)
}

func (client *Client) GetApplicationPublishedAddon(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/published-addon"), nil, nil)
}

// --- environment secrets ---

// SetApplicationEnvSecretRequest mirrors the env-secret PUT body. The value is
// the only inbound secret on this surface and there is no route that hands a
// stored value back, so nothing here is ever populated from a response.
type SetApplicationEnvSecretRequest struct {
	Value string `json:"value"`
}

// ListApplicationEnvSecrets reports the keys an application's generated
// manifests need and the state of each. Values never travel outbound.
func (client *Client) ListApplicationEnvSecrets(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/env-secrets"), nil, nil)
}

func (client *Client) SetApplicationEnvSecret(requestContext context.Context, applicationID string, secretKey string, value string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut,
		applicationPath(applicationID, "/env-secrets/"+url.PathEscape(secretKey)), nil,
		SetApplicationEnvSecretRequest{Value: value})
}

func (client *Client) DeleteApplicationEnvSecret(requestContext context.Context, applicationID string, secretKey string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodDelete,
		applicationPath(applicationID, "/env-secrets/"+url.PathEscape(secretKey)), nil, nil)
}

// ApplyApplicationEnvSecrets re-seals the stored values into every deployment
// of the application and rolls the workloads that read them. It carries no
// body: the values it applies are the ones already stored.
func (client *Client) ApplyApplicationEnvSecrets(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost,
		applicationPath(applicationID, "/env-secrets/apply"), nil, nil)
}

// --- push-to-deploy switch ---

// SetApplicationAutoDeployRequest mirrors the auto-deploy PUT body.
// EnvironmentID scopes the write to one environment. Branches is that
// environment's branch rule: nil leaves the rule alone, a pointer to an empty
// slice removes it, and a list of patterns sets it.
type SetApplicationAutoDeployRequest struct {
	Enabled       bool      `json:"enabled"`
	EnvironmentID string    `json:"environment_id,omitempty"`
	Branches      *[]string `json:"branches,omitempty"`
}

func (client *Client) GetApplicationAutoDeploy(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationPath(applicationID, "/auto-deploy"), nil, nil)
}

func (client *Client) SetApplicationAutoDeploy(requestContext context.Context, applicationID string, enabled bool) (json.RawMessage, error) {
	return client.UpdateApplicationAutoDeploy(requestContext, applicationID,
		SetApplicationAutoDeployRequest{Enabled: enabled})
}

// UpdateApplicationAutoDeploy sends the full auto-deploy PUT body, which is
// how one environment's switch and branch rule are written.
func (client *Client) UpdateApplicationAutoDeploy(requestContext context.Context, applicationID string, autoDeployRequest SetApplicationAutoDeployRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationPath(applicationID, "/auto-deploy"), nil,
		autoDeployRequest)
}

// --- organisation-level application settings ---

// UpdateApplicationSettingsRequest mirrors the settings PUT body. The key is
// always sent and the pointer must survive marshalling: an explicit null is
// how the organisation's runner choice is cleared, which is a different
// request from not mentioning the field at all (the backend rejects that with
// a 422 missing-field error).
type UpdateApplicationSettingsRequest struct {
	CIRunnerLabel *string `json:"ci_runner_label"`
}

func (client *Client) GetApplicationSettings(requestContext context.Context) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet, applicationsAPIPath+"/settings", nil, nil)
}

func (client *Client) UpdateApplicationSettings(requestContext context.Context, ciRunnerLabel *string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPut, applicationsAPIPath+"/settings", nil,
		UpdateApplicationSettingsRequest{CIRunnerLabel: ciRunnerLabel})
}

// --- branch build repair ---

// FixApplicationBuildRequest mirrors the fix-build body: the branch whose
// build is missing.
type FixApplicationBuildRequest struct {
	Branch string `json:"branch"`
}

// FixApplicationBuild dispatches the branch-build repair lane. It answers with
// a pointer to the dispatched mission rather than its result, so the caller
// follows the agent run it names.
func (client *Client) FixApplicationBuild(requestContext context.Context, applicationID string, branch string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost,
		applicationPath(applicationID, "/demos/fix-build"), nil,
		FixApplicationBuildRequest{Branch: branch})
}

// --- platform builds ---

// StartApplicationPlatformBuildRequest mirrors the platform-build POST body.
// Only the commit is required; the queue deduplicates on (component,
// head_sha) while a request is live, so naming the commit is what gives a
// request its identity. Ref and Component are omitted when empty rather than
// sent blank, because the queue stores them verbatim into the builder's
// environment.
type StartApplicationPlatformBuildRequest struct {
	HeadSHA   string `json:"head_sha"`
	Ref       string `json:"ref,omitempty"`
	Component string `json:"component,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// StartApplicationPlatformBuild queues a build of the application's image on
// Ankra's own builders. It answers the queue's decision - a fresh request, or
// the live one this ask joined - not the finished build; follow the build
// with GetApplicationPlatformBuild.
func (client *Client) StartApplicationPlatformBuild(requestContext context.Context, applicationID string,
	request StartApplicationPlatformBuildRequest) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodPost,
		applicationPath(applicationID, "/builds"), nil, request)
}

// ListApplicationPlatformBuilds reads the application's platform builds,
// newest first. The platform caps the listing and reports the cap in the
// payload's capped field.
func (client *Client) ListApplicationPlatformBuilds(requestContext context.Context, applicationID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet,
		applicationPath(applicationID, "/builds"), nil, nil)
}

// GetApplicationPlatformBuild reads one platform build.
func (client *Client) GetApplicationPlatformBuild(requestContext context.Context, applicationID string,
	buildID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet,
		applicationPath(applicationID, "/builds/"+url.PathEscape(buildID)), nil, nil)
}

// GetApplicationPlatformBuildRequest reads one queued build request, so a
// caller can follow the id StartApplicationPlatformBuild answered with from
// "queued" through to the build it became.
func (client *Client) GetApplicationPlatformBuildRequest(requestContext context.Context, applicationID string,
	buildRequestID string) (json.RawMessage, error) {
	return client.applicationResourceRequest(requestContext, http.MethodGet,
		applicationPath(applicationID, "/builds/requests/"+url.PathEscape(buildRequestID)), nil, nil)
}
