package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

var awsCmd = &cobra.Command{
	Use:   "aws",
	Short: "Manage self-managed AWS clusters",
	Long: `Manage the lifecycle of self-managed Kubernetes clusters Ankra builds on EC2.

These are k3s (or kubeadm) clusters on plain EC2 instances, not EKS. By
default Ankra creates the whole network for the cluster (VPC, subnets,
internet gateway, route tables, NAT) and removes it with the cluster; pass
--vpc-id to build inside a VPC you already own instead. For an EKS control
plane use 'ankra cluster managed'.`,
}

var awsStopCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "stop <cluster_id|name>",
	Short: "Stop an AWS cluster",
	Long: "Stop an AWS cluster. Ankra stops its EC2 instances and keeps them with their root volumes, so etcd and the " +
		"cluster's state survive and the next start powers them back on. A stopped instance bills no compute, but its " +
		"EBS volumes, the Elastic IPs and, in a VPC Ankra created, the NAT gateways keep billing while the cluster is " +
		"stopped. A forced stop (--force) terminates the instances instead of stopping them.",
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

		result, stopError := apiClient.StopAwsCluster(clusterID, stopOptions)
		if stopError != nil {
			return fmt.Errorf("stopping AWS cluster: %w", stopError)
		}
		if structured, renderError := renderStructured(cmd, result); renderError != nil || structured {
			return renderError
		}

		if result.Success {
			fmt.Println(text.FgGreen.Sprint("AWS cluster stop initiated."))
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

var awsStartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "start <cluster_id|name>",
	Short: "Start a stopped AWS cluster",
	Long: "Start a stopped AWS cluster: Ankra starts its stopped EC2 instances, creates any a forced stop terminated, and " +
		"brings Kubernetes up again. Use --scope control_plane to bring up only the control plane.",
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

		result, startError := apiClient.StartAwsCluster(clusterID, client.StartClusterOptions{Scope: scope, RestoreState: restoreStateFlag(command), RestoreSnapshotID: restoreSnapshotIDFlag(command), RestoreOverKeptEtcd: restoreOverKeptEtcdFlag(command)})
		if startError != nil {
			return fmt.Errorf("starting AWS cluster: %w", startError)
		}
		if structured, renderError := renderStructured(command, result); renderError != nil || structured {
			return renderError
		}

		fmt.Println(text.FgGreen.Sprint("AWS cluster start initiated."))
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
	awsStartCmd.Flags().String("scope", "all", "Provisioning scope: 'all' or 'control_plane'")
	registerRestoreFlags(awsStartCmd)
	// The shared flag, so a mistyped -o is refused before the start or stop
	// is sent rather than after it.
	registerStructuredOutputFlags(awsStartCmd, awsStopCmd)
	awsStopCmd.Flags().Bool("force", false, "Force stop: cancel every in-flight operation and block new operations for 60 seconds while the stop lands, and also delete the cluster's tagged load balancers even when retention_policy is retain. The cluster's EBS volumes are kept: only a deprovision deletes them")
	registerThreeStateFlag(awsStopCmd, "preserve-state", preserveStateFlagUsage)
	awsStopCmd.Flags().String("mode", "", stopModeFlagUsage)
	registerAwsCreateFlags(awsCreateCmd, awsPreflightCmd)
	registerAwsCatalogFlags(false, false, awsRegionsCmd)
	registerAwsCatalogFlags(true, false, awsVpcsCmd, awsAvailabilityZonesCmd, awsImagesCmd, awsPricingCmd)
	awsInstanceTypesCmd.Flags().String("credential-id", "", "AWS credential ID (required unless --cluster is given)")
	awsInstanceTypesCmd.Flags().String("region", "", "AWS region, e.g. eu-north-1 (required with --credential-id)")
	awsInstanceTypesCmd.Flags().String("cluster", "", "List the types available to an existing cluster, under its own credential and region, instead")
	registerAwsCatalogFlags(true, true, awsSubnetsCmd)
	awsDeprovisionCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	awsDeprovisionCmd.Flags().Bool("force", false, "Force teardown: also delete the cluster's load balancers even when retention_policy is retain, and tolerate unreachable infrastructure - the agent's dependency chain is skipped so the EC2 teardown runs even when the cluster can no longer be reached. It never deletes the persistent volumes of a retain cluster; a delete cluster's volumes need --accept-volume-data-loss, forced or not")
	registerAcceptVolumeDataLossFlag(awsDeprovisionCmd)
	registerStructuredOutputFlags(
		awsCreateCmd, awsPreflightCmd, awsDeprovisionCmd,
		awsWorkersCmd, awsK8sVersionCmd, awsAccessInfoCmd,
		awsRegionsCmd, awsInstanceTypesCmd, awsVpcsCmd, awsSubnetsCmd,
		awsAvailabilityZonesCmd, awsImagesCmd, awsPricingCmd,
	)

	awsCmd.AddCommand(awsCreateCmd)
	awsCmd.AddCommand(awsPreflightCmd)
	awsCmd.AddCommand(awsDeprovisionCmd)
	awsCmd.AddCommand(awsStopCmd)
	awsCmd.AddCommand(awsStartCmd)
	awsCmd.AddCommand(awsWorkersCmd)
	awsCmd.AddCommand(awsK8sVersionCmd)
	awsCmd.AddCommand(awsAccessInfoCmd)
	awsCmd.AddCommand(awsRegionsCmd)
	awsCmd.AddCommand(awsInstanceTypesCmd)
	awsCmd.AddCommand(awsVpcsCmd)
	awsCmd.AddCommand(awsSubnetsCmd)
	awsCmd.AddCommand(awsAvailabilityZonesCmd)
	awsCmd.AddCommand(awsImagesCmd)
	awsCmd.AddCommand(awsPricingCmd)
	awsCmd.AddCommand(newControlPlaneCmd(awsControlPlaneOps, "AWS", "aws instance-types"))
	clusterCmd.AddCommand(awsCmd)
}

