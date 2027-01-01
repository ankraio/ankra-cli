package cmd

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// Changing a running managed service (cluster ankra-otrxtu.46.3,
// ankra-otrxtu.49 and ankra-otrxtu.53): its size settings, its engine's own
// settings, a PostgreSQL service's server parameters, or several of them in
// one review. Like a rotation it is two steps on the platform: prepare a
// reconfiguration review (the platform checks every value against the
// package's bounds and, for PostgreSQL parameters, against the
// catalogue of the major version the service runs and its memory, and stores
// the plan with a digest; nothing changes), show it in the platform's own
// words, and confirm it by that digest only after a yes at the prompt or
// --yes. The confirmation writes the service's stack; the deploy that follows
// applies the change.

func newServicesReconfigureCommand() *cobra.Command {
	reconfigureCommand := &cobra.Command{
		Use:     "reconfigure <service>",
		Aliases: []string{"resize"},
		Short:   "Change a running service's size, settings or PostgreSQL parameters: review what it does, then confirm",
		Long: `Change a running managed service: its size, its engine's own settings, the
server parameters of a PostgreSQL service, or several of them in one review.

--size changes a size setting, by the name the service's package gives it,
such as memory_mib, cpu_millicores, storage_gib, retention_days, replicas
(Valkey) or instances and tier (PostgreSQL; tier 0 is Standard, 1 Production).
'ankra services get <service>' lists, on its Day 2 line, every setting a
resize of that service may change. Storage only grows.

--setting changes one of the engine's own settings, such as when NATS writes
messages to the disk (sync_interval=always). --reset-setting returns one to
the default of the version the service runs. A setting left out keeps its
value. 'ankra services settings <service>' lists every setting the service
can change, with its value, its default and what it takes. Changing any of
them restarts each of the service's pods once.

--postgresql-parameter sets a PostgreSQL server parameter, written as
PostgreSQL writes it (256MB, 5min, on, 0.05). --reset-postgresql-parameter
stops setting one, so PostgreSQL's default applies again. A parameter left
out keeps its value. 'ankra services postgresql-parameters <service>' lists
every parameter the service may set, with its value, default, bounds and
whether changing it restarts the instances.

It is two steps on the platform. First a reconfiguration review is prepared:
the platform checks every value against the package's bounds and, for a
PostgreSQL parameter, against the PostgreSQL version the service runs and the
memory it has, works out what the change does, and stores that plan with a
digest for ten minutes. Preparing changes nothing. A value the platform
refuses is refused here, in its words, and nothing changes. The review shows:

  Size            each setting that moves, from and to
  Settings        each of the engine's own settings that moves, from and to
  PostgreSQL      each parameter that moves, from and to ("default" where
                  the service runs PostgreSQL's default), and whether the
                  change restarts every instance or only reloads PostgreSQL's
                  configuration; the libraries it loads or unloads (and the
                  extensions CloudNativePG creates or drops with them); the
                  shared memory PostgreSQL reserves, before and after; and a
                  warning when max_connections connections each using
                  work_mem could outgrow the memory left beside it
  Effects         what happens to the running service, in the platform's
                  words
  Capacity        on a playground, whether the service still fits its quota

The service changes only when you confirm the review: at the prompt, or with
--yes. Without a terminal to ask on, --yes is required. --review-only shows
the review and confirms nothing. Confirming writes the service's stack; the
deploy that follows applies the change, and the receipt names that operation
so you can follow it with 'ankra cluster operations list <operation> --watch'.

A change that restarts instances restarts them one at a time where the
service has more than one, so a service with a single instance is unavailable
while it restarts.`,
		Example: `  ankra services reconfigure orders-db --size memory_mib=2048 --size instances=3
  ankra services reconfigure events --setting sync_interval=always --review-only
  ankra services reconfigure events --reset-setting sync_interval --yes
  ankra services reconfigure orders-db --postgresql-parameter work_mem=16MB --review-only
  ankra services reconfigure orders-db --postgresql-parameter shared_buffers=512MB --postgresql-parameter max_connections=200 --yes
  ankra services reconfigure orders-db --reset-postgresql-parameter random_page_cost
  ankra services resize cache --size replicas=2 --cluster prod -o json --yes
  ankra services resize metrics --size retention_days=90 --size storage_gib=50`,
		Args: cobra.ExactArgs(1),
		RunE: runServicesReconfigure,
	}
	reconfigureCommand.Flags().StringArray("size", nil,
		"A size setting to change, as name=value (memory_mib=2048); 'ankra services get' lists the ones the service has; repeat for more")
	reconfigureCommand.Flags().StringArray("setting", nil,
		"One of the engine's own settings to change, as name=value (sync_interval=always); 'ankra services settings' lists them; repeat for more")
	reconfigureCommand.Flags().StringArray("reset-setting", nil,
		"One of the engine's own settings to return to its default; repeat for more")
	reconfigureCommand.Flags().StringArray("postgresql-parameter", nil,
		"A PostgreSQL server parameter to set, as name=value (work_mem=16MB); repeat for more")
	reconfigureCommand.Flags().StringArray("reset-postgresql-parameter", nil,
		"A PostgreSQL server parameter to stop setting, so its default applies again; repeat for more")
	reconfigureCommand.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
	reconfigureCommand.Flags().Bool("review-only", false, "Prepare and show the reconfiguration review, but do not confirm it")
	reconfigureCommand.Flags().BoolP("yes", "y", false, "Confirm the reviewed reconfiguration without asking")
	registerStructuredOutputFlags(reconfigureCommand)
	return reconfigureCommand
}

