package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

var clusterStacksCmd = &cobra.Command{
	Use:   "stacks",
	Short: "Manage stacks for clusters",
	Long:  "Commands to list, create, delete, rename, redeploy, uninstall and install stacks, and view their history.",
}

const stackManifestReadHelp = `The CLI fetches the listing each time. Health comes from stored reports.
Use --cluster for a fresh cluster state lookup. The CLI ignores the state
cached in a saved selection.

For a named stack, the CLI can make up to two extra requests for missing
manifest details. It reads the draft once for new or edited manifests
and the stack once for unchanged ones. The requests share a ten-second
timeout. An edit between reads can make the kind or declared namespace
newer than the listed status. Namespace variables appear as written.
A dash means the value is unavailable. It implies neither a default
namespace nor cluster-wide scope.`

var clusterStacksListCmd = &cobra.Command{
	Use:   "list [stack name]",
	Short: "List stacks and their last deploy, or show one stack in detail",
	Long: `Show when each stack's last deploy started (UTC) and how it ended.
The last deploy is the newest deploy that touched the stack itself or any
of its parts. A description-only change counts. An open draft shows its
own wave and can hide deployed state.

Attention counts each affected part once. Check for jobs that failed or
timed out and for parts marked Unhealthy or Missing. An active job takes
precedence over health. On a locked or uninstalled stack, check for failed
removals. "At least" means some parts could not be assessed. "Not reported"
means the platform gave too little information. "Last reported" means
the CLI cannot confirm that work is still in progress.

Pass a name for the same detail as 'ankra cluster stacks get <name>'.

` + stackManifestReadHelp,
	Example: `  ankra cluster stacks list
  ankra cluster stacks list --cluster staging -o json
  ankra cluster stacks list checkout`,
	Args: cobra.MaximumNArgs(1),
	RunE: runClusterStacksList,
}

var clusterStacksGetCmd = &cobra.Command{
	Use:   "get <name>",
	Short: "Show a stack's last deploy and each part's job and health",
	Long: `Read a stack from the cluster's stack listing. The last deploy is the
newest deploy that touched the stack itself or any of its parts, even a
change to the description alone. Each part's job comes from its own latest
deploy. A superseded failure no longer counts against that part.
"Last reported" means the CLI cannot confirm that work is still in
progress. A failed removal can leave other parts waiting.

An open draft shows its own wave and can hide deployed state. The last
recorded job still belongs to the deployed part.

` + stackManifestReadHelp + `

Use -o json or -o yaml for last_deploy, job, health, health_read_at and
health_unknown_reason as the platform reported them.`,
	Example: `  ankra cluster stacks get checkout
  ankra cluster stacks get checkout --cluster staging -o yaml`,
	Args: cobra.ExactArgs(1),
	RunE: runClusterStacksList,
}

func runClusterStacksList(cmd *cobra.Command, args []string) error {
	cluster, err := resolveActiveCluster(cmd)
	if err != nil {
		return err
	}
	stacks, err := apiClient.ListClusterStacks(cluster.ID)
	if err != nil {
		return fmt.Errorf("listing stacks: %w", err)
	}
	annotateStackPortalURLs(cluster, stacks)

	// A persisted selection contains the state at selection time. Only
	// --cluster resolved the cluster afresh for this invocation.
	var clusterState string
	if clusterFlagOverride(cmd) != "" {
		clusterState = strings.ToLower(cluster.State)
		if strings.EqualFold(cluster.Kind, "sandbox") {
			clusterState = "online"
		}
	}
	if len(args) == 1 {
		name := strings.TrimSpace(args[0])
		for i := range stacks {
			stack := &stacks[i]
			if !strings.EqualFold(stack.Name, name) {
				continue
			}
			fillStackManifestIdentities(cmd.Context(), cluster.ID, stack, stacks[i+1:])
			if rendered, err := renderStructured(cmd, stack); rendered || err != nil {
				return err
			}
			printStackDetails(cluster, stack, stackPageStates(stacks, clusterState)[stack.ResponsePage])
			return nil
		}
		return withExitCode(exitNotFound, fmt.Errorf("stack %q not found on the active cluster", name))
	}
	if stacks == nil {
		stacks = []client.ClusterStackListItem{}
	}
	if rendered, err := renderStructured(cmd, stacks); rendered || err != nil {
		return err
	}
	if len(stacks) == 0 {
		fmt.Println("No stacks found for the active cluster.")
		return nil
	}
	printStackTable(stacks, stackPageStates(stacks, clusterState))
	return nil
}

