package cmd

// `ankra security addon-fixes` (ankra-nath36.7.2): the organisation's
// setting "Security fixes for add-ons" - who upgrades an add-on to the
// release that clears its vulnerabilities, per column - a cluster's
// stricter-only override, the holds that keep a chart from being upgraded
// automatically, and the trial records of what the automatic lane would
// have done. The twin of /api/v1/org/security/addon-autofix-policy and
// /addon-autofix-shadow, and of the portal's Security settings.
//
// Every change that can leave a cluster or a chart where Ankra is to upgrade
// add-ons on its own (a column raised to ankra_runs_it, a cluster set to it
// over a stricter override, a cluster's override or a hold removed) says
// what it changes and asks first: --yes answers for the person, a run with
// no terminal and no --yes is refused with nothing changed (exit 2), and a
// declined prompt exits 4.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// addonFixLevelsHelp says what each level means; every command of the family
// quotes it so the help cannot drift.
const addonFixLevelsHelp = `  you_run_it     Ankra tells you about the fix; you upgrade.
  together       Ankra prepares the upgrade and asks you to approve it.
  ankra_runs_it  Ankra is to upgrade the add-on on its own, inside the
                 limits (maintenance window, severity floor, rehearsal on a
                 non-production cluster first, a daily cap per cluster).
                 Today it runs as a trial: Ankra records what it would have
                 done and changes nothing (see 'trial').

The production column also covers every cluster not confirmed as
non-production.`

// addonFixPermissionHelp is the shared sentence on who may change what.
const addonFixPermissionHelp = `Reading needs security.read; changing needs security.manage. Raising a column
to ankra_runs_it, loosening a limit while Ankra runs it, and removing a hold
or an override that leaves Ankra running it also need an organisation owner
or admin, through a token that carries organisation manage. Every change is
recorded in the organisation audit log.`

// addonFixConfirmHelp is the shared sentence on the confirmation.
const addonFixConfirmHelp = `It says what it changes and asks first: --yes answers for you, and with no
terminal to ask on it exits 2 unless --yes is given. Declining exits 4.`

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

// addonFixReasonBreaksLine reports a character a reader or a log viewer may
// start a new line at, as the platform reads "one line": the line feed,
// vertical tab, form feed, carriage return, U+0085 and the line and
// paragraph separators.
func addonFixReasonBreaksLine(character rune) bool {
	switch character {
	case '\n', '\v', '\f', '\r', '\u0085':
		return true
	}
	return unicode.In(character, unicode.Zl, unicode.Zp)
}

// addonFixReasonFlag reads --reason as the platform will judge it: trimmed,
// one line, 1 to 500 characters. An empty reason is "" with no error unless
// isRequired, so the caller decides when one is needed.
func addonFixReasonFlag(cmd *cobra.Command, isRequired bool, why string) (string, error) {
	raw, _ := cmd.Flags().GetString("reason")
	reason := strings.TrimSpace(raw)
	switch {
	case reason == "" && isRequired:
		return "", withExitCode(exitUsage, fmt.Errorf("--reason is required: say in one line why %s; it is kept in the audit log", why))
	case reason == "":
		return "", nil
	case strings.ContainsFunc(reason, addonFixReasonBreaksLine):
		return "", withExitCode(exitUsage, errors.New("--reason must be one line"))
	case utf8.RuneCountInString(reason) > client.AddonFixMaxReasonLength:
		return "", withExitCode(exitUsage, fmt.Errorf("--reason must be at most %d characters, got %d",
			client.AddonFixMaxReasonLength, utf8.RuneCountInString(reason)))
	}
	return reason, nil
}

// addonFixIntFlag reads an integer flag and refuses a value outside
// [minimum, maximum] before anything is sent.
func addonFixIntFlag(cmd *cobra.Command, name string, minimum int, maximum int) (int, error) {
	value, _ := cmd.Flags().GetInt(name)
	if value < minimum || value > maximum {
		return 0, withExitCode(exitUsage, fmt.Errorf("--%s must be between %d and %d, got %d", name, minimum, maximum, value))
	}
	return value, nil
}

