package cmd

import (
	"fmt"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var managedStatusCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "status <cluster_id|name>",
	Short: "Show a managed cluster's status at the provider",
	Long: `Show a managed cluster's status at the provider: its state, Kubernetes
version, API endpoint and node pools.

On Ankra Cloud a cluster whose control plane waits for room to spread its
replicas shows a Placement section: the state, since when, why, and how the
wait is billed. An Ankra Cloud cluster also shows its API firewall: whether it
is on and which networks reach the Kubernetes API ('ankra cluster managed
api-firewall set' changes it).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, statusError := apiClient.GetManagedClusterStatus(provider, clusterID)
		if statusError != nil {
			return fmt.Errorf("reading managed cluster status: %w", statusError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		printManagedClusterStatus(result)
		return nil
	},
})

func printManagedClusterStatus(result *client.ManagedClusterStatusResponse) {
	fmt.Printf("Cluster ID: %s\n", result.ClusterID)
	fmt.Printf("  Provider cluster ID: %s\n", result.ProviderClusterID)
	fmt.Printf("  Status: %s\n", result.Status)
	fmt.Printf("  Version: %s\n", valueOrDash(result.Version))
	fmt.Printf("  Endpoint: %s\n", valueOrDash(result.Endpoint))
	if result.APIFirewall != nil {
		fmt.Printf("  API firewall: %s\n", managedAPIFirewallSummary(*result.APIFirewall))
	}
	if result.CNI != nil && *result.CNI != "" {
		fmt.Printf("  CNI: %s\n", *result.CNI)
	}
	if len(result.NodePools) > 0 {
		fmt.Println("  Node pools:")
		for _, pool := range result.NodePools {
			fmt.Printf("    %s  size %s  count %d\n", pool.Name, pool.Size, pool.Count)
		}
	}
	printManagedClusterPlacement(result.Placement)
}

// printManagedClusterPlacement prints the placement section. It prints
// nothing for a platform or provider that reports no placement.
func printManagedClusterPlacement(placement *client.ManagedClusterPlacement) {
	if placement == nil || placement.State == "" {
		return
	}
	fmt.Println("  Placement:")
	fmt.Printf("    State: %s\n", managedPlacementStateLabel(placement.State))
	if placement.Since != nil && *placement.Since != "" {
		fmt.Printf("    Since: %s (%s)\n", *placement.Since, formatTimeAgo(*placement.Since))
	}
	if len(placement.Reasons) > 0 {
		fmt.Printf("    Why: %s\n", strings.Join(placement.Reasons, "; "))
	}
	if placement.BillingNote != nil && *placement.BillingNote != "" {
		fmt.Printf("    Billing: %s\n", *placement.BillingNote)
	}
}

// managedPlacementStateLabel words a placement state for a person; an
// unknown state from a newer platform is shown as it came.
func managedPlacementStateLabel(state string) string {
	switch state {
	case "placed":
		return "placed"
	case "pending_spread":
		return "waiting for room to spread the control plane replicas"
	case "spreading":
		return "spreading the control plane replicas"
	default:
		return state
	}
}

func init() {
	managedStatusCmd.Flags().String("provider", "", managedProviderFlagHelp)
	_ = managedStatusCmd.MarkFlagRequired("provider")

	managedCmd.AddCommand(managedStatusCmd)
	registerStructuredOutputFlags(managedStatusCmd)
}
