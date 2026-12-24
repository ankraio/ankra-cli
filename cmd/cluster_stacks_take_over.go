package cmd

// `ankra cluster stacks take-over` (ankra-ekcw03.100): the running Helm
// releases of a namespace plan become add-ons Ankra manages, as they run. A
// person agrees to each release at the revision they saw, so the command
// shows the plan it read and sends exactly that plan's digest; a script that
// skips the question has to name the digest it reviewed.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// clusterStacksTakeOverCmd is hidden while the platform's flag
// take_over_helm_releases is closed to customers (ankra-ekcw03). The command
// works for an organisation it is open for, and 'ankra cluster stacks plan'
// points there.
var clusterStacksTakeOverCmd = &cobra.Command{
	Use:    "take-over --namespace <namespace>",
	Short:  "Take running Helm releases over, as they run, so Ankra manages them",
	Hidden: true,
	Long: `Take over the Helm releases of the plan 'ankra cluster stacks plan' shows for the
same flags. Each release becomes an add-on of the Stack the plan puts it in, with
the chart, version and values it runs now. Nothing on the cluster changes: no
upgrade runs and nothing restarts.

From then on Ankra manages each release, and the next change to its add-on is
the first upgrade Ankra makes. 'ankra cluster helm upgrade-preview' shows what
that would change, before or after.

Secret values among a release's values are kept in the organisation's secrets, not in
Git. The plan's other objects stay as they are, outside the Stacks. --leave-out
keeps a release out.

The command shows the releases and asks first. --yes skips the question, and
then --plan-digest has to name the plan you reviewed ("Plan" in the plan's
output, plan_digest in -o json): when something has changed since, nothing is
taken over and the command exits 8.

Exit 8 also means the plan has open questions, holds no Helm release, or that
every Stack was refused; nothing was taken over then. Exit 1 after a take-over
started means not every Stack was taken over, and the output says which. Where
the platform does not offer this to your organisation, it answers not found
(exit 3).

Needs kubernetes.read and stacks.write on the cluster, and for a release that
holds secret values kubernetes.secrets_reveal there and variables.write.`,
	Example: `  ankra cluster stacks take-over --namespace shop
  ankra cluster stacks take-over --namespace shop --leave-out shop/old --chart-source shop/cache=bitnami
  ankra cluster stacks take-over --namespace shop --plan-digest sha256:4f0c... --yes -o json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		reviewedDigest, _ := cmd.Flags().GetString("plan-digest")
		reviewedDigest = strings.TrimSpace(reviewedDigest)
		isConfirmed, _ := cmd.Flags().GetBool("yes")
		if isConfirmed && reviewedDigest == "" {
			return withExitCode(exitUsage, errors.New(
				"--yes needs --plan-digest: the plan you reviewed, as 'ankra cluster stacks plan' prints it. Leave --yes out to see the releases and be asked"))
		}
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
		if refusal := refuseTakeOverOfPlan(cmd.ErrOrStderr(), plan, reviewedDigest); refusal != nil {
			return refusal
		}
		releases := plannedReleases(plan)
		printTakeOverQuestion(cmd.ErrOrStderr(), cluster.Name, plan, releases)
		if confirmError := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Take over %s? [y/N]: ", pluralCount(len(releases), "Helm release")), isConfirmed); confirmError != nil {
			return confirmError
		}
		consents := make([]client.NamespaceStackReleaseConsent, 0, len(releases))
		for _, release := range releases {
			consents = append(consents, client.NamespaceStackReleaseConsent{Namespace: release.addon.Release.Namespace,
				Name: release.addon.Release.Name, Revision: release.addon.Revision})
		}
		taken, takeOverError := apiClient.TakeOverNamespaceStacks(cmd.Context(), cluster.ID, client.NamespaceStackTakeOverRequest{
			NamespaceStackPlanRequest: request, PlanDigest: plan.PlanDigest, Releases: consents})
		if takeOverError != nil {
			return takeOverRequestError(takeOverError)
		}
		rendered, renderError := renderStructured(cmd, taken)
		if renderError != nil {
			return renderError
		}
		if !rendered {
			printTakeOver(cmd.OutOrStdout(), cluster.Name, taken)
		}
		return takeOverOutcomeError(taken)
	},
}

// refuseTakeOverOfPlan answers why this plan cannot be taken over, before
// anything is asked or sent.
func refuseTakeOverOfPlan(errorOutput io.Writer, plan *client.NamespaceStackPlan, reviewedDigest string) error {
	if !plan.TakeOverOffered {
		return withExitCode(exitNotFound, errors.New("the platform does not offer taking Helm releases over to this organisation"))
	}
	if reviewedDigest != "" && reviewedDigest != plan.PlanDigest {
		return withExitCode(exitBlocked, fmt.Errorf(
			"the plan is not the one you reviewed: it is %s now. What runs in the namespaces, your flags or the connected registries changed. "+
				"Nothing was taken over. Read it again with 'ankra cluster stacks plan'", plan.PlanDigest))
	}
	if !plan.Ready {
		printNamespaceStackQuestions(errorOutput, plan)
		return withExitCode(exitBlocked, errors.New(
			"the plan has open questions, so nothing was taken over. Answer the ones marked \"must answer\" with the flags shown"))
	}
	if len(plannedReleases(plan)) == 0 {
		return withExitCode(exitBlocked, errors.New("the plan holds no Helm release, so there is nothing to take over"))
	}
	return nil
}

// printTakeOverQuestion writes what the person is about to agree to: every
// release at its revision, and what happens now and later.
func printTakeOverQuestion(output io.Writer, clusterName string, plan *client.NamespaceStackPlan, releases []plannedRelease) {
	_, _ = fmt.Fprintf(output, "On cluster %s, Ankra takes over:\n", clusterName)
	secretCount := 0
	for _, release := range releases {
		_, _ = fmt.Fprintf(output, "  Helm release %s (%s), as add-on %s of Stack %s\n", releaseAtRevision(release.addon),
			strings.TrimSpace(release.addon.ChartName+" "+release.addon.ChartVersion), release.addon.Name, release.stack)
		secretCount += len(plannedSecretPaths(plan, release.stack, release.addon.Name))
	}
	_, _ = fmt.Fprintln(output, "Nothing on the cluster changes now. The next change to an add-on is its first upgrade by Ankra;")
	_, _ = fmt.Fprintln(output, "'ankra cluster helm upgrade-preview' shows what that would change.")
	if secretCount > 0 {
		_, _ = fmt.Fprintf(output, "%s kept in the organisation's secrets.\n", secretValuesAre(secretCount))
	}
}

// secretValuesAre starts a sentence on how many secret values there are.
func secretValuesAre(count int) string {
	verb := " are"
	if count == 1 {
		verb = " is"
	}
	return pluralCount(count, "secret value") + verb
}

// takeOverRequestError classifies a take-over the platform refused whole. A
// 409 is its answer to a plan that moved between the read and the write.
func takeOverRequestError(takeOverError error) error {
	wrapped := fmt.Errorf("taking the Helm releases over: %w", takeOverError)
	var refused *client.UnexpectedResponseError
	if errors.As(takeOverError, &refused) && refused.StatusCode == http.StatusConflict {
		return withExitCode(exitBlocked, wrapped)
	}
	return wrapped
}

// printTakeOver writes what became of each Stack.
func printTakeOver(output io.Writer, clusterName string, taken *client.NamespaceStackTakeOver) {
	_, _ = fmt.Fprintf(output, "Cluster %s:\n", clusterName)
	for _, stack := range taken.Stacks {
		switch stack.Outcome {
		case client.TakeOverDone:
			_, _ = fmt.Fprintf(output, "  Stack %s: Ankra manages it from now on.\n", stack.Stack)
			for _, release := range stack.Releases {
				_, _ = fmt.Fprintf(output, "    Helm release %s/%s is add-on %s\n", release.Namespace, release.Name, release.Addon)
			}
			if stack.SecretsStored > 0 {
				_, _ = fmt.Fprintf(output, "    %s kept in the organisation's secrets\n", secretValuesAre(stack.SecretsStored))
			}
		case client.TakeOverRefused:
			_, _ = fmt.Fprintf(output, "  Stack %s: not taken over. %s\n", stack.Stack, stack.Refusal)
		case client.TakeOverFailed, client.TakeOverNotAttempted:
			_, _ = fmt.Fprintf(output, "  Stack %s: not taken over. %s\n", stack.Stack, stack.Failure)
		case client.TakeOverUnknown:
			_, _ = fmt.Fprintf(output, "  Stack %s: not known. %s\n", stack.Stack, stack.Failure)
		default:
			_, _ = fmt.Fprintf(output, "  Stack %s: not known. The platform answered %q, which this version of the CLI does not know.\n", stack.Stack, stack.Outcome)
		}
		if stack.CommitURL != nil && *stack.CommitURL != "" {
			_, _ = fmt.Fprintf(output, "    Commit: %s\n", *stack.CommitURL)
		}
		if stack.GitPush != nil {
			printTakeOverPush(output, stack.GitPush)
		}
		for _, warning := range stack.Warnings {
			_, _ = fmt.Fprintf(output, "    Warning: %s\n", warning)
		}
	}
	if len(taken.StaysOutside) > 0 {
		_, _ = fmt.Fprintln(output, "Stays as it is, outside the Stacks:")
		for _, object := range taken.StaysOutside {
			name := object.Name
			if object.Namespace != "" {
				name = object.Namespace + "/" + name
			}
			_, _ = fmt.Fprintf(output, "  %s %s\n", object.Kind, name)
		}
	}
}

func printTakeOverPush(output io.Writer, push *client.NamespaceStackTakeOverPush) {
	if push.State == "failed" {
		_, _ = fmt.Fprintf(output, "    Warning: the push to the cluster's Git repository failed: %s\n", orDash(push.Detail))
		return
	}
	_, _ = fmt.Fprint(output, "    The push to the cluster's Git repository is running")
	if push.ExecutionID != "" {
		_, _ = fmt.Fprintf(output, ": operation %s", push.ExecutionID)
	}
	_, _ = fmt.Fprintln(output)
}

// takeOverOutcomeError turns what became of the Stacks into the exit code:
// nil when Ankra manages every one, exitBlocked when it refused every one
// and so took nothing, and a failure for everything between.
func takeOverOutcomeError(taken *client.NamespaceStackTakeOver) error {
	doneCount, refusedCount := 0, 0
	for _, stack := range taken.Stacks {
		switch stack.Outcome {
		case client.TakeOverDone:
			doneCount++
		case client.TakeOverRefused:
			refusedCount++
		}
	}
	switch {
	case len(taken.Stacks) == 0:
		return withExitCode(exitError, errors.New(
			"the platform did not say what became of the Stacks. 'ankra cluster inventory' shows what Ankra manages"))
	case taken.Detail == "" && doneCount == len(taken.Stacks):
		return nil
	case taken.Detail == "" && refusedCount == len(taken.Stacks):
		return withExitCode(exitBlocked, errors.New("no Stack was taken over"))
	default:
		return withExitCode(exitError, fmt.Errorf("only %d of %s taken over. Read the plan again before taking the rest over",
			doneCount, pluralCount(len(taken.Stacks), "Stack")))
	}
}

func init() {
	clusterStacksCmd.AddCommand(clusterStacksTakeOverCmd)
	registerNamespaceStackPlanFlags(clusterStacksTakeOverCmd)
	clusterStacksTakeOverCmd.Flags().String("plan-digest", "", "Take over only this plan, as 'ankra cluster stacks plan' printed it")
	clusterStacksTakeOverCmd.Flags().BoolP("yes", "y", false, "Skip the question (needs --plan-digest)")
	registerStructuredOutputFlags(clusterStacksTakeOverCmd)
}
