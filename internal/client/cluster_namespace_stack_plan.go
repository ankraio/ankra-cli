package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// NamespaceStackPlanRequest chooses what a namespace Stack plan covers: the
// namespaces, the suggested Stacks (none plans every one) and the answers to
// the plan's questions.
type NamespaceStackPlanRequest struct {
	Namespaces []string               `json:"namespaces"`
	Stacks     []string               `json:"stacks,omitempty"`
	Answers    *NamespaceStackAnswers `json:"answers,omitempty"`
}

// The answers a plan takes for a Helm release.
const (
	NamespaceStackCarryRelease    = "carry"
	NamespaceStackLeaveReleaseOut = "leave_out"
)

// NamespaceStackAnswers answers a plan's questions. ChartSources and Releases
// are keyed by release, as "namespace/name"; TypesLeftOut holds the ids of
// the type_not_read questions answered with leaving the type out, and
// Parameters the ids of the suggested parameters to accept.
type NamespaceStackAnswers struct {
	ChartSources map[string]NamespaceStackChartSource `json:"chart_sources,omitempty"`
	Releases     map[string]string                    `json:"releases,omitempty"`
	TypesLeftOut []string                             `json:"types_left_out,omitempty"`
	Parameters   []string                             `json:"parameters,omitempty"`
}

// NamespaceStackChartSource is the connected Helm registry a release's chart
// comes from.
type NamespaceStackChartSource struct {
	RegistryName string `json:"registry_name"`
	RegistryURL  string `json:"registry_url"`
	ChartVersion string `json:"chart_version,omitempty"`
	Evidence     string `json:"evidence,omitempty"`
}

// NamespaceStackPlan is POST /api/v1/clusters/{cluster_id}/namespace-stack-plan:
// what each Stack the chosen namespaces suggest would hold, the questions the
// plan cannot answer alone, and PlanDigest, which names exactly this plan. It
// declares what the CLI prints; structured output prints the platform's whole
// answer.
type NamespaceStackPlan struct {
	RawDocument `json:"-" yaml:"-"`
	ClusterID   string    `json:"cluster_id"`
	Namespaces  []string  `json:"namespaces"`
	ReadAt      time.Time `json:"read_at"`
	// TakeOverOffered is whether the organisation may take the plan's
	// releases over; a platform that does not say so does not offer it.
	TakeOverOffered bool                          `json:"take_over_offered"`
	PlanDigest      string                        `json:"plan_digest"`
	Ready           bool                          `json:"ready"`
	Stacks          []NamespaceStackPlanStack     `json:"stacks"`
	Secrets         []NamespaceStackPlanSecret    `json:"secrets"`
	Questions       []NamespaceStackPlanQuestion  `json:"questions"`
	Parameters      []NamespaceStackPlanParameter `json:"parameters"`
	NotRead         []NamespaceInventoryTypeNote  `json:"not_read"`
}

// NamespaceStackPlanParameter is a value of this cluster the plan suggests
// turning into a parameter, such as a hostname.
type NamespaceStackPlanParameter struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Accepted bool   `json:"accepted"`
}

// NamespaceStackPlanStack is one Stack of the plan.
type NamespaceStackPlanStack struct {
	Name      string                       `json:"name"`
	Reason    string                       `json:"reason"`
	Addons    []NamespaceStackPlanAddon    `json:"addons"`
	Manifests []NamespaceStackPlanManifest `json:"manifests"`
}

// NamespaceStackPlanAddon is one add-on of a planned Stack and the Helm
// release it comes from. Source is nil until the registry is known. Revision
// is the release revision whose values the plan holds, the one a take-over
// consents to.
type NamespaceStackPlanAddon struct {
	Name         string                     `json:"name"`
	Namespace    string                     `json:"namespace"`
	ChartName    string                     `json:"chart_name"`
	ChartVersion string                     `json:"chart_version"`
	Source       *NamespaceStackChartSource `json:"source"`
	Revision     int                        `json:"revision"`
	Release      NamespaceStackPlanRelease  `json:"release"`
}

// NamespaceStackPlanRelease is the running Helm release an add-on comes from.
type NamespaceStackPlanRelease struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
}

// NamespaceStackPlanManifest is one manifest of a planned Stack, named by the
// object it declares.
type NamespaceStackPlanManifest struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
}

// NamespaceStackPlanSecret is one place in the plan that holds a secret. The
// platform names the place and never answers the value.
type NamespaceStackPlanSecret struct {
	ID         string `json:"id"`
	Stack      string `json:"stack"`
	Member     string `json:"member"`
	MemberKind string `json:"member_kind"`
	Path       string `json:"path"`
}

// NamespaceStackPlanQuestion is something the plan cannot decide alone. A
// plan with an open blocking question is not ready.
type NamespaceStackPlanQuestion struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Target   string   `json:"target"`
	Question string   `json:"question"`
	Proposed string   `json:"proposed,omitempty"`
	Choices  []string `json:"choices"`
	Blocking bool     `json:"blocking"`
}

