package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var pagesDomainsCmd = &cobra.Command{
	Use:   "domains",
	Short: "List, add, verify and remove a site's custom domains",
	Long: `Serve a site at hostnames your organisation controls, beside its own
address under the Pages domain.

  ankra pages domains add handbook www.example.com
  ankra pages domains verify handbook www.example.com
  ankra pages domains list handbook
  ankra pages domains remove handbook www.example.com

Adding a hostname claims it for the site and prints two DNS records to create
at your DNS provider: a TXT record at _ankra-pages.<hostname> that proves your
organisation controls it, and a CNAME that sends it to the site (an ALIAS for
an apex domain such as example.com, which cannot carry a CNAME). The hostname
serves nothing until 'ankra pages domains verify' finds both records. Ankra
never checks a waiting hostname by itself: only verify does, so run it once
the records are in place. A verified hostname serves the site's production
alias over HTTPS.

Internationalised hostnames are sent in their xn-- form, written as browsers
write them (UTS #46: İstanbul.com is xn--istanbul-o0e.com, ｗｗｗ.example.com
is www.example.com); a name a browser would not look up is refused. verify and
remove take a plain-ASCII name exactly as the site holds it.`,
}

var pagesDomainsListCmd = &cobra.Command{
	Use:   "list <site>",
	Short: "List a site's custom domains and whether each one is verified",
	Long: `List a site's custom domains: each one's status (pending until verify finds
its records, verified once it serves the site), when it was added and
verified, and what the last check found for a pending one.`,
	Example: `  ankra pages domains list handbook
  ankra pages domains list handbook -o json`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesDomainsList,
}

var pagesDomainsAddCmd = &cobra.Command{
	Use:   "add <site> <hostname>",
	Short: "Claim a hostname for a site and print the DNS records that verify it",
	Long: `Claim a hostname for a site and print the DNS records to create for it, value
by value, ready to paste at your DNS provider:

  TXT    _ankra-pages.<hostname>   proves your organisation controls it
  CNAME  <hostname>                sends it to <site>.<pages domain>
         (ALIAS for an apex domain such as example.com)

The hostname is pending and serves nothing until 'ankra pages domains verify'
finds both records. Ankra never checks it by itself.

A site holds at most 10 hostnames and an organisation 50, verified or not.`,
	Example: `  ankra pages domains add handbook www.example.com
  ankra pages domains add handbook example.com
  ankra pages domains add handbook www.example.com -o json`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesDomainsAdd,
}

var pagesDomainsVerifyCmd = &cobra.Command{
	Use:   "verify <site> <hostname>",
	Short: "Look up a hostname's DNS records and attach it to the site when both are there",
	Long: `Look up the hostname's ownership TXT record and its routing record now and,
when both are there, attach it: the hostname is verified and serves the
site's production alias over HTTPS.

When a record is missing the hostname stays pending, the command prints what
the check found and the records to create, and exits 9: nothing failed, the
hostname waits for its DNS records. DNS changes can take a few minutes to
appear; run verify again once they have. Ankra never checks by itself.
Verifying a hostname that is already verified prints it as it is.`,
	Example: `  ankra pages domains verify handbook www.example.com
  ankra pages domains verify handbook www.example.com -o json`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesDomainsVerify,
}

var pagesDomainsRemoveCmd = &cobra.Command{
	Use:   "remove <site> <hostname>",
	Short: "Remove a custom domain from a site",
	Long: `Remove a hostname from a site. A verified hostname stops serving the site at
once; a pending one is only unclaimed. Your DNS records stay as they are, so
delete them at your DNS provider too.

The command asks first; --yes skips the question, and a run with no terminal
needs it.`,
	Example: `  ankra pages domains remove handbook www.example.com
  ankra pages domains remove handbook www.example.com --yes`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesDomainsRemove,
}

func runPagesDomainsList(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	list, listError := apiClient.ListPagesCustomDomains(ctx, siteName)
	if listError != nil {
		return pagesError("list the custom domains of site "+siteName, siteName, listError)
	}
	if written, renderError := renderStructured(cmd, list); written || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	isOff := list.Enabled != nil && !*list.Enabled
	if len(list.Items) == 0 {
		if isOff {
			_, _ = fmt.Fprintln(out, "Custom domains are not available on this platform yet.")
			return nil
		}
		_, _ = fmt.Fprintf(out, "Site %s has no custom domains. Add one with 'ankra pages domains add %s <hostname>'.\n",
			siteName, siteName)
		return nil
	}
	renderPagesDomains(out, list.Items)
	for _, domain := range list.Items {
		if domain.Status != client.PagesCustomDomainVerified && domain.LastCheckMessage != "" {
			_, _ = fmt.Fprintf(out, "\n%s, checked %s: %s\n", domain.Hostname, domain.LastCheckedAt, domain.LastCheckMessage)
		}
	}
	if isOff {
		_, _ = fmt.Fprintln(out, "\nCustom domains are not available on this platform yet: these can be listed and removed, not verified.")
	}
	return nil
}