// awsCNIFeatureNames are the members of the cni_features object, in the
// spelling the --cni-features flag takes.
var awsCNIFeatureNames = []string{"kube_proxy_replacement", "hubble", "wireguard_encryption", "ebpf_dataplane"}

// awsCNIFeaturesFromFlag turns the comma-separated --cni-features list into
// the cni_features object the API decodes: four booleans, each true when
// named. An empty list sends nothing so every feature stays at the server
// default (off); a name outside the set is refused here rather than being
// dropped on the way to the server.
func awsCNIFeaturesFromFlag(names []string) (*client.AwsCNIFeatures, error) {
	if len(names) == 0 {
		return nil, nil
	}
	var features client.AwsCNIFeatures
	for _, name := range names {
		switch strings.TrimSpace(name) {
		case "kube_proxy_replacement":
			features.KubeProxyReplacement = true
		case "hubble":
			features.Hubble = true
		case "wireguard_encryption":
			features.WireguardEncryption = true
		case "ebpf_dataplane":
			features.EbpfDataplane = true
		case "":
		default:
			return nil, fmt.Errorf("unknown --cni-features value %q: want one or more of %s", name, strings.Join(awsCNIFeatureNames, ", "))
		}
	}
	return &features, nil
}

// awsEgressModes are the egress_mode values and the network mode each one
// belongs to. nat_gateway needs the NAT gateways a created network gets;
// existing needs the route tables an adopted network already has;
// bastion_nat works in both.
const (
	awsEgressModeNatGateway = "nat_gateway"
	awsEgressModeBastionNat = "bastion_nat"
	awsEgressModeExisting   = "existing"
)

// awsNetworkFlags is the subset of the create flags that decides whether
// the network is created or adopted, gathered so the rule can be checked in
// one place.
type awsNetworkFlags struct {
	vpcID                       string
	nodeSubnetIDs               []string
	bastionSubnetID             string
	networkIPRange              string
	availabilityZones           []string
	natGatewaySingleZoneChanged bool
	egressMode                  string
}

// validateAwsNetworkFlags enforces the created/adopted split before the
// request is sent: --vpc-id switches the mode, and each mode has flags the
// other must not carry. Refusing here names the flag; the server would
// answer a 422 about a body member instead.
func validateAwsNetworkFlags(flags awsNetworkFlags) error {
	switch flags.egressMode {
	case "", awsEgressModeNatGateway, awsEgressModeBastionNat, awsEgressModeExisting:
	default:
		return fmt.Errorf("invalid --egress-mode %q: want %s, %s or %s", flags.egressMode, awsEgressModeNatGateway, awsEgressModeBastionNat, awsEgressModeExisting)
	}
	if flags.vpcID == "" {
		var offending []string
		if len(flags.nodeSubnetIDs) > 0 {
			offending = append(offending, "--node-subnet-ids")
		}
		if flags.bastionSubnetID != "" {
			offending = append(offending, "--bastion-subnet-id")
		}
		if len(offending) > 0 {
			return fmt.Errorf("%s only applies when adopting a VPC: pass --vpc-id as well, or drop it to let Ankra create the network", strings.Join(offending, " and "))
		}
		if flags.egressMode == awsEgressModeExisting {
			return fmt.Errorf("--egress-mode existing needs a VPC whose subnets already route out: pass --vpc-id, or use %s or %s for a created network", awsEgressModeNatGateway, awsEgressModeBastionNat)
		}
		return nil
	}
	var missing []string
	if len(flags.nodeSubnetIDs) == 0 {
		missing = append(missing, "--node-subnet-ids")
	}
	if flags.bastionSubnetID == "" {
		missing = append(missing, "--bastion-subnet-id")
	}
	if len(missing) > 0 {
		return fmt.Errorf("--vpc-id adopts an existing VPC and needs %s as well", strings.Join(missing, " and "))
	}
	var offending []string
	if flags.networkIPRange != "" {
		offending = append(offending, "--network-ip-range")
	}
	if len(flags.availabilityZones) > 0 {
		offending = append(offending, "--availability-zones")
	}
	if flags.natGatewaySingleZoneChanged {
		offending = append(offending, "--nat-gateway-single-zone")
	}
	if len(offending) > 0 {
		return fmt.Errorf("%s only applies to a network Ankra creates and cannot be combined with --vpc-id (an adopted VPC keeps its own CIDR, subnets and NAT)", strings.Join(offending, ", "))
	}
	if flags.egressMode == awsEgressModeNatGateway {
		return fmt.Errorf("--egress-mode nat_gateway only applies to a network Ankra creates: with --vpc-id use %s (the subnets' own routes) or %s", awsEgressModeExisting, awsEgressModeBastionNat)
	}
	return nil
}

