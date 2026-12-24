package client

import (
	"context"
	"net/http"
	neturl "net/url"
)

// PagesDeploymentHeld is a deployment the platform stored and serves nowhere,
// because a check found what looks like a credential in its files. Hold says
// what it found. Releasing it needs security.manage and whatever the
// organisation's unhold_by Pages rule asks.
const PagesDeploymentHeld = "held"

// The refusals of releasing and erasing a deployment, and of putting a held
// one behind an alias.
const (
	PagesCodeDeploymentHeld    = "pages_deployment_held"
	PagesCodeDeploymentNotHeld = "pages_deployment_not_held"
	PagesCodeDeploymentLive    = "pages_deployment_live"
	// PagesCodeReleaseNotAllowed refuses a release the organisation's
	// unhold_by Pages rule does not let the caller make (403). The message
	// says who may release and how to change the rule.
	PagesCodeReleaseNotAllowed = "pages_release_not_allowed"
)

// PagesHold is why a deployment is held, or was held before it was released.
type PagesHold struct {
	// Reason is the check that held it: secrets.
	Reason string `json:"reason" yaml:"reason"`
	// Message is the platform's sentence on what was found and what can be
	// done.
	Message string `json:"message" yaml:"message"`
	// Findings are what held it. They never carry the matched text.
	Findings []PagesFinding `json:"findings" yaml:"findings"`
}

// PagesFinding is one place a check found something.
type PagesFinding struct {
	Kind string `json:"kind" yaml:"kind"`
	Path string `json:"path" yaml:"path"`
	Line int    `json:"line" yaml:"line"`
}

// PagesReleaseRequest is what a release asks besides the deployment.
type PagesReleaseRequest struct {
	// Publish false stores the deployment without going live. Nil leaves it
	// to the platform, which puts it live under the alias it was made for.
	Publish *bool `json:"publish,omitempty"`
	// ExpectedDeploymentID is the deployment the alias serves now that the
	// release means to replace. The platform asks for it when the alias moved
	// after the held deployment was made.
	ExpectedDeploymentID string `json:"expected_deployment_id,omitempty"`
}

func (c *Client) pagesDeploymentURL(siteName string, deploymentID string) string {
	return c.pagesSiteURL(siteName) + "/deployments/" + neturl.PathEscape(deploymentID)
}

// ReleasePagesDeployment releases a held deployment and answers it. One that
// is not held is a PagesError with PagesCodeDeploymentNotHeld, and one whose
// alias moved since is refused with PagesCodeAliasMoved until the request
// names the deployment it replaces.
func (c *Client) ReleasePagesDeployment(ctx context.Context, siteName string, deploymentID string,
	request PagesReleaseRequest) (*PagesDeployment, error) {
	var out PagesDeployment
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesDeploymentURL(siteName, deploymentID)+"/release",
		request, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// ErasePagesDeployment deletes one deployment's files for good. One an alias
// serves is a PagesError with PagesCodeDeploymentLive.
func (c *Client) ErasePagesDeployment(ctx context.Context, siteName string, deploymentID string) error {
	return c.doPagesJSON(ctx, http.MethodDelete, c.pagesDeploymentURL(siteName, deploymentID), nil, nil)
}
