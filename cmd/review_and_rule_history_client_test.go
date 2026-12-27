package cmd

import (
	"context"
	"encoding/json"

	"ankra/internal/client"
)

// The baseMock stubs of reviewAndRuleHistoryAPIClient. Every one refuses, so a
// test that reaches a call it did not mock fails on it.

func (m baseMock) ListAICodeReviews(context.Context, client.AICodeReviewsOptions) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetAICodeReviewSummary(context.Context, string, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetAICodeReview(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListAIRulesHistory(context.Context, client.AIRulesHistoryOptions) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) GetSecurityFindingRemediationPlan(context.Context, string) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}

func (m baseMock) ListHelmAddonCertifications(context.Context) (json.RawMessage, error) {
	return nil, errOperationParityNotMocked
}
