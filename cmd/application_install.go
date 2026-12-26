package cmd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
	"ankra/internal/deployfile"
)

// newDeployFileReader is a variable so tests read a server of their own.
var newDeployFileReader = deployfile.NewReader

// deployFileInstall is the answer of one install. Application is null, and
// ApplicationError says why, when the stack was deployed and the platform did
// not record it as an application. Warnings are the platform's, a commit that
// did not reach Git among them. GitPushDeferred is null when the platform
// answered warnings and did not say whether one of them is about that commit.
type deployFileInstall struct {
	Repository       string          `json:"repository"`
	CommitSHA        string          `json:"commit_sha"`
	ClusterID        string          `json:"cluster_id"`
	StackName        string          `json:"stack_name"`
	OperationID      *string         `json:"operation_id"`
	GitPushDeferred  *bool           `json:"git_push_deferred"`
	Warnings         []string        `json:"warnings"`
	Application      json.RawMessage `json:"application"`
	ApplicationError string          `json:"application_error,omitempty"`
}

func newApplicationInstallCommand() *cobra.Command {
	installCommand := newOperationCommand(operationCommand{
		use:   "install <owner/repository>",
		short: "Install what a GitHub repository's deploy file describes",
		long: `Install what a public GitHub repository describes in its .ankra/deploy.yaml, the
file behind a "Deploy on Ankra" button: a new stack on your cluster, listed
under Applications afterwards. The file, and the manifests or the stack profile
it names, are read at one commit. Before it asks for a secret or for your
consent, the command shows that commit and every object the manifests create,
with the images they run and what applies to the whole cluster. A manifest it
cannot read is refused, and so is a file that uses a variable it does not
declare.

The file can ask for inputs. Give one with --input NAME=value. A secret is
never an argument: name a secret of your organisation with --secret
NAME=<secret>, or an environment variable that holds the value with
--secret-env NAME=<variable>. In a terminal you are asked for a required
secret you left out, and one the file says to generate is generated. Every
secret is stored as an organisation secret, and the stack only refers to it.

Only public repositories can be installed from here. For a private one, use
the Deploy page.`,
		example: `  ankra application install northstar/orbit
  ankra application install northstar/orbit --ref v1.4.0 --stack-name orbit-staging --cluster staging
  ankra application install northstar/orbit --input REGION=eu --secret-env API_KEY=ORBIT_API_KEY --yes`,
		arguments: cobra.ExactArgs(1),
		invoke:    installFromDeployFile,
		human: func(out io.Writer, document json.RawMessage) error {
			var install deployFileInstall
			if decodeError := decodeDocument(document, &install); decodeError != nil {
				return decodeError
			}
			_, _ = fmt.Fprintf(out, "Deploying stack %s from %s at %s.\n", install.StackName, install.Repository, install.CommitSHA[:12])
			if install.OperationID != nil {
				_, _ = fmt.Fprintf(out, "Operation: %s\n", *install.OperationID)
			}
			if install.GitPushDeferred != nil && *install.GitPushDeferred {
				_, _ = fmt.Fprintln(out, "Its commit to the cluster's GitOps repository follows in the background.")
			}
			var application struct {
				Name string `json:"application_name"`
				ID   string `json:"application_id"`
			}
			if install.ApplicationError == "" && json.Unmarshal(install.Application, &application) == nil && application.ID != "" {
				_, _ = fmt.Fprintf(out, "Application: %s (%s)\n", application.Name, application.ID)
			}
			return nil
		},
	})
	flags := installCommand.Flags()
	flags.String("ref", "", "The branch, tag or commit to install (the default branch when left out)")
	flags.String("stack-name", "", "The new stack's name (the deploy file's name when left out)")
	flags.String("cluster", "", "The cluster, by name or id (the selected one when left out)")
	flags.StringArray("input", nil, "An input as NAME=value (repeatable)")
	flags.StringArray("secret", nil, "A secret input as NAME=<organisation secret> (repeatable)")
	flags.StringArray("secret-env", nil, "A secret input as NAME=<environment variable> (repeatable)")
	flags.Bool("yes", false, "Skip the question before installing")
	return installCommand
}

