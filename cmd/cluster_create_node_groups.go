package cmd

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// Node groups at create: one --node-group syntax for every self-managed
// create whose request takes node_groups (Hetzner, OVHcloud, UpCloud,
// DigitalOcean, Scaleway, AWS, Ankra Cloud, Proxmox VE and HPE Morpheus).
//
//	--node-group name=general,instance-type=cx33,count=3
//	--node-group name=gpu,instance-type=ccx33,label=gpu=true,taint=gpu=true:NoSchedule,min=1,max=4
//
// A spec is comma-separated key=value pairs. label and taint repeat, one
// label or taint each, spelled as 'node-group add' spells one entry of its
// --labels and --taints. Everything the platform would refuse about a group
// (an unknown key, a missing name or size, a name that is not a DNS label, a
// count outside the provider's bounds, two groups of one name) is refused
// here with exit 2 before any request is sent, as is a create that would
// carry both node groups and the default worker pool's flags: naming a node
// group replaces that pool, so its flags would be ignored without a word.

// The keys a --node-group spec takes. nodeGroupKeyPlanID replaces
// nodeGroupKeyInstanceType on HPE Morpheus, which sizes a node by a service
// plan id; the placement and disk keys are accepted only by the providers
// that honour them at create.
const (
	nodeGroupKeyName             = "name"
	nodeGroupKeyInstanceType     = "instance-type"
	nodeGroupKeyPlanID           = "plan-id"
	nodeGroupKeyCount            = "count"
	nodeGroupKeyLabel            = "label"
	nodeGroupKeyTaint            = "taint"
	nodeGroupKeyMin              = "min"
	nodeGroupKeyMax              = "max"
	nodeGroupKeyAvailabilityZone = "availability-zone"
	nodeGroupKeyZone             = "zone"
	nodeGroupKeyUserDataFile     = "user-data-file"
	nodeGroupKeyDiskGib          = "disk-gib"
	nodeGroupKeyDiskTier         = "disk-tier"
)

// The platform's node-group limits at create. A group name becomes part of
// every server hostname and a node label, so it is one DNS label. Hetzner,
// Proxmox VE and HPE Morpheus bound a group to 1-50 nodes; the other
// providers to 0-100. Every provider caps the node groups at 100 workers in
// all, and an autoscaling group starts at a floor of at least 1: scale-to-zero
// needs a node template taken from a running node, so it is set once the
// cluster runs.
const (
	maxCreateNodeGroupNameLength  = 63
	maxCreateNodeGroupTotal       = 100
	maxAutoscalingNodeCount       = 100
	minCreateAutoscalingNodeCount = 1
	defaultCreateWorkerCount      = 1
)

var createNodeGroupNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// validTaintEffects are the effects the platform accepts on a node taint.
var validTaintEffects = []string{"NoSchedule", "PreferNoSchedule", "NoExecute"}

// createNodeGroupRules is what one provider's create takes in a --node-group.
type createNodeGroupRules struct {
	// provider names the provider in messages ("Hetzner", "Proxmox VE").
	provider string
	// sizeKey is the key naming a node's size: instance-type, or plan-id on
	// HPE Morpheus.
	sizeKey string
	// sizeHint says where to find a size, for the flag's help.
	sizeHint string
	// minCount and maxCount bound one group's count.
	minCount, maxCount int
	// autoscaling is whether the provider's groups can autoscale.
	autoscaling bool
	// extraKeys are the provider-specific keys it honours at create.
	extraKeys []string
	// workerFlags size the default worker pool --node-group replaces.
	workerFlags []string
}

