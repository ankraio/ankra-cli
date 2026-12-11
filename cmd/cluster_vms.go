package cmd

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// standaloneVMKinds are the cluster kinds the platform provisions standalone
// VMs for: the providers whose engine topology carries a VM resource kind
// (Hetzner, OVH, UpCloud, DigitalOcean and Proxmox VE). The platform refuses
// the others with a 409; refusing them here says which kinds do support it
// and exits 2, as every other command run on a cluster of the wrong kind.
var standaloneVMKinds = map[string]bool{
	string(cloudClusterKindHetzner):      true,
	string(cloudClusterKindOvh):          true,
	string(cloudClusterKindUpcloud):      true,
	string(cloudClusterKindDigitalocean): true,
	string(cloudClusterKindProxmox):      true,
}

// standaloneVMKindsSentence names the kinds standaloneVMKinds holds, by their
// providerFamilies labels in allCloudClusterKinds order, so the refusal and
// the help never name a kind the check does not accept.
var standaloneVMKindsSentence = providerLabelsSentence(standaloneVMKinds)

// providerLabelsSentence is "A, B and C" over the labels of the kinds in
// kinds.
func providerLabelsSentence(kinds map[string]bool) string {
	var labels []string
	for _, kind := range allCloudClusterKinds {
		if kinds[string(kind)] {
			labels = append(labels, providerFamilies[string(kind)].label)
		}
	}
	if len(labels) < 2 {
		return strings.Join(labels, "")
	}
	return strings.Join(labels[:len(labels)-1], ", ") + " and " + labels[len(labels)-1]
}

// standaloneVMNamePattern mirrors the platform's rule for a VM name, so a
// name it would refuse is a usage error before anything is sent.
var standaloneVMNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

// resolveStandaloneVMClusterKind looks the cluster up and confirms its kind
// has standalone VMs.
func resolveStandaloneVMClusterKind(typed, clusterID string) (string, error) {
	cluster, lookupError := apiClient.GetClusterByID(clusterID)
	if lookupError != nil {
		return "", fmt.Errorf("looking up cluster %q: %w", clusterID, lookupError)
	}
	if standaloneVMKinds[cluster.Kind] {
		return cluster.Kind, nil
	}
	if cluster.Kind == "" {
		return "", unsupportedClusterKindError(typed, cluster.Kind, "standalone VMs")
	}
	return "", withExitCode(exitUsage, fmt.Errorf(
		"%s does not support standalone VMs (its kind is %s); only %s clusters do",
		typed, cluster.Kind, standaloneVMKindsSentence))
}

// resolveStandaloneVM finds the VM reference names among the cluster's VMs:
// its id, the name it was added with, or its provider server name. None of
// them is not-found (exit 3). A reference that names different VMs in
// different fields (one VM's name is another's server name) is refused
// (exit 2) rather than guessed, since remove deletes what it resolves to.
func resolveStandaloneVM(kind, clusterID, typedCluster, reference string) (client.StandaloneVM, error) {
	list, listError := apiClient.ListStandaloneVMs(kind, clusterID)
	if listError != nil {
		return client.StandaloneVM{}, fmt.Errorf("listing standalone VMs: %w", listError)
	}
	var matches []client.StandaloneVM
	for _, vm := range list.VMs {
		if vm.ID == reference || vm.Name == reference || vm.ServerName == reference {
			matches = append(matches, vm)
		}
	}
	switch len(matches) {
	case 0:
		return client.StandaloneVM{}, withExitCode(exitNotFound, fmt.Errorf(
			"cluster %s has no standalone VM %q; list them with 'ankra cluster vms list %s'",
			typedCluster, reference, typedCluster))
	case 1:
		return matches[0], nil
	}
	described := make([]string, 0, len(matches))
	for _, vm := range matches {
		described = append(described, fmt.Sprintf("%s (name %s, server %s)", vm.ID, vm.Name, vm.ServerName))
	}
	return client.StandaloneVM{}, withExitCode(exitUsage, fmt.Errorf(
		"%q names more than one standalone VM on cluster %s: %s; name the VM by its id",
		reference, typedCluster, strings.Join(described, ", ")))
}

