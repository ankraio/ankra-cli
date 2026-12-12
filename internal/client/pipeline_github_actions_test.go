package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConvertGitHubWorkflowsSendsTheFilesAndTheOptIn(t *testing.T) {
	var received struct {
		Files             []GitHubWorkflowFile `json:"files"`
		JavaScriptActions bool                 `json:"javascript_actions"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/org/pipelines/github-actions/convert" ||
			request.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		_ = json.NewDecoder(request.Body).Decode(&received)
		_, _ = writer.Write([]byte(`{"path":".ankra/pipeline.yaml","pipeline_yaml":"kind: Pipeline","summary":{"actions":1,"by_status":{"native":1}}}`))
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	conversion, convertError := apiClient.ConvertGitHubWorkflows(context.Background(),
		[]GitHubWorkflowFile{{Path: ".github/workflows/ci.yml", Content: "on: push"}}, true)
	if convertError != nil || conversion.PipelineYAML != "kind: Pipeline" || conversion.Summary.ByStatus["native"] != 1 {
		t.Fatalf("conversion = %+v, error = %v", conversion, convertError)
	}
	if len(received.Files) != 1 || !received.JavaScriptActions {
		t.Fatalf("received = %+v", received)
	}
}

func TestConvertGitHubWorkflowsReturnsThePlatformsRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = writer.Write([]byte(`{"detail":"nope"}`))
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "bad", HTTP: server.Client()}
	if _, convertError := apiClient.ConvertGitHubWorkflows(context.Background(), nil, false); convertError == nil {
		t.Fatal("a refused request must fail")
	}
	if _, listError := apiClient.GetGitHubActionCompatibility(context.Background()); listError == nil {
		t.Fatal("a refused listing must fail")
	}
}

func TestGetGitHubActionCompatibilityReadsTheList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/org/pipelines/github-actions/compatibility" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		_, _ = writer.Write([]byte(`{"actions":[{"action":"actions/checkout","status":"native","detail":"d","is_verified":true}]}`))
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	list, listError := apiClient.GetGitHubActionCompatibility(context.Background())
	if listError != nil || len(list.Actions) != 1 || !list.Actions[0].IsVerified {
		t.Fatalf("list = %+v, error = %v", list, listError)
	}
}
