package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// newBitbucketApplicationAddMock is an add mock for an organisation with a
// GitHub credential and a Bitbucket Cloud one, which creates the application.
// The listing ignores the provider filter, as an older platform might, so the
// selection has to pick the Bitbucket Cloud credential itself.
func newBitbucketApplicationAddMock() *applicationAddMock {
	mockClient := newApplicationAddMock()
	mockClient.credentials = append(mockClient.credentials, client.Credential{
		ID:        "bitbucket-credential-id",
		Name:      "bitbucket-acme",
		Provider:  "bitbucket_cloud",
		Available: true,
	})
	return mockClient
}

func TestParseApplicationRepositoryRemote(t *testing.T) {
	testCases := []struct {
		name             string
		remoteURL        string
		expectedProvider string
		expectedOwner    string
		expectedName     string
		expectedError    string
	}{
		{name: "bitbucket_https", remoteURL: "https://bitbucket.org/acme-workspace/payments.git",
			expectedProvider: repositoryProviderBitbucket, expectedOwner: "acme-workspace", expectedName: "payments"},
		{name: "bitbucket_https_with_user", remoteURL: "https://jane@bitbucket.org/acme-workspace/payments.git",
			expectedProvider: repositoryProviderBitbucket, expectedOwner: "acme-workspace", expectedName: "payments"},
		{name: "bitbucket_scp_ssh", remoteURL: "git@bitbucket.org:acme-workspace/payments.git",
			expectedProvider: repositoryProviderBitbucket, expectedOwner: "acme-workspace", expectedName: "payments"},
		{name: "bitbucket_ssh_url", remoteURL: "ssh://git@bitbucket.org/acme-workspace/payments",
			expectedProvider: repositoryProviderBitbucket, expectedOwner: "acme-workspace", expectedName: "payments"},
		{name: "bitbucket_ssh_over_https_port", remoteURL: "ssh://git@altssh.bitbucket.org:443/acme-workspace/payments.git",
			expectedProvider: repositoryProviderBitbucket, expectedOwner: "acme-workspace", expectedName: "payments"},
		{name: "github", remoteURL: "git@github.com:acme/payments.git",
			expectedProvider: repositoryProviderGitHub, expectedOwner: "acme", expectedName: "payments"},
		{name: "bitbucket_workspace_only", remoteURL: "https://bitbucket.org/acme-workspace",
			expectedError: "workspace/repository"},
		{name: "bitbucket_browser_url", remoteURL: "https://bitbucket.org/acme-workspace/payments/src/main",
			expectedError: "workspace/repository"},
		{name: "github_without_owner", remoteURL: "https://github.com/payments.git",
			expectedError: "GitHub repository as owner/name"},
		{name: "gitlab", remoteURL: "git@gitlab.com:acme/payments.git",
			expectedError: "not a github.com or bitbucket.org repository"},
		{name: "self_hosted", remoteURL: "https://git.example.com/acme/payments.git",
			expectedError: "not a github.com or bitbucket.org repository"},
		{name: "unsupported_scheme", remoteURL: "file:///srv/git/payments.git",
			expectedError: "unsupported URL scheme"},
		{name: "empty", remoteURL: "  ", expectedError: "remote URL is empty"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			remote, parseError := parseApplicationRepositoryRemote(testCase.remoteURL)
			if testCase.expectedError != "" {
				if parseError == nil || !strings.Contains(parseError.Error(), testCase.expectedError) {
					t.Fatalf("parseApplicationRepositoryRemote(%q) = %+v, %v; want an error containing %q",
						testCase.remoteURL, remote, parseError, testCase.expectedError)
				}
				return
			}
			if parseError != nil {
				t.Fatalf("parseApplicationRepositoryRemote(%q) error = %v", testCase.remoteURL, parseError)
			}
			if remote.Provider != testCase.expectedProvider || remote.Owner != testCase.expectedOwner ||
				remote.Name != testCase.expectedName {
				t.Errorf("parseApplicationRepositoryRemote(%q) = %s %s/%s, want %s %s/%s", testCase.remoteURL,
					remote.Provider, remote.Owner, remote.Name,
					testCase.expectedProvider, testCase.expectedOwner, testCase.expectedName)
			}
		})
	}
}