// The rules of each provider's create.
var (
	hetznerNodeGroupRules = createNodeGroupRules{provider: "Hetzner", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a server type, see 'ankra cluster hetzner server-types'", minCount: 1, maxCount: 50, autoscaling: true,
		workerFlags: []string{"worker-count", "worker-server-type"}}
	ovhNodeGroupRules = createNodeGroupRules{provider: "OVHcloud", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a flavor name", minCount: 0, maxCount: 100, autoscaling: true,
		extraKeys:   []string{nodeGroupKeyAvailabilityZone, nodeGroupKeyUserDataFile},
		workerFlags: []string{"worker-count", "worker-flavor-id"}}
	upcloudNodeGroupRules = createNodeGroupRules{provider: "UpCloud", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a plan", minCount: 0, maxCount: 100, autoscaling: true,
		extraKeys:   []string{nodeGroupKeyZone},
		workerFlags: []string{"worker-count", "worker-plan"}}
	digitaloceanNodeGroupRules = createNodeGroupRules{provider: "DigitalOcean", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a droplet size", minCount: 0, maxCount: 100, autoscaling: true,
		workerFlags: []string{"worker-count", "worker-size"}}
	scalewayNodeGroupRules = createNodeGroupRules{provider: "Scaleway", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a commercial type, see 'ankra cluster scaleway instance-types'", minCount: 0, maxCount: 100, autoscaling: true,
		workerFlags: []string{"worker-count", "worker-type"}}
	awsNodeGroupRules = createNodeGroupRules{provider: "AWS", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "an EC2 instance type, see 'ankra cluster aws instance-types'", minCount: 0, maxCount: 100, autoscaling: true,
		extraKeys:   []string{nodeGroupKeyAvailabilityZone},
		workerFlags: []string{"worker-count", "worker-type"}}
	ankraCloudNodeGroupRules = createNodeGroupRules{provider: "Ankra Cloud", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "a server plan, see 'ankra cluster ankracloud plans'", minCount: 0, maxCount: 100, autoscaling: true,
		extraKeys:   []string{nodeGroupKeyDiskGib, nodeGroupKeyDiskTier},
		workerFlags: []string{"worker-count", "worker-plan", "worker-disk-gib", "worker-disk-tier"}}
	proxmoxNodeGroupRules = createNodeGroupRules{provider: "Proxmox VE", sizeKey: nodeGroupKeyInstanceType,
		sizeHint: "an instance-size preset such as px-medium", minCount: 1, maxCount: 50,
		workerFlags: []string{"worker-count", "worker-instance-type"}}
	// HPE Morpheus still requires --worker-plan-id beside node groups, so it
	// is not one of the flags refused beside them.
	morpheusNodeGroupRules = createNodeGroupRules{provider: "HPE Morpheus", sizeKey: nodeGroupKeyPlanID,
		sizeHint: "a service plan id, see 'ankra cluster morpheus plans'", minCount: 1, maxCount: 50,
		workerFlags: []string{"worker-count"}}
)

// keys lists every key the provider's spec accepts, in the order the help
// names them.
func (rules createNodeGroupRules) keys() []string {
	keys := []string{nodeGroupKeyName, rules.sizeKey, nodeGroupKeyCount, nodeGroupKeyLabel, nodeGroupKeyTaint}
	if rules.autoscaling {
		keys = append(keys, nodeGroupKeyMin, nodeGroupKeyMax)
	}
	return append(keys, rules.extraKeys...)
}

// usage words the --node-group help for the provider.
func (rules createNodeGroupRules) usage() string {
	var usage strings.Builder
	fmt.Fprintf(&usage, "Create the cluster with a node group, repeatable: name=<name>,%s=<%s>[,count=<n>]"+
		"[,label=<key>=<value>]...[,taint=<key>[=<value>][:<Effect>]]...", rules.sizeKey, rules.sizeKey)
	if rules.autoscaling {
		usage.WriteString("[,min=<n>,max=<n>]")
	}
	for _, key := range rules.extraKeys {
		fmt.Fprintf(&usage, "[,%s=<%s>]", key, nodeGroupKeyPlaceholders[key])
	}
	fmt.Fprintf(&usage, ". The %s is %s; count is %d to %d (default 1", rules.sizeKey, rules.sizeHint, rules.minCount, rules.maxCount)
	if rules.autoscaling {
		usage.WriteString(", or min when the group autoscales")
	}
	usage.WriteString("). label and taint repeat, one label or taint each, spelled as in 'ankra cluster node-group add'; " +
		"a taint's effect defaults to NoSchedule.")
	if rules.autoscaling {
		usage.WriteString(" min and max turn the Cluster Autoscaler on for the group from the start: min at least 1, max at most 100.")
	} else {
		fmt.Fprintf(&usage, " %s node groups cannot autoscale.", rules.provider)
	}
	for _, key := range rules.extraKeys {
		usage.WriteString(" " + nodeGroupKeyUsages[key])
	}
	fmt.Fprintf(&usage, " Node groups replace the default worker pool, so %s do not apply beside them",
		joinFlagNames(rules.workerFlags))
	return usage.String()
}

