package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	defaultArgocdScanTimeout = 5 * time.Minute

	ankraNativeDeploymentEngine = "ankra_native"
	argocdDeploymentEngine      = "argo_cd"
)

// argocdScanPollInterval is how often a running scan is read again.
var argocdScanPollInterval = 5 * time.Second

func newClusterArgocdCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "argocd",
		Short: "Move a cluster's add-ons off ArgoCD",
		Long: `Move the add-ons Ankra deploys through ArgoCD to Ankra's own deployment engine.

'scan' looks on the cluster for ArgoCD applications Ankra did not create,
'preflight' shows what a move would do and what stands in its way, and
'decommission' does both and then moves the add-ons. ArgoCD itself stays
installed.`,
		Example: `  ankra cluster argocd preflight --cluster prod
  ankra cluster argocd decommission --cluster prod`,
	}
	command.AddCommand(
		newClusterArgocdPreflightCommand(),
		newClusterArgocdScanCommand(),
		newClusterArgocdDecommissionCommand(),
		newClusterArgocdSetDefaultEngineCommand(),
	)
	return command
}

func newClusterArgocdPreflightCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "preflight",
		Short: "Show what moving off ArgoCD would do and what blocks it",
		Long: `Show the add-ons that still run on ArgoCD, what blocks moving them, and the
warnings to accept. It changes nothing and exits 0 whether or not the move is
blocked.

This read needs a personal token without scopes that is not limited to a
project. -o json prints the platform's answer as it is.`,
		Example: `  ankra cluster argocd preflight
  ankra cluster argocd preflight --cluster prod -o json`,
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
			preflight, readError := readArgocdPreflight(command, cluster)
			if readError != nil {
				return readError
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, preflight)
			}
			printArgocdPreflight(command.OutOrStdout(), cluster, preflight)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterArgocdScanCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "scan",
		Short: "Look for ArgoCD applications Ankra did not create",
		Long: `Start a scan of the cluster for ArgoCD applications Ankra did not create. The
scan only reads; 'ankra cluster argocd preflight' shows its result.

Needs permission to change the cluster (clusters.write).`,
		Example: `  ankra cluster argocd scan --cluster prod`,
		Args:    cobra.NoArgs,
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
			scan, scanError := apiClient.StartArgocdScan(ctx, cluster.ID)
			if scanError == nil && scan.ExecutionID == "" && !scan.Sandbox {
				scanError = errSettingAnswerIncomplete
			}
			if scanError != nil {
				return clusterSettingWriteError("scanning for ArgoCD applications", "ankra cluster argocd preflight", cluster, scanError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, scan)
			}
			if scan.ExecutionID == "" {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "The scan of cluster '%s' is done.\n", cluster.Name)
				return nil
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(),
				"Scanning cluster '%s' (operation %s). Read the result with: ankra cluster argocd preflight --cluster %s\n",
				cluster.Name, scan.ExecutionID, cluster.Name)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterArgocdDecommissionCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "decommission",
		Short: "Move every add-on from ArgoCD to Ankra's deployment engine",
		Long: `Move every add-on Ankra deploys through ArgoCD on the cluster to Ankra's own
deployment engine, and make that engine the default for new add-ons. There is
no command that moves them back. ArgoCD itself stays installed.

It scans the cluster first, waits for the scan, and prints the preflight. When
something blocks the move, or there are warnings you have not accepted with
--allow-warnings, it changes nothing and exits 8. Otherwise it asks before it
starts.

Needs permission to change the cluster (clusters.write), and a personal token
without scopes that is not limited to a project, which the preflight asks for.`,
		Example: `  ankra cluster argocd decommission --cluster prod
  ankra cluster argocd decommission --cluster prod --allow-warnings --yes`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runArgocdDecommission(command)
		},
	}
	command.Flags().Bool("allow-warnings", false, "Go ahead although the preflight has warnings")
	command.Flags().Duration("scan-timeout", defaultArgocdScanTimeout, "How long to wait for the scan")
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterArgocdSetDefaultEngineCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set-default-engine <ankra_native|argo_cd>",
		Short: "Choose the engine new add-ons of a cluster deploy with",
		Long: `Choose the engine new add-ons of the cluster deploy with. Add-ons already on the
cluster keep theirs. The platform refuses ankra_native while add-ons still run
on ArgoCD; 'ankra cluster argocd decommission' moves them and sets the default
itself. It asks before it changes the default, because the platform does not
switch a cluster back to ArgoCD.`,
		Example:   `  ankra cluster argocd set-default-engine ankra_native --cluster prod`,
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{ankraNativeDeploymentEngine, argocdDeploymentEngine},
		RunE: func(command *cobra.Command, arguments []string) error {
			return runSetDefaultDeploymentEngine(command, arguments[0])
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func runSetDefaultDeploymentEngine(command *cobra.Command, engine string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	if engine != ankraNativeDeploymentEngine && engine != argocdDeploymentEngine {
		return withExitCode(exitUsage, fmt.Errorf("unknown engine %q; use %s or %s", engine, ankraNativeDeploymentEngine, argocdDeploymentEngine))
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
		"New add-ons on cluster '%s' will deploy with %s. The platform does not switch a cluster back to ArgoCD.", cluster.Name, engine)); confirmError != nil {
		return confirmError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	stored, setError := apiClient.SetClusterDeploymentEngine(ctx, cluster.ID, engine)
	if setError == nil && stored.DefaultDeploymentEngine == "" {
		setError = errSettingAnswerIncomplete
	}
	if setError != nil {
		return argocdWriteError("changing the default deployment engine", "", cluster, setError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, stored)
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "New add-ons on cluster '%s' deploy with %s.\n", cluster.Name, stored.DefaultDeploymentEngine)
	return nil
}

func runArgocdDecommission(command *cobra.Command) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	allowWarnings, _ := command.Flags().GetBool("allow-warnings")
	scanTimeout, _ := command.Flags().GetDuration("scan-timeout")
	if scanTimeout <= 0 {
		return withExitCode(exitUsage, errors.New("--scan-timeout must be longer than zero"))
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	errOut := command.ErrOrStderr()
	_, _ = fmt.Fprintf(errOut, "Scanning cluster '%s' for ArgoCD applications Ankra did not create...\n", cluster.Name)
	preflight, scanError := scanAndReadArgocdPreflight(command, cluster, scanTimeout)
	if scanError != nil {
		return scanError
	}
	printArgocdPreflight(errOut, cluster, preflight)
	if len(preflight.Blockers) > 0 {
		return withExitCode(exitBlocked, fmt.Errorf(
			"cluster '%s' cannot move off ArgoCD yet: %d %s to settle first; nothing was changed",
			cluster.Name, len(preflight.Blockers), pluralise(len(preflight.Blockers), "blocker", "blockers")))
	}
	if preflight.ForeignApplicationCount == nil {
		return withExitCode(exitBlocked, fmt.Errorf(
			"the platform did not say which ArgoCD applications on cluster '%s' are not Ankra's, so nothing was changed", cluster.Name))
	}
	if len(preflight.Warnings) > 0 && !allowWarnings {
		return withExitCode(exitBlocked, errors.New(
			"the preflight has warnings; read them and pass --allow-warnings to go ahead. Nothing was changed"))
	}
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
		"This moves %d %s on cluster '%s' from ArgoCD to Ankra's deployment engine. There is no command that moves them back.",
		len(preflight.AddonsOnArgocd), pluralise(len(preflight.AddonsOnArgocd), "add-on", "add-ons"), cluster.Name)); confirmError != nil {
		return confirmError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	decommission, decommissionError := apiClient.DecommissionArgocd(ctx, cluster.ID, allowWarnings)
	if decommissionError == nil && decommission.ExecutionID == "" && !decommission.AlreadyDecommissioned {
		decommissionError = errSettingAnswerIncomplete
	}
	if decommissionError != nil {
		return argocdWriteError("moving off ArgoCD", "ankra cluster operations list", cluster, decommissionError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, decommission)
	}
	out := command.OutOrStdout()
	if decommission.AlreadyDecommissioned {
		_, _ = fmt.Fprintf(out, "Cluster '%s' has no add-on on ArgoCD; there was nothing to move.\n", cluster.Name)
		return nil
	}
	_, _ = fmt.Fprintf(out, "Moving %d %s on cluster '%s' (operation %s).\n",
		len(decommission.AddonMigrations), pluralise(len(decommission.AddonMigrations), "add-on", "add-ons"), cluster.Name, decommission.ExecutionID)
	for _, migration := range decommission.AddonMigrations {
		_, _ = fmt.Fprintf(out, "  - %s\n", migration.AddonName)
	}
	_, _ = fmt.Fprintf(out, "Follow it with: ankra cluster operations list %s --watch --cluster %s\n", decommission.ExecutionID, cluster.Name)
	return nil
}

