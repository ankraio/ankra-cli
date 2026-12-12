package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type pipelineImportMock struct {
	conversion   *client.CIConversion
	convertError error
	request      client.CIConversionRequest
	convertCalls int
	repositories []client.PipelineRepository
	listError    error
	listOptions  []client.ListPipelineRepositoriesOptions

	credentials       []client.Credential
	credentialsError  error
	credentialsCalls  int
	connectResult     *client.ConnectPipelineRepositoryResult
	connectError      error
	connectRequests   []client.ConnectPipelineRepositoryRequest
	currentDefinition *client.PipelineDefinition
	currentError      error
	getCalls          int
	stored            *client.PipelineDefinition
	putError          error
	puts              []string
	putSelectors      []client.PipelineSelector
	onPut             func()
	approveError      error
	approvals         []string
}

func (mock *pipelineImportMock) ListCredentials(_ *string) ([]client.Credential, error) {
	mock.credentialsCalls++
	return mock.credentials, mock.credentialsError
}

func (mock *pipelineImportMock) ConnectPipelineRepository(_ context.Context,
	request client.ConnectPipelineRepositoryRequest) (*client.ConnectPipelineRepositoryResult, error) {
	mock.connectRequests = append(mock.connectRequests, request)
	if mock.connectError != nil {
		return nil, mock.connectError
	}
	if mock.connectResult != nil {
		return mock.connectResult, nil
	}
	return &client.ConnectPipelineRepositoryResult{PipelineRepository: client.PipelineRepository{ID: "new-repo",
		Provider: request.Provider, Owner: request.Owner, Name: request.Name}}, nil
}

func (mock *pipelineImportMock) GetPipelineDefinition(_ context.Context,
	_ client.PipelineSelector) (*client.PipelineDefinition, error) {
	mock.getCalls++
	if mock.currentError != nil {
		return nil, mock.currentError
	}
	if mock.currentDefinition == nil {
		return nil, errors.New("pipeline definition not found")
	}
	return mock.currentDefinition, nil
}

func (mock *pipelineImportMock) PutPipelineDefinition(_ context.Context, selector client.PipelineSelector,
	specYAML string) (*client.PipelineDefinition, error) {
	mock.puts = append(mock.puts, specYAML)
	mock.putSelectors = append(mock.putSelectors, selector)
	if mock.onPut != nil {
		mock.onPut()
	}
	if mock.putError != nil {
		return nil, mock.putError
	}
	if mock.stored != nil {
		return mock.stored, nil
	}
	empty := emptyProtectedHash
	return &client.PipelineDefinition{ID: "def-1", Source: "generated", ProtectedHash: &empty}, nil
}

func (mock *pipelineImportMock) ApprovePipelineDefinition(_ context.Context,
	definitionID string) (*client.PipelineDefinitionApproval, error) {
	mock.approvals = append(mock.approvals, definitionID)
	if mock.approveError != nil {
		return nil, mock.approveError
	}
	return &client.PipelineDefinitionApproval{DefinitionID: definitionID, ProtectedHash: "abc", ApprovedHash: "abc"}, nil
}

func (mock *pipelineImportMock) platformCalls() int {
	return mock.credentialsCalls + len(mock.connectRequests) + mock.getCalls + len(mock.puts) + len(mock.approvals)
}

func (mock *pipelineImportMock) ConvertCIConfiguration(_ context.Context,
	request client.CIConversionRequest) (*client.CIConversion, error) {
	mock.convertCalls++
	mock.request = request
	return mock.conversion, mock.convertError
}

func (mock *pipelineImportMock) ListPipelineRepositories(_ context.Context,
	options client.ListPipelineRepositoriesOptions) (*client.PipelineRepositoryList, error) {
	mock.listOptions = append(mock.listOptions, options)
	if mock.listError != nil {
		return nil, mock.listError
	}
	return &client.PipelineRepositoryList{Repositories: mock.repositories}, nil
}

func importConversion(format string) *client.CIConversion {
	conversion := &client.CIConversion{
		Format:       format,
		Path:         ".ankra/pipeline.yaml",
		PipelineYAML: "kind: Pipeline\n",
		Validation:   client.CIConversionValidation{Severity: "ok"},
		Notes:        []client.CIConversionNote{{Source: "ci", Message: "runs-on was not converted"}},
		Summary:      client.CIConversionSummary{ByStatus: map[string]int{}},
	}
	if format == client.CIFormatGitHubActions {
		conversion.Actions = []client.CIActionUsage{
			{Reference: "actions/checkout@v4", Status: "native", Detail: "a checkout stage"},
			{Reference: "some/unknown@v1", Status: "unsupported", Detail: "no equivalent"},
		}
		conversion.Summary = client.CIConversionSummary{Actions: 2, ByStatus: map[string]int{"native": 1, "unsupported": 1}}
	}
	return conversion
}

// The files each format's detection finds.
var importFormatFiles = map[string][]string{
	client.CIFormatGitHubActions:      {".github/workflows/ci.yml", ".github/workflows/release.yaml"},
	client.CIFormatGitLabCI:           {".gitlab-ci.yml"},
	client.CIFormatBitbucketPipelines: {"bitbucket-pipelines.yml"},
	client.CIFormatCircleCI:           {".circleci/config.yml"},
}

