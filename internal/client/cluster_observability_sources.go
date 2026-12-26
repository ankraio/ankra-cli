package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ObservabilitySourceCredential is a credential a connection test uses once
// and the platform does not store. AuthScheme is for log stores only.
type ObservabilitySourceCredential struct {
	Token      string `json:"token,omitempty"`
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	AuthScheme string `json:"auth_scheme,omitempty"`
}

// ObservabilitySourceTest describes a metrics source or a log store to test.
// Provider and IndexPattern are for log stores only.
type ObservabilitySourceTest struct {
	Provider       string                         `json:"provider,omitempty"`
	Endpoint       string                         `json:"endpoint,omitempty"`
	CredentialName string                         `json:"credential_name,omitempty"`
	TenantID       string                         `json:"tenant_id,omitempty"`
	IndexPattern   string                         `json:"index_pattern,omitempty"`
	Credential     *ObservabilitySourceCredential `json:"credential,omitempty"`
	VerifySSL      *bool                          `json:"verify_ssl,omitempty"`
}

// ObservabilitySourceProbe is the outcome of a test. A refused or failed probe
// answers 200 with OK false.
type ObservabilitySourceProbe struct {
	OK                 bool   `json:"ok" yaml:"ok"`
	Message            string `json:"message" yaml:"message"`
	SampleCount        *int   `json:"sample_count,omitempty" yaml:"sample_count,omitempty"`
	ErrorCode          string `json:"error_code,omitempty" yaml:"error_code,omitempty"`
	UpstreamStatusCode *int   `json:"upstream_status_code,omitempty" yaml:"upstream_status_code,omitempty"`
}

// ObservabilityRemoval says when a source, a credential or a viewer was
// removed. Name is set for a credential.
type ObservabilityRemoval struct {
	Name                string `json:"name,omitempty" yaml:"name,omitempty"`
	MarkedForDeletionAt string `json:"marked_for_deletion_at" yaml:"marked_for_deletion_at"`
}

// ClusterLogSource is a cluster's registered log store, without its secrets.
type ClusterLogSource struct {
	RawDocument `json:"-" yaml:"-"`

	Provider       string  `json:"provider"`
	Endpoint       string  `json:"endpoint"`
	State          string  `json:"state"`
	TenantID       *string `json:"tenant_id"`
	IndexPattern   *string `json:"index_pattern"`
	VerifySSL      bool    `json:"verify_ssl"`
	CredentialName *string `json:"credential_name"`
}

// DetectedLogSource is the log store Ankra found on the cluster. A nil
// CanConnect means the platform could not check it.
type DetectedLogSource struct {
	RawDocument `json:"-" yaml:"-"`

	CanConnect *bool `json:"can_connect"`
	Candidate  *struct {
		Fingerprint      string `json:"fingerprint"`
		Provider         string `json:"provider"`
		EndpointHost     string `json:"endpoint_host"`
		ServiceName      string `json:"service_name"`
		ServiceNamespace string `json:"service_namespace"`
		AddonName        string `json:"addon_name"`
	} `json:"candidate"`
	ConnectBlockedReason *string `json:"connect_blocked_reason"`
	ExistingSource       *struct {
		Provider     string `json:"provider"`
		EndpointHost string `json:"endpoint_host"`
	} `json:"existing_source"`
}

// ConnectedLogSource is the detected log store once it is registered.
type ConnectedLogSource struct {
	RawDocument `json:"-" yaml:"-"`

	Provider     string `json:"provider"`
	EndpointHost string `json:"endpoint_host"`
}

// ExternalLogViewer is the link to the log viewer a team uses beside Ankra.
type ExternalLogViewer struct {
	URLTemplate string `json:"url_template" yaml:"url_template"`
	DisplayName string `json:"display_name" yaml:"display_name"`
}

type connectDetectedLogSourceRequest struct {
	Fingerprint string `json:"fingerprint"`
}

func (c *Client) removeObservability(ctx context.Context, requestURL string) (*ObservabilityRemoval, error) {
	var removal ObservabilityRemoval
	if deleteError := c.sendJSONContext(ctx, http.MethodDelete, requestURL, nil, &removal); deleteError != nil {
		return nil, deleteError
	}
	return &removal, nil
}

func (c *Client) testObservabilitySource(ctx context.Context, requestURL string, test ObservabilitySourceTest) (*ObservabilitySourceProbe, error) {
	var probe ObservabilitySourceProbe
	if postError := c.sendJSONContext(ctx, http.MethodPost, requestURL, test, &probe); postError != nil {
		return nil, postError
	}
	return &probe, nil
}

