package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// cloudflareCommentMaximumLength is Cloudflare's limit on a record comment;
// a longer one is refused with "DNS record comment exceeds the maximum length
// of 100 characters".
const cloudflareCommentMaximumLength = 100

// dnsTTLRange is the TTL a family accepts, in seconds.
type dnsTTLRange struct {
	minimum, maximum int
}

// dnsTTLRanges are the limits each family's backend enforces.
var dnsTTLRanges = map[dnsZoneFamily]dnsTTLRange{
	dnsFamilyCloudflare:       {minimum: 60, maximum: 86400},
	dnsFamilyOrganisationZone: {minimum: 30, maximum: 86400},
	dnsFamilyAvura:            {minimum: 60, maximum: 604800},
}

var dnsAddCmd = &cobra.Command{
	Use:   "add <zone> <name> <type> <content>",
	Short: "Add a DNS record to a zone",
	Long: `Add a record to a zone. The name is a label inside the zone, a full name
inside it, or '@' for the zone itself; a name outside the zone is refused.
The record goes to the provider that hosts the zone: Cloudflare, the
organisation's Ankra zone, or Avura.

A cluster's generated zone takes no records here: external-dns publishes them
from Ingress and Service annotations. A custom zone lives in your own DNS
account: add the record there.

--proxied, --priority and --comment are Cloudflare settings. Only A, AAAA and
CNAME records can be proxied, a proxied record's TTL is Cloudflare's, and a
comment is at most 100 characters.

  ankra dns add example.com app A 203.0.113.10 --ttl 300
  ankra dns add example.com www CNAME app.example.com --proxied
  ankra dns add example.com @ MX mail.example.com --priority 10
  ankra dns add acme.ankra.app chat CNAME lb-1234.example-lb.com`,
	Args: cobra.ExactArgs(4),
	RunE: func(cmd *cobra.Command, args []string) error {
		zoneReference, name, recordType, content := args[0], args[1], strings.ToUpper(args[2]), args[3]
		provider, _ := cmd.Flags().GetString("provider")

		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		zone, err := resolveDNSZone(ctx, cmd.ErrOrStderr(), zoneReference, provider)
		if err != nil {
			return err
		}
		if err := refuseUnwritableZone(*zone); err != nil {
			return err
		}
		if err := validateDNSWriteFlags(cmd, *zone, recordType); err != nil {
			return err
		}
		ttl, err := cloudflareIntFlag(cmd, "ttl")
		if err != nil {
			return err
		}

		var created dnsRecordRow
		switch dnsFamilyFor(*zone) {
		case dnsFamilyCloudflare:
			domainID, err := cloudflareDomainIDForZone(ctx, *zone)
			if err != nil {
				return err
			}
			priority, err := cloudflareIntFlag(cmd, "priority")
			if err != nil {
				return err
			}
			input := client.CreateCloudflareRecordInput{
				Name: name, RecordType: recordType, Content: content, TTL: ttl, Priority: priority,
			}
			if proxied, _ := cmd.Flags().GetBool("proxied"); proxied {
				input.Proxied = &proxied
			}
			input.Comment, _ = cmd.Flags().GetString("comment")
			record, err := apiClient.CreateCloudflareRecord(ctx, stringValue(zone.CredentialName), domainID, input)
			if err != nil {
				return cloudflareError(err, "add the DNS record")
			}
			created = cloudflareRecordRow(*record)
		case dnsFamilyOrganisationZone:
			label, err := dnsLabelInZone(name, zone.Name)
			if err != nil {
				return err
			}
			record, err := apiClient.CreateOrganisationDnsRecord(ctx, label, recordType, content, ttl)
			if err != nil {
				return fmt.Errorf("add DNS record: %w", err)
			}
			created = organisationRecordRow(*record)
		case dnsFamilyAvura:
			label, err := dnsLabelInZone(name, zone.Name)
			if err != nil {
				return err
			}
			domainID, err := avuraDomainIDForZone(ctx, *zone)
			if err != nil {
				return err
			}
			record, err := apiClient.CreateAvuraRecord(ctx, domainID, client.CreateAvuraRecordInput{
				Name: label, RecordType: recordType, Content: content, TTL: ttl,
			})
			if err != nil {
				return dnsOverviewError(err, "add the DNS record")
			}
			created = avuraRecordRow(*record)
		default:
			return errDNSZoneUnwritable
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "DNS record %s %s -> %s created in %s (%s)%s.\n",
			created.RecordType, created.Name, created.Content, zone.Name, zone.Provider, dnsRecordStateSuffix(created))
		return nil
	},
}