func repositoryWithFiles(t *testing.T, paths ...string) string {
	t.Helper()
	directory := t.TempDir()
	for _, path := range paths {
		full := filepath.Join(directory, filepath.FromSlash(path))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			t.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte("# "+path+"\n"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
	}
	return directory
}

type importToolCall struct {
	name      string
	arguments []string
}

func (call importToolCall) String() string {
	return call.name + " " + strings.Join(call.arguments, " ")
}

// importTools stands in for git, gh and glab.
type importTools struct {
	remoteURL     string
	pushOutput    string
	glabOutput    string
	defaultBranch string
	failing       []string
	installed     []string
	calls         []importToolCall
}

func stubImportTools(t *testing.T, tools *importTools) *importTools {
	t.Helper()
	previousRunner, previousLookPath := importCommandRunner, importLookPath
	importCommandRunner = func(_ context.Context, _ string, name string, arguments ...string) (string, error) {
		call := importToolCall{name, arguments}
		tools.calls = append(tools.calls, call)
		full := call.String()
		for _, failing := range tools.failing {
			if strings.HasPrefix(full, failing) {
				return "refused by the stub", errors.New("exit status 1")
			}
		}
		switch {
		case full == "git remote get-url origin":
			if tools.remoteURL == "" {
				return "error: No such remote 'origin'", errors.New("exit status 2")
			}
			return tools.remoteURL, nil
		case strings.HasPrefix(full, "git symbolic-ref"):
			if tools.defaultBranch == "" {
				return "", errors.New("exit status 1")
			}
			return "origin/" + tools.defaultBranch, nil
		case strings.HasPrefix(full, "git push"):
			return tools.pushOutput, nil
		case name == "gh":
			return "https://github.com/acme/shop/pull/7", nil
		case name == "glab":
			return tools.glabOutput, nil
		}
		return "", nil
	}
	importLookPath = func(file string) (string, error) {
		for _, installed := range tools.installed {
			if installed == file {
				return "/usr/local/bin/" + file, nil
			}
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { importCommandRunner, importLookPath = previousRunner, previousLookPath })
	return tools
}

// mutatingCalls drops the read-only git calls (rev-parse, remote, symbolic-ref).
func (tools *importTools) mutatingCalls() []string {
	var calls []string
	for _, call := range tools.calls {
		if call.name == "git" && (call.arguments[0] == "rev-parse" || call.arguments[0] == "remote" ||
			call.arguments[0] == "symbolic-ref") {
			continue
		}
		calls = append(calls, call.String())
	}
	return calls
}

func (tools *importTools) find(prefix string) (importToolCall, bool) {
	for _, call := range tools.calls {
		if strings.HasPrefix(call.String(), prefix) {
			return call, true
		}
	}
	return importToolCall{}, false
}

// runPipelineImportAs runs `pipeline <name> arguments...`, so the alias is
// exercised the way a person types it.
func runPipelineImportAs(t *testing.T, mock *pipelineImportMock, name string, arguments ...string) (string, string, error) {
	t.Helper()
	previous := apiClient
	apiClient = adaptMockClient(mock)
	t.Cleanup(func() { apiClient = previous })
	parent := &cobra.Command{Use: "pipeline", SilenceUsage: true, SilenceErrors: true}
	parent.AddCommand(newPipelineImportCommand())
	var output, errorOutput bytes.Buffer
	parent.SetOut(&output)
	parent.SetErr(&errorOutput)
	parent.SetArgs(append([]string{name}, arguments...))
	executeError := parent.ExecuteContext(context.Background())
	return output.String(), errorOutput.String(), executeError
}

func runPipelineImportTest(t *testing.T, mock *pipelineImportMock, arguments ...string) (string, string, error) {
	t.Helper()
	return runPipelineImportAs(t, mock, "import", arguments...)
}

func decodeImportResult(t *testing.T, output string) map[string]any {
	t.Helper()
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("-o json is not JSON: %v\n%s", decodeError, output)
	}
	return decoded
}

func TestPipelineImportDetectsTheFormat(t *testing.T) {
	cases := []struct {
		name       string
		files      []string
		format     string
		alias      bool
		wantFormat string
		wantPaths  []string
		wantExit   int
		wantError  string
	}{
		{name: "github actions alone", files: importFormatFiles[client.CIFormatGitHubActions],
			wantFormat: client.CIFormatGitHubActions, wantPaths: importFormatFiles[client.CIFormatGitHubActions]},
		{name: "only yaml files count as workflows", files: []string{".github/workflows/ci.yml", ".github/workflows/notes.md"},
			wantFormat: client.CIFormatGitHubActions, wantPaths: []string{".github/workflows/ci.yml"}},
		{name: "gitlab ci alone", files: []string{".gitlab-ci.yml"},
			wantFormat: client.CIFormatGitLabCI, wantPaths: []string{".gitlab-ci.yml"}},
		{name: "bitbucket pipelines alone", files: []string{"bitbucket-pipelines.yml"},
			wantFormat: client.CIFormatBitbucketPipelines, wantPaths: []string{"bitbucket-pipelines.yml"}},
		{name: "circleci alone", files: []string{".circleci/config.yml"},
			wantFormat: client.CIFormatCircleCI, wantPaths: []string{".circleci/config.yml"}},
		{name: "a workflows directory with no workflow is not github actions", files: []string{".github/workflows/README.md", ".gitlab-ci.yml"},
			wantFormat: client.CIFormatGitLabCI, wantPaths: []string{".gitlab-ci.yml"}},
		{name: "nothing to convert names everything looked for", files: []string{"README.md"},
			wantExit: exitNotFound, wantError: ".github/workflows/*.yml or *.yaml, .gitlab-ci.yml, bitbucket-pipelines.yml, .circleci/config.yml"},
		{name: "several asks for --format", files: []string{".gitlab-ci.yml", ".circleci/config.yml"},
			wantExit: exitUsage, wantError: "--format github_actions|gitlab_ci|bitbucket_pipelines|circleci"},
		{name: "--format wins over several", files: []string{".gitlab-ci.yml", ".circleci/config.yml", ".github/workflows/ci.yml"},
			format: client.CIFormatCircleCI, wantFormat: client.CIFormatCircleCI, wantPaths: []string{".circleci/config.yml"}},
		{name: "--format naming what is not there", files: []string{".gitlab-ci.yml"}, format: client.CIFormatBitbucketPipelines,
			wantExit: exitNotFound, wantError: "found no Bitbucket Pipelines configuration"},
		{name: "an unknown --format", files: []string{".gitlab-ci.yml"}, format: "jenkins",
			wantExit: exitUsage, wantError: `--format "jenkins" is not a format this converts`},
		{name: "the github actions alias converts github actions among several", alias: true,
			files: []string{".gitlab-ci.yml", ".github/workflows/ci.yml"}, wantFormat: client.CIFormatGitHubActions,
			wantPaths: []string{".github/workflows/ci.yml"}},
		{name: "--format wins over the alias", alias: true, format: client.CIFormatGitLabCI,
			files: []string{".gitlab-ci.yml", ".github/workflows/ci.yml"}, wantFormat: client.CIFormatGitLabCI,
			wantPaths: []string{".gitlab-ci.yml"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			directory := repositoryWithFiles(t, tc.files...)
			tools := stubImportTools(t, &importTools{})
			mock := &pipelineImportMock{conversion: importConversion(tc.wantFormat)}
			arguments := []string{"--directory", directory, "--dry-run"}
			if tc.format != "" {
				arguments = append(arguments, "--format", tc.format)
			}
			name := "import"
			if tc.alias {
				name = importGitHubActionsAlias
			}
			_, _, executeError := runPipelineImportAs(t, mock, name, arguments...)
			if tc.wantError != "" {
				if executeError == nil || !strings.Contains(executeError.Error(), tc.wantError) {
					t.Fatalf("error = %v, want it to contain %q", executeError, tc.wantError)
				}
				if exitCodeFor(executeError) != tc.wantExit {
					t.Fatalf("exit code = %d, want %d", exitCodeFor(executeError), tc.wantExit)
				}
				if mock.convertCalls != 0 {
					t.Fatal("nothing may be sent when detection refuses")
				}
				return
			}
			if executeError != nil {
				t.Fatalf("import error = %v", executeError)
			}
			if mock.request.Format != tc.wantFormat {
				t.Fatalf("format sent = %q, want %q", mock.request.Format, tc.wantFormat)
			}
			var paths []string
			for _, file := range mock.request.Files {
				paths = append(paths, file.Path)
				if !strings.Contains(file.Content, file.Path) {
					t.Errorf("the content of %s was not sent: %q", file.Path, file.Content)
				}
			}
			if strings.Join(paths, ",") != strings.Join(tc.wantPaths, ",") {
				t.Fatalf("paths sent = %v, want %v", paths, tc.wantPaths)
			}
			if len(tools.calls) != 0 {
				t.Fatalf("a dry run runs no tool: %v", tools.calls)
			}
		})
	}
}

func TestPipelineImportDryRunWritesNothingForEveryFormat(t *testing.T) {
	for format, files := range importFormatFiles {
		t.Run(format, func(t *testing.T) {
			directory := repositoryWithFiles(t, files...)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", directory, "--dry-run", "--remove-workflows")
			if executeError != nil {
				t.Fatal(executeError)
			}
			if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil {
				t.Fatal("a dry run wrote .ankra")
			}
			for _, file := range files {
				if _, statError := os.Stat(filepath.Join(directory, filepath.FromSlash(file))); statError != nil {
					t.Fatalf("a dry run removed %s", file)
				}
			}
			if len(tools.calls) != 0 || !strings.Contains(output, "Dry run: nothing was written") {
				t.Fatalf("calls %v, output %s", tools.calls, output)
			}
		})
	}
}

func TestPipelineImportJavaScriptActionsIsGitHubActionsOnly(t *testing.T) {
	mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
	stubImportTools(t, &importTools{})
	directory := repositoryWithFiles(t, ".github/workflows/ci.yml")
	if _, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--dry-run"); executeError != nil ||
		mock.request.JavaScriptActions {
		t.Fatalf("the runner must be off by default: %v %v", executeError, mock.request.JavaScriptActions)
	}
	if _, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--dry-run",
		"--javascript-actions"); executeError != nil || !mock.request.JavaScriptActions {
		t.Fatalf("the opt-in was not sent: %v %v", executeError, mock.request.JavaScriptActions)
	}
	for _, format := range []string{client.CIFormatGitLabCI, client.CIFormatBitbucketPipelines, client.CIFormatCircleCI} {
		refused := &pipelineImportMock{conversion: importConversion(format)}
		_, _, executeError := runPipelineImportTest(t, refused, "--directory",
			repositoryWithFiles(t, importFormatFiles[format]...), "--dry-run", "--javascript-actions")
		if executeError == nil || !strings.Contains(executeError.Error(), "--javascript-actions runs GitHub actions") ||
			exitCodeFor(executeError) != exitUsage || refused.convertCalls != 0 {
			t.Fatalf("%s: error = %v (exit %d), calls %d", format, executeError, exitCodeFor(executeError), refused.convertCalls)
		}
	}
}

