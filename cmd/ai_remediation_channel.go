package cmd

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// The approval channel is the one member of the auto-remediation policy a
// token can change: slack_webhook_id, the Slack alert destination the
// "Ankra AI asked to make a change" approval cards post to. The platform's
// route changes that member and nothing else, so these commands cannot widen
// what the AI may do.

const aiRemediationChannelScopeNote = `This changes only where approval cards are posted. Everything else in the
auto-remediation policy (the autonomy level, the per-tool overrides, the
cluster scope) is changed in the portal; 'ankra ai remediation policy' shows
it. Changing the channel needs the ai.manage permission and an organisation
admin.`

var aiRemediationChannelCmd = &cobra.Command{
	Use:   "channel",
	Short: "Show or change the Slack destination Ankra AI's approval cards post to",
	Long: `Show the Slack alert destination where approval cards are posted: the
"Ankra AI asked to make a change" messages a person approves or denies.

With no channel set, no card is posted to Slack and an approval waits in
"Needs you" in the portal.

'set' points the cards at a Slack alert destination and 'clear' stops posting
them to Slack.

` + aiRemediationChannelScopeNote,
	Example: `  ankra ai remediation channel
  ankra ai remediation channel set ops-slack
  ankra ai remediation channel clear`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		policy, readError := apiClient.GetAIRemediationPolicy()
		if readError != nil {
			return aiRemediationPolicyReadError(readError)
		}
		view := aiRemediationChannelView{SlackWebhookID: policy.SlackWebhookID, Policy: *policy}
		unknownID := false
		if webhookID := aiRemediationChannelID(policy); webhookID != "" {
			destinations, listError := listAllAlertDestinations()
			switch {
			case listError != nil:
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
					"Warning: the destination is shown by id only: %v\n", listError)
			default:
				if destination, found := alertDestinationWithID(destinations, webhookID); found {
					view.Destination = newAIRemediationChannelDestination(destination)
				} else {
					unknownID = true
				}
			}
		}
		if rendered, renderError := renderStructured(cmd, view); rendered || renderError != nil {
			return renderError
		}
		out := cmd.OutOrStdout()
		switch {
		case view.Destination != nil:
			_, _ = fmt.Fprintf(out, "Approval cards post to %s.\n", describeAIRemediationChannel(view.Destination))
			_, _ = fmt.Fprintf(out, "Destination id: %s\n", view.Destination.ID)
		case aiRemediationChannelID(policy) != "":
			_, _ = fmt.Fprintf(out, "Approval cards post to the Slack alert destination %s.\n", *policy.SlackWebhookID)
			if unknownID {
				_, _ = fmt.Fprintln(out, "No alert destination of this organisation has that id; "+
					"'ankra alerts destinations list' shows the ones it has.")
			}
		default:
			_, _ = fmt.Fprintln(out, aiRemediationNoChannelSentence)
			_, _ = fmt.Fprintln(out, "Post them to Slack with 'ankra ai remediation channel set <destination>'.")
		}
		return nil
	},
}

