package cmd

// `ankra cluster agent ci nodes` and `ankra cluster agent ci node undegrade`
// (ankra-rctc5p.28): the CLI over GET
// /api/v1/org/clusters/{cluster_id}/agent/ci-nodes and POST
// .../ci-nodes/{node_name}/undegrade.
//
// A CI node carrying the ankra.io/ci-degraded label has new pipeline runs
// kept off it while the runs already there finish. The platform marks a node
// whose host withholds its CPU or that lost workspace layers, and lifts its
// own mark once the node recovers; an idle node on a busy host may never show
// that, and a mark an operator set is never lifted by the platform. Nothing
// else changes a node's labels, so these two commands are how a mark is read
// and lifted.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	agentCIHoldOffFlag    = "hold-off"
	agentCIMaximumHoldOff = 24 * time.Hour
)

func newClusterAgentCINodesCommand() *cobra.Command {
	nodesCommand := &cobra.Command{
		Use:   "nodes",
		Short: "List the cluster's CI nodes and their degraded marks",
		Long: `List the nodes of the cluster's CI pool - the nodes its CI placement targets -
with the ankra.io/ci-degraded mark each carries. A marked node has new pipeline
runs kept off it while the runs already there finish.

For a marked node the list shows the reason (cpu-steal: its host withholds its
CPU; layer-upload: workspace layers uploaded from it were lost), who set the
mark (platform: the loop that watches the pool; operator: anyone else), when,
and the evidence the platform read. For a node whose mark was lifted by hand it
shows until when the platform will not mark it again.

A cluster with no CI placement has no pool and the list is empty.`,
		Example: `  ankra cluster agent ci nodes
  ankra cluster agent ci nodes --cluster ankra-ci-fsn3 -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAgentCINodes(command)
		},
	}
	registerStructuredOutputFlags(nodesCommand)
	return nodesCommand
}

func runClusterAgentCINodes(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	list, listError := apiClient.ListAgentCINodes(command.Context(), cluster.ID)
	if listError != nil {
		return listError
	}
	if list == nil {
		return fmt.Errorf("the platform returned no CI node list for cluster %q", cluster.Name)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, list)
	}
	printAgentCINodes(command.OutOrStdout(), cluster.Name, list.Nodes)
	return nil
}

func printAgentCINodes(out io.Writer, clusterName string, nodes []client.AgentCINode) {
	if len(nodes) == 0 {
		_, _ = fmt.Fprintf(out, "Cluster '%s' has no CI pool nodes.\n", clusterName)
		return
	}
	_, _ = fmt.Fprintf(out, "CI nodes of cluster '%s':\n\n", clusterName)
	writer := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "NODE\tSTATE\tREASON\tMARKED BY\tMARKED\tHOLD-OFF UNTIL")
	for _, node := range nodes {
		state, reason, markedBy, markedAt := "ok", "-", "-", "-"
		if node.IsDegraded {
			state = "degraded"
			reason = agentCINodeText(node.Reason)
			markedBy = agentCIMarkerName(agentCINodeText(node.MarkedBy), "platform")
			if node.MarkedAt != nil && *node.MarkedAt != "" {
				markedAt = formatTimeAgo(*node.MarkedAt)
			}
		}
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\t%s\n", node.Name, state, reason, markedBy, markedAt,
			agentCINodeText(node.HoldOffUntil))
	}
	_ = writer.Flush()
	for _, node := range nodes {
		if node.IsDegraded && node.Evidence != nil && *node.Evidence != "" {
			_, _ = fmt.Fprintf(out, "\n%s: %s\n", node.Name, *node.Evidence)
		}
	}
}

func agentCINodeText(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return *value
}

// agentCIMarkerName names who marked a node: the platform's own loop marks it
// as "loop" on the wire, and every other marker is shown as the platform sent it.
func agentCIMarkerName(markedBy string, platformName string) string {
	if markedBy == "loop" {
		return platformName
	}
	return markedBy
}

func newClusterAgentCINodeCommand() *cobra.Command {
	nodeCommand := &cobra.Command{
		Use:   "node",
		Short: "Act on one of the cluster's CI nodes",
		Long: `Act on one node of the cluster's CI pool. 'ankra cluster agent ci nodes' lists
the nodes and their degraded marks.`,
	}
	nodeCommand.AddCommand(newClusterAgentCINodeUndegradeCommand())
	return nodeCommand
}

func newClusterAgentCINodeUndegradeCommand() *cobra.Command {
	undegradeCommand := &cobra.Command{
		Use:   "undegrade <node>",
		Short: "Lift a CI node's degraded mark",
		Long: `Lift the ankra.io/ci-degraded mark of one CI pool node, whoever set it, so new
pipeline runs may start on it again.

The platform lifts its own mark once the node recovers, which an idle node on a
busy host may never show, and never lifts one an operator set. This lifts it
now, and leaves a hold-off: until it ends the platform does not mark the node
again, whatever the node reads. --hold-off sets how long, 2h by default, 24h at
most, 0 for none. After the hold-off the platform watches the node as before and
may mark it again if its host still withholds its CPU.

The change goes through the cluster's agent and is recorded in the audit log
with who lifted it, the node, the mark it carried and the hold-off. Needs an
organisation administrator who may operate pipelines. Exit code 8 means the
node was not changed because it is not marked, or its mark changed while the
command ran (list the nodes again); 2 a node outside the CI pool.`,
		Example: `  ankra cluster agent ci node undegrade ci-large-16c-0
  ankra cluster agent ci node undegrade ci-large-16c-2 --cluster ankra-ci-fsn3 --hold-off 6h
  ankra cluster agent ci node undegrade ci-large-16c-0 --hold-off 0 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterAgentCINodeUndegrade(command, arguments[0])
		},
	}
	undegradeCommand.Flags().Duration(agentCIHoldOffFlag, 0,
		"How long the platform leaves the node unmarked after the lift; unset, the platform's own hold-off applies (whole minutes, 0 for none, at most 24h)")
	registerStructuredOutputFlags(undegradeCommand)
	return undegradeCommand
}

