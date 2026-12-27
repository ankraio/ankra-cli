package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// What happens to an alert's ticket once the alert stops firing: it closes
// after a quiet period, or stays open for a person.

const (
	alertStopClose    = "close"
	alertStopKeepOpen = "keep_open"
	// alertStopKeepOpenFlag is how the choice is typed; the platform's own
	// spelling is taken too.
	alertStopKeepOpenFlag        = "keep-open"
	alertStopQuietMinutesMinimum = 5
	alertStopQuietMinutesMaximum = 1440
	alertStopSettingCheckCommand = "ankra alerts stop-setting get"
)

func newAlertsStopSettingCommand() *cobra.Command {
	stopSettingCommand := &cobra.Command{
		Use:   "stop-setting",
		Short: "Choose what happens to an alert's ticket once the alert stops firing",
		Long: `Choose what happens to an alert's ticket once the alert stops firing: it
closes after the alert has been quiet for a while, or it stays open for a
person to look into.

The setting holds for the whole organisation, for every cluster with an
environment label, or for one cluster. The closest one applies: a cluster's
own, then its environment's, then the organisation's, then Ankra's default.`,
		Example: `  ankra alerts stop-setting get
  ankra alerts stop-setting set --on-stop close --quiet-minutes 30
  ankra alerts stop-setting set --environment production --on-stop keep-open
  ankra alerts stop-setting unset --cluster staging`,
	}
	stopSettingCommand.AddCommand(newAlertsStopSettingGetCommand(), newAlertsStopSettingSetCommand(), newAlertsStopSettingUnsetCommand())
	return stopSettingCommand
}

// alertStopScope is where a setting is read or changed: one cluster, one
// environment label, or with neither the whole organisation.
type alertStopScope struct {
	clusterID   string
	environment string
}

// alertStopScopeFromFlags reads --cluster and --environment. Either one given
// blank is refused, so a script's empty variable never changes the whole
// organisation.
func alertStopScopeFromFlags(command *cobra.Command) (alertStopScope, error) {
	var scope alertStopScope
	for _, name := range []string{"cluster", "environment"} {
		if flag := command.Flags().Lookup(name); flag != nil && flag.Changed && strings.TrimSpace(flag.Value.String()) == "" {
			return scope, withExitCode(exitUsage, fmt.Errorf("--%s is empty", name))
		}
	}
	scope.environment, _ = command.Flags().GetString("environment")
	scope.environment = strings.TrimSpace(scope.environment)
	if clusterReference, _ := command.Flags().GetString("cluster"); clusterReference != "" {
		clusterID, resolveError := resolveClusterID(strings.TrimSpace(clusterReference))
		if resolveError != nil {
			return scope, resolveError
		}
		scope.clusterID = clusterID
	}
	return scope, nil
}

type alertStopChoice struct {
	OnStop       string  `json:"on_stop"`
	QuietMinutes *int    `json:"quiet_minutes"`
	Source       string  `json:"source"`
	Environment  *string `json:"environment"`
}

func (choice alertStopChoice) says() string {
	switch {
	case choice.OnStop == alertStopKeepOpen:
		return "stays open until a person closes it"
	case choice.OnStop == alertStopClose && choice.QuietMinutes != nil:
		return fmt.Sprintf("closes after %d quiet minutes", *choice.QuietMinutes)
	default:
		return orDash(choice.OnStop)
	}
}

func (choice alertStopChoice) from() string {
	switch choice.Source {
	case "default":
		return "Ankra's default"
	case "organisation":
		return "the organisation's setting"
	case "environment":
		return "the setting of environment " + orDash(stringValue(choice.Environment))
	case "cluster":
		return "the cluster's own setting"
	default:
		return orDash(choice.Source)
	}
}

