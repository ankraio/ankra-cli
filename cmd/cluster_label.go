package cmd

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

var errSettingAnswerIncomplete = errors.New("the answer does not say what was stored")

// clusterSettingWriteError words a change of a cluster setting that did not
// work, or whose outcome is not known. check is the command that shows it,
// empty when none does and setting it again is safe.
func clusterSettingWriteError(operation string, check string, cluster client.ClusterListItem, writeError error) error {
	action := operation + " for cluster '" + cluster.Name + "'"
	if check != "" {
		if unconfirmed := unconfirmedWrite(action, check+" --cluster "+cluster.Name, writeError); unconfirmed != nil {
			return unconfirmed
		}
	} else if !isWriteOutcomeKnown(writeError) {
		return withExitCode(exitError, fmt.Errorf(
			"%s: the outcome is unknown, so it may or may not have been done (%w). Setting it again is safe", action, writeError))
	}
	return clusterSettingRouteError(operation, cluster, writeError)
}

func newClusterLabelCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "label",
		Short: "Show or change a cluster's labels",
		Long: `Show or change the free-form labels of a cluster. A dynamic cluster group
selects clusters by their labels, so changing a label can move the cluster into
or out of a group, and with it the access that members hold through that group.

Changing labels needs permission to change clusters across the organisation
(clusters.write).`,
		Example: `  ankra cluster label list
  ankra cluster label set tier=gold team=payments --cluster prod
  ankra cluster label rm team --cluster prod`,
	}
	command.AddCommand(newClusterLabelListCommand(), newClusterLabelSetCommand(), newClusterLabelRemoveCommand())
	return command
}

func newClusterLabelListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List a cluster's labels",
		Long: `List the labels of the cluster, and its environment, which a dynamic cluster
group reads next to the labels.`,
		Example: `  ankra cluster label list
  ankra cluster label list --cluster prod -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			labels, getError := apiClient.GetClusterLabels(ctx, cluster.ID)
			if getError != nil {
				return clusterSettingRouteError("reading labels", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, labels)
			}
			printClusterLabels(command.OutOrStdout(), cluster, labels)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterLabelSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set <key>=<value>...",
		Short: "Add labels to a cluster or change their values",
		Long: `Add labels to the cluster, or change the value of labels it has. Labels you do
not name stay as they are.`,
		Example: `  ankra cluster label set tier=gold
  ankra cluster label set tier=gold team=payments --cluster prod`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			labels, parseError := parseClusterLabelArguments(arguments)
			if parseError != nil {
				return parseError
			}
			return runClusterLabelChange(command, client.ClusterLabelsChange{Set: labels})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterLabelRemoveCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "rm <key>...",
		Aliases: []string{"remove"},
		Short:   "Remove labels from a cluster",
		Example: `  ankra cluster label rm team
  ankra cluster label rm team tier --cluster prod`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			for _, key := range arguments {
				if key == "" || strings.Contains(key, "=") {
					return withExitCode(exitUsage, fmt.Errorf("%q is not a label key; name the key alone, without a value", key))
				}
			}
			return runClusterLabelChange(command, client.ClusterLabelsChange{Remove: arguments})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func runClusterLabelChange(command *cobra.Command, change client.ClusterLabelsChange) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	labels, updateError := apiClient.UpdateClusterLabels(ctx, cluster.ID, change)
	if updateError == nil && labels.Labels == nil {
		updateError = errSettingAnswerIncomplete
	}
	if updateError != nil {
		return clusterSettingWriteError("changing labels", "ankra cluster label list", cluster, updateError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, labels)
	}
	printClusterLabels(command.OutOrStdout(), cluster, labels)
	return nil
}

func parseClusterLabelArguments(arguments []string) (map[string]string, error) {
	labels := make(map[string]string, len(arguments))
	for _, argument := range arguments {
		key, value, hasValue := strings.Cut(argument, "=")
		if !hasValue || key == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("%q is not a label; write it as <key>=<value>", argument))
		}
		if _, isRepeated := labels[key]; isRepeated {
			return nil, withExitCode(exitUsage, fmt.Errorf("the label %q is given twice", key))
		}
		labels[key] = value
	}
	return labels, nil
}

func printClusterLabels(out io.Writer, cluster client.ClusterListItem, labels *client.ClusterLabels) {
	if labels.Environment != nil && *labels.Environment != "" {
		_, _ = fmt.Fprintf(out, "Environment: %s\n", *labels.Environment)
	}
	if len(labels.Labels) == 0 {
		_, _ = fmt.Fprintf(out, "Cluster '%s' has no labels.\n", cluster.Name)
		return
	}
	_, _ = fmt.Fprintf(out, "Labels of cluster '%s':\n", cluster.Name)
	keys := make([]string, 0, len(labels.Labels))
	for key := range labels.Labels {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	rows := make([]table.Row, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, table.Row{key, labels.Labels[key]})
	}
	renderRoundedTable(out, table.Row{"Key", "Value"}, rows)
}

func init() {
	clusterCmd.AddCommand(newClusterLabelCommand())
}
