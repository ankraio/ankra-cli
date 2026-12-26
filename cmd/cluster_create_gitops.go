package cmd

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// The GitOps source of a self-managed create, registered and read once for
// the nine creates whose request takes one (Hetzner, OVHcloud, UpCloud,
// DigitalOcean, Scaleway, AWS, Ankra Cloud, Proxmox VE and HPE Morpheus). The source is a GitHub
// repository (the default), a GitLab project or a Bitbucket Cloud repository.
// The platform refuses a source whose members disagree;
// each refusal is made here first (exit 2), so a mistyped combination is
// refused before anything is created.

// The --gitops-provider values the platform accepts.
const (
	gitopsProviderGithub         = "github"
	gitopsProviderBitbucketCloud = "bitbucket_cloud"
	gitopsProviderGitLab         = "gitlab"
)

// Match clusterengine.gitLabProjectPath. The credential determines the host.
var gitopsGitLabProjectPath = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)+$`)

// createGitopsSource is the GitOps members of a create request: nil for each
// one the user left out, so the platform's default applies.
type createGitopsSource struct {
	CredentialName *string
	Repository     *string
	Branch         *string
	Provider       *string
	Workspace      *string
	RepoSlug       *string
}

// registerCreateGitopsFlags adds the GitOps source flags to a create and its
// preflight twin.
func registerCreateGitopsFlags(commands ...*cobra.Command) {
	for _, command := range commands {
		flags := command.Flags()
		flags.String("gitops-provider", "", "Host of the GitOps repository: github (default), bitbucket_cloud or gitlab (requires GitLab GitOps enabled on the server)")
		flags.String("gitops-credential-name", "", "GitOps credential name, a GitHub, Bitbucket Cloud or GitLab credential; "+
			"with a repository, the generated stack is committed to Git (optional)")
		flags.String("gitops-repository", "", "GitOps repository the generated stack is committed to: owner/name "+
			"(or a github.com URL) on GitHub, workspace/repo_slug on Bitbucket Cloud, group[/subgroup]/project on GitLab (optional)")
		flags.String("gitops-workspace", "", "Bitbucket Cloud workspace of the GitOps repository, with --gitops-repo-slug "+
			"(--gitops-provider bitbucket_cloud only; instead of --gitops-repository)")
		flags.String("gitops-repo-slug", "", "Bitbucket Cloud repository slug of the GitOps repository, with --gitops-workspace "+
			"(--gitops-provider bitbucket_cloud only)")
		flags.String("gitops-branch", "", "GitOps branch to commit to (server default: master)")
	}
}

// createGitopsSourceFromFlags reads the GitOps source flags and checks them
// the way the platform does (ResolveCloudGitopsSource, then the
// credential/repository pairing).
func createGitopsSourceFromFlags(cmd *cobra.Command) (createGitopsSource, error) {
	read := func(name string) string {
		value, _ := cmd.Flags().GetString(name)
		return strings.TrimSpace(value)
	}
	provider := strings.ToLower(read("gitops-provider"))
	credentialName := read("gitops-credential-name")
	repository := read("gitops-repository")
	workspace := read("gitops-workspace")
	repoSlug := read("gitops-repo-slug")
	branch := read("gitops-branch")
	refuse := func(message string) (createGitopsSource, error) {
		return createGitopsSource{}, withExitCode(exitUsage, errors.New(message))
	}

	hasRepository := repository != ""
	switch provider {
	case "", gitopsProviderGithub:
		if workspace != "" || repoSlug != "" {
			return refuse("--gitops-workspace and --gitops-repo-slug name a Bitbucket Cloud repository: " +
				"pass --gitops-provider bitbucket_cloud, or name a GitHub repository with --gitops-repository")
		}
		if hasRepository && !isGithubRepository(repository) {
			return refuse(fmt.Sprintf("--gitops-repository %q is not a GitHub repository: give owner/name or a github.com URL to it", repository))
		}
	case gitopsProviderBitbucketCloud:
		if (workspace == "") != (repoSlug == "") {
			return refuse("--gitops-workspace and --gitops-repo-slug go together: they name the Bitbucket Cloud repository")
		}
		if workspace != "" {
			derived := workspace + "/" + repoSlug
			if hasRepository && repository != derived {
				return refuse(fmt.Sprintf("--gitops-repository %q is not --gitops-workspace/--gitops-repo-slug (%s): "+
					"name the repository one way, or the same way twice", repository, derived))
			}
			hasRepository = true
		} else if hasRepository && !isBitbucketRepository(repository) {
			return refuse(fmt.Sprintf("--gitops-repository %q must be workspace/repo_slug on Bitbucket Cloud", repository))
		}
	case gitopsProviderGitLab:
		if workspace != "" || repoSlug != "" {
			return refuse("--gitops-workspace and --gitops-repo-slug are for Bitbucket Cloud only; use --gitops-repository for GitLab")
		}
		if !gitopsGitLabProjectPath.MatchString(repository) {
			return refuse("--gitops-repository must be a GitLab project path such as group/subgroup/project, not a URL")
		}
	default:
		return refuse(fmt.Sprintf("invalid --gitops-provider %q: must be github, bitbucket_cloud or gitlab", provider))
	}
	if (credentialName != "") != hasRepository {
		return refuse("--gitops-credential-name and the GitOps repository go together: pass both " +
			"(the repository as --gitops-repository, or on Bitbucket Cloud as --gitops-workspace and --gitops-repo-slug), or neither")
	}

	optional := func(value string) *string {
		if value == "" {
			return nil
		}
		return &value
	}
	return createGitopsSource{
		CredentialName: optional(credentialName),
		Repository:     optional(repository),
		Branch:         optional(branch),
		Provider:       optional(provider),
		Workspace:      optional(workspace),
		RepoSlug:       optional(repoSlug),
	}, nil
}

// githubRepositorySegment is what GitHub allows in an account login and a
// repository name.
var githubRepositorySegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// githubRepositoryPrefixes are the github.com URL spellings the platform
// reduces to owner/name, matched case-insensitively.
var githubRepositoryPrefixes = []string{
	"https://github.com/", "http://github.com/", "https://www.github.com/", "http://www.github.com/",
	"ssh://git@github.com/", "git@github.com:", "www.github.com/", "github.com/",
}

// isGithubRepository reports whether the platform can read repository as a
// GitHub repository: owner/name, or a github.com web or clone URL to one
// (with or without .git, a trailing slash, a query or a fragment).
func isGithubRepository(repository string) bool {
	remainder := repository
	lowered := strings.ToLower(remainder)
	for _, prefix := range githubRepositoryPrefixes {
		if strings.HasPrefix(lowered, prefix) {
			remainder = remainder[len(prefix):]
			break
		}
	}
	if cut := strings.IndexAny(remainder, "?#"); cut >= 0 {
		remainder = remainder[:cut]
	}
	remainder = strings.TrimSuffix(strings.TrimSuffix(remainder, "/"), ".git")
	owner, name, found := strings.Cut(remainder, "/")
	return found && isGithubRepositorySegment(owner) && isGithubRepositorySegment(name)
}

func isGithubRepositorySegment(segment string) bool {
	return segment != "." && segment != ".." && githubRepositorySegment.MatchString(segment)
}

// isBitbucketRepository reports whether repository is workspace/repo_slug.
func isBitbucketRepository(repository string) bool {
	workspace, repoSlug, found := strings.Cut(repository, "/")
	return found && workspace != "" && repoSlug != "" && !strings.Contains(repoSlug, "/")
}