func readArgocdPreflight(command *cobra.Command, cluster client.ClusterListItem) (*client.ArgocdPreflight, error) {
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	preflight, readError := apiClient.GetArgocdPreflight(ctx, cluster.ID)
	if readError != nil {
		return nil, clusterSettingRouteError("reading the ArgoCD preflight", cluster, readError)
	}
	if preflight.AddonsOnArgocd == nil || preflight.Blockers == nil || preflight.Warnings == nil {
		return nil, fmt.Errorf("reading the ArgoCD preflight for cluster '%s': the answer does not say what runs on ArgoCD or what blocks a move", cluster.Name)
	}
	return preflight, nil
}

// scanAndReadArgocdPreflight runs a scan of its own and answers the preflight
// once that scan has settled. While someone else's scan runs the platform
// refuses a second one with 409, so the start is tried again until it is
// taken: an answer about another scan could be older than this command.
func scanAndReadArgocdPreflight(command *cobra.Command, cluster client.ClusterListItem, scanTimeout time.Duration) (*client.ArgocdPreflight, error) {
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	waitContext, cancelWait := context.WithTimeout(parent, scanTimeout)
	defer cancelWait()
	waitForNextRead := func() error {
		select {
		case <-waitContext.Done():
			if parent.Err() != nil {
				return parent.Err()
			}
			return withExitCode(exitWaitTimeout, fmt.Errorf(
				"the scan of cluster '%s' did not finish within %s; nothing was changed. Try again, or raise --scan-timeout", cluster.Name, scanTimeout))
		case <-time.After(argocdScanPollInterval):
			return nil
		}
	}

	scan, startError := startArgocdScanWhenFree(command, cluster, waitForNextRead)
	if startError != nil {
		return nil, startError
	}
	for {
		preflight, readError := readArgocdPreflight(command, cluster)
		if readError != nil {
			return nil, readError
		}
		isSettled, settleError := argocdScanSettled(preflight, scan.ExecutionID)
		if settleError != nil {
			return nil, settleError
		}
		if isSettled {
			return preflight, nil
		}
		if waitError := waitForNextRead(); waitError != nil {
			return nil, waitError
		}
	}
}