func newAlertsStopSettingGetCommand() *cobra.Command {
	getCommand := newOperationCommand(operationCommand{
		use:   "get",
		short: "Show the setting for the organisation, or for one cluster",
		long: `Show what happens to an alert's ticket once the alert stops firing: the
organisation's setting and every environment and cluster with its own, or with
--cluster what applies to that cluster and where it comes from.`,
		example:   "  ankra alerts stop-setting get\n  ankra alerts stop-setting get --cluster production -o json",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			scope, scopeError := alertStopScopeFromFlags(command)
			if scopeError != nil {
				return nil, scopeError
			}
			read := func() (json.RawMessage, error) { return apiClient.GetAlertStopSettings(command.Context()) }
			if scope.clusterID != "" {
				read = func() (json.RawMessage, error) {
					return apiClient.GetClusterAlertStopSetting(command.Context(), scope.clusterID)
				}
			}
			document, readError := read()
			if readError != nil {
				return nil, fmt.Errorf("reading the stop setting: %w", readError)
			}
			return document, nil
		},
		human: printAlertStopSetting,
	})
	getCommand.Flags().String("cluster", "", "What applies to one cluster (name or id)")
	return getCommand
}

// printAlertStopSetting prints either answer the routes give: one cluster's,
// which names the setting in effect, or the organisation's.
func printAlertStopSetting(out io.Writer, document json.RawMessage) error {
	var answer struct {
		Effective    *alertStopChoice `json:"effective"`
		Inherited    *alertStopChoice `json:"inherited"`
		Organisation alertStopChoice  `json:"organisation"`
		Environments []struct {
			alertStopChoice
			Environment  string `json:"environment"`
			ClusterCount int    `json:"cluster_count"`
		} `json:"environments"`
		Clusters []struct {
			alertStopChoice
			ClusterID   string `json:"cluster_id"`
			ClusterName string `json:"cluster_name"`
		} `json:"clusters"`
	}
	if decodeError := decodeDocument(document, &answer); decodeError != nil {
		return decodeError
	}
	if answer.Effective != nil {
		_, _ = fmt.Fprintf(out, "Once an alert on this cluster stops firing, its ticket %s.\nThat is %s.\n",
			answer.Effective.says(), answer.Effective.from())
		if answer.Effective.Source == "cluster" && answer.Inherited != nil {
			_, _ = fmt.Fprintf(out, "Without its own setting it %s: %s.\n", answer.Inherited.says(), answer.Inherited.from())
		}
		return nil
	}
	_, _ = fmt.Fprintf(out, "Once an alert stops firing, its ticket %s. That is %s.\n", answer.Organisation.says(), answer.Organisation.from())
	rows := []table.Row{}
	for _, environment := range answer.Environments {
		rows = append(rows, table.Row{"environment", fmt.Sprintf("%s (%d clusters)", environment.Environment, environment.ClusterCount), environment.says()})
	}
	for _, cluster := range answer.Clusters {
		rows = append(rows, table.Row{"cluster", fmt.Sprintf("%s (%s)", orDash(cluster.ClusterName), cluster.ClusterID), cluster.says()})
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "No environment or cluster has its own setting.")
		return nil
	}
	renderRoundedTable(out, table.Row{"Own setting of", "Name", "Its ticket"}, rows)
	return nil
}

// printChangedAlertStopSetting prints the setting a change answered with. The
// change was accepted by then, so an answer that cannot be read leaves its
// outcome open.
func printChangedAlertStopSetting(out io.Writer, document json.RawMessage) error {
	if printError := printAlertStopSetting(out, document); printError != nil {
		return unconfirmedWrite("changing the stop setting", alertStopSettingCheckCommand, printError)
	}
	return nil
}

// alertStopSettingFromFlags reads and checks --on-stop and --quiet-minutes.
func alertStopSettingFromFlags(command *cobra.Command) (client.AlertStopSetting, error) {
	onStop, _ := command.Flags().GetString("on-stop")
	quietMinutes, _ := command.Flags().GetInt("quiet-minutes")
	hasQuietMinutes := command.Flags().Changed("quiet-minutes")
	switch onStop {
	case alertStopClose:
		if !hasQuietMinutes || quietMinutes < alertStopQuietMinutesMinimum || quietMinutes > alertStopQuietMinutesMaximum {
			return client.AlertStopSetting{}, withExitCode(exitUsage, fmt.Errorf("--on-stop close needs --quiet-minutes from %d to %d",
				alertStopQuietMinutesMinimum, alertStopQuietMinutesMaximum))
		}
		return client.AlertStopSetting{OnStop: alertStopClose, QuietMinutes: &quietMinutes}, nil
	case alertStopKeepOpenFlag, alertStopKeepOpen:
		if hasQuietMinutes {
			return client.AlertStopSetting{}, withExitCode(exitUsage, errors.New("--quiet-minutes goes with --on-stop close only"))
		}
		return client.AlertStopSetting{OnStop: alertStopKeepOpen}, nil
	default:
		return client.AlertStopSetting{}, withExitCode(exitUsage, fmt.Errorf("--on-stop takes close or keep-open, not %q", onStop))
	}
}

