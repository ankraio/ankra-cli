package cmd

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var morpheusCmd = &cobra.Command{
	Use:   "morpheus",
	Short: "Manage HPE Morpheus clusters",
	Long: providerGroupLong(`Create HPE Morpheus clusters, read the clouds, groups, layouts, networks and
service plans a create needs, stop and start a cluster, and manage its
bastion, control plane, nodes and OS patches.`, false),
}

var morpheusCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new HPE Morpheus cluster",
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		description, _ := cmd.Flags().GetString("description")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
		groupID, _ := cmd.Flags().GetInt64("group-id")
		cloudID, _ := cmd.Flags().GetInt64("cloud-id")
		networkID, _ := cmd.Flags().GetInt64("network-id")
		layoutID, _ := cmd.Flags().GetInt64("layout-id")
		virtualImageID, _ := cmd.Flags().GetInt64("virtual-image-id")
		bastionPlanID, _ := cmd.Flags().GetInt64("bastion-plan-id")
		controlPlaneCount, _ := cmd.Flags().GetInt("control-plane-count")
		controlPlanePlanID, _ := cmd.Flags().GetInt64("control-plane-plan-id")
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		workerPlanID, _ := cmd.Flags().GetInt64("worker-plan-id")
		distribution, _ := cmd.Flags().GetString("distribution")
		kubernetesVersion, _ := cmd.Flags().GetString("kubernetes-version")
		etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
		etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
		etcdPlanID, _ := cmd.Flags().GetInt64("etcd-plan-id")
		cni, _ := cmd.Flags().GetString("cni")
		includeNetworking, _ := cmd.Flags().GetBool("include-networking")
		gatewayAPI, gatewayAPIError := resolveGatewayAPI(cmd, includeNetworking)
		if gatewayAPIError != nil {
			return gatewayAPIError
		}
		includeDNS, _ := cmd.Flags().GetBool("include-dns")
		gitops, gitopsError := onPremisesGitopsSourceFromFlags(cmd, includeNetworking)
		if gitopsError != nil {
			return gitopsError
		}
		k3sDisabledComponents, k3sError := k3sDisabledComponentsFromFlags(cmd, distribution)
		if k3sError != nil {
			return k3sError
		}
		nodeGroups, nodeGroupsError := createNodeGroupsFromFlags(cmd, morpheusNodeGroupRules, distribution)
		if nodeGroupsError != nil {
			return nodeGroupsError
		}
		if workersError := checkCreateWorkers(cmd, morpheusNodeGroupRules, nodeGroups, distribution); workersError != nil {
			return workersError
		}

		request := client.CreateMorpheusClusterRequest{
			Name:                 name,
			CredentialID:         credentialID,
			SSHKeyCredentialID:   sshKeyCredentialID,
			GroupID:              groupID,
			CloudID:              cloudID,
			NetworkID:            networkID,
			LayoutID:             layoutID,
			BastionPlanID:        bastionPlanID,
			ControlPlaneCount:    controlPlaneCount,
			ControlPlanePlanID:   controlPlanePlanID,
			WorkerCount:          workerCount,
			WorkerPlanID:         workerPlanID,
			Distribution:         distribution,
			EtcdTopology:         etcdTopology,
			EtcdNodeCount:        etcdNodeCount,
			CNI:                  cni,
			IncludeNetworking:    includeNetworking,
			GatewayAPI:           gatewayAPI,
			IncludeDNS:           includeDNS,
			GitopsCredentialName: gitops.CredentialName,
			GitopsRepository:     gitops.Repository,
			GitopsBranch:         gitops.Branch,
			GitopsProvider:       gitops.Provider,
			GitopsWorkspace:      gitops.Workspace,
			GitopsRepoSlug:       gitops.RepoSlug,
		}
		if description != "" {
			request.Description = &description
		}
		request.K3sDisabledComponents = k3sDisabledComponents
		if len(nodeGroups) > 0 {
			// The groups are the workers: the default pool's fields are
			// cleared so the request says one thing.
			request.NodeGroups = morpheusNodeGroupRequests(nodeGroups)
			request.WorkerCount = 0
		}
		if kubernetesVersion != "" {
			request.KubernetesVersion = &kubernetesVersion
		}
		if virtualImageID > 0 {
			request.VirtualImageID = &virtualImageID
		}
		if etcdPlanID > 0 {
			request.EtcdPlanID = &etcdPlanID
		}

		environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
		if classificationError != nil {
			return classificationError
		}
		request.Environment = environment
		request.Criticality = criticality

		if isCreatePreflight(cmd) {
			return runCreatePreflight(cmd, "HPE Morpheus", func() (*client.CreatePreflightResult, error) {
				return apiClient.PreflightMorpheusCluster(request)
			})
		}
		printCreationEstimate(cmd, request)
		result, createError := apiClient.CreateMorpheusCluster(request)
		if createError != nil {
			return fmt.Errorf("creating HPE Morpheus cluster: %w", createError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("HPE Morpheus cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

// morpheusPreflightCmd runs the HPE Morpheus create's checks over the create's own
// flags and request, without creating anything.
var morpheusPreflightCmd = newCreatePreflightCommand(morpheusCreateCmd, "HPE Morpheus",
	"the request's shape, the organisation's billing standing, whether the cloud, group and layout can provision every service plan the cluster uses, the Kubernetes version, the cluster name, the credential and the SSH key. The group, cloud, network, layout and image are checked when the cluster is built, as for a create")

var morpheusStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop an HPE Morpheus cluster",
	Long:  "Stop an HPE Morpheus cluster's instances while keeping its configuration so it can be started again later.",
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

		result, stopError := apiClient.StopMorpheusCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping cluster: %w", stopError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("HPE Morpheus cluster stop initiated."))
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

var morpheusStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped HPE Morpheus cluster",
	Long:  "Start (re-provision) a stopped HPE Morpheus cluster. Use --scope control_plane to bring up only the control plane.",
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

		result, startError := apiClient.StartMorpheusCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(cmd), RestoreSnapshotID: restoreSnapshotIDFlag(cmd), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(cmd)})
		if startError != nil {
			return fmt.Errorf("starting cluster: %w", startError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("HPE Morpheus cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

var morpheusWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for an HPE Morpheus cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, fetchError := apiClient.GetMorpheusWorkerCount(clusterID)
		if fetchError != nil {
			return fmt.Errorf("fetching worker count: %w", fetchError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("Worker Count: %d\n", result.WorkerCount)
		fmt.Printf("  Min: %d\n", result.Min)
		fmt.Printf("  Max: %d\n", result.Max)
		return nil
	},
})

var morpheusK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for an HPE Morpheus cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, fetchError := apiClient.GetMorpheusK8sVersion(clusterID)
		if fetchError != nil {
			return fmt.Errorf("fetching Kubernetes version: %w", fetchError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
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

var morpheusGroupsCmd = &cobra.Command{
	Use:   "groups",
	Short: "List HPE Morpheus groups available to a credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		groups, listError := apiClient.ListMorpheusGroups(credentialID)
		if listError != nil {
			return fmt.Errorf("listing groups: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(groups)); renderError != nil || handled {
			return renderError
		}
		if len(groups) == 0 {
			fmt.Println("No groups available for this credential.")
			return nil
		}
		fmt.Printf("Groups available to credential %s:\n", credentialID)
		for _, group := range groups {
			location := ""
			if group.Location != nil && *group.Location != "" {
				location = " (" + *group.Location + ")"
			}
			fmt.Printf("  %-8d %s%s\n", group.ID, group.Name, location)
		}
		return nil
	},
}

var morpheusCloudsCmd = &cobra.Command{
	Use:   "clouds",
	Short: "List HPE Morpheus clouds available to a credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		clouds, listError := apiClient.ListMorpheusClouds(credentialID)
		if listError != nil {
			return fmt.Errorf("listing clouds: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(clouds)); renderError != nil || handled {
			return renderError
		}
		if len(clouds) == 0 {
			fmt.Println("No clouds available for this credential.")
			return nil
		}
		fmt.Printf("Clouds available to credential %s:\n", credentialID)
		for _, cloud := range clouds {
			cloudType := ""
			if cloud.CloudType != nil && *cloud.CloudType != "" {
				cloudType = " (" + *cloud.CloudType + ")"
			}
			fmt.Printf("  %-8d %s%s\n", cloud.ID, cloud.Name, cloudType)
		}
		return nil
	},
}

var morpheusPlansCmd = &cobra.Command{
	Use:   "plans",
	Short: "List HPE Morpheus service plans available to a credential",
	Long: `List HPE Morpheus service plans. Plan IDs are numeric: pass the number in
the first column to --bastion-plan-id, --control-plane-plan-id, --worker-plan-id
and --etcd-plan-id, or as a node group's plan.

With --credential-id alone this lists every plan the credential sees, and a
create refuses a plan the chosen cloud, group and layout cannot provision.
Add --cloud-id, --group-id and --layout-id (all three) to list only the plans
that placement can provision: Morpheus' own answer, the one a create checks
its plans against.

Pass --cluster instead of --credential-id to list the plans an existing
cluster's own cloud, group and layout can provision: the plans its node
groups can take.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, clusterID, sourceError := catalogCredentialOrCluster(cmd, "cloud-id", "group-id", "layout-id")
		if sourceError != nil {
			return sourceError
		}
		cloudID, _ := cmd.Flags().GetInt64("cloud-id")
		groupID, _ := cmd.Flags().GetInt64("group-id")
		layoutID, _ := cmd.Flags().GetInt64("layout-id")
		placementFlags := 0
		for _, flagName := range []string{"cloud-id", "group-id", "layout-id"} {
			if cmd.Flags().Changed(flagName) {
				placementFlags++
			}
		}
		if placementFlags != 0 && placementFlags != 3 {
			return withExitCode(exitUsage, errors.New("pass all of --cloud-id, --group-id and --layout-id, or none of them"))
		}
		if placementFlags == 3 && (cloudID < 1 || groupID < 1 || layoutID < 1) {
			return withExitCode(exitUsage, errors.New("--cloud-id, --group-id and --layout-id must be positive Morpheus IDs"))
		}

		var plans []client.MorpheusPlan
		var listError error
		header := fmt.Sprintf("Service plans available to credential %s", credentialID)
		switch {
		case clusterID != "":
			plans, listError = apiClient.ListMorpheusClusterProvisionablePlans(clusterID)
			header = "Service plans the cluster's cloud, group and layout can provision"
		case placementFlags == 3:
			plans, listError = apiClient.ListMorpheusPlacementPlans(credentialID, cloudID, groupID, layoutID)
			header = fmt.Sprintf("Service plans HPE Morpheus can provision in cloud %d, group %d and layout %d", cloudID, groupID, layoutID)
		default:
			plans, listError = apiClient.ListMorpheusPlans(credentialID)
		}
		if listError != nil {
			return fmt.Errorf("listing plans: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(plans)); renderError != nil || handled {
			return renderError
		}
		if len(plans) == 0 {
			if clusterID != "" {
				fmt.Println("No plans available to this cluster.")
			} else {
				fmt.Println("No plans available for this credential.")
			}
			return nil
		}
		fmt.Printf("%s:\n", header)
		for _, plan := range plans {
			details := []string{}
			if plan.MaxCores != nil {
				details = append(details, fmt.Sprintf("%d cores", *plan.MaxCores))
			}
			if plan.MaxMemoryBytes != nil {
				details = append(details, fmt.Sprintf("%.1f GB RAM", float64(*plan.MaxMemoryBytes)/(1024*1024*1024)))
			}
			detail := ""
			if len(details) > 0 {
				detail = " (" + strings.Join(details, ", ") + ")"
			}
			fmt.Printf("  %-8d %s%s\n", plan.ID, plan.Name, detail)
		}
		return nil
	},
}

var morpheusImagesCmd = &cobra.Command{
	Use:   "images",
	Short: "List HPE Morpheus virtual images available to a credential",
	Long: `List the HPE Morpheus virtual images a credential can see, sorted by name.
Image IDs are numeric: pass the number in the ID column to
'ankra cluster morpheus create --virtual-image-id'.

All images are listed by default; --filter-type narrows the list to Morpheus'
user, system or synced images, and --phrase to a partial name or description
match. The Clouds column lists the clouds each image has a copy in; an image
can only be provisioned in a cloud that has one.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		filterType, _ := cmd.Flags().GetString("filter-type")
		phrase, _ := cmd.Flags().GetString("phrase")
		// "all" is the flag's default and the one value meaning every
		// image; it is sent as given, so the platform's own default never
		// decides what is listed.
		switch filterType {
		case "all", "user", "system", "synced":
		default:
			return withExitCode(exitUsage, fmt.Errorf("--filter-type must be all, user, system or synced, got %q", filterType))
		}

		images, listError := apiClient.ListMorpheusVirtualImages(credentialID, filterType, phrase)
		if listError != nil {
			return fmt.Errorf("listing virtual images: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, images); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(images) == 0 {
			fmt.Println("No virtual images match for this credential.")
			return nil
		}
		imagesTable := table.NewWriter()
		imagesTable.SetOutputMirror(os.Stdout)
		imagesTable.SetStyle(table.StyleRounded)
		imagesTable.AppendHeader(table.Row{"ID", "Name", "Type", "OS", "Visibility", "Status", "Clouds"})
		for _, image := range images {
			imagesTable.AppendRow(table.Row{
				image.ID, image.Name, morpheusOptionalText(image.ImageType), morpheusOptionalText(image.OSType),
				morpheusOptionalText(image.Visibility), morpheusOptionalText(image.Status), morpheusImageClouds(image.CloudIDs),
			})
		}
		imagesTable.Render()
		return nil
	},
}

// morpheusOptionalText renders a field Morpheus may leave out: "-" when it
// sent nothing, which is not the same as an empty value.
func morpheusOptionalText(value *string) string {
	if value == nil {
		return "-"
	}
	return *value
}

// morpheusImageClouds renders an image's cloud IDs: "-" when Morpheus sent
// no locations, "none" when it sent an empty list.
func morpheusImageClouds(cloudIDs []int64) string {
	if cloudIDs == nil {
		return "-"
	}
	if len(cloudIDs) == 0 {
		return "none"
	}
	rendered := make([]string, 0, len(cloudIDs))
	for _, cloudID := range cloudIDs {
		rendered = append(rendered, strconv.FormatInt(cloudID, 10))
	}
	return strings.Join(rendered, ", ")
}

var morpheusLayoutsCmd = &cobra.Command{
	Use:   "layouts",
	Short: "List HPE Morpheus instance-type layouts available to a credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		layouts, listError := apiClient.ListMorpheusLayouts(credentialID)
		if listError != nil {
			return fmt.Errorf("listing layouts: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(layouts)); renderError != nil || handled {
			return renderError
		}
		if len(layouts) == 0 {
			fmt.Println("No layouts available for this credential.")
			return nil
		}
		fmt.Printf("Instance-type layouts available to credential %s:\n", credentialID)
		for _, layout := range layouts {
			provisionType := ""
			if layout.ProvisionType != nil && *layout.ProvisionType != "" {
				provisionType = " (" + *layout.ProvisionType + ")"
			}
			fmt.Printf("  %-8d %-40s instance-type=%s%s\n",
				layout.ID, layout.Name, layout.InstanceTypeName, provisionType)
		}
		return nil
	},
}

var morpheusNetworksCmd = &cobra.Command{
	Use:   "networks",
	Short: "List HPE Morpheus networks available to a credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		networks, listError := apiClient.ListMorpheusNetworks(credentialID)
		if listError != nil {
			return fmt.Errorf("listing networks: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(networks)); renderError != nil || handled {
			return renderError
		}
		if len(networks) == 0 {
			fmt.Println("No networks available for this credential.")
			return nil
		}
		fmt.Printf("Networks available to credential %s:\n", credentialID)
		for _, network := range networks {
			cidr := ""
			if network.CIDR != nil && *network.CIDR != "" {
				cidr = " " + *network.CIDR
			}
			cloud := ""
			if network.CloudID != nil {
				cloud = fmt.Sprintf(" cloud=%d", *network.CloudID)
			}
			fmt.Printf("  %-8d %s%s%s\n", network.ID, network.Name, cidr, cloud)
		}
		return nil
	},
}

func init() {
	morpheusCreateCmd.Flags().String("name", "", "Cluster name (required)")
	morpheusCreateCmd.Flags().String("description", "", "Cluster description")
	morpheusCreateCmd.Flags().String("credential-id", "", "HPE Morpheus API credential ID (required)")
	morpheusCreateCmd.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
	morpheusCreateCmd.Flags().Int64("group-id", 0, "Morpheus group ID (required; see 'ankra cluster morpheus groups')")
	morpheusCreateCmd.Flags().Int64("cloud-id", 0, "Morpheus cloud ID (required; see 'ankra cluster morpheus clouds')")
	morpheusCreateCmd.Flags().Int64("network-id", 0, "Morpheus network ID (required; see 'ankra cluster morpheus networks')")
	morpheusCreateCmd.Flags().Int64("layout-id", 0, "Morpheus instance-type layout ID (required; see 'ankra cluster morpheus layouts')")
	morpheusCreateCmd.Flags().Int64("virtual-image-id", 0, "Morpheus virtual image ID (optional; see 'ankra cluster morpheus images')")
	morpheusCreateCmd.Flags().Int64("bastion-plan-id", 0, "Service plan ID for the bastion (required; see 'ankra cluster morpheus plans')")
	morpheusCreateCmd.Flags().Int("control-plane-count", 1, "Number of control plane nodes")
	morpheusCreateCmd.Flags().Int64("control-plane-plan-id", 0, "Service plan ID for control plane nodes (required)")
	morpheusCreateCmd.Flags().Int("worker-count", 1, "Number of worker nodes")
	morpheusCreateCmd.Flags().Int64("worker-plan-id", 0, "Service plan ID for worker nodes (required)")
	morpheusCreateCmd.Flags().String("distribution", "kubeadm", "Kubernetes distribution: kubeadm (default, vanilla upstream Kubernetes with Cilium) or k3s")
	morpheusCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version (optional; see 'ankra cluster kubeadm-versions' or 'ankra cluster k3s-versions')")
	morpheusCreateCmd.Flags().String("etcd-topology", "stacked", "etcd topology for kubeadm clusters: stacked (on control plane) or external (dedicated instances)")
	morpheusCreateCmd.Flags().Int("etcd-node-count", 3, "Number of dedicated etcd nodes when --etcd-topology=external (3 or 5)")
	morpheusCreateCmd.Flags().Int64("etcd-plan-id", 0, "Service plan ID for dedicated etcd nodes when --etcd-topology=external (optional)")
	morpheusCreateCmd.Flags().String("cni", "", "CNI plugin (optional; the platform default is used when omitted)")
	morpheusCreateCmd.Flags().Bool("include-networking", true, includeNetworkingOnPremisesFlagUsage)
	registerIncludeDNSFlag(morpheusCreateCmd)
	registerGatewayAPIFlag(morpheusCreateCmd)
	registerCreateGitopsFlags(morpheusCreateCmd)
	registerClusterClassificationFlags(morpheusCreateCmd)

	registerK3sDisabledComponentsFlag(morpheusCreateCmd)
	registerCreateNodeGroupFlag(morpheusNodeGroupRules, morpheusCreateCmd)
	_ = morpheusCreateCmd.MarkFlagRequired("name")
	_ = morpheusCreateCmd.MarkFlagRequired("credential-id")
	_ = morpheusCreateCmd.MarkFlagRequired("group-id")
	_ = morpheusCreateCmd.MarkFlagRequired("cloud-id")
	_ = morpheusCreateCmd.MarkFlagRequired("network-id")
	_ = morpheusCreateCmd.MarkFlagRequired("layout-id")
	_ = morpheusCreateCmd.MarkFlagRequired("bastion-plan-id")
	_ = morpheusCreateCmd.MarkFlagRequired("control-plane-plan-id")
	_ = morpheusCreateCmd.MarkFlagRequired("worker-plan-id")

	morpheusStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(morpheusStartCmd)

	for _, catalogCmd := range []*cobra.Command{morpheusGroupsCmd, morpheusCloudsCmd, morpheusLayoutsCmd, morpheusNetworksCmd, morpheusImagesCmd} {
		catalogCmd.Flags().String("credential-id", "", "HPE Morpheus API credential ID (required)")
		_ = catalogCmd.MarkFlagRequired("credential-id")
	}
	registerCatalogSourceFlags("HPE Morpheus API credential ID", morpheusPlansCmd)
	morpheusPlansCmd.Flags().Int64("cloud-id", 0, "Morpheus cloud ID; with --group-id and --layout-id, list only the plans that placement can provision")
	morpheusPlansCmd.Flags().Int64("group-id", 0, "Morpheus group ID (with --cloud-id and --layout-id)")
	morpheusPlansCmd.Flags().Int64("layout-id", 0, "Morpheus instance layout ID (with --cloud-id and --group-id)")
	morpheusImagesCmd.Flags().String("filter-type", "all", "Which images to list: all, user, system or synced")
	morpheusImagesCmd.Flags().String("phrase", "", "Only images whose name or description contains this text")
	registerStructuredOutputFlags(morpheusImagesCmd)

	registerStructuredOutputFlags(
		morpheusCreateCmd,
		morpheusStopCmd,
		morpheusStartCmd,
		morpheusWorkersCmd,
		morpheusK8sVersionCmd,
		morpheusGroupsCmd,
		morpheusCloudsCmd,
		morpheusPlansCmd,
		morpheusLayoutsCmd,
		morpheusNetworksCmd,
	)

	morpheusCmd.AddCommand(morpheusCreateCmd)
	morpheusCmd.AddCommand(morpheusGroupsCmd)
	morpheusCmd.AddCommand(morpheusCloudsCmd)
	morpheusCmd.AddCommand(morpheusPlansCmd)
	morpheusCmd.AddCommand(morpheusImagesCmd)
	morpheusCmd.AddCommand(morpheusLayoutsCmd)
	morpheusCmd.AddCommand(morpheusNetworksCmd)
	morpheusStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands (also stops a cluster that is still being created)")
	registerThreeStateFlag(morpheusStopCmd, "preserve-state", preserveStateFlagUsage)
	morpheusStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	morpheusCmd.AddCommand(morpheusStopCmd)
	morpheusCmd.AddCommand(morpheusStartCmd)
	morpheusCmd.AddCommand(morpheusWorkersCmd)
	morpheusCmd.AddCommand(morpheusK8sVersionCmd)

	attachCreatePreflight(morpheusCmd, morpheusCreateCmd, morpheusPreflightCmd)

	clusterCmd.AddCommand(morpheusCmd)
}
