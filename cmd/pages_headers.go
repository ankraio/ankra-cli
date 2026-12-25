package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/spf13/cobra"
)

// The two values of --search-engines and --frames.
const (
	pagesHeadersAllow = "allow"
	pagesHeadersBlock = "block"
)

var pagesHeadersCmd = &cobra.Command{
	Use:   "headers <site>",
	Short: "Show or set what browsers and search engines are told of a site",
	Long: `Show what browsers and search engines are told of a site, or set it.

--search-engines block asks search engines not to list the site; allow lets
them, unless something else keeps the site out. A site that asks for a sign-in
or a password, or that opens only from some networks, is not listed, and the
command names every reason. Only the site's own address can be listed, never a
preview or the address of a single version. Neither value changes who can open
the site: see 'ankra pages access'.

--frames allow lets any other site show this one in a frame, which a page
embedded in another site needs. block, the default, lets no other site.

The live version's _headers file can set the same headers: for frames the file
wins on the paths it names, for search engines the stricter of the two holds.
The command prints what the file sets.

With no flag the command shows the settings and changes nothing. A flag left
out keeps its setting. The command asks before it lets search engines or other
sites in; --yes skips the question, and a run with no terminal needs it. A
change holds within seconds, and nothing is redeployed. A search engine that
already lists the site drops it on its next visit.

Changing a setting needs the permission to deploy the site.`,
	Example: `  ankra pages headers handbook
  ankra pages headers handbook --search-engines block
  ankra pages headers widget --frames allow --yes`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesHeaders,
}