// nodeGroupKeyPlaceholders and nodeGroupKeyUsages word the provider-specific
// keys in the --node-group help.
var (
	nodeGroupKeyPlaceholders = map[string]string{
		nodeGroupKeyAvailabilityZone: "zone",
		nodeGroupKeyZone:             "zone",
		nodeGroupKeyUserDataFile:     "path",
		nodeGroupKeyDiskGib:          "GiB",
		nodeGroupKeyDiskTier:         "tier",
	}
	nodeGroupKeyUsages = map[string]string{
		nodeGroupKeyAvailabilityZone: "availability-zone pins every node of the group to one zone of the region.",
		nodeGroupKeyZone:             "zone pins every node of the group to one zone of the cluster's --zones pool.",
		nodeGroupKeyUserDataFile:     "user-data-file is a cloud-init document every instance of the group boots with, verbatim (at most 65535 bytes).",
		nodeGroupKeyDiskGib:          fmt.Sprintf("disk-gib is the root disk size of every server of the group, 1 to %d GiB.", maxAnkraCloudDiskGibibytes),
		nodeGroupKeyDiskTier:         "disk-tier is its root disk's storage tier: " + strings.Join(ankraCloudStorageTiers, ", ") + ".",
	}
)

// joinFlagNames renders flag names as "--a, --b and --c".
func joinFlagNames(names []string) string {
	flags := make([]string, 0, len(names))
	for _, name := range names {
		flags = append(flags, "--"+name)
	}
	if len(flags) <= 1 {
		return strings.Join(flags, "")
	}
	return strings.Join(flags[:len(flags)-1], ", ") + " and " + flags[len(flags)-1]
}

// registerCreateNodeGroupFlag adds the repeatable --node-group flag to a
// provider's create (and its preflight twin, which builds the same request).
func registerCreateNodeGroupFlag(rules createNodeGroupRules, commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().StringArray("node-group", nil, rules.usage())
	}
}

// createNodeGroup is one --node-group, parsed and checked.
type createNodeGroup struct {
	name             string
	instanceType     string
	planID           int64
	count            int
	labels           map[string]string
	taints           []client.NodeTaint
	autoscaling      *client.NodeGroupAutoscalingRequest
	availabilityZone string
	zone             string
	userData         string
	diskGibibytes    int
	diskTier         string
}

// createNodeGroupsFromFlags parses every --node-group of the command by the
// provider's rules and checks them together: no two of one name, no more
// workers in all than a cluster is created with, and no sandbox runtime on a
// k3s cluster. distribution is the create's (empty is the kubeadm default).
// Nil when no --node-group was given.
func createNodeGroupsFromFlags(cmd *cobra.Command, rules createNodeGroupRules, distribution string) ([]createNodeGroup, error) {
	specs, _ := cmd.Flags().GetStringArray("node-group")
	if len(specs) == 0 {
		return nil, nil
	}
	groups := make([]createNodeGroup, 0, len(specs))
	seen := map[string]bool{}
	total := 0
	for _, spec := range specs {
		group, parseError := parseCreateNodeGroup(spec, rules)
		if parseError != nil {
			return nil, parseError
		}
		if seen[group.name] {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"two --node-group flags name the group %q: every node group needs a name of its own", group.name))
		}
		seen[group.name] = true
		if isK3sDistribution(distribution) && group.labels[sandboxRuntimeLabelKey] != "" {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"node group %q asks for the gVisor sandbox runtime (label %s), which is set up on kubeadm clusters only",
				group.name, sandboxRuntimeLabelKey))
		}
		total += group.count
		groups = append(groups, group)
	}
	if total > maxCreateNodeGroupTotal {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"the node groups add up to %d nodes; a cluster is created with at most %d workers", total, maxCreateNodeGroupTotal))
	}
	return groups, nil
}

