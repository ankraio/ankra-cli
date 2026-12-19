package cmd

// `ankra security addon-fixes` (ankra-nath36.7.2): the organisation's
// setting "Security fixes for add-ons" - who upgrades an add-on to the
// release that clears its vulnerabilities, per column - a cluster's
// stricter-only override, the holds that keep a chart from being upgraded
// automatically, and the trial records of what the automatic lane would
// have done. The twin of /api/v1/org/security/addon-autofix-policy and
// /addon-autofix-shadow, and of the portal's Security settings.

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// addonFixLevelsHelp says what each level means; every command of the family
// quotes it so the help cannot drift.
const addonFixLevelsHelp = `  you_run_it     Ankra tells you about the fix; you upgrade.
  together       Ankra prepares the upgrade and asks you to approve it.
  ankra_runs_it  Ankra upgrades the add-on on its own, inside the limits
                 (maintenance window, severity floor, rehearsal on a
                 non-production cluster first, a daily cap per cluster).

The production column also covers every cluster not confirmed as
non-production.`

// addonFixPermissionHelp is the shared sentence on who may change what.
const addonFixPermissionHelp = `Reading needs security.read; changing needs security.manage. Raising a column
to ankra_runs_it, loosening a limit while Ankra runs it, and removing a hold
or an override that leaves Ankra running it also need an organisation owner
or admin, through a token that carries organisation manage. Every change is
recorded in the organisation audit log.`

var addonFixLevels = []string{client.AddonFixLevelYouRunIt, client.AddonFixLevelTogether, client.AddonFixLevelAnkraRunsIt}

// parseAddonFixLevel checks a level before anything is sent.
func parseAddonFixLevel(label string, argument string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(argument))
	for _, level := range addonFixLevels {
		if value == level {
			return value, nil
		}
	}
	return "", withExitCode(exitUsage, fmt.Errorf("%s %q is not a level: use %s", label, argument,
		strings.Join(addonFixLevels, ", ")))
}

// addonFixRouteError names the operation on a refusal. The router's own 404
// is a platform that predates the setting, which exits 1; a refusal for want
// of a reason says which flag carries it; every other answer keeps the exit
// code its status maps to (403 exits 7).
func addonFixRouteError(operation string, apiError error) error {
	if isRouteAbsent(apiError) {
		return withExitCode(exitError, fmt.Errorf(
			"%s: this Ankra platform does not serve Security fixes for add-ons yet (it answered 404)", operation))
	}
	var refusal *client.UnexpectedResponseError
	if errors.As(apiError, &refusal) && refusal.ErrorCode == client.AddonAutofixReasonRequiredErrorCode {
		return withExitCode(exitUsage, fmt.Errorf("%s: %w; say why with --reason", operation, apiError))
	}
	return fmt.Errorf("%s: %w", operation, apiError)
}

// addonFixLevelSentence is one line on what a level means for a column.
func addonFixLevelSentence(level string) string {
	switch level {
	case client.AddonFixLevelYouRunIt:
		return "you upgrade; Ankra tells you about the fix"
	case client.AddonFixLevelTogether:
		return "Ankra prepares the upgrade and asks you to approve it"
	case client.AddonFixLevelAnkraRunsIt:
		return "Ankra upgrades add-ons on its own, inside the limits"
	default:
		return "a level this version of the CLI does not know"
	}
}

var securityAddonFixesCmd = &cobra.Command{
	Use:   "addon-fixes",
	Short: "Security fixes for add-ons: who upgrades an add-on to the release that clears its vulnerabilities",
	Long: `The organisation's setting "Security fixes for add-ons" decides who upgrades an
installed add-on to the release that clears its vulnerabilities, for each
column of clusters:

` + addonFixLevelsHelp + `

A cluster can only be stricter than its column ('cluster set'), and a hold
keeps one chart from being upgraded automatically ('holds add'). 'trial'
shows what the automatic lane would have done while it runs as a trial.

` + addonFixPermissionHelp,
}

var securityAddonFixesGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show the setting: each column's level and the limits",
	Long: `Show each column's level, what it gives a cluster with no override and no
hold, and the limits: the maintenance window, the severity floor, the
rehearsal hours on a non-production cluster before production, and the daily
cap per cluster.

Needs security.read. -o json prints the platform's answer as it is.`,
	Example: `  ankra security addon-fixes get
  ankra security addon-fixes get -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		setting, readError := apiClient.GetAddonFixSetting()
		if readError != nil {
			return addonFixRouteError("reading the add-on fix setting", readError)
		}
		if rendered, renderError := renderStructured(cmd, setting); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixSetting(cmd.OutOrStdout(), setting)
		return nil
	},
}

var securityAddonFixesSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Change the setting; name only what changes (needs security.manage)",
	Long: `Change the setting. Only the flags you give change; the rest stay as they are.

` + addonFixLevelsHelp + `

Raising a column to ankra_runs_it lets Ankra upgrade add-ons on its own on
every cluster that column covers, so it needs --reason (kept in the audit
log) and asks first (--yes answers for you).

` + addonFixPermissionHelp,
	Example: `  ankra security addon-fixes set --non-production-level ankra_runs_it --reason "Staging may patch itself"
  ankra security addon-fixes set --window-days sat,sun --window-start-hour 2 --window-hours 4
  ankra security addon-fixes set --clear-window --max-upgrades-per-day 1`,
	Args: cobra.NoArgs,
	RunE: runSecurityAddonFixesSet,
}

func runSecurityAddonFixesSet(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	flags := cmd.Flags()
	levelFlags := map[string]string{"production-level": "", "non-production-level": ""}
	for name := range levelFlags {
		if flags.Changed(name) {
			raw, _ := flags.GetString(name)
			level, parseError := parseAddonFixLevel("--"+name, raw)
			if parseError != nil {
				return parseError
			}
			levelFlags[name] = level
		}
	}
	windowFlags := []string{"window-days", "window-start-hour", "window-hours"}
	windowGiven := 0
	for _, name := range windowFlags {
		if flags.Changed(name) {
			windowGiven++
		}
	}
	clearWindow, _ := flags.GetBool("clear-window")
	switch {
	case windowGiven > 0 && windowGiven < len(windowFlags):
		return withExitCode(exitUsage, errors.New("a maintenance window needs --window-days, --window-start-hour and --window-hours together"))
	case windowGiven > 0 && clearWindow:
		return withExitCode(exitUsage, errors.New("--clear-window cannot be given with a new window"))
	}
	changes := windowGiven + len(levelFlagsChanged(levelFlags))
	for _, name := range []string{"severity-floor", "rehearsal-hours", "max-upgrades-per-day", "clear-window"} {
		if flags.Changed(name) {
			changes++
		}
	}
	if changes == 0 {
		return withExitCode(exitUsage, errors.New("nothing to change: name at least one flag (see --help)"))
	}

	current, readError := apiClient.GetAddonFixSetting()
	if readError != nil {
		return addonFixRouteError("reading the add-on fix setting", readError)
	}
	policy := current.AddonFixPolicy
	if level := levelFlags["production-level"]; level != "" {
		policy.ProductionLevel = level
	}
	if level := levelFlags["non-production-level"]; level != "" {
		policy.NonProductionLevel = level
	}
	if flags.Changed("severity-floor") {
		policy.SeverityFloor, _ = flags.GetString("severity-floor")
	}
	if flags.Changed("rehearsal-hours") {
		policy.ProductionRehearsalHours, _ = flags.GetInt("rehearsal-hours")
	}
	if flags.Changed("max-upgrades-per-day") {
		policy.MaxUpgradesPerClusterPerDay, _ = flags.GetInt("max-upgrades-per-day")
	}
	if clearWindow {
		policy.MaintenanceWindow = nil
	}
	if windowGiven > 0 {
		days, _ := flags.GetStringSlice("window-days")
		startHour, _ := flags.GetInt("window-start-hour")
		duration, _ := flags.GetInt("window-hours")
		policy.MaintenanceWindow = &client.AddonFixMaintenanceWindow{Days: days, StartHourUTC: startHour, DurationHours: duration}
	}

	reason, _ := flags.GetString("reason")
	if raised := addonFixRaisedColumns(current.AddonFixPolicy, policy); len(raised) > 0 {
		if strings.TrimSpace(reason) == "" {
			return withExitCode(exitUsage, fmt.Errorf(
				"raising %s to ankra_runs_it needs --reason: say in one line why; it is kept in the audit log",
				strings.Join(raised, " and ")))
		}
		yes, _ := flags.GetBool("yes")
		if !yes && !promptIsInteractive(cmd.InOrStdin()) {
			return withExitCode(exitUsage, fmt.Errorf(
				"raising %s to ankra_runs_it lets Ankra upgrade add-ons on its own and needs confirmation, but there "+
					"is no terminal to ask on; re-run with --yes to confirm", strings.Join(raised, " and ")))
		}
		errOut := cmd.ErrOrStderr()
		if !yes {
			_, _ = fmt.Fprintf(errOut, "After this, Ankra upgrades add-ons on its own (ankra_runs_it) on %s, inside the limits, "+
				"without asking first. This needs an organisation owner or admin.\n", strings.Join(raised, " and "))
		}
		if promptError := confirmPrompt(cmd.InOrStdin(), errOut, "Let Ankra upgrade add-ons on its own? [y/N]: ", yes); promptError != nil {
			if errors.Is(promptError, errCancelled) {
				return promptError
			}
			return fmt.Errorf("reading the confirmation: %w", promptError)
		}
	}

	saved, updateError := apiClient.UpdateAddonFixSetting(policy, reason)
	if updateError != nil {
		return addonFixRouteError("changing the add-on fix setting", updateError)
	}
	if rendered, renderError := renderStructured(cmd, saved); rendered || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, "Security fixes for add-ons changed.")
	renderAddonFixSetting(out, saved)
	return nil
}

// levelFlagsChanged lists the level flags given.
func levelFlagsChanged(levelFlags map[string]string) []string {
	changed := []string{}
	for name, level := range levelFlags {
		if level != "" {
			changed = append(changed, name)
		}
	}
	return changed
}

// addonFixRaisedColumns names the columns the change raises to ankra_runs_it.
func addonFixRaisedColumns(before client.AddonFixPolicy, after client.AddonFixPolicy) []string {
	raised := []string{}
	if after.ProductionLevel == client.AddonFixLevelAnkraRunsIt && before.ProductionLevel != client.AddonFixLevelAnkraRunsIt {
		raised = append(raised, "production clusters (and every cluster not confirmed as non-production)")
	}
	if after.NonProductionLevel == client.AddonFixLevelAnkraRunsIt && before.NonProductionLevel != client.AddonFixLevelAnkraRunsIt {
		raised = append(raised, "non-production clusters")
	}
	return raised
}

func renderAddonFixSetting(out io.Writer, setting *client.AddonFixSetting) {
	_, _ = fmt.Fprintf(out, "Production clusters:     %s - %s\n", setting.ProductionLevel,
		addonFixLevelSentence(setting.ProductionLevel))
	_, _ = fmt.Fprintf(out, "Non-production clusters: %s - %s\n", setting.NonProductionLevel,
		addonFixLevelSentence(setting.NonProductionLevel))
	_, _ = fmt.Fprintln(out, "  A cluster not confirmed as non-production reads the production column.")
	window := "any hour"
	if setting.MaintenanceWindow != nil {
		window = fmt.Sprintf("%s from %02d:00 UTC for %d %s", strings.Join(setting.MaintenanceWindow.Days, ", "),
			setting.MaintenanceWindow.StartHourUTC, setting.MaintenanceWindow.DurationHours,
			pluralise(setting.MaintenanceWindow.DurationHours, "hour", "hours"))
	}
	_, _ = fmt.Fprintf(out, "Maintenance window:      %s\n", window)
	_, _ = fmt.Fprintf(out, "Severity floor:          %s\n", setting.SeverityFloor)
	_, _ = fmt.Fprintf(out, "Rehearsal on production: %d hours after a non-production cluster ran the same upgrade\n",
		setting.ProductionRehearsalHours)
	_, _ = fmt.Fprintf(out, "Daily cap:               %d %s per cluster\n", setting.MaxUpgradesPerClusterPerDay,
		pluralise(setting.MaxUpgradesPerClusterPerDay, "automatic upgrade", "automatic upgrades"))
	switch {
	case setting.IsDefault:
		_, _ = fmt.Fprintln(out, "These are the platform's defaults: nobody in the organisation has changed them.")
	case setting.UpdatedAt != nil && *setting.UpdatedAt != "":
		by := ""
		if setting.UpdatedBy != nil && *setting.UpdatedBy != "" {
			by = " by " + *setting.UpdatedBy
		}
		_, _ = fmt.Fprintf(out, "Last changed %s%s.\n", formatTimeAgo(*setting.UpdatedAt), by)
	}
}

var securityAddonFixesClusterCmd = &cobra.Command{
	Use:   "cluster",
	Short: "One cluster's side of the setting: its override and what its add-ons get",
	Long: `A cluster can only be stricter than its column: a level that asks for more is
