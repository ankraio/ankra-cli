package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/dustin/go-humanize"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// pagesRequestTimeout bounds every pages command but deploy, whose uploads
// are bounded one request at a time by the client.
const pagesRequestTimeout = 60 * time.Second

// pagesSkippedShown is how many left-out entries a deploy names before it
// counts the rest.
const pagesSkippedShown = 5

var pagesCmd = &cobra.Command{
	Use:   "pages",
	Short: "Host static sites on Ankra Pages",
	Long: `Deploy a folder, a single file or a zip as a static site at
https://<site>.<pages domain>, and manage the sites of your organisation.

  ankra pages deploy ./dist --site docs
  ankra pages deploy report.html
  ankra pages deployments docs
  ankra pages rollback docs

Every deploy is kept. An alias names the deployment it serves: production
answers at the site's own address, any other alias at
https://<alias>--<site>.<pages domain>. Deploy with --alias preview to try a
change, then 'ankra pages promote docs --from preview' to put it live, and
'ankra pages rollback docs' to go back.

Set the audience on a Pages edge with access controls by including a root
_access file in the deployed folder. Use organisation for members of the owning
organisation through Ankra SSO, or public for anyone with the URL. A private
production site also restricts its previews. Without a marker the managed edge
requires organisation sign-in. A self-hosted edge uses its configured default,
which can be public.`,
}

var pagesDeployCmd = &cobra.Command{
	Use:   "deploy <folder|file|zip>",
	Short: "Deploy a folder, a file or a zip as a static site",
	Long: `Deploy a folder, a single file or a zip and print the address it answers at.

A folder deploys every file under it by its path. A single HTML file deploys
as the site's index.html; any other file deploys under its own name and the
printed address points at it. A zip deploys its entries, and when every entry
sits in one folder (what zipping a folder produces) that folder is dropped.
Hidden files and folders (except .well-known), the metadata macOS adds and
node_modules are left out, and named on stderr. A .jsx or .tsx component is
refused: build it and deploy the output folder.

The site is named with --site, or after the folder or file. It is created on
the first deploy. The deployment goes live under --alias, production unless
given.

Each file is hashed before anything is sent. A small site goes in one request;
a larger one declares its files by hash and uploads only those your
organisation does not hold yet, a few at a time, straight to storage.

The address is printed last, on its own line, so scripts can take the final
line of output; with -o json the deployment is printed as a JSON document
instead.`,
	Example: `  ankra pages deploy ./dist --site docs
  ankra pages deploy ./dist --site docs --alias preview
  ankra pages deploy report.html
  URL=$(ankra pages deploy site.zip --site handbook | tail -n 1)`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesDeploy,
}

var pagesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List your organisation's sites",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		list, listError := apiClient.ListPagesSites(ctx)
		if listError != nil {
			return pagesError("list sites", "", listError)
		}
		if written, renderError := renderStructured(cmd, list); written || renderError != nil {
			return renderError
		}
		renderPagesSites(cmd.OutOrStdout(), list.Items)
		return nil
	},
}

var pagesGetCmd = &cobra.Command{
	Use:     "get <site>",
	Short:   "Show a site and the deployment each of its aliases serves",
	Example: `  ankra pages get docs`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		site, getError := apiClient.GetPagesSite(ctx, args[0])
		if getError != nil {
			return pagesError("get site", args[0], getError)
		}
		if written, renderError := renderStructured(cmd, site); written || renderError != nil {
			return renderError
		}
		renderPagesSite(cmd.OutOrStdout(), site)
		return nil
	},
}

var pagesDeploymentsCmd = &cobra.Command{
	Use:   "deployments <site>",
	Short: "List a site's deployments, newest first",
	Long: `List a site's newest deployments, newest first, with the aliases that
serve each one now. ALIAS is the alias a deployment was made for; SERVING is
where it is live.`,
	Example: `  ankra pages deployments docs
  ankra pages deployments docs --limit 100`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		limit, _ := cmd.Flags().GetInt("limit")
		if limit < 0 || limit > pages.DeploymentListLimit {
			return withExitCode(exitUsage, fmt.Errorf("--limit must be between 1 and %d", pages.DeploymentListLimit))
		}
		siteName := args[0]
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		list, listError := apiClient.ListPagesDeployments(ctx, siteName, limit)
		if listError != nil {
			return pagesError("list deployments", siteName, listError)
		}
		if written, renderError := renderStructured(cmd, list); written || renderError != nil {
			return renderError
		}
		site, getError := apiClient.GetPagesSite(ctx, siteName)
		if getError != nil {
			return pagesError("get site", siteName, getError)
		}
		renderPagesDeployments(cmd.OutOrStdout(), list.Items, site.Aliases)
		return nil
	},
}

