package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var dnsZonesCmd = &cobra.Command{
	Use:   "zones",
	Short: "List every DNS zone the organisation reaches",
	Long: `List every zone the organisation reaches: the zones Ankra hosts (the
organisation zone and each cluster's generated zone), the Cloudflare zones a
connected credential reaches, the domains a linked Avura tenant shared, and
the custom zones external-dns publishes into.

RECORDS is what Ankra can do with the zone's records (read_write, read, none);
EXTERNAL-DNS says whether external-dns on a cluster publishes into it.

A provider Ankra could not read is reported on stderr; the rest of the list
is still complete.

  ankra dns zones
  ankra dns zones --provider cloudflare
  ankra dns zones --cluster production -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}
		provider, _ := cmd.Flags().GetString("provider")
		cluster, _ := cmd.Flags().GetString("cluster")

		ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()

		overview, err := apiClient.ListDNSDomains(ctx)
		if err != nil {
			return dnsOverviewError(err, "list DNS zones")
		}
		printDNSDomainErrors(cmd.ErrOrStderr(), overview.Errors)

		filtered := client.DNSDomainsResult{
			Items:  filterDNSZones(overview.Items, provider, cluster),
			Errors: overview.Errors,
		}
		if filtered.Items == nil {
			filtered.Items = []client.DNSDomain{}
		}
		if filtered.Errors == nil {
			filtered.Errors = []client.DNSDomainError{}
		}
		if format != outputDefault {
			_, err := renderStructured(cmd, filtered)
			return err
		}
		renderDNSZones(cmd.OutOrStdout(), filtered.Items)
		return nil
	},
}

// filterDNSZones keeps the zones of one provider and one cluster (by name or
// id); an empty filter keeps everything.
func filterDNSZones(zones []client.DNSDomain, provider, cluster string) []client.DNSDomain {
	var kept []client.DNSDomain
	for _, zone := range zones {
		if provider != "" && !strings.EqualFold(zone.Provider, provider) {
			continue
		}
		if cluster != "" && !strings.EqualFold(stringValue(zone.ClusterName), cluster) &&
			stringValue(zone.ClusterID) != cluster {
			continue
		}
		kept = append(kept, zone)
	}
	return kept
}

func renderDNSZones(out io.Writer, zones []client.DNSDomain) {
	if len(zones) == 0 {
		_, _ = fmt.Fprintln(out, "No DNS zones.")
		return
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"NAME", "PROVIDER", "SCOPE", "CLUSTER", "STATE", "RECORDS", "EXTERNAL-DNS"})
	for _, zone := range zones {
		externalDNS := "no"
		if zone.ExternalDNS {
			externalDNS = "yes"
		}
		writer.AppendRow(table.Row{
			zone.Name, zone.Provider, zone.Scope, zoneClusterLabel(zone), zone.State, zone.RecordAccess, externalDNS,
		})
	}
	writer.Render()
}

func init() {
	registerStructuredOutputFlags(dnsZonesCmd)
	dnsZonesCmd.Flags().String("provider", "", "Only zones of this provider (ankra, ankra_cloud, avura, cloudflare, custom)")
	dnsZonesCmd.Flags().String("cluster", "", "Only zones of this cluster (name or id)")
	dnsCmd.AddCommand(dnsZonesCmd)
}
