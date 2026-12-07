package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var dnsDeleteCmd = &cobra.Command{
	Use:   "delete <zone> <record>",
	Short: "Delete a DNS record from a zone",
	Long: `Delete a record, referenced by its id (from 'ankra dns records') or by its
name; when several records share a name, disambiguate with --type.

The prompt names the record before removing it, and declining exits 4. A
record external-dns publishes is refused: remove the Ingress or Service
annotation that publishes it instead. Removing a record live traffic depends
on takes the hostname down immediately.

  ankra dns delete example.com app --type A
  ankra dns delete example.com 3f1c9a... --yes`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		zoneReference, recordReference := args[0], args[1]
		provider, _ := cmd.Flags().GetString("provider")
		recordType, _ := cmd.Flags().GetString("type")
		yes, _ := cmd.Flags().GetBool("yes")

		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		zone, err := resolveDNSZone(ctx, cmd.ErrOrStderr(), zoneReference, provider)
		if err != nil {
			return err
		}
		if err := refuseUnwritableZone(*zone); err != nil {
			return err
		}
		target, err := resolveWritableDNSRecord(ctx, cmd.ErrOrStderr(), *zone, recordReference, recordType)
		if err != nil {
			return err
		}

		prompt := fmt.Sprintf("Delete %s %s -> %s from %s (%s)?",
			target.RecordType, target.Name, target.Content, zone.Name, zone.Provider)
		if target.Owner == "external" {
			prompt += " This record was not created through Ankra."
		}
		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), prompt+" [y/N]: ", yes); err != nil {
			return err
		}

		switch dnsFamilyFor(*zone) {
		case dnsFamilyCloudflare:
			domainID, err := cloudflareDomainIDForZone(ctx, *zone)
			if err != nil {
				return err
			}
			if err := apiClient.DeleteCloudflareRecord(ctx, stringValue(zone.CredentialName), domainID, target.ID); err != nil {
				return cloudflareError(err, "delete the DNS record")
			}
		case dnsFamilyOrganisationZone:
			if err := apiClient.DeleteOrganisationDnsRecord(ctx, target.ID); err != nil {
				if errors.Is(err, client.ErrDnsRecordNotFound) {
					return withExitCode(exitNotFound, fmt.Errorf("DNS record %q not found", recordReference))
				}
				return fmt.Errorf("delete DNS record: %w", err)
			}
		case dnsFamilyAvura:
			domainID, err := avuraDomainIDForZone(ctx, *zone)
			if err != nil {
				return err
			}
			if err := apiClient.DeleteAvuraRecord(ctx, domainID, target.ID); err != nil {
				return dnsOverviewError(err, "delete the DNS record")
			}
		default:
			return errDNSZoneUnwritable
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "DNS record %s %s deleted from %s.\n", target.RecordType, target.Name, zone.Name)
		return nil
	},
}

func init() {
	dnsDeleteCmd.Flags().String("type", "", "Record type, to disambiguate a name shared by several records")
	dnsDeleteCmd.Flags().String("provider", "", "Provider of the zone, when the same name is reachable through several")
	dnsDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	dnsCmd.AddCommand(dnsDeleteCmd)
}
