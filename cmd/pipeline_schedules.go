package cmd

// Cron schedules (go/internal/pipelineapi/schedules.go). The server validates
// the cron expression and timezone on create and update, so a schedule whose
// cron has no next time is refused there.

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

func newPipelineSchedulesCommand() *cobra.Command {
	schedulesCommand := &cobra.Command{
		Use:   "schedules",
		Short: "Manage a pipeline's cron schedules",
	}
	schedulesCommand.AddCommand(
		newPipelineSchedulesListCommand(),
		newPipelineSchedulesCreateCommand(),
		newPipelineSchedulesUpdateCommand(),
		newPipelineSchedulesDeleteCommand(),
	)
	return schedulesCommand
}

func newPipelineSchedulesListCommand() *cobra.Command {
	listCommand := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List a pipeline's cron schedules, and the entries of its file that have none",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineSelector(command)
			if selectorError != nil {
				return selectorError
			}
			return runPipelineSchedulesList(command, selector)
		},
	}
	registerPipelineSelectorFlags(listCommand)
	registerStructuredOutputFlags(listCommand)
	return listCommand
}

func runPipelineSchedulesList(command *cobra.Command, selector client.PipelineSelector) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	list, listError := apiClient.ListPipelineSchedules(command.Context(), selector)
	if listError != nil {
		return listError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, list)
	}
	if len(list.Schedules) == 0 {
		_, _ = fmt.Fprintln(command.OutOrStdout(), "No schedules configured for this pipeline.")
	} else {
		renderPipelineSchedules(command.OutOrStdout(), list.Schedules)
	}
	renderSchedulesNothingStarts(command.OutOrStdout(), selector, list)
	return nil
}

func renderPipelineSchedules(output io.Writer, schedules []client.PipelineScheduleListItem) {
	writer := table.NewWriter()
	writer.SetOutputMirror(output)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"ID", "CRON", "TIMEZONE", "REF", "ENABLED", "RUNS", "NEXT FIRE", "LAST FIRED"})
	for _, schedule := range schedules {
		writer.AppendRow(table.Row{
			schedule.ID,
			schedule.Cron,
			schedule.Timezone,
			schedule.Ref,
			schedule.Enabled,
			scheduleRunsText(schedule),
			pipelineOptionalTimeAgo(schedule.NextFireAt),
			pipelineOptionalTimeAgo(schedule.LastFiredAt),
		})
	}
	writer.Render()
}

// scheduleNotRunningTexts says in words why the server reports that a
// schedule does not run.
var scheduleNotRunningTexts = map[string]string{
	"disabled":             "no: its cron has no next time",
	"paused":               "no: switched off",
	"no_next_fire":         "no: it has no next time; update it with --cron",
	"workspaces_only":      "no: the repository is connected for Workspaces only",
	"no_definition":        "no: the repository has no pipeline file",
	"file_has_no_schedule": "no: the pipeline file has no on.schedule",
	"not_in_file":          "no: no on.schedule entry has this cron and branch",
}

// scheduleRunsText says whether a firing of the schedule starts a run. A
// reason this CLI does not know is shown as the server sent it.
func scheduleRunsText(schedule client.PipelineScheduleListItem) string {
	switch {
	case schedule.Runs == "":
		return "-"
	case schedule.Runs != "no" || schedule.RunsReason == nil || *schedule.RunsReason == "":
		return schedule.Runs
	}
	if text, isKnown := scheduleNotRunningTexts[*schedule.RunsReason]; isKnown {
		return text
	}
	return "no: " + *schedule.RunsReason
}

// schedulesUnknownTexts says why the server does not know which on.schedule
// entries have no schedule, by the state of its read of the pipeline file. A
// state that is not here gets the general sentence.
var schedulesUnknownTexts = map[string]string{
	"unreadable":      "The pipeline file does not parse, so this list does not say which of its schedules nothing starts.",
	"unavailable":     "Ankra could not read the pipeline file just now, so this list does not say which of its schedules nothing starts. Try again.",
	"workspaces_only": "The repository is connected for Workspaces only, so it runs no pipeline.",
}