// `application ship` and the checkout lookups still take a GitHub repository
// only: only `application add` learned Bitbucket Cloud.
func TestInspectLocalApplicationRepositoryStaysGitHubOnly(t *testing.T) {
	repositoryPath := createTestGitRepository(t, "main", "git@bitbucket.org:acme-workspace/payments.git")
	_, inspectError := inspectLocalApplicationRepository(context.Background(), repositoryPath, "origin", "")
	if exitCodeFor(inspectError) != exitUsage {
		t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(inspectError), exitUsage, inspectError)
	}
	if !strings.Contains(inspectError.Error(), "not a github.com repository") {
		t.Errorf("error = %v, want the GitHub-only refusal", inspectError)
	}
}

func TestApplicationAddCommandRegistersABitbucketCloudRepository(t *testing.T) {
	repositoryPath := createTestGitRepository(t, "main", "git@bitbucket.org:acme-workspace/payments.git")
	mockClient := newBitbucketApplicationAddMock()

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&output)
	applicationCommand.SetArgs([]string{"add", repositoryPath})
	withApplicationAPIClient(t, mockClient)
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v\n%s", executeError, output.String())
	}

	request := mockClient.applicationRequest
	if request.RepositoryProvider != repositoryProviderBitbucket {
		t.Errorf("provider = %q, want %q", request.RepositoryProvider, repositoryProviderBitbucket)
	}
	if request.RepositoryOwner != "acme-workspace" || request.RepositoryName != "payments" {
		t.Errorf("repository = %s/%s, want the workspace and the repository slug: acme-workspace/payments",
			request.RepositoryOwner, request.RepositoryName)
	}
	if request.RepositoryCredentialName != "bitbucket-acme" {
		t.Errorf("credential = %q, want the Bitbucket Cloud credential bitbucket-acme", request.RepositoryCredentialName)
	}
	if request.RepositoryBranch != "main" || request.Name != "payments" {
		t.Errorf("request = %+v", request)
	}
	if len(mockClient.listedProviders) != 1 || mockClient.listedProviders[0] != repositoryProviderBitbucket {
		t.Errorf("credential listings = %q, want one for bitbucket_cloud", mockClient.listedProviders)
	}
	encoded, marshalError := json.Marshal(request)
	if marshalError != nil {
		t.Fatalf("marshalling the request: %v", marshalError)
	}
	if !strings.Contains(string(encoded), `"app_repo_provider":"bitbucket_cloud"`) {
		t.Errorf("the request must name the provider, got %s", encoded)
	}
	if !strings.Contains(output.String(), "Bitbucket Cloud") {
		t.Errorf("the output must say the repository is on Bitbucket Cloud: %q", output.String())
	}
	// The GitHub App coverage check is not attempted: baseMock refuses it, and
	// an attempt would have said so on stderr.
	if strings.Contains(output.String(), "GitHub App") {
		t.Errorf("a Bitbucket Cloud repository must skip the GitHub App coverage check: %q", output.String())
	}
}

func TestApplicationAddCommandBitbucketStructuredOutput(t *testing.T) {
	repositoryPath := createTestGitRepository(t, "main", "https://bitbucket.org/acme-workspace/payments.git")
	mockClient := newBitbucketApplicationAddMock()

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&bytes.Buffer{})
	applicationCommand.SetArgs([]string{"add", repositoryPath, "-o", "json"})
	withApplicationAPIClient(t, mockClient)
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	var result applicationAddOutput
	if decodeError := json.Unmarshal(output.Bytes(), &result); decodeError != nil {
		t.Fatalf("structured output is not JSON: %v\n%s", decodeError, output.String())
	}
	if result.Provider != repositoryProviderBitbucket || result.Repository != "acme-workspace/payments" ||
		result.CredentialName != "bitbucket-acme" {
		t.Errorf("structured output = %+v", result)
	}
}

