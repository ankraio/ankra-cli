package cmd

// `application import github`: the preview decides the default selection,
// the import is asked again while forks are missing, and the states map onto
// the exit-code contract.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const githubImportPreviewOfDatum = `{"source":"datum-cloud","account":"acme","is_truncated":false,"errors":[],` +
	`"repositories":[` +
	`{"repository":"datum-cloud/cloud-portal","state":"fork_required","is_recommended":true,"signals":["Dockerfile"],` +
	`"fork_url":"https://github.com/datum-cloud/cloud-portal/fork","import_repository":"","application_name":"cloud-portal","application_id":null},` +
	`{"repository":"datum-cloud/docs","state":"ready","is_recommended":false,"signals":[],` +
	`"import_repository":"acme/docs","application_name":"docs","application_id":null},` +
	`{"repository":"datum-cloud/api","state":"imported","is_recommended":true,"signals":["go.mod"],` +
	`"import_repository":"acme/api","application_name":"api","application_id":"application-api"},` +
	`{"repository":"datum-cloud/infra","state":"ready","is_recommended":false,"signals":null,` +
	`"import_repository":"acme/infra","application_name":"infra","application_id":null}]}`

const githubImportCloudPortalForkRequired = `{"source":"datum-cloud","account":"acme","is_truncated":false,"errors":[],` +
	`"repositories":[{"repository":"datum-cloud/cloud-portal","state":"fork_required","is_recommended":true,` +
	`"signals":["Dockerfile"],"fork_url":"https://github.com/datum-cloud/cloud-portal/fork","application_name":"cloud-portal","application_id":null}]}`

const githubImportCloudPortalCreated = `{"source":"datum-cloud","account":"acme","is_truncated":false,"errors":[],` +
	`"repositories":[{"repository":"datum-cloud/cloud-portal","state":"created","is_recommended":true,` +
	`"signals":["Dockerfile"],"import_repository":"acme/cloud-portal","application_name":"cloud-portal",` +
	`"application_id":"application-portal"}]}`

// githubImportServer answers the credential listing, the preview and the
// import; imports answer the given responses in turn, the last repeating.
type githubImportServer struct {
	mutex         sync.Mutex
	previewCount  int
	previewQuery  map[string]string
	importBodies  []map[string]any
	importAnswers []string
}

func serveGithubImport(t *testing.T, preview string, importAnswers ...string) *githubImportServer {
	t.Helper()
	state := &githubImportServer{importAnswers: importAnswers}
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.Header().Set("Content-Type", "application/json")
		state.mutex.Lock()
		defer state.mutex.Unlock()
		switch {
		case strings.Contains(request.URL.Path, "/credentials"):
			_, _ = responseWriter.Write([]byte(`[{"id":"credential-acme","name":"github-acme","provider":"github",` +
				`"available":true,"account_login":"acme","created_at":"2026-09-01T00:00:00Z"}]`))
		case strings.HasSuffix(request.URL.Path, "/applications/imports/github") && request.Method == http.MethodGet:
			state.previewCount++
			state.previewQuery = map[string]string{
				"app_repo_credential_name": request.URL.Query().Get("app_repo_credential_name"),
				"source_url":               request.URL.Query().Get("source_url"),
			}
			_, _ = responseWriter.Write([]byte(preview))
		case strings.HasSuffix(request.URL.Path, "/applications/imports/github") && request.Method == http.MethodPost:
			bodyBytes, _ := io.ReadAll(request.Body)
			var body map[string]any
			_ = json.Unmarshal(bodyBytes, &body)
			state.importBodies = append(state.importBodies, body)
			answer := state.importAnswers[min(len(state.importBodies), len(state.importAnswers))-1]
			_, _ = responseWriter.Write([]byte(answer))
		default:
			responseWriter.WriteHeader(http.StatusNotFound)
			_, _ = responseWriter.Write([]byte(`{"detail":"Not Found"}`))
		}
	}))
	useTestClient(t, server.URL)
	t.Cleanup(server.Close)
	return state
}

func prepareGithubImportTest(t *testing.T, isInteractive bool) {
	t.Helper()
	resetApplicationImportFlags(t)
	previousInteractive := promptIsInteractive
	previousSleep := githubImportSleep
	promptIsInteractive = func(io.Reader) bool { return isInteractive }
	githubImportSleep = func(context.Context, time.Duration) error { return nil }
	t.Cleanup(func() {
		resetApplicationImportFlags(t)
		promptIsInteractive = previousInteractive
		githubImportSleep = previousSleep
	})
}

