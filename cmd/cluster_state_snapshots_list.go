package cmd

// `ankra cluster state-snapshots list [--limit N]` (ankra-hn630j.3.1): the CLI
// surface over GET /api/v1/clusters/{kind}/{cluster_id}/state-snapshots, every
// etcd state snapshot of a cluster Ankra provisions, newest first. It says
// what took each one, the Kubernetes version it holds, when it was captured,
// its size, whether the capture was read back from the vault, where it is
// kept, and whether a start restores it by --restore-snapshot-id.
//
// Trigger, status, verification and vault ownership values are printed as
// the platform sent them when this CLI does not know them, so a value a newer
// platform adds shows up instead of failing the command.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// stateSnapshotListDefaultLimit is the platform's own default, sent
// explicitly so the footer can say how many were asked for.
const stateSnapshotListDefaultLimit = 50

func newClusterStateSnapshotsListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "list [--limit N]",
		Aliases: []string{"ls"},
		Short:   "List the cluster's state snapshots, newest first",
		Long: `List the etcd state snapshots of a cluster Ankra provisions, newest first.

Each row says what took the snapshot (a stop, the power schedule, the routine
backup, a capture before a control-plane upgrade, or the seed of an upgrade
rehearsal), the Kubernetes version it holds (and the one a pre-upgrade capture's
hop upgrades to), when it was captured, its size, and where it is kept.

VERIFIED says whether the capture was read back from the vault before it was
marked captured. Only the captures taken before an upgrade and the rehearsal
seeds are read back today; the others read "not read back".

RESTORABLE says whether a start of the cluster accepts the snapshot as
--restore-snapshot-id; the reasons for the captured ones it does not accept are
listed under the table. A start can still refuse one the cluster's own state
rules out.

A value this CLI does not know (a trigger a newer platform adds, say) is shown
as the platform sent it. -o json prints the platform's answer as it is.`,
		Example: `  ankra cluster state-snapshots list
  ankra cluster state-snapshots list --cluster prod --limit 200
  ankra cluster state-snapshots list -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runClusterStateSnapshotsList(command)
		},
	}
	command.Flags().Int("limit", stateSnapshotListDefaultLimit, fmt.Sprintf("How many snapshots to list (%d-%d)",
		client.StateSnapshotListMinimumLimit, client.StateSnapshotListMaximumLimit))
	registerStructuredOutputFlags(command)
	return command
}

func runClusterStateSnapshotsList(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	limit, _ := command.Flags().GetInt("limit")
	if limit < client.StateSnapshotListMinimumLimit || limit > client.StateSnapshotListMaximumLimit {
		return withExitCode(exitUsage, fmt.Errorf("--limit must be %d to %d, got %d",
			client.StateSnapshotListMinimumLimit, client.StateSnapshotListMaximumLimit, limit))
	}
	cluster, resolveError := resolveStateSnapshotCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	list, listError := apiClient.ListStateSnapshots(ctx, cluster.Kind, cluster.ID, limit)
	if listError != nil {
		return stateSnapshotListError(listError, cluster)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, list)
	}
	writeStateSnapshotList(command.OutOrStdout(), cluster, list)
	return nil
}

// resolveStateSnapshotCluster resolves the cluster and its kind, which names
// the provider segment of the route. `ankra cluster select` stores a cluster
// as its id and name, so a selected cluster is looked up for its kind. A
// cluster Ankra did not provision has no state snapshots, so its kind is a
// usage error here, before any request to the route.
func resolveStateSnapshotCluster(command *cobra.Command) (client.ClusterListItem, error) {
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return client.ClusterListItem{}, resolveError
	}
	if cluster.Kind == "" {
		listed, lookupError := apiClient.GetClusterByID(cluster.ID)
		if lookupError != nil {
			if errors.Is(lookupError, client.ErrClusterNotFound) {
				return client.ClusterListItem{}, withExitCode(exitNotFound,
					fmt.Errorf("looking up cluster '%s' (%s): %w", cluster.Name, cluster.ID, lookupError))
			}
			return client.ClusterListItem{}, fmt.Errorf("looking up cluster '%s' (%s): %w", cluster.Name, cluster.ID, lookupError)
		}
		cluster.Kind = listed.Kind
	}
	// The platform serves the list under each provider Ankra provisions
	// clusters on, the kinds of the `ankra cluster <provider>` groups, whose
	// start restores a snapshot by --restore-snapshot-id.
	if _, isProvider := providerFamilies[cluster.Kind]; !isProvider {
		return client.ClusterListItem{}, unsupportedClusterKindError(
			fmt.Sprintf("cluster '%s'", cluster.Name), cluster.Kind, "state snapshots")
	}
	return cluster, nil
}

// writeStateSnapshotList prints the table, then what the platform said about
// the list as a whole and why the captured snapshots a start does not accept
// are refused.
func writeStateSnapshotList(out io.Writer, cluster client.ClusterListItem, list *client.StateSnapshotList) {
	if len(list.Snapshots) == 0 {
		_, _ = fmt.Fprintf(out, "Cluster '%s' has no state snapshots.\n", cluster.Name)
		return
	}
	_, _ = fmt.Fprintf(out, "State snapshots of cluster '%s', newest first:\n", cluster.Name)
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"ID", "Captured", "Trigger", "Kubernetes", "Status", "Verified", "Size", "Restorable", "Kept in"})
	for _, snapshot := range list.Snapshots {
		writer.AppendRow(table.Row{
			snapshot.ID, stateSnapshotCapturedCell(snapshot), valueOrDashString(snapshot.Trigger),
			stateSnapshotKubernetesCell(snapshot), valueOrDashString(snapshot.Status),
			stateSnapshotVerificationCell(snapshot.Verification), stateSnapshotSizeCell(snapshot.SizeBytes),
			yesNo(snapshot.Restorable), stateSnapshotVaultCell(snapshot.Vault),
		})
	}
	writer.Render()
	var refusals []string
	for _, snapshot := range list.Snapshots {
		if snapshot.Restorable || snapshot.Status != "captured" || snapshot.NotRestorableReason == nil {
			continue
		}
		refusals = append(refusals, fmt.Sprintf("  %s: %s", snapshot.ID, *snapshot.NotRestorableReason))
	}
	if len(refusals) > 0 {
		_, _ = fmt.Fprintf(out, "Captured, but a start does not restore:\n%s\n", strings.Join(refusals, "\n"))
	}
	if list.Truncated {
		_, _ = fmt.Fprintf(out, "Showing the newest %d. The cluster has older snapshots: --limit lists up to %d.\n",
			list.Limit, client.StateSnapshotListMaximumLimit)
	}
	for _, snapshot := range list.Snapshots {
		if snapshot.Restorable {
			_, _ = fmt.Fprintf(out, "Restore one at a start: ankra cluster %s start %s --restore-snapshot-id <id>\n",
				cluster.Kind, cluster.Name)
			break
		}
	}
}

// stateSnapshotCapturedCell is when the capture finished, or what the row
// says instead: a capture still running or one that failed has no capture
// time.
func stateSnapshotCapturedCell(snapshot client.StateSnapshot) string {
	if snapshot.CapturedAt != nil && *snapshot.CapturedAt != "" {
		return formatTimeAgo(*snapshot.CapturedAt)
	}
	return "-"
}

// stateSnapshotKubernetesCell is the version the snapshot holds, followed by
// the version a pre-upgrade capture's hop upgrades to.
func stateSnapshotKubernetesCell(snapshot client.StateSnapshot) string {
	version := "-"
	if snapshot.KubeVersion != nil && *snapshot.KubeVersion != "" {
		version = *snapshot.KubeVersion
	}
	if snapshot.TargetKubeVersion != nil && *snapshot.TargetKubeVersion != "" {
		version += " -> " + *snapshot.TargetKubeVersion
	}
	return version
}

// stateSnapshotVerificationCell puts the known verification values in words
// and passes any other through as it was sent.
func stateSnapshotVerificationCell(verification string) string {
	switch verification {
	case "verified":
		return "yes"
	case "not_read_back":
		return "not read back"
	case "in_progress":
		return "in progress"
	case "":
		return "-"
	default:
		return verification
	}
}

// stateSnapshotSizeCell prints the stored size, and "unknown" for a capture
// that reported none: "0 B" would read as an empty backup.
func stateSnapshotSizeCell(sizeBytes *int64) string {
	if sizeBytes == nil {
		return "unknown"
	}
	return formatByteSize(*sizeBytes)
}

// stateSnapshotVaultCell names the vault when the platform names it, and
// otherwise whose vault it is.
func stateSnapshotVaultCell(vault *client.StateSnapshotVault) string {
	if vault == nil {
		return "-"
	}
	if vault.Name != nil && *vault.Name != "" {
		return *vault.Name
	}
	switch vault.Ownership {
	case "organisation":
		return "this organisation's vault"
	case "another_project":
		return "a vault of another project"
	case "ankra_managed":
		return "Ankra-managed vault"
	case "another_organisation":
		return "another organisation's vault"
	case "deleted":
		return "a deleted vault"
	case "":
		return "-"
	default:
		return vault.Ownership
	}
}

// stateSnapshotListError maps a refusal onto what the user can act on: a 403
// is a missing permission (exit 7), the platform's own "Cluster not found" is
// a cluster outside the selected organisation or project (exit 3), the
// router's own 404 is a platform that predates the list (exit 1), and a 422
// is a limit the platform refused (exit 2).
func stateSnapshotListError(apiError error, cluster client.ClusterListItem) error {
	operation := fmt.Sprintf("listing the state snapshots of cluster '%s'", cluster.Name)
	var denied *client.PermissionDeniedError
	var unexpected *client.UnexpectedResponseError
	hasStatus := errors.As(apiError, &unexpected)
	if errors.As(apiError, &denied) || (hasStatus && unexpected.StatusCode == http.StatusForbidden) {
		return withExitCode(exitForbidden, fmt.Errorf("%s: %w", operation, apiError))
	}
	if hasStatus && unexpected.StatusCode == http.StatusNotFound {
		switch unexpected.Detail {
		case routeAbsentDetail:
			return withExitCode(exitError, fmt.Errorf(
				"%s: this Ankra platform does not list state snapshots yet (the route answered 404). "+
					"'ankra cluster state-snapshots latest' shows the newest restorable one", operation))
		case hostedLogsClusterNotFoundDetail:
			return withExitCode(exitNotFound, fmt.Errorf(
				"cluster '%s' (%s) not found in this organisation or project. Check the selected organisation with "+
					"'ankra org current', or pick the cluster again with 'ankra cluster select'", cluster.Name, cluster.ID))
		default:
			return withExitCode(exitError, fmt.Errorf("%s: %w", operation, apiError))
		}
	}
	if hasStatus && unexpected.StatusCode == http.StatusUnprocessableEntity {
		return withExitCode(exitUsage, fmt.Errorf("%s: the platform refused the request: %w", operation, apiError))
	}
	return fmt.Errorf("%s: %w", operation, apiError)
}
