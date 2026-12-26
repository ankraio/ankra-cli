package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var ankraCloudCmd = &cobra.Command{
	Use:     "ankracloud",
	Aliases: []string{"ankra-cloud"},
	Short:   "Manage self-managed Ankra Cloud clusters",
	Long: providerGroupLong(`Manage kubeadm or k3s clusters Ankra builds on Ankra Cloud servers.

For Ankra Cloud Kubernetes, where the Ankra team runs the control plane, use
'ankra cluster managed ... --provider ankracloud_k8s' instead. Both take the
same Ankra Cloud credential ('ankra credentials ankracloud create').`, false),
}

var ankraCloudStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop an Ankra Cloud cluster",
	Long:  "Stop an Ankra Cloud cluster. A plain stop powers the servers off and keeps them with their disks; only a forced stop or a deprovision deletes servers.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, arguments []string) error {
		clusterID, resolveError := resolveClusterArg(arguments[0])
		if resolveError != nil {
			return resolveError
		}
		force, _ := cmd.Flags().GetBool("force")
		stopMode, modeError := stopModeFlag(cmd)
		if modeError != nil {
			return modeError
		}
		stopOptions := client.StopClusterOptions{Force: force, PreserveState: preserveStateFlag(cmd), Mode: stopMode}

		result, stopError := apiClient.StopAnkraCloudCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping Ankra Cloud cluster: %w", stopError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Ankra Cloud cluster stop initiated."))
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

var ankraCloudStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped Ankra Cloud cluster",
	Long:  "Start a stopped Ankra Cloud cluster. Use --scope control_plane to bring up only the control plane.",
	Args:  cobra.ExactArgs(1),
	RunE: func(command *cobra.Command, arguments []string) error {
		clusterID, resolveError := resolveClusterArg(arguments[0])
		if resolveError != nil {
			return resolveError
		}
		scope, scopeError := command.Flags().GetString("scope")
		if scopeError != nil {
			return fmt.Errorf("reading scope: %w", scopeError)
		}
		if scope != "all" && scope != "control_plane" {
			return withExitCode(exitUsage, fmt.Errorf("invalid --scope %q: must be 'all' or 'control_plane'", scope))
		}

		result, startError := apiClient.StartAnkraCloudCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(command), RestoreSnapshotID: restoreSnapshotIDFlag(command), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(command)})
		if startError != nil {
			return fmt.Errorf("starting Ankra Cloud cluster: %w", startError)
		}
		if handled, renderError := renderStructured(command, result); renderError != nil || handled {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("Ankra Cloud cluster start initiated."))
		fmt.Printf("  Scope: %s\n", result.Scope)
		if result.MarkedToStartAt != "" {
			fmt.Printf("  Marked to start at: %s\n", result.MarkedToStartAt)
		}
		fmt.Printf("  Created operations: %d\n", result.CreatedOperations)
		printStartStateOutcome(result.StateRestore, result.StateSnapshotID, result.StateRestoreMessage)
		return nil
	},
})

func init() {
	ankraCloudStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(ankraCloudStartCmd)
	ankraCloudStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and delete the servers instead of powering them off. The cluster's volumes are kept: only a deprovision deletes them")
	registerThreeStateFlag(ankraCloudStopCmd, "preserve-state", preserveStateFlagUsage)
	ankraCloudStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	registerAnkraCloudCreateFlags(ankraCloudCreateCmd, ankraCloudPreflightCmd)
	registerAnkraCloudCatalogFlags(ankraCloudZonesCmd, ankraCloudTemplatesCmd, ankraCloudNetworksCmd, ankraCloudPricingCmd)
	ankraCloudNetworksCmd.Flags().String("zone", "", "Only list the networks in this zone")
	ankraCloudPlansCmd.Flags().String("credential-id", "", ankraCloudCatalogCredentialUsage)
	ankraCloudPlansCmd.Flags().String("cluster", "", "List the plans under an existing cluster's own credential instead")
	ankraCloudPlansCmd.Flags().String("zone", "", "Show whether this zone has room for a new server of each plan now (not with --cluster)")
	ankraCloudCPUPoolsCmd.Flags().String("credential-id", "", ankraCloudCatalogCredentialUsage)
	ankraCloudCPUPoolsCmd.Flags().String("zone", "", "Zone whose CPU pools to list (required unless --cluster is given)")
	ankraCloudCPUPoolsCmd.Flags().String("cluster", "", "List the CPU pools of an existing cluster's zone under its own credential instead")
	registerStructuredOutputFlags(
		ankraCloudCreateCmd, ankraCloudPreflightCmd, ankraCloudDeprovisionCmd, ankraCloudStopCmd, ankraCloudStartCmd,
		ankraCloudWorkersCmd, ankraCloudK8sVersionCmd, ankraCloudZonesCmd,
		ankraCloudPlansCmd, ankraCloudCPUPoolsCmd, ankraCloudTemplatesCmd, ankraCloudNetworksCmd, ankraCloudPricingCmd,
	)

	ankraCloudDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	ankraCloudDeprovisionCmd.Flags().Bool("force", false, deprovisionForceFlagUsage)
	registerAcceptVolumeDataLossFlag(ankraCloudDeprovisionCmd)
	ankraCloudCmd.AddCommand(
		ankraCloudCreateCmd, ankraCloudPreflightCmd, ankraCloudDeprovisionCmd,
		ankraCloudStopCmd, ankraCloudStartCmd, ankraCloudWorkersCmd, ankraCloudK8sVersionCmd,
		ankraCloudZonesCmd, ankraCloudPlansCmd, ankraCloudCPUPoolsCmd, ankraCloudTemplatesCmd, ankraCloudNetworksCmd, ankraCloudPricingCmd,
	)
	ankraCloudCmd.AddCommand(newControlPlaneCmd(ankraCloudControlPlaneOps, "Ankra Cloud", "ankracloud plans"))
	clusterCmd.AddCommand(ankraCloudCmd)
}

