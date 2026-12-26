package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"ankra/internal/client"
)

// newAlertsRulesCommand builds `ankra alerts rules`: the organisation's
// alert definitions, the rules Ankra evaluates and opens incidents from.
func newAlertsRulesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "rules",
		Aliases: []string{"rule"},
		Short:   "Manage alert definitions: list, get, create, update, delete, enable, disable",
		Long: `Manage the organisation's alert definitions: the rules Ankra evaluates
against your clusters and opens incidents from.

Reading needs alerts.read. Creating, editing, deleting and sending a test of
a definition needs alerts.manage; muting one (disable) and re-enabling it
needs alerts.write, the same as acknowledging or snoozing a firing.

  ankra alerts rules list --enabled
  ankra alerts rules create -f alert.yaml
  ankra alerts rules test <alert-id>
  ankra alerts rules disable <alert-id>
  ankra alerts rules delete <alert-id> --yes`,
	}
	command.AddCommand(newAlertsRulesListCommand(), newAlertsRulesGetCommand(), newAlertsRulesCreateCommand(),
		newAlertsRulesUpdateCommand(), newAlertsRulesDeleteCommand(), newAlertsRulesTestCommand(),
		newAlertsRulesSetEnabledCommand(true), newAlertsRulesSetEnabledCommand(false))
	return command
}

func newAlertsRulesListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List alert definitions",
		Long: `List the organisation's alert definitions, 20 per page.

Filter by name with --search, by state with --enabled or --disabled, and by
the rules' --severity, --resource-type or --cluster-id.

  ankra alerts rules list --search disk
  ankra alerts rules list --disabled -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			page, _ := cmd.Flags().GetInt("page")
			pageSize, _ := cmd.Flags().GetInt("page-size")
			search, _ := cmd.Flags().GetString("search")
			severity, _ := cmd.Flags().GetString("severity")
			resourceType, _ := cmd.Flags().GetString("resource-type")
			clusterID, _ := cmd.Flags().GetString("cluster-id")
			list, listError := apiClient.ListAlertRules(client.ListAlertRulesOptions{
				Page:         page,
				PageSize:     pageSize,
				Search:       search,
				Enabled:      enabledFromFlags(cmd),
				Severity:     severity,
				ResourceType: resourceType,
				ClusterID:    clusterID,
			})
			if listError != nil {
				return fmt.Errorf("listing alert definitions: %w", listError)
			}
			if rendered, renderError := renderStructured(cmd, list); rendered || renderError != nil {
				return renderError
			}
			out := cmd.OutOrStdout()
			if len(list.Items) == 0 {
				_, _ = fmt.Fprintln(out, "No alert definitions found.")
				return nil
			}
			writer := table.NewWriter()
			writer.SetOutputMirror(out)
			writer.SetStyle(table.StyleRounded)
			writer.AppendHeader(table.Row{"Name", "ID", "Severity", "Enabled", "Status", "Rules", "Last triggered"})
			for _, alertRule := range list.Items {
				writer.AppendRow(table.Row{alertRule.Name, alertRule.ID, alertRule.Severity, alertRule.Enabled,
					alertRule.Status, alertRule.RuleCount, stringValue(alertRule.LastTriggeredAt)})
			}
			writer.Render()
			_, _ = fmt.Fprintf(out, "\nPage %d of %d (total %d)\n",
				list.Pagination.Page, list.Pagination.TotalPages, list.Pagination.TotalCount)
			return nil
		},
	}
	command.Flags().Int("page", 1, "Page number")
	command.Flags().Int("page-size", 20, "Alert definitions per page (at most 100)")
	command.Flags().String("search", "", "Only definitions whose name contains this text")
	command.Flags().Bool("enabled", false, "Only enabled definitions")
	command.Flags().Bool("disabled", false, "Only muted definitions")
	command.Flags().String("severity", "", "Only definitions with a rule of this severity")
	command.Flags().String("resource-type", "", "Only definitions with a rule on this resource type")
	command.Flags().String("cluster-id", "", "Only definitions whose rules apply to this cluster")
	command.MarkFlagsMutuallyExclusive("enabled", "disabled")
	registerStructuredOutputFlags(command)
	return command
}

func newAlertsRulesGetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "get <alert-id>",
		Short: "Show one alert definition",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			detail, getError := apiClient.GetAlertRule(args[0])
			if getError != nil {
				return fmt.Errorf("getting alert definition: %w", getError)
			}
			if rendered, renderError := renderStructured(cmd, detail); rendered || renderError != nil {
				return renderError
			}
			printAlertRule(cmd.OutOrStdout(), &detail.Item)
			if len(detail.Tickets) > 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Tickets:     %d\n", len(detail.Tickets))
			}
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newAlertsRulesCreateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "create -f <file>",
		Short: "Create an alert definition from a YAML or JSON file",
		Long: `Create an alert definition. The file carries the platform's create body,
