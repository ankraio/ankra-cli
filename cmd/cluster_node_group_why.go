package cmd

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// nodeGroupWhyArgs is the Args check of `node-group autoscaling why`: the
// cluster and the -o value, refused before the cluster is looked up. The
// group is a flag, not a second argument, so `--cluster prod workers` cannot
// be read as naming two clusters or as naming a group.
var nodeGroupWhyArgs = cobra.MatchAll(cobra.ExactArgs(1), func(cmd *cobra.Command, args []string) error {
	_, formatError := structuredFormatFromFlags(cmd)
	return formatError
})

var clusterNodeGroupAutoscalingWhyCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "why <cluster_id|name>",
	Short: "Show why the Cluster Autoscaler keeps each autoscaled node",
	Long: `Show, for each node of the cluster's autoscaled node groups (or managed node
pools), whether a Cluster Autoscaler scale-down rule keeps it and which: the
pod, PodDisruptionBudget or volume that holds it, a pod it waits for to
finish, the group at its minimum, a node busier than the utilization
threshold, or a recent scale-up.

The answer comes from Ankra's copy of the cluster, judged with the upstream
autoscaler's rules and the flags its Deployment runs with, so it needs no
access to the cluster and no autoscaler log. Each node is:

  kept           a rule keeps it. Each pod that keeps it is listed with the
                 first rule it meets, so clearing one can show another. Up to
                 25 reasons are listed, and the rest are counted
  none found     no rule Ankra can check keeps it. The autoscaler still waits
                 for the node to stay unneeded for --scale-down-unneeded-time
                 and checks its pods fit on other nodes, neither of which
                 Ankra can see, so this is not a promise it goes
  being removed  the autoscaler has started removing it
  unknown        Ankra could not judge it, and says why: its copy of the
                 cluster is out of date, the node's pods are not in it, the
                 cluster runs no autoscaler, or the answer depends on a flag
                 or a release of the autoscaler it could not read

--group narrows the answer to one group and --node to one node. Exits 3 when
the group or node is not one of the cluster's autoscaled ones. When Ankra
cannot tell, because its copy is out of date or it does not autoscale the
cluster, the answer is unknown instead.`,
	Example: `  ankra cluster node-group autoscaling why prod
  ankra cluster node-group autoscaling why prod --group workers
  ankra cluster node-group autoscaling why prod --node prod-workers-3
  ankra cluster node-group autoscaling why prod -o json`,
	Args: nodeGroupWhyArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		groupName, _ := cmd.Flags().GetString("group")
		nodeName, _ := cmd.Flags().GetString("node")
		ctx, cancel := hostedLogsContext(cmd)
		defer cancel()
		explanation, getError := apiClient.GetAutoscalerScaleDown(ctx, clusterID, groupName, nodeName)
		if getError != nil {
			return clusterSettingRouteError("reading why its autoscaled nodes stay",
				client.ClusterListItem{ID: clusterID, Name: args[0]}, getError)
		}
		if handled, renderError := renderStructured(cmd, explanation); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		printAutoscalerScaleDown(cmd.OutOrStdout(), args[0], explanation)
		return nil
	},
})

// printAutoscalerScaleDown writes the human answer: the autoscaler and the
// copy it was judged from, the groups, each node with its reasons and what
// could not be judged about it, and the cluster-wide limits.
func printAutoscalerScaleDown(out io.Writer, clusterName string, explanation *client.AutoscalerScaleDown) {
	_, _ = fmt.Fprintf(out, "Cluster '%s': %s\n", clusterName, describeScaleDownAutoscaler(explanation))
	_, _ = fmt.Fprintf(out, "Ankra's copy of the cluster: %s\n", describeScaleDownCopy(explanation))
	if len(explanation.Groups) > 0 {
		rows := make([]table.Row, 0, len(explanation.Groups))
		for _, group := range explanation.Groups {
			rows = append(rows, table.Row{group.Name, optionalCount(group.NodeCount), group.MinCount, group.MaxCount,
				optionalCount(group.AutoscalerTargetSize), optionalCount(group.RemovableCount)})
		}
		_, _ = fmt.Fprintln(out)
		renderRoundedTable(out, table.Row{"Group", "Nodes", "Min", "Max", "Autoscaler target", "Removable"}, rows)
	}
	if len(explanation.Nodes) == 0 && areScaleDownNodesKnown(explanation) {
		_, _ = fmt.Fprintln(out, "\nNo autoscaled node to explain.")
	}
	for _, node := range explanation.Nodes {
		printScaleDownNode(out, node)
	}
	if explanation.NodesNotListed > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more autoscaled nodes are not listed; narrow the answer with --group or --node to see them.\n",
			explanation.NodesNotListed)
	}
	if len(explanation.Limits) > 0 {
		_, _ = fmt.Fprintln(out, "\nWhat Ankra cannot tell:")
		for _, limit := range explanation.Limits {
			_, _ = fmt.Fprintf(out, "  - %s\n", limit.Message)
		}
	}
}