// renderSchedulesNothingStarts names the pipeline file's on.schedule entries
// that have no schedule, each with the command that starts it: an entry in the
// file starts nothing by itself. An entry that no schedule of its own would
// start gets the reason instead of a command. From a server too old to answer
// that, the command comes with a warning when another entry has the same cron.
// When the server does not know the entries it says so, so that a list without
// them is not taken for "every entry has a schedule".
func renderSchedulesNothingStarts(output io.Writer, selector client.PipelineSelector, list *client.PipelineScheduleList) {
	if list.NotRunning == nil {
		text := "This list does not say which schedules of the pipeline file nothing starts."
		if list.Definition != nil && schedulesUnknownTexts[list.Definition.State] != "" {
			text = schedulesUnknownTexts[list.Definition.State]
		}
		_, _ = fmt.Fprintln(output, "\n"+text)
		return
	}
	if len(list.NotRunning) == 0 {
		return
	}
	_, _ = fmt.Fprintln(output, "\nIn the pipeline file, not running. An on.schedule entry starts nothing until it has a schedule:")
	for _, entry := range list.NotRunning {
		branch, stages := "the default branch", "the whole pipeline"
		namesBranch := entry.Branch != nil && *entry.Branch != ""
		if namesBranch {
			branch = *entry.Branch
		}
		if len(entry.Stages) > 0 {
			stages = strings.Join(entry.Stages, ", ")
		}
		howToStart := startScheduleCommand(selector, entry.PipelineDeclaredSchedule)
		switch {
		case entry.Reachable != nil && !*entry.Reachable:
			howToStart = "A schedule on " + branch + " would not start it: a firing runs the first entry of the file" +
				"\n    that it matches, and that is not this one. Give this one a cron of its own"
			if !namesBranch {
				howToStart += ", or a\n    schedule on another branch with --ref"
			}
			howToStart += "."
		case entry.Reachable == nil && entriesWithCron(list, entry.Cron) > 1:
			howToStart += "\n    Another entry of the file has this cron. If it stands above this one and takes the same" +
				"\n    branch, the command starts that one instead: give this one a cron of its own."
		}
		_, _ = fmt.Fprintf(output, "\n  %s  on %s, runs %s\n    %s\n", entry.Cron, branch, stages, howToStart)
	}
}

// entriesWithCron counts the on.schedule entries with one cron that the list
// names: those nothing starts, and those a schedule runs. Two crons are the
// same when their fields are, whatever the spacing, as the server matches them.
// Two schedules that run the same entry count twice, which only makes the
// warning come sooner.
func entriesWithCron(list *client.PipelineScheduleList, cron string) int {
	fields := strings.Fields(cron)
	count := 0
	for _, entry := range list.NotRunning {
		if slices.Equal(strings.Fields(entry.Cron), fields) {
			count++
		}
	}
	for _, schedule := range list.Schedules {
		if schedule.Declared != nil && slices.Equal(strings.Fields(schedule.Declared.Cron), fields) {
			count++
		}
	}
	return count
}

// startScheduleCommand is the command that makes a schedule for one entry of
// the pipeline file. Without a branch in the entry the schedule runs at the
// repository's default branch, which is what create uses when --ref is absent.
func startScheduleCommand(selector client.PipelineSelector, entry client.PipelineDeclaredSchedule) string {
	pipeline := "--application " + shellQuote(selector.ApplicationID)
	if selector.RepositoryID != "" {
		pipeline = "--repository " + shellQuote(selector.RepositoryID)
	}
	startCommand := "ankra pipeline schedules create " + pipeline + " --cron " + shellQuote(entry.Cron)
	if entry.Branch != nil && *entry.Branch != "" {
		startCommand += " --ref " + shellQuote(*entry.Branch)
	}
	return startCommand
}

func pipelineOptionalTimeAgo(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return formatTimeAgo(*value)
}

func newPipelineSchedulesCreateCommand() *cobra.Command {
	createCommand := &cobra.Command{
		Use:   "create",
		Short: "Add a cron schedule",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineSelector(command)
			if selectorError != nil {
				return selectorError
			}
			return runPipelineSchedulesCreate(command, selector)
		},
	}
	registerPipelineSelectorFlags(createCommand)
	createCommand.Flags().String("cron", "", "Cron expression (required)")
	createCommand.Flags().String("timezone", "", "IANA timezone the cron is evaluated in (default UTC)")
	createCommand.Flags().String("ref", "", "Git reference the schedule runs at (default the repository's default branch)")
	createCommand.Flags().StringArray("input", nil, "Dispatch input as key=value (repeatable)")
	createCommand.Flags().Bool("enabled", true, "Whether the schedule fires")
	registerStructuredOutputFlags(createCommand)
	return createCommand
}