in YAML or JSON: name, description, enabled, rules (each with name,
resource_type, conditions, severity and the clusters it applies to) and the
integration_names of the destinations to notify. Pass -f - to read stdin.

A rule watches resource_type cluster (its connection, GitOps sync, metrics
and CVEs) or cluster_resource (the add-ons, manifests and Stacks on its
clusters, named in cluster_resource_types). A metric condition names the
metric in condition_value and the number it is compared with in
threshold_value. Every field and the values each takes:
https://docs.ankra.ai/guides/alerts#rule-file-reference

  name: node-not-ready
  enabled: true
  integration_names: [ops-slack]
  rules:
    - name: a node is not ready
      resource_type: cluster
      all_clusters: true
      severity: critical
      min_failure_duration_minutes: 5
      conditions:
        - condition_type: metric_threshold
          condition_operator: gt
          condition_value: nodes_not_ready
          threshold_value: 0

  ankra alerts rules create -f alert.yaml`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			definition, readError := readAlertRuleDocument(cmd)
			if readError != nil {
				return readError
			}
			if name, _ := definition["name"].(string); strings.TrimSpace(name) == "" {
				return withExitCode(exitUsage, errors.New("the alert definition needs a name"))
			}
			alertRule, createError := apiClient.CreateAlertRule(definition)
			if createError != nil {
				return fmt.Errorf("creating alert definition: %w", createError)
			}
			if rendered, renderError := renderStructured(cmd, alertRule); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Alert definition %q created (%s).\n", alertRule.Name, alertRule.ID)
			return nil
		},
	}
	command.Flags().StringP("file", "f", "", "YAML or JSON file with the alert definition (- reads stdin)")
	_ = command.MarkFlagRequired("file")
	registerStructuredOutputFlags(command)
	return command
}

func newAlertsRulesUpdateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "update <alert-id> -f <file>",
		Short: "Change an alert definition from a YAML or JSON file",
		Long: `Change an alert definition. The file names only the members to change
(name, description, enabled, rules, integration_names); the rest are kept.
A rules member replaces the definition's whole rule set.

  ankra alerts rules update <alert-id> -f changes.yaml`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changes, readError := readAlertRuleDocument(cmd)
			if readError != nil {
				return readError
			}
			if len(changes) == 0 {
				return withExitCode(exitUsage, errors.New("nothing to change: the file names no member"))
			}
			alertRule, updateError := apiClient.UpdateAlertRule(args[0], changes)
			if updateError != nil {
				return fmt.Errorf("updating alert definition: %w", updateError)
			}
			if rendered, renderError := renderStructured(cmd, alertRule); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Alert definition %q updated (%s).\n", alertRule.Name, alertRule.ID)
			return nil
		},
	}
	command.Flags().StringP("file", "f", "", "YAML or JSON file with the members to change (- reads stdin)")
	_ = command.MarkFlagRequired("file")
	registerStructuredOutputFlags(command)
	return command
}

func newAlertsRulesDeleteCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "delete <alert-id>",
		Short: "Delete an alert definition and its rules",
		Long: `Delete an alert definition and its rules. Its incident history stops being
evaluated; to stop it notifying while keeping it, use 'ankra alerts rules
disable' instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			yes, _ := cmd.Flags().GetBool("yes")
			if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
				fmt.Sprintf("Delete alert definition %q and its rules? [y/N]: ", args[0]), yes); confirmError != nil {
				return confirmError
			}
			result, deleteError := apiClient.DeleteAlertRule(args[0])
			if deleteError != nil {
				return fmt.Errorf("deleting alert definition: %w", deleteError)
			}
			if rendered, renderError := renderStructured(cmd, result); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Alert definition %s deleted.\n", args[0])
			return nil
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

