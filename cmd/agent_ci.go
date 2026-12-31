package cmd

// `ankra cluster agent ci get|set` (ankra-vn0bd, item 5 of the agent CI
// settings contract): the CLI surface over GET/PUT
// /api/v1/org/clusters/{cluster_id}/agent/ci-settings, which size the
// cluster agent's own pipeline-step scheduler.
//
// Before these routes existed the agent's `ci_worker_count` chart value
// could only be raised with a hand-run `helm upgrade --set`, and the next
// platform-driven agent install or upgrade rendered the chart default (0)
// back over it - so a cluster stopped running pipeline steps for no reason
// anyone could see in Ankra. The setting now lives on the platform, every
// generated Helm command carries it, and this pair of verbs is how it is
// read and written.
//
// The cluster is resolved exactly like the sibling `cluster agent
// status|upgrade` verbs, through the shared --cluster override.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// defaultAgentCIWorkerCount is the worker count a bare `set` turns pipeline
// steps on with, on a cluster whose agent runs none (0 workers).
const defaultAgentCIWorkerCount = 50

// The sentences the platform's three apply states are reported with. They
// are frozen by the agent CI settings contract and shared by both verbs, so
// the state a `set` reports and the state a later `get` reports cannot drift
// into two vocabularies for the same thing.
const (
	agentCIAppliedSentence = "The agent is re-rendering its release with %d pipeline-step workers; " +
		"it advertises the capability on its next check-in."
	agentCIPendingUpgradeSentence = "The agent on this cluster predates chart values; " +
		"the setting is stored and takes effect with the next agent upgrade."
	agentCIAgentOfflineSentence = "The agent on this cluster is offline; " +
		"the setting is stored and applies when it reconnects and is upgraded."
	// agentCIAppliedLiveSentence is the applied state for a write the agent
	// takes live: the platform stored the count and did not re-render the
	// release, so saying "re-rendering" would tell an operator to expect an
	// agent restart - and cancelled long steps - that never happens.
	agentCIAppliedLiveSentence = "Applied live, no agent restart: the agent runs %d pipeline-step " +
		"workers from its next job pull."
)

// agentCIApplyStateSentence renders one apply state. An apply state this
// build does not know is a newer platform's, not a broken response, so it is
// reported as itself rather than swallowed. An applied write the platform
// marks applies_live reached the agent without a re-render; a platform that
// does not say keeps the re-render sentence, which is what it did.
func agentCIApplyStateSentence(settings *client.AgentCISettings) string {
	switch settings.ApplyState {
	case client.AgentCIApplyStateApplied:
		if settings.AppliesLive != nil && *settings.AppliesLive {
			return fmt.Sprintf(agentCIAppliedLiveSentence, settings.CIWorkerCount)
		}
		return fmt.Sprintf(agentCIAppliedSentence, settings.CIWorkerCount)
	case client.AgentCIApplyStatePendingUpgrade:
		return agentCIPendingUpgradeSentence
	case client.AgentCIApplyStateAgentOffline:
		return agentCIAgentOfflineSentence
	case "":
		return ""
	default:
		return fmt.Sprintf("The platform reports apply state %q, which this CLI version does not recognise; "+
			"the setting is stored.", settings.ApplyState)
	}
}

func newClusterAgentCICommand() *cobra.Command {
	ciCommand := &cobra.Command{
		Use:   "ci",
		Short: "Read and set the cluster agent's pipeline-step CI settings",
		Long: `The cluster agent runs Ankra Pipelines steps itself, and these settings
size that: how many steps it runs at once, and the storage class its step
workspaces are carved from.

The worker count is the agent's CI slots: each slot is one pipeline step the
agent watches at a time, not a node. The nodes those steps run on come from
the cluster's node group autoscaler ('ankra cluster node-group autoscaling
get'), so a cluster whose steps wait for a slot needs more workers, and one
whose step pods sit Pending needs more nodes.

Both are stored on the platform, so every install or upgrade command Ankra
generates for this cluster carries them - unlike a hand-run
'helm upgrade --set ci_worker_count=...', which the next agent upgrade
renders away again.

The placement says which nodes every pipeline pod runs on - step pods, their
cache and artifact helpers, and image builds - so CI can live on a dedicated,
tainted node group without editing any pipeline's runs_on.

The run reservation decides whether a run first reserves the room its later
steps need on its node, so another run's pods cannot take it between two
steps: off (the default), shadow (sized and recorded, nothing held) or on.

The image pre-pull decides whether the agent keeps the images the platform's
own steps run in - the checkout's git client, the scanners, the rootless
builder - pulled on every node pipeline steps can land on, so a node that
just joined pulls them as it joins rather than while a step waits: off (the
default) or on.

The step workspaces setting decides whether a pipeline that declares
workspace.mode: per_step gets a workspace for each step, so its steps can run
on different nodes, rather than one volume that keeps the whole run on one
node: off (the default), shadow (recorded, nothing changes) or on.

The node-local cache decides whether each CI node keeps a read-through cache
of pipeline cache archives that steps restore from before the vault: off (the
default) or on. In-place CPU resize decides whether a step's pod starts at a
low CPU request and is raised to its full request when the step's own work
starts: off (the default) or on.

Warm pods are the most step pods the agent keeps running ahead of time for
steps to claim, so a step skips creating its own pod: 0 (the default) keeps
none. Automatic sizing decides whether each step is sized from what its stage
measurably used: off (the default), shadow (recorded, nothing changes) or on.

The Ankra Workspace class is the storage class the cluster's Ankra Workspaces
cut their volume from, when they cannot share the one pipeline steps use. Left
empty, they inherit it.`,
	}
	ciCommand.AddCommand(newClusterAgentCIGetCommand(), newClusterAgentCISetCommand(),
		newClusterAgentCINodesCommand(), newClusterAgentCINodeCommand())
	return ciCommand
}

