package cmd

import (
	"fmt"
	"strconv"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var digitaloceanCmd = &cobra.Command{
	Use:     "digitalocean",
	Aliases: []string{"do"},
	Short:   "Manage DigitalOcean clusters",
	Long: providerGroupLong(`Create DigitalOcean clusters, read the DigitalOcean catalog a create needs,
stop and start a cluster, and manage its bastion, control plane, etcd
members, nodes and OS patches.`, true),
}

var digitaloceanCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new DigitalOcean cluster",
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
		region, _ := cmd.Flags().GetString("region")
		networkIPRange, _ := cmd.Flags().GetString("network-ip-range")
		bastionSize, _ := cmd.Flags().GetString("bastion-size")
		bastionAllowedIPs, _ := cmd.Flags().GetStringSlice("bastion-allowed-ips")
		isBastionSSHRestricted, _ := cmd.Flags().GetBool("bastion-ssh-restricted")
		cpCount, _ := cmd.Flags().GetInt("control-plane-count")
		cpSize, _ := cmd.Flags().GetString("control-plane-size")
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		workerSize, _ := cmd.Flags().GetString("worker-size")
		distribution, _ := cmd.Flags().GetString("distribution")
		kubeVersion, _ := cmd.Flags().GetString("kubernetes-version")
		etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
		etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
		etcdSize, _ := cmd.Flags().GetString("etcd-size")
		externalCloudProvider, includeNetworking, err := resolveCloudProviderNetworking(cmd)
		if err != nil {
			return err
		}
		gatewayAPI, err := resolveGatewayAPI(cmd, includeNetworking)
		if err != nil {
			return err
		}
		includeDNS, _ := cmd.Flags().GetBool("include-dns")
		cni, _ := cmd.Flags().GetString("cni")
		cniFeatures, err := cniFeaturesFromFlags(cmd)
		if err != nil {
			return err
		}
		k3sDisabledComponents, err := k3sDisabledComponentsFromFlags(cmd, distribution)
		if err != nil {
			return err
		}
		nodeGroups, err := createNodeGroupsFromFlags(cmd, digitaloceanNodeGroupRules, distribution)
		if err != nil {
			return err
		}
		if err := checkCreateWorkers(cmd, digitaloceanNodeGroupRules, nodeGroups, distribution); err != nil {
			return err
		}
		gitops, err := createGitopsSourceFromFlags(cmd)
		if err != nil {
			return err
		}

		req := client.CreateDigitaloceanClusterRequest{
			Name:                  name,
			CredentialID:          credentialID,
			SSHKeyCredentialID:    sshKeyCredentialID,
			Region:                region,
			NetworkIPRange:        networkIPRange,
			BastionSize:           bastionSize,
			BastionAllowedIPs:     bastionAllowedIPs,
			BastionSSHRestricted:  isBastionSSHRestricted,
			ControlPlaneCount:     cpCount,
			ControlPlaneSize:      cpSize,
			WorkerCount:           workerCount,
			WorkerSize:            workerSize,
			Distribution:          distribution,
			EtcdTopology:          etcdTopology,
			EtcdNodeCount:         etcdNodeCount,
			EtcdSize:              etcdSize,
			ExternalCloudProvider: externalCloudProvider,
			IncludeNetworking:     includeNetworking,
			GatewayAPI:            gatewayAPI,
			IncludeDNS:            includeDNS,
		}
		if kubeVersion != "" {
			req.KubernetesVersion = &kubeVersion
		}
		req.Description = createDescriptionFromFlags(cmd)
		req.CNI = cni
		req.CNIFeatures = cniFeatures
		req.K3sDisabledComponents = k3sDisabledComponents
		if len(nodeGroups) > 0 {
			// The groups are the workers: the default pool's fields are
			// cleared so the request says one thing.
			req.NodeGroups = addNodeGroupRequests(nodeGroups)
			req.WorkerCount = 0
			req.WorkerSize = ""
		}
		req.GitopsCredentialName, req.GitopsRepository, req.GitopsBranch = gitops.CredentialName, gitops.Repository, gitops.Branch
		req.GitopsProvider, req.GitopsWorkspace, req.GitopsRepoSlug = gitops.Provider, gitops.Workspace, gitops.RepoSlug

		environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
		if classificationError != nil {
			return classificationError
		}
		req.Environment = environment
		req.Criticality = criticality

		if isCreatePreflight(cmd) {
			return runCreatePreflight(cmd, "DigitalOcean", func() (*client.CreatePreflightResult, error) {
				return apiClient.PreflightDigitaloceanCluster(req)
			})
		}
		printCreationEstimate(cmd, req)
		result, err := apiClient.CreateDigitaloceanCluster(req)
		if err != nil {
			return fmt.Errorf("creating DigitalOcean cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("DigitalOcean cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

// digitaloceanPreflightCmd runs the DigitalOcean create's checks over the create's own
// flags and request, without creating anything.
var digitaloceanPreflightCmd = newCreatePreflightCommand(digitaloceanCreateCmd, "DigitalOcean",
	"the request's shape, the organisation's billing standing, whether the region can create every Droplet size the cluster uses, the Kubernetes version, the cluster name, the credential, the SSH key and the CNI features")

var digitaloceanDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Deprovision a DigitalOcean cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		yes, _ := cmd.Flags().GetBool("yes")

		force, _ := cmd.Flags().GetBool("force")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindDigitalocean, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}
		warning := "This deletes all its servers, networks and SSH keys!"
		if force {
			warning = "This deletes all its servers, networks, SSH keys and load balancers!"
		}
		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision DigitalOcean cluster %s? %s [y/N]: ", clusterTarget(args[0], clusterID), warning),
			yes); err != nil {
			return err
		}

		result, err := apiClient.DeprovisionDigitaloceanCluster(clusterID,
			client.DeprovisionOptions{Force: force, AcceptVolumeDataLoss: acceptsVolumeDataLoss})
		if err != nil {
			return fmt.Errorf("deprovisioning cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("DigitalOcean cluster deprovision initiated!"))
		} else {
			fmt.Println("Cluster deprovision requested with issues.")
		}

		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		return nil
	},
})

var digitaloceanStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop a DigitalOcean cluster",
	Long:  "Stop a DigitalOcean cluster's compute while keeping its configuration so it can be started again later.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		force, _ := cmd.Flags().GetBool("force")
		stopMode, modeError := stopModeFlag(cmd)
		if modeError != nil {
			return modeError
		}
		stopOptions := client.StopClusterOptions{Force: force, PreserveState: preserveStateFlag(cmd), Mode: stopMode}

		result, err := apiClient.StopDigitaloceanCluster(clusterID, stopOptions)
		if err != nil {
			return fmt.Errorf("stopping cluster: %w", err)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("DigitalOcean cluster stop initiated."))
		} else {
			fmt.Println("Cluster stop request submitted.")
		}
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		printStopStateOutcome(result.StatePreserved, result.StateSnapshot, result.Message, result.StopMode)
		return nil
	},
})

var digitaloceanStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped DigitalOcean cluster",
	Long:  "Start (re-provision) a stopped DigitalOcean cluster. Use --scope control_plane to bring up only the control plane.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		scope, _ := cmd.Flags().GetString("scope")
		if scope != "all" && scope != "control_plane" {
			return fmt.Errorf("invalid --scope %q: must be 'all' or 'control_plane'", scope)
		}

		result, err := apiClient.StartDigitaloceanCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(cmd), RestoreSnapshotID: restoreSnapshotIDFlag(cmd), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(cmd)})
		if err != nil {
			return fmt.Errorf("starting cluster: %w", err)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("DigitalOcean cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

var digitaloceanWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for a DigitalOcean cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetDigitaloceanWorkerCount(clusterID)
		if err != nil {
			return fmt.Errorf("fetching worker count: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("Worker Count: %d\n", result.WorkerCount)
		fmt.Printf("  Min: %d\n", result.Min)
		fmt.Printf("  Max: %d\n", result.Max)
		return nil
	},
})

var digitaloceanScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <worker_count>",
	Short: "Scale workers for a DigitalOcean cluster",
	Long:  "Scale the number of worker nodes up or down for a DigitalOcean cluster.",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		workerCount, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid worker count: %w", err)
		}

		result, err := apiClient.ScaleDigitaloceanWorkers(clusterID, workerCount, client.DrainOptions{})
		if err != nil {
			return fmt.Errorf("scaling workers: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		if result.PreviousCount == result.NewCount {
			fmt.Printf("Worker count is already %d, no changes needed.\n", result.NewCount)
		} else if result.NewCount > result.PreviousCount {
			fmt.Printf("Scaling %s from %d to %d workers.\n",
				text.FgGreen.Sprint("up"), result.PreviousCount, result.NewCount)
		} else {
			fmt.Printf("Scaling %s from %d to %d workers.\n",
				text.FgYellow.Sprint("down"), result.PreviousCount, result.NewCount)
		}
		return nil
	},
})

