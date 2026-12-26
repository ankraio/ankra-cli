package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ArgocdPreflightBlocker is one reason the platform refuses to move a
// cluster off ArgoCD. Kind "warning" is a warning that was not accepted.
type ArgocdPreflightBlocker struct {
	Kind            string  `json:"kind" yaml:"kind"`
	Message         string  `json:"message" yaml:"message"`
	AddonResourceID *string `json:"addon_resource_id" yaml:"addon_resource_id"`
}

// ArgocdPreflightAddon is an add-on that still runs on ArgoCD.
type ArgocdPreflightAddon struct {
	AddonName     string   `json:"addon_name" yaml:"addon_name"`
	CurrentEngine string   `json:"current_engine" yaml:"current_engine"`
	Namespace     *string  `json:"namespace" yaml:"namespace"`
	ChartName     *string  `json:"chart_name" yaml:"chart_name"`
	ChartVersion  *string  `json:"chart_version" yaml:"chart_version"`
	IsMigratable  bool     `json:"is_migratable" yaml:"is_migratable"`
	Warnings      []string `json:"warnings" yaml:"warnings"`
	Blockers      []string `json:"blockers" yaml:"blockers"`
}

// ArgocdScanExecution is the latest run of the ArgoCD application scan.
type ArgocdScanExecution struct {
	ExecutionID  string  `json:"execution_id" yaml:"execution_id"`
	Status       string  `json:"status" yaml:"status"`
	ErrorExcerpt *string `json:"error_excerpt" yaml:"error_excerpt"`
}

// ArgocdPreflight is what a decommission would do to the cluster now and
// what stands in its way.
type ArgocdPreflight struct {
	RawDocument `json:"-" yaml:"-"`

	ClusterID                string                   `json:"cluster_id" yaml:"cluster_id"`
	AddonsOnArgocd           []ArgocdPreflightAddon   `json:"addons_on_argocd" yaml:"addons_on_argocd"`
	Blockers                 []ArgocdPreflightBlocker `json:"blockers" yaml:"blockers"`
	Warnings                 []string                 `json:"warnings" yaml:"warnings"`
	ArgocdResourcePresent    bool                     `json:"argocd_resource_present" yaml:"argocd_resource_present"`
	ArgoUserResourcePresent  bool                     `json:"argo_user_resource_present" yaml:"argo_user_resource_present"`
	ForeignApplicationCount  *int                     `json:"foreign_application_count" yaml:"foreign_application_count"`
	ScanAgeSeconds           *int                     `json:"scan_age_seconds" yaml:"scan_age_seconds"`
	LastScanExecution        *ArgocdScanExecution     `json:"last_scan_execution" yaml:"last_scan_execution"`
	EstimatedDurationSeconds int                      `json:"estimated_duration_seconds" yaml:"estimated_duration_seconds"`
}

// ArgocdScan is the answer to a scan request: the scheduled run, or for a
// sandbox cluster the empty scan recorded at once.
type ArgocdScan struct {
	ExecutionID  string `json:"execution_id,omitempty" yaml:"execution_id,omitempty"`
	StepID       string `json:"step_id,omitempty" yaml:"step_id,omitempty"`
	Sandbox      bool   `json:"sandbox,omitempty" yaml:"sandbox,omitempty"`
	ForeignCount int    `json:"foreign_count,omitempty" yaml:"foreign_count,omitempty"`
}

// ArgocdAddonMigration is one add-on the decommission moves to Ankra's
// engine.
type ArgocdAddonMigration struct {
	AddonName       string `json:"addon_name" yaml:"addon_name"`
	AddonResourceID string `json:"addon_resource_id" yaml:"addon_resource_id"`
	StepID          string `json:"step_id" yaml:"step_id"`
}

// ArgocdDecommission is the scheduled decommission run, or
// AlreadyDecommissioned when nothing was left to do.
type ArgocdDecommission struct {
	RawDocument `json:"-" yaml:"-"`

	ExecutionID           string                 `json:"execution_id,omitempty" yaml:"execution_id,omitempty"`
	AddonMigrations       []ArgocdAddonMigration `json:"addon_migrations,omitempty" yaml:"addon_migrations,omitempty"`
	AlreadyDecommissioned bool                   `json:"already_decommissioned,omitempty" yaml:"already_decommissioned,omitempty"`
	ClusterDefaultEngine  string                 `json:"cluster_default_engine,omitempty" yaml:"cluster_default_engine,omitempty"`
}

// ClusterDeploymentEngine is the engine new add-ons of a cluster deploy with.
type ClusterDeploymentEngine struct {
	ClusterID               string `json:"cluster_id" yaml:"cluster_id"`
	DefaultDeploymentEngine string `json:"default_deployment_engine" yaml:"default_deployment_engine"`
}

// ArgocdRefusedError is a decommission or an engine switch the platform's
// own checks refused, with every reason. Nothing was changed.
type ArgocdRefusedError struct {
	Message  string
	Blockers []ArgocdPreflightBlocker
}