func TestPipelineImportOpensTheReviewRequestOnTheOriginsHost(t *testing.T) {
	const gitLabPushOutput = "remote:\nremote: To create a merge request for ankra/import-gitlab-ci, visit:\n" +
		"remote:   https://gitlab.com/acme/platform/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci\nremote:"
	cases := []struct {
		name         string
		format       string
		tools        importTools
		base         string
		wantTool     string
		wantArgs     []string
		wantURL      string
		wantOpened   bool
		wantHost     string
		wantProvider string
		wantText     []string
	}{
		{name: "github opens the pull request with gh", format: client.CIFormatGitHubActions,
			tools: importTools{remoteURL: "git@github.com:acme/shop.git"}, base: "main",
			wantTool: "gh pr create", wantArgs: []string{"--title", "ci: run on Ankra Pipelines, converted from GitHub Actions",
				"--head", "ankra/import-github-actions", "--base", "main"},
			wantURL: "https://github.com/acme/shop/pull/7", wantOpened: true, wantHost: "github.com", wantProvider: "github",
			wantText: []string{"Pull request: https://github.com/acme/shop/pull/7"}},
		{name: "gitlab with glab opens the merge request", format: client.CIFormatGitLabCI,
			tools: importTools{remoteURL: "https://gitlab.com/acme/platform/shop.git", installed: []string{"glab"},
				defaultBranch: "trunk", glabOutput: "Creating merge request for ankra/import-gitlab-ci into trunk in acme/platform/shop\n\n" +
					"!12 ci: run on Ankra Pipelines, converted from GitLab CI (ankra/import-gitlab-ci)\n" +
					" https://gitlab.com/acme/platform/shop/-/merge_requests/12\n"},
			wantTool: "glab mr create", wantArgs: []string{"--source-branch", "ankra/import-gitlab-ci", "--target-branch", "trunk",
				"--title", "ci: run on Ankra Pipelines, converted from GitLab CI", "--yes"},
			wantURL: "https://gitlab.com/acme/platform/shop/-/merge_requests/12", wantOpened: true, wantHost: "gitlab.com",
			wantProvider: "gitlab", wantText: []string{"Merge request: https://gitlab.com/acme/platform/shop/-/merge_requests/12"}},
		{name: "gitlab with glab targets --base", format: client.CIFormatGitLabCI, base: "release",
			tools: importTools{remoteURL: "git@gitlab.example.com:acme/shop.git", installed: []string{"glab"}, defaultBranch: "trunk",
				glabOutput: "https://gitlab.example.com/acme/shop/-/merge_requests/3"},
			wantTool: "glab mr create", wantArgs: []string{"--target-branch", "release"},
			wantURL: "https://gitlab.example.com/acme/shop/-/merge_requests/3", wantOpened: true, wantHost: "gitlab.example.com",
			wantProvider: "gitlab"},
		{name: "gitlab without glab prints the page GitLab's push printed", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "git@gitlab.com:acme/platform/shop.git", pushOutput: gitLabPushOutput},
			wantURL:  "https://gitlab.com/acme/platform/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "gitlab.com", wantProvider: "gitlab",
			wantText: []string{"glab is not installed, so no merge request was opened. Open the merge request at https://gitlab.com/acme/platform/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci, with the report above as its description."}},
		{name: "gitlab without glab builds the page when the push printed none", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "ssh://git@code-gitlab.corp.example:2222/platform/team/shop.git"},
			wantURL:  "https://code-gitlab.corp.example/platform/team/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "code-gitlab.corp.example", wantProvider: "gitlab", wantText: []string{"glab is not installed"}},
		{name: "a failing glab still leaves the page to open", format: client.CIFormatGitLabCI,
			tools:    importTools{remoteURL: "git@gitlab.com:acme/shop.git", installed: []string{"glab"}, failing: []string{"glab mr create"}},
			wantTool: "glab mr create",
			wantURL:  "https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
			wantHost: "gitlab.com", wantProvider: "gitlab", wantText: []string{"glab mr create failed (exit status 1: refused by the stub)"}},
		{name: "bitbucket prints the page that opens the pull request", format: client.CIFormatBitbucketPipelines,
			tools:    importTools{remoteURL: "git@bitbucket.org:acme/shop.git"},
			wantURL:  "https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-bitbucket-pipelines&t=1",
			wantHost: "bitbucket.org", wantProvider: "bitbucket_cloud",
			wantText: []string{"Open the pull request at https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-bitbucket-pipelines&t=1"}},
		{name: "another host is told to open it there", format: client.CIFormatCircleCI,
			tools:    importTools{remoteURL: "https://git.example.com/acme/shop.git"},
			wantHost: "git.example.com",
			wantText: []string{"No pull request was opened, because origin is on git.example.com, not GitHub, GitLab or Bitbucket Cloud: open it on the repository's host"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			directory := repositoryWithFiles(t, importFormatFiles[tc.format]...)
			tools := stubImportTools(t, &tc.tools)
			arguments := []string{"--directory", directory}
			if tc.base != "" {
				arguments = append(arguments, "--base", tc.base)
			}
			mock := &pipelineImportMock{conversion: importConversion(tc.format)}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			if executeError != nil {
				t.Fatalf("import error = %v", executeError)
			}
			written, readError := os.ReadFile(filepath.Join(directory, ".ankra", "pipeline.yaml"))
			if readError != nil || string(written) != "kind: Pipeline\n" {
				t.Fatalf("pipeline file = %q, %v", written, readError)
			}
			if push, pushed := tools.find("git push -u origin ankra/import-"); !pushed {
				t.Fatalf("the branch was not pushed: %v", tools.calls)
			} else if strings.Contains(push.String(), " -q") {
				t.Fatalf("the push must not be quiet, its remote: lines carry the review page: %s", push)
			}
			if tc.wantTool != "" {
				call, called := tools.find(tc.wantTool)
				if !called {
					t.Fatalf("%s was not run: %v", tc.wantTool, tools.calls)
				}
				joined := "\x00" + strings.Join(call.arguments, "\x00") + "\x00"
				for index := 0; index+1 < len(tc.wantArgs); index += 2 {
					if !strings.Contains(joined, "\x00"+tc.wantArgs[index]+"\x00"+tc.wantArgs[index+1]+"\x00") {
						t.Errorf("%s lacks %s %s: %q", tc.wantTool, tc.wantArgs[index], tc.wantArgs[index+1], call.arguments)
					}
				}
				if len(tc.wantArgs)%2 == 1 && !strings.Contains(joined, "\x00"+tc.wantArgs[len(tc.wantArgs)-1]+"\x00") {
					t.Errorf("%s lacks %s: %q", tc.wantTool, tc.wantArgs[len(tc.wantArgs)-1], call.arguments)
				}
				if !strings.Contains(joined, "Not carried across") {
					t.Errorf("the review request's description must be the report: %q", call.arguments)
				}
			}
			for _, tool := range []string{"gh", "glab"} {
				if _, called := tools.find(tool + " "); called && !strings.HasPrefix(tc.wantTool, tool+" ") {
					t.Errorf("%s must not run for %s: %v", tool, tc.tools.remoteURL, tools.calls)
				}
			}
			for _, expectedText := range tc.wantText {
				if !strings.Contains(output, expectedText) {
					t.Errorf("output lacks %q:\n%s", expectedText, output)
				}
			}

			jsonOutput, _, jsonError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(tc.format)},
				append(arguments, "--directory", repositoryWithFiles(t, importFormatFiles[tc.format]...), "-o", "json")...)
			if jsonError != nil {
				t.Fatalf("-o json error = %v", jsonError)
			}
			decoded := decodeImportResult(t, jsonOutput)
			if decoded["review_url"] != nil && decoded["review_url"] != tc.wantURL || decoded["review_url"] == nil && tc.wantURL != "" {
				t.Errorf("review_url = %v, want %q", decoded["review_url"], tc.wantURL)
			}
			if decoded["review_opened"] != tc.wantOpened {
				t.Errorf("review_opened = %v, want %v", decoded["review_opened"], tc.wantOpened)
			}
			if decoded["host"] != tc.wantHost {
				t.Errorf("host = %v, want %q", decoded["host"], tc.wantHost)
			}
			if provider, _ := decoded["provider"].(string); provider != tc.wantProvider {
				t.Errorf("provider = %q, want %q", provider, tc.wantProvider)
			}
			if decoded["format"] != tc.format || decoded["branch"] != "ankra/import-"+strings.ReplaceAll(tc.format, "_", "-") {
				t.Errorf("format = %v, branch = %v", decoded["format"], decoded["branch"])
			}
			if tc.wantProvider == "gitlab" {
				for what, text := range map[string]string{"output": output, "-o json": jsonOutput} {
					if strings.Contains(strings.ToLower(text), "pull request") {
						t.Errorf("GitLab calls it a merge request, but the %s says pull request:\n%s", what, text)
					}
				}
			}
		})
	}
}

