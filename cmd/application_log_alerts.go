package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"ankra/internal/client"
)

// A log alert is an application alert whose condition counts log lines. It
// uses the same routes as a metric alert, so 'create' and 'update' take it as
// --metric log_lines with the search in the --log-* flags.

const (
	applicationLogAlertConditionType = "app_log"
	applicationLogAlertMetric        = "log_lines"
	// applicationLogAlertWindowMinutes is the one window the platform counts.
	applicationLogAlertWindowMinutes = 5
	applicationLogAlertDefaultSource = "ankra_hosted"
	// applicationAlertPreviewTimeout is above the 30 seconds the platform
	// gives the log store.
	applicationAlertPreviewTimeout = time.Minute
)

const applicationLogAlertHelp = `A log alert counts log lines instead: --metric log_lines fires when more
than --threshold lines of the last five minutes match the search. Leave
--hold-minutes out, the five minutes are its hold. The search is

  --log-words     the words a line must hold (any line without it)
  --log-level     only these levels: error, warn, info, debug, other
  --log-exclude   leave out lines that hold these words (repeat for more)
  --log-exclude-level   leave out these levels
  --log-source    the log store to count in: ankra_hosted (the default) or
                  connected, the store you connected to the cluster

'ankra application alerts preview' says how often such an alert would have
fired in the last 7 days.`

var applicationLogAlertFlagNames = []string{"log-words", "log-level", "log-exclude", "log-exclude-level", "log-source"}

func registerApplicationLogAlertFlags(flags *pflag.FlagSet) {
	flags.String("log-words", "", "With --metric log_lines: the words a line must hold; without it, any line")
	flags.StringSlice("log-level", nil, "With --metric log_lines: only these levels, separated by commas: error, warn, info, debug, other")
	flags.StringArray("log-exclude", nil, "With --metric log_lines: leave out lines that hold these words (repeat for more)")
	flags.StringSlice("log-exclude-level", nil, "With --metric log_lines: leave out these levels, separated by commas")
	flags.String("log-source", "", "With --metric log_lines: the log store to count in, ankra_hosted (the default) or connected")
}

func applyApplicationLogSearchFlags(flags *pflag.FlagSet, search *client.ApplicationAlertLogSearch) {
	if flags.Changed("log-words") {
		words, _ := flags.GetString("log-words")
		search.Words = strings.TrimSpace(words)
	}
	if flags.Changed("log-level") {
		levels, _ := flags.GetStringSlice("log-level")
		search.Levels = trimmedValues(levels)
	}
	if flags.Changed("log-exclude") {
		words, _ := flags.GetStringArray("log-exclude")
		search.Exclude.Words = trimmedValues(words)
	}
	if flags.Changed("log-exclude-level") {
		levels, _ := flags.GetStringSlice("log-exclude-level")
		search.Exclude.Levels = trimmedValues(levels)
	}
	if flags.Changed("log-source") {
		source, _ := flags.GetString("log-source")
		search.Source = strings.TrimSpace(source)
	}
}

func newApplicationLogAlertCondition() client.ApplicationAlertCondition {
	window := applicationLogAlertWindowMinutes
	return client.ApplicationAlertCondition{
		ConditionType: applicationLogAlertConditionType,
		Metric:        applicationLogAlertMetric,
		WindowMinutes: &window,
		Search: &client.ApplicationAlertLogSearch{
			Levels:  []string{},
			Exclude: client.ApplicationAlertLogExclusion{Levels: []string{}, Words: []string{}},
			Source:  applicationLogAlertDefaultSource,
		},
	}
}