func (refused *ArgocdRefusedError) Error() string {
	message := refused.Message
	for _, blocker := range refused.Blockers {
		message += "\n  - " + blocker.Message
	}
	return message
}

type argocdDecommissionRequest struct {
	AllowWarnings bool `json:"allow_warnings"`
}

type clusterDeploymentEngineRequest struct {
	Engine string `json:"engine"`
}

// GetArgocdPreflight reads the decommission preflight
// (GET /api/v1/org/clusters/imported/{cluster_id}/decommission-argocd/preflight).
// The platform serves it to a personal token with no scopes and no project
// pin, and refuses any narrower token with 403.
func (c *Client) GetArgocdPreflight(ctx context.Context, clusterID string) (*ArgocdPreflight, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/decommission-argocd/preflight", c.BaseURL, url.PathEscape(clusterID))
	var preflight ArgocdPreflight
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &preflight); getError != nil {
		return nil, getError
	}
	return &preflight, nil
}

// StartArgocdScan schedules the scan for ArgoCD applications Ankra did not
// create, which the preflight reads. 409 while one is running.
func (c *Client) StartArgocdScan(ctx context.Context, clusterID string) (*ArgocdScan, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/decommission-argocd/preflight/scan", c.BaseURL, url.PathEscape(clusterID))
	var scan ArgocdScan
	if postError := c.sendJSONContext(ctx, http.MethodPost, requestURL, nil, &scan); postError != nil {
		return nil, postError
	}
	return &scan, nil
}

// DecommissionArgocd starts the run that moves the cluster's add-ons from
// ArgoCD to Ankra's engine. The platform runs the preflight again and answers
// an *ArgocdRefusedError when it blocks.
func (c *Client) DecommissionArgocd(ctx context.Context, clusterID string, allowWarnings bool) (*ArgocdDecommission, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/decommission-argocd", c.BaseURL, url.PathEscape(clusterID))
	var decommission ArgocdDecommission
	if postError := c.sendArgocdWrite(ctx, http.MethodPost, requestURL,
		argocdDecommissionRequest{AllowWarnings: allowWarnings}, &decommission); postError != nil {
		return nil, postError
	}
	return &decommission, nil
}

// SetClusterDeploymentEngine sets the engine new add-ons deploy with. The
// platform answers an *ArgocdRefusedError while add-ons still run on ArgoCD.
func (c *Client) SetClusterDeploymentEngine(ctx context.Context, clusterID string, engine string) (*ClusterDeploymentEngine, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/default-deployment-engine", c.BaseURL, url.PathEscape(clusterID))
	var stored ClusterDeploymentEngine
	if putError := c.sendArgocdWrite(ctx, http.MethodPut, requestURL,
		clusterDeploymentEngineRequest{Engine: engine}, &stored); putError != nil {
		return nil, putError
	}
	return &stored, nil
}

// sendArgocdWrite sends one ArgoCD write. Its refusals carry an object under
// detail rather than a sentence, so that document is read before the shared
// error mapping sees the answer.
func (c *Client) sendArgocdWrite(ctx context.Context, method string, requestURL string, payload any, target any) error {
	encoded, marshalError := json.Marshal(payload)
	if marshalError != nil {
		return fmt.Errorf("marshal request: %w", marshalError)
	}
	request, requestError := http.NewRequestWithContext(ctx, method, requestURL, bytes.NewReader(encoded))
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	statusCode, body, exchangeError := c.exchangeAuthenticated(c.HTTP, request)
	if exchangeError != nil {
		return exchangeError
	}
	if statusCode == http.StatusBadRequest || statusCode == http.StatusConflict {
		if refusal := argocdRefusalFromBody(body); refusal != nil {
			return refusal
		}
	}
	if responseError := errorFromResponse(statusCode, body); responseError != nil {
		return responseError
	}
	if decodeError := decodeKeepingRawDocument(body, target); decodeError != nil {
		return fmt.Errorf("parse response: %w", decodeError)
	}
	return nil
}

// argocdRefusalFromBody reads {"detail": {"message", "blockers"}}, whose
// blockers are objects from the decommission and sentences from the engine
// switch. nil when the body is any other shape.
func argocdRefusalFromBody(body []byte) *ArgocdRefusedError {
	var refusal struct {
		Detail struct {
			Message  string            `json:"message"`
			Blockers []json.RawMessage `json:"blockers"`
		} `json:"detail"`
	}
	if json.Unmarshal(body, &refusal) != nil || refusal.Detail.Message == "" {
		return nil
	}
	refused := &ArgocdRefusedError{Message: refusal.Detail.Message}
	for _, raw := range refusal.Detail.Blockers {
		var blocker ArgocdPreflightBlocker
		if json.Unmarshal(raw, &blocker) != nil {
			var message string
			if json.Unmarshal(raw, &message) != nil {
				message = string(raw)
			}
			blocker = ArgocdPreflightBlocker{Message: message}
		}
		refused.Blockers = append(refused.Blockers, blocker)
	}
	return refused
}