stored and clamped to what the column gives.

` + addonFixLevelsHelp + `

` + addonFixPermissionHelp,
}

var securityAddonFixesClusterGetCmd = &cobra.Command{
	Use:     "get",
	Short:   "Show a cluster's override, the level its add-ons get and the holds that cover it",
	Example: `  ankra security addon-fixes cluster get --cluster prod`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, resolveError := addonFixClusterFlag(cmd)
		if resolveError != nil {
			return resolveError
		}
		cluster, readError := apiClient.GetAddonFixCluster(clusterID)
		if readError != nil {
			return addonFixRouteError("reading the cluster's add-on fix setting", readError)
		}
		if rendered, renderError := renderStructured(cmd, cluster); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixCluster(cmd.OutOrStdout(), cluster)
		return nil
	},
}

var securityAddonFixesClusterSetCmd = &cobra.Command{
	Use:   "set <you_run_it|together|ankra_runs_it>",
	Short: "Set a cluster's level (needs security.manage)",
	Long: `Set one cluster's level. A level that leaves the cluster at ankra_runs_it where
it was not (replacing a stricter override) needs an organisation owner or
admin and --reason, and Ankra then upgrades that cluster's add-ons on its own.

` + addonFixPermissionHelp,
	Example:   `  ankra security addon-fixes cluster set together --cluster prod`,
	ValidArgs: addonFixLevels,
	Args:      cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		level, parseError := parseAddonFixLevel("level", args[0])
		if parseError != nil {
			return parseError
		}
		clusterID, resolveError := addonFixClusterFlag(cmd)
		if resolveError != nil {
			return resolveError
		}
		reason, _ := cmd.Flags().GetString("reason")
		cluster, setError := apiClient.SetAddonFixClusterOverride(clusterID,
			client.AddonFixOverrideUpdate{Level: level, Reason: strings.TrimSpace(reason)})
		if setError != nil {
			return addonFixRouteError("setting the cluster's add-on fix level", setError)
		}
		if rendered, renderError := renderStructured(cmd, cluster); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixCluster(cmd.OutOrStdout(), cluster)
		return nil
	},
}

var securityAddonFixesClusterClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Remove a cluster's override, so it follows its column again (needs --reason)",
	Long: `Remove one cluster's override, so the cluster follows its column again. The