func TestPipelineImportCommitsUnderTheSourcesName(t *testing.T) {
	directory := repositoryWithFiles(t, ".gitlab-ci.yml")
	tools := stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
	if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
		"--directory", directory, "--branch", "ci/ankra"); executeError != nil {
		t.Fatal(executeError)
	}
	want := []string{
		"git checkout -b ci/ankra",
		"git add .ankra/pipeline.yaml",
		"git commit -q -m ci: run on Ankra Pipelines, converted from GitLab CI -- .ankra/pipeline.yaml",
		"git push -u origin ci/ankra",
	}
	if got := tools.mutatingCalls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPipelineImportRemoveWorkflowsRemovesTheConvertedFilesOfEveryFormat(t *testing.T) {
	for format, files := range importFormatFiles {
		t.Run(format+" in the commit", func(t *testing.T) {
			directory := repositoryWithFiles(t, append([]string{"README.md"}, files...)...)
			tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", directory, "--remove-workflows"); executeError != nil {
				t.Fatal(executeError)
			}
			removal, removed := tools.find("git rm -q --")
			if !removed || strings.Join(removal.arguments[3:], ",") != strings.Join(files, ",") {
				t.Fatalf("git rm = %v, want %v", removal.arguments, files)
			}
			commit, _ := tools.find("git commit")
			if !strings.HasSuffix(commit.String(), " -- .ankra/pipeline.yaml "+strings.Join(files, " ")) {
				t.Fatalf("the removal must be in the same commit: %s", commit)
			}
		})
		t.Run(format+" without a pull request", func(t *testing.T) {
			directory := repositoryWithFiles(t, append([]string{"README.md"}, files...)...)
			tools := stubImportTools(t, &importTools{})
			if _, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(format)},
				"--directory", directory, "--remove-workflows", "--no-pull-request"); executeError != nil {
				t.Fatal(executeError)
			}
			if calls := tools.mutatingCalls(); len(calls) != 0 {
				t.Fatalf("--no-pull-request makes no branch, commit or push: %v", calls)
			}
			for _, file := range files {
				if _, statError := os.Stat(filepath.Join(directory, filepath.FromSlash(file))); statError == nil {
					t.Fatalf("--remove-workflows left %s in place", file)
				}
			}
			if _, statError := os.Stat(filepath.Join(directory, "README.md")); statError != nil {
				t.Fatal("--remove-workflows removed a file it did not convert")
			}
		})
	}
}

func TestPipelineImportNextSteps(t *testing.T) {
	secretNote := client.CIConversionNote{Source: ".github/workflows/ci.yml",
		Message: `workflow secret NPM_TOKEN is read from the organisation variable "NPM_TOKEN" and delivered to the stages that used it as $NPM_TOKEN; create that variable before the first run, or the run refuses the step naming it`}
	isWorkspacesOnly := true
	cases := []struct {
		name           string
		format         string
		remoteURL      string
		repositories   []client.PipelineRepository
		listError      error
		noPullRequest  bool
		notes          []client.CIConversionNote
		wantConnection string
		wantSteps      []string
		refusedSteps   []string
		wantListFilter string
	}{
		{name: "connected", format: client.CIFormatGitHubActions, remoteURL: "git@github.com:Acme/Shop.git",
			repositories:   []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}},
			wantConnection: pipelinesConnected, wantListFilter: "github",
			wantSteps:    []string{"Acme/Shop is connected to Ankra Pipelines", "Make the 'Ankra pipeline' check the required one in branch protection, in place of the GitHub Actions checks."},
			refusedSteps: []string{"repositories connect", "webhook"}},
		{name: "connected for workspaces only", format: client.CIFormatGitHubActions, remoteURL: "git@github.com:acme/shop.git",
			repositories:   []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop", WorkspacesOnly: &isWorkspacesOnly}},
			wantConnection: pipelinesConnected,
			wantSteps:      []string{"ankra pipeline repositories set-mode r1 pipelines"}},
		{name: "not connected on GitLab names the connect command and the webhook", format: client.CIFormatGitLabCI,
			remoteURL:      "git@gitlab.com:acme/platform/shop.git",
			repositories:   []client.PipelineRepository{{ID: "r9", Provider: "gitlab", Owner: "acme", Name: "shop"}},
			wantConnection: pipelinesNotConnected, wantListFilter: "gitlab",
			wantSteps: []string{
				"acme/platform/shop is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider gitlab --owner acme/platform --name shop --credential <org-git-credential>",
				"https://docs.ankra.ai/integrations/gitlab",
				".gitlab-ci.yml is removed",
			}},
		{name: "not connected on Bitbucket uses the flag's spelling", format: client.CIFormatBitbucketPipelines,
			remoteURL: "https://bitbucket.org/acme/shop.git", wantConnection: pipelinesNotConnected, wantListFilter: "bitbucket_cloud",
			wantSteps:    []string{"ankra pipeline repositories connect --provider bitbucket --owner acme --name shop"},
			refusedSteps: []string{"webhook"}},
		{name: "a failed lookup never says not connected", format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			listError: errors.New("connection reset"), wantConnection: pipelinesUnknown,
			wantSteps:    []string{"Could not tell whether acme/shop is connected to Ankra Pipelines (connection reset)", "webhook"},
			refusedSteps: []string{"not connected", "repositories connect"}},
		{name: "another host cannot be told", format: client.CIFormatCircleCI, remoteURL: "https://git.example.com/acme/shop.git",
			wantConnection: pipelinesUnknown,
			wantSteps:      []string{"Could not tell whether this repository is connected to Ankra Pipelines (origin is on git.example.com"},
			refusedSteps:   []string{"not connected"}},
		{name: "no origin without a pull request cannot be told", format: client.CIFormatGitHubActions, noPullRequest: true,
			wantConnection: pipelinesUnknown,
			wantSteps:      []string{"Could not tell whether this repository is connected to Ankra Pipelines (there is no origin remote URL"}},
		{name: "the organisation variables the secrets are read from", format: client.CIFormatGitHubActions,
			remoteURL: "git@github.com:acme/shop.git", notes: []client.CIConversionNote{secretNote, secretNote},
			wantConnection: pipelinesNotConnected,
			wantSteps:      []string{"Create the organisation variables the pipeline reads secrets from before its first run: NPM_TOKEN (ankra org variables set"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			directory := repositoryWithFiles(t, importFormatFiles[tc.format]...)
			stubImportTools(t, &importTools{remoteURL: tc.remoteURL})
			conversion := importConversion(tc.format)
			if tc.notes != nil {
				conversion.Notes = tc.notes
			}
			mock := &pipelineImportMock{conversion: conversion, repositories: tc.repositories, listError: tc.listError}
			arguments := []string{"--directory", directory, "-o", "json"}
			if tc.noPullRequest {
				arguments = append(arguments, "--no-pull-request")
			}
			output, _, executeError := runPipelineImportTest(t, mock, arguments...)
			if executeError != nil {
				t.Fatalf("import error = %v", executeError)
			}
			decoded := decodeImportResult(t, output)
			if decoded["pipelines_connection"] != tc.wantConnection {
				t.Errorf("pipelines_connection = %v, want %s", decoded["pipelines_connection"], tc.wantConnection)
			}
			stepList, _ := decoded["next_steps"].([]any)
			var steps []string
			for _, step := range stepList {
				steps = append(steps, step.(string))
				if strings.Contains(step.(string), "\n") {
					t.Errorf("a next step is one line: %q", step)
				}
			}
			joined := strings.Join(steps, "\n")
			for _, want := range tc.wantSteps {
				if !strings.Contains(joined, want) {
					t.Errorf("next steps lack %q:\n%s", want, joined)
				}
			}
			for _, refused := range tc.refusedSteps {
				if strings.Contains(joined, refused) {
					t.Errorf("next steps must not say %q:\n%s", refused, joined)
				}
			}
			if strings.Count(joined, "NPM_TOKEN") > 1 {
				t.Errorf("a variable is named once:\n%s", joined)
			}
			if tc.wantListFilter != "" && (len(mock.listOptions) == 0 || mock.listOptions[0].Provider != tc.wantListFilter) {
				t.Errorf("the lookup must filter on %s: %+v", tc.wantListFilter, mock.listOptions)
			}
		})
	}
}