func importedRepositoryNames(body map[string]any) []string {
	names := []string{}
	repositories, _ := body["repositories"].([]any)
	for _, raw := range repositories {
		repository, _ := raw.(map[string]any)
		name, _ := repository["repository"].(string)
		if applicationName, hasName := repository["name"].(string); hasName {
			name += "=" + applicationName
		}
		names = append(names, name)
	}
	return names
}

func TestApplicationImportGithubPreviewsOnlyWithoutATerminalOrYes(t *testing.T) {
	prepareGithubImportTest(t, false)
	server := serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)

	output, executeError := executeCommand("application", "import", "github", "https://github.com/datum-cloud")
	if executeError != nil {
		t.Fatalf("a preview must succeed: %v\n%s", executeError, output)
	}
	if len(server.importBodies) != 0 {
		t.Fatalf("nothing may be imported without --yes: %v", server.importBodies)
	}
	if server.previewQuery["app_repo_credential_name"] != "github-acme" ||
		server.previewQuery["source_url"] != "https://github.com/datum-cloud" {
		t.Errorf("preview query = %v", server.previewQuery)
	}
	for _, expected := range []string{
		"Preview (nothing imported yet):",
		"Account: acme",
		"fork it: https://github.com/datum-cloud/cloud-portal/fork",
		"application api (application-api)",
		"unknown",
		"Re-run with --yes to import cloud-portal",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("output lacks %q:\n%s", expected, output)
		}
	}
}

func TestApplicationImportGithubYesImportsTheRecommendedImportableRepositories(t *testing.T) {
	prepareGithubImportTest(t, false)
	server := serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)

	output, executeError := executeCommand("application", "import", "github", "datum-cloud", "--yes")
	if executeError != nil {
		t.Fatalf("import = %v\n%s", executeError, output)
	}
	if len(server.importBodies) != 1 {
		t.Fatalf("expected one import, got %d", len(server.importBodies))
	}
	if names := importedRepositoryNames(server.importBodies[0]); strings.Join(names, ",") != "cloud-portal" {
		t.Errorf("only the recommended repository that is not imported yet is selected: %v", names)
	}
	if !strings.Contains(output, "application cloud-portal (application-portal)") {
		t.Errorf("output lacks the created application:\n%s", output)
	}
}

func TestApplicationImportGithubDeclinedConfirmationExitsCancelled(t *testing.T) {
	prepareGithubImportTest(t, true)
	server := serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)
	rootCmd.SetIn(strings.NewReader("n\n"))
	t.Cleanup(func() { rootCmd.SetIn(nil) })

	_, executeError := executeCommand("application", "import", "github", "datum-cloud")
	if code := exitCodeFor(executeError); code != exitCancelled {
		t.Fatalf("exit code = %d (%v), want %d", code, executeError, exitCancelled)
	}
	if len(server.importBodies) != 0 {
		t.Fatalf("a declined import sends nothing: %v", server.importBodies)
	}
}

func TestApplicationImportGithubNamedRepositoriesSkipThePreview(t *testing.T) {
	prepareGithubImportTest(t, false)
	server := serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)

	_, executeError := executeCommand("application", "import", "github", "datum-cloud",
		"--repository", "cloud-portal=portal", "--repository", "docs")
	if executeError != nil {
		t.Fatalf("import = %v", executeError)
	}
	if server.previewCount != 0 {
		t.Errorf("named repositories need no preview, got %d", server.previewCount)
	}
	if names := importedRepositoryNames(server.importBodies[0]); strings.Join(names, ",") != "cloud-portal=portal,docs" {
		t.Errorf("selection = %v", names)
	}
	if server.importBodies[0]["app_repo_credential_name"] != "github-acme" {
		t.Errorf("credential = %v", server.importBodies[0]["app_repo_credential_name"])
	}
}

func TestApplicationImportGithubWaitingOnAForkExitsWaiting(t *testing.T) {
	prepareGithubImportTest(t, false)
	serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalForkRequired)

	output, executeError := executeCommand("application", "import", "github", "datum-cloud", "--all-recommended")
	if code := exitCodeFor(executeError); code != exitWaiting {
		t.Fatalf("exit code = %d (%v), want %d\n%s", code, executeError, exitWaiting, output)
	}
	if !strings.Contains(output, "fork it: https://github.com/datum-cloud/cloud-portal/fork") {
		t.Errorf("the fork link is the next step:\n%s", output)
	}
}

