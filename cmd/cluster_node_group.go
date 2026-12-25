package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type (
	nodeGroupListFunc           func(clusterID string) (*client.NodeGroupListResult, error)
	nodeGroupAddFunc            func(ctx context.Context, clusterID string, req client.AddNodeGroupRequest, wait bool) (*client.AddNodeGroupResult, bool, error)
	nodeGroupScaleFunc          func(ctx context.Context, clusterID, groupName string, count int, drainOptions client.DrainOptions, wait bool) (*client.ScaleNodeGroupResult, bool, error)
	nodeGroupUpgradeFunc        func(ctx context.Context, clusterID, groupName, instanceType string, drainOptions client.DrainOptions, wait bool) (*client.UpdateNodeGroupResult, bool, error)
	nodeGroupDeleteFunc         func(ctx context.Context, clusterID, groupName string, drainOptions client.DrainOptions, wait bool) (*client.DeleteNodeGroupResult, bool, error)
	nodeGroupAutoscalingGetFunc func(clusterID, groupName string) (*client.NodeGroupAutoscalingResult, error)
	nodeGroupAutoscalingSetFunc func(ctx context.Context, clusterID, groupName string, req client.NodeGroupAutoscalingRequest, wait bool) (*client.NodeGroupAutoscalingResult, bool, error)
	nodeGroupLabelsFunc         func(ctx context.Context, clusterID, groupName string, labels map[string]string, wait bool) (*client.UpdateNodeGroupResult, bool, error)
	nodeGroupTaintsFunc         func(ctx context.Context, clusterID, groupName string, taints []client.NodeTaint, wait bool) (*client.UpdateNodeGroupResult, bool, error)
)

// resolveNodeGroupClusterKind is the kind of the cluster
// resolveNodeGroupCluster confirms.
func resolveNodeGroupClusterKind(typed, clusterID string) (string, error) {
	cluster, resolveError := resolveNodeGroupCluster(typed, clusterID)
	return cluster.Kind, resolveError
}

// resolveNodeGroupCluster looks up the cluster and confirms it is a
// cloud-managed kind that supports node groups. A cluster of another kind is
// a usage error (exit 2) naming its kind; typed is the cluster as the user
// named it.
func resolveNodeGroupCluster(typed, clusterID string) (client.ClusterListItem, error) {
	cluster, lookupError := apiClient.GetClusterByID(clusterID)
	if lookupError != nil {
		return client.ClusterListItem{}, fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
	}
	if _, hasNodeGroups := nodeGroupKinds[cluster.Kind]; !hasNodeGroups {
		return client.ClusterListItem{}, unsupportedClusterKindError(typed, cluster.Kind, "node groups")
	}
	return cluster, nil
}

// nodeGroupArgs is the Args check of a node-group command that takes count
// arguments and names a group at groupIndex: the count, the name, and the
// -o value. cobra runs it before the credentials are read, so a name no
// group can have, or an output format the command cannot write, is refused
// before the cluster is looked up, a prompt is shown or a request is sent:
// a write must not be sent when its answer cannot be printed. Every
// node-group command that names a group uses it, the provider ones too.
func nodeGroupArgs(count, groupIndex int) cobra.PositionalArgs {
	return cobra.MatchAll(cobra.ExactArgs(count), func(cmd *cobra.Command, args []string) error {
		if err := validatePathArgument("node group name", args[groupIndex]); err != nil {
			return err
		}
		_, formatError := structuredFormatFromFlags(cmd)
		return formatError
	})
}

// nodeGroupListArgs is the Args check of a node-group list: the cluster is
// optional, so --cluster or the selected cluster can name it the way they do
// for every other cluster-scoped read. Resolved by resolveOptionalClusterArg.
var nodeGroupListArgs = cobra.MaximumNArgs(1)

// nodeGroupAddArgs is the Args check of a node-group add: the cluster, the
// --name flag, which every later command puts in its request path, so a
// group that could never be addressed there is not created, and the -o
// value. It runs where nodeGroupArgs does, before the credentials are read.
// A --name left out is cobra's required-flag error, reported after this.
func nodeGroupAddArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.ExactArgs(1)(cmd, args); err != nil {
		return err
	}
	if cmd.Flags().Changed("name") {
		name, _ := cmd.Flags().GetString("name")
		if err := validatePathArgument("node group name", name); err != nil {
			return err
		}
	}
	_, formatError := structuredFormatFromFlags(cmd)
	return formatError
}

// validatePathArgument refuses a name the CLI puts into a request path when
// no such resource can have it, before anything is looked up, asked or sent:
//
//   - blank, or with spaces around it, which no name has;
//   - "." or "..", or one that decodes to them ("%2e%2e"): a path step, not a
//     name. Sent as it is, ".." is resolved by the platform's edge before
//     routing, so `node-group delete <cluster> ..` reached the cluster's own
//     DELETE, which deprovisions it (ankra-6pi023). The rule is the client's
//     (client.UnsafePathSegment), so the argument check and the request
//     check agree; "..." is neither and passes both;
//   - holding a '/' (or "%2F"): no such name has one.
//
// label names the argument in the message ("node group name").
func validatePathArgument(label, value string) error {
	if strings.TrimSpace(value) == "" {
		return withExitCode(exitUsage, fmt.Errorf("the %s is blank", label))
	}
	if strings.TrimSpace(value) != value {
		return withExitCode(exitUsage, fmt.Errorf("the %s %q has spaces around it, which no %s has",
			label, value, label))
	}
	decoded, isPathStep := client.UnsafePathSegment(value)
	switch {
	case isPathStep && decoded != value:
		return withExitCode(exitUsage, fmt.Errorf("the %s %q decodes to %q, a path step, not a name",
			label, value, decoded))
	case isPathStep:
		return withExitCode(exitUsage, fmt.Errorf(
			"the %s %q is a path step, not a name: the platform's edge would resolve it to a different route",
			label, value))
	case strings.Contains(decoded, "/"):
		return withExitCode(exitUsage, fmt.Errorf("the %s %q contains '/', which no %s has", label, value, label))
	}
	return nil
}

// unsupportedAutoscalingKindError refuses node-group autoscaling on a kind
// that has node groups but no autoscaling. It names no supported kinds: the
// cluster's own kind is one of the node-group kinds, so the shared sentence
// would list it as supporting what it does not.
func unsupportedAutoscalingKindError(typed, kind string) error {
	return withExitCode(exitUsage, fmt.Errorf(
		"%s does not support node-group autoscaling (its kind is %s)", typed, kind))
}