func newClusterAgentCIGetCommand() *cobra.Command {
	getCommand := &cobra.Command{
		Use:   "get",
		Short: "Show the cluster agent's pipeline-step CI settings",
		Long: `Show the stored worker count, storage class and placement, the agent version
that has to honour them, whether that agent currently advertises it can run
pipeline steps, and how the last write was applied. The placement block names
the node group, node selector, tolerations and mode, and how many Ready nodes
it admits right now. The run reservation, image pre-pull, step workspaces,
node-local cache and in-place CPU resize modes and the warm pods are shown with
whether the agent advertises each, and the automatic sizing mode on its own,
since Ankra does that when it dispatches a step; a platform that predates a
setting shows none of its lines. The Ankra Workspace class is
the storage class the cluster's Ankra Workspaces use, and says when they
inherit it; a platform that predates it shows no such line. Run workspaces
says where a new run's workspace is kept: the storage class set for
pipelines, the cluster's default StorageClass, or the disk of each run's
node on a cluster with no StorageClass that creates volumes.

In auto or shadow worker mode get also shows the worker ceiling and Ankra's
newest decision: the count chosen, the count allowed (in shadow the number
set), the room the CI nodes have in steps, the floor and ceiling, what limited
it, the warnings that backed it off, the reason, what would raise or lower
it, and when it last changed. -o json carries the same as ci_worker_mode,
ci_worker_ceiling and ci_auto_workers.

An agent that has not yet re-rendered its release reports pipeline steps as
not advertised even with a non-zero worker count stored: the capability is
what the agent reported on its last check-in, not what the settings ask for.

On a cluster that runs pipeline steps, get also lists the CI nodes the
platform quarantined because they did not start pipeline step pods (the
ankra.io/ci-quarantined label, for an organisation whose CI node quarantine is
on), with the reason and since when: steps are kept off them and retried on
other nodes, and the platform replaces such a node or returns it to rotation
once pods start there again.`,
		Example: `  ankra cluster agent ci get
  ankra cluster agent ci get --cluster edge-01 -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAgentCIGet(command)
		},
	}
	registerStructuredOutputFlags(getCommand)
	return getCommand
}

func runClusterAgentCIGet(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	settings, getError := apiClient.GetAgentCISettings(command.Context(), cluster.ID)
	if getError != nil {
		// Returned as it came: the platform owns this surface's refusals
		// (an RBAC 403 naming agents.manage, a 404 for a cluster outside
		// the organisation, a 422 naming the value it rejected) and
		// rewording them here would only put a second, staler vocabulary
		// in front of the user.
		return getError
	}
	if settings == nil {
		return fmt.Errorf("the platform returned no agent CI settings for cluster %q", cluster.Name)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, settings)
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Agent CI settings for cluster '%s':\n\n", cluster.Name)
	printAgentCISettings(out, settings, agentCIApplyStateSentence(settings))
	printAgentCIQuarantinedNodes(out, settings, cluster.ID)
	return nil
}

func newClusterAgentCISetCommand() *cobra.Command {
	setCommand := &cobra.Command{
		Use:   "set",
		Short: "Set the cluster agent's pipeline-step CI settings",
		Long: `Store how many pipeline steps this cluster's agent runs at once, the storage
class its step workspaces are carved from, and where its pipeline pods run.

--workers 0 disables the agent's pipeline-step scheduler; the cluster keeps
its agent and everything else it does. --storage-class is only sent when you
pass it, so setting the worker count alone keeps the storage class already
stored; pass an empty value to fall back to the cluster's default class.

--storage-class reaches two things at different times. Pipeline steps take it
at the agent's next re-render. Ankra Workspaces on the cluster that have no
workspace class of their own read it at their next use, so changing it replaces
each of them then, and whatever runs in one stops. An Ankra Workspace stays off
the nodes pipeline steps run on, so a class only those nodes can use would leave
it Pending for good.

--ankra-workspace-storage-class gives the cluster's Ankra Workspaces a class of
their own, so that cannot happen. To move pipeline steps to such a class with
no workspace replaced, first pass the class the workspaces use now, which
changes nothing for them, and then change --storage-class. Naming a different
class replaces each workspace at its next use. It reaches no pipeline step and
restarts no agent. Pass an empty value to inherit --storage-class again; a
workspace is replaced then if that is a different class.

--workers is the agent's CI slots: how many pipeline steps it watches at
once. A slot is not a node; the nodes steps run on come from the cluster's
node group autoscaler. Agents that support live resize accept up to 128
workers, older agents up to 32.

--workers auto has Ankra keep the slots in step with the room the cluster's
CI nodes have: how many steps of the size of the steps in flight the nodes
hold, nodes its node groups may still add included. Once a minute the count
moves in bounded steps: up by at most a fifth every 5 minutes after 15
minutes with no warning, down towards a smaller room by at most a quarter
every 2 minutes, and back by a fifth every 3 minutes when step pods wait
unscheduled, start slowly, end as infrastructure errors or are handed back.
It never goes below a floor that keeps the merge train's front car running,
nor above --workers-ceiling. The agent takes each new count on its next job
pull without restarting, so auto needs an agent that supports live resize and
workers already switched on.

--workers shadow keeps the count you set and records beside it what auto
would choose and why, so the two can be compared before auto is switched on.
It changes nothing the agent reads. 'get' shows the decision in both modes
(chosen, allowed, room, floor, ceiling, what limited it, the reason, and when
it last changed). Pass a number to go back to a fixed count.

--workers-ceiling <n> is the most auto or shadow may choose, 1 to 128; 0
clears it, which leaves 128. It may be named alone or beside --workers.

The write always stores the values. Whether they reach the agent now depends
on the agent: an agent that supports live resize takes a new worker count on
its next job pull without restarting, an online agent new enough to accept
chart values re-renders its release immediately, an older one picks them up
at its next upgrade, and an offline one when it reconnects. The command says
which happened.

Placement puts every pipeline pod of the cluster - step pods, their cache and
artifact helpers, and image builds - on chosen nodes. --node-group names one
of the cluster's Ankra node groups: the platform selects its nodes by the
ankra.cloud/node-group label (or the labels the group declares) and tolerates
every taint the group carries, so a dedicated, tainted pool needs nothing
else. --node-selector and --toleration add to it, or stand alone on a cluster
without Ankra node groups. --placement required (the default) keeps pods on
those nodes; preferred favours them and lets pods run elsewhere when they have
no room, and still carries the tolerations. --fallback-node-groups names, in
order, the node groups pipeline pods may also run on when --node-group cannot
add a node, for example while its provider has no stock of its server type: the
scheduler prefers the node group first, then each fallback in turn, and the
cluster autoscaler grows the first one in that order that can grow. A fallback
may cost more than the node group, so it is off until you name one; it needs
--node-group, takes up to 4 groups the cluster has, and is replaced with the
rest of the placement. The placement is replaced whole by
any placement flag, applies to the next step dispatched with no agent restart,
and is never held to the organisation's runs_on allow-lists. --clear-placement
removes it. --workers is optional when only the storage class or the placement
changes.

On a cluster with pipeline steps off (0 workers), 'set' with no flags turns
them on with 50 workers. On a cluster that already runs steps, it names
nothing to change and asks for a flag.

--run-reservation off|shadow|on decides whether each run first reserves, on
its node, the room its later steps will need, held by one placeholder pod per
run, so another run's pods cannot take that room between two steps. off (every
cluster's default) reserves nothing. shadow sizes each run's reservation and
records it beside what its steps requested, and holds nothing: use it to check
the estimate first. on holds it, which can add a node or keep one up while a
run is between steps; it needs an agent that advertises run reservation, and
until the agent does, on behaves as shadow. Like the placement it applies to
the next step dispatched, with no agent restart, and off is the way back.

--image-prepull off|on decides whether the agent keeps the platform's own
step images (the checkout's git client, the trivy, checkov and semgrep
scanners, the rootless builder) pulled on every node pipeline steps can land
on, honouring the placement, with one DaemonSet in the agent's namespace. A
node that just joined then pulls them as it joins instead of while a
checkout, scan or build waits. The images are pinned by digest and follow
the platform: a platform release that moves one moves the pre-pull with the
next step dispatched. Each node keeps about 0.9 GB of images it would
otherwise pull on demand. It needs an agent that advertises image pre-pull;
off (the default) removes it with the next step dispatched.

--step-workspaces off|shadow|on decides whether a pipeline that declares
workspace.mode: per_step gets a workspace for each step, so its steps can run
on different nodes, rather than one volume that keeps the whole run on one
node. off (every cluster's default) runs every pipeline on the shared volume,
whatever it declares. shadow still does, and records the mode each per_step
run would have taken under on: use it to check a cluster first. on gives each
step its own workspace; it needs an agent that advertises step workspaces and
a ready backup vault to hand files between steps through, and a run without
either stays on the shared volume. A pipeline that does not declare per_step
never changes. A run takes its mode at its first step, with no agent restart,
and keeps it, so off is the way back for new runs and a run already started
finishes in the mode it has.

--node-local-cache off|on decides whether each CI node keeps a read-through
cache of the run's cache archives. With on, a step restores its caches from
the cache on its own node before it goes to the vault, and a cache save fills
the node's cache too, so a step that lands where an earlier step saved reads
its caches at disk speed instead of downloading them. The cache is one
DaemonSet and Service of the agent's in the ankra-ci-node-local namespace and
takes disk on every CI node. It needs an agent that advertises the node-local
cache; until it does, on restores from the vault as under off. It applies to
the next step dispatched with no agent restart, and off (the default) is the
way back.

--in-place-cpu-resize off|on decides whether a step's pod starts at a low CPU
request and the agent raises it to the step's full request, in place, when the
step's own work starts, so the checkout and cache restore before it do not hold
a node's CPU and a step is scheduled as soon as the low request fits. The pod
is scheduled at the low request, so its node can be full when the step starts:
the step then runs on the CPU the node has to spare and is raised once other
pods there have ended, where it would otherwise have waited Pending. A step
that waits for at least half its time and then runs out of it ends as an
infrastructure failure that is retried. It needs an agent that advertises
in-place CPU resize and a Kubernetes that serves pod resize; without either,
steps get their full request from the start. It applies to the next step
dispatched, and off (the default) is the way back.

--warm-pods <0-128> is the most step pods the agent keeps running ahead of
time, claimed ones included, so a step that matches one claims it instead of
creating, placing and pulling the image for a pod of its own. The idle pods
hold their requests on the cluster's CI nodes. It needs an agent that
advertises warm pods; until it does, every step creates its own pod. 0 (the
default) turns them off, and the agent deletes the warm pods it kept. It
applies to the next step dispatched, with no agent restart.

--automatic-sizing off|shadow|on decides whether each step is sized from what
its stage measurably used rather than from what it declares. off (every
cluster's default) computes nothing. shadow records on each step the size it
would get, beside what it declared, and changes no pod: use it to check the
sizes first. on lowers each step's CPU request to that size, never below a
minimum and never above what the step declares, keeps its CPU limit and any
cpu_request the step declares itself, and raises a step's memory after its
stage was killed for memory. Ankra does the sizing when it dispatches a step,
so it needs nothing from the agent; it applies to the next step dispatched,
and shadow or off is the way back.

--step-packing off|on decides which CI node a step's pod prefers. on (the
default) has each step prefer the node that already runs the most pipeline
pods, so the others empty and the autoscaler can remove them. off leaves it to
the Kubernetes scheduler, which favours the emptiest node, so a few steps can
hold every node of an autoscaled node group. It is a preference: a step
goes to another node when that one has no room and never waits for it. Steps
that run in parallel on one shared workspace keep choosing the emptiest node,
because they must all fit beside each other. It needs an agent that advertises
step packing; it applies to the next step dispatched with no agent restart.

--step-scratch node|storage-class decides where a step's scratch lives: an
image build's layers, a scanner's vulnerability database, a service's data and
the temporary files of Ankra's own helpers. node (the default) keeps it on the
disk of the node the step runs on. storage-class puts it on a volume of the
cluster's CI storage class instead, for CI nodes with small disks: each step
pod that writes such files gets one volume, deleted with the pod, so a pod
starts once its volume is attached. An image build's volume is at least 50 GiB.
The CI storage class must create network volumes and delete them with their
claim; one on the node's own disk, or with reclaimPolicy Retain, is refused. It
needs an agent that advertises step scratch; until it does, scratch stays on
the node. It applies to the next step dispatched with no agent restart, and
node is the way back.

--build-apparmor-profile <name> runs the rootless image builder under a
Localhost AppArmor profile installed on the cluster's nodes under that name.
On nodes whose container runtime confines the builder with its default
AppArmor profile (containerd on Ubuntu denies the builder its mount), builds
otherwise fail in-cluster and fall back to Ankra's builders. The build
namespace's Pod Security Baseline admits a Localhost profile, so nothing else
is relaxed. Install the profile on every node builds can run on first: a node
without it makes the build wait rather than run. The name is a DNS-1123
subdomain other than unconfined; pass an empty value to go back to the
runtime's default. It needs an agent that advertises the capability, applies
to the next build dispatched with no agent restart, and the next build is
probed in-cluster again even if the cluster was known to confine the builder.

--build-apparmor-profile ankra-managed is the recommended value: Ankra ships
the profile (ankra-managed-rootless-buildkit), the agent loads it on every
node builds can run on and keeps builds on the nodes where it is loaded, so
nothing has to be installed by hand. It needs an agent that advertises
managed AppArmor support; until it does, builds get no profile at all. get
shows on how many nodes the profile is loaded and why it is not on the rest.
Pass an empty value to turn it off: the agent removes its loader and builds
go back to the runtime's default.`,
		Example: `  ankra cluster agent ci set
  ankra cluster agent ci set --workers 50 --storage-class proxmox-csi
  ankra cluster agent ci set --workers auto --workers-ceiling 24 --cluster ci-01
  ankra cluster agent ci set --workers shadow --cluster ci-01
  ankra cluster agent ci set --workers 0 --cluster edge-01
  ankra cluster agent ci set --ankra-workspace-storage-class ankra-ci-disposable --cluster ci-01
  ankra cluster agent ci set --node-group pipelines
  ankra cluster agent ci set --node-group ci-b3-128 --fallback-node-groups ci-c3-128,ci-b3-64
  ankra cluster agent ci set --node-selector pool=ci --toleration dedicated=ci:NoSchedule --placement preferred
  ankra cluster agent ci set --clear-placement
  ankra cluster agent ci set --run-reservation shadow --cluster ci-01
  ankra cluster agent ci set --image-prepull on --cluster ci-01
  ankra cluster agent ci set --step-workspaces shadow --cluster ci-01
  ankra cluster agent ci set --node-local-cache on --cluster ci-01
  ankra cluster agent ci set --in-place-cpu-resize on --cluster ci-01
  ankra cluster agent ci set --warm-pods 4 --cluster ci-01
  ankra cluster agent ci set --automatic-sizing shadow --cluster ci-01
  ankra cluster agent ci set --step-packing on --cluster ci-01
  ankra cluster agent ci set --step-scratch storage-class --cluster ci-01
  ankra cluster agent ci set --build-apparmor-profile ankra-managed --cluster ci-01
  ankra cluster agent ci set --build-apparmor-profile ankra-rootless-buildkit --cluster ci-01
  ankra cluster agent ci set --build-apparmor-profile '' --cluster ci-01`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAgentCISet(command)
		},
	}
	setCommand.Flags().String("workers", "",
		"CI slots: pipeline steps the agent watches at once, not nodes (nodes come from the node group "+
			"autoscaler); up to 128 on agents that support live resize, 32 otherwise; 0 disables the scheduler; "+
			"auto has Ankra keep them in step with the room the CI nodes have; shadow keeps the count and records "+
			"what auto would choose; "+
			"omitted with no other flag on a cluster with pipeline steps off, 50")
	setCommand.Flags().Int("workers-ceiling", 0,
		"Most workers auto or shadow mode may choose, 1 to 128; 0 clears it (128)")
	setCommand.Flags().String("storage-class", "",
		"Storage class for pipeline step workspaces: pipeline steps take it at the next agent re-render, and "+
			"Ankra Workspaces on the cluster that have no workspace class of their own are replaced on next use; "+
			"pass empty to use the cluster default (omit the flag to keep the stored value)")
	setCommand.Flags().String("ankra-workspace-storage-class", "",
		"Storage class for the cluster's Ankra Workspaces, apart from pipeline steps; a different class replaces "+
			"each workspace on next use; pass empty to inherit --storage-class (omit the flag to keep the stored value)")
	setCommand.Flags().String("node-group", "",
		"Run every pipeline pod on this Ankra node group: selects its nodes and tolerates its taints")
	setCommand.Flags().StringSlice("fallback-node-groups", nil,
		"Node groups, in order, pipeline pods may run on when --node-group cannot add a node "+
			"(comma-separated, up to 4; needs --node-group)")
	setCommand.Flags().StringArray("node-selector", nil,
		"Node label every pipeline pod selects, as key=value (repeatable)")
	setCommand.Flags().StringArray("toleration", nil,
		"Taint every pipeline pod tolerates, as key[=value]:Effect with Effect NoSchedule, PreferNoSchedule "+
			"or NoExecute (repeatable)")
	setCommand.Flags().String("placement", "",
		"Placement mode: required (default) keeps pipeline pods on the selected nodes, preferred favours them")
	setCommand.Flags().Bool("clear-placement", false, "Remove the cluster's CI placement")
	setCommand.Flags().String("run-reservation", "",
		"Run reservation: off (default) reserves nothing, shadow sizes and records each run's reservation "+
			"without holding it, on holds a run's room on its node between its steps")
	setCommand.Flags().String("image-prepull", "",
		"Image pre-pull: off (default) pulls the platform's step images on demand, on keeps them pulled on "+
			"every node pipeline steps can land on")
	setCommand.Flags().String("step-workspaces", "",
		"Step workspaces: off (default) runs every pipeline on one shared volume, shadow records the mode each "+
			"per_step run would take without changing it, on gives each step of a per_step pipeline its own workspace")
	setCommand.Flags().String("node-local-cache", "",
		"Node-local cache: off (default) restores cache archives from the vault, on restores them first from a "+
			"read-through cache on the step's node and fills it on save")
	setCommand.Flags().String("in-place-cpu-resize", "",
		"In-place CPU resize: off (default) schedules each step at its full CPU request, on starts its pod low and "+
			"raises it to the full request in place when the step's own work starts")
	setCommand.Flags().Int("warm-pods", 0,
		"Warm pods: the most step pods (0-128) the agent keeps running for steps to claim instead of creating "+
			"their own; 0 (default) keeps none and deletes the ones kept (omit the flag to keep the stored value)")
	setCommand.Flags().String("automatic-sizing", "",
		"Automatic sizing: off (default) sizes each step as it declares, shadow records the size its stage's "+
			"measured use would give it without changing the pod, on lowers each step's CPU request to it and "+
			"raises memory after an out-of-memory kill")
	setCommand.Flags().String("step-packing", "",
		"Step packing: on (default) has each step prefer the CI node that already runs the most pipeline pods, "+
			"so an autoscaler can remove the emptied nodes; off leaves each step's node to the Kubernetes scheduler")
	setCommand.Flags().String("step-scratch", "",
		"Step scratch: node (default) keeps build layers, scanner databases and temporary files on the step's "+
			"node, storage-class puts them on a volume of the CI storage class, for CI nodes with small disks")
	setCommand.Flags().String("build-apparmor-profile", "",
		"AppArmor profile the rootless image builder runs under: ankra-managed lets the agent ship and load "+
			"Ankra's profile on the nodes (recommended), any other name is a Localhost profile installed on the "+
			"nodes; pass empty to use the runtime's default (omit the flag to keep the stored value)")
	registerStructuredOutputFlags(setCommand)
	return setCommand
}

