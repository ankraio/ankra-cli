package client

import (
	"context"
	"net/http"
)

const githubActionsBasePath = "/api/v1/org/pipelines/github-actions"

// GitHubWorkflowFile is one workflow file sent for conversion.
type GitHubWorkflowFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// GitHubActionUsage is one action the workflows use and how it fares.
type GitHubActionUsage struct {
	Reference string   `json:"reference" yaml:"reference"`
	Action    string   `json:"action" yaml:"action"`
	Status    string   `json:"status" yaml:"status"`
	Detail    string   `json:"detail" yaml:"detail"`
	Workflows []string `json:"workflows" yaml:"workflows"`
}

// GitHubConversionNote is something the converter could not carry across.
type GitHubConversionNote struct {
	Source  string `json:"source" yaml:"source"`
	Message string `json:"message" yaml:"message"`
}

// GitHubConversionValidation is whether the converted pipeline can be planned.
type GitHubConversionValidation struct {
	Severity   string   `json:"severity" yaml:"severity"`
	Violations []string `json:"violations" yaml:"violations"`
}

// GitHubConversionSummary counts the report.
type GitHubConversionSummary struct {
	Actions  int            `json:"actions" yaml:"actions"`
	ByStatus map[string]int `json:"by_status" yaml:"by_status"`
	Notes    int            `json:"notes" yaml:"notes"`
	IsClean  bool           `json:"is_clean" yaml:"is_clean"`
}

// GitHubWorkflowConversion is what converting a repository's workflows answers.
type GitHubWorkflowConversion struct {
	Path         string                     `json:"path" yaml:"path"`
	PipelineYAML string                     `json:"pipeline_yaml" yaml:"pipeline_yaml"`
	Notes        []GitHubConversionNote     `json:"notes" yaml:"notes"`
	Validation   GitHubConversionValidation `json:"validation" yaml:"validation"`
	Actions      []GitHubActionUsage        `json:"actions" yaml:"actions"`
	Summary      GitHubConversionSummary    `json:"summary" yaml:"summary"`
}

// GitHubActionCompatibility is one row of the marketplace compatibility list.
type GitHubActionCompatibility struct {
	Action     string `json:"action" yaml:"action"`
	Status     string `json:"status" yaml:"status"`
	Detail     string `json:"detail" yaml:"detail"`
	IsVerified bool   `json:"is_verified" yaml:"is_verified"`
}

// GitHubActionCompatibilityList is the compatibility route's answer.
type GitHubActionCompatibilityList struct {
	Actions []GitHubActionCompatibility `json:"actions" yaml:"actions"`
}

// ConvertGitHubWorkflows converts workflow files into one pipeline without
// writing anything (POST …/pipelines/github-actions/convert).
func (c *Client) ConvertGitHubWorkflows(ctx context.Context, files []GitHubWorkflowFile,
	javaScriptActions bool) (*GitHubWorkflowConversion, error) {
	var result GitHubWorkflowConversion
	payload := struct {
		Files             []GitHubWorkflowFile `json:"files"`
		JavaScriptActions bool                 `json:"javascript_actions"`
	}{Files: files, JavaScriptActions: javaScriptActions}
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, c.BaseURL+githubActionsBasePath+"/convert",
		payload, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetGitHubActionCompatibility reads the list of marketplace actions and how
// each converts (GET …/pipelines/github-actions/compatibility).
func (c *Client) GetGitHubActionCompatibility(ctx context.Context) (*GitHubActionCompatibilityList, error) {
	var result GitHubActionCompatibilityList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet, c.BaseURL+githubActionsBasePath+"/compatibility",
		nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}
