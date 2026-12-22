package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/spf13/cobra"
)

// The values --previews takes.
const (
	pagesPreviewsOrganisation = "organisation"
	pagesPreviewsSite         = "site"
)

var pagesAccessCmd = &cobra.Command{
	Use:   "access <site> [public|organisation|password|named]",
	Short: "Show or set who can open a site",
	Long: `Show who can open a site and where that comes from, or set it.

A site answers one audience on every alias:

  public        everyone with the address
  organisation  people in your organisation, after Ankra sign-in
  password      anyone with the site's password (user name ankra)
  named         only the people the site is shared with; see
                'ankra pages share'

The site's own setting decides. A site with no setting of its own yet is
decided by the _access file of the version production serves, or by the
platform's default; its first production deploy records a setting from them.
After that a deployment's _access file is ignored, and the deploy says so.

With no mode the command prints the site's access and changes nothing. With
a mode it sets it: every alias answers the new setting within seconds, and
nothing is redeployed. Opening a site, or its previews, to everyone asks
first, and so does setting a site to named while it is shared with nobody,
because then nobody can open it; --yes skips the question, and a run with no
terminal needs it.

--previews organisation keeps every alias but production to people in your
organisation, whatever the site's mode, so a public site's previews stay
private. --previews site makes previews answer the site's mode. Without the
flag the site keeps its previews setting. --previews alone changes only that,
on a site that has a setting of its own.

In password mode Ankra mints a password when the site has none and keeps
the one it has otherwise. A minted password is printed once; --reveal prints
it again later. --rotate mints a new one, and --password-stdin sets your own
(at least 12 characters) from stdin: a password is never taken as an
argument, where it would land in shell history and the process list.

Setting access needs the permission to deploy the site, and so does
--reveal.`,
	Example: `  ankra pages access docs
  ankra pages access docs organisation
  ankra pages access docs public --previews organisation
  ankra pages access docs named
  ankra pages access docs password
  ankra pages access docs password --rotate
  printf '%s' "$SITE_PASSWORD" | ankra pages access docs password --password-stdin
  ankra pages access docs --reveal`,
	Args: cobra.RangeArgs(1, 2),
	RunE: runPagesAccess,
}

