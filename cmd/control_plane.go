package cmd

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

type controlPlaneOps struct {
	provider        string
	get             func(clusterID string) (*client.ControlPlaneInfo, error)
	setCount        func(clusterID string, count int) (*client.ChangeControlPlaneCountResult, error)
	setInstanceType func(clusterID, instanceType string, options client.ControlPlaneInstanceTypeOptions) (*client.ChangeControlPlaneInstanceTypeResult, error)
}

func hetznerControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "hetzner",
		get:             apiClient.GetHetznerControlPlane,
		setCount:        apiClient.ChangeHetznerControlPlaneCount,
		setInstanceType: apiClient.ChangeHetznerControlPlaneInstanceType,
	}
}

func ovhControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "ovh",
		get:             apiClient.GetOvhControlPlane,
		setCount:        apiClient.ChangeOvhControlPlaneCount,
		setInstanceType: apiClient.ChangeOvhControlPlaneInstanceType,
	}
}

func upcloudControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "upcloud",
		get:             apiClient.GetUpcloudControlPlane,
		setCount:        apiClient.ChangeUpcloudControlPlaneCount,
		setInstanceType: apiClient.ChangeUpcloudControlPlaneInstanceType,
	}
}

func digitaloceanControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "digitalocean",
		get:             apiClient.GetDigitaloceanControlPlane,
		setCount:        apiClient.ChangeDigitaloceanControlPlaneCount,
		setInstanceType: apiClient.ChangeDigitaloceanControlPlaneInstanceType,
	}
}

func scalewayControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "scaleway",
		get:             apiClient.GetScalewayControlPlane,
		setCount:        apiClient.ChangeScalewayControlPlaneCount,
		setInstanceType: apiClient.ChangeScalewayControlPlaneInstanceType,
	}
}

func ankraCloudControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "ankracloud",
		get:             apiClient.GetAnkraCloudControlPlane,
		setCount:        apiClient.ChangeAnkraCloudControlPlaneCount,
		setInstanceType: apiClient.ChangeAnkraCloudControlPlaneInstanceType,
	}
}

func awsControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "aws",
		get:             apiClient.GetAwsControlPlane,
		setCount:        apiClient.ChangeAwsControlPlaneCount,
		setInstanceType: apiClient.ChangeAwsControlPlaneInstanceType,
	}
}

func proxmoxControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "proxmox",
		get:             apiClient.GetProxmoxControlPlane,
		setCount:        apiClient.ChangeProxmoxControlPlaneCount,
		setInstanceType: apiClient.ChangeProxmoxControlPlaneInstanceType,
	}
}

func morpheusControlPlaneOps() controlPlaneOps {
	return controlPlaneOps{
		provider:        "morpheus",
		get:             apiClient.GetMorpheusControlPlane,
		setCount:        apiClient.ChangeMorpheusControlPlaneCount,
		setInstanceType: apiClient.ChangeMorpheusControlPlaneInstanceType,
	}
}

func runControlPlaneGet(cmd *cobra.Command, opsFn func() controlPlaneOps, clusterID string) error {
	ops := opsFn()
	info, err := ops.get(clusterID)
	if err != nil {
		return err
	}
	if handled, err := renderStructured(cmd, info); err != nil {
		return err
	} else if handled {
		return nil
	}
	fmt.Printf("Control plane (%s)\n", ops.provider)
	fmt.Printf("  Count:            %d\n", info.Count)
	fmt.Printf("  Instance type:    %s\n", info.InstanceType)
	if len(info.SupportedCounts) > 0 {
		fmt.Printf("  Supported counts: %v\n", info.SupportedCounts)
	}
	// A server that answers the two controls separately gets them rendered
	// separately. Collapsing them back into one "Editable" line is what told
	// operators to stop a cluster to change an instance type that could be
	// rolled live.
	if info.CountChange != nil || info.InstanceTypeChange != nil {
		printControlPlaneChange("Change count", info.CountChange)
		printControlPlaneChange("Change type", info.InstanceTypeChange)
		return nil
	}
	fmt.Printf("  Editable:         %t\n", info.CanChange)
	if info.Reason != nil && *info.Reason != "" {
		fmt.Printf("  Note:             %s\n", *info.Reason)
	}
	return nil
}