// nodeGroupCalls is what the node-group commands call for one cluster kind,
// bound to the API client in use.
type nodeGroupCalls struct {
	list           nodeGroupListFunc
	add            nodeGroupAddFunc
	scale          nodeGroupScaleFunc
	upgrade        nodeGroupUpgradeFunc
	deleteGroup    nodeGroupDeleteFunc
	autoscalingGet nodeGroupAutoscalingGetFunc
	autoscalingSet nodeGroupAutoscalingSetFunc
	labels         nodeGroupLabelsFunc
	taints         nodeGroupTaintsFunc
	// nodes is the kind's node listing, which remove-node looks a node up in.
	nodes func() clusterNodesOps
}

// nodeGroupKinds is every cluster kind with node groups, and its calls. It is
// the one list of those kinds: a node-group command accepts a cluster whose
// kind is here and refuses any other (resolveNodeGroupCluster), and the
// tests that cover every kind read it.
var nodeGroupKinds = map[string]func(api APIClient) nodeGroupCalls{
	"hetzner": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListHetznerNodeGroups,
			add:            api.AddHetznerNodeGroup,
			scale:          api.ScaleHetznerNodeGroup,
			upgrade:        api.UpdateHetznerNodeGroupInstanceType,
			deleteGroup:    api.DeleteHetznerNodeGroup,
			autoscalingGet: api.GetHetznerNodeGroupAutoscaling,
			autoscalingSet: api.UpdateHetznerNodeGroupAutoscaling,
			labels:         api.UpdateHetznerNodeGroupLabels,
			taints:         api.UpdateHetznerNodeGroupTaints,
			nodes:          hetznerNodesOps,
		}
	},
	"ovh": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListOvhNodeGroups,
			add:            api.AddOvhNodeGroup,
			scale:          api.ScaleOvhNodeGroup,
			upgrade:        api.UpdateOvhNodeGroupInstanceType,
			deleteGroup:    api.DeleteOvhNodeGroup,
			autoscalingGet: api.GetOvhNodeGroupAutoscaling,
			autoscalingSet: api.UpdateOvhNodeGroupAutoscaling,
			labels:         api.UpdateOvhNodeGroupLabels,
			taints:         api.UpdateOvhNodeGroupTaints,
			nodes:          ovhNodesOps,
		}
	},
	"upcloud": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListUpcloudNodeGroups,
			add:            api.AddUpcloudNodeGroup,
			scale:          api.ScaleUpcloudNodeGroup,
			upgrade:        api.UpdateUpcloudNodeGroupInstanceType,
			deleteGroup:    api.DeleteUpcloudNodeGroup,
			autoscalingGet: api.GetUpcloudNodeGroupAutoscaling,
			autoscalingSet: api.UpdateUpcloudNodeGroupAutoscaling,
			labels:         api.UpdateUpcloudNodeGroupLabels,
			taints:         api.UpdateUpcloudNodeGroupTaints,
			nodes:          upcloudNodesOps,
		}
	},
	"digitalocean": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListDigitaloceanNodeGroups,
			add:            api.AddDigitaloceanNodeGroup,
			scale:          api.ScaleDigitaloceanNodeGroup,
			upgrade:        api.UpdateDigitaloceanNodeGroupInstanceType,
			deleteGroup:    api.DeleteDigitaloceanNodeGroup,
			autoscalingGet: api.GetDigitaloceanNodeGroupAutoscaling,
			autoscalingSet: api.UpdateDigitaloceanNodeGroupAutoscaling,
			labels:         api.UpdateDigitaloceanNodeGroupLabels,
			taints:         api.UpdateDigitaloceanNodeGroupTaints,
			nodes:          digitaloceanNodesOps,
		}
	},
	"scaleway": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListScalewayNodeGroups,
			add:            api.AddScalewayNodeGroup,
			scale:          api.ScaleScalewayNodeGroup,
			upgrade:        api.UpdateScalewayNodeGroupInstanceType,
			deleteGroup:    api.DeleteScalewayNodeGroup,
			autoscalingGet: api.GetScalewayNodeGroupAutoscaling,
			autoscalingSet: api.UpdateScalewayNodeGroupAutoscaling,
			labels:         api.UpdateScalewayNodeGroupLabels,
			taints:         api.UpdateScalewayNodeGroupTaints,
			nodes:          scalewayNodesOps,
		}
	},
	"ankracloud": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListAnkraCloudNodeGroups,
			add:            api.AddAnkraCloudNodeGroup,
			scale:          api.ScaleAnkraCloudNodeGroup,
			upgrade:        api.UpdateAnkraCloudNodeGroupInstanceType,
			deleteGroup:    api.DeleteAnkraCloudNodeGroup,
			autoscalingGet: api.GetAnkraCloudNodeGroupAutoscaling,
			autoscalingSet: api.UpdateAnkraCloudNodeGroupAutoscaling,
			labels:         api.UpdateAnkraCloudNodeGroupLabels,
			taints:         api.UpdateAnkraCloudNodeGroupTaints,
			nodes:          ankraCloudNodesOps,
		}
	},
	"aws": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListAwsNodeGroups,
			add:            api.AddAwsNodeGroup,
			scale:          api.ScaleAwsNodeGroup,
			upgrade:        api.UpdateAwsNodeGroupInstanceType,
			deleteGroup:    api.DeleteAwsNodeGroup,
			autoscalingGet: api.GetAwsNodeGroupAutoscaling,
			autoscalingSet: api.UpdateAwsNodeGroupAutoscaling,
			labels:         api.UpdateAwsNodeGroupLabels,
			taints:         api.UpdateAwsNodeGroupTaints,
			nodes:          awsNodesOps,
		}
	},
	"proxmox": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListProxmoxNodeGroups,
			add:            api.AddProxmoxNodeGroup,
			scale:          api.ScaleProxmoxNodeGroup,
			upgrade:        api.UpdateProxmoxNodeGroupInstanceType,
			deleteGroup:    api.DeleteProxmoxNodeGroup,
			autoscalingGet: api.GetProxmoxNodeGroupAutoscaling,
			autoscalingSet: api.UpdateProxmoxNodeGroupAutoscaling,
			labels:         api.UpdateProxmoxNodeGroupLabels,
			taints:         api.UpdateProxmoxNodeGroupTaints,
			nodes:          proxmoxNodesOps,
		}
	},
	"morpheus": func(api APIClient) nodeGroupCalls {
		return nodeGroupCalls{
			list:           api.ListMorpheusNodeGroups,
			add:            api.AddMorpheusNodeGroup,
			scale:          api.ScaleMorpheusNodeGroup,
			upgrade:        api.UpdateMorpheusNodeGroupInstanceType,
			deleteGroup:    api.DeleteMorpheusNodeGroup,
			autoscalingGet: api.GetMorpheusNodeGroupAutoscaling,
			autoscalingSet: api.UpdateMorpheusNodeGroupAutoscaling,
			labels:         api.UpdateMorpheusNodeGroupLabels,
			taints:         api.UpdateMorpheusNodeGroupTaints,
			nodes:          morpheusNodesOps,
		}
	},
}