func runPipelineSchedulesCreate(command *cobra.Command, selector client.PipelineSelector) error {
	cron, _ := command.Flags().GetString("cron")
	timezone, _ := command.Flags().GetString("timezone")
	ref, _ := command.Flags().GetString("ref")
	rawInputs, _ := command.Flags().GetStringArray("input")
	enabled, _ := command.Flags().GetBool("enabled")

	cron = strings.TrimSpace(cron)
	if cron == "" {
		return withExitCode(exitUsage, fmt.Errorf("--cron is required"))
	}
	inputs, inputsError := parsePipelineInputFlags(rawInputs)
	if inputsError != nil {
		return inputsError
	}

	schedule, createError := apiClient.CreatePipelineSchedule(command.Context(), selector, client.CreatePipelineScheduleRequest{
		Cron:     cron,
		Timezone: strings.TrimSpace(timezone),
		Ref:      strings.TrimSpace(ref),
		Inputs:   inputs,
		Enabled:  &enabled,
	})
	if createError != nil {
		return createError
	}
	if rendered, renderError := renderStructured(command, schedule); rendered || renderError != nil {
		return renderError
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Schedule created: %s (%s %s)\n", schedule.ID, schedule.Cron, schedule.Timezone)
	return nil
}

func newPipelineSchedulesUpdateCommand() *cobra.Command {
	updateCommand := &cobra.Command{
		Use:   "update <schedule-id>",
		Short: "Change a cron schedule",
		Long: `Change a cron schedule. Every flag is optional and only what is given
changes - an update that names only --enabled leaves the cron, timezone, ref,
and inputs exactly as they were.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineSelector(command)
			if selectorError != nil {
				return selectorError
			}
			return runPipelineSchedulesUpdate(command, selector, arguments[0])
		},
	}
	registerPipelineSelectorFlags(updateCommand)
	updateCommand.Flags().String("cron", "", "New cron expression")
	updateCommand.Flags().String("timezone", "", "New IANA timezone")
	updateCommand.Flags().String("ref", "", "New git reference")
	updateCommand.Flags().StringArray("input", nil, "Replace the dispatch inputs entirely, as key=value (repeatable)")
	updateCommand.Flags().Bool("enabled", false, "Enable the schedule")
	updateCommand.Flags().Bool("disabled", false, "Disable the schedule")
	registerStructuredOutputFlags(updateCommand)
	return updateCommand
}

func runPipelineSchedulesUpdate(command *cobra.Command, selector client.PipelineSelector, scheduleID string) error {
	request := client.UpdatePipelineScheduleRequest{}
	if command.Flags().Changed("cron") {
		cron, _ := command.Flags().GetString("cron")
		cron = strings.TrimSpace(cron)
		request.Cron = &cron
	}
	if command.Flags().Changed("timezone") {
		timezone, _ := command.Flags().GetString("timezone")
		timezone = strings.TrimSpace(timezone)
		request.Timezone = &timezone
	}
	if command.Flags().Changed("ref") {
		ref, _ := command.Flags().GetString("ref")
		ref = strings.TrimSpace(ref)
		request.Ref = &ref
	}
	if command.Flags().Changed("input") {
		rawInputs, _ := command.Flags().GetStringArray("input")
		inputs, inputsError := parsePipelineInputFlags(rawInputs)
		if inputsError != nil {
			return inputsError
		}
		if inputs == nil {
			inputs = map[string]string{}
		}
		request.Inputs = &inputs
	}
	enabledChanged := command.Flags().Changed("enabled")
	disabledChanged := command.Flags().Changed("disabled")
	if enabledChanged && disabledChanged {
		return withExitCode(exitUsage, fmt.Errorf("--enabled and --disabled are mutually exclusive"))
	}
	switch {
	case enabledChanged:
		// The flag's value, not its presence: `--enabled=false` asks for a
		// disabled schedule, and reading only Changed() would enable the very
		// schedule the caller was turning off.
		enabled, enabledError := command.Flags().GetBool("enabled")
		if enabledError != nil {
			return enabledError
		}
		request.Enabled = &enabled
	case disabledChanged:
		disabled, disabledError := command.Flags().GetBool("disabled")
		if disabledError != nil {
			return disabledError
		}
		wanted := !disabled
		request.Enabled = &wanted
	}
	if request.Cron == nil && request.Timezone == nil && request.Ref == nil &&
		request.Inputs == nil && request.Enabled == nil {
		return withExitCode(exitUsage, fmt.Errorf("nothing to update - pass at least one of "+
			"--cron, --timezone, --ref, --input, --enabled, or --disabled"))
	}

	schedule, updateError := apiClient.UpdatePipelineSchedule(command.Context(), selector,
		strings.TrimSpace(scheduleID), request)
	if updateError != nil {
		return updateError
	}
	if rendered, renderError := renderStructured(command, schedule); rendered || renderError != nil {
		return renderError
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Schedule updated: %s (%s %s, enabled: %t)\n",
		schedule.ID, schedule.Cron, schedule.Timezone, schedule.Enabled)
	return nil
}

func newPipelineSchedulesDeleteCommand() *cobra.Command {
	deleteCommand := &cobra.Command{
		Use:     "delete <schedule-id>",
		Aliases: []string{"rm"},
		Short:   "Remove a cron schedule",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			selector, selectorError := resolvePipelineSelector(command)
			if selectorError != nil {
				return selectorError
			}
			return runPipelineSchedulesDelete(command, selector, arguments[0])
		},
	}
	registerPipelineSelectorFlags(deleteCommand)
	deleteCommand.Flags().Bool("yes", false, "Skip the confirmation prompt")
	return deleteCommand
}

func runPipelineSchedulesDelete(command *cobra.Command, selector client.PipelineSelector, scheduleID string) error {
	scheduleID = strings.TrimSpace(scheduleID)
	skipConfirmation, _ := command.Flags().GetBool("yes")
	confirmMessage := fmt.Sprintf("Delete pipeline schedule %s? [y/N] ", scheduleID)
	if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), confirmMessage, skipConfirmation); confirmError != nil {
		return confirmError
	}
	if deleteError := apiClient.DeletePipelineSchedule(command.Context(), selector, scheduleID); deleteError != nil {
		return deleteError
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Schedule %s deleted.\n", scheduleID)
	return nil
}
