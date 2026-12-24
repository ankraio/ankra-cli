package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/dustin/go-humanize"
	"github.com/spf13/cobra"
)

// pagesReadTimeout bounds a page read: a Pages file may be 25 MiB.
const pagesReadTimeout = 5 * time.Minute

// pagesEdgeHTTPClient is the client a read straight from the Pages edge
// uses: nil, a plain one that never carries the Ankra token. Tests set it to
// trust their own edge's certificate.
var pagesEdgeHTTPClient *http.Client

var pagesReadCmd = &cobra.Command{
	Use:   "read <url>",
	Short: "Print the file a Pages address serves, as you would open it in your browser",
	Long: `Print the file a Pages address serves: a site's page, an alias's preview or a
deployment's own address. It reads the page through Ankra with your own
credentials, so it opens exactly what your browser opens: a public page, and a
page open to your organisation's members when Ankra sign-in lets you in. An
agent you run reads organisation-only pages this way without a browser.

The file is written as it is stored, to stdout or to --file. Clean URLs, the
site's own _redirects within the site, and a single-page app's index.html are
followed as the site's visitors get them. When the site has no page at the
address, its own 404 page is written and the command exits 3.

A password-protected site asks for its password, which this reads from stdin
with --password-stdin, or asks for in a terminal. A public page of another
organisation is read as anyone on the internet reads it. The project you
switched to does not narrow the read, since the address names its site; an
explicit --project does.`,
	Example: `  ankra pages read https://handbook.ankra.page/guide
  ankra pages read https://review--handbook.ankra.page/ --file review.html
  printf '%s' "$SITE_PASSWORD" | ankra pages read https://launch.ankra.page/ --password-stdin`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		pageURL := strings.TrimSpace(args[0])
		if pageURL == "" {
			return withExitCode(exitUsage, errors.New("give the address of the page to read, such as https://handbook.ankra.page/guide"))
		}
		if !strings.Contains(pageURL, "://") {
			pageURL = "https://" + pageURL
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), pagesReadTimeout)
		defer cancel()
		page, readError := readPagesPage(ctx, cmd, pageURL)
		if readError != nil {
			return readError
		}
		return writePagesPage(cmd, page)
	},
}

// readPagesPage reads the page through Ankra, and from the edge where Ankra
// sends the reader there: a password site, and a site of no organisation the
// command runs in.
func readPagesPage(ctx context.Context, cmd *cobra.Command, pageURL string) (*client.PagesPage, error) {
	page, readError := apiClient.ReadPagesPage(ctx, pageURL)
	if readError == nil {
		return page, nil
	}
	refusal, isPagesRefusal := client.AsPagesError(readError)
	if !isPagesRefusal {
		return nil, fmt.Errorf("read page: %w", readError)
	}
	switch refusal.Code {
	case client.PagesCodePagePasswordProtected:
		return readPasswordPage(ctx, cmd, pageURL)
	case client.PagesCodeSiteNotFound, client.PagesCodeDeploymentNotFound:
		return readOtherOrganisationPage(ctx, cmd, pageURL)
	case client.PagesCodePageNotFound:
		return nil, withExitCode(exitNotFound, fmt.Errorf("read page: the site has no page at %s", pageURL))
	case client.PagesCodePageAccessRefused, client.PagesCodePageNetworksRestricted:
		return nil, withExitCode(exitForbidden, fmt.Errorf("read page: %s", refusal.Message))
	case client.PagesCodePageAddressInvalid:
		return nil, withExitCode(exitUsage, fmt.Errorf("read page: %s", refusal.Message))
	case client.PagesCodePageRedirectsElsewhere, client.PagesCodePageRedirectLoop,
		client.PagesCodePageAccessUndecided:
		return nil, fmt.Errorf("read page: %s", refusal.Message)
	case client.PagesCodeNotAvailable:
		return nil, errors.New("read page: this Ankra platform cannot read pages yet")
	case client.PagesCodeAliasNotFound:
		return nil, withExitCode(exitNotFound, fmt.Errorf("read page: the site has no such alias as %s names", pageURL))
	case client.PagesCodeSiteTakenDown:
		return nil, withExitCode(exitForbidden, fmt.Errorf("read page: the site was taken down by Ankra: %s", refusal.Message))
	}
	return nil, pagesError("read page", "", readError)
}

