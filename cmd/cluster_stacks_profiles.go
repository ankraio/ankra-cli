package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func registerNamespaceStackParameterFlag(command *cobra.Command) {
	command.Flags().StringSlice("parameter", nil, "Turn a value the plan suggests, such as a hostname, into a parameter, by its id in the plan")
}

func printSuggestedParameters(output io.Writer, plan *client.NamespaceStackPlan) {
	if len(plan.Parameters) == 0 {
		return
	}
	_, _ = fmt.Fprintln(output, "\nValues of this cluster you can turn into parameters with --parameter <id>:")
	for _, parameter := range plan.Parameters {
		state := ""
		if parameter.Accepted {
			state = " (accepted)"
		}
		_, _ = fmt.Fprintf(output, "  %s: %s %s%s\n", parameter.ID, strings.ReplaceAll(parameter.Kind, "_", " "), parameter.Value, state)
	}
}

func newClusterStacksMapCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "map --namespace <namespace>",
		Short: "Show how what runs in chosen namespaces belongs together, and why",
		Long: `Show how what runs in the namespaces you name belongs together: the Stacks it
suggests with their members and what each member waits for, the groups of objects
behind them with the reason, and what stays behind. Nothing changes.

Read it before 'ankra cluster stacks plan', which shows exactly what each Stack
would hold. --graph adds every object and connection to -o json and -o yaml.

Where the platform does not offer Namespaces to a Stack to your organisation, it
answers not found (exit 3). Needs kubernetes.read on the cluster.`,
		Example: `  ankra cluster stacks map --namespace shop
  ankra cluster stacks map --namespace shop,billing --stack shop
  ankra cluster stacks map --namespace shop --graph -o json`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			namespaces, _ := command.Flags().GetStringSlice("namespace")
			mapQuery := client.NamespaceStackMapQuery{Namespaces: nonEmptyNamespaces(namespaces)}
			mapQuery.Stack, _ = command.Flags().GetString("stack")
			mapQuery.IncludeGraph, _ = command.Flags().GetBool("graph")
			switch {
			case len(mapQuery.Namespaces) == 0:
				return withExitCode(exitUsage, errors.New("name the namespaces to read with --namespace"))
			case len(mapQuery.Namespaces) > namespaceInventoryMaximumNamespaces:
				return withExitCode(exitUsage, fmt.Errorf("name at most %d namespaces in one map; you named %d",
					namespaceInventoryMaximumNamespaces, len(mapQuery.Namespaces)))
			case mapQuery.IncludeGraph && format == outputDefault:
				return withExitCode(exitUsage, errors.New("--graph is for -o json and -o yaml"))
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			relationshipMap, mapError := apiClient.GetNamespaceStackMap(command.Context(), cluster.ID, mapQuery)
			if mapError != nil {
				return fmt.Errorf("reading the map of cluster %s: %w", cluster.Name, mapError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, relationshipMap)
			}
			printNamespaceStackMap(command.OutOrStdout(), cluster.Name, relationshipMap)
			return nil
		},
	}
	command.Flags().StringSliceP("namespace", "n", nil, "Namespace to read (repeat or comma-separate, 1 to 20)")
	command.Flags().String("stack", "", "Show only this suggested Stack")
	command.Flags().Bool("graph", false, "Add every object and connection to -o json and -o yaml")
	registerStructuredOutputFlags(command)
	return command
}

