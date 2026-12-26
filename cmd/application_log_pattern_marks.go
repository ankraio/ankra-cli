package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The log patterns of one environment that someone marked resolved or
// ignored. A pattern is kept by its exact text, so nothing here trims it.

func newApplicationLogPatternMarksCommand() *cobra.Command {
	marksCommand := &cobra.Command{
		Use:     "log-pattern-marks",
		Aliases: []string{"log-pattern-mark"},
		Short:   "Mark a log pattern of an application resolved or ignored",
		Long: `Mark a log pattern of an application resolved or ignored.

A pattern is the shape a group of log lines share, as the Logs page shows it.
A mark holds for one environment and everyone in the organisation sees it.
The pattern is matched by its exact text, so quote it as it is shown.`,
		Example: `  ankra application log-pattern-marks list shop --environment production
  ankra application log-pattern-marks set shop --environment production \
    --pattern "connection to <*> timed out" --mark resolved`,
	}
	marksCommand.AddCommand(newApplicationLogPatternMarksListCommand(), newApplicationLogPatternMarksSetCommand(),
		newApplicationLogPatternMarksRemoveCommand())
	return marksCommand
}

// applicationAndRequiredEnvironment is applicationEnvironmentFromFlag for a
// command that needs --environment.
func applicationAndRequiredEnvironment(command *cobra.Command, arguments []string) (string, string, error) {
	if environment, _ := command.Flags().GetString("environment"); strings.TrimSpace(environment) == "" {
		return "", "", withExitCode(exitUsage, errors.New("--environment is required: pass its name or id"))
	}
	return applicationEnvironmentFromFlag(command, arguments)
}

func newApplicationLogPatternMarksListCommand() *cobra.Command {
	listCommand := newOperationCommand(operationCommand{
		use:       "list <application>",
		aliases:   []string{"ls"},
		short:     "List the marked log patterns of one environment",
		example:   `  ankra application log-pattern-marks list shop --environment production`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			applicationID, environmentID, resolveError := applicationAndRequiredEnvironment(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, listError := apiClient.ListLogPatternMarks(command.Context(), applicationID, environmentID)
			if listError != nil {
				return nil, fmt.Errorf("reading the marked log patterns: %w", listError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var list struct {
				Marks []applicationLogPatternMark `json:"marks"`
			}
			if decodeError := decodeDocument(document, &list); decodeError != nil {
				return decodeError
			}
			if len(list.Marks) == 0 {
				_, _ = fmt.Fprintln(out, "No log pattern is marked.")
				return nil
			}
			printApplicationLogPatternMarks(out, list.Marks)
			return nil
		},
	})
	listCommand.Flags().String("environment", "", "The environment, by name or id (required)")
	return listCommand
}

type applicationLogPatternMark struct {
	Pattern  string                               `json:"pattern"`
	Mark     string                               `json:"mark"`
	MarkedBy *client.ApplicationAlertAcknowledger `json:"marked_by"`
	MarkedAt string                               `json:"marked_at"`
}

func printApplicationLogPatternMarks(out io.Writer, marks []applicationLogPatternMark) {
	rows := make([]table.Row, 0, len(marks))
	for _, mark := range marks {
		rows = append(rows, table.Row{savedLogSearchPlainWords(mark.Pattern), mark.Mark, personName(mark.MarkedBy), applicationAlertMoment(mark.MarkedAt)})
	}
	renderRoundedTable(out, table.Row{"Pattern", "Mark", "By", "At"}, rows)
}

// logPatternFromFlag reads --pattern as it was typed.
func logPatternFromFlag(command *cobra.Command) (string, error) {
	pattern, _ := command.Flags().GetString("pattern")
	if strings.TrimSpace(pattern) == "" {
		return "", withExitCode(exitUsage, errors.New("--pattern is required: the exact text of the pattern"))
	}
	return pattern, nil
}

func newApplicationLogPatternMarksSetCommand() *cobra.Command {
	setCommand := newOperationCommand(operationCommand{
		use:   "set <application>",
		short: "Mark a log pattern resolved or ignored",
		long: `Mark a log pattern of one environment resolved or ignored. A mark the pattern
already has is replaced.`,
		example: `  ankra application log-pattern-marks set shop --environment production \
    --pattern "connection to <*> timed out" --mark ignored`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			pattern, patternError := logPatternFromFlag(command)
			if patternError != nil {
				return nil, patternError
			}
			mark, _ := command.Flags().GetString("mark")
			if mark != "resolved" && mark != "ignored" {
				return nil, withExitCode(exitUsage, fmt.Errorf("--mark takes resolved or ignored, not %q", mark))
			}
			applicationID, environmentID, resolveError := applicationAndRequiredEnvironment(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, setError := apiClient.SetLogPatternMark(command.Context(), applicationID, environmentID, pattern, mark)
			if setError != nil {
				return nil, fmt.Errorf("marking the log pattern: %w", setError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var mark applicationLogPatternMark
			if decodeError := decodeDocument(document, &mark); decodeError != nil {
				return decodeError
			}
			printApplicationLogPatternMarks(out, []applicationLogPatternMark{mark})
			return nil
		},
	})
	setCommand.Flags().String("environment", "", "The environment, by name or id (required)")
	setCommand.Flags().String("pattern", "", "The exact text of the pattern (required)")
	setCommand.Flags().String("mark", "", "resolved or ignored (required)")
	return setCommand
}

func newApplicationLogPatternMarksRemoveCommand() *cobra.Command {
	removeCommand := newOperationCommand(operationCommand{
		use:     "remove <application>",
		aliases: []string{"unset"},
		short:   "Take the mark off a log pattern",
		example: `  ankra application log-pattern-marks remove shop --environment production \
    --pattern "connection to <*> timed out"`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			pattern, patternError := logPatternFromFlag(command)
			if patternError != nil {
				return nil, patternError
			}
			applicationID, environmentID, resolveError := applicationAndRequiredEnvironment(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			digest := sha256.Sum256([]byte(pattern))
			patternHash := hex.EncodeToString(digest[:])
			if removeError := apiClient.DeleteLogPatternMark(command.Context(), applicationID, environmentID, patternHash); removeError != nil {
				return nil, fmt.Errorf("taking the mark off the log pattern: %w", removeError)
			}
			return acknowledgementDocument(map[string]any{"removed": true, "pattern": pattern, "pattern_hash": patternHash})
		},
		human: func(out io.Writer, _ json.RawMessage) error {
			_, _ = fmt.Fprintln(out, "The pattern is no longer marked.")
			return nil
		},
	})
	removeCommand.Flags().String("environment", "", "The environment, by name or id (required)")
	removeCommand.Flags().String("pattern", "", "The exact text of the pattern (required)")
	return removeCommand
}