// addonFixFullDayNames are the English day names --window-days takes
// beside their three-letter forms, Sunday first like AddonFixWeekdays.
var addonFixFullDayNames = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// parseAddonFixWindowDays reads --window-days: day names short (sat) or in
// full (Saturday), any case, each once, Monday first as the platform stores
// them. Only a real day name is taken: the platform would read any word
// that starts with one ("satan") as that day.
func parseAddonFixWindowDays(raw []string) ([]string, error) {
	days := []string{}
	for _, entry := range raw {
		short := strings.ToLower(strings.TrimSpace(entry))
		if short == "" {
			continue
		}
		if full := slices.Index(addonFixFullDayNames, short); full >= 0 {
			short = client.AddonFixWeekdays[full]
		}
		if !slices.Contains(client.AddonFixWeekdays, short) {
			return nil, withExitCode(exitUsage, fmt.Errorf("--window-days: %q is not a day: use %s",
				entry, strings.Join(client.AddonFixWeekdays, ", ")))
		}
		if !slices.Contains(days, short) {
			days = append(days, short)
		}
	}
	if len(days) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf("--window-days must name at least one day: %s",
			strings.Join(client.AddonFixWeekdays, ", ")))
	}
	mondayFirst := func(day string) int { return (slices.Index(client.AddonFixWeekdays, day) + 6) % 7 }
	slices.SortFunc(days, func(left string, right string) int { return mondayFirst(left) - mondayFirst(right) })
	return days, nil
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
	if isAddonFixReasonRequired(apiError) {
		return withExitCode(exitUsage, fmt.Errorf("%s: %w; say why with --reason", operation, apiError))
	}
	return fmt.Errorf("%s: %w", operation, apiError)
}

// isAddonFixReasonRequired reports the platform's refusal of a change that
// lets Ankra act on its own without a reason.
func isAddonFixReasonRequired(apiError error) bool {
	var refusal *client.UnexpectedResponseError
	return errors.As(apiError, &refusal) && refusal.ErrorCode == client.AddonAutofixReasonRequiredErrorCode
}

// addonFixChangedSinceReadError is a refusal for want of a reason on a
// change the CLI read as no raise: someone lowered the level between the
// read and the write, so the same change now raises it. Running it again
// reads the setting as it is and asks for what the raise needs.
func addonFixChangedSinceReadError(operation string, apiError error) error {
	return withExitCode(exitError, fmt.Errorf("%s: the setting changed since it was read, so this change now raises "+
		"a level to ankra_runs_it; nothing was changed. Run it again (%w)", operation, apiError))
}

