package cmd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// defaultBastionDiagnoseTimeout bounds the client's wait for the diagnose
// endpoint. The platform waits up to two minutes for the SSH job's report
// before handing back the operation handle with completed=false, so the
// client budget has to sit above that or it would cancel a diagnosis that was
// about to answer.
const defaultBastionDiagnoseTimeout = 3 * time.Minute

// bastionOps binds one provider's bastion calls. Not every provider carries
// every one of them: resize needs an Update<Provider>BastionInstanceType
// client method, and diagnose needs a bastion job lane on the platform, so
// resize and diagnose are nil for the providers that have neither. The
// capability flags newBastionCmd takes decide which subcommands exist, so a
// nil field is never reached.
type bastionOps struct {
	provider string
	resize   func(ctx context.Context, clusterID, instanceType string, wait bool) (*client.UpdateBastionInstanceTypeResult, bool, error)
	health   func(clusterID string) (*client.BastionHealthResult, error)
	diagnose func(ctx context.Context, clusterID string) (*client.BastionDiagnoseResult, error)
	// allowedIPs replaces the bastion SSH source policy and sshPolicy
	// reads the stored one; set only for the providers whose bastion lanes
	// enforce it (withBastionAllowedIPs).
	allowedIPs func(ctx context.Context, clusterID string, request client.UpdateBastionAllowedIPsRequest) (*client.UpdateBastionAllowedIPsResult, error)
	sshPolicy  func(ctx context.Context, clusterID string) (*client.BastionAllowedIPsPolicy, error)
}

func hetznerBastionOps() bastionOps {
	return bastionOps{
		provider:   "hetzner",
		resize:     apiClient.UpdateHetznerBastionInstanceType,
		health:     apiClient.GetHetznerBastionHealth,
		diagnose:   apiClient.DiagnoseHetznerBastion,
		allowedIPs: apiClient.UpdateHetznerBastionAllowedIPs,
		sshPolicy:  apiClient.GetHetznerBastionAllowedIPs,
	}
}

func ovhBastionOps() bastionOps {
	return bastionOps{
		provider:   "ovh",
		resize:     apiClient.UpdateOvhBastionInstanceType,
		health:     apiClient.GetOvhBastionHealth,
		diagnose:   apiClient.DiagnoseOvhBastion,
		allowedIPs: apiClient.UpdateOvhBastionAllowedIPs,
		sshPolicy:  apiClient.GetOvhBastionAllowedIPs,
	}
}

func upcloudBastionOps() bastionOps {
	return bastionOps{
		provider:   "upcloud",
		resize:     apiClient.UpdateUpcloudBastionInstanceType,
		health:     apiClient.GetUpcloudBastionHealth,
		diagnose:   apiClient.DiagnoseUpcloudBastion,
		allowedIPs: apiClient.UpdateUpcloudBastionAllowedIPs,
		sshPolicy:  apiClient.GetUpcloudBastionAllowedIPs,
	}
}

func digitaloceanBastionOps() bastionOps {
	return bastionOps{
		provider:   "digitalocean",
		resize:     apiClient.UpdateDigitaloceanBastionInstanceType,
		health:     apiClient.GetDigitaloceanBastionHealth,
		diagnose:   apiClient.DiagnoseDigitaloceanBastion,
		allowedIPs: apiClient.UpdateDigitaloceanBastionAllowedIPs,
		sshPolicy:  apiClient.GetDigitaloceanBastionAllowedIPs,
	}
}

// Scaleway's bastion is the cluster's managed Public Gateway: it resizes to
// another gateway type, its diagnosis reads the gateway from Scaleway's API
// and tests its SSH relay rather than inspecting a host, and who may reach
// that relay is the gateway's allowed-IPs list.
func scalewayBastionOps() bastionOps {
	return bastionOps{
		provider:   "scaleway",
		resize:     apiClient.UpdateScalewayBastionInstanceType,
		health:     apiClient.GetScalewayBastionHealth,
		diagnose:   apiClient.DiagnoseScalewayBastion,
		allowedIPs: apiClient.UpdateScalewayBastionAllowedIPs,
		sshPolicy:  apiClient.GetScalewayBastionAllowedIPs,
	}
}

