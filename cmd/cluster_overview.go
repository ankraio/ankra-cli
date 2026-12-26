package cmd

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newClusterOverviewCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "overview",
		Short: "Show a cluster's health, nodes, pods, add-ons and GitOps state at a glance",
		Long: `Show what the cluster's overview page shows at a glance: health, agent, GitOps
connection, nodes, pods, add-ons, ingresses and the latest operation, and what
stopped the cluster's setup when something did. Use -o json for the whole
answer.`,
		Example: `  ankra cluster overview
  ankra cluster overview --cluster prod -o json`,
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
			overview, getError := apiClient.GetClusterOverview(ctx, cluster.ID)
			if getError != nil {
				return clusterSettingRouteError("reading the overview", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, overview)
			}
			printClusterOverview(command.OutOrStdout(), overview)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printClusterOverview(out io.Writer, overview *client.ClusterOverview) {
	_, _ = fmt.Fprintf(out, "Cluster:     %s\n", overview.ClusterInfo.Name)
	if overview.ClusterInfo.Environment != nil && *overview.ClusterInfo.Environment != "" {
		_, _ = fmt.Fprintf(out, "Environment: %s\n", *overview.ClusterInfo.Environment)
	}
	_, _ = fmt.Fprintf(out, "Kubernetes:  %s\n", overview.ClusterInfo.KubernetesVersion)
	if overview.HealthScore.Status == "unknown" {
		_, _ = fmt.Fprintln(out, "Health:      not known")
	} else {
		_, _ = fmt.Fprintf(out, "Health:      %s (score %d)\n", overview.HealthScore.Status, overview.HealthScore.Score)
	}
	_, _ = fmt.Fprintf(out, "Agent:       %s\n", overviewAgentText(overview))
	_, _ = fmt.Fprintf(out, "GitOps:      %s\n", overviewGitText(overview))
	// Without a single read of the cluster, a count of zero is not a finding.
	isNeverRead := overview.CacheInfo.StalenessSeconds < 0 && overview.NodeStats.Total == 0 && overview.PodStats.Total == 0
	if isNeverRead {
		_, _ = fmt.Fprintln(out, "Nodes, pods, ingresses and namespaces: not read yet")
	} else {
		_, _ = fmt.Fprintf(out, "Nodes:       %d ready of %d\n", overview.NodeStats.Ready, overview.NodeStats.Total)
		_, _ = fmt.Fprintf(out, "Pods:        %d running of %d, %d pending, %d failed\n",
			overview.PodStats.Running, overview.PodStats.Total, overview.PodStats.Pending, overview.PodStats.Failed)
	}
	_, _ = fmt.Fprintf(out, "Add-ons:     %d healthy of %d, %d degraded\n",
		overview.AddonStats.Healthy, overview.AddonStats.Total, overview.AddonStats.Degraded)
	if !isNeverRead {
		_, _ = fmt.Fprintf(out, "Ingresses:   %d, %d with TLS\n", overview.IngressStats.Total, overview.IngressStats.WithTLS)
		_, _ = fmt.Fprintf(out, "Namespaces:  %d\n", overview.NamespaceCount)
	}
	if operation := overview.RecentOperation; operation != nil {
		_, _ = fmt.Fprintf(out, "Operation:   %s, %s (%s)\n", operation.Name, operation.Status, operation.ID)
	}
	if isNeverRead {
		_, _ = fmt.Fprintln(out, "Read:        never")
	} else if overview.CacheInfo.StalenessSeconds < 0 {
		_, _ = fmt.Fprintln(out, "Read:        how old these numbers are is not known")
	} else {
		_, _ = fmt.Fprintf(out, "Read:        %d seconds ago\n", overview.CacheInfo.StalenessSeconds)
	}
	if stopped := overview.SetupStopped; stopped != nil {
		_, _ = fmt.Fprintf(out, "\nThe cluster's setup stopped (%s) at operation %s.\n", stopped.Status, stopped.ExecutionID)
		if stopped.ErrorExcerpt != nil && *stopped.ErrorExcerpt != "" {
			_, _ = fmt.Fprintf(out, "%s\n", *stopped.ErrorExcerpt)
		}
	}
	if rejection := overview.CredentialRejection; rejection != nil {
		_, _ = fmt.Fprintf(out, "\n%s refused credential '%s': replace its %s.\n", rejection.Provider, rejection.CredentialName, rejection.SecretName)
	}
}

func overviewAgentText(overview *client.ClusterOverview) string {
	agent := overview.AgentStatus
	parts := []string{"offline"}
	if agent.IsOnline {
		parts[0] = "online"
	}
	if agent.Version != nil && *agent.Version != "" {
		parts = append(parts, "version "+*agent.Version)
	}
	if agent.UpgradeAvailable && agent.LatestVersion != nil {
		parts = append(parts, *agent.LatestVersion+" available")
	}
	if !agent.IsOnline && agent.LastCheckin != nil {
		parts = append(parts, "last seen "+*agent.LastCheckin)
	}
	return strings.Join(parts, ", ")
}

