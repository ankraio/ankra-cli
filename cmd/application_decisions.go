package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The decisions an application's setup waits for a person to make: a risk to
// accept, or a value only the customer knows. A value travels inbound only:
// it comes from stdin or a masked prompt, never from an argument, and nothing
// prints it.

const applicationDecisionInputValue = "value"

type applicationDecision struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	State          string `json:"state"`
	Question       string `json:"question"`
	Recommendation struct {
		Choice string `json:"choice"`
		Text   string `json:"text"`
	} `json:"recommendation"`
	SafeDefault string   `json:"safe_default"`
	Gates       []string `json:"gates"`
	AcceptInput string   `json:"accept_input"`
	Effect      string   `json:"effect"`
	Subject     struct {
		Vulnerabilities []struct {
			ID               string `json:"id"`
			Package          string `json:"package"`
			InstalledVersion string `json:"installed_version"`
			FixedVersion     string `json:"fixed_version"`
			Severity         string `json:"severity"`
		} `json:"vulnerabilities"`
		Key string `json:"key"`
	} `json:"subject"`
	Answers []struct {
		Choice     string `json:"choice"`
		AnsweredAt string `json:"answered_at"`
	} `json:"answers"`
}

type applicationDecisionList struct {
	Decisions     []applicationDecision `json:"decisions"`
	InputsNotRead []string              `json:"inputs_not_read"`
	IsTruncated   bool                  `json:"is_truncated"`
}