func TestPipelineImportGetsThePullRequestARun(t *testing.T) {
	protectedHash := "9f2c" + strings.Repeat("0", 60)
	emptyHash := emptyProtectedHash
	gitHubOwner := "Acme"
	otherOwner := "someone-else"
	applicationID := "app-1"
	isWorkspacesOnly := true
	connected := []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme", Name: "shop"}}
	gitLabConnected := []client.PipelineRepository{{ID: "g1", Provider: "gitlab", Owner: "acme", Name: "shop"}}
	const protectedYAML = "kind: Pipeline\nsecrets: [NPM_TOKEN]\nstages:\n  - name: test\n    run: make test\n    services:\n      - image: postgres:16\n"
	cases := []struct {
		name            string
		format          string
		remoteURL       string
		pipelineYAML    string
		preexisting     bool
		arguments       []string
		mock            pipelineImportMock
		wantError       string
		wantConnect     *client.ConnectPipelineRepositoryRequest
		wantPutTo       string
		wantApproved    []string
		wantJSON        map[string]any
		wantSteps       []string
		refusedSteps    []string
		wantGetCalls    int
		wantCredentials int
	}{
		{name: "connected with no definition records the pipeline before the push",
			mock: pipelineImportMock{repositories: connected}, wantPutTo: "r1", wantGetCalls: 1,
			wantJSON: map[string]any{"repository_id": "r1", "connected_now": false, "definition_recorded": true,
				"definition_id": "def-1", "needs_approval": false, "approved": false},
			wantSteps: []string{"acme/shop is connected to Ankra Pipelines (repository r1).",
				"Recorded the pipeline as the repository's definition, so the pull request gets its run now; watch it with: ankra pipeline list --repository r1",
				"Merging the pull request makes the committed .ankra/pipeline.yaml the definition of record."},
			refusedSteps: []string{"needs approval", "repositories connect"}},
		{name: "a generated definition is replaced",
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "generated", SpecYAML: "kind: Pipeline\nstages: []\n"}},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": true}},
		{name: "a committed definition is never replaced",
			mock: pipelineImportMock{repositories: connected,
				currentDefinition: &client.PipelineDefinition{Source: "repository"}},
			wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false, "repository_id": "r1"},
			wantSteps:    []string{"Did not record the pipeline as acme/shop's definition: its definition comes from its committed .ankra/pipeline.yaml, which the import never replaces; merging the pull request makes the converted file the definition."},
			refusedSteps: []string{"Recorded the pipeline", "pipeline list --repository"}},
		{name: "an existing pipeline file overwritten with --force is not recorded",
			preexisting: true, arguments: []string{"--force"}, mock: pipelineImportMock{repositories: connected},
			wantJSON:     map[string]any{"definition_recorded": false},
			wantSteps:    []string{"the checkout already had a .ankra/pipeline.yaml, a definition the repository commits, which the import never replaces"},
			refusedSteps: []string{"Recorded the pipeline"}},
		{name: "an application's repository keeps the application's pipeline",
			mock: pipelineImportMock{repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme",
				Name: "shop", ApplicationID: &applicationID}}},
			wantJSON:  map[string]any{"definition_recorded": false},
			wantSteps: []string{"the repository belongs to an application"}},
		{name: "a repository connected for workspaces only records nothing",
			mock: pipelineImportMock{repositories: []client.PipelineRepository{{ID: "r1", Provider: "github", Owner: "acme",
				Name: "shop", WorkspacesOnly: &isWorkspacesOnly}}},
			wantJSON:     map[string]any{"definition_recorded": false, "pipelines_connection": "connected"},
			wantSteps:    []string{"ankra pipeline repositories set-mode r1 pipelines"},
			refusedSteps: []string{"Recorded the pipeline"}},
		{name: "a failed record is said, and the import still opens the pull request",
			mock:      pipelineImportMock{repositories: connected, putError: errors.New("the pipeline cannot be planned")},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"definition_recorded": false, "review_opened": true},
			wantSteps: []string{"Recording the pipeline as acme/shop's definition failed (the pipeline cannot be planned), so the pull request may get no run before it merges."}},
		{name: "not connected and exactly one GitHub credential of the owner connects it",
			remoteURL: "git@github.com:Acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{
				{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner},
				{Name: "gh-other", Provider: "github", AccountLogin: &otherOwner},
				{Name: "gl", Provider: "gitlab"},
			}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "Acme", Name: "shop",
				CredentialName: "gh-acme", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1,
			wantJSON: map[string]any{"pipelines_connection": "connected", "connected_now": true, "repository_id": "new-repo",
				"definition_recorded": true},
			wantSteps: []string{"Connected Acme/shop to Ankra Pipelines with the credential gh-acme (repository new-repo).",
				"watch it with: ankra pipeline list --repository new-repo"}},
		{name: "two credentials of the owner leave the connect to a person",
			mock: pipelineImportMock{credentials: []client.Credential{
				{Name: "gh-a", Provider: "github", AccountLogin: &gitHubOwner},
				{Name: "gh-b", Provider: "github", AccountLogin: &gitHubOwner},
			}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "not_connected", "definition_recorded": false},
			wantSteps: []string{"acme/shop is not connected to Ankra Pipelines and 2 credentials match it (gh-a, gh-b); connect it with the one to use: " +
				"ankra pipeline repositories connect --provider github --owner acme --name shop --credential <org-git-credential> --default-branch main"},
			refusedSteps: []string{"Recorded the pipeline", "pipeline list --repository"}},
		{name: "a GitHub credential of another account does not match",
			mock:            pipelineImportMock{credentials: []client.Credential{{Name: "gh-other", Provider: "github", AccountLogin: &otherOwner}}},
			wantCredentials: 1,
			wantJSON:        map[string]any{"pipelines_connection": "not_connected"},
			wantSteps:       []string{"no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider github"}},
		{name: "GitLab matches the one GitLab credential by provider",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/platform/shop.git",
			mock:            pipelineImportMock{credentials: []client.Credential{{Name: "gl-token", Provider: "gitlab"}}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "gitlab", Owner: "acme/platform", Name: "shop",
				CredentialName: "gl-token", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1,
			wantSteps: []string{"Connected acme/platform/shop to Ankra Pipelines with the credential gl-token",
				"The GitLab project needs the Ankra webhook",
				"Recorded the pipeline as the repository's definition, so the merge request gets its run once it is opened",
				"Merging the merge request makes the committed .ankra/pipeline.yaml the definition of record."},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "GitLab's notes say merge request",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			mock: pipelineImportMock{repositories: gitLabConnected,
				currentDefinition: &client.PipelineDefinition{Source: "repository"}},
			wantGetCalls: 1,
			wantSteps:    []string{"which the import never replaces; merging the merge request makes the converted file the definition."},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "GitLab's approval lines say merge request",
			format: client.CIFormatGitLabCI, remoteURL: "git@gitlab.com:acme/shop.git",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: gitLabConnected,
				stored: &client.PipelineDefinition{Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "g1", wantGetCalls: 1,
			wantError: "approve it from the merge request's run",
			wantSteps: []string{"with 'ankra pipeline definitions approve <definition-id>', the id the merge request's run names.",
				"so the merge request gets its run once it is opened"},
			refusedSteps: []string{"pull request", "Pull request"}},
		{name: "Bitbucket matches the one Bitbucket Cloud credential by provider",
			format: client.CIFormatBitbucketPipelines, remoteURL: "git@bitbucket.org:acme/shop.git",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "bb-a", Provider: "bitbucket_cloud"},
				{Name: "gh", Provider: "github", AccountLogin: &gitHubOwner}}},
			wantCredentials: 1,
			wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "bitbucket_cloud", Owner: "acme", Name: "shop",
				CredentialName: "bb-a", DefaultBranch: "main"},
			wantPutTo: "new-repo", wantGetCalls: 1},
		{name: "a repository connected meanwhile is used",
			mock: pipelineImportMock{credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}},
				connectError: &client.PipelineRepositoryAlreadyConnectedError{Detail: "already connected", RepositoryID: "r7"}},
			wantCredentials: 1, wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "acme",
				Name: "shop", CredentialName: "gh-acme", DefaultBranch: "main"},
			wantPutTo: "r7", wantGetCalls: 1, wantJSON: map[string]any{"repository_id": "r7"}},
		{name: "a failed connect names the command", mock: pipelineImportMock{
			credentials:  []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}},
			connectError: errors.New("the credential cannot read acme/shop")},
			wantCredentials: 1, wantConnect: &client.ConnectPipelineRepositoryRequest{Provider: "github", Owner: "acme",
				Name: "shop", CredentialName: "gh-acme", DefaultBranch: "main"},
			wantJSON: map[string]any{"pipelines_connection": "not_connected", "definition_recorded": false},
			wantSteps: []string{"Connecting acme/shop to Ankra Pipelines with the credential gh-acme failed (the credential cannot read acme/shop); " +
				"connect it: ankra pipeline repositories connect"}},
		{name: "protected sections are named with the approval command",
			pipelineYAML: protectedYAML,
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1,
			wantJSON: map[string]any{"needs_approval": true, "approved": false, "definition_id": "def-9",
				"protected_sections": []any{"secrets", "services"}},
			wantSteps: []string{"The pipeline declares protected sections (secrets, services): its runs wait as 'needs approval' until an administrator approves them: ankra pipeline definitions approve def-9"}},
		{name: "definition_id names the definition to approve",
			pipelineYAML: protectedYAML,
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{DefinitionID: "def-10", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1,
			wantJSON:  map[string]any{"definition_id": "def-10", "needs_approval": true},
			wantSteps: []string{"ankra pipeline definitions approve def-10"}},
		{name: "definition_id wins over id, and --approve approves it",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{DefinitionID: "def-10", ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-10"},
			wantJSON: map[string]any{"definition_id": "def-10", "approved": true}},
		{name: "an empty protected hash needs no approval",
			pipelineYAML: protectedYAML,
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &emptyHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantJSON: map[string]any{"needs_approval": false},
			refusedSteps: []string{"needs approval", "definitions approve"}},
		{name: "--approve approves the protected sections before the push",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-9"},
			wantJSON:     map[string]any{"needs_approval": true, "approved": true},
			wantSteps:    []string{"Approved the pipeline's protected sections (secrets, services) as trusted authority."},
			refusedSteps: []string{"definitions approve"}},
		{name: "--approve refused by the platform fails with its words after the pull request opens",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored:       &client.PipelineDefinition{ID: "def-9", Source: "generated", ProtectedHash: &protectedHash},
				approveError: errors.New("approving a pipeline definition needs a person's own login, not a service account")},
			wantPutTo: "r1", wantGetCalls: 1, wantApproved: []string{"def-9"},
			wantError: "approving a pipeline definition needs a person's own login, not a service account",
			wantJSON: map[string]any{"approved": false, "review_opened": true,
				"approval_error": "approving a pipeline definition needs a person's own login, not a service account"},
			wantSteps: []string{"ankra pipeline definitions approve def-9"}},
		{name: "--approve cannot approve a definition the platform does not name",
			pipelineYAML: protectedYAML, arguments: []string{"--approve"},
			mock: pipelineImportMock{repositories: connected,
				stored: &client.PipelineDefinition{Source: "generated", ProtectedHash: &protectedHash}},
			wantPutTo: "r1", wantGetCalls: 1,
			wantError: "this Ankra platform does not name the definition it stored",
			wantJSON:  map[string]any{"approved": false, "needs_approval": true},
			wantSteps: []string{"with 'ankra pipeline definitions approve <definition-id>', the id the pull request's run names."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			format := tc.format
			if format == "" {
				format = client.CIFormatGitHubActions
			}
			remoteURL := tc.remoteURL
			if remoteURL == "" {
				remoteURL = "git@github.com:acme/shop.git"
			}
			files := importFormatFiles[format]
			if tc.preexisting {
				files = append(append([]string{}, files...), ".ankra/pipeline.yaml")
			}
			for _, structured := range []bool{false, true} {
				directory := repositoryWithFiles(t, files...)
				tools := stubImportTools(t, &importTools{remoteURL: remoteURL, defaultBranch: "main"})
				mock := tc.mock
				mock.conversion = importConversion(format)
				if tc.pipelineYAML != "" {
					mock.conversion.PipelineYAML = tc.pipelineYAML
				}
				pushedBeforePut := false
				mock.onPut = func() {
					_, pushedBeforePut = tools.find("git push")
				}
				arguments := append([]string{"--directory", directory}, tc.arguments...)
				if structured {
					arguments = append(arguments, "-o", "json")
				}
				output, _, executeError := runPipelineImportTest(t, &mock, arguments...)
				switch {
				case tc.wantError == "" && executeError != nil:
					t.Fatalf("import error = %v", executeError)
				case tc.wantError != "" && (executeError == nil || !strings.Contains(executeError.Error(), tc.wantError)):
					t.Fatalf("import error = %v, want %q", executeError, tc.wantError)
				}
				if _, pushed := tools.find("git push"); !pushed {
					t.Fatalf("the branch must still be pushed: %v", tools.calls)
				}
				if pushedBeforePut {
					t.Fatal("the pipeline must be recorded before the push, so the pull request's run plans from it")
				}
				if tc.wantPutTo == "" && len(mock.puts) != 0 {
					t.Fatalf("nothing may be recorded: %v", mock.putSelectors)
				}
				if tc.wantPutTo != "" {
					if len(mock.puts) != 1 || mock.putSelectors[0].RepositoryID != tc.wantPutTo ||
						mock.puts[0] != mock.conversion.PipelineYAML {
						t.Fatalf("puts = %v to %+v, want the converted pipeline to %s", mock.puts, mock.putSelectors, tc.wantPutTo)
					}
				}
				if mock.getCalls != tc.wantGetCalls {
					t.Errorf("definition reads = %d, want %d", mock.getCalls, tc.wantGetCalls)
				}
				if mock.credentialsCalls != tc.wantCredentials {
					t.Errorf("credential listings = %d, want %d", mock.credentialsCalls, tc.wantCredentials)
				}
				switch {
				case tc.wantConnect == nil && len(mock.connectRequests) != 0:
					t.Errorf("nothing may be connected: %+v", mock.connectRequests)
				case tc.wantConnect != nil && (len(mock.connectRequests) != 1 || mock.connectRequests[0] != *tc.wantConnect):
					t.Errorf("connect = %+v, want %+v", mock.connectRequests, *tc.wantConnect)
				}
				if strings.Join(mock.approvals, ",") != strings.Join(tc.wantApproved, ",") {
					t.Errorf("approvals = %v, want %v", mock.approvals, tc.wantApproved)
				}
				var steps string
				if structured {
					decoded := decodeImportResult(t, output)
					for key, want := range tc.wantJSON {
						if got := decoded[key]; fmt.Sprint(got) != fmt.Sprint(want) {
							t.Errorf("%s = %v, want %v", key, got, want)
						}
					}
					stepList, _ := decoded["next_steps"].([]any)
					for _, step := range stepList {
						steps += step.(string) + "\n"
					}
				} else {
					steps = output
				}
				for _, want := range tc.wantSteps {
					if !strings.Contains(steps, want) {
						t.Errorf("structured=%v: next steps lack %q:\n%s", structured, want, steps)
					}
				}
				for _, refused := range tc.refusedSteps {
					if strings.Contains(steps, refused) {
						t.Errorf("structured=%v: next steps must not say %q:\n%s", structured, refused, steps)
					}
				}
			}
		})
	}
}

