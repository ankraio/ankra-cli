package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/spf13/cobra"
)

var pagesReleaseCmd = &cobra.Command{
	Use:   "release <site> <deployment>",
	Short: "Put a deployment live that was held over what looks like a credential",
	Long: `Release a held deployment. A deploy whose files carry what looks like a
credential is stored and served nowhere until someone releases it ('ankra
pages deployments <site>' shows it as held).

Releasing needs security.manage, which owners and admins hold. Once the
organisation has saved any Pages rule, its unhold_by rule decides too:
admins, the default, lets only owners and admins release; publishers lets
everyone whose role manages security; nobody refuses everyone, owners
included. A release the rule refuses prints the platform's sentence on who
may and exits 7; 'ankra pages rules set unhold_by <publishers|admins|nobody>'
changes the rule.

Read the findings first: a release publishes those files to everyone who can
open the site. When the credential is real, revoke it, take it out of the
files and deploy again instead, then remove the held deployment with 'ankra
pages erase'.

The command names the findings and asks before it releases; with no terminal to
ask on it needs --yes. The deployment goes
live under the alias it was made for; --no-publish stores it without going
live, and 'ankra pages rollback <site> --to <deployment>' can put it in
production later.

When the alias moved after the deployment was made, a release would replace a
newer version, so it is refused until --replace names the deployment the alias
serves now ('ankra pages get <site>' shows it).`,
	Example: `  ankra pages release handbook 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra pages release handbook 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e --no-publish`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesRelease,
}

var pagesEraseCmd = &cobra.Command{
	Use:   "erase <site> <deployment>",
	Short: "Delete one deployment of a site for good",
	Long: `Delete one deployment's files for good. It cannot be brought back, and no
rollback can return to it. The rest of the site is untouched.

The command asks first; with no terminal to ask on it needs --yes. A
deployment an alias serves is refused: move the alias first, with 'ankra
pages rollback' or a new deploy.`,
	Example: `  ankra pages erase handbook 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e
  ankra pages erase handbook 0b7c4d0a-5f6a-4b8c-9d0e-1f2a3b4c5d6e --yes`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesErase,
}

func runPagesRelease(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName, deploymentID := args[0], args[1]
	isStoredOnly, _ := cmd.Flags().GetBool("no-publish")
	replacedID, _ := cmd.Flags().GetString("replace")
	yes, _ := cmd.Flags().GetBool("yes")
	if isStoredOnly && replacedID != "" {
		return withExitCode(exitUsage, errors.New("--replace names the deployment an alias stops serving, and with --no-publish no alias moves; pass one of them"))
	}
	if reviewError := reviewHeldPagesDeployment(cmd, siteName, deploymentID); reviewError != nil {
		return reviewError
	}
	consequence := "It goes live at once, to everyone who can open the site."
	if isStoredOnly {
		consequence = "It is stored without going live."
	}
	if confirmError := confirmPagesVersion(cmd, yes, "releasing a held deployment",
		fmt.Sprintf("Release deployment %s of site %q? %s [y/N]: ", deploymentID, siteName, consequence)); confirmError != nil {
		return confirmError
	}
	request := client.PagesReleaseRequest{ExpectedDeploymentID: replacedID}
	if isStoredOnly {
		isPublished := false
		request.Publish = &isPublished
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	deployment, releaseError := apiClient.ReleasePagesDeployment(ctx, siteName, deploymentID, request)
	if client.IsPagesError(releaseError, client.PagesCodeAliasMoved) {
		return fmt.Errorf("release deployment: the alias has moved, so this would replace another version of %s than expected, and nothing was changed; 'ankra pages get %s' shows what each alias serves: pass that deployment with --replace, or release it with --no-publish",
			siteName, siteName)
	}
	if releaseError != nil {
		return pagesError("release deployment", siteName, releaseError)
	}
	if written, renderError := renderStructured(cmd, deployment); written || renderError != nil {
		return renderError
	}
	if isStoredOnly {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Released deployment %s of %s. No alias serves it.\n", deployment.ID, siteName)
		if deployment.UnpublishedExpiresAt != "" {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "It can be put live until %s.\n", deployment.UnpublishedExpiresAt)
		}
		return nil
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Released deployment %s: %s of %s serves it now.\n", deployment.ID,
		deployment.Alias, siteName)
	printPagesAddress(cmd, deployment.URL, "")
	return nil
}

