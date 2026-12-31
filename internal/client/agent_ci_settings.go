package client

// The per-cluster agent CI settings surface (ankra-vn0bd, item 5 of the
// agent CI settings contract): GET/PUT
// /api/v1/org/clusters/{cluster_id}/agent/ci-settings, the bearer twin of
// the routes the cluster-api mounts alongside the agent upgrade route.
//
// The settings size the agent's own pipeline-step scheduler - how many
// pipeline steps it runs at once (chart value `ci_worker_count`, env
// AGENT_CI_WORKER_COUNT) and the storage class its step workspaces are
// carved from (`ci_storage_class`). Before these routes existed the only way
// to set either was a hand-run `helm upgrade --set`, which the next
// platform-driven agent upgrade rendered away again.
//
// A PUT stores the values and then tries to apply them, and ApplyState says
// which of the three outcomes happened: the agent is re-rendering its
// release now (applied), it is too old to accept chart values and the next
// upgrade will carry them (pending_upgrade), or it is not connected
// (agent_offline). The stored values are kept in all three cases, so a
// refusal to apply is never a refusal to store.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// The apply states the platform reports for a stored CI setting. A newer
// platform may add one, so callers render an unrecognised state rather than
// treating the set as closed.
const (
	// AgentCIApplyStateApplied means the agent was online and new enough:
	// the platform published an upgrade at the agent's current version so
	// it re-renders its own release with the stored values.
	AgentCIApplyStateApplied = "applied"
	// AgentCIApplyStatePendingUpgrade means the agent predates chart
	// values; the stored values ride the next agent upgrade instead.
	AgentCIApplyStatePendingUpgrade = "pending_upgrade"
	// AgentCIApplyStateAgentOffline means the agent is not connected; the
	// stored values apply once it reconnects and is upgraded.
	AgentCIApplyStateAgentOffline = "agent_offline"
)