func TestPipelineImportRecordsNothingWithoutAPullRequest(t *testing.T) {
	gitHubOwner := "acme"
	for _, arguments := range [][]string{{"--dry-run"}, {"--no-pull-request"}} {
		t.Run(arguments[0], func(t *testing.T) {
			directory := repositoryWithFiles(t, importFormatFiles[client.CIFormatGitHubActions]...)
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git", defaultBranch: "main"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions),
				credentials: []client.Credential{{Name: "gh-acme", Provider: "github", AccountLogin: &gitHubOwner}}}
			output, _, executeError := runPipelineImportTest(t, mock, append([]string{"--directory", directory, "-o", "json"},
				arguments...)...)
			if executeError != nil {
				t.Fatal(executeError)
			}
			if calls := mock.platformCalls(); calls != 0 {
				t.Fatalf("%s must connect, read, record and approve nothing: %d platform calls (credentials %d, connects %v, puts %d)",
					arguments[0], calls, mock.credentialsCalls, mock.connectRequests, len(mock.puts))
			}
			decoded := decodeImportResult(t, output)
			if decoded["definition_recorded"] != false || decoded["connected_now"] != false {
				t.Fatalf("definition_recorded = %v, connected_now = %v", decoded["definition_recorded"], decoded["connected_now"])
			}
			if arguments[0] == "--no-pull-request" {
				if decoded["pipelines_connection"] != pipelinesNotConnected {
					t.Errorf("pipelines_connection = %v", decoded["pipelines_connection"])
				}
				steps := fmt.Sprint(decoded["next_steps"])
				if !strings.Contains(steps, "acme/shop is not connected to Ankra Pipelines yet; connect it: ankra pipeline repositories connect") {
					t.Errorf("next steps = %s", steps)
				}
			}
		})
	}
	t.Run("--approve with either is a usage error", func(t *testing.T) {
		for _, flag := range []string{"--dry-run", "--no-pull-request"} {
			directory := repositoryWithFiles(t, importFormatFiles[client.CIFormatGitHubActions]...)
			stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
			mock := &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)}
			_, _, executeError := runPipelineImportTest(t, mock, "--directory", directory, "--approve", flag)
			if executeError == nil || exitCodeFor(executeError) != exitUsage {
				t.Fatalf("%s --approve = %v, want a usage error", flag, executeError)
			}
			if mock.convertCalls != 0 {
				t.Fatalf("%s --approve must refuse before converting", flag)
			}
		}
	})
}

