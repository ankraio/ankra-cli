package cmd

import (
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// stateRestoreNeedsAPerson says why there is no restore command: the platform
// refuses the start to every API token, and a CLI login is one.
const stateRestoreNeedsAPerson = `This command cannot start the restore, and neither can any other API token: Ankra
takes a restore of a running cluster only from a signed-in person.`

func newClusterStateRestorePlanCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "restore-plan <snapshot_id>",
		Short: "Show what restoring a state snapshot onto the running cluster would do",
		Long: `Show what restoring a state snapshot onto the running cluster would do: from when
on every change is lost, how long the cluster's API would be down, which volumes
lose their claim, and what refuses the restore when something does. Nothing
changes.

` + stateRestoreNeedsAPerson + `

A stopped cluster is another matter: its start command takes
--restore-snapshot-id.`,
		Example: `  ankra cluster state-snapshots restore-plan 0b7c4d32-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra cluster state-snapshots restore-plan 0b7c4d32-5f6a-4b8c-9d0e-1f2a3b4c5d6e --cluster prod -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			if !looksLikeUUID(arguments[0]) {
				return withExitCode(exitUsage, fmt.Errorf("%q is not a snapshot id; 'ankra cluster state-snapshots list' shows them", arguments[0]))
			}
			cluster, resolveError := resolveStateSnapshotCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			plan, planError := apiClient.GetStateRestorePlan(ctx, cluster.Kind, cluster.ID, arguments[0])
			if planError != nil {
				return clusterSettingRouteError("reading the restore plan", cluster, planError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, plan)
			}
			printStateRestorePlan(command.OutOrStdout(), plan)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printStateRestorePlan(out io.Writer, plan *client.StateRestorePlan) {
	_, _ = fmt.Fprintln(out, plan.Summary)
	for _, statement := range plan.Statements {
		_, _ = fmt.Fprintf(out, "  - %s\n", statement)
	}
	_, _ = fmt.Fprintf(out, "\nEvery change after %s is lost (%s).\n", plan.DataLossFrom, pluralCount(plan.ChangesLostHours, "hour"))
	_, _ = fmt.Fprintf(out, "Expected downtime of the cluster's API: %s\n", usageDuration(plan.DowntimeEstimateSeconds))
	if len(plan.Servers) > 0 {
		rows := make([]table.Row, 0, len(plan.Servers))
		for _, server := range plan.Servers {
			rows = append(rows, table.Row{server.Node, optionalText(server.Release)})
		}
		renderRoundedTable(out, table.Row{"Server", "Kubernetes"}, rows)
	}
	switch {
	case plan.VolumesOrphaned == nil:
		_, _ = fmt.Fprintf(out, "Which volumes would lose their claim is not known: %s\n", optionalText(plan.VolumesOrphanedUnknownReason))
	case len(*plan.VolumesOrphaned) == 0:
		_, _ = fmt.Fprintln(out, "No volume would lose its claim.")
	default:
		count := len(*plan.VolumesOrphaned)
		if plan.VolumesOrphanedCount != nil {
			count = *plan.VolumesOrphanedCount
		}
		_, _ = fmt.Fprintf(out, "%s would lose the claim:\n", pluralCount(count, "volume"))
		for _, volume := range *plan.VolumesOrphaned {
			_, _ = fmt.Fprintf(out, "  %s (%s)\n", volume.Name, optionalText(volume.Claim))
		}
		if remaining := count - len(*plan.VolumesOrphaned); remaining > 0 {
			_, _ = fmt.Fprintf(out, "  and %d more\n", remaining)
		}
	}
	if !plan.Restorable {
		_, _ = fmt.Fprintln(out, "\nThe restore would be refused now:")
		for _, refusal := range plan.Refusals {
			_, _ = fmt.Fprintf(out, "  - %s\n", refusal.Message)
		}
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", stateRestoreNeedsAPerson)
}

func newClusterStateRestoreStatusCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "restore-status <restore_id>",
		Short: "Show how a state restore of a cluster went",
		Long: `Show a state restore of a cluster: its status and step, the changes it lost, the
copy of the state taken before it, and the nodes it removed or listed. After a
restore that failed once it had stopped the cluster, operations are held for a
while; the output says until when.`,
		Example: `  ankra cluster state-snapshots restore-status 0b7c4d33-5f6a-4b8c-9d0e-1f2a3b4c5d6e --cluster prod`,
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			if !looksLikeUUID(arguments[0]) {
				return withExitCode(exitUsage, fmt.Errorf("%q is not a restore id", arguments[0]))
			}
			cluster, resolveError := resolveStateSnapshotCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			restore, getError := apiClient.GetStateRestore(ctx, cluster.Kind, cluster.ID, arguments[0])
			if getError != nil {
				return clusterSettingRouteError("reading the state restore", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, restore)
			}
			printStateRestore(command.OutOrStdout(), restore)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printStateRestore(out io.Writer, restore *client.StateRestore) {
	_, _ = fmt.Fprintf(out, "Status:           %s (step: %s)\n", restore.Status, restore.Phase)
	_, _ = fmt.Fprintf(out, "Snapshot:         %s\n", restore.SnapshotID)
	_, _ = fmt.Fprintf(out, "Changes lost:     from %s to %s\n", restore.DataLossFrom, optionalText(restore.DataLossTo))
	_, _ = fmt.Fprintf(out, "Copy before it:   %s\n", optionalText(restore.UndoSnapshotID))
	_, _ = fmt.Fprintf(out, "Operation:        %s\n", optionalText(restore.OperationID))
	_, _ = fmt.Fprintf(out, "Started:          %s\n", restore.StartedAt)
	_, _ = fmt.Fprintf(out, "Finished:         %s\n", optionalText(restore.FinishedAt))
	if restore.FailureReason != nil && *restore.FailureReason != "" {
		_, _ = fmt.Fprintf(out, "Why it failed:    %s\n", *restore.FailureReason)
	}
	if restore.BlockedUntil != nil {
		_, _ = fmt.Fprintf(out, "Operations held:  until %s\n", *restore.BlockedUntil)
	}
	for _, node := range restore.NodesRemoved {
		_, _ = fmt.Fprintf(out, "Removed node %s: %s\n", node.Name, node.Reason)
	}
	for _, node := range restore.NodesListed {
		_, _ = fmt.Fprintf(out, "Node %s needs a look: %s\n", node.Name, node.Reason)
	}
}