func newAlertsStopSettingSetCommand() *cobra.Command {
	setCommand := newOperationCommand(operationCommand{
		use:   "set",
		short: "Set it for the organisation, an environment or a cluster",
		long: `Set what happens to an alert's ticket once the alert stops firing. Without
--environment or --cluster it is the organisation's setting, which applies to
every cluster that has nothing closer. It needs the alerts.manage permission.`,
		example: `  ankra alerts stop-setting set --on-stop close --quiet-minutes 30
  ankra alerts stop-setting set --environment production --on-stop keep-open
  ankra alerts stop-setting set --cluster staging --on-stop close --quiet-minutes 5`,
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			setting, settingError := alertStopSettingFromFlags(command)
			if settingError != nil {
				return nil, settingError
			}
			scope, scopeError := alertStopScopeFromFlags(command)
			if scopeError != nil {
				return nil, scopeError
			}
			var document json.RawMessage
			var setError error
			switch {
			case scope.clusterID != "":
				document, setError = apiClient.SetClusterAlertStopSetting(command.Context(), scope.clusterID, setting)
			case scope.environment != "":
				document, setError = apiClient.SetEnvironmentAlertStopSetting(command.Context(), scope.environment, setting)
			default:
				document, setError = apiClient.SetOrganisationAlertStopSetting(command.Context(), setting)
			}
			if unconfirmed := unconfirmedWrite("changing the stop setting", alertStopSettingCheckCommand, setError); unconfirmed != nil {
				return nil, unconfirmed
			}
			if setError != nil {
				return nil, fmt.Errorf("changing the stop setting: %w", setError)
			}
			return document, nil
		},
		human: printChangedAlertStopSetting,
	})
	setCommand.Flags().String("on-stop", "", "close, or keep-open (required)")
	setCommand.Flags().Int("quiet-minutes", 0, "With close: how long the alert must stay quiet before its ticket closes (5 to 1440)")
	registerAlertStopScopeFlags(setCommand)
	return setCommand
}

func registerAlertStopScopeFlags(command *cobra.Command) {
	command.Flags().String("environment", "", "Every cluster with this environment label")
	command.Flags().String("cluster", "", "One cluster (name or id)")
	command.MarkFlagsMutuallyExclusive("environment", "cluster")
}

func newAlertsStopSettingUnsetCommand() *cobra.Command {
	unsetCommand := newOperationCommand(operationCommand{
		use:   "unset",
		short: "Take an environment's or a cluster's own setting away",
		long: `Take an environment's or a cluster's own setting away, so the next one that
applies is used. The organisation's setting cannot be taken away; set it to
what you want instead.`,
		example:   "  ankra alerts stop-setting unset --environment production\n  ankra alerts stop-setting unset --cluster staging",
		arguments: cobra.NoArgs,
		invoke: func(command *cobra.Command, _ []string) (json.RawMessage, error) {
			scope, scopeError := alertStopScopeFromFlags(command)
			if scopeError != nil {
				return nil, scopeError
			}
			var document json.RawMessage
			var unsetError error
			switch {
			case scope.clusterID != "":
				document, unsetError = apiClient.RemoveClusterAlertStopSetting(command.Context(), scope.clusterID)
			case scope.environment != "":
				document, unsetError = apiClient.RemoveEnvironmentAlertStopSetting(command.Context(), scope.environment)
			default:
				return nil, withExitCode(exitUsage, errors.New("pass --environment or --cluster: whose own setting to take away"))
			}
			if unconfirmed := unconfirmedWrite("taking the stop setting away", alertStopSettingCheckCommand, unsetError); unconfirmed != nil {
				return nil, unconfirmed
			}
			if unsetError != nil {
				return nil, fmt.Errorf("taking the stop setting away: %w", unsetError)
			}
			return document, nil
		},
		human: printChangedAlertStopSetting,
	})
	registerAlertStopScopeFlags(unsetCommand)
	return unsetCommand
}

func init() {
	alertsCmd.AddCommand(newAlertsStopSettingCommand())
}