// AgentCISettings is the wire shape both the GET and the PUT answer with:
// the stored settings plus what the platform currently knows about the
// agent that has to honour them.
//
// SupportsPipelineSteps is what the agent advertised on its last check-in,
// not what the settings ask for: an agent that has not yet re-rendered its
// release still reports false with a non-zero CIWorkerCount stored.
// AgentVersion is empty for a cluster whose agent has never checked in, and
// UpdatedAt is nil until the settings are written for the first time.
//
// AppliesLive is set on a write the agent takes live: a new worker count
// for an agent whose running CI pool reads it off its job pull, which the
// platform stores without re-rendering the agent's release, so the agent is
// not restarted. Nil means the platform did not say - an older platform, or
// a read - and the apply state's own sentence stands.
type AgentCISettings struct {
	CIWorkerCount         int     `json:"ci_worker_count" yaml:"ci_worker_count"`
	CIStorageClass        string  `json:"ci_storage_class" yaml:"ci_storage_class"`
	AgentVersion          string  `json:"agent_version" yaml:"agent_version"`
	SupportsPipelineSteps bool    `json:"supports_pipeline_steps" yaml:"supports_pipeline_steps"`
	ApplyState            string  `json:"apply_state" yaml:"apply_state"`
	AppliesLive           *bool   `json:"applies_live,omitempty" yaml:"applies_live,omitempty"`
	UpdatedAt             *string `json:"updated_at" yaml:"updated_at"`
	// CIPlacement is where every pipeline pod of the cluster is placed, nil
	// when the cluster sets no placement (or the platform predates it).
	CIPlacement *AgentCIPlacement `json:"ci_placement" yaml:"ci_placement"`
	// PlacementAdmittingNodes is how many Ready nodes the placement admits,
	// nil when there is no placement or the platform could not count them.
	PlacementAdmittingNodes *int `json:"placement_admitting_nodes,omitempty" yaml:"placement_admitting_nodes,omitempty"`
	// CIRunReservation is the cluster's run reservation mode (off, shadow or
	// on): whether the platform sizes one placeholder pod per run that holds
	// the room the run's later steps need on its node. SupportsRunReservation
	// says whether the cluster's agent advertises the capability; without it
	// "on" reserves nothing and the cluster's steps run exactly as under
	// "shadow". Both are nil on a platform older than the setting, which is
	// "not reported", never "off".
	CIRunReservation       *string `json:"ci_run_reservation,omitempty" yaml:"ci_run_reservation,omitempty"`
	SupportsRunReservation *bool   `json:"supports_run_reservation,omitempty" yaml:"supports_run_reservation,omitempty"`
	// CIImagePrepull is the cluster's platform step image pre-pull mode (off
	// or on): whether the cluster's agent keeps the images the platform's own
	// steps run in (the checkout's git client, the scanners, the rootless
	// builder) pulled on every node its pipeline steps can land on, so a node
	// that just joined does not pull them while a step waits.
	// SupportsImagePrepull says whether the cluster's agent advertises the
	// capability; without it "on" pre-pulls nothing. Both are nil on a
	// platform older than the setting, which is "not reported", never "off".
	CIImagePrepull       *string `json:"ci_image_prepull,omitempty" yaml:"ci_image_prepull,omitempty"`
	SupportsImagePrepull *bool   `json:"supports_image_prepull,omitempty" yaml:"supports_image_prepull,omitempty"`
	// CIBuildAppArmorProfile is the node-installed AppArmor profile the
	// cluster's rootless image builder runs under, as a Localhost profile, ""
	// for none. SupportsBuildAppArmorProfile says whether the cluster's agent
	// advertises the capability; without it a named profile renders nothing.
	// Both are nil on a platform older than the setting, which is "not
	// reported", never "none".
	CIBuildAppArmorProfile       *string `json:"ci_build_apparmor_profile,omitempty" yaml:"ci_build_apparmor_profile,omitempty"`
	SupportsBuildAppArmorProfile *bool   `json:"supports_build_apparmor_profile,omitempty" yaml:"supports_build_apparmor_profile,omitempty"`
	// SupportsBuildAppArmorManaged says whether the cluster's agent advertises
	// the Ankra-managed build profile (AgentCIBuildAppArmorManagedProfile):
	// the agent ships the profile, loads it on the nodes and keeps builds on
	// the nodes where it is loaded. Without it the platform sends a stored
	// ankra-managed to no build. BuildAppArmorManagedStatus is what the last
	// build that carried ankra-managed reported about the nodes. Both are nil
	// on a platform older than the managed profile, and the status is nil
	// until a build reports it.
	SupportsBuildAppArmorManaged *bool                              `json:"supports_build_apparmor_managed,omitempty" yaml:"supports_build_apparmor_managed,omitempty"`
	BuildAppArmorManagedStatus   *AgentCIBuildAppArmorManagedStatus `json:"build_apparmor_managed_status,omitempty" yaml:"build_apparmor_managed_status,omitempty"`
	// CIStepWorkspaces is the cluster's step workspaces mode (off, shadow or
	// on): whether a run whose pipeline declares workspace.mode: per_step gets
	// a workspace for each step, so its steps can run on different nodes,
	// rather than one volume that keeps the whole run on one node.
	// SupportsStepWorkspaces says whether the cluster's agent advertises the
	// capability; without it "on" leaves such a run on the shared volume. Both
	// are nil on a platform older than the setting, which is "not reported",
	// never "off".
	CIStepWorkspaces       *string `json:"ci_step_workspaces,omitempty" yaml:"ci_step_workspaces,omitempty"`
	SupportsStepWorkspaces *bool   `json:"supports_step_workspaces,omitempty" yaml:"supports_step_workspaces,omitempty"`
	// AnkraWorkspaceStorageClass is the storage class the cluster's Ankra
	// Workspaces cut their /work volume from, "" to inherit CIStorageClass. It
	// is nil on a platform older than the setting, which is "not reported",
	// never "inherits": nobody chose anything there.
	AnkraWorkspaceStorageClass *string `json:"ankra_workspace_storage_class,omitempty" yaml:"ankra_workspace_storage_class,omitempty"`
	// CIStorageClassEffective is the StorageClass a new pipeline run's
	// workspace claim names on the cluster: the stored class when one is set,
	// ankra-ci-node-local when the run's workspace is kept on the disk of its
	// node, and "" when the claim names none and the cluster's default class
	// decides. CINodeLocalStorage says why, as one of the
	// AgentCINodeLocalStorage verdicts. Both are nil when the platform could
	// not read the cluster's StorageClasses or predates the fields, which is
	// "not reported", never "the default". SupportsNodeLocalStorage says
	// whether the cluster's agent advertises that it can keep workspaces on
	// its nodes' disks; nil on a platform older than the field.
	CIStorageClassEffective  *string `json:"ci_storage_class_effective,omitempty" yaml:"ci_storage_class_effective,omitempty"`
	CINodeLocalStorage       *string `json:"ci_node_local_storage,omitempty" yaml:"ci_node_local_storage,omitempty"`
	SupportsNodeLocalStorage *bool   `json:"supports_node_local_storage,omitempty" yaml:"supports_node_local_storage,omitempty"`
	// CIWorkerMode says whether CIWorkerCount is the number set for the
	// cluster (fixed), one Ankra keeps in step with the room the cluster's CI
	// nodes have (auto), or the number set with what auto would choose
	// recorded beside it (shadow). CIWorkerCeiling is the most auto or shadow
	// may choose, nil when none is set (the platform's maximum, 128).
	// CIAutoWorkers is the newest decision, served in auto and shadow mode once
	// one was made. All are nil on a platform older than the setting, which is
	// "not reported", never "fixed".
	CIWorkerMode    *string             `json:"ci_worker_mode,omitempty" yaml:"ci_worker_mode,omitempty"`
	CIWorkerCeiling *int                `json:"ci_worker_ceiling,omitempty" yaml:"ci_worker_ceiling,omitempty"`
	CIAutoWorkers   *AgentCIAutoWorkers `json:"ci_auto_workers,omitempty" yaml:"ci_auto_workers,omitempty"`
	// CINodeLocalCache is the cluster's node-local cache mode (off or on):
	// whether each CI node keeps a read-through cache of pipeline cache
	// archives that steps restore from before the vault and fill on save.
	// SupportsNodeLocalCache says whether the cluster's agent advertises the
	// capability; without it "on" restores from the vault only. Both are nil on
	// a platform older than the setting, which is "not reported", never "off".
	CINodeLocalCache       *string `json:"ci_node_local_cache,omitempty" yaml:"ci_node_local_cache,omitempty"`
	SupportsNodeLocalCache *bool   `json:"supports_node_local_cache,omitempty" yaml:"supports_node_local_cache,omitempty"`
	// CIInPlaceCPUResize is the cluster's in-place CPU resize mode (off or on):
	// whether a step's pod starts at a low CPU request and the agent raises it
	// to the step's full request, in place, when the step's own work starts.
	// SupportsInPlaceCPUResize says whether the cluster's agent advertises the
	// capability; without it "on" schedules every step at its full request.
	// Both are nil on a platform older than the setting.
	CIInPlaceCPUResize       *string `json:"ci_in_place_cpu_resize,omitempty" yaml:"ci_in_place_cpu_resize,omitempty"`
	SupportsInPlaceCPUResize *bool   `json:"supports_in_place_cpu_resize,omitempty" yaml:"supports_in_place_cpu_resize,omitempty"`
	// CIWarmPods is the most warm step pods the cluster's agent keeps running
	// for steps to claim, 0 when warm pods are off. SupportsWarmPods says
	// whether the cluster's agent advertises the capability; without it a
	// non-zero value keeps nothing warm. Both are nil on a platform older than
	// the setting, which is "not reported", never 0.
	CIWarmPods       *int  `json:"ci_warm_pods,omitempty" yaml:"ci_warm_pods,omitempty"`
	SupportsWarmPods *bool `json:"supports_warm_pods,omitempty" yaml:"supports_warm_pods,omitempty"`
	// CIAutomaticSizing is the cluster's automatic sizing mode (off, shadow or
	// on): whether the dispatcher sizes each step from its stage's measured use.
	// The dispatcher does it, not the agent, so no capability goes with it. It
	// is nil on a platform older than the setting, which is "not reported",
	// never "off".
	CIAutomaticSizing *string `json:"ci_automatic_sizing,omitempty" yaml:"ci_automatic_sizing,omitempty"`
	// CIStepPacking is the cluster's step packing mode (off or on): whether a
	// step's pod prefers the CI node that already runs the most pipeline pods.
	// Nil on a platform that predates the setting.
	//
	// SupportsStepPacking says whether the cluster's agent advertises the
	// capability, without which on leaves the choice of node as under off.
	CIStepPacking       *string `json:"ci_step_packing,omitempty" yaml:"ci_step_packing,omitempty"`
	SupportsStepPacking *bool   `json:"supports_step_packing,omitempty" yaml:"supports_step_packing,omitempty"`
	// CIStepScratch is where the scratch of the cluster's pipeline steps lives
	// as stored: node (the node's own disk) or storage_class (a volume of
	// CIStorageClass). It is nil both for a cluster that never chose, which
	// runs as node, and on a platform older than the setting;
	// CIStepScratchStatus tells the two apart, because a platform with the
	// setting always answers it. The status is one of the
	// AgentCIStepScratchStatus values. SupportsStepScratch says whether the
	// cluster's agent advertises the capability; without it storage_class is
	// stored and scratch stays on the node's disk.
	CIStepScratch       *string `json:"ci_step_scratch,omitempty" yaml:"ci_step_scratch,omitempty"`
	CIStepScratchStatus *string `json:"ci_step_scratch_status,omitempty" yaml:"ci_step_scratch_status,omitempty"`
	SupportsStepScratch *bool   `json:"supports_step_scratch,omitempty" yaml:"supports_step_scratch,omitempty"`
	// SupportsPlacementFallback says whether the cluster's agent advertises
	// fallback node groups. Without it the platform sends the agent the
	// primary node group alone. Nil on a platform that predates the setting.
	SupportsPlacementFallback *bool `json:"supports_placement_fallback,omitempty" yaml:"supports_placement_fallback,omitempty"`
}