func ankraCloudBastionOps() bastionOps {
	return bastionOps{
		provider:   "ankracloud",
		resize:     apiClient.UpdateAnkraCloudBastionInstanceType,
		health:     apiClient.GetAnkraCloudBastionHealth,
		diagnose:   apiClient.DiagnoseAnkraCloudBastion,
		allowedIPs: apiClient.UpdateAnkraCloudBastionAllowedIPs,
		sshPolicy:  apiClient.GetAnkraCloudBastionAllowedIPs,
	}
}

// AWS builds a real EC2 bastion with the SSH job lane behind it, so it
// carries diagnose as well as resize.
func awsBastionOps() bastionOps {
	return bastionOps{
		provider:   "aws",
		resize:     apiClient.UpdateAwsBastionInstanceType,
		health:     apiClient.GetAwsBastionHealth,
		diagnose:   apiClient.DiagnoseAwsBastion,
		allowedIPs: apiClient.UpdateAwsBastionAllowedIPs,
		sshPolicy:  apiClient.GetAwsBastionAllowedIPs,
	}
}

func proxmoxBastionOps() bastionOps {
	return bastionOps{
		provider: "proxmox",
		resize:   apiClient.UpdateProxmoxBastionInstanceType,
		health:   apiClient.GetProxmoxBastionHealth,
		diagnose: apiClient.DiagnoseProxmoxBastion,
	}
}

func morpheusBastionOps() bastionOps {
	return bastionOps{
		provider: "morpheus",
		resize:   apiClient.UpdateMorpheusBastionInstanceType,
		health:   apiClient.GetMorpheusBastionHealth,
		diagnose: apiClient.DiagnoseMorpheusBastion,
	}
}

func runBastionResize(cmd *cobra.Command, opsFn func() bastionOps, clusterID, instanceType string) error {
	ops := opsFn()
	instanceType = strings.TrimSpace(instanceType)
	if validationError := validateBastionInstanceType(ops.provider, instanceType); validationError != nil {
		return validationError
	}
	requestContext, cancelRequestContext, wait, err := nodeGroupAsyncContext(cmd)
	if err != nil {
		return err
	}
	defer cancelRequestContext()

	result, submitted, resizeError := ops.resize(requestContext, clusterID, instanceType, wait)
	if resizeError != nil {
		return asyncWriteError("resizing bastion", wait, resizeError)
	}
	if submitted {
		if handled, err := renderStructured(cmd, newAsyncSubmittedResult("Bastion instance-type update")); err != nil {
			return err
		} else if handled {
			return nil
		}
		printAsyncWriteSubmitted("Bastion instance-type update")
		return nil
	}

	if handled, err := renderStructured(cmd, result); err != nil {
		return err
	} else if handled {
		return nil
	}
	printBastionResized(result)
	return nil
}

// validateBastionInstanceType refuses, before any write, a value the platform
// would only refuse after accepting the request. A Morpheus bastion is sized
// by service plan, and the platform reads instance_type as the numeric plan
// id: anything else fails there as a server error rather than a usage one.
// Only digits are a plan id: ParseUint takes no sign, where ParseInt let
// "-5" and "+5" through. A blank value is refused for every provider: the
// argument is trimmed, and the platform answers an empty instance_type with
// a 422 that reached the user as a runtime failure.
func validateBastionInstanceType(provider, instanceType string) error {
	if instanceType == "" {
		return withExitCode(exitUsage, errors.New(
			"the bastion instance type is blank; name the one to resize the bastion to"))
	}
	if provider != "morpheus" {
		return nil
	}
	if _, parseError := strconv.ParseUint(instanceType, 10, 64); parseError != nil {
		return withExitCode(exitUsage, fmt.Errorf(
			"a Morpheus bastion is resized to a service plan ID, an integer, not %q; list them with 'ankra cluster morpheus plans'",
			instanceType))
	}
	return nil
}