// ankraCloudDistributions are the values --distribution accepts.
var ankraCloudDistributions = []string{client.AnkraCloudDistributionKubeadm, client.AnkraCloudDistributionK3s}

// ankraCloudNetworkModes are the values --network-mode accepts; empty leaves
// the choice to the server.
var ankraCloudNetworkModes = []string{client.AnkraCloudNetworkModeIPv4NAT, client.AnkraCloudNetworkModeIPv6Only}

// ankraCloudCreateRequestFromFlags builds the create body shared by `create`
// and `preflight`. Flags left at their zero value are omitted so the
// server's documented defaults apply (template debian-13, one control plane,
// one worker, stacked etcd, cilium, retain).
func ankraCloudCreateRequestFromFlags(cmd *cobra.Command) (client.CreateAnkraCloudClusterRequest, error) {
	name, _ := cmd.Flags().GetString("name")
	description, _ := cmd.Flags().GetString("description")
	credentialID, _ := cmd.Flags().GetString("credential-id")
	runtimeCredentialID, _ := cmd.Flags().GetString("runtime-credential-id")
	sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
	zone, _ := cmd.Flags().GetString("zone")
	template, _ := cmd.Flags().GetString("template")
	privateNetworkID, _ := cmd.Flags().GetString("private-network-id")
	networkIPRange, _ := cmd.Flags().GetString("network-ip-range")
	networkMode, _ := cmd.Flags().GetString("network-mode")
	bastionPlan, _ := cmd.Flags().GetString("bastion-plan")
	bastionAllowedIPs, _ := cmd.Flags().GetStringSlice("bastion-allowed-ips")
	controlPlaneCount, _ := cmd.Flags().GetInt("control-plane-count")
	controlPlanePlan, _ := cmd.Flags().GetString("control-plane-plan")
	workerPlan, _ := cmd.Flags().GetString("worker-plan")
	distribution, _ := cmd.Flags().GetString("distribution")
	kubernetesVersion, _ := cmd.Flags().GetString("kubernetes-version")
	etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
	etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
	etcdPlan, _ := cmd.Flags().GetString("etcd-plan")
	cni, _ := cmd.Flags().GetString("cni")
	retentionPolicy, _ := cmd.Flags().GetString("retention-policy")

	distribution = strings.ToLower(strings.TrimSpace(distribution))
	if distribution != client.AnkraCloudDistributionKubeadm && distribution != client.AnkraCloudDistributionK3s {
		return client.CreateAnkraCloudClusterRequest{}, withExitCode(exitUsage,
			fmt.Errorf("invalid --distribution %q: must be one of %s", distribution, strings.Join(ankraCloudDistributions, ", ")))
	}
	if privateNetworkID != "" && networkIPRange != "" {
		return client.CreateAnkraCloudClusterRequest{}, withExitCode(exitUsage,
			errors.New("--network-ip-range sizes the network Ankra creates; omit it with --private-network-id"))
	}
	networkMode = strings.ToLower(strings.TrimSpace(networkMode))
	if networkMode != "" && !slices.Contains(ankraCloudNetworkModes, networkMode) {
		return client.CreateAnkraCloudClusterRequest{}, withExitCode(exitUsage,
			fmt.Errorf("invalid --network-mode %q: must be one of %s (omit it for the server default)", networkMode, strings.Join(ankraCloudNetworkModes, ", ")))
	}
	cniFeatures, cniFeaturesError := cniFeaturesFromFlags(cmd)
	if cniFeaturesError != nil {
		return client.CreateAnkraCloudClusterRequest{}, cniFeaturesError
	}
	k3sDisabledComponents, k3sError := k3sDisabledComponentsFromFlags(cmd, distribution)
	if k3sError != nil {
		return client.CreateAnkraCloudClusterRequest{}, k3sError
	}
	nodeGroups, nodeGroupsError := createNodeGroupsFromFlags(cmd, ankraCloudNodeGroupRules, distribution)
	if nodeGroupsError != nil {
		return client.CreateAnkraCloudClusterRequest{}, nodeGroupsError
	}
	if workersError := checkCreateWorkers(cmd, ankraCloudNodeGroupRules, nodeGroups, distribution); workersError != nil {
		return client.CreateAnkraCloudClusterRequest{}, workersError
	}
	gitops, gitopsError := createGitopsSourceFromFlags(cmd)
	if gitopsError != nil {
		return client.CreateAnkraCloudClusterRequest{}, gitopsError
	}

	diskSizes := map[string]int{}
	for _, flagName := range ankraCloudDiskFlags {
		diskGibibytes, diskError := ankraCloudDiskFlag(cmd, flagName)
		if diskError != nil {
			return client.CreateAnkraCloudClusterRequest{}, diskError
		}
		diskSizes[flagName] = diskGibibytes
	}
	diskTiers := map[string]string{}
	for _, flagName := range ankraCloudDiskTierFlags {
		diskTier, tierError := ankraCloudDiskTierFlag(cmd, flagName)
		if tierError != nil {
			return client.CreateAnkraCloudClusterRequest{}, tierError
		}
		diskTiers[flagName] = diskTier
	}

	request := client.CreateAnkraCloudClusterRequest{
		Name:               name,
		CredentialID:       credentialID,
		SSHKeyCredentialID: sshKeyCredentialID,
		Zone:               zone,
		Template:           template,
		NetworkMode:        networkMode,
		BastionPlan:        bastionPlan,
		BastionAllowedIPs:  bastionAllowedIPs,
		ControlPlaneCount:  controlPlaneCount,
		ControlPlanePlan:   controlPlanePlan,
		WorkerPlan:         workerPlan,
		Distribution:       distribution,
		EtcdTopology:       etcdTopology,
		EtcdNodeCount:      etcdNodeCount,
		EtcdPlan:           etcdPlan,
		CNI:                cni,
		RetentionPolicy:    retentionPolicy,

		CNIFeatures:           cniFeatures,
		K3sDisabledComponents: k3sDisabledComponents,
		NodeGroups:            addNodeGroupRequests(nodeGroups),

		BastionDiskGibibytes:      diskSizes["bastion-disk-gib"],
		ControlPlaneDiskGibibytes: diskSizes["control-plane-disk-gib"],
		EtcdDiskGibibytes:         diskSizes["etcd-disk-gib"],
		WorkerDiskGibibytes:       diskSizes["worker-disk-gib"],
		BastionDiskTier:           diskTiers["bastion-disk-tier"],
		ControlPlaneDiskTier:      diskTiers["control-plane-disk-tier"],
		EtcdDiskTier:              diskTiers["etcd-disk-tier"],
		WorkerDiskTier:            diskTiers["worker-disk-tier"],
	}
	if cmd.Flags().Changed("worker-count") {
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		request.WorkerCount = &workerCount
	}
	if sandboxError := applyAnkraCloudSandboxNodes(cmd, &request); sandboxError != nil {
		return client.CreateAnkraCloudClusterRequest{}, sandboxError
	}
	if cmd.Flags().Changed("include-networking") {
		includeNetworking, _ := cmd.Flags().GetBool("include-networking")
		request.IncludeNetworking = &includeNetworking
	}
	installsNetworking, _ := cmd.Flags().GetBool("include-networking")
	gatewayAPI, gatewayAPIError := resolveGatewayAPI(cmd, installsNetworking)
	if gatewayAPIError != nil {
		return client.CreateAnkraCloudClusterRequest{}, gatewayAPIError
	}
	request.GatewayAPI = gatewayAPI
	if cmd.Flags().Changed("include-dns") {
		includeDNS, _ := cmd.Flags().GetBool("include-dns")
		request.IncludeDNS = &includeDNS
	}
	if description != "" {
		request.Description = &description
	}
	if runtimeCredentialID != "" {
		request.RuntimeCredentialID = &runtimeCredentialID
	}
	if privateNetworkID != "" {
		request.PrivateNetworkID = &privateNetworkID
	}
	if networkIPRange != "" {
		request.NetworkIPRange = &networkIPRange
	}
	if kubernetesVersion != "" {
		request.KubernetesVersion = &kubernetesVersion
	}
	request.GitopsCredentialName, request.GitopsRepository, request.GitopsBranch = gitops.CredentialName, gitops.Repository, gitops.Branch
	request.GitopsProvider, request.GitopsWorkspace, request.GitopsRepoSlug = gitops.Provider, gitops.Workspace, gitops.RepoSlug
	environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
	if classificationError != nil {
		return client.CreateAnkraCloudClusterRequest{}, classificationError
	}
	request.Environment = environment
	request.Criticality = criticality
	return request, nil
}

var ankraCloudCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a kubeadm or k3s cluster on Ankra Cloud servers",
	Long: `Create an Ankra-managed kubeadm (default) or k3s cluster on Ankra Cloud
servers. Ankra builds the private network (unless --private-network-id adopts
one), the per-server firewalls, a bastion, and the control plane and worker
servers. The kube-apiserver stays private and is reached through the bastion.

The network mode is ipv6_only unless --network-mode says otherwise (the
server default): no NAT router, the bastion holds only a public IPv6 address
and is reached through the Cloud's port forward, and the nodes reach IPv4
through the zone's NAT64. --network-mode ipv4_nat adds a NAT router for the
nodes' IPv4 egress and gives the bastion a public IPv4 address; public IPv4
is a paid add-on under a per-account quota. The preflight says whether a zone
can serve the mode you chose.

--credential-id may be left out where the platform provides a built-in Ankra
Cloud credential, which it then uses; a platform without one refuses the
create. Without --ssh-key-credential-id the cluster uses an SSH key Ankra
generates for it; add your own later with 'ankra cluster ssh-keys set'.

Servers are sized by plan: list them with 'ankra cluster ankracloud plans'.
Each server's root disk is its plan's included disk unless a --*-disk-gib
flag sizes it, on the zone's default storage tier unless a --*-disk-tier flag
chooses one (local-nvme, standard, maxiops or hdd). CI workers belong on
small local-nvme disks when their data lives on persistent volumes. Run 'preflight' first to check the zone, plans, network
and quota, which counts the chosen disk sizes against the account's storage.

Examples:
  ankra cluster ankracloud create --name prod --credential-id <id> \
    --ssh-key-credential-id <id> --zone <zone> \
    --bastion-plan <plan> --control-plane-plan <plan> --worker-plan <plan>
  ankra cluster ankracloud create --name edge --distribution k3s ...
  ankra cluster ankracloud create --name ci --worker-plan starter-16c-32g --worker-disk-gib 40 --worker-disk-tier local-nvme ...
  ankra cluster ankracloud create --name fsn --zone de-fsn3 --network-mode ipv6_only ...`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Refuse a bad -o before the create: rejected after it, the error
		// reads as a failed create and a retry builds a second cluster.
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		request, requestError := ankraCloudCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		printCreationEstimate(cmd, request)
		result, createError := apiClient.CreateAnkraCloudCluster(request)
		if createError != nil {
			return fmt.Errorf("creating Ankra Cloud cluster: %w", createError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("Ankra Cloud cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

var ankraCloudPreflightCmd = &cobra.Command{
	Use:   "preflight",
	Short: "Validate an Ankra Cloud cluster create request without provisioning",
	Long: `Run the Ankra Cloud create preflight: credential, zone, plan and template
availability, the zone's room for each plan the cluster uses (the capacity
checks), and the network, without building anything.

Takes the same flags as 'create'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := ankraCloudCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		result, preflightError := apiClient.PreflightAnkraCloudCluster(request)
		if preflightError != nil {
			return fmt.Errorf("running Ankra Cloud preflight: %w", preflightError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		checksTable := table.NewWriter()
		checksTable.SetOutputMirror(os.Stdout)
		checksTable.SetStyle(table.StyleRounded)
		checksTable.AppendHeader(table.Row{"Check", "Status", "Message"})
		for _, item := range result.Items {
			checksTable.AppendRow(table.Row{item.Check, item.Status, item.Message})
		}
		checksTable.Render()

		if result.CanProceed {
			fmt.Println(text.FgGreen.Sprint("\nPreflight passed: the cluster can be created."))
			return nil
		}
		return errors.New("preflight failed: resolve the checks above before creating the cluster")
	},
}

var ankraCloudDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Deprovision an Ankra Cloud cluster and release its servers",
	Long: `Permanently delete an Ankra Cloud cluster and the servers, network, router
and firewall rules Ankra created for it. An adopted private network is left in
place. Volumes follow the cluster's retention_policy: 'retain' keeps them,
'delete' sweeps them. A 'delete' cluster's persistent volumes are named first
and deleted only when you accept that: answer the prompt on a terminal, or
pass --accept-volume-data-loss (--yes does not imply it).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Refuse a bad -o before anything is deleted, not after.
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		skipConfirmation, _ := cmd.Flags().GetBool("yes")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindAnkraCloud, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision Ankra Cloud cluster %s? This permanently deletes its servers and the cluster record! [y/N]: ",
				clusterTarget(args[0], clusterID)),
			skipConfirmation); confirmError != nil {
			return confirmError
		}
		force, _ := cmd.Flags().GetBool("force")
		result, deprovisionError := apiClient.DeprovisionAnkraCloudCluster(clusterID,
			client.DeprovisionOptions{Force: force, AcceptVolumeDataLoss: acceptsVolumeDataLoss})
		if deprovisionError != nil {
			return fmt.Errorf("deprovisioning Ankra Cloud cluster: %w", deprovisionError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("Ankra Cloud cluster deprovision initiated."))
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		return nil
	},
})

var ankraCloudWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for an Ankra Cloud cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetAnkraCloudWorkerCount(clusterID)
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

var ankraCloudK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for an Ankra Cloud cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetAnkraCloudK8sVersion(clusterID)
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

func newAnkraCloudTable() table.Writer {
	catalogTable := table.NewWriter()
	catalogTable.SetOutputMirror(os.Stdout)
	catalogTable.SetStyle(table.StyleRounded)
	return catalogTable
}

// formatEuroCents renders an Ankra Cloud EUR-cent price; zero is unpriced.
func formatEuroCents(cents int) string {
	if cents == 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f EUR", float64(cents)/100)
}

// formatEuroMillicents writes an hourly price the platform gives in
// thousandths of a cent, to the hundredth of a cent.
func formatEuroMillicents(millicents int) string {
	if millicents == 0 {
		return "-"
	}
	return fmt.Sprintf("%.4f EUR", float64(millicents)/100000)
}

func printAnkraCloudPricingNote(result *client.AnkraCloudCatalogResult) {
	if result.PricingComplete {
		return
	}
	note := "\nPricing is incomplete"
	if len(result.IncompleteReasons) > 0 {
		note += ": " + strings.Join(result.IncompleteReasons, "; ")
	}
	fmt.Fprintln(os.Stderr, text.FgYellow.Sprint(note))
}