// A GitHub repository's request and output stay what they were: the platform
// reads an absent provider as GitHub, and an older platform would refuse a key
// it does not know.
func TestApplicationAddCommandOmitsTheProviderForGitHub(t *testing.T) {
	repositoryPath := createTestGitRepository(t, "main", "https://github.com/acme/payments.git")
	mockClient := newBitbucketApplicationAddMock()

	applicationCommand := newApplicationCommand()
	var output bytes.Buffer
	applicationCommand.SetOut(&output)
	applicationCommand.SetErr(&bytes.Buffer{})
	applicationCommand.SetArgs([]string{"add", repositoryPath, "-o", "json"})
	withApplicationAPIClient(t, mockClient)
	if executeError := applicationCommand.Execute(); executeError != nil {
		t.Fatalf("application add error = %v", executeError)
	}

	if mockClient.applicationRequest.RepositoryCredentialName != "github-acme" {
		t.Errorf("credential = %q, want the GitHub credential github-acme",
			mockClient.applicationRequest.RepositoryCredentialName)
	}
	if len(mockClient.listedProviders) != 1 || mockClient.listedProviders[0] != repositoryProviderGitHub {
		t.Errorf("credential listings = %q, want one for github", mockClient.listedProviders)
	}
	encoded, marshalError := json.Marshal(mockClient.applicationRequest)
	if marshalError != nil {
		t.Fatalf("marshalling the request: %v", marshalError)
	}
	if strings.Contains(string(encoded), "app_repo_provider") {
		t.Errorf("a GitHub request must not name a provider, got %s", encoded)
	}
	if strings.Contains(output.String(), `"provider"`) {
		t.Errorf("a GitHub application's output must not name a provider: %s", output.String())
	}
}

func TestApplicationAddCommandNamesTheFixWithoutABitbucketCredential(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		extraArguments   []string
		expectedExitCode int
	}{
		{name: "auto_detected", expectedExitCode: exitError},
		{name: "named", extraArguments: []string{"--credential", "bitbucket-acme"}, expectedExitCode: exitNotFound},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repositoryPath := createTestGitRepository(t, "main", "git@bitbucket.org:acme-workspace/payments.git")
			// Only the GitHub credential: the organisation never connected
			// Bitbucket Cloud.
			mockClient := newApplicationAddMock()

			applicationCommand := newApplicationCommand()
			applicationCommand.SetOut(&bytes.Buffer{})
			applicationCommand.SetErr(&bytes.Buffer{})
			applicationCommand.SetArgs(append([]string{"add", repositoryPath}, testCase.extraArguments...))
			withApplicationAPIClient(t, mockClient)
			executeError := applicationCommand.Execute()
			if executeError == nil {
				t.Fatal("expected the add to fail without a Bitbucket Cloud credential")
			}
			if exitCodeFor(executeError) != testCase.expectedExitCode {
				t.Errorf("exit code = %d, want %d: %v", exitCodeFor(executeError), testCase.expectedExitCode, executeError)
			}
			for _, expected := range []string{
				"no Bitbucket Cloud credential",
				"connect Bitbucket Cloud under Integrations & alerts → Credentials",
			} {
				if !strings.Contains(executeError.Error(), expected) {
					t.Errorf("error = %q, want it to contain %q", executeError.Error(), expected)
				}
			}
			if mockClient.createCalls != 0 {
				t.Errorf("CreateApplication() calls = %d, want 0", mockClient.createCalls)
			}
		})
	}
}

func TestApplicationAddCommandRefusesAGitHubCredentialForBitbucket(t *testing.T) {
	repositoryPath := createTestGitRepository(t, "main", "git@bitbucket.org:acme-workspace/payments.git")
	mockClient := newBitbucketApplicationAddMock()

	applicationCommand := newApplicationCommand()
	applicationCommand.SetOut(&bytes.Buffer{})
	applicationCommand.SetErr(&bytes.Buffer{})
	applicationCommand.SetArgs([]string{"add", repositoryPath, "--credential", "github-acme"})
	withApplicationAPIClient(t, mockClient)
	executeError := applicationCommand.Execute()
	if exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitNotFound, executeError)
	}
	if !strings.Contains(executeError.Error(), "--provider bitbucket_cloud") {
		t.Errorf("error = %q, want the listing that shows the Bitbucket Cloud credentials", executeError.Error())
	}
	if mockClient.createCalls != 0 {
		t.Errorf("CreateApplication() calls = %d, want 0", mockClient.createCalls)
	}
}

