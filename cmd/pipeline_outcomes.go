package cmd

// Pipeline outcomes (ankra-ynsxc7.3): how the pipeline runs of one repository,
// or of every repository the caller may see, concluded over the last 24
// hours, 7 days or 30 days. The words and hints are the web app's
// (src/features/pipelines/pipelineOutcomesView.ts in ankra-frontend), so the
// terminal and the Pipelines page say the same thing about the same runs.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

// pipelineOutcomeWindows are the windows the platform accepts, in the order
// the help lists them.
var pipelineOutcomeWindows = []string{"24h", "7d", "30d"}

var pipelineOutcomeWindowLabels = map[string]string{
	"24h": "24 hours",
	"7d":  "7 days",
	"30d": "30 days",
}

const (
	// pipelineOutcomeLongQueueSeconds is the 95th-percentile wait past which
	// runs read as waiting for CI capacity, not for their turn.
	pipelineOutcomeLongQueueSeconds = 10 * 60
	// pipelineOutcomePatternRuns is the fewest decisive runs that say enough
	// about a repository to call a pattern.
	pipelineOutcomePatternRuns = 3
	pipelineOutcomeHintWidth   = 50
)

func newPipelineOutcomesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "outcomes",
		Short: "Show how pipeline runs concluded over the last 24 hours, 7 days or 30 days",
		Long: `Show how pipeline runs concluded over the last 24 hours, 7 days or 30 days:
for one pipeline with --application or --repository, or for every repository
you may see with neither (only a project's repositories for a project-scoped
token).

Runs are counted by outcome: succeeded, failed, timed out, not run by Ankra,
cancelled and skipped. "Not run by Ankra" (infra_error) is Ankra failing to
run the pipeline, a platform problem, not your pipeline failing. The
unsuccessful share is failed, timed out and not run by Ankra over the runs
that reached a result; cancelled and skipped runs reached none, and when no
run did the share is not shown rather than printed as 0 %.

The organisation view lists every repository, most unsuccessful runs first,
with the 95th percentile of how long its runs waited to start and ran ("not
known" when no run in the window started) and what to look at first when its
runs show a pattern.

One pipeline's view also names the stage that decides how long its
successful runs take, when one does: the stage on the critical path of at
least half the runs it ran in, read over the newest 200 successful runs of
the last 7 days whatever --window says, and at least 20 of them, with how
much sooner those runs would end without it, what holds it back (waiting to
start, its CPU limit, its memory limit, or its own work) and, where you can
make one, the change to make in .ankra/pipeline.yaml. A wait on Ankra's side
is said to be Ankra's, with no change asked of you, and a stage you cannot
change there, such as a build on Ankra's builders, is named with no change.
Nothing is printed when no single stage stands out or there are too few runs.

-o json and -o yaml print the platform's answer as it sent it, with a bucket
per 30 minutes, 3 hours or 12 hours.`,
		Example: `  # Every repository over the last 24 hours
  ankra pipeline outcomes

  # One application's pipeline over the last 7 days
  ankra pipeline outcomes --application my-app --window 7d

  # The organisation over the last 30 days, as JSON
  ankra pipeline outcomes --window 30d -o json`,
		Args: cobra.NoArgs,
		RunE: runPipelineOutcomes,
	}
	registerPipelineSelectorFlags(command)
	command.Flags().String("window", "24h", "How far back to count: 24h, 7d or 30d")
	registerStructuredOutputFlags(command)
	return command
}

func runPipelineOutcomes(command *cobra.Command, _ []string) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	window, _ := command.Flags().GetString("window")
	window = strings.TrimSpace(window)
	if _, isKnown := pipelineOutcomeWindowLabels[window]; !isKnown {
		return withExitCode(exitUsage, fmt.Errorf("--window must be one of %s, got %q",
			strings.Join(pipelineOutcomeWindows, ", "), window))
	}
	// As with `pipeline time-saved`, neither flag reads the organisation:
	// this command does not infer a pipeline from the working directory.
	selector := client.PipelineSelector{}
	applicationReference, _ := command.Flags().GetString("application")
	repositoryID, _ := command.Flags().GetString("repository")
	if strings.TrimSpace(applicationReference) != "" || strings.TrimSpace(repositoryID) != "" {
		resolved, selectorError := resolvePipelineSelector(command)
		if selectorError != nil {
			return selectorError
		}
		selector = resolved
	}
	history, readError := apiClient.GetPipelineOutcomeHistory(command.Context(), selector, window)
	if readError != nil {
		if errors.Is(readError, client.ErrPipelineOutcomesUnavailable) {
			if isPipelineOutcomeOrganisation(selector) {
				return withExitCode(exitNotFound, errors.New("this platform does not report pipeline outcomes yet"))
			}
			return withExitCode(exitNotFound, errors.New("no pipeline outcomes to show: the repository or application "+
				"is not one you can see here, the application has no pipeline repository, or this platform does not "+
				"report pipeline outcomes yet"))
		}
		return readError
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, history)
	}
	printPipelineOutcomes(command.OutOrStdout(), *history, selector)
	return nil
}