reason is required and kept in the audit log. While the cluster then
resolves to ankra_runs_it, only an organisation owner or admin may remove it.

` + addonFixPermissionHelp,
	Example: `  ankra security addon-fixes cluster clear --cluster prod --reason "Back to the column"`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		reason, reasonError := requiredAddonFixReason(cmd)
		if reasonError != nil {
			return reasonError
		}
		clusterID, resolveError := addonFixClusterFlag(cmd)
		if resolveError != nil {
			return resolveError
		}
		cluster, removeError := apiClient.RemoveAddonFixClusterOverride(clusterID, reason)
		if removeError != nil {
			return addonFixRouteError("removing the cluster's add-on fix override", removeError)
		}
		if rendered, renderError := renderStructured(cmd, cluster); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixCluster(cmd.OutOrStdout(), cluster)
		return nil
	},
}

// addonFixClusterFlag resolves --cluster (a name or an id), required.
func addonFixClusterFlag(cmd *cobra.Command) (string, error) {
	nameOrID, _ := cmd.Flags().GetString("cluster")
	if strings.TrimSpace(nameOrID) == "" {
		return "", withExitCode(exitUsage, errors.New("--cluster is required (a name or an id)"))
	}
	return resolveSecurityClusterID(cmd, strings.TrimSpace(nameOrID))
}

// requiredAddonFixReason reads --reason, which every removal needs.
func requiredAddonFixReason(cmd *cobra.Command) (string, error) {
	reason, _ := cmd.Flags().GetString("reason")
	if strings.TrimSpace(reason) == "" {
		return "", withExitCode(exitUsage, errors.New("--reason is required: say in one line why it is removed; it is kept in the audit log"))
	}
	return strings.TrimSpace(reason), nil
}

func renderAddonFixCluster(out io.Writer, cluster *client.AddonFixCluster) {
	override := "none: the cluster follows its column"
	if cluster.Override != nil {
		override = cluster.Override.Level
	}
	_, _ = fmt.Fprintf(out, "Cluster:   %s\n", cluster.ClusterID)
	_, _ = fmt.Fprintf(out, "Override:  %s\n", override)
	_, _ = fmt.Fprintf(out, "Its add-ons get: %s - %s (column %s, which gives %s)\n", cluster.Effective.Level,
		addonFixLevelSentence(cluster.Effective.Level), cluster.Effective.Class, cluster.Effective.ClassLevel)
	if cluster.Effective.IsOverrideClamped {
		_, _ = fmt.Fprintln(out, "The override asks for more than the column gives, so the column's level applies.")
	}
	renderAddonFixHolds(out, cluster.Holds)
}

var securityAddonFixesHoldsCmd = &cobra.Command{
	Use:   "holds",
	Short: "Charts kept from being upgraded automatically",
	Long: `A hold keeps one chart from being upgraded automatically, across the
