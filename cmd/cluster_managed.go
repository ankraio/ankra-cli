package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var managedCmd = &cobra.Command{
	Use:   "managed",
	Short: "Manage cloud-managed Kubernetes clusters",
	Long:  "Create, delete, stop and start, scale node pools, and upgrade cloud-managed Kubernetes clusters on DOKS, UpCloud UKS, GKE, OVH MKS, AKS, EKS, Scaleway Kapsule, Ankra Cloud Kubernetes, and TransIP Kubernetes (closed beta: answers not found until the transip_provider feature flag is on for your organisation).",
}

var managedCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a managed Kubernetes cluster",
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		name, _ := cmd.Flags().GetString("name")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		if credentialID == "" && provider != client.ManagedK8sProviderAnkraCloudK8s {
			return withExitCode(exitUsage, fmt.Errorf("--credential-id is required with --provider %s", provider))
		}
		location, _ := cmd.Flags().GetString("location")
		kubeVersion, _ := cmd.Flags().GetString("kubernetes-version")
		nodePoolName, _ := cmd.Flags().GetString("node-pool-name")
		nodePoolSize, _ := cmd.Flags().GetString("node-pool-size")
		nodePoolCount, _ := cmd.Flags().GetInt("node-pool-count")
		gitopsCredentialName, _ := cmd.Flags().GetString("gitops-credential-name")
		gitopsRepository, _ := cmd.Flags().GetString("gitops-repository")
		gitopsBranch, _ := cmd.Flags().GetString("gitops-branch")

		autoscaling, autoscalingError := parseManagedAutoscalingFlags(cmd)
		if autoscalingError != nil {
			return autoscalingError
		}
		placement, placementError := parseManagedPoolPlacementFlags(cmd, provider, false)
		if placementError != nil {
			return placementError
		}
		aksOptions, aksError := parseAksOptionsFlags(cmd, provider)
		if aksError != nil {
			return aksError
		}

		request := client.CreateManagedClusterRequest{
			Name:         name,
			CredentialID: credentialID,
			Location:     location,
			NodePools: []client.ManagedClusterNodePoolRequest{
				{
					Name:                     nodePoolName,
					Size:                     nodePoolSize,
					Count:                    nodePoolCount,
					Autoscaling:              autoscaling,
					ManagedNodePoolPlacement: placement,
				},
			},
			Aks: aksOptions,
		}
		if devCluster, _ := cmd.Flags().GetBool("dev-cluster"); devCluster && provider == client.ManagedK8sProviderAnkraCloudK8s {
			if devClusterError := applyDevClusterFlags(cmd, &request); devClusterError != nil {
				return devClusterError
			}
		}
		if networkError := applyManagedNetworkOptionFlags(cmd, provider, &request); networkError != nil {
			return networkError
		}
		if kubeVersion != "" {
			request.KubernetesVersion = &kubeVersion
		}
		if gitopsCredentialName != "" {
			request.GitopsCredentialName = &gitopsCredentialName
		}
		if gitopsRepository != "" {
			request.GitopsRepository = &gitopsRepository
			if gitopsBranch != "" {
				request.GitopsBranch = &gitopsBranch
			}
		}

		environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
		if classificationError != nil {
			return classificationError
		}
		request.Environment = environment
		request.Criticality = criticality
		applyManagedBatteryFlags(cmd, &request)

		result, err := apiClient.CreateManagedCluster(provider, request)
		if err != nil {
			return fmt.Errorf("creating managed cluster: %w", withTransIPNotEnabledHint(provider, err))
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Managed %s cluster '%s' created successfully!\n", provider, result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if len(result.Warnings) > 0 {
			fmt.Println(text.FgYellow.Sprint("  Warnings:"))
			for _, warning := range result.Warnings {
				fmt.Printf("    - %s\n", warning.Message)
			}
		}
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

var managedDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "delete <cluster_id|name>",
	Short: "Delete a managed Kubernetes cluster",
	Long: `Delete a managed Kubernetes cluster: its control plane, node pools and
workloads are destroyed at the provider, and the cluster leaves Ankra.

To take the cluster out of Ankra and keep it running at the provider, use
` + "`ankra cluster managed disconnect`" + `.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}
		// Refuse a bad -o before anything is deleted, not after.
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		force, _ := cmd.Flags().GetBool("force")
		yes, _ := cmd.Flags().GetBool("yes")

		warnDeprovisionOrganisationRoles(cmd, clusterID, clusterTarget(args[0], clusterID))
		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete managed %s cluster %s? This destroys all cloud resources! [y/N]: ", provider, clusterTarget(args[0], clusterID)),
			yes); err != nil {
			return err
		}

		result, err := apiClient.DeprovisionManagedCluster(provider, clusterID, force)
		if err != nil {
			return fmt.Errorf("deleting managed cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Managed cluster deletion initiated!"))
		} else {
			fmt.Println("Managed cluster deletion requested with issues.")
		}
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		if result.ResourcesMarked > 0 {
			fmt.Printf("  Resources queued for deletion: %d\n", result.ResourcesMarked)
		}
		if len(result.Errors) > 0 {
			fmt.Println(text.FgYellow.Sprint("  Warnings:"))
			for _, warning := range result.Errors {
				fmt.Printf("    - %s\n", warning)
			}
		}
		return nil
	},
})

var managedDisconnectCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "disconnect <cluster_id|name>",
	Short: "Remove a managed cluster from Ankra and keep it running at the provider",
	Long: `Remove a managed Kubernetes cluster from Ankra and leave it running at the
