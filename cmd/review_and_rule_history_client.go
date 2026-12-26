package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// reviewAndRuleHistoryAPIClient is the part of APIClient behind 'ankra org
// ai-review reviews', 'ankra ai rules history', 'ankra security finding
// remediation-plan' and 'ankra helm addon-catalog certifications'.
type reviewAndRuleHistoryAPIClient interface {
	ListAICodeReviews(ctx context.Context, options client.AICodeReviewsOptions) (json.RawMessage, error)
	GetAICodeReviewSummary(ctx context.Context, repository string, period string) (json.RawMessage, error)
	GetAICodeReview(ctx context.Context, reviewID string) (json.RawMessage, error)
	ListAIRulesHistory(ctx context.Context, options client.AIRulesHistoryOptions) (json.RawMessage, error)
	GetSecurityFindingRemediationPlan(ctx context.Context, findingID string) (json.RawMessage, error)
	ListHelmAddonCertifications(ctx context.Context) (json.RawMessage, error)
}