func printNamespaceStackMap(out io.Writer, clusterName string, relationshipMap *client.NamespaceStackMap) {
	_, _ = fmt.Fprintf(out, "Cluster:     %s\n", clusterName)
	_, _ = fmt.Fprintf(out, "Namespaces:  %s\n", strings.Join(relationshipMap.Namespaces, ", "))
	_, _ = fmt.Fprintf(out, "Read:        %s, %s\n",
		pluralCount(relationshipMap.Summary.Nodes, "object"), pluralCount(relationshipMap.Summary.Edges, "connection"))
	switch {
	case len(relationshipMap.Stacks) > 0:
	case len(relationshipMap.NotRead) > 0:
		_, _ = fmt.Fprintln(out, "\nThe map suggests no Stack from what could be read. Not everything was, so there may be more; see \"Not read\" below.")
	default:
		_, _ = fmt.Fprintln(out, "\nThe map suggests no Stack. 'ankra cluster inventory' says who manages each object.")
	}
	for _, stack := range relationshipMap.Stacks {
		_, _ = fmt.Fprintf(out, "\nStack %s", stack.Name)
		if stack.DeployWave != nil {
			_, _ = fmt.Fprintf(out, " (deploy wave %d)", *stack.DeployWave)
		}
		_, _ = fmt.Fprintf(out, ": %s\n", stack.Reason)
		rows := make([]table.Row, 0, len(stack.Members))
		for _, member := range stack.Members {
			waitsFor := make([]string, 0, len(member.Parents))
			for _, parent := range member.Parents {
				waitsFor = append(waitsFor, parent.Name)
			}
			rows = append(rows, table.Row{member.Name, member.Kind, orDash(member.Namespace), orDash(strings.Join(waitsFor, ", "))})
		}
		renderRoundedTable(out, table.Row{"Member", "Kind", "Namespace", "Waits for"}, rows)
	}
	if len(relationshipMap.Groups) > 0 {
		_, _ = fmt.Fprintln(out, "\nWhat belongs together:")
		for _, group := range relationshipMap.Groups {
			_, _ = fmt.Fprintf(out, "  %s (%s, %s): %s\n", group.Name, pluralCount(len(group.Nodes), "object"), strings.ReplaceAll(group.Status, "_", " "), group.Reason)
		}
	}
	if len(relationshipMap.Questions) > 0 {
		_, _ = fmt.Fprintln(out, "\nTo know:")
		for _, question := range relationshipMap.Questions {
			_, _ = fmt.Fprintf(out, "  %s", question.Question)
			if question.Proposed != "" {
				_, _ = fmt.Fprintf(out, " (the map assumes: %s)", question.Proposed)
			}
			_, _ = fmt.Fprintln(out)
		}
	}
	printTypesNotRead(out, relationshipMap.NotRead)
}

func newClusterStacksCreateProfilesCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "create-profiles --namespace <namespace>",
		Short: "Write stack profile drafts of what runs in chosen namespaces",
		Long: `Write one stack profile draft for each Stack of the plan 'ankra cluster stacks plan'
shows for the same flags, so what runs in the namespaces can be launched on
another cluster. Nothing is published and nothing on the cluster changes.

Secret values are never copied: each one becomes an input that has to be filled in
at launch. --parameter turns a value of this cluster, such as a hostname, into an
input too. When your organisation already has a profile of that name, the draft
becomes its next version; --name gives a Stack's profile another name.

The command shows the plan and asks first, and writes only that plan. --yes skips the question, and then
--plan-digest has to name the plan you reviewed: when something has changed
since, nothing is written and the command exits 8.

Exit 8 also means the plan has open questions or every draft was refused. Exit 1
after the writing started means not every draft was written, and the output says
which. Where the platform does not offer this to your organisation, it answers
not found (exit 3).

Needs kubernetes.read on the cluster and profiles.write.`,
		Example: `  ankra cluster stacks create-profiles --namespace shop
  ankra cluster stacks create-profiles --namespace shop --name shop=web-shop
  ankra cluster stacks create-profiles --namespace shop --plan-digest sha256:4f0c... --yes -o json`,
		Args: cobra.NoArgs,
		RunE: runClusterStacksCreateProfiles,
	}
	registerNamespaceStackPlanFlags(command)
	registerNamespaceStackParameterFlag(command)
	command.Flags().StringSlice("name", nil, "Name of a Stack's profile, as <stack>=<profile name> (default: the Stack's name)")
	command.Flags().String("plan-digest", "", "Write only this plan, as 'ankra cluster stacks plan' printed it")
	command.Flags().BoolP("yes", "y", false, "Skip the question (needs --plan-digest)")
	registerStructuredOutputFlags(command)
	return command
}