// serviceSizeSettingPattern is the shape of a size setting's name.
var serviceSizeSettingPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// serviceReconfigurationRequestFromFlags reads the changes the flags name.
// Every refusal is a usage error, made before anything is read from or
// prepared on the platform: a malformed pair, a value that is not a whole
// number, a name given twice, or no change at all. Names and values are
// otherwise sent as written, for the platform to judge: it knows the
// service's settings, bounds and PostgreSQL version.
func serviceReconfigurationRequestFromFlags(command *cobra.Command) (client.ServiceReconfigurationRequest, error) {
	var request client.ServiceReconfigurationRequest
	sizes, _ := command.Flags().GetStringArray("size")
	for _, pair := range sizes {
		name, value, isPair := strings.Cut(pair, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !isPair || !serviceSizeSettingPattern.MatchString(name) || value == "" {
			return request, withExitCode(exitUsage, fmt.Errorf("--size takes name=value, such as memory_mib=2048; %q is not", pair))
		}
		amount, parseError := strconv.ParseInt(value, 10, 64)
		if parseError != nil {
			return request, withExitCode(exitUsage, fmt.Errorf("--size %s takes a whole number; %q is not", name, value))
		}
		if _, isNamed := request.Parameters[name]; isNamed {
			return request, withExitCode(exitUsage, fmt.Errorf("--size names %s twice", name))
		}
		if request.Parameters == nil {
			request.Parameters = map[string]int64{}
		}
		request.Parameters[name] = amount
	}
	var changesError error
	if request.Settings, changesError = serviceChangesFromFlags(command, serviceSettingFlags); changesError != nil {
		return request, changesError
	}
	if request.PostgreSQLParameters, changesError = serviceChangesFromFlags(command, servicePostgreSQLParameterFlags); changesError != nil {
		return request, changesError
	}
	if len(request.Parameters) == 0 && len(request.Settings) == 0 && len(request.PostgreSQLParameters) == 0 {
		return request, withExitCode(exitUsage, errors.New(
			"name at least one change: --size name=value, --setting name=value, --reset-setting name, "+
				"--postgresql-parameter name=value or --reset-postgresql-parameter name"))
	}
	return request, nil
}

// serviceReconfigurationFlagsError refuses flags that cannot go together.
func serviceReconfigurationFlagsError(command *cobra.Command) error {
	reviewOnly, _ := command.Flags().GetBool("review-only")
	yes, _ := command.Flags().GetBool("yes")
	if reviewOnly && yes {
		return withExitCode(exitUsage, errors.New("--review-only confirms nothing, so it cannot be combined with --yes"))
	}
	return nil
}

func runServicesReconfigure(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	if flagsError := serviceReconfigurationFlagsError(command); flagsError != nil {
		return flagsError
	}
	request, requestError := serviceReconfigurationRequestFromFlags(command)
	if requestError != nil {
		return requestError
	}
	ctx := command.Context()
	resolved, resolveError := resolveServiceInstance(command, arguments[0])
	if resolveError != nil {
		return resolveError
	}
	// The single read has the generation as it is now; a name resolves
	// through the listing, which may be a moment older.
	instance, readError := apiClient.GetServiceInstance(ctx, resolved.ID)
	if readError != nil {
		return readError
	}
	if instance.ReleasedAt != nil {
		return fmt.Errorf("service %q was retired at %s, so there is nothing to reconfigure", instance.Name, *instance.ReleasedAt)
	}
	request.ExpectedGeneration = instance.Generation
	reconfiguration, prepareError := apiClient.PrepareServiceReconfiguration(ctx, instance.ID, request)
	if prepareError != nil {
		return fmt.Errorf("%w - nothing changed", prepareError)
	}

	human := serviceHumanWriter(command)
	printServiceReconfigurationPlan(human, newServiceNames(command), *reconfiguration)
	if reviewOnly, _ := command.Flags().GetBool("review-only"); reviewOnly {
		if _, renderError := renderStructured(command, reconfiguration); renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(human, "\nNothing changed. Run the command again without --review-only to change the service; "+
			"each run prepares a new review (this one is open until %s).\n", reconfiguration.ExpiresAt)
		return nil
	}
	if reconfiguration.Digest == "" {
		// The confirmation names the reviewed plan by its digest; a review
		// without one cannot be confirmed, and nothing has been sent.
		return fmt.Errorf("the platform's review of reconfiguration %s carries no digest, so it cannot be confirmed; nothing changed", reconfiguration.ID)
	}
	if confirmError := confirmServiceReconfiguration(command, *reconfiguration); confirmError != nil {
		return confirmError
	}
	confirmed, confirmError := apiClient.ConfirmServiceReconfiguration(ctx, instance.ID, reconfiguration.ID, reconfiguration.Digest)
	if confirmError != nil {
		var unexpected *client.UnexpectedResponseError
		switch {
		case errors.As(confirmError, &unexpected) && unexpected.StatusCode == http.StatusConflict:
			return fmt.Errorf("%w - nothing changed: the platform refused the confirmation for the reason above; when the service "+
				"changed since the reconfiguration was reviewed or the review expired, run the command again to review it again", confirmError)
		case errors.As(confirmError, &unexpected) && unexpected.StatusCode < http.StatusInternalServerError:
			return fmt.Errorf("%w - nothing changed", confirmError)
		}
		// No answer came back, or a server error did: the confirmation
		// writes the service's stack before it answers, so it may have been
		// written. A second review says which.
		return fmt.Errorf("%w - the confirmation may have been written: run 'ankra services get %s', "+
			"or the command again, whose review says the change is already in place when it is", confirmError, instance.Name)
	}
	if confirmed.ConfirmedAt == nil {
		// A 200 that does not record the confirmation is not read as one.
		return fmt.Errorf("the platform answered the confirmation of reconfiguration %s without recording it as confirmed (state %s); "+
			"check with 'ankra services get %s' before changing it again", confirmed.ID, confirmed.State, instance.Name)
	}
	if rendered, renderError := renderStructured(command, confirmed); rendered || renderError != nil {
		return renderError
	}
	printServiceReconfigurationReceipt(command.OutOrStdout(), instance.Name, *confirmed)
	return nil
}

// confirmServiceReconfiguration asks for a yes before the reconfiguration is
// confirmed. --yes skips the question. Without a terminal to ask on, --yes is
// required: the refusal exits 4 like a declined prompt, and says how to go
// on. The question and its answer go to stderr, so -o json|yaml stays
// parseable.
func confirmServiceReconfiguration(command *cobra.Command, reconfiguration client.ServiceReconfiguration) error {
	if yes, _ := command.Flags().GetBool("yes"); yes {
		return nil
	}
	serviceName := reconfiguration.Plan.Name
	errOut := command.ErrOrStderr()
	if !promptIsInteractive(command.InOrStdin()) {
		return withExitCode(exitCancelled, fmt.Errorf("nothing changed: reconfiguring service %q needs a yes, and there is no terminal "+
			"to ask on; read the review and run the command again with --yes to change it (--review-only shows the review without asking)",
			serviceName))
	}
	prompt := fmt.Sprintf("\nChange service %q as reviewed above?", serviceName)
	if postgresql := reconfiguration.Plan.PostgreSQL; postgresql != nil && postgresql.Restart {
		prompt += " Its PostgreSQL instances restart."
	}
	if settings := reconfiguration.Plan.Settings; settings != nil && len(settings.Changes) > 0 {
		prompt += " Each of its pods restarts once."
	}
	if promptError := confirmPrompt(command.InOrStdin(), errOut, prompt+" [y/N]: ", false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			_, _ = fmt.Fprintln(errOut, "Nothing changed: the service stays as it is.")
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// serviceTierNames are the names of PostgreSQL's tier values.
var serviceTierNames = map[int64]string{0: "Standard", 1: "Production"}

// serviceSizeValue is a size setting's value as a person reads it: a tier
// with its name, any other with its unit.
func serviceSizeValue(setting string, value int64, unit string) string {
	if name, isNamed := serviceTierNames[value]; setting == "tier" && isNamed {
		return fmt.Sprintf("%d (%s)", value, name)
	}
	if unit == "" {
		return strconv.FormatInt(value, 10)
	}
	return fmt.Sprintf("%d %s", value, unit)
}

// servicePostgreSQLValue is one side of a parameter change: the value the
// service sets, or the default it runs with when it sets none.
func servicePostgreSQLValue(value *string, defaultValue string) string {
	if value == nil {
		return "default (" + defaultValue + ")"
	}
	return *value
}

// servicePostgreSQLLibraries names libraries, marking each whose extension
// CloudNativePG creates or drops with it.
func servicePostgreSQLLibraries(libraries []client.ServicePostgreSQLLibrary, extensionNote string) string {
	names := make([]string, 0, len(libraries))
	for _, library := range libraries {
		name := library.Name
		if library.IsExtension {
			name += " (" + extensionNote + ")"
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}

// printServiceReconfigurationPlan shows a reconfiguration review: what moves,
// how a PostgreSQL parameter change applies, every effect in the platform's
// words, and the capacity verdict on a playground.
func printServiceReconfigurationPlan(out io.Writer, names *serviceNames, reconfiguration client.ServiceReconfiguration) {
	plan := reconfiguration.Plan
	_, _ = fmt.Fprintf(out, "Reconfiguration review %s of service %q (generation %d)\n", reconfiguration.ID, plan.Name, plan.Generation)
	serviceReconfigurationLine(out, "Cluster", names.clusterWithID(plan.ClusterID))
	state := reconfiguration.State
	if state == client.ServiceReconfigurationPending || state == client.ServiceReconfigurationExpired {
		state += " (window ends " + reconfiguration.ExpiresAt + ")"
	}
	serviceReconfigurationLine(out, "State", state)
	serviceReconfigurationLine(out, "Stack", plan.StackName)
	if len(plan.Changes) > 0 {
		_, _ = fmt.Fprintln(out, "  Size:")
		for _, change := range plan.Changes {
			_, _ = fmt.Fprintf(out, "    %-16s %s -> %s\n", change.Parameter, serviceSizeValue(change.Parameter, change.From, change.Unit),
				serviceSizeValue(change.Parameter, change.To, change.Unit))
		}
	}
	if plan.Settings != nil && len(plan.Settings.Changes) > 0 {
		printServiceSettingsChange(out, *plan.Settings)
	}
	if postgresql := plan.PostgreSQL; postgresql != nil {
		printServicePostgreSQLParametersChange(out, *postgresql)
	}
	if len(plan.StorageClasses) > 0 {
		serviceReconfigurationLine(out, "Storage classes", strings.Join(plan.StorageClasses, ", ")+" (each allows volume expansion)")
	}
	if len(plan.Effects) > 0 {
		_, _ = fmt.Fprintln(out, "  Effects:")
		for _, effect := range plan.Effects {
			_, _ = fmt.Fprintf(out, "    - %s\n", effect)
		}
	}
	if capacity := reconfiguration.Capacity; capacity != nil && capacity.State != "" && capacity.State != "unchecked" {
		serviceReconfigurationLine(out, "Capacity", strings.TrimSpace(capacity.State+": "+capacity.Reason))
	}
	if len(plan.Variables) > 0 {
		variables := make([]string, 0, len(plan.Variables))
		for _, variable := range plan.Variables {
			variables = append(variables, variable.Name)
		}
		serviceReconfigurationLine(out, "Sets on stack", strings.Join(variables, ", "))
	}
	serviceReconfigurationLine(out, "Digest", reconfiguration.Digest)
}

// printServicePostgreSQLParametersChange shows what a reconfiguration changes
// of a PostgreSQL service's server parameters and how it applies.
func printServicePostgreSQLParametersChange(out io.Writer, postgresql client.ServicePostgreSQLParametersChange) {
	_, _ = fmt.Fprintf(out, "  PostgreSQL %d parameters:\n", postgresql.PostgreSQLMajor)
	width := 16
	for _, change := range postgresql.Changes {
		width = max(width, len(change.Name))
	}
	for _, change := range postgresql.Changes {
		applies := ""
		if change.Restart {
			applies = "   (read at start)"
		}
		_, _ = fmt.Fprintf(out, "    %-*s %s -> %s%s\n", width, change.Name, servicePostgreSQLValue(change.From, change.Default),
			servicePostgreSQLValue(change.To, change.Default), applies)
	}
	if postgresql.Restart {
		serviceReconfigurationLine(out, "Applies by", "restarting every instance")
	} else {
		serviceReconfigurationLine(out, "Applies by", "reloading PostgreSQL's configuration; no instance restarts")
	}
	serviceReconfigurationLine(out, "Loads", servicePostgreSQLLibraries(postgresql.Loaded, "and creates its extension in every database"))
	serviceReconfigurationLine(out, "Unloads", servicePostgreSQLLibraries(postgresql.Unloaded, "and drops its extension from every database"))
	if postgresql.SharedMemoryFromMiB != postgresql.SharedMemoryToMiB {
		serviceReconfigurationLine(out, "Shared memory", fmt.Sprintf("about %d MiB -> about %d MiB, reserved at start",
			postgresql.SharedMemoryFromMiB, postgresql.SharedMemoryToMiB))
	}
	if postgresql.WorkingMemoryMiB > 0 {
		serviceReconfigurationLine(out, "Warning", fmt.Sprintf("max_connections connections each using work_mem once come to %d MiB, "+
			"more than the memory left beside the shared memory", postgresql.WorkingMemoryMiB))
	}
}

// printServiceReconfigurationReceipt shows a confirmed reconfiguration and
// how to follow the operation that applies it.
func printServiceReconfigurationReceipt(out io.Writer, serviceName string, reconfiguration client.ServiceReconfiguration) {
	_, _ = fmt.Fprintf(out, "\nThe reconfiguration of service %q is confirmed (reconfiguration %s, confirmed %s).\n",
		serviceName, reconfiguration.ID, valueOr(reconfiguration.ConfirmedAt, "-"))
	if reconfiguration.OperationID != nil {
		serviceReconfigurationLine(out, "Operation", *reconfiguration.OperationID)
		_, _ = fmt.Fprintf(out, "The deploy that applies it is running; follow it with 'ankra cluster operations list %s --watch'.\n",
			*reconfiguration.OperationID)
	} else {
		_, _ = fmt.Fprintln(out, "The service's stack holds the new values; the platform deploys them once the cluster can take an "+
			"operation ('ankra cluster operations list' shows it then).")
	}
	if capacity := reconfiguration.Capacity; capacity != nil && capacity.State == "unknown" {
		serviceReconfigurationLine(out, "Capacity", "unknown: "+capacity.Reason)
	}
}

// The PostgreSQL parameters a service may set, read from the catalogue of
// the major version it runs (cluster ankra-otrxtu.49).

func newServicesPostgreSQLParametersCommand() *cobra.Command {
	parametersCommand := &cobra.Command{
		Use:   "postgresql-parameters <service> [parameter]",
		Short: "List the PostgreSQL server parameters a service may set, with its values, defaults and bounds",
		Long: `List the PostgreSQL server parameters a managed PostgreSQL service may set,
read from the catalogue of the PostgreSQL major version it runs, by group:

  NAME       the parameter
  VALUE      the value the service sets; "-" where it runs the default
  DEFAULT    the default of the PostgreSQL version it runs
  ALLOWED    the bounds of a number (with its unit), or the values an enum
             or list takes
  APPLIES    restart: PostgreSQL reads it only at start, so changing it
             restarts every instance; reload: a configuration reload
             applies it; new connections: a reload reaches connections
             opened after it

Name a parameter to see all of it: what it does, its note, the library it
belongs to, and when PostgreSQL reads it. A parameter a managed service may
not set shows the platform's reason instead.

Below the list come the parameters the service's stack sets outside
Services, which a reconfiguration can only remove, and the parameters a
managed service may not set.

Change them with 'ankra services reconfigure <service> --postgresql-parameter
name=value'. When the service's version of the package has no input for its
parameters, the list says so and why, and nothing can be changed until the
service is updated.`,
		Example: `  ankra services postgresql-parameters orders-db
  ankra services postgresql-parameters orders-db --set-only
  ankra services postgresql-parameters orders-db shared_buffers
  ankra services postgresql-parameters orders-db -o json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: runServicesPostgreSQLParameters,
	}
	parametersCommand.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
	parametersCommand.Flags().Bool("set-only", false, "List only the parameters the service sets a value for")
	registerStructuredOutputFlags(parametersCommand)
	return parametersCommand
}

func runServicesPostgreSQLParameters(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	setOnly, _ := command.Flags().GetBool("set-only")
	if setOnly && len(arguments) == 2 {
		return withExitCode(exitUsage, errors.New("--set-only filters the list, so it cannot be combined with a parameter name"))
	}
	resolved, resolveError := resolveServiceInstance(command, arguments[0])
	if resolveError != nil {
		return resolveError
	}
	parameters, readError := apiClient.GetServicePostgreSQLParameters(command.Context(), resolved.ID)
	if readError != nil {
		return readError
	}
	if len(arguments) == 2 {
		return showServicePostgreSQLParameter(command, *parameters, strings.TrimSpace(arguments[1]))
	}
	if setOnly {
		listed := *parameters
		listed.Parameters = slices.DeleteFunc(slices.Clone(parameters.Parameters), func(parameter client.ServicePostgreSQLParameter) bool {
			return parameter.Value == nil
		})
		parameters = &listed
	}
	if rendered, renderError := renderStructured(command, parameters); rendered || renderError != nil {
		return renderError
	}
	printServicePostgreSQLParameters(command.OutOrStdout(), *parameters, setOnly)
	return nil
}

// servicePostgreSQLLoaded is the libraries PostgreSQL loads for the
// service: those whose parameters it sets any of.
func servicePostgreSQLLoaded(parameters client.ServicePostgreSQLParameters) map[string]bool {
	loaded := map[string]bool{}
	for _, parameter := range parameters.Parameters {
		if parameter.Library != "" && parameter.Value != nil {
			loaded[parameter.Library] = true
		}
	}
	return loaded
}

// servicePostgreSQLApplies says in a word or two when a change of the
// parameter takes effect. Setting a parameter of a library the service does
// not load yet loads it, and that restarts every instance whatever the
// parameter's own context.
func servicePostgreSQLApplies(parameter client.ServicePostgreSQLParameter, loaded map[string]bool) string {
	switch {
	case parameter.Restart || parameter.Context == "postmaster":
		return "restart"
	case parameter.Library != "" && !loaded[parameter.Library]:
		return "restart (loads " + parameter.Library + ")"
	case parameter.Context == "backend" || parameter.Context == "superuser-backend":
		return "new connections"
	case parameter.Context == "sighup" || parameter.Context == "superuser" || parameter.Context == "user":
		return "reload"
	}
	return parameter.Context
}

// servicePostgreSQLAllowed is what a parameter accepts: the bounds of a
// number, with its unit, or the values of an enum or list.
func servicePostgreSQLAllowed(parameter client.ServicePostgreSQLParameter) string {
	if len(parameter.Values) > 0 {
		allowed := strings.Join(parameter.Values, "|")
		if parameter.Type == "list" {
			allowed = "list of " + allowed
		}
		return allowed
	}
	var allowed string
	switch {
	case parameter.Minimum != "" && parameter.Maximum != "":
		allowed = parameter.Minimum + " to " + parameter.Maximum
	case parameter.Minimum != "":
		allowed = "at least " + parameter.Minimum
	case parameter.Maximum != "":
		allowed = "at most " + parameter.Maximum
	default:
		allowed = "any " + parameter.Type
	}
	if parameter.Unit != "" {
		allowed += " (a bare number is " + parameter.Unit + ")"
	}
	return allowed
}

// printServicePostgreSQLParameters shows the parameters by group, then those
// set outside Services and those not offered.
func printServicePostgreSQLParameters(out io.Writer, parameters client.ServicePostgreSQLParameters, setOnly bool) {
	_, _ = fmt.Fprintf(out, "PostgreSQL %d parameters of service %q (generation %d; catalogue of PostgreSQL %s)\n",
		parameters.PostgreSQLMajor, parameters.Name, parameters.Generation, parameters.CatalogueVersion)
	_, _ = fmt.Fprintf(out, "Each instance has %d MiB of memory and %d GiB of storage; PostgreSQL reserves about %d MiB of shared memory at start.\n",
		parameters.MemoryMiB, parameters.StorageGiB, parameters.SharedMemoryMiB)
	if !parameters.Changeable {
		reason := parameters.UnchangeableReason
		if reason == "" {
			reason = "the platform gave no reason"
		}
		_, _ = fmt.Fprintf(out, "They cannot be changed: %s\n", reason)
	}
	if len(parameters.Parameters) == 0 {
		if setOnly {
			_, _ = fmt.Fprintln(out, "\nThe service sets no parameter: every one runs at PostgreSQL's default.")
		} else {
			_, _ = fmt.Fprintln(out, "\nThe catalogue lists no parameter the service may set.")
		}
	}
	// --set-only keeps every parameter that has a value, so the libraries
	// read off this list are the ones the service loads either way.
	loaded := servicePostgreSQLLoaded(parameters)
	// A line without a tab ends a block of aligned columns, so each group's
	// heading starts its own.
	group := ""
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, parameter := range parameters.Parameters {
		if parameter.Group != group {
			group = parameter.Group
			_, _ = fmt.Fprintf(table, "\n%s\n", group)
			_, _ = fmt.Fprintln(table, "  NAME\tVALUE\tDEFAULT\tALLOWED\tAPPLIES")
		}
		_, _ = fmt.Fprintf(table, "  %s\t%s\t%s\t%s\t%s\n", parameter.Name, valueOr(parameter.Value, "-"), parameter.Default,
			servicePostgreSQLAllowed(parameter), servicePostgreSQLApplies(parameter, loaded))
	}
	_ = table.Flush()
	if len(parameters.Unlisted) > 0 {
		_, _ = fmt.Fprintln(out, "\nSet outside Services (a reconfiguration can only remove these, with --reset-postgresql-parameter):")
		for _, name := range slices.Sorted(maps.Keys(parameters.Unlisted)) {
			_, _ = fmt.Fprintf(out, "  %s = %s\n", name, parameters.Unlisted[name])
		}
	}
	if len(parameters.NotOffered) > 0 && !setOnly {
		notOffered := make([]string, 0, len(parameters.NotOffered))
		for _, parameter := range parameters.NotOffered {
			notOffered = append(notOffered, parameter.Name)
		}
		_, _ = fmt.Fprintf(out, "\nNot offered on a managed service (name one to see why): %s\n", strings.Join(notOffered, ", "))
	}
}

// showServicePostgreSQLParameter shows one parameter in full, or why a
// managed service may not set it. A name the catalogue does not hold exits 3,
// and says how it is written when only its case differs.
func showServicePostgreSQLParameter(command *cobra.Command, parameters client.ServicePostgreSQLParameters, name string) error {
	for _, parameter := range parameters.Parameters {
		if parameter.Name != name {
			continue
		}
		if rendered, renderError := renderStructured(command, parameter); rendered || renderError != nil {
			return renderError
		}
		printServicePostgreSQLParameter(command.OutOrStdout(), parameters, parameter)
		return nil
	}
	for _, notOffered := range parameters.NotOffered {
		if notOffered.Name != name {
			continue
		}
		if rendered, renderError := renderStructured(command, notOffered); rendered || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "%s cannot be set on a managed PostgreSQL service: %s\n", notOffered.Name, notOffered.Reason)
		return nil
	}
	known := make([]string, 0, len(parameters.Parameters)+len(parameters.NotOffered))
	for _, parameter := range parameters.Parameters {
		known = append(known, parameter.Name)
	}
	for _, notOffered := range parameters.NotOffered {
		known = append(known, notOffered.Name)
	}
	for _, candidate := range known {
		if strings.EqualFold(candidate, name) {
			return withExitCode(exitNotFound, fmt.Errorf("the parameter is written %s, not %s", candidate, name))
		}
	}
	return withExitCode(exitNotFound, fmt.Errorf("%s is not a PostgreSQL %d parameter the catalogue lists for service %q; "+
		"'ankra services postgresql-parameters %s' lists every one", name, parameters.PostgreSQLMajor, parameters.Name, parameters.Name))
}

// printServicePostgreSQLParameter shows everything the catalogue says about
// one parameter, and what the service sets.
func printServicePostgreSQLParameter(out io.Writer, parameters client.ServicePostgreSQLParameters, parameter client.ServicePostgreSQLParameter) {
	_, _ = fmt.Fprintf(out, "%s (PostgreSQL %d, service %q)\n", parameter.Name, parameters.PostgreSQLMajor, parameters.Name)
	serviceReconfigurationLine(out, "Group", parameter.Group)
	serviceReconfigurationLine(out, "Type", parameter.Type)
	serviceReconfigurationLine(out, "Allowed", servicePostgreSQLAllowed(parameter))
	serviceReconfigurationLine(out, "Default", parameter.Default)
	serviceReconfigurationLine(out, "Service sets", valueOr(parameter.Value, "nothing; it runs the default"))
	serviceReconfigurationLine(out, "Runs with", parameter.Effective)
	loaded := servicePostgreSQLLoaded(parameters)
	applies := map[string]string{
		"restart":         "only at start: changing it restarts every instance",
		"reload":          "on a configuration reload; no instance restarts",
		"new connections": "when a connection opens: a reload reaches connections opened after it",
	}[servicePostgreSQLApplies(parameter, loaded)]
	switch {
	case parameter.Library != "" && !loaded[parameter.Library] && !parameter.Restart && parameter.Context != "postmaster":
		applies = "on a configuration reload, but setting it loads " + parameter.Library + ", which restarts every instance"
	case applies == "":
		applies = parameter.Context
	}
	if parameter.Context == "superuser" || parameter.Context == "user" {
		applies += "; a role or a database can also set it for itself, which takes precedence over the service's value"
	}
	serviceReconfigurationLine(out, "Read", applies)
	if parameter.Library != "" {
		serviceReconfigurationLine(out, "Library", parameter.Library+": PostgreSQL loads it while the service sets any of its parameters; "+
			"loading it, or removing the last of them, restarts every instance")
	}
	serviceReconfigurationLine(out, "Description", parameter.Description)
	serviceReconfigurationLine(out, "Note", parameter.Note)
	if !parameters.Changeable {
		serviceReconfigurationLine(out, "Changeable", "no: "+parameters.UnchangeableReason)
	}
}

// serviceReconfigurationLine prints one labelled line of a reconfiguration
// review, a receipt or a parameter; an empty value prints nothing.
func serviceReconfigurationLine(out io.Writer, label string, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "  %-17s %s\n", label+":", value)
}
