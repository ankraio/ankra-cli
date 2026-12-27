package cmd

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var ovhCmd = &cobra.Command{
	Use:   "ovh",
	Short: "Manage OVH clusters",
	Long: providerGroupLong(`Create OVHcloud clusters, read the OVH catalog a create needs, stop and start
a cluster, change its managed gateway model, and manage its bastion, control
plane, etcd members, nodes and OS patches.`, true),
}

var ovhCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new OVH cluster",
	Long: `Create an OVH Cloud cluster in a region the credential's project can deploy in.

List the regions with 'ankra cluster ovh regions --credential-id <id>', and the
instance flavors the region offers, with whether OVH has them in stock and
their monthly price, with '` + ovhFlavorsCatalogCommand + `'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
		region, _ := cmd.Flags().GetString("region")
		availabilityZones, _ := cmd.Flags().GetStringSlice("availability-zones")
		networkVlanID, _ := cmd.Flags().GetInt("network-vlan-id")
		subnetCIDR, _ := cmd.Flags().GetString("subnet-cidr")
		dhcpStart, _ := cmd.Flags().GetString("dhcp-start")
		dhcpEnd, _ := cmd.Flags().GetString("dhcp-end")
		bastionFlavorID, bastionFlavorError := ovhBastionFlavorFromFlags(cmd)
		if bastionFlavorError != nil {
			return bastionFlavorError
		}
		gatewayModel, _ := cmd.Flags().GetString("gateway-model")
		bastionAllowedIPs, _ := cmd.Flags().GetStringSlice("bastion-allowed-ips")
		isBastionSSHRestricted, _ := cmd.Flags().GetBool("bastion-ssh-restricted")
		cpCount, _ := cmd.Flags().GetInt("control-plane-count")
		cpFlavorID, _ := cmd.Flags().GetString("control-plane-flavor-id")
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		workerFlavorID, _ := cmd.Flags().GetString("worker-flavor-id")
		distribution, _ := cmd.Flags().GetString("distribution")
		kubeVersion, _ := cmd.Flags().GetString("kubernetes-version")
		etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
		etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
		etcdFlavorID, _ := cmd.Flags().GetString("etcd-flavor-id")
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
		nodeGroups, err := createNodeGroupsFromFlags(cmd, ovhNodeGroupRules, distribution)
		if err != nil {
			return err
		}
		if err := checkCreateWorkers(cmd, ovhNodeGroupRules, nodeGroups, distribution); err != nil {
			return err
		}
		gitops, err := createGitopsSourceFromFlags(cmd)
		if err != nil {
			return err
		}

		req := client.CreateOvhClusterRequest{
			Name:                  name,
			CredentialID:          credentialID,
			SSHKeyCredentialID:    sshKeyCredentialID,
			Region:                region,
			AvailabilityZones:     availabilityZones,
			NetworkVlanID:         networkVlanID,
			SubnetCIDR:            subnetCIDR,
			DHCPStart:             dhcpStart,
			DHCPEnd:               dhcpEnd,
			GatewayFlavorID:       bastionFlavorID,
			GatewayModel:          strings.TrimSpace(gatewayModel),
			BastionAllowedIPs:     bastionAllowedIPs,
			BastionSSHRestricted:  isBastionSSHRestricted,
			ControlPlaneCount:     cpCount,
			ControlPlaneFlavorID:  cpFlavorID,
			WorkerCount:           workerCount,
			WorkerFlavorID:        workerFlavorID,
			Distribution:          distribution,
			EtcdTopology:          etcdTopology,
			EtcdNodeCount:         etcdNodeCount,
			EtcdFlavorID:          etcdFlavorID,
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
			req.WorkerFlavorID = ""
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
			return runCreatePreflight(cmd, "OVH", func() (*client.CreatePreflightResult, error) {
				return apiClient.PreflightOvhCluster(req)
			})
		}
		printCreationEstimate(cmd, req)
		result, err := apiClient.CreateOvhCluster(req)
		if err != nil {
			return fmt.Errorf("creating OVH cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Printf("OVH cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

// ovhPreflightCmd runs the OVH create's checks over the create's own
// flags and request, without creating anything.
var ovhPreflightCmd = newCreatePreflightCommand(ovhCreateCmd, "OVH",
	"the request's shape, the organisation's billing standing, the Kubernetes version, the cluster name, the credential, whether the region offers every flavor the cluster uses, the availability zones, the SSH key and the CNI features")

var ovhDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Deprovision an OVH cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		yes, _ := cmd.Flags().GetBool("yes")
		force, _ := cmd.Flags().GetBool("force")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindOvh, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}

		warning := "This deletes all its servers, networks and SSH keys!"
		if force {
			warning = "This deletes all its servers, networks, SSH keys and load balancers!"
		}
		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision OVH cluster %s? %s [y/N]: ", clusterTarget(args[0], clusterID), warning),
			yes); err != nil {
			return err
		}

		result, err := apiClient.DeprovisionOvhCluster(clusterID,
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
			fmt.Println(text.FgGreen.Sprint("OVH cluster deprovision initiated!"))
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

var ovhWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for an OVH cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetOvhWorkerCount(clusterID)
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

var ovhScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <worker_count>",
	Short: "Scale workers for an OVH cluster",
	Long:  "Scale the number of worker nodes up or down for an OVH cluster.",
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

		result, err := apiClient.ScaleOvhWorkers(clusterID, workerCount, client.DrainOptions{})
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

var ovhK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for an OVH cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetOvhK8sVersion(clusterID)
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

var ovhUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:        "upgrade <cluster_id|name> <target_version>",
	Short:      "Upgrade Kubernetes version for an OVH cluster",
	Long:       "Upgrade the Kubernetes version on all nodes in an OVH cluster. This deprecated form always runs the safe non-forced rollout; use `ankra cluster upgrade` for --force (PodDisruptionBudget override) and operation progress tracking.",
	Deprecated: "use `ankra cluster upgrade <cluster_id> <target_version>` instead; the cloud provider is detected automatically.",
	Args:       cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		targetVersion := args[1]

		result, err := apiClient.UpgradeOvhK8sVersion(clusterID, targetVersion, false)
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

var ovhRegionsCmd = &cobra.Command{
	Use:   "regions",
	Short: "List the OVH regions a credential can create a cluster in",
	Long: `List the OVH Cloud regions the credential's project can create a cluster in: the regions whose