// deployFileAnswers are the inputs given on the command line. SecretBindings
// refer to organisation secrets that exist; SecretValues still have to be
// stored, and are never printed.
type deployFileAnswers struct {
	values         map[string]string
	secretBindings map[string]string
	secretValues   map[string]string
}

func (answers deployFileAnswers) names() []string {
	names := []string{}
	for _, given := range []map[string]string{answers.values, answers.secretBindings, answers.secretValues} {
		for name := range given {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func deployFileAnswersFromFlags(command *cobra.Command) (deployFileAnswers, error) {
	answers := deployFileAnswers{values: map[string]string{}, secretBindings: map[string]string{}, secretValues: map[string]string{}}
	inputs, _ := command.Flags().GetStringArray("input")
	for _, entry := range inputs {
		name, value, splitError := splitParameterAssignment(entry, "--input")
		if splitError != nil {
			return answers, withExitCode(exitUsage, splitError)
		}
		answers.values[name] = value
	}
	secretEnvironment, _ := command.Flags().GetStringArray("secret-env")
	for _, entry := range secretEnvironment {
		name, variable, splitError := splitParameterAssignment(entry, "--secret-env")
		if splitError != nil {
			return answers, withExitCode(exitUsage, splitError)
		}
		value := os.Getenv(strings.TrimSpace(variable))
		if value == "" {
			return answers, withExitCode(exitUsage, fmt.Errorf("--secret-env %s: the environment variable %s is not set or empty", name, variable))
		}
		answers.secretValues[name] = value
	}
	secrets, _ := command.Flags().GetStringArray("secret")
	bindings, bindingError := deployFileSecretBindings(command, secrets)
	if bindingError != nil {
		return answers, bindingError
	}
	answers.secretBindings = bindings
	if names := answers.names(); len(slices.Compact(slices.Clone(names))) != len(names) {
		return answers, withExitCode(exitUsage, errors.New("an input is given more than once"))
	}
	return answers, nil
}

func deployFileSecretBindings(command *cobra.Command, entries []string) (map[string]string, error) {
	bindings := map[string]string{}
	for _, entry := range entries {
		name, reference, splitError := splitParameterAssignment(entry, "--secret")
		if splitError != nil {
			return nil, withExitCode(exitUsage, splitError)
		}
		slot, resolveError := resolveSecretSlotWithinBudget(command.Context(), reference)
		if resolveError != nil {
			return nil, fmt.Errorf("--secret %s: %w", name, resolveError)
		}
		bindings[name] = secretSlotSentinel(slot)
	}
	return bindings, nil
}

// deployFileInput is one input of a deploy file, or one parameter of the stack
// profile it names.
type deployFileInput struct {
	name     string
	label    string
	secret   bool
	required bool
	generate bool
	fallback string
}

// deployFilePlan is what an install will do, settled before it asks.
type deployFilePlan struct {
	fetched   *deployfile.Fetched
	cluster   client.ClusterListItem
	stackName string
	inputs    []deployFileInput
	answers   deployFileAnswers
	profile   string
	// review is nil for a stack profile, whose content the platform holds.
	review []deployfile.ManifestReview
	// awaitedSecrets are the required secrets the person is still asked for.
	awaitedSecrets []deployFileInput
}

// stackVariables are the variables the stack is deployed with. A secret is
// never one of them.
func (plan deployFilePlan) stackVariables() map[string]string {
	variables := plan.fetched.File.StackVariables()
	for _, input := range plan.inputs {
		if !input.secret {
			variables[input.name] = valueOrText(plan.answers.values[input.name], input.fallback)
		}
	}
	return variables
}

// stacksCheckCommand shows whether the stack was deployed.
func (plan deployFilePlan) stacksCheckCommand() string {
	return "ankra cluster stacks list --cluster " + plan.cluster.Name
}

func (plan deployFilePlan) isAwaited(name string) bool {
	return slices.ContainsFunc(plan.awaitedSecrets, func(input deployFileInput) bool { return input.name == name })
}

func installFromDeployFile(command *cobra.Command, arguments []string) (json.RawMessage, error) {
	repository, repositoryError := deployfile.ParseRepository(arguments[0])
	if repositoryError != nil {
		return nil, withExitCode(exitUsage, repositoryError)
	}
	cluster, clusterError := resolveActiveCluster(command)
	if clusterError != nil {
		return nil, clusterError
	}
	ref, _ := command.Flags().GetString("ref")
	fetched, readError := newDeployFileReader().Read(command.Context(), repository, strings.TrimSpace(ref))
	if readError != nil {
		return nil, deployFileReadError(repository, readError)
	}
	plan, planError := planDeployFileInstall(command, cluster, fetched)
	if planError != nil {
		return nil, planError
	}
	printDeployFilePlan(command.ErrOrStderr(), plan)
	if promptError := plan.askForSecrets(); promptError != nil {
		return nil, promptError
	}
	if confirmError := confirmOrganisationChange(command, fmt.Sprintf("This deploys stack %s on cluster %s.", plan.stackName, cluster.Name)); confirmError != nil {
		return nil, confirmError
	}
	references, stored, secretError := storeDeployFileSecrets(command, plan)
	if secretError != nil {
		return nil, secretError
	}
	install := deployFileInstall{Repository: repository.String(), CommitSHA: fetched.Commit, ClusterID: cluster.ID, StackName: plan.stackName, Warnings: []string{}}
	var deployError error
	if fetched.File.Spec.Profile != nil {
		deployError = deployFileProfile(command, plan, references, &install)
	} else {
		deployError = deployFileStack(command, plan, references, &install)
	}
	if deployError != nil {
		if len(stored) > 0 {
			return nil, fmt.Errorf("%w. These secrets were stored before that and still exist, see 'ankra secrets list': %s", deployError, strings.Join(stored, ", "))
		}
		return nil, deployError
	}
	for _, warning := range install.Warnings {
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "Warning: %s\n", pagesTerminalText(warning))
	}
	recordDeployFileInstall(command, fetched, &install)
	return json.Marshal(install)
}

func deployFileReadError(repository deployfile.Repository, readError error) error {
	wrapped := fmt.Errorf("reading %s: %w", repository, readError)
	if errors.Is(readError, deployfile.ErrRepositoryNotFound) || errors.Is(readError, deployfile.ErrRefNotFound) || errors.Is(readError, deployfile.ErrNoDeployFile) {
		return withExitCode(exitNotFound, wrapped)
	}
	return wrapped
}

func planDeployFileInstall(command *cobra.Command, cluster client.ClusterListItem, fetched *deployfile.Fetched) (deployFilePlan, error) {
	plan := deployFilePlan{fetched: fetched, cluster: cluster}
	plan.stackName, _ = command.Flags().GetString("stack-name")
	if plan.stackName = strings.TrimSpace(plan.stackName); plan.stackName == "" {
		plan.stackName = fetched.File.Metadata.Name
	}
	if !deployfile.IsStackName(plan.stackName) {
		return plan, withExitCode(exitUsage, fmt.Errorf("--stack-name %q has to be lowercase letters, digits and dashes, at most 53", plan.stackName))
	}
	if fetched.File.Spec.Profile != nil {
		if profileError := plan.readProfile(command); profileError != nil {
			return plan, profileError
		}
	} else {
		for _, input := range fetched.File.Spec.Inputs {
			plan.inputs = append(plan.inputs, deployFileInput{name: input.Name, label: input.Label, secret: input.Secret,
				required: input.Required, generate: input.Generate, fallback: stringValue(input.Default)})
		}
	}
	answers, answersError := deployFileAnswersFromFlags(command)
	if answersError != nil {
		return plan, answersError
	}
	plan.answers = answers
	if checkError := plan.checkAnswers(command); checkError != nil {
		return plan, checkError
	}
	stacks, listError := apiClient.ListClusterStackDocuments(cluster.ID)
	if listError != nil {
		return plan, fmt.Errorf("listing the cluster's stacks: %w", listError)
	}
	for _, stack := range stacks {
		if strings.EqualFold(stack.Name(), plan.stackName) {
			return plan, withExitCode(exitBlocked, fmt.Errorf("cluster %s already has a stack %s; pass --stack-name to install under another name", cluster.Name, plan.stackName))
		}
	}
	if fetched.File.Spec.Profile == nil {
		review, reviewError := fetched.File.Review(plan.stackName, plan.stackVariables())
		if reviewError != nil {
			return plan, withExitCode(exitBlocked, fmt.Errorf("%s at %s: %w; nothing was deployed", fetched.Repository, fetched.Commit[:12], reviewError))
		}
		plan.review = review
	}
	return plan, nil
}

// readProfile reads the stack profile version the file names. The file is
// anyone's to write, so the profile has to be public or the organisation's to
// use, published by the organisation the file names, and not withdrawn.
func (plan *deployFilePlan) readProfile(command *cobra.Command) error {
	reference := plan.fetched.File.Spec.Profile
	document, readError := apiClient.GetStackProfileDocument(command.Context(), reference.ID)
	if readError != nil {
		return fmt.Errorf("reading the stack profile the repository names: %w", readError)
	}
	var shown struct {
		Profile struct {
			OrganisationID string  `json:"organisation_id"`
			PublisherSlug  *string `json:"publisher_slug"`
			Visibility     string  `json:"visibility"`
			IsOwner        bool    `json:"is_owner"`
			SharedWithYou  bool    `json:"shared_with_you"`
		} `json:"profile"`
	}
	var detail client.StackProfileDetail
	if decodeError := errors.Join(decodeDocument(document, &shown), decodeDocument(document, &detail)); decodeError != nil {
		return decodeError
	}
	isPublisher := strings.EqualFold(shown.Profile.OrganisationID, reference.Organisation) || strings.EqualFold(stringValue(shown.Profile.PublisherSlug), reference.Organisation)
	if !isPublisher {
		return withExitCode(exitBlocked, fmt.Errorf("the stack profile the repository names is not published by %s", reference.Organisation))
	}
	if shown.Profile.Visibility != "public" && !shown.Profile.IsOwner && !shown.Profile.SharedWithYou {
		return withExitCode(exitBlocked, errors.New("the stack profile the repository names is not public"))
	}
	isPublished := false
	for _, version := range detail.Versions {
		if version.Version != reference.Version {
			continue
		}
		isPublished = true
		if version.Deprecation != nil {
			return withExitCode(exitBlocked, fmt.Errorf("version %d of %s was withdrawn by its publisher (%s)", reference.Version, detail.Profile.Name, version.Deprecation.Reason))
		}
	}
	if !isPublished {
		return withExitCode(exitNotFound, fmt.Errorf("version %d of %s is not published", reference.Version, detail.Profile.Name))
	}
	parameters, _, parametersError := selectProfileParameters(&detail, reference.Version, reference.ID)
	if parametersError != nil {
		return parametersError
	}
	plan.profile = fmt.Sprintf("%s, version %d", detail.Profile.Name, reference.Version)
	for _, parameter := range parameters {
		label := stringValue(parameter.Title)
		if label == "" {
			label = parameter.Name
		}
		input := deployFileInput{name: parameter.Name, label: label, secret: parameter.Type == "secret", required: parameter.Required}
		if !input.secret {
			input.fallback = stringValue(parameter.Default)
		}
		plan.inputs = append(plan.inputs, input)
	}
	// What a chosen option answers is not missing.
	bindings := []client.ParameterBinding{}
	inputs, _ := command.Flags().GetStringArray("input")
	for _, entry := range inputs {
		if name, value, splitError := splitParameterAssignment(entry, "--input"); splitError == nil {
			bindings = append(bindings, client.ParameterBinding{Name: name, Value: value, Explicit: true})
		}
	}
	for _, row := range previewResolvedBindings(parameters, bindings) {
		for index := range plan.inputs {
			if plan.inputs[index].name == row.Name && !plan.inputs[index].secret && row.Source != "unset" {
				plan.inputs[index].fallback = row.Value
			}
		}
	}
	return nil
}

// checkAnswers refuses an input the file does not ask for and a value on the
// wrong flag, and names what is missing. A missing secret is left for
// askForSecrets when there is a terminal to ask on.
func (plan *deployFilePlan) checkAnswers(command *cobra.Command) error {
	declared := map[string]deployFileInput{}
	for _, input := range plan.inputs {
		declared[input.name] = input
	}
	for _, name := range plan.answers.names() {
		input, isDeclared := declared[name]
		_, isPlain := plan.answers.values[name]
		switch {
		case !isDeclared:
			return withExitCode(exitUsage, fmt.Errorf("the repository asks for no input %s", name))
		case input.secret && isPlain:
			return withExitCode(exitUsage, fmt.Errorf("%s is a secret: give it with --secret or --secret-env, never with --input", name))
		case !input.secret && !isPlain:
			return withExitCode(exitUsage, fmt.Errorf("%s is not a secret: give it with --input", name))
		}
	}
	missing := []string{}
	for _, input := range plan.inputs {
		if !input.required || input.generate || strings.TrimSpace(input.fallback) != "" || plan.isAnswered(input.name) {
			continue
		}
		if input.secret && promptIsInteractive(command.InOrStdin()) {
			plan.awaitedSecrets = append(plan.awaitedSecrets, input)
			continue
		}
		flag := "--input"
		if input.secret {
			flag = "--secret or --secret-env"
		}
		missing = append(missing, fmt.Sprintf("%s (%s, with %s)", input.name, pagesTerminalText(input.label), flag))
	}
	if len(missing) > 0 {
		return withExitCode(exitUsage, fmt.Errorf("the repository needs %s", strings.Join(missing, "; ")))
	}
	return nil
}

func (plan *deployFilePlan) askForSecrets() error {
	for _, input := range plan.awaitedSecrets {
		value, promptError := maskedSecretPrompt(pagesTerminalText(input.label))
		if promptError != nil {
			return promptError
		}
		plan.answers.secretValues[input.name] = value
	}
	return nil
}

func (plan *deployFilePlan) isAnswered(name string) bool {
	return strings.TrimSpace(plan.answers.values[name]) != "" || plan.answers.secretBindings[name] != "" || plan.answers.secretValues[name] != ""
}

func printDeployFilePlan(out io.Writer, plan deployFilePlan) {
	file := plan.fetched.File
	_, _ = fmt.Fprintf(out, "%s at %s\n", plan.fetched.Repository, plan.fetched.Commit)
	if file.Metadata.Description != "" {
		_, _ = fmt.Fprintf(out, "  %s\n", pagesTerminalText(file.Metadata.Description))
	}
	if plan.profile != "" {
		_, _ = fmt.Fprintf(out, "  Stack profile: %s\n  See what it holds with 'ankra stack-profiles contents %s %d'.\n",
			pagesTerminalText(plan.profile), file.Spec.Profile.ID, file.Spec.Profile.Version)
	}
	if plan.review != nil {
		printDeployFileReview(out, plan.review)
	}
	for _, input := range plan.inputs {
		_, _ = fmt.Fprintf(out, "  %s: %s\n", input.name, plan.shownAnswer(input))
	}
}

// printDeployFileReview lists what the manifests create, and once more what
// reaches past the stack's own namespaces.
func printDeployFileReview(out io.Writer, review []deployfile.ManifestReview) {
	clusterWide, unknownReach := []string{}, []string{}
	for _, manifest := range review {
		_, _ = fmt.Fprintf(out, "  Manifest %s creates:\n", manifest.Name)
		for _, object := range manifest.Objects {
			shown := object.Kind + " " + object.Name
			switch {
			case object.Namespace != "":
				shown = object.Kind + " " + object.Namespace + "/" + object.Name
			case object.Reach == deployfile.ReachNamespace:
				shown += " (no namespace given)"
			}
			if object.GivesRole != "" {
				shown += ", which gives " + object.GivesRole
			}
			shown = pagesTerminalText(shown)
			images := ""
			if len(object.Images) > 0 {
				images = ", image " + pagesTerminalText(strings.Join(object.Images, ", "))
			}
			_, _ = fmt.Fprintf(out, "    %s%s\n", shown, images)
			switch {
			case object.Reach == deployfile.ReachCluster && object.IsPermission:
				clusterWide = append(clusterWide, shown+" (permissions in every namespace)")
			case object.Reach == deployfile.ReachCluster:
				clusterWide = append(clusterWide, shown)
			case object.Reach == deployfile.ReachUnknown:
				unknownReach = append(unknownReach, shown)
			}
		}
	}
	for _, group := range []struct {
		heading string
		entries []string
	}{
		{"These apply to the WHOLE CLUSTER, not only to this stack", clusterWide},
		{"These are custom kinds, which may apply to the whole cluster", unknownReach},
	} {
		if len(group.entries) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(out, "  %s:\n", group.heading)
		for _, entry := range group.entries {
			_, _ = fmt.Fprintf(out, "    %s\n", entry)
		}
	}
}

// shownAnswer says where an input's value comes from, and never shows a
// secret's.
func (plan deployFilePlan) shownAnswer(input deployFileInput) string {
	switch {
	case !input.secret:
		if value := plan.answers.values[input.name]; value != "" {
			return pagesTerminalText(value)
		}
		return orDash(pagesTerminalText(input.fallback))
	case plan.answers.secretBindings[input.name] != "":
		return "a secret of your organisation"
	case plan.answers.secretValues[input.name] != "":
		return "stored as a new organisation secret"
	case plan.isAwaited(input.name):
		return "you are asked for it next, and it is stored as a new organisation secret"
	case input.generate:
		return "generated, as a new organisation secret"
	case input.fallback != "":
		return "the repository's default, as a new organisation secret"
	default:
		return "left empty"
	}
}

// storeDeployFileSecrets stores the secrets that are not in the organisation
// yet. It answers every secret input's reference, an empty one for a secret
// left empty, and the labels of the secrets it stored.
func storeDeployFileSecrets(command *cobra.Command, plan deployFilePlan) (map[string]string, []string, error) {
	references := map[string]string{}
	stored := []string{}
	for _, input := range plan.inputs {
		if !input.secret {
			continue
		}
		if binding := plan.answers.secretBindings[input.name]; binding != "" {
			references[input.name] = binding
			continue
		}
		request := client.SecretSlotCreateRequest{Label: plan.stackName + " " + input.name + " " + plan.fetched.Commit[:7],
			Hint: "Installed from github.com/" + plan.fetched.Repository.String(), Value: plan.answers.secretValues[input.name]}
		switch {
		case request.Value != "":
		case input.generate:
			request.Generate = &client.SecretSlotGenerate{}
		case input.fallback != "":
			request.Value = input.fallback
		default:
			references[input.name] = ""
			continue
		}
		slot, createError := apiClient.CreateSecretSlotWith(command.Context(), request)
		if createError != nil {
			already := ""
			if len(stored) > 0 {
				already = " These were stored before that, see 'ankra secrets list': " + strings.Join(stored, ", ") + "."
			}
			failure := fmt.Errorf("storing the secret %s: %w", input.name, createError)
			if !client.IsSecretSlotRefused(createError) {
				if unconfirmed := unconfirmedWrite("storing the secret "+input.name, "ankra secrets list", createError); unconfirmed != nil {
					failure = unconfirmed
				}
			}
			return nil, stored, fmt.Errorf("%w. Nothing was deployed.%s", failure, already)
		}
		stored = append(stored, request.Label)
		references[input.name] = secretSlotSentinel(slot)
	}
	return references, stored, nil
}

// deployFileStack stages the stack the file declares as a draft and deploys
// that draft, the way 'ankra cluster stacks deploy-draft' does.
func deployFileStack(command *cobra.Command, plan deployFilePlan, references map[string]string, install *deployFileInstall) error {
	file := plan.fetched.File
	stack := client.Stack{Name: plan.stackName, Description: valueOrText(file.Spec.Stack.Description, file.Metadata.Description), Variables: plan.stackVariables()}
	for _, manifest := range file.Spec.Stack.Manifests {
		parents := make([]client.Parent, 0, len(manifest.Parents))
		for _, parent := range manifest.Parents {
			parents = append(parents, client.Parent{Name: parent.Name, Kind: client.AnkraResourceKind(parent.Kind)})
		}
		text := deployfile.WithSecretReferences(manifest.Text, references)
		stack.Manifests = append(stack.Manifests, client.Manifest{Name: manifest.Name, Parents: parents,
			ManifestBase64: base64.StdEncoding.EncodeToString([]byte(text))})
	}
	staged, stageError := apiClient.CreateStackDrafts(command.Context(), plan.cluster.ID, []client.Stack{stack}, false)
	if unconfirmed := unconfirmedWrite("preparing the stack", "ankra cluster stacks show-draft "+plan.stackName+" --cluster "+plan.cluster.Name, stageError); unconfirmed != nil {
		return fmt.Errorf("%w. Nothing was deployed", unconfirmed)
	}
	if stageError != nil {
		return fmt.Errorf("preparing the stack: %w", stageError)
	}
	if len(staged.Errors) > 0 {
		return withExitCode(exitError, fmt.Errorf("the platform refused the stack: %s", strings.Join(importErrorSentences(staged.Errors), "; ")))
	}
	if len(staged.Stacks) != 1 || staged.Stacks[0].DraftID == "" {
		return errors.New("the platform prepared no draft for the stack, so nothing was deployed")
	}
	draftID := staged.Stacks[0].DraftID
	draft, draftError := apiClient.GetClusterStackDraft(command.Context(), plan.cluster.ID, draftID)
	if draftError != nil {
		return deployFileDraftKept(plan.stackName, draftError)
	}
	if !strings.EqualFold(draft.Name(), plan.stackName) || draft.DraftID() != draftID || !draft.IsDraftOnly() {
		return deployFileDraftKept(plan.stackName, errors.New("the draft read back is not the one that was just prepared"))
	}
	result, deployError := apiClient.DeployClusterStackDraft(command.Context(), plan.cluster.ID, draft)
	if unpushed := client.UnpushedWriteFrom(deployError); unpushed != nil {
		install.GitPushDeferred = &unpushed.IsDeferred
		install.Warnings = append(install.Warnings, valueOrText(unpushed.Message, "The stack was saved, but its commit did not reach the GitOps repository."))
		if unpushed.OperationID != "" {
			install.OperationID = &unpushed.OperationID
		}
		return nil
	}
	if unconfirmed := unconfirmedWrite("deploying the stack", plan.stacksCheckCommand(), deployError); unconfirmed != nil {
		return unconfirmed
	}
	if deployError != nil {
		return deployFileDraftKept(plan.stackName, deployError)
	}
	if len(result.Errors) > 0 {
		sentences := []string{}
		for _, resourceError := range result.Errors {
			for _, item := range resourceError.Errors {
				sentences = append(sentences, fmt.Sprintf("%s %s: %s", resourceError.Kind, resourceError.Name, item.Message))
			}
		}
		return deployFileDraftKept(plan.stackName, errors.New(strings.Join(sentences, "; ")))
	}
	install.OperationID, install.GitPushDeferred = result.OperationID, new(bool)
	for _, warning := range result.Warnings {
		install.Warnings = append(install.Warnings, formatValidationWarning(warning))
	}
	return nil
}

func deployFileDraftKept(stackName string, cause error) error {
	return fmt.Errorf("deploying the stack: %w. It may be kept as a draft: see 'ankra cluster stacks show-draft %s'", cause, stackName)
}

func importErrorSentences(resourceErrors []client.ImportResponseResourceError) []string {
	sentences := []string{}
	for _, resourceError := range resourceErrors {
		for _, item := range resourceError.Errors {
			sentences = append(sentences, fmt.Sprintf("%s %s: %s", resourceError.Kind, resourceError.Name, item.Message))
		}
	}
	return sentences
}

func deployFileProfile(command *cobra.Command, plan deployFilePlan, references map[string]string, install *deployFileInstall) error {
	reference := plan.fetched.File.Spec.Profile
	bindings := []client.ParameterBinding{}
	for _, input := range plan.inputs {
		value, isGiven := plan.answers.values[input.name]
		if input.secret {
			value, isGiven = references[input.name], references[input.name] != ""
		}
		if isGiven {
			bindings = append(bindings, client.ParameterBinding{Name: input.name, Value: value, Explicit: true})
		}
	}
	result, deployError := apiClient.InstantiateStackProfile(command.Context(), plan.cluster.ID, client.InstantiateStackProfileRequest{
		ProfileID: reference.ID, Version: &reference.Version, NewStackName: plan.stackName, Parameters: bindings, Deploy: true})
	if unconfirmed := unconfirmedWrite("deploying the stack profile", plan.stacksCheckCommand(), deployError); unconfirmed != nil {
		return unconfirmed
	}
	if deployError != nil {
		return fmt.Errorf("deploying the stack profile: %w", deployError)
	}
	if !result.Deployed {
		return deployFileDraftKept(result.StackName, errors.New("the platform prepared the stack and did not deploy it"))
	}
	install.StackName, install.OperationID = result.StackName, result.OperationID
	install.Warnings = append(install.Warnings, result.Warnings...)
	if len(result.Warnings) == 0 {
		install.GitPushDeferred = new(bool)
	}
	return nil
}

// recordDeployFileInstall lists the install under Applications. The stack is
// deployed whatever this answers, so a refusal is told and does not fail the
// command.
func recordDeployFileInstall(command *cobra.Command, fetched *deployfile.Fetched, install *deployFileInstall) {
	optional := func(value string) *string {
		if value == "" {
			return nil
		}
		return &value
	}
	application, importError := apiClient.ImportDeployFileInstall(command.Context(), client.DeployFileImportRequest{
		ClusterID: install.ClusterID, StackName: install.StackName, CommitSHA: install.CommitSHA,
		Repository: client.DeployFileImportRepository{Host: "github.com", Owner: fetched.Repository.Owner, Name: fetched.Repository.Name},
		DeployFile: client.DeployFileImportFile{Name: fetched.File.Metadata.Name, Description: optional(fetched.File.Metadata.Description), URLTemplate: optional(fetched.File.Spec.URL)}})
	if unconfirmed := unconfirmedWrite("adding it to Applications", "ankra application list", importError); unconfirmed != nil {
		install.ApplicationError = unconfirmed.Error()
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "The stack is deployed. %s\n", unconfirmed)
		return
	}
	if importError != nil {
		install.ApplicationError = importError.Error()
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "The stack is deployed, but it was not added to Applications: %s\n", importError)
		return
	}
	install.Application = application
}
