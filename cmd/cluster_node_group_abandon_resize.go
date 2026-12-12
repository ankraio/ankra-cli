package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var clusterNodeGroupAbandonResizeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "abandon-resize <cluster_id|name> <group_name>",
	Short: "Cancel a node group's pending instance-type change",
	Long: `Cancel the resize a node group has pending, such as one stuck because a
drain the PodDisruptionBudgets refuse never finishes, or a disk the provider
will not shrink. The platform reads the instance type each server actually
runs, records it as the group's type again and clears the pending change:
no node is cordoned, drained or powered off.

A group with no pending resize is refused, and nothing changes. Nodes that
were already resized keep their new type; the group's recorded type follows
what its servers run.

Examples:
  ankra cluster node-group abandon-resize prod workers
  ankra cluster node-group abandon-resize prod workers --wait`,
	Args: nodeGroupArgs(2, 1),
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

		requestContext, cancelRequestContext, wait, contextError := nodeGroupAsyncContext(cmd)
		if contextError != nil {
			return contextError
		}
		defer cancelRequestContext()

		result, submitted, abandonError := apiClient.AbandonNodeGroupResize(requestContext, kind, clusterID, groupName, wait)
		if abandonError != nil {
			return asyncWriteError("abandoning the node group's pending resize", wait, abandonError)
		}
		if submitted {
			if handled, renderError := renderStructured(cmd, newNodeGroupSubmittedResult("Node group resize abandon", clusterID, waitUntilRecorded)); renderError != nil || handled {
				return renderError
			}
			printNodeGroupWriteSubmitted("Node group resize abandon", clusterID, waitUntilRecorded)
			return nil
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil || handled {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Node group '%s' (%d node(s)): the pending resize is abandoned; each node keeps the instance type it runs.\n",
			result.GroupName, result.Updated)
		if result.OperationID != nil && *result.OperationID != "" {
			_, _ = fmt.Fprintf(out, "Follow it with:\n  ankra cluster operations list %s\n", *result.OperationID)
			return nil
		}
		_, _ = fmt.Fprintf(out, "Follow it with:\n  %s\n", followNodeGroupWorkCommand(clusterID))
		return nil
	},
})

func init() {
	registerNodeGroupWriteFlags(clusterNodeGroupAbandonResizeCmd)
	registerStructuredOutputFlags(clusterNodeGroupAbandonResizeCmd)
	clusterNodeGroupCmd.AddCommand(clusterNodeGroupAbandonResizeCmd)
}