// bastionResizeLong is the resize help: the shared accept/wait contract, then
// what the instance_type argument means for this provider and where its
// values are listed, because four of the providers do not take a plain cloud
// instance type name.
func bastionResizeLong(provider string) string {
	const shared = `Resize the bastion/gateway node. The provider's bastion/gateway update job
powers it off, resizes it, and powers it back on, causing brief SSH/NAT
downtime for the cluster.

--wait covers the platform write only; the cloud resize runs as the operation
reported on success. Follow it with 'ankra cluster operations list <operation_id>'.`
	switch provider {
	case "OVH":
		return shared + `

On OVH <instance_type> is an instance flavor such as b3-8; list the flavors a
credential's project offers in the cluster's region with
'` + ovhFlavorsCatalogCommand + `'.`
	case "UpCloud":
		return shared + `

On UpCloud <instance_type> is a server plan such as 1xCPU-2GB; list them with
'` + upcloudPlansCatalogCommand + `'.`
	case "Scaleway":
		return shared + `

On Scaleway the bastion is the cluster's managed Public Gateway, so
<instance_type> is a gateway type such as VPC-GW-M; list them with
'ankra cluster scaleway gateway-types'.`
	case "AWS":
		return shared + `

On AWS <instance_type> is an EC2 instance type such as t3.medium; list them
with 'ankra cluster aws instance-types'.`
	case "Proxmox VE":
		return shared + `

On Proxmox VE <instance_type> is an instance-size preset such as px-medium;
list them with 'ankra cluster proxmox sizes'.`
	case "HPE Morpheus":
		return shared + `

On HPE Morpheus <instance_type> is the numeric ID of a service plan; list them
with 'ankra cluster morpheus plans'.`
	}
	return shared
}

// printBastionResized reports the write, not the cloud resize: the platform
// records the new instance type and dispatches the provider's bastion update
// job, which powers the node off, resizes it and powers it back on long after
// this command has returned. The operation it hands back is the only thing
// that says when that has finished, so the confirmation names it and points at
// the poller instead of claiming the node is already resized.
func printBastionResized(result *client.UpdateBastionInstanceTypeResult) {
	if result.OperationID != nil && *result.OperationID != "" {
		fmt.Printf("Bastion/gateway '%s' instance type set to '%s' (operation %s).\n", result.Name, result.InstanceType, *result.OperationID)
		fmt.Println("The provider powers the node off, resizes it and powers it back on; SSH and NAT for the cluster are briefly unavailable until it is back.")
		fmt.Printf("Track progress with: ankra cluster operations list %s\n", *result.OperationID)
		return
	}
	fmt.Printf("Bastion/gateway '%s' instance type set to '%s'.\n", result.Name, result.InstanceType)
	fmt.Println("The platform returned no operation to track for this write - a stopped cluster applies the new type on start, and a resize already running keeps its own operation.")
	fmt.Println("List what is running with: ankra cluster operations list")
}

// runBastionStatus reports the verdict the platform's bastion health loop
// last recorded. It is a plain read - nothing is probed on the way - so it
// answers instantly even when the bastion is the thing that is down.
func runBastionStatus(cmd *cobra.Command, opsFn func() bastionOps, clusterID string) error {
	ops := opsFn()
	health, healthError := ops.health(clusterID)
	if healthError != nil {
		return healthError
	}

	if handled, err := renderStructured(cmd, health); err != nil {
		return err
	} else if handled {
		return nil
	}
	printBastionHealth(ops.provider, clusterID, health)
	return nil
}