var pagesRollbackCmd = &cobra.Command{
	Use:   "rollback <site>",
	Short: "Put production back on an earlier deployment",
	Long: `Point the site's production alias back at an earlier deployment and print
the address.

Without --to it undoes production's last move exactly: production serves the
deployment it served before that move, whether the move was a deploy, a
'promote', a --to or another rollback. So a second rollback undoes the first.
--to names any ready deployment of the site instead ('ankra pages
deployments' lists them).`,
	Example: `  ankra pages rollback docs
  ankra pages rollback docs --to 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		siteName := args[0]
		targetID, _ := cmd.Flags().GetString("to")
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		site, getError := apiClient.GetPagesSite(ctx, siteName)
		if getError != nil {
			return pagesError("roll back", siteName, getError)
		}
		production, hasProduction := site.Alias(client.PagesDefaultAlias)
		var deployment *client.PagesDeployment
		var moveError error
		if targetID == "" {
			if !hasProduction {
				return fmt.Errorf("site %s has no production deployment to roll back", siteName)
			}
			deployment, moveError = apiClient.RollbackPagesAlias(ctx, siteName, client.PagesDefaultAlias,
				production.DeploymentID)
		} else {
			if hasProduction && production.DeploymentID == targetID {
				return withExitCode(exitUsage, fmt.Errorf("production of %s already serves deployment %s", siteName, targetID))
			}
			deployment, moveError = apiClient.SetPagesAlias(ctx, siteName, client.PagesDefaultAlias, targetID)
		}
		if moveError != nil {
			return pagesError("roll back", siteName, moveError)
		}
		if written, renderError := renderStructured(cmd, deployment); written || renderError != nil {
			return renderError
		}
		from := "nothing"
		if hasProduction {
			from = production.DeploymentID
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Production of %s now serves deployment %s (made %s), not %s.\n",
			siteName, deployment.ID, deployment.CreatedAt, from)
		printPagesAddress(cmd, deployment.URL, "")
		return nil
	},
}

var pagesPromoteCmd = &cobra.Command{
	Use:   "promote <site> --from <alias>",
	Short: "Put the deployment an alias serves live in production",
	Long: `Point the site's production alias at the deployment another alias serves
now, and print the production address. The other alias keeps serving it.`,
	Example: `  ankra pages deploy ./dist --site docs --alias preview
  ankra pages promote docs --from preview`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		siteName := args[0]
		from, _ := cmd.Flags().GetString("from")
		if validationError := pages.ValidateAliasName(from); validationError != nil {
			return withExitCode(exitUsage, validationError)
		}
		if from == client.PagesDefaultAlias {
			return withExitCode(exitUsage, errors.New("--from names the alias to promote, and production is where it goes; use 'ankra pages rollback' to change production"))
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		site, getError := apiClient.GetPagesSite(ctx, siteName)
		if getError != nil {
			return pagesError("promote", siteName, getError)
		}
		source, hasSource := site.Alias(from)
		if !hasSource {
			return withExitCode(exitNotFound, fmt.Errorf("site %s has no alias %q; run 'ankra pages get %s'", siteName, from, siteName))
		}
		if production, hasProduction := site.Alias(client.PagesDefaultAlias); hasProduction && production.DeploymentID == source.DeploymentID {
			return withExitCode(exitUsage, fmt.Errorf("production of %s already serves deployment %s, the one %s serves", siteName, source.DeploymentID, from))
		}
		deployment, setError := apiClient.SetPagesAlias(ctx, siteName, client.PagesDefaultAlias, source.DeploymentID)
		if setError != nil {
			return pagesError("promote", siteName, setError)
		}
		if written, renderError := renderStructured(cmd, deployment); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Production of %s now serves deployment %s, which %s serves.\n",
			siteName, deployment.ID, from)
		printPagesAddress(cmd, deployment.URL, "")
		return nil
	},
}

var pagesDeleteCmd = &cobra.Command{
	Use:   "delete <site>",
	Short: "Delete a site and every deployment of it",
	Long: `Delete a site, its aliases and every deployment of it. Its addresses stop
serving at once, and its name becomes free for any organisation to take.`,
	Example: `  ankra pages delete docs
  ankra pages delete docs --yes`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		siteName := args[0]
		yes, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete site %q and every deployment of it? Its addresses stop serving at once. [y/N]: ", siteName),
			yes); confirmError != nil {
			return confirmError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
		defer cancel()
		if deleteError := apiClient.DeletePagesSite(ctx, siteName); deleteError != nil {
			return pagesError("delete site", siteName, deleteError)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Site %q deleted.\n", siteName)
		return nil
	},
}

func runPagesDeploy(cmd *cobra.Command, args []string) error {
	out, formatError := structuredFormatFromFlags(cmd)
	if formatError != nil {
		return formatError
	}
	source := args[0]
	siteName, _ := cmd.Flags().GetString("site")
	if siteName == "" {
		derived, nameError := pages.DefaultSiteName(source)
		if nameError != nil {
			return withExitCode(exitUsage, nameError)
		}
		siteName = derived
	} else if validationError := pages.ValidateSiteName(siteName); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}
	alias, _ := cmd.Flags().GetString("alias")
	if validationError := pages.ValidateAliasName(alias); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}

	bundle, collectError := pages.Collect(source, pages.Limits{})
	if collectError != nil {
		var refusal *pages.SourceRefusedError
		if errors.As(collectError, &refusal) {
			return withExitCode(exitUsage, collectError)
		}
		return collectError
	}
	defer func() { _ = bundle.Close() }()
	notes := cmd.ErrOrStderr()
	if bundle.StrippedFolder != "" {
		_, _ = fmt.Fprintf(notes, "Deploying the contents of %s, the folder every entry of the zip sits in.\n", bundle.StrippedFolder)
	}
	if len(bundle.Skipped) > 0 {
		_, _ = fmt.Fprintf(notes, "Left out %s.\n", describeSkipped(bundle.Skipped))
	}

	uploader := client.NewPagesUploader(pages.DefaultUploadConcurrency)
	result, deployError := pages.Deploy(cmd.Context(), apiClient, uploader, bundle, pages.Options{
		Site: siteName, Alias: alias, Progress: notes,
	})
	if deployError != nil {
		return pagesError("deploy site "+siteName, siteName, deployError)
	}
	if out != outputDefault {
		_, renderError := renderStructured(cmd, &result.Deployment)
		return renderError
	}
	summary := fmt.Sprintf("Deployed %s (%s) to %s as %s", pluralize(len(bundle.Files), "file", "files"),
		humanize.IBytes(uint64(bundle.TotalBytes)), siteName, result.Deployment.Alias)
	if result.Method == pages.MethodManifest {
		summary += fmt.Sprintf(", uploading %d (%s): the organisation held the rest", result.UploadedFiles,
			humanize.IBytes(uint64(result.UploadedBytes)))
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s. Deployment %s.\n", summary, result.Deployment.ID)
	printPagesAddress(cmd, result.Deployment.URL, bundle.EntryPath)
	return nil
}

// printPagesAddress prints a site's address as the last line of output, with
// the path of a single deployed file appended. A platform with no Pages
// domain answers no address; that is said on stderr, so the last line of
// stdout is never mistaken for one.
func printPagesAddress(cmd *cobra.Command, address string, entryPath string) {
	if address == "" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "This Ankra platform has no Pages domain configured, so the site has no address yet.")
		return
	}
	if entryPath != "" {
		segments := strings.Split(entryPath, "/")
		for index, segment := range segments {
			segments[index] = url.PathEscape(segment)
		}
		address = strings.TrimSuffix(address, "/") + "/" + strings.Join(segments, "/")
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), address)
}

func describeSkipped(skipped []string) string {
	shown := skipped
	if len(shown) > pagesSkippedShown {
		shown = shown[:pagesSkippedShown]
	}
	description := strings.Join(shown, ", ")
	if remaining := len(skipped) - len(shown); remaining > 0 {
		description += fmt.Sprintf(" and %d more", remaining)
	}
	return description
}

// pagesError turns a platform refusal into a sentence that says what to do,
// with the exit code its class carries. siteName is the site the command
// named, empty when it named none.
func pagesError(action string, siteName string, err error) error {
	pagesRefusal, isPagesRefusal := client.AsPagesError(err)
	if !isPagesRefusal {
		return fmt.Errorf("%s: %w", action, err)
	}
	message := pagesRefusal.Message
	switch pagesRefusal.Code {
	case client.PagesCodeNotAvailable:
		return fmt.Errorf("%s: Ankra Pages is not available on this Ankra platform", action)
	case client.PagesCodeSiteNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %q not found; run 'ankra pages list'", action, siteName))
	case client.PagesCodeSiteNameInvalid, client.PagesCodeAliasNameInvalid, client.PagesCodeInvalidRequest:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodeSiteNameTaken:
		return fmt.Errorf("%s: the name %q is taken by another organisation; choose another with --site", action, siteName)
	case client.PagesCodeSiteLimitReached:
		return fmt.Errorf("%s: your organisation has as many sites as it may hold; delete one it no longer needs with 'ankra pages delete <site>'", action)
	case client.PagesCodeSiteTakenDown:
		return withExitCode(exitForbidden, fmt.Errorf("%s: site %q was taken down and cannot be changed: %s", action, siteName, message))
	case client.PagesCodeDeploymentNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: no such deployment of %s; run 'ankra pages deployments %s'", action, siteName, siteName))
	case client.PagesCodeDeploymentNotReady:
		return fmt.Errorf("%s: only a ready deployment can serve an alias; pick one marked ready in 'ankra pages deployments %s'", action, siteName)
	case client.PagesCodeUploadsMissing:
		return fmt.Errorf("%s: %d file(s) did not reach storage after a second upload; deploy again", action, len(pagesRefusal.MissingSHA256))
	case client.PagesCodeDeploymentNotUploading:
		return fmt.Errorf("%s: the deployment stopped taking uploads (its upload hour ran out); deploy again", action)
	case client.PagesCodeArchiveTooLarge:
		return fmt.Errorf("%s: the site is larger than one request may carry: %s", action, message)
	case client.PagesCodeStorageUnavailable:
		return fmt.Errorf("%s: Ankra Pages storage is unavailable right now; try again in a minute", action)
	case client.PagesCodeStorageLimitReached:
		return fmt.Errorf("%s: your organisation's Pages storage is full; delete a site it no longer needs with 'ankra pages delete <site>'", action)
	case client.PagesCodeAliasNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %s has no such alias", action, siteName))
	case client.PagesCodeAliasMoved:
		return fmt.Errorf("%s: production of %s moved while this ran; check it with 'ankra pages get %s' and run the rollback again if you still want it", action, siteName, siteName)
	case client.PagesCodeNoEarlierDeployment:
		return fmt.Errorf("%s: production of %s has no earlier deployment recorded to return to; name one with --to (see 'ankra pages deployments %s')", action, siteName, siteName)
	case client.PagesCodeEarlierDeploymentGone:
		return fmt.Errorf("%s: the deployment production of %s served before is no longer ready; name another with --to (see 'ankra pages deployments %s')", action, siteName, siteName)
	case client.PagesCodeOpenUploadsLimit:
		return fmt.Errorf("%s: your organisation has as many deploys uploading at once as it may; wait for one to finish, or up to an hour for an abandoned one to expire", action)
	case client.PagesCodeGitNotConnected:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %q deploys from no repository; connect one with 'ankra pages git connect %s --repository <owner>/<name>'", action, siteName, siteName))
	case client.PagesCodeGitProviderUnsupported, client.PagesCodeGitRepositoryInvalid, client.PagesCodeGitBranchInvalid,
		client.PagesCodeGitRootDirectoryInvalid:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodeGitConnectorNotPermitted:
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s Sign in as yourself with 'ankra login' to connect it", action, message))
	case client.PagesCodeUsageOrganisationOnly:
		return withExitCode(exitForbidden, fmt.Errorf("%s: Pages usage is the whole organisation's, and you are signed in as a member or with a token held to one project; use a token that is not pinned to a project", action))
	}
	if message == "" {
		return fmt.Errorf("%s: %w", action, err)
	}
	return fmt.Errorf("%s: %s", action, message)
}

func renderPagesSites(out io.Writer, sites []client.PagesSite) {
	if len(sites) == 0 {
		_, _ = fmt.Fprintln(out, "No sites yet. Deploy one with 'ankra pages deploy <folder>'.")
		return
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"NAME", "URL", "STATUS", "CREATED"})
	for _, site := range sites {
		writer.AppendRow(table.Row{site.Name, site.URL, pagesSiteStatus(site), site.CreatedAt})
	}
	writer.Render()
}

func pagesSiteStatus(site client.PagesSite) string {
	if site.IsTakenDown {
		return "taken down"
	}
	return "live"
}

func renderPagesSite(out io.Writer, site *client.PagesSiteDetail) {
	_, _ = fmt.Fprintf(out, "Site:    %s\n", site.Name)
	_, _ = fmt.Fprintf(out, "ID:      %s\n", site.ID)
	_, _ = fmt.Fprintf(out, "URL:     %s\n", site.URL)
	_, _ = fmt.Fprintf(out, "Status:  %s\n", pagesSiteStatus(site.PagesSite))
	if site.IsTakenDown && site.TakenDownReason != "" {
		_, _ = fmt.Fprintf(out, "Reason:  %s\n", site.TakenDownReason)
	}
	_, _ = fmt.Fprintf(out, "Created: %s\n", site.CreatedAt)
	if len(site.Aliases) == 0 {
		_, _ = fmt.Fprintln(out, "\nNo alias serves a deployment yet.")
		return
	}
	_, _ = fmt.Fprintln(out)
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"ALIAS", "DEPLOYMENT", "URL", "UPDATED"})
	for _, alias := range site.Aliases {
		writer.AppendRow(table.Row{alias.Name, alias.DeploymentID, alias.URL, alias.UpdatedAt})
	}
	writer.Render()
}

func renderPagesDeployments(out io.Writer, deployments []client.PagesDeployment, aliases []client.PagesAlias) {
	if len(deployments) == 0 {
		_, _ = fmt.Fprintln(out, "No deployments yet.")
		return
	}
	servingByDeployment := map[string][]string{}
	for _, alias := range aliases {
		servingByDeployment[alias.DeploymentID] = append(servingByDeployment[alias.DeploymentID], alias.Name)
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"ID", "STATUS", "ALIAS", "SERVING", "SOURCE", "FILES", "SIZE", "CREATED"})
	for _, deployment := range deployments {
		writer.AppendRow(table.Row{deployment.ID, deployment.Status, deployment.Alias,
			strings.Join(servingByDeployment[deployment.ID], ", "), deployment.Source, deployment.FileCount,
			humanize.IBytes(uint64(max(deployment.TotalBytes, 0))), deployment.CreatedAt})
	}
	writer.Render()
}

func init() {
	registerStructuredOutputFlags(pagesDeployCmd, pagesListCmd, pagesGetCmd, pagesDeploymentsCmd, pagesRollbackCmd,
		pagesPromoteCmd)
	pagesDeployCmd.Flags().String("site", "", "Site to deploy to, created when it does not exist (default: the folder or file name)")
	pagesDeployCmd.Flags().String("alias", client.PagesDefaultAlias, "Alias the deployment goes live under")
	pagesDeploymentsCmd.Flags().Int("limit", 0, fmt.Sprintf("Number of deployments to list, at most %d (default: the platform's page size)", pages.DeploymentListLimit))
	pagesRollbackCmd.Flags().String("to", "", "Deployment id to return production to (default: the one production served before its last move)")
	pagesPromoteCmd.Flags().String("from", "", "Alias whose deployment goes live in production")
	_ = pagesPromoteCmd.MarkFlagRequired("from")
	pagesDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	pagesCmd.AddCommand(pagesDeployCmd, pagesListCmd, pagesGetCmd, pagesDeploymentsCmd, pagesRollbackCmd,
		pagesPromoteCmd, pagesDeleteCmd)
	rootCmd.AddCommand(pagesCmd)
}