func runPagesAccess(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	mode := ""
	if len(args) == 2 {
		parsed, parseError := pages.ParseSiteAccessMode(args[1])
		if parseError != nil {
			return withExitCode(exitUsage, parseError)
		}
		mode = parsed
	}
	var previewsOrganisationOnly *bool
	if cmd.Flags().Changed("previews") {
		previews, _ := cmd.Flags().GetString("previews")
		var organisationOnly bool
		switch previews {
		case pagesPreviewsOrganisation, "organization":
			organisationOnly = true
		case pagesPreviewsSite:
			organisationOnly = false
		default:
			return withExitCode(exitUsage, fmt.Errorf("--previews takes %s or %s, not %q",
				pagesPreviewsOrganisation, pagesPreviewsSite, previews))
		}
		previewsOrganisationOnly = &organisationOnly
	}
	passwordFromStdin, _ := cmd.Flags().GetBool("password-stdin")
	rotate, _ := cmd.Flags().GetBool("rotate")
	reveal, _ := cmd.Flags().GetBool("reveal")

	if reveal {
		if mode != "" || previewsOrganisationOnly != nil || passwordFromStdin || rotate {
			return withExitCode(exitUsage, errors.New("--reveal only reads the site's password: it takes no mode and no other flag"))
		}
		return revealPagesPassword(cmd, siteName)
	}
	if (passwordFromStdin || rotate) && mode != client.PagesAccessPassword {
		return withExitCode(exitUsage, fmt.Errorf(
			"--password-stdin and --rotate set the password of a password-protected site: name the mode, as in 'ankra pages access %s password --rotate'",
			siteName))
	}
	if passwordFromStdin && rotate {
		return withExitCode(exitUsage, errors.New("--password-stdin sets your own password and --rotate has Ankra mint one: pass one of them"))
	}
	password := ""
	if passwordFromStdin {
		read, readError := readSecretFromStdinOrPrompt(cmd, "password-stdin", "password")
		if readError != nil {
			return readError
		}
		password = read
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	isChange := mode != "" || previewsOrganisationOnly != nil
	action := "show the access of site " + siteName
	if isChange {
		action = "set the access of site " + siteName
	}
	site, getError := apiClient.GetPagesSite(ctx, siteName)
	if getError != nil {
		return pagesError(action, siteName, getError)
	}
	current := site.Access
	if current == nil {
		return pagesError(action, siteName, &client.PagesError{Code: client.PagesCodeAccessNotAvailable})
	}
	if !isChange {
		if written, renderError := renderStructured(cmd, current); written || renderError != nil {
			return renderError
		}
		renderPagesAccess(cmd.OutOrStdout(), siteName, current)
		return nil
	}

	if mode == "" {
		if current.DecidedBy != client.PagesAccessDecidedBySite || current.Mode == "" {
			return withExitCode(exitUsage, fmt.Errorf(
				"site %s has no access setting of its own yet, so --previews needs one: name it, as in 'ankra pages access %s organisation --previews %s'",
				siteName, siteName, pagesPreviewsSite))
		}
		mode = current.Mode
	}
	if consequence := pagesAccessOpening(siteName, current, mode, previewsOrganisationOnly); consequence != "" {
		if confirmError := confirmOrganisationChange(cmd, consequence); confirmError != nil {
			return confirmError
		}
	}
	if mode == client.PagesAccessNamed && current.Mode != client.PagesAccessNamed {
		if consequence := pagesNamedClosing(ctx, siteName); consequence != "" {
			if confirmError := confirmOrganisationChange(cmd, consequence); confirmError != nil {
				return confirmError
			}
		}
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	change, setError := apiClient.SetPagesSiteAccess(writeContext, siteName, client.PagesSiteAccessRequest{
		Mode: mode, Password: password, RotatePassword: rotate, PreviewsOrganisationOnly: previewsOrganisationOnly,
	})
	if setError != nil {
		return pagesError(action, siteName, setError)
	}
	if written, renderError := renderStructured(cmd, change); written || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	access := change.Access()
	_, _ = fmt.Fprintf(out, "Site %s is open to %s. Its aliases answer the setting within seconds; nothing is redeployed.\n\n",
		siteName, pages.DescribeAudience(access.Mode))
	renderPagesAccess(out, siteName, &access)
	switch {
	case change.Password != "":
		_, _ = fmt.Fprintf(out, "\nAnkra minted the site's password. It is printed this once; 'ankra pages access %s --reveal' prints it again.\n",
			siteName)
		_, _ = fmt.Fprintf(out, "User name: %s\nPassword:  %s\n", pagesAccessUsername(access), change.Password)
	case password != "":
		_, _ = fmt.Fprintln(out, "\nThe site answers the password you set.")
	case access.Mode == client.PagesAccessNamed:
		_, _ = fmt.Fprintf(out, "\nShare it with 'ankra pages share %s <subject>'; 'ankra pages sharing %s' shows who can open it.\n",
			siteName, siteName)
	}
	return nil
}

// pagesNamedClosing answers the sentence that asks before a site becomes
// named while no grant opens it to anyone, or "" when one does: one that has
// not ended and whose subject the organisation still has. A named
// site opens only to the people its grants name, so with none it opens to
// nobody. When the grants could not be read that is said too, and asked: it
// is not known that anyone can open the site. A platform or organisation
// without sharing asks nothing; the change itself is refused.
func pagesNamedClosing(ctx context.Context, siteName string) string {
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if client.IsPagesError(sharingError, client.PagesCodeSharingUnavailable) {
		return ""
	}
	if sharingError != nil {
		return fmt.Sprintf("Who site %s is shared with could not be read (%v). Set to named, it opens only to the people it is shared with, which may be nobody.",
			siteName, sharingError)
	}
	for _, grant := range sharing.Grants {
		if !grant.HasEnded && grant.SubjectState == client.PagesSubjectCurrent {
			return ""
		}
	}
	if len(sharing.Grants) > 0 {
		return fmt.Sprintf("Every grant of site %s has ended or names someone or something your organisation no longer has, so once it is named nobody can open it until you share it with 'ankra pages share %s <subject>'.",
			siteName, siteName)
	}
	return fmt.Sprintf("Site %s is shared with nobody, so once it is named nobody can open it until you share it with 'ankra pages share %s <subject>'.",
		siteName, siteName)
}

// pagesAccessOpening answers what a change opens to everyone that was not
// open to everyone before, as the sentence that asks for it, or "" when it
// opens nothing. A site whose audience could not be read counts as closed.
func pagesAccessOpening(siteName string, current *client.PagesSiteAccess, mode string,
	previewsOrganisationOnly *bool) string {
	wasPublic := current.Mode == client.PagesAccessPublic
	previewsWerePublic := wasPublic && !current.PreviewsOrganisationOnly
	willBePublic := mode == client.PagesAccessPublic
	previewsStayPrivate := current.PreviewsOrganisationOnly
	if previewsOrganisationOnly != nil {
		previewsStayPrivate = *previewsOrganisationOnly
	}
	previewsWillBePublic := willBePublic && !previewsStayPrivate
	switch {
	case willBePublic && !wasPublic && previewsWillBePublic:
		return fmt.Sprintf("Site %s and its previews will open to everyone: anyone with an address of it can read every file it serves, without signing in.", siteName)
	case willBePublic && !wasPublic:
		return fmt.Sprintf("Site %s will open to everyone: anyone with its address can read every file production serves, without signing in. Its previews stay organisation-only.", siteName)
	case previewsWillBePublic && !previewsWerePublic:
		return fmt.Sprintf("The previews of site %s will open to everyone: anyone with the address of one can read every file it serves, without signing in.", siteName)
	}
	return ""
}

func revealPagesPassword(cmd *cobra.Command, siteName string) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	credential, revealError := apiClient.RevealPagesSitePassword(ctx, siteName)
	if revealError != nil {
		return pagesError("reveal the password of site "+siteName, siteName, revealError)
	}
	if written, renderError := renderStructured(cmd, credential); written || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "User name: %s\nPassword:  %s\n", credential.Username, credential.Password)
	if credential.PasswordRotatedAt != "" {
		_, _ = fmt.Fprintf(out, "Set:       %s\n", credential.PasswordRotatedAt)
	}
	return nil
}