var ankraCloudZonesCmd = &cobra.Command{
	Use:   "zones",
	Short: "List the Ankra Cloud zones a credential can use",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		result, listError := apiClient.ListAnkraCloudZones(credentialID)
		if listError != nil {
			return ankraCloudCatalogError("listing Ankra Cloud zones", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Zones) == 0 {
			fmt.Println("No zones available for this credential.")
			return nil
		}
		zonesTable := newAnkraCloudTable()
		zonesTable.AppendHeader(table.Row{"Zone", "Region", "Name", "Country"})
		for _, zone := range result.Zones {
			zonesTable.AppendRow(table.Row{zone.Name, zone.Region, zone.DisplayName, zone.Country})
		}
		zonesTable.Render()
		return nil
	},
}

var ankraCloudPlansCmd = &cobra.Command{
	Use:   "plans",
	Short: "List the Ankra Cloud server plans for a credential or an existing cluster",
	Long: `List the server plans (sizes) the create and node-group flags take.

Without a flag the plans are the ones the organisation's built-in Ankra Cloud
credential can create, for browsing before creating a cluster. Pass
--credential-id for a stored Ankra Cloud credential instead, or --cluster to
list the plans under an existing cluster's own credential (for node groups and
control-plane or bastion resizes).

With --zone, the Available column says whether that zone has room for a new
server of each plan now, the answer the create preflight refuses on, and why
not when it has none. "unknown" means the room could not be read; Ankra Cloud
still checks room as it creates each server. Without --zone a plan is
available when it is still sold.

CPU pool is the pool a plan pins its servers to, which decides the CPU they
get; '-' means the plan pins none and a server may land in any pool of its
zone. 'ankra cluster ankracloud cpu-pools' shows each pool's CPU model and
x86-64 level.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		clusterArgument, _ := cmd.Flags().GetString("cluster")
		zone, _ := cmd.Flags().GetString("zone")
		if credentialID != "" && clusterArgument != "" {
			return withExitCode(exitUsage, errors.New("pass --credential-id or --cluster, not both"))
		}
		var result *client.AnkraCloudCatalogResult
		var listError error
		if clusterArgument != "" {
			if zone != "" {
				return withExitCode(exitUsage, errors.New("--zone is for browsing before a create; the plans of a cluster are listed without a zone's room"))
			}
			clusterID, resolveError := resolveClusterArg(clusterArgument)
			if resolveError != nil {
				return resolveError
			}
			result, listError = apiClient.ListAnkraCloudClusterPlans(clusterID)
		} else {
			result, listError = apiClient.ListAnkraCloudPlans(credentialID, zone)
		}
		if listError != nil {
			return ankraCloudCatalogError("listing Ankra Cloud plans", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Plans) == 0 {
			fmt.Println("No plans available.")
			return nil
		}
		plansTable := newAnkraCloudTable()
		plansTable.AppendHeader(table.Row{"Plan", "Family", "vCPU", "Memory", "Disk (GiB)", "Hourly", "Monthly", "CPU pool", "Available"})
		anyFillsHost := false
		for _, plan := range result.Plans {
			cores, memory := strconv.Itoa(plan.Cores), "-"
			if plan.MemoryMebibytes > 0 {
				memory = formatBytesGiB(int64(plan.MemoryMebibytes) * 1024 * 1024)
			}
			hourly, monthly := formatEuroMillicents(plan.PriceHourlyMillicents), formatEuroCents(plan.PriceMonthlyCents)
			if plan.FillsHost {
				anyFillsHost = true
				cores, memory = "whole host", "whole host"
				hourly, monthly = "host fee", "host fee"
			}
			plansTable.AppendRow(table.Row{
				plan.Name, plan.Family, cores, memory, plan.StorageGibibytes, hourly, monthly, ankraCloudPlanPool(plan), ankraCloudPlanAvailability(plan),
			})
		}
		plansTable.Render()
		printAnkraCloudRoomNote(result)
		if anyFillsHost {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "\nA whole-host plan takes a whole host of the account's own: the host decides its "+
				"vCPUs and memory, and the host's platform fee pays for it.")
		}
		printAnkraCloudPricingNote(result)
		return nil
	},
}

// ankraCloudPlanAvailability is a plan's Available cell: yes, no with the
// reason, or unknown when the zone's room for it could not be read.
func ankraCloudPlanAvailability(plan client.AnkraCloudPlan) string {
	// An unread room is never a negative, whatever Available says.
	if plan.AvailabilityStatus == "unknown" {
		return "unknown"
	}
	if plan.Available {
		return "yes"
	}
	switch plan.UnavailableReason {
	case "withdrawn":
		return "no (withdrawn)"
	case "sold_out":
		return "no (sold out)"
	case "no_capacity":
		return "no (no room)"
	case "":
		return "no"
	default:
		return "no (" + plan.UnavailableReason + ")"
	}
}

// ankraCloudRoomNoteReasons caps how many distinct reasons for an unknown
// room the note lists; the table already marks every such plan.
const ankraCloudRoomNoteReasons = 3

// printAnkraCloudRoomNote says, on stderr, which zone the plans' room was
// read for and, when it could not be read for some plans, why: each distinct
// reason once, up to ankraCloudRoomNoteReasons of them.
func printAnkraCloudRoomNote(result *client.AnkraCloudCatalogResult) {
	if result.AvailabilityZone == "" {
		return
	}
	note := "\nAvailable is the room in " + result.AvailabilityZone +
		" for one new server of each plan now; Ankra Cloud checks room again for each server it creates."
	seen := map[string]bool{}
	var reasons []string
	for _, plan := range result.Plans {
		if plan.AvailabilityStatus != "unknown" || plan.AvailabilityDetail == "" || seen[plan.AvailabilityDetail] {
			continue
		}
		seen[plan.AvailabilityDetail] = true
		reasons = append(reasons, plan.AvailabilityDetail)
	}
	for index, reason := range reasons {
		if index == ankraCloudRoomNoteReasons {
			note += fmt.Sprintf("\n... and %d more reasons; the Available column marks every plan whose room is unknown.",
				len(reasons)-ankraCloudRoomNoteReasons)
			break
		}
		note += "\nRoom unknown: " + reason
	}
	fmt.Fprintln(os.Stderr, text.FgYellow.Sprint(note))
}

// ankraCloudPlanPool renders the CPU pool a plan pins its servers to, the
// preferred one marked as such when it pins none, and "-" for neither.
func ankraCloudPlanPool(plan client.AnkraCloudPlan) string {
	if plan.CPUPool != nil && *plan.CPUPool != "" {
		return *plan.CPUPool
	}
	if plan.PreferredCPUPool != nil && *plan.PreferredCPUPool != "" {
		return *plan.PreferredCPUPool + " (preferred)"
	}
	return "-"
}

var ankraCloudCPUPoolsCmd = &cobra.Command{
	Use:   "cpu-pools",
	Short: "List the CPU pools of an Ankra Cloud zone and the instructions each can run",
	Long: `List the CPU pools of an Ankra Cloud zone: compute nodes grouped by exact CPU.

A server is placed in one pool and only moves within it, and its guest sees the
host's CPU, so the pool decides which instructions a workload may use. The
x86-64 level column is the microarchitecture level every CPU of the pool meets:
3 or more has AVX2, which images built for x86-64-v3 (duckdb, pyarrow, numba
wheels and many ML runtimes) need or they crash with SIGILL.

Pin a node group to a pool with 'ankra cluster node-group add --cpu-pool <name>'.

Pass --cluster to list the pools of an existing cluster's zone under its own
credential, or --zone to browse before creating one: under the organisation's
built-in Ankra Cloud credential, or the stored one --credential-id names.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		zone, _ := cmd.Flags().GetString("zone")
		clusterArgument, _ := cmd.Flags().GetString("cluster")
		if credentialID != "" && clusterArgument != "" {
			return withExitCode(exitUsage, errors.New("pass --credential-id or --cluster, not both"))
		}
		var result *client.AnkraCloudCatalogResult
		var listError error
		if clusterArgument != "" {
			if zone != "" {
				return withExitCode(exitUsage, errors.New("--zone is taken from the cluster when --cluster is given"))
			}
			clusterID, resolveError := resolveClusterArg(clusterArgument)
			if resolveError != nil {
				return resolveError
			}
			result, listError = apiClient.ListAnkraCloudClusterCPUPools(clusterID)
		} else {
			if zone == "" {
				return withExitCode(exitUsage, errors.New("--zone is required unless --cluster is given"))
			}
			result, listError = apiClient.ListAnkraCloudCPUPools(credentialID, zone)
		}
		if listError != nil {
			return ankraCloudCatalogError("listing Ankra Cloud CPU pools", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.CPUPools) == 0 {
			fmt.Println("No CPU pools reported for this zone.")
			return nil
		}
		poolsTable := newAnkraCloudTable()
		poolsTable.AppendHeader(table.Row{"Pool", "Vendor", "Model", "x86-64 level", "AVX2", "Nodes"})
		for _, pool := range result.CPUPools {
			poolsTable.AppendRow(table.Row{
				pool.Name, pool.Vendor, pool.Model,
				formatCPUPoolLevel(pool.X86_64Level), formatCPUPoolAVX2(pool.HasAVX2), pool.Nodes,
			})
		}
		poolsTable.Render()
		return nil
	},
}