// GetNamespaceStackPlan makes the plan of the Stacks the chosen namespaces
// suggest. It changes nothing. The platform reads every object and release of
// the namespaces to answer, which can take longer than an ordinary read.
func (c *Client) GetNamespaceStackPlan(ctx context.Context, clusterID string, request NamespaceStackPlanRequest) (*NamespaceStackPlan, error) {
	var plan NamespaceStackPlan
	planURL := fmt.Sprintf("%s/api/v1/clusters/%s/namespace-stack-plan", c.BaseURL, url.PathEscape(clusterID))
	if planError := c.sendJSONSlow(ctx, http.MethodPost, planURL, request, &plan); planError != nil {
		return nil, planError
	}
	return &plan, nil
}

// NamespaceStackTakeOverRequest takes over the Helm releases of the plan
// PlanDigest names. Releases names every release the plan holds, once each,
// at the revision reviewed; the platform refuses anything else.
type NamespaceStackTakeOverRequest struct {
	NamespaceStackPlanRequest
	PlanDigest string                         `json:"plan_digest"`
	Releases   []NamespaceStackReleaseConsent `json:"releases"`
}

// NamespaceStackReleaseConsent is one Helm release a person agreed to have
// taken over, at the revision they reviewed.
type NamespaceStackReleaseConsent struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Revision  int    `json:"revision"`
}

// What became of one Stack of a take-over.
const (
	TakeOverDone         = "taken_over"
	TakeOverRefused      = "refused"
	TakeOverFailed       = "failed"
	TakeOverUnknown      = "unknown"
	TakeOverNotAttempted = "not_attempted"
)

// NamespaceStackTakeOver is POST
// /api/v1/clusters/{cluster_id}/namespace-stack-take-over: what became of
// each Stack. Detail is set only when the write stopped before the last one.
type NamespaceStackTakeOver struct {
	RawDocument  `json:"-" yaml:"-"`
	ClusterID    string                        `json:"cluster_id"`
	PlanDigest   string                        `json:"plan_digest"`
	Stacks       []NamespaceStackTakenOver     `json:"stacks"`
	StaysOutside []NamespaceStackOutsideObject `json:"stays_outside"`
	Detail       string                        `json:"detail,omitempty"`
}

// NamespaceStackTakenOver is one Stack of a take-over. Refusal is set when it
// was refused, Failure when it failed, is unknown or was not attempted.
type NamespaceStackTakenOver struct {
	Stack         string                       `json:"stack"`
	Outcome       string                       `json:"outcome"`
	Releases      []NamespaceStackTakenRelease `json:"releases"`
	SecretsStored int                          `json:"secrets_stored"`
	CommitURL     *string                      `json:"commit_url"`
	GitPush       *NamespaceStackTakeOverPush  `json:"git_push,omitempty"`
	Warnings      []string                     `json:"warnings"`
	Refusal       string                       `json:"refusal,omitempty"`
	Failure       string                       `json:"failure,omitempty"`
}

// NamespaceStackTakenRelease is one release of a taken-over Stack and the
// add-on it is in it.
type NamespaceStackTakenRelease struct {
	NamespaceStackReleaseConsent
	Addon string `json:"addon"`
}

