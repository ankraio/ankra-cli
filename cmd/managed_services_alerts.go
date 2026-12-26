package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"ankra/internal/client"
)

// The alerts of one managed service. A service alert has one signal Ankra
// already reads about the service, so it needs no metrics of your own.

const (
	serviceAlertDiskSignal         = "disk_above"
	serviceAlertDefaultHoldMinutes = 1
)

const serviceAlertConditionHelp = `The signals are

  not_answering   it stops answering or taking writes
  copy_not_ready  a copy is not ready
  disk_above      a disk is --threshold-percent full or more (50 to 99)
  backup_failed   a backup fails

--hold-minutes is how long the signal must hold before the alert fires (1 to
60). --send-to takes 1 to 5 alert destination ids; 'ankra alerts destinations
list' shows them. --severity is critical, warning or info.`

type serviceAlert struct {
	client.ApplicationAlert
	Condition *client.ServiceAlertCondition `json:"condition"`
}

func newServicesAlertsCommand() *cobra.Command {
	alertsCommand := &cobra.Command{
		Use:     "alerts",
		Aliases: []string{"alert"},
		Short:   "List, create, change and delete the alerts of one managed service",
		Long: `List, create, change and delete the alerts of one managed service.

` + serviceAlertConditionHelp + `

An alert also shows under 'ankra alerts rules', where you can turn it off and
on.`,
		Example: `  ankra services alerts list orders-db
  ankra services alerts create orders-db --signal disk_above --threshold-percent 90 --send-to <destination-id>`,
	}
	alertsCommand.AddCommand(newServicesAlertsListCommand(), newServicesAlertsCreateCommand(),
		newServicesAlertsUpdateCommand(), newServicesAlertsDeleteCommand())
	return alertsCommand
}

// serviceAlertError says what a refusal of a service alert route means. The
// platform answers a bare "Not Found" for the whole surface while service
// alerts are not open to the organisation; the service itself was found.
func serviceAlertError(action string, requestError error) error {
	if isBareServiceAlertNotFound(requestError) {
		return withExitCode(exitNotFound, fmt.Errorf("%s: alerts on managed services are not open to this organisation yet", action))
	}
	return fmt.Errorf("%s: %w", action, requestError)
}

// isBareServiceAlertNotFound reports the platform's bare "Not Found". A
// service or an alert it does not find is named in its answer, and a 404
// with no reason at all did not come from the route.
func isBareServiceAlertNotFound(requestError error) bool {
	var unexpected *client.UnexpectedResponseError
	return errors.As(requestError, &unexpected) && isServiceNotFound(requestError) && unexpected.Detail == client.RouterNotFoundDetail
}

func serviceAlertsCheckCommand(serviceName string) string {
	return "ankra services alerts list " + serviceName
}

// serviceAlertChangeError says what a failed change or delete of one alert
// means. The service's alerts were read just before, so a bare 404 is not the
// whole surface being closed.
func serviceAlertChangeError(action string, serviceName string, requestError error) error {
	if unconfirmed := unconfirmedWrite(action, serviceAlertsCheckCommand(serviceName), requestError); unconfirmed != nil {
		return unconfirmed
	}
	if isBareServiceAlertNotFound(requestError) {
		return withExitCode(exitNotFound, fmt.Errorf(
			"%s: the platform answered not found without saying what is missing. The alert may be deleted already; '%s' shows the alerts there are",
			action, serviceAlertsCheckCommand(serviceName)))
	}
	return fmt.Errorf("%s: %w", action, requestError)
}