func profileNamesFromFlags(command *cobra.Command) (map[string]string, error) {
	given, _ := command.Flags().GetStringSlice("name")
	if len(given) == 0 {
		return nil, nil
	}
	names := make(map[string]string, len(given))
	for _, pair := range given {
		stack, name, isPair := strings.Cut(pair, "=")
		stack, name = strings.TrimSpace(stack), strings.TrimSpace(name)
		if !isPair || stack == "" || name == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--name %q is not <stack>=<profile name>", pair))
		}
		if _, isRepeated := names[stack]; isRepeated {
			return nil, withExitCode(exitUsage, fmt.Errorf("--name gives Stack %s two names", stack))
		}
		names[stack] = name
	}
	return names, nil
}

func runClusterStacksCreateProfiles(command *cobra.Command, _ []string) error {
	reviewedDigest, _ := command.Flags().GetString("plan-digest")
	reviewedDigest = strings.TrimSpace(reviewedDigest)
	isConfirmed, _ := command.Flags().GetBool("yes")
	if isConfirmed && reviewedDigest == "" {
		return withExitCode(exitUsage, errors.New(
			"--yes needs --plan-digest: the plan you reviewed, as 'ankra cluster stacks plan' prints it. Leave --yes out to see the Stacks and be asked"))
	}
	profileNames, namesError := profileNamesFromFlags(command)
	if namesError != nil {
		return namesError
	}
	request, requestError := namespaceStackPlanRequest(command)
	if requestError != nil {
		return requestError
	}
	cluster, clusterError := resolveActiveCluster(command)
	if clusterError != nil {
		return clusterError
	}
	plan, planError := apiClient.GetNamespaceStackPlan(command.Context(), cluster.ID, request)
	if planError != nil {
		return fmt.Errorf("reading the plan of cluster %s: %w", cluster.Name, planError)
	}
	if refusal := refuseProfilesOfPlan(command.ErrOrStderr(), plan, reviewedDigest, profileNames); refusal != nil {
		return refusal
	}
	if !isConfirmed {
		printNamespaceStackPlan(command.ErrOrStderr(), cluster.Name, plan)
		_, _ = fmt.Fprintln(command.ErrOrStderr())
	}
	stackNames := make([]string, 0, len(plan.Stacks))
	for _, stack := range plan.Stacks {
		stackNames = append(stackNames, stack.Name)
	}
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf(
		"This writes %s from cluster '%s': %s. Nothing is published.",
		pluralCount(len(stackNames), "stack profile draft"), cluster.Name, strings.Join(stackNames, ", "))); confirmError != nil {
		return confirmError
	}
	written, writeError := apiClient.CreateNamespaceStackProfiles(command.Context(), cluster.ID, client.NamespaceStackProfilesRequest{
		NamespaceStackPlanRequest: request, PlanDigest: plan.PlanDigest, ProfileNames: profileNames})
	if writeError != nil {
		wrapped := fmt.Errorf("writing the stack profile drafts: %w", writeError)
		var refused *client.UnexpectedResponseError
		if errors.As(writeError, &refused) && refused.StatusCode == http.StatusConflict {
			return withExitCode(exitBlocked, wrapped)
		}
		if unconfirmed := unconfirmedWrite("writing the stack profile drafts", "ankra stack-profiles drafts list", writeError); unconfirmed != nil {
			return unconfirmed
		}
		return wrapped
	}
	rendered, renderError := renderStructured(command, written)
	if renderError != nil {
		return renderError
	}
	if !rendered {
		printNamespaceStackProfiles(command.OutOrStdout(), written)
	}
	return namespaceStackProfilesOutcome(written)
}

