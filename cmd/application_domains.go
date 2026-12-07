package cmd

// The custom domains of an application's environments and what Ankra did
// about each one's DNS record in the organisation's connected Cloudflare
// (cluster ankra-fqh6zh.26), plus the take-over that replaces records Ankra
// does not own. The take-over is never implied: it needs --take-over and the
// exact text the platform names in --confirm, which the platform checks
// again, and the CLI never fills that text in for you.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// customDomainDNSRecord is one DNS record found at a domain or written for it.
type customDomainDNSRecord struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	TTL     int    `json:"ttl"`
}

// customDomainTakeOver is the take-over a domain offers.
type customDomainTakeOver struct {
	IsAvailable  bool   `json:"is_available"`
	Confirmation string `json:"confirmation"`
}

// customDomainDNS is what Ankra did about one domain's DNS record.
type customDomainDNS struct {
	ID              string                  `json:"id"`
	State           string                  `json:"state"`
	Message         string                  `json:"message"`
	IsManaged       bool                    `json:"is_managed"`
	Provider        string                  `json:"provider"`
	CredentialName  string                  `json:"credential_name"`
	Zone            string                  `json:"zone"`
	ExistingRecords []customDomainDNSRecord `json:"existing_records"`
	DesiredRecords  []customDomainDNSRecord `json:"desired_records"`
	TakeOver        customDomainTakeOver    `json:"take_over"`
}

// applicationCustomDomain is one custom domain of the environments read.
type applicationCustomDomain struct {
	Host              string           `json:"host"`
	ClusterID         string           `json:"cluster_id"`
	Namespace         string           `json:"namespace"`
	Certificate       string           `json:"certificate"`
	CertificateReason string           `json:"certificate_reason"`
	DNS               *customDomainDNS `json:"dns"`
}

// applicationCustomDomainsEnvironment is the part of an environment this
// command reads.
type applicationCustomDomainsEnvironment struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	CustomDomains struct {
		DNSReadState string                    `json:"dns_read_state"`
		Domains      []applicationCustomDomain `json:"domains"`
	} `json:"custom_domains"`
}

// applicationDomainEntry is one row: a domain with its environment. It is
// also the -o json|yaml shape.
type applicationDomainEntry struct {
	EnvironmentID     string           `json:"environment_id"`
	EnvironmentName   string           `json:"environment_name"`
	Host              string           `json:"host"`
	ClusterID         string           `json:"cluster_id"`
	Namespace         string           `json:"namespace"`
	Certificate       string           `json:"certificate"`
	CertificateReason string           `json:"certificate_reason"`
	DNSReadState      string           `json:"dns_read_state"`
	DNS               *customDomainDNS `json:"dns"`
}

// The dns_read_state that says the stored DNS states could not be read.
const customDomainDNSReadUnknown = "unknown"