// nodeGroupCallsFor is kind's node-group calls on the current API client.
// Every call is nil for a kind without node groups.
func nodeGroupCallsFor(kind string) nodeGroupCalls {
	callsFor, hasNodeGroups := nodeGroupKinds[kind]
	if !hasNodeGroups {
		return nodeGroupCalls{}
	}
	return callsFor(apiClient)
}

var clusterNodeGroupCmd = &cobra.Command{
	Use:   "node-group",
	Short: "Manage node groups for a cloud cluster",
	Long: `List, add, scale, upgrade, and delete node groups on a cloud cluster.

The cloud provider (Hetzner, OVH, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, AWS, Proxmox VE, or
HPE Morpheus) is detected automatically from the cluster.`,
}

var clusterNodeGroupListCmd = withClusterArgument(clusterSelectionAllowed, &cobra.Command{
	Use:   "list [cluster_id|name]",
	Short: "List node groups",
	Long: `List the node groups of a cloud cluster. The cluster is the argument, else
--cluster, else the cluster selected with 'ankra cluster select'.`,
	Args: nodeGroupListArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		typed, clusterID, resolveError := resolveOptionalClusterArg(cmd, args)
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveNodeGroupClusterKind(typed, clusterID)
		if kindError != nil {
			return kindError
		}

		result, listError := nodeGroupCallsFor(kind).list(clusterID)
		if listError != nil {
			return fmt.Errorf("listing node groups: %w", listError)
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
		for _, nodeGroup := range result.NodeGroups {
			fmt.Printf("%-20s  type=%-8s  count=%d%s  labels=%d  taints=%d%s%s%s\n",
				nodeGroup.Name, nodeGroup.InstanceType, nodeGroup.Count, nodeGroupJoinedSuffix(nodeGroup),
				len(nodeGroup.Labels), len(nodeGroup.Taints), nodeGroupZoneSuffix(nodeGroup), nodeGroupDiskSuffix(nodeGroup),
				nodeGroupCPUPoolSuffix(nodeGroup))
			printNodeGroupUnregistered(nodeGroup)
		}
		return nil
	},
})

// nodeGroupJoinedSuffix renders how many of a group's recorded workers are
// Kubernetes nodes when that differs from the count, or "" when they agree,
// against a platform that could not tell, and against one that does not
// serve the field yet. So a healthy line is unchanged, and the suffix is
// printed next to count on purpose: "count=3  joined=2" is the whole reason
// it exists. Every count the platform reports comes from its worker
// records, and a record can stay on the books with no node behind it, so an
// operator looking at a two-node cluster was told count=3 by every surface
// (PLA-853).
func nodeGroupJoinedSuffix(nodeGroup client.NodeGroupInfo) string {
	if nodeGroup.JoinedCount == nil || *nodeGroup.JoinedCount == nodeGroup.Count {
		return ""
	}
	return fmt.Sprintf("  joined=%d", *nodeGroup.JoinedCount)
}

// printNodeGroupUnregistered follows a group's list line with the workers
// that have no Kubernetes node behind them, so the mismatch is visible
// without reading execution steps. Silent when there are none.
func printNodeGroupUnregistered(nodeGroup client.NodeGroupInfo) {
	if len(nodeGroup.UnregisteredWorkers) == 0 {
		return
	}
	fmt.Printf("  no Kubernetes node is registered for: %s\n", strings.Join(nodeGroup.UnregisteredWorkers, ", "))
}

// nodeGroupZoneSuffix renders a node group's availability zones for a list
// line, or "" when the group requested none - so the line is unchanged for
// every provider without zone placement, and against a platform that does
// not serve the field yet.
//
// The zones are named rather than counted. "az=eu-west-par-c" on a group
// called general-par-a is the entire reason this is on the list line: a
// count would report "1" for a group correctly pinned to one zone and "1"
// for a group that silently collapsed into the wrong one.
func nodeGroupZoneSuffix(nodeGroup client.NodeGroupInfo) string {
	if len(nodeGroup.AvailabilityZones) > 0 {
		return "  az=" + strings.Join(nodeGroup.AvailabilityZones, ",")
	}
	if len(nodeGroup.Zones) > 0 {
		return "  zones=" + strings.Join(nodeGroup.Zones, ",")
	}
	return ""
}

// nodeGroupCPUPoolSuffix renders the Ankra Cloud CPU pool a node group pins
// its servers to, or "" when it pins none, so the line is unchanged for
// every other group.
func nodeGroupCPUPoolSuffix(nodeGroup client.NodeGroupInfo) string {
	if nodeGroup.CPUPool == "" {
		return ""
	}
	return "  cpu-pool=" + nodeGroup.CPUPool
}

// nodeGroupDiskSuffix renders a node group's root disk size and its Ankra
// Cloud tier or AWS volume type for a list line, or "" when the group chose
// none of them, so the line is unchanged for every provider without the
// field and every group on its plan's included disk.
func nodeGroupDiskSuffix(nodeGroup client.NodeGroupInfo) string {
	kind := nodeGroup.DiskTier
	if kind == "" {
		kind = nodeGroup.DiskType
	}
	switch {
	case nodeGroup.DiskGibibytes > 0 && kind != "":
		return fmt.Sprintf("  disk=%dGiB/%s", nodeGroup.DiskGibibytes, kind)
	case nodeGroup.DiskGibibytes > 0:
		return fmt.Sprintf("  disk=%dGiB", nodeGroup.DiskGibibytes)
	case kind != "":
		return "  disk=" + kind
	}
	return ""
}

// maxNodeGroupUserDataBytes mirrors the platform's refusal cap (the
// OpenStack instance user-data limit); checking client-side turns a
// round-trip rejection into an immediate, clearer error.
const maxNodeGroupUserDataBytes = 65535

// readNodeGroupUserDataFile loads the cloud-init document named by
// --user-data-file; an empty path means the flag was not set.
func readNodeGroupUserDataFile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	content, readError := os.ReadFile(path)
	if readError != nil {
		return "", fmt.Errorf("reading --user-data-file: %w", readError)
	}
	if len(content) > maxNodeGroupUserDataBytes {
		return "", fmt.Errorf("--user-data-file %s is %d bytes; the platform caps node-group user data at %d bytes",
			path, len(content), maxNodeGroupUserDataBytes)
	}
	return string(content), nil
}

