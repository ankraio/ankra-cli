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

  ankra pages deploy ./dist --site handbook
  ankra pages deploy report.html
  ankra pages deployments handbook
  ankra pages rollback handbook
  ankra pages access handbook organisation
  ankra pages domains add handbook www.example.com

Every deploy is kept. An alias names the deployment it serves: production
answers at the site's own address, any other alias at
https://<alias>--<site>.<pages domain>. Deploy with --alias preview to try a
change, then 'ankra pages promote handbook --from preview' to put it live, and
'ankra pages rollback handbook' to go back. 'ankra pages erase' deletes one for good.

A deploy whose files carry what looks like a credential is held: it is stored
and served nowhere until it is released with 'ankra pages release'. Releasing
needs security.manage and whatever the organisation's unhold_by Pages rule
asks; under 'nobody' no one can, and the files are deployed again without the
credential instead.

Who can open a site is the site's own setting: everyone, people in your
organisation after Ankra sign-in, or anyone with the site's password. 'ankra
pages access <site>' shows and changes it, and 'ankra pages deploy --access'
sets it for a new site before its first version goes live. A site with no
setting of its own yet is decided by a root _access file in the version
production serves (organisation or public), or by the platform's default:
organisation sign-in on the managed edge. Its first production deploy records
a setting from them, and after that a deployment's _access file is ignored.
On a platform older than site access settings, the _access file of each
deploy decides.`,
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

Once the deployment is live the deploy says who can open it, and prints any
notice the platform has, such as an _access file it ignored because the site
has a setting of its own.

--access public|organisation|password sets who can open a site that has no
setting of its own yet (a new one is created first), before a single file is
sent, so its first version never goes live more open than asked. A site whose
own setting is that already deploys as usual. A site whose own setting is
another one is refused with exit code 8 and nothing is deployed: a deploy
never changes an audience someone set, so change it with 'ankra pages access'.
In password mode Ankra mints the password and the deploy does not print it;
'ankra pages access <site> --reveal' does.

A deploy whose files carry what looks like a credential is held instead of
going live: the deploy prints what was found, file and line, on stderr, prints
no address, and exits with code 9. What the alias served before stays live.
Take the credential out and deploy again, or have an owner or admin publish it
anyway with 'ankra pages release'.

The address is printed last, on its own line, so scripts can take the final
line of output; with -o json the deployment is printed as a JSON document
instead.`,
	Example: `  ankra pages deploy ./dist --site handbook
  ankra pages deploy ./dist --site handbook --alias preview
  ankra pages deploy ./dist --site handbook --access organisation
  ankra pages deploy report.html
  URL=$(ankra pages deploy site.zip --site handbook | tail -n 1)`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesDeploy,
}

var pagesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List your organisation's sites",
	Long: `List your organisation's sites with their address, status, who can open
them and the bytes each served this month.

Served bytes are a lower bound: each Pages edge reports what it served about
once a minute, and bytes an edge has not reported yet are not counted. On a
platform where no edge reports what it serves they show as "not measured",
which is not zero.`,
	Example: `  ankra pages list
  ankra pages list -o json`,
	Args: cobra.NoArgs,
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
	Use:   "get <site>",
	Short: "Show a site and the deployment each of its aliases serves",
	Long: `Show a site: its address, status, who can open it, the bytes it served this
month and last month, and the deployment each of its aliases serves.

Served bytes are a lower bound, as the Pages edges have reported them so far.
On a platform where no edge reports what it serves they show as "not
measured", which is not zero.`,
	Example: `  ankra pages get handbook`,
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
	Example: `  ankra pages deployments handbook
  ankra pages deployments handbook --limit 100`,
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
	Example: `  ankra pages rollback handbook
  ankra pages rollback handbook --to 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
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
	Example: `  ankra pages deploy ./dist --site handbook --alias preview
  ankra pages promote handbook --from preview`,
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
serving at once. Your organisation can take the name again at any time. For
30 days no other organisation can, so for that time a link to the deleted site
cannot open another organisation's page.`,
	Example: `  ankra pages delete handbook
  ankra pages delete handbook --yes`,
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
	accessMode := ""
	if cmd.Flags().Changed("access") {
		requested, _ := cmd.Flags().GetString("access")
		parsed, parseError := pages.ParseAccessMode(requested)
		if parseError != nil {
			return withExitCode(exitUsage, fmt.Errorf("--access: %w", parseError))
		}
		accessMode = parsed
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

	if accessMode != "" {
		if settleError := settlePagesAccess(cmd, siteName, accessMode, notes); settleError != nil {
			return settleError
		}
	}

	uploader := client.NewPagesUploader(pages.DefaultUploadConcurrency)
	result, deployError := pages.Deploy(cmd.Context(), apiClient, uploader, bundle, pages.Options{
		Site: siteName, Alias: alias, Progress: notes,
	})
	if deployError != nil {
		return pagesError("deploy site "+siteName, siteName, deployError)
	}
	for _, notice := range result.Deployment.Notices {
		_, _ = fmt.Fprintln(notes, notice)
	}
	isHeld := result.Deployment.Status == client.PagesDeploymentHeld
	if out != outputDefault {
		if _, renderError := renderStructured(cmd, &result.Deployment); renderError != nil || !isHeld {
			return renderError
		}
	}
	if isHeld {
		return heldPagesDeployError(notes, siteName, result.Deployment)
	}
	summary := fmt.Sprintf("Deployed %s (%s) to %s as %s", pluralize(len(bundle.Files), "file", "files"),
		humanize.IBytes(uint64(bundle.TotalBytes)), siteName, result.Deployment.Alias)
	if result.Method == pages.MethodManifest {
		summary += fmt.Sprintf(", uploading %d (%s): the organisation held the rest", result.UploadedFiles,
			humanize.IBytes(uint64(result.UploadedBytes)))
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s. Deployment %s.\n", summary, result.Deployment.ID)
	if audience := pagesAudienceSentence(result.Deployment.SiteAccess, result.Deployment.Alias); audience != "" {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), audience)
	}
	printPagesAddress(cmd, result.Deployment.URL, bundle.EntryPath)
	return nil
}

// settlePagesAccess gives the site the audience --access asks for before a
// deploy sends anything, and says on stderr what it did. A refusal says that
// nothing was deployed.
func settlePagesAccess(cmd *cobra.Command, siteName string, mode string, notes io.Writer) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	action := "deploy site " + siteName
	settled, settleError := pages.SettleAccess(ctx, apiClient, siteName, mode, notes)
	if settleError != nil {
		var conflict *pages.AccessConflictError
		if errors.As(settleError, &conflict) {
			return withExitCode(exitBlocked, fmt.Errorf("%s: %w. Nothing was deployed", action, conflict))
		}
		if client.IsPagesError(settleError, client.PagesCodeAccessNotAvailable) {
			created := ""
			if settled != nil && settled.CreatedSite {
				created = fmt.Sprintf(" Site %s was created and holds nothing yet.", siteName)
			}
			return fmt.Errorf("%s: this Ankra platform cannot set who can open a site yet, so nothing was deployed.%s "+
				"Deploy without --access, with a root _access file (organisation or public) in the folder", action, created)
		}
		return pagesError(action+" with --access "+mode, siteName, settleError)
	}
	if settled.Set {
		_, _ = fmt.Fprintf(notes, "Site %s is set to %s: open to %s, before anything was uploaded.\n", siteName, mode,
			pages.DescribeAudience(mode))
	}
	if settled.MintedPassword {
		_, _ = fmt.Fprintf(notes, "Ankra minted a password for site %s; 'ankra pages access %s --reveal' prints it.\n",
			siteName, siteName)
	}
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