// printControlPlaneChange renders one control's answer. The lane is worth
// naming: rolling is a live, one-controller-at-a-time resize that needs no
// maintenance window, live_with_api_downtime resizes the only controller of a
// running cluster in place and takes the Kubernetes API down while it reboots,
// and offline only takes effect at the next start.
func printControlPlaneChange(label string, change *client.ControlPlaneChangeCapability) {
	if change == nil {
		return
	}
	var answer string
	switch {
	case change.Allowed && change.Mode == client.ControlPlaneChangeModeRolling:
		answer = "yes - live, one controller at a time"
	case change.Allowed && change.Mode == client.ControlPlaneChangeModeLiveWithAPIDowntime:
		answer = "yes - live with a few minutes of API downtime (single controller)"
	case change.Allowed && change.Mode == client.ControlPlaneChangeModeOffline:
		answer = "yes - applied at the next start"
	case change.Allowed:
		answer = "yes"
	case change.Reason != nil && *change.Reason != "":
		answer = "no - " + *change.Reason
	default:
		answer = "no"
	}
	fmt.Printf("  %-18s%s\n", label+":", answer)
	// The downtime lane is allowed, but only behind an explicit acceptance;
	// the platform's reason is what says what the downtime means, so it is
	// shown under the answer rather than dropped because the answer is yes.
	if change.Allowed && change.Mode == client.ControlPlaneChangeModeLiveWithAPIDowntime &&
		change.Reason != nil && *change.Reason != "" {
		fmt.Printf("  %-18s%s\n", "", *change.Reason)
	}
}

func runControlPlaneSetCount(cmd *cobra.Command, opsFn func() controlPlaneOps, clusterID string, count int) error {
	ops := opsFn()
	res, err := ops.setCount(clusterID, count)
	if err != nil {
		return err
	}
	if handled, err := renderStructured(cmd, res); err != nil {
		return err
	} else if handled {
		return nil
	}
	if res.PreviousCount == res.NewCount {
		fmt.Printf("The control plane already has %d controller(s). Nothing to apply.\n", res.NewCount)
		return nil
	}
	fmt.Printf("Control plane count changed from %d to %d.\n", res.PreviousCount, res.NewCount)
	// Only the offline lane leaves work for the next start. A rolling change
	// joins the new controllers to the running cluster now, and telling the
	// operator to start it would be an instruction to stop it first.
	if res.Mode == client.ControlPlaneChangeModeRolling {
		fmt.Println("The cluster is running, so the new controllers are joining it now.")
		if res.OperationID != nil && *res.OperationID != "" {
			fmt.Printf("Operation: %s\n", *res.OperationID)
		}
		return nil
	}
	fmt.Println("Start the cluster to apply.")
	return nil
}

// acceptAPIDowntimeFlag accepts that resizing the only controller of a running
// cluster takes the Kubernetes API down for a few minutes (accept_api_downtime
// on the wire). It is off by default and applies to the one request.
const acceptAPIDowntimeFlag = "accept-api-downtime"

const acceptAPIDowntimeUsage = "Accept that resizing the only controller of a running cluster takes the " +
	"Kubernetes API down for a few minutes while it reboots on the new type. Required for that resize; " +
	"has no effect on a stopped cluster or one with three controllers"

// controlPlaneAPIDowntimeHelp is the Long-help paragraph for
// --accept-api-downtime.
const controlPlaneAPIDowntimeHelp = `A running cluster with a single controller can be resized in place where the
platform supports it, but the Kubernetes API is down for a few minutes while
that server reboots on the new type. Workloads on the workers keep running;
kubectl, deploys, the Ankra agent and controllers pause until it is back. That
resize needs --accept-api-downtime: without it the command refuses before
sending anything. Scale the control plane to three controllers first for a
resize without downtime, or stop the cluster and resize it offline.`

// instanceTypeOptionsFromFlags reads --force-drain and --accept-api-downtime.
// A command without either flag gets the zero value, which sends neither.
func instanceTypeOptionsFromFlags(command *cobra.Command) client.ControlPlaneInstanceTypeOptions {
	acceptAPIDowntime, _ := command.Flags().GetBool(acceptAPIDowntimeFlag)
	return client.ControlPlaneInstanceTypeOptions{
		ForceDrain:        drainOptionsFromFlags(command).ForceDrain,
		AcceptAPIDowntime: acceptAPIDowntime,
	}
}