compute (instance) service is up.

OVH's own region list also names regions that host no servers, above all its Object Storage regions
(GRA beside GRA9, DE beside DE1, SBG beside SBG5, RBX-ARCHIVE). Those are listed apart, with the
reason and, where OVH reports one, the compute region of the same location to use instead. A region
marked "compute unknown" could not be read from OVH and may still work. A create in a region OVH has no
flavors for (one the project has not activated, or a storage region) is refused before anything is
built.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		withZones, _ := cmd.Flags().GetBool("with-zones")

		result, err := apiClient.ListOvhRegions(credentialID, withZones)
		if err != nil {
			return fmt.Errorf("listing regions: %w", err)
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		if ovhRegionDetailsCarryCompute(result.RegionDetails) {
			printOvhRegionsByCompute(credentialID, result, withZones)
			return nil
		}
		if len(result.Regions) == 0 {
			fmt.Println("No regions available for this credential.")
			return nil
		}
		fmt.Printf("Regions available to credential %s:\n", credentialID)
		// An API that predates region details answers the bare list and
		// ignores the query parameter. Printing the plain names beats
		// printing nothing at all under a header.
		if !withZones || len(result.RegionDetails) == 0 {
			for _, region := range result.Regions {
				fmt.Printf("  %s\n", region)
			}
			if withZones {
				fmt.Println("\nThis Ankra API does not report region details yet, so no zones are shown.")
			}
			return nil
		}
		for _, detail := range result.RegionDetails {
			printOvhRegionZones(detail)
		}
		return nil
	},
}

// ovhRegionDetailsCarryCompute reports whether the Ankra API marked each
// region's compute; an older one sends no marker and its regions list is
// OVH's unfiltered one.
func ovhRegionDetailsCarryCompute(details []client.OvhRegionDetail) bool {
	for _, detail := range details {
		if detail.Compute != "" {
			return true
		}
	}
	return false
}

// printOvhRegionsByCompute prints the regions a cluster can be created in,
// then the ones it cannot, each with the reason.
func printOvhRegionsByCompute(credentialID string, result *client.OvhRegionListResult, withZones bool) {
	var hosting, notHosting []client.OvhRegionDetail
	for _, detail := range result.RegionDetails {
		switch detail.Compute {
		case client.OvhRegionComputeAvailable, client.OvhRegionComputeUnknown:
			hosting = append(hosting, detail)
		default:
			notHosting = append(notHosting, detail)
		}
	}
	if len(hosting) == 0 {
		fmt.Printf("No region of credential %s's project can host servers.\n", credentialID)
	} else {
		fmt.Printf("Regions credential %s can create a cluster in:\n", credentialID)
		for _, detail := range hosting {
			if withZones {
				printOvhRegionZones(detail)
				continue
			}
			fmt.Printf("  %-16s %s\n", detail.Name, ovhRegionComputeNote(detail))
		}
	}
	if len(notHosting) == 0 {
		return
	}
	fmt.Println("\nNot for servers:")
	for _, detail := range notHosting {
		fmt.Printf("  %-16s %s\n", detail.Name, ovhRegionComputeNote(detail))
	}
}

