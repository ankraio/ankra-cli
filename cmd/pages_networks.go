package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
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

A change shows the list before and after, says so when everyone or anyone with
the password can open the site, and asks. When somebody else changed the site
while the question was open, nothing is changed. --yes skips the question, and
a run with no terminal needs it. Visitors are held to the new list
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
	if validationError := pages.ValidateSiteName(siteName); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}
	entries := []string{}
	for _, argument := range args[1:] {
		for _, entry := range strings.Split(argument, ",") {
			if entry = strings.TrimSpace(entry); entry != "" {
				entries = append(entries, entry)
			}
		}
	}
	isClear, _ := cmd.Flags().GetBool("clear")
	if isClear && len(args) > 1 {
		return withExitCode(exitUsage, errors.New("--clear takes the whole list away: pass it or the networks, not both"))
	}
	if !isClear && len(args) > 1 && len(entries) == 0 {
		return withExitCode(exitUsage, fmt.Errorf(
			"name a network such as 203.0.113.0/24; to take the list away use 'ankra pages networks %s --clear'", siteName))
	}
	networks, parseError := parsePagesNetworks(entries)
	if parseError != nil {
		return withExitCode(exitUsage, parseError)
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
	isSameList := slices.Equal(pagesNetworksInOneForm(current), networks)
	if !isChange || isSameList {
		if written, renderError := renderStructured(cmd, site.Access); written || renderError != nil {
			return renderError
		}
		if isChange {
			_, _ = fmt.Fprintf(out, "Site %s opens from %s already; nothing was changed.\n", siteName, pagesNetworksWords(current))
			return nil
		}
		renderPagesNetworks(out, siteName, site.Access)
		return nil
	}
	if confirmError := confirmOrganisationChange(cmd, pagesNetworksConsequence(siteName, site.Access, networks)); confirmError != nil {
		return confirmError
	}
	if isConfirmed, _ := cmd.Flags().GetBool("yes"); !isConfirmed {
		if staleError := refuseStalePagesNetworks(cmd, siteName, site.Access); staleError != nil {
			return staleError
		}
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
	_, _ = fmt.Fprintln(out, "The list is saved. Visitors are held to it within seconds, and nothing is redeployed.")
	_, _ = fmt.Fprintln(out)
	renderPagesNetworks(out, siteName, access)
	return nil
}

// parsePagesNetworks reads the networks a person typed as the platform does,
// so the question shows the list as it is saved: an address on its own is a
// network of one, and a network named twice is kept once. Which lists a site
// may have stays the platform's to say.
func parsePagesNetworks(entries []string) ([]string, error) {
	networks := make([]string, 0, len(entries))
	for _, entry := range entries {
		network, parseError := netip.ParsePrefix(entry)
		if address, addressError := netip.ParseAddr(entry); addressError == nil && address.Zone() == "" {
			network, parseError = netip.PrefixFrom(address, address.BitLen()), nil
		}
		if parseError != nil {
			return nil, fmt.Errorf("%q is not a network such as 203.0.113.0/24", entry)
		}
		if network != network.Masked() {
			return nil, fmt.Errorf("%q has address bits set past its prefix length; the network is %s", entry, network.Masked())
		}
		if text := network.String(); !slices.Contains(networks, text) {
			networks = append(networks, text)
		}
	}
	return networks, nil
}

// pagesNetworksInOneForm is a list the platform answered, written the way
// parsePagesNetworks writes one; as it came when it holds something else.
func pagesNetworksInOneForm(networks []string) []string {
	if parsed, parseError := parsePagesNetworks(networks); parseError == nil {
		return parsed
	}
	return networks
}

// refuseStalePagesNetworks reads the site again after the question was
// answered. A change replaces the whole list, so one that somebody else made
// meanwhile would be lost, and the answer was to a question about another
// list, or about other people who can open the site.
func refuseStalePagesNetworks(cmd *cobra.Command, siteName string, asked *client.PagesSiteAccess) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	site, getError := apiClient.GetPagesSite(ctx, siteName)
	if getError != nil {
		return pagesError("read site "+siteName+" again before the change", siteName, getError)
	}
	if site.Access != nil && site.Access.AllowedNetworks != nil &&
		slices.Equal(*site.Access.AllowedNetworks, *asked.AllowedNetworks) {
		// An audience that was not known was asked about as open to everyone.
		if site.Access.Mode == asked.Mode || asked.Mode == "" {
			return nil
		}
		if site.Access.Mode == "" {
			return fmt.Errorf("who can open site %s could not be read again, so nothing was changed; run the command again", siteName)
		}
	}
	return fmt.Errorf("the networks of site %s, or who can open it, changed while the question was open, so nothing was changed; "+
		"see 'ankra pages networks %s' and run the command again", siteName, siteName)
}

// pagesNetworksConsequence is the sentence that asks before a site's own
// networks change: both lists, and what follows from the new one. A wider list
// opens a site further, so it is said when everyone, or anyone with a
// password, can open it from there; so is that who can open it is not known.
func pagesNetworksConsequence(siteName string, access *client.PagesSiteAccess, networks []string) string {
	change := fmt.Sprintf("Site %s opens from %s now, and would open from %s.", siteName,
		pagesNetworksWords(*access.AllowedNetworks), pagesNetworksWords(networks))
	if len(networks) > 0 {
		change += " Everyone outside these networks is refused, at every address of the site and before any sign-in or password."
	}
	if access.Mode == client.PagesAccessPublic || access.Mode == client.PagesAccessPassword {
		if len(networks) > 0 {
			return fmt.Sprintf("%s From inside them it is open to %s.", change, pages.DescribeAudience(access.Mode))
		}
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
	if access.AllowedNetworks == nil {
		_, _ = fmt.Fprintln(out, "Opens from:  not known, Ankra did not answer the list")
	} else {
		_, _ = fmt.Fprintf(out, "Opens from:  %s\n", pagesNetworksWords(networks))
	}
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