func newApplicationDomainsCommand() *cobra.Command {
	domainsCommand := &cobra.Command{
		Use:     "domains <application> [domain]",
		Aliases: []string{"domain", "custom-domains"},
		Short:   "List an application's custom domains and what Ankra did about each one's DNS record",
		Long: `List an application's custom domains and what Ankra did about each one's DNS record.

When the organisation has Cloudflare connected and a custom domain sits in one
of its zones, a deploy creates a DNS-only CNAME from the domain to the
environment's Ankra address, beside an ownership TXT at _ankra-owner.<domain>.
Ankra only ever changes or removes records whose ownership TXT it wrote. DNS
shows the outcome (created, managed, existing_record, foreign_owner,
apex_unsupported, permission_missing, published_by_cluster, ...) and the
platform's sentence says what it means.

Name one domain to see the records found at it and the records Ankra would
write. When records Ankra does not own are already there (existing_record),
Ankra leaves them alone until a person takes them over:

  --take-over --confirm '<the exact text shown>'

replaces them with Ankra's CNAME and ownership TXT. Both flags are required and
the confirmation is never filled in for you; the platform checks it again and
refuses anything that is not the exact text.`,
		Example: `  ankra application domains my-app
  ankra application domains my-app app.example.com
  ankra application domains my-app app.example.com --take-over --confirm 'replace app.example.com'
  ankra application domains my-app -o json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: runApplicationDomains,
	}
	domainsCommand.Flags().String("environment", "", "The environment the domain belongs to (name or id), when several have it")
	domainsCommand.Flags().Bool("take-over", false, "Replace the records Ankra does not own at the domain with Ankra's (needs --confirm)")
	domainsCommand.Flags().String("confirm", "", "The exact confirmation text the domain names, e.g. 'replace app.example.com'")
	registerStructuredOutputFlags(domainsCommand)
	return domainsCommand
}

func runApplicationDomains(command *cobra.Command, arguments []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	flags := command.Flags()
	shouldTakeOver, _ := flags.GetBool("take-over")
	hasConfirmation := flags.Changed("confirm")
	confirmation, _ := flags.GetString("confirm")
	environmentReference, _ := flags.GetString("environment")
	if len(arguments) < 2 && (shouldTakeOver || hasConfirmation) {
		return withExitCode(exitUsage, errors.New("--take-over and --confirm name one domain: pass it after the application"))
	}
	if hasConfirmation && !shouldTakeOver {
		return withExitCode(exitUsage, errors.New("--confirm only goes with --take-over; nothing was changed"))
	}

	applicationID, resolveError := resolveApplicationArgument(command, arguments)
	if resolveError != nil {
		return resolveError
	}
	payload, readError := apiClient.GetApplicationEnvironments(command.Context(), applicationID)
	if readError != nil {
		return readError
	}
	entries, decodeError := applicationDomainEntries(payload)
	if decodeError != nil {
		return decodeError
	}
	if strings.TrimSpace(environmentReference) != "" {
		entries = filterDomainEntriesByEnvironment(entries, environmentReference)
	}
	if len(arguments) < 2 {
		if format != outputDefault {
			return encodeStructured(command.OutOrStdout(), format, entries)
		}
		return writeApplicationDomainsTable(command.OutOrStdout(), entries)
	}

	entry, matchError := matchApplicationDomain(entries, arguments[1], environmentReference)
	if matchError != nil {
		return matchError
	}
	if !shouldTakeOver {
		if format != outputDefault {
			return encodeStructured(command.OutOrStdout(), format, entry)
		}
		return writeApplicationDomainDetail(command.OutOrStdout(), entry, arguments[0])
	}
	if !hasConfirmation {
		detailWriter := command.OutOrStdout()
		if format != outputDefault {
			detailWriter = command.ErrOrStderr()
		}
		if writeError := writeApplicationDomainDetail(detailWriter, entry, arguments[0]); writeError != nil {
			return writeError
		}
		return withExitCode(exitUsage, errors.New("--take-over needs --confirm with the exact text shown; nothing was changed"))
	}
	if refusal := customDomainTakeOverPreflight(entry); refusal != nil {
		return refusal
	}
	takenOver, takeOverError := apiClient.TakeOverApplicationCustomDomainDNS(command.Context(), applicationID,
		entry.DNS.ID, confirmation)
	if takeOverError != nil {
		return customDomainTakeOverError(takeOverError)
	}
	if format != outputDefault {
		_, renderError := renderStructured(command, takenOver)
		return renderError
	}
	var dns customDomainDNS
	if decodeError := json.Unmarshal(takenOver, &dns); decodeError != nil {
		return fmt.Errorf("parsing the take-over: %w", decodeError)
	}
	entry.DNS = &dns
	return writeApplicationDomainDetail(command.OutOrStdout(), entry, arguments[0])
}

// customDomainTakeOverPreflight refuses a take-over before anything is sent
// when the state just read does not offer one: a DNS state the platform could
// not read is not a go-ahead, and a domain whose take_over.is_available is
// false is refused with the platform's own sentence. The platform checks
// again either way.
func customDomainTakeOverPreflight(entry applicationDomainEntry) error {
	if entry.DNSReadState == customDomainDNSReadUnknown {
		return withExitCode(exitBlocked, fmt.Errorf("the platform could not read the DNS state of %s just now, "+
			"so whether a take-over is offered is unknown; nothing was sent. Run the command again", entry.Host))
	}
	if entry.DNS == nil || entry.DNS.ID == "" {
		return withExitCode(exitBlocked, fmt.Errorf("no DNS state is recorded for %s yet (no deploy has decided it), "+
			"so there is nothing to take over; nothing was changed", entry.Host))
	}
	if !entry.DNS.TakeOver.IsAvailable {
		reason := strings.TrimSpace(entry.DNS.Message)
		if reason == "" {
			reason = "the platform does not offer a take-over in state " + entry.DNS.State
		}
		return withExitCode(exitBlocked, fmt.Errorf("%s has no take-over to confirm: %s Nothing was sent", entry.Host,
			strings.TrimSuffix(reason, ".")+"."))
	}
	return nil
}

// customDomainTakeOverError keeps the platform's refusal sentence as it is
// and classifies it: a confirmation that does not match is fixed by changing
// the invocation, so it is a usage error.
func customDomainTakeOverError(takeOverError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(takeOverError, &unexpected) &&
		unexpected.ErrorCode == client.CustomDomainConfirmationMismatchErrorCode {
		return withExitCode(exitUsage, takeOverError)
	}
	return takeOverError
}

// applicationDomainEntries flattens the environments read into one entry per
// custom domain.
func applicationDomainEntries(payload json.RawMessage) ([]applicationDomainEntry, error) {
	var envelope struct {
		Environments []applicationCustomDomainsEnvironment `json:"environments"`
	}
	if decodeError := json.Unmarshal(payload, &envelope); decodeError != nil {
		return nil, fmt.Errorf("parsing the environments: %w", decodeError)
	}
	entries := []applicationDomainEntry{}
	for _, environment := range envelope.Environments {
		for _, domain := range environment.CustomDomains.Domains {
			entries = append(entries, applicationDomainEntry{
				EnvironmentID: environment.ID, EnvironmentName: environment.Name, Host: domain.Host,
				ClusterID: domain.ClusterID, Namespace: domain.Namespace, Certificate: domain.Certificate,
				CertificateReason: domain.CertificateReason,
				DNSReadState:      environment.CustomDomains.DNSReadState, DNS: domain.DNS,
			})
		}
	}
	return entries, nil
}

func filterDomainEntriesByEnvironment(entries []applicationDomainEntry, reference string) []applicationDomainEntry {
	reference = strings.TrimSpace(reference)
	filtered := []applicationDomainEntry{}
	for _, entry := range entries {
		if entry.EnvironmentID == reference || strings.EqualFold(entry.EnvironmentName, reference) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

// normaliseDomainHost compares hosts the way DNS does: case and a trailing
// dot do not matter.
func normaliseDomainHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

// matchApplicationDomain finds the one entry for host. The same host on
// several placements of one environment shares one DNS record, so only
// distinct records make the reference ambiguous.
func matchApplicationDomain(entries []applicationDomainEntry, host string, environmentReference string) (applicationDomainEntry, error) {
	wanted := normaliseDomainHost(host)
	var matches []applicationDomainEntry
	seen := map[string]bool{}
	for _, entry := range entries {
		if normaliseDomainHost(entry.Host) != wanted {
			continue
		}
		key := entry.EnvironmentID + "/" + entry.ClusterID + "/" + entry.Namespace
		if entry.DNS != nil && entry.DNS.ID != "" {
			key = entry.DNS.ID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		matches = append(matches, entry)
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		if strings.TrimSpace(environmentReference) != "" {
			return applicationDomainEntry{}, withExitCode(exitNotFound,
				fmt.Errorf("custom domain %q not found in environment %q", host, environmentReference))
		}
		return applicationDomainEntry{}, withExitCode(exitNotFound,
			fmt.Errorf("custom domain %q not found; 'ankra application domains <application>' lists them", host))
	default:
		environments := make([]string, 0, len(matches))
		for _, match := range matches {
			environments = append(environments, match.EnvironmentName+" ("+match.EnvironmentID+")")
		}
		return applicationDomainEntry{}, withExitCode(exitUsage,
			fmt.Errorf("custom domain %q is on several placements; pass --environment with one of: %s",
				host, strings.Join(environments, ", ")))
	}
}

// customDomainDNSNotRefreshed marks a stored state shown while the platform
// could not read the current one.
const customDomainDNSNotRefreshed = " (last known, not refreshed)"

// customDomainDNSState is the DNS cell: the state, or why there is none. A
// state shown while dns_read_state is unknown is the last one stored, and it
// says so rather than reading as observed now.
func customDomainDNSState(entry applicationDomainEntry) string {
	if entry.DNS != nil {
		if entry.DNSReadState == customDomainDNSReadUnknown {
			return entry.DNS.State + customDomainDNSNotRefreshed
		}
		return entry.DNS.State
	}
	if entry.DNSReadState == customDomainDNSReadUnknown {
		return "unknown (unreadable)"
	}
	return "not decided yet"
}

func writeApplicationDomainsTable(output io.Writer, entries []applicationDomainEntry) error {
	if len(entries) == 0 {
		_, writeError := fmt.Fprintln(output, "No custom domains.")
		return writeError
	}
	writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "ENVIRONMENT\tDOMAIN\tCERTIFICATE\tDNS\tDETAIL")
	for _, entry := range entries {
		detail := ""
		if entry.DNS != nil {
			detail = entry.DNS.Message
		}
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\n", valueOrDashString(entry.EnvironmentName), entry.Host,
			valueOrDashString(entry.Certificate), customDomainDNSState(entry), valueOrDashString(detail))
	}
	return writer.Flush()
}

// writeApplicationDomainDetail prints one domain: its DNS state and sentence,
// the records found and the records Ankra writes, and, when a take-over is
// offered, the exact command that performs it.
func writeApplicationDomainDetail(output io.Writer, entry applicationDomainEntry, applicationReference string) error {
	var builder strings.Builder
	fmt.Fprintf(&builder, "Domain:       %s\n", entry.Host)
	fmt.Fprintf(&builder, "Environment:  %s\n", valueOrDashString(entry.EnvironmentName))
	fmt.Fprintf(&builder, "Certificate:  %s\n", valueOrDashString(entry.Certificate))
	fmt.Fprintf(&builder, "DNS:          %s\n", customDomainDNSState(entry))
	if entry.DNS == nil {
		_, writeError := io.WriteString(output, builder.String())
		return writeError
	}
	dns := entry.DNS
	if entry.DNSReadState == customDomainDNSReadUnknown {
		builder.WriteString("\nThe platform could not read the current DNS state, so what follows is the last " +
			"state stored and may be out of date.\n")
	}
	if dns.Zone != "" {
		fmt.Fprintf(&builder, "Zone:         %s (%s, credential %s)\n", dns.Zone, valueOrDashString(dns.Provider),
			valueOrDashString(dns.CredentialName))
	}
	if dns.Message != "" {
		fmt.Fprintf(&builder, "\n%s\n", dns.Message)
	}
	if len(dns.ExistingRecords) > 0 {
		builder.WriteString("\nRecords at the domain now (not Ankra's):\n")
		writeCustomDomainRecords(&builder, dns.ExistingRecords)
	}
	if len(dns.DesiredRecords) > 0 {
		if dns.IsManaged {
			builder.WriteString("\nRecords Ankra keeps:\n")
		} else {
			builder.WriteString("\nRecords Ankra would write:\n")
		}
		writeCustomDomainRecords(&builder, dns.DesiredRecords)
	}
	if dns.TakeOver.IsAvailable && dns.TakeOver.Confirmation != "" && entry.DNSReadState != customDomainDNSReadUnknown {
		builder.WriteString("\nTo replace the records at the domain with Ankra's, run:\n")
		takeOverCommand := "  ankra application domains " + shellQuote(applicationReference) + " " +
			shellQuote(entry.Host)
		if entry.EnvironmentName != "" {
			takeOverCommand += " --environment " + shellQuote(entry.EnvironmentName)
		}
		takeOverCommand += " --take-over --confirm " + shellQuote(dns.TakeOver.Confirmation)
		builder.WriteString(takeOverCommand + "\n")
	}
	_, writeError := io.WriteString(output, builder.String())
	return writeError
}

func writeCustomDomainRecords(builder *strings.Builder, records []customDomainDNSRecord) {
	for _, record := range records {
		proxy := "DNS only"
		if record.Proxied {
			proxy = "proxied"
		}
		fmt.Fprintf(builder, "  %s  %s  %s  (%s)\n", record.Name, record.Type, record.Content, proxy)
	}
}
