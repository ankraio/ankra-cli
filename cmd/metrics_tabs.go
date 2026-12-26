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

// The tabs of a Metrics page. An application's and a cluster's keep them by
// the same rules, so both groups are built here from one metricsTabsTarget.

const metricsTabBoardPrefix = "board:"

// metricsTabsTarget is the page a group of tab commands acts on.
type metricsTabsTarget struct {
	owner client.MetricsTabsOwner
	// group is the command group as it is typed, for the examples.
	group string
	// argument is the usage and example of the positional argument that
	// names the owner, both empty when --cluster or the selection does.
	argument        string
	exampleArgument string
	tabKeys         string
	resolve         func(command *cobra.Command, arguments []string) (string, error)
}

func newApplicationMetricsTabsCommand() *cobra.Command {
	return newMetricsTabsCommand("metrics-tabs", metricsTabsTarget{
		owner: client.MetricsTabsOwnerApplication, group: "ankra application metrics-tabs",
		argument: " <application>", exampleArgument: " shop",
		tabKeys: "one of Ankra's keys, as 'get' shows them",
		resolve: resolveApplicationArgument,
	})
}

func newClusterMetricsTabsCommand() *cobra.Command {
	return newMetricsTabsCommand("tabs", metricsTabsTarget{
		owner: client.MetricsTabsOwnerCluster, group: "ankra cluster metrics tabs",
		tabKeys: "one of Ankra's keys (resources, nodes, namespaces, traffic, gpu, dashboards)",
		resolve: func(command *cobra.Command, _ []string) (string, error) {
			cluster, resolveError := resolveActiveCluster(command)
			return cluster.ID, resolveError
		},
	})
}

func (target metricsTabsTarget) argumentCheck() cobra.PositionalArgs {
	if target.argument == "" {
		return cobra.NoArgs
	}
	return cobra.ExactArgs(1)
}

func newMetricsTabsCommand(use string, target metricsTabsTarget) *cobra.Command {
	command := &cobra.Command{
		Use:   use,
		Short: fmt.Sprintf("Arrange the tabs of the %s's Metrics page", target.owner),
		Long: fmt.Sprintf(`Arrange the tabs of the %s's Metrics page.

The order is shared: 'set' and 'reset' change it for everyone in the
organisation who opens the %s. 'set-own' adds dashboards as tabs only you see,
and 'set-last' chooses the tab your page opens on.

A tab is %s, or
board:<dashboard-id> for a dashboard of the %s.`, target.owner, target.owner, target.tabKeys, target.owner),
		Example: fmt.Sprintf("  %s get%s\n  %s set%s --tabs resources,%s0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
			target.group, target.exampleArgument, target.group, target.exampleArgument, metricsTabBoardPrefix),
	}
	command.AddCommand(newMetricsTabsGetCommand(target), newMetricsTabsSetCommand(target),
		newMetricsTabsResetCommand(target), newMetricsTabsSetOwnCommand(target), newMetricsTabsSetLastCommand(target))
	return command
}

