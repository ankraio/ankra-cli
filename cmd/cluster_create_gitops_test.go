package cmd

import (
	"strings"
	"testing"
)

// The nine creates whose request takes a GitOps source send a Bitbucket
// Cloud one, named by its workspace and repository slug, as well as a GitHub
// one. Proxmox VE and HPE Morpheus joined them with ankra-ujbj6s.18.
func TestCreateSendsTheGitopsSource(t *testing.T) {
	for _, testCase := range createParityCases() {
		t.Run(testCase.provider, func(subtest *testing.T) {
			if !testCase.gitops {
				for _, name := range []string{"gitops-provider", "gitops-workspace", "gitops-repo-slug", "gitops-repository"} {
					if testCase.command.Flags().Lookup(name) != nil {
						subtest.Errorf("%s create takes --%s, which its request cannot carry", testCase.provider, name)
					}
				}
				return
			}
			gitlab := &createParityMock{}
			if runError := runCreateParity(subtest, gitlab, testCase,
				"--gitops-provider", "gitlab", "--gitops-credential-name", "gl-prod",
				"--gitops-repository", "team/sub/platform", "--gitops-branch", "dev/infra"); runError != nil {
				subtest.Fatalf("GitLab create: %v", runError)
			}
			for member, want := range map[string]string{
				"gitops_provider": "gitlab", "gitops_credential_name": "gl-prod",
				"gitops_repository": "team/sub/platform", "gitops_branch": "dev/infra",
			} {
				if gitlab.body[member] != want {
					subtest.Errorf("%s = %v, want %v", member, gitlab.body[member], want)
				}
			}
			bitbucket := &createParityMock{}
			if runError := runCreateParity(subtest, bitbucket, testCase,
				"--gitops-provider", "bitbucket_cloud", "--gitops-credential-name", "bb-prod",
				"--gitops-workspace", "acme", "--gitops-repo-slug", "platform", "--gitops-branch", "main"); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			for member, want := range map[string]any{
				"gitops_provider": "bitbucket_cloud", "gitops_credential_name": "bb-prod",
				"gitops_workspace": "acme", "gitops_repo_slug": "platform", "gitops_branch": "main",
			} {
				if bitbucket.body[member] != want {
					subtest.Errorf("%s = %v, want %v", member, bitbucket.body[member], want)
				}
			}
			if repository, present := bitbucket.body["gitops_repository"]; present {
				subtest.Errorf("gitops_repository = %v, want it left to the platform to derive", repository)
			}

			github := &createParityMock{}
			if runError := runCreateParity(subtest, github, testCase,
				"--gitops-credential-name", "gh-prod", "--gitops-repository", "https://github.com/acme/platform.git"); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			if github.body["gitops_repository"] != "https://github.com/acme/platform.git" || github.body["gitops_credential_name"] != "gh-prod" {
				subtest.Errorf("GitHub source = %v", github.body)
			}
			for _, member := range []string{"gitops_provider", "gitops_workspace", "gitops_repo_slug", "gitops_branch"} {
				if value, present := github.body[member]; present {
					subtest.Errorf("%s = %v, want it left out of a GitHub source that did not name it", member, value)
				}
			}

			none := &createParityMock{}
			if runError := runCreateParity(subtest, none, testCase); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			for member := range none.body {
				if strings.HasPrefix(member, "gitops_") {
					subtest.Errorf("%s = %v, want no GitOps member without a GitOps flag", member, none.body[member])
				}
			}
		})
	}
}