func runPagesDomainsAdd(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	hostname, hostnameError := pagesDomainHostname(cmd, args[1], pages.ASCIIHostname)
	if hostnameError != nil {
		return hostnameError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	domain, addError := apiClient.AddPagesCustomDomain(ctx, siteName, hostname)
	if addError != nil {
		return pagesError("add "+hostname+" to site "+siteName, siteName, addError)
	}
	if written, renderError := renderStructured(cmd, domain); written || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Added %s to site %s. It serves nothing until its DNS records are found.\n\n",
		domain.Hostname, siteName)
	renderPagesDomainRecords(out, siteName, domain)
	return nil
}

func runPagesDomainsVerify(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	hostname, hostnameError := pagesDomainHostname(cmd, args[1], pages.ClaimedHostname)
	if hostnameError != nil {
		return hostnameError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	domain, verifyError := apiClient.VerifyPagesCustomDomain(ctx, siteName, hostname)
	if verifyError == nil {
		if written, renderError := renderStructured(cmd, domain); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s is verified: it serves site %s at %s\n", domain.Hostname, siteName,
			domain.URL)
		return nil
	}
	refusal, isRefusal := client.AsPagesError(verifyError)
	if !isRefusal || refusal.Code != client.PagesCodeDomainNotVerified {
		return pagesError("verify "+hostname+" of site "+siteName, siteName, verifyError)
	}
	waiting := withExitCode(exitWaiting, fmt.Errorf(
		"%s is pending: it waits for its DNS records; run 'ankra pages domains verify %s %s' again once they are in place",
		hostname, siteName, hostname))
	if written, renderError := renderStructured(cmd, pagesRefusalDocument{RawDocument: client.NewRawDocument(refusal.Document),
		Code: refusal.Code, Message: refusal.Message, Missing: refusal.Missing}); written || renderError != nil {
		if renderError != nil {
			return renderError
		}
		return waiting
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s is pending: the check did not find every record it needs.\n", hostname)
	for _, missing := range refusal.Missing {
		_, _ = fmt.Fprintf(out, "  - %s\n", missing)
	}
	if len(refusal.Missing) == 0 && refusal.Message != "" {
		_, _ = fmt.Fprintf(out, "  - %s\n", refusal.Message)
	}
	_, _ = fmt.Fprintln(out)
	renderPendingPagesDomainRecords(cmd, siteName, hostname)
	_, _ = fmt.Fprintln(out, "DNS changes can take a few minutes to appear. Ankra does not check again by itself.")
	return waiting
}

// renderPendingPagesDomainRecords reads the hostname's records again, on a
// deadline of its own so a slow verification cannot use it up, and prints
// them. A read that fails says so on stderr and where to find them.
func renderPendingPagesDomainRecords(cmd *cobra.Command, siteName string, hostname string) {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	list, listError := apiClient.ListPagesCustomDomains(ctx, siteName)
	if listError != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "The records to create could not be read again (%v); 'ankra pages domains list %s -o yaml' shows them.\n",
			listError, siteName)
		return
	}
	for _, listed := range list.Items {
		if listed.Hostname == hostname {
			renderPagesDomainRecords(cmd.OutOrStdout(), siteName, &listed)
		}
	}
}

