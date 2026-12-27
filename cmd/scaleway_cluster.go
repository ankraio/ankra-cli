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

var scalewayCmd = &cobra.Command{
	Use:   "scaleway",
	Short: "Manage Scaleway clusters",
	Long: providerGroupLong(`Create, preflight and deprovision Scaleway Instances clusters, read the
Scaleway catalog a create needs, stop and start a cluster, and manage its
bastion (the managed Public Gateway), control plane, etcd members, nodes and
OS patches.`, false),
}

var scalewayStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop a Scaleway cluster",
	Long: "Stop a Scaleway cluster. Scaleway powers the servers off and keeps them with their root storage, so etcd and the " +
		"cluster's state survive and the next start powers them back on. A powered-off server bills no compute, but its " +
		"root storage, the cluster's Public Gateway and its flexible IP keep billing while the cluster is stopped. " +
		"A forced stop (--force) deletes the servers and their root storage instead of powering them off.",
	Args: cobra.ExactArgs(1),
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

		result, stopError := apiClient.StopScalewayCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping Scaleway cluster: %w", stopError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("Scaleway cluster stop initiated."))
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

var scalewayStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped Scaleway cluster",
	Long: "Start a stopped Scaleway cluster: Ankra powers its servers back on and brings Kubernetes up again. " +
		"Use --scope control_plane to bring up only the control plane.",
	Args: cobra.ExactArgs(1),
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
			return fmt.Errorf("invalid --scope %q: must be 'all' or 'control_plane'", scope)
		}

		result, startError := apiClient.StartScalewayCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(command), RestoreSnapshotID: restoreSnapshotIDFlag(command), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(command)})
		if startError != nil {
			return fmt.Errorf("starting Scaleway cluster: %w", startError)
		}
		if handled, renderError := renderStructured(command, result); renderError != nil || handled {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("Scaleway cluster start initiated."))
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
	scalewayStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(scalewayStartCmd)
	scalewayStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and also delete the cluster's tagged load balancers even when retention_policy is retain. The cluster's volumes are kept: only a deprovision deletes them")
	registerThreeStateFlag(scalewayStopCmd, "preserve-state", preserveStateFlagUsage)
	scalewayStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	registerScalewayCreateFlags(scalewayCreateCmd, scalewayPreflightCmd)
	registerScalewayCatalogFlags(scalewayCatalogScopeNone, scalewayLocationsCmd)
	registerScalewayCatalogFlags(scalewayCatalogScopeRegion, scalewayNetworksCmd)
	// The type catalogs also read under a cluster, so --zone is required
	// with --credential-id only, checked in RunE.
	registerCatalogSourceFlags("Scaleway credential ID", scalewayInstanceTypesCmd, scalewayGatewayTypesCmd)
	for _, command := range []*cobra.Command{scalewayInstanceTypesCmd, scalewayGatewayTypesCmd} {
		command.Flags().String("zone", "", "Scaleway zone, e.g. fr-par-1 (required with --credential-id)")
		command.Flags().String("region", "", "Not read: the zone names its region")
		_ = command.Flags().MarkHidden("region")
	}
	registerStructuredOutputFlags(
		scalewayCreateCmd, scalewayPreflightCmd, scalewayDeprovisionCmd, scalewayStopCmd, scalewayStartCmd,
		scalewayWorkersCmd, scalewayK8sVersionCmd, scalewayLocationsCmd,
		scalewayInstanceTypesCmd, scalewayGatewayTypesCmd, scalewayNetworksCmd,
	)

	scalewayCmd.AddCommand(scalewayCreateCmd)
	scalewayCmd.AddCommand(scalewayPreflightCmd)
	scalewayCmd.AddCommand(scalewayDeprovisionCmd)
	scalewayDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	scalewayDeprovisionCmd.Flags().Bool("force", false, deprovisionForceFlagUsage)
	registerAcceptVolumeDataLossFlag(scalewayDeprovisionCmd)
	scalewayCmd.AddCommand(scalewayStopCmd)
	scalewayCmd.AddCommand(scalewayStartCmd)
	scalewayCmd.AddCommand(scalewayWorkersCmd)
	scalewayCmd.AddCommand(scalewayK8sVersionCmd)
	scalewayCmd.AddCommand(scalewayLocationsCmd)
	scalewayCmd.AddCommand(scalewayInstanceTypesCmd)
	scalewayCmd.AddCommand(scalewayGatewayTypesCmd)
	scalewayCmd.AddCommand(scalewayNetworksCmd)
	scalewayCmd.AddCommand(newControlPlaneCmd(scalewayControlPlaneOps, "Scaleway", "scaleway instance-types"))
	clusterCmd.AddCommand(scalewayCmd)
}