var digitaloceanK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for a DigitalOcean cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetDigitaloceanK8sVersion(clusterID)
		if err != nil {
			return fmt.Errorf("fetching Kubernetes version: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		version := "not set (using latest stable)"
		if result.CurrentVersion != nil {
			version = *result.CurrentVersion
		}
		fmt.Printf("Kubernetes Version: %s\n", version)
		fmt.Printf("  Distribution: %s\n", result.Distribution)
		return nil
	},
})

var digitaloceanUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:        "upgrade <cluster_id|name> <target_version>",
	Short:      "Upgrade Kubernetes version for a DigitalOcean cluster",
	Long:       "Upgrade the Kubernetes version on all nodes in a DigitalOcean cluster. This deprecated form always runs the safe non-forced rollout; use `ankra cluster upgrade` for --force (PodDisruptionBudget override) and operation progress tracking.",
	Deprecated: "use `ankra cluster upgrade <cluster_id> <target_version>` instead; the cloud provider is detected automatically.",
	Args:       cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		targetVersion := args[1]

		result, err := apiClient.UpgradeDigitaloceanK8sVersion(clusterID, targetVersion, false)
		if err != nil {
			return fmt.Errorf("upgrading Kubernetes version: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		prev := "none"
		if result.PreviousVersion != nil {
			prev = *result.PreviousVersion
		}
		fmt.Printf("Kubernetes version upgrade initiated.\n")
		fmt.Printf("  Previous version: %s\n", prev)
		fmt.Printf("  New version:      %s\n", text.FgGreen.Sprint(result.NewVersion))
		fmt.Printf("  Nodes affected:   %d\n", result.NodesAffected)
		return nil
	},
})

var digitaloceanNodeGroupCmd = &cobra.Command{
	Use:   "node-group",
	Short: "Manage node groups for a DigitalOcean cluster",
	Long:  "List, add, scale, upgrade, and delete node groups.",
}

var digitaloceanNodeGroupListCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "list [cluster_id|name]",
	Short: "List node groups",
	Args:  nodeGroupListArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, clusterID, resolveError := resolveOptionalClusterArg(cmd, args)
		if resolveError != nil {
			return resolveError
		}
		result, err := apiClient.ListDigitaloceanNodeGroups(clusterID)
		if err != nil {
			return fmt.Errorf("listing node groups: %w", err)
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		if len(result.NodeGroups) == 0 {
			fmt.Println("No node groups found.")
			return nil
		}
		for _, ng := range result.NodeGroups {
			fmt.Printf("%-20s  type=%-12s  count=%d%s  labels=%d  taints=%d\n",
				ng.Name, ng.InstanceType, ng.Count, nodeGroupJoinedSuffix(ng), len(ng.Labels), len(ng.Taints))
			printNodeGroupUnregistered(ng)
		}
		return nil
	},
})

var digitaloceanNodeGroupAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "add <cluster_id|name>",
	Short: "Add a node group",
	Args:  nodeGroupAddArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		name, _ := cmd.Flags().GetString("name")
		instanceType, _ := cmd.Flags().GetString("instance-type")
		count, _ := cmd.Flags().GetInt("count")

		req := client.AddNodeGroupRequest{
			Name:         name,
			InstanceType: instanceType,
			Count:        count,
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.AddDigitaloceanNodeGroup(requestContext, clusterID, req, wait)
		if err != nil {
			return asyncWriteError("adding node group", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group add", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group add", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupAdded(result, clusterID)
		return nil
	},
})

var digitaloceanNodeGroupScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <group_name> <count>",
	Short: "Scale a node group",
	Args:  nodeGroupArgs(3, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		count, err := strconv.Atoi(args[2])
		if err != nil {
			return fmt.Errorf("invalid count: %w", err)
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.ScaleDigitaloceanNodeGroup(requestContext, clusterID, groupName, count, client.DrainOptions{}, wait)
		if err != nil {
			return asyncWriteError("scaling node group", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group scale", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group scale", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupScaled(result, clusterID, count)
		return nil
	},
})

var digitaloceanNodeGroupUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "upgrade <cluster_id|name> <group_name> <size>",
	Short: "Upgrade server size for a node group",
	Args:  nodeGroupArgs(3, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		size := args[2]

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.UpdateDigitaloceanNodeGroupInstanceType(requestContext, clusterID, groupName, size, client.DrainOptions{}, wait)
		if err != nil {
			return asyncWriteError("upgrading node group", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group size update", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group size update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupResized(result, clusterID, "size")
		return nil
	},
})

var digitaloceanNodeGroupDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "delete <cluster_id|name> <group_name>",
	Short: "Delete a node group and all its nodes",
	Args:  nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		yes, _ := cmd.Flags().GetBool("yes")

		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete node group %q from cluster %s? This deletes all its nodes! [y/N]: ", groupName, clusterTarget(args[0], clusterID)),
			yes); err != nil {
			return err
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.DeleteDigitaloceanNodeGroup(requestContext, clusterID, groupName, client.DrainOptions{}, wait)
		if err != nil {
			return asyncWriteError("deleting node group", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group delete", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group delete", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupDeleted(result, clusterID)
		return nil
	},
})

var digitaloceanRegionsCmd = &cobra.Command{
	Use:   "regions",
	Short: "List DigitalOcean regions available to a credential",
	Long:  "List the DigitalOcean regions the supplied credential can deploy in.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		regions, err := apiClient.ListDigitaloceanRegions(credentialID)
		if err != nil {
			return fmt.Errorf("listing regions: %w", err)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(regions)); renderError != nil || handled {
			return renderError
		}
		if len(regions) == 0 {
			fmt.Println("No regions available for this credential.")
			return nil
		}
		fmt.Printf("Regions available to credential %s:\n", credentialID)
		for _, region := range regions {
			available := "yes"
			if !region.Available {
				available = "no"
			}
			fmt.Printf("  %-8s %s (available: %s)\n", region.Slug, region.Name, available)
		}
		return nil
	},
}