func newServicesAlertsListCommand() *cobra.Command {
	listCommand := newOperationCommand(operationCommand{
		use:       "list <service>",
		aliases:   []string{"ls"},
		short:     "List a service's alerts and what each one is doing now",
		example:   "  ankra services alerts list orders-db\n  ankra services alerts list orders-db --cluster prod -o json",
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			service, resolveError := resolveServiceInstance(command, arguments[0])
			if resolveError != nil {
				return nil, resolveError
			}
			document, listError := apiClient.ListServiceAlerts(command.Context(), service.ID)
			if listError != nil {
				return nil, serviceAlertError("reading the alerts of "+service.Name, listError)
			}
			return document, nil
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var list struct {
				Alerts    []serviceAlert `json:"alerts"`
				Truncated bool           `json:"truncated"`
				Limit     int            `json:"limit"`
			}
			if decodeError := decodeDocument(document, &list); decodeError != nil {
				return decodeError
			}
			if len(list.Alerts) == 0 {
				_, _ = fmt.Fprintln(out, "No alerts on this service.")
				return nil
			}
			printServiceAlerts(out, list.Alerts)
			if list.Truncated {
				_, _ = fmt.Fprintf(out, "Showing the first %d alerts. The service has more.\n", list.Limit)
			}
			return nil
		},
	})
	registerServiceAlertClusterFlag(listCommand)
	return listCommand
}

func registerServiceAlertClusterFlag(command *cobra.Command) {
	command.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
}

func printServiceAlerts(out io.Writer, alerts []serviceAlert) {
	rows := make([]table.Row, 0, len(alerts))
	for _, alert := range alerts {
		madeFor := "this service"
		if !alert.Own {
			madeFor = "the organisation"
		}
		rows = append(rows, table.Row{orDash(alert.Name), orDash(alert.Says), orDash(alert.Severity), applicationAlertState(alert.ApplicationAlert),
			applicationAlertDestinations(alert.SendTo), madeFor, alert.AlertID})
	}
	renderRoundedTable(out, table.Row{"Name", "Condition", "Severity", "State", "Sends to", "Made for", "Alert ID"}, rows)
}

// printOneServiceAlert prints the alert a write answered with. The write was
// accepted by then, so an answer that cannot be read leaves its outcome open.
func printOneServiceAlert(action string, verb string) func(out io.Writer, document json.RawMessage) error {
	return func(out io.Writer, document json.RawMessage) error {
		var alert serviceAlert
		if decodeError := decodeDocument(document, &alert); decodeError != nil {
			return unconfirmedWrite(action, serviceAlertsCheckCommand("<service>"), decodeError)
		}
		_, _ = fmt.Fprintf(out, "Alert %q %s.\n", alert.Name, verb)
		printServiceAlerts(out, []serviceAlert{alert})
		return nil
	}
}

func registerServiceAlertFlags(command *cobra.Command) {
	flags := command.Flags()
	flags.String("signal", "", "not_answering, copy_not_ready, disk_above or backup_failed")
	flags.Int("threshold-percent", 0, "With disk_above: how full a disk is when it fires (50 to 99)")
	flags.Int("hold-minutes", serviceAlertDefaultHoldMinutes, "How long the signal must hold before it fires (1 to 60)")
	flags.String("name", "", "The alert's name (1 to 100 characters); without it, it is named after its signal")
	flags.StringSlice("send-to", nil, "Alert destination ids to send to (1 to 5)")
	flags.String("severity", "", "critical, warning or info (warning when left out)")
	registerServiceAlertClusterFlag(command)
}

// serviceAlertRequestFromFlags writes the given flags over request and checks
// that a percentage goes with disk_above and with nothing else.
func serviceAlertRequestFromFlags(flags *pflag.FlagSet, request client.ServiceAlertRequest) (client.ServiceAlertRequest, error) {
	if flags.Changed("signal") {
		signal, _ := flags.GetString("signal")
		request.Condition.Signal = strings.TrimSpace(signal)
		if request.Condition.Signal != serviceAlertDiskSignal {
			request.Condition.ThresholdPercent = 0
		}
	}
	if flags.Changed("threshold-percent") {
		if request.Condition.Signal != serviceAlertDiskSignal {
			return request, withExitCode(exitUsage, errors.New("--threshold-percent goes with --signal disk_above only"))
		}
		request.Condition.ThresholdPercent, _ = flags.GetInt("threshold-percent")
	}
	if request.Condition.Signal == serviceAlertDiskSignal && request.Condition.ThresholdPercent == 0 {
		return request, withExitCode(exitUsage, errors.New("--signal disk_above needs --threshold-percent, from 50 to 99"))
	}
	if flags.Changed("hold-minutes") || request.Condition.HoldMinutes == 0 {
		request.Condition.HoldMinutes, _ = flags.GetInt("hold-minutes")
	}
	if flags.Changed("name") {
		name, _ := flags.GetString("name")
		request.Name = strings.TrimSpace(name)
	}
	if flags.Changed("send-to") {
		sendTo, _ := flags.GetStringSlice("send-to")
		request.SendTo = trimmedValues(sendTo)
	}
	if flags.Changed("severity") {
		severity, _ := flags.GetString("severity")
		request.Severity = strings.TrimSpace(severity)
	}
	return request, nil
}