// awsCreateRequestFromFlags builds the create body shared by `create` and
// `preflight`. Flags left at their zero value are omitted so the server's
// documented defaults apply (kubeadm, stacked etcd, retain, cilium, the
// platform's default instance types and Ubuntu series, a created
// 10.0.0.0/16 network with NAT gateways, or - with --vpc-id - the egress
// mode resolved by preflight from the node subnets).
func awsCreateRequestFromFlags(cmd *cobra.Command) (client.CreateAwsClusterRequest, error) {
	name, _ := cmd.Flags().GetString("name")
	description, _ := cmd.Flags().GetString("description")
	credentialID, _ := cmd.Flags().GetString("credential-id")
	sshKeyCredentialID, _ := cmd.Flags().GetString("ssh-key-credential-id")
	region, _ := cmd.Flags().GetString("region")
	vpcID, _ := cmd.Flags().GetString("vpc-id")
	nodeSubnetIDs, _ := cmd.Flags().GetStringSlice("node-subnet-ids")
	bastionSubnetID, _ := cmd.Flags().GetString("bastion-subnet-id")
	networkIPRange, _ := cmd.Flags().GetString("network-ip-range")
	availabilityZones, _ := cmd.Flags().GetStringSlice("availability-zones")
	natGatewaySingleZone, _ := cmd.Flags().GetBool("nat-gateway-single-zone")
	egressMode, _ := cmd.Flags().GetString("egress-mode")
	bastionInstanceType, _ := cmd.Flags().GetString("bastion-instance-type")
	bastionAllowedIPs, _ := cmd.Flags().GetStringSlice("bastion-allowed-ips")
	if bastionAllowedIPs == nil {
		// The platform reads the list itself: an empty one means its own
		// default (open to everyone), while a null is refused as not a list.
		// An unset flag has to reach it as [] for the omitted case to work.
		bastionAllowedIPs = []string{}
	}
	controlPlaneCount, _ := cmd.Flags().GetInt("control-plane-count")
	controlPlaneType, _ := cmd.Flags().GetString("control-plane-type")
	workerType, _ := cmd.Flags().GetString("worker-type")
	distribution, _ := cmd.Flags().GetString("distribution")
	kubernetesVersion, _ := cmd.Flags().GetString("kubernetes-version")
	etcdTopology, _ := cmd.Flags().GetString("etcd-topology")
	etcdNodeCount, _ := cmd.Flags().GetInt("etcd-node-count")
	etcdType, _ := cmd.Flags().GetString("etcd-type")
	cni, _ := cmd.Flags().GetString("cni")
	cniFeatures, _ := cmd.Flags().GetStringSlice("cni-features")
	k3sDisabledComponents, _ := cmd.Flags().GetStringSlice("k3s-disabled-components")
	ubuntuSeries, _ := cmd.Flags().GetString("ubuntu-series")
	architecture, _ := cmd.Flags().GetString("architecture")
	rootVolumeGiB, _ := cmd.Flags().GetInt("root-volume-gib")
	gitopsCredentialName, _ := cmd.Flags().GetString("gitops-credential-name")
	gitopsRepository, _ := cmd.Flags().GetString("gitops-repository")
	gitopsBranch, _ := cmd.Flags().GetString("gitops-branch")
	retentionPolicy, _ := cmd.Flags().GetString("retention-policy")

	cniFeatureFlags, cniFeaturesError := awsCNIFeaturesFromFlag(cniFeatures)
	if cniFeaturesError != nil {
		return client.CreateAwsClusterRequest{}, cniFeaturesError
	}
	if networkError := validateAwsNetworkFlags(awsNetworkFlags{
		vpcID:                       vpcID,
		nodeSubnetIDs:               nodeSubnetIDs,
		bastionSubnetID:             bastionSubnetID,
		networkIPRange:              networkIPRange,
		availabilityZones:           availabilityZones,
		natGatewaySingleZoneChanged: cmd.Flags().Changed("nat-gateway-single-zone"),
		egressMode:                  egressMode,
	}); networkError != nil {
		return client.CreateAwsClusterRequest{}, networkError
	}

	request := client.CreateAwsClusterRequest{
		Name:                  name,
		CredentialID:          credentialID,
		SSHKeyCredentialID:    sshKeyCredentialID,
		Region:                region,
		VpcID:                 vpcID,
		NodeSubnetIDs:         nodeSubnetIDs,
		BastionSubnetID:       bastionSubnetID,
		NetworkIPRange:        networkIPRange,
		AvailabilityZones:     availabilityZones,
		NatGatewaySingleZone:  natGatewaySingleZone,
		EgressMode:            egressMode,
		BastionInstanceType:   bastionInstanceType,
		BastionAllowedIPs:     bastionAllowedIPs,
		ControlPlaneCount:     controlPlaneCount,
		ControlPlaneType:      controlPlaneType,
		WorkerType:            workerType,
		Distribution:          distribution,
		EtcdTopology:          etcdTopology,
		EtcdNodeCount:         etcdNodeCount,
		EtcdType:              etcdType,
		CNI:                   cni,
		CNIFeatures:           cniFeatureFlags,
		K3sDisabledComponents: k3sDisabledComponents,
		UbuntuSeries:          ubuntuSeries,
		Architecture:          architecture,
		RootVolumeGiB:         rootVolumeGiB,
		RetentionPolicy:       retentionPolicy,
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
		return client.CreateAwsClusterRequest{}, gatewayAPIError
	}
	request.GatewayAPI = gatewayAPI
	if cmd.Flags().Changed("include-dns") {
		includeDNS, _ := cmd.Flags().GetBool("include-dns")
		request.IncludeDNS = &includeDNS
	}
	if description != "" {
		request.Description = &description
	}
	if kubernetesVersion != "" {
		request.KubernetesVersion = &kubernetesVersion
	}
	if gitopsCredentialName != "" {
		request.GitopsCredentialName = &gitopsCredentialName
	}
	if gitopsRepository != "" {
		request.GitopsRepository = &gitopsRepository
	}
	if gitopsBranch != "" {
		request.GitopsBranch = &gitopsBranch
	}
	environment, criticality, classificationError := clusterClassificationFromFlags(cmd)
	if classificationError != nil {
		return client.CreateAwsClusterRequest{}, classificationError
	}
	request.Environment = environment
	request.Criticality = criticality
	return request, nil
}

var awsCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new self-managed AWS (EC2) cluster",
	Long: `Create an Ankra-managed k3s or kubeadm cluster on EC2 instances.

By default Ankra creates the whole network: a VPC from --network-ip-range
(default 10.0.0.0/16) with a public bastion subnet and private node subnets
in each of --availability-zones (default: one zone, or three when the
control plane has 3 or more nodes), an internet gateway, route tables and
the nodes' egress - 'nat_gateway' (the default; one NAT gateway per zone, or
one in total with --nat-gateway-single-zone) or 'bastion_nat' (the bastion is
the nodes' NAT, the cheapest option). The created network is Ankra's and is
deleted with the cluster.

Pass --vpc-id to build inside a VPC you already own instead: Ankra adopts
the VPC, --node-subnet-ids and --bastion-subnet-id and never creates or
deletes networking there. Egress is then detected from the node subnets'
route tables unless --egress-mode pins it: 'existing' uses the NAT gateway
or internet gateway the subnets already route through, 'bastion_nat' makes
the bastion the NAT. --network-ip-range, --availability-zones and
--nat-gateway-single-zone do not apply to an adopted VPC.

In both modes Ankra owns the instances, security groups, the generated SSH
key and the bastion. Run 'preflight' first to check the region, the network
(ownership, zones, CIDR or the adopted subnets), instance-type availability
and the resolved egress mode.

Examples:
  # Ankra creates the network (default)
  ankra cluster aws create --name prod --credential-id <id> \
    --ssh-key-credential-id <id> --region eu-north-1 \
    --bastion-allowed-ips 203.0.113.0/24

  # ... spanning three zones with a single NAT gateway
  ankra cluster aws create --name prod --credential-id <id> \
    --ssh-key-credential-id <id> --region eu-north-1 \
    --bastion-allowed-ips 203.0.113.0/24 --control-plane-count 3 \
    --availability-zones eu-north-1a,eu-north-1b,eu-north-1c \
    --nat-gateway-single-zone

  # Build inside a VPC you already own
  ankra cluster aws create --name prod --credential-id <id> \
    --ssh-key-credential-id <id> --region eu-north-1 --vpc-id vpc-0abc \
    --node-subnet-ids subnet-0aaa,subnet-0bbb --bastion-subnet-id subnet-0ccc \
    --bastion-allowed-ips 203.0.113.0/24`,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := awsCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		result, createError := apiClient.CreateAwsCluster(request)
		if createError != nil {
			return fmt.Errorf("creating AWS cluster: %w", createError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("AWS cluster '%s' created successfully!\n", result.Name)
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.State != "" {
			fmt.Printf("  State: %s\n", result.State)
		}
		if result.OperationID != nil && *result.OperationID != "" {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		fmt.Printf("\nView it in the UI:\n  %s\n", portalClusterURLByID(result.ClusterID))
		return nil
	},
}

var awsPreflightCmd = &cobra.Command{
	Use:   "preflight",
	Short: "Validate an AWS cluster create request without provisioning",
	Long: `Run the AWS create preflight: credential and region reachability, the
network (a free CIDR and the zones for a created network; VPC and subnet
membership and bastion subnet routing for an adopted one), instance-type
and AMI availability, and what the server resolved - the network ownership
(created or adopted), the availability zones the network will span, and
the egress mode when --egress-mode is left unset.

Takes the same flags as 'create'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := awsCreateRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		result, preflightError := apiClient.PreflightAwsCluster(request)
		if preflightError != nil {
			return fmt.Errorf("running AWS preflight: %w", preflightError)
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

		// Each resolved value is reported or said to be missing, never left
		// out: a null egress mode is the server saying it could not settle
		// one (a check failed first), not "existing"; an absent ownership
		// is not "adopted" and an absent zone list is not "no zones".
		fmt.Println()
		if result.NetworkOwnership != "" {
			fmt.Printf("Network ownership: %s\n", result.NetworkOwnership)
		} else {
			fmt.Println("Network ownership: not reported")
		}
		if len(result.ResolvedAvailabilityZones) > 0 {
			fmt.Printf("Resolved availability zones: %s\n", strings.Join(result.ResolvedAvailabilityZones, ", "))
		} else {
			fmt.Println("Resolved availability zones: not resolved")
		}
		if result.ResolvedEgressMode != nil && *result.ResolvedEgressMode != "" {
			fmt.Printf("Resolved egress mode: %s\n", *result.ResolvedEgressMode)
		} else {
			fmt.Println("Resolved egress mode: not resolved")
		}
		if result.CanProceed {
			fmt.Println(text.FgGreen.Sprint("\nPreflight passed: the cluster can be created."))
			return nil
		}
		return fmt.Errorf("preflight failed: resolve the checks above before creating the cluster")
	},
}

var awsDeprovisionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "deprovision <cluster_id|name>",
	Short: "Deprovision an AWS cluster and release its EC2 resources",
	Long: `Permanently delete an AWS cluster and the provider resources Ankra created
for it: the instances, security groups, bastion and generated SSH key, and -
when Ankra created the network - the VPC, subnets, internet gateway, NAT
gateways, route tables and elastic IPs. An adopted VPC and its subnets are
never touched. EBS volumes and load balancers follow the cluster's
retention_policy: 'retain' keeps them (forced or not, for the volumes),
'delete' sweeps them. A 'delete' cluster's persistent volumes are named
first and deleted only when you accept that: answer the prompt on a
terminal, or pass --accept-volume-data-loss (--yes does not imply it).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		awsDeprovisionYes, _ := cmd.Flags().GetBool("yes")
		force, _ := cmd.Flags().GetBool("force")
		acceptsVolumeDataLoss, volumeError := acknowledgeVolumeDataLoss(cmd, cloudClusterKindAws, clusterID,
			clusterTarget(args[0], clusterID))
		if volumeError != nil {
			return volumeError
		}
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Deprovision AWS cluster %s? This permanently deletes its EC2 resources and the cluster record! [y/N]: ",
				clusterTarget(args[0], clusterID)),
			awsDeprovisionYes); confirmError != nil {
			return confirmError
		}
		result, deprovisionError := apiClient.DeprovisionAwsCluster(clusterID,
			client.DeprovisionOptions{Force: force, AcceptVolumeDataLoss: acceptsVolumeDataLoss})
		if deprovisionError != nil {
			return fmt.Errorf("deprovisioning AWS cluster: %w", deprovisionError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Println(text.FgGreen.Sprint("AWS cluster deprovision initiated."))
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		if result.OperationID != nil {
			fmt.Printf("  Operation ID: %s\n", *result.OperationID)
		}
		return nil
	},
})

var awsWorkersCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "workers <cluster_id|name>",
	Short: "Get current worker count for an AWS cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetAwsWorkerCount(clusterID)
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

var awsK8sVersionCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "k8s-version <cluster_id|name>",
	Short: "Get current Kubernetes version for an AWS cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetAwsK8sVersion(clusterID)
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

var awsAccessInfoCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "access-info <cluster_id|name>",
	Short: "Show SSH access details for an AWS cluster",
	Long:  "Show the bastion and control plane IPs plus ready-to-use SSH jump and Kubernetes API port-forward commands.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, fetchError := apiClient.GetAwsAccessInfo(clusterID)
		if fetchError != nil {
			return fmt.Errorf("fetching access info: %w", fetchError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		bastionIP := "-"
		if result.BastionIP != nil && *result.BastionIP != "" {
			bastionIP = *result.BastionIP
		}
		controlPlaneIP := "-"
		if result.ControlPlaneIP != nil && *result.ControlPlaneIP != "" {
			controlPlaneIP = *result.ControlPlaneIP
		}
		bastionHost := result.BastionHost
		if bastionHost == "" {
			bastionHost = bastionIP
		}
		bastionUser := result.BastionUser
		if bastionUser == "" {
			bastionUser = "ubuntu"
		}
		targetUser := result.TargetUser
		if targetUser == "" {
			targetUser = "ubuntu"
		}
		bastionPort := result.BastionPort
		if bastionPort == 0 {
			bastionPort = 22
		}
		if result.ClusterName != nil && *result.ClusterName != "" {
			fmt.Printf("Cluster: %s\n", *result.ClusterName)
		}
		fmt.Printf("Bastion IP: %s\n", bastionIP)
		fmt.Printf("Bastion SSH: %s@%s:%d\n", bastionUser, bastionHost, bastionPort)
		fmt.Printf("Control Plane IP: %s\n", controlPlaneIP)
		if len(result.ControlPlaneIPs) > 0 {
			fmt.Printf("Control Plane IPs: %s\n", strings.Join(result.ControlPlaneIPs, ", "))
		}
		fmt.Printf("Node user: %s\n", targetUser)
		if bastionHost != "-" && controlPlaneIP != "-" {
			portFlag := ""
			if bastionPort != 22 {
				portFlag = fmt.Sprintf(":%d", bastionPort)
			}
			fmt.Printf("\nSSH jump:\n  ssh -J %s@%s%s %s@%s\n", bastionUser, bastionHost, portFlag, targetUser, controlPlaneIP)
			fmt.Printf("Kubernetes API port-forward:\n  ssh -p %d -L 6443:%s:6443 %s@%s\n", bastionPort, controlPlaneIP, bastionUser, bastionHost)
		}
		return nil
	},
})

