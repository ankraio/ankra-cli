package cmd

import (
	"fmt"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var managedControlPlaneCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "control-plane <cluster_id|name>",
	Short: "Move a managed cluster to another control plane tier",
	Long: `Move an Ankra Cloud managed cluster to another control plane tier.

  production    three replicas, keeps the Kubernetes API up through the loss of one
  development   one replica, no control plane fee, not for production

Going to development drops the control plane to one replica, so the Kubernetes
API is down whenever that replica is. The command asks before it sends that
change; --yes answers for you. 'ankra cluster managed options --provider
ankracloud_k8s' lists the tiers and their fees.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		if provider != client.ManagedK8sProviderAnkraCloudK8s {
			return withExitCode(exitUsage, fmt.Errorf("control plane tiers are only offered with --provider ankracloud_k8s, not %q", provider))
		}
		tier, _ := cmd.Flags().GetString("tier")
		tier = strings.ToLower(strings.TrimSpace(tier))
		if !slices.Contains(ankraCloudK8sControlPlanes, tier) {
			return withExitCode(exitUsage, fmt.Errorf("invalid --tier %q: must be development or production", tier))
		}
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		yes, _ := cmd.Flags().GetBool("yes")

		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			controlPlaneTierPrompt(clusterTarget(args[0], clusterID), tier), yes); confirmError != nil {
			return confirmError
		}

		result, changeError := apiClient.ChangeManagedControlPlane(provider, clusterID, client.ChangeManagedControlPlaneRequest{
			Tier:                         tier,
			ConfirmAvailabilityReduction: tier == client.ManagedControlPlaneTierDevelopment,
		})
		if changeError != nil {
			return fmt.Errorf("changing the control plane tier: %w", changeError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		appliedTier := result.Tier
		if appliedTier == "" {
			appliedTier = tier
		}
		fmt.Printf("Managed cluster %s move to the %s control plane started.\n", result.ClusterID, appliedTier)
		if result.OperationID != "" {
			fmt.Printf("Operation: %s (follow it with 'ankra cluster operations list %s')\n", result.OperationID, result.OperationID)
		} else {
			fmt.Println("The platform's answer named no operation to follow.")
		}
		return nil
	},
})

// controlPlaneTierPrompt is the question asked before a tier change. Going
// to development reduces availability, so that question says what is lost.
func controlPlaneTierPrompt(target string, tier string) string {
	if tier == client.ManagedControlPlaneTierDevelopment {
		return fmt.Sprintf("Move managed cluster %s to the development control plane? It runs one replica, so the Kubernetes API is down whenever that replica is. Not for production. [y/N]: ", target)
	}
	return fmt.Sprintf("Move managed cluster %s to the production control plane (three replicas, control plane fee applies)? [y/N]: ", target)
}

func init() {
	managedControlPlaneCmd.Flags().String("provider", string(client.ManagedK8sProviderAnkraCloudK8s), "Managed Kubernetes provider (only ankracloud_k8s offers control plane tiers)")
	managedControlPlaneCmd.Flags().String("tier", "", "Control plane tier: development or production")
	managedControlPlaneCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedControlPlaneCmd.MarkFlagRequired("tier")

	managedCmd.AddCommand(managedControlPlaneCmd)
	registerStructuredOutputFlags(managedControlPlaneCmd)
}
