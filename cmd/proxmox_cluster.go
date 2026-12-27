package cmd

import (
	"errors"
	"fmt"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var proxmoxCmd = &cobra.Command{
	Use:     "proxmox",
	Aliases: []string{"pve"},
	Short:   "Manage Proxmox VE clusters",
	Long: providerGroupLong(`Create Proxmox VE clusters, read the hosts, bridges, storages, templates and
size presets a create needs, stop and start a cluster, and manage its
bastion, control plane, nodes and OS patches.`, true),
}

// validateProxmoxOverlayFlags refuses the overlay flag pairs the platform
// would refuse, before the request leaves the machine: an unknown mode,
// and wireguard_mesh without the site address other sites dial.
func validateProxmoxOverlayFlags(networkMode string, sitePublicIP string) error {
	switch networkMode {
	case "", "private_network":
		if sitePublicIP != "" {
			return fmt.Errorf("--site-public-ip needs --network-mode wireguard_mesh")
		}
		return nil
	case "wireguard_mesh":
		if sitePublicIP == "" {
			return fmt.Errorf("--network-mode wireguard_mesh needs --site-public-ip: the address other sites dial this cluster's bastion on")
		}
		return nil
	default:
		return fmt.Errorf("unsupported --network-mode %q: must be private_network or wireguard_mesh", networkMode)
	}
}

var proxmoxCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new Proxmox VE cluster",
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		description, _ := cmd.Flags().GetString("description")
		credentialID, _ := cmd.Flags().GetString("credential-id")
		sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
		node, _ := cmd.Flags().GetString("node")
		placementNodes, _ := cmd.Flags().GetStringSlice("placement-nodes")
		bridge, _ := cmd.Flags().GetString("bridge")
		storage, _ := cmd.Flags().GetString("storage")
		template, _ := cmd.Flags().GetString("template")
		bastionInstanceType, _ := cmd.Flags().GetString("bastion-instance-type")
		controlPlaneCount, _ := cmd.Flags().GetInt("control-plane-count")
		controlPlaneInstanceType, _ := cmd.Flags().GetString("control-plane-instance-type")
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		workerInstanceType, _ := cmd.Flags().GetString("worker-instance-type")
		distribution, _ := cmd.Flags().GetString("distribution")
		kubernetesVersion, _ := cmd.Flags().GetString("kubernetes-version")
		etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
		etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
		etcdInstanceType, _ := cmd.Flags().GetString("etcd-instance-type")
		cni, _ := cmd.Flags().GetString("cni")
		networkMode, _ := cmd.Flags().GetString("network-mode")
		sitePublicIP, _ := cmd.Flags().GetString("site-public-ip")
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
		if validationError := validateProxmoxOverlayFlags(networkMode, sitePublicIP); validationError != nil {
			return validationError
		}
		k3sDisabledComponents, k3sError := k3sDisabledComponentsFromFlags(cmd, distribution)
		if k3sError != nil {
			return k3sError
		}
		nodeGroups, nodeGroupsError := createNodeGroupsFromFlags(cmd, proxmoxNodeGroupRules, distribution)
		if nodeGroupsError != nil {
			return nodeGroupsError
		}
		if workersError := checkCreateWorkers(cmd, proxmoxNodeGroupRules, nodeGroups, distribution); workersError != nil {
			return workersError
		}

		request := client.CreateProxmoxClusterRequest{
			Name:                     name,
			CredentialID:             credentialID,
			SSHKeyCredentialID:       sshKeyCredentialID,
			Node:                     node,
			PlacementNodes:           placementNodes,
			Bridge:                   bridge,
			Storage:                  storage,
			Template:                 template,
			BastionInstanceType:      bastionInstanceType,
			ControlPlaneCount:        controlPlaneCount,
			ControlPlaneInstanceType: controlPlaneInstanceType,
			WorkerCount:              workerCount,
			WorkerInstanceType:       workerInstanceType,
			Distribution:             distribution,
			EtcdTopology:             etcdTopology,
			EtcdNodeCount:            etcdNodeCount,
			EtcdInstanceType:         etcdInstanceType,
			CNI:                      cni,
			NetworkMode:              networkMode,
			SitePublicIP:             sitePublicIP,
			IncludeNetworking:        includeNetworking,
			GatewayAPI:               gatewayAPI,
			IncludeDNS:               includeDNS,
			GitopsCredentialName:     gitops.CredentialName,
			GitopsRepository:         gitops.Repository,
			GitopsBranch:             gitops.Branch,
			GitopsProvider:           gitops.Provider,
			GitopsWorkspace:          gitops.Workspace,
			GitopsRepoSlug:           gitops.RepoSlug,
		}
		if description != "" {
			request.Description = &description
		}
		request.K3sDisabledComponents = k3sDisabledComponents
		if len(nodeGroups) > 0 {
			// The groups are the workers: the default pool's fields are
			// cleared so the request says one thing.
			request.NodeGroups = createNodeGroupRequests(nodeGroups)
			request.WorkerCount = 0
			request.WorkerInstanceType = ""
		}
		if kubernetesVersion != "" {
			request.KubernetesVersion = &kubernetesVersion
		}

		environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
		if classificationError != nil {
			return classificationError
		}
		request.Environment = environment
		request.Criticality = criticality

		if isCreatePreflight(cmd) {
			return runCreatePreflight(cmd, "Proxmox VE", func() (*client.CreatePreflightResult, error) {
				return apiClient.PreflightProxmoxCluster(request)
			})
		}
		printCreationEstimate(cmd, request)
		result, createError := apiClient.CreateProxmoxCluster(request)
		if createError != nil {
			return fmt.Errorf("creating Proxmox VE cluster: %w", createError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("Proxmox VE cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

// proxmoxPreflightCmd runs the Proxmox VE create's checks over the create's own
// flags and request, without creating anything.
var proxmoxPreflightCmd = newCreatePreflightCommand(proxmoxCreateCmd, "Proxmox VE",
	"the request's shape, the organisation's billing standing, the network mode, the credential, every placement host (online, room for the cluster's VMs, the storage, the bridge and a clone template), the Kubernetes version, the cluster name and the SSH key")

var proxmoxStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop a Proxmox VE cluster",
	Long:  "Stop a Proxmox VE cluster's virtual machines while keeping its configuration so it can be started again later.",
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

		result, stopError := apiClient.StopProxmoxCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping cluster: %w", stopError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Proxmox VE cluster stop initiated."))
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

var proxmoxStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped Proxmox VE cluster",
	Long:  "Start (re-provision) a stopped Proxmox VE cluster. Use --scope control_plane to bring up only the control plane.",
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

		result, startError := apiClient.StartProxmoxCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(cmd), RestoreSnapshotID: restoreSnapshotIDFlag(cmd), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(cmd)})
		if startError != nil {
			return fmt.Errorf("starting cluster: %w", startError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("Proxmox VE cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

var proxmoxWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for a Proxmox VE cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, fetchError := apiClient.GetProxmoxWorkerCount(clusterID)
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

var proxmoxK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for a Proxmox VE cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}

		result, fetchError := apiClient.GetProxmoxK8sVersion(clusterID)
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

var proxmoxHostsCmd = &cobra.Command{
	Use:   "hosts",
	Short: "List Proxmox VE host nodes available to a credential",
	Long:  "List the Proxmox VE host nodes the supplied credential can deploy virtual machines on.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")

		hosts, listError := apiClient.ListProxmoxNodes(credentialID)
		if listError != nil {
			return fmt.Errorf("listing host nodes: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(hosts)); renderError != nil || handled {
			return renderError
		}
		if len(hosts) == 0 {
			fmt.Println("No host nodes available for this credential.")
			return nil
		}
		fmt.Printf("Host nodes available to credential %s:\n", credentialID)
		for _, host := range hosts {
			fmt.Printf("  %-20s %s (%d CPUs, %.1f GB RAM)\n",
				host.Node, host.Status, host.CPUCount, float64(host.MemoryBytes)/(1024*1024*1024))
		}
		return nil
	},
}

var proxmoxStoragesCmd = &cobra.Command{
	Use:   "storages",
	Short: "List Proxmox VE storages on a host node",
	Long: "List the storages on a Proxmox VE host node, with whether each is shared across the Proxmox cluster " +
		"or local to that node.\n\n" +
		"A host-spread cluster (--placement-nodes) needs its --storage on every placement node: a shared storage " +
		"is, a node-local one only when each node has a storage of that name. Only an active storage that holds " +
		"VM images (content: images) can take the cluster's disks.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		node, _ := cmd.Flags().GetString("node")

		storages, listError := apiClient.ListProxmoxStorages(credentialID, node)
		if listError != nil {
			return fmt.Errorf("listing storages: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(storages)); renderError != nil || handled {
			return renderError
		}
		if len(storages) == 0 {
			fmt.Println("No storages found.")
			return nil
		}
		fmt.Printf("Storages on node %s:\n", node)
		for _, storage := range storages {
			active := "active"
			if !storage.Active {
				active = "inactive"
			}
			fmt.Printf("  %-20s %-10s %s, %s, %.1f/%.1f GB free (content: %s)\n",
				storage.Storage, storage.Type, active, proxmoxStorageReach(storage),
				float64(storage.AvailableBytes)/(1024*1024*1024),
				float64(storage.TotalBytes)/(1024*1024*1024),
				strings.Join(storage.Content, ","))
		}
		return nil
	},
}

var proxmoxBridgesCmd = &cobra.Command{
	Use:   "bridges",
	Short: "List Proxmox VE network bridges on a host node",
	Long: "List the networks a cluster's VMs can attach to on a Proxmox VE host node: the node's Linux bridges " +
		"(host bridge) and the Proxmox SDN vnets (SDN vnet), whose VM addresses the SDN IPAM allocates.\n\n" +
		"A host-spread cluster (--placement-nodes) needs its --bridge on every placement node: an SDN vnet spans " +
		"the Proxmox cluster, a host bridge only when each node has a bridge of that name.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		node, _ := cmd.Flags().GetString("node")

		bridges, listError := apiClient.ListProxmoxBridges(credentialID, node)
		if listError != nil {
			return fmt.Errorf("listing bridges: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(bridges)); renderError != nil || handled {
			return renderError
		}
		if len(bridges) == 0 {
			fmt.Println("No bridges found.")
			return nil
		}
		fmt.Printf("Bridges on node %s:\n", node)
		for _, bridge := range bridges {
			active := "active"
			if !bridge.Active {
				active = "inactive"
			}
			cidr := ""
			if bridge.CIDR != nil {
				cidr = " " + *bridge.CIDR
			}
			fmt.Printf("  %-12s %-8s %-11s%s\n", bridge.Name, active, proxmoxBridgeSourceLabel(bridge.Source), cidr)
		}
		return nil
	},
}

var proxmoxTemplatesCmd = &cobra.Command{
	Use:   "templates",
	Short: "List Proxmox VE VM templates on a host node",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		node, _ := cmd.Flags().GetString("node")

		templates, listError := apiClient.ListProxmoxTemplates(credentialID, node)
		if listError != nil {
			return fmt.Errorf("listing templates: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(templates)); renderError != nil || handled {
			return renderError
		}
		if len(templates) == 0 {
			fmt.Println("No templates found.")
			return nil
		}
		fmt.Printf("Templates on node %s:\n", node)
		for _, template := range templates {
			fmt.Printf("  %-8d %-40s node=%s\n", template.VMID, template.Name, template.Node)
		}
		return nil
	},
}

var proxmoxSizesCmd = &cobra.Command{
	Use:   "sizes",
	Short: "List Proxmox VE instance-size presets",
	Long:  "List the instance-size presets (px-small, px-medium, ...) accepted by the Proxmox VE instance-type flags.",
	RunE: func(cmd *cobra.Command, args []string) error {
		sizes, listError := apiClient.ListProxmoxSizes()
		if listError != nil {
			return fmt.Errorf("listing sizes: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, catalogItems(sizes)); renderError != nil || handled {
			return renderError
		}
		if len(sizes) == 0 {
			fmt.Println("No sizes found.")
			return nil
		}
		for _, size := range sizes {
			available := "yes"
			if !size.Available {
				available = "no"
			}
			fmt.Printf("  %-12s %d vCPU, %d MB RAM, %d GB disk (available: %s)\n",
				size.Slug, size.VCPUs, size.MemoryMB, size.DiskGB, available)
		}
		return nil
	},
}

// proxmoxStorageReach says whether a storage is shared across the Proxmox
// cluster or local to the node it was listed on.
func proxmoxStorageReach(storage client.ProxmoxStorage) string {
	if storage.Shared {
		return "shared"
	}
	return "node-local"
}

// proxmoxBridgeSourceLabel names where a bridge comes from: a Linux bridge
// on the host or a Proxmox SDN vnet. A platform that does not send the
// source yet leaves it blank.
func proxmoxBridgeSourceLabel(source string) string {
	switch source {
	case client.ProxmoxBridgeSourceHost:
		return "host bridge"
	case client.ProxmoxBridgeSourceSDN:
		return "SDN vnet"
	default:
		return source
	}
}

// onPremisesGitopsSourceFromFlags reads the GitOps source flags of a Proxmox
// VE or HPE Morpheus create. The platform connects the cluster to its
// repository when it publishes the networking stack, so a repository without
// --include-networking is refused here (exit 2), as the platform refuses it.
func onPremisesGitopsSourceFromFlags(cmd *cobra.Command, includeNetworking bool) (createGitopsSource, error) {
	gitops, gitopsError := createGitopsSourceFromFlags(cmd)
	if gitopsError != nil {
		return createGitopsSource{}, gitopsError
	}
	if gitops.Repository != nil && !includeNetworking {
		return createGitopsSource{}, withExitCode(exitUsage, errors.New("a GitOps repository needs the networking stack on "+
			"Proxmox VE and HPE Morpheus: the cluster is connected to its repository when Ankra publishes that stack. "+
			"Drop --include-networking=false, or create the cluster without the --gitops-* flags and connect the repository afterwards"))
	}
	return gitops, nil
}

// includeNetworkingOnPremisesFlagUsage is --include-networking on Proxmox VE
// and HPE Morpheus, which have no cloud load balancer: Traefik is exposed the
// way the distribution can serve it (scheduler cloudprovstack
// ProxmoxTraefikProfile and MorpheusTraefikProfile).
const includeNetworkingOnPremisesFlagUsage = "Install Traefik + cert-manager as Ankra-managed stacks for ingress (default on). " +
	"On k3s Traefik is a LoadBalancer service that k3s's built-in service load balancer serves on the nodes' addresses; " +
	"kubeadm has no such load balancer, so there Traefik is a NodePort service on every node"

func init() {
	proxmoxCreateCmd.Flags().String("name", "", "Cluster name (required)")
	proxmoxCreateCmd.Flags().String("description", "", "Cluster description")
	proxmoxCreateCmd.Flags().String("credential-id", "", "Proxmox VE API credential ID (required)")
	proxmoxCreateCmd.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
	proxmoxCreateCmd.Flags().String("node", "", "Proxmox VE host node to deploy on (required; see 'ankra cluster proxmox hosts')")
	proxmoxCreateCmd.Flags().StringSlice("placement-nodes", nil, "More Proxmox VE hosts to spread the cluster's VMs across besides --node (comma-separated or repeated; optional). "+
		"Two or more hosts in all turn on host-spread placement, which needs --control-plane-count 3 or more (so the control "+
		"plane keeps quorum when a host is lost) and every listed host online")
	proxmoxCreateCmd.Flags().String("bridge", "", "Network bridge for cluster VMs (required; see 'ankra cluster proxmox bridges')")
	proxmoxCreateCmd.Flags().String("storage", "", "Storage for VM disks (default local-lvm; see 'ankra cluster proxmox storages')")
	proxmoxCreateCmd.Flags().String("template", "", "VM template name (optional). Omitted, Ankra clones its own template, ankra-ubuntu-24-04, which saving the Proxmox credential builds, and refuses the create when that template is not on the node; it never picks one of your own templates unless you name it")
	proxmoxCreateCmd.Flags().String("bastion-instance-type", "", "Bastion instance-size preset (server default: px-small)")
	proxmoxCreateCmd.Flags().Int("control-plane-count", 1, "Number of control plane nodes")
	proxmoxCreateCmd.Flags().String("control-plane-instance-type", "", "Control plane instance-size preset (server default: px-medium)")
	proxmoxCreateCmd.Flags().Int("worker-count", 1, "Number of worker nodes")
	proxmoxCreateCmd.Flags().String("worker-instance-type", "", "Worker instance-size preset (server default: px-medium)")
	proxmoxCreateCmd.Flags().String("distribution", "kubeadm", "Kubernetes distribution: kubeadm (default, vanilla upstream Kubernetes with Cilium) or k3s")
	proxmoxCreateCmd.Flags().String("kubernetes-version", "", "Kubernetes version (optional; see 'ankra cluster kubeadm-versions' or 'ankra cluster k3s-versions')")
	proxmoxCreateCmd.Flags().String("etcd-topology", "stacked", "etcd topology for kubeadm clusters: stacked (on control plane) or external (dedicated VMs)")
	proxmoxCreateCmd.Flags().Int("etcd-node-count", 3, "Number of dedicated etcd nodes when --etcd-topology=external (3 or 5)")
	proxmoxCreateCmd.Flags().String("etcd-instance-type", "", "Instance-size preset for dedicated etcd nodes when --etcd-topology=external (server default: px-medium)")
	proxmoxCreateCmd.Flags().String("cni", "", "CNI plugin (optional; the platform default is used when omitted)")
	proxmoxCreateCmd.Flags().String("network-mode", "", "Network mode: private_network (default) or wireguard_mesh. wireguard_mesh puts the nodes on the platform WireGuard overlay behind the cluster bastion's site gateway, so the cluster can mesh with clusters on other sites and providers; kubeadm only, and a mesh cannot be retrofitted")
	proxmoxCreateCmd.Flags().String("site-public-ip", "", "Public address other sites dial this cluster's bastion on for the overlay (required with --network-mode wireguard_mesh); the site forwards the overlay UDP port range from it to the bastion")
	proxmoxCreateCmd.Flags().Bool("include-networking", true, includeNetworkingOnPremisesFlagUsage)
	registerIncludeDNSFlag(proxmoxCreateCmd)
	registerGatewayAPIFlag(proxmoxCreateCmd)
	registerCreateGitopsFlags(proxmoxCreateCmd)
	registerClusterClassificationFlags(proxmoxCreateCmd)

	registerK3sDisabledComponentsFlag(proxmoxCreateCmd)
	registerCreateNodeGroupFlag(proxmoxNodeGroupRules, proxmoxCreateCmd)
	_ = proxmoxCreateCmd.MarkFlagRequired("name")
	_ = proxmoxCreateCmd.MarkFlagRequired("credential-id")
	_ = proxmoxCreateCmd.MarkFlagRequired("node")
	_ = proxmoxCreateCmd.MarkFlagRequired("bridge")

	proxmoxStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(proxmoxStartCmd)

	proxmoxHostsCmd.Flags().String("credential-id", "", "Proxmox VE API credential ID (required)")
	_ = proxmoxHostsCmd.MarkFlagRequired("credential-id")
	for _, nodeScopedCatalogCmd := range []*cobra.Command{proxmoxStoragesCmd, proxmoxBridgesCmd, proxmoxTemplatesCmd} {
		nodeScopedCatalogCmd.Flags().String("credential-id", "", "Proxmox VE API credential ID (required)")
		nodeScopedCatalogCmd.Flags().String("node", "", "Proxmox VE host node (required; see 'ankra cluster proxmox hosts')")
		_ = nodeScopedCatalogCmd.MarkFlagRequired("credential-id")
		_ = nodeScopedCatalogCmd.MarkFlagRequired("node")
	}

	registerStructuredOutputFlags(
		proxmoxCreateCmd,
		proxmoxStopCmd,
		proxmoxStartCmd,
		proxmoxWorkersCmd,
		proxmoxK8sVersionCmd,
		proxmoxHostsCmd,
		proxmoxStoragesCmd,
		proxmoxBridgesCmd,
		proxmoxTemplatesCmd,
		proxmoxSizesCmd,
	)

	proxmoxCmd.AddCommand(proxmoxCreateCmd)
	proxmoxCmd.AddCommand(proxmoxHostsCmd)
	proxmoxCmd.AddCommand(proxmoxStoragesCmd)
	proxmoxCmd.AddCommand(proxmoxBridgesCmd)
	proxmoxCmd.AddCommand(proxmoxTemplatesCmd)
	proxmoxCmd.AddCommand(proxmoxSizesCmd)
	proxmoxStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands (also stops a cluster that is still being created)")
	registerThreeStateFlag(proxmoxStopCmd, "preserve-state", preserveStateFlagUsage)
	proxmoxStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	proxmoxCmd.AddCommand(proxmoxStopCmd)
	proxmoxCmd.AddCommand(proxmoxStartCmd)
	proxmoxCmd.AddCommand(proxmoxWorkersCmd)
	proxmoxCmd.AddCommand(proxmoxK8sVersionCmd)

	attachCreatePreflight(proxmoxCmd, proxmoxCreateCmd, proxmoxPreflightCmd)

	clusterCmd.AddCommand(proxmoxCmd)
}