func awsCatalogArgs(cmd *cobra.Command) (credentialID, region, vpcID string) {
	credentialID, _ = cmd.Flags().GetString("credential-id")
	region, _ = cmd.Flags().GetString("region")
	vpcID, _ = cmd.Flags().GetString("vpc-id")
	return credentialID, region, vpcID
}

var awsRegionsCmd = &cobra.Command{
	Use:   "regions",
	Short: "List AWS regions available to a credential",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, _, _ := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsRegions(credentialID)
		if listError != nil {
			return fmt.Errorf("listing AWS regions: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Regions) == 0 {
			fmt.Println("No regions available for this credential.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Region", "Name"})
		for _, region := range result.Regions {
			t.AppendRow(table.Row{region.Slug, region.Name})
		}
		t.Render()
		if !result.PricingComplete {
			fmt.Println(text.FgYellow.Sprint("\nPricing is incomplete for this credential: some prices in the regional catalogs will show as -"))
		}
		return nil
	},
}

// awsUSD renders a nullable USD price. A nil price is one the pricing API
// did not publish, which is not a price of zero, so it renders as "-" and
// never as 0.
func awsUSD(price *float64, decimals int) string {
	if price == nil {
		return "-"
	}
	return fmt.Sprintf("%.*f USD", decimals, *price)
}

// renderAwsInstanceTypes prints the instance-type table shared by the
// instance-types and pricing catalogs, then the incomplete-pricing warning
// when the server flagged one.
func renderAwsInstanceTypes(instanceTypes []client.AwsInstanceType, pricingComplete bool, incompleteReasons []string, emptyMessage string) {
	if len(instanceTypes) == 0 {
		if emptyMessage != "" {
			fmt.Println(emptyMessage)
		}
		return
	}
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.SetStyle(table.StyleRounded)
	t.AppendHeader(table.Row{"Name", "vCPU", "Memory (GiB)", "Arch", "Category", "Current gen", "Hourly", "Monthly"})
	for _, instanceType := range instanceTypes {
		t.AppendRow(table.Row{
			instanceType.Name, instanceType.VCPUs, instanceType.MemoryGiB,
			instanceType.Architecture, instanceType.Category, yesNo(instanceType.CurrentGeneration),
			awsUSD(instanceType.HourlyPriceUSD, 4),
			awsUSD(instanceType.MonthlyPriceUSD, 2),
		})
	}
	t.Render()
	renderAwsPricingWarning(pricingComplete, incompleteReasons)
}

func renderAwsPricingWarning(pricingComplete bool, incompleteReasons []string) {
	if pricingComplete {
		return
	}
	if len(incompleteReasons) > 0 {
		fmt.Println(text.FgYellow.Sprintf("\nPricing is incomplete: %s", strings.Join(incompleteReasons, "; ")))
		return
	}
	fmt.Println(text.FgYellow.Sprint("\nPricing is incomplete: some prices are unknown and shown as -"))
}