func overviewGitText(overview *client.ClusterOverview) string {
	if !overview.GitStatus.Connected {
		return "not connected"
	}
	text := optionalText(overview.GitStatus.RepositoryURL)
	if overview.GitStatus.Branch != nil && *overview.GitStatus.Branch != "" {
		text += " (" + *overview.GitStatus.Branch + ")"
	}
	return text
}

func newClusterArchitectureCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "architecture",
		Short: "Show what runs in a cluster and what connects to what",
		Long: `Show the cluster as Ankra knows it: who owns each namespace, its entry points,
Services, workloads and storage, and the connections between them. A connection
is only listed when a Kubernetes object declares it or Ankra has it on record;
nothing is inferred from names or traffic.

A large cluster is not drawn in full: the parts of a namespace are listed only
when it is expanded, and the command says when a limit was reached. Use
--application to expand an application's namespaces and their neighbours.`,
		Example: `  ankra cluster architecture
  ankra cluster architecture --application 0b7c4d11-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster architecture --cluster prod -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			applicationID, _ := command.Flags().GetString("application")
			environmentID, _ := command.Flags().GetString("environment")
			if environmentID != "" && applicationID == "" {
				return withExitCode(exitUsage, errors.New("--environment narrows --application; give both"))
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			architecture, getError := apiClient.GetClusterArchitecture(ctx, cluster.ID, applicationID, environmentID)
			if getError != nil {
				return clusterSettingRouteError("reading the architecture map", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, architecture)
			}
			printClusterArchitecture(command.OutOrStdout(), cluster, architecture)
			return nil
		},
	}
	command.Flags().String("application", "", "Application id: expand its namespaces and the ones they connect to")
	command.Flags().String("environment", "", "With --application, only its installations in this environment id")
	registerStructuredOutputFlags(command)
	return command
}

func printClusterArchitecture(out io.Writer, cluster client.ClusterListItem, architecture *client.ClusterArchitecture) {
	switch architecture.Mirror {
	case "not_synced":
		_, _ = fmt.Fprintf(out, "Ankra has not read cluster '%s' yet, so there is nothing to show.\n", cluster.Name)
		return
	case "stale":
		_, _ = fmt.Fprintf(out, "Ankra's copy of the cluster is out of date; it was last updated %s.\n\n", optionalText(architecture.ObservedAt))
	}
	if len(architecture.Groups) == 0 {
		_, _ = fmt.Fprintf(out, "The map of cluster '%s' is empty.\n", cluster.Name)
		return
	}
	namespaceRows := make([]table.Row, 0, len(architecture.Groups))
	for _, group := range architecture.Groups {
		owner := strings.ReplaceAll(group.Owner.Kind, "_", " ")
		if group.Owner.Name != nil && *group.Owner.Name != "" {
			owner += " " + *group.Owner.Name
		}
		namespaceRows = append(namespaceRows, table.Row{
			group.Namespace, owner, group.Counts.EntryPoints, group.Counts.Services,
			group.Counts.Workloads, group.Counts.Storage, yesOrNo(group.Expanded),
		})
	}
	renderRoundedTable(out, table.Row{"Namespace", "Owner", "Entry points", "Services", "Workloads", "Storage", "Expanded"}, namespaceRows)
	if len(architecture.Nodes) > 0 {
		partRows := make([]table.Row, 0, len(architecture.Nodes))
		for _, node := range architecture.Nodes {
			partRows = append(partRows, table.Row{node.ID, strings.ReplaceAll(node.State, "_", " "), optionalText(node.Detail)})
		}
		renderRoundedTable(out, table.Row{"Part", "State", "Detail"}, partRows)
	}
	if len(architecture.Edges) > 0 {
		connectionRows := make([]table.Row, 0, len(architecture.Edges))
		for _, edge := range architecture.Edges {
			connectionRows = append(connectionRows, table.Row{edge.From, strings.ReplaceAll(edge.Says, "_", " "), edge.To})
		}
		renderRoundedTable(out, table.Row{"From", "Connection", "To"}, connectionRows)
	}
	if architecture.Capped {
		_, _ = fmt.Fprintln(out, "This is not the whole cluster: a size limit was reached, or an object could not be read in full.")
	}
	if len(architecture.NotDrawn) > 0 {
		_, _ = fmt.Fprintf(out, "Not on the map: %s.\n", strings.ReplaceAll(strings.Join(architecture.NotDrawn, ", "), "_", " "))
	}
}

func init() {
	clusterCmd.AddCommand(newClusterOverviewCommand(), newClusterArchitectureCommand())
}
