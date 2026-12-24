package cmd

import (
	"fmt"
	"os"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var managedOptionsCmd = &cobra.Command{
	Use:   "options",
	Short: "List what a managed cluster create can choose from at a provider",
	Long: `List the locations, Kubernetes versions and node sizes a managed cluster
create can name at a provider and, on Ankra Cloud Kubernetes, the control plane
tiers with their fees. A tier marked early access is offered before general
availability.

--credential-id is optional with --provider ankracloud_k8s, which uses the
organisation's built-in Ankra Cloud credential. --region narrows the sizes to
one region.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		credentialID, _ := cmd.Flags().GetString("credential-id")
		if credentialID == "" && provider != client.ManagedK8sProviderAnkraCloudK8s {
			return withExitCode(exitUsage, fmt.Errorf("--credential-id is required with --provider %s", provider))
		}
		region, _ := cmd.Flags().GetString("region")

		result, optionsError := apiClient.GetManagedOptions(provider, credentialID, region)
		if optionsError != nil {
			return fmt.Errorf("listing managed cluster options: %w", optionsError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		printManagedOptions(result)
		return nil
	},
}

func printManagedOptions(result *client.ManagedOptionsResponse) {
	if len(result.Locations) > 0 {
		locationNames := make([]string, 0, len(result.Locations))
		for _, location := range result.Locations {
			locationNames = append(locationNames, location.Slug)
		}
		fmt.Printf("Locations: %s\n", strings.Join(locationNames, ", "))
	}
	if len(result.VersionOptions) > 0 {
		versionNames := make([]string, 0, len(result.VersionOptions))
		for _, version := range result.VersionOptions {
			if version.IsDefault {
				versionNames = append(versionNames, version.Version+" (default)")
				continue
			}
			versionNames = append(versionNames, version.Version)
		}
		fmt.Printf("Kubernetes versions: %s\n", strings.Join(versionNames, ", "))
	}

	if len(result.ControlPlanes) > 0 {
		fmt.Println("\nControl plane tiers:")
		tiersTable := newAnkraCloudTable()
		tiersTable.AppendHeader(table.Row{"Tier", "Replicas", "Monthly fee", "Notes"})
		for _, tier := range result.ControlPlanes {
			tiersTable.AppendRow(table.Row{
				tier.ControlPlane,
				tier.Replicas,
				formatManagedMonthlyFee(tier.FeeMonthly, result.PricingUnavailable),
				managedControlPlaneNotes(tier),
			})
		}
		tiersTable.Render()
	}

	if len(result.Sizes) > 0 {
		fmt.Println("\nNode sizes:")
		sizesTable := newAnkraCloudTable()
		sizesTable.AppendHeader(table.Row{"Size", "Region", "vCPU", "Memory (GB)", "Disk (GB)", "Monthly"})
		for _, size := range result.Sizes {
			sizesTable.AppendRow(table.Row{
				size.Slug,
				size.Region,
				optionalIntOrDash(size.VCPUs),
				optionalFloatOrDash(size.MemoryGB),
				optionalIntOrDash(size.DiskGB),
				optionalFloatOrDash(size.PriceMonthly),
			})
		}
		sizesTable.Render()
	}

	if result.PricingUnavailable {
		fmt.Fprintln(os.Stderr, text.FgYellow.Sprint("\nPricing is unavailable from the provider right now."))
	}
	if result.Incomplete {
		note := "\nThe provider's answer was incomplete"
		if len(result.IncompleteRegions) > 0 {
			note += " for regions: " + strings.Join(result.IncompleteRegions, ", ")
		}
		fmt.Fprintln(os.Stderr, text.FgYellow.Sprint(note))
	}
}

// managedControlPlaneNotes says which tier is the default, which is meant
// for production, which is early access, and the tier's own description.
func managedControlPlaneNotes(tier client.ManagedControlPlaneOption) string {
	notes := make([]string, 0, 4)
	if tier.EarlyAccess {
		notes = append(notes, "early access")
	}
	if tier.IsDefault {
		notes = append(notes, "default")
	}
	if tier.ProductionRecommended {
		notes = append(notes, "for production")
	} else {
		notes = append(notes, "not for production")
	}
	if tier.Description != "" {
		notes = append(notes, tier.Description)
	}
	return strings.Join(notes, "; ")
}

func formatManagedMonthlyFee(fee float64, isPricingUnavailable bool) string {
	if isPricingUnavailable {
		return "-"
	}
	if fee == 0 {
		return "none"
	}
	return fmt.Sprintf("%.2f", fee)
}

func optionalIntOrDash(value *int) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *value)
}

func optionalFloatOrDash(value *float64) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *value)
}

func init() {
	managedOptionsCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedOptionsCmd.Flags().String("credential-id", "", "Cloud credential ID (optional with --provider ankracloud_k8s)")
	managedOptionsCmd.Flags().String("region", "", "Narrow the node sizes to one region")
	_ = managedOptionsCmd.MarkFlagRequired("provider")

	managedCmd.AddCommand(managedOptionsCmd)
	registerStructuredOutputFlags(managedOptionsCmd)
}