// isK3sDistribution reports whether a create's distribution is k3s. Empty is
// the platform's default, kubeadm.
func isK3sDistribution(distribution string) bool {
	return strings.EqualFold(strings.TrimSpace(distribution), "k3s")
}

// parseCreateNodeGroup parses one --node-group spec by the provider's rules.
func parseCreateNodeGroup(spec string, rules createNodeGroupRules) (createNodeGroup, error) {
	refuse := func(format string, arguments ...any) (createNodeGroup, error) {
		return createNodeGroup{}, withExitCode(exitUsage,
			fmt.Errorf("invalid --node-group %q: %s", spec, fmt.Sprintf(format, arguments...)))
	}
	accepted := rules.keys()
	values := map[string]string{}
	group := createNodeGroup{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, value, hasValue := strings.Cut(pair, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !slices.Contains(accepted, key) {
			if !rules.autoscaling && (key == nodeGroupKeyMin || key == nodeGroupKeyMax) {
				return refuse("%s node groups cannot autoscale: the Cluster Autoscaler cannot add or remove their workers, "+
					"so size the group with count", rules.provider)
			}
			return refuse("unknown key %q; a %s node group takes %s", key, rules.provider, strings.Join(accepted, ", "))
		}
		if !hasValue || value == "" {
			return refuse("%s has no value: write %s=<value>", key, key)
		}
		switch key {
		case nodeGroupKeyLabel:
			labels, labelError := parseLabelsFlag(value)
			if labelError != nil {
				return refuse("%v", labelError)
			}
			if group.labels == nil {
				group.labels = map[string]string{}
			}
			for labelKey, labelValue := range labels {
				if _, repeated := group.labels[labelKey]; repeated {
					return refuse("the label %q is given twice", labelKey)
				}
				group.labels[labelKey] = labelValue
			}
			continue
		case nodeGroupKeyTaint:
			taints, taintError := parseTaintsFlag(value)
			if taintError != nil {
				return refuse("%v", taintError)
			}
			for _, taint := range taints {
				if !slices.Contains(validTaintEffects, taint.Effect) {
					return refuse("taint %q has the effect %q: want %s", value, taint.Effect, strings.Join(validTaintEffects, ", "))
				}
			}
			group.taints = append(group.taints, taints...)
			continue
		}
		if _, repeated := values[key]; repeated {
			return refuse("%s is given twice", key)
		}
		values[key] = value
	}

	group.name = values[nodeGroupKeyName]
	if group.name == "" {
		return refuse("it needs a name: write name=<name>")
	}
	if len(group.name) > maxCreateNodeGroupNameLength || !createNodeGroupNamePattern.MatchString(group.name) {
		return refuse("the name %q must be 1 to %d lowercase letters, digits and hyphens, starting and ending with a letter or digit",
			group.name, maxCreateNodeGroupNameLength)
	}
	size := values[rules.sizeKey]
	if size == "" {
		return refuse("it needs a node size: write %s=<%s>", rules.sizeKey, rules.sizeKey)
	}
	if rules.sizeKey == nodeGroupKeyPlanID {
		planID, planError := strconv.ParseInt(size, 10, 64)
		if planError != nil || planID < 1 {
			return refuse("plan-id %q is not a service plan id (a whole number of 1 or more)", size)
		}
		group.planID = planID
	} else {
		group.instanceType = size
	}

	autoscaling, autoscalingError := parseCreateNodeGroupAutoscaling(values)
	if autoscalingError != nil {
		return refuse("%v", autoscalingError)
	}
	group.autoscaling = autoscaling
	group.count = defaultCreateWorkerCount
	if autoscaling != nil {
		group.count = autoscaling.MinCount
	}
	if rawCount, hasCount := values[nodeGroupKeyCount]; hasCount {
		count, countError := strconv.Atoi(rawCount)
		if countError != nil {
			return refuse("count %q is not a whole number", rawCount)
		}
		group.count = count
	}
	if group.count < rules.minCount || group.count > rules.maxCount {
		return refuse("count %d is outside %d to %d, the nodes a %s node group is created with",
			group.count, rules.minCount, rules.maxCount, rules.provider)
	}
	if autoscaling != nil && (group.count < autoscaling.MinCount || group.count > autoscaling.MaxCount) {
		return refuse("count %d is outside the autoscaling bounds min %d and max %d", group.count, autoscaling.MinCount, autoscaling.MaxCount)
	}

	group.availabilityZone = values[nodeGroupKeyAvailabilityZone]
	group.zone = values[nodeGroupKeyZone]
	if path := values[nodeGroupKeyUserDataFile]; path != "" {
		userData, readError := readNodeGroupUserDataFile(path)
		if readError != nil {
			return refuse("%v", readError)
		}
		group.userData = userData
	}
	if rawDisk, hasDisk := values[nodeGroupKeyDiskGib]; hasDisk {
		disk, diskError := strconv.Atoi(rawDisk)
		if diskError != nil || disk < 1 || disk > maxAnkraCloudDiskGibibytes {
			return refuse("disk-gib %q must be a whole number of GiB from 1 to %d", rawDisk, maxAnkraCloudDiskGibibytes)
		}
		group.diskGibibytes = disk
	}
	if rawTier, hasTier := values[nodeGroupKeyDiskTier]; hasTier {
		tier := strings.ToLower(rawTier)
		if !slices.Contains(ankraCloudStorageTiers, tier) {
			return refuse("disk-tier %q must be one of %s", rawTier, strings.Join(ankraCloudStorageTiers, ", "))
		}
		group.diskTier = tier
	}
	return group, nil
}

// parseCreateNodeGroupAutoscaling reads a spec's min and max: both or
// neither. A group is created at a floor of at least one node and at most the
// platform's 100.
func parseCreateNodeGroupAutoscaling(values map[string]string) (*client.NodeGroupAutoscalingRequest, error) {
	rawMin, hasMin := values[nodeGroupKeyMin]
	rawMax, hasMax := values[nodeGroupKeyMax]
	if !hasMin && !hasMax {
		return nil, nil
	}
	if !hasMin || !hasMax {
		return nil, errors.New("min and max go together: they are the bounds the Cluster Autoscaler keeps the group within")
	}
	minCount, minError := strconv.Atoi(rawMin)
	if minError != nil {
		return nil, fmt.Errorf("min %q is not a whole number", rawMin)
	}
	maxCount, maxError := strconv.Atoi(rawMax)
	if maxError != nil {
		return nil, fmt.Errorf("max %q is not a whole number", rawMax)
	}
	if minCount < minCreateAutoscalingNodeCount {
		return nil, fmt.Errorf("min %d: a node group is created with an autoscaling floor of at least %d. "+
			"Scale-to-zero is set once the cluster runs, with 'ankra cluster node-group autoscaling set --min 0'",
			minCount, minCreateAutoscalingNodeCount)
	}
	if maxCount < minCount {
		return nil, fmt.Errorf("max %d is below min %d", maxCount, minCount)
	}
	if maxCount > maxAutoscalingNodeCount {
		return nil, fmt.Errorf("max %d is above %d, the most nodes a group autoscales to", maxCount, maxAutoscalingNodeCount)
	}
	return &client.NodeGroupAutoscalingRequest{Enabled: true, MinCount: minCount, MaxCount: maxCount}, nil
}

// checkCreateWorkers applies the platform's worker and node-group rule to a
// create before it is sent. With node groups the groups are the workers, so a
// flag that sizes the default pool would be ignored: it is refused, except
// --worker-count 0, which says the same as the groups. Without them a kubeadm
// cluster needs at least one worker, because its control planes do not run
// workloads; a k3s cluster's control planes do, so it may have none.
// distribution is the create's (empty is the kubeadm default).
func checkCreateWorkers(cmd *cobra.Command, rules createNodeGroupRules, groups []createNodeGroup, distribution string) error {
	workerCount := defaultCreateWorkerCount
	if cmd.Flags().Changed("worker-count") {
		workerCount, _ = cmd.Flags().GetInt("worker-count")
	}
	if workerCount < 0 {
		return withExitCode(exitUsage, errors.New("--worker-count cannot be negative"))
	}
	if len(groups) > 0 {
		var offending []string
		for _, flagName := range rules.workerFlags {
			if !cmd.Flags().Changed(flagName) || (flagName == "worker-count" && workerCount == 0) {
				continue
			}
			offending = append(offending, flagName)
		}
		if len(offending) > 0 {
			return withExitCode(exitUsage, fmt.Errorf(
				"%s size the default worker pool, which --node-group replaces: add those workers as a --node-group instead",
				joinFlagNames(offending)))
		}
		return nil
	}
	if workerCount == 0 && !isK3sDistribution(distribution) {
		return withExitCode(exitUsage, errors.New(
			"--worker-count 0 leaves a kubeadm cluster no node to run workloads on, since its control planes do not run them: "+
				"pass --worker-count 1 or more, add a --node-group, or use --distribution k3s, whose control planes run workloads"))
	}
	return nil
}

// addNodeGroupRequests renders node groups as the node_groups of an OVHcloud,
// UpCloud, DigitalOcean, Scaleway, AWS or Ankra Cloud create.
func addNodeGroupRequests(groups []createNodeGroup) []client.AddNodeGroupRequest {
	if len(groups) == 0 {
		return nil
	}
	requests := make([]client.AddNodeGroupRequest, 0, len(groups))
	for _, group := range groups {
		requests = append(requests, client.AddNodeGroupRequest{
			Name: group.name, InstanceType: group.instanceType, Count: group.count,
			Labels: group.labels, Taints: group.taints, Autoscaling: group.autoscaling,
			AvailabilityZone: group.availabilityZone, Zone: group.zone, UserData: group.userData,
			DiskGibibytes: group.diskGibibytes, DiskTier: group.diskTier,
		})
	}
	return requests
}

// createNodeGroupRequests renders node groups as the node_groups of a
// Hetzner or Proxmox VE create.
func createNodeGroupRequests(groups []createNodeGroup) []client.CreateNodeGroupRequest {
	if len(groups) == 0 {
		return nil
	}
	requests := make([]client.CreateNodeGroupRequest, 0, len(groups))
	for _, group := range groups {
		requests = append(requests, client.CreateNodeGroupRequest{
			Name: group.name, InstanceType: group.instanceType, Count: group.count,
			Labels: group.labels, Taints: group.taints, Autoscaling: group.autoscaling,
		})
	}
	return requests
}

// morpheusNodeGroupRequests renders node groups as the node_groups of an HPE
// Morpheus create.
func morpheusNodeGroupRequests(groups []createNodeGroup) []client.CreateMorpheusNodeGroupRequest {
	if len(groups) == 0 {
		return nil
	}
	requests := make([]client.CreateMorpheusNodeGroupRequest, 0, len(groups))
	for _, group := range groups {
		requests = append(requests, client.CreateMorpheusNodeGroupRequest{
			Name: group.name, PlanID: group.planID, Count: group.count, Labels: group.labels, Taints: group.taints,
		})
	}
	return requests
}

// createSandboxFlags names the flags of one provider's --sandbox-nodes: the
// flag that sizes the sandbox nodes, and the default pool's size flag it
// falls back to.
type createSandboxFlags struct {
	sizeFlag       string
	workerSizeFlag string
}

// The node group --sandbox-nodes asks for, the group the workers become
// beside it, and the label that asks the platform for the gVisor runtime on
// every node of a group.
const (
	sandboxNodeGroupName   = "sandbox"
	sandboxWorkerGroup     = "workers"
	sandboxRuntimeLabelKey = "ankra.cloud/sandbox-runtime"
	sandboxRuntimeGVisor   = "gvisor"
)

// registerSandboxNodesFlags adds --sandbox-nodes and its size flag to a
// create and its preflight twin.
func registerSandboxNodesFlags(flags createSandboxFlags, sizeNoun string, commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().Int("sandbox-nodes", 0, "Nodes in a separate node group running the gVisor sandbox runtime, beside the workers (kubeadm only). "+
			"Ankra AI runs code on its own, to fix a build or regenerate a lockfile, only behind a sandbox, so set this on a cluster that will run CI: 1 is enough to start")
		command.Flags().String(flags.sizeFlag, "", fmt.Sprintf("%s of the sandbox nodes (default: --%s; required beside --node-group)",
			sizeNoun, flags.workerSizeFlag))
	}
}