// A GitOps source the platform would refuse is refused before the create is
// sent (exit 2), the same way on every create that takes one.
func TestCreateRefusesABadGitopsSource(t *testing.T) {
	for name, testCase := range map[string]struct {
		arguments []string
		want      string
	}{
		"an unknown provider":       {[]string{"--gitops-provider", "other"}, `invalid --gitops-provider "other"`},
		"GitLab URL":                {[]string{"--gitops-provider", "gitlab", "--gitops-repository", "https://example.org/a/p"}, "GitLab project path"},
		"GitLab traversal":          {[]string{"--gitops-provider", "gitlab", "--gitops-repository", "a/../p"}, "GitLab project path"},
		"GitLab without credential": {[]string{"--gitops-provider", "gitlab", "--gitops-repository", "a/p"}, "go together"},
		"GitLab with workspace":     {[]string{"--gitops-provider", "gitlab", "--gitops-workspace", "a"}, "Bitbucket Cloud only"},
		"Bitbucket coordinates on GitHub": {[]string{"--gitops-credential-name", "c", "--gitops-workspace", "acme", "--gitops-repo-slug", "p"},
			"pass --gitops-provider bitbucket_cloud"},
		"a workspace without a slug": {[]string{"--gitops-provider", "bitbucket_cloud", "--gitops-credential-name", "c", "--gitops-workspace", "acme"},
			"--gitops-workspace and --gitops-repo-slug go together"},
		"a repository that disagrees": {[]string{"--gitops-provider", "bitbucket_cloud", "--gitops-credential-name", "c",
			"--gitops-workspace", "acme", "--gitops-repo-slug", "p", "--gitops-repository", "acme/other"}, "is not --gitops-workspace/--gitops-repo-slug (acme/p)"},
		"a Bitbucket repository of another shape": {[]string{"--gitops-provider", "bitbucket_cloud", "--gitops-credential-name", "c",
			"--gitops-repository", "acme/team/p"}, "must be workspace/repo_slug"},
		"a GitHub repository of another shape": {[]string{"--gitops-credential-name", "c", "--gitops-repository", "https://gitlab.com/acme/p"},
			"is not a GitHub repository"},
		"a credential without a repository": {[]string{"--gitops-credential-name", "c"}, "go together"},
		"a repository without a credential": {[]string{"--gitops-repository", "acme/p"}, "go together"},
		"coordinates without a credential": {[]string{"--gitops-provider", "bitbucket_cloud", "--gitops-workspace", "acme", "--gitops-repo-slug", "p"},
			"go together"},
	} {
		for _, testCase2 := range createParityCases() {
			if !testCase2.gitops {
				continue
			}
			t.Run(name+"/"+testCase2.provider, func(subtest *testing.T) {
				mock := &createParityMock{}
				runError := runCreateParity(subtest, mock, testCase2, testCase.arguments...)
				expectCreateRefused(subtest, mock, runError, testCase.want)
			})
		}
	}
}

// The GitOps flag help names Bitbucket Cloud beside GitHub on every create
// that takes a GitOps source, rather than calling the credential a GitHub one.
func TestCreateGitopsHelpNamesBitbucketCloud(t *testing.T) {
	for _, testCase := range createParityCases() {
		if !testCase.gitops {
			continue
		}
		for name, want := range map[string]string{
			"gitops-provider":        "github (default), bitbucket_cloud or gitlab",
			"gitops-credential-name": "a GitHub, Bitbucket Cloud or GitLab credential",
			"gitops-repository":      "workspace/repo_slug on Bitbucket Cloud, group[/subgroup]/project on GitLab",
			"gitops-workspace":       "Bitbucket Cloud workspace",
			"gitops-repo-slug":       "Bitbucket Cloud repository slug",
			"gitops-branch":          "server default: master",
		} {
			flag := testCase.command.Flags().Lookup(name)
			if flag == nil || !strings.Contains(flag.Usage, want) {
				t.Errorf("%s --%s help = %v, want it to say %q", testCase.provider, name, flag, want)
			}
		}
	}
}

// On Proxmox VE and HPE Morpheus the cluster is connected to its GitOps
// repository when the networking stack is published, so a repository with
// --include-networking=false is refused before the create is sent (exit 2),
// as the platform refuses it (ankra-ujbj6s.18).
func TestOnPremisesCreateRefusesAGitopsRepositoryWithoutNetworking(t *testing.T) {
	for _, testCase := range createParityCases() {
		if testCase.provider != "proxmox" && testCase.provider != "morpheus" {
			continue
		}
		t.Run(testCase.provider, func(subtest *testing.T) {
			mock := &createParityMock{}
			runError := runCreateParity(subtest, mock, testCase, "--include-networking=false",
				"--gitops-credential-name", "gh-prod", "--gitops-repository", "acme/platform")
			expectCreateRefused(subtest, mock, runError, "a GitOps repository needs the networking stack")

			withoutGitops := &createParityMock{}
			if createError := runCreateParity(subtest, withoutGitops, testCase, "--include-networking=false"); createError != nil {
				subtest.Fatalf("a create without networking and without GitOps must still be sent: %v", createError)
			}
		})
	}
}