// printBastionHealth renders the recorded verdict. The state is the
// load-bearing line and the rest is context for it, so a bastion the loop has
// not reached yet says so instead of printing an empty field, and the fields
// the loop only writes on a failed probe stay out of a healthy report. A
// provider with no diagnose job lane is told the diagnosis is unavailable
// rather than being pointed at a command that would only refuse.
func printBastionHealth(provider, clusterID string, health *client.BastionHealthResult) {
	fmt.Printf("Bastion/gateway for cluster '%s'\n", clusterID)
	fmt.Printf("  Resource ID:  %s\n", health.ResourceID)
	fmt.Printf("  Kind:         %s\n", health.Kind)
	fmt.Printf("  Provider:     %s\n", health.Provider)
	if health.State == "" {
		fmt.Println("  State:        not probed yet")
	} else {
		fmt.Printf("  State:        %s\n", health.State)
	}
	if health.Hop != "" {
		fmt.Printf("  Failed hop:   %s\n", health.Hop)
	}
	if health.Detail != "" {
		fmt.Printf("  Detail:       %s\n", health.Detail)
	}
	if health.ConsecutiveFailures > 0 {
		fmt.Printf("  Failures:     %d probe(s) in a row\n", health.ConsecutiveFailures)
	}
	if health.VMStatus != "" {
		fmt.Printf("  VM status:    %s\n", health.VMStatus)
	}
	if health.CheckedAt != "" {
		fmt.Printf("  Checked at:   %s\n", health.CheckedAt)
	}

	fmt.Println()
	if !health.DiagnoseSupported {
		fmt.Println("Diagnosis is not available for this provider.")
		return
	}
	fmt.Printf("Run 'ankra cluster %s bastion diagnose %s' to %s.\n", provider, clusterID, bastionDiagnoseAction(provider))
}

// bastionIsManagedGateway reports whether the provider's bastion is a managed
// Public Gateway with no shell, which today is Scaleway's. It takes either
// the provider's path segment ("scaleway", what bastionOps carries) or its
// display label ("Scaleway", what newBastionCmd is given), so every text
// choice below asks the same question the same way.
func bastionIsManagedGateway(provider string) bool {
	return strings.EqualFold(provider, "scaleway")
}

// bastionDiagnoseAction says what a diagnosis does for the provider: on
// Scaleway the bastion is a managed Public Gateway with no shell to SSH
// into, so its diagnosis reads the gateway from Scaleway's API and tests the
// relay instead.
func bastionDiagnoseAction(provider string) string {
	if bastionIsManagedGateway(provider) {
		return "read the gateway from Scaleway and test its SSH relay"
	}
	return "SSH in and collect a report"
}

// runBastionDiagnose dispatches the read-only diagnose job and blocks for its
// report. The endpoint has no submit-and-return half - the platform always
// waits, within its own budget - so this command carries --timeout without a
// --wait twin, and a client budget that expires exits with exitWaitTimeout
// because the job itself keeps running.
func runBastionDiagnose(cmd *cobra.Command, opsFn func() bastionOps, clusterID string) error {
	ops := opsFn()
	timeout, timeoutFlagError := cmd.Flags().GetDuration("timeout")
	if timeoutFlagError != nil {
		return fmt.Errorf("reading --timeout: %w", timeoutFlagError)
	}
	requestContext, cancelRequestContext := context.WithTimeout(context.Background(), timeout)
	defer cancelRequestContext()

	result, diagnoseError := ops.diagnose(requestContext, clusterID)
	if diagnoseError != nil {
		wrapped := fmt.Errorf("diagnosing bastion: %w", diagnoseError)
		if errors.Is(diagnoseError, context.DeadlineExceeded) {
			return withExitCode(exitWaitTimeout, wrapped)
		}
		return wrapped
	}

	if handled, err := renderStructured(cmd, result); err != nil {
		return err
	} else if handled {
		return nil
	}
	return printBastionDiagnosis(result)
}

// printBastionDiagnosis renders the dispatched diagnosis: the operation
// handle always, then the report when the job finished inside the platform's
// wait budget and the poll hint when it did not.
func printBastionDiagnosis(result *client.BastionDiagnoseResult) error {
	fmt.Printf("Bastion diagnosis dispatched (%s).\n", result.JobName)
	fmt.Printf("  Operation ID: %s\n", result.OperationID)
	fmt.Printf("  Resource ID:  %s\n", result.ResourceID)
	fmt.Printf("  Status:       %s\n", result.Status)

	if len(result.Health) > 0 {
		fmt.Println()
		fmt.Println("Recorded health at dispatch:")
		if err := printJSONBlock(result.Health); err != nil {
			return err
		}
	}

	if !result.Completed {
		fmt.Println()
		fmt.Println("The diagnosis is still running. Poll it with:")
		fmt.Printf("  ankra cluster operations list %s\n", result.OperationID)
		return nil
	}
	if result.ErrorExcerpt != "" {
		fmt.Println()
		fmt.Printf("The diagnose job failed: %s\n", result.ErrorExcerpt)
		return nil
	}
	if len(result.Report) == 0 {
		fmt.Println()
		fmt.Println("The diagnose job completed without a report.")
		return nil
	}
	fmt.Println()
	fmt.Println("Report:")
	return printJSONBlock(result.Report)
}