// NamespaceStackTakeOverPush is the push of a Stack to the cluster's Git
// repository: pending while it runs after the answer, failed with why.
type NamespaceStackTakeOverPush struct {
	State       string `json:"state"`
	ExecutionID string `json:"execution_id,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// NamespaceStackOutsideObject is an object of the plan no Helm release
// installed, which a take-over leaves as it is.
type NamespaceStackOutsideObject struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// TakeOverNamespaceStacks takes the releases of a reviewed plan over. An
// answer whose Detail is set stopped before the last Stack: it comes with a
// nil error, because what became of each Stack is in it. A request nobody
// answered is a WriteOutcomeUnknownError: the releases may have been taken
// over.
func (c *Client) TakeOverNamespaceStacks(ctx context.Context, clusterID string, request NamespaceStackTakeOverRequest) (*NamespaceStackTakeOver, error) {
	encoded, marshalError := json.Marshal(request)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}
	takeOverURL := fmt.Sprintf("%s/api/v1/clusters/%s/namespace-stack-take-over", c.BaseURL, url.PathEscape(clusterID))
	httpRequest, requestError := http.NewRequestWithContext(ctx, http.MethodPost, takeOverURL, bytes.NewReader(encoded))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.httpClientForSlowWrite(), httpRequest)
	if exchangeError != nil {
		return nil, unknownOutcome(exchangeError, takeOverOperation, takeOverVerifyCommand, takeOverRetryConsequence)
	}
	if statusCode == http.StatusOK || statusCode == http.StatusInternalServerError {
		var taken NamespaceStackTakeOver
		decodeError := decodeKeepingRawDocument(body, &taken)
		if decodeError == nil && (statusCode == http.StatusOK || len(taken.Stacks) > 0) {
			return &taken, nil
		}
		if statusCode == http.StatusOK {
			return nil, takeOverOutcomeUnknown(fmt.Errorf("parse response: %w", decodeError))
		}
	}
	responseError := errorFromResponse(statusCode, body)
	if responseError == nil {
		responseError = newUnexpectedResponseError("request failed", statusCode, redactedBodyForError(body, 500))
	}
	// A gateway that gave up answers for the platform, not from it.
	if (statusCode == http.StatusBadGateway || statusCode == http.StatusGatewayTimeout) && detailFromBody(body) == "" {
		return nil, takeOverOutcomeUnknown(responseError)
	}
	return nil, responseError
}

// takeOverOutcomeUnknown is a take-over whose answer could not be read, so
// the releases may have been taken over.
func takeOverOutcomeUnknown(cause error) error {
	return &WriteOutcomeUnknownError{Operation: takeOverOperation, VerifyCommand: takeOverVerifyCommand,
		RetryConsequence: takeOverRetryConsequence, Cause: cause}
}

// How a take-over nobody answered is reported (WriteOutcomeUnknownError).
const (
	takeOverOperation        = "take the Helm releases over"
	takeOverVerifyCommand    = "ankra cluster inventory --namespace <namespace>"
	takeOverRetryConsequence = "be refused, because the plan has changed,"
)

// HelmUpgradePreviewRequest names the connected registry the chart comes from
// and, optionally, the version to try; empty tries the version that runs.
type HelmUpgradePreviewRequest struct {
	RegistryName string `json:"registry_name"`
	RegistryURL  string `json:"registry_url"`
	ChartVersion string `json:"chart_version,omitempty"`
}

// HelmUpgradePreview is POST
// .../kubernetes/helm/releases/{namespace}/{name}/upgrade-preview: what an
// upgrade of the release would do, tried on the cluster as a dry run.
type HelmUpgradePreview struct {
	RawDocument        `json:"-" yaml:"-"`
	Revision           int                       `json:"revision"`
	ChartName          string                    `json:"chart_name"`
	ChartVersion       string                    `json:"chart_version"`
	ChangesApplyMethod bool                      `json:"changes_apply_method"`
	Hooks              []HelmUpgradeHook         `json:"hooks"`
	Objects            HelmUpgradePreviewObjects `json:"objects"`
}

// HelmUpgradeHook is a hook the upgrade would run.
type HelmUpgradeHook struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Events []string `json:"events"`
}

// HelmUpgradePreviewObjects is what the upgrade would do to the release's
// objects. Truncated means the lists do not hold everything.
type HelmUpgradePreviewObjects struct {
	Changes      []HelmUpgradeObjectChange    `json:"changes"`
	Refusals     []HelmUpgradeObjectRefusal   `json:"refusals"`
	Unchecked    []HelmUpgradeUncheckedObject `json:"unchecked"`
	CheckedCount int                          `json:"checked_count"`
	Truncated    bool                         `json:"is_truncated"`
}

// HelmUpgradeObject names one object of the release.
type HelmUpgradeObject struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// HelmUpgradeObjectChange is one object the upgrade would create, update or
// delete. Fields may hold fewer than FieldCount.
type HelmUpgradeObjectChange struct {
	HelmUpgradeObject
	Action       string                   `json:"action"`
	RestartsPods bool                     `json:"restarts_pods"`
	Generated    bool                     `json:"generated"`
	FieldCount   int                      `json:"field_count"`
	Fields       []HelmUpgradeFieldChange `json:"fields"`
}

// HelmUpgradeFieldChange is one field the upgrade would add, change or
// remove. From and To are nil for a value the platform does not show.
type HelmUpgradeFieldChange struct {
	Path      string   `json:"path"`
	Action    string   `json:"action"`
	From      any      `json:"from"`
	To        any      `json:"to"`
	Managers  []string `json:"managers"`
	Generated bool     `json:"generated"`
}

// HelmUpgradeObjectRefusal is an object the cluster refused the change for.
type HelmUpgradeObjectRefusal struct {
	HelmUpgradeObject
	StatusCode int      `json:"status_code"`
	Reason     string   `json:"reason"`
	Fields     []string `json:"fields"`
}

// HelmUpgradeUncheckedObject is an object that could not be tried, so what
// the upgrade would do to it is not known.
type HelmUpgradeUncheckedObject struct {
	HelmUpgradeObject
	Reason string `json:"reason"`
}

// PreviewHelmReleaseUpgrade tries an upgrade of a Helm release on the cluster
// as a dry run and changes nothing. The cluster's agent fetches the chart and
// asks the Kubernetes API about every object, which can take a few minutes.
func (c *Client) PreviewHelmReleaseUpgrade(ctx context.Context, clusterID, namespace, releaseName string, request HelmUpgradePreviewRequest) (*HelmUpgradePreview, error) {
	var preview HelmUpgradePreview
	if previewError := c.sendJSONSlow(ctx, http.MethodPost, c.helmReleaseURL(clusterID, namespace, releaseName)+"/upgrade-preview", request, &preview); previewError != nil {
		return nil, previewError
	}
	return &preview, nil
}
