package cmd

import (
	"net/http"
	"strings"
	"testing"
)

const (
	setupPullRequestTestPath = autonomyTestPath + "/setup-pull-request"
	setupPullRequestTestOpen = `{"state":"open","pull_request_url":"https://github.com/acme/shop/pull/91","number":91,"is_draft":true,
		"head_branch":"ankra/setup-shop","base_branch":"main","head_sha":"5e7a9b0c1d2e3f405162738495a6b7c8d9e0f1a2","mergeable":null,
		"mergeable_state":"unknown","checks":[{"name":"Ankra pipeline","status":"completed","conclusion":"success"},
		{"name":"lint","status":"in_progress","conclusion":null}],"checks_truncated":false,"ankra_build":"passed",
		"merges_through_train":false,"setup_auto_merge":false,"can_merge":false,
		"merge_refusal":"GitHub is still checking whether the setup pull request merges cleanly into main."}`
	setupPullRequestTestMerge = `{"outcome":"merged","pull_request_url":"https://github.com/acme/shop/pull/91",
		"head_sha":"5e7a9b0c1d2e3f405162738495a6b7c8d9e0f1a2","merge_commit_sha":"9f8e7d6c5b4a39281706f5e4d3c2b1a098765432",
		"merged_at":"2026-12-08T10:00:00Z"}`
)

func TestApplicationSetupPullRequestStatusShowsChecksMergeabilityAndTheRefusal(t *testing.T) {
	server, calls := serveDocuments(t, map[string]documentRoute{"GET " + setupPullRequestTestPath: {http.StatusOK, setupPullRequestTestOpen}})
	stdout, _, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "status", testApplicationID)
	if runError != nil {
		t.Fatalf("setup-pr status: %v", runError)
	}
	for _, want := range []string{"https://github.com/acme/shop/pull/91", "ankra/setup-shop -> main", "5e7a9b0",
		"unknown (GitHub is still measuring it) [unknown]", "Ankra build:    passed", "Ankra pipeline", "success",
		"in_progress", "Ankra would not merge it: GitHub is still checking"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
	requireDocumentCalls(t, calls, "GET "+setupPullRequestTestPath)

	jsonOut, _, jsonError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "status", testApplicationID, "-o", "json")
	if jsonError != nil || !strings.Contains(jsonOut, `"merge_refusal"`) {
		t.Fatalf("-o json: stdout = %q, error = %v", jsonOut, jsonError)
	}
}

func TestApplicationSetupPullRequestStatusNamesTheMergeTrainCommand(t *testing.T) {
	for remedy, want := range map[string]bool{
		`{"kind":"use_merge_train","target":{"url":"https://github.com/acme/shop/pull/91","pull_request_number":91}}`: true,
		`{"kind":"fix_input","target":{"url":"https://github.com/acme/shop/pull/91","pull_request_number":91}}`:       false,
	} {
		document := strings.TrimSuffix(setupPullRequestTestOpen, "}") + `,"refusal":{"code":"setup_refused","message":"No.","remedy":` + remedy + `}}`
		server, _ := serveDocuments(t, map[string]documentRoute{"GET " + setupPullRequestTestPath: {http.StatusOK, document}})
		stdout, _, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "status", testApplicationID)
		if runError != nil || strings.Contains(stdout, "ankra pipeline train add 91") != want ||
			strings.Count(stdout, "https://github.com/acme/shop/pull/91") != 1 {
			t.Errorf("%s: error %v, want the train command %v and the address once:\n%s", remedy, runError, want, stdout)
		}
	}
}

func TestApplicationSetupPullRequestStatusOfNoneAndMerged(t *testing.T) {
	for _, testCase := range []struct {
		document string
		printed  string
	}{
		{`{"state":"none","pull_request_url":null,"checks":[]}`, "No setup pull request is recorded"},
		{`{"state":"merged","pull_request_url":"https://github.com/acme/shop/pull/91","checks":[]}`, "State:          merged"},
	} {
		server, _ := serveDocuments(t, map[string]documentRoute{"GET " + setupPullRequestTestPath: {http.StatusOK, testCase.document}})
		stdout, _, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "status", testApplicationID)
		if runError != nil || !strings.Contains(stdout, testCase.printed) || strings.Contains(stdout, "Checks") {
			t.Errorf("stdout = %q, error = %v, want %q and no GitHub fields", stdout, runError, testCase.printed)
		}
	}
}

func TestApplicationSetupPullRequestMergePostsAndPrintsTheMerge(t *testing.T) {
	server, calls := serveDocuments(t, map[string]documentRoute{
		"POST " + setupPullRequestTestPath + "/merge": {http.StatusOK, setupPullRequestTestMerge},
	})
	stdout, _, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "merge", testApplicationID)
	if runError != nil {
		t.Fatalf("setup-pr merge: %v", runError)
	}
	for _, want := range []string{"Merged the setup pull request: https://github.com/acme/shop/pull/91", "5e7a9b0", "9f8e7d6"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output missing %q:\n%s", want, stdout)
		}
	}
	requireDocumentCalls(t, calls, "POST "+setupPullRequestTestPath+"/merge")
}

func TestApplicationSetupPullRequestMergeRefusalsKeepTheirExitCodes(t *testing.T) {
	const refusal = "Ankra has not built commit 5e7a9b0 of the setup yet, so it was not merged."
	for _, testCase := range []struct {
		status   int
		body     string
		exitCode int
		said     string
	}{
		{http.StatusConflict, `{"detail":"` + refusal + `"}`, exitBlocked, refusal},
		{http.StatusForbidden, `{"detail":"Only an organisation administrator, the pull request's author, or someone with write access can merge it."}`, exitForbidden, ""},
		{http.StatusNotFound, `{"detail":"Application not found"}`, exitNotFound, ""},
		{http.StatusNotFound, `{"detail":"Not Found"}`, exitError, "does not serve the setup pull request routes"},
	} {
		server, _ := serveDocuments(t, map[string]documentRoute{
			"POST " + setupPullRequestTestPath + "/merge": {testCase.status, testCase.body},
		})
		_, _, runError := runDocumentCommand(t, server, newApplicationCommand(), "", "setup-pr", "merge", testApplicationID)
		if exitCodeFor(runError) != testCase.exitCode {
			t.Errorf("%d %s: error = %v (exit %d), want exit %d", testCase.status, testCase.body, runError,
				exitCodeFor(runError), testCase.exitCode)
			continue
		}
		if testCase.said != "" && !strings.Contains(runError.Error(), testCase.said) {
			t.Errorf("%d: error = %q, want it to say %q", testCase.status, runError, testCase.said)
		}
	}
}