// dnsRecordStateSuffix names a record's reconciliation state, or its proxy,
// after a write.
func dnsRecordStateSuffix(row dnsRecordRow) string {
	var parts []string
	if row.State != "" {
		parts = append(parts, "state: "+row.State)
	}
	if row.Proxied != nil && *row.Proxied {
		parts = append(parts, "proxied through Cloudflare")
	}
	if len(parts) == 0 {
		return ""
	}
	return " [" + strings.Join(parts, ", ") + "]"
}

// validateDNSWriteFlags refuses, before anything is sent, what the zone's
// provider would reject: a Cloudflare-only flag on another provider, a
// comment over Cloudflare's limit, a TTL out of the provider's range, a proxy
// on a record type that cannot be proxied, and a TTL on a proxied record.
// recordType is empty when it is not known yet.
func validateDNSWriteFlags(cmd *cobra.Command, zone client.DNSDomain, recordType string) error {
	family := dnsFamilyFor(zone)
	if family != dnsFamilyCloudflare {
		for _, cloudflareOnly := range []string{"proxied", "priority", "comment"} {
			if flag := cmd.Flags().Lookup(cloudflareOnly); flag != nil && flag.Changed {
				return withExitCode(exitUsage, fmt.Errorf(
					"--%s is a Cloudflare setting; %s is hosted by %s", cloudflareOnly, zone.Name, zone.Provider))
			}
		}
	}
	if comment, _ := cmd.Flags().GetString("comment"); utf8.RuneCountInString(comment) > cloudflareCommentMaximumLength {
		return withExitCode(exitUsage, fmt.Errorf(
			"--comment is %d characters; Cloudflare stores at most %d",
			utf8.RuneCountInString(comment), cloudflareCommentMaximumLength))
	}
	if err := refuseTTLWithProxy(cmd); err != nil {
		return withExitCode(exitUsage, err)
	}
	if cmd.Flags().Changed("proxied") && recordType != "" {
		proxied, _ := cmd.Flags().GetBool("proxied")
		if proxied && !isProxiableRecordType(recordType) {
			return withExitCode(exitUsage, fmt.Errorf(
				"only A, AAAA and CNAME records can be proxied through Cloudflare, not %s", recordType))
		}
	}
	if cmd.Flags().Changed("ttl") {
		ttl, _ := cmd.Flags().GetInt("ttl")
		if limits, ok := dnsTTLRanges[family]; ok && (ttl < limits.minimum || ttl > limits.maximum) {
			return withExitCode(exitUsage, fmt.Errorf(
				"--ttl %d is out of range: %s accepts %d to %d seconds", ttl, zone.Provider, limits.minimum, limits.maximum))
		}
	}
	return nil
}

func isProxiableRecordType(recordType string) bool {
	switch strings.ToUpper(recordType) {
	case "A", "AAAA", "CNAME":
		return true
	default:
		return false
	}
}

// registerDNSWriteFlags declares the record settings add and update share.
func registerDNSWriteFlags(command *cobra.Command, isUpdate bool) {
	keeps := ""
	if isUpdate {
		keeps = "; omitted keeps the current value"
	}
	command.Flags().Int("ttl", 0, "TTL in seconds (Cloudflare 60..86400, Ankra 30..86400, Avura 60..604800)"+keeps)
	command.Flags().Bool("proxied", false, "Route the record through Cloudflare's proxy (Cloudflare A, AAAA and CNAME only)"+keeps)
	command.Flags().Int("priority", 0, "Priority for MX and SRV records (Cloudflare only)"+keeps)
	command.Flags().String("comment", "", "Comment stored on the record (Cloudflare only, at most 100 characters)")
	command.Flags().String("provider", "", "Provider of the zone, when the same name is reachable through several")
}

// errDNSZoneUnwritable guards the write switch statements: refuseUnwritableZone
// leaves only the writable families.
var errDNSZoneUnwritable = errors.New("this zone cannot be written through 'ankra dns'")

func init() {
	registerDNSWriteFlags(dnsAddCmd, false)
	dnsCmd.AddCommand(dnsAddCmd)
}
