package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var pagesDomainsCmd = &cobra.Command{
	Use:   "domains",
	Short: "Add, verify, list and remove a site's custom domains, and choose where its visitors land",
	Long: `Serve a site at hostnames your organisation controls, beside its own
address under the Pages domain.

  ankra pages domains add handbook www.example.com
  ankra pages domains verify handbook www.example.com
  ankra pages domains list handbook
  ankra pages domains primary handbook www.example.com
  ankra pages domains remove handbook www.example.com

Adding a hostname claims it for the site and prints two DNS records to create
at your DNS provider: a TXT record at _ankra-pages.<hostname> that proves your
organisation controls it, and a CNAME that sends it to the site (an ALIAS for
an apex domain such as example.com, which cannot carry a CNAME). Ankra looks
for the records by itself, less often the longer they are missing, and 'ankra
pages domains verify' looks now. With both in place Ankra gets the hostname a
certificate, and then it serves the site's production alias over HTTPS. Keep
the TXT record for as long as the hostname serves the site.

Internationalised hostnames are sent in their xn-- form, written as browsers
write them (UTS #46: İstanbul.com is xn--istanbul-o0e.com, ｗｗｗ.example.com
is www.example.com); a name a browser would not look up is refused. verify,
primary and remove take a plain-ASCII name as the site holds it.`,
}