// pagesNameHeldError says that another organisation deleted a site of the
// name and keeps it until a date. A refusal that names no date says the
// platform's own sentence.
func pagesNameHeldError(siteName string, refusal *client.PagesError) error {
	if refusal.HeldUntil.IsZero() {
		if refusal.Message != "" {
			return errors.New(refusal.Message)
		}
		return fmt.Errorf("%s was deleted by another organisation and stays theirs for now. Choose another name", siteName)
	}
	return fmt.Errorf("%s was deleted by another organisation and stays theirs until %s. Choose another name",
		siteName, refusal.HeldUntil.UTC().Format("2 January 2006 15:04 MST"))
}

// pagesError turns a platform refusal into a sentence that says what to do,
// with the exit code its class carries. siteName is the site the command
// named, empty when it named none.
func pagesError(action string, siteName string, err error) error {
	pagesRefusal, isPagesRefusal := client.AsPagesError(err)
	if !isPagesRefusal {
		return fmt.Errorf("%s: %w", action, err)
	}
	pagesRefusal = pagesRefusalByItsSubjects(pagesRefusal)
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
	case client.PagesCodeSiteNameHeld:
		return withExitCode(exitUsage, pagesNameHeldError(siteName, pagesRefusal))
	case client.PagesCodeSiteLimitReached:
		return fmt.Errorf("%s: your organisation has as many sites as it may hold; delete one it no longer needs with 'ankra pages delete <site>'", action)
	case client.PagesCodeSiteTakenDown:
		return withExitCode(exitForbidden, fmt.Errorf("%s: site %q was taken down and cannot be changed: %s", action, siteName, message))
	case client.PagesCodeDeploymentNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: no such deployment of %s; run 'ankra pages deployments %s'", action, siteName, siteName))
	case client.PagesCodeDeploymentNotReady:
		return fmt.Errorf("%s: only a ready deployment can serve an alias; pick one marked ready in 'ankra pages deployments %s'", action, siteName)
	case client.PagesCodeDeploymentHeld:
		return withExitCode(exitBlocked, fmt.Errorf("%s: the deployment is held because its files carry what looks like a credential, so no alias can serve it; release it with 'ankra pages release %s <deployment>' if your role manages security and the organisation's Pages rules (unhold_by) let you, or deploy the files again without the credential", action, siteName))
	case client.PagesCodeDeploymentNotHeld:
		return fmt.Errorf("%s: the deployment is not held, so there is nothing to release", action)
	case client.PagesCodeReleaseNotAllowed:
		if message == "" {
			message = "your organisation's Pages rules do not let you put a held version live; an owner or admin can change who may with 'ankra pages rules set unhold_by <publishers|admins|nobody>'"
		}
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodeDeploymentLive:
		return withExitCode(exitBlocked, fmt.Errorf("%s: an alias of %s serves the deployment, so nothing was erased; move the alias first, with 'ankra pages rollback %s' or a new deploy", action, siteName, siteName))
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
	case client.PagesCodeAccessNotAvailable:
		return fmt.Errorf("%s: this Ankra platform cannot show or set who can open a site yet; it needs the platform update that adds site access settings. Until then the _access file of each deploy decides", action)
	case client.PagesCodeHeadersNotAvailable:
		return fmt.Errorf("%s: this Ankra platform has no settings for it yet", action)
	case client.PagesCodeNetworksNotAvailable:
		return fmt.Errorf("%s: this Ankra platform cannot hold a site to networks of its own yet", action)
	case client.PagesCodeAccessModeInvalid, client.PagesCodePasswordInvalid, client.PagesCodeNetworksInvalid:
		if message == "" {
			message = pagesRefusal.Code
		}
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodePipelineCredentialScope:
		if message == "" {
			message = "the pipeline's credential may not change this site"
		}
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodePasswordStoreUnavailable:
		return fmt.Errorf("%s: Ankra's secret store is unavailable right now, so a site password can be neither set nor read, and nothing was changed; try again in a minute", action)
	case client.PagesCodeSiteNotPasswordProtected:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %q is not password protected, so it has no password; protect it with 'ankra pages access %s password'", action, siteName, siteName))
	case client.PagesCodePasswordNotRetrievable:
		return fmt.Errorf("%s: Ankra holds no copy of the password that opens site %q; set a new one with 'ankra pages access %s password --rotate'", action, siteName, siteName)
	case client.PagesCodeCustomDomainsUnavailable:
		return fmt.Errorf("%s: Custom domains are not available on this platform yet", action)
	case client.PagesCodePrimaryDomainUnavailable:
		return fmt.Errorf("%s: this platform cannot choose the custom domain visitors land at yet; each address of the site answers itself", action)
	case client.PagesCodeDomainInvalid:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodeDomainNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %s has no such custom domain; run 'ankra pages domains list %s'", action, siteName, siteName))
	case client.PagesCodeDomainClaimed:
		return withExitCode(exitUsage, fmt.Errorf("%s: another site of your organisation already claims that hostname; remove it there first with 'ankra pages domains remove <site> <hostname>'", action))
	case client.PagesCodeDomainTaken:
		return withExitCode(exitUsage, fmt.Errorf("%s: that hostname already serves another Ankra Pages site", action))
	case client.PagesCodeDomainLimitReached:
		return fmt.Errorf("%s: the site or your organisation holds as many custom domains as it may (10 a site, 50 an organisation, verified or not); remove one it no longer needs with 'ankra pages domains remove <site> <hostname>'", action)
	case client.PagesCodeDomainNotServing:
		return withExitCode(exitWaiting, fmt.Errorf("%s: visitors can only be sent to a hostname that serves the site; 'ankra pages domains list %s' says what it waits for", action, siteName))
	case client.PagesCodeDomainLookupFailed:
		return fmt.Errorf("%s: the DNS lookup for the hostname failed, which says nothing about its records; try again in a few minutes", action)
	case client.PagesCodeSharingUnavailable:
		return fmt.Errorf("%s: sharing Pages sites with named people, a site's own networks and the organisation's Pages rules are not available for your organisation yet; nothing was changed", action)
	case client.PagesCodeGrantSubjectInvalid, client.PagesCodeGrantKindUnavailable, client.PagesCodeGrantEndInvalid,
		client.PagesCodeRuleInvalid:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, pagesRefusalSentence(pagesRefusal)))
	case client.PagesCodeGrantExists:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s; 'ankra pages sharing %s' lists who it is shared with", action,
			pagesRefusalSentence(pagesRefusal), siteName))
	case client.PagesCodeGuestsNotAllowed, client.PagesCodeGuestDomainNotAllowed:
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s", action, pagesGuestRefusalSentence(pagesRefusal, siteName)))
	case client.PagesCodeOpenMailDomain, client.PagesCodeDisposableAddress, client.PagesCodeGrantEndRequired,
		client.PagesCodeGrantEndTooLate:
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, pagesGuestRefusalSentence(pagesRefusal, siteName)))
	case client.PagesCodeGuestsNeedAudience:
		return withExitCode(exitBlocked, fmt.Errorf("%s: %s", action, pagesGuestRefusalSentence(pagesRefusal, siteName)))
	case client.PagesCodeGrantLimit:
		return fmt.Errorf("%s: %s; remove a grant it no longer needs with 'ankra pages unshare %s <subject>'", action,
			pagesRefusalSentence(pagesRefusal), siteName)
	case client.PagesCodeGrantNotFound:
		return withExitCode(exitNotFound, fmt.Errorf("%s: site %s is not shared with that grant (it may have been removed already); 'ankra pages sharing %s' lists its grants", action, siteName, siteName))
	case client.PagesCodeRulesStale:
		return fmt.Errorf("%s: the organisation's Pages rules changed while this ran, and nothing was changed; check them with 'ankra pages rules' and run the command again", action)
	case client.PagesCodePublicNotAllowed:
		return withExitCode(exitForbidden, fmt.Errorf("%s: %s", action, message))
	case client.PagesCodeRulesOrganisationOnly:
		return withExitCode(exitForbidden, fmt.Errorf("%s: the Pages rules hold every site of the organisation, and you are signed in as a member or with a token held to one project; use a token that is not pinned to a project", action))
	case client.PagesCodeUsageOrganisationOnly:
		return withExitCode(exitForbidden, fmt.Errorf("%s: Pages usage is the whole organisation's, and you are signed in as a member or with a token held to one project; use a token that is not pinned to a project", action))
	}
	if message == "" {
		return fmt.Errorf("%s: %w", action, err)
	}
	return fmt.Errorf("%s: %s", action, message)
}