func refuseProfilesOfPlan(errorOutput io.Writer, plan *client.NamespaceStackPlan, reviewedDigest string, profileNames map[string]string) error {
	if reviewedDigest != "" && reviewedDigest != plan.PlanDigest {
		return withExitCode(exitBlocked, fmt.Errorf(
			"the plan is not the one you reviewed: it is %s now. Nothing was written. Read it again with 'ankra cluster stacks plan'", plan.PlanDigest))
	}
	if !plan.Ready {
		printNamespaceStackQuestions(errorOutput, plan)
		return withExitCode(exitBlocked, errors.New(
			"the plan has open questions, so nothing was written. Answer the ones marked \"must answer\" with the flags shown"))
	}
	if len(plan.Stacks) == 0 {
		return withExitCode(exitBlocked, errors.New("the plan holds no Stack, so there is nothing to write"))
	}
	for stackName := range profileNames {
		isPlanned := false
		for _, stack := range plan.Stacks {
			isPlanned = isPlanned || stack.Name == stackName
		}
		if !isPlanned {
			return withExitCode(exitUsage, fmt.Errorf("--name gives a name to Stack %s, which is not in the plan", stackName))
		}
	}
	return nil
}

func printNamespaceStackProfiles(out io.Writer, written *client.NamespaceStackProfiles) {
	for _, profile := range written.Profiles {
		switch profile.Outcome {
		case client.NamespaceStackProfileCreated:
			_, _ = fmt.Fprintf(out, "Stack %s: wrote draft %s of profile %s", profile.Stack, profile.DraftID, profile.Name)
			if profile.ExistingProfileID != "" {
				_, _ = fmt.Fprint(out, ", as its next version")
			}
			_, _ = fmt.Fprintln(out, ".")
			for _, parameter := range profile.Parameters {
				if parameter.Required {
					_, _ = fmt.Fprintf(out, "  Asks at launch for %s (%s)\n", parameter.Name, orDash(parameter.Type))
				}
			}
			for _, wait := range profile.WaitsOutside {
				_, _ = fmt.Fprintf(out, "  Left out: waiting for %s %s, which is in another Stack\n", wait.Kind, wait.Name)
			}
		case client.NamespaceStackProfileRefused:
			_, _ = fmt.Fprintf(out, "Stack %s: refused. %s\n", profile.Stack, profile.Refusal)
		case client.NamespaceStackProfileFailed:
			_, _ = fmt.Fprintf(out, "Stack %s: writing failed. %s\n", profile.Stack, profile.Failure)
		case client.NamespaceStackProfileNotAttempted:
			_, _ = fmt.Fprintf(out, "Stack %s: not written. %s\n", profile.Stack, profile.Failure)
		default:
			_, _ = fmt.Fprintf(out, "Stack %s: not known. The platform answered %q, which this version of the CLI does not know.\n", profile.Stack, profile.Outcome)
		}
		for _, warning := range profile.Warnings {
			_, _ = fmt.Fprintf(out, "  Warning: %s\n", warning)
		}
	}
	if written.Detail != "" {
		_, _ = fmt.Fprintln(out, written.Detail)
	}
}

func namespaceStackProfilesOutcome(written *client.NamespaceStackProfiles) error {
	createdCount, refusedCount := 0, 0
	for _, profile := range written.Profiles {
		switch profile.Outcome {
		case client.NamespaceStackProfileCreated:
			createdCount++
		case client.NamespaceStackProfileRefused:
			refusedCount++
		}
	}
	total := len(written.Profiles)
	switch {
	case total == 0:
		return withExitCode(exitError, errors.New("the platform did not say what became of the drafts"))
	case createdCount == total:
		return nil
	case refusedCount == total:
		return withExitCode(exitBlocked, errors.New("no stack profile draft was written"))
	default:
		return withExitCode(exitError, fmt.Errorf("wrote %d of %s. Run the command again for the rest; a draft already written is then refused",
			createdCount, pluralCount(total, "stack profile draft")))
	}
}

func init() {
	clusterStacksCmd.AddCommand(newClusterStacksMapCommand(), newClusterStacksCreateProfilesCommand())
}
