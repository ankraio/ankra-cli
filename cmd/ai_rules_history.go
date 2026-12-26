package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func newAIRulesCommand() *cobra.Command {
	rulesCommand := &cobra.Command{
		Use:   "rules",
		Short: "See how the organisation's AI rules changed",
		Long: `See how the organisation's AI rules changed: what Ankra AI may do on its own,
its limits, the channels it posts to, its scopes, and when it was paused or
stopped.`,
		Example: "  ankra ai rules history",
	}
	rulesCommand.AddCommand(newAIRulesHistoryCommand())
	return rulesCommand
}

func newAIRulesHistoryCommand() *cobra.Command {
	historyCommand := newOperationCommand(operationCommand{
		use:   "history",
		short: "List every change to the AI rules, newest first",
		long: `List every change to the organisation's AI rules, newest first: what changed,
from what to what, and why. Who made each change is shown to members with the
ai.manage permission.`,
		example: `  ankra ai rules history
  ankra ai rules history --kind rule --kind pause --limit 20
  ankra ai rules history -o json`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			var options client.AIRulesHistoryOptions
			kinds, _ := command.Flags().GetStringSlice("kind")
			options.Kinds = trimmedValues(kinds)
			options.Target, _ = command.Flags().GetString("target")
			options.Cursor, _ = command.Flags().GetString("cursor")
			options.Limit, _ = command.Flags().GetInt("limit")
			document, listError := apiClient.ListAIRulesHistory(command.Context(), options)
			if listError != nil {
				return nil, fmt.Errorf("reading the history of the AI rules: %w", listError)
			}
			return document, nil
		},
		human: printAIRulesHistory,
	})
	historyCommand.Flags().StringSlice("kind", nil, "Only these kinds: rule, limit, channel, scope, pause, stop or standing (repeatable)")
	historyCommand.Flags().String("target", "", "Only changes to this target, as -o json names it")
	historyCommand.Flags().String("cursor", "", "Where the page before stopped")
	historyCommand.Flags().Int("limit", 0, "How many changes to list (1 to 200, 50 when left out)")
	return historyCommand
}

func printAIRulesHistory(out io.Writer, document json.RawMessage) error {
	var page struct {
		Entries []struct {
			At          string          `json:"at"`
			Kind        string          `json:"kind"`
			Target      string          `json:"target"`
			TargetLabel string          `json:"target_label"`
			Field       string          `json:"field"`
			From        json.RawMessage `json:"from"`
			To          json.RawMessage `json:"to"`
			Reason      *string         `json:"reason"`
			Actor       *struct {
				Type  string  `json:"type"`
				Name  *string `json:"name"`
				Email *string `json:"email"`
			} `json:"actor"`
		} `json:"entries"`
		NextCursor *string `json:"next_cursor"`
	}
	if decodeError := decodeDocument(document, &page); decodeError != nil {
		return decodeError
	}
	if len(page.Entries) == 0 {
		_, _ = fmt.Fprintln(out, "No changes to the AI rules match.")
		return nil
	}
	rows := make([]table.Row, 0, len(page.Entries))
	for _, entry := range page.Entries {
		madeBy := "-"
		if entry.Actor != nil {
			madeBy = valueOr(entry.Actor.Name, valueOr(entry.Actor.Email, orDash(entry.Actor.Type)))
		}
		rows = append(rows, table.Row{applicationAlertMoment(entry.At), entry.Kind, valueOrText(entry.TargetLabel, entry.Target), orDash(entry.Field),
			aiRuleValue(entry.From), aiRuleValue(entry.To), madeBy, orDash(stringValue(entry.Reason))})
	}
	renderRoundedTable(out, table.Row{"When", "Kind", "What", "Field", "From", "To", "By", "Reason"}, rows)
	if cursor := stringValue(page.NextCursor); cursor != "" {
		_, _ = fmt.Fprintf(out, "There are more: add --cursor %s\n", cursor)
	}
	return nil
}

// aiRuleValue prints a rule's value: text without its quotes, a dash where the
// change had none, and anything else as the platform wrote it.
func aiRuleValue(value json.RawMessage) string {
	if len(value) == 0 || string(value) == "null" {
		return "-"
	}
	var text string
	if json.Unmarshal(value, &text) == nil {
		return orDash(text)
	}
	return string(value)
}

func init() {
	aiCmd.AddCommand(newAIRulesCommand())
}
