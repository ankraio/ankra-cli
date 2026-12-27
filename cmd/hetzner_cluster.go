package cmd

import (
	"fmt"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var hetznerCmd = &cobra.Command{
	Use:   "hetzner",
	Short: "Manage Hetzner clusters",
	Long: providerGroupLong(`Create Hetzner clusters, read the Hetzner catalog a create needs, stop and
start a cluster, and manage its bastion, control plane, etcd members, nodes
and OS patches.`, true),
}

var hetznerCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new Hetzner cluster",
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
		sshKeyCredentialIDs, _ := cmd.Flags().GetStringSlice("ssh-key-credential-ids")
		location, _ := cmd.Flags().GetString("location")
		networkIPRange, _ := cmd.Flags().GetString("network-ip-range")
		subnetRange, _ := cmd.Flags().GetString("subnet-range")
		bastionServerType, _ := cmd.Flags().GetString("bastion-server-type")
		bastionAllowedIPs, _ := cmd.Flags().GetStringSlice("bastion-allowed-ips")
		isBastionSSHRestricted, _ := cmd.Flags().GetBool("bastion-ssh-restricted")
		cpCount, _ := cmd.Flags().GetInt("control-plane-count")
		cpServerType, _ := cmd.Flags().GetString("control-plane-server-type")
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		workerServerType, _ := cmd.Flags().GetString("worker-server-type")
		distribution, _ := cmd.Flags().GetString("distribution")
		kubeVersion, _ := cmd.Flags().GetString("kubernetes-version")
		etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
		etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
		etcdServerType, _ := cmd.Flags().GetString("etcd-server-type")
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
		nodeGroups, err := createNodeGroupsFromFlags(cmd, hetznerNodeGroupRules, distribution)
		if err != nil {
			return err
		}
		if err := checkCreateWorkers(cmd, hetznerNodeGroupRules, nodeGroups, distribution); err != nil {
			return err
		}
		gitops, err := createGitopsSourceFromFlags(cmd)
		if err != nil {
			return err
		}

		sshKeyCredentialIDs = mergeSSHKeyCredentialIDs(sshKeyCredentialIDs, sshKeyCredentialID)

		req := client.CreateHetznerClusterRequest{
			Name:                   name,
			CredentialID:           credentialID,
			SSHKeyCredentialIDs:    sshKeyCredentialIDs,
			Location:               location,
			NetworkIPRange:         networkIPRange,
			SubnetRange:            subnetRange,
			BastionServerType:      bastionServerType,
			BastionAllowedIPs:      bastionAllowedIPs,
			BastionSSHRestricted:   isBastionSSHRestricted,
			ControlPlaneCount:      cpCount,
			ControlPlaneServerType: cpServerType,
			WorkerCount:            workerCount,
			WorkerServerType:       workerServerType,
			Distribution:           distribution,
			EtcdTopology:           etcdTopology,
			EtcdNodeCount:          etcdNodeCount,
			EtcdServerType:         etcdServerType,
			ExternalCloudProvider:  externalCloudProvider,
			IncludeNetworking:      includeNetworking,
			GatewayAPI:             gatewayAPI,
			IncludeDNS:             includeDNS,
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
			req.NodeGroups = createNodeGroupRequests(nodeGroups)
			req.WorkerCount = 0
			req.WorkerServerType = ""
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
			return runCreatePreflight(cmd, "Hetzner", func() (*client.CreatePreflightResult, error) {
				return apiClient.PreflightHetznerCluster(req)
			})
		}
		printCreationEstimate(cmd, req)
		result, err := apiClient.CreateHetznerCluster(req)
		if err != nil {
			return fmt.Errorf("creating Hetzner cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Hetzner cluster '%s' created successfully!\n", result.Name)
		_, _ = fmt.Fprintf(out, "  Cluster ID: %s\n", result.ClusterID)
		if result.ServerTypes != nil {
			if summary := result.ServerTypes.Summary(); summary != "" {
				_, _ = fmt.Fprintf(out, "  Server types: %s\n", summary)
			}
		}
		_, _ = fmt.Fprintf(out, "\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

// hetznerPreflightCmd runs the Hetzner create's checks over the create's own
// flags and request, without creating anything.
var hetznerPreflightCmd = newCreatePreflightCommand(hetznerCreateCmd, "Hetzner",
	"the request's shape, the organisation's billing standing, the cluster name, the credential, whether the location offers every server type the cluster uses, and a Hetzner project limit the same credential met recently")

// mergeSSHKeyCredentialIDs is the SSH keys a Hetzner or UpCloud create installs: every
// id --ssh-key-credential-ids names and the one --ssh-key-credential-id
// names, each once, in the order given. The single flag used to be dropped
// whenever the list flag was also set, so a key the user asked for was
// silently left off the servers.
func mergeSSHKeyCredentialIDs(listed []string, single string) []string {
	merged := make([]string, 0, len(listed)+1)
	seen := make(map[string]bool, len(listed)+1)
	for _, credentialID := range append(append([]string(nil), listed...), single) {
		credentialID = strings.TrimSpace(credentialID)
		if credentialID == "" || seen[credentialID] {
			continue
		}
		seen[credentialID] = true
		merged = append(merged, credentialID)
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

var hetznerDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Initiate deprovision of a Hetzner cluster",
	Long: "Initiate asynchronous deprovision of a Hetzner cluster. The platform schedules teardown " +
		"jobs that delete cloud resources (servers, networks, SSH keys). Cloud resources are not " +
		"deleted by the time this command returns; track progress via operations or the UI.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		force, _ := cmd.Flags().GetBool("force")
		yes, _ := cmd.Flags().GetBool("yes")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindHetzner, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}

		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision Hetzner cluster %s? This deletes all its servers, networks and SSH keys! [y/N]: ", clusterTarget(args[0], clusterID)),
			yes); err != nil {
			return err
		}

		result, err := apiClient.DeprovisionHetznerCluster(clusterID,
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
			fmt.Println(text.FgGreen.Sprint("Hetzner cluster deprovision initiated."))
			fmt.Println("Cloud resources are being torn down asynchronously. Track progress in the UI.")
		} else {
			fmt.Println(text.FgYellow.Sprint("Hetzner cluster deprovision request accepted with warnings."))
		}

		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil && *result.OperationID != "" {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		return nil
	},
})

var hetznerWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for a Hetzner cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetHetznerWorkerCount(clusterID)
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

var hetznerScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <worker_count>",
	Short: "Scale workers for a Hetzner cluster",
	Long:  "Scale the number of worker nodes up or down for a Hetzner cluster.",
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

		result, err := apiClient.ScaleHetznerWorkers(clusterID, workerCount, client.DrainOptions{})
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

var hetznerK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for a Hetzner cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetHetznerK8sVersion(clusterID)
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

var hetznerStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop a Hetzner cluster",
	Long:  "Stop a Hetzner cluster's compute while keeping its configuration so it can be started again later.",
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

		result, stopError := apiClient.StopHetznerCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping cluster: %w", stopError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Hetzner cluster stop initiated."))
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

var hetznerStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped Hetzner cluster",
	Long:  "Start (re-provision) a stopped Hetzner cluster. Use --scope control_plane to bring up only the control plane.",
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

		result, startError := apiClient.StartHetznerCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(cmd), RestoreSnapshotID: restoreSnapshotIDFlag(cmd), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(cmd)})
		if startError != nil {
			return fmt.Errorf("starting cluster: %w", startError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("Hetzner cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

var hetznerUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:        "upgrade <cluster_id|name> <target_version>",
	Short:      "Upgrade Kubernetes version for a Hetzner cluster",
	Long:       "Upgrade the Kubernetes version on all nodes in a Hetzner cluster. This deprecated form always runs the safe non-forced rollout; use `ankra cluster upgrade` for --force (PodDisruptionBudget override) and operation progress tracking.",
	Deprecated: "use `ankra cluster upgrade <cluster_id> <target_version>` instead; the cloud provider is detected automatically.",
	Args:       cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		targetVersion := args[1]

		result, err := apiClient.UpgradeHetznerK8sVersion(clusterID, targetVersion, false)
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

var nodeGroupCmd = &cobra.Command{
	Use:   "node-group",
	Short: "Manage node groups for a Hetzner cluster",
	Long:  "List, add, scale, upgrade, and delete node groups.",
}

var nodeGroupListCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "list [cluster_id|name]",
	Short: "List node groups",
	Args:  nodeGroupListArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, clusterID, resolveError := resolveOptionalClusterArg(cmd, args)
		if resolveError != nil {
			return resolveError
		}
		result, err := apiClient.ListHetznerNodeGroups(clusterID)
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
			fmt.Printf("%-20s  type=%-8s  count=%d%s  labels=%d  taints=%d\n",
				ng.Name, ng.InstanceType, ng.Count, nodeGroupJoinedSuffix(ng), len(ng.Labels), len(ng.Taints))
			printNodeGroupUnregistered(ng)
		}
		return nil
	},
})

var nodeGroupAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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

		result, submitted, err := apiClient.AddHetznerNodeGroup(requestContext, clusterID, req, wait)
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

var nodeGroupScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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

		result, submitted, err := apiClient.ScaleHetznerNodeGroup(requestContext, clusterID, groupName, count, client.DrainOptions{}, wait)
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

var nodeGroupUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "upgrade <cluster_id|name> <group_name> <instance_type>",
	Short: "Upgrade instance type for a node group (cannot be reversed)",
	Args:  nodeGroupArgs(3, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		instanceType := args[2]

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.UpdateHetznerNodeGroupInstanceType(requestContext, clusterID, groupName, instanceType, client.DrainOptions{}, wait)
		if err != nil {
			return asyncWriteError("upgrading node group", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group instance-type update", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group instance-type update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		printNodeGroupResized(result, clusterID, "instance type")
		return nil
	},
})

var nodeGroupDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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

		result, submitted, err := apiClient.DeleteHetznerNodeGroup(requestContext, clusterID, groupName, client.DrainOptions{}, wait)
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

var hetznerLocationsCmd = &cobra.Command{
	Use:   "locations",
	Short: "List Hetzner locations available to a credential",
	Long:  "List the Hetzner Cloud locations the supplied credential can deploy in. Only these locations are valid for cluster creation.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		locations, err := apiClient.ListHetznerLocations(credentialID)
		if err != nil {
			return fmt.Errorf("listing locations: %w", err)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(locations)); renderError != nil || handled {
			return renderError
		}
		if len(locations) == 0 {
			fmt.Println("No locations available for this credential.")
			return nil
		}
		fmt.Printf("Locations available to credential %s:\n", credentialID)
		for _, loc := range locations {
			fmt.Printf("  %-6s %s, %s (zone: %s)\n", loc.Name, loc.City, loc.Country, loc.NetworkZone)
		}
		return nil
	},
}

var hetznerServerTypesCmd = &cobra.Command{
	Use:   "server-types",
	Short: "List Hetzner server types and availability",
	Long: "List Hetzner Cloud server types. Pass --location to see which types are currently available for provisioning there, and --available-only to hide the rest. " +
		"CPU TYPE is Hetzner's shared or dedicated vCPU; CPU and X86 are the CPU maker and the x86-64 level Hetzner's documentation gives for the type's family " +
		"(v3 and up have AVX2), '-' where it gives none. A price of '-' is unknown, not free; -o json carries the CPU model in Hetzner's words.\n\n" +
		"Pass --cluster instead of --credential-id to list the server types under an existing cluster's own credential, " +
		"with availability in the cluster's own location: the types its node groups can take.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, clusterID, sourceError := catalogCredentialOrCluster(cmd, "location")
		if sourceError != nil {
			return sourceError
		}
		location, _ := cmd.Flags().GetString("location")
		availableOnly, _ := cmd.Flags().GetBool("available-only")

		var serverTypes []client.HetznerServerType
		var err error
		if clusterID != "" {
			serverTypes, err = apiClient.ListHetznerClusterServerTypes(clusterID)
		} else {
			serverTypes, err = apiClient.ListHetznerServerTypes(credentialID, location)
		}
		if err != nil {
			return fmt.Errorf("listing server types: %w", err)
		}
		if handled, renderError := renderStructured(cmd, availableCatalogItems(serverTypes, availableOnly,
			func(serverType client.HetznerServerType) bool { return serverType.Available })); renderError != nil || handled {
			return renderError
		}
		if len(serverTypes) == 0 {
			if clusterID != "" {
				fmt.Println("No server types available to this cluster in its location.")
			} else {
				fmt.Println("No server types available for this credential.")
			}
			return nil
		}
		header := "Server types"
		if clusterID != "" {
			header = "Server types for the cluster's location"
		} else if location != "" {
			header = fmt.Sprintf("Server types for location %s", location)
		}
		fmt.Printf("%s:\n", header)
		fmt.Printf("  %-12s %-6s %-8s %-7s %-6s %-10s %-13s %-4s %-10s %s\n",
			"NAME", "CORES", "MEMORY", "DISK", "ARCH", "CPU TYPE", "CPU", "X86", "PRICE/MO", "AVAILABLE")
		for _, st := range serverTypes {
			if availableOnly && !st.Available {
				continue
			}
			available := "yes"
			if !st.Available {
				available = "no"
			}
			fmt.Printf("  %-12s %-6d %-6.0fGB %-5dGB %-6s %-10s %-13s %-4s %-10s %s\n",
				st.Name, st.Cores, st.Memory, st.Disk, st.Architecture, orDash(st.CPUType),
				documentedCPUVendor(st.CPUVendor), x86LevelLabel(st.X86_64Level), formatOptionalPrice(st.PriceMonthly), available)
		}
		return nil
	},
}

