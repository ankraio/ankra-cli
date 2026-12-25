package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConvertCIConfigurationSendsTheFormatTheFilesAndTheOptIn(t *testing.T) {
	cases := []struct {
		name              string
		request           CIConversionRequest
		wantJavaScriptKey bool
	}{
		{"github actions with the JavaScript runner", CIConversionRequest{Format: CIFormatGitHubActions,
			Files:             []CISourceFile{{Path: ".github/workflows/ci.yml", Content: "on: push"}},
			JavaScriptActions: true}, true},
		{"gitlab ci", CIConversionRequest{Format: CIFormatGitLabCI,
			Files: []CISourceFile{{Path: ".gitlab-ci.yml", Content: "test:\n  script: [make]"}}}, false},
		{"bitbucket pipelines", CIConversionRequest{Format: CIFormatBitbucketPipelines,
			Files: []CISourceFile{{Path: "bitbucket-pipelines.yml", Content: "pipelines: {}"}}}, false},
		{"circleci", CIConversionRequest{Format: CIFormatCircleCI,
			Files: []CISourceFile{{Path: ".circleci/config.yml", Content: "version: 2.1"}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var received map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodPost || request.URL.Path != "/api/v1/org/pipelines/convert" ||
					request.Header.Get("Authorization") != "Bearer token" {
					t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
				}
				_ = json.NewDecoder(request.Body).Decode(&received)
				_, _ = writer.Write([]byte(`{"format":"` + tc.request.Format + `","path":".ankra/pipeline.yaml",` +
					`"pipeline_yaml":"kind: Pipeline","notes":[{"source":"x","message":"y"}],` +
					`"validation":{"severity":"ok","violations":[]},"actions":null,` +
					`"summary":{"actions":0,"by_status":{},"notes":1,"is_clean":false}}`))
			}))
			defer server.Close()
			apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
			conversion, convertError := apiClient.ConvertCIConfiguration(context.Background(), tc.request)
			if convertError != nil {
				t.Fatalf("convert error = %v", convertError)
			}
			if conversion.Format != tc.request.Format || conversion.PipelineYAML != "kind: Pipeline" ||
				len(conversion.Notes) != 1 || conversion.Validation.Severity != "ok" {
				t.Fatalf("conversion = %+v", conversion)
			}
			if received["format"] != tc.request.Format {
				t.Fatalf("format sent = %v, want %s", received["format"], tc.request.Format)
			}
			files, _ := received["files"].([]any)
			if len(files) != 1 || files[0].(map[string]any)["path"] != tc.request.Files[0].Path {
				t.Fatalf("files sent = %v", received["files"])
			}
			if received["javascript_actions"] != tc.wantJavaScriptKey {
				t.Fatalf("javascript_actions sent = %v, want %v", received["javascript_actions"], tc.wantJavaScriptKey)
			}
		})
	}
}

func TestConvertCIConfigurationSurfacesTheRefusalDetailVerbatim(t *testing.T) {
	const detail = "format 'gitlab_ci' converts a single .gitlab-ci.yml; pass exactly one file"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = writer.Write([]byte(`{"detail":"` + detail + `"}`))
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	_, convertError := apiClient.ConvertCIConfiguration(context.Background(), CIConversionRequest{Format: CIFormatGitLabCI})
	if convertError == nil || convertError.Error() != detail {
		t.Fatalf("error = %v, want the detail verbatim", convertError)
	}
}

func TestConvertCIConfigurationReturnsThePlatformsRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = writer.Write([]byte(`{"detail":"nope"}`))
	}))
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "bad", HTTP: server.Client()}
	if _, convertError := apiClient.ConvertCIConfiguration(context.Background(), CIConversionRequest{}); !errors.Is(convertError, ErrUnauthorized) {
		t.Fatalf("a refused request must fail as unauthorized, got %v", convertError)
	}
	if _, listError := apiClient.GetGitHubActionCompatibility(context.Background()); listError == nil {
		t.Fatal("a refused listing must fail")
	}
}

func TestConvertCIConfigurationOnAPlatformWithoutTheRouteIsA404(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	apiClient := &Client{BaseURL: server.URL, Token: "token", HTTP: server.Client()}
	_, convertError := apiClient.ConvertCIConfiguration(context.Background(), CIConversionRequest{Format: CIFormatCircleCI})
	var unexpected *UnexpectedResponseError
	if !errors.As(convertError, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v, want an UnexpectedResponseError with 404", convertError)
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