func TestPipelineImportNamesTheProtectedSections(t *testing.T) {
	cases := []struct {
		yaml string
		want string
	}{
		{"kind: Pipeline\nstages:\n  - name: test\n    run: make\n", ""},
		{"permissions:\n  contents: write\nsecrets: [A]\ncredentials: [c]\nservices: []\nenvironments:\n  prod: {}\n", "permissions,secrets,credentials,environments"},
		{"defaults:\n  network: egress-https\nstages:\n  - name: a\n    network: egress-https\n", ""},
		{"defaults:\n  network: egress-all\n", "network"},
		{"on:\n  pull_request:\n    fork_policy: run\n", "fork_policy"},
		{"stages:\n  - name: a\n    runs_on: gpu\n    resources: {cpu: 4}\n    timeout: 2h\n    cache: [x]\n    with: {a: b}\n    network: egress-all\nfinally:\n  - name: b\n    services: [{image: redis}]\n    secrets: [S]\n",
			"secrets,services,network,runs_on,resources,timeout,cache,with"},
		{"not yaml: [", ""},
	}
	for _, tc := range cases {
		if got := strings.Join(importProtectedSections(tc.yaml), ","); got != tc.want {
			t.Errorf("importProtectedSections(%q) = %q, want %q", tc.yaml, got, tc.want)
		}
	}
}