func isPipelineOutcomeOrganisation(selector client.PipelineSelector) bool {
	return selector.RepositoryID == "" && selector.ApplicationID == ""
}

// printPipelineOutcomes writes the summary line and, for the organisation, a
// row per repository; for one pipeline, its percentiles and hint.
func printPipelineOutcomes(out io.Writer, history client.PipelineOutcomeHistory,
	selector client.PipelineSelector) {
	_, _ = fmt.Fprintln(out, pipelineOutcomeSummary(history))
	if history.Totals.Runs == 0 {
		return
	}
	if isPipelineOutcomeOrganisation(selector) {
		if len(history.Repositories) > 0 {
			_, _ = fmt.Fprintln(out)
			renderPipelineOutcomeRepositoryTable(out, history.Repositories)
		}
		return
	}
	for _, repository := range history.Repositories {
		_, _ = fmt.Fprintf(out, "\nWait to start (p95): %s\nRun time (p95): %s\n",
			describePipelineOutcomeSeconds(repository.P95QueueSeconds),
			describePipelineOutcomeSeconds(repository.P95DurationSeconds))
		if hint := pipelineOutcomeRepositoryHint(repository); hint != "" {
			_, _ = fmt.Fprintf(out, "Hint: %s\n", hint)
		}
	}
	if holdup := pipelineOutcomeHoldupLine(history.Holdup); holdup != "" {
		_, _ = fmt.Fprintf(out, "Holdup: %s\n", holdup)
	}
}

// pipelineOutcomeHoldupLine is the platform's finding and advice about the
// stage that decides how long the runs take, and empty when the platform
// named no stage: too few runs, no clear stage, a read that failed, or a
// platform that predates the field. Each of those says nothing about the
// runs, so none of them is printed as if it did.
func pipelineOutcomeHoldupLine(holdup *client.PipelineOutcomeHoldup) string {
	if holdup == nil || holdup.Standing != client.PipelineHoldupFound || holdup.Finding == nil {
		return ""
	}
	line := strings.TrimSpace(*holdup.Finding)
	if holdup.Advice != nil && strings.TrimSpace(*holdup.Advice) != "" {
		line += " " + strings.TrimSpace(*holdup.Advice)
	}
	return line
}

// pipelineOutcomeSummary is "12 runs finished in the last 7 days: 9
// succeeded, 2 failed, 1 not run by Ankra. 25 % of the runs that reached a
// result were unsuccessful."
func pipelineOutcomeSummary(history client.PipelineOutcomeHistory) string {
	span := pipelineOutcomeWindowLabels[history.Window]
	if span == "" {
		span = history.Window
	}
	totals := history.Totals
	if totals.Runs == 0 {
		return fmt.Sprintf("No pipeline run finished in the last %s.", span)
	}
	summary := fmt.Sprintf("%d %s finished in the last %s: %s.", totals.Runs, pluralRuns(totals.Runs), span,
		pipelineOutcomeWords(totals))
	if rate, isKnown := totals.UnsuccessfulPercent(); isKnown {
		summary += fmt.Sprintf(" %s of the runs that reached a result were unsuccessful.", formatOutcomePercent(rate))
	}
	return summary
}