func startArgocdScanWhenFree(command *cobra.Command, cluster client.ClusterListItem, waitForNextTry func() error) (*client.ArgocdScan, error) {
	for {
		scan, scanError := startArgocdScan(command, cluster)
		if scanError == nil && scan.ExecutionID == "" && !scan.Sandbox {
			return nil, fmt.Errorf("scanning cluster '%s': the platform did not say which scan it started; no add-on was moved", cluster.Name)
		}
		if scanError == nil {
			return scan, nil
		}
		var unexpected *client.UnexpectedResponseError
		if !errors.As(scanError, &unexpected) || unexpected.StatusCode != http.StatusConflict {
			return nil, clusterSettingRouteError("scanning for ArgoCD applications", cluster, scanError)
		}
		if waitError := waitForNextTry(); waitError != nil {
			if exitCodeFor(waitError) != exitWaitTimeout {
				return nil, waitError
			}
			return nil, withExitCode(exitWaitTimeout, fmt.Errorf(
				"the platform took no scan of cluster '%s' before --scan-timeout ran out; nothing was changed. Its last answer: %w", cluster.Name, scanError))
		}
	}
}

func startArgocdScan(command *cobra.Command, cluster client.ClusterListItem) (*client.ArgocdScan, error) {
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	return apiClient.StartArgocdScan(ctx, cluster.ID)
}

