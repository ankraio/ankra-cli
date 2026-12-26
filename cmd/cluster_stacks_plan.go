package cmd

// `ankra cluster stacks plan` (ankra-ekcw03.100): the Stacks chosen
// namespaces would become, and the questions that hold the plan back. It is
// the read `ankra cluster stacks take-over` acts on, so both build their
// request from the same flags.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

var clusterStacksPlanCmd = &cobra.Command{
	Use:   "plan --namespace <namespace>",
	Short: "Show the Stacks that what runs in chosen namespaces would become",
	Long: `Read what runs in the namespaces you name and show the Stacks it would become:
the add-on each Helm release would be, with its chart, version and registry, and
the manifest each other object would be. Nothing is written, on the cluster or
in Ankra.

Secret values are never shown: the plan names where each one is.

What the plan cannot decide alone it asks. A question marked "must answer" holds
the plan back until one of these flags answers it, and the plan says which:

  --chart-source shop/cache=bitnami   the connected registry a release's chart
                                      comes from (add @<version> when the
                                      registry spells the version differently)
  --carry shop/cache                  take a release that is not deployed along
  --leave-out shop/cache              leave a release out of the plan
  --leave-out-type <question id>      go on without a type that could not be read

--parameter turns a value the plan suggests, such as a hostname, into a parameter.
'ankra cluster stacks create-profiles' makes it an input of the profile.

For each release, 'ankra cluster helm upgrade-preview' shows what its next upgrade
would change. 'ankra cluster stacks take-over' with the same flags makes the
releases add-ons Ankra manages, as they run.

Where the platform does not offer Namespaces to a Stack to your organisation, it
answers not found (exit 3). Needs kubernetes.read on the cluster.`,
	Example: `  ankra cluster stacks plan --namespace shop
  ankra cluster stacks plan --namespace shop --chart-source shop/cache=bitnami
  ankra cluster stacks plan --namespace shop,billing --stack shop -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		request, requestError := namespaceStackPlanRequest(cmd)
		if requestError != nil {
			return requestError
		}
		cluster, clusterError := resolveActiveCluster(cmd)
		if clusterError != nil {
			return clusterError
		}
		plan, planError := apiClient.GetNamespaceStackPlan(cmd.Context(), cluster.ID, request)
		if planError != nil {
			return fmt.Errorf("reading the plan of cluster %s: %w", cluster.Name, planError)
		}
		if rendered, renderError := renderStructured(cmd, plan); rendered || renderError != nil {
			return renderError
		}
		printNamespaceStackPlan(cmd.OutOrStdout(), cluster.Name, plan)
		return nil
	},
}

// registerNamespaceStackPlanFlags adds the flags that choose and answer a
// plan (namespaceStackPlanRequest).
func registerNamespaceStackPlanFlags(command *cobra.Command) {
	command.Flags().StringSliceP("namespace", "n", nil, "Namespace to read (repeat or comma-separate, 1 to 20)")
	command.Flags().StringSlice("stack", nil, "Plan only this suggested Stack (repeat or comma-separate; default: every one)")
	command.Flags().StringSlice("chart-source", nil, "The registry a release's chart comes from, as <namespace>/<release>=<registry>[@<version>]")
	command.Flags().StringSlice("carry", nil, "Take a release that is not deployed along, as <namespace>/<release>")
	command.Flags().StringSlice("leave-out", nil, "Leave a release out, as <namespace>/<release>")
	command.Flags().StringSlice("leave-out-type", nil, "Go on without a type that could not be read, by the id of its question")
}

// namespaceStackPlanRequest builds the plan the flags ask for. Every flag is
// checked before the first request, and a registry is looked up by name
// because the platform is answered with its name and its address.
func namespaceStackPlanRequest(cmd *cobra.Command) (client.NamespaceStackPlanRequest, error) {
	namespaces, _ := cmd.Flags().GetStringSlice("namespace")
	namespaces = nonEmptyNamespaces(namespaces)
	if len(namespaces) == 0 {
		return client.NamespaceStackPlanRequest{}, withExitCode(exitUsage, errors.New("name the namespaces to read with --namespace"))
	}
	if len(namespaces) > namespaceInventoryMaximumNamespaces {
		return client.NamespaceStackPlanRequest{}, withExitCode(exitUsage, fmt.Errorf("name at most %d namespaces in one plan; you named %d",
			namespaceInventoryMaximumNamespaces, len(namespaces)))
	}
	stacks, _ := cmd.Flags().GetStringSlice("stack")
	typesLeftOut, _ := cmd.Flags().GetStringSlice("leave-out-type")
	parameters, _ := cmd.Flags().GetStringSlice("parameter")
	answers := client.NamespaceStackAnswers{TypesLeftOut: nonEmptyNamespaces(typesLeftOut)}
	if accepted := nonEmptyNamespaces(parameters); len(accepted) > 0 {
		answers.Parameters = accepted
	}
	for _, answered := range []struct{ flag, answer string }{
		{"carry", client.NamespaceStackCarryRelease}, {"leave-out", client.NamespaceStackLeaveReleaseOut}} {
		releases, _ := cmd.Flags().GetStringSlice(answered.flag)
		for _, release := range releases {
			key, keyError := releaseKey("--"+answered.flag, release)
			if keyError != nil {
				return client.NamespaceStackPlanRequest{}, keyError
			}
			if given, isGiven := answers.Releases[key]; isGiven && given != answered.answer {
				return client.NamespaceStackPlanRequest{}, withExitCode(exitUsage,
					fmt.Errorf("%s is named by both --carry and --leave-out; name it once", key))
			}
			if answers.Releases == nil {
				answers.Releases = map[string]string{}
			}
			answers.Releases[key] = answered.answer
		}
	}
	chosen, chosenError := chartSourceFlags(cmd)
	if chosenError != nil {
		return client.NamespaceStackPlanRequest{}, chosenError
	}
	for _, source := range chosen {
		registry, registryError := connectedHelmRegistry(source.registryName)
		if registryError != nil {
			return client.NamespaceStackPlanRequest{}, registryError
		}
		if answers.ChartSources == nil {
			answers.ChartSources = map[string]client.NamespaceStackChartSource{}
		}
		answers.ChartSources[source.release] = client.NamespaceStackChartSource{
			RegistryName: registry.Name, RegistryURL: registry.URL, ChartVersion: source.chartVersion}
	}
	request := client.NamespaceStackPlanRequest{Namespaces: namespaces, Stacks: nonEmptyNamespaces(stacks)}
	if len(answers.ChartSources)+len(answers.Releases)+len(answers.TypesLeftOut)+len(answers.Parameters) > 0 {
		request.Answers = &answers
	}
	return request, nil
}

// releaseKey checks one "namespace/release" a flag was given.
func releaseKey(flag string, value string) (string, error) {
	namespace, name, _ := strings.Cut(value, "/")
	namespace, name = strings.TrimSpace(namespace), strings.TrimSpace(name)
	if namespace == "" || name == "" || strings.Contains(name, "/") {
		return "", withExitCode(exitUsage, fmt.Errorf("%s takes <namespace>/<release>, for example %s shop/cache; got %q", flag, flag, value))
	}
	return namespace + "/" + name, nil
}

// chosenChartSource is one --chart-source before its registry is looked up.
type chosenChartSource struct {
	release      string
	registryName string
	chartVersion string
}

func chartSourceFlags(cmd *cobra.Command) ([]chosenChartSource, error) {
	values, _ := cmd.Flags().GetStringSlice("chart-source")
	chosen := make([]chosenChartSource, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		release, source, _ := strings.Cut(value, "=")
		registryName, chartVersion, hasVersion := strings.Cut(source, "@")
		registryName, chartVersion = strings.TrimSpace(registryName), strings.TrimSpace(chartVersion)
		key, keyError := releaseKey("--chart-source", release)
		if keyError != nil || registryName == "" || (hasVersion && chartVersion == "") {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"--chart-source takes <namespace>/<release>=<registry>[@<version>], for example --chart-source shop/cache=bitnami; got %q", value))
		}
		if seen[key] {
			return nil, withExitCode(exitUsage, fmt.Errorf("--chart-source names %s twice; name one registry for it", key))
		}
		seen[key] = true
		chosen = append(chosen, chosenChartSource{release: key, registryName: registryName, chartVersion: chartVersion})
	}
	return chosen, nil
}

// connectedHelmRegistry finds the registry connected to the organisation
// under name. The list searches by substring, so only an exact name counts,
// and a name two registries have is refused rather than guessed at.
func connectedHelmRegistry(name string) (*client.HelmRegistryListItem, error) {
	listed, listError := listAllHelmRegistries(client.ListHelmRegistriesOptions{Search: name})
	if listError != nil {
		return nil, fmt.Errorf("looking up Helm registry %s: %w", name, listError)
	}
	var found *client.HelmRegistryListItem
	for index := range listed.Result {
		registry := &listed.Result[index]
		if registry.Name != name || (found != nil && found.URL == registry.URL) {
			continue
		}
		if found != nil {
			return nil, withExitCode(exitError, fmt.Errorf(
				"two connected Helm registries are named %s: %s and %s. Rename one, so the name says which one you mean", name, found.URL, registry.URL))
		}
		found = registry
	}
	if found == nil {
		return nil, withExitCode(exitNotFound, fmt.Errorf(
			"no Helm registry named %s is connected to this organisation. 'ankra helm registries list' shows the ones that are", name))
	}
	return found, nil
}

// printNamespaceStackPlan writes the plan for a person: its Stacks, its
// questions with the flag that answers each, what could not be read, and what
// can be done with it.
func printNamespaceStackPlan(output io.Writer, clusterName string, plan *client.NamespaceStackPlan) {
	_, _ = fmt.Fprintf(output, "Cluster:     %s\n", clusterName)
	_, _ = fmt.Fprintf(output, "Namespaces:  %s\n", strings.Join(plan.Namespaces, ", "))
	_, _ = fmt.Fprintf(output, "Read at:     %s\n", plan.ReadAt.UTC().Format("2006-01-02 15:04 UTC"))
	_, _ = fmt.Fprintf(output, "Plan:        %s\n", plan.PlanDigest)
	if len(plan.Stacks) == 0 {
		_, _ = fmt.Fprintln(output, "\nThe plan holds no Stack. 'ankra cluster inventory' says who manages each object.")
	}
	for _, stack := range plan.Stacks {
		printPlannedStack(output, plan, stack)
	}
	printNamespaceStackQuestions(output, plan)
	printSuggestedParameters(output, plan)
	printTypesNotRead(output, plan.NotRead)

	switch {
	case len(plan.Stacks) == 0:
	case !plan.Ready:
		_, _ = fmt.Fprintln(output, "\nThe plan is not ready: answer the questions marked \"must answer\" and read it again.")
	case plan.TakeOverOffered && len(plannedReleases(plan)) > 0:
		_, _ = fmt.Fprintln(output, "\nThe plan is ready. 'ankra cluster stacks take-over' with the same flags takes its Helm releases over.")
		printFirstUpgradePreviews(output, plan)
	default:
		_, _ = fmt.Fprintln(output, "\nThe plan is ready.")
	}
}

func printPlannedStack(output io.Writer, plan *client.NamespaceStackPlan, stack client.NamespaceStackPlanStack) {
	_, _ = fmt.Fprintf(output, "\nStack %s: %s\n", stack.Name, stack.Reason)
	if len(stack.Addons) > 0 {
		writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(writer, "  ADD-ON\tNAMESPACE\tCHART\tREGISTRY\tHELM RELEASE\tSECRET VALUES")
		for _, addon := range stack.Addons {
			registry := "not known"
			if addon.Source != nil {
				registry = addon.Source.RegistryName
			}
			_, _ = fmt.Fprintf(writer, "  %s\t%s\t%s\t%s\t%s\t%s\n", addon.Name, addon.Namespace,
				strings.TrimSpace(addon.ChartName+" "+addon.ChartVersion), registry, releaseAtRevision(addon),
				orDash(strings.Join(plannedSecretPaths(plan, stack.Name, addon.Name), ", ")))
		}
		_ = writer.Flush()
	}
	if len(stack.Manifests) > 0 {
		writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(writer, "  MANIFEST\tNAMESPACE\tKIND")
		for _, manifest := range stack.Manifests {
			_, _ = fmt.Fprintf(writer, "  %s\t%s\t%s\n", manifest.Name, orDash(manifest.Namespace), manifest.Kind)
		}
		_ = writer.Flush()
	}
}

func releaseAtRevision(addon client.NamespaceStackPlanAddon) string {
	return fmt.Sprintf("%s/%s revision %d", addon.Release.Namespace, addon.Release.Name, addon.Revision)
}

// plannedSecretPaths names where an add-on's secret values are, never what
// they are.
func plannedSecretPaths(plan *client.NamespaceStackPlan, stack string, addon string) []string {
	paths := []string{}
	for _, secret := range plan.Secrets {
		if secret.Stack == stack && secret.Member == addon && secret.MemberKind == "addon" {
			paths = append(paths, secret.Path)
		}
	}
	return paths
}

// printNamespaceStackQuestions writes the questions that hold the plan back
// first, each with the flags that answer it, then the ones a person only has
// to know about.
func printNamespaceStackQuestions(output io.Writer, plan *client.NamespaceStackPlan) {
	if len(plan.Questions) == 0 {
		return
	}
	_, _ = fmt.Fprintf(output, "\nQuestions (%d)\n", len(plan.Questions))
	for _, isBlocking := range []bool{true, false} {
		for _, question := range plan.Questions {
			if question.Blocking != isBlocking {
				continue
			}
			mark := "to know"
			if isBlocking {
				mark = "must answer"
			}
			_, _ = fmt.Fprintf(output, "  [%s] %s\n", mark, question.Question)
			if answer := questionAnswerFlags(question); isBlocking && answer != "" {
				_, _ = fmt.Fprintf(output, "      %s\n", answer)
			}
		}
	}
}

// questionAnswerFlags says how a blocking question is answered here. A choice
// this version does not know is named as the platform spells it.
func questionAnswerFlags(question client.NamespaceStackPlanQuestion) string {
	release := strings.TrimPrefix(question.Target, "release/")
	ways := []string{}
	for _, choice := range question.Choices {
		switch choice {
		case "choose_registry":
			ways = append(ways, "--chart-source "+release+"=<registry>")
		case "connect_registry":
			ways = append(ways, "connect the registry first ('ankra helm registries create')")
		case client.NamespaceStackCarryRelease:
			ways = append(ways, "--carry "+release)
		case client.NamespaceStackLeaveReleaseOut:
			if question.Kind == "type_not_read" {
				// The id can hold a "*", which a shell would expand.
				ways = append(ways, "--leave-out-type '"+question.ID+"'")
			} else {
				ways = append(ways, "--leave-out "+release)
			}
		case "read_again":
			ways = append(ways, "read the plan again")
		case "generate_stack":
			ways = append(ways, "add --stack "+question.Target)
		default:
			ways = append(ways, choice)
		}
	}
	return strings.Join(ways, ", or ")
}

// printTypesNotRead names every type and read the answer is missing, so
// something unread is never taken for something that is not there.
func printTypesNotRead(output io.Writer, notes []client.NamespaceInventoryTypeNote) {
	if len(notes) == 0 {
		return
	}
	_, _ = fmt.Fprintln(output, "\nNot read:")
	for _, note := range notes {
		where := "every namespace"
		if len(note.Namespaces) > 0 {
			where = strings.Join(note.Namespaces, ", ")
		}
		_, _ = fmt.Fprintf(output, "  %s in %s: %s\n", namespaceInventoryTypeName(note), where, note.Reason)
	}
}

// plannedRelease is one Helm release of the plan, the add-on it would be and
// the Stack that add-on is in.
type plannedRelease struct {
	stack string
	addon client.NamespaceStackPlanAddon
}

func plannedReleases(plan *client.NamespaceStackPlan) []plannedRelease {
	releases := []plannedRelease{}
	for _, stack := range plan.Stacks {
		for _, addon := range stack.Addons {
			releases = append(releases, plannedRelease{stack: stack.Name, addon: addon})
		}
	}
	return releases
}

// printFirstUpgradePreviews writes the command that shows each release's
// first upgrade by Ankra before anything is taken over.
func printFirstUpgradePreviews(output io.Writer, plan *client.NamespaceStackPlan) {
	_, _ = fmt.Fprintln(output, "See first what the next upgrade of each release would change:")
	for _, release := range plannedReleases(plan) {
		if release.addon.Source == nil {
			continue
		}
		command := fmt.Sprintf("ankra cluster helm upgrade-preview %s --namespace %s --registry %s",
			release.addon.Release.Name, release.addon.Release.Namespace, release.addon.Source.RegistryName)
		if release.addon.Source.ChartVersion != "" {
			command += " --version " + release.addon.Source.ChartVersion
		}
		_, _ = fmt.Fprintf(output, "  %s\n", command)
	}
}

func init() {
	clusterStacksCmd.AddCommand(clusterStacksPlanCmd)
	registerNamespaceStackPlanFlags(clusterStacksPlanCmd)
	registerNamespaceStackParameterFlag(clusterStacksPlanCmd)
	registerStructuredOutputFlags(clusterStacksPlanCmd)
}
