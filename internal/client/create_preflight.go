package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

// The create preflight routes, one literal path per provider, so
// TestClusterRoutesAreRegistered checks each against the cluster's route
// census: a provider segment filled in at run time would be unverifiable there.
const (
	hetznerPreflightPath      = "/api/v1/clusters/hetzner/preflight"
	ovhPreflightPath          = "/api/v1/clusters/ovh/preflight"
	digitaloceanPreflightPath = "/api/v1/clusters/digitalocean/preflight"
	upcloudPreflightPath      = "/api/v1/clusters/upcloud/preflight"
	proxmoxPreflightPath      = "/api/v1/clusters/proxmox/preflight"
	morpheusPreflightPath     = "/api/v1/clusters/morpheus/preflight"
)

// CreatePreflightItem is one check of a create preflight: its key, "pass",
// "warn" (the platform could not make the check, and a create goes ahead
// without it) or "fail" (the create would be refused with this message), and
// what the check found.
type CreatePreflightItem struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// CreatePreflightResult is the answer of POST /clusters/<provider>/preflight
// for Hetzner, OVHcloud, DigitalOcean, UpCloud, Proxmox VE and HPE Morpheus:
// one item per check the create makes, in the create's order. CanProceed is
// false exactly when an item failed.
type CreatePreflightResult struct {
	CanProceed bool                  `json:"can_proceed"`
	Items      []CreatePreflightItem `json:"items"`
}

// PreflightHetznerCluster runs the Hetzner create's checks on request without
// creating anything.
func (c *Client) PreflightHetznerCluster(request CreateHetznerClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(hetznerPreflightPath, request)
}

// PreflightOvhCluster runs the OVHcloud create's checks on request without
// creating anything.
func (c *Client) PreflightOvhCluster(request CreateOvhClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(ovhPreflightPath, request)
}

// PreflightDigitaloceanCluster runs the DigitalOcean create's checks on
// request without creating anything.
func (c *Client) PreflightDigitaloceanCluster(request CreateDigitaloceanClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(digitaloceanPreflightPath, request)
}

// PreflightUpcloudCluster runs the UpCloud create's checks on request without
// creating anything.
func (c *Client) PreflightUpcloudCluster(request CreateUpcloudClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(upcloudPreflightPath, request)
}

// PreflightProxmoxCluster runs the Proxmox VE create's checks on request
// without creating anything.
func (c *Client) PreflightProxmoxCluster(request CreateProxmoxClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(proxmoxPreflightPath, request)
}

// PreflightMorpheusCluster runs the HPE Morpheus create's checks on request
// without creating anything.
func (c *Client) PreflightMorpheusCluster(request CreateMorpheusClusterRequest) (*CreatePreflightResult, error) {
	return c.preflightProviderCluster(morpheusPreflightPath, request)
}

// preflightProviderCluster posts a create request body to the provider's
// preflight route, path. A refusal of the request itself (an invalid body, a
// missing permission) is an error; a check the create would fail is an item
// of the answer, not an error.
func (c *Client) preflightProviderCluster(path string, request interface{}) (*CreatePreflightResult, error) {
	endpoint := c.BaseURL + path
	payload, marshalError := json.Marshal(request)
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}

	httpRequest, requestError := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+c.Token)

	httpResponse, sendError := c.HTTP.Do(httpRequest)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(httpResponse)

	body, readError := readResponseBody(httpResponse)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if httpResponse.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseError("preflight failed", httpResponse.StatusCode, redactedBodyForError(body, 500))
	}

	var result CreatePreflightResult
	if decodeError := json.Unmarshal(body, &result); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	return &result, nil
}