// pagesRefusalByItsSubjects answers a share refused for several subjects as
// refused for their common reason. The platform codes a refusal of several
// subjects pages_grant_subject_invalid whatever each was refused for
// (cluster pagesitesapi sharing.go writeSharingError), which would make two
// guests refused by one rule exit 2 where one exits 7. Refusals with no
// common reason keep the platform's code. Each subject's own reason is in the
// refusal either way.
func pagesRefusalByItsSubjects(refusal *client.PagesError) *client.PagesError {
	if refusal.Code != client.PagesCodeGrantSubjectInvalid || len(refusal.Refusals) < 2 {
		return refusal
	}
	common := refusal.Refusals[0].Code
	for _, subject := range refusal.Refusals[1:] {
		if subject.Code == common {
			continue
		}
		isRuleRefusal := func(code string) bool {
			return code == client.PagesCodeGuestsNotAllowed || code == client.PagesCodeGuestDomainNotAllowed
		}
		if !isRuleRefusal(subject.Code) || !isRuleRefusal(common) {
			return refusal
		}
		common = client.PagesCodeGuestDomainNotAllowed
	}
	recoded := *refusal
	recoded.Code = common
	return &recoded
}

// pagesGuestRefusalSentence is a guest or domain refusal's sentence with what
// to do next. A share's refusal already carries it, after each subject
// (pagesShareRefusalNamingSubjects); a refusal that names no subject gets it
// here.
func pagesGuestRefusalSentence(refusal *client.PagesError, siteName string) string {
	sentence := pagesRefusalSentence(refusal)
	if len(refusal.Refusals) > 0 || strings.HasPrefix(sentence, "the site could not be shared") {
		return sentence
	}
	if next := pagesGuestRefusalNextStep(refusal.Code, siteName); next != "" {
		return sentence + " " + next
	}
	return sentence
}

