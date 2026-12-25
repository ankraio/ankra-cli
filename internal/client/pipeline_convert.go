package client

import (
	"context"
	"net/http"
)

// The CI formats the platform converts into an Ankra pipeline
// (cluster enginekit/pipelinespec Format*).
const (
	CIFormatGitHubActions      = "github_actions"
	CIFormatGitLabCI           = "gitlab_ci"
	CIFormatBitbucketPipelines = "bitbucket_pipelines"
	CIFormatCircleCI           = "circleci"
)

// CISourceFile is one CI configuration file sent for conversion: its path in
// the repository and its text.
type CISourceFile struct {
	Path    string `json:"path" yaml:"path"`
	Content string `json:"content" yaml:"content"`
}

// CIConversionRequest is what POST /api/v1/org/pipelines/convert reads.
// Format may be empty, and the platform then infers it from the paths; the
// CLI always names it. JavaScriptActions applies to GitHub Actions only.
type CIConversionRequest struct {
	Format            string         `json:"format,omitempty"`
	Files             []CISourceFile `json:"files"`
	JavaScriptActions bool           `json:"javascript_actions"`
}

// CIActionUsage is one third-party step the source uses (a GitHub action)
// and how it fares. The other formats report an unmapped pipe or orb as a
// note instead, so their conversions carry no actions.
type CIActionUsage struct {
	Reference string   `json:"reference" yaml:"reference"`
	Action    string   `json:"action" yaml:"action"`
	Status    string   `json:"status" yaml:"status"`
	Detail    string   `json:"detail" yaml:"detail"`
	Workflows []string `json:"workflows" yaml:"workflows"`
}

// CIConversionNote is something the converter could not carry across.
type CIConversionNote struct {
	Source  string `json:"source" yaml:"source"`
	Message string `json:"message" yaml:"message"`
}

// CIConversionValidation is whether the converted pipeline can be planned.
type CIConversionValidation struct {
	Severity   string   `json:"severity" yaml:"severity"`
	Violations []string `json:"violations" yaml:"violations"`
}

// CIConversionSummary counts the report.
type CIConversionSummary struct {
	Actions  int            `json:"actions" yaml:"actions"`
	ByStatus map[string]int `json:"by_status" yaml:"by_status"`
	Notes    int            `json:"notes" yaml:"notes"`
	IsClean  bool           `json:"is_clean" yaml:"is_clean"`
}

// CIConversion is what converting a repository's CI configuration answers.
type CIConversion struct {
	Format       string                 `json:"format" yaml:"format"`
	Path         string                 `json:"path" yaml:"path"`
	PipelineYAML string                 `json:"pipeline_yaml" yaml:"pipeline_yaml"`
	Notes        []CIConversionNote     `json:"notes" yaml:"notes"`
	Validation   CIConversionValidation `json:"validation" yaml:"validation"`
	Actions      []CIActionUsage        `json:"actions" yaml:"actions"`
	Summary      CIConversionSummary    `json:"summary" yaml:"summary"`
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

// ConvertCIConfiguration converts a repository's CI configuration (GitHub
// Actions, GitLab CI, Bitbucket Pipelines or CircleCI) into one Ankra
// pipeline without writing anything (POST /api/v1/org/pipelines/convert). A
// request the platform cannot read (422) answers its detail verbatim.
func (c *Client) ConvertCIConfiguration(ctx context.Context, request CIConversionRequest) (*CIConversion, error) {
	var result CIConversion
	if requestError := c.doPipelineRequest(ctx, http.MethodPost, c.BaseURL+"/api/v1/org/pipelines/convert",
		request, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}

// GetGitHubActionCompatibility reads the list of marketplace actions and how
// each converts (GET /api/v1/org/pipelines/github-actions/compatibility).
func (c *Client) GetGitHubActionCompatibility(ctx context.Context) (*GitHubActionCompatibilityList, error) {
	var result GitHubActionCompatibilityList
	if requestError := c.doPipelineRequest(ctx, http.MethodGet,
		c.BaseURL+"/api/v1/org/pipelines/github-actions/compatibility", nil, &result); requestError != nil {
		return nil, requestError
	}
	return &result, nil
}