// nodeGroupInstanceTypeCatalogs names each provider's own listing of the
// names --instance-type and 'node-group upgrade' take. The platform stores an
// instance type as given and the provider is the first to refuse one that
// does not exist, so the listing is the one place to check a name first.
const nodeGroupInstanceTypeCatalogs = `The instance type is the provider's own name for a node size. List them with:
  Hetzner       ankra cluster hetzner server-types --credential-id <id>
  OVH           ankra cluster ovh flavors --credential-id <id> --region <region>
  UpCloud       ankra cluster upcloud plans --cluster <cluster_id|name>
  DigitalOcean  ankra cluster digitalocean sizes --credential-id <id>
  Scaleway      ankra cluster scaleway instance-types
  Ankra Cloud   ankra cluster ankracloud plans --cluster <cluster_id|name>
  AWS           ankra cluster aws instance-types
  Proxmox VE    ankra cluster proxmox sizes
  HPE Morpheus  ankra cluster morpheus plans --credential-id <id>`

// nodeGroupAddAutoscaling reads --autoscaling, --min and --max of a
// node-group add, and the --count the group starts at. The bounds go in the
// add request itself, so the group is never without them between two calls.
// Left out, --min is 1 and --max 5, the bounds 'node-group autoscaling set'
// gives a group with none recorded, and --count defaults to --min when that is
// above 1. Everything the platform would refuse about the bounds is refused
// here (exit 2): --min or --max without --autoscaling, a negative --min, a
// --max below --min or above 100, and a --count outside them.
func nodeGroupAddAutoscaling(cmd *cobra.Command) (*client.NodeGroupAutoscalingRequest, int, error) {
	count, _ := cmd.Flags().GetInt("count")
	enabled, _ := cmd.Flags().GetBool("autoscaling")
	minGiven, maxGiven := cmd.Flags().Changed("min"), cmd.Flags().Changed("max")
	if !enabled {
		if minGiven || maxGiven {
			return nil, count, withExitCode(exitUsage, errors.New(
				"--min and --max are the autoscaling bounds: pass --autoscaling with them"))
		}
		return nil, count, nil
	}
	minCount, maxCount := autoscalingDefaultMinCount, autoscalingDefaultMaxCount
	if minGiven {
		minCount, _ = cmd.Flags().GetInt("min")
	}
	if maxGiven {
		maxCount, _ = cmd.Flags().GetInt("max")
	}
	switch {
	case minCount < 0:
		return nil, count, withExitCode(exitUsage, errors.New("--min cannot be negative"))
	case maxCount < minCount:
		return nil, count, withExitCode(exitUsage, fmt.Errorf("--max %d is below --min %d", maxCount, minCount))
	case maxCount > maxAutoscalingNodeCount:
		return nil, count, withExitCode(exitUsage, fmt.Errorf(
			"--max %d is above %d, the most nodes a group autoscales to", maxCount, maxAutoscalingNodeCount))
	}
	if !cmd.Flags().Changed("count") && count < minCount {
		count = minCount
	}
	if count < minCount || count > maxCount {
		return nil, count, withExitCode(exitUsage, fmt.Errorf(
			"--count %d is outside the autoscaling bounds --min %d and --max %d: the group starts inside them", count, minCount, maxCount))
	}
	return &client.NodeGroupAutoscalingRequest{Enabled: true, MinCount: minCount, MaxCount: maxCount}, count, nil
}

// nodeGroupKindsWithoutAutoscaling are the kinds whose node groups the
// platform's Cluster Autoscaler cannot drive, by the name they go by.
var nodeGroupKindsWithoutAutoscaling = map[string]string{"proxmox": "Proxmox VE", "morpheus": "HPE Morpheus"}

var clusterNodeGroupAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "add <cluster_id|name>",
	Short: "Add a node group",
	Long: `Add a node group to a cloud cluster.

--autoscaling turns the Cluster Autoscaler on for the group in the same
request that adds it, within --min and --max (default 1 and 5), so the group
never runs without its bounds between two calls. The group starts at
--count, which has to lie within them and defaults to --min when that is
above 1. Proxmox VE and HPE Morpheus node groups cannot autoscale, so
--autoscaling is refused on those clusters.

Examples:
  ankra cluster node-group add prod --name general --instance-type cx33 --count 3
  ankra cluster node-group add prod --name batch --instance-type cx43 --autoscaling --min 1 --max 6

` + nodeGroupInstanceTypeCatalogs,
	Args: nodeGroupAddArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		autoscaling, count, autoscalingError := nodeGroupAddAutoscaling(cmd)
		if autoscalingError != nil {
			return autoscalingError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		if provider, refused := nodeGroupKindsWithoutAutoscaling[kind]; refused && autoscaling != nil {
			return withExitCode(exitUsage, fmt.Errorf(
				"%s runs on %s, whose node groups cannot autoscale: the Cluster Autoscaler cannot add or remove their workers. "+
					"Add the group without --autoscaling and size it with --count", args[0], provider))
		}
		instanceType, _ := cmd.Flags().GetString("instance-type")
		availabilityZone, _ := cmd.Flags().GetString("availability-zone")
		zone, _ := cmd.Flags().GetString("zone")
		userDataFile, _ := cmd.Flags().GetString("user-data-file")
		userData, userDataError := readNodeGroupUserDataFile(userDataFile)
		if userDataError != nil {
			return userDataError
		}
		diskGibibytes, diskTier, diskType, diskFlagsError := nodeGroupDiskFlags(cmd, clusterID, kind)
		if diskFlagsError != nil {
			return diskFlagsError
		}
		cpuPool, _ := cmd.Flags().GetString("cpu-pool")
		cpuPool = strings.TrimSpace(cpuPool)
		if cpuPool != "" && kind != "ankracloud" {
			return withExitCode(exitUsage, fmt.Errorf(
				"--cpu-pool is supported only on Ankra Cloud clusters; cluster %q is %s", clusterID, kind))
		}
		labelsFlag, _ := cmd.Flags().GetString("labels")
		labels, labelsError := parseLabelsFlag(labelsFlag)
		if labelsError != nil {
			return withExitCode(exitUsage, fmt.Errorf("invalid --labels: %w", labelsError))
		}
		taintsFlag, _ := cmd.Flags().GetString("taints")
		taints, taintsError := parseTaintsFlag(taintsFlag)
		if taintsError != nil {
			return withExitCode(exitUsage, fmt.Errorf("invalid --taints: %w", taintsError))
		}
		if checkError := checkInstanceType(cmd, kind, clusterID, instanceType); checkError != nil {
			return checkError
		}

		req := client.AddNodeGroupRequest{
			Name:             name,
			InstanceType:     instanceType,
			Count:            count,
			Labels:           labels,
			Taints:           taints,
			AvailabilityZone: availabilityZone,
			Zone:             zone,
			UserData:         userData,
			DiskGibibytes:    diskGibibytes,
			DiskTier:         diskTier,
			DiskType:         diskType,
			CPUPool:          cpuPool,
			Autoscaling:      autoscaling,
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, addError := nodeGroupCallsFor(kind).add(requestContext, clusterID, req, wait)
		if addError != nil {
			return asyncWriteError("adding node group", wait, addError)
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
		if autoscaling != nil {
			fmt.Printf("Autoscaling is on for the group: min %d, max %d.\n", autoscaling.MinCount, autoscaling.MaxCount)
		}
		return nil
	},
})

var clusterNodeGroupScaleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "scale <cluster_id|name> <group_name> <count>",
	Short: "Scale a node group",
	Long: `Scale a node group up or down to <count> nodes.

A scale-down picks the nodes to remove: nodes that never joined the cluster
first, then cordoned nodes, then the highest-numbered ones. To remove
particular nodes instead, name them with --remove-nodes, exactly as many as
the scale-down removes. ` + guardedDrainHelp + `

On a group with autoscaling enabled, <count> must be inside its autoscaling
min and max: a count outside them changes nothing and exits 8, naming the
bound and the 'ankra cluster node-group autoscaling set' command that moves it.

Examples:
  ankra cluster node-group scale <cluster_id> workers 2
  ankra cluster node-group scale <cluster_id> workers 2 --force-drain
  ankra cluster node-group scale <cluster_id> workers 2 --remove-nodes workers-3,workers-4`,
	Args: nodeGroupArgs(3, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		count, convertError := strconv.Atoi(args[2])
		if convertError != nil {
			return fmt.Errorf("invalid count: %w", convertError)
		}
		removeNodes, removeNodesError := removeNodesFromFlags(cmd)
		if removeNodesError != nil {
			return removeNodesError
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		if boundsRefusal := refuseScaleOutsideAutoscalingBounds(cmd.ErrOrStderr(), nodeGroupCallsFor(kind), clusterID,
			args[0], groupName, count); boundsRefusal != nil {
			return boundsRefusal
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		drainOptions := drainOptionsFromFlags(cmd)
		drainOptions.RemoveNodes = removeNodes
		result, submitted, scaleError := nodeGroupCallsFor(kind).scale(requestContext, clusterID, groupName, count, drainOptions, wait)
		if scaleError != nil {
			return asyncWriteError("scaling node group", wait, scaleError)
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

// refuseScaleOutsideAutoscalingBounds refuses, before anything is sent, a
// scale of an autoscaling node group to a count outside its autoscaling
// bounds, naming the bound and the command that moves it. The platform held
// such a count to the bound and answered "nothing to change" with exit 0, so
// a scale to 10 of a group with max 6 said nothing about the max
// (ankra-ojcig.27.2); a newer platform refuses it too, but only a waited-for
// write shows that refusal. A kind without autoscaling leaves the decision
// to the platform. So does a bounds read that fails, with a warning on
// errorOutput: the bounds are unknown, not inside the count, and an older
// platform may still hold the count to one without saying so.
func refuseScaleOutsideAutoscalingBounds(errorOutput io.Writer, calls nodeGroupCalls, clusterID, clusterReference,
	groupName string, count int) error {
	if calls.autoscalingGet == nil {
		return nil
	}
	settings, readError := calls.autoscalingGet(clusterID, groupName)
	if readError == nil && settings == nil {
		readError = errors.New("the platform answered no settings")
	}
	if readError != nil {
		_, _ = fmt.Fprintf(errorOutput, "Warning: could not read the autoscaling bounds of node group '%s' (%v), "+
			"so the scale is sent unchecked. If the result says nothing changed, check them with "+
			"'ankra cluster node-group autoscaling get %s %s'.\n", groupName, readError, clusterReference, groupName)
		return nil
	}
	if !settings.Enabled {
		return nil
	}
	if count > settings.MaxCount {
		return withExitCode(exitBlocked, fmt.Errorf(
			"node group '%s' autoscales between %d and %d node(s), so it cannot be scaled to %d: its autoscaling max is %d. "+
				"Raise the max first with 'ankra cluster node-group autoscaling set %s %s --enabled --max %d', "+
				"or turn autoscaling off with --enabled=false. Nothing was changed",
			groupName, settings.MinCount, settings.MaxCount, count, settings.MaxCount,
			clusterReference, groupName, count))
	}
	if count < settings.MinCount {
		return withExitCode(exitBlocked, fmt.Errorf(
			"node group '%s' autoscales between %d and %d node(s), so it cannot be scaled to %d: its autoscaling min is %d. "+
				"Lower the min first with 'ankra cluster node-group autoscaling set %s %s --enabled --min %d', "+
				"or turn autoscaling off with --enabled=false. Nothing was changed",
			groupName, settings.MinCount, settings.MaxCount, count, settings.MinCount,
			clusterReference, groupName, count))
	}
	return nil
}

var clusterNodeGroupUpgradeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "upgrade <cluster_id|name> <group_name> <instance_type>",
	Short: "Upgrade instance type for a node group (cannot be reversed)",
	Long: `Change the instance type of every node in a node group. This cannot be reversed.

The resize power-cycles each node, and each is drained first, honouring its
pods' PodDisruptionBudgets. --force-drain bypasses those budgets for that
drain, so a node is resized even if its pods' disruption budget refuses the
eviction. It applies to this request only.

On UpCloud a plan is changed in place only within its plan family (STARTER,
DEV, PREMIUM, GPU, or the unprefixed general-purpose plans such as 4xCPU-8GB).
A new plan from another family replaces each node instead - drained, deleted
and re-provisioned with the new plan - and the command says so. A control
plane cannot be replaced that way, so a cross-family change there is refused.

On AWS, Ankra Cloud and UpCloud clusters the instance type is checked against
the cluster's catalog before anything is sent, and one the provider does not
offer is refused with the near matches; --skip-type-check sends the value
unchecked, for when the catalog cannot be read. HPE Morpheus takes a service
plan ID, an integer, not the plan's name, and a value that is not one is
refused.

` + nodeGroupInstanceTypeCatalogs + `

Examples:
  ankra cluster node-group upgrade <cluster_id> workers <instance_type>
  ankra cluster node-group upgrade <cluster_id> workers <instance_type> --force-drain`,
	Args: nodeGroupArgs(3, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		instanceType := args[2]
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		if checkError := checkInstanceType(cmd, kind, clusterID, instanceType); checkError != nil {
			return checkError
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, upgradeError := nodeGroupCallsFor(kind).upgrade(requestContext, clusterID, groupName, instanceType, drainOptionsFromFlags(cmd), wait)
		if upgradeError != nil {
			return asyncWriteError("upgrading node group", wait, upgradeError)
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

var clusterNodeGroupDeleteCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "delete <cluster_id|name> <group_name>",
	Short: "Delete a node group and all its nodes",
	Long: `Delete a node group and every node in it.

` + guardedDrainHelp + `

Examples:
  ankra cluster node-group delete <cluster_id> gpu-workers
  ankra cluster node-group delete <cluster_id> gpu-workers --force-drain --yes`,
	Args: nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		yes, _ := cmd.Flags().GetBool("yes")
		drainOptions := drainOptionsFromFlags(cmd)
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}

		consequence := "This deletes all its nodes!"
		if drainOptions.ForceDrain {
			consequence = "This deletes all its nodes, without honouring their PodDisruptionBudgets!"
		}
		if err := confirmPrompt(
			cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete node group %q from cluster %s? %s [y/N]: ", groupName, clusterTarget(args[0], clusterID), consequence),
			yes,
		); err != nil {
			return err
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		result, submitted, deleteError := nodeGroupCallsFor(kind).deleteGroup(requestContext, clusterID, groupName, drainOptions, wait)
		if deleteError != nil {
			return asyncWriteError("deleting node group", wait, deleteError)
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

var clusterNodeGroupAutoscalingCmd = &cobra.Command{
	Use:   "autoscaling",
	Short: "Manage node-group autoscaling",
	Long: `Read or write the Cluster Autoscaler settings of a node group.

When autoscaling is enabled, the Ankra-managed Cluster Autoscaler keeps the
group's node count within [min, max] based on pod demand. Manual scaling
stays allowed inside the same bounds; 'node-group scale' to a count outside
them is refused with exit 8 and names the bound to change.`,
}

var clusterNodeGroupAutoscalingGetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "get <cluster_id|name> <group_name>",
	Short: "Show autoscaling settings for a node group",
	Args:  nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}

		autoscalingGet := nodeGroupCallsFor(kind).autoscalingGet
		if autoscalingGet == nil {
			return unsupportedAutoscalingKindError(args[0], kind)
		}

		result, getError := autoscalingGet(clusterID, groupName)
		if getError != nil {
			return fmt.Errorf("fetching node group autoscaling: %w", getError)
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			return nil
		}
		state := "disabled"
		if result.Enabled {
			state = "enabled"
		}
		fmt.Printf("Node group '%s' autoscaling: %s\n", result.GroupName, state)
		fmt.Printf("  Min: %d\n", result.MinCount)
		fmt.Printf("  Max: %d\n", result.MaxCount)
		printNodeGroupScaleDownHold(result.ScaleDownHold)
		return nil
	},
})

// printNodeGroupScaleDownHold prints the hold the platform keeps on a group
// whose provider has just refused it a node: the autoscaler removes none of
// the group's running nodes until it ends. It prints nothing for a group
// that is not held.
func printNodeGroupScaleDownHold(hold *client.NodeGroupScaleDownHold) {
	if hold == nil {
		return
	}
	fmt.Printf("  Scale-down: held until %s\n", hold.Until.UTC().Format("2006-01-02 15:04 UTC"))
	fmt.Printf("    Provider refused a node at %s: %s\n", hold.RefusedAt.UTC().Format("2006-01-02 15:04 UTC"), hold.Reason)
	fmt.Println("    The autoscaler keeps the group's running nodes until a node is created again or the hold ends.")
}

var clusterNodeGroupAutoscalingSetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "set <cluster_id|name> <group_name>",
	Short: "Enable or disable autoscaling for a node group",
	Long: `Enable autoscaling with --enabled --min <n> --max <n>, or disable it with
--enabled=false.

A --min or --max you leave out is read from the group first. The platform
saves both bounds on every write, so this is what keeps --enabled=false on
its own, or a change to one bound, from resetting the other:

- A disable keeps the bounds exactly as the group reads, so --enabled=false
  on its own changes nothing but the switch. Given only --min on a group
  with no bounds recorded, it sends max 5 rather than the 100 the group
  reads as, so a later --enabled never keeps a max of 100 nobody typed.
- An enable keeps the bound recorded for the group, or takes min 1 and
  max 5 when the group has none recorded. A disabled group that recorded
  exactly min 1 and max 100 reads the same as one with none, and gets the
  same.

An enable without --max changes nothing and exits 8 when the group has more
nodes than the max it would keep or take, since enabling would scale it
down; it names the --max that keeps the group's size. The command also
changes nothing when the group's current bounds or node count cannot be
read. On a stopped cluster the platform does not answer the bounds read, so
pass both --min and --max there.

--min 0 (scale-to-zero) is accepted where the platform can size a node from
the group's instance type and the cluster's ankra-agent serves the node
template; the platform names what is missing otherwise. Enabling requires
the cluster's ankra-agent to be recent enough to serve the autoscaler, and
installs the Cluster Autoscaler on first enable.

Enabling with bounds the group is outside moves it inside them: a --max
below the group's node count scales it down to --max, removing nodes that
never joined first, then cordoned nodes, then the least busy ones, each
cordoned and drained once the pipeline steps running on it finish (up to 15
minutes per node), one node at a time; a --min above the node count scales
it up to --min. The command says what will happen and names the operation
doing it; --wait waits for that operation to finish.

To choose the nodes that scale-down removes, name them with --remove-nodes,
exactly as many as it removes (the group's node count minus --max). This is
also how to take chosen nodes out of a group whose min would refuse
'node-group remove-node': lower --min and --max and name the nodes in one
write.

Examples:
  ankra cluster node-group autoscaling set ankra-ci ci-large --enabled --min 1 --max 3
  ankra cluster node-group autoscaling set ankra-ci ci-large --enabled --min 1 --max 3 --wait --timeout 1h
  ankra cluster node-group autoscaling set ankra-ci ci-large --enabled --min 1 --max 2 --remove-nodes ci-large-3,ci-large-4`,
	Args: nodeGroupArgs(2, 1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName := args[1]
		enabled, _ := cmd.Flags().GetBool("enabled")
		removeNodes, removeNodesError := removeNodesFromFlags(cmd)
		if removeNodesError != nil {
			return removeNodesError
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}

		calls := nodeGroupCallsFor(kind)
		autoscalingSet := calls.autoscalingSet
		if autoscalingSet == nil || calls.autoscalingGet == nil {
			return unsupportedAutoscalingKindError(args[0], kind)
		}

		requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
		if err != nil {
			return err
		}
		defer cancelRequestContext()

		bounds, boundsError := resolveAutoscalingBounds(cmd, calls, clusterID, groupName, enabled)
		if boundsError != nil {
			return boundsError
		}
		for _, note := range bounds.notes {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), note)
		}
		req := bounds.request(enabled)
		req.RemoveNodes = removeNodes

		result, submitted, setError := autoscalingSet(requestContext, clusterID, groupName, req, wait)
		if setError != nil {
			return asyncWriteError("updating node group autoscaling", wait, setError)
		}
		if submitted && result == nil {
			if handled, err := renderStructured(cmd, newNodeGroupSubmittedResult("Node group autoscaling update", clusterID, waitUntilOperationEnds)); err != nil {
				return err
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group autoscaling update", clusterID, waitUntilOperationEnds)
			return nil
		}
		if handled, err := renderStructured(cmd, result); err != nil {
			return err
		} else if handled {
			if wait && result.OperationID != nil {
				if _, waitError := waitForNodeGroupOperation(requestContext, *result.OperationID); waitError != nil {
					return asyncWriteError("waiting for the node group autoscaling operation", wait, waitError)
				}
			}
			return nil
		}
		printNodeGroupAutoscalingResult(result, submitted)
		if wait && result.OperationID != nil {
			fmt.Printf("Waiting for operation %s to finish...\n", *result.OperationID)
			operation, waitError := waitForNodeGroupOperation(requestContext, *result.OperationID)
			if waitError != nil {
				return asyncWriteError("waiting for the node group autoscaling operation", wait, waitError)
			}
			fmt.Printf("Operation %s finished: %s.\n", operation.ID, operation.Status)
		}
		return nil
	},
})

// printNodeGroupAutoscalingResult prints an autoscaling write's outcome: the
// bounds, what happens to the group's node count, and the operation doing it.
// submitted is a write the platform accepted without waiting, whose answer
// carried only what it does.
func printNodeGroupAutoscalingResult(result *client.NodeGroupAutoscalingResult, submitted bool) {
	if !submitted {
		if result.Enabled {
			fmt.Printf("Node group '%s' autoscaling enabled (min %d, max %d).\n",
				result.GroupName, result.MinCount, result.MaxCount)
		} else {
			fmt.Printf("Node group '%s' autoscaling disabled.\n", result.GroupName)
		}
	}
	if result.Message != "" {
		fmt.Println(result.Message)
	}
	if result.OperationID != nil {
		fmt.Printf("Operation: %s (follow it with 'ankra cluster operations list %s')\n", *result.OperationID, *result.OperationID)
	}
}

var clusterNodeGroupLabelsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "labels <cluster_id|name> <group_name>",
	Short: "Set labels on all nodes in a node group",
	Long:  "Replace the labels on every node in the group. Pass --labels as a comma-separated list of key=value pairs, or --clear to remove all labels. The cloud provider is detected automatically from the cluster.",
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

		labels, parseError := parseLabelsFlag(labelsFlag)
		if parseError != nil {
			return fmt.Errorf("invalid --labels: %w", parseError)
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, updateError := nodeGroupCallsFor(kind).labels(requestContext, clusterID, groupName, labels, wait)
		if updateError != nil {
			return asyncWriteError("updating node group labels", wait, updateError)
		}
		if submitted {
			if handled, renderError := renderStructured(cmd, newNodeGroupSubmittedResult("Node group labels update", clusterID, waitUntilRecorded)); renderError != nil {
				return renderError
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group labels update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		fmt.Printf("Node group '%s' labels updated. %d node(s) affected.\n", result.GroupName, result.Updated)
		return nil
	},
})

var clusterNodeGroupTaintsCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "taints <cluster_id|name> <group_name>",
	Short: "Set taints on all nodes in a node group",
	Long:  "Replace the taints on every node in the group. Pass --taints as a comma-separated list of key=value:Effect (value optional, effect defaults to NoSchedule), or --clear to remove all taints. The cloud provider is detected automatically from the cluster.",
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

		taints, parseError := parseTaintsFlag(taintsFlag)
		if parseError != nil {
			return fmt.Errorf("invalid --taints: %w", parseError)
		}
		kind, kindError := resolveNodeGroupClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, updateError := nodeGroupCallsFor(kind).taints(requestContext, clusterID, groupName, taints, wait)
		if updateError != nil {
			return asyncWriteError("updating node group taints", wait, updateError)
		}
		if submitted {
			if handled, renderError := renderStructured(cmd, newNodeGroupSubmittedResult("Node group taints update", clusterID, waitUntilRecorded)); renderError != nil {
				return renderError
			} else if handled {
				return nil
			}
			printNodeGroupWriteSubmitted("Node group taints update", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		fmt.Printf("Node group '%s' taints updated. %d node(s) affected.\n", result.GroupName, result.Updated)
		return nil
	},
})

