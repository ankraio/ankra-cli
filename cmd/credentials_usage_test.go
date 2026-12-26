package cmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

const usageCredentialID = "11111111-1111-4111-8111-111111111111"

// serveCallUsage stands up a server answering the usage route with status and
// body, records the window it was asked for, and points the command's client
// at it.
func serveCallUsage(t *testing.T, status int, body string) *string {
	t.Helper()
	requestedWindow := new(string)
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		if !strings.HasSuffix(request.URL.Path, "/credentials/"+usageCredentialID+"/usage") {
			responseWriter.WriteHeader(http.StatusTeapot)
			return
		}
		*requestedWindow = request.URL.Query().Get("window_hours")
		responseWriter.Header().Set("Content-Type", "application/json")
		responseWriter.WriteHeader(status)
		_, _ = responseWriter.Write([]byte(body))
	}))
	previousClient := apiClient
	previousBaseURL := baseURL
	apiClient = client.New("test-token", server.URL)
	baseURL = server.URL
	t.Cleanup(func() {
		apiClient = previousClient
		baseURL = previousBaseURL
		server.Close()
	})
	return requestedWindow
}

// runCallUsage drives the command with the given window and answers what it
// printed and the error it returned.
func runCallUsage(t *testing.T, windowHours string) (string, error) {
	t.Helper()
	if setError := credentialsUsageCmd.Flags().Set("window-hours", windowHours); setError != nil {
		t.Fatalf("setting --window-hours: %v", setError)
	}
	t.Cleanup(func() { _ = credentialsUsageCmd.Flags().Set("window-hours", "24") })
	var runError error
	output := captureStdout(t, func() {
		runError = credentialsUsageCmd.RunE(credentialsUsageCmd, []string{usageCredentialID})
	})
	return output, runError
}

const personalBitbucketUsageBody = `{
  "credential_id": "11111111-1111-4111-8111-111111111111",
  "credential_name": "bitbucket-example",
  "provider": "bitbucket",
  "account_type": "User",
  "window_hours": 24,
  "window_start": "2026-12-11T09:00:00Z",
  "window_end": "2026-12-12T09:00:00Z",
  "totals": {"calls": 1840, "rate_limited": 12, "timeouts": 3, "errors": 1, "near_limit": 40},
  "last_hour": {"calls": 220, "rate_limited": 12, "timeouts": 0, "errors": 0, "near_limit": 30},
  "rate_limit": {"limit": 1000, "lowest_remaining_last_hour": 0},
  "by_feature": [
    {"feature": "gitops_reconcile", "kind": "git_ls_remote", "calls": 240, "rate_limited": 0, "timeouts": 3, "errors": 0, "near_limit": 0},
    {"feature": "gitops_push", "kind": "api", "calls": 1600, "rate_limited": 12, "timeouts": 0, "errors": 1, "near_limit": 40}
  ],
  "hourly": [{"hour": "2026-12-12T08:00:00Z", "calls": 220, "rate_limited": 12, "timeouts": 0, "errors": 0, "near_limit": 30}],
  "advice": "This credential is a personal Bitbucket login, so Bitbucket counts Ankra's calls and that person's own against one limit. Connect a workspace or repository access token instead to give Ankra a limit of its own."
}`

const unreportedLimitUsageBody = `{
  "credential_id": "11111111-1111-4111-8111-111111111111",
  "credential_name": "github-example",
  "provider": "github",
  "account_type": null,
  "window_hours": 6,
  "window_start": "2026-12-12T03:00:00Z",
  "window_end": "2026-12-12T09:00:00Z",
  "totals": {"calls": 0, "rate_limited": 0, "timeouts": 0, "errors": 0, "near_limit": 0},
  "last_hour": {"calls": 0, "rate_limited": 0, "timeouts": 0, "errors": 0, "near_limit": 0},
  "rate_limit": {"limit": null, "lowest_remaining_last_hour": null},
  "by_feature": [],
  "hourly": [],
  "advice": null
}`

func TestCredentialUsageShowsTheFeaturesThatSpentTheLimitAndTheAdvice(t *testing.T) {
	requestedWindow := serveCallUsage(t, http.StatusOK, personalBitbucketUsageBody)

	output, runError := runCallUsage(t, "24")

	if runError != nil {
		t.Fatalf("command returned an error: %v", runError)
	}
	if *requestedWindow != "24" {
		t.Fatalf("asked for window %q, want 24", *requestedWindow)
	}
	for _, want := range []string{"bitbucket-example (bitbucket)", "1840 (12 rate limited", "Rate limit:   1000",
		"Lowest remaining in the last hour: 0", "workspace or repository access token"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output = %q, want it to mention %q", output, want)
		}
	}
	if strings.Index(output, "gitops_push") > strings.Index(output, "gitops_reconcile") {
		t.Fatalf("output = %q, want the feature with the most calls first", output)
	}
}

func TestCredentialUsageSaysNotReportedForALimitTheProviderNeverSent(t *testing.T) {
	serveCallUsage(t, http.StatusOK, unreportedLimitUsageBody)

	output, runError := runCallUsage(t, "6")

	if runError != nil {
		t.Fatalf("command returned an error: %v", runError)
	}
	if !strings.Contains(output, "Rate limit:   not reported") ||
		!strings.Contains(output, "Lowest remaining in the last hour: not reported") {
		t.Fatalf("output = %q, want an unreported limit to read as not reported, never as zero", output)
	}
	if !strings.Contains(output, "No calls recorded in this window.") {
		t.Fatalf("output = %q, want the empty window said", output)
	}
}

func TestCredentialUsageOfAnUnknownCredentialExitsNotFound(t *testing.T) {
	serveCallUsage(t, http.StatusNotFound, `{"detail":"Missing credential"}`)

	_, runError := runCallUsage(t, "24")

	var coded *codedError
	if !errors.As(runError, &coded) || coded.code != exitNotFound {
		t.Fatalf("error = %v, want exit code %d", runError, exitNotFound)
	}
}

func TestCredentialUsageOfANonSourceControlCredentialSaysWhy(t *testing.T) {
	serveCallUsage(t, http.StatusConflict,
		`{"detail":"Call usage is recorded for GitHub, GitLab and Bitbucket credentials only"}`)

	_, runError := runCallUsage(t, "24")

	if runError == nil || !strings.Contains(runError.Error(), "GitHub, GitLab and Bitbucket credentials only") {
		t.Fatalf("error = %v, want the backend's reason", runError)
	}
}

func TestCredentialUsageOfAWindowThePlatformRefusesExitsUsageWithItsReason(t *testing.T) {
	serveCallUsage(t, http.StatusUnprocessableEntity, `{"detail":[{"type":"less_than_equal",`+
		`"loc":["query","window_hours"],"msg":"Input should be less than or equal to 168","input":"169","ctx":{"le":168}}]}`)

	_, runError := runCallUsage(t, "169")

	var coded *codedError
	if !errors.As(runError, &coded) || coded.code != exitUsage {
		t.Fatalf("error = %v, want exit code %d", runError, exitUsage)
	}
	if !strings.Contains(runError.Error(), "less than or equal to 168") {
		t.Fatalf("error = %v, want the platform's own limit", runError)
	}
}