// pipelineOutcomeWords names every outcome that occurred, in the web app's
// order: "9 succeeded, 2 failed, 1 not run by Ankra".
func pipelineOutcomeWords(counts client.PipelineOutcomeCounts) string {
	var parts []string
	for _, outcome := range []struct {
		count int
		label string
	}{
		{counts.Succeeded, "succeeded"},
		{counts.Failed, "failed"},
		{counts.TimedOut, "timed out"},
		{counts.InfraError, "not run by Ankra"},
		{counts.Cancelled, "cancelled"},
		{counts.Skipped, "skipped"},
	} {
		if outcome.count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", outcome.count, outcome.label))
		}
	}
	return strings.Join(parts, ", ")
}

func renderPipelineOutcomeRepositoryTable(out io.Writer, repositories []client.PipelineOutcomeRepository) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"REPOSITORY", "RUNS", "RESULT", "P95 WAIT", "P95 RUN TIME", "HINT"})
	writer.SetColumnConfigs([]table.ColumnConfig{{Name: "HINT", WidthMax: pipelineOutcomeHintWidth,
		WidthMaxEnforcer: text.WrapSoft}})
	for _, repository := range repositories {
		name := repository.FullName
		if strings.TrimSpace(name) == "" {
			name = repository.RepositoryID
		}
		hint := pipelineOutcomeRepositoryHint(repository)
		if hint == "" {
			hint = "-"
		}
		writer.AppendRow(table.Row{
			name,
			repository.Runs,
			pipelineOutcomeResult(repository.PipelineOutcomeCounts),
			describePipelineOutcomeSeconds(repository.P95QueueSeconds),
			describePipelineOutcomeSeconds(repository.P95DurationSeconds),
			hint,
		})
	}
	writer.Render()
}

// pipelineOutcomeResult is "25 % unsuccessful", or "no result yet" when no
// run reached a verdict.
func pipelineOutcomeResult(counts client.PipelineOutcomeCounts) string {
	rate, isKnown := counts.UnsuccessfulPercent()
	if !isKnown {
		return "no result yet"
	}
	return formatOutcomePercent(rate) + " unsuccessful"
}

// pipelineOutcomeRepositoryHint is what a repository's runs suggest, the most
// specific pattern first: every run failing is a broken pipeline or setting,
// timeouts a hanging stage or a short timeout, runs Ankra could not start a
// platform problem the person did not cause, and a long wait to start a CI
// cluster without enough slots. It is empty when nothing stands out.
func pipelineOutcomeRepositoryHint(repository client.PipelineOutcomeRepository) string {
	decisive := repository.Decisive()
	switch {
	case decisive >= pipelineOutcomePatternRuns && repository.Succeeded == 0 && repository.Failed > 0:
		return "No run succeeded. The pipeline definition, a secret or a setting it needs may be wrong."
	case repository.TimedOut >= 2 && repository.TimedOut*4 >= decisive:
		return "Runs keep timing out. A stage may hang, or its timeout may be too short for what it does."
	case repository.InfraError > 0:
		return fmt.Sprintf("Ankra could not run %d %s. That is a platform problem, not your pipeline.",
			repository.InfraError, pluralRuns(repository.InfraError))
	case repository.P95QueueSeconds != nil && *repository.P95QueueSeconds > pipelineOutcomeLongQueueSeconds:
		return "Runs wait a long time to start. The CI cluster may need more build slots."
	default:
		return ""
	}
}

// describePipelineOutcomeSeconds is "45 s", "4 min" or "1.5 h", and "not
// known" for a percentile the platform could not take, never 0.
func describePipelineOutcomeSeconds(seconds *int64) string {
	if seconds == nil {
		return "not known"
	}
	value := float64(*seconds)
	if value < 60 {
		return fmt.Sprintf("%d s", int64(math.Round(value)))
	}
	// The unit follows the rounded figure, so 3590 s is "1 h", never "60 min".
	if minutes := math.Round(value / 60); minutes < 60 {
		return fmt.Sprintf("%d min", int64(minutes))
	}
	return strconv.FormatFloat(math.Round(value/360)/10, 'f', -1, 64) + " h"
}

// formatOutcomePercent is "25 %", or "2.5 %" below ten so a small share is
// not rounded away.
func formatOutcomePercent(value float64) string {
	// The precision follows the rounded figure, so 9.96 is "10 %", never "10.0 %".
	if tenths := math.Round(value*10) / 10; tenths > 0 && tenths < 10 {
		return fmt.Sprintf("%.1f %%", tenths)
	}
	return fmt.Sprintf("%d %%", int64(math.Round(value)))
}