// newAlertsRulesTestCommand builds `ankra alerts rules test`: one test of an
// alert, sent to every place the alert sends to, with what each answered.
func newAlertsRulesTestCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "test <alert-id>",
		Short: "Send a test of an alert to the places it sends to",
		Long: `Send a test notification of one alert to every place the alert sends to,
and report what each place answered.

These are real messages: they arrive in the channels and at the receivers
the alert is linked to, marked as a test. The command asks first; pass --yes
to skip the question in a script. Nothing about the alert changes, and no
firing is opened.

Each place gets one line. "accepted" means the place took the message (an
HTTP answer from 200 to 299): it does not show that a person saw it. A place
that is switched off is not sent the test and is listed as such. When a
place did not accept the test, or the alert has no place to send to, the
command exits non-zero so CI can gate on it; the lines are still printed
(or emitted with -o json).

The test is requested once and may take up to two minutes: the places are
sent to one after the other. If the platform's answer does not come, the
command says the test may or may not have been sent, never that it was not.

Sending a test needs alerts.manage.

--last sends nothing: it reads the last test of the alert that Ankra has on
record, with when it was sent, who sent it and what each place answered.
It exits zero whether or not a test is on record, and needs alerts.read.

  ankra alerts rules test <alert-id>
  ankra alerts rules test <alert-id> --yes -o json
  ankra alerts rules test <alert-id> --last`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if isLast, _ := cmd.Flags().GetBool("last"); isLast {
				lastTest, readError := apiClient.GetAlertRuleLastTest(args[0])
				if readError != nil {
					return alertRuleLastTestError(readError)
				}
				return reportAlertRuleLastTest(cmd, lastTest)
			}
			yes, _ := cmd.Flags().GetBool("yes")
			if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
				fmt.Sprintf("Send a test of alert %q to every place it sends to? These are real messages. [y/N]: ", args[0]),
				yes); confirmError != nil {
				return confirmError
			}
			result, testError := apiClient.TestAlertRule(cmd.Context(), args[0])
			if testError != nil {
				return alertRuleTestError(testError)
			}
			return reportAlertRuleTest(cmd, result)
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	command.Flags().Bool("last", false, "Send nothing: read the last test of the alert on record")
	registerStructuredOutputFlags(command)
	return command
}