var awsInstanceTypesCmd = &cobra.Command{
	Use:   "instance-types",
	Short: "List EC2 instance types available in a region or to an existing cluster",
	Long: `List the EC2 instance types the create and node-group flags take.

Pass --credential-id and --region to browse before creating a cluster, or
--cluster to list the types available to an existing cluster, under its own
credential and region (for node groups and control-plane resizes).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, _ := awsCatalogArgs(cmd)
		clusterArgument, _ := cmd.Flags().GetString("cluster")
		var result *client.AwsInstanceTypesCatalog
		var listError error
		switch {
		case clusterArgument != "" && (credentialID != "" || region != ""):
			return withExitCode(exitUsage, errors.New("pass either --cluster or --credential-id with --region, not both"))
		case clusterArgument != "":
			clusterID, resolveError := resolveClusterArg(clusterArgument)
			if resolveError != nil {
				return resolveError
			}
			result, listError = apiClient.ListAwsClusterInstanceTypes(clusterID)
		case credentialID == "" || region == "":
			return withExitCode(exitUsage, errors.New("pass --credential-id and --region, or --cluster"))
		default:
			result, listError = apiClient.ListAwsInstanceTypes(credentialID, region)
		}
		if listError != nil {
			return fmt.Errorf("listing AWS instance types: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		renderAwsInstanceTypes(result.InstanceTypes, result.PricingComplete, result.IncompleteReasons,
			"No instance types available for this credential and region.")
		return nil
	},
}

// awsDhcpDomain renders the VPC's DHCP domain as three states: the domain
// when the option set names one, "(none)" when it names none, and "?" when
// the option set could not be read - the last is not "no domain".
func awsDhcpDomain(vpc client.AwsVpc) string {
	switch vpc.DhcpDomainNameState {
	case "set":
		if vpc.DhcpDomainName != nil {
			return *vpc.DhcpDomainName
		}
		return "?"
	case "empty":
		return "(none)"
	default:
		return "?"
	}
}

var awsVpcsCmd = &cobra.Command{
	Use:   "vpcs",
	Short: "List VPCs a credential can adopt in a region",
	Long: `List the VPCs of a region with their CIDR and DHCP domain name. The DHCP
domain column is the domain the VPC's DHCP option set hands to instances;
"(none)" means the option set names no domain and "?" means it could not be
read, which is not the same thing.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, _ := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsVpcs(credentialID, region)
		if listError != nil {
			return fmt.Errorf("listing AWS VPCs: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Vpcs) == 0 {
			fmt.Println("No VPCs available for this credential and region.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"ID", "Name", "CIDR", "Default", "DHCP domain"})
		for _, vpc := range result.Vpcs {
			isDefault := ""
			if vpc.IsDefault {
				isDefault = "yes"
			}
			t.AppendRow(table.Row{vpc.ID, vpc.Name, vpc.CIDR, isDefault, awsDhcpDomain(vpc)})
		}
		t.Render()
		return nil
	},
}

var awsSubnetsCmd = &cobra.Command{
	Use:   "subnets",
	Short: "List the subnets of a VPC",
	Long: `List the subnets of a VPC with their availability zone, how their route
table reaches the internet (egress: internet_gateway, nat_gateway,
nat_instance, transit, none or unknown) and how many instances Ankra did
not create already live in them. Nodes go in private subnets (egress via a
NAT gateway, or via the bastion with --egress-mode bastion_nat, which is
refused when a node subnet carries foreign instances); the bastion needs a
public one (internet_gateway).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, vpcID := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsSubnets(credentialID, region, vpcID)
		if listError != nil {
			return fmt.Errorf("listing AWS subnets: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Subnets) == 0 {
			fmt.Println("No subnets found for this VPC.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"ID", "Name", "CIDR", "Zone", "Egress", "Public IP on launch", "Foreign instances"})
		for _, subnet := range result.Subnets {
			// A null count is a listing that failed, not an empty subnet.
			foreign := "-"
			if subnet.ForeignInstanceCount != nil {
				foreign = fmt.Sprintf("%d", *subnet.ForeignInstanceCount)
			}
			t.AppendRow(table.Row{subnet.ID, subnet.Name, subnet.CIDR, subnet.AvailabilityZone,
				subnet.Egress.Kind, yesNo(subnet.MapPublicIPOnLaunch), foreign})
		}
		t.Render()
		return nil
	},
}

var awsAvailabilityZonesCmd = &cobra.Command{
	Use:   "availability-zones",
	Short: "List the availability zones of a region",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, _ := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsAvailabilityZones(credentialID, region)
		if listError != nil {
			return fmt.Errorf("listing AWS availability zones: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.Zones) == 0 {
			fmt.Println("No availability zones found for this region.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Zone", "Zone ID", "State"})
		for _, zone := range result.Zones {
			t.AppendRow(table.Row{zone.Name, zone.ID, zone.State})
		}
		t.Render()
		return nil
	},
}

var awsImagesCmd = &cobra.Command{
	Use:   "images",
	Short: "List the Ubuntu series and architectures nodes can boot from in a region",
	Long: `List the Ubuntu series and CPU architectures a create may ask for with
--ubuntu-series and --architecture. The platform resolves the actual AMI at
build time, so there is no AMI id to pick.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, _ := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsImages(credentialID, region)
		if listError != nil {
			return fmt.Errorf("listing AWS images: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(result.UbuntuSeries) == 0 {
			fmt.Println("No Ubuntu series available for this region.")
			return nil
		}
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Ubuntu series", "Default"})
		for _, series := range result.UbuntuSeries {
			isDefault := ""
			if series == result.DefaultSeries {
				isDefault = "yes"
			}
			t.AppendRow(table.Row{series, isDefault})
		}
		t.Render()
		fmt.Printf("Architectures: %s\n", strings.Join(result.Architectures, ", "))
		return nil
	},
}

var awsPricingCmd = &cobra.Command{
	Use:   "pricing",
	Short: "Show the on-demand prices a cluster in a region is estimated from",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentialID, region, _ := awsCatalogArgs(cmd)
		result, listError := apiClient.ListAwsPricing(credentialID, region)
		if listError != nil {
			return fmt.Errorf("listing AWS pricing: %w", listError)
		}

		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		fmt.Printf("Storage: gp3 %s per GiB-month\n", awsUSD(result.Storage.Gp3GiBMonthUSD, 4))
		if len(result.InstanceTypes) == 0 {
			fmt.Println("No instance prices available for this credential and region.")
			renderAwsPricingWarning(result.PricingComplete, result.IncompleteReasons)
			return nil
		}
		renderAwsInstanceTypes(result.InstanceTypes, result.PricingComplete, result.IncompleteReasons, "")
		return nil
	},
}

// registerAwsCreateFlags declares the create/preflight flag set once so the
// two commands can never drift.
func registerAwsCreateFlags(commands ...*cobra.Command) {
	registerClusterClassificationFlags(commands...)
	for _, command := range commands {
		command.Flags().String("name", "", "Cluster name (required)")
		command.Flags().String("description", "", "Cluster description")
		command.Flags().String("credential-id", "", "AWS credential ID - an access key pair or an assumable role (required)")
		command.Flags().String("ssh-key-credential-id", "", optionalSSHKeyFlagUsage)
		command.Flags().String("region", "", "AWS region, e.g. eu-north-1 (required)")
		command.Flags().String("vpc-id", "", "Adopt an existing VPC instead of letting Ankra create the network; needs --node-subnet-ids and --bastion-subnet-id")
		command.Flags().StringSlice("node-subnet-ids", nil, "Adopted VPC only: subnets the control plane and workers are spread across, comma-separated (required with --vpc-id)")
		command.Flags().String("bastion-subnet-id", "", "Adopted VPC only: public subnet the bastion is placed in (required with --vpc-id)")
		command.Flags().String("network-ip-range", "", "Created network only: CIDR of the VPC Ankra creates (server default: 10.0.0.0/16)")
		command.Flags().StringSlice("availability-zones", nil, "Created network only: zones the subnets are created in, comma-separated (server default: 1 zone, or 3 when --control-plane-count is 3 or more)")
		command.Flags().Bool("nat-gateway-single-zone", false, "Created network only: with --egress-mode nat_gateway, place one NAT gateway in the first zone instead of one per zone (cheaper, not zone-redundant)")
		command.Flags().StringSlice("bastion-allowed-ips", nil, "CIDRs allowed to reach the bastion over SSH, comma-separated (server default: 0.0.0.0/0 - open to everyone, key-only and rate-limited on the host; name your own CIDRs to restrict it)")
		command.Flags().String("egress-mode", "", "How the nodes reach the internet: 'nat_gateway' (created network only; default for one), 'bastion_nat' (either; the bastion is the NAT) or 'existing' (adopted VPC only; the subnets' own NAT or internet gateway, and the default there, detected from their route tables)")
		command.Flags().String("bastion-instance-type", "", "Bastion instance type (server default: t3.small)")
		command.Flags().Int("control-plane-count", 0, "Control plane node count, 1-9; at least 3 when the network spans more than one zone, and 3 or more makes a created network default to three zones (server default: 1)")
		command.Flags().String("control-plane-type", "", "Control plane instance type (server default: t3.medium)")
		command.Flags().Int("worker-count", 0, "Default-pool worker count (server default: 1)")
		command.Flags().String("worker-type", "", "Worker instance type (server default: t3.medium)")
		command.Flags().String("distribution", "", "Kubernetes distribution: k3s or kubeadm (server default: kubeadm)")
		command.Flags().String("kubernetes-version", "", "Pin a Kubernetes version (default: latest supported)")
		command.Flags().String("etcd-topology", "", "etcd topology: stacked or external (server default: stacked)")
		command.Flags().Int("etcd-node-count", 0, "External etcd node count, 3 or 5 (server default: 3)")
		command.Flags().String("etcd-type", "", "External etcd instance type (server default: t3.medium)")
		command.Flags().String("cni", "", "CNI plugin: cilium, calico or flannel (server default: cilium; kubeadm requires cilium; immutable after create)")
		command.Flags().StringSlice("cni-features", nil, "CNI features to switch on, comma-separated: kube_proxy_replacement, hubble, wireguard_encryption, ebpf_dataplane (default: all off)")
		command.Flags().StringSlice("k3s-disabled-components", nil, "k3s packaged components to disable, comma-separated (e.g. traefik,servicelb)")
		command.Flags().String("ubuntu-series", "", "Ubuntu series for the node AMI, e.g. 24.04 (server default: 24.04; see 'images')")
		command.Flags().String("architecture", "", "Node CPU architecture (server default: amd64; arm64 is refused until its image catalogue is audited)")
		command.Flags().Int("root-volume-gib", 0, "Encrypted gp3 root volume size in GiB per instance, 20-2000 (server default: 40)")
		command.Flags().String("gitops-credential-name", "", "GitOps GitHub credential name; when set with --gitops-repository, the generated stack is committed to Git")
		command.Flags().String("gitops-repository", "", "GitOps repository (owner/repo) the generated stack is committed to")
		command.Flags().String("gitops-branch", "", "GitOps branch (server default: master)")
		command.Flags().String("retention-policy", "", "Teardown policy for EBS volumes and load balancers: retain or delete (server default: retain)")
		command.Flags().Bool("include-networking", true, "Provision the networking stack (default on; pass --include-networking=false to skip)")
		registerIncludeDNSFlag(command)
		registerGatewayAPIFlag(command)
		_ = command.MarkFlagRequired("name")
		_ = command.MarkFlagRequired("credential-id")
		_ = command.MarkFlagRequired("region")
	}
}

// registerAwsCatalogFlags declares the credential-scoped catalog flags. The
// regions catalog needs only the credential; every other one is regional,
// and subnets are additionally scoped to one VPC.
func registerAwsCatalogFlags(regional, vpcScoped bool, commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().String("credential-id", "", "AWS credential ID (required)")
		_ = command.MarkFlagRequired("credential-id")
		if regional {
			command.Flags().String("region", "", "AWS region, e.g. eu-north-1 (required)")
			_ = command.MarkFlagRequired("region")
		}
		if vpcScoped {
			command.Flags().String("vpc-id", "", "VPC to list the subnets of (required)")
			_ = command.MarkFlagRequired("vpc-id")
		}
	}
}