organisation or on one cluster.

` + addonFixPermissionHelp,
}

var securityAddonFixesHoldsListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List the holds, all of them or the ones covering one cluster",
	Example: `  ankra security addon-fixes holds list --cluster prod`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID := ""
		if cmd.Flags().Changed("cluster") {
			resolved, resolveError := addonFixClusterFlag(cmd)
			if resolveError != nil {
				return resolveError
			}
			clusterID = resolved
		}
		holds, readError := apiClient.ListAddonFixHolds(clusterID)
		if readError != nil {
			return addonFixRouteError("listing the add-on holds", readError)
		}
		if rendered, renderError := renderStructured(cmd, holds); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixHolds(cmd.OutOrStdout(), holds.Holds)
		return nil
	},
}

var securityAddonFixesHoldsAddCmd = &cobra.Command{
	Use:     "add <chart>",
	Short:   "Hold a chart from automatic upgrades (needs security.manage)",
	Example: `  ankra security addon-fixes holds add cert-manager --reason "We pin it ourselves"`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		create := client.AddonFixHoldCreate{ChartName: strings.TrimSpace(args[0])}
		if create.ChartName == "" {
			return withExitCode(exitUsage, errors.New("the chart name is empty"))
		}
		if cmd.Flags().Changed("cluster") {
			clusterID, resolveError := addonFixClusterFlag(cmd)
			if resolveError != nil {
				return resolveError
			}
			create.ClusterID = clusterID
		}
		reason, _ := cmd.Flags().GetString("reason")
		create.Reason = strings.TrimSpace(reason)
		hold, holdError := apiClient.CreateAddonFixHold(create)
		if holdError != nil {
			return addonFixRouteError("holding the chart", holdError)
		}
		if rendered, renderError := renderStructured(cmd, hold); rendered || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Chart %s is held from automatic upgrades %s (hold %s).\n", hold.ChartName,
			addonFixHoldScope(*hold), hold.ID)
		return nil
	},
}

var securityAddonFixesHoldsRemoveCmd = &cobra.Command{
	Use:   "remove <hold-id>",
	Short: "Remove a hold (needs --reason)",
	Long: `Remove a hold, so the chart can be upgraded automatically again. The reason is