// bastionGroupLong describes the group by what it can actually do for this
// provider, so a group without resize does not advertise it in its own help.
func bastionGroupLong(supportsResize, supportsDiagnose bool) string {
	switch {
	case supportsResize && supportsDiagnose:
		return `Inspect, diagnose, and resize the cluster's single bastion/gateway node.
Find its node ID with 'ankra cluster nodes list'.`
	case supportsDiagnose:
		return `Inspect and diagnose the cluster's single bastion/gateway node.
Find its node ID with 'ankra cluster nodes list'.`
	case supportsResize:
		return `Inspect and resize the cluster's single bastion/gateway node.
Find its node ID with 'ankra cluster nodes list'.`
	default:
		return `Inspect the cluster's single bastion/gateway node.
Find its node ID with 'ankra cluster nodes list'.`
	}
}

// bastionDiagnoseShort and bastionDiagnoseLong describe the diagnosis the
// provider's job actually runs: an SSH inspection of the bastion host, or on
// Scaleway, whose bastion is a managed Public Gateway with no shell, a read
// of the gateway through Scaleway's API and a test of its relay.
func bastionDiagnoseShort(provider string) string {
	if bastionIsManagedGateway(provider) {
		return "Run a read-only diagnosis of the managed Public Gateway"
	}
	return "Run a read-only SSH diagnosis of the bastion/gateway"
}

func bastionDiagnoseLong(provider string) string {
	const wait = `The platform waits up to two minutes for the job; a slower run hands
back the operation id to poll with 'cluster operations list'.`
	if bastionIsManagedGateway(provider) {
		return `Dispatch the read-only diagnose job for the cluster's managed Public Gateway
and wait for its report. The gateway has no shell, so the job reads it from
Scaleway's API instead: its status, whether its SSH bastion is enabled on the
address and port the platform dials, its attachment to the cluster's private
network with the masquerade and default route the nodes' egress needs, a
software upgrade Scaleway offers, and who may reach it. It then opens one SSH
session through the gateway to a node to prove the relay works. A part it
could not read or test is reported as such, never as healthy. Nothing is
changed. Scaleway's gateway cannot be restarted or hardened from Ankra.
` + wait
	}
	return `Dispatch the provider's read-only bastion diagnose job and wait for its
report: sshd configuration, failed-login volume, disk, failed units, journal
errors, listening ports, and pending security updates. Nothing on the host is
changed. ` + wait
}

// bastionStatusLong ends on where to go next, which is the diagnose command
// only where there is one; a provider with no diagnose lane is told the
// verdict is the whole answer rather than being pointed at a command its
// group does not carry.
func bastionStatusLong(provider string, supportsDiagnose bool) string {
	const shared = `Report the verdict the platform's bastion health loop last recorded for the
cluster's bastion/gateway: whether it is reachable, which hop a failed probe
stopped at, and when it was last checked. Nothing is probed by this command,
so it answers even while the bastion is unreachable`
	if supportsDiagnose && bastionIsManagedGateway(provider) {
		return shared + ` - use 'bastion diagnose'
to read the gateway from Scaleway and test its SSH relay.`
	}
	if supportsDiagnose {
		return shared + ` - use 'bastion diagnose'
to SSH in and collect a fresh report.`
	}
	return shared + `. This provider has no bastion
diagnose job lane, so the recorded verdict is all there is to read.`
}