// scalewayCreateRequestFromFlags builds the create body shared by `create` and
// `preflight`. Flags left at their zero value are omitted so the server's
// documented defaults apply (gateway type VPC-GW-S, bastion port 61000,
// DEV1-M instance types, kubeadm, stacked etcd, retain).
func scalewayCreateRequestFromFlags(cmd *cobra.Command) (client.CreateScalewayClusterRequest, error) {
	name, _ := cmd.Flags().GetString("name")
	description, _ := cmd.Flags().GetString("description")
	credentialID, _ := cmd.Flags().GetString("credential-id")
	runtimeCredentialID, _ := cmd.Flags().GetString("runtime-credential-id")
	sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
	region, _ := cmd.Flags().GetString("region")
	zone, _ := cmd.Flags().GetString("zone")
	privateNetworkID, _ := cmd.Flags().GetString("private-network-id")
	networkIPRange, _ := cmd.Flags().GetString("network-ip-range")
	gatewayType, _ := cmd.Flags().GetString("gateway-type")
	bastionPort, _ := cmd.Flags().GetInt("bastion-port")
	gatewayAllowedIPs, _ := cmd.Flags().GetStringSlice("gateway-allowed-ips")
	controlPlaneCount, _ := cmd.Flags().GetInt("control-plane-count")
	controlPlaneType, _ := cmd.Flags().GetString("control-plane-type")
	workerType, _ := cmd.Flags().GetString("worker-type")
	distribution, _ := cmd.Flags().GetString("distribution")
	kubernetesVersion, _ := cmd.Flags().GetString("kubernetes-version")
	etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
	etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
	etcdType, _ := cmd.Flags().GetString("etcd-type")
	cni, _ := cmd.Flags().GetString("cni")
	retentionPolicy, _ := cmd.Flags().GetString("retention-policy")

	cniFeatures, cniFeaturesError := cniFeaturesFromFlags(cmd)
	if cniFeaturesError != nil {
		return client.CreateScalewayClusterRequest{}, cniFeaturesError
	}
	k3sDisabledComponents, k3sError := k3sDisabledComponentsFromFlags(cmd, distribution)
	if k3sError != nil {
		return client.CreateScalewayClusterRequest{}, k3sError
	}
	nodeGroups, nodeGroupsError := createNodeGroupsFromFlags(cmd, scalewayNodeGroupRules, distribution)
	if nodeGroupsError != nil {
		return client.CreateScalewayClusterRequest{}, nodeGroupsError
	}
	if workersError := checkCreateWorkers(cmd, scalewayNodeGroupRules, nodeGroups, distribution); workersError != nil {
		return client.CreateScalewayClusterRequest{}, workersError
	}
	gitops, gitopsError := createGitopsSourceFromFlags(cmd)
	if gitopsError != nil {
		return client.CreateScalewayClusterRequest{}, gitopsError
	}

	request := client.CreateScalewayClusterRequest{
		Name:               name,
		CredentialID:       credentialID,
		SSHKeyCredentialID: sshKeyCredentialID,
		Region:             region,
		Zone:               zone,
		GatewayType:        gatewayType,
		BastionPort:        bastionPort,
		GatewayAllowedIPs:  gatewayAllowedIPs,
		ControlPlaneCount:  controlPlaneCount,
		ControlPlaneType:   controlPlaneType,
		WorkerType:         workerType,
		Distribution:       distribution,
		EtcdTopology:       etcdTopology,
		EtcdNodeCount:      etcdNodeCount,
		EtcdType:           etcdType,
		CNI:                cni,
		RetentionPolicy:    retentionPolicy,

		CNIFeatures:           cniFeatures,
		K3sDisabledComponents: k3sDisabledComponents,
		NodeGroups:            addNodeGroupRequests(nodeGroups),
		GitopsCredentialName:  gitops.CredentialName,
		GitopsRepository:      gitops.Repository,
		GitopsBranch:          gitops.Branch,
		GitopsProvider:        gitops.Provider,
		GitopsWorkspace:       gitops.Workspace,
		GitopsRepoSlug:        gitops.RepoSlug,
	}
	// worker-count is tri-state: 0 is a legitimate value (node-group-only
	// clusters), so only send it when the user actually set the flag.
	if cmd.Flags().Changed("worker-count") {
		workerCount, _ := cmd.Flags().GetInt("worker-count")
		request.WorkerCount = &workerCount
	}
	if cmd.Flags().Changed("include-networking") {
		includeNetworking, _ := cmd.Flags().GetBool("include-networking")
		request.IncludeNetworking = &includeNetworking
	}
	installsNetworking, _ := cmd.Flags().GetBool("include-networking")
	gatewayAPI, gatewayAPIError := resolveGatewayAPI(cmd, installsNetworking)
	if gatewayAPIError != nil {
		return client.CreateScalewayClusterRequest{}, gatewayAPIError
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
	environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
	if classificationError != nil {
		return client.CreateScalewayClusterRequest{}, classificationError
	}
	request.Environment = environment
	request.Criticality = criticality
	return request, nil
}

var scalewayCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new Scaleway Instances cluster",
	Long: `Create an Ankra-managed kubeadm (default) or k3s cluster on Scaleway Instances.

Ankra owns the server graph, security group, Public Gateway v2, generated SSH
key and (unless --private-network-id adopts an existing one) the Private
Network. Run 'preflight' first to check region, zone, CIDR and SKU
availability - it proves availability, not project hard quota.

Examples:
  ankra cluster scaleway create --name prod --credential-id <id> \
    --ssh-key-credential-id <id> --region fr-par --zone fr-par-1`,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := scalewayCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		printCreationEstimate(cmd, request)
		result, createError := apiClient.CreateScalewayCluster(request)
		if createError != nil {
			return fmt.Errorf("creating Scaleway cluster: %w", createError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("Scaleway cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

var scalewayPreflightCmd = &cobra.Command{
	Use:   "preflight",
	Short: "Validate a Scaleway cluster create request without provisioning",
	Long: `Run the Scaleway create preflight: region/zone reachability, CIDR overlap,
gateway and instance-type availability, and a stock check per instance type
the cluster uses: Scaleway's stock of it in the zone. A shortage fails the
preflight; scarce stock, or stock Scaleway's answer did not cover, warns. The
quota check only warns: Scaleway does not expose project hard-quota headroom.

Takes the same flags as 'create'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := scalewayCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		result, preflightError := apiClient.PreflightScalewayCluster(request)
		if preflightError != nil {
			return fmt.Errorf("running Scaleway preflight: %w", preflightError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Check", "Status", "Message"})
		for _, item := range result.Items {
			t.AppendRow(table.Row{item.Check, item.Status, item.Message})
		}
		t.Render()

		if result.CanProceed {
			fmt.Println(text.FgGreen.Sprint("\nPreflight passed: the cluster can be created."))
			return nil
		}
		return fmt.Errorf("preflight failed: resolve the checks above before creating the cluster")
	},
}

var scalewayDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Deprovision a Scaleway cluster and release its cloud resources",
	Long: `Permanently delete a Scaleway cluster and the provider resources Ankra
created for it. Volumes and load balancers follow the cluster's
retention_policy: 'retain' keeps them, 'delete' sweeps them. A 'delete'
cluster's persistent volumes are named first and deleted only when you
accept that: answer the prompt on a terminal, or pass
--accept-volume-data-loss (--yes does not imply it).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		// The other four provider deprovisions prompt; this one never did.
		// Until cluster-scoped commands took a name, the 36-character UUID was
		// the de facto confirmation - an operator could not type it by
		// accident. Now `ankra cluster scaleway deprovision prod` resolves
		// silently, so a permanent delete would run with nothing typed that
		// looks dangerous.
		scalewayDeprovisionYes, _ := cmd.Flags().GetBool("yes")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindScaleway, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision Scaleway cluster %s? This permanently deletes its cloud resources and the cluster record! [y/N]: ",
				clusterTarget(args[0], clusterID)),
			scalewayDeprovisionYes); confirmError != nil {
			return confirmError
		}
		force, _ := cmd.Flags().GetBool("force")
		result, deprovisionError := apiClient.DeprovisionScalewayCluster(clusterID,
			client.DeprovisionOptions{Force: force, AcceptVolumeDataLoss: acceptsVolumeDataLoss})
		if deprovisionError != nil {
			return fmt.Errorf("deprovisioning Scaleway cluster: %w", deprovisionError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("Scaleway cluster deprovision initiated."))
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		return nil
	},
})

var scalewayWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for a Scaleway cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetScalewayWorkerCount(clusterID)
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

var scalewayK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for a Scaleway cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetScalewayK8sVersion(clusterID)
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

var scalewayLocationsCmd = &cobra.Command{
	Use:   "locations",
	Short: "List the Scaleway regions and zones",
	Long: "List every Scaleway region and its zones. This is Scaleway's fixed list of locations, the same for every " +
		"credential: --credential-id must name a Scaleway credential of the organisation, but it does not narrow the list.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		result, listError := apiClient.ListScalewayLocations(credentialID)
		if listError != nil {
			return fmt.Errorf("listing Scaleway locations: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Locations) == 0 {
			fmt.Println("No locations listed.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Region", "Zones"})
		for _, location := range result.Locations {
			t.AppendRow(table.Row{location.Region, strings.Join(location.Zones, ", ")})
		}
		t.Render()
		return nil
	},
}

var scalewayInstanceTypesCmd = &cobra.Command{
	Use:   "instance-types",
	Short: "List Scaleway instance types (commercial types) for a zone",
	Long: `List the Scaleway instance types (commercial types) offered in one zone.
--zone is required with --credential-id: types and prices differ per zone.

Pass --cluster instead of --credential-id to list the types under an existing
cluster's own credential in the cluster's own zone: the types its node groups
can take.

Stock is Scaleway's stock of the type in the zone now: available, scarce or
shortage, or unknown when Scaleway's stock could not be read (the note under
the table says why). Available is no for a type Scaleway has marked end of
service or reports a shortage of, and says which.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, clusterID, sourceError := catalogCredentialOrCluster(cmd, "region", "zone")
		if sourceError != nil {
			return sourceError
		}
		region, _ := cmd.Flags().GetString("region")
		zone, _ := cmd.Flags().GetString("zone")
		var result *client.ScalewayCatalogResult
		var listError error
		if clusterID != "" {
			result, listError = apiClient.ListScalewayClusterInstanceTypes(clusterID)
		} else {
			if zone == "" {
				return withExitCode(exitUsage, errors.New("--zone is required with --credential-id"))
			}
			result, listError = apiClient.ListScalewayInstanceTypes(credentialID, region, zone)
		}
		if listError != nil {
			return fmt.Errorf("listing Scaleway instance types: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.InstanceTypes) == 0 {
			if clusterID != "" {
				fmt.Println("No instance types available to this cluster in its zone.")
			} else {
				fmt.Println("No instance types available for this credential and zone.")
			}
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Name", "vCPU", "Memory", "Arch", "Hourly (EUR)", "Monthly (EUR)", "Available", "Stock"})
		for _, instanceType := range result.InstanceTypes {
			t.AppendRow(table.Row{
				instanceType.Name, instanceType.VCPUs, scalewayMemory(instanceType.MemoryBytes),
				orDash(instanceType.Arch),
				scalewayEUR(instanceType.HourlyEUR, 4), scalewayEUR(instanceType.MonthlyEUR, 2),
				scalewayInstanceTypeAvailability(instanceType), orDash(instanceType.Stock),
			})
		}
		t.Render()
		printScalewayPricingGaps(result)
		if result.StockUnknownReason != "" {
			fmt.Fprintln(os.Stderr, text.FgYellow.Sprint("\nStock unknown: "+result.StockUnknownReason))
		}
		return nil
	},
}

var scalewayGatewayTypesCmd = &cobra.Command{
	Use:   "gateway-types",
	Short: "List Scaleway Public Gateway types for a zone",
	Long: `List the Scaleway Public Gateway types offered in one zone. --zone is
required with --credential-id.

Pass --cluster instead of --credential-id to list the types under an existing
cluster's own credential in the cluster's own zone.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, clusterID, sourceError := catalogCredentialOrCluster(cmd, "region", "zone")
		if sourceError != nil {
			return sourceError
		}
		region, _ := cmd.Flags().GetString("region")
		zone, _ := cmd.Flags().GetString("zone")
		var result *client.ScalewayCatalogResult
		var listError error
		if clusterID != "" {
			result, listError = apiClient.ListScalewayClusterGatewayTypes(clusterID)
		} else {
			if zone == "" {
				return withExitCode(exitUsage, errors.New("--zone is required with --credential-id"))
			}
			result, listError = apiClient.ListScalewayGatewayTypes(credentialID, region, zone)
		}
		if listError != nil {
			return fmt.Errorf("listing Scaleway gateway types: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.GatewayTypes) == 0 {
			if clusterID != "" {
				fmt.Println("No gateway types available to this cluster in its zone.")
			} else {
				fmt.Println("No gateway types available for this credential and zone.")
			}
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Name", "Bandwidth", "Zone"})
		for _, gatewayType := range result.GatewayTypes {
			t.AppendRow(table.Row{
				gatewayType.Name, scalewayBandwidth(gatewayType.Bandwidth), orDash(gatewayType.Zone),
			})
		}
		t.Render()
		printScalewayPricingGaps(result)
		return nil
	},
}

// scalewayMemory writes an instance type's RAM, which Scaleway gives in
// bytes, in binary units ("2 GiB", "512 MiB"), and "-" when the platform
// sent none.
func scalewayMemory(memoryBytes uint64) string {
	if memoryBytes == 0 {
		return "-"
	}
	return formatBytesGiB(int64(memoryBytes))
}

// scalewayEUR writes a price in EUR to the given precision, and "-" for a
// type Scaleway quotes no price for: printing 0.00 there would read as free.
func scalewayEUR(amount float64, precision int) string {
	if amount <= 0 {
		return "-"
	}
	return strconv.FormatFloat(amount, 'f', precision, 64)
}

// scalewayBandwidth writes a Public Gateway size's bandwidth, which Scaleway
// gives in bits per second, in decimal units ("100 Mbps", "1 Gbps").
func scalewayBandwidth(bitsPerSecond uint64) string {
	if bitsPerSecond == 0 {
		return "-"
	}
	units := []string{"bps", "Kbps", "Mbps", "Gbps", "Tbps"}
	value := float64(bitsPerSecond)
	unit := 0
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	return strconv.FormatFloat(value, 'f', -1, 64) + " " + units[unit]
}

// printScalewayPricingGaps names what a catalog's prices leave out, in the
// platform's own words, when it says its pricing is incomplete: the gateway
// API publishes no prices at all, so the gateway-types table has no price
// column to misread.
// scalewayInstanceTypeAvailability is the Available cell: yes, or no with
// the platform's reason (end of service, shortage).
func scalewayInstanceTypeAvailability(instanceType client.ScalewayInstanceType) string {
	if instanceType.Available {
		return "yes"
	}
	switch instanceType.UnavailableReason {
	case "":
		return "no"
	case "end_of_service":
		return "no (end of service)"
	default:
		return "no (" + instanceType.UnavailableReason + ")"
	}
}

func printScalewayPricingGaps(result *client.ScalewayCatalogResult) {
	if result.PricingComplete {
		return
	}
	reasons := result.IncompleteReason
	if len(reasons) == 0 {
		reasons = []string{"Scaleway does not publish every price this catalog depends on"}
	}
	fmt.Println(text.FgYellow.Sprint("\nPricing is incomplete: " + strings.Join(reasons, "; ") + "."))
}

var scalewayNetworksCmd = &cobra.Command{
	Use:   "networks",
	Short: "List Scaleway Private Networks a credential can adopt",
	Long:  "List the Private Networks in one region of the credential's Scaleway project. --region is required.",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _ := cmd.Flags().GetString("credential-id")
		region, _ := cmd.Flags().GetString("region")
		zone, _ := cmd.Flags().GetString("zone")
		result, listError := apiClient.ListScalewayNetworks(credentialID, region, zone)
		if listError != nil {
			return fmt.Errorf("listing Scaleway networks: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Networks) == 0 {
			fmt.Println("No private networks available for this credential and region.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"ID", "Name", "Subnets"})
		for _, network := range result.Networks {
			t.AppendRow(table.Row{network.ID, network.Name, strings.Join(network.Subnets, ", ")})
		}
		t.Render()
		return nil
	},
}

// registerScalewayCreateFlags declares the create/preflight flag set once so
// the two commands can never drift.
func registerScalewayCreateFlags(commands ...*cobra.Command) {
	registerClusterClassificationFlags(commands...)
	registerCNIFeaturesFlag(commands...)
	registerK3sDisabledComponentsFlag(commands...)
	registerCreateNodeGroupFlag(scalewayNodeGroupRules, commands...)
	registerCreateGitopsFlags(commands...)
	for _, command := range commands {
		command.Flags().String("name", "", "Cluster name (required)")
		command.Flags().String("description", "", "Cluster description")
		command.Flags().String("credential-id", "", "Scaleway provisioning credential ID (required)")
		command.Flags().String("runtime-credential-id", "", "Scaleway credential for the in-cluster CCM/CSI (defaults to the provisioning credential)")
		command.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
		command.Flags().String("region", "", "Scaleway region, e.g. fr-par (required)")
		command.Flags().String("zone", "", "Scaleway zone in that region, e.g. fr-par-1 (required)")
		command.Flags().String("private-network-id", "", "Adopt an existing Private Network instead of creating one")
		command.Flags().String("network-ip-range", "", "CIDR for the created Private Network")
		command.Flags().String("gateway-type", "", "Public Gateway type (server default: VPC-GW-S)")
		command.Flags().Int("bastion-port", 0, "Public Gateway bastion SSH port (server default: 61000)")
		command.Flags().StringSlice("gateway-allowed-ips", nil, "CIDRs allowed to reach the gateway bastion")
		command.Flags().Int("control-plane-count", 0, "Control plane node count (server default: 1)")
		command.Flags().String("control-plane-type", "", "Control plane commercial type (server default: DEV1-M)")
		command.Flags().Int("worker-count", 0, "Default-pool worker count (server default: 1)")
		command.Flags().String("worker-type", "", "Worker commercial type (server default: DEV1-M)")
		command.Flags().String("distribution", "", "Kubernetes distribution: kubeadm or k3s (server default: kubeadm). kubeadm on Scaleway is Cilium-only")
		command.Flags().String("kubernetes-version", "", "Pin a Kubernetes version (default: latest supported)")
		command.Flags().String("etcd-topology", "", "etcd topology: stacked or external (server default: stacked)")
		command.Flags().Int("etcd-node-count", 0, "External etcd node count, 3 or 5 (server default: 3)")
		command.Flags().String("etcd-type", "", "External etcd commercial type (server default: DEV1-M)")
		command.Flags().String("cni", "", "CNI plugin (default: the platform default; immutable after create)")
		command.Flags().String("retention-policy", "", "Teardown policy for volumes and load balancers: retain or delete (server default: retain)")
		command.Flags().Bool("include-networking", true, "Provision the networking stack")
		command.Flags().Bool("include-dns", true, "Provision the DNS zone")
		registerGatewayAPIFlag(command)
		_ = command.MarkFlagRequired("name")
		_ = command.MarkFlagRequired("credential-id")
		_ = command.MarkFlagRequired("region")
		_ = command.MarkFlagRequired("zone")
	}
}

// scalewayCatalogScope is the location a Scaleway catalog route reads: the
// instance and gateway type routes refuse a request without a zone, the
// Private Network route one without a region, and locations takes neither.
type scalewayCatalogScope int

const (
	scalewayCatalogScopeNone scalewayCatalogScope = iota
	scalewayCatalogScopeZone
	scalewayCatalogScopeRegion
)

// registerScalewayCatalogFlags declares the credential-scoped catalog flags
// and requires the location the route reads, so a missing one is refused
// before anything is sent (exit 2) instead of by the platform. The other
// location flag the commands always took is kept, hidden, so a script that
// passes it still runs; the route does not read it.
func registerScalewayCatalogFlags(scope scalewayCatalogScope, commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().String("credential-id", "", "Scaleway credential ID (required)")
		_ = command.MarkFlagRequired("credential-id")
		switch scope {
		case scalewayCatalogScopeZone:
			command.Flags().String("zone", "", "Scaleway zone, e.g. fr-par-1 (required)")
			command.Flags().String("region", "", "Not read: the zone names its region")
			_ = command.MarkFlagRequired("zone")
			_ = command.Flags().MarkHidden("region")
		case scalewayCatalogScopeRegion:
			command.Flags().String("region", "", "Scaleway region, e.g. fr-par (required)")
			command.Flags().String("zone", "", "Not read: Private Networks are regional")
			_ = command.MarkFlagRequired("region")
			_ = command.Flags().MarkHidden("zone")
		}
	}
}