// applicationAlertConditionFromFlags is the condition the flags ask for,
// starting from current: the stored condition on an update, the zero value on
// a create. Going between a metric and log lines starts over, because neither
// one's threshold means anything to the other.
func applicationAlertConditionFromFlags(flags *pflag.FlagSet, current client.ApplicationAlertCondition) (client.ApplicationAlertCondition, error) {
	condition := current
	if flags.Changed("metric") {
		metric, _ := flags.GetString("metric")
		condition.Metric = strings.TrimSpace(metric)
	}
	isLog := condition.Metric == applicationLogAlertMetric
	wasLog := current.ConditionType == applicationLogAlertConditionType
	startsOver := isLog != wasLog || current.ConditionType == ""
	if startsOver && !flags.Changed("threshold") {
		return condition, withExitCode(exitUsage, fmt.Errorf("--threshold is required with --metric %s", condition.Metric))
	}

	if !isLog {
		if slices.ContainsFunc(applicationLogAlertFlagNames, flags.Changed) {
			return condition, withExitCode(exitUsage, errors.New("the --log-* flags need --metric log_lines"))
		}
		if startsOver && !flags.Changed("hold-minutes") {
			return condition, withExitCode(exitUsage, fmt.Errorf("--hold-minutes is required with --metric %s", condition.Metric))
		}
		condition.ConditionType = applicationAlertConditionType
		condition.WindowMinutes = nil
		condition.Search = nil
		if flags.Changed("hold-minutes") {
			condition.HoldMinutes, _ = flags.GetInt("hold-minutes")
		}
	} else {
		if holdMinutes, _ := flags.GetInt("hold-minutes"); flags.Changed("hold-minutes") && holdMinutes != 0 {
			return condition, withExitCode(exitUsage, errors.New(
				"--hold-minutes does not go with --metric log_lines: the five minutes it counts are already its hold"))
		}
		if startsOver || condition.Search == nil {
			threshold := condition.Threshold
			condition = newApplicationLogAlertCondition()
			condition.Threshold = threshold
		}
		applyApplicationLogSearchFlags(flags, condition.Search)
	}
	if flags.Changed("threshold") {
		condition.Threshold, _ = flags.GetFloat64("threshold")
	}
	return condition, nil
}

func newApplicationAlertsFiringCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "firing <application>",
		short: "List the alerts firing now that are about an application",
		long: `List the alerts firing now that are about an application: its own, and the
organisation's alerts and Prometheus rules that name it. MATCHED BY says how
an alert was found to be about the application.`,
		example: `  ankra application alerts firing shop
  ankra application alerts firing shop -o json`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, listError := apiClient.ListFiringApplicationAlerts(command.Context(), applicationID)
			if listError != nil {
				return nil, fmt.Errorf("reading the alerts firing now: %w", listError)
			}
			return document, nil
		},
		human: printFiringApplicationAlerts,
	})
}

func printFiringApplicationAlerts(out io.Writer, document json.RawMessage) error {
	var list struct {
		Firing []struct {
			TriggerID      string                               `json:"trigger_id"`
			Name           string                               `json:"name"`
			Summary        *string                              `json:"summary"`
			Severity       string                               `json:"severity"`
			Since          string                               `json:"since"`
			EnvironmentID  *string                              `json:"environment_id"`
			AcknowledgedBy *client.ApplicationAlertAcknowledger `json:"acknowledged_by"`
			MatchedBy      string                               `json:"matched_by"`
		} `json:"firing"`
		Truncated bool `json:"truncated"`
	}
	if decodeError := decodeDocument(document, &list); decodeError != nil {
		return decodeError
	}
	if len(list.Firing) == 0 {
		_, _ = fmt.Fprintln(out, "No alert about this application is firing.")
		return nil
	}
	rows := make([]table.Row, 0, len(list.Firing))
	for _, firing := range list.Firing {
		acknowledged := "-"
		if firing.AcknowledgedBy != nil {
			acknowledged = "yes"
			if name := stringValue(firing.AcknowledgedBy.Name); name != "" {
				acknowledged = name
			}
		}
		rows = append(rows, table.Row{firing.Name, orDash(firing.Severity), applicationAlertMoment(firing.Since),
			orDash(stringValue(firing.Summary)), acknowledged, strings.ReplaceAll(orDash(firing.MatchedBy), "_", " "),
			orDash(stringValue(firing.EnvironmentID)), firing.TriggerID})
	}
	renderRoundedTable(out, table.Row{"Name", "Severity", "Since", "Summary", "Acknowledged by", "Matched by", "Environment", "Firing ID"}, rows)
	if list.Truncated {
		_, _ = fmt.Fprintln(out, "More alerts are firing than are listed here.")
	}
	return nil
}