// printOvhRegionZones prints one region with its type and, for a 3-AZ
// region, its zones.
func printOvhRegionZones(detail client.OvhRegionDetail) {
	note := ""
	if detail.Compute == client.OvhRegionComputeUnknown {
		note = "  " + ovhRegionComputeNote(detail)
	}
	if len(detail.AvailabilityZones) == 0 {
		fmt.Printf("  %-16s %s%s\n", detail.Name, detail.Type, note)
		return
	}
	fmt.Printf("  %-16s %-14s zones: %s%s\n",
		detail.Name, detail.Type, strings.Join(detail.AvailabilityZones, ", "), note)
}

// ovhRegionComputeNote says why a region can or cannot host a cluster's
// servers, empty for one whose instance service is up.
func ovhRegionComputeNote(detail client.OvhRegionDetail) string {
	switch detail.Compute {
	case client.OvhRegionComputeAvailable:
		return ""
	case client.OvhRegionComputeUnknown:
		return "compute unknown: OVH did not describe this region; it may still work"
	case client.OvhRegionComputeUnavailable:
		instanceStatus := "unknown"
		for _, service := range detail.Services {
			if service.Name == "instance" {
				instanceStatus = service.Status
			}
		}
		return fmt.Sprintf("compute down: instance service %s, region %s", instanceStatus, ovhStatusOrUnknown(detail.Status))
	case client.OvhRegionComputeNone:
		if len(detail.ComputeRegions) > 0 {
			return "no instance service (OVH lists it for other services, e.g. Object Storage); servers here: " +
				strings.Join(detail.ComputeRegions, ", ")
		}
		return "no instance service (OVH lists it for other services, e.g. Object Storage)"
	}
	return "compute " + detail.Compute
}

// ovhStatusOrUnknown renders an OVH status the platform could not read as
// "unknown".
func ovhStatusOrUnknown(status string) string {
	if status == "" {
		return "unknown"
	}
	return status
}

var ovhStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop an OVH cluster",
	Long:  "Stop an OVH cluster's compute while keeping its configuration so it can be started again later.",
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

		result, err := apiClient.StopOvhCluster(clusterID, stopOptions)
		if err != nil {
			return fmt.Errorf("stopping cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("OVH cluster stop initiated."))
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

var ovhStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped OVH cluster",
	Long:  "Start (re-provision) a stopped OVH cluster. Use --scope control_plane to bring up only the control plane.",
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

		result, err := apiClient.StartOvhCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(cmd), RestoreSnapshotID: restoreSnapshotIDFlag(cmd), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(cmd)})
		if err != nil {
			return fmt.Errorf("starting cluster: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("OVH cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

var ovhAccessInfoCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "access-info <cluster_id|name>",
	Short: "Show SSH access details for an OVH cluster",
	Long:  "Show the gateway (bastion) and control plane IPs plus ready-to-use SSH jump and Kubernetes API port-forward commands.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetOvhAccessInfo(clusterID)
		if err != nil {
			return fmt.Errorf("fetching access info: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		gatewayIP := ""
		if result.BastionIP != nil {
			gatewayIP = *result.BastionIP
		}
		controlPlaneIP := ""
		if result.ControlPlaneIP != nil {
			controlPlaneIP = *result.ControlPlaneIP
		}

		if result.ClusterName != nil && *result.ClusterName != "" {
			fmt.Printf("Cluster: %s\n", *result.ClusterName)
		}
		if gatewayIP == "" {
			fmt.Printf("Gateway IP: -\n")
		} else {
			fmt.Printf("Gateway IP: %s\n", gatewayIP)
		}
		if len(result.ControlPlaneIPs) > 0 {
			fmt.Printf("Control plane IPs: %s\n", strings.Join(result.ControlPlaneIPs, ", "))
		} else {
			fmt.Printf("Control plane IPs: -\n")
		}

		if gatewayIP != "" && controlPlaneIP != "" {
			fmt.Println("\nSSH to a control plane node via the gateway:")
			fmt.Printf("  ssh -J ubuntu@%s ubuntu@%s\n", gatewayIP, controlPlaneIP)
			fmt.Println("\nPort-forward the Kubernetes API:")
			fmt.Printf("  ssh -L 6443:%s:6443 -N ubuntu@%s\n", controlPlaneIP, gatewayIP)
		}
		return nil
	},
})

var ovhSSHKeysCmd = &cobra.Command{
	Use:     "ssh-keys",
	Aliases: []string{"ssh-key"},
	Short:   "Manage SSH keys attached to an OVH cluster",
	Long:    "Get and set the SSH key credentials authorised to access an OVH cluster's nodes.",
}

var ovhSSHKeysGetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "get <cluster_id|name>",
	Short: "Show SSH keys attached to an OVH cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, err := apiClient.GetOvhClusterSSHKeys(clusterID)
		if err != nil {
			return fmt.Errorf("fetching SSH keys: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		printClusterSSHKeys(result)
		return nil
	},
})

var ovhSSHKeysSetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "set <cluster_id|name>",
	Short: "Set the SSH keys attached to an OVH cluster",
	Long:  "Replace the SSH key credentials attached to an OVH cluster. Changes take effect on the next reconciliation.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		sshKeyCredentialIDs, _ := cmd.Flags().GetStringSlice("ssh-key-credential-ids")
		if len(sshKeyCredentialIDs) == 0 {
			return errors.New("at least one --ssh-key-credential-ids value is required")
		}

		result, err := apiClient.UpdateOvhClusterSSHKeys(clusterID, sshKeyCredentialIDs)
		if err != nil {
			return fmt.Errorf("updating SSH keys: %w", err)
		}

		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("SSH keys updated. Changes apply on next reconciliation."))
		fmt.Println("Attached SSH key credential IDs:")
		for _, id := range result.SSHKeyCredentialIDs {
			fmt.Printf("  %s\n", id)
		}
		return nil
	},
})

var ovhNodeGroupCmd = &cobra.Command{
	Use:   "node-group",
	Short: "Manage node groups for an OVH cluster",
	Long:  "List, add, scale, upgrade, label, taint, and delete node groups.",
}

var ovhNodeGroupLabelsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "labels <cluster_id|name> <group_name>",
	Short: "Set labels on all nodes in a node group",
	Long:  "Replace the labels on every node in the group. Pass --labels as a comma-separated list of key=value pairs, or --clear to remove all labels.",
	Args:  nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		clear, _ := cmd.Flags().GetBool("clear")
		labelsChanged := cmd.Flags().Changed("labels")
		labelsFlag, _ := cmd.Flags().GetString("labels")

		if clear && labelsChanged {
			return withExitCode(exitUsage, errors.New("pass either --labels k=v or --clear, not both"))
		}
		if !clear && !labelsChanged {
			return withExitCode(exitUsage, errors.New("provide --labels k=v to set labels, or pass --clear to remove all labels"))
		}

		labels, err := parseLabelsFlag(labelsFlag)
		if err != nil {
			return fmt.Errorf("invalid --labels: %w", err)
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.UpdateOvhNodeGroupLabels(requestContext, clusterID, groupName, labels, wait)
		if err != nil {
			return asyncWriteError("updating node group labels", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group labels update", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group labels update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		fmt.Printf("Node group '%s' labels updated. %d node(s) affected.\n", result.GroupName, result.Updated)
		return nil
	},
})

var ovhNodeGroupTaintsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "taints <cluster_id|name> <group_name>",
	Short: "Set taints on all nodes in a node group",
	Long:  "Replace the taints on every node in the group. Pass --taints as a comma-separated list of key=value:Effect (value optional, effect defaults to NoSchedule), or --clear to remove all taints.",
	Args:  nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		clear, _ := cmd.Flags().GetBool("clear")
		taintsChanged := cmd.Flags().Changed("taints")
		taintsFlag, _ := cmd.Flags().GetString("taints")

		if clear && taintsChanged {
			return withExitCode(exitUsage, errors.New("pass either --taints k=v:Effect or --clear, not both"))
		}
		if !clear && !taintsChanged {
			return withExitCode(exitUsage, errors.New("provide --taints k=v:Effect to set taints, or pass --clear to remove all taints"))
		}

		taints, err := parseTaintsFlag(taintsFlag)
		if err != nil {
			return fmt.Errorf("invalid --taints: %w", err)
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.UpdateOvhNodeGroupTaints(requestContext, clusterID, groupName, taints, wait)
		if err != nil {
			return asyncWriteError("updating node group taints", wait, err)
		}
		if submitted {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group taints update", clusterID, waitUntilRecorded)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group taints update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		fmt.Printf("Node group '%s' taints updated. %d node(s) affected.\n", result.GroupName, result.Updated)
		return nil
	},
})

var ovhNodeGroupListCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "list [cluster_id|name]",
	Short: "List node groups",
	Args:  nodeGroupListArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		_, clusterID, resolveError := resolveOptionalClusterArg(cmd, args)
		if resolveError != nil {
			return resolveError
		}
		result, err := apiClient.ListOvhNodeGroups(clusterID)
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
			fmt.Printf("%-20s  type=%-8s  count=%d%s  labels=%d  taints=%d%s\n",
				ng.Name, ng.InstanceType, ng.Count, nodeGroupJoinedSuffix(ng), len(ng.Labels), len(ng.Taints),
				nodeGroupZoneSuffix(ng))
			printNodeGroupUnregistered(ng)
		}
		return nil
	},
})

var ovhNodeGroupAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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
		labelsFlag, _ := cmd.Flags().GetString("labels")
		taintsFlag, _ := cmd.Flags().GetString("taints")
		availabilityZone, _ := cmd.Flags().GetString("availability-zone")

		labels, err := parseLabelsFlag(labelsFlag)
		if err != nil {
			return fmt.Errorf("invalid --labels: %w", err)
		}
		taints, err := parseTaintsFlag(taintsFlag)
		if err != nil {
			return fmt.Errorf("invalid --taints: %w", err)
		}

		req := client.AddNodeGroupRequest{
			Name:             name,
			InstanceType:     instanceType,
			Count:            count,
			Labels:           labels,
			Taints:           taints,
			AvailabilityZone: availabilityZone,
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.AddOvhNodeGroup(requestContext, clusterID, req, wait)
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

var ovhNodeGroupScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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

		result, submitted, err := apiClient.ScaleOvhNodeGroup(requestContext, clusterID, groupName, count, client.DrainOptions{}, wait)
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

var ovhNodeGroupUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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

		result, submitted, err := apiClient.UpdateOvhNodeGroupInstanceType(requestContext, clusterID, groupName, instanceType, client.DrainOptions{}, wait)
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

var ovhNodeGroupDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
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
			fmt.Sprintf("Delete node group %q and all its nodes? This action is irreversible! [y/N]: ", groupName),
			yes); err != nil {
			return err
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, err := apiClient.DeleteOvhNodeGroup(requestContext, clusterID, groupName, client.DrainOptions{}, wait)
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

func parseLabelsFlag(raw string) (map[string]string, error) {
	labels := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return labels, nil
	}
	for _, pair := range strings.Split(trimmed, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, value, found := strings.Cut(pair, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			return nil, fmt.Errorf("label %q must be in key=value form", pair)
		}
		labels[key] = strings.TrimSpace(value)
	}
	return labels, nil
}

func parseTaintsFlag(raw string) ([]client.NodeTaint, error) {
	taints := []client.NodeTaint{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return taints, nil
	}
	for _, item := range strings.Split(trimmed, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		keyValue, effect, hasEffect := strings.Cut(item, ":")
		if !hasEffect || strings.TrimSpace(effect) == "" {
			effect = "NoSchedule"
		}
		key, value, _ := strings.Cut(keyValue, "=")
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("taint %q must specify a key", item)
		}
		taints = append(taints, client.NodeTaint{
			Key:    key,
			Value:  strings.TrimSpace(value),
			Effect: strings.TrimSpace(effect),
		})
	}
	return taints, nil
}

// ovhGatewayModelFlagUsage is --gateway-model's help. The model is picked
// at create because the day-2 change ('ankra cluster ovh gateway-model')
// resizes the gateway the cluster's egress goes through.
const ovhGatewayModelFlagUsage = "Size of the OVH managed gateway the cluster's outbound traffic goes through: " +
	"s (200 Mbps), m (500 Mbps), l (2 Gbps), xl (4 Gbps), 2xl (8 Gbps) or 3xl (server default: s). " +
	"Pick it here: resizing it later with 'ankra cluster ovh gateway-model' can interrupt the cluster's outbound internet access"

// createDescriptionFromFlags reads a create command's --description with
// surrounding whitespace dropped, nil when it is empty, so a blank value is
// not stored as the cluster's description.
func createDescriptionFromFlags(cmd *cobra.Command) *string {
	description, _ := cmd.Flags().GetString("description")
	description = strings.TrimSpace(description)
	if description == "" {
		return nil
	}
	return &description
}