func printStackDetails(cluster client.ClusterListItem, stack *client.ClusterStackListItem, clusterState string) {
	status := readStackStatus(stack, clusterState)
	fmt.Println("Stack Details:")
	fmt.Printf("  Name:         %s\n", stack.Name)
	fmt.Printf("  Description:  %s\n", stack.Description)
	fmt.Printf("  State:        %s\n", status.state)
	if status.partlyUninstalled {
		fmt.Println("  Uninstall:    Partly uninstalled. At least one part still reports up.")
	} else if stack.Uninstalled && !status.draft {
		fmt.Printf("  Uninstalled:  yes. Once removals finish and the cluster is online,\n"+
			"                'ankra cluster stacks install %s --cluster %s' deploys it again\n",
			stack.Name, stackInstallationClusterFlag(cluster))
	}
	if status.draft {
		fmt.Printf("  Draft wave:   %s\n", formatDeployWave(stack.DeployWave))
	} else {
		fmt.Printf("  Deploy wave:  %s\n", formatDeployWave(stack.DeployWave))
	}
	fmt.Printf("  Last deploy:  %s\n", status.deploy)
	fmt.Printf("  Attention:    %s\n", status.attention)
	fmt.Printf("  Manifests:    %d\n", len(stack.Manifests))
	fmt.Printf("  Addons:       %d\n", len(stack.Addons))
	fmt.Printf("  Applications: %d\n", len(stack.Applications))
	if stack.PortalURL != "" {
		fmt.Printf("  Portal:       %s\n", stack.PortalURL)
	}

	if len(stack.Manifests) > 0 {
		fmt.Println("\n  Manifests:")
		for i, manifest := range stack.Manifests {
			fmt.Printf("    %s %s\n", stackMemberStateIcon(status.manifests[i].state), manifest.Name)
			fmt.Printf("      ├─ kind: %s\n", valueOrDashString(manifest.Kind))
			printStackPart(manifest.Namespace, status.manifests[i], manifest.Parents)
		}
	}
	if len(stack.Addons) > 0 {
		fmt.Println("  Addons:")
		for i, addon := range stack.Addons {
			fmt.Printf("    %s %s\n", stackMemberStateIcon(status.addons[i].state), addon.Name)
			fmt.Printf("      ├─ chart: %s:%s\n", addon.ChartName, addon.ChartVersion)
			printStackPart(addon.Namespace, status.addons[i], addon.Parents)
		}
	}
	if len(stack.Applications) > 0 {
		fmt.Println("  Applications:")
		for i, application := range stack.Applications {
			fmt.Printf("    %s %s\n", stackMemberStateIcon(status.applications[i].state), application.Name)
			fmt.Printf("      ├─ application: %s\n", formatApplicationReference(application))
			printStackPart(application.Namespace, status.applications[i], application.Parents)
		}
	}
}

func printStackPart(namespace string, status stackPartStatus, parents []client.Parent) {
	fmt.Printf("      ├─ namespace: %s\n", valueOrDashString(namespace))
	fmt.Printf("      ├─ state: %s\n", valueOrDashString(status.state))
	fmt.Printf("      ├─ job: %s\n", status.job)
	fmt.Printf("      ├─ health: %s\n", status.health)
	names := make([]string, 0, len(parents))
	for _, parent := range parents {
		names = append(names, fmt.Sprintf("%s (%s)", parent.Name, parent.Kind))
	}
	if len(names) == 0 {
		names = append(names, "none")
	}
	fmt.Printf("      └─ parents: %s\n\n", strings.Join(names, ", "))
}

// stackMemberStateIcon renders the leading glyph a stack member gets in the
// detail view, shared by manifests, addons and applications.
func stackMemberStateIcon(state string) string {
	switch strings.ToLower(state) {
	case "updating":
		return "⟳"
	case "failed":
		return "✗"
	}
	return "●"
}

// formatApplicationReference renders the Ankra application a stack member is
// deployed from, with its version when the platform reports one.
func formatApplicationReference(application client.StackApplication) string {
	identifier := application.PlatformApplicationID
	if identifier == "" {
		identifier = "-"
	}
	if application.PlatformApplicationVersion == "" {
		return identifier
	}
	return identifier + ":" + application.PlatformApplicationVersion
}

// formatDeployWave renders a stack's deploy wave for tables and detail
// views ("-" when the stack does not participate in wave ordering).
func formatDeployWave(wave *int) string {
	if wave == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *wave)
}

