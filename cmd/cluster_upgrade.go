package cmd

import (
	"fmt"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

type k8sVersionUpgrade func(clusterID, targetVersion string, force bool) (*client.UpgradeK8sVersionResult, error)

// upgradeFunctionForKind maps a cluster's kind (as returned by the backend) to
// the provider-specific Kubernetes version upgrade call. Only the cloud-managed
// kinds support Kubernetes upgrades; imported/ankra/sandbox clusters do not.
func upgradeFunctionForKind(kind string) (k8sVersionUpgrade, bool) {
	switch kind {
	case "hetzner":
		return apiClient.UpgradeHetznerK8sVersion, true
	case "ovh":
		return apiClient.UpgradeOvhK8sVersion, true
	case "upcloud":
		return apiClient.UpgradeUpcloudK8sVersion, true
	case "digitalocean":
		return apiClient.UpgradeDigitaloceanK8sVersion, true
	case "scaleway":
		return apiClient.UpgradeScalewayK8sVersion, true
	case "ankracloud":
		return apiClient.UpgradeAnkraCloudK8sVersion, true
	case "aws":
		return apiClient.UpgradeAwsK8sVersion, true
	case "proxmox":
		return apiClient.UpgradeProxmoxK8sVersion, true
	case "morpheus":
		return apiClient.UpgradeMorpheusK8sVersion, true
	default:
		return nil, false
	}
}

var clusterUpgradeForce bool

var clusterUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "upgrade <cluster_id|name> <target_version>",
	Short: "Upgrade the Kubernetes version of a cloud cluster",
	Long: `Upgrade the Kubernetes version on all nodes in a cloud cluster.

The cloud provider (Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, AWS, Proxmox VE, or
HPE Morpheus) is detected automatically from the cluster, so you do not need to
remember which provider it runs on. Both kubeadm and k3s clusters are
supported; list the available target versions with
'ankra cluster kubeadm-versions' or 'ankra cluster k3s-versions'.

Nodes upgrade one at a time (control plane first, then workers): each node is
cordoned, drained respecting PodDisruptionBudgets, upgraded, and gated on
being Ready at the target version before the rollout moves on. An etcd
snapshot is taken before the control plane upgrade. A drain blocked by a
PodDisruptionBudget aborts the rollout; pass --force to proceed anyway.
Downgrades and skipping minor versions are not supported.

The upgrade preflight runs first and is printed before anything changes (run it
alone with 'ankra cluster upgrade preflight'). A blocking check stops the upgrade
with exit code 8 and nothing changed; --force goes past only the
PodDisruptionBudget block, never the version, catalogue or restore-point checks.

This command does not ask for confirmation: the preflight is its gate. --yes is
accepted so a script that passes it by habit does not fail, and it changes
nothing; it does not go past a blocking check.

Examples:
  ankra cluster upgrade 0b7c4d0e-5f6a-4b8c-9d0e-1f2a3b4c5d6e v1.33.2         # kubeadm
  ankra cluster upgrade 0b7c4d0e-5f6a-4b8c-9d0e-1f2a3b4c5d6e v1.36.1+k3s1    # k3s`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		targetVersion := args[1]

		cluster, err := apiClient.GetClusterByID(clusterID)
		if err != nil {
			return fmt.Errorf("looking up cluster %q: %w", clusterID, err)
		}

		upgrade, supported := upgradeFunctionForKind(cluster.Kind)
		if !supported {
			return unsupportedClusterKindError(args[0], cluster.Kind, "Kubernetes version upgrades")
		}

		report, preflightError := apiClient.GetUpgradePreflight(cluster.Kind, clusterID, targetVersion)
		if preflightError != nil {
			if !upgradePreflightRouteAbsent(preflightError) {
				return fmt.Errorf("the upgrade preflight could not be run, so nothing was changed; "+
					"run 'ankra cluster upgrade preflight %s %s' to see why: %w", args[0], targetVersion, preflightError)
			}
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(),
				"The platform does not offer the upgrade preflight yet; upgrading with the platform's own checks only.")
		} else {
			printUpgradePreflight(cmd.OutOrStdout(), report)
			if upgradePreflightHolds(report, clusterUpgradeForce) {
				return withExitCode(exitBlocked, errUpgradePreflightBlocked)
			}
			if report.Verdict == client.UpgradePreflightVerdictBlocked && clusterUpgradeForce {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "--force goes past the PodDisruptionBudget block: the drain will ignore the budgets.")
			}
		}

		result, err := upgrade(clusterID, targetVersion, clusterUpgradeForce)
		if err != nil {
			return fmt.Errorf("upgrading Kubernetes version: %w", err)
		}

		previousVersion := "none"
		if result.PreviousVersion != nil {
			previousVersion = *result.PreviousVersion
		}
		fmt.Printf("Kubernetes version upgrade initiated.\n")
		fmt.Printf("  Provider:         %s\n", cluster.Kind)
		fmt.Printf("  Previous version: %s\n", previousVersion)
		fmt.Printf("  New version:      %s\n", text.FgGreen.Sprint(result.NewVersion))
		fmt.Printf("  Nodes affected:   %d\n", result.NodesAffected)
		if result.OperationID != nil && *result.OperationID != "" {
			fmt.Printf("  Operation:        %s\n", *result.OperationID)
			fmt.Printf("Follow progress with 'ankra cluster operations list %s --cluster %s'.\n",
				*result.OperationID, clusterID)
		}
		return nil
	},
})

func init() {
	clusterUpgradeCmd.Flags().BoolVar(&clusterUpgradeForce, "force", false,
		"proceed even when a node drain is blocked (bypasses PodDisruptionBudget failures and the preflight's PodDisruptionBudget block)")
	clusterUpgradeCmd.Flags().Bool("yes", false,
		"accepted for scripts; this command does not ask, and --yes does not go past a blocking preflight check")
	clusterCmd.AddCommand(clusterUpgradeCmd)
}

// upgradePreflightRouteAbsent reports whether a preflight error is a platform
// that predates the preflight (the router's own 404), the one failure the
// upgrade goes ahead after. The cluster was found just before, so a 404 here
// is the route, not the cluster.
func upgradePreflightRouteAbsent(preflightError error) bool {
	return isRouteAbsent(preflightError)
}