required and kept in the audit log. While the chart would then be upgraded
by Ankra on its own, only an organisation owner or admin may remove it.`,
	Example: `  ankra security addon-fixes holds remove <hold-id> --reason "Let it be patched"`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		reason, reasonError := requiredAddonFixReason(cmd)
		if reasonError != nil {
			return reasonError
		}
		hold, removeError := apiClient.RemoveAddonFixHold(strings.TrimSpace(args[0]), reason)
		if removeError != nil {
			return addonFixRouteError("removing the hold", removeError)
		}
		if rendered, renderError := renderStructured(cmd, hold); rendered || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "The hold on chart %s %s is removed.\n", hold.ChartName, addonFixHoldScope(*hold))
		return nil
	},
}

// addonFixHoldScope says where a hold applies.
func addonFixHoldScope(hold client.AddonFixHold) string {
	if hold.ClusterID == nil || *hold.ClusterID == "" {
		return "across the organisation"
	}
	return "on cluster " + *hold.ClusterID
}

func renderAddonFixHolds(out io.Writer, holds []client.AddonFixHold) {
	if len(holds) == 0 {
		_, _ = fmt.Fprintln(out, "No chart is held.")
		return
	}
	_, _ = fmt.Fprintf(out, "%d %s:\n", len(holds), pluralise(len(holds), "hold", "holds"))
	writer := newSecurityTable(out)
	writer.AppendHeader(table.Row{"Chart", "Where", "Reason", "Set", "Hold ID"})
	for _, hold := range holds {
		reason := "-"
		if hold.Reason != nil && *hold.Reason != "" {
			reason = *hold.Reason
		}
		writer.AppendRow(table.Row{hold.ChartName, addonFixHoldScope(hold), reason, formatTimeAgo(hold.CreatedAt), hold.ID})
	}
	writer.Render()
}

var securityAddonFixesTrialCmd = &cobra.Command{
	Use:   "trial",
	Short: "What the automatic lane would have done while it runs as a trial (nothing is changed)",
	Long: `While the automatic lane runs as a trial it changes nothing: it records, per day,
the upgrades it would have started and the ones it would have left, with the
rule that held each. --day is the last day (YYYY-MM-DD, UTC; today by
default) and --days how many days up to it (1 to 31).

A cluster the lane does not judge (its column is not ankra_runs_it) shows no
records; that does not mean nothing waits there.

