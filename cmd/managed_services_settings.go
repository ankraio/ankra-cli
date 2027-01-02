package cmd

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The settings of its own engine a managed service can change (cluster
// ankra-otrxtu.53), such as when NATS writes messages to the disk. They are
// changed through the same review as a resize: 'ankra services reconfigure
// --setting'. Names, descriptions and limits are the platform's, printed as
// sent, so an engine or a setting a newer platform adds needs no newer CLI.

func newServicesSettingsCommand() *cobra.Command {
	settingsCommand := &cobra.Command{
		Use:   "settings <service> [setting]",
		Short: "List the engine's own settings a service can change, with its values, defaults and what each takes",
		Long: `List the settings of its own engine a managed service can change, such as when
NATS writes messages to the disk or what Valkey does when its memory is full:

  NAME       the setting
  VALUE      the value the service runs with
  DEFAULT    the default of the version the service runs
  TAKES      the values it takes, or the bounds of a number (with its unit)
  TITLE      what it decides

Name a setting to see all of it: what it does, what the engine's own
documentation calls it, and what each value means.

Change one with 'ankra services reconfigure <service> --setting name=value',
and go back to the default with --reset-setting name. Both show a review
first. A change restarts each of the service's pods once.

When the service's version of the package has no settings yet, or Ankra offers
none for its engine, the list says so. A PostgreSQL service's settings are its
server parameters: 'ankra services postgresql-parameters <service>'.`,
		Example: `  ankra services settings events
  ankra services settings events sync_interval
  ankra services settings cache --cluster prod -o json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: runServicesSettings,
	}
	settingsCommand.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
	registerStructuredOutputFlags(settingsCommand)
	return settingsCommand
}

func runServicesSettings(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	resolved, resolveError := resolveServiceInstance(command, arguments[0])
	if resolveError != nil {
		return resolveError
	}
	settings, readError := apiClient.GetServiceSettings(command.Context(), resolved.ID)
	if readError != nil {
		return readError
	}
	if len(arguments) == 2 {
		return showServiceSetting(command, *settings, strings.TrimSpace(arguments[1]))
	}
	if rendered, renderError := renderStructured(command, settings); rendered || renderError != nil {
		return renderError
	}
	printServiceSettings(command.OutOrStdout(), *settings)
	return nil
}

// serviceSettingValue is a setting's value as a person reads it: an empty one
// is said, not left blank.
func serviceSettingValue(value string) string {
	if value == "" {
		return "(empty)"
	}
	return value
}

// serviceSettingTakes is what a setting accepts: the values of a choice, the
// bounds of a number with its unit, or that it is text.
func serviceSettingTakes(setting client.ServiceSetting) string {
	if len(setting.Options) > 0 {
		values := make([]string, 0, len(setting.Options))
		for _, option := range setting.Options {
			values = append(values, serviceSettingValue(option.Value))
		}
		return strings.Join(values, "|")
	}
	var takes string
	switch {
	case setting.Minimum != nil && setting.Maximum != nil:
		takes = strconv.FormatInt(*setting.Minimum, 10) + " to " + strconv.FormatInt(*setting.Maximum, 10)
	case setting.Minimum != nil:
		takes = "at least " + strconv.FormatInt(*setting.Minimum, 10)
	case setting.Maximum != nil:
		takes = "at most " + strconv.FormatInt(*setting.Maximum, 10)
	default:
		return setting.Kind
	}
	if setting.Unit != "" {
		takes += " " + setting.Unit
	}
	return takes
}

// serviceSettingsUnchangeable is why none of the settings can be changed.
func serviceSettingsUnchangeable(settings client.ServiceSettings) string {
	if settings.UnchangeableReason == "" {
		return "the platform gave no reason"
	}
	return settings.UnchangeableReason
}

// printServiceSettings shows every setting on one line, and how to change one.
func printServiceSettings(out io.Writer, settings client.ServiceSettings) {
	_, _ = fmt.Fprintf(out, "%s settings of service %q (generation %d)\n", settings.Engine, settings.Name, settings.Generation)
	if !settings.Changeable {
		_, _ = fmt.Fprintf(out, "They cannot be changed: %s\n", serviceSettingsUnchangeable(settings))
	}
	if len(settings.Settings) == 0 {
		if settings.Changeable {
			_, _ = fmt.Fprintln(out, "The platform lists no setting.")
		}
		return
	}
	_, _ = fmt.Fprintln(out)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "NAME\tVALUE\tDEFAULT\tTAKES\tTITLE")
	for _, setting := range settings.Settings {
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", setting.Name, serviceSettingValue(setting.Value),
			serviceSettingValue(setting.Default), serviceSettingTakes(setting), setting.Title)
	}
	_ = table.Flush()
	_, _ = fmt.Fprintf(out, "\nRead what one does: ankra services settings %s %s\n", settings.Name, settings.Settings[0].Name)
	if settings.Changeable {
		_, _ = fmt.Fprintf(out, "Change one, after a review: ankra services reconfigure %s --setting %s=<value>\n",
			settings.Name, settings.Settings[0].Name)
	}
}

// showServiceSetting shows one setting in full. A name the service does not
// have exits 3, and says how it is written when only its case differs or the
// engine's own name for it was given.
func showServiceSetting(command *cobra.Command, settings client.ServiceSettings, name string) error {
	for _, setting := range settings.Settings {
		if setting.Name != name {
			continue
		}
		if rendered, renderError := renderStructured(command, setting); rendered || renderError != nil {
			return renderError
		}
		printServiceSetting(command.OutOrStdout(), settings, setting)
		return nil
	}
	for _, setting := range settings.Settings {
		if strings.EqualFold(setting.Name, name) || strings.EqualFold(setting.EngineName, name) {
			return withExitCode(exitNotFound, fmt.Errorf("the setting is written %s, not %s", setting.Name, name))
		}
	}
	if len(settings.Settings) == 0 {
		return withExitCode(exitNotFound, fmt.Errorf("service %q has no settings to show: %s", settings.Name, serviceSettingsUnchangeable(settings)))
	}
	return withExitCode(exitNotFound, fmt.Errorf("%s is not a setting of service %q; 'ankra services settings %s' lists every one",
		name, settings.Name, settings.Name))
}

// printServiceSetting shows everything the platform says about one setting.
func printServiceSetting(out io.Writer, settings client.ServiceSettings, setting client.ServiceSetting) {
	_, _ = fmt.Fprintf(out, "%s (%s, service %q)\n", setting.Name, settings.Engine, settings.Name)
	serviceReconfigurationLine(out, "Title", setting.Title)
	serviceReconfigurationLine(out, "Engine's name", setting.EngineName)
	value := serviceSettingValue(setting.Value)
	if setting.IsDefault {
		value += " (the default)"
	}
	serviceReconfigurationLine(out, "Runs with", value)
	serviceReconfigurationLine(out, "Default", serviceSettingValue(setting.Default))
	serviceReconfigurationLine(out, "Takes", serviceSettingTakes(setting))
	if setting.Pattern != nil {
		serviceReconfigurationLine(out, "Matches", *setting.Pattern)
	}
	serviceReconfigurationLine(out, "Description", setting.Description)
	if len(setting.Options) > 0 {
		_, _ = fmt.Fprintln(out, "  Values:")
		for _, option := range setting.Options {
			_, _ = fmt.Fprintf(out, "    %-16s %s\n", serviceSettingValue(option.Value), serviceSettingOptionWords(option))
		}
	}
	if !settings.Changeable {
		serviceReconfigurationLine(out, "Changeable", "no: "+serviceSettingsUnchangeable(settings))
	}
}

// serviceSettingOptionWords is what the platform says of one value of a
// choice, without repeating the value as its title.
func serviceSettingOptionWords(option client.ServiceSettingOption) string {
	title := option.Title
	if title == option.Value {
		title = ""
	}
	if title != "" && option.Description != "" {
		return strings.TrimSuffix(title, ".") + ". " + option.Description
	}
	return title + option.Description
}

// printServiceSettingsChange shows the engine's own settings a reconfiguration
// moves.
func printServiceSettingsChange(out io.Writer, change client.ServiceSettingsChange) {
	_, _ = fmt.Fprintln(out, "  Settings:")
	width := 16
	for _, moved := range change.Changes {
		width = max(width, len(moved.Name))
	}
	for _, moved := range change.Changes {
		to := serviceSettingValue(moved.To)
		if moved.ToDefault {
			to += " (the default)"
		}
		_, _ = fmt.Fprintf(out, "    %-*s %s -> %s\n", width, moved.Name, serviceSettingValue(moved.From), to)
	}
}

// serviceChangeFlags is a pair of flags that change named values of a
// service: one sets name=value, the other takes the names to return to their
// defaults.
type serviceChangeFlags struct {
	set, reset string
	// what names one of them in full, noun is the word a name is asked for by.
	what, noun string
	// exampleName and exampleValue are a pair the set flag takes.
	exampleName, exampleValue string
	// resets is what returning one to its default means.
	resets string
}

var (
	serviceSettingFlags = serviceChangeFlags{set: "setting", reset: "reset-setting", what: "setting", noun: "setting",
		exampleName: "sync_interval", exampleValue: "always", resets: "return it to its default"}
	servicePostgreSQLParameterFlags = serviceChangeFlags{set: "postgresql-parameter", reset: "reset-postgresql-parameter",
		what: "PostgreSQL parameter", noun: "parameter", exampleName: "work_mem", exampleValue: "16MB",
		resets: "stop setting it so its default applies again"}
)

// serviceChangesFromFlags reads the changes a pair of flags names: the new
// value of each, or nil for one returned to its default. It is nil when
// neither flag is given. Every refusal is a usage error.
func serviceChangesFromFlags(command *cobra.Command, flags serviceChangeFlags) (map[string]*string, error) {
	var changes map[string]*string
	setPairs, _ := command.Flags().GetStringArray(flags.set)
	resetNames, _ := command.Flags().GetStringArray(flags.reset)
	add := func(name string, value *string) error {
		if _, isNamed := changes[name]; isNamed {
			return withExitCode(exitUsage, fmt.Errorf("the %s %s is named twice", flags.what, name))
		}
		if changes == nil {
			changes = map[string]*string{}
		}
		changes[name] = value
		return nil
	}
	for _, pair := range setPairs {
		name, value, isPair := strings.Cut(pair, "=")
		name = strings.TrimSpace(name)
		switch {
		case !isPair || name == "" || strings.ContainsAny(name, " \t"):
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s takes name=value, such as %s=%s; %q is not",
				flags.set, flags.exampleName, flags.exampleValue, pair))
		case strings.TrimSpace(value) == "":
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s %s gives no value; to %s, use --%s %s",
				flags.set, name, flags.resets, flags.reset, name))
		}
		if addError := add(name, &value); addError != nil {
			return nil, addError
		}
	}
	for _, name := range resetNames {
		name = strings.TrimSpace(name)
		if name == "" || strings.ContainsAny(name, " \t=") {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s takes a %s name, such as %s; %q is not",
				flags.reset, flags.noun, flags.exampleName, name))
		}
		if addError := add(name, nil); addError != nil {
			return nil, addError
		}
	}
	return changes, nil
}