// addonFixConfirm says what a change does and asks before it is sent, on
// stderr so -o json stays parseable. --yes answers for the person; with no
// terminal to ask on and no --yes it refuses with nothing changed (exit 2);
// a declined prompt is errCancelled (exit 4).
func addonFixConfirm(cmd *cobra.Command, action string, what string, question string) error {
	if err := addonFixRequireConfirmable(cmd, action); err != nil {
		return err
	}
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		return nil
	}
	errOut := cmd.ErrOrStderr()
	_, _ = fmt.Fprintln(errOut, what)
	if promptError := confirmPrompt(cmd.InOrStdin(), errOut, question+" [y/N]: ", false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// addonFixRequireConfirmable refuses, before anything is sent, a change that
// needs confirmation when there is no --yes and no terminal to ask on.
func addonFixRequireConfirmable(cmd *cobra.Command, action string) error {
	if yes, _ := cmd.Flags().GetBool("yes"); yes || promptIsInteractive(cmd.InOrStdin()) {
		return nil
	}
	return withExitCode(exitUsage, fmt.Errorf("%s needs confirmation, but there is no terminal to ask on; "+
		"nothing was changed. Re-run with --yes to confirm", action))
}

// addonFixLevelSentence is one line on what a level means for a column.
func addonFixLevelSentence(level string) string {
	switch level {
	case client.AddonFixLevelYouRunIt:
		return "you upgrade; Ankra tells you about the fix"
	case client.AddonFixLevelTogether:
		return "Ankra prepares the upgrade and asks you to approve it"
	case client.AddonFixLevelAnkraRunsIt:
		return "Ankra is to upgrade add-ons on its own; today it records what it would have done and changes nothing"
	default:
		return "a level this version of the CLI does not know"
	}
}

// addonFixColumnName is how a column reads in a sentence.
func addonFixColumnName(class string) string {
	if class == "non_production" {
		return "non-production"
	}
	return strings.ReplaceAll(class, "_", "-")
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
	Long: `Change the setting. Only the fields you name are sent, and the platform changes
only those, so a field someone else changed in the meantime keeps their value.

` + addonFixLevelsHelp + `

Raising a column to ankra_runs_it lets Ankra upgrade add-ons on its own on
every cluster that column covers once automatic upgrades start (today it
records what it would have done and changes nothing), so it needs --reason (one line, kept in the
audit log); without one it exits 2 before the change is sent. ` + addonFixConfirmHelp + `

Every value is checked before anything is sent: --severity-floor high,
--rehearsal-hours 24 to 720, --max-upgrades-per-day 1 to 10, and a window of
--window-days (sun to sat, or the full names), --window-start-hour 0 to 23
(UTC) and --window-hours 1 to 12, given together.

` + addonFixPermissionHelp,
	Example: `  ankra security addon-fixes set --non-production-level ankra_runs_it --reason "Staging may patch itself"
  ankra security addon-fixes set --window-days sat,sun --window-start-hour 2 --window-hours 4
  ankra security addon-fixes set --clear-window --max-upgrades-per-day 1`,
	Args: cobra.NoArgs,
	RunE: runSecurityAddonFixesSet,
}

// addonFixSetFlags reads set's flags into a patch, refusing any value the
// platform would refuse (exit 2) before anything is sent.
func addonFixSetFlags(cmd *cobra.Command) (client.AddonFixSettingPatch, error) {
	flags := cmd.Flags()
	patch := client.AddonFixSettingPatch{}
	for _, column := range []struct {
		name   string
		target **string
	}{
		{"production-level", &patch.ProductionLevel},
		{"non-production-level", &patch.NonProductionLevel},
	} {
		if !flags.Changed(column.name) {
			continue
		}
		raw, _ := flags.GetString(column.name)
		level, parseError := parseAddonFixLevel("--"+column.name, raw)
		if parseError != nil {
			return patch, parseError
		}
		*column.target = &level
	}
	if flags.Changed("severity-floor") {
		raw, _ := flags.GetString("severity-floor")
		floor := strings.ToLower(strings.TrimSpace(raw))
		if !slices.Contains(client.AddonFixSeverityFloors, floor) {
			return patch, withExitCode(exitUsage, fmt.Errorf("--severity-floor %q is not a floor the platform takes: use %s",
				raw, strings.Join(client.AddonFixSeverityFloors, ", ")))
		}
		patch.SeverityFloor = &floor
	}
	for _, limit := range []struct {
		name             string
		minimum, maximum int
		target           **int
	}{
		{"rehearsal-hours", client.AddonFixMinRehearsalHours, client.AddonFixMaxRehearsalHours, &patch.ProductionRehearsalHours},
		{"max-upgrades-per-day", client.AddonFixMinUpgradesPerDay, client.AddonFixMaxUpgradesPerDay, &patch.MaxUpgradesPerClusterPerDay},
	} {
		if !flags.Changed(limit.name) {
			continue
		}
		value, rangeError := addonFixIntFlag(cmd, limit.name, limit.minimum, limit.maximum)
		if rangeError != nil {
			return patch, rangeError
		}
		*limit.target = &value
	}
	windowFlags := []string{"window-days", "window-start-hour", "window-hours"}
	windowGiven := 0
	for _, name := range windowFlags {
		if flags.Changed(name) {
			windowGiven++
		}
	}
	patch.ClearMaintenanceWindow, _ = flags.GetBool("clear-window")
	switch {
	case windowGiven > 0 && windowGiven < len(windowFlags):
		return patch, withExitCode(exitUsage, errors.New("a maintenance window needs --window-days, --window-start-hour and --window-hours together"))
	case windowGiven > 0 && patch.ClearMaintenanceWindow:
		return patch, withExitCode(exitUsage, errors.New("--clear-window cannot be given with a new window"))
	case windowGiven > 0:
		rawDays, _ := flags.GetStringSlice("window-days")
		days, daysError := parseAddonFixWindowDays(rawDays)
		if daysError != nil {
			return patch, daysError
		}
		startHour, startError := addonFixIntFlag(cmd, "window-start-hour", 0, client.AddonFixMaxWindowStartHour)
		if startError != nil {
			return patch, startError
		}
		duration, durationError := addonFixIntFlag(cmd, "window-hours", client.AddonFixMinWindowHours, client.AddonFixMaxWindowHours)
		if durationError != nil {
			return patch, durationError
		}
		patch.MaintenanceWindow = &client.AddonFixMaintenanceWindow{Days: days, StartHourUTC: startHour, DurationHours: duration}
	}
	if patch.ProductionLevel == nil && patch.NonProductionLevel == nil && patch.SeverityFloor == nil &&
		patch.ProductionRehearsalHours == nil && patch.MaxUpgradesPerClusterPerDay == nil &&
		patch.MaintenanceWindow == nil && !patch.ClearMaintenanceWindow {
		return patch, withExitCode(exitUsage, errors.New("nothing to change: name at least one flag (see --help)"))
	}
	reason, reasonError := addonFixReasonFlag(cmd, false, "")
	if reasonError != nil {
		return patch, reasonError
	}
	patch.Reason = reason
	return patch, nil
}

func runSecurityAddonFixesSet(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	patch, flagError := addonFixSetFlags(cmd)
	if flagError != nil {
		return flagError
	}

	current, readError := apiClient.GetAddonFixSetting()
	if readError != nil {
		return addonFixRouteError("reading the add-on fix setting", readError)
	}
	raised := addonFixRaisedColumns(current.AddonFixPolicy, patch)
	if len(raised) > 0 {
		if patch.Reason == "" {
			return withExitCode(exitUsage, fmt.Errorf(
				"raising %s to ankra_runs_it needs --reason: say in one line why; it is kept in the audit log",
				strings.Join(raised, " and ")))
		}
		if confirmError := addonFixConfirm(cmd, "raising "+strings.Join(raised, " and ")+" to ankra_runs_it",
			fmt.Sprintf("This lets Ankra upgrade add-ons on its own (ankra_runs_it) on %s, inside the limits and "+
				"without asking first, once automatic upgrades start; today it records what it would have done and changes nothing. This needs an "+
				"organisation owner or admin.", strings.Join(raised, " and ")),
			"Let Ankra upgrade add-ons on its own?"); confirmError != nil {
			return confirmError
		}
	}

	saved, updateError := apiClient.PatchAddonFixSetting(patch)
	if updateError != nil {
		const operation = "changing the add-on fix setting"
		if len(raised) == 0 && isAddonFixReasonRequired(updateError) {
			return addonFixChangedSinceReadError(operation, updateError)
		}
		if isRouteAbsent(updateError) || addonFixStatus(updateError) == http.StatusMethodNotAllowed {
			return withExitCode(exitError, fmt.Errorf("%s: this Ankra platform does not take a change to only the "+
				"named fields of the setting yet (it answered %d); nothing was changed. The Ankra web app changes it "+
				"until the platform does", operation, addonFixStatus(updateError)))
		}
		return addonFixRouteError(operation, updateError)
	}
	if rendered, renderError := renderStructured(cmd, saved); rendered || renderError != nil {
		return renderError
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintln(out, "Security fixes for add-ons changed.")
	renderAddonFixSetting(out, saved)
	return nil
}

// addonFixStatus is the HTTP status of a platform refusal, 0 for any other
// error.
func addonFixStatus(apiError error) int {
	var refusal *client.UnexpectedResponseError
	if errors.As(apiError, &refusal) {
		return refusal.StatusCode
	}
	return 0
}

// addonFixRaisedColumns names the columns the patch raises to ankra_runs_it
// from the setting as it was read.
func addonFixRaisedColumns(before client.AddonFixPolicy, patch client.AddonFixSettingPatch) []string {
	raised := []string{}
	if patch.ProductionLevel != nil && *patch.ProductionLevel == client.AddonFixLevelAnkraRunsIt &&
		before.ProductionLevel != client.AddonFixLevelAnkraRunsIt {
		raised = append(raised, "production clusters (and every cluster not confirmed as non-production)")
	}
	if patch.NonProductionLevel != nil && *patch.NonProductionLevel == client.AddonFixLevelAnkraRunsIt &&
		before.NonProductionLevel != client.AddonFixLevelAnkraRunsIt {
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
	Long:    `Show a cluster's override, the level its add-ons get and the holds that cover it. -o json prints the platform's answer as it is.`,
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
it was not (ankra_runs_it over a stricter override, on a cluster whose column
gives ankra_runs_it) lets Ankra upgrade that cluster's add-ons on its own once
automatic upgrades start (today it records what it would have done and
changes nothing): it
needs an organisation owner or admin and --reason (one line, kept in the
audit log), and without one it exits 2 before the change is sent. ` + addonFixConfirmHelp + `

` + addonFixPermissionHelp,
	Example:   `  ankra security addon-fixes cluster set together --cluster prod`,
	ValidArgs: addonFixLevels,
	Args:      cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		level, parseError := parseAddonFixLevel("level", args[0])
		if parseError != nil {
			return parseError
		}
		reason, reasonError := addonFixReasonFlag(cmd, false, "")
		if reasonError != nil {
			return reasonError
		}
		clusterID, resolveError := addonFixClusterFlag(cmd)
		if resolveError != nil {
			return resolveError
		}
		isRaise := false
		if level == client.AddonFixLevelAnkraRunsIt {
			current, readError := apiClient.GetAddonFixCluster(clusterID)
			if readError != nil {
				return addonFixRouteError("reading the cluster's add-on fix setting", readError)
			}
			isRaise = current.Effective.ClassLevel == client.AddonFixLevelAnkraRunsIt &&
				current.Effective.Level != client.AddonFixLevelAnkraRunsIt
		}
		if isRaise {
			name, _ := cmd.Flags().GetString("cluster")
			if reason == "" {
				return withExitCode(exitUsage, fmt.Errorf("setting cluster %s to ankra_runs_it lets Ankra upgrade its "+
					"add-ons on its own once automatic upgrades start, and needs --reason: say in one line why; it is kept in the audit log", name))
			}
			if confirmError := addonFixConfirm(cmd, "setting cluster "+name+" to ankra_runs_it",
				fmt.Sprintf("This lets Ankra upgrade the add-ons of cluster %s on its own (ankra_runs_it), inside the "+
					"limits and without asking first, once automatic upgrades start; today it records what it would have done and changes nothing. Its column "+
					"gives ankra_runs_it and this replaces the stricter override. This needs an organisation owner "+
					"or admin.", name),
				"Let Ankra upgrade this cluster's add-ons on its own?"); confirmError != nil {
				return confirmError
			}
		}
		cluster, setError := apiClient.SetAddonFixClusterOverride(clusterID,
			client.AddonFixOverrideUpdate{Level: level, Reason: reason})
		if setError != nil {
			const operation = "setting the cluster's add-on fix level"
			if !isRaise && reason == "" && isAddonFixReasonRequired(setError) {
				return addonFixChangedSinceReadError(operation, setError)
			}
			return addonFixRouteError(operation, setError)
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
reason is required (one line, kept in the audit log). While the cluster then
resolves to ankra_runs_it, which lets Ankra upgrade its add-ons on its own once
automatic upgrades start (today it records what it would have done and
changes nothing), only an organisation owner or admin may remove it. ` + addonFixConfirmHelp + `
A cluster with no override is left as it is.

` + addonFixPermissionHelp,
	Example: `  ankra security addon-fixes cluster clear --cluster prod --reason "Back to the column"`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("cluster")
		name = strings.TrimSpace(name)
		if name == "" {
			return withExitCode(exitUsage, errors.New("--cluster is required (a name or an id)"))
		}
		reason, reasonError := addonFixReasonFlag(cmd, true, "the override is removed")
		if reasonError != nil {
			return reasonError
		}
		if confirmError := addonFixRequireConfirmable(cmd, "removing the override of cluster "+name); confirmError != nil {
			return confirmError
		}
		clusterID, resolveError := addonFixClusterFlag(cmd)
		if resolveError != nil {
			return resolveError
		}
		current, readError := apiClient.GetAddonFixCluster(clusterID)
		if readError != nil {
			return addonFixRouteError("reading the cluster's add-on fix setting", readError)
		}
		if current.Override == nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Cluster %s has no override: it already follows its column. Nothing was changed.\n", name)
			if rendered, renderError := renderStructured(cmd, current); rendered || renderError != nil {
				return renderError
			}
			renderAddonFixCluster(cmd.OutOrStdout(), current)
			return nil
		}
		what := fmt.Sprintf("This removes the override of cluster %s (%s), so it follows its column again: %s gives %s - %s.",
			name, current.Override.Level, addonFixColumnName(current.Effective.Class), current.Effective.ClassLevel,
			addonFixLevelSentence(current.Effective.ClassLevel))
		if current.Effective.ClassLevel == client.AddonFixLevelAnkraRunsIt {
			what += " That lets Ankra upgrade this cluster's add-ons on its own, without asking first, once automatic " +
				"upgrades start; today it records what it would have done and changes nothing. This needs an organisation owner or admin."
		}
		if confirmError := addonFixConfirm(cmd, "removing the override of cluster "+name, what,
			"Remove the override?"); confirmError != nil {
			return confirmError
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
	Long:    `List the holds, all of them or the ones covering one cluster (--cluster). -o json prints the platform's answer as it is.`,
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
	Use:   "add <chart>",
	Short: "Hold a chart from automatic upgrades (needs security.manage)",
	Long: `Hold a chart from automatic upgrades, across the organisation or on one cluster
(--cluster). A chart already held there keeps the hold it has, and the command
says so. --reason (at most 1000 characters) is kept with the hold.`,
	Example: `  ankra security addon-fixes holds add cert-manager --reason "We pin it ourselves"`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		create := client.AddonFixHoldCreate{ChartName: strings.TrimSpace(args[0])}
		if create.ChartName == "" {
			return withExitCode(exitUsage, errors.New("the chart name is empty"))
		}
		reason, _ := cmd.Flags().GetString("reason")
		create.Reason = strings.TrimSpace(reason)
		if length := utf8.RuneCountInString(create.Reason); length > client.AddonFixMaxHoldReasonLength {
			return withExitCode(exitUsage, fmt.Errorf("--reason must be at most %d characters, got %d",
				client.AddonFixMaxHoldReasonLength, length))
		}
		if cmd.Flags().Changed("cluster") {
			clusterID, resolveError := addonFixClusterFlag(cmd)
			if resolveError != nil {
				return resolveError
			}
			create.ClusterID = clusterID
		}
		hold, holdError := apiClient.CreateAddonFixHold(create)
		if holdError != nil {
			return addonFixRouteError("holding the chart", holdError)
		}
		if rendered, renderError := renderStructured(cmd, hold); rendered || renderError != nil {
			return renderError
		}
		if !hold.IsCreated {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Chart %s was already held from automatic upgrades %s (hold %s); "+
				"nothing was changed.\n", hold.ChartName, addonFixHoldScope(hold.AddonFixHold), hold.ID)
			return nil
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Chart %s is held from automatic upgrades %s (hold %s).\n", hold.ChartName,
			addonFixHoldScope(hold.AddonFixHold), hold.ID)
		return nil
	},
}

var securityAddonFixesHoldsRemoveCmd = &cobra.Command{
	Use:   "remove <hold-id>",
	Short: "Remove a hold (needs --reason)",
	Long: `Remove a hold, so the chart can be upgraded automatically again: on a cluster
whose level is ankra_runs_it, Ankra may then upgrade it on its own once
automatic upgrades start (today it records what it would have done and
changes nothing), and only an organisation owner or admin may remove it. The
hold id is the one 'holds list' shows. The reason is required (one line, kept
in the audit log). ` + addonFixConfirmHelp,
	Example: `  ankra security addon-fixes holds remove <hold-id> --reason "Let it be patched"`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		holdID := strings.TrimSpace(args[0])
		if !looksLikeUUID(holdID) {
			return withExitCode(exitUsage, fmt.Errorf("%q is not a hold id: 'ankra security addon-fixes holds list' "+
				"shows the id of each hold", args[0]))
		}
		reason, reasonError := addonFixReasonFlag(cmd, true, "the hold is removed")
		if reasonError != nil {
			return reasonError
		}
		if confirmError := addonFixRequireConfirmable(cmd, "removing hold "+holdID); confirmError != nil {
			return confirmError
		}
		holds, readError := apiClient.ListAddonFixHolds("")
		if readError != nil {
			return addonFixRouteError("listing the add-on holds", readError)
		}
		index := slices.IndexFunc(holds.Holds, func(hold client.AddonFixHold) bool { return strings.EqualFold(hold.ID, holdID) })
		if index < 0 {
			return withExitCode(exitNotFound, fmt.Errorf("no hold has id %s: 'ankra security addon-fixes holds list' "+
				"shows the id of each hold", holdID))
		}
		held := holds.Holds[index]
		if confirmError := addonFixConfirm(cmd, "removing hold "+holdID,
			fmt.Sprintf("This removes the hold on chart %s %s, so it can be upgraded automatically again: on a cluster "+
				"whose level is ankra_runs_it, Ankra may then upgrade it on its own, without asking first, once "+
				"automatic upgrades start; today it records what it would have done and changes nothing.",
				held.ChartName, addonFixHoldScope(held)),
			"Remove the hold?"); confirmError != nil {
			return confirmError
		}
		hold, removeError := apiClient.RemoveAddonFixHold(holdID, reason)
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

Each move (an add-on on a cluster, to one release) shows once, as the lane
last recorded it in the window. A wait is listed only while the lane still
holds it: a move whose last record is older than the lane's last judging of
the organisation is one it no longer holds. Before the lane has judged the
organisation once, nothing says what waits. A --day before today shows what
the trial recorded it would have done on those days, each move as last
recorded then, not what waits now. A cluster the lane does not judge (its
column is not ankra_runs_it) shows no records; that does not mean nothing
waits there.

Needs security.read. -o json prints the platform's answer as it is.`,
	Example: `  ankra security addon-fixes trial --days 7
  ankra security addon-fixes trial --cluster staging -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		options := client.AddonFixTrialOptions{}
		options.Day, _ = cmd.Flags().GetString("day")
		options.Day = strings.TrimSpace(options.Day)
		if _, dayError := time.Parse(time.DateOnly, options.Day); cmd.Flags().Changed("day") && dayError != nil {
			return withExitCode(exitUsage, fmt.Errorf("--day %q is not a day: use YYYY-MM-DD", options.Day))
		}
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
		// A window that ended before today is a record of those days, not of
		// what waits now; one that ends today (the default) is judged against
		// the lane's last judging.
		isPast := options.Day != "" && trial.ToDay < time.Now().UTC().Format(time.DateOnly)
		renderAddonFixTrial(cmd.OutOrStdout(), trial, isPast)
		return nil
	},
}

// addonFixInstant reads a platform timestamp.
func addonFixInstant(value string) (time.Time, bool) {
	instant, parseError := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	return instant, parseError == nil
}

// addonFixTrialMove is a move (an add-on on a cluster, to one release) as the
// lane last recorded it in the window: its newest record, and whether that
// record came from the waits.
type addonFixTrialMove struct {
	record client.AddonFixTrialRecord
	isWait bool
}

// addonFixTrialMoveKey names a move, as the web app keys it.
func addonFixTrialMoveKey(record client.AddonFixTrialRecord) string {
	return record.ClusterID + "|" + record.AddonResourceID + "|" + record.ToChartVersion
}

// addonFixTrialMoment is when the lane decided or last judged a record.
func addonFixTrialMoment(record client.AddonFixTrialRecord) time.Time {
	moment := record.EvaluatedAt
	if record.DecidedAt != nil && *record.DecidedAt != "" {
		moment = *record.DecidedAt
	}
	instant, _ := addonFixInstant(moment)
	return instant
}

// addonFixTrialMoves folds the records to one per move, its newest in the
// window (the later day, then the later moment), in the order the moves
// first appear. The lane writes a wait again every day it still holds it,
// so without the fold a move that waited all week would read as seven.
func addonFixTrialMoves(trial *client.AddonFixTrial) []addonFixTrialMove {
	moves := []addonFixTrialMove{}
	index := map[string]int{}
	for _, list := range []struct {
		records []client.AddonFixTrialRecord
		isWait  bool
	}{{trial.WouldUpgrade, false}, {trial.WouldWait, true}} {
		for _, record := range list.records {
			move := addonFixTrialMove{record: record, isWait: list.isWait}
			key := addonFixTrialMoveKey(record)
			at, isSeen := index[key]
			switch {
			case !isSeen:
				index[key] = len(moves)
				moves = append(moves, move)
			case record.Day > moves[at].record.Day ||
				(record.Day == moves[at].record.Day && addonFixTrialMoment(record).After(addonFixTrialMoment(moves[at].record))):
				moves[at] = move
			}
		}
	}
	return moves
}

// addonFixLastJudged is when the lane last finished judging the
// organisation, false when it never has (or the time cannot be read).
func addonFixLastJudged(trial *client.AddonFixTrial) (time.Time, bool) {
	if trial.LastJudgedAt == nil {
		return time.Time{}, false
	}
	return addonFixInstant(*trial.LastJudgedAt)
}

// addonFixIsHeld reports a wait the lane still holds: the platform's rule
// is that its record carries an evaluated_at at or after last_judged_at,
// compared as instants.
func addonFixIsHeld(record client.AddonFixTrialRecord, judgedAt time.Time) bool {
	evaluatedAt, isEvaluated := addonFixInstant(record.EvaluatedAt)
	return isEvaluated && !evaluatedAt.Before(judgedAt)
}

// renderAddonFixTrial says what the lane would have done. Each move shows
// once, as the lane last recorded it in the window. For a window that ends
// today an upgrade is shown as recorded and a wait only while the lane still
// holds it; with no judging on record, no wait is said. A window that ended
// before today (isPast, --day in the past) is what the trial recorded it
// would have done on those days, so every move's last record is shown and
// none is judged against now.
func renderAddonFixTrial(out io.Writer, trial *client.AddonFixTrial, isPast bool) {
	const capped = "The list is cut at the platform's cap; narrow it with --days or --cluster."
	_, _ = fmt.Fprintf(out, "What Ankra would have done, %s to %s (a trial: nothing was changed).\n", trial.FromDay, trial.ToDay)
	if trial.RecordingSince == nil {
		_, _ = fmt.Fprintln(out, "The trial has recorded nothing here yet.")
	}
	judgedAt, isJudged := addonFixLastJudged(trial)
	switch {
	case isPast:
		_, _ = fmt.Fprintf(out, "%s is a past day: this is what the trial recorded it would have done then, each move "+
			"as last recorded, not what waits now.\n", trial.ToDay)
	case isJudged:
		_, _ = fmt.Fprintf(out, "Last judged %s.\n", formatTimeAgo(*trial.LastJudgedAt))
	default:
		_, _ = fmt.Fprintln(out, "Ankra has not judged the organisation yet, so this cannot say what waits: "+
			"an empty list does not mean nothing is waiting.")
	}
	if !isPast && len(trial.TrialClusterIDs) == 0 {
		_, _ = fmt.Fprintln(out, "Ankra judges none of the clusters this covers: no column they read is ankra_runs_it, "+
			"so an empty list does not mean nothing waits there.")
	}

	upgrades, waits, released := []client.AddonFixTrialRecord{}, []client.AddonFixTrialRecord{}, 0
	for _, move := range addonFixTrialMoves(trial) {
		switch {
		case !move.isWait:
			upgrades = append(upgrades, move.record)
		case isPast || (isJudged && addonFixIsHeld(move.record, judgedAt)):
			waits = append(waits, move.record)
		default:
			released++
		}
	}

	_, _ = fmt.Fprintf(out, "\nWould have upgraded: %d\n", len(upgrades))
	renderAddonFixTrialRecords(out, upgrades)
	if trial.WouldUpgradeIsCapped {
		_, _ = fmt.Fprintln(out, capped)
	}

	if !isPast && !isJudged {
		_, _ = fmt.Fprintln(out, "\nWould have waited: not known until Ankra has judged the organisation")
		return
	}
	_, _ = fmt.Fprintf(out, "\nWould have waited: %d\n", len(waits))
	renderAddonFixTrialRecords(out, waits)
	if isPast {
		if trial.WouldWaitIsCapped {
			_, _ = fmt.Fprintln(out, capped)
		}
		return
	}
	if released > 0 {
		_, _ = fmt.Fprintf(out, "%d %s that waited before the last judging %s no longer held and left out.\n", released,
			pluralise(released, "move", "moves"), pluralise(released, "is", "are"))
	}
	// The platform keeps the newest waits, and a wait is written again every
	// day, so the list is cut short of what the lane holds now only when the
	// oldest wait it kept is still held.
	var oldestAt time.Time
	hasOldest := false
	for _, record := range trial.WouldWait {
		if evaluatedAt, isRead := addonFixInstant(record.EvaluatedAt); isRead && (!hasOldest || evaluatedAt.Before(oldestAt)) {
			oldestAt, hasOldest = evaluatedAt, true
		}
	}
	if trial.WouldWaitIsCapped && hasOldest && !oldestAt.Before(judgedAt) {
		_, _ = fmt.Fprintln(out, capped)
	}
}

func renderAddonFixTrialRecords(out io.Writer, records []client.AddonFixTrialRecord) {
	if len(records) == 0 {
		return
	}
	writer := newSecurityTable(out)
	writer.AppendHeader(table.Row{"Day", "Cluster", "Add-on", "To", "Why"})
	for _, record := range records {
		addon := record.AddonName
		if strings.TrimSpace(addon) == "" {
			addon = record.ChartName
		}
		writer.AppendRow(table.Row{record.Day, record.ClusterName, addon, record.ToChartVersion, record.Reason})
	}
	writer.Render()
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
	setFlags.String("severity-floor", "", "The least severe issue a release must clear for Ankra to upgrade on its own: "+
		strings.Join(client.AddonFixSeverityFloors, ", "))
	setFlags.Int("rehearsal-hours", 0, fmt.Sprintf("Hours an upgrade must have run on a non-production cluster before production (%d-%d)",
		client.AddonFixMinRehearsalHours, client.AddonFixMaxRehearsalHours))
	setFlags.Int("max-upgrades-per-day", 0, fmt.Sprintf("Most automatic upgrades per cluster per day (%d-%d)",
		client.AddonFixMinUpgradesPerDay, client.AddonFixMaxUpgradesPerDay))
	setFlags.StringSlice("window-days", nil, "Maintenance window weekdays (sun,mon,tue,wed,thu,fri,sat, or the full names)")
	setFlags.Int("window-start-hour", 0, fmt.Sprintf("Maintenance window start hour, UTC (0-%d)", client.AddonFixMaxWindowStartHour))
	setFlags.Int("window-hours", 0, fmt.Sprintf("Maintenance window length in hours (%d-%d)",
		client.AddonFixMinWindowHours, client.AddonFixMaxWindowHours))
	setFlags.Bool("clear-window", false, "Remove the maintenance window: any hour")
	setFlags.BoolP("yes", "y", false, "Skip the confirmation prompt when raising a column to ankra_runs_it")
	setFlags.String("reason", "", "Why, in one line (at most 500 characters), kept in the audit log; required when a column is raised to ankra_runs_it")

	for _, command := range []*cobra.Command{securityAddonFixesClusterGetCmd, securityAddonFixesClusterSetCmd,
		securityAddonFixesClusterClearCmd} {
		command.Flags().String("cluster", "", "The cluster (name or id); required")
	}
	for _, command := range []*cobra.Command{securityAddonFixesHoldsListCmd, securityAddonFixesHoldsAddCmd,
		securityAddonFixesTrialCmd} {
		command.Flags().String("cluster", "", "One cluster (name or id)")
	}
	securityAddonFixesClusterSetCmd.Flags().String("reason", "", "One line (at most 500 characters), kept in the audit log; needed when the level leaves the cluster at ankra_runs_it")
	securityAddonFixesClusterSetCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt when the level leaves the cluster at ankra_runs_it")
	securityAddonFixesClusterClearCmd.Flags().String("reason", "", "Why the override is removed: one line (at most 500 characters), kept in the audit log (required)")
	securityAddonFixesClusterClearCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	securityAddonFixesHoldsAddCmd.Flags().String("reason", "", "Why the chart is held (at most 1000 characters), kept with the hold")
	securityAddonFixesHoldsRemoveCmd.Flags().String("reason", "", "Why the hold is removed: one line (at most 500 characters), kept in the audit log (required)")
	securityAddonFixesHoldsRemoveCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	securityAddonFixesTrialCmd.Flags().String("day", "", "The last day, YYYY-MM-DD (UTC); today by default")
	securityAddonFixesTrialCmd.Flags().Int("days", 0, "How many days up to --day, 1 to 31; 1 by default")

	registerStructuredOutputFlags(securityAddonFixesGetCmd, securityAddonFixesSetCmd, securityAddonFixesClusterGetCmd,
		securityAddonFixesClusterSetCmd, securityAddonFixesClusterClearCmd, securityAddonFixesHoldsListCmd,
		securityAddonFixesHoldsAddCmd, securityAddonFixesHoldsRemoveCmd, securityAddonFixesTrialCmd)
}