provider, which keeps charging for it. It works for a cluster Ankra created and
for an imported one, and the cluster can be imported again with
` + "`ankra cluster managed import`" + `.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		// Refuse a bad -o before anything is disconnected, not after.
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		force, _ := cmd.Flags().GetBool("force")
		yes, _ := cmd.Flags().GetBool("yes")

		warnDeprovisionOrganisationRoles(cmd, clusterID, clusterTarget(args[0], clusterID))
		if promptError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Disconnect managed %s cluster %s from Ankra? It keeps running at the provider, which keeps charging for it. [y/N]: ",
				provider, clusterTarget(args[0], clusterID)),
			yes); promptError != nil {
			return promptError
		}

		result, disconnectError := apiClient.DisconnectManagedCluster(provider, clusterID, force)
		if disconnectError != nil {
			return fmt.Errorf("disconnecting managed cluster: %w", disconnectError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Managed cluster disconnect started. It keeps running at the provider."))
		} else {
			fmt.Println("Managed cluster disconnect requested with issues.")
		}
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		if len(result.Errors) > 0 {
			fmt.Println(text.FgYellow.Sprint("  Warnings:"))
			for _, warning := range result.Errors {
				fmt.Printf("    - %s\n", warning)
			}
		}
		return nil
	},
})

var managedNodePoolCmd = &cobra.Command{
	Use:   "node-pool",
	Short: "Manage managed cluster node pools",
}

var managedNodePoolAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "add <cluster_id|name>",
	Short: "Add a node pool to a managed cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		name, _ := cmd.Flags().GetString("name")
		size, _ := cmd.Flags().GetString("size")
		count, _ := cmd.Flags().GetInt("count")

		autoscaling, autoscalingError := parseManagedAutoscalingFlags(cmd)
		if autoscalingError != nil {
			return autoscalingError
		}
		placement, placementError := parseManagedPoolPlacementFlags(cmd, provider, true)
		if placementError != nil {
			return placementError
		}

		result, err := apiClient.AddManagedNodePool(provider, clusterID, client.AddManagedNodePoolRequest{
			Name:                     name,
			Size:                     size,
			Count:                    count,
			Autoscaling:              autoscaling,
			ManagedNodePoolPlacement: placement,
		})
		if err != nil {
			return fmt.Errorf("adding node pool: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Node pool %q added to cluster %s (count: %d)\n", result.NodePoolName, result.ClusterID, result.Count)
		return nil
	},
})

var managedNodePoolScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <node_pool_name>",
	Short: "Scale a managed cluster node pool",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		nodePoolName := args[1]
		count, _ := cmd.Flags().GetInt("count")

		result, err := apiClient.ScaleManagedNodePool(provider, clusterID, nodePoolName, count)
		if err != nil {
			return fmt.Errorf("scaling node pool: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Node pool %q scaled to %d nodes on cluster %s\n", result.NodePoolName, result.Count, result.ClusterID)
		return nil
	},
})

var managedNodePoolDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "delete <cluster_id|name> <node_pool_name>",
	Short: "Delete a managed cluster node pool",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		nodePoolName := args[1]
		yes, _ := cmd.Flags().GetBool("yes")

		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete node pool %q from cluster %s? [y/N]: ", nodePoolName, clusterTarget(args[0], clusterID)),
			yes); err != nil {
			return err
		}

		result, err := apiClient.DeleteManagedNodePool(provider, clusterID, nodePoolName)
		if err != nil {
			return fmt.Errorf("deleting node pool: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Node pool %q deleted from cluster %s\n", result.NodePoolName, result.ClusterID)
		return nil
	},
})

var managedNodePoolUpdateCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "update <cluster_id|name> <node_pool_name>",
	Short: "Update a managed cluster node pool",
	Long: `Update the node count or autoscaling settings of a managed cluster node
pool. Pass at least one of --count, --autoscaling, --autoscaling-min, or
--autoscaling-max; unspecified settings are left unchanged.

Pass --externally-managed on its own to hand the pool's node count to
something outside Ankra, such as a cluster autoscaler you run yourself. While
it is set, Ankra refuses to scale, update, replace or delete the pool;
--externally-managed=false hands it back.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		nodePoolName := args[1]

		var request client.UpdateManagedNodePoolRequest
		if cmd.Flags().Changed("count") {
			count, _ := cmd.Flags().GetInt("count")
			request.Count = &count
		}
		if cmd.Flags().Changed("autoscaling") {
			enabled, _ := cmd.Flags().GetBool("autoscaling")
			request.AutoscalingEnabled = &enabled
		}
		if cmd.Flags().Changed("autoscaling-min") {
			minCount, _ := cmd.Flags().GetInt("autoscaling-min")
			request.AutoscalingMin = &minCount
		}
		if cmd.Flags().Changed("autoscaling-max") {
			maxCount, _ := cmd.Flags().GetInt("autoscaling-max")
			request.AutoscalingMax = &maxCount
		}
		if cmd.Flags().Changed("externally-managed") {
			if request != (client.UpdateManagedNodePoolRequest{}) {
				return withExitCode(exitUsage, errors.New("--externally-managed must be passed on its own"))
			}
			isExternallyManaged, _ := cmd.Flags().GetBool("externally-managed")
			request.ExternallyManaged = &isExternallyManaged
		}
		if request == (client.UpdateManagedNodePoolRequest{}) {
			return withExitCode(exitUsage, errors.New("pass at least one of --count, --autoscaling, --autoscaling-min, --autoscaling-max, --externally-managed"))
		}

		result, err := apiClient.UpdateManagedNodePool(provider, clusterID, nodePoolName, request)
		if err != nil {
			return fmt.Errorf("updating node pool: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Node pool %q updated on cluster %s\n", result.NodePoolName, result.ClusterID)
		if result.Count != nil {
			fmt.Printf("  Count: %d\n", *result.Count)
		}
		if result.ExternallyManaged != nil {
			if *result.ExternallyManaged {
				fmt.Println("  Externally managed: yes (Ankra will refuse to change this pool)")
			} else {
				fmt.Println("  Externally managed: no")
			}
		}
		if result.AutoscalingEnabled != nil {
			if *result.AutoscalingEnabled {
				if result.AutoscalingMin != nil && result.AutoscalingMax != nil {
					fmt.Printf("  Autoscaling: enabled (min %d, max %d)\n", *result.AutoscalingMin, *result.AutoscalingMax)
				} else {
					fmt.Println("  Autoscaling: enabled")
				}
			} else {
				fmt.Println("  Autoscaling: disabled")
			}
		}
		return nil
	},
})

var managedStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop a managed cluster's compute",
	Long: `Stop a managed Kubernetes cluster's compute while keeping its configuration