type metricsTabsTab struct {
	Key        string `json:"key"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	SharedWith string `json:"shared_with"`
}

type metricsTabsDocument struct {
	Tabs       []metricsTabsTab                     `json:"tabs"`
	AnkraOrder bool                                 `json:"ankra_order"`
	LeftOut    int                                  `json:"left_out"`
	Version    *int64                               `json:"version"`
	UpdatedBy  *client.ApplicationAlertAcknowledger `json:"updated_by"`
	UpdatedAt  *string                              `json:"updated_at"`
	Last       *struct {
		Tab string `json:"tab"`
	} `json:"last"`
	OwnTabs    []metricsTabsTab `json:"own_tabs"`
	OwnLeftOut int              `json:"own_left_out"`
}

func printMetricsTabs(out io.Writer, document json.RawMessage) error {
	var view metricsTabsDocument
	if decodeError := decodeDocument(document, &view); decodeError != nil {
		return decodeError
	}
	switch {
	case view.AnkraOrder:
		_, _ = fmt.Fprintln(out, "The tabs are in Ankra's order.")
	case view.UpdatedAt != nil:
		_, _ = fmt.Fprintf(out, "Arranged by %s, %s.\n", personName(view.UpdatedBy), applicationAlertMoment(*view.UpdatedAt))
	}
	rows := make([]table.Row, 0, len(view.Tabs)+len(view.OwnTabs))
	for _, tab := range view.Tabs {
		rows = append(rows, table.Row{tab.Key, orDash(tab.Title), "everyone"})
	}
	for _, tab := range view.OwnTabs {
		rows = append(rows, table.Row{tab.Key, orDash(tab.Title), "you"})
	}
	if len(rows) > 0 {
		renderRoundedTable(out, table.Row{"Tab", "Title", "On the page of"}, rows)
	}
	if view.Last != nil {
		_, _ = fmt.Fprintf(out, "Your page opens on %s.\n", view.Last.Tab)
	}
	if view.LeftOut > 0 {
		_, _ = fmt.Fprintf(out, "%d shared tab(s) are left out: you cannot open their dashboards.\n", view.LeftOut)
	}
	if view.OwnLeftOut > 0 {
		_, _ = fmt.Fprintf(out, "%d of your own tabs are left out: you cannot open their dashboards.\n", view.OwnLeftOut)
	}
	return nil
}

func newMetricsTabsGetCommand(target metricsTabsTarget) *cobra.Command {
	return newOperationCommand(operationCommand{
		use:       "get" + target.argument,
		short:     "Show the tabs and who arranged them",
		example:   fmt.Sprintf("  %s get%s\n  %s get%s -o json", target.group, target.exampleArgument, target.group, target.exampleArgument),
		arguments: target.argumentCheck(),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			ownerID, resolveError := target.resolve(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			return target.read(command, ownerID)
		},
		human: printMetricsTabs,
	})
}

func (target metricsTabsTarget) read(command *cobra.Command, ownerID string) (json.RawMessage, error) {
	document, readError := apiClient.GetMetricsTabs(command.Context(), target.owner, ownerID)
	if readError != nil {
		return nil, fmt.Errorf("reading the Metrics tabs: %w", readError)
	}
	return document, nil
}

func (target metricsTabsTarget) readCurrent(command *cobra.Command, ownerID string) (metricsTabsDocument, error) {
	var current metricsTabsDocument
	document, readError := target.read(command, ownerID)
	if readError != nil {
		return current, readError
	}
	return current, decodeDocument(document, &current)
}

// metricsTabsFromFlag reads --tabs in the order given.
func metricsTabsFromFlag(command *cobra.Command) ([]string, error) {
	values, _ := command.Flags().GetStringSlice("tabs")
	tabs := trimmedValues(values)
	if len(tabs) == 0 {
		return nil, withExitCode(exitUsage, errors.New("--tabs is required: name the tabs in order, separated by commas"))
	}
	return tabs, nil
}

func newMetricsTabsSetCommand(target metricsTabsTarget) *cobra.Command {
	setCommand := newOperationCommand(operationCommand{
		use:   "set" + target.argument,
		short: "Arrange the tabs for everyone",
		long: fmt.Sprintf(`Arrange the tabs for everyone who opens the %s.

--tabs is the whole order, 1 to 12 tabs: a tab you leave out is off the page.
A dashboard has to be shared with everyone in the organisation first. The
change is refused when someone else arranged the tabs at the same moment.`, target.owner),
		example: fmt.Sprintf("  %s set%s --tabs resources,%s0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
			target.group, target.exampleArgument, metricsTabBoardPrefix),
		arguments: target.argumentCheck(),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			tabs, tabsError := metricsTabsFromFlag(command)
			if tabsError != nil {
				return nil, tabsError
			}
			ownerID, resolveError := target.resolve(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			current, readError := target.readCurrent(command, ownerID)
			if readError != nil {
				return nil, readError
			}
			if current.LeftOut > 0 {
				_, _ = fmt.Fprintf(command.ErrOrStderr(),
					"%d shared tab(s) you cannot open were on the page; this order replaces them.\n", current.LeftOut)
			}
			document, setError := apiClient.SetMetricsTabs(command.Context(), target.owner, ownerID, tabs, current.Version)
			if setError != nil {
				return nil, fmt.Errorf("arranging the Metrics tabs: %w", setError)
			}
			return document, nil
		},
		human: printMetricsTabs,
	})
	setCommand.Flags().StringSlice("tabs", nil, "The tabs in order, separated by commas (required)")
	return setCommand
}

func newMetricsTabsResetCommand(target metricsTabsTarget) *cobra.Command {
	resetCommand := newOperationCommand(operationCommand{
		use:   "reset" + target.argument,
		short: "Go back to Ankra's own order for everyone",
		long: fmt.Sprintf(`Go back to Ankra's own order for everyone who opens the %s. The order that
was arranged is dropped; your own tabs stay.

It asks first; --yes skips the question.`, target.owner),
		example:   fmt.Sprintf("  %s reset%s", target.group, target.exampleArgument),
		arguments: target.argumentCheck(),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			ownerID, resolveError := target.resolve(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, readError := target.read(command, ownerID)
			if readError != nil {
				return nil, readError
			}
			var current metricsTabsDocument
			if decodeError := decodeDocument(document, &current); decodeError != nil {
				return nil, decodeError
			}
			if current.Version == nil {
				return document, nil
			}
			yes, _ := command.Flags().GetBool("yes")
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), fmt.Sprintf(
				"Drop the arranged tabs of this %s's Metrics page for everyone? [y/N]: ", target.owner), yes); confirmError != nil {
				return nil, confirmError
			}
			document, resetError := apiClient.ResetMetricsTabs(command.Context(), target.owner, ownerID, *current.Version)
			if resetError != nil {
				return nil, fmt.Errorf("going back to Ankra's order: %w", resetError)
			}
			return document, nil
		},
		human: printMetricsTabs,
	})
	resetCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return resetCommand
}

func newMetricsTabsSetOwnCommand(target metricsTabsTarget) *cobra.Command {
	setOwnCommand := newOperationCommand(operationCommand{
		use:   "set-own" + target.argument,
		short: "Choose the dashboards only you see as tabs",
		long: `Choose the dashboards only you see as tabs, after the shared ones. --tabs is
the whole list, at most 12, each board:<dashboard-id>; --none takes them all
off. Nobody else's page changes.`,
		example: fmt.Sprintf("  %s set-own%s --tabs %s0b7c4d06-5f6a-4b8c-9d0e-1f2a3b4c5d6e\n  %s set-own%s --none",
			target.group, target.exampleArgument, metricsTabBoardPrefix, target.group, target.exampleArgument),
		arguments: target.argumentCheck(),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			tabs := []string{}
			none, _ := command.Flags().GetBool("none")
			if none == command.Flags().Changed("tabs") {
				return nil, withExitCode(exitUsage, errors.New("pass --tabs with the dashboards, or --none to take them all off"))
			}
			if !none {
				named, tabsError := metricsTabsFromFlag(command)
				if tabsError != nil {
					return nil, tabsError
				}
				tabs = named
			}
			ownerID, resolveError := target.resolve(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, setError := apiClient.SetOwnMetricsTabs(command.Context(), target.owner, ownerID, tabs)
			if setError != nil {
				return nil, fmt.Errorf("choosing your own Metrics tabs: %w", setError)
			}
			return document, nil
		},
		human: printMetricsTabs,
	})
	setOwnCommand.Flags().StringSlice("tabs", nil, "Your dashboards in order, each board:<dashboard-id>, separated by commas")
	setOwnCommand.Flags().Bool("none", false, "Take every one of your own tabs off")
	return setOwnCommand
}