func runPagesDomainsRemove(cmd *cobra.Command, args []string) error {
	siteName := args[0]
	hostname, hostnameError := pagesDomainHostname(cmd, args[1], pages.ClaimedHostname)
	if hostnameError != nil {
		return hostnameError
	}
	if confirmError := confirmOrganisationChange(cmd, fmt.Sprintf(
		"%s will be removed from site %s; if it is verified, it stops serving the site at once.", hostname, siteName)); confirmError != nil {
		return confirmError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	if removeError := apiClient.RemovePagesCustomDomain(ctx, siteName, hostname); removeError != nil {
		return pagesError("remove "+hostname+" from site "+siteName, siteName, removeError)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(),
		"Removed %s from site %s. Delete its DNS records at your DNS provider too.\n", hostname, siteName)
	return nil
}

// pagesRefusalDocument is a refusal printed as structured output: the
// platform's problem document when it answered one.
type pagesRefusalDocument struct {
	client.RawDocument `json:"-" yaml:"-"`
	Code               string   `json:"code" yaml:"code"`
	Message            string   `json:"message" yaml:"message"`
	Missing            []string `json:"missing,omitempty" yaml:"missing,omitempty"`
}

// pagesDomainHostname answers the hostname argument as the platform takes it,
// and says on stderr when a name that was not plain ASCII was sent as
// another, such as its xn-- form or fullwidth letters folded to ASCII.
//
// add maps with pages.ASCIIHostname; verify and remove with
// pages.ClaimedHostname, which passes a plain-ASCII name through so a domain
// an earlier CLI claimed can still be verified and removed.
func pagesDomainHostname(cmd *cobra.Command, argument string, mapping func(string) (string, error)) (string, error) {
	hostname, convertError := mapping(argument)
	if convertError != nil {
		return "", withExitCode(exitUsage, convertError)
	}
	if hostname == "" {
		return "", withExitCode(exitUsage, errors.New("the hostname is empty: name a full domain name such as www.example.com"))
	}
	if !isASCIIText(argument) {
		// An xn-- label the argument did not already carry was encoded here;
		// otherwise the name was only folded (fullwidth letters, case).
		if strings.Count(hostname, "xn--") > strings.Count(strings.ToLower(argument), "xn--") {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Sending %s as %s, its xn-- form.\n", argument, hostname)
		} else {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Sending %s as %s.\n", argument, hostname)
		}
	}
	return hostname, nil
}

func isASCIIText(text string) bool {
	for _, character := range text {
		if character > 0x7f {
			return false
		}
	}
	return true
}

func renderPagesDomains(out io.Writer, domains []client.PagesCustomDomain) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"HOSTNAME", "STATUS", "ADDED", "VERIFIED", "LAST CHECKED"})
	for _, domain := range domains {
		writer.AppendRow(table.Row{domain.Hostname, domain.Status, domain.CreatedAt, pagesDashIfEmpty(domain.VerifiedAt),
			pagesDashIfEmpty(domain.LastCheckedAt)})
	}
	writer.Render()
}

func pagesDashIfEmpty(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

// pagesDomainRecordPurpose says what a record does, for a person creating it.
func pagesDomainRecordPurpose(record client.PagesCustomDomainRecord) string {
	switch record.Purpose {
	case client.PagesDomainRecordOwnership:
		return "proves your organisation controls the hostname"
	case client.PagesDomainRecordRouting:
		return "sends the hostname to the site"
	}
	return record.Purpose
}

// renderPagesDomainRecords prints the records a hostname needs, each value on
// a line of its own so it can be copied whole, and what to run next.
func renderPagesDomainRecords(out io.Writer, siteName string, domain *client.PagesCustomDomain) {
	if domain.Status == client.PagesCustomDomainVerified {
		return
	}
	_, _ = fmt.Fprintln(out, "Create these DNS records at your DNS provider:")
	for index, record := range domain.DNSRecords {
		_, _ = fmt.Fprintf(out, "\n%d. %s record: %s\n", index+1, record.Type, pagesDomainRecordPurpose(record))
		_, _ = fmt.Fprintf(out, "   Name:  %s\n", record.Name)
		_, _ = fmt.Fprintf(out, "   Value: %s\n", record.Value)
		if record.Type == "ALIAS" {
			_, _ = fmt.Fprintf(out, "   %s is an apex domain, which cannot carry a CNAME. Your DNS provider may call this\n"+
				"   record ALIAS, ANAME or CNAME flattening; without one, create A and AAAA records\n"+
				"   holding the addresses %s resolves to.\n", domain.Hostname, record.Value)
		}
	}
	if _, hasRouting := domain.Record(client.PagesDomainRecordRouting); !hasRouting {
		_, _ = fmt.Fprintln(out, "\nThis platform has no Pages domain configured, so there is no routing record to create yet.")
	}
	_, _ = fmt.Fprintln(out, "\nSome DNS providers want the name without your domain at its end.")
	_, _ = fmt.Fprintf(out, "Once the records are in place, run: ankra pages domains verify %s %s\n", siteName, domain.Hostname)
}

func init() {
	registerStructuredOutputFlags(pagesDomainsListCmd, pagesDomainsAddCmd, pagesDomainsVerifyCmd)
	pagesDomainsRemoveCmd.Flags().Bool("yes", false, "Skip the question before removing the hostname")
	pagesDomainsCmd.AddCommand(pagesDomainsListCmd, pagesDomainsAddCmd, pagesDomainsVerifyCmd, pagesDomainsRemoveCmd)
	pagesCmd.AddCommand(pagesDomainsCmd)
}