func newApplicationAlertsPreviewCommand() *cobra.Command {
	previewCommand := newOperationCommand(operationCommand{
		use:   "preview <application>",
		short: "Say how often a log alert would have fired in the last 7 days",
		long: `Say how often a log alert would have fired in the last 7 days, and when.
Nothing is stored and nobody is told.

The search is the one 'ankra application alerts create --metric log_lines'
takes. Only a log alert can be checked this way.`,
		example: `  ankra application alerts preview shop --environment production --threshold 20 \
    --log-words timeout --log-level error`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			flags := command.Flags()
			condition := newApplicationLogAlertCondition()
			condition.Threshold, _ = flags.GetFloat64("threshold")
			applyApplicationLogSearchFlags(flags, condition.Search)
			applicationID, environmentID, resolveError := applicationEnvironmentFromFlag(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			ctx, cancel := context.WithTimeout(command.Context(), applicationAlertPreviewTimeout)
			defer cancel()
			document, previewError := apiClient.PreviewApplicationAlert(ctx, applicationID, environmentID, condition)
			if previewError != nil {
				return nil, fmt.Errorf("checking the alert against the last 7 days: %w", previewError)
			}
			return document, nil
		},
		human: printApplicationAlertPreview,
	})
	flags := previewCommand.Flags()
	flags.String("environment", "", "The environment whose lines to count, by name or id")
	flags.Float64("threshold", 0, "It fires when more lines than this match in five minutes")
	flags.String("log-words", "", "The words a line must hold; without it, any line")
	flags.StringSlice("log-level", nil, "Only these levels, separated by commas: error, warn, info, debug, other")
	flags.StringArray("log-exclude", nil, "Leave out lines that hold these words (repeat for more)")
	flags.StringSlice("log-exclude-level", nil, "Leave out these levels, separated by commas")
	flags.String("log-source", "", "The log store to count in, ankra_hosted (the default) or connected")
	for _, required := range []string{"environment", "threshold"} {
		_ = previewCommand.MarkFlagRequired(required)
	}
	return previewCommand
}

func printApplicationAlertPreview(out io.Writer, document json.RawMessage) error {
	var preview struct {
		CheckedFrom   string  `json:"checked_from"`
		CountedFrom   *string `json:"counted_from"`
		FirstLineDay  *string `json:"first_line_day"`
		KeptDays      *int    `json:"kept_days"`
		WouldHaveTold *int    `json:"would_have_told"`
		Firings       []struct {
			From      string `json:"from"`
			To        string `json:"to"`
			MostLines int64  `json:"most_lines"`
		} `json:"firings"`
		FiringsTruncated *bool `json:"firings_truncated"`
		CouldNotCheck    *struct {
			Sentence string `json:"sentence"`
		} `json:"could_not_check"`
	}
	if decodeError := decodeDocument(document, &preview); decodeError != nil {
		return decodeError
	}
	if preview.CouldNotCheck != nil {
		_, _ = fmt.Fprintln(out, preview.CouldNotCheck.Sentence)
		return nil
	}
	if preview.WouldHaveTold == nil {
		_, _ = fmt.Fprintln(out, "The platform did not say how often the alert would have fired.")
		return nil
	}
	if *preview.WouldHaveTold == 0 {
		_, _ = fmt.Fprintln(out, "This alert would not have fired in the last 7 days.")
	} else {
		_, _ = fmt.Fprintf(out, "This alert would have fired %d time(s) in the last 7 days.\n", *preview.WouldHaveTold)
	}
	if preview.FirstLineDay == nil {
		_, _ = fmt.Fprintln(out, "No log line at all is kept for these 7 days, so this says little.")
	} else if preview.CountedFrom != nil && *preview.CountedFrom != preview.CheckedFrom {
		_, _ = fmt.Fprintf(out, "Some of its logs are kept only since %s.\n", applicationAlertMoment(*preview.CountedFrom))
	}
	if preview.KeptDays != nil && *preview.KeptDays < 7 {
		_, _ = fmt.Fprintf(out, "Log lines are kept for %d day(s), so the days before that were not counted.\n", *preview.KeptDays)
	}
	if len(preview.Firings) == 0 {
		return nil
	}
	rows := make([]table.Row, 0, len(preview.Firings))
	for _, firing := range preview.Firings {
		rows = append(rows, table.Row{applicationAlertMoment(firing.From), applicationAlertMoment(firing.To), firing.MostLines})
	}
	renderRoundedTable(out, table.Row{"From", "To", "Most lines in five minutes"}, rows)
	if preview.FiringsTruncated != nil && *preview.FiringsTruncated {
		_, _ = fmt.Fprintf(out, "Showing the newest %d.\n", len(preview.Firings))
	}
	return nil
}
