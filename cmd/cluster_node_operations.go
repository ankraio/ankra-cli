package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// `ankra cluster nodes`: the node operations of a cluster of any kind. The
// platform finds the provider from the cluster and answers unsupported, with
// the reason, where a kind of cluster has no such operation.

// defaultClusterNodeConsoleTimeout and defaultClusterNodeDiagnoseTimeout
// bound the whole wait, every repeated call included. The platform holds one
// call for up to one minute (console) or two (diagnosis) before it answers
// that the run is still going.
const (
	defaultClusterNodeConsoleTimeout  = 3 * time.Minute
	defaultClusterNodeDiagnoseTimeout = 5 * time.Minute
)

// clusterNodeReadPollInterval is the pause between two calls for the same
// console read or diagnosis. A variable so the tests do not wait.
var clusterNodeReadPollInterval = 3 * time.Second

// nodeNameShadowedByRoute is the one node name the platform cannot read a
// node by: the capabilities route has the same address.
const nodeNameShadowedByRoute = "capabilities"

const nodeArgumentHelp = `<node> is the Kubernetes node name 'ankra cluster nodes list' shows. On a
cluster Ankra provisioned, the server name and the node id work too.`

var clusterNodesCmd = &cobra.Command{
	Use:   "nodes",
	Short: "List, restart, read the console of and diagnose a cluster's nodes",
	Long: `Act on the servers behind a cluster's nodes, below Kubernetes, whatever kind of
cluster it is: Ankra finds the provider from the cluster.

Which operations a cluster has depends on its kind. 'ankra cluster nodes
capabilities' says which ones work on it and why another does not. An imported
cluster has none of them, because Ankra did not create its servers; its nodes
are listed with 'ankra cluster get nodes'.`,
	Example: `  ankra cluster nodes capabilities prod
  ankra cluster nodes list prod
  ankra cluster nodes diagnose prod prod-workers-1
  ankra cluster nodes restart prod prod-workers-1`,
}

var clusterNodesListCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "list <cluster_id|name>",
	Short: "List the nodes of a cluster of any kind",
	Long: `List the machines of the cluster: control plane, workers, and the bastion or
gateway where there is one. Columns no node has a value for are left out, and
"-" is a value the platform does not know.

READY is what Kubernetes last reported: ready, not ready, or unknown when
nothing said either way. It is "-" for a machine that is not a Kubernetes
node. Needs the clusters.read permission on the cluster.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, listError := apiClient.ReadClusterNodes(cmd.Context(), clusterID)
		if listError != nil {
			return clusterNodeError("listing the cluster's nodes", listError)
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil || isHandled {
			return renderError
		}
		printClusterNodes(cmd.OutOrStdout(), result.Nodes)
		return nil
	},
})

var clusterNodesGetCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "get <cluster_id|name> <node>",
	Short: "Show one node of a cluster of any kind",
	Long: `Show one node: its state, its readiness, its addresses and, on a cluster Ankra
provisioned, the platform's full record of it. "unknown" is a value nobody
reported.

` + nodeArgumentHelp + `
Needs the clusters.read permission on the cluster.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, getError := readClusterNode(cmd.Context(), clusterID, args[1])
		if getError != nil {
			return getError
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil || isHandled {
			return renderError
		}
		printClusterNode(cmd.OutOrStdout(), result.Node)
		if result.Detail == nil {
			return nil
		}
		return printNodeRecord(result.Detail)
	},
})

var clusterNodesRestartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "restart <cluster_id|name> <node>",
	Short: "Restart the server behind one node",
	Long: `Restart the server behind one node. Everything on the node is interrupted until
the server is back, and a cluster with a single control plane has no Kubernetes
API meanwhile. Ankra does not drain the node first: use 'ankra cluster drain'
for that.

The command names the server and asks before it restarts it; --yes skips the
question, and declining exits 4 with nothing changed. The restart runs as an
Ankra operation, and the command prints its id without waiting for it. The
platform refuses a restart while another one of the same node is running, or
while the node's state does not allow it.

` + nodeArgumentHelp + `
Needs the clusters.operate permission on the cluster.`,
	Example: `  ankra cluster nodes restart prod prod-workers-1
  ankra cluster nodes restart prod prod-workers-1 --yes -o json`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		found, getError := readClusterNode(cmd.Context(), clusterID, args[1])
		if getError != nil {
			return getError
		}
		server := clusterNodeServer(found.Node)
		isConfirmed, _ := cmd.Flags().GetBool("yes")
		question := fmt.Sprintf("Restart node %q of cluster %s? This power-cycles %s, and everything on it is interrupted until it is back. [y/N]: ",
			found.Node.Name, clusterTarget(args[0], clusterID), server)
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), question, isConfirmed); confirmError != nil {
			return confirmError
		}
		result, restartError := apiClient.RestartClusterNode(cmd.Context(), clusterID, clusterNodeReference(found.Node))
		if restartError != nil {
			return clusterNodeError("restarting the node", restartError)
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil || isHandled {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Restart of node %s accepted: it power-cycles %s.\n", found.Node.Name, server)
		_, _ = fmt.Fprintf(out, "  Status:             %s\n", valueOrUnknown(result.Status))
		_, _ = fmt.Fprintf(out, "  Operation:          %s\n", valueOrUnknown(result.OperationID))
		if providerOperation := stringValue(result.ProviderOperationID); providerOperation != "" {
			_, _ = fmt.Fprintf(out, "  Provider operation: %s\n", providerOperation)
		}
		_, _ = fmt.Fprintf(out, "Follow it with: %s\n", followNodeOperation(&result.OperationID, clusterID))
		return nil
	},
})

var clusterNodesConsoleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "console <cluster_id|name> <node>",
	Short: "Print the tail of a node's serial console",
	Long: `Print the tail of the serial console of the server behind one node: kernel,
systemd and cloud-init output, which may carry ANSI escapes. It needs neither
Kubernetes nor SSH on the node, so it answers for a node that hung.

The console goes to stdout and every note to stderr, so it pipes cleanly into
grep or a file. While the read is still running the command keeps asking until
--timeout (exit 5); running it again attaches to the same read.

` + nodeArgumentHelp + `
Needs the clusters.operate permission on the cluster.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		lines, _ := cmd.Flags().GetInt("lines")
		if lines < 0 {
			return withExitCode(exitUsage, errors.New("--lines must be a positive number, or 0 for every line the platform returned"))
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, waitError := awaitClusterNodeRead(cmd, clusterID, "reading the node's console",
			func(ctx context.Context) (*client.ClusterNodeConsoleResult, error) {
				return apiClient.ReadClusterNodeConsole(ctx, clusterID, args[1])
			},
			func(result *client.ClusterNodeConsoleResult) client.ClusterNodeReadOutcome {
				return result.ClusterNodeReadOutcome
			})
		if result == nil {
			return waitError
		}
		if tailError := tailClusterNodeConsole(result, lines); tailError != nil {
			return tailError
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if !isHandled && waitError == nil {
			printClusterNodeConsole(cmd, result.Console, result.IsTruncated)
		}
		return waitError
	},
})

var clusterNodesDiagnoseCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "diagnose <cluster_id|name> <node>",
	Short: "Diagnose a node without changing it",
	Long: `Diagnose a node that is not ready or stopped reporting, without changing it. On
a cluster Ankra provisioned this is a snapshot of the node's operating system
over SSH: the Kubernetes service and its journal, disk, memory, uptime, the
kernel log, and the symptoms found in them. On a managed cluster there is no
SSH to the node, so the diagnosis is its serial console. The answer names which
of the two it is.

While the diagnosis is still running the command keeps asking until --timeout
(exit 5); running it again attaches to the same run.

` + nodeArgumentHelp + `
Needs the clusters.operate permission on the cluster.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, waitError := awaitClusterNodeRead(cmd, clusterID, "diagnosing the node",
			func(ctx context.Context) (*client.ClusterNodeDiagnosisResult, error) {
				return apiClient.DiagnoseNodeOfCluster(ctx, clusterID, args[1])
			},
			func(result *client.ClusterNodeDiagnosisResult) client.ClusterNodeReadOutcome {
				return result.ClusterNodeReadOutcome
			})
		if result == nil {
			return waitError
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if !isHandled && waitError == nil {
			return printClusterNodeDiagnosis(cmd, result)
		}
		return waitError
	},
})

var clusterNodesCapabilitiesCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "capabilities <cluster_id|name>",
	Short: "Show which node operations a cluster has, and why not the others",
	Long: `Show for each node operation whether this kind of cluster has it: supported,
unsupported with the reason, or unknown when the platform could not tell.
Supported means the operation exists: a call can still be refused by the state
the cluster or the node is in. Needs the clusters.read permission on the
cluster.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, readError := apiClient.ReadClusterNodeCapabilities(cmd.Context(), clusterID)
		if readError != nil {
			return clusterNodeError("reading which node operations the cluster has", readError)
		}
		if isHandled, renderError := renderStructured(cmd, result); renderError != nil || isHandled {
			return renderError
		}
		printClusterNodeCapabilities(cmd.OutOrStdout(), result)
		return nil
	},
})

// readClusterNode reads one node, refusing the name that reaches another
// route.
func readClusterNode(ctx context.Context, clusterID string, node string) (*client.ClusterNodeResult, error) {
	if node == nodeNameShadowedByRoute {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"a node named %q cannot be looked up by that name; use its id, which 'ankra cluster nodes list' shows", node))
	}
	result, getError := apiClient.ReadClusterNode(ctx, clusterID, node)
	if getError != nil {
		return nil, clusterNodeError("reading the node", getError)
	}
	return result, nil
}

// clusterNodeReference is what names the node in the next call: its id where
// it has one, so the node restarted is the node that was shown, and otherwise
// its name.
func clusterNodeReference(node client.ClusterNode) string {
	if nodeID := stringValue(node.ID); nodeID != "" {
		return nodeID
	}
	return node.Name
}

// clusterNodeServer names the server behind a node as the provider knows it.
func clusterNodeServer(node client.ClusterNode) string {
	if serverName := stringValue(node.ServerName); serverName != "" {
		return "server " + serverName
	}
	if serverID := stringValue(node.ServerID); serverID != "" {
		return "server " + serverID
	}
	return "its server (the platform did not name it)"
}

// clusterNodeError words a node operation that did not run. An operation the
// cluster does not have is fixed by changing the invocation, so it exits 2,
// as other commands on a cluster of the wrong kind do. A platform without
// these routes is not a missing cluster or node, so it exits 1 and never 3.
func clusterNodeError(operation string, operationError error) error {
	if isRouteAbsent(operationError) {
		return withExitCode(exitError, fmt.Errorf(
			"%s: this Ankra platform does not serve `ankra cluster nodes` for this cluster (the route answered 404). "+
				"Until it does, use `ankra cluster <provider> nodes`, or `ankra cluster managed node` for a managed cluster",
			operation))
	}
	wrapped := fmt.Errorf("%s: %w", operation, operationError)
	var refused *client.UnexpectedResponseError
	if errors.As(operationError, &refused) && refused.ErrorCode == client.NodeOperationUnsupportedErrorCode {
		return withExitCode(exitUsage, wrapped)
	}
	return wrapped
}

// awaitClusterNodeRead repeats read until it is no longer running or
// --timeout passes. It answers the last result together with the error the
// command ends with: nil for a completed read, an error for a failed one and
// for a wait that ran out. The result is nil when no call was answered.
func awaitClusterNodeRead[Result any](cmd *cobra.Command, clusterID string, operation string,
	read func(context.Context) (*Result, error), outcomeOf func(*Result) client.ClusterNodeReadOutcome) (*Result, error) {
	timeout, timeoutError := cmd.Flags().GetDuration("timeout")
	if timeoutError != nil {
		return nil, fmt.Errorf("reading --timeout: %w", timeoutError)
	}
	if timeout <= 0 {
		return nil, withExitCode(exitUsage, errors.New("--timeout must be a positive duration, such as 2m"))
	}
	waitContext, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()

	var latest *Result
	for {
		result, readError := read(waitContext)
		if readError != nil {
			if !errors.Is(readError, context.DeadlineExceeded) {
				return nil, clusterNodeError(operation, readError)
			}
			return latest, clusterNodeReadTimeout(operation, timeout, latest, outcomeOf, clusterID)
		}
		outcome := outcomeOf(result)
		if outcome.Status != client.NodeReadRunning {
			return result, clusterNodeReadFailure(operation, outcome)
		}
		if latest == nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Still running (operation %s); waiting up to %s for the answer.\n",
				valueOrUnknown(stringValue(outcome.OperationID)), timeout)
		}
		latest = result
		select {
		case <-waitContext.Done():
			return latest, clusterNodeReadTimeout(operation, timeout, latest, outcomeOf, clusterID)
		case <-time.After(clusterNodeReadPollInterval):
		}
	}
}

// clusterNodeReadTimeout is the end of a wait whose read may still be
// running: exit 5, with the operation to follow when one was named.
func clusterNodeReadTimeout[Result any](operation string, timeout time.Duration, latest *Result,
	outcomeOf func(*Result) client.ClusterNodeReadOutcome, clusterID string) error {
	var operationID *string
	if latest != nil {
		operationID = outcomeOf(latest).OperationID
	}
	return withExitCode(exitWaitTimeout, fmt.Errorf(
		"%s: no answer within %s; it may still be running. Run the command again to attach to it, or follow it with: %s",
		operation, timeout, followNodeOperation(operationID, clusterID)))
}

// clusterNodeReadFailure is the error of a read that ended, nil when it
// completed. A status this CLI does not know is not taken for an answer.
func clusterNodeReadFailure(operation string, outcome client.ClusterNodeReadOutcome) error {
	reason := stringValue(outcome.Error)
	switch {
	case outcome.Status == client.NodeReadCompleted:
		return nil
	case reason == "" && outcome.Status == client.NodeReadFailed:
		reason = "it failed and the platform gave no reason"
	case reason == "":
		reason = fmt.Sprintf("it ended with the status %q, which this CLI does not know", outcome.Status)
	}
	if operationID := stringValue(outcome.OperationID); operationID != "" {
		return fmt.Errorf("%s: %s (operation %s)", operation, reason, operationID)
	}
	return fmt.Errorf("%s: %s", operation, reason)
}

// followNodeOperation is the command that shows the operation, or the
// cluster's operations when none was named.
func followNodeOperation(operationID *string, clusterID string) string {
	if named := stringValue(operationID); named != "" {
		return fmt.Sprintf("ankra cluster operations list %s --cluster %s", named, clusterID)
	}
	return "ankra cluster operations list --cluster " + clusterID
}

// tailClusterNodeConsole keeps the newest lines of the console when --lines
// asks for fewer than the platform returned. -o json and -o yaml then carry
// the shortened console and say so in tailed_to_lines.
func tailClusterNodeConsole(result *client.ClusterNodeConsoleResult, lines int) error {
	if result.Console == nil {
		return nil
	}
	kept, isShortened := tailLines(*result.Console, lines)
	if !isShortened {
		return nil
	}
	isTruncated := true
	result.Console, result.IsTruncated, result.TailedToLines = &kept, &isTruncated, lines
	document, marshalError := json.Marshal(result)
	if marshalError != nil {
		return fmt.Errorf("encoding the shortened console: %w", marshalError)
	}
	result.RawDocument = client.NewRawDocument(document)
	return nil
}

// printClusterNodeConsole prints a console on stdout and what it leaves out
// on stderr.
func printClusterNodeConsole(cmd *cobra.Command, console *string, isTruncated *bool) {
	notes, out := cmd.ErrOrStderr(), cmd.OutOrStdout()
	if console == nil {
		_, _ = fmt.Fprintln(notes, "The platform answered without any console output, so whether the console is empty is unknown.")
		return
	}
	if *console == "" {
		_, _ = fmt.Fprintln(notes, "The console is empty.")
		return
	}
	switch {
	case isTruncated == nil:
		_, _ = fmt.Fprintln(notes, "(whether the console holds older output than this is unknown)")
	case *isTruncated:
		_, _ = fmt.Fprintln(notes, "(only the newest part of the console; it holds older output)")
	}
	_, _ = fmt.Fprint(out, *console)
	if !strings.HasSuffix(*console, "\n") {
		_, _ = fmt.Fprintln(out)
	}
}

// printClusterNodeDiagnosis prints a completed diagnosis: the report of a
// node reached over SSH, the serial console of one that has no SSH.
func printClusterNodeDiagnosis(cmd *cobra.Command, result *client.ClusterNodeDiagnosisResult) error {
	if result.Console != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Diagnosis of node %s, from its serial console:\n", result.Node)
		printClusterNodeConsole(cmd, result.Console, result.IsTruncated)
		return nil
	}
	if len(result.Report) == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "The diagnosis completed without a report, so the node's condition is unknown.")
		return nil
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Diagnosis of node %s (source: %s):\n", result.Node, valueOrUnknown(result.Source))
	encoded, marshalError := json.MarshalIndent(result.Report, "", "  ")
	if marshalError != nil {
		return fmt.Errorf("encoding the diagnosis: %w", marshalError)
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
	return nil
}

func printClusterNodeCapabilities(out io.Writer, result *client.ClusterNodeCapabilitiesResult) {
	_, _ = fmt.Fprintf(out, "Cluster kind: %s\n\n", valueOrUnknown(result.ClusterKind))
	for _, operation := range []struct {
		name       string
		capability client.ClusterNodeCapability
	}{
		{"list", result.Capabilities.List},
		{"get", result.Capabilities.Get},
		{"restart", result.Capabilities.Restart},
		{"console", result.Capabilities.Console},
		{"diagnose", result.Capabilities.Diagnose},
	} {
		line := fmt.Sprintf("%-9s %-11s", operation.name, valueOrUnknown(operation.capability.Status))
		if reason := stringValue(operation.capability.Reason); reason != "" {
			line += " " + reason
		}
		_, _ = fmt.Fprintln(out, strings.TrimRight(line, " "))
	}
}

// valueOrUnknown says unknown for a value the platform left out, so a blank
// never reads as an answer.
func valueOrUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

// clusterNodeReadiness words kubernetes_ready: nil is a machine that runs no
// kubelet, and unknown stays unknown.
func clusterNodeReadiness(readiness *string) string {
	if readiness == nil {
		return "-"
	}
	return valueOrUnknown(strings.ReplaceAll(*readiness, "_", " "))
}

// clusterNodeColumn is one column of the nodes table. An optional one is
// shown only when some node has a value for it: which facts exist differs by
// kind of cluster, and a column of dashes says nothing.
type clusterNodeColumn struct {
	header     string
	isOptional bool
	cell       func(client.ClusterNode) string
}

func printClusterNodes(out io.Writer, nodes []client.ClusterNode) {
	if len(nodes) == 0 {
		_, _ = fmt.Fprintln(out, "No nodes found.")
		return
	}
	optional := func(header string, value func(client.ClusterNode) *string) clusterNodeColumn {
		return clusterNodeColumn{header: header, isOptional: true, cell: func(node client.ClusterNode) string {
			return orDash(stringValue(value(node)))
		}}
	}
	isAnyZoneOnlyRequested := false
	columns := []clusterNodeColumn{
		{header: "NAME", cell: func(node client.ClusterNode) string { return node.Name }},
		optional("ROLE", func(node client.ClusterNode) *string { return node.Role }),
		optional("NODE_GROUP", func(node client.ClusterNode) *string { return node.NodeGroup }),
		{header: "STATE", cell: func(node client.ClusterNode) string { return valueOrUnknown(node.State) }},
		{header: "READY", cell: func(node client.ClusterNode) string { return clusterNodeReadiness(node.KubernetesReady) }},
		optional("INSTANCE_TYPE", func(node client.ClusterNode) *string { return node.InstanceType }),
		{header: "ZONE", isOptional: true, cell: func(node client.ClusterNode) string {
			zone, isOnlyRequested := zoneDisplay(node.AvailabilityZone, node.AvailabilityZoneSource)
			isAnyZoneOnlyRequested = isAnyZoneOnlyRequested || isOnlyRequested
			return zone
		}},
		optional("VERSION", func(node client.ClusterNode) *string { return node.KubernetesVersion }),
		optional("PRIVATE_IP", func(node client.ClusterNode) *string { return node.PrivateIP }),
		optional("PUBLIC_IP", func(node client.ClusterNode) *string { return node.PublicIP }),
		{header: "PROVIDER_STATUS", isOptional: true, cell: func(node client.ClusterNode) string {
			return providerStatusDisplay(node.ProviderStatus, node.ProviderPowerState)
		}},
		optional("CPU_POOL", func(node client.ClusterNode) *string { return node.CPUPool }),
		optional("SERVER", func(node client.ClusterNode) *string { return node.ServerID }),
		optional("ID", func(node client.ClusterNode) *string { return node.ID }),
	}

	rows := make([]string, len(nodes)+1)
	for _, column := range columns {
		cells, width, isEmpty := []string{column.header}, len(column.header), true
		for _, node := range nodes {
			cell := column.cell(node)
			cells, width, isEmpty = append(cells, cell), max(width, len(cell)), isEmpty && cell == "-"
		}
		if column.isOptional && isEmpty {
			continue
		}
		for index, cell := range cells {
			rows[index] += fmt.Sprintf("%-*s  ", width, cell)
		}
	}
	for _, row := range rows {
		_, _ = fmt.Fprintln(out, strings.TrimRight(row, " "))
	}
	if isAnyZoneOnlyRequested {
		_, _ = fmt.Fprintln(out, "\n* the zone the node group asked for; the provider has not confirmed it.")
	}
}

func printClusterNode(out io.Writer, node client.ClusterNode) {
	_, _ = fmt.Fprintf(out, "Node: %s\n", node.Name)
	readiness := clusterNodeReadiness(node.KubernetesReady)
	if readiness == "-" {
		readiness = "not a Kubernetes node"
	} else if since := stringValue(node.KubernetesReadySince); since != "" {
		readiness += " since " + since
	}
	zone := stringValue(node.AvailabilityZone)
	if zone != "" && stringValue(node.AvailabilityZoneSource) == client.AvailabilityZoneSourceRequested {
		zone += " (requested; the provider has not confirmed it)"
	}
	for _, field := range []struct{ label, value string }{
		{"State", valueOrUnknown(node.State)},
		{"Ready", readiness},
		{"ID", stringValue(node.ID)},
		{"Server", firstNonEmptyString(stringValue(node.ServerName), stringValue(node.ServerID))},
		{"Role", stringValue(node.Role)},
		{"Node group", stringValue(node.NodeGroup)},
		{"Instance type", stringValue(node.InstanceType)},
		{"Location", stringValue(node.Location)},
		{"Zone", zone},
		{"Version", stringValue(node.KubernetesVersion)},
		{"Private IP", stringValue(node.PrivateIP)},
		{"Public IP", stringValue(node.PublicIP)},
		{"Provider", strings.TrimPrefix(providerStatusDisplay(node.ProviderStatus, node.ProviderPowerState), "-")},
		{"CPU pool", stringValue(node.CPUPool)},
		{"Created at", stringValue(node.CreatedAt)},
		{"Updated at", stringValue(node.UpdatedAt)},
	} {
		if field.value != "" {
			_, _ = fmt.Fprintf(out, "  %-14s %s\n", field.label+":", field.value)
		}
	}
}

func init() {
	clusterNodesRestartCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	clusterNodesConsoleCmd.Flags().Int("lines", 0, "Show only the newest N lines (0 shows every line the platform returned)")
	clusterNodesConsoleCmd.Flags().Duration("timeout", defaultClusterNodeConsoleTimeout, "Maximum time to wait for the console read")
	clusterNodesDiagnoseCmd.Flags().Duration("timeout", defaultClusterNodeDiagnoseTimeout, "Maximum time to wait for the diagnosis")

	commands := []*cobra.Command{clusterNodesListCmd, clusterNodesGetCmd, clusterNodesRestartCmd,
		clusterNodesConsoleCmd, clusterNodesDiagnoseCmd, clusterNodesCapabilitiesCmd}
	registerStructuredOutputFlags(commands...)
	clusterNodesCmd.AddCommand(commands...)
	clusterCmd.AddCommand(clusterNodesCmd)
}