var aiRemediationChannelSetCmd = &cobra.Command{
	Use:   "set <destination>",
	Short: "Post Ankra AI's approval cards to a Slack alert destination",
	Long: `Post approval cards to a Slack alert destination: the "Ankra AI asked to make
a change" messages a person approves or denies.

<destination> is an alert destination's id or its name, as 'ankra alerts
destinations list' shows them. Only Slack destinations qualify: a Teams,
Discord, PagerDuty or custom webhook destination is refused before anything
is changed, and so is a name that matches no destination or more than one.

` + aiRemediationChannelScopeNote,
	Example: `  ankra ai remediation channel set ops-slack
  ankra ai remediation channel set 0b7c4d94-5f6a-4b8c-9d0e-1f2a3b4c5d6e --reason "approvals move to #platform-oncall"
  ankra ai remediation channel set ops-slack -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		destination, resolveError := resolveAIRemediationChannelDestination(args[0], cmd.ErrOrStderr())
		if resolveError != nil {
			return resolveError
		}
		reason, _ := cmd.Flags().GetString("reason")
		webhookID := destination.ID
		policy, setError := apiClient.SetAIRemediationSlackWebhook(&webhookID, strings.TrimSpace(reason))
		if setError != nil {
			return aiRemediationChannelWriteError(setError)
		}
		if answered := aiRemediationChannelID(policy); answered != destination.ID {
			return fmt.Errorf("the platform accepted the change but answers the approval channel as %q, not %q; "+
				"check it with 'ankra ai remediation channel'", answered, destination.ID)
		}
		view := aiRemediationChannelView{
			SlackWebhookID: policy.SlackWebhookID,
			Destination:    newAIRemediationChannelDestination(destination),
			Policy:         *policy,
		}
		if rendered, renderError := renderStructured(cmd, view); rendered || renderError != nil {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Approval cards now post to %s.\n", describeAIRemediationChannel(view.Destination))
		_, _ = fmt.Fprintln(out, aiRemediationChannelOnlyChangeSentence)
		return nil
	},
}

var aiRemediationChannelClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Stop posting Ankra AI's approval cards to Slack",
	Long: `Stop posting approval cards to Slack. When Ankra AI asks to make a change,
the request then waits only in "Needs you" in the portal, with no Slack card.

Asks first; --yes skips the question, and without it a non-interactive run is
cancelled.

` + aiRemediationChannelScopeNote,
	Example: `  ankra ai remediation channel clear
  ankra ai remediation channel clear --yes --reason "the approvals channel was archived"`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		yes, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			"Stop posting Ankra AI's approval cards to Slack? Approvals will wait only in \"Needs you\" in the portal. [y/N]: ",
			yes); confirmError != nil {
			return confirmError
		}
		reason, _ := cmd.Flags().GetString("reason")
		policy, setError := apiClient.SetAIRemediationSlackWebhook(nil, strings.TrimSpace(reason))
		if setError != nil {
			return aiRemediationChannelWriteError(setError)
		}
		if answered := aiRemediationChannelID(policy); answered != "" {
			return fmt.Errorf("the platform accepted the change but still answers the approval channel as %q; "+
				"check it with 'ankra ai remediation channel'", answered)
		}
		view := aiRemediationChannelView{SlackWebhookID: policy.SlackWebhookID, Policy: *policy}
		if rendered, renderError := renderStructured(cmd, view); rendered || renderError != nil {
			return renderError
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintln(out, "Approval cards are no longer posted to Slack. When Ankra AI asks to make a change, "+
			"the request waits in \"Needs you\" in the portal.")
		_, _ = fmt.Fprintln(out, aiRemediationChannelOnlyChangeSentence)
		return nil
	},
}

const (
	aiRemediationNoChannelSentence = "Approval cards are not posted to Slack: when Ankra AI asks to make a change, " +
		"the request waits in \"Needs you\" in the portal."
	aiRemediationChannelOnlyChangeSentence = "Only the approval channel changed: the autonomy level, the tools and " +
		"the cluster scope are changed in the portal ('ankra ai remediation policy' shows them)."
)

// aiRemediationChannelView is the -o json|yaml document of the channel
// commands: the channel id, the destination it names when the CLI could name
// it (null when no channel is set or the id matches no destination), and the
// whole policy as the platform answered it.
type aiRemediationChannelView struct {
	SlackWebhookID *string                          `json:"slack_webhook_id" yaml:"slack_webhook_id"`
	Destination    *aiRemediationChannelDestination `json:"destination" yaml:"destination"`
	Policy         client.AIRemediationPolicy       `json:"policy" yaml:"policy"`
}

// aiRemediationChannelDestination is the part of an alert destination that
// says where the cards land. The masked webhook URL is left out: it names
// nothing a reader can use.
type aiRemediationChannelDestination struct {
	ID              string  `json:"id" yaml:"id"`
	Name            string  `json:"name" yaml:"name"`
	IntegrationType string  `json:"integration_type" yaml:"integration_type"`
	ChannelID       *string `json:"channel_id" yaml:"channel_id"`
	ChannelName     *string `json:"channel_name" yaml:"channel_name"`
	Enabled         bool    `json:"enabled" yaml:"enabled"`
}

func newAIRemediationChannelDestination(destination client.AlertDestination) *aiRemediationChannelDestination {
	return &aiRemediationChannelDestination{
		ID:              destination.ID,
		Name:            destination.Name,
		IntegrationType: destination.IntegrationType,
		ChannelID:       destination.ChannelID,
		ChannelName:     destination.ChannelName,
		Enabled:         destination.Enabled,
	}
}

// aiRemediationChannelID is the policy's channel id, "" when none is set.
func aiRemediationChannelID(policy *client.AIRemediationPolicy) string {
	if policy == nil || policy.SlackWebhookID == nil {
		return ""
	}
	return strings.TrimSpace(*policy.SlackWebhookID)
}

// describeAIRemediationChannel names a destination and where in Slack it
// posts: the channel the Ankra bot posts to, or, for an incoming webhook, the
// channel the webhook was made for, which the platform does not record.
func describeAIRemediationChannel(destination *aiRemediationChannelDestination) string {
	if strings.TrimSpace(destination.Name) == "" {
		return fmt.Sprintf("alert destination %s (not in the list this token can read)", destination.ID)
	}
	described := fmt.Sprintf("%s (%s)", destination.Name, aiRemediationChannelTarget(destination.ChannelName, destination.ChannelID))
	if !destination.Enabled {
		described += ", which is disabled: no card arrives until it is enabled"
	}
	return described
}

func aiRemediationChannelTarget(channelName *string, channelID *string) string {
	if channelName != nil && strings.TrimSpace(*channelName) != "" {
		name := strings.TrimSpace(*channelName)
		if !strings.HasPrefix(name, "#") {
			name = "#" + name
		}
		return "channel " + name
	}
	if channelID != nil && strings.TrimSpace(*channelID) != "" {
		return "channel " + strings.TrimSpace(*channelID)
	}
	return "a Slack incoming webhook, posting to the channel it was made for"
}

// aiRemediationChannelWriteError says what a failed channel write means. A
// platform without the route is an error of its own, not exit 3: a not-found
// code would read as "that destination does not exist". The platform's own
// refusals (403 for a token without ai.manage or a holder who is not an
// organisation admin, 404 for an id that is not one of its Slack
// destinations, 422) keep their detail and their exit code.
func aiRemediationChannelWriteError(writeError error) error {
	if errors.Is(writeError, client.ErrAIRemediationChannelRouteMissing) {
		return withExitCode(exitError, writeError)
	}
	return fmt.Errorf("changing the approval channel: %w", writeError)
}

// aiRemediationChannelDestinationPages bounds the destination listing, so a
// platform that misreports its page count cannot keep the CLI paging forever.
const aiRemediationChannelDestinationPages = 100

// listAllAlertDestinations reads every alert destination of the
// organisation, 100 to a page.
func listAllAlertDestinations() ([]client.AlertDestination, error) {
	destinations := []client.AlertDestination{}
	for page := 1; page <= aiRemediationChannelDestinationPages; page++ {
		list, listError := apiClient.ListAlertDestinations(client.ListAlertDestinationsOptions{Page: page, PageSize: 100})
		if listError != nil {
			return nil, fmt.Errorf("listing alert destinations: %w", listError)
		}
		destinations = append(destinations, list.Items...)
		if page >= list.Pagination.TotalPages || len(list.Items) == 0 {
			return destinations, nil
		}
	}
	return nil, fmt.Errorf("listing alert destinations: stopped after %d pages without reaching the last one",
		aiRemediationChannelDestinationPages)
}

func alertDestinationWithID(destinations []client.AlertDestination, id string) (client.AlertDestination, bool) {
	for _, destination := range destinations {
		if strings.EqualFold(destination.ID, id) {
			return destination, true
		}
	}
	return client.AlertDestination{}, false
}

func isSlackAlertDestination(destination client.AlertDestination) bool {
	return strings.EqualFold(strings.TrimSpace(destination.IntegrationType), "slack")
}

// resolveAIRemediationChannelDestination turns the set argument into the
// alert destination to send: an id first, then an exact name, then a name that
// differs only in case. No match, several matches and a destination whose type
// is reported and is not Slack are refused here, before anything is sent.
//
// An argument that is an id never depends on the list: when the token cannot
// list destinations, or the id is not in the list, the id is sent as given and
// the platform's own check (a 404 for anything that is not one of the
// organisation's Slack destinations) decides. A destination with no reported
// type is sent too, for the same check. A disabled destination is accepted,
// with a warning on warn, because the channel may be set before it is enabled.
func resolveAIRemediationChannelDestination(argument string, warn io.Writer) (client.AlertDestination, error) {
	wanted := strings.TrimSpace(argument)
	if wanted == "" {
		return client.AlertDestination{}, withExitCode(exitUsage,
			errors.New("name the alert destination by its id or its name"))
	}
	_, idParseError := uuid.Parse(wanted)
	isID := idParseError == nil
	destinations, listError := listAllAlertDestinations()
	if listError != nil {
		if !isID {
			return client.AlertDestination{}, listError
		}
		_, _ = fmt.Fprintf(warn, "Warning: the alert destinations could not be listed (%v); "+
			"sending %s as given, and the platform checks that it is a Slack destination.\n", listError, wanted)
		return client.AlertDestination{ID: wanted}, nil
	}
	destination, found := alertDestinationWithID(destinations, wanted)
	if !found && isID {
		return client.AlertDestination{ID: wanted}, nil
	}
	if !found {
		var exact, folded []client.AlertDestination
		for _, candidate := range destinations {
			switch {
			case candidate.Name == wanted:
				exact = append(exact, candidate)
			case strings.EqualFold(candidate.Name, wanted):
				folded = append(folded, candidate)
			}
		}
		matches := exact
		if len(matches) == 0 {
			matches = folded
		}
		switch len(matches) {
		case 0:
			return client.AlertDestination{}, withExitCode(exitNotFound, fmt.Errorf(
				"no alert destination has the id or name %q.\n%s", wanted, slackAlertDestinationsList(destinations)))
		case 1:
			destination = matches[0]
		default:
			return client.AlertDestination{}, withExitCode(exitUsage, fmt.Errorf(
				"%d alert destinations are named %q; name the one you mean by its id:\n%s",
				len(matches), wanted, alertDestinationLines(matches)))
		}
	}
	if kind := strings.TrimSpace(destination.IntegrationType); kind != "" && !strings.EqualFold(kind, "slack") {
		return client.AlertDestination{}, withExitCode(exitUsage, fmt.Errorf(
			"alert destination %q (%s) is not a Slack destination (its type is %s), and approval cards post only to Slack.\n%s",
			destination.Name, destination.ID, kind, slackAlertDestinationsList(destinations)))
	}
	if !destination.Enabled {
		_, _ = fmt.Fprintf(warn, "Warning: alert destination %q is disabled, so no approval card reaches Slack "+
			"until it is enabled ('ankra alerts destinations update %s --enabled').\n", destination.Name, destination.ID)
	}
	return destination, nil
}

// slackAlertDestinationsList is the list a refusal ends with: the Slack
// destinations the set command would take.
func slackAlertDestinationsList(destinations []client.AlertDestination) string {
	slack := []client.AlertDestination{}
	for _, destination := range destinations {
		if isSlackAlertDestination(destination) {
			slack = append(slack, destination)
		}
	}
	if len(slack) == 0 {
		return "This organisation has no Slack alert destination: create one with 'ankra alerts destinations create'."
	}
	return "Slack alert destinations:\n" + alertDestinationLines(slack)
}

func alertDestinationLines(destinations []client.AlertDestination) string {
	var builder strings.Builder
	for index, destination := range destinations {
		if index > 0 {
			builder.WriteString("\n")
		}
		_, _ = fmt.Fprintf(&builder, "  %s  %s  (%s)", destination.Name, destination.ID,
			aiRemediationChannelTarget(destination.ChannelName, destination.ChannelID))
	}
	return builder.String()
}

func init() {
	aiRemediationChannelSetCmd.Flags().String("reason", "", "Why the channel changes; the platform records it with the change")
	aiRemediationChannelClearCmd.Flags().String("reason", "", "Why the channel changes; the platform records it with the change")
	aiRemediationChannelClearCmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(aiRemediationChannelCmd, aiRemediationChannelSetCmd, aiRemediationChannelClearCmd)
	aiRemediationChannelCmd.AddCommand(aiRemediationChannelSetCmd, aiRemediationChannelClearCmd)
	aiRemediationCmd.AddCommand(aiRemediationChannelCmd)
}