func TestPipelineImportURLBuilders(t *testing.T) {
	cases := []struct {
		remoteURL     string
		branch        string
		wantKind      string
		wantGitLab    string
		wantBitbucket string
		wantGitHub    string
	}{
		{remoteURL: "git@gitlab.com:acme/platform/backend/shop.git", branch: "ankra/import-gitlab-ci", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/platform/backend/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci"},
		{remoteURL: "https://gitlab.com/acme/shop.git", branch: "feature", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=feature"},
		{remoteURL: "ssh://git@altssh.gitlab.com:443/acme/group/shop.git", branch: "b", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.com/acme/group/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=b"},
		{remoteURL: "https://gitlab.internal.example/team/sub/shop", branch: "b", wantKind: importHostGitLab,
			wantGitLab: "https://gitlab.internal.example/team/sub/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=b"},
		{remoteURL: "git@bitbucket.org:acme/shop.git", branch: "ankra/import-circleci", wantKind: importHostBitbucket,
			wantBitbucket: "https://bitbucket.org/acme/shop/pull-requests/new?source=ankra%2Fimport-circleci&t=1"},
		{remoteURL: "https://jane@bitbucket.org/acme/shop.git", branch: "b", wantKind: importHostBitbucket,
			wantBitbucket: "https://bitbucket.org/acme/shop/pull-requests/new?source=b&t=1"},
		{remoteURL: "ssh://git@ssh.github.com:443/acme/shop.git", branch: "ankra/import-github-actions", wantKind: importHostGitHub,
			wantGitHub: "https://github.com/acme/shop/pull/new/ankra/import-github-actions"},
		{remoteURL: "https://github.com/acme/shop", branch: "b", wantKind: importHostGitHub,
			wantGitHub: "https://github.com/acme/shop/pull/new/b"},
		{remoteURL: "https://git.example.com/acme/shop.git", wantKind: ""},
	}
	for _, tc := range cases {
		t.Run(tc.remoteURL, func(t *testing.T) {
			remote, parseError := parseImportRemote(tc.remoteURL)
			if remote.Kind != tc.wantKind {
				t.Fatalf("kind = %q (%v), want %q", remote.Kind, parseError, tc.wantKind)
			}
			if tc.wantKind == "" {
				if !errors.Is(parseError, errRemoteHostUnsupported) || remote.Host != "git.example.com" {
					t.Fatalf("another host must be named and refused: %+v, %v", remote, parseError)
				}
				return
			}
			if parseError != nil {
				t.Fatalf("parse error = %v", parseError)
			}
			if tc.wantGitLab != "" && gitLabNewMergeRequestURL(remote, tc.branch) != tc.wantGitLab {
				t.Errorf("gitlab = %s, want %s", gitLabNewMergeRequestURL(remote, tc.branch), tc.wantGitLab)
			}
			if tc.wantBitbucket != "" && bitbucketNewPullRequestURL(remote, tc.branch) != tc.wantBitbucket {
				t.Errorf("bitbucket = %s, want %s", bitbucketNewPullRequestURL(remote, tc.branch), tc.wantBitbucket)
			}
			if tc.wantGitHub != "" && gitHubNewPullRequestURL(remote, tc.branch) != tc.wantGitHub {
				t.Errorf("github = %s, want %s", gitHubNewPullRequestURL(remote, tc.branch), tc.wantGitHub)
			}
		})
	}
}

func TestPipelineImportRefusesWhatCannotBePlannedAndWritesNothing(t *testing.T) {
	directory := repositoryWithFiles(t, ".gitlab-ci.yml")
	conversion := importConversion(client.CIFormatGitLabCI)
	conversion.Validation = client.CIConversionValidation{Severity: "fatal", Violations: []string{"stage x needs y"}}
	tools := stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git"})
	_, errorOutput, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: conversion}, "--directory", directory)
	if executeError == nil || !strings.Contains(executeError.Error(), "stage x needs y") {
		t.Fatalf("error = %v", executeError)
	}
	if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil || len(tools.calls) != 0 {
		t.Fatalf("a pipeline that cannot be planned must not be written or committed: %v", tools.calls)
	}
	if !strings.Contains(errorOutput, "runs-on was not converted") {
		t.Errorf("the report must still be printed:\n%s", errorOutput)
	}
}

func TestPipelineImportSurfacesThePlatformsRefusal(t *testing.T) {
	const detail = "format 'gitlab_ci' converts a single .gitlab-ci.yml; pass exactly one file"
	directory := repositoryWithFiles(t, ".gitlab-ci.yml")
	stubImportTools(t, &importTools{})
	_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{convertError: errors.New(detail)}, "--directory", directory)
	if executeError == nil || executeError.Error() != detail {
		t.Fatalf("error = %v, want the platform's detail verbatim", executeError)
	}
	_, _, executeError = runPipelineImportTest(t, &pipelineImportMock{
		convertError: client.NewUnexpectedResponseError(http.StatusNotFound, "pipeline request failed: status 404")},
		"--directory", directory)
	if executeError == nil || !strings.Contains(executeError.Error(), "does not convert CI configurations yet") ||
		exitCodeFor(executeError) != exitError {
		t.Fatalf("a platform without the route must say so: %v (exit %d)", executeError, exitCodeFor(executeError))
	}
	_, _, executeError = runPipelineImportTest(t, &pipelineImportMock{convertError: client.ErrUnauthorized}, "--directory", directory)
	if !errors.Is(executeError, client.ErrUnauthorized) {
		t.Fatalf("error = %v", executeError)
	}
}

func TestPipelineImportRefusalsAndFailures(t *testing.T) {
	t.Run("an existing pipeline is not overwritten", func(t *testing.T) {
		directory := repositoryWithFiles(t, ".github/workflows/ci.yml")
		tools := stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git"})
		if makeError := os.MkdirAll(filepath.Join(directory, ".ankra"), 0o755); makeError != nil {
			t.Fatal(makeError)
		}
		existing := filepath.Join(directory, ".ankra", "pipeline.yaml")
		if writeError := os.WriteFile(existing, []byte("mine"), 0o644); writeError != nil {
			t.Fatal(writeError)
		}
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", directory)
		content, _ := os.ReadFile(existing)
		if executeError == nil || !strings.Contains(executeError.Error(), "--force") || string(content) != "mine" || len(tools.calls) != 0 {
			t.Fatalf("error = %v, content = %q, calls = %v", executeError, content, tools.calls)
		}
	})
	t.Run("no origin leaves the working tree untouched", func(t *testing.T) {
		directory := repositoryWithFiles(t, ".gitlab-ci.yml")
		tools := stubImportTools(t, &importTools{})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
			"--directory", directory)
		if executeError == nil || !strings.Contains(executeError.Error(), "has no origin remote") {
			t.Fatalf("error = %v", executeError)
		}
		if _, statError := os.Stat(filepath.Join(directory, ".ankra")); statError == nil || len(tools.mutatingCalls()) != 0 {
			t.Fatalf("nothing may be written or run: %v", tools.calls)
		}
	})
	t.Run("a branch that cannot be created leaves the working tree untouched", func(t *testing.T) {
		directory := repositoryWithFiles(t, ".github/workflows/ci.yml")
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git",
			failing: []string{"git checkout -b ankra/import-github-actions"}})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", directory)
		if executeError == nil || !strings.Contains(executeError.Error(), "git checkout") {
			t.Fatalf("error = %v", executeError)
		}
		if _, statError := os.Stat(filepath.Join(directory, ".ankra", "pipeline.yaml")); statError == nil {
			t.Fatal("the pipeline file was written before the branch existed")
		}
	})
	t.Run("a failed push is reported with the command", func(t *testing.T) {
		stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/shop.git", installed: []string{"glab"},
			failing: []string{"git push"}})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
			"--directory", repositoryWithFiles(t, ".gitlab-ci.yml"))
		if executeError == nil || !strings.Contains(executeError.Error(), "git push") {
			t.Fatalf("error = %v", executeError)
		}
	})
	t.Run("a failed gh still names the pushed branch and the page to open", func(t *testing.T) {
		stubImportTools(t, &importTools{remoteURL: "git@github.com:acme/shop.git", failing: []string{"gh pr create"}})
		_, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitHubActions)},
			"--directory", repositoryWithFiles(t, ".github/workflows/ci.yml"))
		if executeError == nil || !strings.Contains(executeError.Error(), "is pushed but the pull request was not opened") ||
			!strings.Contains(executeError.Error(), "https://github.com/acme/shop/pull/new/ankra/import-github-actions") {
			t.Fatalf("error = %v", executeError)
		}
	})
}

func TestPipelineImportHumanOutputForGitLab(t *testing.T) {
	directory := repositoryWithFiles(t, ".gitlab-ci.yml")
	stubImportTools(t, &importTools{remoteURL: "git@gitlab.com:acme/platform/shop.git", defaultBranch: "main"})
	output, _, executeError := runPipelineImportTest(t, &pipelineImportMock{conversion: importConversion(client.CIFormatGitLabCI)},
		"--directory", directory)
	if executeError != nil {
		t.Fatal(executeError)
	}
	for _, want := range []string{
		"Converted GitLab CI (.gitlab-ci.yml) into .ankra/pipeline.yaml. Validation: ok.",
		"Wrote .ankra/pipeline.yaml on branch ankra/import-gitlab-ci and pushed it.",
		"glab is not installed, so no merge request was opened. Open the merge request at https://gitlab.com/acme/platform/shop/-/merge_requests/new?merge_request%5Bsource_branch%5D=ankra%2Fimport-gitlab-ci",
		"Next steps\n  - acme/platform/shop is not connected to Ankra Pipelines and no Git credential of this organisation matches it; add one, then connect it: ankra pipeline repositories connect --provider gitlab --owner acme/platform --name shop --credential <org-git-credential> --default-branch main",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "action(s)") {
		t.Errorf("a GitLab conversion has no GitHub actions to count:\n%s", output)
	}
}

func TestPipelineImportIsRegistered(t *testing.T) {
	pipelineCommand := newPipelineCommand()
	importCommand := findSubcommandOrNil(pipelineCommand, "import")
	if importCommand == nil {
		t.Fatal("pipeline import is not registered")
	}
	if !importCommand.HasAlias(importGitHubActionsAlias) {
		t.Errorf("import-github-actions must stay an alias of import: %v", importCommand.Aliases)
	}
	if findSubcommandOrNil(pipelineCommand, "github-actions-compatibility") == nil {
		t.Error("pipeline github-actions-compatibility is not registered")
	}
}