// readPasswordPage reads a password site from the edge with its password.
func readPasswordPage(ctx context.Context, cmd *cobra.Command, pageURL string) (*client.PagesPage, error) {
	if address, parseError := url.Parse(pageURL); parseError != nil || address.Scheme != "https" {
		return nil, withExitCode(exitUsage, fmt.Errorf("read page: %s is not an https address, and a site's "+
			"password is sent only over https", pageURL))
	}
	password, passwordError := readSecretFromStdinOrPrompt(cmd, "password-stdin", "site's password")
	if passwordError != nil {
		return nil, passwordError
	}
	page, fetchError := client.FetchPagesPageFromEdge(ctx, pagesEdgeHTTPClient, pageURL, password)
	if errors.Is(fetchError, client.ErrPagesEdgeRefused) {
		return nil, withExitCode(exitForbidden, errors.New("read page: the site did not take that password"))
	}
	if errors.Is(fetchError, client.ErrPagesPasswordNeedsHTTPS) {
		return nil, withExitCode(exitUsage, fmt.Errorf("read page: %s is not an https address, and a site's "+
			"password is sent only over https", pageURL))
	}
	if fetchError != nil {
		return nil, fmt.Errorf("read page: %w", fetchError)
	}
	return page, nil
}

// readOtherOrganisationPage reads an address that names no site the
// command can see, as anyone on the internet reads it: a public page of
// another organisation opens, and anything else is not found here.
func readOtherOrganisationPage(ctx context.Context, cmd *cobra.Command, pageURL string) (*client.PagesPage, error) {
	page, fetchError := client.FetchPagesPageFromEdge(ctx, pagesEdgeHTTPClient, pageURL, "")
	if fetchError != nil && !errors.Is(fetchError, client.ErrPagesEdgeRefused) {
		// A transport failure or an unexpected edge answer says nothing
		// about whether the page is public, so it is not reported as private.
		return nil, fmt.Errorf("read page: could not read %s from the Pages edge: %w", pageURL, fetchError)
	}
	if fetchError != nil {
		return nil, withExitCode(exitNotFound, fmt.Errorf("read page: no site of the organisation this runs in "+
			"answers %s, and it is not public (it asks for a sign-in or a password). If it belongs to another organisation you are a member of, run "+
			"the command there with --org, and with --project when the site is in a project you are held to", pageURL))
	}
	// Only a page the edge served says the address is public: a 404 page is
	// written and exits 3 with its own message (writePagesPage).
	if page.Status == http.StatusOK {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s is not a site of the organisation this runs in; it is public, "+
			"so it was read as anyone on the internet reads it.\n", pageURL)
	}
	return page, nil
}

// writePagesPage writes the page to stdout or --file. The site's own 404
// page is written and exits 3, so a script cannot read it as the page.
func writePagesPage(cmd *cobra.Command, page *client.PagesPage) error {
	filePath, _ := cmd.Flags().GetString("file")
	if filePath == "" {
		if _, writeError := cmd.OutOrStdout().Write(page.Content); writeError != nil {
			return fmt.Errorf("write page: %w", writeError)
		}
	} else {
		if writeError := os.WriteFile(filePath, page.Content, 0o600); writeError != nil {
			return fmt.Errorf("write page: %w", writeError)
		}
		described := page.URL
		if page.FilePath != "" {
			described = page.FilePath + " of " + page.URL
		}
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Wrote %s (%s, %s) to %s.\n", described, page.ContentType,
			humanize.IBytes(uint64(len(page.Content))), filePath)
	}
	if page.Status == 404 {
		return withExitCode(exitNotFound, fmt.Errorf("read page: the site has no page at %s; what was written "+
			"is its own 404 page", page.URL))
	}
	return nil
}

func init() {
	pagesReadCmd.Flags().StringP("file", "f", "", "Write the page to this file instead of stdout")
	pagesReadCmd.Flags().Bool("password-stdin", false, "Read a password-protected site's password from stdin")
	setIgnoresLocalProject(pagesReadCmd)
	pagesCmd.AddCommand(pagesReadCmd)
}
