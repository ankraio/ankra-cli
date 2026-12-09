package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var dnsVerifyCmd = &cobra.Command{
	Use:   "verify [zone]",
	Short: "Check that public DNS answers for your custom zones",
	Long: `Probe public DNS for every custom zone the organisation declares (or just
the one named) and report a verdict per zone: verified, misconfigured, or
unknown when a probe could not run.

Each failing check names what it observed and what it expected, and for a
published hostname that does not resolve, the exact record to create at your
DNS provider. Verifying is a read: nothing is written to your DNS.

  ankra dns verify
  ankra dns verify example.com -o json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}

		ctx, cancel := context.WithTimeout(cmd.Context(), 120*time.Second)
		defer cancel()

		result, err := apiClient.VerifyOrganisationCustomDNSZones(ctx)
		if err != nil {
			return dnsOverviewError(err, "verify custom DNS zones")
		}
		zones := result.Zones
		if len(args) == 1 {
			wanted := normaliseDNSName(args[0])
			var kept []client.CustomDNSZoneVerification
			for _, zone := range zones {
				if normaliseDNSName(zone.Zone) == wanted {
					kept = append(kept, zone)
				}
			}
			if len(kept) == 0 {
				return withExitCode(exitNotFound, fmt.Errorf(
					"%s is not a custom DNS zone of the organisation; declare it with 'ankra org custom-dns-zones' "+
						"or 'ankra cluster custom-dns-zones'", args[0]))
			}
			zones = kept
		}
		if zones == nil {
			zones = []client.CustomDNSZoneVerification{}
		}
		if format != outputDefault {
			_, err := renderStructured(cmd, client.CustomDNSZoneVerificationResult{Zones: zones})
			return err
		}
		renderCustomDNSZoneVerifications(cmd.OutOrStdout(), zones)
		return nil
	},
}

func renderCustomDNSZoneVerifications(out io.Writer, zones []client.CustomDNSZoneVerification) {
	if len(zones) == 0 {
		_, _ = fmt.Fprintln(out, "The organisation declares no custom DNS zones.")
		return
	}
	for index, zone := range zones {
		if index > 0 {
			_, _ = fmt.Fprintln(out)
		}
		where := "organisation-wide"
		if zone.Scope == client.DNSScopeCluster {
			cluster := zone.ClusterName
			if cluster == "" {
				cluster = zone.ClusterID
			}
			where = "cluster " + cluster
		}
		_, _ = fmt.Fprintf(out, "%s: %s (%s, credential %s)\n", zone.Zone, zone.Verdict, where, zone.CredentialName)
		for _, check := range zone.Checks {
			if check.State == "passed" || check.State == "not_applicable" {
				continue
			}
			_, _ = fmt.Fprintf(out, "  %s %s\n", check.Check, check.State)
			if check.Observed != "" {
				_, _ = fmt.Fprintf(out, "    observed: %s\n", check.Observed)
			}
			if check.Expected != "" {
				_, _ = fmt.Fprintf(out, "    expected: %s\n", check.Expected)
			}
			for _, hostname := range check.Hostnames {
				if hostname.State == "resolved" {
					continue
				}
				_, _ = fmt.Fprintf(out, "    %s %s", hostname.Hostname, hostname.State)
				if len(hostname.ObservedAddresses) > 0 {
					_, _ = fmt.Fprintf(out, " (answers %s)", strings.Join(hostname.ObservedAddresses, ", "))
				}
				_, _ = fmt.Fprintln(out)
				if hostname.RequiredRecord != nil {
					_, _ = fmt.Fprintf(out, "      create: %s %s %s\n",
						hostname.RequiredRecord.Name, hostname.RequiredRecord.Type, hostname.RequiredRecord.Value)
				}
			}
		}
	}
}

func init() {
	registerStructuredOutputFlags(dnsVerifyCmd)
	dnsCmd.AddCommand(dnsVerifyCmd)
}