// alertRuleLastTestError wraps a failed read of an alert's last test. A
// platform that keeps no tests has no such read and answers the router's own
// 404 or 405: that is said plainly, and never as "no test on record".
func alertRuleLastTestError(apiError error) error {
	var unexpected *client.UnexpectedResponseError
	if isRouteAbsent(apiError) ||
		(errors.As(apiError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed) {
		return withExitCode(exitError, errors.New(
			"reading the alert's last test: this Ankra platform does not keep alert tests yet, "+
				"so it cannot say when this alert was last tested. Try again after the platform is updated"))
	}
	return fmt.Errorf("reading the alert's last test: %w", apiError)
}

// alertRuleNoLastTestNote is what the CLI says when the platform holds no
// test of an alert. It does not say the alert was never tested.
const alertRuleNoLastTestNote = "No test of this alert is on record. A test sent before Ankra kept them is not on record either."

// reportAlertRuleLastTest prints the last test of an alert on record: one
// sentence on when and by whom, then one line for each place, in the words
// the test itself used. Nothing was sent, so a place that did not accept
// that test does not fail this command.
func reportAlertRuleLastTest(cmd *cobra.Command, lastTest *client.AlertRuleLastTest) error {
	rendered, renderError := renderStructured(cmd, lastTest)
	if renderError != nil || rendered {
		return renderError
	}
	out := cmd.OutOrStdout()
	record := lastTest.LastTest
	if record == nil {
		_, _ = fmt.Fprintln(out, alertRuleNoLastTestNote)
		return nil
	}
	sentence := "The last test of this alert on record"
	if testedAt := strings.TrimSpace(record.TestedAt); testedAt != "" {
		sentence += " was sent " + testedAt
	} else {
		sentence += " carries no time"
	}
	if record.TestedByEmail != nil && strings.TrimSpace(*record.TestedByEmail) != "" {
		sentence += " by " + strings.TrimSpace(*record.TestedByEmail)
	}
	_, _ = fmt.Fprintln(out, sentence+".")
	for _, line := range alertRuleTestLines(&client.AlertRuleTestResult{Results: record.Results, Skipped: record.Skipped}) {
		_, _ = fmt.Fprintln(out, line)
	}
	return nil
}

// alertRuleTestError wraps a failed alert test for the terminal. A platform
// from before API tokens could send a test has no such route and answers the
// router's own 404 or 405: that is not "the alert does not exist", so it is
// said plainly and exits 1 rather than the not-found code. An answer that
// never came is said as a test that may or may not have been sent.
func alertRuleTestError(apiError error) error {
	var unconfirmed *client.AlertRuleTestUnconfirmedError
	if errors.As(apiError, &unconfirmed) {
		return withExitCode(exitError, fmt.Errorf(
			"testing alert definition: the result of this test could not be confirmed, so it may or may not have been sent (%w). "+
				"Look in the places the alert sends to before you send another test", unconfirmed.Cause))
	}
	var unexpected *client.UnexpectedResponseError
	if isRouteAbsent(apiError) ||
		(errors.As(apiError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed) {
		return withExitCode(exitError, errors.New(
			"testing alert definition: this Ankra platform does not send an alert test for the CLI yet. "+
				"No test was sent. Send it from the alert's page in the portal, or try again after the platform is updated"))
	}
	return fmt.Errorf("testing alert definition: %w", apiError)
}

// reportAlertRuleTest prints what each place answered to a test of an alert
// and returns an error when the test did not succeed everywhere it was sent,
// so the command exits non-zero. Structured output is written first and
// stays pure.
func reportAlertRuleTest(cmd *cobra.Command, result *client.AlertRuleTestResult) error {
	rendered, renderError := renderStructured(cmd, result)
	if renderError != nil {
		return renderError
	}
	if !rendered {
		out := cmd.OutOrStdout()
		for _, line := range alertRuleTestLines(result) {
			_, _ = fmt.Fprintln(out, line)
		}
		if note := alertRuleTestKeptNote(result); note != "" {
			_, _ = fmt.Fprintln(out, note)
		}
	}
	if len(result.Results) == 0 {
		if len(result.Skipped) > 0 {
			return errors.New("the test was sent nowhere: every place this alert sends to is switched off")
		}
		message := strings.TrimSpace(result.Message)
		if message == "" {
			message = "the alert has no place to send to"
		}
		return fmt.Errorf("the test was sent nowhere: %s", message)
	}
	refused := 0
	for _, outcome := range result.Results {
		if !outcome.Success {
			refused++
		}
	}
	if refused > 0 {
		return fmt.Errorf("%d of %d places did not accept the test", refused, len(result.Results))
	}
	if !result.Success {
		return fmt.Errorf("the platform reported the test as failed: %s", strings.TrimSpace(result.Message))
	}
	return nil
}

// alertRuleTestLines is one line for each place a test names: what it
// answered, or that it was not sent the test. A place that gave no HTTP
// answer is never said to have not received the message.
func alertRuleTestLines(result *client.AlertRuleTestResult) []string {
	lines := make([]string, 0, len(result.Results)+len(result.Skipped))
	for _, outcome := range result.Results {
		name := alertRuleTestPlaceName(outcome.DestinationName, outcome.DestinationID)
		reason := ""
		if outcome.Error != nil {
			reason = strings.TrimSpace(*outcome.Error)
		}
		switch {
		case outcome.Success && outcome.StatusCode != nil:
			lines = append(lines, fmt.Sprintf("%s accepted the test (HTTP %d).", name, *outcome.StatusCode))
		case outcome.Success:
			lines = append(lines, fmt.Sprintf("%s accepted the test.", name))
		case outcome.StatusCode != nil:
			lines = append(lines, fmt.Sprintf("%s did not accept the test (HTTP %d).", name, *outcome.StatusCode))
		case reason != "":
			lines = append(lines, fmt.Sprintf("%s gave no answer: %s. It may or may not have received the test.",
				name, strings.TrimSuffix(reason, ".")))
		default:
			lines = append(lines, fmt.Sprintf("%s gave no answer. It may or may not have received the test.", name))
		}
	}
	for _, skipped := range result.Skipped {
		name := alertRuleTestPlaceName(skipped.DestinationName, skipped.DestinationID)
		if skipped.Reason == alertRuleTestSkipReasonDisabled {
			lines = append(lines, fmt.Sprintf("%s was not sent the test: it is switched off.", name))
			continue
		}
		lines = append(lines, fmt.Sprintf("%s was not sent the test.", name))
	}
	return lines
}

// alertRuleTestSkipReasonDisabled is the platform's reason code for a place
// that is switched off.
const alertRuleTestSkipReasonDisabled = "disabled"

// alertRuleTestPlaceName is the name a place is printed under: the one the
// organisation gave it, or its id when the platform sent no name.
func alertRuleTestPlaceName(name string, id string) string {
	if trimmed := strings.TrimSpace(name); trimmed != "" {
		return trimmed
	}
	return id
}

// alertRuleTestKeptNote says what became of the result, and only when the
// platform said: a platform that keeps no tests sends no word on it, and the
// CLI then says nothing either.
func alertRuleTestKeptNote(result *client.AlertRuleTestResult) string {
	if result.Recorded == nil || len(result.Results)+len(result.Skipped) == 0 {
		return ""
	}
	if *result.Recorded {
		return "Ankra kept this result as the alert's last test."
	}
	return "Ankra could not keep this result as the alert's last test."
}

// newAlertsRulesSetEnabledCommand builds `enable` (enabled true) or
// `disable` (false). Disabling mutes the alert: its history is kept, any open
// incident is settled, and nothing new fires until it is enabled again.
func newAlertsRulesSetEnabledCommand(enabled bool) *cobra.Command {
	verb, pastTense, short := "enable", "enabled", "Re-enable a muted alert definition"
	if !enabled {
		verb, pastTense, short = "disable", "disabled", "Mute an alert definition; its history is kept"
	}
	command := &cobra.Command{
		Use:   verb + " <alert-id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alertRule, setError := apiClient.SetAlertRuleEnabled(args[0], enabled)
			if setError != nil {
				return fmt.Errorf("setting alert definition %s: %w", pastTense, setError)
			}
			if rendered, renderError := renderStructured(cmd, alertRule); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Alert definition %q %s.\n", alertRule.Name, pastTense)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

// newAlertsTriggersCommand builds `ankra alerts triggers`: acting on one
// firing of an alert.
func newAlertsTriggersCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "triggers",
		Short: "List an alert's firings, or acknowledge or snooze one",
		Long: `List the firings (triggers) of an alert definition with the delivery each
recorded, or act on one firing. Acknowledge and snooze need alerts.write.

  ankra alerts triggers list <alert-id> --status triggered
  ankra alerts triggers acknowledge <alert-id> <trigger-id> --notes "looking"
  ankra alerts triggers snooze <alert-id> <trigger-id> --minutes 120`,
	}

	list := &cobra.Command{
		Use:   "list <alert-id>",
		Short: "List an alert's firings and the delivery each recorded",
		Long: `List an alert's firings, newest first, with the destination each one's
notification went to and whether it was sent.

Status is the firing's state (triggered, pending, acknowledged, resolved), not
the delivery's. Delivery reads "sent" with when and the receiver's HTTP answer,
"failed" with the platform's error, or "not recorded" when the firing records
no send: that is not the same as a failed delivery. The Trigger column is the
id acknowledge and snooze take. A notification route's deliveries for the
alert are counted by 'ankra alerts delivery'.

  ankra alerts triggers list <alert-id>
  ankra alerts triggers list <alert-id> --status triggered -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			status, _ := cmd.Flags().GetString("status")
			status = strings.TrimSpace(status)
			switch status {
			case "", "triggered", "resolved", "acknowledged":
			default:
				return withExitCode(exitUsage, fmt.Errorf("--status must be triggered, resolved or acknowledged, got %q", status))
			}
			page, _ := cmd.Flags().GetInt("page")
			pageSize, _ := cmd.Flags().GetInt("page-size")
			firings, listError := apiClient.ListAlertFirings(args[0], client.ListAlertFiringsOptions{
				Page: page, PageSize: pageSize, Status: status,
			})
			if listError != nil {
				return fmt.Errorf("listing the alert's firings: %w", listError)
			}
			if rendered, renderError := renderStructured(cmd, firings); rendered || renderError != nil {
				return renderError
			}
			printAlertFirings(cmd.OutOrStdout(), firings, status)
			return nil
		},
	}
	list.Flags().String("status", "", "Only firings in this state: triggered, resolved or acknowledged")
	list.Flags().Int("page", 1, "Page number")
	list.Flags().Int("page-size", 20, "Firings per page (at most 100)")

	acknowledge := &cobra.Command{
		Use:   "acknowledge <alert-id> <trigger-id>",
		Short: "Acknowledge a firing",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			notes, _ := cmd.Flags().GetString("notes")
			result, actionError := apiClient.AcknowledgeAlertTrigger(args[0], args[1], notes)
			if actionError != nil {
				return fmt.Errorf("acknowledging trigger: %w", actionError)
			}
			if rendered, renderError := renderStructured(cmd, result); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Trigger %s acknowledged.\n", args[1])
			return nil
		},
	}
	acknowledge.Flags().String("notes", "", "Notes recorded on the trigger")

	snooze := &cobra.Command{
		Use:   "snooze <alert-id> <trigger-id> --minutes <n>",
		Short: "Snooze a firing for a number of minutes",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			minutes, _ := cmd.Flags().GetInt("minutes")
			if minutes <= 0 {
				return withExitCode(exitUsage, errors.New("--minutes must be a positive number of minutes"))
			}
			notes, _ := cmd.Flags().GetString("notes")
			result, actionError := apiClient.SnoozeAlertTrigger(args[0], args[1], minutes, notes)
			if actionError != nil {
				return fmt.Errorf("snoozing trigger: %w", actionError)
			}
			if rendered, renderError := renderStructured(cmd, result); rendered || renderError != nil {
				return renderError
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Trigger %s snoozed for %d minutes.\n", args[1], minutes)
			return nil
		},
	}
	snooze.Flags().Int("minutes", 0, "How long to snooze the firing, in minutes")
	snooze.Flags().String("notes", "", "Notes recorded on the trigger")
	_ = snooze.MarkFlagRequired("minutes")

	registerStructuredOutputFlags(list, acknowledge, snooze)
	command.AddCommand(list, acknowledge, snooze)
	return command
}

// printAlertFirings renders one page of an alert's firings: a row per
// firing, with one line per delivery it recorded.
func printAlertFirings(out io.Writer, firings *client.AlertFiringList, status string) {
	if len(firings.Items) == 0 {
		if status != "" {
			_, _ = fmt.Fprintf(out, "No %s firings recorded for this alert.\n", status)
		} else {
			_, _ = fmt.Fprintln(out, "No firings recorded for this alert.")
		}
		return
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"Trigger", "Status", "Fired", "Resolved", "Cluster", "Destination", "Delivery"})
	for _, firing := range firings.Items {
		destinations := make([]string, 0, len(firing.Notifications))
		deliveries := make([]string, 0, len(firing.Notifications))
		for _, delivery := range firing.Notifications {
			destinations = append(destinations, optionalText(delivery.WebhookName))
			deliveries = append(deliveries, alertFiringDeliveryCell(delivery, firing.JobInfo))
		}
		if len(deliveries) == 0 {
			destinations, deliveries = []string{"-"}, []string{"not recorded"}
		}
		firingStatus := firing.Status
		if firing.ReopenedFrom != nil {
			firingStatus += " (reopened)"
		}
		resolved := "-"
		if firing.ResolvedAt != nil && *firing.ResolvedAt != "" {
			resolved = formatTimeAgo(*firing.ResolvedAt)
			if firing.ResolvedBy != nil && *firing.ResolvedBy != "" {
				resolved += " by " + *firing.ResolvedBy
			}
		}
		writer.AppendRow(table.Row{
			optionalText(firing.TriggerID),
			firingStatus,
			formatTimeAgo(firing.TriggeredAt),
			resolved,
			optionalText(firing.ClusterName),
			strings.Join(destinations, "\n"),
			strings.Join(deliveries, "\n"),
		})
	}
	writer.Render()
	if !anyFiringRecordsADelivery(firings.Items) {
		_, _ = fmt.Fprintln(out, "\nNo firing on this page records a delivery of its own. A firing a notification route")
		_, _ = fmt.Fprintln(out, "delivered is counted per alert by 'ankra alerts delivery', not here.")
	}
	stats := firings.Stats
	_, _ = fmt.Fprintf(out, "\nPage %d of %d (total %d). All firings: %d triggered, %d acknowledged, %d resolved.\n",
		firings.Pagination.Page, firings.Pagination.TotalPages, firings.Pagination.TotalCount,
		stats.TriggeredCount, stats.AcknowledgedCount, stats.ResolvedCount)
}

// anyFiringRecordsADelivery reports whether any firing names a destination
// or a send of its own.
func anyFiringRecordsADelivery(firings []client.AlertFiring) bool {
	for _, firing := range firings {
		for _, delivery := range firing.Notifications {
			if (delivery.WebhookName != nil && *delivery.WebhookName != "") ||
				(delivery.SentAt != nil && *delivery.SentAt != "") || delivery.ResponseCode != nil {
				return true
			}
		}
		if firing.JobInfo != nil && firing.JobInfo.ErrorMessage != nil && *firing.JobInfo.ErrorMessage != "" {
			return true
		}
	}
	return false
}

// alertFiringDeliveryCell says how one firing's notification was delivered:
// sent (when, and the receiver's answer), failed with the platform's error,
// or not recorded. A firing with no send recorded is not called failed.
func alertFiringDeliveryCell(delivery client.AlertFiringDelivery, job *client.AlertFiringJob) string {
	code := ""
	if delivery.ResponseCode != nil {
		code = fmt.Sprintf(" (HTTP %d)", *delivery.ResponseCode)
	}
	if delivery.SentAt != nil && *delivery.SentAt != "" {
		return "sent " + formatTimeAgo(*delivery.SentAt) + code
	}
	if job != nil && job.ErrorMessage != nil && *job.ErrorMessage != "" {
		return "failed: " + truncateCell(*job.ErrorMessage, 60) + code
	}
	if delivery.ResponseCode != nil {
		// The receiver answered, so a try happened, but the platform kept no
		// send time: say both rather than "sent" or "not recorded".
		return fmt.Sprintf("answered HTTP %d, no send time recorded", *delivery.ResponseCode)
	}
	if job != nil && job.JobStatus != nil && *job.JobStatus != "" {
		return "not recorded (job " + *job.JobStatus + ")"
	}
	return "not recorded"
}

// readAlertRuleDocument reads the -f file (or stdin for -) as a YAML or JSON
// object.
func readAlertRuleDocument(cmd *cobra.Command) (map[string]any, error) {
	path, _ := cmd.Flags().GetString("file")
	var content []byte
	var readError error
	if path == "-" {
		content, readError = io.ReadAll(cmd.InOrStdin())
	} else {
		content, readError = os.ReadFile(path)
	}
	if readError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("reading %s: %w", path, readError))
	}
	document := map[string]any{}
	if decodeError := yaml.Unmarshal(content, &document); decodeError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("%s is not a YAML or JSON object: %w", path, decodeError))
	}
	return document, nil
}

func printAlertRule(out io.Writer, alertRule *client.AlertRule) {
	_, _ = fmt.Fprintf(out, "Name:        %s\n", alertRule.Name)
	_, _ = fmt.Fprintf(out, "ID:          %s\n", alertRule.ID)
	if alertRule.Description != nil && *alertRule.Description != "" {
		_, _ = fmt.Fprintf(out, "Description: %s\n", *alertRule.Description)
	}
	_, _ = fmt.Fprintf(out, "Enabled:     %t\n", alertRule.Enabled)
	if alertRule.Severity != "" {
		_, _ = fmt.Fprintf(out, "Severity:    %s\n", alertRule.Severity)
	}
	if alertRule.Status != "" {
		_, _ = fmt.Fprintf(out, "Status:      %s\n", alertRule.Status)
	}
	_, _ = fmt.Fprintf(out, "Rules:       %d\n", alertRule.RuleCount)
	_, _ = fmt.Fprintf(out, "Triggers:    %d\n", alertRule.TriggerCount)
	if alertRule.LastTriggeredAt != nil {
		_, _ = fmt.Fprintf(out, "Last fired:  %s\n", *alertRule.LastTriggeredAt)
	}
}

func init() {
	alertsCmd.AddCommand(newAlertsRulesCommand(), newAlertsTriggersCommand())
}