// printScaleDownNode writes one node: its verdict, its reasons and what could
// not be judged. Only what the platform's summary says beyond those is
// printed above them.
func printScaleDownNode(out io.Writer, node client.ScaleDownNode) {
	group := ""
	if node.Group != "" {
		group = " (" + node.Group + ")"
	}
	_, _ = fmt.Fprintf(out, "\n%s%s: %s\n", node.Name, group, strings.ReplaceAll(node.Verdict, "_", " "))
	if summary := scaleDownSummaryBeyondTheList(node); summary != "" {
		_, _ = fmt.Fprintf(out, "  %s\n", summary)
	}
	for _, reason := range node.Reasons {
		_, _ = fmt.Fprintf(out, "  - %s\n", reason.Message)
	}
	if node.ReasonsNotListed > 0 {
		_, _ = fmt.Fprintf(out, "  - and %d more reasons (the platform lists the first %d)\n", node.ReasonsNotListed,
			len(node.Reasons))
	}
	for _, unknown := range node.Unknowns {
		_, _ = fmt.Fprintf(out, "  ? %s\n", unknown.Message)
	}
}

// scaleDownSummaryBeyondTheList answers the platform's summary of a node
// without the reason or unknown it opens with, which the list below it
// carries, and without the count of the other reasons. A summary that opens
// with something else is answered whole.
func scaleDownSummaryBeyondTheList(node client.ScaleDownNode) string {
	for _, reason := range node.Reasons {
		if rest, isListed := strings.CutPrefix(node.Summary, "Kept: "+reason.Message); isListed {
			return strings.TrimSpace(keptByMorePattern.ReplaceAllString(rest, ""))
		}
	}
	for _, unknown := range node.Unknowns {
		if rest, isListed := strings.CutPrefix(node.Summary, "Ankra cannot judge this node: "+unknown.Message); isListed {
			return strings.TrimSpace(rest)
		}
	}
	return node.Summary
}

// keptByMorePattern is the count the platform adds to a kept node's summary
// when more than one reason keeps it.
var keptByMorePattern = regexp.MustCompile(`^ \d+ more reasons? keeps? it too\.`)

// areScaleDownNodesKnown reports whether an answer without nodes means there
// are none: not when the platform has not read the cluster's nodes, or does
// not know which are autoscaled.
func areScaleDownNodesKnown(explanation *client.AutoscalerScaleDown) bool {
	if explanation.ClusterCopy.State == "not_synced" {
		return false
	}
	for _, group := range explanation.Groups {
		if group.NodeCount == nil {
			return false
		}
	}
	for _, limit := range explanation.Limits {
		if limit.Code == "autoscaled_groups_unknown" {
			return false
		}
	}
	return true
}

// describeScaleDownAutoscaler says whether the autoscaler runs and whose
// settings the rules were applied with.
func describeScaleDownAutoscaler(explanation *client.AutoscalerScaleDown) string {
	autoscaler := explanation.Autoscaler
	settings := "its own flags"
	if autoscaler.SettingsSource != "deployment" {
		settings = "upstream's default flags"
	}
	switch autoscaler.State {
	case "running":
		release, rules := " release not known,", "the rules every release shares"
		if autoscaler.Version != "" {
			release = " release " + autoscaler.Version + ","
			rules = "release " + autoscaler.RulesVersion + " rules"
		}
		return fmt.Sprintf("the Cluster Autoscaler runs (%s/%s,%s judged with %s and %s)",
			autoscaler.Namespace, autoscaler.Deployment, release, settings, rules)
	case "not_running":
		return fmt.Sprintf("the Cluster Autoscaler %s/%s has no ready replica, so it removes no node",
			autoscaler.Namespace, autoscaler.Deployment)
	case "not_found":
		return "no Cluster Autoscaler runs on it, so nothing removes its nodes"
	default:
		return "whether the Cluster Autoscaler runs is not known"
	}
}

// describeScaleDownCopy says how current the copy the answer was judged
// from is.
func describeScaleDownCopy(explanation *client.AutoscalerScaleDown) string {
	clusterCopy := explanation.ClusterCopy
	age := ""
	if clusterCopy.AgeSeconds != nil {
		age = fmt.Sprintf(" (%s old)", formatAgeSeconds(*clusterCopy.AgeSeconds))
	}
	switch clusterCopy.State {
	case "fresh":
		return "current" + age
	case "reconcile_pending":
		return "current" + age + ", not yet checked against a full listing since the agent restarted"
	case "stale":
		return "out of date" + age
	default:
		return "not read yet"
	}
}

// formatAgeSeconds writes an age in the largest whole unit: 45s, 12m, 3h.
func formatAgeSeconds(seconds int64) string {
	switch {
	case seconds >= 3600:
		return strconv.FormatInt(seconds/3600, 10) + "h"
	case seconds >= 60:
		return strconv.FormatInt(seconds/60, 10) + "m"
	default:
		return strconv.FormatInt(seconds, 10) + "s"
	}
}

// optionalCount writes a count the platform may not know as "-".
func optionalCount(count *int) string {
	if count == nil {
		return "-"
	}
	return strconv.Itoa(*count)
}

func init() {
	clusterNodeGroupAutoscalingWhyCmd.Flags().String("group", "", "Explain only the nodes of this node group or managed node pool")
	clusterNodeGroupAutoscalingWhyCmd.Flags().String("node", "", "Explain only this node")
	registerStructuredOutputFlags(clusterNodeGroupAutoscalingWhyCmd)
	clusterNodeGroupAutoscalingCmd.AddCommand(clusterNodeGroupAutoscalingWhyCmd)
}