func runPagesHeaders(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	if validationError := pages.ValidateSiteName(siteName); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}
	isIndexingAllowed, indexingError := pagesHeadersFlag(cmd, "search-engines")
	isFramingAllowed, framingError := pagesHeadersFlag(cmd, "frames")
	if flagError := errors.Join(indexingError, framingError); flagError != nil {
		return withExitCode(exitUsage, flagError)
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	current, getError := apiClient.GetPagesSiteHeaders(ctx, siteName)
	if getError != nil {
		return pagesError("show what browsers and search engines are told of site "+siteName, siteName, getError)
	}
	out := cmd.OutOrStdout()
	request := client.PagesSiteHeadersRequest{}
	if isIndexingAllowed != nil && *isIndexingAllowed != current.IsIndexingAllowed {
		request.IsIndexingAllowed = isIndexingAllowed
	}
	if isFramingAllowed != nil && *isFramingAllowed != current.IsFramingAllowed {
		request.IsFramingAllowed = isFramingAllowed
	}
	if request.IsIndexingAllowed == nil && request.IsFramingAllowed == nil {
		if written, renderError := renderStructured(cmd, current); written || renderError != nil {
			return renderError
		}
		if isIndexingAllowed != nil || isFramingAllowed != nil {
			_, _ = fmt.Fprintf(out, "Site %s has these settings already; nothing was changed.\n\n", siteName)
		}
		renderPagesHeaders(out, siteName, current)
		return nil
	}
	if consequence := pagesHeadersOpening(siteName, current, request); consequence != "" {
		if confirmError := confirmOrganisationChange(cmd, consequence); confirmError != nil {
			return confirmError
		}
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	headers, setError := apiClient.SetPagesSiteHeaders(writeContext, siteName, request)
	if setError != nil {
		return pagesError("change what browsers and search engines are told of site "+siteName, siteName, setError)
	}
	if written, renderError := renderStructured(cmd, headers); written || renderError != nil {
		return renderError
	}
	_, _ = fmt.Fprintln(out, "Saved. The change holds within seconds, and nothing is redeployed.")
	_, _ = fmt.Fprintln(out)
	renderPagesHeaders(out, siteName, headers)
	return nil
}

// pagesHeadersFlag reads --search-engines or --frames: nil when it was not
// passed, so the site keeps the setting.
func pagesHeadersFlag(cmd *cobra.Command, name string) (*bool, error) {
	if !cmd.Flags().Changed(name) {
		return nil, nil
	}
	value, _ := cmd.Flags().GetString(name)
	isAllowed := value == pagesHeadersAllow
	if !isAllowed && value != pagesHeadersBlock {
		return nil, fmt.Errorf("--%s takes %s or %s, not %q", name, pagesHeadersAllow, pagesHeadersBlock, value)
	}
	return &isAllowed, nil
}

// pagesHeadersOpening is the sentence that asks before a change lets search
// engines or other sites in, or "" when it lets in neither. It names what
// still keeps search engines out after the change.
func pagesHeadersOpening(siteName string, current *client.PagesSiteHeaders, request client.PagesSiteHeadersRequest) string {
	var openings []string
	if request.IsIndexingAllowed != nil && *request.IsIndexingAllowed {
		opening := fmt.Sprintf(
			"Search engines may then list site %s, and one that does keeps it for a while after you change this back.", siteName)
		if remaining := pagesOtherIndexingBlocks(current); len(remaining) > 0 {
			opening = fmt.Sprintf("Site %s then lets search engines list it as soon as nothing else keeps them out; now %s.",
				siteName, strings.Join(remaining, " and "))
		}
		openings = append(openings, opening)
	}
	if request.IsFramingAllowed != nil && *request.IsFramingAllowed {
		openings = append(openings, fmt.Sprintf("Any other site may then show site %s in a frame on a page of its own.", siteName))
	}
	return strings.Join(openings, " ")
}

// pagesIndexingBlocks says what keeps a site out of search results beside its
// own setting, by PagesSiteHeaders.IndexingBlockedBy.
var pagesIndexingBlocks = map[string]string{
	client.PagesIndexingBlockedByAccess:        "it is not open to everyone",
	client.PagesIndexingBlockedByAccessUnknown: "who can open it could not be read",
	client.PagesIndexingBlockedByNetworks:      "it opens only from some networks",
	client.PagesIndexingBlockedByOrganisation:  "your organisation has no payment method on file",
	client.PagesIndexingBlockedByTakedown:      "it is taken down",
}

// pagesOtherIndexingBlocks says what keeps the site out of search results
// beside its own setting. A reason this version does not know is named as the
// platform wrote it.
func pagesOtherIndexingBlocks(headers *client.PagesSiteHeaders) []string {
	var reasons []string
	for _, reason := range headers.IndexingBlockedBy {
		if reason == client.PagesIndexingBlockedBySite {
			continue
		}
		words, isKnown := pagesIndexingBlocks[reason]
		if !isKnown {
			words = pagesTerminalText(reason)
		}
		reasons = append(reasons, words)
	}
	return reasons
}

func renderPagesHeaders(out io.Writer, siteName string, headers *client.PagesSiteHeaders) {
	searchEngines := "may list it"
	reasons := pagesOtherIndexingBlocks(headers)
	switch {
	case !headers.IsIndexingAllowed || slices.Contains(headers.IndexingBlockedBy, client.PagesIndexingBlockedBySite):
		searchEngines = "do not list it: " + strings.Join(append([]string{"the site's setting asks them not to"}, reasons...), "; ")
	case len(reasons) > 0:
		searchEngines = "do not list it: " + strings.Join(reasons, "; ") + " (the site's own setting lets them)"
	}
	frames := "no other site may show it in a frame"
	if headers.IsFramingAllowed {
		frames = "any other site may show it in a frame"
	}
	_, _ = fmt.Fprintf(out, "Site:            %s\n", siteName)
	_, _ = fmt.Fprintf(out, "Search engines:  %s\n", searchEngines)
	_, _ = fmt.Fprintf(out, "Frames:          %s\n", frames)
	switch {
	case headers.LiveVersion.State == client.PagesLiveHeadersNone:
		_, _ = fmt.Fprintln(out, "Live version:    none yet")
	case headers.LiveVersion.State != client.PagesLiveHeadersRead:
		_, _ = fmt.Fprintln(out, "Live version:    its _headers file could not be read, so it may set these headers itself")
	case len(headers.LiveVersion.Headers) == 0:
		_, _ = fmt.Fprintln(out, "Live version:    sets none of these headers itself")
	default:
		_, _ = fmt.Fprintln(out, "Live version:    its _headers file sets, on the paths it names:")
		for _, header := range headers.LiveVersion.Headers {
			line := header.Name + ": " + header.Value
			if header.IsRemoved {
				line = header.Name + " removed"
			}
			_, _ = fmt.Fprintf(out, "  %s  %s\n", pagesTerminalText(header.Path), pagesTerminalText(line))
		}
	}
}

func init() {
	registerStructuredOutputFlags(pagesHeadersCmd)
	pagesHeadersCmd.Flags().String("search-engines", "", "Whether search engines may list the site: allow or block")
	pagesHeadersCmd.Flags().String("frames", "", "Whether other sites may show the site in a frame: allow or block")
	pagesHeadersCmd.Flags().Bool("yes", false, "Skip the question before search engines or other sites are let in")
	pagesCmd.AddCommand(pagesHeadersCmd)
}