// newBastionCmd builds one provider's bastion group. The capability flags
// mirror newNodesCmd's: resize exists only where internal/client carries an
// Update<Provider>BastionInstanceType method, and diagnose only where the
// platform carries a <provider>_bastion_diagnose job lane. status is mounted
// for every provider on the node-group subrouter, which is all seven.
func newBastionCmd(opsFn func() bastionOps, provider string, supportsResize, supportsDiagnose bool) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "bastion",
		Short: fmt.Sprintf("Manage the bastion/gateway node for a %s cluster", provider),
		Long:  bastionGroupLong(supportsResize, supportsDiagnose),
	}

	statusCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
		Use:   "status <cluster_id|name>",
		Short: "Show the recorded bastion/gateway health verdict",
		Long:  bastionStatusLong(provider, supportsDiagnose),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clusterID, resolveError := resolveClusterArg(args[0])
			if resolveError != nil {
				return resolveError
			}
			return runBastionStatus(cmd, opsFn, clusterID)
		},
	})
	registerStructuredOutputFlags(statusCmd)
	cmd.AddCommand(statusCmd)

	if supportsResize {
		resizeCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
			Use:   "resize <cluster_id|name> <instance_type>",
			Short: "Change the bastion/gateway instance type",
			Long:  bastionResizeLong(provider),
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				clusterID, resolveError := resolveClusterArg(args[0])
				if resolveError != nil {
					return resolveError
				}
				return runBastionResize(cmd, opsFn, clusterID, args[1])
			},
		})
		registerAsyncWriteFlags(resizeCmd)
		registerStructuredOutputFlags(resizeCmd)
		cmd.AddCommand(resizeCmd)
	}

	if supportsDiagnose {
		diagnoseCmd := withClusterArgument(clusterMustBeNamed, &cobra.Command{
			Use:   "diagnose <cluster_id|name>",
			Short: bastionDiagnoseShort(provider),
			Long:  bastionDiagnoseLong(provider),
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				clusterID, resolveError := resolveClusterArg(args[0])
				if resolveError != nil {
					return resolveError
				}
				return runBastionDiagnose(cmd, opsFn, clusterID)
			},
		})
		diagnoseCmd.Flags().Duration("timeout", defaultBastionDiagnoseTimeout,
			"Maximum time to wait for the diagnosis report")
		registerStructuredOutputFlags(diagnoseCmd)
		cmd.AddCommand(diagnoseCmd)
	}

	return cmd
}

func init() {
	hetznerCmd.AddCommand(withBastionHarden(withBastionAllowedIPs(newBastionCmd(hetznerBastionOps, "Hetzner", true, true), hetznerBastionOps), "hetzner"))
	ovhCmd.AddCommand(withBastionAllowedIPs(newBastionCmd(ovhBastionOps, "OVH", true, true), ovhBastionOps))
	upcloudCmd.AddCommand(withBastionHarden(withBastionAllowedIPs(newBastionCmd(upcloudBastionOps, "UpCloud", true, true), upcloudBastionOps), "upcloud"))
	digitaloceanCmd.AddCommand(withBastionHarden(withBastionAllowedIPs(newBastionCmd(digitaloceanBastionOps, "DigitalOcean", true, true), digitaloceanBastionOps), "digitalocean"))
	ankraCloudCmd.AddCommand(withBastionHarden(withBastionAllowedIPs(newBastionCmd(ankraCloudBastionOps, "Ankra Cloud", true, true), ankraCloudBastionOps), "ankracloud"))
	scalewayCmd.AddCommand(withBastionAllowedIPs(newBastionCmd(scalewayBastionOps, "Scaleway", true, true), scalewayBastionOps))
	proxmoxCmd.AddCommand(newBastionCmd(proxmoxBastionOps, "Proxmox VE", true, true))
	morpheusCmd.AddCommand(newBastionCmd(morpheusBastionOps, "HPE Morpheus", true, true))
	awsCmd.AddCommand(withBastionHarden(withBastionAllowedIPs(newBastionCmd(awsBastionOps, "AWS", true, true), awsBastionOps), "aws"))
}