var digitaloceanSizesCmd = &cobra.Command{
	Use:   "sizes",
	Short: "List DigitalOcean droplet sizes",
	Long: "List DigitalOcean droplet sizes with their monthly and hourly list prices and how many regions " +
		"DigitalOcean offers each in. Pass --region to mark the sizes that region cannot create as unavailable; " +
		"-o json lists each size's regions. " +
		"Each size shows the CPU DigitalOcean's documentation gives for its plan, the x86-64 level that CPU meets (v3 and up have AVX2) " +
		"and whether its vCPUs are shared or dedicated; 'CPU not documented' where DigitalOcean says nothing.\n\n" +
		"Pass --cluster instead of --credential-id to list the sizes under an existing cluster's own credential, " +
		"with availability in the cluster's own region: the sizes its node groups can take.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, clusterID, sourceError := catalogCredentialOrCluster(cmd, "region")
		if sourceError != nil {
			return sourceError
		}
		region, _ := cmd.Flags().GetString("region")
		availableOnly, _ := cmd.Flags().GetBool("available-only")

		var sizes []client.DigitaloceanSize
		var err error
		if clusterID != "" {
			sizes, err = apiClient.ListDigitaloceanClusterSizes(clusterID)
		} else {
			sizes, err = apiClient.ListDigitaloceanSizes(credentialID, region)
		}
		if err != nil {
			return fmt.Errorf("listing sizes: %w", err)
		}
		if handled, renderError := renderStructured(cmd, availableCatalogItems(sizes, availableOnly,
			func(size client.DigitaloceanSize) bool { return size.Available })); renderError != nil || handled {
			return renderError
		}
		if len(sizes) == 0 {
			if clusterID != "" {
				fmt.Println("No droplet sizes available to this cluster in its region.")
			} else {
				fmt.Println("No sizes found.")
			}
			return nil
		}
		if clusterID != "" {
			fmt.Print("Droplet sizes in the cluster's region")
		} else {
			fmt.Printf("Droplet sizes for credential %s", credentialID)
			if region != "" {
				fmt.Printf(" in region %s", region)
			}
		}
		fmt.Println(":")
		for _, size := range sizes {
			if availableOnly && !size.Available {
				continue
			}
			available := "yes"
			if !size.Available {
				available = "no"
			}
			fmt.Printf("  %-20s %-18s %d vCPU, %s RAM, %d GB disk ($%.2f/mo, %s, %s, available: %s; CPU: %s)\n",
				size.Slug, orDash(size.Description), size.Vcpus, digitaloceanMemory(size.Memory), size.Disk,
				size.PriceMonthly, digitaloceanHourlyPrice(size.PriceHourly), digitaloceanRegionCount(size.Regions),
				available, documentedCPUSummary(size.CPUVendor, size.CPUModel, size.X86_64Level, size.CPUType))
		}
		return nil
	},
}

// digitaloceanHourlyPrice writes DigitalOcean's hourly list price of a size,
// "$-/h" when the platform sent none: unknown is not free.
func digitaloceanHourlyPrice(priceHourly *float64) string {
	if priceHourly == nil {
		return "$-/h"
	}
	return fmt.Sprintf("$%.4f/h", *priceHourly)
}

// digitaloceanRegionCount writes how many regions DigitalOcean lists a size
// in, "regions: -" when the platform sent no region list (the list itself is
// in -o json).
func digitaloceanRegionCount(regions []string) string {
	switch {
	case regions == nil:
		return "regions: -"
	case len(regions) == 1:
		return "1 region"
	default:
		return fmt.Sprintf("%d regions", len(regions))
	}
}

// digitaloceanMemory writes a size's memory, which DigitalOcean gives in
// MiB, in binary units: "512 MiB", "1 GiB". Dividing by 1024 printed the
// 512 MiB sizes as 0 GB.
func digitaloceanMemory(mebibytes int) string {
	if mebibytes <= 0 {
		return "-"
	}
	return formatBytesGiB(int64(mebibytes) * 1024 * 1024)
}