func newServicesAlertsCreateCommand() *cobra.Command {
	createCommand := newOperationCommand(operationCommand{
		use:   "create <service>",
		short: "Create an alert on a managed service",
		long:  "Create an alert on a managed service.\n\n" + serviceAlertConditionHelp,
		example: `  ankra services alerts create orders-db --signal not_answering --severity critical \
    --send-to 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra services alerts create orders-db --signal disk_above --threshold-percent 90 --hold-minutes 10 \
    --send-to 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			request, requestError := serviceAlertRequestFromFlags(command.Flags(), client.ServiceAlertRequest{SendTo: []string{}})
			if requestError != nil {
				return nil, requestError
			}
			service, resolveError := resolveServiceInstance(command, arguments[0])
			if resolveError != nil {
				return nil, resolveError
			}
			document, createError := apiClient.CreateServiceAlert(command.Context(), service.ID, request)
			if createError != nil {
				if unconfirmed := unconfirmedWrite("creating the alert", serviceAlertsCheckCommand(service.Name), createError); unconfirmed != nil {
					return nil, unconfirmed
				}
				return nil, serviceAlertError("creating the alert", createError)
			}
			return document, nil
		},
		human: printOneServiceAlert("creating the alert", "created"),
	})
	registerServiceAlertFlags(createCommand)
	for _, required := range []string{"signal", "send-to"} {
		_ = createCommand.MarkFlagRequired(required)
	}
	return createCommand
}

// findOwnServiceAlert reads a service's alerts and answers the one with
// alertID, refusing one the service did not make.
func findOwnServiceAlert(command *cobra.Command, service *client.ServiceInstance, alertID string) (serviceAlert, error) {
	document, listError := apiClient.ListServiceAlerts(command.Context(), service.ID)
	if listError != nil {
		return serviceAlert{}, serviceAlertError("reading the alerts of "+service.Name, listError)
	}
	var list struct {
		Alerts    []serviceAlert `json:"alerts"`
		Truncated bool           `json:"truncated"`
	}
	if decodeError := decodeDocument(document, &list); decodeError != nil {
		return serviceAlert{}, fmt.Errorf("reading the alerts of %s: %w", service.Name, decodeError)
	}
	for _, alert := range list.Alerts {
		if !strings.EqualFold(alert.AlertID, alertID) {
			continue
		}
		if !alert.Own || alert.Condition == nil {
			return serviceAlert{}, withExitCode(exitUsage, fmt.Errorf(
				"alert %q was not made for this service: change it with 'ankra alerts rules' instead", alert.Name))
		}
		return alert, nil
	}
	if list.Truncated {
		return serviceAlert{}, withExitCode(exitError, fmt.Errorf(
			"service %s has more alerts than one answer lists, and alert %s is not among those listed, so whose it is could not be checked; nothing was changed. "+
				"'ankra alerts rules get %s' shows the alert", service.Name, alertID, alertID))
	}
	return serviceAlert{}, withExitCode(exitNotFound, fmt.Errorf(
		"service %s has no alert %s; 'ankra services alerts list %s' lists them", service.Name, alertID, service.Name))
}

func newServicesAlertsUpdateCommand() *cobra.Command {
	changeFlags := []string{"signal", "threshold-percent", "hold-minutes", "name", "send-to", "severity"}
	updateCommand := newOperationCommand(operationCommand{
		use:   "update <service> <alert-id>",
		short: "Change one of a service's own alerts",
		long: `Change one of a service's own alerts. Pass only what changes: the command reads
the alert first and keeps the rest. An alert that is given another signal or
another percentage without a --name is named after its new condition.

` + serviceAlertConditionHelp + `

--send-to replaces the whole list of destinations.`,
		example:   `  ankra services alerts update orders-db 0b7c4d02-5f6a-4b8c-9d0e-1f2a3b4c5d6e --hold-minutes 10`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			flags := command.Flags()
			if !slices.ContainsFunc(changeFlags, flags.Changed) {
				return nil, withExitCode(exitUsage, fmt.Errorf("nothing to change: pass --%s", strings.Join(changeFlags, ", --")))
			}
			alertID, argumentError := requiredArgument(arguments, 1, "the alert id")
			if argumentError != nil {
				return nil, argumentError
			}
			service, resolveError := resolveServiceInstance(command, arguments[0])
			if resolveError != nil {
				return nil, resolveError
			}
			current, findError := findOwnServiceAlert(command, service, alertID)
			if findError != nil {
				return nil, findError
			}
			stored := client.ServiceAlertRequest{Name: current.Name, Condition: *current.Condition, SendTo: []string{}}
			for _, destination := range current.SendTo {
				stored.SendTo = append(stored.SendTo, destination.IntegrationID)
			}
			if flags.Changed("signal") || flags.Changed("threshold-percent") {
				stored.Name = ""
			}
			request, requestError := serviceAlertRequestFromFlags(flags, stored)
			if requestError != nil {
				return nil, requestError
			}
			document, updateError := apiClient.UpdateServiceAlert(command.Context(), service.ID, alertID, request)
			if updateError != nil {
				return nil, serviceAlertChangeError("changing the alert", service.Name, updateError)
			}
			return document, nil
		},
		human: printOneServiceAlert("changing the alert", "changed"),
	})
	registerServiceAlertFlags(updateCommand)
	return updateCommand
}

func newServicesAlertsDeleteCommand() *cobra.Command {
	deleteCommand := newOperationCommand(operationCommand{
		use:   "delete <service> <alert-id>",
		short: "Delete one of a service's own alerts",
		long: `Delete one of a service's own alerts, with its rule. It stops telling anyone,
and it cannot be undone. The command checks that the alert was made for this
service, names it and asks first; --yes skips only the question. To stop it for a while, turn it off with 'ankra alerts
rules disable <alert-id>' instead.`,
		example:   `  ankra services alerts delete orders-db 0b7c4d02-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			alertID, argumentError := requiredArgument(arguments, 1, "the alert id")
			if argumentError != nil {
				return nil, argumentError
			}
			service, resolveError := resolveServiceInstance(command, arguments[0])
			if resolveError != nil {
				return nil, resolveError
			}
			current, findError := findOwnServiceAlert(command, service, alertID)
			if findError != nil {
				return nil, findError
			}
			yes, _ := command.Flags().GetBool("yes")
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), fmt.Sprintf(
				"Delete alert %q (%s) from service %q? It stops telling anyone and cannot be undone. [y/N]: ",
				current.Name, current.Says, service.Name), yes); confirmError != nil {
				return nil, confirmError
			}
			document, deleteError := apiClient.DeleteServiceAlert(command.Context(), service.ID, alertID)
			if deleteError != nil {
				return nil, serviceAlertChangeError("deleting the alert", service.Name, deleteError)
			}
			var result struct {
				Success *bool  `json:"success"`
				Message string `json:"message"`
			}
			decodeError := decodeDocument(document, &result)
			if decodeError == nil && result.Success == nil {
				decodeError = errors.New("the answer does not say whether it was deleted")
			}
			if decodeError != nil {
				return nil, serviceAlertChangeError("deleting the alert", service.Name, decodeError)
			}
			if !*result.Success {
				return nil, fmt.Errorf("deleting the alert: the platform did not delete it: %s", orDash(result.Message))
			}
			return document, nil
		},
		human: func(out io.Writer, _ json.RawMessage) error {
			_, _ = fmt.Fprintln(out, "Alert deleted.")
			return nil
		},
	})
	deleteCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerServiceAlertClusterFlag(deleteCommand)
	return deleteCommand
}
