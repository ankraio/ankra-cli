package client

// What Ankra AI reviewed and who changed its rules, the plan that clears a
// security finding, and the certifications of the add-ons Ankra curates.
// Every answer is returned as the platform sent it.

import (
	"context"
	"encoding/json"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

const aiCodeReviewsPath = "/api/v1/org/ai-gateway/code-reviews"

// remediationPlanTimeout bounds a remediation plan, which reads repositories
// and registries before it answers.
const remediationPlanTimeout = 90 * time.Second

// AICodeReviewsOptions narrows the listing of AI code reviews. A zero value is
// left out and the platform's own default applies.
type AICodeReviewsOptions struct {
	Repository string
	Verdict    string
	Period     string
	Cursor     string
	Limit      int
}

// ListAICodeReviews reads one page of the reviews, newest first.
// GET /api/v1/org/ai-gateway/code-reviews
func (c *Client) ListAICodeReviews(ctx context.Context, options AICodeReviewsOptions) (json.RawMessage, error) {
	query := neturl.Values{}
	setQueryValue(query, "repository", options.Repository)
	setQueryValue(query, "verdict", options.Verdict)
	setQueryValue(query, "period", options.Period)
	setQueryValue(query, "cursor", options.Cursor)
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	return c.requestDocument(ctx, http.MethodGet, pathWithQuery(aiCodeReviewsPath, query), nil)
}

func setQueryValue(query neturl.Values, name string, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

// GetAICodeReviewSummary reads the totals of a period, for the organisation
// and per repository.
// GET /api/v1/org/ai-gateway/code-reviews/summary
func (c *Client) GetAICodeReviewSummary(ctx context.Context, repository string, period string) (json.RawMessage, error) {
	query := neturl.Values{}
	setQueryValue(query, "repository", repository)
	setQueryValue(query, "period", period)
	return c.requestDocument(ctx, http.MethodGet, pathWithQuery(aiCodeReviewsPath+"/summary", query), nil)
}

// GetAICodeReview reads one review with its findings.
// GET /api/v1/org/ai-gateway/code-reviews/{review_id}
func (c *Client) GetAICodeReview(ctx context.Context, reviewID string) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, aiCodeReviewsPath+"/"+neturl.PathEscape(reviewID), nil)
}

// AIRulesHistoryOptions narrows the history of the AI rules.
type AIRulesHistoryOptions struct {
	Kinds  []string
	Target string
	Cursor string
	Limit  int
}

// ListAIRulesHistory reads one page of the changes to the organisation's AI
// rules, newest first.
// GET /api/v1/org/ai-rules/history
func (c *Client) ListAIRulesHistory(ctx context.Context, options AIRulesHistoryOptions) (json.RawMessage, error) {
	query := neturl.Values{}
	for _, kind := range options.Kinds {
		query.Add("kind", kind)
	}
	setQueryValue(query, "target", options.Target)
	setQueryValue(query, "cursor", options.Cursor)
	if options.Limit > 0 {
		query.Set("limit", strconv.Itoa(options.Limit))
	}
	return c.requestDocument(ctx, http.MethodGet, pathWithQuery("/api/v1/org/ai-rules/history", query), nil)
}

// GetSecurityFindingRemediationPlan reads what clears a finding, image by
// image. A read: nothing is opened or changed. It can take half a minute.
// GET /api/v1/org/security/findings/{finding_id}/remediation-plan
func (c *Client) GetSecurityFindingRemediationPlan(ctx context.Context, findingID string) (json.RawMessage, error) {
	boundedContext, cancel := context.WithTimeout(ctx, remediationPlanTimeout)
	defer cancel()
	var document json.RawMessage
	requestURL := c.securityScopedURL(c.BaseURL + securityAPIPath + "/findings/" + neturl.PathEscape(findingID) + "/remediation-plan")
	if requestError := c.sendJSONSlow(boundedContext, http.MethodGet, requestURL, nil, &document); requestError != nil {
		return nil, requestError
	}
	return document, nil
}

// ListHelmAddonCertifications reads which curated add-ons are certified and
// what each one still lacks.
// GET /api/v1/org/helm/addon-certifications
func (c *Client) ListHelmAddonCertifications(ctx context.Context) (json.RawMessage, error) {
	return c.requestDocument(ctx, http.MethodGet, "/api/v1/org/helm/addon-certifications", nil)
}