func init() {
	clusterNodeGroupAddCmd.Flags().String("name", "", "Node group name (required)")
	clusterNodeGroupAddCmd.Flags().String("instance-type", "", "Server type / flavor / plan for nodes (required); on HPE Morpheus the service plan ID, an integer. "+
		"Checked against the cluster's catalog on AWS, Ankra Cloud and UpCloud clusters; --help names each provider's listing")
	clusterNodeGroupAddCmd.Flags().Int("count", 1, "Number of nodes; left out with --autoscaling, the group starts at --min when that is above 1")
	clusterNodeGroupAddCmd.Flags().Bool("autoscaling", false, "Turn the Cluster Autoscaler on for the group in the request that adds it, "+
		"within --min and --max, so the group never runs without its bounds (not on Proxmox VE or HPE Morpheus clusters)")
	clusterNodeGroupAddCmd.Flags().Int("min", autoscalingDefaultMinCount, "Minimum node count while autoscaling, with --autoscaling "+
		"(0 allows scale-to-zero where the platform can size a node from the group's instance type)")
	clusterNodeGroupAddCmd.Flags().Int("max", autoscalingDefaultMaxCount, fmt.Sprintf("Maximum node count while autoscaling, with --autoscaling (at most %d)", maxAutoscalingNodeCount))
	clusterNodeGroupAddCmd.Flags().String("availability-zone", "", "Pin every node of the group to one availability zone: on OVH 3-AZ regions (e.g. eu-west-par-b, see 'ankra cluster ovh regions --with-zones') and on AWS, where it must be a zone of the cluster's node subnets (e.g. eu-north-1b). Pin the group when it runs zonal storage: an OVH volume or an EBS volume cannot attach from another zone. Omitted on a zone-spread cluster, each node takes the zone with the fewest instances cluster-wide, so a one-node group lands wherever the cluster is thinnest, not where its name suggests; on a cluster with no zone pool the provider chooses")
	clusterNodeGroupAddCmd.Flags().String("zone", "", "Pin every node of the group to one zone or location. On an UpCloud multi-zone cluster: a zone of the cluster's pool (e.g. se-sto1); pin the group when it runs zonal storage, since an UpCloud volume cannot attach from another zone. Omitted spreads the group across the pool; refused on a single-zone cluster. On a Hetzner cluster: a location in the network zone of the cluster's private network (fsn1, nbg1 or hel1 for eu-central), so the group runs on hardware in another location. Each node gets a public IPv4 of its own, closed inbound, so the group keeps its way out when the cluster's location loses its own; the load balancer stays in the cluster's location, and a volume attaches only in the location it was created in. Omitted places the group in the cluster's location")
	clusterNodeGroupAddCmd.Flags().String("user-data-file", "", "Path to a cloud-init user-data file for the group (OVH clusters only). Applied verbatim at first boot by every instance the group ever creates, replacements included; Ankra sends no cloud-init of its own, so the document is not merged with anything. Max 65535 bytes. Use for provision-time disk layouts, e.g. carving a partition for LUKS before growpart runs")
	clusterNodeGroupAddCmd.Flags().String("labels", "",
		"Comma-separated key=value labels every node of the group carries, from its first boot")
	clusterNodeGroupAddCmd.Flags().String("taints", "",
		"Comma-separated key=value:Effect taints every node of the group registers with (value optional, "+
			"effect defaults to NoSchedule); a tainted group runs only pods that tolerate them, such as "+
			"pipeline pods placed with 'ankra cluster agent ci set --node-group'")
	clusterNodeGroupAddCmd.Flags().Int("disk-gib", 0, "Root disk size in GiB of every server the group creates, scale-ups included (Ankra Cloud and AWS clusters). Ankra Cloud: default the plan's included disk, and a size below the plan's and the template's minimum is refused. AWS: 20-2000, default the cluster's root volume size")
	clusterNodeGroupAddCmd.Flags().String("disk-tier", "", "Storage tier of the root disk of every server the group creates, scale-ups included (Ankra Cloud clusters only): local-nvme (the node's own disks, the choice for CI nodes), standard, maxiops or hdd (the zone's Ankra Storage). Default: the zone's default tier")
	clusterNodeGroupAddCmd.Flags().String("disk-type", "", "EBS volume type of the root volume of every server the group creates, scale-ups included (AWS clusters only): gp3 or gp2. Default: gp3")
	clusterNodeGroupAddCmd.Flags().String("cpu-pool", "", "CPU pool of the cluster's zone every server the group creates is pinned to, scale-ups included (Ankra Cloud clusters only). Pick one with 'ankra cluster ankracloud cpu-pools --cluster <cluster>': a pool of x86-64 level 3 has AVX2, which images built with current Python, Rust or Go wheels may need (they crash with an illegal instruction, exit 132, on a lower level). Default: the Cloud places each server")
	_ = clusterNodeGroupAddCmd.MarkFlagRequired("name")
	_ = clusterNodeGroupAddCmd.MarkFlagRequired("instance-type")

	clusterNodeGroupAutoscalingSetCmd.Flags().Bool("enabled", true, "Enable (true) or disable (false) autoscaling")
	clusterNodeGroupAutoscalingSetCmd.Flags().Int("min", 0, "Minimum node count while autoscaling (0 allows scale-to-zero). Left out, the group keeps its current min, or 1 when an enable finds none recorded")
	clusterNodeGroupAutoscalingSetCmd.Flags().Int("max", 0, "Maximum node count while autoscaling (at most 100). Left out, the group keeps its current max, or 5 when it has none recorded and this is an enable or a disable given --min; an enable that would then scale the group down is refused (exit 8)")

	clusterNodeGroupLabelsCmd.Flags().String("labels", "", "Comma-separated key=value pairs to set on the group")
	clusterNodeGroupLabelsCmd.Flags().Bool("clear", false, "Remove all labels from the node group")
	clusterNodeGroupTaintsCmd.Flags().String("taints", "", "Comma-separated key=value:Effect taints to set on the group")
	clusterNodeGroupTaintsCmd.Flags().Bool("clear", false, "Remove all taints from the node group")

	registerNodeGroupWriteFlags(clusterNodeGroupAddCmd)
	registerNodeGroupWriteFlags(clusterNodeGroupScaleCmd)
	registerNodeGroupWriteFlags(clusterNodeGroupUpgradeCmd)
	registerSkipTypeCheckFlag(clusterNodeGroupAddCmd, clusterNodeGroupUpgradeCmd)
	registerNodeGroupWriteFlags(clusterNodeGroupDeleteCmd)
	registerAsyncWriteFlags(clusterNodeGroupRemoveNodeCmd)
	clusterNodeGroupRemoveNodeCmd.Flags().Lookup("wait").Usage = removeNodeWaitUsage
	registerAsyncWriteFlagsWithTimeout(clusterNodeGroupAutoscalingSetCmd, nodeGroupAutoscalingWaitTimeout)
	registerNodeGroupWriteFlags(clusterNodeGroupLabelsCmd)
	registerNodeGroupWriteFlags(clusterNodeGroupTaintsCmd)

	clusterNodeGroupDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	clusterNodeGroupRemoveNodeCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	registerForceDrainFlag(clusterNodeGroupScaleCmd, forceDrainScaleUsage)
	registerForceDrainFlag(clusterNodeGroupUpgradeCmd, forceDrainResizeUsage)
	registerForceDrainFlag(clusterNodeGroupDeleteCmd, forceDrainDeleteUsage)
	registerForceDrainFlag(clusterNodeGroupRemoveNodeCmd, forceDrainRemoveNodeUsage)
	registerRemoveNodesFlag(clusterNodeGroupScaleCmd, removeNodesScaleUsage)
	registerRemoveNodesFlag(clusterNodeGroupAutoscalingSetCmd, removeNodesAutoscalingUsage)

	registerStructuredOutputFlags(
		clusterNodeGroupListCmd,
		clusterNodeGroupAddCmd,
		clusterNodeGroupScaleCmd,
		clusterNodeGroupUpgradeCmd,
		clusterNodeGroupDeleteCmd,
		clusterNodeGroupRemoveNodeCmd,
		clusterNodeGroupAutoscalingGetCmd,
		clusterNodeGroupAutoscalingSetCmd,
		clusterNodeGroupLabelsCmd,
		clusterNodeGroupTaintsCmd,
	)

	clusterNodeGroupAutoscalingCmd.AddCommand(clusterNodeGroupAutoscalingGetCmd)
	clusterNodeGroupAutoscalingCmd.AddCommand(clusterNodeGroupAutoscalingSetCmd)

	clusterNodeGroupCmd.AddCommand(clusterNodeGroupListCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupAddCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupScaleCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupUpgradeCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupDeleteCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupRemoveNodeCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupAutoscalingCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupLabelsCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupTaintsCmd)

	clusterCmd.AddCommand(clusterNodeGroupCmd)
}
