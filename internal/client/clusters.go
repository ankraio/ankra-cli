package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
)

// ErrClusterNotFound marks a lookup that completed and found nothing, as
// opposed to one that could not be completed. Callers that act on a cluster's
// absence must test for it: a transport or authorisation failure says nothing
// about whether the cluster exists.
var ErrClusterNotFound = errors.New("cluster not found")

// ClusterListItem mirrors cluster's ClusterListItem from
// src/usecase/cluster/list_clusters.py. Backend fields the CLI does not
// currently render (operation, agent_*, resources, *_count, etc.) are
// silently ignored by Go's JSON decoder.
type ClusterListItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	Description string `json:"description"`
	Environment string `json:"environment"`
	// EnvironmentSource is how the environment label was set: person,
	// automation, default (a create lane's fallback nobody chose) or unknown
	// (set before the platform recorded it). Empty from a platform that
	// predates the field.
	EnvironmentSource string `json:"environment_source,omitempty" yaml:"environment_source,omitempty"`
	OrganisationID    string `json:"organisation_id"`
	// ProjectID is the project the cluster belongs to (ADR 0022), when the
	// platform serves it; nil on platforms whose cluster list predates it.
	ProjectID         *string         `json:"project_id,omitempty" yaml:"project_id,omitempty"`
	KubeVersion       string          `json:"kube_version"`
	ControlPlanes     int             `json:"control_planes"`
	Nodes             int             `json:"nodes"`
	CreatedAt         string          `json:"created_at"`
	OperationalAt     *string         `json:"operational_at"`
	SlatedForDeletion *string         `json:"slated_for_deletion_at"`
	DeletedAt         *string         `json:"deleted_at"`
	Kind              string          `json:"kind"`
	Network           *ClusterNetwork `json:"network,omitempty"`
	// SetupStopped names the operation the setup of a cluster Ankra builds
	// stopped at. A failed create leaves State at creating (or one of the
	// access stages after it), so this is what tells a stopped setup from
	// one that is progressing. Nil when the cluster is not being set up,
	// when its setup has not stopped, and from a platform that predates the
	// field (ankra-2v9ewh).
	SetupStopped *ClusterSetupStopped `json:"setup_stopped,omitempty" yaml:"setup_stopped,omitempty"`
	// PortalURL is the resource's page in the portal. The CLI fills it in
	// for display when the platform sent none.
	PortalURL string `json:"portal_url,omitempty" yaml:"portal_url,omitempty"`
}

// ClusterSetupStopped mirrors the platform's ClusterSetupStopped: the
// newest operation of a cluster still being set up that ended failed,
// critical or cancelled and still needs a person, with no reconcile under
// way that could finish the setup.
type ClusterSetupStopped struct {
	// ExecutionID is the operation the setup stopped at, the id
	// `ankra cluster operations list <id>` reads.
	ExecutionID string `json:"execution_id" yaml:"execution_id"`
	// Status is the operation's terminal status: failed, critical or
	// cancelled.
	Status string `json:"status" yaml:"status"`
	// ErrorExcerpt is the operation's error excerpt, nil when it recorded
	// none, as a cancelled operation often does.
	ErrorExcerpt *string `json:"error_excerpt" yaml:"error_excerpt"`
	// StoppedAt is when the operation ended (RFC 3339).
	StoppedAt *string `json:"stopped_at" yaml:"stopped_at"`
}

// ClusterNetwork mirrors the backend's optional provider network identifiers
// for Ankra-provisioned clusters (VPC, NAT gateway, bastion).
type ClusterNetwork struct {
	Provider     string                 `json:"provider"`
	VPCID        string                 `json:"vpc_id,omitempty"`
	IPRange      string                 `json:"ip_range,omitempty"`
	NATGatewayID string                 `json:"nat_gateway_id,omitempty"`
	EgressIP     string                 `json:"egress_ip,omitempty"`
	Bastion      *ClusterNetworkBastion `json:"bastion,omitempty"`
}

// ClusterNetworkBastion carries the bastion identifiers inside ClusterNetwork.
type ClusterNetworkBastion struct {
	ID        string `json:"id,omitempty"`
	PublicIP  string `json:"public_ip,omitempty"`
	PrivateIP string `json:"private_ip,omitempty"`
}

type ClusterListResponse struct {
	Result     []ClusterListItem `json:"result"`
	Pagination Pagination        `json:"pagination"`
}

func (c *Client) ListClusters(page int, pageSize int) (*ClusterListResponse, error) {
	if page == 0 {
		page = 1
	}
	if pageSize == 0 {
		pageSize = 25
	}

	url := fmt.Sprintf("%s/api/v1/clusters?page=%d&page_size=%d", c.BaseURL, page, pageSize)
	var response *ClusterListResponse
	if err := c.getJSON(url, &response); err != nil {
		return nil, err
	}

	return response, nil
}