// formatCPUPoolLevel renders a pool's x86-64 level, "unknown" when the
// platform could not say: an unreported level is not a low one.
func formatCPUPoolLevel(level *int) string {
	if level == nil {
		return "unknown"
	}
	return fmt.Sprintf("v%d", *level)
}

// formatCPUPoolAVX2 renders whether a pool's CPUs have AVX2, "unknown" when
// the level behind it was not reported.
func formatCPUPoolAVX2(hasAVX2 *bool) string {
	switch {
	case hasAVX2 == nil:
		return "unknown"
	case *hasAVX2:
		return "yes"
	default:
		return "no"
	}
}

var ankraCloudTemplatesCmd = &cobra.Command{
	Use:   "templates",
	Short: "List the operating-system templates Ankra Cloud servers boot",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		result, listError := apiClient.ListAnkraCloudTemplates(credentialID)
		if listError != nil {
			return ankraCloudCatalogError("listing Ankra Cloud templates", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Templates) == 0 {
			fmt.Println("No templates available for this credential.")
			return nil
		}
		templatesTable := newAnkraCloudTable()
		templatesTable.AppendHeader(table.Row{"ID", "Name", "OS", "Version"})
		for _, template := range result.Templates {
			templatesTable.AppendRow(table.Row{template.ID, template.DisplayName, template.OperatingSystem, template.Version})
		}
		templatesTable.Render()
		return nil
	},
}

