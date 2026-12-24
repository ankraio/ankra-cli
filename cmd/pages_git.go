package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// pagesGitDefaultBranch is the production branch a newly connected
// repository gets when --branch is not given.
const pagesGitDefaultBranch = "main"

var pagesGitCmd = &cobra.Command{
	Use:   "git",
	Short: "Deploy a site from a GitHub repository on every push",
	Long: `Connect a GitHub repository to a site, and every push deploys it. Nothing is
built: the site is the commit's files under the root directory, so commit the
built output or point --root at a folder of static files.

A push to the production branch goes live in production. With previews on, a
push to any other branch deploys under an alias named after the branch, and a
pull request from the same repository under pr-<number>, with a comment on the
pull request naming the address. Pull requests from forks never deploy.

Every deploy runs as the member who connected the repository. Ankra's GitHub
App must be able to read it.`,
	Example: `  ankra pages git connect handbook --repository acme/handbook --root site
  ankra pages git show handbook
  ankra pages git disconnect handbook`,
}

var pagesGitConnectCmd = &cobra.Command{
	Use:   "connect <site>",
	Short: "Deploy the site from a GitHub repository on every push",
	Long: `Connect a GitHub repository to the site, or change the one it deploys from.

--repository takes owner/name, or the repository's GitHub address. A flag left
out keeps the site's current setting: the production branch and the root
directory when the same repository is connected already, and previews always.
A repository connected for the first time deploys main from its root, with
previews on.

Connecting deploys nothing; the next push does. Every deploy from the
repository runs as you: if you lose the right to deploy the site, pushes stop
deploying until someone who has it connects the repository again. A service
token cannot connect a repository, because it is not a member to deploy as.`,
	Example: `  ankra pages git connect handbook --repository acme/handbook
  ankra pages git connect handbook --repository https://github.com/acme/handbook --branch trunk --root public
  ankra pages git connect handbook --repository acme/handbook --previews=false`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesGitConnect,
}