func pagesAccessUsername(access client.PagesSiteAccess) string {
	if access.Username != "" {
		return access.Username
	}
	return "ankra"
}

// pagesAccessDecidedBy says where a site's audience comes from.
func pagesAccessDecidedBy(decidedBy string) string {
	switch decidedBy {
	case client.PagesAccessDecidedBySite:
		return "the site's own setting"
	case client.PagesAccessDecidedByVersion:
		return "the _access file of the version production serves; the site has no setting of its own yet"
	case client.PagesAccessDecidedByDefault:
		return "the platform's default; the site has no setting of its own yet"
	case client.PagesAccessDecidedByUnknown:
		return "the _access file of the version production serves, which could not be read; the site has no setting of its own yet"
	case "":
		return "not reported"
	}
	return decidedBy
}

func renderPagesAccess(out io.Writer, siteName string, access *client.PagesSiteAccess) {
	mode := access.Mode
	if mode == "" {
		mode = "unknown"
	}
	_, _ = fmt.Fprintf(out, "Site:      %s\n", siteName)
	_, _ = fmt.Fprintf(out, "Access:    %s (%s)\n", mode, pages.DescribeAudience(access.Mode))
	_, _ = fmt.Fprintf(out, "Set by:    %s\n", pagesAccessDecidedBy(access.DecidedBy))
	previews := "follow the site"
	if access.PreviewsOrganisationOnly {
		previews = "organisation only"
	}
	_, _ = fmt.Fprintf(out, "Previews:  %s\n", previews)
	if networks := pagesOwnNetworks(access); len(networks) > 0 {
		_, _ = fmt.Fprintf(out, "Networks:  opens only from %s\n", strings.Join(networks, ", "))
	}
	if access.Mode == client.PagesAccessPassword {
		_, _ = fmt.Fprintf(out, "User name: %s\n", pagesAccessUsername(*access))
		if access.PasswordRotatedAt != "" {
			_, _ = fmt.Fprintf(out, "Password:  set %s; 'ankra pages access %s --reveal' prints it\n",
				access.PasswordRotatedAt, siteName)
		}
	}
	if access.DecidedBy != client.PagesAccessDecidedBySite {
		_, _ = fmt.Fprintf(out, "\nGive the site a setting of its own with 'ankra pages access %s public|organisation|password|named'.\n",
			siteName)
	}
}

// pagesAudienceSentence says who can open the alias a deploy just put live,
// and from which networks when the site lists its own, or "" when the
// platform did not say.
func pagesAudienceSentence(access *client.PagesSiteAccess, alias string) string {
	if access == nil {
		return ""
	}
	sentence := pagesAudience(access, alias)
	if networks := pagesOwnNetworks(access); len(networks) > 0 {
		sentence += fmt.Sprintf(" It opens only from %s.", strings.Join(networks, ", "))
	}
	return sentence
}

func pagesAudience(access *client.PagesSiteAccess, alias string) string {
	if access.Mode == "" {
		return "Who can open it is not known: the _access file of the version production serves could not be read."
	}
	if alias != client.PagesDefaultAlias && access.PreviewsOrganisationOnly && access.Mode != client.PagesAccessOrganisation {
		return fmt.Sprintf("Open to %s: the previews of this site stay organisation-only.",
			pages.DescribeAudience(client.PagesAccessOrganisation))
	}
	if access.Mode == client.PagesAccessPassword {
		return fmt.Sprintf("Open to %s (user name %s).", pages.DescribeAudience(access.Mode), pagesAccessUsername(*access))
	}
	return fmt.Sprintf("Open to %s.", pages.DescribeAudience(access.Mode))
}

func init() {
	registerStructuredOutputFlags(pagesAccessCmd)
	pagesAccessCmd.Flags().String("previews", "",
		"Who can open the site's previews: organisation (members only, whatever the mode) or site (the site's mode)")
	pagesAccessCmd.Flags().Bool("password-stdin", false, "Read the site's password from stdin (password mode)")
	pagesAccessCmd.Flags().Bool("rotate", false, "Have Ankra mint a new password (password mode)")
	pagesAccessCmd.Flags().Bool("reveal", false, "Print the site's password")
	pagesAccessCmd.Flags().Bool("yes", false, "Skip the question before opening the site or its previews to everyone, or setting it to named while it is shared with nobody")
	pagesCmd.AddCommand(pagesAccessCmd)
}