// argocdScanSettled reports whether the preflight carries the result of the
// scan with this execution id. An empty id is a sandbox cluster, whose scan is
// recorded in the start request itself and shows as a count.
func argocdScanSettled(preflight *client.ArgocdPreflight, scanExecutionID string) (bool, error) {
	if scanExecutionID == "" {
		return preflight.ForeignApplicationCount != nil, nil
	}
	execution := preflight.LastScanExecution
	if execution == nil || execution.ExecutionID != scanExecutionID || !isTerminalExecutionStatus(execution.Status) {
		return false, nil
	}
	if execution.Status == "success" {
		return true, nil
	}
	reason := ""
	if execution.ErrorExcerpt != nil && *execution.ErrorExcerpt != "" {
		reason = ": " + *execution.ErrorExcerpt
	}
	return false, fmt.Errorf("the scan ended as %s, so what a move would touch is not known; nothing was changed%s", execution.Status, reason)
}

// argocdWriteError keeps the platform's own reasons for a refused move and
// exits with the preflight-blocked code, like the local check does.
func argocdWriteError(operation string, check string, cluster client.ClusterListItem, writeError error) error {
	var refused *client.ArgocdRefusedError
	if errors.As(writeError, &refused) {
		return withExitCode(exitBlocked, fmt.Errorf("%s for cluster '%s' was refused, nothing was changed: %w", operation, cluster.Name, refused))
	}
	return clusterSettingWriteError(operation, check, cluster, writeError)
}

func printArgocdPreflight(out io.Writer, cluster client.ClusterListItem, preflight *client.ArgocdPreflight) {
	if len(preflight.AddonsOnArgocd) == 0 {
		_, _ = fmt.Fprintf(out, "No add-on on cluster '%s' runs on ArgoCD.\n", cluster.Name)
	} else {
		_, _ = fmt.Fprintf(out, "Add-ons on ArgoCD on cluster '%s':\n", cluster.Name)
		rows := make([]table.Row, 0, len(preflight.AddonsOnArgocd))
		for _, addon := range preflight.AddonsOnArgocd {
			rows = append(rows, table.Row{addon.AddonName, optionalText(addon.Namespace), optionalText(addon.ChartVersion), yesOrNo(addon.IsMigratable)})
		}
		renderRoundedTable(out, table.Row{"Add-on", "Namespace", "Chart version", "Can move"}, rows)
	}
	isScanCutOff := slices.ContainsFunc(preflight.Blockers, func(blocker client.ArgocdPreflightBlocker) bool { return blocker.Kind == "scan_truncated" })
	if preflight.ForeignApplicationCount == nil && preflight.LastScanExecution != nil {
		_, _ = fmt.Fprintf(out, "ArgoCD applications Ankra did not create: not known; the last scan is %s\n", preflight.LastScanExecution.Status)
	} else if preflight.ForeignApplicationCount == nil {
		_, _ = fmt.Fprintln(out, "ArgoCD applications Ankra did not create: not scanned yet (run 'ankra cluster argocd scan')")
	} else if isScanCutOff {
		_, _ = fmt.Fprintf(out, "ArgoCD applications Ankra did not create: at least %d; the scan was cut off\n", *preflight.ForeignApplicationCount)
	} else {
		_, _ = fmt.Fprintf(out, "ArgoCD applications Ankra did not create: %d\n", *preflight.ForeignApplicationCount)
	}
	for _, blocker := range preflight.Blockers {
		_, _ = fmt.Fprintf(out, "Blocker: %s\n", blocker.Message)
	}
	for _, warning := range preflight.Warnings {
		_, _ = fmt.Fprintf(out, "Warning: %s\n", warning)
	}
}

func init() {
	clusterCmd.AddCommand(newClusterArgocdCommand())
}