// getClusterMaxPages caps how many pages of name matches GetCluster reads,
// getClusterPageSize rows each.
const (
	getClusterMaxPages = 50
	getClusterPageSize = 100
)

// GetCluster looks up a cluster by exact name. The backend narrows with
// its `name` filter and the exact match happens here.
//
// The old query string sent `cluster_name`, a parameter the server never
// read - the request silently returned the default first page of 25, so
// any cluster sorted past it answered "no cluster found" (ankra-99r3d,
// the same truncation listAllClusters was already fixed for).
//
// The server's `name` filter is a substring match, so more than one page
// can match: every page is read before the name is called absent, and a
// listing cut short by the page cap is an error, never ErrClusterNotFound.
// Callers that refuse or delete on absence (ankra-kpq4ae) depend on that.
func (c *Client) GetCluster(name string) (ClusterListItem, error) {
	for page := 1; page <= getClusterMaxPages; page++ {
		url := fmt.Sprintf("%s/api/v1/clusters?name=%s&page=%d&page_size=%d",
			c.BaseURL, neturl.QueryEscape(name), page, getClusterPageSize)
		var wrapper ClusterListResponse
		if err := c.getJSON(url, &wrapper); err != nil {
			return ClusterListItem{}, err
		}
		for _, cluster := range wrapper.Result {
			if cluster.Name == name {
				return cluster, nil
			}
		}
		// The page count decides when the platform reports one; a response
		// without it ends only on a short page, so a missing count can never
		// cut the read short and pass for an absence.
		lastPage := len(wrapper.Result) < getClusterPageSize
		if wrapper.Pagination.TotalPages > 0 {
			lastPage = wrapper.Pagination.TotalPages <= page
		}
		if len(wrapper.Result) == 0 || lastPage {
			return ClusterListItem{}, fmt.Errorf("no cluster found for name %q: %w", name, ErrClusterNotFound)
		}
	}
	return ClusterListItem{}, fmt.Errorf("looking up cluster %q: more than %d pages of clusters match the name, "+
		"so its absence could not be confirmed", name, getClusterMaxPages)
}

// GetClusterByID looks up a cluster by its UUID. Passing an explicit page
// forces the backend's paginated ClusterListResponse shape so the matching
// row is returned in `result`. The Kind field on the result identifies the
// cloud provider (hetzner, ovh, upcloud) for provider-agnostic commands.
func (c *Client) GetClusterByID(clusterID string) (ClusterListItem, error) {
	url := fmt.Sprintf("%s/api/v1/clusters?cluster_id=%s&page=1&page_size=1", c.BaseURL, neturl.QueryEscape(clusterID))
	var wrapper ClusterListResponse
	if err := c.getJSON(url, &wrapper); err != nil {
		return ClusterListItem{}, err
	}
	for _, cluster := range wrapper.Result {
		if cluster.ID == clusterID {
			return cluster, nil
		}
	}
	return ClusterListItem{}, fmt.Errorf("no cluster found for id %q: %w", clusterID, ErrClusterNotFound)
}

func (c *Client) DeleteCluster(ctx context.Context, name string) error {
	url := fmt.Sprintf("%s/api/v1/clusters/%s", c.BaseURL, neturl.PathEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, nil)
	if err != nil {
		return fmt.Errorf("creating DELETE request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("sending DELETE to %s: %w", url, err)
	}
	defer closeBody(resp)

	bodyBytes, err := readResponseBody(resp)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return newUnexpectedResponseErrorWithMessage(resp.StatusCode, fmt.Sprintf("status %d: %s", resp.StatusCode, redactedBodyForError(bodyBytes, 500)))
	}
	return nil
}

type ProvisionClusterResult struct {
	MarkedToStartAt string `json:"marked_to_start_at"`
}

type DeprovisionClusterResult struct {
	MarkedForDeprovisionAt string `json:"marked_for_deprovision_at"`
}