// apiDowntimeRefusal is the local refusal of a single-controller live resize
// that was not accepted. It names what stops and what keeps running, so the
// operator can decide rather than only learn which flag to add.
func apiDowntimeRefusal(provider, clusterID string) error {
	return withExitCode(exitUsage, fmt.Errorf(`this cluster has one control plane, so resizing it takes the Kubernetes API down for a few minutes while the server reboots on the new type.
Workloads on the workers keep running, but kubectl, deploys, the Ankra agent and controllers pause until it is back.
Re-run with --%s to proceed, or scale to 3 controllers first for a resize without downtime:
  ankra cluster %s control-plane set-count %s 3`, acceptAPIDowntimeFlag, provider, clusterID))
}

// runControlPlaneSetInstanceType sends the instance-type change with the
// command's --force-drain and --accept-api-downtime; a command without them
// sends neither.
//
// Without --accept-api-downtime it first asks the platform which lane the
// change would take, and refuses locally - nothing sent - when the lane on
// offer takes the Kubernetes API down. If that read fails it does not guess: the request
// goes out as given and the platform's own refusal (a 409) explains.
func runControlPlaneSetInstanceType(cmd *cobra.Command, opsFn func() controlPlaneOps, clusterID, instanceType string) error {
	ops := opsFn()
	if checkError := checkInstanceType(cmd, ops.provider, clusterID, instanceType); checkError != nil {
		return checkError
	}
	options := instanceTypeOptionsFromFlags(cmd)
	if !options.AcceptAPIDowntime && ops.get != nil {
		// Only a lane that is on offer is refused here. A disallowed answer
		// that still names this mode (a resize already running, say) goes to
		// the platform, whose refusal says why; telling the operator to add
		// the flag would send them round a loop that cannot succeed.
		if info, getError := ops.get(clusterID); getError == nil && info != nil && info.InstanceTypeChange != nil &&
			info.InstanceTypeChange.Allowed &&
			info.InstanceTypeChange.Mode == client.ControlPlaneChangeModeLiveWithAPIDowntime {
			return apiDowntimeRefusal(ops.provider, clusterID)
		}
	}
	res, err := ops.setInstanceType(clusterID, instanceType, options)
	if err != nil {
		return err
	}
	if handled, err := renderStructured(cmd, res); err != nil {
		return err
	} else if handled {
		return nil
	}
	// Zero controllers updated means nothing was staged and nothing dispatched,
	// whatever the two type names say. "changed from X to Y. 0 controller(s)
	// updated. Start the cluster to apply." describes work that will not
	// happen, so the count decides, not the comparison.
	if res.Updated == 0 {
		if res.PreviousInstanceType == res.NewInstanceType {
			fmt.Printf("Controller instance type is already '%s'. Nothing to apply.\n", res.NewInstanceType)
			return nil
		}
		fmt.Printf("No controllers were updated. The instance type is still '%s'.\n", res.PreviousInstanceType)
		return nil
	}
	fmt.Printf("Controller instance type changed from '%s' to '%s'. %d controller(s) updated.\n",
		res.PreviousInstanceType, res.NewInstanceType, res.Updated)
	// Only the offline lane leaves work for the next start. On the rolling lane
	// the resize has already been dispatched against a running cluster, and
	// telling the operator to start it would be an instruction to stop it first.
	if res.Mode == client.ControlPlaneChangeModeRolling {
		fmt.Println("The cluster is running, so the controllers are being resized one at a time.")
		if res.OperationID != nil && *res.OperationID != "" {
			fmt.Printf("Operation: %s\n", *res.OperationID)
		}
		return nil
	}
	if res.Mode == client.ControlPlaneChangeModeLiveWithAPIDowntime {
		fmt.Println("The cluster is running, so its only controller is being resized in place. " +
			"The Kubernetes API will be unavailable for a few minutes while it reboots on the new type.")
		if res.OperationID != nil && *res.OperationID != "" {
			fmt.Printf("Operation: %s\n", *res.OperationID)
		}
		return nil
	}
	fmt.Println("Start the cluster to apply.")
	return nil
}

