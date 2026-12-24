package cmd

import (
	"context"
	"fmt"
	"io"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var dnsUpdateCmd = &cobra.Command{
	Use:   "update <zone> <record> <content>",
	Short: "Re-point a DNS record at new content",
	Long: `Re-point a record at new content. The record is referenced by its id (from
'ankra dns records') or by its name; when several records share a name,
disambiguate with --type. A record's name and type never change: delete it
and add it again instead.

Only the settings you pass change: an omitted --ttl, --proxied or --priority
keeps the record's current value.

A record external-dns publishes is refused: it would be rewritten on the next
sync. Change the Ingress or Service that publishes it instead.

  ankra dns update example.com app 203.0.113.11
  ankra dns update example.com 3f1c9a... 203.0.113.11 --ttl 600`,
	Args: cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		zoneReference, recordReference, content := args[0], args[1], args[2]
		provider, _ := cmd.Flags().GetString("provider")
		recordType, _ := cmd.Flags().GetString("type")

		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		zone, err := resolveDNSZone(ctx, cmd.ErrOrStderr(), zoneReference, provider)
		if err != nil {
			return err
		}
		if err := refuseUnwritableZone(*zone); err != nil {
			return err
		}
		if err := validateDNSWriteFlags(cmd, *zone, ""); err != nil {
			return err
		}
		target, err := resolveWritableDNSRecord(ctx, cmd.ErrOrStderr(), *zone, recordReference, recordType)
		if err != nil {
			return err
		}
		if err := validateDNSWriteFlags(cmd, *zone, target.RecordType); err != nil {
			return err
		}
		ttl, err := cloudflareIntFlag(cmd, "ttl")
		if err != nil {
			return err
		}

		var updated dnsRecordRow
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
			input := client.UpdateCloudflareRecordInput{Content: content, TTL: ttl, Priority: priority}
			if cmd.Flags().Changed("proxied") {
				proxied, _ := cmd.Flags().GetBool("proxied")
				input.Proxied = &proxied
			}
			input.Comment, _ = cmd.Flags().GetString("comment")
			record, err := apiClient.UpdateCloudflareRecord(ctx, stringValue(zone.CredentialName), domainID, target.ID, input)
			if err != nil {
				return cloudflareError(err, "update the DNS record")
			}
			updated = cloudflareRecordRow(*record)
		case dnsFamilyOrganisationZone:
			record, err := apiClient.UpdateOrganisationDnsRecord(ctx, target.ID, content, ttl)
			if err != nil {
				return fmt.Errorf("update DNS record: %w", err)
			}
			updated = organisationRecordRow(*record)
		case dnsFamilyAvura:
			domainID, err := avuraDomainIDForZone(ctx, *zone)
			if err != nil {
				return err
			}
			record, err := apiClient.UpdateAvuraRecord(ctx, domainID, target.ID, content, ttl)
			if err != nil {
				return dnsOverviewError(err, "update the DNS record")
			}
			updated = avuraRecordRow(*record)
		default:
			return errDNSZoneUnwritable
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "DNS record %s %s -> %s updated in %s (%s)%s.\n",
			updated.RecordType, updated.Name, updated.Content, zone.Name, zone.Provider, dnsRecordStateSuffix(updated))
		return nil
	},
}

// resolveWritableDNSRecord resolves the record an update or delete targets
// and refuses one external-dns owns or one without an id.
func resolveWritableDNSRecord(ctx context.Context, errorWriter io.Writer, zone client.DNSDomain,
	reference, recordType string) (*dnsRecordRow, error) {
	var target *dnsRecordRow
	if dnsFamilyFor(zone) == dnsFamilyCloudflare {
		domainID, err := cloudflareDomainIDForZone(ctx, zone)
		if err != nil {
			return nil, err
		}
		record, err := resolveCloudflareRecord(ctx, stringValue(zone.CredentialName), domainID, reference, recordType)
		if err != nil {
			return nil, err
		}
		row := cloudflareRecordRow(*record)
		target = &row
	} else {
		rows, err := listDNSZoneRecords(ctx, errorWriter, zone, "", "")
		if err != nil {
			return nil, err
		}
		target, err = resolveDNSRecordRow(rows, zone.Name, reference, recordType)
		if err != nil {
			return nil, err
		}
	}
	if err := refuseExternalDNSRecord(zone, *target); err != nil {
		return nil, err
	}
	if target.ID == "" {
		return nil, withExitCode(exitUsage, errDNSRecordWithoutID)
	}
	return target, nil
}

func init() {
	registerDNSWriteFlags(dnsUpdateCmd, true)
	dnsUpdateCmd.Flags().String("type", "", "Record type, to disambiguate a name shared by several records")
	dnsCmd.AddCommand(dnsUpdateCmd)
}