var pagesGitShowCmd = &cobra.Command{
	Use:     "show <site>",
	Aliases: []string{"get"},
	Short:   "Show the repository a site deploys from",
	Example: `  ankra pages git show handbook
  ankra pages git show handbook -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		source, getError := apiClient.GetPagesGitSource(ctx, args[0])
		if getError != nil {
			return pagesError("show the site's repository", args[0], getError)
		}
		if written, renderError := renderStructured(cmd, source); written || renderError != nil {
			return renderError
		}
		renderPagesGitSource(cmd.OutOrStdout(), source)
		return nil
	},
}

var pagesGitDisconnectCmd = &cobra.Command{
	Use:   "disconnect <site>",
	Short: "Stop a site deploying from its repository",
	Long: `Stop the site deploying from its repository. Its deployments and aliases stay,
and production keeps serving what it serves now.`,
	Example: `  ankra pages git disconnect handbook
  ankra pages git disconnect handbook --yes`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		siteName := args[0]
		yes, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Stop site %q deploying from its repository? Its deployments and aliases stay. [y/N]: ", siteName),
			yes); confirmError != nil {
			return confirmError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		if disconnectError := apiClient.DisconnectPagesGitSource(ctx, siteName); disconnectError != nil {
			return pagesError("disconnect the site's repository", siteName, disconnectError)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Site %q no longer deploys from a repository. Its deployments and aliases stay.\n",
			siteName)
		return nil
	},
}

func runPagesGitConnect(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	repositoryFlag, _ := cmd.Flags().GetString("repository")
	owner, name, repositoryError := parsePagesGitRepository(repositoryFlag)
	if repositoryError != nil {
		return withExitCode(exitUsage, repositoryError)
	}
	request := client.PagesGitSourceRequest{Provider: client.PagesGitProviderGitHub, RepositoryOwner: owner,
		RepositoryName: name, ProductionBranch: pagesGitDefaultBranch}
	branchChanged := cmd.Flags().Changed("branch")
	rootChanged := cmd.Flags().Changed("root")
	previewsChanged := cmd.Flags().Changed("previews")

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	if !branchChanged || !rootChanged || !previewsChanged {
		current, currentError := apiClient.GetPagesGitSource(ctx, siteName)
		switch {
		case currentError == nil:
			carryPagesGitSettings(&request, current)
		case !client.IsPagesError(currentError, client.PagesCodeGitNotConnected):
			return pagesError("read the site's repository", siteName, currentError)
		}
	}
	if branchChanged {
		request.ProductionBranch, _ = cmd.Flags().GetString("branch")
	}
	if rootChanged {
		request.RootDirectory, _ = cmd.Flags().GetString("root")
	}
	if previewsChanged {
		previews, _ := cmd.Flags().GetBool("previews")
		request.Previews = &previews
	}

	source, connectError := apiClient.ConnectPagesGitSource(ctx, siteName, request)
	if connectError != nil {
		return pagesError("connect the repository", siteName, connectError)
	}
	if written, renderError := renderStructured(cmd, source); written || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	renderPagesGitSource(out, source)
	_, _ = fmt.Fprintf(out, "\nNothing is deployed yet: push to %s to put it live. Every deploy runs as you.\n",
		source.ProductionBranch)
	return nil
}

// carryPagesGitSettings keeps, in a connect request, the site's current
// settings for every flag the caller left out: the branch and the root
// directory only when the repository stays the same (they belong to it), and
// previews always (it is the site's own choice). The platform stores a
// request whole, so a setting left out of it would be reset, not kept.
func carryPagesGitSettings(request *client.PagesGitSourceRequest, current *client.PagesGitSource) {
	previews := current.Previews
	request.Previews = &previews
	if strings.EqualFold(current.RepositoryOwner, request.RepositoryOwner) &&
		strings.EqualFold(current.RepositoryName, request.RepositoryName) {
		request.ProductionBranch = current.ProductionBranch
		request.RootDirectory = current.RootDirectory
	}
}

// parsePagesGitRepository reads --repository as owner/name, or as a GitHub
// address (https://github.com/owner/name, github.com/owner/name or
// git@github.com:owner/name.git). The platform checks the characters; this
// only finds the two parts and refuses another host.
func parsePagesGitRepository(value string) (string, string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", "", fmt.Errorf("name the repository with --repository <owner>/<name>")
	}
	path := trimmed
	if after, isSSH := strings.CutPrefix(path, "git@github.com:"); isSSH {
		path = after
	} else {
		path = strings.TrimPrefix(strings.TrimPrefix(path, "https://"), "http://")
		if host, rest, hasHost := strings.Cut(path, "/"); hasHost && strings.Contains(host, ".") {
			if !strings.EqualFold(host, "github.com") && !strings.EqualFold(host, "www.github.com") {
				return "", "", fmt.Errorf("--repository %q is not on GitHub: a site can deploy from a GitHub repository only", trimmed)
			}
			path = rest
		}
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("--repository %q is not a repository: give it as <owner>/<name>, like acme/handbook", trimmed)
	}
	return parts[0], parts[1], nil
}

func renderPagesGitSource(out io.Writer, source *client.PagesGitSource) {
	rootDirectory := source.RootDirectory
	if rootDirectory == "" {
		rootDirectory = "(the repository's root)"
	}
	previews := "off: only the production branch deploys"
	if source.Previews {
		previews = "on: another branch deploys under its own alias, a pull request from the repository under pr-<number>"
	}
	_, _ = fmt.Fprintf(out, "Site:              %s\n", source.SiteName)
	_, _ = fmt.Fprintf(out, "Repository:        github.com/%s/%s\n", source.RepositoryOwner, source.RepositoryName)
	_, _ = fmt.Fprintf(out, "Production branch: %s\n", source.ProductionBranch)
	_, _ = fmt.Fprintf(out, "Root directory:    %s\n", rootDirectory)
	_, _ = fmt.Fprintf(out, "Previews:          %s\n", previews)
	_, _ = fmt.Fprintf(out, "Connected:         %s\n", source.CreatedAt)
}

func init() {
	registerStructuredOutputFlags(pagesGitConnectCmd, pagesGitShowCmd)
	pagesGitConnectCmd.Flags().String("repository", "", "GitHub repository to deploy from, as <owner>/<name> or its address")
	pagesGitConnectCmd.Flags().String("branch", "",
		"Branch whose pushes go live in production (default: the current one, or main for a newly connected repository)")
	pagesGitConnectCmd.Flags().String("root", "",
		"Directory of the repository the site is served from (default: the current one, or the repository's root)")
	pagesGitConnectCmd.Flags().Bool("previews", false,
		"Deploy other branches and pull requests under aliases of their own (default: the current setting, or on)")
	_ = pagesGitConnectCmd.MarkFlagRequired("repository")
	pagesGitDisconnectCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	pagesGitCmd.AddCommand(pagesGitConnectCmd, pagesGitShowCmd, pagesGitDisconnectCmd)
	pagesCmd.AddCommand(pagesGitCmd)
}