// pagesRefusalSentence is a refusal's sentence, followed by each refused
// subject's own when the platform refused several.
func pagesRefusalSentence(refusal *client.PagesError) string {
	sentence := refusal.Message
	if sentence == "" {
		sentence = refusal.Code
	}
	if len(refusal.Refusals) < 2 {
		return sentence
	}
	var builder strings.Builder
	builder.WriteString(sentence)
	for _, subject := range refusal.Refusals {
		builder.WriteString("\n  - ")
		builder.WriteString(subject.Message)
	}
	return builder.String()
}

func renderPagesSites(out io.Writer, sites []client.PagesSite) {
	if len(sites) == 0 {
		_, _ = fmt.Fprintln(out, "No sites yet. Deploy one with 'ankra pages deploy <folder>'.")
		return
	}
	reportsAccess := false
	for _, site := range sites {
		reportsAccess = reportsAccess || site.Access != nil
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	if !reportsAccess {
		writer.AppendHeader(table.Row{"NAME", "URL", "STATUS", "SERVED THIS MONTH", "CREATED"})
		for _, site := range sites {
			writer.AppendRow(table.Row{site.Name, site.URL, pagesSiteStatus(site), pagesServedThisMonth(site),
				site.CreatedAt})
		}
		writer.Render()
		return
	}
	writer.AppendHeader(table.Row{"NAME", "URL", "STATUS", "ACCESS", "SERVED THIS MONTH", "CREATED"})
	for _, site := range sites {
		writer.AppendRow(table.Row{site.Name, site.URL, pagesSiteStatus(site), pagesAccessSummary(site.Access),
			pagesServedThisMonth(site), site.CreatedAt})
	}
	writer.Render()
}

// pagesNotMeasured is what a site's served bytes read when the platform does
// not measure them: not known, which is not zero.
const pagesNotMeasured = "not measured"

// pagesTransferNotShown is what they read for a site limited to named people:
// the platform tells nobody, since the figure would say when one of them
// opened the site.
const pagesTransferNotShown = "not shown"

// pagesNoTransfer says why a site has no figure for what it served.
func pagesNoTransfer(site client.PagesSite) string {
	if site.Access != nil && site.Access.Mode == client.PagesAccessNamed {
		return pagesTransferNotShown
	}
	return pagesNotMeasured
}

// pagesServedThisMonth is the bytes a site served this month in a human
// size, or why there is no figure.
func pagesServedThisMonth(site client.PagesSite) string {
	if site.Transfer == nil {
		return pagesNoTransfer(site)
	}
	return pagesUsageBytes(site.Transfer.BytesServed)
}

// pagesServed is a site's served bytes this month and last, for 'pages get'.
func pagesServed(site client.PagesSite) string {
	transfer := site.Transfer
	if transfer == nil {
		reason := pagesNoTransfer(site)
		if reason == pagesTransferNotShown {
			reason += " for a site limited to named people"
		}
		return reason
	}
	return fmt.Sprintf("%s this month (%s, so far), %s last month (%s)", pagesUsageBytes(transfer.BytesServed),
		transfer.Month.UTC().Format("January 2006"), pagesUsageBytes(transfer.PreviousMonthBytesServed),
		transfer.PreviousMonth.UTC().Format("January 2006"))
}

// pagesAccessSummary is a site's access in a word or two: its mode, unknown
// when the platform could not read it, and a marker when previews are kept
// to the organisation on a site that is not.
func pagesAccessSummary(access *client.PagesSiteAccess) string {
	switch {
	case access == nil:
		return "-"
	case access.Mode == "":
		return "unknown"
	case access.PreviewsOrganisationOnly && access.Mode != client.PagesAccessOrganisation:
		return access.Mode + " (previews: organisation)"
	}
	return access.Mode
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
	if site.Access != nil {
		_, _ = fmt.Fprintf(out, "Access:  %s (%s)\n", pagesAccessSummary(site.Access), pagesAccessDecidedBy(site.Access.DecidedBy))
	}
	_, _ = fmt.Fprintf(out, "Served:  %s\n", pagesServed(site.PagesSite))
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
	pagesDeployCmd.Flags().String("access", "",
		"Who can open a site with no access setting of its own: public, organisation or password, set before anything is uploaded")
	pagesDeploymentsCmd.Flags().Int("limit", 0, fmt.Sprintf("Number of deployments to list, at most %d (default: the platform's page size)", pages.DeploymentListLimit))
	pagesRollbackCmd.Flags().String("to", "", "Deployment id to return production to (default: the one production served before its last move)")
	pagesPromoteCmd.Flags().String("from", "", "Alias whose deployment goes live in production")
	_ = pagesPromoteCmd.MarkFlagRequired("from")
	pagesDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	pagesCmd.AddCommand(pagesDeployCmd, pagesListCmd, pagesGetCmd, pagesDeploymentsCmd, pagesRollbackCmd,
		pagesPromoteCmd, pagesDeleteCmd)
	rootCmd.AddCommand(pagesCmd)
}