// standaloneVMWriteWaitUsage is the --wait help of the VM writes: with it the
// platform answers once the change is recorded or refused, not once the
// server exists, is resized or is gone.
const standaloneVMWriteWaitUsage = "Wait until the platform has recorded the change or refused it. " +
	"It does not wait for the provider to create, resize or delete the server: the platform does that afterwards in the operation " +
	"the answer names (default: submit and return immediately)"

func registerStandaloneVMWriteFlags(commands ...*cobra.Command) {
	for _, command := range commands {
		registerAsyncWriteFlags(command)
		command.Flags().Lookup("wait").Usage = standaloneVMWriteWaitUsage
	}
}

// renderStandaloneVMSubmitted answers a VM write the platform accepted
// without waiting: it is applied in the background, and a refusal decided
// after the answer is recorded as a failed node_group_write operation.
func renderStandaloneVMSubmitted(cmd *cobra.Command, operationLabel, clusterID string) error {
	result := newAsyncSubmittedResult(operationLabel)
	result.Hint = "follow it with '" + followNodeGroupWorkCommand(clusterID) + "'; re-running with --wait shows whether the platform recorded or refused it; " +
		"if the platform refuses it after accepting it, '" + failedNodeGroupWriteCommand(clusterID) + "' shows the failed operation with the reason once it is decided"
	if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
		return renderError
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s submitted; the platform applies it in the background.\n", operationLabel)
	_, _ = fmt.Fprintln(out, "Re-run the same command with --wait to see whether the platform recorded or refused it.")
	_, _ = fmt.Fprintf(out, "Follow it with:\n  %s\n", followNodeGroupWorkCommand(clusterID))
	_, _ = fmt.Fprintf(out, "A refusal decided after the answer is recorded as a failed operation:\n  %s\n", failedNodeGroupWriteCommand(clusterID))
	return nil
}

// printStandaloneVMOperation ends a recorded VM write with where to follow
// the provider work, or says the platform started none.
func printStandaloneVMOperation(out io.Writer, clusterID string, operationID *string) {
	if operationID != nil && *operationID != "" {
		_, _ = fmt.Fprintf(out, "Follow it with:\n  ankra cluster operations list %s\n", *operationID)
		return
	}
	_, _ = fmt.Fprintln(out, "The platform started no operation for it: a stopped cluster applies it when it starts.")
	_, _ = fmt.Fprintf(out, "List the cluster's operations with:\n  %s\n", followNodeGroupWorkCommand(clusterID))
}

var clusterVMsCmd = &cobra.Command{
	Use:     "vms",
	Aliases: []string{"vm"},
	Short:   "Manage standalone VMs on a cloud cluster's network",
	Long: `List, add, remove and resize standalone VMs: machines on the cluster's
private network that are not Kubernetes nodes, such as a database host or a
build box. They share the cluster's network and SSH keys, are never joined to
Kubernetes, and keep running when the cluster is stopped.

Standalone VMs exist on ` + standaloneVMKindsSentence + ` clusters. The
cloud provider is detected automatically from the cluster. Reach a VM through
the cluster's bastion: 'ankra cluster access-info <cluster>' shows the jump.`,
}

var clusterVMsListCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "list <cluster_id|name>",
	Short: "List the standalone VMs of a cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveStandaloneVMClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		result, listError := apiClient.ListStandaloneVMs(kind, clusterID)
		if listError != nil {
			return fmt.Errorf("listing standalone VMs: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		out := cmd.OutOrStdout()
		if len(result.VMs) == 0 {
			_, _ = fmt.Fprintln(out, "No standalone VMs. Add one with 'ankra cluster vms add <cluster> --name <name> --instance-type <type>'.")
			return nil
		}
		address := func(value *string) string {
			if value == nil || *value == "" {
				return "-"
			}
			return *value
		}
		writer := table.NewWriter()
		writer.SetOutputMirror(out)
		writer.AppendHeader(table.Row{"NAME", "ID", "TYPE", "LOCATION", "STATE", "PRIVATE IP", "PUBLIC IP"})
		for _, vm := range result.VMs {
			publicAddress := address(vm.PublicAddress)
			if !vm.PublicIP {
				publicAddress = "none"
			}
			writer.AppendRow(table.Row{vm.Name, vm.ID, vm.InstanceType, vm.Location, vm.State,
				address(vm.PrivateAddress), publicAddress})
		}
		writer.Render()
		return nil
	},
})

var clusterVMsAddCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "add <cluster_id|name>",
	Short: "Add a standalone VM to a cluster's network",
	Long: `Add a standalone VM on the cluster's private network. The provider bills it
like any other server of that type.

--instance-type is the provider's server type: a Hetzner server type, an OVH
flavor, an UpCloud plan, a DigitalOcean size or a Proxmox VE size preset.
--location defaults to the bastion's, so the VM joins the network the bastion
fronts. A VM gets no public address unless --public-ip is set.

Examples:
  ankra cluster vms add prod --name db --instance-type cx32
  ankra cluster vms add prod --name build --instance-type cpx41 --public-ip --wait`,
	Args: cobra.MatchAll(cobra.ExactArgs(1), func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("name") {
			name, _ := cmd.Flags().GetString("name")
			if !standaloneVMNamePattern.MatchString(name) {
				return withExitCode(exitUsage, fmt.Errorf(
					"--name %q is not a VM name: use 1-32 lowercase letters, digits or hyphens, starting and ending with a letter or digit", name))
			}
		}
		if cmd.Flags().Changed("instance-type") {
			instanceType, _ := cmd.Flags().GetString("instance-type")
			if strings.TrimSpace(instanceType) == "" {
				return withExitCode(exitUsage, errors.New("--instance-type is blank; name the server type for the VM"))
			}
		}
		_, formatError := structuredFormatFromFlags(cmd)
		return formatError
	}),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveStandaloneVMClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		name, _ := cmd.Flags().GetString("name")
		instanceType, _ := cmd.Flags().GetString("instance-type")
		location, _ := cmd.Flags().GetString("location")
		publicIP, _ := cmd.Flags().GetBool("public-ip")
		request := client.AddStandaloneVMRequest{
			Name:         name,
			InstanceType: strings.TrimSpace(instanceType),
			Location:     strings.TrimSpace(location),
			PublicIP:     publicIP,
		}

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, addError := apiClient.AddStandaloneVM(requestContext, kind, clusterID, request, wait)
		if addError != nil {
			return asyncWriteError("adding standalone VM", wait, addError)
		}
		if submitted {
			return renderStandaloneVMSubmitted(cmd, "Standalone VM add", clusterID)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Standalone VM '%s' (%s, %s in %s) recorded as %s; the server is being created.\n",
			result.Name, result.ID, result.InstanceType, result.Location, result.ServerName)
		printStandaloneVMOperation(out, clusterID, result.OperationID)
		return nil
	},
})

var clusterVMsRemoveCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "remove <cluster_id|name> <vm_name|id>",
	Short: "Delete a standalone VM and its disks",
	Long: `Delete a standalone VM: the provider deletes the server and its disks, and
whatever it stored is gone. Asks for confirmation unless --yes is given;
declining exits 4.

Examples:
  ankra cluster vms remove prod db
  ankra cluster vms remove prod 0b7c4d61-5f6a-4b8c-9d0e-1f2a3b4c5d6e --yes --wait`,
	Args: cobra.MatchAll(cobra.ExactArgs(2), func(cmd *cobra.Command, args []string) error {
		if err := validatePathArgument("VM", args[1]); err != nil {
			return err
		}
		_, formatError := structuredFormatFromFlags(cmd)
		return formatError
	}),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveStandaloneVMClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		vm, vmError := resolveStandaloneVM(kind, clusterID, args[0], args[1])
		if vmError != nil {
			return vmError
		}
		yes, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete standalone VM %q (%s) from cluster %s? The server and its disks are deleted. [y/N]: ",
				vm.Name, vm.ID, clusterTarget(args[0], clusterID)), yes); confirmError != nil {
			return confirmError
		}

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, removeError := apiClient.RemoveStandaloneVM(requestContext, kind, clusterID, vm.ID, wait)
		if removeError != nil {
			return asyncWriteError("removing standalone VM", wait, removeError)
		}
		if submitted {
			return renderStandaloneVMSubmitted(cmd, "Standalone VM remove", clusterID)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Standalone VM '%s' (%s) marked for deletion; the provider deletes the server.\n", result.Name, result.ID)
		printStandaloneVMOperation(out, clusterID, result.OperationID)
		return nil
	},
})

var clusterVMsResizeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "resize <cluster_id|name> <vm_name|id> <instance_type>",
	Short: "Change a standalone VM's instance type",
	Long: `Change a standalone VM's server type. The provider powers the VM off,
resizes it and powers it back on, so it is briefly unavailable.

Examples:
  ankra cluster vms resize prod db cx42
  ankra cluster vms resize prod db cx42 --wait`,
	Args: cobra.MatchAll(cobra.ExactArgs(3), func(cmd *cobra.Command, args []string) error {
		if err := validatePathArgument("VM", args[1]); err != nil {
			return err
		}
		if strings.TrimSpace(args[2]) == "" {
			return withExitCode(exitUsage, errors.New("the instance type is blank; name the one to resize the VM to"))
		}
		_, formatError := structuredFormatFromFlags(cmd)
		return formatError
	}),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		kind, kindError := resolveStandaloneVMClusterKind(args[0], clusterID)
		if kindError != nil {
			return kindError
		}
		vm, vmError := resolveStandaloneVM(kind, clusterID, args[0], args[1])
		if vmError != nil {
			return vmError
		}
		instanceType := strings.TrimSpace(args[2])

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, resizeError := apiClient.ResizeStandaloneVM(requestContext, kind, clusterID, vm.ID, instanceType, wait)
		if resizeError != nil {
			return asyncWriteError("resizing standalone VM", wait, resizeError)
		}
		if submitted {
			return renderStandaloneVMSubmitted(cmd, "Standalone VM resize", clusterID)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Standalone VM '%s' (%s) instance type set to '%s'; the provider resizes it.\n",
			result.Name, result.ID, result.InstanceType)
		printStandaloneVMOperation(out, clusterID, result.OperationID)
		return nil
	},
})

func init() {
	clusterVMsAddCmd.Flags().String("name", "", "VM name: 1-32 lowercase letters, digits or hyphens (required)")
	clusterVMsAddCmd.Flags().String("instance-type", "", "Server type / flavor / plan / size for the VM (required)")
	clusterVMsAddCmd.Flags().String("location", "", "Location, region or zone for the VM (default: the bastion's)")
	clusterVMsAddCmd.Flags().Bool("public-ip", false, "Give the VM a public IP address of its own (default: private network only)")
	_ = clusterVMsAddCmd.MarkFlagRequired("name")
	_ = clusterVMsAddCmd.MarkFlagRequired("instance-type")
	clusterVMsRemoveCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	registerStandaloneVMWriteFlags(clusterVMsAddCmd, clusterVMsRemoveCmd, clusterVMsResizeCmd)
	registerStructuredOutputFlags(clusterVMsListCmd, clusterVMsAddCmd, clusterVMsRemoveCmd, clusterVMsResizeCmd)

	clusterVMsCmd.AddCommand(clusterVMsListCmd, clusterVMsAddCmd, clusterVMsRemoveCmd, clusterVMsResizeCmd)
	clusterCmd.AddCommand(clusterVMsCmd)
}