func init() {
	hetznerCreateCmd.Flags().String("name", "", "Cluster name (required)")
	hetznerCreateCmd.Flags().String("credential-id", "", "Hetzner API credential ID (required)")
	hetznerCreateCmd.Flags().String("description", "", "Cluster description")
	hetznerCreateCmd.Flags().String("ssh-key-credential-id", "", "SSH key credential ID; installed together with any --ssh-key-credential-ids")
	hetznerCreateCmd.Flags().StringSlice("ssh-key-credential-ids", nil, "SSH key credential IDs (comma-separated or repeated); --ssh-key-credential-id adds one more")
	hetznerCreateCmd.Flags().String("location", "", "Hetzner location (required)")
	hetznerCreateCmd.Flags().String("network-ip-range", "10.0.0.0/16", "Network IP range")
	hetznerCreateCmd.Flags().String("subnet-range", "10.0.1.0/24", "Subnet range")
	hetznerCreateCmd.Flags().String("bastion-server-type", "", "Bastion server type (server default: the cheapest x86 type the location can provision with at least 2 vCPU and 4 GB; see 'ankra cluster hetzner server-types')")
	hetznerCreateCmd.Flags().StringSlice("bastion-allowed-ips", nil, bastionAllowedIPsFlagUsage)
	hetznerCreateCmd.Flags().Bool("bastion-ssh-restricted", false, bastionSSHRestrictedFlagUsage)
	hetznerCreateCmd.Flags().Int("control-plane-count", 1, "Number of control plane nodes")
	hetznerCreateCmd.Flags().String("control-plane-server-type", "", "Control plane server type (server default: the cheapest x86 type the location can provision with at least 4 vCPU and 8 GB)")
	hetznerCreateCmd.Flags().Int("worker-count", 1, "Number of worker nodes")
	hetznerCreateCmd.Flags().String("worker-server-type", "", "Worker server type (server default: the cheapest x86 type the location can provision with at least 2 vCPU and 4 GB)")
	hetznerCreateCmd.Flags().String("distribution", "kubeadm", "Kubernetes distribution: kubeadm (default, vanilla upstream Kubernetes with Cilium) or k3s")
	hetznerCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version for the chosen --distribution (optional): a plain tag such as v1.36.4 for kubeadm (see 'ankra cluster kubeadm-versions'), a k3s build such as v1.35.7+k3s1 for k3s (see 'ankra cluster k3s-versions')")
	hetznerCreateCmd.Flags().String("etcd-topology", "stacked", "etcd topology for kubeadm clusters: stacked (on control planes) or external (dedicated VMs)")
	hetznerCreateCmd.Flags().Int("etcd-node-count", 3, "Number of dedicated etcd nodes when --etcd-topology=external (3 or 5)")
	hetznerCreateCmd.Flags().String("etcd-server-type", "", "Server type for dedicated etcd nodes when --etcd-topology=external (server default: the cheapest x86 type the location can provision with at least 4 vCPU and 8 GB)")
	hetznerCreateCmd.Flags().Bool("external-cloud-provider", true, "Install the Hetzner CCM and CSI (cloud-provider=external) for LoadBalancers and persistent volumes (default on; pass --external-cloud-provider=false to skip, which also disables --include-networking)")
	hetznerCreateCmd.Flags().Bool("include-networking", true, "Install Traefik + cert-manager for ingress (default on; pass --include-networking=false to skip). Requires --external-cloud-provider (the ingress LoadBalancer is provisioned by the cloud controller manager)")
	registerIncludeDNSFlag(hetznerCreateCmd)
	registerGatewayAPIFlag(hetznerCreateCmd)
	registerClusterClassificationFlags(hetznerCreateCmd)
	hetznerCreateCmd.Flags().String("cni", "", createCNIFlagUsage)
	registerCreateGitopsFlags(hetznerCreateCmd)
	registerCNIFeaturesFlag(hetznerCreateCmd)
	registerK3sDisabledComponentsFlag(hetznerCreateCmd)
	registerCreateNodeGroupFlag(hetznerNodeGroupRules, hetznerCreateCmd)

	_ = hetznerCreateCmd.MarkFlagRequired("name")
	_ = hetznerCreateCmd.MarkFlagRequired("credential-id")
	_ = hetznerCreateCmd.MarkFlagRequired("location")

	hetznerDeprovisionCmd.Flags().Bool("force", false, "Force teardown: also delete the cluster's load balancers, and tolerate unreachable infrastructure. The CSI storage volumes are deleted forced or not, and only with --accept-volume-data-loss or a yes at the prompt")
	hetznerDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	registerAcceptVolumeDataLossFlag(hetznerDeprovisionCmd)
	nodeGroupDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	hetznerLocationsCmd.Flags().String("credential-id", "", "Hetzner API credential ID (required)")
	_ = hetznerLocationsCmd.MarkFlagRequired("credential-id")
	registerCatalogSourceFlags("Hetzner API credential ID", hetznerServerTypesCmd)
	hetznerServerTypesCmd.Flags().String("location", "", "Filter availability by location")
	hetznerServerTypesCmd.Flags().Bool("available-only", false, "Only show server types available for provisioning (use with --location or --cluster)")

	nodeGroupAddCmd.Flags().String("name", "", "Node group name (required)")
	// No default: the old cx33 is retired and refused, and Hetzner has no one
	// type every location can provision.
	nodeGroupAddCmd.Flags().String("instance-type", "",
		"Server type for nodes (required; list them with 'ankra cluster hetzner server-types --location <loc>')")
	nodeGroupAddCmd.Flags().Int("count", 1, "Number of nodes (0-100)")
	_ = nodeGroupAddCmd.MarkFlagRequired("name")
	_ = nodeGroupAddCmd.MarkFlagRequired("instance-type")
	registerNodeGroupWriteFlags(nodeGroupAddCmd)
	registerNodeGroupWriteFlags(nodeGroupScaleCmd)
	registerNodeGroupWriteFlags(nodeGroupUpgradeCmd)
	registerNodeGroupWriteFlags(nodeGroupDeleteCmd)

	hetznerStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(hetznerStartCmd)
	hetznerStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and also delete the cluster's load balancers. The cluster's CSI volumes are kept and keep billing while stopped: only a deprovision deletes them")
	registerThreeStateFlag(hetznerStopCmd, "preserve-state", preserveStateFlagUsage)
	hetznerStopCmd.Flags().String("mode", "", stopModeFlagUsage)

	registerStructuredOutputFlags(
		hetznerCreateCmd,
		hetznerLocationsCmd,
		hetznerServerTypesCmd,
		hetznerDeprovisionCmd,
		hetznerWorkersCmd,
		hetznerScaleCmd,
		hetznerK8sVersionCmd,
		hetznerUpgradeCmd,
		hetznerStopCmd,
		hetznerStartCmd,
		nodeGroupListCmd,
		nodeGroupAddCmd,
		nodeGroupScaleCmd,
		nodeGroupUpgradeCmd,
		nodeGroupDeleteCmd,
	)

	markDeprecatedForGenericVerb("ankra cluster scale <cluster_id> <worker_count>", hetznerScaleCmd)
	markDeprecatedForGenericVerb("ankra cluster deprovision <cluster_id> [--force]", hetznerDeprovisionCmd)
	markDeprecatedForGenericVerb(
		"ankra cluster node-group <list|add|scale|upgrade|delete>",
		nodeGroupListCmd, nodeGroupAddCmd, nodeGroupScaleCmd, nodeGroupUpgradeCmd, nodeGroupDeleteCmd,
	)

	nodeGroupCmd.AddCommand(nodeGroupListCmd)
	nodeGroupCmd.AddCommand(nodeGroupAddCmd)
	nodeGroupCmd.AddCommand(nodeGroupScaleCmd)
	nodeGroupCmd.AddCommand(nodeGroupUpgradeCmd)
	nodeGroupCmd.AddCommand(nodeGroupDeleteCmd)

	hetznerCmd.AddCommand(hetznerCreateCmd)
	hetznerCmd.AddCommand(hetznerLocationsCmd)
	hetznerCmd.AddCommand(hetznerServerTypesCmd)
	hetznerCmd.AddCommand(hetznerDeprovisionCmd)
	hetznerCmd.AddCommand(hetznerWorkersCmd)
	hetznerCmd.AddCommand(hetznerScaleCmd)
	hetznerCmd.AddCommand(hetznerK8sVersionCmd)
	hetznerCmd.AddCommand(hetznerUpgradeCmd)
	hetznerCmd.AddCommand(hetznerStopCmd)
	hetznerCmd.AddCommand(hetznerStartCmd)
	hetznerCmd.AddCommand(nodeGroupCmd)

	attachCreatePreflight(hetznerCmd, hetznerCreateCmd, hetznerPreflightCmd)

	clusterCmd.AddCommand(hetznerCmd)
}