Needs security.read. -o json prints the platform's answer as it is.`,
	Example: `  ankra security addon-fixes trial --days 7
  ankra security addon-fixes trial --cluster staging -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		options := client.AddonFixTrialOptions{}
		options.Day, _ = cmd.Flags().GetString("day")
		options.Days, _ = cmd.Flags().GetInt("days")
		if cmd.Flags().Changed("days") && (options.Days < 1 || options.Days > 31) {
			return withExitCode(exitUsage, errors.New("--days must be between 1 and 31"))
		}
		if cmd.Flags().Changed("cluster") {
			clusterID, resolveError := addonFixClusterFlag(cmd)
			if resolveError != nil {
				return resolveError
			}
			options.ClusterID = clusterID
		}
		trial, readError := apiClient.GetAddonFixTrial(options)
		if readError != nil {
			return addonFixRouteError("reading the add-on fix trial", readError)
		}
		if rendered, renderError := renderStructured(cmd, trial); rendered || renderError != nil {
			return renderError
		}
		renderAddonFixTrial(cmd.OutOrStdout(), trial)
		return nil
	},
}

func renderAddonFixTrial(out io.Writer, trial *client.AddonFixTrial) {
	_, _ = fmt.Fprintf(out, "What Ankra would have done, %s to %s (a trial: nothing was changed).\n", trial.FromDay, trial.ToDay)
	if trial.RecordingSince == nil {
		_, _ = fmt.Fprintln(out, "The trial has recorded nothing here yet.")
	}
	if trial.LastJudgedAt != nil && *trial.LastJudgedAt != "" {
		_, _ = fmt.Fprintf(out, "Last judged %s.\n", formatTimeAgo(*trial.LastJudgedAt))
	}
	if len(trial.TrialClusterIDs) == 0 {
		_, _ = fmt.Fprintln(out, "Ankra judges none of the clusters this covers: no column they read is ankra_runs_it.")
	}
	for _, list := range []struct {
		title    string
		records  []client.AddonFixTrialRecord
		isCapped bool
	}{
		{"Would have upgraded", trial.WouldUpgrade, trial.WouldUpgradeIsCapped},
		{"Would have waited", trial.WouldWait, trial.WouldWaitIsCapped},
	} {
		_, _ = fmt.Fprintf(out, "\n%s: %d\n", list.title, len(list.records))
		if len(list.records) == 0 {
			continue
		}
		writer := newSecurityTable(out)
		writer.AppendHeader(table.Row{"Day", "Cluster", "Add-on", "To", "Why"})
		for _, record := range list.records {
			writer.AppendRow(table.Row{record.Day, record.ClusterName, record.AddonName, record.ToChartVersion, record.Reason})
		}
		writer.Render()
		if list.isCapped {
			_, _ = fmt.Fprintln(out, "The list is cut at the platform's cap; narrow it with --days or --cluster.")
		}
	}
}

func init() {
	securityCmd.AddCommand(securityAddonFixesCmd)
	securityAddonFixesCmd.AddCommand(securityAddonFixesGetCmd, securityAddonFixesSetCmd, securityAddonFixesClusterCmd,
		securityAddonFixesHoldsCmd, securityAddonFixesTrialCmd)
	securityAddonFixesClusterCmd.AddCommand(securityAddonFixesClusterGetCmd, securityAddonFixesClusterSetCmd,
		securityAddonFixesClusterClearCmd)
	securityAddonFixesHoldsCmd.AddCommand(securityAddonFixesHoldsListCmd, securityAddonFixesHoldsAddCmd,
		securityAddonFixesHoldsRemoveCmd)

	setFlags := securityAddonFixesSetCmd.Flags()
	setFlags.String("production-level", "", "Production clusters, and every cluster not confirmed as non-production: "+strings.Join(addonFixLevels, ", "))
	setFlags.String("non-production-level", "", "Clusters confirmed as non-production: "+strings.Join(addonFixLevels, ", "))
	setFlags.String("severity-floor", "", "The least severe issue a release must clear for Ankra to upgrade on its own (high)")
	setFlags.Int("rehearsal-hours", 0, "Hours an upgrade must have run on a non-production cluster before production")
	setFlags.Int("max-upgrades-per-day", 0, "Most automatic upgrades per cluster per day")
	setFlags.StringSlice("window-days", nil, "Maintenance window weekdays (sun,mon,tue,wed,thu,fri,sat)")
	setFlags.Int("window-start-hour", 0, "Maintenance window start hour, UTC (0-23)")
	setFlags.Int("window-hours", 0, "Maintenance window length in hours")
	setFlags.Bool("clear-window", false, "Remove the maintenance window: any hour")
	setFlags.BoolP("yes", "y", false, "Skip the confirmation prompt when raising a column to ankra_runs_it")
	setFlags.String("reason", "", "Why, in one line, kept in the audit log; required when a column is raised to ankra_runs_it")

	for _, command := range []*cobra.Command{securityAddonFixesClusterGetCmd, securityAddonFixesClusterSetCmd,
		securityAddonFixesClusterClearCmd} {
		command.Flags().String("cluster", "", "The cluster (name or id); required")
	}
	for _, command := range []*cobra.Command{securityAddonFixesHoldsListCmd, securityAddonFixesHoldsAddCmd,
		securityAddonFixesTrialCmd} {
		command.Flags().String("cluster", "", "One cluster (name or id)")
	}
	securityAddonFixesClusterSetCmd.Flags().String("reason", "", "One line, kept in the audit log; needed when the level leaves the cluster at ankra_runs_it")
	securityAddonFixesClusterClearCmd.Flags().String("reason", "", "Why the override is removed: one line, kept in the audit log (required)")
	securityAddonFixesHoldsAddCmd.Flags().String("reason", "", "Why the chart is held: one line, kept with the hold")
	securityAddonFixesHoldsRemoveCmd.Flags().String("reason", "", "Why the hold is removed: one line, kept in the audit log (required)")
	securityAddonFixesTrialCmd.Flags().String("day", "", "The last day, YYYY-MM-DD (UTC); today by default")
	securityAddonFixesTrialCmd.Flags().Int("days", 0, "How many days up to --day, 1 to 31; 1 by default")

	registerStructuredOutputFlags(securityAddonFixesGetCmd, securityAddonFixesSetCmd, securityAddonFixesClusterGetCmd,
		securityAddonFixesClusterSetCmd, securityAddonFixesClusterClearCmd, securityAddonFixesHoldsListCmd,
		securityAddonFixesHoldsAddCmd, securityAddonFixesHoldsRemoveCmd, securityAddonFixesTrialCmd)
}