func newApplicationDecisionsCommand() *cobra.Command {
	decisionsCommand := &cobra.Command{
		Use:     "decisions",
		Aliases: []string{"decision"},
		Short:   "See and answer what an application's setup waits for you to decide",
		Long: `See and answer what an application's setup waits for you to decide: a risk to
accept, such as a vulnerability without a fix, or a value only you know. Each
decision says what Ankra recommends, what holds until you answer, and what
accepting it does.`,
		Example: `  ankra application decisions list shop
  ankra application decisions accept shop 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra application decisions decline shop 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
	}
	decisionsCommand.AddCommand(newApplicationDecisionsListCommand(), newApplicationDecisionsAcceptCommand(),
		newApplicationDecisionsDeclineCommand())
	return decisionsCommand
}

func readApplicationDecisions(command *cobra.Command, applicationID string) (json.RawMessage, error) {
	document, listError := apiClient.ListApplicationDecisions(command.Context(), applicationID)
	if listError != nil {
		return nil, fmt.Errorf("reading the application's decisions: %w", listError)
	}
	return document, nil
}

func newApplicationDecisionsListCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "list <application>",
		aliases:   []string{"ls"},
		short:     "List an application's decisions, open and answered",
		example:   `  ankra application decisions list shop`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			return readApplicationDecisions(command, applicationID)
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var list applicationDecisionList
			if decodeError := decodeDocument(document, &list); decodeError != nil {
				return decodeError
			}
			switch {
			case len(list.Decisions) > 0:
			case len(list.InputsNotRead) > 0:
				_, _ = fmt.Fprintln(out, "No decision was found, but not everything could be read.")
			default:
				_, _ = fmt.Fprintln(out, "Nothing waits for your decision.")
			}
			for _, decision := range list.Decisions {
				printApplicationDecision(out, decision)
			}
			if len(list.InputsNotRead) > 0 {
				_, _ = fmt.Fprintf(out, "Not read, so decisions may be missing: %s.\n",
					strings.ReplaceAll(strings.Join(list.InputsNotRead, ", "), "_", " "))
			}
			if list.IsTruncated {
				_, _ = fmt.Fprintln(out, "There are more decisions than are listed here.")
			}
			return nil
		},
	})
}

func printApplicationDecision(out io.Writer, decision applicationDecision) {
	_, _ = fmt.Fprintf(out, "%s\n", decision.Question)
	_, _ = fmt.Fprintf(out, "  ID:           %s\n", decision.ID)
	_, _ = fmt.Fprintf(out, "  Kind:         %s\n", strings.ReplaceAll(decision.Kind, "_", " "))
	_, _ = fmt.Fprintf(out, "  State:        %s\n", decision.State)
	if decision.Subject.Key != "" {
		_, _ = fmt.Fprintf(out, "  Key:          %s\n", decision.Subject.Key)
	}
	for _, vulnerability := range decision.Subject.Vulnerabilities {
		fixed := "no fix named"
		if vulnerability.FixedVersion != "" {
			fixed = "fixed in " + vulnerability.FixedVersion
		}
		_, _ = fmt.Fprintf(out, "  Finding:      %s %s in %s %s, %s\n", vulnerability.Severity, vulnerability.ID,
			vulnerability.Package, orDash(vulnerability.InstalledVersion), fixed)
	}
	_, _ = fmt.Fprintf(out, "  Recommended:  %s. %s\n", orDash(decision.Recommendation.Choice), decision.Recommendation.Text)
	if decision.State == "open" && len(decision.Gates) > 0 {
		_, _ = fmt.Fprintf(out, "  Holds back:   %s\n", strings.ReplaceAll(strings.Join(decision.Gates, ", "), "_", " "))
		_, _ = fmt.Fprintf(out, "  Until then:   %s\n", orDash(decision.SafeDefault))
	}
	if decision.Effect != "" {
		_, _ = fmt.Fprintf(out, "  Accepting it: %s\n", decision.Effect)
	}
	for _, answer := range decision.Answers {
		_, _ = fmt.Fprintf(out, "  Answered:     %s, %s\n", answer.Choice, applicationAlertMoment(answer.AnsweredAt))
	}
	_, _ = fmt.Fprintln(out)
}

func printAnsweredApplicationDecision(out io.Writer, document json.RawMessage) error {
	var decision applicationDecision
	if decodeError := decodeDocument(document, &decision); decodeError != nil {
		return decodeError
	}
	_, _ = fmt.Fprintf(out, "The decision is %s.\n\n", orDash(decision.State))
	printApplicationDecision(out, decision)
	return nil
}

func newApplicationDecisionsAcceptCommand() *cobra.Command {
	acceptCommand := newOperationCommand(operationCommand{
		use:   "accept <application> <decision-id>",
		short: "Accept a decision, giving the value when it asks for one",
		long: `Accept a decision.

Accepting a risk records it as accepted until its review date, 30 days from
now or --expires-at. The command shows what accepting does and asks first;
--yes skips the question. It needs the security.manage permission.

A decision that asks for a value takes it from a masked prompt, or from stdin
with --value-stdin. There is no flag for the value itself, since it would land
in your shell history, and the value is never printed.`,
		example: `  ankra application decisions accept shop 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra application decisions accept shop 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e --value-stdin < stripe-key.txt`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			decisionID, argumentError := requiredArgument(arguments, 1, "the decision id")
			if argumentError != nil {
				return nil, argumentError
			}
			var answer client.ApplicationDecisionAnswer
			if command.Flags().Changed("expires-at") {
				expiresAtText, _ := command.Flags().GetString("expires-at")
				expiresAt, expiryError := parseSecurityDeadline(expiresAtText)
				if expiryError != nil {
					return nil, expiryError
				}
				if expiresAt == nil {
					return nil, withExitCode(exitUsage, errors.New("--expires-at is empty: pass a date, or leave it out for 30 days from now"))
				}
				formatted := expiresAt.Format(time.RFC3339)
				answer.ExpiresAt = &formatted
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			decision, findError := findApplicationDecision(command, applicationID, decisionID)
			if findError != nil {
				return nil, findError
			}
			if decision.AcceptInput == applicationDecisionInputValue {
				if answer.ExpiresAt != nil {
					return nil, withExitCode(exitUsage, errors.New("--expires-at is for accepting a risk; this decision asks for a value"))
				}
				value, valueError := readSecretFromStdinOrPrompt(command, "value-stdin", "value of "+orDash(decision.Subject.Key))
				if valueError != nil {
					return nil, valueError
				}
				answer.Value = &value
			} else {
				if fromStdin, _ := command.Flags().GetBool("value-stdin"); fromStdin {
					return nil, withExitCode(exitUsage, errors.New("this decision takes no value: leave --value-stdin out"))
				}
				yes, _ := command.Flags().GetBool("yes")
				if !yes {
					printApplicationDecision(command.ErrOrStderr(), decision)
				}
				if confirmError := confirmOrganisationChange(command, decision.Question+" Accepting it: "+orDash(decision.Effect)); confirmError != nil {
					return nil, confirmError
				}
			}
			document, acceptError := apiClient.AcceptApplicationDecision(command.Context(), applicationID, decisionID, answer)
			if acceptError != nil {
				return nil, fmt.Errorf("accepting the decision: %w", acceptError)
			}
			return document, nil
		},
		human: printAnsweredApplicationDecision,
	})
	acceptCommand.Flags().Bool("value-stdin", false, "Read the value a decision asks for from stdin")
	acceptCommand.Flags().String("expires-at", "", "When an accepted risk is reviewed again, as 2027-01-31 or 2027-01-31T12:00:00Z (default 30 days from now)")
	acceptCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt (required when stdin is not a terminal)")
	return acceptCommand
}

func newApplicationDecisionsDeclineCommand() *cobra.Command {
	return newOperationCommand(operationCommand{
		use:   "decline <application> <decision-id>",
		short: "Decline a decision",
		long: `Decline a decision: the risk is not accepted, or no value is given. What the
decision holds back stays held back. You can still accept it later.`,
		example:   `  ankra application decisions decline shop 0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			decisionID, argumentError := requiredArgument(arguments, 1, "the decision id")
			if argumentError != nil {
				return nil, argumentError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, declineError := apiClient.DeclineApplicationDecision(command.Context(), applicationID, decisionID)
			if declineError != nil {
				return nil, fmt.Errorf("declining the decision: %w", declineError)
			}
			return document, nil
		},
		human: printAnsweredApplicationDecision,
	})
}

func findApplicationDecision(command *cobra.Command, applicationID string, decisionID string) (applicationDecision, error) {
	document, readError := readApplicationDecisions(command, applicationID)
	if readError != nil {
		return applicationDecision{}, readError
	}
	var list applicationDecisionList
	if decodeError := decodeDocument(document, &list); decodeError != nil {
		return applicationDecision{}, decodeError
	}
	for _, decision := range list.Decisions {
		if strings.EqualFold(decision.ID, decisionID) {
			return decision, nil
		}
	}
	if len(list.InputsNotRead) > 0 {
		return applicationDecision{}, fmt.Errorf("decision %s was not found, but these could not be read, so it may still exist: %s; try again",
			decisionID, strings.ReplaceAll(strings.Join(list.InputsNotRead, ", "), "_", " "))
	}
	if list.IsTruncated {
		return applicationDecision{}, fmt.Errorf("decision %s is not among the decisions listed, and the application has more than are listed", decisionID)
	}
	return applicationDecision{}, withExitCode(exitNotFound, fmt.Errorf(
		"the application has no decision %s; 'ankra application decisions list' shows them", decisionID))
}