// TestClusterMetricsSource queries a metrics source through the cluster's
// agent. Nothing is stored.
func (c *Client) TestClusterMetricsSource(ctx context.Context, clusterID string, test ObservabilitySourceTest) (*ObservabilitySourceProbe, error) {
	return c.testObservabilitySource(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/metrics-source/test", c.BaseURL, url.PathEscape(clusterID)), test)
}

// RemoveClusterMetricsSource removes the metrics source; its credentials stay.
func (c *Client) RemoveClusterMetricsSource(ctx context.Context, clusterID string) (*ObservabilityRemoval, error) {
	return c.removeObservability(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/metrics-source", c.BaseURL, url.PathEscape(clusterID)))
}

// DeleteClusterMetricsCredential deletes one stored metrics source credential.
func (c *Client) DeleteClusterMetricsCredential(ctx context.Context, clusterID string, credentialName string) (*ObservabilityRemoval, error) {
	return c.removeObservability(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/prometheus-credential/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(credentialName)))
}

// GetClusterLogSource reads the cluster's registered log store.
func (c *Client) GetClusterLogSource(ctx context.Context, clusterID string) (*ClusterLogSource, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-source", c.BaseURL, url.PathEscape(clusterID))
	var source ClusterLogSource
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &source); getError != nil {
		return nil, getError
	}
	return &source, nil
}

// TestClusterLogSource queries a log store through the cluster's agent.
// Nothing is stored.
func (c *Client) TestClusterLogSource(ctx context.Context, clusterID string, test ObservabilitySourceTest) (*ObservabilitySourceProbe, error) {
	return c.testObservabilitySource(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-source/test", c.BaseURL, url.PathEscape(clusterID)), test)
}

// RemoveClusterLogSource removes the log source; its credentials stay.
func (c *Client) RemoveClusterLogSource(ctx context.Context, clusterID string) (*ObservabilityRemoval, error) {
	return c.removeObservability(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-source", c.BaseURL, url.PathEscape(clusterID)))
}

// DeleteClusterLogCredential deletes one stored log store credential.
func (c *Client) DeleteClusterLogCredential(ctx context.Context, clusterID string, credentialName string) (*ObservabilityRemoval, error) {
	return c.removeObservability(ctx, fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-credential/%s", c.BaseURL, url.PathEscape(clusterID), url.PathEscape(credentialName)))
}

// GetDetectedClusterLogSource reads the log store Ankra found on the cluster.
func (c *Client) GetDetectedClusterLogSource(ctx context.Context, clusterID string) (*DetectedLogSource, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-source/detected", c.BaseURL, url.PathEscape(clusterID))
	var detected DetectedLogSource
	if getError := c.sendJSONContext(ctx, http.MethodGet, requestURL, nil, &detected); getError != nil {
		return nil, getError
	}
	return &detected, nil
}

// ConnectDetectedClusterLogSource registers the detected log store with this
// fingerprint. The platform refuses a candidate that changed since with 409.
func (c *Client) ConnectDetectedClusterLogSource(ctx context.Context, clusterID string, fingerprint string) (*ConnectedLogSource, error) {
	requestURL := fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/log-source/connect-detected", c.BaseURL, url.PathEscape(clusterID))
	var connected ConnectedLogSource
	if postError := c.sendJSONContext(ctx, http.MethodPost, requestURL, connectDetectedLogSourceRequest{Fingerprint: fingerprint}, &connected); postError != nil {
		return nil, postError
	}
	return &connected, nil
}

func externalLogViewerURL(baseURL string, clusterID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/imported/%s/external-log-viewer", baseURL, url.PathEscape(clusterID))
}

// GetExternalLogViewer reads the cluster's log viewer link. The platform
// serves it to a personal token with no scopes and no project pin, and
// refuses any narrower token with 403.
func (c *Client) GetExternalLogViewer(ctx context.Context, clusterID string) (*ExternalLogViewer, error) {
	var viewer ExternalLogViewer
	if getError := c.sendJSONContext(ctx, http.MethodGet, externalLogViewerURL(c.BaseURL, clusterID), nil, &viewer); getError != nil {
		return nil, getError
	}
	return &viewer, nil
}

// SetExternalLogViewer sets the cluster's log viewer link.
func (c *Client) SetExternalLogViewer(ctx context.Context, clusterID string, viewer ExternalLogViewer) (*ExternalLogViewer, error) {
	var stored ExternalLogViewer
	if putError := c.sendJSONContext(ctx, http.MethodPut, externalLogViewerURL(c.BaseURL, clusterID), viewer, &stored); putError != nil {
		return nil, putError
	}
	return &stored, nil
}

// RemoveExternalLogViewer removes the cluster's log viewer link.
func (c *Client) RemoveExternalLogViewer(ctx context.Context, clusterID string) (*ObservabilityRemoval, error) {
	return c.removeObservability(ctx, externalLogViewerURL(c.BaseURL, clusterID))
}