so it can be started again later. Currently only AKS supports stopping and
starting managed clusters.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, stopError := apiClient.StopManagedCluster(provider, clusterID)
		if stopError != nil {
			return managedLifecycleError("stopping", stopError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("Managed cluster stop initiated."))
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.Status != "" {
			fmt.Printf("  Status: %s\n", result.Status)
		}
		return nil
	},
})

var managedStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped managed cluster",
	Long: `Start a stopped managed Kubernetes cluster. Currently only AKS supports
stopping and starting managed clusters.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, startError := apiClient.StartManagedCluster(provider, clusterID)
		if startError != nil {
			return managedLifecycleError("starting", startError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("Managed cluster start initiated."))
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.Status != "" {
			fmt.Printf("  Status: %s\n", result.Status)
		}
		return nil
	},
})

var managedUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "upgrade <cluster_id|name>",
	Short: "Upgrade a managed cluster Kubernetes version",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}

		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		version, _ := cmd.Flags().GetString("version")
		yes, _ := cmd.Flags().GetBool("yes")

		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Upgrade managed cluster %s to Kubernetes %s? [y/N]: ", clusterTarget(args[0], clusterID), version),
			yes); err != nil {
			return err
		}

		result, err := apiClient.UpgradeManagedK8sVersion(provider, clusterID, version)
		if err != nil {
			return fmt.Errorf("upgrading managed cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		// The platform answers once it has accepted the target and started
		// the upgrade, not once the provider finished it, so the answer says
		// it started and names the operation to follow.
		fmt.Printf("Managed cluster %s upgrade to Kubernetes %s started.\n", result.ClusterID, result.Version)
		if result.OperationID != "" {
			fmt.Printf("Operation: %s (follow it with 'ankra cluster operations list %s')\n", result.OperationID, result.OperationID)
		} else {
			// Only a platform older than the operation_id field answers
			// without one. The operation carries no cluster id, so no
			// cluster's operations listing can stand in for it.
			fmt.Println("The platform's answer named no operation to follow.")
		}
		return nil
	},
})

const managedProviderFlagHelp = "Managed Kubernetes provider (doks, uks, gke, ovh_mks, aks, eks, kapsule, ankracloud_k8s, transip)"

var managedDiscoverCmd = &cobra.Command{
	Use:   "discover",
	Short: "List managed clusters your credential can see at the provider",
	Long:  "List the managed Kubernetes clusters that already run in the provider account behind a credential, marking the ones already imported into Ankra.",
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}
		credentialID, _ := cmd.Flags().GetString("credential-id")

		result, err := apiClient.DiscoverManagedClusters(provider, credentialID)
		if err != nil {
			return fmt.Errorf("discovering managed clusters: %w", withTransIPNotEnabledHint(provider, err))
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		if len(result.Clusters) == 0 {
			fmt.Printf("No %s clusters found for this credential.\n", provider)
			return nil
		}
		for _, cluster := range result.Clusters {
			version := "-"
			if cluster.Version != nil {
				version = *cluster.Version
			}
			imported := ""
			if cluster.AlreadyImported {
				imported = "  " + text.FgGreen.Sprint("(already imported)")
			}
			fmt.Printf("%s%s\n", text.Bold.Sprint(cluster.Name), imported)
			fmt.Printf("  Provider cluster ID: %s\n", cluster.ProviderClusterID)
			fmt.Printf("  Location: %s   Version: %s   Status: %s   Nodes: %d\n",
				cluster.Location, version, cluster.Status, cluster.NodeCount)
		}
		if result.Incomplete {
			fmt.Printf("\nNote: discovery was incomplete for regions: %s\n",
				strings.Join(result.IncompleteRegions, ", "))
		}
		return nil
	},
}

var managedImportCmd = &cobra.Command{
	Use:   "import",
	Short: "Import an existing managed cluster into Ankra",
	Long:  "Adopt a managed Kubernetes cluster that already runs at the provider: Ankra fetches the kubeconfig through the provider API and installs the agent automatically, so there is nothing to run against the cluster.",
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, err := parseManagedProviderFlag(cmd)
		if err != nil {
			return err
		}
		credentialID, _ := cmd.Flags().GetString("credential-id")
		providerClusterID, _ := cmd.Flags().GetString("provider-cluster-id")
		name, _ := cmd.Flags().GetString("name")
		description, _ := cmd.Flags().GetString("description")

		request := client.ImportManagedClusterRequest{
			ProviderClusterID: providerClusterID,
			CredentialID:      credentialID,
		}
		if name != "" {
			request.Name = &name
		}
		if description != "" {
			request.Description = &description
		}

		environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
		if classificationError != nil {
			return classificationError
		}
		request.Environment = environment
		request.Criticality = criticality

		result, err := apiClient.ImportManagedCluster(provider, request)
		if err != nil {
			return fmt.Errorf("importing managed cluster: %w", withTransIPNotEnabledHint(provider, err))
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Managed %s cluster '%s' imported successfully!\n", provider, result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("  Provider cluster ID: %s\n", result.ProviderClusterID)
		fmt.Printf("\nThe agent installs automatically; the cluster flips online once it connects.\n")
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

func parseManagedProviderFlag(cmd *cobra.Command) (client.ManagedK8sProvider, error) {
	providerValue, _ := cmd.Flags().GetString("provider")
	switch strings.ToLower(strings.TrimSpace(providerValue)) {
	case "doks":
		return client.ManagedK8sProviderDoks, nil
	case "uks":
		return client.ManagedK8sProviderUks, nil
	case "gke":
		return client.ManagedK8sProviderGke, nil
	case "ovh_mks", "ovh-mks", "mks":
		return client.ManagedK8sProviderOvhMks, nil
	case "aks":
		return client.ManagedK8sProviderAks, nil
	case "eks":
		return client.ManagedK8sProviderEks, nil
	case "kapsule":
		return client.ManagedK8sProviderKapsule, nil
	case "ankracloud_k8s", "ankracloud-k8s", "ankra-cloud-k8s":
		return client.ManagedK8sProviderAnkraCloudK8s, nil
	case "transip":
		return client.ManagedK8sProviderTransIP, nil
	default:
		return "", fmt.Errorf("invalid provider %q: must be one of doks, uks, gke, ovh_mks, aks, eks, kapsule, ankracloud_k8s, transip", providerValue)
	}
}

// ankraCloudK8sOnlyFlags are the create flags that only Ankra Cloud
// Kubernetes reads.
var ankraCloudK8sOnlyFlags = []string{"network-cidr", "public-ipv4", "dev-cluster", "control-plane", "api-firewall", "api-allowed-network"}

// ankraCloudK8sControlPlanes are the control plane tiers --control-plane
// accepts.
var ankraCloudK8sControlPlanes = []string{"development", "production"}

// devClusterPoolName is the one node pool an Ankra Cloud dev cluster has.
const devClusterPoolName = "dev"

// applyManagedBatteryFlags sends --include-networking and --include-dns only
// when the user set them. The platform defaults both on, so an unset flag
// leaves the choice to it, and an older platform that predates the options
// receives exactly the request it always did.
func applyManagedBatteryFlags(cmd *cobra.Command, request *client.CreateManagedClusterRequest) {
	if cmd.Flags().Changed("include-networking") {
		includeNetworking, _ := cmd.Flags().GetBool("include-networking")
		request.IncludeNetworking = &includeNetworking
	}
	if cmd.Flags().Changed("include-dns") {
		includeDNS, _ := cmd.Flags().GetBool("include-dns")
		request.IncludeDNS = &includeDNS
	}
}

// applyDevClusterFlags shapes the request for an Ankra Cloud dev cluster:
// one node pool of exactly one node (named dev unless --node-pool-name says
// otherwise), no autoscaling and no network range, since the one server is
// the whole cluster and joins no network Ankra creates.
func applyDevClusterFlags(cmd *cobra.Command, request *client.CreateManagedClusterRequest) error {
	if cmd.Flags().Changed("node-pool-count") {
		if count, _ := cmd.Flags().GetInt("node-pool-count"); count != 1 {
			return withExitCode(exitUsage, fmt.Errorf("--dev-cluster is one server: --node-pool-count must be 1, not %d", count))
		}
	}
	if cmd.Flags().Changed("network-cidr") {
		return withExitCode(exitUsage, errors.New("--dev-cluster creates no network: omit --network-cidr"))
	}
	if cmd.Flags().Changed("private-network-id") {
		return withExitCode(exitUsage, errors.New("--dev-cluster joins no private network: omit --private-network-id"))
	}
	if cmd.Flags().Changed("autoscaling") {
		return withExitCode(exitUsage, errors.New("--dev-cluster is one server and cannot autoscale: omit --autoscaling"))
	}
	if cmd.Flags().Changed("control-plane") {
		return withExitCode(exitUsage, errors.New("--dev-cluster is one server with no managed control plane: omit --control-plane"))
	}
	if cmd.Flags().Changed("api-firewall") || cmd.Flags().Changed("api-allowed-network") {
		return withExitCode(exitUsage, errors.New("--dev-cluster takes no API firewall: omit --api-firewall and --api-allowed-network"))
	}
	pool := &request.NodePools[0]
	pool.Count = 1
	if !cmd.Flags().Changed("node-pool-name") {
		pool.Name = devClusterPoolName
	}
	return nil
}

// applyManagedNetworkOptionFlags reads the provider-specific network flags
// into the create request: Kapsule requires --private-network-id, Ankra Cloud
// Kubernetes takes it optionally with --network-cidr, --public-ipv4,
// --control-plane and the API firewall flags, and every other provider
// refuses all of them.
func applyManagedNetworkOptionFlags(cmd *cobra.Command, provider client.ManagedK8sProvider, request *client.CreateManagedClusterRequest) error {
	privateNetworkID, _ := cmd.Flags().GetString("private-network-id")
	if provider != client.ManagedK8sProviderAnkraCloudK8s {
		for _, flagName := range ankraCloudK8sOnlyFlags {
			if cmd.Flags().Changed(flagName) {
				return withExitCode(exitUsage, fmt.Errorf("--%s is only supported with --provider ankracloud_k8s, not %q", flagName, provider))
			}
		}
	}
	switch provider {
	case client.ManagedK8sProviderKapsule:
		if privateNetworkID == "" {
			return withExitCode(exitUsage, errors.New("--private-network-id is required with --provider kapsule"))
		}
		request.Kapsule = &client.KapsuleClusterOptions{PrivateNetworkID: privateNetworkID}
	case client.ManagedK8sProviderAnkraCloudK8s:
		networkCIDR, _ := cmd.Flags().GetString("network-cidr")
		if privateNetworkID != "" && networkCIDR != "" {
			return withExitCode(exitUsage, errors.New("--network-cidr sizes the network Ankra creates; omit it with --private-network-id"))
		}
		options := client.AnkraCloudK8sClusterOptions{}
		isSet := false
		if privateNetworkID != "" {
			options.PrivateNetworkID = &privateNetworkID
			isSet = true
		}
		if networkCIDR != "" {
			options.NetworkCIDR = &networkCIDR
			isSet = true
		}
		if cmd.Flags().Changed("public-ipv4") {
			publicIPv4, _ := cmd.Flags().GetBool("public-ipv4")
			options.PublicIPv4 = &publicIPv4
			isSet = true
		}
		if devCluster, _ := cmd.Flags().GetBool("dev-cluster"); devCluster {
			options.DevCluster = true
			isSet = true
		}
		if cmd.Flags().Changed("control-plane") {
			controlPlane, _ := cmd.Flags().GetString("control-plane")
			if !slices.Contains(ankraCloudK8sControlPlanes, controlPlane) {
				return withExitCode(exitUsage, fmt.Errorf("invalid --control-plane %q: must be development or production", controlPlane))
			}
			options.ControlPlane = controlPlane
			isSet = true
		}
		apiFirewall, apiFirewallError := parseManagedCreateAPIFirewallFlags(cmd)
		if apiFirewallError != nil {
			return apiFirewallError
		}
		if apiFirewall != nil {
			options.APIFirewall = apiFirewall
			isSet = true
		}
		if isSet {
			request.AnkraCloudK8s = &options
		}
	default:
		if privateNetworkID != "" {
			return withExitCode(exitUsage, fmt.Errorf("--private-network-id is only supported with --provider kapsule or ankracloud_k8s, not %q", provider))
		}
	}
	return nil
}

// parseManagedCreateAPIFirewallFlags reads --api-firewall and
// --api-allowed-network into the API firewall a new Ankra Cloud Kubernetes
// cluster starts with. nil when --api-firewall was not passed, which leaves
// the choice to the platform. Networks without --api-firewall are refused:
// they would be dropped, and the cluster would come up open to every address.
func parseManagedCreateAPIFirewallFlags(cmd *cobra.Command) (*client.ManagedAPIFirewall, error) {
	isEnabled, _ := cmd.Flags().GetBool("api-firewall")
	if cmd.Flags().Changed("api-allowed-network") && !isEnabled {
		return nil, withExitCode(exitUsage, errors.New(
			"--api-allowed-network lists the networks the API firewall lets through and does nothing without it: add --api-firewall"))
	}
	if !cmd.Flags().Changed("api-firewall") {
		return nil, nil
	}
	networks, networksError := parseAPIFirewallNetworksFlag(cmd, "api-allowed-network")
	if networksError != nil {
		return nil, networksError
	}
	return &client.ManagedAPIFirewall{Enabled: isEnabled, AllowedNetworks: networks}, nil
}

// parseManagedAutoscalingFlags reads the shared --autoscaling trio on
// node-pool-shaped commands. Bounds without --autoscaling, or --autoscaling
// without both bounds, are usage errors.
func parseManagedAutoscalingFlags(cmd *cobra.Command) (*client.ManagedNodePoolAutoscaling, error) {
	enabled, _ := cmd.Flags().GetBool("autoscaling")
	if !enabled {
		if cmd.Flags().Changed("autoscaling-min") || cmd.Flags().Changed("autoscaling-max") {
			return nil, withExitCode(exitUsage, errors.New("--autoscaling-min and --autoscaling-max require --autoscaling"))
		}
		return nil, nil
	}
	if !cmd.Flags().Changed("autoscaling-min") || !cmd.Flags().Changed("autoscaling-max") {
		return nil, withExitCode(exitUsage, errors.New("--autoscaling requires both --autoscaling-min and --autoscaling-max"))
	}
	minCount, _ := cmd.Flags().GetInt("autoscaling-min")
	maxCount, _ := cmd.Flags().GetInt("autoscaling-max")
	return &client.ManagedNodePoolAutoscaling{Enabled: true, MinCount: minCount, MaxCount: maxCount}, nil
}

// aksOnlyFlags are the create flags that only make sense with --provider
// aks; naming one with another provider is a usage error rather than a
// silently ignored flag.
var aksOnlyFlags = []string{"resource-group", "network-plugin", "sku-tier", "private-cluster", "vnet-subnet-id", "maintenance-window"}

// aksPlacementFlags are the pool placement flags the AKS lane accepts on the
// initial pool (create) and on node-pool add. TransIP takes --zone alone
// (parseTransIPPoolPlacementFlags).
var aksPlacementFlags = []string{"zone", "os-disk-type", "os-disk-size-gb", "spot", "spot-max-price"}

// transIPPlacementFlag is the one AKS placement flag TransIP has a
// counterpart for: the availability zone of a pool.
const transIPPlacementFlag = "zone"

// transIPRefusedPlacementFlags are the AKS placement flags TransIP has no
// counterpart for: it sizes the disk by the node size and sells no spot. It
// is aksPlacementFlags without transIPPlacementFlag, so a placement flag
// added for AKS is refused for TransIP until TransIP is taught it, rather
// than sent and ignored.
var transIPRefusedPlacementFlags = slices.DeleteFunc(slices.Clone(aksPlacementFlags), func(flagName string) bool {
	return flagName == transIPPlacementFlag
})

func refuseFlagsForProvider(cmd *cobra.Command, provider client.ManagedK8sProvider, flagNames []string) error {
	for _, flagName := range flagNames {
		if cmd.Flags().Lookup(flagName) != nil && cmd.Flags().Changed(flagName) {
			return withExitCode(exitUsage, fmt.Errorf("--%s is only supported with --provider aks, not %q", flagName, provider))
		}
	}
	return nil
}

// parseAksOptionsFlags reads the Azure control-plane flags into the aks
// options block. --maintenance-window takes "<Weekday>:<start-hour>:<hours>"
// (for example Saturday:22:4, UTC).
func parseAksOptionsFlags(cmd *cobra.Command, provider client.ManagedK8sProvider) (*client.AksClusterOptions, error) {
	if provider != client.ManagedK8sProviderAks {
		return nil, refuseFlagsForProvider(cmd, provider, aksOnlyFlags)
	}
	options := &client.AksClusterOptions{}
	touched := false
	if cmd.Flags().Changed("resource-group") {
		resourceGroup, _ := cmd.Flags().GetString("resource-group")
		options.ResourceGroup = &resourceGroup
		touched = true
	}
	if cmd.Flags().Changed("network-plugin") {
		networkPlugin, _ := cmd.Flags().GetString("network-plugin")
		if networkPlugin != "azure" && networkPlugin != "kubenet" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--network-plugin must be azure or kubenet, not %q", networkPlugin))
		}
		options.NetworkPlugin = networkPlugin
		touched = true
	}
	if cmd.Flags().Changed("sku-tier") {
		skuTier, _ := cmd.Flags().GetString("sku-tier")
		if skuTier != "Free" && skuTier != "Standard" && skuTier != "Premium" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--sku-tier must be Free, Standard or Premium, not %q", skuTier))
		}
		options.SkuTier = &skuTier
		touched = true
	}
	if cmd.Flags().Changed("private-cluster") {
		options.PrivateCluster, _ = cmd.Flags().GetBool("private-cluster")
		touched = true
	}
	if cmd.Flags().Changed("vnet-subnet-id") {
		subnetID, _ := cmd.Flags().GetString("vnet-subnet-id")
		options.VnetSubnetID = &subnetID
		touched = true
	}
	if cmd.Flags().Changed("maintenance-window") {
		rawWindow, _ := cmd.Flags().GetString("maintenance-window")
		window, windowError := parseAksMaintenanceWindow(rawWindow)
		if windowError != nil {
			return nil, windowError
		}
		options.MaintenanceWindow = window
		touched = true
	}
	if !touched {
		return nil, nil
	}
	return options, nil
}

func parseAksMaintenanceWindow(raw string) (*client.AksMaintenanceWindow, error) {
	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--maintenance-window must be <Weekday>:<start-hour>:<hours>, for example Saturday:22:4, not %q", raw))
	}
	var startHour, durationHours int
	if _, scanError := fmt.Sscanf(parts[1], "%d", &startHour); scanError != nil || startHour < 0 || startHour > 23 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--maintenance-window start hour must be 0-23, not %q", parts[1]))
	}
	if _, scanError := fmt.Sscanf(parts[2], "%d", &durationHours); scanError != nil || durationHours < 4 || durationHours > 24 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--maintenance-window duration must be 4-24 hours, not %q", parts[2]))
	}
	return &client.AksMaintenanceWindow{Day: parts[0], StartHour: startHour, DurationHours: durationHours}, nil
}

// parseManagedPoolPlacementFlags reads --zone, --os-disk-type,
// --os-disk-size-gb and (on node-pool add) --spot / --spot-max-price. The
// initial pool of a cluster is the AKS System pool, which cannot run on
// spot, so create does not register the spot flags.
func parseManagedPoolPlacementFlags(cmd *cobra.Command, provider client.ManagedK8sProvider, allowSpot bool) (client.ManagedNodePoolPlacement, error) {
	var placement client.ManagedNodePoolPlacement
	if provider == client.ManagedK8sProviderTransIP {
		return parseTransIPPoolPlacementFlags(cmd, provider)
	}
	if provider != client.ManagedK8sProviderAks {
		if cmd.Flags().Changed("zone") {
			return placement, withExitCode(exitUsage, fmt.Errorf("--zone is only supported with --provider aks or transip, not %q", provider))
		}
		return placement, refuseFlagsForProvider(cmd, provider, aksPlacementFlags)
	}
	if cmd.Flags().Changed("zone") {
		zone, _ := cmd.Flags().GetString("zone")
		placement.Zone = &zone
	}
	if cmd.Flags().Changed("os-disk-type") {
		diskType, _ := cmd.Flags().GetString("os-disk-type")
		if diskType != "Managed" && diskType != "Ephemeral" {
			return placement, withExitCode(exitUsage, fmt.Errorf("--os-disk-type must be Managed or Ephemeral, not %q", diskType))
		}
		placement.RootVolumeType = &diskType
	}
	if cmd.Flags().Changed("os-disk-size-gb") {
		diskSize, _ := cmd.Flags().GetInt("os-disk-size-gb")
		if diskSize < 30 {
			return placement, withExitCode(exitUsage, fmt.Errorf("--os-disk-size-gb must be at least 30, not %d", diskSize))
		}
		placement.RootVolumeSizeGB = &diskSize
	}
	if !allowSpot {
		return placement, nil
	}
	spot, _ := cmd.Flags().GetBool("spot")
	if cmd.Flags().Changed("spot-max-price") && !spot {
		return placement, withExitCode(exitUsage, errors.New("--spot-max-price requires --spot"))
	}
	if spot {
		placement.Spot = &client.ManagedNodePoolSpot{Enabled: true}
		if cmd.Flags().Changed("spot-max-price") {
			maxPrice, _ := cmd.Flags().GetFloat64("spot-max-price")
			if maxPrice <= 0 {
				return placement, withExitCode(exitUsage, fmt.Errorf("--spot-max-price must be greater than 0, not %v", maxPrice))
			}
			placement.Spot.MaxPrice = &maxPrice
		}
	}
	return placement, nil
}

// parseTransIPPoolPlacementFlags reads --zone for a TransIP node pool.
// TransIP places each node pool in one availability zone; a pool that names
// none takes the cluster's --location on create, and on node-pool add the
// zone the cluster's pools share (a cluster whose pools sit in several zones
// has to be told which).
func parseTransIPPoolPlacementFlags(cmd *cobra.Command, provider client.ManagedK8sProvider) (client.ManagedNodePoolPlacement, error) {
	var placement client.ManagedNodePoolPlacement
	if refusal := refuseFlagsForProvider(cmd, provider, transIPRefusedPlacementFlags); refusal != nil {
		return placement, refusal
	}
	if !cmd.Flags().Changed("zone") {
		return placement, nil
	}
	rawZone, _ := cmd.Flags().GetString("zone")
	zone := strings.TrimSpace(rawZone)
	if zone == "" || strings.ContainsAny(zone, ", ") {
		return placement, withExitCode(exitUsage, fmt.Errorf("--zone with --provider transip names one availability zone, for example ams0, not %q", rawZone))
	}
	placement.Zone = &zone
	return placement, nil
}

// managedLifecycleError decorates stop/start API refusals: when the backend
// answers that the provider cannot stop or start clusters, remind the user
// that only AKS currently supports it.
func managedLifecycleError(action string, apiError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(apiError, &unexpected) &&
		unexpected.StatusCode >= 400 && unexpected.StatusCode < 500 &&
		strings.Contains(strings.ToLower(unexpected.Error()), "support") {
		return fmt.Errorf("%s managed cluster: %w (only AKS currently supports managed cluster stop/start)", action, apiError)
	}
	return fmt.Errorf("%s managed cluster: %w", action, apiError)
}

func init() {
	managedCreateCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedCreateCmd.Flags().String("name", "", "Cluster name")
	registerClusterClassificationFlags(managedCreateCmd)
	managedCreateCmd.Flags().String("credential-id", "", "Cloud credential ID (optional with --provider ankracloud_k8s: Ankra uses the organisation's built-in Ankra Cloud credential)")
	managedCreateCmd.Flags().String("location", "", "Region or zone for the cluster (transip: the availability zone, e.g. ams0 or rtm0)")
	managedCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version (optional)")
	managedCreateCmd.Flags().String("node-pool-name", "workers", "Initial node pool name")
	managedCreateCmd.Flags().String("node-pool-size", "", "Initial node pool size/plan")
	managedCreateCmd.Flags().Int("node-pool-count", 2, "Initial node pool node count")
	managedCreateCmd.Flags().String("gitops-credential-name", "", "GitOps credential name (optional)")
	managedCreateCmd.Flags().String("gitops-repository", "", "GitOps repository URL (optional)")
	managedCreateCmd.Flags().String("gitops-branch", "master", "GitOps branch (optional)")
	managedCreateCmd.Flags().String("private-network-id", "", "Private network ID: required with --provider kapsule; optional with --provider ankracloud_k8s (default: Ankra creates ankra-<name>)")
	managedCreateCmd.Flags().String("network-cidr", "", "Ankra Cloud Kubernetes: CIDR of the network Ankra creates (server default 10.0.0.0/24)")
	managedCreateCmd.Flags().Bool("public-ipv4", true, "Ankra Cloud Kubernetes: give the API endpoint a public IPv4 address")
	managedCreateCmd.Flags().Bool("dev-cluster", false, "Ankra Cloud Kubernetes: create a dev cluster, one server that is control plane, node, load balancer and gateway, sized by --node-pool-size (development only, no control-plane fee)")
	managedCreateCmd.Flags().String("control-plane", "", "Control plane tier for an Ankra Cloud managed cluster: development (one replica, no control plane fee, you pay for the nodes only, not for production) or production (three replicas, the default)")
	managedCreateCmd.Flags().Bool("api-firewall", false, "Ankra Cloud Kubernetes: turn on the API firewall, so the Kubernetes API endpoint accepts connections only from the --api-allowed-network networks, the cluster's own nodes and Ankra (not with --dev-cluster; change it later with 'ankra cluster managed api-firewall set')")
	managedCreateCmd.Flags().StringSlice("api-allowed-network", nil, "Ankra Cloud Kubernetes: IPv4 or IPv6 address or CIDR the API firewall lets through (repeatable, or comma-separated; requires --api-firewall)")
	managedCreateCmd.Flags().Bool("include-networking", true, "Install the networking stack once the cluster's agent is online: Traefik behind the provider's load balancer, cert-manager and the letsencrypt-prod ClusterIssuer on the traefik class, so an ingress gets an HTTPS certificate with no stack of your own. An Ankra Cloud dev cluster keeps its bundled Traefik and gets cert-manager and the issuer only (default on; pass --include-networking=false to skip)")
	registerIncludeDNSFlag(managedCreateCmd)
	managedCreateCmd.Flags().Bool("autoscaling", false, "Enable autoscaling for the initial node pool")
	managedCreateCmd.Flags().Int("autoscaling-min", 0, "Minimum node count while autoscaling (requires --autoscaling)")
	managedCreateCmd.Flags().Int("autoscaling-max", 0, "Maximum node count while autoscaling (requires --autoscaling)")
	managedCreateCmd.Flags().String("resource-group", "", "AKS: existing resource group to adopt (default: Ankra creates and owns ankra-<name>)")
	managedCreateCmd.Flags().String("network-plugin", "", "AKS: network plugin, azure (default) or kubenet")
	managedCreateCmd.Flags().String("sku-tier", "", "AKS: control-plane tier, Free (default), Standard (uptime SLA) or Premium")
	managedCreateCmd.Flags().Bool("private-cluster", false, "AKS: private API server endpoint")
	managedCreateCmd.Flags().String("vnet-subnet-id", "", "AKS: ARM id of the subnet every node pool joins (default: AKS-managed VNet)")
	managedCreateCmd.Flags().String("maintenance-window", "", "AKS: planned maintenance window as <Weekday>:<start-hour>:<hours> in UTC, e.g. Saturday:22:4")
	managedCreateCmd.Flags().String("zone", "", "AKS: availability zone(s) for the initial pool, comma-separated (e.g. 1,2,3); TransIP: the one availability zone of the initial pool (default: --location)")
	managedCreateCmd.Flags().String("os-disk-type", "", "AKS: OS disk type for the initial pool, Managed or Ephemeral")
	managedCreateCmd.Flags().Int("os-disk-size-gb", 0, "AKS: OS disk size in GB for the initial pool (at least 30)")
	_ = managedCreateCmd.MarkFlagRequired("provider")
	_ = managedCreateCmd.MarkFlagRequired("name")
	_ = managedCreateCmd.MarkFlagRequired("location")
	_ = managedCreateCmd.MarkFlagRequired("node-pool-size")

	managedDeleteCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedDeleteCmd.Flags().Bool("force", false, "Force delete even when cluster is in a non-idle state")
	managedDeleteCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedDeleteCmd.MarkFlagRequired("provider")

	managedDisconnectCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedDisconnectCmd.Flags().Bool("force", false, "Disconnect even when the cluster is in a non-idle state")
	managedDisconnectCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedDisconnectCmd.MarkFlagRequired("provider")

	managedNodePoolAddCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedNodePoolAddCmd.Flags().String("name", "", "Node pool name")
	managedNodePoolAddCmd.Flags().String("size", "", "Node pool size/plan")
	managedNodePoolAddCmd.Flags().Int("count", 1, "Node count")
	managedNodePoolAddCmd.Flags().Bool("autoscaling", false, "Enable autoscaling for the node pool")
	managedNodePoolAddCmd.Flags().Int("autoscaling-min", 0, "Minimum node count while autoscaling (requires --autoscaling)")
	managedNodePoolAddCmd.Flags().Int("autoscaling-max", 0, "Maximum node count while autoscaling (requires --autoscaling)")
	managedNodePoolAddCmd.Flags().String("zone", "", "AKS: availability zone(s), comma-separated (e.g. 1,2,3); TransIP: the pool's one availability zone (default: the zone the cluster's pools share)")
	managedNodePoolAddCmd.Flags().String("os-disk-type", "", "AKS: OS disk type, Managed or Ephemeral")
	managedNodePoolAddCmd.Flags().Int("os-disk-size-gb", 0, "AKS: OS disk size in GB (at least 30)")
	managedNodePoolAddCmd.Flags().Bool("spot", false, "AKS: run the pool on spot capacity (never the cluster's first pool)")
	managedNodePoolAddCmd.Flags().Float64("spot-max-price", 0, "AKS: hourly spot price cap in USD (requires --spot; default: up to the on-demand price)")
	_ = managedNodePoolAddCmd.MarkFlagRequired("provider")
	_ = managedNodePoolAddCmd.MarkFlagRequired("name")
	_ = managedNodePoolAddCmd.MarkFlagRequired("size")

	managedNodePoolScaleCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedNodePoolScaleCmd.Flags().Int("count", 0, "Target node count")
	_ = managedNodePoolScaleCmd.MarkFlagRequired("provider")
	_ = managedNodePoolScaleCmd.MarkFlagRequired("count")

	managedNodePoolDeleteCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedNodePoolDeleteCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedNodePoolDeleteCmd.MarkFlagRequired("provider")

	managedNodePoolUpdateCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedNodePoolUpdateCmd.Flags().Int("count", 0, "Target node count")
	managedNodePoolUpdateCmd.Flags().Bool("autoscaling", false, "Enable (true) or disable (false) autoscaling")
	managedNodePoolUpdateCmd.Flags().Int("autoscaling-min", 0, "Minimum node count while autoscaling")
	managedNodePoolUpdateCmd.Flags().Int("autoscaling-max", 0, "Maximum node count while autoscaling")
	managedNodePoolUpdateCmd.Flags().Bool("externally-managed", false, "Hand the pool's node count to something outside Ankra (true) or take it back (false); pass on its own")
	_ = managedNodePoolUpdateCmd.MarkFlagRequired("provider")

	managedStopCmd.Flags().String("provider", "", managedProviderFlagHelp)
	_ = managedStopCmd.MarkFlagRequired("provider")

	managedStartCmd.Flags().String("provider", "", managedProviderFlagHelp)
	_ = managedStartCmd.MarkFlagRequired("provider")

	managedUpgradeCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedUpgradeCmd.Flags().String("version", "", "Target Kubernetes version")
	managedUpgradeCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	_ = managedUpgradeCmd.MarkFlagRequired("provider")
	_ = managedUpgradeCmd.MarkFlagRequired("version")

	managedDiscoverCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedDiscoverCmd.Flags().String("credential-id", "", "Cloud credential ID")
	_ = managedDiscoverCmd.MarkFlagRequired("provider")
	_ = managedDiscoverCmd.MarkFlagRequired("credential-id")

	managedImportCmd.Flags().String("provider", "", managedProviderFlagHelp)
	managedImportCmd.Flags().String("credential-id", "", "Cloud credential ID")
	managedImportCmd.Flags().String("provider-cluster-id", "", "Provider-side cluster ID (from discover)")
	managedImportCmd.Flags().String("name", "", "Name for the cluster in Ankra (defaults to the provider-side name)")
	registerClusterClassificationFlags(managedImportCmd)
	managedImportCmd.Flags().String("description", "", "Description for the cluster in Ankra (optional)")
	_ = managedImportCmd.MarkFlagRequired("provider")
	_ = managedImportCmd.MarkFlagRequired("credential-id")
	_ = managedImportCmd.MarkFlagRequired("provider-cluster-id")

	managedNodePoolCmd.AddCommand(managedNodePoolAddCmd, managedNodePoolScaleCmd, managedNodePoolDeleteCmd, managedNodePoolUpdateCmd)
	managedCmd.AddCommand(managedCreateCmd, managedDeleteCmd, managedDisconnectCmd, managedNodePoolCmd, managedUpgradeCmd, managedStopCmd, managedStartCmd, managedDiscoverCmd, managedImportCmd)
	clusterCmd.AddCommand(managedCmd)

	registerStructuredOutputFlags(managedCreateCmd, managedDeleteCmd, managedDisconnectCmd, managedNodePoolAddCmd, managedNodePoolScaleCmd, managedNodePoolDeleteCmd, managedNodePoolUpdateCmd, managedUpgradeCmd, managedStopCmd, managedStartCmd, managedDiscoverCmd, managedImportCmd)
}