func init() {
	digitaloceanCreateCmd.Flags().String("name", "", "Cluster name (required)")
	digitaloceanCreateCmd.Flags().String("credential-id", "", "DigitalOcean API credential ID (required)")
	digitaloceanCreateCmd.Flags().String("description", "", "Cluster description")
	digitaloceanCreateCmd.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
	digitaloceanCreateCmd.Flags().String("region", "", "DigitalOcean region (required)")
	digitaloceanCreateCmd.Flags().String("network-ip-range", "", "VPC IP range (optional). Left unset, the platform derives a /24 from the cluster id, so clusters in one account do not all ask for the same range; pass one only to pin it")
	digitaloceanCreateCmd.Flags().String("bastion-size", "", "Bastion droplet size (server default: s-1vcpu-1gb)")
	digitaloceanCreateCmd.Flags().StringSlice("bastion-allowed-ips", nil, bastionAllowedIPsFlagUsage)
	digitaloceanCreateCmd.Flags().Bool("bastion-ssh-restricted", false, bastionSSHRestrictedFlagUsage)
	digitaloceanCreateCmd.Flags().Int("control-plane-count", 1, "Number of control plane nodes")
	digitaloceanCreateCmd.Flags().String("control-plane-size", "", "Control plane droplet size (server default: s-2vcpu-4gb)")
	digitaloceanCreateCmd.Flags().Int("worker-count", 1, "Number of worker nodes")
	digitaloceanCreateCmd.Flags().String("worker-size", "", "Worker droplet size (server default: s-2vcpu-4gb)")
	digitaloceanCreateCmd.Flags().String("distribution", "kubeadm", "Kubernetes distribution: kubeadm (default, vanilla upstream Kubernetes with Cilium) or k3s")
	digitaloceanCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version (optional; see 'ankra cluster kubeadm-versions' or 'ankra cluster k3s-versions')")
	digitaloceanCreateCmd.Flags().String("etcd-topology", "stacked", "etcd topology for kubeadm clusters: stacked (on control plane) or external (dedicated VMs)")
	digitaloceanCreateCmd.Flags().Int("etcd-node-count", 3, "Number of dedicated etcd nodes when --etcd-topology=external (3 or 5)")
	digitaloceanCreateCmd.Flags().String("etcd-size", "", "Droplet size for dedicated etcd nodes when --etcd-topology=external (server default: s-2vcpu-4gb)")
	digitaloceanCreateCmd.Flags().Bool("external-cloud-provider", true, "Install the DigitalOcean CCM and CSI (cloud-provider=external) for LoadBalancers and persistent volumes (default on; pass --external-cloud-provider=false to skip, which also disables --include-networking)")
	digitaloceanCreateCmd.Flags().Bool("include-networking", true, "Install Traefik + cert-manager for ingress (default on; pass --include-networking=false to skip). Requires --external-cloud-provider (the ingress LoadBalancer is provisioned by the cloud controller manager)")
	registerIncludeDNSFlag(digitaloceanCreateCmd)
	registerGatewayAPIFlag(digitaloceanCreateCmd)
	registerClusterClassificationFlags(digitaloceanCreateCmd)
	digitaloceanCreateCmd.Flags().String("cni", "", createCNIFlagUsage)
	registerCreateGitopsFlags(digitaloceanCreateCmd)
	registerCNIFeaturesFlag(digitaloceanCreateCmd)
	registerK3sDisabledComponentsFlag(digitaloceanCreateCmd)
	registerCreateNodeGroupFlag(digitaloceanNodeGroupRules, digitaloceanCreateCmd)

	_ = digitaloceanCreateCmd.MarkFlagRequired("name")
	_ = digitaloceanCreateCmd.MarkFlagRequired("credential-id")
	_ = digitaloceanCreateCmd.MarkFlagRequired("region")

	digitaloceanStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(digitaloceanStartCmd)

	digitaloceanDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	digitaloceanDeprovisionCmd.Flags().Bool("force", false, "Force teardown: also delete the cluster's load balancers, and tolerate unreachable infrastructure. The block storage volumes are deleted forced or not, and only with --accept-volume-data-loss or a yes at the prompt")
	registerAcceptVolumeDataLossFlag(digitaloceanDeprovisionCmd)
	digitaloceanStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and also delete the cluster's load balancers. The cluster's block storage volumes are kept and keep billing while stopped: only a deprovision deletes them")
	registerThreeStateFlag(digitaloceanStopCmd, "preserve-state", preserveStateFlagUsage)
	digitaloceanStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	digitaloceanNodeGroupDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	digitaloceanNodeGroupAddCmd.Flags().String("name", "", "Node group name (required)")
	digitaloceanNodeGroupAddCmd.Flags().String("instance-type", "s-2vcpu-4gb", "Droplet size for nodes")
	digitaloceanNodeGroupAddCmd.Flags().Int("count", 1, "Number of nodes (0-100)")
	_ = digitaloceanNodeGroupAddCmd.MarkFlagRequired("name")
	registerNodeGroupWriteFlags(digitaloceanNodeGroupAddCmd)
	registerNodeGroupWriteFlags(digitaloceanNodeGroupScaleCmd)
	registerNodeGroupWriteFlags(digitaloceanNodeGroupUpgradeCmd)
	registerNodeGroupWriteFlags(digitaloceanNodeGroupDeleteCmd)

	registerStructuredOutputFlags(
		digitaloceanCreateCmd,
		digitaloceanRegionsCmd,
		digitaloceanSizesCmd,
		digitaloceanStopCmd,
		digitaloceanStartCmd,
		digitaloceanDeprovisionCmd,
		digitaloceanWorkersCmd,
		digitaloceanScaleCmd,
		digitaloceanK8sVersionCmd,
		digitaloceanUpgradeCmd,
		digitaloceanNodeGroupListCmd,
		digitaloceanNodeGroupAddCmd,
		digitaloceanNodeGroupScaleCmd,
		digitaloceanNodeGroupUpgradeCmd,
		digitaloceanNodeGroupDeleteCmd,
	)

	markDeprecatedForGenericVerb("ankra cluster scale <cluster_id> <worker_count>", digitaloceanScaleCmd)
	markDeprecatedForGenericVerb("ankra cluster deprovision <cluster_id> [--force]", digitaloceanDeprovisionCmd)
	markDeprecatedForGenericVerb(
		"ankra cluster node-group <list|add|scale|upgrade|delete>",
		digitaloceanNodeGroupListCmd, digitaloceanNodeGroupAddCmd, digitaloceanNodeGroupScaleCmd, digitaloceanNodeGroupUpgradeCmd, digitaloceanNodeGroupDeleteCmd,
	)

	digitaloceanNodeGroupCmd.AddCommand(digitaloceanNodeGroupListCmd)
	digitaloceanNodeGroupCmd.AddCommand(digitaloceanNodeGroupAddCmd)
	digitaloceanNodeGroupCmd.AddCommand(digitaloceanNodeGroupScaleCmd)
	digitaloceanNodeGroupCmd.AddCommand(digitaloceanNodeGroupUpgradeCmd)
	digitaloceanNodeGroupCmd.AddCommand(digitaloceanNodeGroupDeleteCmd)

	digitaloceanRegionsCmd.Flags().String("credential-id", "", "DigitalOcean API credential ID (required)")
	_ = digitaloceanRegionsCmd.MarkFlagRequired("credential-id")
	registerCatalogSourceFlags("DigitalOcean API credential ID", digitaloceanSizesCmd)
	digitaloceanSizesCmd.Flags().String("region", "", "Filter by region slug")
	digitaloceanSizesCmd.Flags().Bool("available-only", false, "Show only sizes available in the selected region (or the cluster's, with --cluster)")

	digitaloceanCmd.AddCommand(digitaloceanCreateCmd)
	digitaloceanCmd.AddCommand(digitaloceanRegionsCmd)
	digitaloceanCmd.AddCommand(digitaloceanSizesCmd)
	digitaloceanCmd.AddCommand(digitaloceanDeprovisionCmd)
	digitaloceanCmd.AddCommand(digitaloceanStopCmd)
	digitaloceanCmd.AddCommand(digitaloceanStartCmd)
	digitaloceanCmd.AddCommand(digitaloceanWorkersCmd)
	digitaloceanCmd.AddCommand(digitaloceanScaleCmd)
	digitaloceanCmd.AddCommand(digitaloceanK8sVersionCmd)
	digitaloceanCmd.AddCommand(digitaloceanUpgradeCmd)
	digitaloceanCmd.AddCommand(digitaloceanNodeGroupCmd)

	attachCreatePreflight(digitaloceanCmd, digitaloceanCreateCmd, digitaloceanPreflightCmd)

	clusterCmd.AddCommand(digitaloceanCmd)
}