// ovhBastionFlavorFromFlags reads --bastion-flavor-id, or the deprecated
// --gateway-flavor-id when only that was passed. The old name described the
// flavor as the gateway's, but the platform puts it on the SSH bastion; the
// managed gateway is sized by --gateway-model. Two different values are
// refused rather than one silently winning.
func ovhBastionFlavorFromFlags(cmd *cobra.Command) (string, error) {
	bastionFlavorID, _ := cmd.Flags().GetString("bastion-flavor-id")
	bastionFlavorID = strings.TrimSpace(bastionFlavorID)
	if !cmd.Flags().Changed("gateway-flavor-id") {
		return bastionFlavorID, nil
	}
	deprecatedFlavorID, _ := cmd.Flags().GetString("gateway-flavor-id")
	deprecatedFlavorID = strings.TrimSpace(deprecatedFlavorID)
	if cmd.Flags().Changed("bastion-flavor-id") && bastionFlavorID != deprecatedFlavorID {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"--gateway-flavor-id %q and --bastion-flavor-id %q disagree: both size the SSH bastion, so pass only --bastion-flavor-id "+
				"(the gateway that carries outbound traffic is sized with --gateway-model)", deprecatedFlavorID, bastionFlavorID))
	}
	return deprecatedFlavorID, nil
}

// ovhDefaultNodeGroupFlavor is the flavor `cluster ovh node-group add` uses
// when --instance-type is not given. The node-group API has no default of its
// own (instance_type is required there), so this follows the worker flavor the
// create API defaults to - cluster go/internal/providerapi/lifecycle.go,
// decodeCreateOvhClusterRequest, worker_flavor_id "b3-16" - so a group added
// without a flavor matches the workers a default create gets (ankra-u70wp).
// TestCreateDefaultsFollowTheAPI pins it.
const ovhDefaultNodeGroupFlavor = "b3-16"