func runClusterAgentCINodeUndegrade(command *cobra.Command, nodeName string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	var holdOffMinutes *int
	if command.Flags().Changed(agentCIHoldOffFlag) {
		holdOff, _ := command.Flags().GetDuration(agentCIHoldOffFlag)
		switch {
		case holdOff < 0 || holdOff > agentCIMaximumHoldOff:
			return withExitCode(exitUsage, fmt.Errorf("--%s must be between 0 and %s", agentCIHoldOffFlag,
				agentCIMaximumHoldOff))
		case holdOff%time.Minute != 0:
			return withExitCode(exitUsage, fmt.Errorf("--%s counts whole minutes, for example 90m or 2h",
				agentCIHoldOffFlag))
		}
		minutes := int(holdOff / time.Minute)
		holdOffMinutes = &minutes
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	result, undegradeError := apiClient.UndegradeAgentCINode(command.Context(), cluster.ID, nodeName, holdOffMinutes)
	if undegradeError != nil {
		return classifyAgentCINodeError(undegradeError)
	}
	if result == nil {
		return fmt.Errorf("the platform returned no answer for node %q", nodeName)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, result)
	}
	out := command.OutOrStdout()
	previousReason := result.PreviousReason
	if previousReason == "" {
		previousReason = "degraded"
	}
	markedBy := agentCIMarkerName(result.PreviousMarkedBy, "the platform")
	if markedBy == "" || markedBy == "-" {
		markedBy = "an unknown marker"
	}
	_, _ = fmt.Fprintf(out, "Lifted the '%s' mark (set by %s) from node '%s' of cluster '%s'; new pipeline runs may start on it again.\n",
		previousReason, markedBy, result.Node, cluster.Name)
	if result.HoldOffUntil != nil && *result.HoldOffUntil != "" {
		_, _ = fmt.Fprintf(out, "The platform will not mark it again until %s.\n", *result.HoldOffUntil)
	} else {
		_, _ = fmt.Fprintln(out, "No hold-off was left: the platform may mark it again on its next pass.")
	}
	return nil
}

// classifyAgentCINodeError gives the platform's two refusals that no retry or
// login fixes their own exit codes, keeping its sentence: 409 (the node is not
// marked, or its mark changed meanwhile) is a block with nothing changed, and
// 400 (a node outside the CI pool) a usage error. Everything else keeps the
// classification the status code already carries.
func classifyAgentCINodeError(refusal error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(refusal, &unexpected) {
		switch unexpected.StatusCode {
		case http.StatusConflict:
			return withExitCode(exitBlocked, refusal)
		case http.StatusBadRequest:
			return withExitCode(exitUsage, refusal)
		}
	}
	return refusal
}
