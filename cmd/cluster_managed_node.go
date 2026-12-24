package cmd

import (
	"errors"
	"fmt"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

const managedNodeProviderFlagHelp = "Managed Kubernetes provider; only ankracloud_k8s (Ankra Cloud Kubernetes) has node actions today"

var managedNodeCmd = &cobra.Command{
	Use:   "node",
	Short: "List, restart and read the console of a managed cluster's nodes",
	Long: `Act on the servers behind a managed cluster's nodes, below Kubernetes.

Ankra Cloud Kubernetes (ankracloud_k8s) nodes are servers of the cluster's
Ankra Cloud account, and Ankra has no SSH lane to them. These commands are
the way in when the node itself is in trouble, a wedged container runtime
for example: read the server's serial console, then restart the server.
Other managed providers answer that they do not support node actions.`,
}

var managedNodeListCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "list <cluster_id|name>",
	Short: "List the servers behind a managed cluster's nodes",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		result, listError := apiClient.ListManagedClusterNodes(provider, clusterID)
		if listError != nil {
			return fmt.Errorf("listing managed cluster nodes: %w", listError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		if len(result.Nodes) == 0 {
			fmt.Println("No nodes with a server yet.")
			return nil
		}
		fmt.Printf("%-40s  %-16s  %-12s  %-8s  %s\n", "NODE", "POOL", "STATE", "READY", "SERVER")
		for _, node := range result.Nodes {
			fmt.Printf("%-40s  %-16s  %-12s  %-8s  %s\n", node.NodeName, node.NodePool, node.State,
				managedNodeReadiness(node.IsReady), node.ServerID)
		}
		return nil
	},
})

var managedNodeRestartCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "restart <cluster_id|name>",
	Short: "Restart the server behind a managed cluster node",
	Long: `Restart (power-cycle) the server behind one node of a managed cluster.

Every pod on the node is interrupted until the server is back, and the API of
a single-server cluster (an Ankra Cloud dev cluster) is unreachable meanwhile.
Name the node with --node; a cluster with exactly one node needs no --node.
The restart is recorded in the organisation audit log.`,
	Example: `  ankra cluster managed node restart datum-solution
  ankra cluster managed node restart prod-1 --node prod-1-workers-a --yes`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		nodeName, nodeError := resolveManagedNodeName(cmd, provider, clusterID)
		if nodeError != nil {
			return nodeError
		}
		isConfirmed, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Restart node %q of cluster %s? Every pod on it is interrupted until it is back. [y/N]: ",
				nodeName, clusterTarget(args[0], clusterID)), isConfirmed); confirmError != nil {
			return confirmError
		}
		result, restartError := apiClient.RestartManagedClusterNode(provider, clusterID, nodeName)
		if restartError != nil {
			return fmt.Errorf("restarting managed cluster node: %w", restartError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		fmt.Println(text.FgGreen.Sprint("Node restart initiated."))
		fmt.Printf("  Node: %s\n", result.NodeName)
		fmt.Printf("  Server: %s\n", result.ServerID)
		if result.ProviderOperationID != "" {
			fmt.Printf("  Provider operation: %s\n", result.ProviderOperationID)
		}
		fmt.Printf("Check it with: ankra cluster managed node list %s\n", args[0])
		return nil
	},
})

var managedNodeConsoleCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "console <cluster_id|name>",
	Short: "Print the tail of the serial console of a managed cluster node's server",
	Long: `Print the last 64 KiB of the serial console of the server behind one node
of a managed cluster: kernel, systemd and cloud-init output. It may carry
ANSI escapes. Name the node with --node; a cluster with exactly one node
needs no --node. Each read is recorded in the organisation audit log.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		provider, providerError := parseManagedProviderFlag(cmd)
		if providerError != nil {
			return providerError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		nodeName, nodeError := resolveManagedNodeName(cmd, provider, clusterID)
		if nodeError != nil {
			return nodeError
		}
		result, consoleError := apiClient.GetManagedClusterNodeConsole(provider, clusterID, nodeName)
		if consoleError != nil {
			return fmt.Errorf("reading managed cluster node console: %w", consoleError)
		}
		if handled, renderError := renderStructured(cmd, result); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}
		if result.IsTruncated {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "(console truncated to its last 64 KiB)")
		}
		if result.Console == "" {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "The console is empty.")
			return nil
		}
		fmt.Print(result.Console)
		if !strings.HasSuffix(result.Console, "\n") {
			fmt.Println()
		}
		return nil
	},
})

// resolveManagedNodeName answers the --node value, or the cluster's only
// node when --node is not given. A cluster with several nodes and no --node
// is a usage error that names them.
func resolveManagedNodeName(cmd *cobra.Command, provider client.ManagedK8sProvider, clusterID string) (string, error) {
	nodeName, _ := cmd.Flags().GetString("node")
	if strings.TrimSpace(nodeName) != "" {
		return strings.TrimSpace(nodeName), nil
	}
	listing, listError := apiClient.ListManagedClusterNodes(provider, clusterID)
	if listError != nil {
		return "", fmt.Errorf("listing managed cluster nodes to pick one: %w", listError)
	}
	switch len(listing.Nodes) {
	case 0:
		return "", errors.New("the cluster has no node with a server yet")
	case 1:
		return listing.Nodes[0].NodeName, nil
	default:
		names := make([]string, 0, len(listing.Nodes))
		for _, node := range listing.Nodes {
			names = append(names, node.NodeName)
		}
		return "", withExitCode(exitUsage, fmt.Errorf("the cluster has %d nodes; name one with --node (%s)",
			len(names), strings.Join(names, ", ")))
	}
}

// managedNodeReadiness renders a node's readiness; an unknown one reads as
// unknown, never as not ready.
func managedNodeReadiness(isReady *bool) string {
	switch {
	case isReady == nil:
		return "unknown"
	case *isReady:
		return "yes"
	default:
		return "no"
	}
}

func init() {
	for _, command := range []*cobra.Command{managedNodeListCmd, managedNodeRestartCmd, managedNodeConsoleCmd} {
		command.Flags().String("provider", string(client.ManagedK8sProviderAnkraCloudK8s), managedNodeProviderFlagHelp)
	}
	managedNodeRestartCmd.Flags().String("node", "", "Kubernetes node name (default: the cluster's only node)")
	managedNodeRestartCmd.Flags().BoolP("yes", "y", false, "Skip confirmation prompt")
	managedNodeConsoleCmd.Flags().String("node", "", "Kubernetes node name (default: the cluster's only node)")

	markDeprecatedForGenericVerb("ankra cluster nodes list <cluster_id|name>", managedNodeListCmd)
	markDeprecatedForGenericVerb("ankra cluster nodes restart <cluster_id|name> <node>", managedNodeRestartCmd)
	markDeprecatedForGenericVerb("ankra cluster nodes console <cluster_id|name> <node>", managedNodeConsoleCmd)

	managedNodeCmd.AddCommand(managedNodeListCmd, managedNodeRestartCmd, managedNodeConsoleCmd)
	managedCmd.AddCommand(managedNodeCmd)
	registerStructuredOutputFlags(managedNodeListCmd, managedNodeRestartCmd, managedNodeConsoleCmd)
}