func init() {
	ovhCreateCmd.Flags().String("name", "", "Cluster name (required)")
	ovhCreateCmd.Flags().String("credential-id", "", "OVH API credential ID (required)")
	ovhCreateCmd.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
	ovhCreateCmd.Flags().String("region", "", "OVH Cloud region (required)")
	ovhCreateCmd.Flags().StringSlice("availability-zones", nil, "Availability zones to spread the cluster across, in a 3-AZ region (e.g. eu-west-par-a,eu-west-par-b,eu-west-par-c). See 'ankra cluster ovh regions --with-zones'. Omitted leaves placement to OVH, which puts every node in one zone. More than one zone needs --control-plane-count=3 for etcd quorum")
	ovhCreateCmd.Flags().Int("network-vlan-id", 0, "Network VLAN ID")
	ovhCreateCmd.Flags().String("subnet-cidr", "10.0.1.0/24", "Subnet CIDR")
	ovhCreateCmd.Flags().String("dhcp-start", "10.0.1.100", "DHCP range start")
	ovhCreateCmd.Flags().String("dhcp-end", "10.0.1.200", "DHCP range end")
	ovhCreateCmd.Flags().String("description", "", "Cluster description")
	ovhCreateCmd.Flags().String("bastion-flavor-id", "", "Instance flavor of the cluster's SSH bastion (server default: c3-4). It carries SSH only: outbound traffic goes through the OVH managed gateway, sized with --gateway-model")
	ovhCreateCmd.Flags().String("gateway-flavor-id", "", "Deprecated spelling of --bastion-flavor-id")
	_ = ovhCreateCmd.Flags().MarkDeprecated("gateway-flavor-id", "it sizes the SSH bastion, not the gateway; use --bastion-flavor-id, and --gateway-model for the gateway")
	ovhCreateCmd.Flags().String("gateway-model", "", ovhGatewayModelFlagUsage)
	ovhCreateCmd.Flags().StringSlice("bastion-allowed-ips", nil, bastionAllowedIPsFlagUsage)
	ovhCreateCmd.Flags().Bool("bastion-ssh-restricted", false, bastionSSHRestrictedFlagUsage)
	ovhCreateCmd.Flags().Int("control-plane-count", 1, "Number of control plane nodes")
	ovhCreateCmd.Flags().String("control-plane-flavor-id", "", "Control plane instance flavor (server default: b3-16). List the flavors with 'ankra cluster ovh flavors'")
	ovhCreateCmd.Flags().Int("worker-count", 1, "Number of worker nodes")
	ovhCreateCmd.Flags().String("worker-flavor-id", "", "Worker instance flavor (server default: b3-16). List the flavors with 'ankra cluster ovh flavors'")
	ovhCreateCmd.Flags().String("distribution", "kubeadm", "Kubernetes distribution: kubeadm (default, vanilla upstream Kubernetes with Cilium) or k3s")
	ovhCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version (optional; see 'ankra cluster kubeadm-versions' or 'ankra cluster k3s-versions')")
	ovhCreateCmd.Flags().String("etcd-topology", "stacked", "etcd topology for kubeadm clusters: stacked (on control planes) or external (dedicated VMs)")
	ovhCreateCmd.Flags().Int("etcd-node-count", 3, "Number of dedicated etcd nodes when --etcd-topology=external (3 or 5)")
	ovhCreateCmd.Flags().String("etcd-flavor-id", "", "Instance flavor for dedicated etcd nodes when --etcd-topology=external (server default: b3-16). List the flavors with 'ankra cluster ovh flavors'")
	ovhCreateCmd.Flags().Bool("external-cloud-provider", true, "Install the OpenStack CCM and Cinder CSI (cloud-provider=external) for LoadBalancers and persistent volumes (default on; pass --external-cloud-provider=false to skip, which also disables --include-networking)")
	ovhCreateCmd.Flags().Bool("include-networking", true, "Install Traefik + cert-manager for ingress (default on; pass --include-networking=false to skip). Requires --external-cloud-provider (the ingress LoadBalancer is provisioned by the cloud controller manager)")
	registerIncludeDNSFlag(ovhCreateCmd)
	registerGatewayAPIFlag(ovhCreateCmd)
	registerClusterClassificationFlags(ovhCreateCmd)
	ovhCreateCmd.Flags().String("cni", "", createCNIFlagUsage)
	registerCreateGitopsFlags(ovhCreateCmd)
	registerCNIFeaturesFlag(ovhCreateCmd)
	registerK3sDisabledComponentsFlag(ovhCreateCmd)
	registerCreateNodeGroupFlag(ovhNodeGroupRules, ovhCreateCmd)

	_ = ovhCreateCmd.MarkFlagRequired("name")
	_ = ovhCreateCmd.MarkFlagRequired("credential-id")
	_ = ovhCreateCmd.MarkFlagRequired("region")

	ovhStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(ovhStartCmd)

	ovhSSHKeysSetCmd.Flags().StringSlice("ssh-key-credential-ids", nil, "SSH key credential IDs to attach (comma-separated or repeated)")
	_ = ovhSSHKeysSetCmd.MarkFlagRequired("ssh-key-credential-ids")
	ovhSSHKeysCmd.AddCommand(ovhSSHKeysGetCmd)
	ovhSSHKeysCmd.AddCommand(ovhSSHKeysSetCmd)

	ovhNodeGroupAddCmd.Flags().String("name", "", "Node group name (required)")
	ovhNodeGroupAddCmd.Flags().String("instance-type", ovhDefaultNodeGroupFlavor, "Instance flavor for nodes. List the flavors with 'ankra cluster ovh flavors'")
	ovhNodeGroupAddCmd.Flags().Int("count", 1, "Number of nodes (0-100)")
	ovhNodeGroupAddCmd.Flags().String("labels", "", "Comma-separated key=value labels to apply to the node group")
	ovhNodeGroupAddCmd.Flags().String("taints", "", "Comma-separated key=value:Effect taints to apply to the node group")
	ovhNodeGroupAddCmd.Flags().String("availability-zone", "", "Pin every node of the group to one availability zone, in a 3-AZ region (e.g. eu-west-par-b). See 'ankra cluster ovh regions --with-zones'. Pin the group when it runs zonal storage: an OVH volume cannot attach from another zone. Omitted on a zone-spread cluster, each node takes the zone with the fewest instances cluster-wide, so a one-node group lands wherever the cluster is thinnest, not where its name suggests; on a cluster with no zone pool OVH chooses")
	_ = ovhNodeGroupAddCmd.MarkFlagRequired("name")
	registerNodeGroupWriteFlags(ovhNodeGroupAddCmd)
	registerNodeGroupWriteFlags(ovhNodeGroupScaleCmd)
	registerNodeGroupWriteFlags(ovhNodeGroupUpgradeCmd)
	registerNodeGroupWriteFlags(ovhNodeGroupLabelsCmd)
	registerNodeGroupWriteFlags(ovhNodeGroupTaintsCmd)
	registerNodeGroupWriteFlags(ovhNodeGroupDeleteCmd)

	ovhNodeGroupLabelsCmd.Flags().String("labels", "", "Comma-separated key=value pairs to set on the group")
	ovhNodeGroupLabelsCmd.Flags().Bool("clear", false, "Remove all labels from the node group")
	ovhNodeGroupTaintsCmd.Flags().String("taints", "", "Comma-separated key=value:Effect taints to set on the group")
	ovhNodeGroupTaintsCmd.Flags().Bool("clear", false, "Remove all taints from the node group")

	ovhDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	ovhDeprovisionCmd.Flags().Bool("force", false, "Force teardown: also delete the cluster's load balancers, and tolerate unreachable infrastructure. The Cinder volumes are deleted forced or not, and only with --accept-volume-data-loss or a yes at the prompt")
	registerAcceptVolumeDataLossFlag(ovhDeprovisionCmd)
	ovhStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and also delete the cluster's load balancers. The cluster's Cinder volumes are kept and keep billing while stopped: only a deprovision deletes them")
	registerThreeStateFlag(ovhStopCmd, "preserve-state", preserveStateFlagUsage)
	ovhStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	ovhNodeGroupDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	ovhRegionsCmd.Flags().String("credential-id", "", "OVH API credential ID (required)")
	ovhRegionsCmd.Flags().Bool("with-zones", false, "Also show each region's type and availability zones. Only region-3-az regions can place instances by zone; the zone names listed here are what --availability-zones and --availability-zone accept")
	_ = ovhRegionsCmd.MarkFlagRequired("credential-id")

	registerStructuredOutputFlags(
		ovhCreateCmd,
		ovhDeprovisionCmd,
		ovhStopCmd,
		ovhStartCmd,
		ovhWorkersCmd,
		ovhScaleCmd,
		ovhK8sVersionCmd,
		ovhUpgradeCmd,
		ovhRegionsCmd,
		ovhAccessInfoCmd,
		ovhSSHKeysGetCmd,
		ovhSSHKeysSetCmd,
		ovhNodeGroupListCmd,
		ovhNodeGroupAddCmd,
		ovhNodeGroupScaleCmd,
		ovhNodeGroupUpgradeCmd,
		ovhNodeGroupLabelsCmd,
		ovhNodeGroupTaintsCmd,
		ovhNodeGroupDeleteCmd,
	)

	markDeprecatedForGenericVerb("ankra cluster scale <cluster_id> <worker_count>", ovhScaleCmd)
	markDeprecatedForGenericVerb("ankra cluster deprovision <cluster_id> [--force]", ovhDeprovisionCmd)
	markDeprecatedForGenericVerb(
		"ankra cluster node-group <list|add|scale|upgrade|delete>",
		ovhNodeGroupListCmd, ovhNodeGroupAddCmd, ovhNodeGroupScaleCmd, ovhNodeGroupUpgradeCmd, ovhNodeGroupDeleteCmd,
	)
	markDeprecatedForGenericVerb("ankra cluster access-info <cluster_id>", ovhAccessInfoCmd)
	markDeprecatedForGenericVerb("ankra cluster ssh-keys get <cluster_id>", ovhSSHKeysGetCmd)
	markDeprecatedForGenericVerb("ankra cluster ssh-keys set <cluster_id> --ssh-key-credential-ids ...", ovhSSHKeysSetCmd)
	markDeprecatedForGenericVerb(
		"ankra cluster node-group <labels|taints> <cluster_id> <group_name>",
		ovhNodeGroupLabelsCmd, ovhNodeGroupTaintsCmd,
	)

	ovhNodeGroupCmd.AddCommand(ovhNodeGroupListCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupAddCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupScaleCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupUpgradeCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupLabelsCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupTaintsCmd)
	ovhNodeGroupCmd.AddCommand(ovhNodeGroupDeleteCmd)

	ovhCmd.AddCommand(ovhCreateCmd)
	ovhCmd.AddCommand(ovhDeprovisionCmd)
	ovhCmd.AddCommand(ovhStopCmd)
	ovhCmd.AddCommand(ovhStartCmd)
	ovhCmd.AddCommand(ovhWorkersCmd)
	ovhCmd.AddCommand(ovhScaleCmd)
	ovhCmd.AddCommand(ovhK8sVersionCmd)
	ovhCmd.AddCommand(ovhUpgradeCmd)
	ovhCmd.AddCommand(ovhRegionsCmd)
	ovhCmd.AddCommand(ovhAccessInfoCmd)
	ovhCmd.AddCommand(ovhSSHKeysCmd)
	ovhCmd.AddCommand(ovhNodeGroupCmd)

	attachCreatePreflight(ovhCmd, ovhCreateCmd, ovhPreflightCmd)

	clusterCmd.AddCommand(ovhCmd)
}