// proxmoxControlPlaneProvider is the display name newControlPlaneCmd gets for
// Proxmox VE.
const proxmoxControlPlaneProvider = "Proxmox VE"

// fiveControlPlaneProviders are the providers, by the display name
// newControlPlaneCmd gets, whose create takes at most five controllers. Every
// other provider's create takes up to nine.
var fiveControlPlaneProviders = map[string]bool{
	"Hetzner":                   true,
	proxmoxControlPlaneProvider: true,
	"HPE Morpheus":              true,
}

// controlPlaneSupportedCounts is the controller counts the platform accepts
// for a provider, and how to say them: every odd count up to the most
// controllers its create takes, since etcd needs an odd number of voting
// members. A count change used to stop at 3 (5 on Proxmox VE) while a create
// went to 9, so a cluster created with five controllers could never change
// its count.
func controlPlaneSupportedCounts(provider string) ([]int, string) {
	if fiveControlPlaneProviders[provider] {
		return []int{1, 3, 5}, "1, 3 or 5"
	}
	return []int{1, 3, 5, 7, 9}, "1, 3, 5, 7 or 9"
}

// setInstanceTypeLong says where an instance type that does not exist is
// actually caught. The platform stores the name as given and does not check it
// against the provider's catalog, so the provider is the first thing to reject
// it - and on the offline lane the provider only sees it at the next start,
// with the cluster already stopped. Naming the catalog command is the one
// chance to check a name before that point. It then explains --force-drain,
// which only the rolling lane reads.
//
// catalogCommand is the provider's own listing command, without the leading
// "ankra cluster", and empty for the providers that have none.
func setInstanceTypeLong(provider, catalogCommand string) string {
	long := fmt.Sprintf(`Change the instance type of every controller in a %s cluster.

The instance type is stored as given; it is not checked against %s's catalog.
A name that does not exist is rejected by %s itself, which on a stopped
cluster is at the next start - after this command has already reported
success.`, provider, provider, provider)
	catalog, known := instanceTypeCatalogForProvider(provider)
	if known && catalog.read == nil && catalog.numericID {
		long = fmt.Sprintf(`Change the instance type of every controller in a %s cluster.

%s sizes a controller by %s, an integer, not by the plan's name: a value
that is not one is refused before anything is sent. The ID is not yet checked
against the cluster's catalog, so one the cluster cannot use is rejected by
%s itself, which on a stopped cluster is at the next start - after this
command has already reported success.`, provider, provider, catalog.noun, provider)
	}
	if known && catalog.read != nil {
		long = fmt.Sprintf(`Change the instance type of every controller in a %s cluster.

The CLI checks the %s against %s's catalog for the cluster before sending
anything, and refuses one it does not offer, naming the near matches. The
platform stores the value as given, so one sent with --%s (for when the
catalog cannot be read) that does not exist is rejected by %s itself, which on
a stopped cluster is at the next start - after this command has already
reported success.`, provider, catalog.noun, provider, skipTypeCheckFlag, provider)
		if catalog.numericID {
			long += fmt.Sprintf("\n\n%s sizes a controller by %s, an integer, not by the plan's name.", provider, catalog.noun)
		}
	}
	long += "\n\n" + controlPlaneForceDrainHelp
	long += "\n\n" + controlPlaneAPIDowntimeHelp
	if catalogCommand != "" {
		long += fmt.Sprintf("\n\nList the instance types that do exist with:\n  ankra cluster %s", catalogCommand)
	}
	return long
}