var clusterStacksDeleteCmd = &cobra.Command{
	Use:   "delete <name>",
	Short: "Delete a stack",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		stackName := args[0]
		yes, _ := cmd.Flags().GetBool("yes")

		cluster, err := resolveActiveCluster(cmd)
		if err != nil {
			return err
		}

		if err := confirmPrompt(
			cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Delete stack %q from cluster %q? This removes every addon and manifest in the stack! [y/N]: ", stackName, cluster.Name),
			yes,
		); err != nil {
			return err
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.DeleteStack(ctx, cluster.ID, stackName)
		if err != nil {
			return fmt.Errorf("deleting stack: %w", err)
		}

		if result.Success {
			fmt.Printf("Stack '%s' deleted successfully!\n", stackName)
			return nil
		}
		return fmt.Errorf("delete request did not report success")
	},
}

var clusterStacksRenameCmd = &cobra.Command{
	Use:   "rename <old_name> <new_name>",
	Short: "Rename a stack",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		oldName := args[0]
		newName := args[1]

		cluster, err := resolveActiveCluster(cmd)
		if err != nil {
			return err
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		result, err := apiClient.RenameStack(ctx, cluster.ID, oldName, newName)
		if err != nil {
			return fmt.Errorf("renaming stack: %w", err)
		}

		if result.Success {
			fmt.Printf("Stack '%s' renamed to '%s' successfully!\n", oldName, newName)
			printGitPushDeferral(cmd.OutOrStdout(), result.GitPushDeferred, result.Message)
			return nil
		}
		return fmt.Errorf("rename request did not report success")
	},
}