// sandboxNodeGroups turns --sandbox-nodes into the node groups of a create.
// The sandbox nodes are a group of their own, labelled for the gVisor runtime
// the platform sets up on kubeadm clusters only. Naming any group replaces
// the default pool, so without --node-group the default pool's workers become
// a group of their own beside it (workerCount of workerSize); with
// --node-group the sandbox group joins the named ones. A cluster of only
// sandbox nodes is refused: Ankra AI's workspaces can run there, but image
// builds cannot. applied is false, and groups come back unchanged, when no
// sandbox node was asked for.
func sandboxNodeGroups(cmd *cobra.Command, flags createSandboxFlags, distribution string, workerCount int, workerSize string,
	groups []client.AddNodeGroupRequest) ([]client.AddNodeGroupRequest, bool, error) {
	sandboxNodes, _ := cmd.Flags().GetInt("sandbox-nodes")
	sandboxSize, _ := cmd.Flags().GetString(flags.sizeFlag)
	sandboxSize = strings.TrimSpace(sandboxSize)
	if sandboxNodes < 0 {
		return groups, false, withExitCode(exitUsage, errors.New("--sandbox-nodes cannot be negative"))
	}
	if sandboxNodes == 0 {
		if sandboxSize != "" {
			return groups, false, withExitCode(exitUsage, fmt.Errorf("--%s needs --sandbox-nodes", flags.sizeFlag))
		}
		return groups, false, nil
	}
	if isK3sDistribution(distribution) {
		return groups, false, withExitCode(exitUsage, errors.New(
			"--sandbox-nodes needs --distribution kubeadm: the gVisor sandbox runtime is set up on kubeadm clusters only"))
	}
	onlySandbox := withExitCode(exitUsage, errors.New("--sandbox-nodes needs workers beside it: image builds cannot run "+
		"under gVisor, so a cluster of only sandbox nodes could not build"))
	sandbox := client.AddNodeGroupRequest{Name: sandboxNodeGroupName, InstanceType: sandboxSize, Count: sandboxNodes,
		Labels: map[string]string{sandboxRuntimeLabelKey: sandboxRuntimeGVisor}}
	if len(groups) > 0 {
		workers := 0
		for _, group := range groups {
			if group.Name == sandboxNodeGroupName {
				return groups, false, withExitCode(exitUsage, fmt.Errorf(
					"a --node-group is named %q, the group --sandbox-nodes adds: give it another name", sandboxNodeGroupName))
			}
			workers += group.Count
		}
		if workers <= 0 {
			return groups, false, onlySandbox
		}
		if sandboxSize == "" {
			return groups, false, withExitCode(exitUsage, fmt.Errorf(
				"--sandbox-nodes beside --node-group needs --%s: there is no default pool for the sandbox nodes to take their size from",
				flags.sizeFlag))
		}
		return append(slices.Clone(groups), sandbox), true, nil
	}
	if workerCount <= 0 {
		return groups, false, onlySandbox
	}
	if workerSize == "" {
		return groups, false, withExitCode(exitUsage, fmt.Errorf("--sandbox-nodes needs --%s", flags.workerSizeFlag))
	}
	if sandbox.InstanceType == "" {
		sandbox.InstanceType = workerSize
	}
	return []client.AddNodeGroupRequest{
		{Name: sandboxWorkerGroup, InstanceType: workerSize, Count: workerCount},
		sandbox,
	}, true, nil
}
