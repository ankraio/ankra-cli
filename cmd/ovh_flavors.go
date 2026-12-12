package cmd

// ankra cluster ovh flavors (ankra-ujbj6s.2): the live OVH flavor catalogue
// over GET /api/v1/clusters/ovh/flavors. Before it existed the CLI had no way
// to list the flavor names 'ovh create', the node groups, the control plane
// and the bastion take, and on 2026-12-11 a cluster's flavors were picked
// from an offline catalogue snapshot with availability unknown.

import (
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// ovhFlavorsCatalogCommand is how the other OVH commands' help names this
// listing.
const ovhFlavorsCatalogCommand = "ankra cluster ovh flavors --credential-id <id> --region <region>"

var ovhFlavorsCmd = &cobra.Command{
	Use:   "flavors --credential-id <id> --region <region>",
	Short: "List the OVH instance flavors a credential's project offers in a region",
	Long: `List the OVH instance flavors the credential's OVH project offers in one region,
read live from OVH: the names the *-flavor-id flags of 'ankra cluster ovh
create' take, and the instance types of 'ankra cluster node-group add|upgrade',
'ankra cluster ovh control-plane set-instance-type' and
'ankra cluster ovh bastion resize' on an OVH cluster.

Each row shows the flavor's vCPUs, memory, disk, whether its vCPUs are
shared or dedicated, the CPU OVH documents for its family and that CPU's
x86-64 level (v3 and up have AVX2), whether OVH reports it in stock in the
region, and its monthly EUR list price from OVH's public catalogue. "-" means
OVH documents or prices nothing for it. --available-only hides
the flavors OVH reports out of stock, in the table and in -o json|yaml alike.

A region the project has not activated lists no flavors. List the project's
regions with 'ankra cluster ovh regions --credential-id <id>'.`,
	Example: `  ankra cluster ovh flavors --credential-id <id> --region GRA11
  ankra cluster ovh flavors --credential-id <id> --region EU-WEST-PAR --available-only
  ankra cluster ovh flavors --credential-id <id> --region GRA11 -o json`,
	Args: cobra.NoArgs,
	RunE: func(command *cobra.Command, arguments []string) error {
		format, formatError := structuredFormatFromFlags(command)
		if formatError != nil {
			return formatError
		}
		credentialID, credentialError := requiredProviderFlag(command, "credential-id",
			"the OVH credential whose project is read ('ankra credentials ovh list')")
		if credentialError != nil {
			return credentialError
		}
		region, regionError := requiredProviderFlag(command, "region",
			"the OVH region to list, for example GRA11 ('ankra cluster ovh regions --credential-id <id>')")
		if regionError != nil {
			return regionError
		}
		availableOnly, _ := command.Flags().GetBool("available-only")

		ctx, cancel := hostedLogsContext(command)
		defer cancel()
		result, listError := apiClient.ListOvhFlavors(ctx, credentialID, region)
		if listError != nil {
			return fmt.Errorf("listing OVH flavors in %s: %w", region, listError)
		}
		listed := filterOvhFlavors(result.Flavors, availableOnly)
		if format != outputDefault {
			return encodeStructured(command.OutOrStdout(), format, client.OvhFlavorList{Flavors: listed})
		}
		printOvhFlavors(command.OutOrStdout(), region, listed, len(result.Flavors), availableOnly)
		return nil
	},
}

// filterOvhFlavors keeps the flavors OVH reports in stock when availableOnly
// is set, and every flavor otherwise. It never answers nil.
func filterOvhFlavors(flavors []client.OvhFlavor, availableOnly bool) []client.OvhFlavor {
	listed := make([]client.OvhFlavor, 0, len(flavors))
	for _, flavor := range flavors {
		if availableOnly && !flavor.Available {
			continue
		}
		listed = append(listed, flavor)
	}
	return listed
}

func printOvhFlavors(out io.Writer, region string, flavors []client.OvhFlavor, total int, availableOnly bool) {
	if len(flavors) == 0 {
		if total > 0 && availableOnly {
			_, _ = fmt.Fprintf(out, "OVH reports none of the %d flavors in %s in stock. Drop --available-only to see them.\n", total, region)
			return
		}
		_, _ = fmt.Fprintf(out, "No flavors in %s for this credential. OVH lists none for a region the project has not activated; "+
			"list the project's regions with 'ankra cluster ovh regions --credential-id <id>'.\n", region)
		return
	}
	flavorTable := table.NewWriter()
	flavorTable.SetOutputMirror(out)
	flavorTable.SetStyle(table.StyleRounded)
	flavorTable.AppendHeader(table.Row{"Flavor", "vCPU", "RAM (GiB)", "Disk (GB)", "CPU type", "CPU", "X86", "In stock", "EUR/month"})
	for _, flavor := range flavors {
		flavorTable.AppendRow(table.Row{
			flavor.Name, flavor.Vcpus, formatOvhFlavorRAM(flavor.RAMMB), flavor.DiskGB,
			valueOrDash(flavor.CPUType), documentedCPUName(flavor.CPUVendor, flavor.CPUModel), x86LevelLabel(flavor.X86_64Level),
			yesNo(flavor.Available), formatMonthlyEUR(flavor.PriceMonthly),
		})
	}
	flavorTable.Render()
	if availableOnly && total > len(flavors) {
		_, _ = fmt.Fprintf(out, "%d flavor(s) OVH reports out of stock in %s are hidden by --available-only.\n", total-len(flavors), region)
	}
}

// formatOvhFlavorRAM renders the platform's mebibytes as GiB, the unit OVH
// sizes its flavors in.
func formatOvhFlavorRAM(mebibytes int) string {
	gibibytes := float64(mebibytes) / 1024
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", gibibytes), "0"), ".")
}

// formatMonthlyEUR renders a monthly EUR list price, "-" when the provider's
// catalogue does not price the item: an unpriced flavor is not a free one.
func formatMonthlyEUR(price *float64) string {
	if price == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *price)
}

func init() {
	ovhFlavorsCmd.Flags().String("credential-id", "", "OVH API credential ID (required)")
	ovhFlavorsCmd.Flags().String("region", "", "OVH region to list, e.g. GRA11 (required; see 'ankra cluster ovh regions')")
	ovhFlavorsCmd.Flags().Bool("available-only", false, "Show only the flavors OVH reports in stock in the region")
	registerStructuredOutputFlags(ovhFlavorsCmd)
	ovhCmd.AddCommand(ovhFlavorsCmd)
}