// agentCIPlacementFlags are the flags that write the placement block.
var agentCIPlacementFlags = []string{"node-group", "fallback-node-groups", "node-selector", "toleration", "placement"}

// agentCIPlacementFromFlags builds the placement a set names, nil when it
// names no placement flag. It refuses malformed values as usage errors before
// anything is sent; what the values mean - a node group the cluster has, a
// label key Kubernetes accepts - is the platform's to judge.
func agentCIPlacementFromFlags(command *cobra.Command) (*client.AgentCIPlacement, bool, error) {
	isClearing := mustFlagBool(command, "clear-placement")
	isNamed := false
	for _, flagName := range agentCIPlacementFlags {
		if command.Flags().Changed(flagName) {
			isNamed = true
		}
	}
	if isClearing && isNamed {
		return nil, false, withExitCode(exitUsage, fmt.Errorf(
			"--clear-placement removes the placement; it cannot be combined with --%s",
			strings.Join(agentCIPlacementFlags, ", --")))
	}
	if !isNamed {
		return nil, isClearing, nil
	}
	placement := &client.AgentCIPlacement{
		NodeGroup: strings.TrimSpace(mustFlagString(command, "node-group")),
		Mode:      strings.TrimSpace(mustFlagString(command, "placement")),
	}
	fallbackNodeGroups, _ := command.Flags().GetStringSlice("fallback-node-groups")
	for _, fallbackNodeGroup := range fallbackNodeGroups {
		if trimmed := strings.TrimSpace(fallbackNodeGroup); trimmed != "" {
			placement.FallbackNodeGroups = append(placement.FallbackNodeGroups, trimmed)
		}
	}
	if len(placement.FallbackNodeGroups) > 0 && placement.NodeGroup == "" {
		return nil, false, withExitCode(exitUsage, fmt.Errorf(
			"--fallback-node-groups names the node groups to use after --node-group; pass --node-group too"))
	}
	switch placement.Mode {
	case "", client.AgentCIPlacementModeRequired, client.AgentCIPlacementModePreferred:
	default:
		return nil, false, withExitCode(exitUsage, fmt.Errorf(
			"--placement must be %q or %q, got %q", client.AgentCIPlacementModeRequired,
			client.AgentCIPlacementModePreferred, placement.Mode))
	}
	selectorValues, _ := command.Flags().GetStringArray("node-selector")
	for _, selectorValue := range selectorValues {
		key, value, hasValue := strings.Cut(selectorValue, "=")
		key = strings.TrimSpace(key)
		if !hasValue || key == "" {
			return nil, false, withExitCode(exitUsage, fmt.Errorf(
				"--node-selector takes key=value, got %q", selectorValue))
		}
		if placement.NodeSelector == nil {
			placement.NodeSelector = map[string]string{}
		}
		placement.NodeSelector[key] = strings.TrimSpace(value)
	}
	tolerationValues, _ := command.Flags().GetStringArray("toleration")
	for _, tolerationValue := range tolerationValues {
		toleration, parseError := parseAgentCIToleration(tolerationValue)
		if parseError != nil {
			return nil, false, withExitCode(exitUsage, parseError)
		}
		placement.Tolerations = append(placement.Tolerations, toleration)
	}
	return placement, false, nil
}

// parseAgentCIToleration reads key[=value]:Effect. A toleration naming a
// value matches that value (Equal); one without matches any value of the key
// (Exists).
func parseAgentCIToleration(text string) (client.AgentCIPlacementToleration, error) {
	separator := strings.LastIndex(text, ":")
	if separator <= 0 || separator == len(text)-1 {
		return client.AgentCIPlacementToleration{}, fmt.Errorf(
			"--toleration takes key[=value]:Effect, for example dedicated=ci:NoSchedule, got %q", text)
	}
	keyAndValue, effect := text[:separator], strings.TrimSpace(text[separator+1:])
	key, value, hasValue := strings.Cut(keyAndValue, "=")
	key = strings.TrimSpace(key)
	if key == "" {
		return client.AgentCIPlacementToleration{}, fmt.Errorf(
			"--toleration names no taint key, got %q", text)
	}
	switch effect {
	case "NoSchedule", "PreferNoSchedule", "NoExecute":
	default:
		return client.AgentCIPlacementToleration{}, fmt.Errorf(
			"--toleration effect must be NoSchedule, PreferNoSchedule or NoExecute, got %q in %q", effect, text)
	}
	toleration := client.AgentCIPlacementToleration{Key: key, Operator: "Exists", Effect: effect}
	if hasValue {
		toleration.Operator = "Equal"
		toleration.Value = strings.TrimSpace(value)
	}
	return toleration, nil
}

// agentCIRunReservationFromFlag reads --run-reservation, nil when it is not
// named. The value is checked here, before anything is sent, because the
// vocabulary is closed and a misspelling should not cost a round trip; the
// platform validates it again.
func agentCIRunReservationFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("run-reservation") {
		return nil, nil
	}
	mode := strings.ToLower(strings.TrimSpace(mustFlagString(command, "run-reservation")))
	for _, known := range client.AgentCIRunReservationModes {
		if mode == known {
			return &mode, nil
		}
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--run-reservation must be %s, got %q",
		strings.Join(client.AgentCIRunReservationModes, ", "), mustFlagString(command, "run-reservation")))
}

// agentCIImagePrepullFromFlag reads --image-prepull, nil when it is not named.
// The vocabulary is closed, so a misspelling is refused here before anything
// is sent; the platform validates it again.
func agentCIImagePrepullFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("image-prepull") {
		return nil, nil
	}
	mode := strings.ToLower(strings.TrimSpace(mustFlagString(command, "image-prepull")))
	for _, known := range client.AgentCIImagePrepullModes {
		if mode == known {
			return &mode, nil
		}
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--image-prepull must be %s, got %q",
		strings.Join(client.AgentCIImagePrepullModes, ", "), mustFlagString(command, "image-prepull")))
}

// agentCIStepWorkspacesFromFlag reads --step-workspaces, nil when it is not
// named. The vocabulary is closed, so a misspelling is refused here before
// anything is sent; the platform validates it again.
func agentCIStepWorkspacesFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("step-workspaces") {
		return nil, nil
	}
	mode := strings.ToLower(strings.TrimSpace(mustFlagString(command, "step-workspaces")))
	for _, known := range client.AgentCIStepWorkspacesModes {
		if mode == known {
			return &mode, nil
		}
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--step-workspaces must be %s, got %q",
		strings.Join(client.AgentCIStepWorkspacesModes, ", "), mustFlagString(command, "step-workspaces")))
}