var pagesDomainsListCmd = &cobra.Command{
	Use:   "list <site>",
	Short: "List a site's custom domains and where each one stands",
	Long: `List a site's custom domains: where each one stands on its way to serving the
site, whether it is the one the site's visitors land at, when it was added,
verified and last checked, and what it waits for:

  waiting for DNS        a record is missing
  points elsewhere       it resolves to something other than Ankra Pages
  used by another site   another site was verified with it first
  getting a certificate  both records are there, and its certificate is on its way
  no certificate         both records are there, but no certificate was issued yet
  serving                it serves the site`,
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

The hostname serves nothing until both records are found. Ankra looks for
them by itself, and 'ankra pages domains verify' looks now.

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
when both are there, attach it: the hostname is verified, Ankra gets it a
certificate, and then it serves the site's production alias over HTTPS.

When a record is missing, or points somewhere else, the command prints what
the check found and the records to create, and exits 9: nothing failed, the
hostname waits for its DNS records. DNS changes can take a few minutes to
appear. It also exits 9 while the hostname waits for its certificate, and for
one that another site was verified with first: exit 0 means that the hostname
serves the site. Verifying a hostname that is already verified checks its
records again and prints where it stands; when it got no certificate and the
records are right, Ankra may ask for the next one sooner.`,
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

var pagesDomainsPrimaryCmd = &cobra.Command{
	Use:   "primary <site> [<hostname>]",
	Short: "Show or choose the custom domain a site's visitors land at",
	Long: `Choose the custom domain a site's visitors land at. Visitors of the site's
other addresses, its own under the Pages domain included, are sent to the same
path at that hostname while it serves the site. One hostname at a time: a new
choice takes the place of the one before. Previews and the addresses of single
deployments are never sent on.

Without a hostname the command shows the choice. --clear takes it away, and
each address answers itself again. Only a hostname that serves the site can be
chosen; the command exits 9 for one that does not serve it now.`,
	Example: `  ankra pages domains primary handbook
  ankra pages domains primary handbook www.example.com
  ankra pages domains primary handbook --clear`,
	Args: cobra.RangeArgs(1, 2),
	RunE: runPagesDomainsPrimary,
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
		if note := pagesDomainNote(domain, !isOff); note != "" {
			_, _ = fmt.Fprintf(out, "\n%s\n  %s\n", domain.Hostname, note)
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
		written, renderError := renderStructured(cmd, domain)
		if renderError != nil {
			return renderError
		}
		if !written {
			renderVerifiedPagesDomain(cmd.OutOrStdout(), siteName, domain)
		}
		return pagesDomainWaiting(siteName, *domain)
	}
	refusal, isRefusal := client.AsPagesError(verifyError)
	isTaken := isRefusal && refusal.Code == client.PagesCodeDomainTaken
	if !isRefusal || (refusal.Code != client.PagesCodeDomainNotVerified && !isTaken) {
		return pagesError("verify "+hostname+" of site "+siteName, siteName, verifyError)
	}
	waiting := withExitCode(exitWaiting, fmt.Errorf(
		"%s is pending: it waits for its DNS records; run 'ankra pages domains verify %s %s' again once they are in place",
		hostname, siteName, hostname))
	if isTaken {
		waiting = withExitCode(exitWaiting, fmt.Errorf(
			"%s is pending: another Ankra Pages site was verified with it first; it can serve site %s once that site gives it up",
			hostname, siteName))
	}
	if written, renderError := renderStructured(cmd, pagesRefusalDocument{RawDocument: client.NewRawDocument(refusal.Document),
		Code: refusal.Code, Message: refusal.Message, Missing: refusal.Missing}); written || renderError != nil {
		if renderError != nil {
			return renderError
		}
		return waiting
	}
	if isTaken {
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
	nextCheckAt := renderPendingPagesDomainRecords(cmd, siteName, hostname)
	_, _ = fmt.Fprintln(out, "DNS changes can take a few minutes to appear."+pagesDomainNextCheck(nextCheckAt))
	return waiting
}

// pagesDomainWaiting is the exit 9 of a verified hostname that does not serve
// the site, with what it waits for; nil for one that serves it. A platform
// that answers no state serves every verified hostname.
func pagesDomainWaiting(siteName string, domain client.PagesCustomDomain) error {
	switch domain.State {
	case "", client.PagesCustomDomainServing:
		return nil
	case client.PagesCustomDomainGettingCertificate, client.PagesCustomDomainNoCertificate:
		return withExitCode(exitWaiting, fmt.Errorf(
			"%s waits for its certificate; 'ankra pages domains list %s' says where it stands", domain.Hostname, siteName))
	case client.PagesCustomDomainWaitingForDNS, client.PagesCustomDomainPointsElsewhere:
		return withExitCode(exitWaiting, fmt.Errorf(
			"%s waits for its DNS records; run 'ankra pages domains verify %s %s' again once they are in place",
			domain.Hostname, siteName, domain.Hostname))
	}
	return withExitCode(exitWaiting, fmt.Errorf("%s does not serve site %s (%s); 'ankra pages domains list %s' says where it stands",
		domain.Hostname, siteName, pagesDomainStateWords(domain), siteName))
}

// renderVerifiedPagesDomain says where a hostname with a verified claim
// stands, and prints the records of one that has to change its DNS.
func renderVerifiedPagesDomain(out io.Writer, siteName string, domain *client.PagesCustomDomain) {
	note := pagesDomainNote(*domain, true)
	switch domain.State {
	case "", client.PagesCustomDomainServing:
		_, _ = fmt.Fprintf(out, "%s is verified: it serves site %s at %s\n", domain.Hostname, siteName, domain.URL)
		if note != "" {
			_, _ = fmt.Fprintln(out, note)
		}
	case client.PagesCustomDomainGettingCertificate, client.PagesCustomDomainNoCertificate:
		_, _ = fmt.Fprintf(out, "%s is verified for site %s, and does not serve it yet. %s\n", domain.Hostname, siteName, note)
	case client.PagesCustomDomainWaitingForDNS, client.PagesCustomDomainPointsElsewhere:
		_, _ = fmt.Fprintf(out, "%s does not serve site %s now (%s). %s\n\n", domain.Hostname, siteName,
			pagesDomainStateWords(*domain), note)
		renderPagesDomainRecords(out, siteName, domain)
	default:
		_, _ = fmt.Fprintf(out, "%s does not serve site %s now (%s). %s\n", domain.Hostname, siteName,
			pagesDomainStateWords(*domain), note)
	}
}

// renderPendingPagesDomainRecords reads the hostname's records again, on a
// deadline of its own so a slow verification cannot use it up, prints them and
// answers when the platform looks for them next, empty when it does not say.
// A read that fails says so on stderr and where to find them.
func renderPendingPagesDomainRecords(cmd *cobra.Command, siteName string, hostname string) string {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	list, listError := apiClient.ListPagesCustomDomains(ctx, siteName)
	if listError != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "The records to create could not be read again (%v); 'ankra pages domains list %s -o yaml' shows them.\n",
			listError, siteName)
		return ""
	}
	for _, listed := range list.Items {
		if listed.Hostname == hostname {
			renderPagesDomainRecords(cmd.OutOrStdout(), siteName, &listed)
			return listed.NextCheckAt
		}
	}
	return ""
}

// pagesPrimaryDomainDocument is the choice printed as structured output.
type pagesPrimaryDomainDocument struct {
	Site string `json:"site" yaml:"site"`
	// Hostname is the chosen hostname, null when there is none.
	Hostname *string `json:"hostname" yaml:"hostname"`
	// State is where the chosen hostname stands; visitors are sent to it only
	// while it is serving.
	State string `json:"state,omitempty" yaml:"state,omitempty"`
}

func runPagesDomainsPrimary(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	if validationError := pages.ValidateSiteName(siteName); validationError != nil {
		return withExitCode(exitUsage, validationError)
	}
	isClear, _ := cmd.Flags().GetBool("clear")
	if isClear && len(args) > 1 {
		return withExitCode(exitUsage, errors.New("--clear takes the choice away: pass it or a hostname, not both"))
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	out := cmd.OutOrStdout()
	if len(args) > 1 {
		hostname, hostnameError := pagesDomainHostname(cmd, args[1], pages.ClaimedHostname)
		if hostnameError != nil {
			return hostnameError
		}
		domain, setError := apiClient.SetPagesPrimaryCustomDomain(ctx, siteName, hostname)
		if setError != nil {
			return pagesError("send the visitors of site "+siteName+" to "+hostname, siteName, setError)
		}
		if written, renderError := renderStructured(cmd, pagesPrimaryDomainDocument{Site: siteName,
			Hostname: &domain.Hostname, State: domain.State}); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(out, "Visitors of site %s's other addresses are sent to %s from now on.\n", siteName, domain.Hostname)
		return nil
	}
	list, listError := apiClient.ListPagesCustomDomains(ctx, siteName)
	if listError != nil {
		return pagesError("read the custom domains of site "+siteName, siteName, listError)
	}
	var primary *client.PagesCustomDomain
	for index := range list.Items {
		if isPrimary := list.Items[index].IsPrimary; isPrimary != nil && *isPrimary {
			primary = &list.Items[index]
		}
	}
	if isClear && primary != nil {
		if clearError := apiClient.ClearPagesPrimaryCustomDomain(ctx, siteName, primary.Hostname); clearError != nil {
			return pagesError("stop sending the visitors of site "+siteName+" to "+primary.Hostname, siteName, clearError)
		}
		if written, renderError := renderStructured(cmd, pagesPrimaryDomainDocument{Site: siteName}); written || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(out, "Visitors of site %s are not sent to %s any more: each address answers itself.\n", siteName,
			primary.Hostname)
		return nil
	}
	document := pagesPrimaryDomainDocument{Site: siteName}
	if primary != nil {
		document.Hostname, document.State = &primary.Hostname, primary.State
	}
	if written, renderError := renderStructured(cmd, document); written || renderError != nil {
		return renderError
	}
	switch {
	case primary == nil:
		_, _ = fmt.Fprintf(out, "Site %s has no primary domain: each of its addresses answers itself.\n", siteName)
	case primary.State == client.PagesCustomDomainServing:
		_, _ = fmt.Fprintf(out, "Visitors of site %s's other addresses are sent to %s.\n", siteName, primary.Hostname)
	default:
		_, _ = fmt.Fprintf(out, "%s is site %s's primary domain, but it does not serve the site now (%s): until it does, each address answers itself.\n",
			primary.Hostname, siteName, pagesDomainStateWords(*primary))
	}
	return nil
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
// add maps with pages.ASCIIHostname; verify, primary and remove with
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

// pagesDomainStateWords says where a hostname stands: the platform's state in
// words, or its status on a platform that answers no state.
func pagesDomainStateWords(domain client.PagesCustomDomain) string {
	switch domain.State {
	case "":
		return domain.Status
	case client.PagesCustomDomainWaitingForDNS:
		return "waiting for DNS"
	case client.PagesCustomDomainPointsElsewhere:
		return "points elsewhere"
	case client.PagesCustomDomainTaken:
		return "used by another site"
	case client.PagesCustomDomainGettingCertificate:
		return "getting a certificate"
	case client.PagesCustomDomainNoCertificate:
		return "no certificate"
	}
	return strings.ReplaceAll(domain.State, "_", " ")
}

// pagesDomainNote says what a hostname waits for or what to put right, empty
// for one that needs nothing. isLookedAfter says whether the platform goes on
// by itself: with custom domains switched off, the note promises nothing.
func pagesDomainNote(domain client.PagesCustomDomain, isLookedAfter bool) string {
	switch {
	case domain.CertificateProblem != "":
		if !isLookedAfter || domain.CertificateRetryAt == "" {
			return domain.CertificateProblem
		}
		if retryAt, parseError := time.Parse(time.RFC3339, domain.CertificateRetryAt); parseError == nil && !retryAt.After(time.Now()) {
			return domain.CertificateProblem + " Ankra asks for a certificate again soon."
		}
		return domain.CertificateProblem + " Ankra asks for a certificate again after " + domain.CertificateRetryAt + "."
	case domain.LastCheckMessage != "":
		note := domain.LastCheckMessage
		// The platform dates a check only when it could read every record.
		if domain.LastCheckedAt != "" {
			note = "Last checked at " + domain.LastCheckedAt + ": " + note
		}
		if isLookedAfter {
			note += pagesDomainNextCheck(domain.NextCheckAt)
		}
		return note
	case domain.State == client.PagesCustomDomainGettingCertificate && isLookedAfter:
		return "Its certificate is on its way, which usually takes under a minute."
	}
	return ""
}

// pagesDomainNextCheck says when the platform looks for the records next, or
// nothing on a platform that does not say.
func pagesDomainNextCheck(nextCheckAt string) string {
	if nextCheckAt == "" {
		return ""
	}
	return " Ankra looks again by itself at " + nextCheckAt + "."
}

// pagesDomainRecordFound says what the last check found where the record
// belongs, or nothing before a check could tell.
func pagesDomainRecordFound(record client.PagesCustomDomainRecord) string {
	switch record.FoundStatus {
	case "found":
		return "in place"
	case "missing":
		return "nothing there yet"
	case "different":
		if record.FoundValue != "" {
			return record.FoundValue + " instead"
		}
		return "something else"
	}
	return ""
}

func renderPagesDomains(out io.Writer, domains []client.PagesCustomDomain) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"HOSTNAME", "STATUS", "PRIMARY", "ADDED", "VERIFIED", "LAST CHECKED"})
	for _, domain := range domains {
		primary := ""
		if domain.IsPrimary != nil && *domain.IsPrimary {
			primary = "yes"
		}
		writer.AppendRow(table.Row{domain.Hostname, pagesDomainStateWords(domain), pagesDashIfEmpty(primary), domain.CreatedAt,
			pagesDashIfEmpty(domain.VerifiedAt), pagesDashIfEmpty(domain.LastCheckedAt)})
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
	isWaitingAgain := domain.State == client.PagesCustomDomainWaitingForDNS || domain.State == client.PagesCustomDomainPointsElsewhere
	if domain.Status == client.PagesCustomDomainVerified && !isWaitingAgain {
		return
	}
	_, _ = fmt.Fprintln(out, "Create these DNS records at your DNS provider:")
	for index, record := range domain.DNSRecords {
		_, _ = fmt.Fprintf(out, "\n%d. %s record: %s\n", index+1, record.Type, pagesDomainRecordPurpose(record))
		_, _ = fmt.Fprintf(out, "   Name:  %s\n", record.Name)
		_, _ = fmt.Fprintf(out, "   Value: %s\n", record.Value)
		if found := pagesDomainRecordFound(record); found != "" {
			_, _ = fmt.Fprintf(out, "   Found: %s\n", found)
		}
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
	registerStructuredOutputFlags(pagesDomainsListCmd, pagesDomainsAddCmd, pagesDomainsVerifyCmd, pagesDomainsPrimaryCmd)
	pagesDomainsPrimaryCmd.Flags().Bool("clear", false, "Take the choice away: each of the site's addresses answers itself")
	pagesDomainsRemoveCmd.Flags().Bool("yes", false, "Skip the question before removing the hostname")
	pagesDomainsCmd.AddCommand(pagesDomainsListCmd, pagesDomainsAddCmd, pagesDomainsVerifyCmd, pagesDomainsPrimaryCmd,
		pagesDomainsRemoveCmd)
	pagesCmd.AddCommand(pagesDomainsCmd)
}