var clusterStacksHistoryCmd = &cobra.Command{
	Use:   "history <name>",
	Short: "Show history of changes for a stack",
	Long: `Show the stored versions of each member of a stack, newest first.

Version is the id the platform keeps the version under. Source is how the
write that made it arrived (such as web, cli, api, mcp, chat or gitops_sync)
and, where the platform recorded a reason, the reason: a GitOps sync names the
commit it applied. A version written before the platform recorded this shows
"-", which means not recorded.

Change Type is "metadata" or "configuration" on an addon's versions: the
addon itself changed, or its values did. The platform sends no change type for
a manifest's versions, so those show "-".

-o json|yaml carry each version's delta and its whole provenance record.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		stackName := args[0]

		cluster, err := resolveActiveCluster(cmd)
		if err != nil {
			return err
		}

		history, err := apiClient.GetStackHistory(cluster.ID, stackName)
		if err != nil {
			return fmt.Errorf("getting stack history: %w", err)
		}

		if rendered, err := renderStructured(cmd, history); rendered || err != nil {
			return err
		}

		if len(history.History) == 0 {
			fmt.Printf("No history found for stack '%s'.\n", stackName)
			return nil
		}

		fmt.Printf("History for stack '%s':\n\n", stackName)

		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.SetStyle(table.StyleRounded)
		t.AppendHeader(table.Row{"Resource", "Type", "Change Type", "Version", "Source", "Created At", "Created By"})
		t.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMin: 20},
			{Number: 2, WidthMin: 10},
			{Number: 3, WidthMin: 12},
			{Number: 6, WidthMin: 15},
			{Number: 7, WidthMin: 20},
		})

		for _, item := range history.History {
			for _, entry := range item.VersionHistory {
				changeType := "-"
				if entry.ChangeType != nil {
					changeType = *entry.ChangeType
				}
				createdBy := "-"
				switch {
				case entry.UserName != nil && *entry.UserName != "":
					createdBy = *entry.UserName
				case entry.ExternalUser != nil && *entry.ExternalUser != "":
					createdBy = *entry.ExternalUser
				case entry.UserID != "":
					createdBy = entry.UserID
				}
				t.AppendRow(table.Row{
					item.ResourceName,
					item.ResourceType,
					changeType,
					valueOrDashString(entry.VersionID),
					stackVersionSource(entry.Provenance),
					formatOptionalTimeAgo(entry.CreatedAt),
					createdBy,
				})
			}
		}
		t.Render()
		return nil
	},
}

// shortCommitLength is how much of a commit SHA the history table prints,
// enough to name the commit to git; -o json carries the whole SHA.
const shortCommitLength = 12

// stackVersionSource renders where a stack member's version came from, as the
// platform recorded it: the channel the write arrived on and, where the write
// carries a reason, the reason and what it refers to. A version with no
// provenance record prints "-", and a record that names a reason but no
// channel prints the reason alone.
func stackVersionSource(provenance map[string]any) string {
	channel := getNestedString(provenance, "channel")
	reasonKind := getNestedString(provenance, "reason", "kind")
	reference := getNestedString(provenance, "reason", "reference")
	if reasonKind == "" {
		return valueOrDashString(channel)
	}
	isCommit := reasonKind == "git_commit" && reference != ""
	if isCommit {
		reasonKind = "commit"
		if len(reference) > shortCommitLength {
			reference = reference[:shortCommitLength]
		}
	}
	reason := strings.TrimSpace(reasonKind + " " + reference)
	switch {
	case channel == "":
		return reason
	case isCommit:
		return channel + " " + reason
	default:
		return fmt.Sprintf("%s (%s)", channel, reason)
	}
}

// resolveClusterID resolves a cluster name or ID to a cluster ID.
//
// If the input already looks like a UUID, it is returned as-is so
// callers can pass either form. Otherwise the cluster list is paged
// through until a matching name is found, instead of relying on a
// single page that may silently truncate results.
//
// A name typed exactly as the cluster carries it wins immediately. Only when
// no exact match exists does the case-insensitive fallback decide, and then
// the whole listing is read first: matching with EqualFold and returning the
// first hit picked an arbitrary one of two clusters whose names differ only by
// case, and sent the command - `deprovision` included - to whichever the
// listing happened to order first. Ambiguity is now an error naming both.
func resolveClusterID(nameOrID string) (string, error) {
	// isLikelyClusterID, not a len/dash count: "36 characters with four
	// dashes" also describes plenty of real cluster names, and every one of
	// them was forwarded to the API as an id and answered with an opaque 404
	// instead of being looked up as the name it is.
	if isLikelyClusterID(nameOrID) {
		return nameOrID, nil
	}

	const pageSize = 100
	const maxPages = 50
	var caseInsensitiveMatches []client.ClusterListItem
	listingTruncated := false
	for page := 1; page <= maxPages; page++ {
		response, err := apiClient.ListClusters(page, pageSize)
		if err != nil {
			return "", fmt.Errorf("listing clusters: %w", err)
		}
		for _, cluster := range response.Result {
			if cluster.Name == nameOrID {
				return cluster.ID, nil
			}
			if strings.EqualFold(cluster.Name, nameOrID) {
				caseInsensitiveMatches = append(caseInsensitiveMatches, cluster)
			}
		}
		if response.Pagination.TotalPages <= page || len(response.Result) == 0 {
			break
		}
		if page == maxPages {
			listingTruncated = true
		}
	}

	switch len(caseInsensitiveMatches) {
	case 0:
		if listingTruncated {
			// NOT exitNotFound: a truncated listing is not a verified absence.
			// The cluster may well exist further down, so this must not tell a
			// script "no such cluster" - which for an idempotent teardown reads
			// as "already gone".
			return "", fmt.Errorf("cluster %q was not among the first %d clusters and the listing has more; pass the cluster id instead",
				nameOrID, pageSize*maxPages)
		}
		// exitNotFound keeps the name path and the id path telling scripts the
		// same thing, the rule application_resolve.go already states: an id
		// that does not exist reaches the API and comes back 404, which
		// exitCodeFor maps to exitNotFound, so a name that does not resolve
		// must not exit with the generic failure code instead. This PR makes
		// the two spellings interchangeable on 103 commands, and they would
		// otherwise have disagreed on the one thing scripts branch on - so
		// `ankra cluster hetzner deprovision "$C" || [ $? -eq 3 ]` stayed
		// idempotent with an id and stopped being idempotent with a name.
		return "", withExitCode(exitNotFound, fmt.Errorf("cluster %q not found", nameOrID))
	case 1:
		return caseInsensitiveMatches[0].ID, nil
	default:
		candidates := make([]string, 0, len(caseInsensitiveMatches))
		for _, cluster := range caseInsensitiveMatches {
			candidates = append(candidates, fmt.Sprintf("%s (%s)", cluster.Name, cluster.ID))
		}
		// An ambiguous name is a bad argument, not a missing cluster: the
		// invocation has to change before it can succeed.
		return "", withExitCode(exitUsage, fmt.Errorf("cluster %q is ambiguous - %d clusters differ from it only by case: %s; pass the cluster id instead",
			nameOrID, len(caseInsensitiveMatches), strings.Join(candidates, ", ")))
	}
}

func init() {
	clusterStacksDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")

	registerStructuredOutputFlags(clusterStacksListCmd, clusterStacksGetCmd, clusterStacksHistoryCmd)

	clusterStacksCmd.AddCommand(clusterStacksListCmd, clusterStacksGetCmd)
	clusterStacksCmd.AddCommand(clusterStacksDeleteCmd)
	clusterStacksCmd.AddCommand(clusterStacksRenameCmd)
	clusterStacksCmd.AddCommand(clusterStacksHistoryCmd)

	clusterCmd.AddCommand(clusterStacksCmd)
}