func TestSelectApplicationCredentialForBitbucketCloud(t *testing.T) {
	workspaceLogin := "acme-workspace"
	credentials := []client.Credential{
		{ID: "bitbucket-one", Name: "bitbucket-one", Provider: "bitbucket_cloud", Available: true},
		{ID: "bitbucket-two", Name: "bitbucket-two", Provider: "bitbucket_cloud", Available: true},
	}
	_, selectionError := selectApplicationCredentialFor(bitbucketCloudApplicationHost, credentials, "acme-workspace", "")
	if exitCodeFor(selectionError) != exitUsage {
		t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(selectionError), exitUsage, selectionError)
	}
	if !strings.Contains(selectionError.Error(), `multiple Bitbucket Cloud credentials are available for workspace "acme-workspace"`) ||
		!strings.Contains(selectionError.Error(), "--credential") {
		t.Errorf("error = %q, want the ambiguity named with --credential guidance", selectionError.Error())
	}

	credentials[1].AccountLogin = &workspaceLogin
	selected, selectionError := selectApplicationCredentialFor(
		bitbucketCloudApplicationHost, credentials, "acme-workspace", "")
	if selectionError != nil || selected.ID != "bitbucket-two" {
		t.Errorf("selected = %q, %v; want the credential whose account is the workspace", selected.ID, selectionError)
	}

	selected, selectionError = selectApplicationCredentialFor(
		bitbucketCloudApplicationHost, credentials, "acme-workspace", "bitbucket-one")
	if selectionError != nil || selected.ID != "bitbucket-one" {
		t.Errorf("selected = %q, %v; want the named credential", selected.ID, selectionError)
	}
}

// The registry flags that name GitHub Actions secrets are refused for a
// Bitbucket Cloud repository before anything is listed or created: the
// platform would accept them and ignore them, because the application builds
// on Ankra Pipelines.
func TestApplicationAddCommandRefusesActionsSecretFlagsForBitbucket(t *testing.T) {
	for _, flagAndValue := range [][]string{
		{"--registry-username-secret", "HARBOR_USERNAME"},
		{"--registry-password-secret", "HARBOR_PASSWORD"},
		{"--registry-manage-actions-secrets"},
	} {
		t.Run(flagAndValue[0], func(t *testing.T) {
			repositoryPath := createTestGitRepository(t, "main", "git@bitbucket.org:acme-workspace/payments.git")
			mockClient := newBitbucketApplicationAddMock()

			applicationCommand := newApplicationCommand()
			applicationCommand.SetOut(&bytes.Buffer{})
			applicationCommand.SetErr(&bytes.Buffer{})
			applicationCommand.SetArgs(append([]string{
				"add", repositoryPath,
				"--registry-url", "oci://artifact.example.com/commerce",
				"--registry-credential", "example-harbor",
			}, flagAndValue...))
			withApplicationAPIClient(t, mockClient)
			executeError := applicationCommand.Execute()
			if exitCodeFor(executeError) != exitUsage {
				t.Fatalf("exit code = %d, want %d: %v", exitCodeFor(executeError), exitUsage, executeError)
			}
			if !strings.Contains(executeError.Error(), flagAndValue[0]) ||
				!strings.Contains(executeError.Error(), "Ankra Pipelines") {
				t.Errorf("error = %q, want the flag and the reason named", executeError.Error())
			}
			if mockClient.createCalls != 0 || len(mockClient.listedProviders) != 0 {
				t.Errorf("create calls = %d, credential listings = %q; want neither",
					mockClient.createCalls, mockClient.listedProviders)
			}
		})
	}
}

func TestApplicationAddHelpNamesBitbucketCloud(t *testing.T) {
	addCommand := newApplicationAddCommand()
	for _, flagName := range []string{"credential", "remote"} {
		usage := addCommand.Flags().Lookup(flagName).Usage
		if !strings.Contains(strings.ToLower(usage), "bitbucket") {
			t.Errorf("--%s usage = %q, want it to name Bitbucket Cloud", flagName, usage)
		}
	}
	if !strings.Contains(strings.Join(strings.Fields(addCommand.Long), " "), "Integrations & alerts → Credentials") {
		t.Errorf("the help must say where Bitbucket Cloud is connected:\n%s", addCommand.Long)
	}
}