func TestApplicationImportGithubWaitForForksAsksAgainUntilImported(t *testing.T) {
	prepareGithubImportTest(t, false)
	server := serveGithubImport(t, githubImportPreviewOfDatum,
		githubImportCloudPortalForkRequired, githubImportCloudPortalForkRequired, githubImportCloudPortalCreated)

	output, executeError := executeCommand("application", "import", "github", "datum-cloud",
		"--repository", "cloud-portal", "--wait-for-forks")
	if executeError != nil {
		t.Fatalf("import = %v\n%s", executeError, output)
	}
	if len(server.importBodies) != 3 {
		t.Fatalf("expected three import rounds, got %d", len(server.importBodies))
	}
	if !strings.Contains(output, "Waiting for 1 repositories to be forked or granted") {
		t.Errorf("progress is reported:\n%s", output)
	}
}

func TestApplicationImportGithubWaitForForksTimesOut(t *testing.T) {
	prepareGithubImportTest(t, false)
	serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalForkRequired)

	_, executeError := executeCommand("application", "import", "github", "datum-cloud",
		"--repository", "cloud-portal", "--wait-for-forks", "--timeout", "1s")
	if code := exitCodeFor(executeError); code != exitWaitTimeout {
		t.Fatalf("exit code = %d (%v), want %d", code, executeError, exitWaitTimeout)
	}
}

func TestApplicationImportGithubJSONPrintsTheResponse(t *testing.T) {
	prepareGithubImportTest(t, false)
	serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)

	output, executeError := executeCommand("application", "import", "github", "datum-cloud",
		"--repository", "cloud-portal", "-o", "json")
	if executeError != nil {
		t.Fatalf("import = %v", executeError)
	}
	if !strings.Contains(output, `"application_id": "application-portal"`) || !strings.Contains(output, `"state": "created"`) {
		t.Errorf("-o json prints the platform's answer:\n%s", output)
	}
}

func TestApplicationImportGithubReportsThePlatformRefusal(t *testing.T) {
	prepareGithubImportTest(t, false)
	serveGithubImport(t, `{"source":"not a url","account":"","repositories":[],"is_truncated":false,`+
		`"errors":[{"key":"source_url","message":"Paste a GitHub repository or owner address."}]}`)

	_, executeError := executeCommand("application", "import", "github", "not a url")
	if executeError == nil || !strings.Contains(executeError.Error(), "Paste a GitHub repository") {
		t.Fatalf("the platform's reason should be the error: %v", executeError)
	}
}

func TestApplicationImportGithubExplainsTheDarkFlag(t *testing.T) {
	prepareGithubImportTest(t, false)
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.Header().Set("Content-Type", "application/json")
		if strings.Contains(request.URL.Path, "/credentials") {
			_, _ = responseWriter.Write([]byte(`[{"id":"credential-acme","name":"github-acme","provider":"github",` +
				`"available":true,"account_login":"acme","created_at":"2026-09-01T00:00:00Z"}]`))
			return
		}
		responseWriter.WriteHeader(http.StatusNotFound)
		_, _ = responseWriter.Write([]byte(`{"detail":"Not Found"}`))
	}))
	useTestClient(t, server.URL)
	t.Cleanup(server.Close)

	_, executeError := executeCommand("application", "import", "github", "datum-cloud")
	if executeError == nil || !strings.Contains(executeError.Error(), "github_import feature flag is off") {
		t.Fatalf("the 404 should be explained as the flag, got: %v", executeError)
	}
	if code := exitCodeFor(executeError); code != exitNotFound {
		t.Fatalf("exit code = %d, want %d", code, exitNotFound)
	}
}

func TestApplicationImportGithubRefusesAMalformedRepositoryFlag(t *testing.T) {
	prepareGithubImportTest(t, false)
	serveGithubImport(t, githubImportPreviewOfDatum, githubImportCloudPortalCreated)

	_, executeError := executeCommand("application", "import", "github", "datum-cloud", "--repository", "api=")
	if code := exitCodeFor(executeError); code != exitUsage {
		t.Fatalf("exit code = %d (%v), want %d", code, executeError, exitUsage)
	}
}
