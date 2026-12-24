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

// pagesNetworksAnywhere is an empty list in words: what the organisation's
// networks rule allows is not the site's own to say.
const pagesNetworksAnywhere = "anywhere your organisation's Pages rules allow"

var pagesNetworksCmd = &cobra.Command{
	Use:   "networks <site> [<network>...]",
	Short: "Show or set the networks a site opens from",
	Long: `Show the networks a site opens from, or set them.

A site with networks of its own refuses everyone outside them, at every
address of the site and before any sign-in or password. Who may open it is
a separate setting: see 'ankra pages access'.

The organisation's Pages rules can list networks too ('ankra pages rules').
A visitor has to be on both lists, so a site's own list only narrows. A list
that shares no address with the organisation's is refused, because nobody
could open the site.

With no network the command prints the list and changes nothing. With
networks it replaces the whole list: name every network the site should open
from, separated by spaces or commas. An address on its own is taken as a
network of one. --clear takes the list away, and the site then opens from
anywhere the organisation's rules allow.

A change shows the list before and after and asks; --yes skips the question,
and a run with no terminal needs it. Visitors are held to the new list
within seconds, and nothing is redeployed. 'ankra pages sharing <site>'
lists who changed it.

Setting the list needs the permission to deploy the site.`,
	Example: `  ankra pages networks intranet
  ankra pages networks intranet 203.0.113.0/24 198.51.100.7
  ankra pages networks intranet 203.0.113.0/24,2001:db8::/32 --yes
  ankra pages networks intranet --clear`,
	Args: cobra.MinimumNArgs(1),
	RunE: runPagesNetworks,
}

func runPagesNetworks(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	networks := []string{}
	for _, argument := range args[1:] {
		for _, entry := range strings.Split(argument, ",") {
			if entry = strings.TrimSpace(entry); entry != "" {
				networks = append(networks, entry)
			}
		}
	}
	isClear, _ := cmd.Flags().GetBool("clear")
	if isClear && len(args) > 1 {
		return withExitCode(exitUsage, errors.New("--clear takes the whole list away: pass it or the networks, not both"))
	}
	if !isClear && len(args) > 1 && len(networks) == 0 {
		return withExitCode(exitUsage, fmt.Errorf(
			"name a network such as 203.0.113.0/24; to take the list away use 'ankra pages networks %s --clear'", siteName))
	}
	isChange := isClear || len(networks) > 0
	action := "show the networks of site " + siteName
	if isChange {
		action = "set the networks of site " + siteName
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	site, getError := apiClient.GetPagesSite(ctx, siteName)
	if getError != nil {
		return pagesError(action, siteName, getError)
	}
	// A platform from before a site's own networks leaves the list out: it
	// holds the site to none, and has no route to set one.
	if site.Access == nil || site.Access.AllowedNetworks == nil {
		return pagesError(action, siteName, &client.PagesError{Code: client.PagesCodeNetworksNotAvailable})
	}
	current := *site.Access.AllowedNetworks
	out := cmd.OutOrStdout()
	if !isChange {
		if written, renderError := renderStructured(cmd, site.Access); written || renderError != nil {
			return renderError
		}
		renderPagesNetworks(out, siteName, site.Access)
		return nil
	}
	if confirmError := confirmOrganisationChange(cmd, pagesNetworksConsequence(siteName, site.Access, networks)); confirmError != nil {
		return confirmError
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	access, setError := apiClient.SetPagesSiteNetworks(writeContext, siteName, networks)
	if setError != nil {
		return pagesError(action, siteName, setError)
	}
	if written, renderError := renderStructured(cmd, access); written || renderError != nil {
		return renderError
	}
	if access.AllowedNetworks != nil && slices.Equal(*access.AllowedNetworks, current) {
		_, _ = fmt.Fprintf(out, "Site %s opens from %s, as it did before.\n", siteName, pagesNetworksWords(current))
		return nil
	}
	_, _ = fmt.Fprintln(out, "The list is saved. Visitors are held to it within seconds, and nothing is redeployed.")
	_, _ = fmt.Fprintln(out)
	renderPagesNetworks(out, siteName, access)
	return nil
}

// pagesNetworksConsequence is the sentence that asks before a site's own
// networks change: both lists, and what follows from the new one. Clearing
// the list of a site that is open to everyone, or behind a password, opens it
// to the internet, which is said; so is that who can open it is not known.
func pagesNetworksConsequence(siteName string, access *client.PagesSiteAccess, networks []string) string {
	change := fmt.Sprintf("Site %s opens from %s now, and would open from %s.", siteName,
		pagesNetworksWords(*access.AllowedNetworks), pagesNetworksWords(networks))
	if len(networks) > 0 {
		return change + " Everyone outside these networks is refused, at every address of the site and before any sign-in or password."
	}
	if access.Mode == client.PagesAccessPublic || access.Mode == client.PagesAccessPassword {
		return fmt.Sprintf("%s It is open to %s.", change, pages.DescribeAudience(access.Mode))
	}
	if access.Mode == "" {
		return change + " Who can open it could not be read, so it may be open to everyone."
	}
	return change
}

func pagesNetworksWords(networks []string) string {
	if len(networks) == 0 {
		return pagesNetworksAnywhere
	}
	return strings.Join(networks, ", ")
}

// pagesOwnNetworks is the site's own list; empty when it has none, or when
// the platform holds no site to networks of its own yet.
func pagesOwnNetworks(access *client.PagesSiteAccess) []string {
	if access.AllowedNetworks == nil {
		return nil
	}
	return *access.AllowedNetworks
}

// pagesOwnNetworksSentence says which networks the site opens from, to follow
// a sentence on who can open it, or "" when it has no list of its own.
func pagesOwnNetworksSentence(access *client.PagesSiteAccess) string {
	networks := pagesOwnNetworks(access)
	if len(networks) == 0 {
		return ""
	}
	return fmt.Sprintf(" It opens only from %s.", strings.Join(networks, ", "))
}

// renderPagesOwnNetworks is the line of the same, among the lines on a site's
// access.
func renderPagesOwnNetworks(out io.Writer, access *client.PagesSiteAccess) {
	if networks := pagesOwnNetworks(access); len(networks) > 0 {
		_, _ = fmt.Fprintf(out, "Networks:  opens only from %s\n", strings.Join(networks, ", "))
	}
}

func renderPagesNetworks(out io.Writer, siteName string, access *client.PagesSiteAccess) {
	networks := pagesOwnNetworks(access)
	_, _ = fmt.Fprintf(out, "Site:        %s\n", siteName)
	_, _ = fmt.Fprintf(out, "Opens from:  %s\n", pagesNetworksWords(networks))
	_, _ = fmt.Fprintf(out, "Who:         %s\n", pages.DescribeAudience(access.Mode))
	if len(networks) > 0 {
		_, _ = fmt.Fprintln(out, "\nThe organisation's Pages rules may list networks too; a visitor has to be on both lists ('ankra pages rules').")
	}
}

func init() {
	registerStructuredOutputFlags(pagesNetworksCmd)
	pagesNetworksCmd.Flags().Bool("clear", false, "Take the site's own list away")
	pagesNetworksCmd.Flags().Bool("yes", false, "Skip the question before the list changes")
	pagesCmd.AddCommand(pagesNetworksCmd)
}