func newControlPlaneCmd(opsFn func() controlPlaneOps, provider, catalogCommand string) *cobra.Command {
	supportedCounts, supportedCountsText := controlPlaneSupportedCounts(provider)
	cmd := &cobra.Command{
		Use:   "control-plane",
		Short: fmt.Sprintf("Manage the control plane for a %s cluster", provider),
		Long: fmt.Sprintf(`Inspect and change the control plane configuration. The controller count
is %s: etcd needs an odd number of voting members for quorum, and the
highest count is the most controllers a create takes on %s.

Growing the control plane may happen live on a running cluster: the new
controllers join it one at a time, keeping the Kubernetes API up. The platform
can refuse a live change (an operation already in flight, controllers still
reconciling, a configuration that pins the API to one controller), and says
why. Reducing it is applied offline: stop the cluster (its state is
preserved), change the count, then start it. On a stopped cluster either
change applies at the next start.

The instance type can also be changed on a running cluster that has three
controllers: they are then resized one at a time, keeping the Kubernetes API
up. With a single controller, resizing the only controller takes the API down
for a few minutes while it reboots: where the platform supports that live
resize it needs --accept-api-downtime, otherwise it needs a stopped cluster.

Run "control-plane get" to see which of the two is available right now.`, supportedCountsText, provider),
	}

	getCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "get <cluster_id|name>",
		Short: "Show the current control plane configuration",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clusterID, resolveError := resolveClusterArg(args[0])
			if resolveError != nil {
				return resolveError
			}
			return runControlPlaneGet(cmd, opsFn, clusterID)
		},
	})

	setCountCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "set-count <cluster_id|name> <count>",
		Short: fmt.Sprintf("Change the controller count (%s)", supportedCountsText),
		Long: fmt.Sprintf(`Change the number of controllers (%s; etcd needs an odd number of
voting members for quorum).

On a running cluster growing the count may happen live: the new controllers
join one at a time and the command prints the operation to follow, unless the
platform refuses the live change and says why. Reducing it is
refused on a running cluster; stop the cluster (its state is preserved),
change the count, then start it. On a stopped cluster the change applies at
the next start.

Run "control-plane get" to see whether a count change is possible right now.`, supportedCountsText),
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			count, err := strconv.Atoi(args[1])
			if err != nil {
				return withExitCode(exitUsage, fmt.Errorf("invalid count: %w", err))
			}
			if !slices.Contains(supportedCounts, count) {
				return withExitCode(exitUsage, fmt.Errorf("count must be %s (etcd quorum)", supportedCountsText))
			}
			clusterID, resolveError := resolveClusterArg(args[0])
			if resolveError != nil {
				return resolveError
			}
			return runControlPlaneSetCount(cmd, opsFn, clusterID, count)
		},
	})

	setInstanceTypeCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "set-instance-type <cluster_id|name> <instance_type>",
		Short: "Change the controller instance type",
		Long:  setInstanceTypeLong(provider, catalogCommand),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clusterID, resolveError := resolveClusterArg(args[0])
			if resolveError != nil {
				return resolveError
			}
			return runControlPlaneSetInstanceType(cmd, opsFn, clusterID, args[1])
		},
	})

	if catalog, known := instanceTypeCatalogForProvider(provider); known && catalog.read != nil {
		registerSkipTypeCheckFlag(setInstanceTypeCmd)
	}
	registerForceDrainFlag(setInstanceTypeCmd, forceDrainControlPlaneResizeUsage)
	setInstanceTypeCmd.Flags().Bool(acceptAPIDowntimeFlag, false, acceptAPIDowntimeUsage)
	registerStructuredOutputFlags(getCmd, setCountCmd, setInstanceTypeCmd)
	cmd.AddCommand(getCmd, setCountCmd, setInstanceTypeCmd)
	return cmd
}

func init() {
	// The third argument is the provider's own instance-type listing command,
	// with the flags it needs: OVH lists a credential's flavors per region,
	// and UpCloud lists the plans under the cluster's own credential.
	hetznerCmd.AddCommand(newControlPlaneCmd(hetznerControlPlaneOps, "Hetzner", "hetzner server-types"))
	ovhCmd.AddCommand(newControlPlaneCmd(ovhControlPlaneOps, "OVH", "ovh flavors --credential-id <id> --region <region>"))
	upcloudCmd.AddCommand(newControlPlaneCmd(upcloudControlPlaneOps, "UpCloud", "upcloud plans --cluster <cluster_id|name>"))
	digitaloceanCmd.AddCommand(newControlPlaneCmd(digitaloceanControlPlaneOps, "DigitalOcean", "digitalocean sizes"))
	proxmoxCmd.AddCommand(newControlPlaneCmd(proxmoxControlPlaneOps, proxmoxControlPlaneProvider, "proxmox sizes"))
	morpheusCmd.AddCommand(newControlPlaneCmd(morpheusControlPlaneOps, "HPE Morpheus", "morpheus plans"))
}