// agentCIModeFromFlag reads a closed-vocabulary mode flag, nil when it is not
// named. A misspelling is refused here before anything is sent; the platform
// validates it again.
func agentCIModeFromFlag(command *cobra.Command, flagName string, modes []string) (*string, error) {
	if !command.Flags().Changed(flagName) {
		return nil, nil
	}
	mode := strings.ToLower(strings.TrimSpace(mustFlagString(command, flagName)))
	for _, known := range modes {
		if mode == known {
			return &mode, nil
		}
	}
	return nil, withExitCode(exitUsage, fmt.Errorf("--%s must be %s, got %q", flagName,
		strings.Join(modes, ", "), mustFlagString(command, flagName)))
}

// agentCIBuildAppArmorProfilePattern is the DNS-1123 subdomain grammar, label
// by label, that the platform and the agent hold the profile name to.
var agentCIBuildAppArmorProfilePattern = regexp.MustCompile(
	`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

// agentCIBuildAppArmorProfileFromFlag reads --build-apparmor-profile, nil when
// it is not named and a pointer to "" when it is named empty, which clears the
// stored profile. A malformed name is refused here before anything is sent;
// the platform validates it again.
func agentCIBuildAppArmorProfileFromFlag(command *cobra.Command) (*string, error) {
	if !command.Flags().Changed("build-apparmor-profile") {
		return nil, nil
	}
	profile := strings.TrimSpace(mustFlagString(command, "build-apparmor-profile"))
	if profile == "" {
		return &profile, nil
	}
	if len(profile) > 253 || profile == "unconfined" || !agentCIBuildAppArmorProfilePattern.MatchString(profile) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--build-apparmor-profile must name a profile installed on "+
			"the cluster's nodes: lower-case letters, digits, '-' and '.', each dot-separated part starting and "+
			"ending with a letter or digit, at most 253 characters, and not unconfined; got %q", profile))
	}
	return &profile, nil
}

// agentCIWarmPodsFromFlag reads --warm-pods, nil when it is not named. A count
// outside 0..128 is refused here before anything is sent; the platform
// validates it again.
func agentCIWarmPodsFromFlag(command *cobra.Command) (*int, error) {
	if !command.Flags().Changed("warm-pods") {
		return nil, nil
	}
	warmPods := mustFlagInt(command, "warm-pods")
	if warmPods < client.AgentCIWarmPodsMinimum || warmPods > client.AgentCIWarmPodsMaximum {
		return nil, withExitCode(exitUsage, fmt.Errorf("--warm-pods must be between %d and %d, got %d",
			client.AgentCIWarmPodsMinimum, client.AgentCIWarmPodsMaximum, warmPods))
	}
	return &warmPods, nil
}

// agentCIWorkersFromFlag reads --workers: a worker count, or auto or shadow,
// which answer the worker mode instead. Both are nil when the flag is not
// named.
// Anything else is refused here before anything is sent; the platform
// validates the count's bounds and auto's conditions again.
func agentCIWorkersFromFlag(command *cobra.Command) (*int, *string, error) {
	if !command.Flags().Changed("workers") {
		return nil, nil, nil
	}
	value := strings.TrimSpace(mustFlagString(command, "workers"))
	for _, mode := range []string{client.AgentCIWorkerModeAuto, client.AgentCIWorkerModeShadow} {
		if strings.EqualFold(value, mode) {
			return nil, &mode, nil
		}
	}
	workerCount, parseError := strconv.Atoi(value)
	if parseError != nil || workerCount < 0 {
		return nil, nil, withExitCode(exitUsage, fmt.Errorf("--workers must be a number of workers, auto or "+
			"shadow, got %q", value))
	}
	return &workerCount, nil, nil
}

// agentCIWorkerCeilingFromFlag reads --workers-ceiling: nil when the flag is
// not named, 0 to clear the ceiling, otherwise 1 to
// client.AgentCIWorkerCeilingMaximum.
func agentCIWorkerCeilingFromFlag(command *cobra.Command) (*int, error) {
	if !command.Flags().Changed("workers-ceiling") {
		return nil, nil
	}
	ceiling, getError := command.Flags().GetInt("workers-ceiling")
	if getError != nil {
		return nil, getError
	}
	if ceiling < 0 || ceiling > client.AgentCIWorkerCeilingMaximum {
		return nil, withExitCode(exitUsage, fmt.Errorf("--workers-ceiling must be between 1 and %d, or 0 to "+
			"clear it, got %d", client.AgentCIWorkerCeilingMaximum, ceiling))
	}
	return &ceiling, nil
}

func runClusterAgentCISet(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}

	// Each setting is only sent when its flag is named, which is what keeps a
	// worker-count change from resetting a storage class or a placement
	// someone set earlier.
	placement, isClearingPlacement, placementError := agentCIPlacementFromFlags(command)
	if placementError != nil {
		return placementError
	}
	runReservation, runReservationError := agentCIRunReservationFromFlag(command)
	if runReservationError != nil {
		return runReservationError
	}
	imagePrepull, imagePrepullError := agentCIImagePrepullFromFlag(command)
	if imagePrepullError != nil {
		return imagePrepullError
	}
	stepWorkspaces, stepWorkspacesError := agentCIStepWorkspacesFromFlag(command)
	if stepWorkspacesError != nil {
		return stepWorkspacesError
	}
	nodeLocalCache, nodeLocalCacheError := agentCIModeFromFlag(command, "node-local-cache",
		client.AgentCINodeLocalCacheModes)
	if nodeLocalCacheError != nil {
		return nodeLocalCacheError
	}
	inPlaceCPUResize, inPlaceCPUResizeError := agentCIModeFromFlag(command, "in-place-cpu-resize",
		client.AgentCIInPlaceCPUResizeModes)
	if inPlaceCPUResizeError != nil {
		return inPlaceCPUResizeError
	}
	warmPods, warmPodsError := agentCIWarmPodsFromFlag(command)
	if warmPodsError != nil {
		return warmPodsError
	}
	automaticSizing, automaticSizingError := agentCIModeFromFlag(command, "automatic-sizing",
		client.AgentCIAutomaticSizingModes)
	if automaticSizingError != nil {
		return automaticSizingError
	}
	stepPacking, stepPackingError := agentCIModeFromFlag(command, "step-packing", client.AgentCIStepPackingModes)
	if stepPackingError != nil {
		return stepPackingError
	}
	stepScratch, stepScratchError := agentCIStepScratchFromFlag(command)
	if stepScratchError != nil {
		return stepScratchError
	}
	buildAppArmorProfile, buildAppArmorProfileError := agentCIBuildAppArmorProfileFromFlag(command)
	if buildAppArmorProfileError != nil {
		return buildAppArmorProfileError
	}
	workerCount, workerMode, workersError := agentCIWorkersFromFlag(command)
	if workersError != nil {
		return workersError
	}
	workerCeiling, workerCeilingError := agentCIWorkerCeilingFromFlag(command)
	if workerCeilingError != nil {
		return workerCeilingError
	}
	update := client.AgentCISettingsUpdate{
		CIWorkerCount:          workerCount,
		CIWorkerMode:           workerMode,
		CIWorkerCeiling:        workerCeiling,
		CIStorageClass:         changedStringFlag(command, "storage-class"),
		CIPlacement:            placement,
		ClearPlacement:         isClearingPlacement,
		CIRunReservation:       runReservation,
		CIImagePrepull:         imagePrepull,
		CIBuildAppArmorProfile: buildAppArmorProfile,
		CIStepWorkspaces:       stepWorkspaces,
		CINodeLocalCache:       nodeLocalCache,
		CIInPlaceCPUResize:     inPlaceCPUResize,
		CIWarmPods:             warmPods,
		CIAutomaticSizing:      automaticSizing,
		CIStepPacking:          stepPacking,
		CIStepScratch:          stepScratch,

		AnkraWorkspaceStorageClass: changedStringFlag(command, "ankra-workspace-storage-class"),
	}
	isNamingNothing := !update.NamesChartSetting() && !update.NamesStepPayloadSetting() &&
		update.AnkraWorkspaceStorageClass == nil && update.CIWorkerMode == nil && update.CIWorkerCeiling == nil
	if isNamingNothing {
		current, getError := apiClient.GetAgentCISettings(command.Context(), cluster.ID)
		if getError != nil {
			return getError
		}
		if current != nil && current.CIWorkerCount == 0 {
			workerCount := defaultAgentCIWorkerCount
			update.CIWorkerCount = &workerCount
			isNamingNothing = false
		}
	}
	if isNamingNothing {
		return withExitCode(exitUsage, fmt.Errorf(`required flag(s) "workers" not set: pass --workers, `+
			`--storage-class, --ankra-workspace-storage-class, --run-reservation, --image-prepull, --step-workspaces, --node-local-cache, --in-place-cpu-resize, --step-packing, --step-scratch, --warm-pods, --automatic-sizing, --build-apparmor-profile, --workers-ceiling, or a placement flag (--node-group, `+
			`--fallback-node-groups, --node-selector, --toleration, --placement, --clear-placement)`))
	}

	settings, updateError := apiClient.UpdateAgentCISettings(command.Context(), cluster.ID, update)
	if updateError != nil {
		return agentCIWorkerModeRefused(update, updateError)
	}
	if settings == nil {
		return fmt.Errorf("the platform returned no agent CI settings for cluster %q", cluster.Name)
	}
	// A platform older than the run reservation ignores the member it does
	// not know when another setting is named, stores the rest and answers
	// without ci_run_reservation. Saying "updated" and exiting 0 would tell
	// the caller a mode is in force that the platform never stored.
	unstoredError := errors.Join(agentCIRunReservationNotStored(update, settings),
		agentCIImagePrepullNotStored(update, settings), agentCIStepWorkspacesNotStored(update, settings),
		agentCIBuildAppArmorProfileNotStored(update, settings), agentCIAnkraWorkspaceStorageClassNotStored(update, settings),
		agentCIWorkerModeNotStored(update, settings), agentCIWorkerCeilingNotStored(update, settings),
		agentCIModeNotStored("node-local-cache", "node-local cache", update.CINodeLocalCache, settings.CINodeLocalCache),
		agentCIModeNotStored("in-place-cpu-resize", "in-place CPU resize", update.CIInPlaceCPUResize,
			settings.CIInPlaceCPUResize),
		agentCIWarmPodsNotStored(update, settings),
		agentCIModeNotStored("automatic-sizing", "automatic sizing", update.CIAutomaticSizing,
			settings.CIAutomaticSizing),
		agentCIModeNotStored("step-packing", "step packing", update.CIStepPacking, settings.CIStepPacking),
		agentCIStepScratchNotStored(update, settings))
	if format != outputDefault {
		if encodeError := encodeStructured(command.OutOrStdout(), format, settings); encodeError != nil {
			return encodeError
		}
		// The human output carries this as a note; structured output keeps
		// stdout parseable, so a set that stored ankra-managed for an agent
		// that cannot honour it still hears so, on stderr. It is printed
		// whether or not unstoredError is nil: a successful write needs it
		// most.
		if update.CIBuildAppArmorProfile != nil {
			if note := agentCIBuildAppArmorProfileNote(settings); note != "" {
				_, _ = fmt.Fprintf(command.ErrOrStderr(), "Warning: %s\n", note)
			}
		}
		if update.CIStepScratch != nil {
			if note := agentCIStepScratchNote(settings); note != "" {
				_, _ = fmt.Fprintf(command.ErrOrStderr(), "Warning: %s\n", note)
			}
		}
		return unstoredError
	}
	out := command.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Agent CI settings updated for cluster '%s'.\n\n", cluster.Name)
	printAgentCISettings(out, settings, agentCIWriteOutcomeSentence(update, settings))
	if update.CIStepWorkspaces != nil && settings.CIStepWorkspaces != nil {
		_, _ = fmt.Fprintf(out, "\n%s\n", agentCIStepWorkspacesFirstStepSentence)
	}
	if update.AnkraWorkspaceStorageClass != nil && settings.AnkraWorkspaceStorageClass != nil {
		_, _ = fmt.Fprintf(out, "\n%s\n", agentCIAnkraWorkspaceStorageClassSentence)
	}
	return unstoredError
}

// agentCIRunReservationNotStored is the error for a write that named a run
// reservation the platform's answer does not carry: the platform predates the
// setting, so whatever else the write named is stored and the mode is not.
func agentCIRunReservationNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIRunReservation == nil || settings.CIRunReservation != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --run-reservation %s: it predates the run reservation "+
		"setting; the other settings shown were stored", *update.CIRunReservation)
}

// agentCIWorkerModeUnknownMarker is the platform's refusal of a write that
// names no setting it knows: a platform older than the worker mode drops
// ci_worker_mode and ci_worker_ceiling as unknown members, and a write that
// named only those is left naming nothing.
const agentCIWorkerModeUnknownMarker = "at least one CI setting must be named"

// agentCIWorkerModePredatesSentence says why a worker mode or ceiling was not
// stored: the platform serving this organisation predates them.
const agentCIWorkerModePredatesSentence = "the platform did not store the worker mode or ceiling: it predates " +
	"auto and shadow workers. Pass a number of workers for a fixed count"

// agentCIWorkerModeRefused turns the platform's refusal of a write that named
// only the worker mode or ceiling, because it does not know them, into
// agentCIWorkerModePredatesSentence, keeping the platform's own answer after
// it. Any other refusal, of this write or of one naming other settings, is
// returned as it came: a platform that has the mode may refuse it for a
// reason of its own, such as an agent that cannot take a count live.
func agentCIWorkerModeRefused(update client.AgentCISettingsUpdate, updateError error) error {
	isOnlyWorkerMode := (update.CIWorkerMode != nil || update.CIWorkerCeiling != nil) &&
		!update.NamesChartSetting() && !update.NamesStepPayloadSetting() && update.AnkraWorkspaceStorageClass == nil
	var responseError *client.UnexpectedResponseError
	if !isOnlyWorkerMode || !errors.As(updateError, &responseError) ||
		(responseError.StatusCode != http.StatusUnprocessableEntity && responseError.StatusCode != http.StatusBadRequest) ||
		!strings.Contains(updateError.Error(), agentCIWorkerModeUnknownMarker) {
		return updateError
	}
	return withExitCode(exitError, fmt.Errorf("%s; nothing was changed (the platform answered: %w)",
		agentCIWorkerModePredatesSentence, updateError))
}

// agentCIWorkerModeNotStored is the error for a write that named a worker
// mode and got an answer in another: a platform without the mode stored
// whatever else the write named and not the mode.
func agentCIWorkerModeNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIWorkerMode == nil || (settings.CIWorkerMode != nil && *settings.CIWorkerMode == *update.CIWorkerMode) {
		return nil
	}
	return fmt.Errorf("the platform did not store --workers %s: it predates auto and shadow workers; the other "+
		"settings shown were stored", *update.CIWorkerMode)
}

// agentCIWorkerCeilingNotStored is the error for a write that named a ceiling
// the answer does not carry. A cleared ceiling (0) is served as no ceiling,
// which a platform older than the setting answers too, so a clear is read as
// stored only from a platform that answers the worker mode beside it.
func agentCIWorkerCeilingNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIWorkerCeiling == nil {
		return nil
	}
	isCleared := *update.CIWorkerCeiling == 0 && settings.CIWorkerCeiling == nil && settings.CIWorkerMode != nil
	isSet := settings.CIWorkerCeiling != nil && *settings.CIWorkerCeiling == *update.CIWorkerCeiling
	if isCleared || isSet {
		return nil
	}
	return fmt.Errorf("the platform did not store --workers-ceiling %d: it predates the worker ceiling; the "+
		"other settings shown were stored", *update.CIWorkerCeiling)
}

// agentCIImagePrepullNotStored is the error for a write that named an image
// pre-pull mode the platform's answer does not carry: the platform predates
// the setting, so whatever else the write named is stored and the mode is not.
func agentCIImagePrepullNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIImagePrepull == nil || settings.CIImagePrepull != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --image-prepull %s: it predates the image pre-pull "+
		"setting; the other settings shown were stored", *update.CIImagePrepull)
}

// agentCIStepWorkspacesNotStored is the error for a write that named a step
// workspaces mode the platform's answer does not carry: the platform predates
// the setting, so whatever else the write named is stored and the mode is not.
func agentCIStepWorkspacesNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIStepWorkspaces == nil || settings.CIStepWorkspaces != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --step-workspaces %s: it predates the step workspaces "+
		"setting; the other settings shown were stored", *update.CIStepWorkspaces)
}

// agentCIModeNotStored is the error for a write that named a mode the
// platform's answer does not carry: the platform predates the setting, so
// whatever else the write named is stored and the mode is not.
func agentCIModeNotStored(flagName string, settingName string, requested *string, stored *string) error {
	if requested == nil || stored != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --%s %s: it predates the %s setting; the other "+
		"settings shown were stored", flagName, *requested, settingName)
}

// agentCIWarmPodsNotStored is the error for a write that named a warm pod
// count the platform's answer does not carry: the platform predates the
// setting, so whatever else the write named is stored and the count is not.
func agentCIWarmPodsNotStored(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) error {
	if update.CIWarmPods == nil || settings.CIWarmPods != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --warm-pods %d: it predates the warm pods setting; the other "+
		"settings shown were stored", *update.CIWarmPods)
}

// agentCIBuildAppArmorProfileNotStored is the error for a write that named a
// build AppArmor profile the platform's answer does not carry: the platform
// predates the setting, so whatever else the write named is stored and the
// profile is not.
func agentCIBuildAppArmorProfileNotStored(update client.AgentCISettingsUpdate,
	settings *client.AgentCISettings) error {
	if update.CIBuildAppArmorProfile == nil || settings.CIBuildAppArmorProfile != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --build-apparmor-profile %q: it predates the build AppArmor "+
		"profile setting; the other settings shown were stored", *update.CIBuildAppArmorProfile)
}

// agentCIAnkraWorkspaceStorageClassNotStored is the error for a write that named
// an Ankra Workspace class the platform's answer does not carry: the platform
// predates the setting, so whatever else the write named is stored and the class
// is not, and its Ankra Workspaces still read the storage class.
func agentCIAnkraWorkspaceStorageClassNotStored(update client.AgentCISettingsUpdate,
	settings *client.AgentCISettings) error {
	if update.AnkraWorkspaceStorageClass == nil || settings.AnkraWorkspaceStorageClass != nil {
		return nil
	}
	return fmt.Errorf("the platform did not store --ankra-workspace-storage-class %q: it predates the Ankra "+
		"Workspace class setting; the other settings shown were stored", *update.AnkraWorkspaceStorageClass)
}

// agentCIWriteOutcomeSentence is what a set says about how its write landed. A
// write naming a chart setting has the apply state, a write naming only settings
// a step carries has agentCIPayloadOnlySentence, and a write naming only the
// Ankra Workspace class reached neither the agent nor a step, so it has neither:
// agentCIAnkraWorkspaceStorageClassSentence says when it applies.
func agentCIWriteOutcomeSentence(update client.AgentCISettingsUpdate, settings *client.AgentCISettings) string {
	switch {
	case update.NamesChartSetting():
		return agentCIApplyStateSentence(settings)
	case update.NamesStepPayloadSetting():
		return agentCIPayloadOnlySentence
	case update.CIWorkerMode != nil && *update.CIWorkerMode == client.AgentCIWorkerModeAuto:
		return agentCIAutoWorkersSentence
	case update.CIWorkerMode != nil && *update.CIWorkerMode == client.AgentCIWorkerModeShadow:
		return agentCIShadowWorkersSentence
	case update.CIWorkerCeiling != nil:
		return agentCIWorkerCeilingSentence
	default:
		return ""
	}
}

// agentCIAutoWorkersSentence reports a write that switched the workers to auto:
// the count changes later, each time Ankra works it out again, and the agent
// takes it without restarting.
const agentCIAutoWorkersSentence = "Stored; Ankra now keeps the pipeline-step workers in step with the room " +
	"the cluster's CI nodes have, within the ceiling, and the agent takes each new count on its next job pull, " +
	"with no restart."

// agentCIShadowWorkersSentence reports a write that switched the workers to
// shadow: nothing the agent reads moves.
const agentCIShadowWorkersSentence = "Stored; the worker count stays the one set, and Ankra records beside it " +
	"what auto would choose. 'get' shows the decision once one is made."

// agentCIWorkerCeilingSentence reports a write that named only the ceiling.
const agentCIWorkerCeilingSentence = "Stored; auto and shadow mode choose no more workers than the ceiling from " +
	"their next decision."

// agentCIPayloadOnlySentence reports a write that named only settings the
// platform carries on each step's payload (the placement, the run
// reservation, the image pre-pull, the build AppArmor profile, the node-local
// cache, the in-place CPU resize, the warm pods, the automatic sizing). Nothing was published to the agent, so the apply state, which
// describes the agent's release, would say "re-rendering" for a release
// nobody touched.
const agentCIPayloadOnlySentence = "Stored; it applies to the next pipeline step dispatched, " +
	"with no agent restart."

// agentCIStepWorkspacesFirstStepSentence qualifies a write that named the step
// workspaces mode: the dispatcher decides a run's mode once, at its first step,
// so "the next pipeline step dispatched" alone would promise a change to a run
// already under way.
const agentCIStepWorkspacesFirstStepSentence = "A run takes its workspace mode at its first step, " +
	"so a run already started keeps the one it has."

// agentCIAnkraWorkspaceStorageClassSentence qualifies a write that named the
// Ankra Workspace class: nothing happens to a workspace until its next use, and
// then it may be replaced, which an operator has to hear before a run dies.
const agentCIAnkraWorkspaceStorageClassSentence = "An Ankra Workspace reads this class at its next use, with no " +
	"agent restart. One already on a different class is replaced then, and whatever runs in it stops."

// agentCIWorkerCountLabel renders the worker count, marked when Ankra decides
// it (auto mode) or records what it would decide (shadow mode).
func agentCIWorkerCountLabel(settings *client.AgentCISettings) string {
	switch agentCIWorkerMode(settings) {
	case client.AgentCIWorkerModeAuto:
		return fmt.Sprintf("%d (auto)", settings.CIWorkerCount)
	case client.AgentCIWorkerModeShadow:
		return fmt.Sprintf("%d (shadow)", settings.CIWorkerCount)
	default:
		return strconv.Itoa(settings.CIWorkerCount)
	}
}

// agentCIWorkerMode is the worker mode the platform answered, "" when it
// predates the setting.
func agentCIWorkerMode(settings *client.AgentCISettings) string {
	if settings.CIWorkerMode == nil {
		return ""
	}
	return *settings.CIWorkerMode
}

// isAgentCIWorkerModeDecided reports whether Ankra decides a count for the
// cluster: auto, which applies it, and shadow, which records it.
func isAgentCIWorkerModeDecided(settings *client.AgentCISettings) bool {
	mode := agentCIWorkerMode(settings)
	return mode == client.AgentCIWorkerModeAuto || mode == client.AgentCIWorkerModeShadow
}

// agentCIWorkerCeilingLabel renders the ceiling, the platform's maximum when
// none is set.
func agentCIWorkerCeilingLabel(settings *client.AgentCISettings) string {
	if settings.CIWorkerCeiling == nil {
		return fmt.Sprintf("none set (%d)", client.AgentCIWorkerCeilingMaximum)
	}
	return strconv.Itoa(*settings.CIWorkerCeiling)
}

// agentCIAutoWorkersLine says what an auto or shadow count was worked out
// from, empty in fixed mode.
func agentCIAutoWorkersLine(settings *client.AgentCISettings) string {
	if !isAgentCIWorkerModeDecided(settings) {
		return ""
	}
	decision := settings.CIAutoWorkers
	if decision == nil {
		return "not worked out yet; the count shown is the one the cluster had"
	}
	nodes := fmt.Sprintf("%d CI nodes", decision.Nodes)
	if decision.GrowthNodes > 0 {
		nodes += fmt.Sprintf(" + %d the autoscaler may add", decision.GrowthNodes)
	}
	stepSource := "measured"
	if !decision.IsStepRequestMeasured {
		stepSource = "default"
	}
	line := fmt.Sprintf("limited by %s; %s; %.1f CPU / %.1f GiB a step (%s)", decision.LimitedBy, nodes,
		float64(decision.StepCPUMillicores)/1000, float64(decision.StepMemoryBytes)/(1<<30), stepSource)
	if decision.DerivedAt != "" {
		line += "; worked out " + formatTimeAgo(decision.DerivedAt)
	}
	return line
}

// printAgentCIAutoWorkersDecision renders the newest decision in auto or
// shadow mode: the figures that bounded it, why, and what would move it.
func printAgentCIAutoWorkersDecision(out io.Writer, settings *client.AgentCISettings) {
	decision := settings.CIAutoWorkers
	if !isAgentCIWorkerModeDecided(settings) || decision == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "    Chosen:              %d\n", decision.WorkerCount)
	_, _ = fmt.Fprintf(out, "    Allowed:             %d\n", decision.AllowedWorkerCount)
	_, _ = fmt.Fprintf(out, "    Room:                %d steps\n", decision.RoomSteps)
	if decision.UseBoundSteps > 0 {
		_, _ = fmt.Fprintf(out, "    Use allows:          %d steps\n", decision.UseBoundSteps)
	}
	_, _ = fmt.Fprintf(out, "    Floor / ceiling:     %d / %d\n", decision.FloorWorkerCount,
		decision.CeilingWorkerCount)
	if decision.Direction != "" {
		_, _ = fmt.Fprintf(out, "    Direction:           %s\n", decision.Direction)
	}
	if len(decision.Warnings) > 0 {
		_, _ = fmt.Fprintf(out, "    Warnings:            %s\n", strings.Join(decision.Warnings, "; "))
	}
	if decision.Reason != "" {
		_, _ = fmt.Fprintf(out, "    Reason:              %s\n", decision.Reason)
	}
	if decision.RaiseWhen != "" {
		_, _ = fmt.Fprintf(out, "    Raises when:         %s\n", decision.RaiseWhen)
	}
	if decision.LowerWhen != "" {
		_, _ = fmt.Fprintf(out, "    Lowers when:         %s\n", decision.LowerWhen)
	}
	if decision.LastChangedAt != "" {
		_, _ = fmt.Fprintf(out, "    Last change:         %s\n", formatTimeAgo(decision.LastChangedAt))
	} else {
		_, _ = fmt.Fprintln(out, "    Last change:         never")
	}
	if decision.PinnedBound != "" && decision.PinnedSince != "" {
		_, _ = fmt.Fprintf(out, "    Pinned:              at the %s since %s\n", decision.PinnedBound,
			formatTimeAgo(decision.PinnedSince))
	}
}

// printAgentCISettings renders the settings block. outcomeSentence says how the
// values landed: the apply state on a read (agentCIApplyStateSentence), and on a
// write what agentCIWriteOutcomeSentence answers. Empty prints none.
func printAgentCISettings(out io.Writer, settings *client.AgentCISettings, outcomeSentence string) {
	_, _ = fmt.Fprintf(out, "  Pipeline-step workers: %s\n", agentCIWorkerCountLabel(settings))
	if isAgentCIWorkerModeDecided(settings) {
		_, _ = fmt.Fprintf(out, "  Worker ceiling:        %s\n", agentCIWorkerCeilingLabel(settings))
	}
	if line := agentCIAutoWorkersLine(settings); line != "" {
		_, _ = fmt.Fprintf(out, "  Auto workers:          %s\n", line)
	}
	printAgentCIAutoWorkersDecision(out, settings)
	_, _ = fmt.Fprintf(out, "  Storage class:         %s\n", agentCIStorageClassLabel(settings.CIStorageClass))
	printAgentCIAnkraWorkspaceStorageClass(out, settings)
	printAgentCIRunWorkspaces(out, settings)
	_, _ = fmt.Fprintf(out, "  Agent version:         %s\n", agentCIVersionLabel(settings.AgentVersion))
	_, _ = fmt.Fprintf(out, "  Pipeline steps:        %s\n", agentCICapabilityLabel(settings.SupportsPipelineSteps))
	if settings.UpdatedAt != nil && *settings.UpdatedAt != "" {
		_, _ = fmt.Fprintf(out, "  Last changed:          %s\n", formatTimeAgo(*settings.UpdatedAt))
	} else {
		_, _ = fmt.Fprintln(out, "  Last changed:          never")
	}
	printAgentCIRunReservation(out, settings)
	printAgentCIImagePrepull(out, settings)
	printAgentCIStepWorkspaces(out, settings)
	printAgentCIMode(out, "Node-local cache:      ", "Cache support:         ",
		settings.CINodeLocalCache, settings.SupportsNodeLocalCache)
	printAgentCIMode(out, "In-place CPU resize:   ", "Resize support:        ",
		settings.CIInPlaceCPUResize, settings.SupportsInPlaceCPUResize)
	printAgentCIWarmPods(out, settings)
	printAgentCIMode(out, "Automatic sizing:      ", "", settings.CIAutomaticSizing, nil)
	printAgentCIMode(out, "Step packing:          ", "Packing support:       ",
		settings.CIStepPacking, settings.SupportsStepPacking)
	printAgentCIStepScratch(out, settings)
	printAgentCIBuildAppArmorProfile(out, settings)
	printAgentCIPlacement(out, settings)
	if outcomeSentence != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", outcomeSentence)
	}
	if note := agentCIRunWorkspacesNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIRunReservationNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIImagePrepullNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIStepWorkspacesNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCINodeLocalCacheNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIStepPackingNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIStepScratchNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIInPlaceCPUResizeNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIWarmPodsNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
	if note := agentCIBuildAppArmorProfileNote(settings); note != "" {
		_, _ = fmt.Fprintf(out, "\n%s\n", note)
	}
}

// printAgentCIAnkraWorkspaceStorageClass renders the class the cluster's Ankra
// Workspaces use. A platform that predates the setting sends nothing, and the
// line is left out rather than printed as inherited: nobody chose that there.
// An empty stored value inherits the storage class, and the line names what that
// resolves to, since that is what an operator moving the storage class has to
// pin first.
func printAgentCIAnkraWorkspaceStorageClass(out io.Writer, settings *client.AgentCISettings) {
	if settings.AnkraWorkspaceStorageClass == nil {
		return
	}
	storageClass := *settings.AnkraWorkspaceStorageClass
	if storageClass == "" {
		storageClass = agentCIStorageClassLabel(settings.CIStorageClass) + " (inherited from the storage class)"
	}
	_, _ = fmt.Fprintf(out, "  Ankra Workspace class: %s\n", storageClass)
}

// agentCISetStorageClassSentence is the way to a StorageClass of the person's
// own choosing, which every answer about a run's workspace ends on.
const agentCISetStorageClassSentence = "set a StorageClass whose provisioner creates volumes: " +
	"ankra cluster agent ci set --storage-class <class>"

// printAgentCIRunWorkspaces says where a new run's workspace is kept on the
// cluster and whether the agent can keep workspaces on its nodes' disks. The
// stored storage class alone does not say it: with none stored the cluster's
// default class decides, and a cluster with no class that creates volumes
// keeps each workspace on the disk of the run's node. A platform that
// predates the answer, or could not read the cluster's StorageClasses, sends
// none, and the lines are left out rather than guessed.
func printAgentCIRunWorkspaces(out io.Writer, settings *client.AgentCISettings) {
	if settings.CINodeLocalStorage != nil && *settings.CINodeLocalStorage != "" {
		_, _ = fmt.Fprintf(out, "  Run workspaces:        %s\n", agentCIRunWorkspacesLabel(settings))
	}
	if settings.SupportsNodeLocalStorage != nil {
		_, _ = fmt.Fprintf(out, "  Node-local storage:    %s\n",
			agentCICapabilityLabel(*settings.SupportsNodeLocalStorage))
	}
}

// agentCIRunWorkspacesLabel puts the platform's verdict in plain words. A
// verdict this build does not know is printed as the platform sent it.
func agentCIRunWorkspacesLabel(settings *client.AgentCISettings) string {
	effective := ""
	if settings.CIStorageClassEffective != nil {
		effective = *settings.CIStorageClassEffective
	}
	switch *settings.CINodeLocalStorage {
	case client.AgentCINodeLocalStorageInEffect:
		if effective == "" {
			return "the disk of each run's node"
		}
		return "the disk of each run's node (StorageClass " + effective + ")"
	case client.AgentCINodeLocalStorageAgentUnsupported:
		return "no volume: nothing on the cluster creates one"
	case client.AgentCINodeLocalStorageStorageClassSet:
		if effective == "" {
			return "the storage class set for pipelines"
		}
		return "StorageClass " + effective
	case client.AgentCINodeLocalStorageDefaultStorageClass:
		return "the cluster's default StorageClass"
	case client.AgentCINodeLocalStorageUnknown:
		return "not known: the cluster's StorageClasses have not been read yet"
	default:
		return *settings.CINodeLocalStorage
	}
}

// agentCIRunWorkspacesNote says what the two answers that are not a
// StorageClass mean and how to leave them: workspaces on the nodes' disks,
// and a cluster on which a run's workspace gets no volume at all.
func agentCIRunWorkspacesNote(settings *client.AgentCISettings) string {
	if settings.CINodeLocalStorage == nil {
		return ""
	}
	switch *settings.CINodeLocalStorage {
	case client.AgentCINodeLocalStorageInEffect:
		return "This cluster has no StorageClass Ankra may use that creates volumes, so its agent keeps each " +
			"run's workspace as a directory on the disk of the node the run is placed on. To keep workspaces " +
			"off the nodes, " + agentCISetStorageClassSentence + "."
	case client.AgentCINodeLocalStorageAgentUnsupported:
		return "This cluster has no StorageClass Ankra may use that creates volumes, and its agent does not " +
			"keep each run's workspace on the disk of its node instead, so a run's workspace gets no volume " +
			"and the run fails. Upgrade the agent (ankra cluster agent upgrade), or " +
			agentCISetStorageClassSentence + "."
	default:
		return ""
	}
}

// printAgentCIBuildAppArmorProfile renders the profile and whether the agent
// can render it. A platform that predates the setting sends neither, and the
// lines are left out rather than printed as "none": nobody chose none there.
func printAgentCIBuildAppArmorProfile(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIBuildAppArmorProfile == nil {
		return
	}
	profile := *settings.CIBuildAppArmorProfile
	isManaged := profile == client.AgentCIBuildAppArmorManaged
	switch {
	case profile == "":
		profile = "(runtime default)"
	case isManaged:
		profile = fmt.Sprintf("%s (%s)", profile, agentCIBuildAppArmorManagedProfileLabel(settings))
	}
	_, _ = fmt.Fprintf(out, "  Build AppArmor:        %s\n", profile)
	switch {
	case settings.SupportsBuildAppArmorProfile != nil:
		_, _ = fmt.Fprintf(out, "  AppArmor support:      %s\n",
			agentCICapabilityLabel(*settings.SupportsBuildAppArmorProfile))
	case *settings.CIBuildAppArmorProfile != "":
		// A named profile with no word on whether the agent renders it is
		// neither in force nor known not to be; say so rather than print the
		// name alone, which reads as a profile builds run under.
		_, _ = fmt.Fprintln(out, "  AppArmor support:      not reported")
	}
	if isManaged {
		printAgentCIBuildAppArmorManaged(out, settings)
	}
}

// agentCIBuildAppArmorManagedProfileLabel names the profile the agent loads
// for ankra-managed, with the version the last build reported when there is
// one.
func agentCIBuildAppArmorManagedProfileLabel(settings *client.AgentCISettings) string {
	status := settings.BuildAppArmorManagedStatus
	if status == nil {
		return client.AgentCIBuildAppArmorManagedProfile
	}
	profile := status.Profile
	if profile == "" {
		profile = client.AgentCIBuildAppArmorManagedProfile
	}
	if status.ProfileVersion == "" {
		return profile
	}
	return profile + " " + status.ProfileVersion
}

// agentCIBuildAppArmorManagedNodeIndent lines a node up under the value
// column of the settings block.
const agentCIBuildAppArmorManagedNodeIndent = "                         "

// printAgentCIBuildAppArmorManaged renders whether the agent advertises the
// managed profile and on how many nodes the last build found it loaded, then
// one line per node it is not loaded on, with the agent's reason. The agent
// caps the node list while the counts stay exact, so the nodes it left out
// are counted rather than dropped silently.
func printAgentCIBuildAppArmorManaged(out io.Writer, settings *client.AgentCISettings) {
	managedSupport := "not reported"
	if settings.SupportsBuildAppArmorManaged != nil {
		managedSupport = agentCICapabilityLabel(*settings.SupportsBuildAppArmorManaged)
	}
	_, _ = fmt.Fprintf(out, "  Managed AppArmor:      %s\n", managedSupport)
	status := settings.BuildAppArmorManagedStatus
	if status == nil {
		_, _ = fmt.Fprintln(out, "  Profile loaded on:     not reported yet (the next build reports it)")
		return
	}
	// The counts are the last build's finding, not a live read, so the line
	// says so and when. A report that found no node builds can run on is an
	// unobserved answer, not "0 of 0", which reads as a clean one.
	loaded := fmt.Sprintf("%d of %d nodes", status.NodesLoaded, status.NodesDesired)
	if status.NodesDesired == 0 {
		loaded = "unknown: the last build found no node builds can run on"
	}
	_, _ = fmt.Fprintf(out, "  Profile loaded on:     %s (%s)\n", loaded,
		agentCIBuildAppArmorManagedReportLabel(status))
	listedNotLoaded := 0
	for _, node := range status.Nodes {
		if node.Loaded {
			continue
		}
		listedNotLoaded++
		// A node the agent gave no reason for is one it did not confirm,
		// not one it saw fail, so it is not printed as a verdict.
		message := node.Message
		if message == "" {
			message = "not confirmed loaded (no reason reported)"
		}
		_, _ = fmt.Fprintf(out, "%s%s: %s\n", agentCIBuildAppArmorManagedNodeIndent, node.Name, message)
	}
	if unlisted := status.NodesDesired - status.NodesLoaded - listedNotLoaded; unlisted > 0 {
		_, _ = fmt.Fprintf(out, "%sand %d more not confirmed loaded\n", agentCIBuildAppArmorManagedNodeIndent,
			unlisted)
	}
}

// agentCIBuildAppArmorProfileNote says what a named profile means when the
// agent cannot render it: the builder still runs under the runtime's default
// profile, and an operator reading the name would otherwise believe it does
// not. For ankra-managed, agentCIBuildAppArmorManagedNote answers instead.
func agentCIBuildAppArmorProfileNote(settings *client.AgentCISettings) string {
	if settings.CIBuildAppArmorProfile == nil || *settings.CIBuildAppArmorProfile == "" {
		return ""
	}
	if *settings.CIBuildAppArmorProfile == client.AgentCIBuildAppArmorManaged {
		return agentCIBuildAppArmorManagedNote(settings)
	}
	if settings.SupportsBuildAppArmorProfile == nil || *settings.SupportsBuildAppArmorProfile {
		return ""
	}
	return "A build AppArmor profile is named, but this cluster's agent does not advertise it: builds run " +
		"under the runtime's default profile until the agent is upgraded."
}

// agentCIBuildAppArmorManagedNote is the note for ankra-managed. The platform
// sends it only to an agent that advertises both the build profile and the
// managed profile, so an agent missing either runs builds under the runtime's
// default. A platform that reports the build profile capability but not the
// managed one predates ankra-managed and would send it as the name of a
// profile installed on the nodes, which no node has. With the profile loaded
// on no node yet, builds wait for it.
func agentCIBuildAppArmorManagedNote(settings *client.AgentCISettings) string {
	isProfileUnsupported := settings.SupportsBuildAppArmorProfile != nil && !*settings.SupportsBuildAppArmorProfile
	isManagedUnsupported := settings.SupportsBuildAppArmorManaged != nil && !*settings.SupportsBuildAppArmorManaged
	switch {
	case isProfileUnsupported || isManagedUnsupported:
		return "The build AppArmor profile is ankra-managed, but this cluster's agent does not advertise " +
			"managed AppArmor support, so builds get no profile and run under the runtime's default until " +
			"the agent is upgraded (ankra cluster agent upgrade)."
	case settings.SupportsBuildAppArmorProfile != nil && settings.SupportsBuildAppArmorManaged == nil:
		return "The build AppArmor profile is ankra-managed, but the platform does not report managed " +
			"AppArmor support: it may send ankra-managed as the name of a profile installed on the nodes, " +
			"and builds would wait for a profile no node has. Clear it with --build-apparmor-profile '' " +
			"until the platform reports support."
	case settings.SupportsBuildAppArmorProfile == nil && settings.SupportsBuildAppArmorManaged == nil:
		// Neither capability is reported when no agent has checked in, and
		// by a platform that predates both; managed support is not confirmed
		// either way, which is what an operator has to hear.
		return "The build AppArmor profile is ankra-managed, but managed AppArmor support is not confirmed: " +
			"neither the platform nor an agent reports it. Builds may get no profile, or wait for one no node " +
			"has, until the cluster's agent advertises it; check with ankra cluster agent ci get once the " +
			"agent is connected."
	}
	status := settings.BuildAppArmorManagedStatus
	if status != nil && status.NodesDesired > 0 && status.NodesLoaded == 0 {
		return "The " + agentCIBuildAppArmorManagedReportLabel(status) + " found the managed AppArmor profile " +
			"loaded on no node: until it is loaded on a node builds can run on, builds wait. The lines under " +
			"Profile loaded on say why; the next build reports again."
	}
	return ""
}

// agentCIBuildAppArmorManagedReportLabel names where the node counts come
// from: the last build that carried ankra-managed, and when the platform
// recorded its report.
func agentCIBuildAppArmorManagedReportLabel(status *client.AgentCIBuildAppArmorManagedStatus) string {
	if status.ReportedAt == "" {
		return "last build's report"
	}
	return "last build's report, " + formatTimeAgo(status.ReportedAt)
}

// printAgentCIImagePrepull renders the mode and whether the agent can honour
// it. A platform that predates the setting sends neither, and the lines are
// left out rather than printed as "off": nobody chose off there.
func printAgentCIImagePrepull(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIImagePrepull == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "  Image pre-pull:        %s\n", *settings.CIImagePrepull)
	if settings.SupportsImagePrepull != nil {
		_, _ = fmt.Fprintf(out, "  Pre-pull support:      %s\n",
			agentCICapabilityLabel(*settings.SupportsImagePrepull))
	}
}

// agentCIImagePrepullNote says what "on" means when the agent cannot do it:
// with an agent that does not advertise image pre-pull nothing is pulled
// ahead, and an operator reading "on" would otherwise believe it is.
func agentCIImagePrepullNote(settings *client.AgentCISettings) string {
	if settings.CIImagePrepull == nil || *settings.CIImagePrepull != client.AgentCIImagePrepullOn {
		return ""
	}
	if settings.SupportsImagePrepull == nil || *settings.SupportsImagePrepull {
		return ""
	}
	return "Image pre-pull is on, but this cluster's agent does not advertise it: steps pull the " +
		"platform's images on demand, as under off, until the agent is upgraded."
}

// printAgentCIStepWorkspaces renders the mode and whether the agent can honour
// it. A platform that predates the setting sends neither, and the lines are
// left out rather than printed as "off": nobody chose off there.
func printAgentCIStepWorkspaces(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIStepWorkspaces == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "  Step workspaces:       %s\n", *settings.CIStepWorkspaces)
	if settings.SupportsStepWorkspaces != nil {
		_, _ = fmt.Fprintf(out, "  Workspaces support:    %s\n",
			agentCICapabilityLabel(*settings.SupportsStepWorkspaces))
	}
}

// agentCIStepWorkspacesNote says what "on" means when the agent cannot do it:
// with an agent that does not advertise step workspaces a per_step run stays
// on the shared volume, and an operator reading "on" would otherwise believe
// its steps can spread over the cluster.
func agentCIStepWorkspacesNote(settings *client.AgentCISettings) string {
	if settings.CIStepWorkspaces == nil || *settings.CIStepWorkspaces != client.AgentCIStepWorkspacesOn {
		return ""
	}
	if settings.SupportsStepWorkspaces == nil || *settings.SupportsStepWorkspaces {
		return ""
	}
	return "Step workspaces are on, but this cluster's agent does not advertise them: per_step runs stay " +
		"on the shared volume, as under off, until the agent is upgraded."
}

// printAgentCIMode renders an off|on mode and whether the agent can honour it.
// A platform that predates the setting sends neither, and the lines are left
// out rather than printed as "off": nobody chose off there.
func printAgentCIMode(out io.Writer, modeLabel string, supportLabel string, mode *string, isSupported *bool) {
	if mode == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "  %s%s\n", modeLabel, *mode)
	if isSupported != nil {
		_, _ = fmt.Fprintf(out, "  %s%s\n", supportLabel, agentCICapabilityLabel(*isSupported))
	}
}

// isAgentCIModeOnWithoutSupport reports a mode stored on for an agent that
// says it cannot do it.
func isAgentCIModeOnWithoutSupport(mode *string, isSupported *bool) bool {
	return mode != nil && *mode == "on" && isSupported != nil && !*isSupported
}

// agentCINodeLocalCacheNote says what "on" means when the agent cannot do it:
// steps keep restoring from the vault, and an operator reading "on" would
// otherwise believe they read from their node.
func agentCINodeLocalCacheNote(settings *client.AgentCISettings) string {
	if !isAgentCIModeOnWithoutSupport(settings.CINodeLocalCache, settings.SupportsNodeLocalCache) {
		return ""
	}
	return "The node-local cache is on, but this cluster's agent does not advertise it: steps restore their " +
		"caches from the vault, as under off, until the agent is upgraded."
}

// agentCIInPlaceCPUResizeNote says what "on" means when the agent cannot do
// it: every step is scheduled at its full CPU request, as under off.
func agentCIInPlaceCPUResizeNote(settings *client.AgentCISettings) string {
	if !isAgentCIModeOnWithoutSupport(settings.CIInPlaceCPUResize, settings.SupportsInPlaceCPUResize) {
		return ""
	}
	return "In-place CPU resize is on, but this cluster's agent does not advertise it: steps are scheduled at " +
		"their full CPU request, as under off, until the agent is upgraded."
}

// printAgentCIWarmPods renders the warm pod count and whether the agent can
// honour it. A platform that predates the setting sends neither, and the lines
// are left out rather than printed as 0: nobody chose off there.
func printAgentCIWarmPods(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIWarmPods == nil {
		return
	}
	label := strconv.Itoa(*settings.CIWarmPods)
	if *settings.CIWarmPods == 0 {
		label = "0 (off)"
	}
	_, _ = fmt.Fprintf(out, "  Warm pods:             %s\n", label)
	if settings.SupportsWarmPods != nil {
		_, _ = fmt.Fprintf(out, "  Warm pods support:     %s\n", agentCICapabilityLabel(*settings.SupportsWarmPods))
	}
}

// agentCIWarmPodsNote says what a non-zero count means when the agent cannot
// do it: every step creates its own pod, as at 0.
func agentCIWarmPodsNote(settings *client.AgentCISettings) string {
	if settings.CIWarmPods == nil || *settings.CIWarmPods == 0 || settings.SupportsWarmPods == nil ||
		*settings.SupportsWarmPods {
		return ""
	}
	return fmt.Sprintf("Warm pods are set to %d, but this cluster's agent does not advertise them: every step "+
		"creates its own pod, as at 0, until the agent is upgraded.", *settings.CIWarmPods)
}

// agentCIStepPackingNote says what "on" means when the agent cannot do it: the
// Kubernetes scheduler keeps choosing each step's node, as under off.
func agentCIStepPackingNote(settings *client.AgentCISettings) string {
	if !isAgentCIModeOnWithoutSupport(settings.CIStepPacking, settings.SupportsStepPacking) {
		return ""
	}
	return "Step packing is on, but this cluster's agent does not advertise it: the Kubernetes scheduler keeps " +
		"choosing each step's node, as under off, until the agent is upgraded."
}

// printAgentCIRunReservation renders the mode and whether the agent can honour
// it. A platform that predates the setting sends neither, and the lines are
// left out rather than printed as "off": nobody chose off there.
func printAgentCIRunReservation(out io.Writer, settings *client.AgentCISettings) {
	if settings.CIRunReservation == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "  Run reservation:       %s\n", *settings.CIRunReservation)
	if settings.SupportsRunReservation != nil {
		_, _ = fmt.Fprintf(out, "  Reservation support:   %s\n",
			agentCICapabilityLabel(*settings.SupportsRunReservation))
	}
}

// agentCIRunReservationNote says what a mode means when the agent cannot do
// what it asks: "on" with an agent that does not advertise run reservation
// holds nothing, and an operator reading "on" would otherwise believe every
// run is reserved.
func agentCIRunReservationNote(settings *client.AgentCISettings) string {
	if settings.CIRunReservation == nil || *settings.CIRunReservation != client.AgentCIRunReservationOn {
		return ""
	}
	if settings.SupportsRunReservation == nil || *settings.SupportsRunReservation {
		return ""
	}
	return "Run reservation is on, but this cluster's agent does not advertise it: its runs are sized " +
		"and recorded as under shadow, and nothing is held until the agent is upgraded."
}

// printAgentCIPlacement renders the placement block. A cluster with none
// says so, because "any node" is an answer an operator is looking for.
func printAgentCIPlacement(out io.Writer, settings *client.AgentCISettings) {
	placement := settings.CIPlacement
	if placement == nil {
		_, _ = fmt.Fprintln(out, "  Placement:             none (pipeline pods run on any node)")
		return
	}
	_, _ = fmt.Fprintln(out, "\n  Placement:")
	nodeGroup := placement.NodeGroup
	if nodeGroup == "" {
		nodeGroup = "none"
	}
	mode := placement.Mode
	if mode == "" {
		mode = client.AgentCIPlacementModeRequired
	}
	_, _ = fmt.Fprintf(out, "    Node group:          %s\n", nodeGroup)
	if len(placement.FallbackNodeGroups) > 0 {
		_, _ = fmt.Fprintf(out, "    Falls back to:       %s\n", strings.Join(placement.FallbackNodeGroups, ", then "))
		if settings.SupportsPlacementFallback != nil && !*settings.SupportsPlacementFallback {
			_, _ = fmt.Fprintln(out, "                         (not used yet: this cluster's agent does not support "+
				"fallback node groups, so steps stay on the node group until the agent is upgraded)")
		}
	}
	_, _ = fmt.Fprintf(out, "    Node selector:       %s\n", agentCISelectorLabel(placement.NodeSelector))
	_, _ = fmt.Fprintf(out, "    Tolerations:         %s\n", agentCITolerationsLabel(placement.Tolerations))
	_, _ = fmt.Fprintf(out, "    Mode:                %s\n", mode)
	if settings.PlacementAdmittingNodes != nil {
		_, _ = fmt.Fprintf(out, "    Admitting nodes:     %d Ready\n", *settings.PlacementAdmittingNodes)
	}
}

func agentCISelectorLabel(selector map[string]string) string {
	if len(selector) == 0 {
		return "none"
	}
	keys := make([]string, 0, len(selector))
	for key := range selector {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, key+"="+selector[key])
	}
	return strings.Join(pairs, ", ")
}

func agentCITolerationsLabel(tolerations []client.AgentCIPlacementToleration) string {
	if len(tolerations) == 0 {
		return "none"
	}
	rendered := make([]string, 0, len(tolerations))
	for _, toleration := range tolerations {
		taint := toleration.Key
		if toleration.Operator != "Exists" && toleration.Value != "" {
			taint += "=" + toleration.Value
		}
		rendered = append(rendered, taint+":"+toleration.Effect)
	}
	return strings.Join(rendered, ", ")
}

// agentCIStorageClassLabel says which class step workspaces land on. An
// empty stored value is the cluster's default class, not a missing setting.
func agentCIStorageClassLabel(storageClass string) string {
	if storageClass == "" {
		return "cluster default"
	}
	return storageClass
}

func agentCIVersionLabel(agentVersion string) string {
	if agentVersion == "" {
		return "unknown (the agent has not checked in)"
	}
	return agentVersion
}

// agentCICapabilityLabel reports the capability the agent advertised, which
// is a fact about the running agent rather than about the stored settings.
func agentCICapabilityLabel(supportsPipelineSteps bool) string {
	if supportsPipelineSteps {
		return "advertised"
	}
	return "not advertised"
}

func init() {
	clusterAgentCmd.AddCommand(newClusterAgentCICommand())
}