var ankraCloudNetworksCmd = &cobra.Command{
	Use:   "networks",
	Short: "List the Ankra Cloud private networks a cluster can adopt",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		zone, _ := cmd.Flags().GetString("zone")
		result, listError := apiClient.ListAnkraCloudNetworks(credentialID, zone)
		if listError != nil {
			return ankraCloudCatalogError("listing Ankra Cloud networks", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Networks) == 0 {
			fmt.Println("No private networks available for this credential.")
			return nil
		}
		networksTable := newAnkraCloudTable()
		networksTable.AppendHeader(table.Row{"ID", "Name", "Zone", "CIDR"})
		for _, network := range result.Networks {
			networksTable.AppendRow(table.Row{network.ID, network.Name, network.Zone, network.CIDR})
		}
		networksTable.Render()
		return nil
	},
}

var ankraCloudPricingCmd = &cobra.Command{
	Use:   "pricing",
	Short: "Show Ankra Cloud storage and public IPv4 prices",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		result, listError := apiClient.ListAnkraCloudPricing(credentialID)
		if listError != nil {
			return ankraCloudCatalogError("reading Ankra Cloud pricing", credentialID, listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		pricingTable := newAnkraCloudTable()
		pricingTable.AppendHeader(table.Row{"Item", "Price"})
		for _, storagePrice := range result.StoragePrices {
			pricingTable.AppendRow(table.Row{"Storage " + storagePrice.Tier + " (per GiB-month)", formatEuroCents(storagePrice.GBMonthCents)})
		}
		if result.PublicIPv4MonthlyCents != nil {
			pricingTable.AppendRow(table.Row{"Public IPv4 (per month)", formatEuroCents(*result.PublicIPv4MonthlyCents)})
		}
		pricingTable.Render()
		printAnkraCloudPricingNote(result)
		return nil
	},
}

// ankraCloudDefaultWorkers is the platform's default worker count, the
// workers a create that leaves --worker-count out gets.
const ankraCloudDefaultWorkers = defaultCreateWorkerCount

// ankraCloudSandboxFlags are Ankra Cloud's --sandbox-nodes flags.
var ankraCloudSandboxFlags = createSandboxFlags{sizeFlag: "sandbox-node-plan", workerSizeFlag: "worker-plan"}

// applyAnkraCloudSandboxNodes turns --sandbox-nodes into the request's node
// groups (sandboxNodeGroups). Without --node-group the workers become a group
// of their own beside the sandbox one, and the plain worker fields are
// cleared so the request says one thing.
func applyAnkraCloudSandboxNodes(cmd *cobra.Command, request *client.CreateAnkraCloudClusterRequest) error {
	workerCount := ankraCloudDefaultWorkers
	if request.WorkerCount != nil {
		workerCount = *request.WorkerCount
	}
	groups, applied, sandboxError := sandboxNodeGroups(cmd, ankraCloudSandboxFlags, request.Distribution,
		workerCount, request.WorkerPlan, request.NodeGroups)
	if sandboxError != nil || !applied {
		return sandboxError
	}
	request.NodeGroups = groups
	request.WorkerCount = nil
	request.WorkerPlan = ""
	return nil
}

// registerAnkraCloudCreateFlags declares the create/preflight flag set once
// so the two commands can never drift.
func registerAnkraCloudCreateFlags(commands ...*cobra.Command) {
	registerClusterClassificationFlags(commands...)
	registerCNIFeaturesFlag(commands...)
	registerK3sDisabledComponentsFlag(commands...)
	registerCreateNodeGroupFlag(ankraCloudNodeGroupRules, commands...)
	registerSandboxNodesFlags(ankraCloudSandboxFlags, "Server plan", commands...)
	registerCreateGitopsFlags(commands...)
	for _, command := range commands {
		command.Flags().String("name", "", "Cluster name (required)")
		command.Flags().String("description", "", "Cluster description")
		command.Flags().String("credential-id", "", "Ankra Cloud credential ID (optional where the platform provides a built-in Ankra Cloud credential, which it then uses)")
		command.Flags().String("runtime-credential-id", "", "Ankra Cloud credential for the in-cluster CCM/CSI (defaults to the provisioning credential)")
		command.Flags().String("ssh-key-credential-id", "", "SSH key credential ID (default: an SSH key Ankra generates for the cluster)")
		command.Flags().String("zone", "", "Ankra Cloud zone (required; see 'ankracloud zones')")
		command.Flags().String("template", "", "Server template (server default: debian-13; see 'ankracloud templates')")
		command.Flags().String("private-network-id", "", "Adopt an existing private network instead of creating one")
		command.Flags().String("network-ip-range", "", "RFC 1918 CIDR (/16 to /29) for the created private network (server default: a /24 derived from the cluster)")
		command.Flags().String("network-mode", "", "Network mode: ipv6_only (the server default: no NAT router, the bastion reached over IPv6 and the Cloud's port forward, IPv4 egress through the zone's NAT64) or ipv4_nat (a NAT router and a bastion with a public IPv4 address; public IPv4 is a paid add-on)")
		command.Flags().String("bastion-plan", "", "Bastion server plan (required)")
		command.Flags().StringSlice("bastion-allowed-ips", nil, "CIDRs allowed to reach the bastion over SSH (default: anywhere)")
		command.Flags().Int("control-plane-count", 0, "Control plane node count (server default: 1)")
		command.Flags().String("control-plane-plan", "", "Control plane server plan (required)")
		command.Flags().Int("worker-count", 0, "Default-pool worker count (server default: 1)")
		command.Flags().String("worker-plan", "", "Worker server plan (required while workers are above zero)")
		command.Flags().String("distribution", client.AnkraCloudDistributionKubeadm, "Kubernetes distribution: kubeadm or k3s")
		command.Flags().String("kubernetes-version", "", "Pin a Kubernetes version (default: latest supported)")
		command.Flags().String("etcd-topology", "", "etcd topology: stacked or external (server default: stacked)")
		command.Flags().Int("etcd-node-count", 0, "External etcd node count, 3 or 5 (server default: 3)")
		command.Flags().String("etcd-plan", "", "External etcd server plan (required with --etcd-topology external)")
		command.Flags().String("cni", "", "CNI plugin (server default: cilium; immutable after create)")
		command.Flags().String("retention-policy", "", "Teardown policy for volumes: retain or delete (server default: retain)")
		command.Flags().Int("bastion-disk-gib", 0, "Bastion root disk size in GiB (default: the plan's included disk)")
		command.Flags().Int("control-plane-disk-gib", 0, "Control plane root disk size in GiB (default: the plan's included disk)")
		command.Flags().Int("etcd-disk-gib", 0, "External etcd node root disk size in GiB (default: the plan's included disk)")
		command.Flags().Int("worker-disk-gib", 0, "Worker root disk size in GiB (default: the plan's included disk). Ankra Cloud refuses a size below the plan's and the template's minimum")
		command.Flags().String("bastion-disk-tier", "", ankraCloudDiskTierUsage("Bastion"))
		command.Flags().String("control-plane-disk-tier", "", ankraCloudDiskTierUsage("Control plane"))
		command.Flags().String("etcd-disk-tier", "", ankraCloudDiskTierUsage("External etcd node"))
		command.Flags().String("worker-disk-tier", "", ankraCloudDiskTierUsage("Worker"))
		command.Flags().Bool("include-networking", true, "Provision the networking stack")
		command.Flags().Bool("include-dns", true, "Provision the DNS zone")
		registerGatewayAPIFlag(command)
		for _, required := range []string{"name", "zone", "bastion-plan", "control-plane-plan"} {
			_ = command.MarkFlagRequired(required)
		}
	}
}

// ankraCloudCatalogCredentialUsage documents --credential-id on the catalog
// reads. Left out, the platform answers for the organisation's built-in Ankra
// Cloud credential, as create does (ankra-ujbj6s.22).
const ankraCloudCatalogCredentialUsage = "Stored Ankra Cloud credential ID (default: the organisation's built-in Ankra Cloud credential)"

// registerAnkraCloudCatalogFlags declares the credential-scoped catalog flag.
func registerAnkraCloudCatalogFlags(commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().String("credential-id", "", ankraCloudCatalogCredentialUsage)
	}
}

// ankraCloudCatalogError explains a failed catalog read. Without
// --credential-id the platform reads the catalog with the organisation's
// built-in Ankra Cloud credential; a platform that has none answers 422 for
// the credential_id the request left out, which reached the user as a bare
// validation error. It is said in words, with the flag that fixes it.
func ankraCloudCatalogError(action string, credentialID string, listError error) error {
	var unexpected *client.UnexpectedResponseError
	if credentialID == "" && errors.As(listError, &unexpected) && unexpected.StatusCode == http.StatusUnprocessableEntity {
		return withExitCode(exitUsage, fmt.Errorf(
			"%s: this platform has no built-in Ankra Cloud credential, so name a stored one with --credential-id "+
				"(list them with `ankra credentials ankracloud list`)", action))
	}
	return fmt.Errorf("%s: %w", action, listError)
}