// reviewHeldPagesDeployment prints what the deployment is held for on stderr,
// so the person deciding has read it. One that is listed and not held is
// refused before anything is asked. One older than the platform lists cannot
// be shown, which is said; the release itself still answers for it.
func reviewHeldPagesDeployment(cmd *cobra.Command, siteName string, deploymentID string) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	list, listError := apiClient.ListPagesDeployments(ctx, siteName, pages.DeploymentListLimit)
	if listError != nil {
		return pagesError("release deployment", siteName, listError)
	}
	for _, deployment := range list.Items {
		if !strings.EqualFold(deployment.ID, deploymentID) {
			continue
		}
		if deployment.Status != client.PagesDeploymentHeld {
			return pagesError("release deployment", siteName, &client.PagesError{Code: client.PagesCodeDeploymentNotHeld})
		}
		printPagesFindings(cmd.ErrOrStderr(), deployment.Hold)
		return nil
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Deployment %s is not among the newest %d of %s, so what it is held for cannot be shown here.\n",
		deploymentID, pages.DeploymentListLimit, siteName)
	return nil
}

func runPagesErase(cmd *cobra.Command, args []string) error {
	siteName, deploymentID := args[0], args[1]
	yes, _ := cmd.Flags().GetBool("yes")
	if confirmError := confirmPagesVersion(cmd, yes, "erasing a deployment",
		fmt.Sprintf("Erase deployment %s of site %q? Its files are deleted and it cannot be brought back. [y/N]: ",
			deploymentID, siteName)); confirmError != nil {
		return confirmError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	if eraseError := apiClient.ErasePagesDeployment(ctx, siteName, deploymentID); eraseError != nil {
		return pagesError("erase deployment", siteName, eraseError)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Deployment %s of %s erased.\n", deploymentID, siteName)
	return nil
}

// confirmPagesVersion asks the question unless --yes answered it. With no
// terminal to ask on it exits 2 and names --yes, so a script that forgot it
// fails instead of reading an empty answer as a no.
func confirmPagesVersion(cmd *cobra.Command, yes bool, action string, question string) error {
	if yes {
		return nil
	}
	if !promptIsInteractive(cmd.InOrStdin()) {
		return withExitCode(exitUsage, fmt.Errorf("%s needs confirmation, but there is no terminal to ask on; nothing was changed. Re-run with --yes to confirm", action))
	}
	return confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(), question, false)
}

// printPagesFindings prints a finding a line: its kind, file and line, which
// is all the platform keeps of it.
func printPagesFindings(out io.Writer, hold *client.PagesHold) {
	if hold == nil {
		return
	}
	for _, finding := range hold.Findings {
		_, _ = fmt.Fprintf(out, "  %s in %s line %d\n", finding.Kind, finding.Path, finding.Line)
	}
}

// heldPagesDeployError prints why a deploy was held on stderr and answers the
// error it ends with: stdout carries no address, because nothing answers at
// one, and the exit code says the deploy waits on a person.
func heldPagesDeployError(notes io.Writer, siteName string, deployment client.PagesDeployment) error {
	if deployment.Hold != nil && deployment.Hold.Message != "" {
		_, _ = fmt.Fprintln(notes, deployment.Hold.Message)
	}
	printPagesFindings(notes, deployment.Hold)
	return withExitCode(exitWaiting, fmt.Errorf("deployment %s of %s is held and not live; take the credential out of the files and deploy again, or have someone whose role manages security, and whom the organisation's Pages rules (unhold_by) let, run 'ankra pages release %s %s'",
		deployment.ID, siteName, siteName, deployment.ID))
}

func init() {
	registerStructuredOutputFlags(pagesReleaseCmd)
	pagesReleaseCmd.Flags().Bool("no-publish", false, "Store the deployment without going live")
	pagesReleaseCmd.Flags().String("replace", "", "Deployment the alias serves now that this one may replace, when the alias moved since")
	pagesReleaseCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	pagesEraseCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	pagesCmd.AddCommand(pagesReleaseCmd, pagesEraseCmd)
}
