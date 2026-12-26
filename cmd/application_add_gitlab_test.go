package cmd

import (
	"bytes"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestApplicationGitLabListingWithoutInstance(t *testing.T) {
	mock := newApplicationAddMock()
	mock.credentials = []client.Credential{{Provider: "gitlab", Name: "legacy"}}
	withApplicationAPIClient(t, mock)
	_, err := applicationCredentials(&localApplicationRepository{Provider: repositoryProviderGitLab, GitLabInstance: "gitlab.com"})
	if err == nil || !strings.Contains(err.Error(), "no GitLab credential") || strings.Join(mock.listedProviders, ",") != "gitlab" {
		t.Fatalf("providers=%v err=%v", mock.listedProviders, err)
	}
}

func TestApplicationAddGitLab(t *testing.T) {
	const remote = "https://code.example.org:8443/git/team/sub/payments.git"
	for _, tc := range []struct {
		name, enabled, remote, instance, wantErr string
		flags                                    []string
	}{
		{"off", "", remote, "", "not a github.com", nil},
		{"self-managed", "true", remote, "https://code.example.org:8443/git/", "", nil},
		{"cloud", "true", "git@gitlab.com:team/sub/payments.git", "https://gitlab.com", "", nil},
		{"ssh port", "true", "ssh://git@code.example.org:2222/team/sub/payments.git", "https://code.example.org:443", "", nil},
		{"path boundary", "true", remote, "https://code.example.org:8443/gi", "no GitLab credential", nil},
		{"overlapping instances", "true", remote, "https://code.example.org:8443/git", "multiple GitLab instance paths", nil},
		{"port mismatch", "true", remote, "https://code.example.org/git", "no GitLab credential", nil},
		{"unknown instance", "true", remote, "", "no GitLab credential", nil},
		{"wrong explicit id", "true", remote, "https://code.example.org:8443/git", "not found", []string{"--credential", "other"}},
		{"actions", "true", remote, "", "GitHub Actions secret", []string{
			"--registry-url", "oci://registry.example.org/team", "--registry-credential", "registry",
			"--registry-username-secret", "USER",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANKRA_GITLAB_APPLICATIONS", tc.enabled)
			path := createTestGitRepository(t, "main", tc.remote)
			mock := newApplicationAddMock()
			other := "https://other.example.org"
			if tc.name == "overlapping instances" {
				other = "https://code.example.org:8443"
			}
			mock.credentials = append(mock.credentials, client.Credential{ID: "other", Name: "other-token", Provider: "gitlab", GitLabURL: &other}, client.Credential{ID: "right", Name: "project-token", Provider: "gitlab", GitLabURL: &tc.instance})
			withApplicationAPIClient(t, mock)
			command := newApplicationCommand()
			var out bytes.Buffer
			command.SetOut(&out)
			command.SetErr(&out)
			command.SetArgs(append([]string{"add", path}, tc.flags...))
			err := command.Execute()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || mock.createCalls != 0 {
					t.Fatalf("err=%v calls=%d", err, mock.createCalls)
				}
				if (tc.enabled == "" || tc.name == "actions") && len(mock.listedProviders) != 0 {
					t.Fatal("listed credentials before refusal")
				}
				return
			}
			r := mock.applicationRequest
			if err != nil || mock.createCalls != 1 || r.RepositoryCredentialName != "project-token" || r.RepositoryOwner != "team/sub" || r.RepositoryName != "payments" || r.RepositoryProvider != "gitlab" || r.RepositoryBranch != "main" || !strings.Contains(out.String(), "Provider:   GitLab") || strings.Contains(out.String(), "GitHub App") {
				t.Fatalf("err=%v request=%+v output=%s", err, r, out.String())
			}
		})
	}
}