func (c *Client) ProvisionCluster(ctx context.Context, clusterID string) (*ProvisionClusterResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/provision", c.BaseURL, neturl.PathEscape(clusterID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("provision failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result ProvisionClusterResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

// DeprovisionCluster calls the generic deprovision endpoint. The historical
// auto_delete/force query parameters are gone: the backend parses and
// discards both (a preserved quirk of the original API), so sending them
// only suggested behaviour that never happened.
func (c *Client) DeprovisionCluster(ctx context.Context, clusterID string) (*DeprovisionClusterResult, error) {
	endpoint := fmt.Sprintf("%s/api/v1/clusters/%s/deprovision", c.BaseURL, neturl.PathEscape(clusterID))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("deprovision failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result DeprovisionClusterResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

type RollToClusterResourceVersionRequest struct {
	ClusterID string `json:"cluster_id"`
	VersionID string `json:"version_id"`
}

type RollToClusterResourceVersionResult struct {
	Ok bool `json:"ok"`
}

func (c *Client) RollToClusterResourceVersion(ctx context.Context, clusterID, versionID string) (*RollToClusterResourceVersionResult, error) {
	url := c.BaseURL + "/api/v1/clusters/resources/roll-to"
	reqBody := RollToClusterResourceVersionRequest{
		ClusterID: clusterID,
		VersionID: versionID,
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		if refusal := rollbackRefusal(resp.StatusCode, body); refusal != nil {
			return nil, refusal
		}
		return nil, newUnexpectedResponseError("roll-to failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result RollToClusterResourceVersionResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

type AnkraResourceKind string

type Parent struct {
	Name string            `json:"name" yaml:"name"`
	Kind AnkraResourceKind `json:"kind" yaml:"kind"`
}

type AddonStandaloneConfiguration struct {
	ValuesBase64   string   `json:"values_base64,omitempty"`
	EncryptedPaths []string `json:"encrypted_paths,omitempty"`
}

type Addon struct {
	Name                   string                 `json:"name"`
	ChartName              string                 `json:"chart_name"`
	ChartVersion           string                 `json:"chart_version"`
	RepositoryURL          string                 `json:"repository_url,omitempty"`
	Namespace              string                 `json:"namespace,omitempty"`
	Configuration          interface{}            `json:"configuration,omitempty"`
	Parents                []Parent               `json:"parents"`
	RegistryName           string                 `json:"registry_name,omitempty"`
	RegistryURL            string                 `json:"registry_url,omitempty"`
	RegistryCredentialName string                 `json:"registry_credential_name,omitempty"`
	Settings               map[string]interface{} `json:"settings,omitempty"`
	// Group is the optional organizational grouping label within the stack,
	// the same field AddonSpec carries in the exported IaC. Omitted when
	// empty: apply is declarative, so an absent key means "ungrouped".
	Group string `json:"group,omitempty"`
	// AgentsMd is the addon's AGENTS.md content (operational learnings in
	// plain markdown). Pointer semantics matter: nil = field absent, the
	// backend preserves the stored value; pointer to "" = explicit clear.
	AgentsMd *string `json:"agents_md,omitempty"`
	// AgentsMdFromFile is the repo-relative path the AGENTS.md content was
	// authored in, stored by the backend as the pointer in the exported IaC.
	AgentsMdFromFile *string `json:"agents_md_from_file,omitempty"`
}

type Manifest struct {
	Name           string   `json:"name"`
	ManifestBase64 string   `json:"manifest_base64"`
	Namespace      string   `json:"namespace,omitempty"`
	Parents        []Parent `json:"parents"`
	EncryptedPaths []string `json:"encrypted_paths,omitempty"`
	// Force and AutoRemediate are the manifest's apply flags (force =
	// server-side apply with --force-conflicts, the way a CRD hop takes a
	// field another manager owns). Pointer semantics matter: the platform
	// (cluster#2843) inherits the stored flag when the key is absent from
	// the request and takes the sent value, true or false, when it is
	// present. So nil = the file never mentioned the key, omitted on the
	// wire, stored value preserved; pointer to false = an explicit
	// `force: false` in the file, sent, clears the flag. Until ankra-cbktk
	// neither key was read at all, so a file carrying force: true applied
	// without it (PLA-834); the first fix then sent false for every file
	// that did not spell the flag out, which the platform read as an
	// authoritative clear of a flag set through Git or the portal
	// (ankra-mp2tr).
	Force         *bool `json:"force,omitempty"`
	AutoRemediate *bool `json:"auto_remediate,omitempty"`
	// Group: see the Addon field of the same name.
	Group string `json:"group,omitempty"`
	// AgentsMd / AgentsMdFromFile: see the Addon fields of the same name.
	// nil = preserve stored value, pointer to "" = clear.
	AgentsMd         *string `json:"agents_md,omitempty"`
	AgentsMdFromFile *string `json:"agents_md_from_file,omitempty"`
}

type Stack struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Manifests   []Manifest `json:"manifests,omitempty"`
	Addons      []Addon    `json:"addons,omitempty"`
	// DeployWave orders stacks against each other: stacks in wave N deploy
	// only after every stack in a lower wave finished. Nil = unordered.
	DeployWave *int `json:"deploy_wave,omitempty"`
	// Variables are the stack-scoped rendering variables, the same map the
	// partial-stack PATCH carries as StackSpec.Variables. A map that apply
	// sends replaces the stored one; when the key is omitted the backend
	// keeps the stack's stored variables (ankra-vvfcd). With omitempty an
	// empty map is omitted too, so an apply cannot clear them by sending one.
	Variables map[string]string `json:"variables,omitempty"`
	// Backup is the stack's backup policy (epic ankra-0xsdd, WS4). Pointer
	// semantics are load-bearing and the opposite of Variables': nil means
	// the file carried no block, and the platform then PRESERVES whatever
	// policy the stack already has. That is what stops an apply from a file
	// written before this field existed - or by a tool that does not emit it
	// - from silently unprotecting a stack. Removing protection is an
	// explicit `backup: {enabled: false}`.
	Backup *StackBackup `json:"backup,omitempty"`
	// Applications are the stack's application members, in the dialect the
	// platform's own IaC export writes. Apply dropped them until ankra-hpucfs:
	// a file moving a manifest into an application removed the manifest and
	// never created the application. Omitted when the file declares none, so
	// every file without the key sends exactly what it sent before.
	Applications []ImportApplication `json:"applications,omitempty"`
}

// ImportApplication is one application member of an applied stack: the
// manifest it deploys (manifest_base64, empty for an application whose
// manifests the platform renders from platform_application_id), the Ankra
// application it belongs to, the namespace its documents default to, and
// its parents.
type ImportApplication struct {
	Name                       string            `json:"name"`
	PlatformApplicationID      string            `json:"platform_application_id,omitempty"`
	PlatformApplicationVersion string            `json:"platform_application_version,omitempty"`
	Namespace                  string            `json:"namespace,omitempty"`
	ManifestBase64             string            `json:"manifest_base64,omitempty"`
	Parameters                 map[string]string `json:"parameters,omitempty"`
	Parents                    []Parent          `json:"parents"`
	EncryptedPaths             []string          `json:"encrypted_paths,omitempty"`
}

// StackBackup is spec.stacks[].backup: the one switch that protects a stack.
// Ankra derives the Velero Schedule, CloudNativePG ScheduledBackup and
// Percona schedule entries from it at render time - they are never stack
// members, so an apply cannot remove them while leaving the block, or the
// other way round.
type StackBackup struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
	// Vault is the backup vault's name or id. Required while enabled.
	Vault string `json:"vault,omitempty" yaml:"vault,omitempty"`
	// Schedule is hourly, daily, weekly, or a five-field cron expression.
	// Empty takes the platform's default (daily).
	Schedule  string                `json:"schedule,omitempty" yaml:"schedule,omitempty"`
	Retention *StackBackupRetention `json:"retention,omitempty" yaml:"retention,omitempty"`
	Selection *StackBackupSelection `json:"selection,omitempty" yaml:"selection,omitempty"`
}

// StackBackupRetention is the grandfather-father-son retention the policy
// asks for. A zero tier is disabled, so the keys are omitted when unset and
// an unconfigured retention keeps everything.
type StackBackupRetention struct {
	Hourly       int    `json:"hourly,omitempty" yaml:"hourly,omitempty"`
	Daily        int    `json:"daily,omitempty" yaml:"daily,omitempty"`
	Weekly       int    `json:"weekly,omitempty" yaml:"weekly,omitempty"`
	Monthly      int    `json:"monthly,omitempty" yaml:"monthly,omitempty"`
	Yearly       int    `json:"yearly,omitempty" yaml:"yearly,omitempty"`
	MinimumCount int    `json:"minimum_count,omitempty" yaml:"minimum_count,omitempty"`
	MinimumAge   string `json:"minimum_age,omitempty" yaml:"minimum_age,omitempty"`
}

// StackBackupSelection is which of the stack's data assets the policy covers.
//
// Databases is a pointer because absent and false are different answers:
// absent takes the default (captured), while an explicit false needs
// ConfirmExcludeDatabases alongside it and leaves a standing warning on the
// stack. PersistentVolumeClaims really is empty by default - protecting a
// stack does not start copying every volume in its namespaces.
type StackBackupSelection struct {
	Databases              *bool    `json:"databases,omitempty" yaml:"databases,omitempty"`
	PersistentVolumeClaims []string `json:"persistent_volume_claims,omitempty" yaml:"persistent_volume_claims,omitempty"`
	// ConfirmExcludeDatabases acknowledges Databases: false. It is sent, not
	// stored: the acknowledgement covers this apply only.
	ConfirmExcludeDatabases bool `json:"confirm_exclude_databases,omitempty" yaml:"confirm_exclude_databases,omitempty"`
}

type GitRepository struct {
	Provider       string `json:"provider"`
	CredentialName string `json:"credential_name"`
	Branch         string `json:"branch"`
	Repository     string `json:"repository,omitempty"`
	Workspace      string `json:"workspace,omitempty"`
	RepoSlug       string `json:"repo_slug,omitempty"`
	ProjectKey     string `json:"project_key,omitempty"`
	InstanceURL    string `json:"instance_url,omitempty"`
}

type PrometheusMetrics struct {
	Endpoint       string `json:"endpoint"`
	CredentialName string `json:"credential_name,omitempty"`
	Flavor         string `json:"flavor,omitempty"`
	// VerifySSL and TenantID are sent whenever the file sets them: the
	// platform replaces the whole prometheus_metrics block on import, so a
	// member left out is cleared on the cluster, not kept.
	VerifySSL *bool  `json:"verify_ssl,omitempty"`
	TenantID  string `json:"tenant_id,omitempty"`
}

type CreateResourceSpec struct {
	GitRepository     *GitRepository     `json:"git_repository,omitempty"`
	PrometheusMetrics *PrometheusMetrics `json:"prometheus_metrics,omitempty"`
	Stacks            []Stack            `json:"stacks"`
}

type CreateImportClusterRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Environment is the file's metadata.environment, what the cluster is
	// for; omitted when the file declares none. The platform applies it only
	// when this import creates the cluster, recording who chose it from the
	// credential (a person's own token: the person; a service account:
	// automation). An existing cluster's label is changed through
	// SetClusterEnvironment instead.
	Environment *string            `json:"environment,omitempty"`
	Spec        CreateResourceSpec `json:"spec"`
	// AllowRepoint acknowledges that moving the cluster to a different GitOps
	// repository or branch prunes whatever the new source does not define.
	// Omitted unless asked for, so an ordinary apply carries neither flag.
	AllowRepoint bool `json:"allow_repoint,omitempty"`
	// AllowRepointDestroyingData is the separate acknowledgement the server
	// requires when the cluster holds PersistentVolumeClaims.
	AllowRepointDestroyingData bool `json:"allow_repoint_destroying_data,omitempty"`
	// Prune and ConfirmedMemberRemovals declare the removals the apply may
	// make: a member of a stack the file names that the file no longer lists
	// is removed only when one of them covers it. Without them the platform
	// refuses such an apply with *MemberRemovalUnconfirmedError and changes
	// nothing - a file saved before those members were added looks the same.
	Prune                   bool     `json:"prune,omitempty"`
	ConfirmedMemberRemovals []string `json:"confirmed_member_removals,omitempty"`
	// CreateOnly holds the import to creating a cluster: the platform refuses
	// a name a cluster already has with *ClusterAlreadyExistsError and writes
	// nothing, instead of applying the request to that cluster. Omitted
	// unless asked for, so an apply keeps the platform's create-or-update. A
	// platform from before the field ignores it and applies the request as it
	// always did, so a caller that must never update still reads the name
	// first.
	CreateOnly bool `json:"create_only,omitempty"`
}

type ImportResponseErrorItem struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

type ImportResponseResourceError struct {
	Name   string                    `json:"name"`
	Kind   string                    `json:"kind"`
	Errors []ImportResponseErrorItem `json:"errors"`
}

// ImportResponse mirrors the backend apply/import result.
// GitPushDeferred/GitPushMessage are CLI-synthesized from a git-push-deferral
// 422 (see GitPushDeferral): the cluster write is committed and live, only
// the commit back to Git waits on the background sync — the platform sends
// no result payload in that case, so every other field is empty.
type ImportResponse struct {
	Name            string                        `json:"name"`
	ClusterId       string                        `json:"cluster_id"`
	ImportCommand   string                        `json:"import_command"`
	Errors          []ImportResponseResourceError `json:"errors,omitempty"`
	GitPushDeferred bool                          `json:"git_push_deferred,omitempty"`
	GitPushMessage  string                        `json:"git_push_message,omitempty"`
	// OperationID is set only on an apply the platform accepted without
	// waiting (wait=false): the execution that records whether it was
	// applied or refused.
	OperationID string `json:"operation_id,omitempty"`
	// Warnings are the advisory findings on the state the apply stored, such
	// as new claims that need more storage than the Ankra Cloud account has
	// left. They never mean the apply was refused.
	Warnings []ValidationWarning `json:"warnings,omitempty"`
}

// TriggerReconcileResult mirrors the platform's reconcile response (openapi
// TriggerReconcileResult): the number of operations the manual reconcile
// planned. Zero is a success too - stored state was already in sync. The
// route works for every cluster kind; "imported" in its path is historical
// naming.
type TriggerReconcileResult struct {
	CreatedOperations int `json:"created_operations"`
}

func (c *Client) TriggerReconcile(ctx context.Context, clusterID string) (*TriggerReconcileResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/reconcile", c.BaseURL, neturl.PathEscape(clusterID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("reconcile failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result TriggerReconcileResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

// ClusterEnvironmentResult is what PATCH .../environment answers: the stored
// environment, and the stored criticality only when the request set one.
type ClusterEnvironmentResult struct {
	Environment string  `json:"environment"`
	Criticality *string `json:"criticality,omitempty"`
}

// AddonAutofixReasonRequiredErrorCode is the error_code of the platform's
// 422 when an environment write would leave the cluster where Ankra upgrades
// its add-ons on its own (the organisation's "Security fixes for add-ons"
// setting) and carried no reason. Nothing was changed: the same write with a
// reason, by an organisation owner or admin, goes through.
const AddonAutofixReasonRequiredErrorCode = "ADDON_AUTOFIX_REASON_REQUIRED"

// SetClusterEnvironment writes a cluster's environment label and, when
// criticality is not empty, the reporting level its insights are graded at,
// in one transaction - the route the portal's environment control uses. An
// empty criticality is not sent, which leaves the stored level as it is. A
// reason that is not empty is sent as the one line the platform keeps in the
// audit log when the write needs one (AddonAutofixReasonRequiredErrorCode).
// Like the reconcile route, it serves every cluster kind despite "imported"
// in its path.
func (c *Client) SetClusterEnvironment(ctx context.Context, clusterID string, environment string, criticality string, reason string) (*ClusterEnvironmentResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/environment", c.BaseURL, neturl.PathEscape(clusterID))
	payload := map[string]any{"environment": environment}
	if criticality != "" {
		payload["criticality"] = criticality
	}
	if reason != "" {
		payload["reason"] = reason
	}
	var result ClusterEnvironmentResult
	if err := c.sendJSONContext(ctx, http.MethodPatch, url, payload, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// ClusterDescriptionResult is the platform's answer to a description write:
// the description after the write and the one before. Changed is false when
// the cluster already carried it and nothing was written.
type ClusterDescriptionResult struct {
	ClusterID           string `json:"cluster_id" yaml:"cluster_id"`
	Description         string `json:"description" yaml:"description"`
	PreviousDescription string `json:"previous_description" yaml:"previous_description"`
	Changed             bool   `json:"changed" yaml:"changed"`
}

// SetClusterDescription sets a cluster's description; an empty description
// clears it. The platform trims surrounding whitespace and refuses more than
// 1000 characters.
func (c *Client) SetClusterDescription(ctx context.Context, clusterID string, description string) (*ClusterDescriptionResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/description", c.BaseURL, neturl.PathEscape(clusterID))
	var result ClusterDescriptionResult
	if sendError := c.sendJSONContext(ctx, http.MethodPatch, url, map[string]any{"description": description}, &result); sendError != nil {
		return nil, sendError
	}
	return &result, nil
}

// ClusterRenameResult is the platform's answer to a rename: the cluster's
// name after the write, the name it had before, and the GitOps directory it
// resolves to, which a rename never moves. Changed is false when the cluster
// already had the name and nothing was written.
type ClusterRenameResult struct {
	ClusterID    string `json:"cluster_id"`
	Name         string `json:"name"`
	PreviousName string `json:"previous_name"`
	IacDirectory string `json:"iac_directory"`
	Changed      bool   `json:"changed"`
}

// RenameCluster renames a cluster in place. The cluster id, its servers,
// node names, DNS zone and every id-keyed binding stay as they are.
func (c *Client) RenameCluster(ctx context.Context, clusterID string, newName string) (*ClusterRenameResult, error) {
	url := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/name", c.BaseURL, neturl.PathEscape(clusterID))
	var result ClusterRenameResult
	if sendError := c.sendJSONContext(ctx, http.MethodPatch, url, map[string]any{"name": newName}, &result); sendError != nil {
		return nil, sendError
	}
	return &result, nil
}

func (c *Client) ApplyCluster(ctx context.Context, clusterReq CreateImportClusterRequest, wait bool) (*ImportResponse, bool, error) {
	for i := range clusterReq.Spec.Stacks {
		if clusterReq.Spec.Stacks[i].Manifests == nil {
			clusterReq.Spec.Stacks[i].Manifests = make([]Manifest, 0)
		}
		if clusterReq.Spec.Stacks[i].Addons == nil {
			clusterReq.Spec.Stacks[i].Addons = make([]Addon, 0)
		}
	}
	payload, err := json.Marshal(clusterReq)
	if err != nil {
		return nil, false, fmt.Errorf("marshal request: %w", err)
	}

	endpoint := c.BaseURL + "/api/v1/clusters/import"
	var importResponse ImportResponse
	accepted, err := c.doJSONWriteRequestAccepted(ctx, http.MethodPost, endpoint, payload, wait, &importResponse)
	if err != nil {
		var deferred *gitPushDeferredError
		if errors.As(err, &deferred) {
			return &ImportResponse{
				GitPushDeferred: true,
				GitPushMessage:  deferred.deferral.Message,
			}, false, nil
		}
		return nil, false, err
	}
	if accepted != nil {
		if accepted.OperationID == "" {
			return nil, true, nil
		}
		return &ImportResponse{OperationID: accepted.OperationID}, true, nil
	}
	if len(importResponse.Errors) > 0 {
		return nil, false, fmt.Errorf("import failed: %v", importResponse.Errors)
	}
	return &importResponse, false, nil
}

type ValidateClusterRequest struct {
	Spec          CreateResourceSpec `json:"spec"`
	StrictSecrets bool               `json:"strict_secrets"`
}

type ValidationWarning struct {
	Kind     string `json:"kind" yaml:"kind"`
	Name     string `json:"name" yaml:"name"`
	Key      string `json:"key" yaml:"key"`
	Message  string `json:"message" yaml:"message"`
	Category string `json:"category" yaml:"category"`
}

// UnmarshalJSON reads a warning object, and also a bare string as a warning
// carrying only its message, so a write lane that answers its warnings as
// plain text still decodes.
func (warning *ValidationWarning) UnmarshalJSON(data []byte) error {
	var message string
	if json.Unmarshal(data, &message) == nil {
		*warning = ValidationWarning{Message: message}
		return nil
	}
	type validationWarningFields ValidationWarning
	var fields validationWarningFields
	if decodeError := json.Unmarshal(data, &fields); decodeError != nil {
		return decodeError
	}
	*warning = ValidationWarning(fields)
	return nil
}

type ValidateClusterResponse struct {
	Errors   []ImportResponseResourceError `json:"errors"`
	Warnings []ValidationWarning           `json:"warnings"`
}

// ValidateCluster runs the server-side validation that the offline checks
// cannot - chart existence in connected registries, plaintext-secret
// detection, and parent references against live cluster state. A non-empty
// clusterID validates the spec against that cluster's existing resources.
func (c *Client) ValidateCluster(ctx context.Context, spec CreateResourceSpec, strictSecrets bool, clusterID string) (*ValidateClusterResponse, error) {
	for i := range spec.Stacks {
		if spec.Stacks[i].Manifests == nil {
			spec.Stacks[i].Manifests = make([]Manifest, 0)
		}
		if spec.Stacks[i].Addons == nil {
			spec.Stacks[i].Addons = make([]Addon, 0)
		}
	}

	payload, err := json.Marshal(ValidateClusterRequest{Spec: spec, StrictSecrets: strictSecrets})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := c.BaseURL + "/api/v1/clusters/validate"
	if clusterID != "" {
		url += "?cluster_id=" + neturl.QueryEscape(clusterID)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, newUnexpectedResponseError("validation request failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var result ValidateClusterResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &result, nil
}

type stackDraftsRequest struct {
	Spec    stackDraftSpec `json:"spec"`
	Replace bool           `json:"replace"`
}

type stackDraftSpec struct {
	Stacks []Stack `json:"stacks"`
}

// StagedStackDraft is what happened to one stack of a staged file. DraftID is
// empty exactly when NoChange is true: the stack already matches the cluster's
// desired state, so no draft was kept. ReplacedDraftID names the draft a replace
// discarded, which can be set beside NoChange.
type StagedStackDraft struct {
	StackName       string `json:"stack_name"`
	DraftID         string `json:"draft_id"`
	NoChange        bool   `json:"no_change"`
	ReplacedDraftID string `json:"replaced_draft_id"`
}

// StackDraftsResult is the outcome of staging a file. Stacks holds one entry per
// stack of the file when it landed. Errors holds the refusals when it did not, and
// then nothing of the file was staged: the platform stages a file in one
// transaction.
type StackDraftsResult struct {
	Stacks []StagedStackDraft
	Errors []ImportResponseResourceError
}

// CreateStackDrafts stages every stack as a reviewable draft on an existing
// cluster in one transaction, without deploying anything. replace discards a
// stack's existing draft instead of being refused by it.
//
// A 404 is an error here, never "no change": this route says no change per stack on
// a 200, so a 404 means the cluster is not there or the platform does not have the
// route yet, and neither of those staged anything.
func (c *Client) CreateStackDrafts(ctx context.Context, clusterID string, stacks []Stack, replace bool) (*StackDraftsResult, error) {
	payload, err := json.Marshal(stackDraftsRequest{Spec: stackDraftSpec{Stacks: stacks}, Replace: replace})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/api/v1/clusters/%s/stacks/drafts", c.BaseURL, neturl.PathEscape(clusterID))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer closeBody(resp)

	body, err := readResponseBody(resp)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, newUnexpectedResponseErrorWithMessage(http.StatusNotFound, fmt.Sprintf(
			"nothing was staged: the platform did not find cluster %s, or it does not support staging a whole file yet (body: %s)",
			clusterID, redactedBodyForError(body, 200)))
	case resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusConflict:
		resourceErrors := stackDraftErrorsFromBody(body, stacks)
		if len(resourceErrors) == 0 {
			return nil, newUnexpectedResponseError("draft failed", resp.StatusCode, redactedBodyForError(body, 500))
		}
		return &StackDraftsResult{Errors: resourceErrors}, nil
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, newUnexpectedResponseError("draft request failed", resp.StatusCode, redactedBodyForError(body, 500))
	}

	var parsed struct {
		Stacks []StagedStackDraft `json:"stacks"`
	}
	if parseError := json.Unmarshal(body, &parsed); parseError != nil {
		return nil, fmt.Errorf("parse response: %w", parseError)
	}
	// A stack the answer never mentioned is not a stack that was staged.
	if len(parsed.Stacks) != len(stacks) {
		return nil, fmt.Errorf("the platform answered for %d stack(s) of a file of %d, so what it staged is unknown; check with 'ankra cluster stacks show-draft'",
			len(parsed.Stacks), len(stacks))
	}
	for _, staged := range parsed.Stacks {
		if staged.DraftID == "" && !staged.NoChange {
			return nil, fmt.Errorf("the platform answered for stack %q with neither a draft nor \"no change\", so what it staged is unknown; check with 'ankra cluster stacks show-draft'",
				staged.StackName)
		}
	}
	return &StackDraftsResult{Stacks: parsed.Stacks}, nil
}

// MoveClusterRequest names the organisation a cluster moves into.
type MoveClusterRequest struct {
	DestinationOrganisationID string `json:"destination_organisation_id"`
}

// MoveClusterDetached counts the source-organisation bindings the platform
// revoked or removed while moving the cluster.
type MoveClusterDetached struct {
	AccessGrants          int64   `json:"access_grants"`
	KubeTokens            int64   `json:"kube_tokens"`
	Subscriptions         int64   `json:"subscriptions"`
	NotificationMutes     int64   `json:"notification_mutes"`
	NotificationRoutes    int64   `json:"notification_routes"`
	ReportSchedules       int64   `json:"report_schedules"`
	TrustedActions        int64   `json:"trusted_actions"`
	GroupMemberships      int64   `json:"group_memberships"`
	PromotionLinks        int64   `json:"promotion_links"`
	RoleAssignments       int64   `json:"role_assignments"`
	PlatformResourceLinks int64   `json:"platform_resource_links"`
	ContextRepositories   int64   `json:"context_repositories"`
	GitopsRepository      *string `json:"gitops_repository"`
}

// MoveClusterResult is the platform's answer to a successful move.
type MoveClusterResult struct {
	ClusterID                   string              `json:"cluster_id"`
	ClusterName                 string              `json:"cluster_name"`
	SourceOrganisationID        string              `json:"source_organisation_id"`
	DestinationOrganisationID   string              `json:"destination_organisation_id"`
	DestinationOrganisationName string              `json:"destination_organisation_name"`
	Detached                    MoveClusterDetached `json:"detached"`
	SecretsRelocated            int                 `json:"secrets_relocated"`
	Warnings                    []string            `json:"warnings"`
}

// MoveClusterRefusedError is the platform's 409: a precondition the operator
// can act on (running operations, a name clash, a cluster mesh membership).
type MoveClusterRefusedError struct {
	Code      string   `json:"code"`
	Detail    string   `json:"detail"`
	Conflicts []string `json:"conflicts"`
}

func (e *MoveClusterRefusedError) Error() string {
	if e == nil {
		return ""
	}
	return e.Detail
}

// MoveCluster moves the cluster into another organisation the caller
// administers. A 403 surfaces as *PermissionDeniedError (exit 7), a 409 as
// *MoveClusterRefusedError, a 404 as the platform's detail.
func (c *Client) MoveCluster(ctx context.Context, clusterID string, destinationOrganisationID string) (*MoveClusterResult, error) {
	url := fmt.Sprintf("%s/api/v1/clusters/%s/move", c.BaseURL, neturl.PathEscape(clusterID))
	payload, marshalError := json.Marshal(MoveClusterRequest{DestinationOrganisationID: destinationOrganisationID})
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.Token)

	response, doError := c.HTTP.Do(request)
	if doError != nil {
		return nil, fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)

	body, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	switch response.StatusCode {
	case http.StatusOK:
		var result MoveClusterResult
		if unmarshalError := json.Unmarshal(body, &result); unmarshalError != nil {
			return nil, fmt.Errorf("decode response: %w", unmarshalError)
		}
		return &result, nil
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case http.StatusConflict:
		var refused MoveClusterRefusedError
		if unmarshalError := json.Unmarshal(body, &refused); unmarshalError == nil && refused.Detail != "" {
			return nil, &refused
		}
	}
	if denied := PermissionDeniedFromResponse(response.StatusCode, body); denied != nil {
		return nil, denied
	}
	if detail := detailFromBody(body); detail != "" {
		return nil, newUnexpectedResponseErrorWithMessage(response.StatusCode, detail)
	}
	return nil, newUnexpectedResponseError("move failed", response.StatusCode, redactedBodyForError(body, 500))
}