func newMetricsTabsSetLastCommand(target metricsTabsTarget) *cobra.Command {
	setLastCommand := newOperationCommand(operationCommand{
		use:       "set-last" + target.argument,
		short:     "Choose the tab your Metrics page opens on",
		long:      "Choose the tab your Metrics page opens on. The page changes it too, each time you open another tab.",
		example:   fmt.Sprintf("  %s set-last%s --tab resources", target.group, target.exampleArgument),
		arguments: target.argumentCheck(),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			tab, tabError := requiredTextFlag(command, "tab", "the tab to open on, as 'get' shows it")
			if tabError != nil {
				return nil, tabError
			}
			ownerID, resolveError := target.resolve(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			var dashboardID *string
			if identifier, isBoard := strings.CutPrefix(tab, metricsTabBoardPrefix); isBoard {
				dashboardID = &identifier
			}
			if setError := apiClient.SetLastMetricsTab(command.Context(), target.owner, ownerID, tab, dashboardID); setError != nil {
				return nil, fmt.Errorf("choosing the tab to open on: %w", setError)
			}
			return acknowledgementDocument(map[string]any{"tab": tab, "dashboard_id": dashboardID})
		},
		human: func(out io.Writer, document json.RawMessage) error {
			var last struct {
				Tab string `json:"tab"`
			}
			if decodeError := decodeDocument(document, &last); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Your page opens on %s.\n", last.Tab)
			return nil
		},
	})
	setLastCommand.Flags().String("tab", "", "The tab (required)")
	return setLastCommand
}

func init() {
	clusterMetricsCmd.AddCommand(newClusterMetricsTabsCommand())
}
