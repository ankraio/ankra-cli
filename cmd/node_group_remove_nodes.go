package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// removeNodesFlag names the nodes a node-group scale-down removes instead of
// the ones the platform picks (remove_nodes on the wire). On 2026-12-11 a
// lowered autoscaling max picked two busy CI nodes over two idle, cordoned
// ones and cut the pipeline steps running on them; naming the nodes is how
// the cordoned ones go instead.
const removeNodesFlag = "remove-nodes"

// Flag usages for --remove-nodes on the writes that scale a group down.
const (
	removeNodesScaleUsage = "Comma-separated nodes this scale-down removes, instead of the ones the platform " +
		"picks: each node's server name, Kubernetes node name, providerID or server id, exactly as many as the " +
		"scale-down removes (the group's node count minus <count>). The platform refuses the request, and changes " +
		"nothing, when a name is not a node of the group or the number does not match"
	removeNodesAutoscalingUsage = "Comma-separated nodes the scale-down to a lowered --max removes, instead of the " +
		"least busy ones: each node's server name, Kubernetes node name, providerID or server id, exactly as many " +
		"as the scale-down removes (the group's node count minus --max). Lowering --min and --max and removing " +
		"chosen nodes is then one write. The platform refuses the request, and changes nothing, when a name is " +
		"not a node of the group or the number does not match"
)

// registerRemoveNodesFlag adds --remove-nodes to command.
func registerRemoveNodesFlag(command *cobra.Command, usage string) {
	command.Flags().StringSlice(removeNodesFlag, nil, usage)
}

// removeNodesFromFlags reads --remove-nodes: nil when it was not given, the
// trimmed names otherwise. A blank name or a name given twice exits 2 before
// anything is sent; whether each name is a node of the group, and whether
// their number is what the scale-down removes, the platform decides.
func removeNodesFromFlags(command *cobra.Command) ([]string, error) {
	if !command.Flags().Changed(removeNodesFlag) {
		return nil, nil
	}
	rawNames, _ := command.Flags().GetStringSlice(removeNodesFlag)
	names := make([]string, 0, len(rawNames))
	seen := map[string]bool{}
	for _, rawName := range rawNames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s holds a blank node name; name each node to remove",
				removeNodesFlag))
		}
		if seen[name] {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s names node '%s' twice; name each node to remove once",
				removeNodesFlag, name))
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--%s names no node; name each node to remove", removeNodesFlag))
	}
	return names, nil
}