// The CI worker modes (AgentCISettings.CIWorkerMode).
const (
	AgentCIWorkerModeFixed  = "fixed"
	AgentCIWorkerModeShadow = "shadow"
	AgentCIWorkerModeAuto   = "auto"
)

// AgentCIWorkerCeilingMaximum is the most workers a ceiling may name, and the
// ceiling auto and shadow mode use when none is set.
const AgentCIWorkerCeilingMaximum = 128

// AgentCIAutoWorkers is the newest decision of a cluster's worker count in
// auto or shadow mode. WorkerCount is the count chosen; AllowedWorkerCount the
// ci_worker_count stored when it was chosen (in shadow mode the number set for
// the cluster). RoomSteps is how many steps of StepCPUMillicores and
// StepMemoryBytes (the mean request of the steps in flight when
// IsStepRequestMeasured, a checkout's size otherwise) the CI nodes hold, nodes
// the cluster can still add included; UseBoundSteps how many the measured use
// of recent steps allows, 0 when too few were measured. FloorWorkerCount and
// CeilingWorkerCount bound the count. LimitedBy names what decided it (room,
// use, ceiling, floor or warning), Direction what the decision did, Warnings
// the signals that backed it off, Reason why in one sentence, and RaiseWhen and
// LowerWhen what would move it. LastChangedAt is when the count last moved.
type AgentCIAutoWorkers struct {
	Mode                  string   `json:"mode,omitempty" yaml:"mode,omitempty"`
	WorkerCount           int      `json:"worker_count" yaml:"worker_count"`
	AllowedWorkerCount    int      `json:"allowed_worker_count" yaml:"allowed_worker_count"`
	RoomSteps             int      `json:"room_steps" yaml:"room_steps"`
	UseBoundSteps         int      `json:"use_bound_steps" yaml:"use_bound_steps"`
	FloorWorkerCount      int      `json:"floor_worker_count" yaml:"floor_worker_count"`
	CeilingWorkerCount    int      `json:"ceiling_worker_count" yaml:"ceiling_worker_count"`
	StepCPUMillicores     int64    `json:"step_cpu_millicores" yaml:"step_cpu_millicores"`
	StepMemoryBytes       int64    `json:"step_memory_bytes" yaml:"step_memory_bytes"`
	IsStepRequestMeasured bool     `json:"is_step_request_measured" yaml:"is_step_request_measured"`
	CPUMillicores         int64    `json:"cpu_millicores" yaml:"cpu_millicores"`
	MemoryBytes           int64    `json:"memory_bytes" yaml:"memory_bytes"`
	Nodes                 int      `json:"nodes" yaml:"nodes"`
	GrowthNodes           int      `json:"growth_nodes" yaml:"growth_nodes"`
	LimitedBy             string   `json:"limited_by" yaml:"limited_by"`
	Direction             string   `json:"direction,omitempty" yaml:"direction,omitempty"`
	Warnings              []string `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	Reason                string   `json:"reason,omitempty" yaml:"reason,omitempty"`
	RaiseWhen             string   `json:"raise_when,omitempty" yaml:"raise_when,omitempty"`
	LowerWhen             string   `json:"lower_when,omitempty" yaml:"lower_when,omitempty"`
	LastChangedAt         string   `json:"last_changed_at,omitempty" yaml:"last_changed_at,omitempty"`
	LastWarningAt         string   `json:"last_warning_at,omitempty" yaml:"last_warning_at,omitempty"`
	PinnedBound           string   `json:"pinned_bound,omitempty" yaml:"pinned_bound,omitempty"`
	PinnedSince           string   `json:"pinned_since,omitempty" yaml:"pinned_since,omitempty"`
	DerivedAt             string   `json:"derived_at" yaml:"derived_at"`
}

// The verdicts of ci_node_local_storage: why a new run's workspace is kept
// where it is. in_effect keeps it on the disk of the run's node, because the
// cluster has no StorageClass Ankra may use that creates volumes;
// agent_unsupported is that same cluster with an agent that cannot do it, so
// the workspace gets no volume; storage_class_set uses the class a person
// named; default_storage_class leaves it to the cluster's default class; and
// unknown is a cluster whose StorageClasses the platform has not read.
const (
	AgentCINodeLocalStorageInEffect            = "in_effect"
	AgentCINodeLocalStorageAgentUnsupported    = "agent_unsupported"
	AgentCINodeLocalStorageStorageClassSet     = "storage_class_set"
	AgentCINodeLocalStorageDefaultStorageClass = "default_storage_class"
	AgentCINodeLocalStorageUnknown             = "unknown"
)

// The run reservation modes. off computes nothing (every cluster's default),
// shadow computes and records each run's reservation without holding any
// capacity, and on asks the cluster's agent to hold it.
const (
	AgentCIRunReservationOff    = "off"
	AgentCIRunReservationShadow = "shadow"
	AgentCIRunReservationOn     = "on"
)

// AgentCIRunReservationModes lists the modes in the order help text and
// refusals name them.
var AgentCIRunReservationModes = []string{
	AgentCIRunReservationOff, AgentCIRunReservationShadow, AgentCIRunReservationOn,
}

// The image pre-pull modes. off sends nothing and removes a pre-pull the
// agent kept (every cluster's default); on asks the cluster's agent to keep
// the platform's step images pulled.
const (
	AgentCIImagePrepullOff = "off"
	AgentCIImagePrepullOn  = "on"
)

// AgentCIImagePrepullModes lists the modes in the order help text and
// refusals name them.
var AgentCIImagePrepullModes = []string{AgentCIImagePrepullOff, AgentCIImagePrepullOn}

// The node-local cache modes. off restores every cache archive from the
// vault (every cluster's default); on has each CI node keep a read-through
// cache of the archives that steps restore from first.
const (
	AgentCINodeLocalCacheOff = "off"
	AgentCINodeLocalCacheOn  = "on"
)

// AgentCINodeLocalCacheModes lists the modes in the order help text and
// refusals name them.
var AgentCINodeLocalCacheModes = []string{AgentCINodeLocalCacheOff, AgentCINodeLocalCacheOn}

// The in-place CPU resize modes. off schedules each step's pod at its full
// CPU request (every cluster's default); on starts it low and raises it in
// place when the step's own work starts.
const (
	AgentCIInPlaceCPUResizeOff = "off"
	AgentCIInPlaceCPUResizeOn  = "on"
)

// AgentCIInPlaceCPUResizeModes lists the modes in the order help text and
// refusals name them.
var AgentCIInPlaceCPUResizeModes = []string{AgentCIInPlaceCPUResizeOff, AgentCIInPlaceCPUResizeOn}

// The warm pod bounds. 0 (every cluster's default) keeps no warm step pod and
// has the agent delete any it kept; above 0 is the most warm pods it holds.
const (
	AgentCIWarmPodsMinimum = 0
	AgentCIWarmPodsMaximum = 128
)

// The automatic sizing modes. off computes nothing (every cluster's default),
// shadow records on each dispatched step the size its stage's measured use
// would give it without changing the pod, and on lowers each step's CPU
// request to that size, never below a minimum and never above what the step
// declares, and raises its memory after it was killed for memory.
const (
	AgentCIAutomaticSizingOff    = "off"
	AgentCIAutomaticSizingShadow = "shadow"
	AgentCIAutomaticSizingOn     = "on"
)

// AgentCIAutomaticSizingModes lists the modes in the order help text and
// refusals name them.
var AgentCIAutomaticSizingModes = []string{
	AgentCIAutomaticSizingOff, AgentCIAutomaticSizingShadow, AgentCIAutomaticSizingOn,
}

// The step packing modes. on (every cluster's default) has a step's pod prefer
// the CI node that already runs the most pipeline pods; off leaves each step's
// node to the Kubernetes scheduler.
const (
	AgentCIStepPackingOff = "off"
	AgentCIStepPackingOn  = "on"
)

// AgentCIStepPackingModes lists the modes in the order help text and refusals
// name them.
var AgentCIStepPackingModes = []string{AgentCIStepPackingOff, AgentCIStepPackingOn}

// The step scratch modes. node (every cluster's default) keeps a step's scratch
// (build layers, scanner databases, temporary files) on the disk of the node it
// runs on; storage_class puts it on a volume of the cluster's CI storage class.
const (
	AgentCIStepScratchNode         = "node"
	AgentCIStepScratchStorageClass = "storage_class"
)

// The answers of ci_step_scratch_status. node and requested are the two in
// which steps run: on the node's disk, or on the storage class as asked.
// agent_unsupported runs them on the node's disk although storage_class is
// stored, and under each of the four storage class answers the agent refuses
// every step.
const (
	AgentCIStepScratchStatusNode                      = "node"
	AgentCIStepScratchStatusRequested                 = "requested"
	AgentCIStepScratchStatusAgentUnsupported          = "agent_unsupported"
	AgentCIStepScratchStatusNoStorageClass            = "no_storage_class"
	AgentCIStepScratchStatusNodeLocalStorageClass     = "node_local_storage_class"
	AgentCIStepScratchStatusNoProvisionerStorageClass = "no_provisioner_storage_class"
	AgentCIStepScratchStatusRetainStorageClass        = "retain_storage_class"
)

// The step workspaces modes. off runs every pipeline on one shared volume
// (every cluster's default), shadow still does and records the mode each
// per_step run would have taken under on, and on gives each step of a per_step
// run a workspace of its own.
const (
	AgentCIStepWorkspacesOff    = "off"
	AgentCIStepWorkspacesShadow = "shadow"
	AgentCIStepWorkspacesOn     = "on"
)

// AgentCIStepWorkspacesModes lists the modes in the order help text and
// refusals name them.
var AgentCIStepWorkspacesModes = []string{
	AgentCIStepWorkspacesOff, AgentCIStepWorkspacesShadow, AgentCIStepWorkspacesOn,
}

// AgentCIBuildAppArmorManaged is the reserved build AppArmor profile value
// that asks the cluster's agent to ship, load and route the profile itself,
// rather than naming one an operator installed on the nodes.
// AgentCIBuildAppArmorManagedProfile is the profile name the agent loads on
// the nodes and renders on the build pod.
const (
	AgentCIBuildAppArmorManaged        = "ankra-managed"
	AgentCIBuildAppArmorManagedProfile = "ankra-managed-rootless-buildkit"
)

// AgentCIBuildAppArmorManagedStatus is what the last build that carried the
// Ankra-managed profile reported: the profile and its version (the first 12
// hex characters of the profile text's sha256), how many nodes builds can run
// on and on how many the profile is loaded, and the nodes themselves (capped
// by the agent, so the counts are exact and the list may not be). ReportedAt
// is when the platform recorded the report.
type AgentCIBuildAppArmorManagedStatus struct {
	Profile        string                            `json:"profile" yaml:"profile"`
	ProfileVersion string                            `json:"profile_version" yaml:"profile_version"`
	NodesDesired   int                               `json:"nodes_desired" yaml:"nodes_desired"`
	NodesLoaded    int                               `json:"nodes_loaded" yaml:"nodes_loaded"`
	Nodes          []AgentCIBuildAppArmorManagedNode `json:"nodes" yaml:"nodes"`
	ReportedAt     string                            `json:"reported_at,omitempty" yaml:"reported_at,omitempty"`
}

// AgentCIBuildAppArmorManagedNode is one node the managed profile should be
// loaded on, and when it is not, the agent's short reason.
type AgentCIBuildAppArmorManagedNode struct {
	Name    string `json:"name" yaml:"name"`
	Loaded  bool   `json:"loaded" yaml:"loaded"`
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

// The placement modes: required pins every pipeline pod to the selected
// nodes, preferred favours them and lets pods run elsewhere when they have no
// room. Both carry the tolerations.
const (
	AgentCIPlacementModeRequired  = "required"
	AgentCIPlacementModePreferred = "preferred"
)

// AgentCIPlacement is the cluster-level CI placement every pipeline pod
// carries - step pods, their cache and artifact helpers, and image builds.
// NodeGroup is the node group it was set from, when one was named; the
// platform resolves it into NodeSelector and Tolerations, which are what the
// pods carry.
type AgentCIPlacement struct {
	NodeGroup    string                       `json:"node_group,omitempty" yaml:"node_group,omitempty"`
	NodeSelector map[string]string            `json:"node_selector,omitempty" yaml:"node_selector,omitempty"`
	Tolerations  []AgentCIPlacementToleration `json:"tolerations,omitempty" yaml:"tolerations,omitempty"`
	Mode         string                       `json:"mode,omitempty" yaml:"mode,omitempty"`
	// FallbackNodeGroups is the node groups, in order, pipeline pods may run
	// on when NodeGroup cannot add a node. Empty when the placement names
	// none, or on a platform that predates the setting.
	FallbackNodeGroups []string `json:"fallback_node_groups,omitempty" yaml:"fallback_node_groups,omitempty"`
}

// AgentCIPlacementToleration is one taint every pipeline pod tolerates.
type AgentCIPlacementToleration struct {
	Key      string `json:"key" yaml:"key"`
	Operator string `json:"operator,omitempty" yaml:"operator,omitempty"`
	Value    string `json:"value,omitempty" yaml:"value,omitempty"`
	Effect   string `json:"effect" yaml:"effect"`
}

// AgentCISettingsUpdate is a partial write: a nil member is left out of the
// body entirely and the platform keeps the value it has, so setting the
// worker count never silently resets the storage class.
//
// Both members are pointers rather than plain values precisely because zero
// is meaningful on this surface - 0 workers disables the pipeline-step
// scheduler and an empty storage class means "the cluster default" - and
// `omitempty` on a pointer only drops a nil one, so a pointer to 0 or to ""
// is still sent.
//
// The placement is written whole: CIPlacement replaces the stored one, and
// ClearPlacement sends null, which removes it. Neither leaves it untouched.
//
// CIRunReservation, CIImagePrepull and CIBuildAppArmorProfile are sent only
// when named; a pointer to "" clears the profile. Like the
// placement they ride the next step's payload rather than the agent's release,
// so a write naming nothing else re-renders nothing.
//
// CIStepWorkspaces is sent only when named too. The dispatcher reads it at a
// run's first step and the agent's release never carries it, so a write naming
// nothing else re-renders nothing either.
//
// CINodeLocalCache, CIInPlaceCPUResize, CIStepPacking and CIStepScratch are sent
// only when named. Each rides the next step's payload, so a write naming nothing else re-renders nothing.
//
// CIWarmPods and CIAutomaticSizing are sent only when named. The dispatcher
// reads both at every dispatch, so a write naming nothing else re-renders
// nothing either. CIWarmPods is a pointer because 0 is meaningful: it turns
// warm pods off.
//
// AnkraWorkspaceStorageClass is sent only when named, and a pointer to ""
// returns the cluster's Ankra Workspaces to inheriting the CI storage class. No
// pipeline step and no release carries it: an Ankra Workspace reads it at its
// next use.
//
// CIWorkerMode is sent only when named. auto has the platform keep the
// worker count in step with the room the cluster's CI nodes have, and the
// platform refuses it beside a worker count; shadow keeps the count and
// records what auto would choose; a write that names only a count stores
// fixed. CIWorkerCeiling is the most auto or shadow may choose, and a pointer
// to 0 clears it. Neither is rendered into the release: the agent takes each
// decided count off its job pull.
type AgentCISettingsUpdate struct {
	CIWorkerCount    *int
	CIStorageClass   *string
	CIPlacement      *AgentCIPlacement
	ClearPlacement   bool
	CIRunReservation *string
	CIImagePrepull   *string
	// CIBuildAppArmorProfile is documented on the type.
	CIBuildAppArmorProfile *string
	// CIStepWorkspaces is documented on the type.
	CIStepWorkspaces *string
	// AnkraWorkspaceStorageClass is documented on the type.
	AnkraWorkspaceStorageClass *string
	// CIWorkerMode is documented on the type.
	CIWorkerMode *string
	// CIWorkerCeiling is documented on the type.
	CIWorkerCeiling *int
	// CINodeLocalCache is documented on the type.
	CINodeLocalCache *string
	// CIInPlaceCPUResize is documented on the type.
	CIInPlaceCPUResize *string
	// CIWarmPods is documented on the type.
	CIWarmPods *int
	// CIAutomaticSizing is documented on the type.
	CIAutomaticSizing *string
	// CIStepPacking is documented on the type.
	CIStepPacking *string
	// CIStepScratch is documented on the type.
	CIStepScratch *string
}

// NamesChartSetting reports whether the write names a setting rendered into
// the agent's release (the worker count or the storage class). A write that
// names only the placement or the run reservation publishes nothing to the
// agent, and the apply state the platform answers it with describes the
// release as it already was.
func (update AgentCISettingsUpdate) NamesChartSetting() bool {
	return update.CIWorkerCount != nil || update.CIStorageClass != nil
}

// NamesStepPayloadSetting reports whether the write names a setting the
// platform carries on each pipeline step's payload or reads at a run's first
// step, which reaches the cluster with the next step dispatched.
func (update AgentCISettingsUpdate) NamesStepPayloadSetting() bool {
	return update.CIPlacement != nil || update.ClearPlacement || update.CIRunReservation != nil ||
		update.CIImagePrepull != nil || update.CIBuildAppArmorProfile != nil || update.CIStepWorkspaces != nil ||
		update.CINodeLocalCache != nil || update.CIInPlaceCPUResize != nil || update.CIWarmPods != nil ||
		update.CIAutomaticSizing != nil || update.CIStepPacking != nil || update.CIStepScratch != nil
}

// MarshalJSON renders the partial body: only the named members, and
// ci_placement as null when the write clears it - the one member whose null
// means something, which a struct tag cannot express.
func (update AgentCISettingsUpdate) MarshalJSON() ([]byte, error) {
	body := map[string]any{}
	if update.CIWorkerCount != nil {
		body["ci_worker_count"] = *update.CIWorkerCount
	}
	if update.CIStorageClass != nil {
		body["ci_storage_class"] = *update.CIStorageClass
	}
	if update.ClearPlacement {
		body["ci_placement"] = nil
	} else if update.CIPlacement != nil {
		body["ci_placement"] = update.CIPlacement
	}
	if update.CIRunReservation != nil {
		body["ci_run_reservation"] = *update.CIRunReservation
	}
	if update.CIImagePrepull != nil {
		body["ci_image_prepull"] = *update.CIImagePrepull
	}
	if update.CIBuildAppArmorProfile != nil {
		body["ci_build_apparmor_profile"] = *update.CIBuildAppArmorProfile
	}
	if update.CIStepWorkspaces != nil {
		body["ci_step_workspaces"] = *update.CIStepWorkspaces
	}
	if update.AnkraWorkspaceStorageClass != nil {
		body["ankra_workspace_storage_class"] = *update.AnkraWorkspaceStorageClass
	}
	if update.CIWorkerMode != nil {
		body["ci_worker_mode"] = *update.CIWorkerMode
	}
	if update.CIWorkerCeiling != nil {
		body["ci_worker_ceiling"] = *update.CIWorkerCeiling
	}
	if update.CINodeLocalCache != nil {
		body["ci_node_local_cache"] = *update.CINodeLocalCache
	}
	if update.CIInPlaceCPUResize != nil {
		body["ci_in_place_cpu_resize"] = *update.CIInPlaceCPUResize
	}
	if update.CIWarmPods != nil {
		body["ci_warm_pods"] = *update.CIWarmPods
	}
	if update.CIAutomaticSizing != nil {
		body["ci_automatic_sizing"] = *update.CIAutomaticSizing
	}
	if update.CIStepPacking != nil {
		body["ci_step_packing"] = *update.CIStepPacking
	}
	if update.CIStepScratch != nil {
		body["ci_step_scratch"] = *update.CIStepScratch
	}
	return json.Marshal(body)
}

// agentCISettingsURL builds the settings URL for one cluster. The id is
// escaped because it reaches the client straight from --cluster resolution.
func agentCISettingsURL(baseURL string, clusterID string) string {
	return fmt.Sprintf("%s/api/v1/org/clusters/%s/agent/ci-settings", baseURL, url.PathEscape(clusterID))
}

// GetAgentCISettings reads one cluster's stored agent CI settings.
func (c *Client) GetAgentCISettings(ctx context.Context, clusterID string) (*AgentCISettings, error) {
	var settings AgentCISettings
	if getError := c.sendJSONContext(ctx, http.MethodGet,
		agentCISettingsURL(c.BaseURL, clusterID), nil, &settings); getError != nil {
		return nil, getError
	}
	return &settings, nil
}

// UpdateAgentCISettings stores a partial change to one cluster's agent CI
// settings and returns the resulting state, including how the platform
// applied it.
//
// The platform owns the vocabulary this write is validated against - the
// worker range and the storage class's DNS-1123 shape - so a rejected value
// comes back as the server's own 422 detail rather than a message this
// client invents and then has to keep in step.
func (c *Client) UpdateAgentCISettings(ctx context.Context, clusterID string,
	update AgentCISettingsUpdate) (*AgentCISettings, error) {
	var settings AgentCISettings
	if putError := c.sendJSONContext(ctx, http.MethodPut,
		agentCISettingsURL(c.BaseURL, clusterID), update, &settings); putError != nil {
		return nil, putError
	}
	return &settings, nil
}
