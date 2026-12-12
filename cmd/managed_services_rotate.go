package cmd

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// Rotating a managed service's shared owner credential (cluster ankra-8yhza3).
// Like a disconnection it is two steps on the platform: prepare a rotation
// review (the platform names every connected application environment and
// whether it breaks, and stores the plan with a digest; nothing changes),
// show every statement of it in the platform's own words, and confirm it by
// that digest only after a yes at the prompt or --yes. The new credential is
// made in the cluster; the CLI never sees it.

// serviceRotationPollInterval is how often --wait asks where a confirmed
// rotation has got to. A variable so tests do not sleep.
var serviceRotationPollInterval = 5 * time.Second

func newServicesRotateCredentialCommand() *cobra.Command {
	rotateCommand := &cobra.Command{
		Use:   "rotate-credential <service>",
		Short: "Rotate a managed service's shared owner credential: review who it breaks, then confirm",
		Long: `Rotate the shared owner credential of a managed service: the credential every
application connected with it reads. It is the only way to make sure an
application that once held the credential, such as one you disconnected, can
no longer authenticate, and it changes the credential for every application
still on it.

It is two steps on the platform. First a rotation review is prepared: the
platform works out what rotating does and stores that plan with a digest for
ten minutes. Preparing changes nothing. The review is shown in the platform's
own words:

  What happens   how the new credential is made, in the cluster: for
                 PostgreSQL the operator writes the owner Secret again with a
                 new password; for the other engines Ankra raises the
                 credential generation on the service's stack and the deploy
                 that follows writes a new one, restarting the service's pods
                 where the engine needs it
  Breaks         every connected application environment on the owner
                 credential: it cannot connect from the rotation until its
                 next deploy copies the new credential
  Not affected   environments with a credential of their own
  Other copies   copies of the old credential made by hand, which stop
                 working too
  Applications   each connected environment and what the rotation does to it

The credential is rotated only when you confirm the review: at the prompt, or
with --yes. Without a terminal to ask on, --yes is required. --review-only
shows the review and confirms nothing.

Once the rotation takes effect, each application on the owner credential is
marked as needing a deploy: deploy each of them then. --wait follows the
rotation until it has settled: for PostgreSQL until the new Secret is seen,
for the other engines until the service's readiness check has passed with
it. The new credential is never shown; it stays in the cluster.

Ankra rotates the owner credential of a managed PostgreSQL service, and of
the other engines once the platform offers it for them; for any other service
the platform refuses the review and nothing changes.`,
		Example: `  ankra services rotate-credential orders-db
  ankra services rotate-credential orders-db --review-only
  ankra services rotate-credential cache --cluster prod --yes --wait
  ankra services rotate-credential orders-db -o json --yes`,
		Args: cobra.ExactArgs(1),
		RunE: runServicesRotateCredential,
	}
	rotateCommand.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
	rotateCommand.Flags().Bool("review-only", false, "Prepare and show the rotation review, but do not confirm it")
	rotateCommand.Flags().BoolP("yes", "y", false, "Confirm the reviewed rotation without asking")
	rotateCommand.Flags().Bool("wait", false, "Follow the confirmed rotation until it has settled; exit non-zero unless it took effect")
	rotateCommand.Flags().Duration("timeout", 30*time.Minute, "How long --wait follows the rotation")
	registerStructuredOutputFlags(rotateCommand)
	return rotateCommand
}

// serviceRotationFlagsError refuses flags that cannot go together, before
// anything is read from or prepared on the platform.
func serviceRotationFlagsError(command *cobra.Command) error {
	reviewOnly, _ := command.Flags().GetBool("review-only")
	yes, _ := command.Flags().GetBool("yes")
	wait, _ := command.Flags().GetBool("wait")
	switch {
	case reviewOnly && yes:
		return withExitCode(exitUsage, errors.New("--review-only confirms nothing, so it cannot be combined with --yes"))
	case reviewOnly && wait:
		return withExitCode(exitUsage, errors.New("--review-only confirms nothing, so there is nothing for --wait to follow"))
	case !wait && command.Flags().Changed("timeout"):
		return withExitCode(exitUsage, errors.New("--timeout bounds --wait, so it needs --wait"))
	case wait:
		if timeout, _ := command.Flags().GetDuration("timeout"); timeout <= 0 {
			return withExitCode(exitUsage, fmt.Errorf("--timeout must be positive, got %s", timeout))
		}
	}
	return nil
}

func runServicesRotateCredential(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	if flagsError := serviceRotationFlagsError(command); flagsError != nil {
		return flagsError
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
		return fmt.Errorf("service %q was retired at %s, so there is no credential to rotate", instance.Name, *instance.ReleasedAt)
	}
	rotation, prepareError := apiClient.PrepareServiceOwnerCredentialRotation(ctx, instance.ID,
		client.ServiceOwnerCredentialRotationRequest{ExpectedGeneration: instance.Generation})
	if prepareError != nil {
		return prepareError
	}

	human := serviceHumanWriter(command)
	names := newServiceNames(command)
	printServiceOwnerCredentialRotationPlan(human, names, *rotation)
	if reviewOnly, _ := command.Flags().GetBool("review-only"); reviewOnly {
		if _, renderError := renderStructured(command, rotation); renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(human, "\nNothing changed. Run the command again without --review-only to rotate the credential; "+
			"each run prepares a new review (this one is open until %s).\n", rotation.ExpiresAt)
		return nil
	}
	if confirmError := confirmServiceCredentialRotation(command, *rotation); confirmError != nil {
		return confirmError
	}
	confirmed, confirmError := apiClient.ConfirmServiceOwnerCredentialRotation(ctx, instance.ID, rotation.ID, rotation.Digest)
	if confirmError != nil {
		var unexpected *client.UnexpectedResponseError
		if errors.As(confirmError, &unexpected) && unexpected.StatusCode == http.StatusConflict {
			return fmt.Errorf("%w - nothing changed: the platform refused the confirmation for the reason above; when the service "+
				"changed since the rotation was reviewed or the review expired, run the command again to review it again", confirmError)
		}
		return confirmError
	}
	if confirmed.ConfirmedAt == nil {
		// A 200 that does not record the confirmation is not read as one.
		return fmt.Errorf("the platform answered the confirmation of rotation %s without recording it as confirmed (state %s); "+
			"check with 'ankra services get %s' before rotating again", confirmed.ID, confirmed.State, instance.Name)
	}
	var waitError error
	if wait, _ := command.Flags().GetBool("wait"); wait {
		timeout, _ := command.Flags().GetDuration("timeout")
		confirmed, waitError = waitForServiceCredentialRotation(command, instance.ID, *confirmed, timeout)
	} else {
		waitError = serviceRotationLapsedError(*confirmed)
	}
	if rendered, renderError := renderStructured(command, confirmed); rendered || renderError != nil {
		return errors.Join(waitError, renderError)
	}
	printServiceCredentialRotationReceipt(command.OutOrStdout(), instance.Name, *confirmed)
	return waitError
}

// confirmServiceCredentialRotation asks for a yes before the rotation is
// confirmed. --yes skips the question. Without a terminal to ask on, --yes is
// required: the refusal exits 4 like a declined prompt, and says how to go
// on. The question and its answer go to stderr, so -o json|yaml stays
// parseable.
func confirmServiceCredentialRotation(command *cobra.Command, rotation client.ServiceOwnerCredentialRotation) error {
	if yes, _ := command.Flags().GetBool("yes"); yes {
		return nil
	}
	serviceName := rotation.Plan.ServiceName
	errOut := command.ErrOrStderr()
	if !promptIsInteractive(command.InOrStdin()) {
		return withExitCode(exitCancelled, fmt.Errorf("nothing changed: rotating the owner credential of service %q needs a yes, "+
			"and there is no terminal to ask on; read the review and run the command again with --yes to rotate it "+
			"(--review-only shows the review without asking)", serviceName))
	}
	prompt := fmt.Sprintf("\nRotate the owner credential of service %q as reviewed above? %s [y/N]: ", serviceName,
		serviceRotationBreakingSummary(rotation.Plan))
	if promptError := confirmPrompt(command.InOrStdin(), errOut, prompt, false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			_, _ = fmt.Fprintln(errOut, "Nothing changed: the credential stays as it is.")
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// serviceRotationBreakingSummary is the prompt's reminder of who breaks.
func serviceRotationBreakingSummary(plan client.ServiceOwnerCredentialRotationPlan) string {
	switch plan.Breaking {
	case 0:
		return "No connected application breaks."
	case 1:
		return "1 connected application environment breaks (marked above)."
	}
	return fmt.Sprintf("%d connected application environments break (marked above).", plan.Breaking)
}

// serviceRotationConsumerBreaks is how long a breaking environment stays
// broken: until its next deploy, or, on another cluster where Ankra delivers
// no connection, until the new credential is copied to it by hand.
func serviceRotationConsumerBreaks(consumer client.ServiceOwnerCredentialRotationConsumer) string {
	if consumer.Credential == serviceRotationOtherCluster {
		return "BREAKS until the new credential is copied to it by hand"
	}
	return "BREAKS until its next deploy"
}

// serviceRotationOtherCluster is the credential of an environment on another
// cluster than the service's.
const serviceRotationOtherCluster = "other_cluster"

// waitForServiceCredentialRotation asks where a confirmed rotation has got to
// (the platform answers a repeated confirmation with the rotation as it is
// now, and rotates nothing) until it has settled and its effect is known.
// An ask that fails is asked again until the deadline: the rotation is
// confirmed whatever the network does, and a script that read a failure as
// "nothing happened" would rotate a second time. Running past the timeout
// exits with the wait code; a rotation that lapsed exits non-zero with what
// it came back with.
func waitForServiceCredentialRotation(command *cobra.Command, instanceID string, rotation client.ServiceOwnerCredentialRotation,
	timeout time.Duration) (*client.ServiceOwnerCredentialRotation, error) {
	deadline := time.Now().Add(timeout)
	current := rotation
	var lastReadError error
	for {
		effect := valueOr(current.Effect, "")
		if lapsedError := serviceRotationLapsedError(current); lapsedError != nil {
			return &current, lapsedError
		}
		if current.State == client.ServiceOwnerCredentialRotationSettled && effect == client.ServiceOwnerCredentialRotationTaken {
			return &current, nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			reason := fmt.Sprintf("it is still %s (effect %s)", current.State, valueOr(current.Effect, "unknown"))
			if lastReadError != nil {
				reason = fmt.Sprintf("the last ask failed: %v", lastReadError)
			}
			return &current, withExitCode(exitWaitTimeout, fmt.Errorf(
				"rotation %s of service %q was confirmed, and after %s %s; do not rotate again to find out: 'ankra services get %s' "+
					"shows whether its applications need a deploy", current.ID, current.Plan.ServiceName, timeout, reason, current.Plan.ServiceName))
		}
		select {
		case <-command.Context().Done():
			return &current, fmt.Errorf("rotation %s was confirmed; following it stopped: %w", current.ID, command.Context().Err())
		case <-time.After(min(serviceRotationPollInterval, remaining)):
		}
		next, readError := apiClient.ConfirmServiceOwnerCredentialRotation(command.Context(), instanceID, current.ID, current.Digest)
		if readError != nil {
			lastReadError = readError
			_, _ = fmt.Fprintf(command.ErrOrStderr(), "Rotation %s is confirmed; asking where it has got to failed (%v), asking again.\n",
				current.ID, readError)
			continue
		}
		lastReadError = nil
		current = *next
	}
}

// serviceRotationLapsedError is the failure of a rotation that lapsed: it
// never takes effect, and the credential did not change. nil for any other.
func serviceRotationLapsedError(rotation client.ServiceOwnerCredentialRotation) error {
	if valueOr(rotation.Effect, "") != client.ServiceOwnerCredentialRotationLapsed {
		return nil
	}
	return fmt.Errorf("rotation %s did not take effect (%s): nothing changed, and the old credential still works", rotation.ID,
		serviceRotationOutcomeText(rotation))
}

// serviceRotationOutcomeText is what a settled rotation came back with, or
// that it has not settled.
func serviceRotationOutcomeText(rotation client.ServiceOwnerCredentialRotation) string {
	if rotation.Outcome == nil {
		return "not settled yet"
	}
	if rotation.Outcome.Note == "" {
		return rotation.Outcome.Secret
	}
	return rotation.Outcome.Secret + ": " + rotation.Outcome.Note
}

// printServiceOwnerCredentialRotationPlan shows a rotation review: what it
// rotates, every statement of the platform's as sent, and every connected
// application environment with what the rotation does to it.
func printServiceOwnerCredentialRotationPlan(out io.Writer, names *serviceNames, rotation client.ServiceOwnerCredentialRotation) {
	plan := rotation.Plan
	_, _ = fmt.Fprintf(out, "Credential rotation review %s of service %q (generation %d)\n", rotation.ID, plan.ServiceName, plan.Generation)
	serviceRotationLine(out, "Cluster", names.clusterWithID(plan.ClusterID))
	state := rotation.State
	if rotation.State == client.ServiceOwnerCredentialRotationPending || rotation.State == client.ServiceOwnerCredentialRotationExpired {
		state += " (window ends " + rotation.ExpiresAt + ")"
	}
	serviceRotationLine(out, "State", state)
	rotates := fmt.Sprintf("the credential of %s in the Secret %s", plan.OwnerRole, plan.SecretName)
	if plan.Method == client.ServiceOwnerCredentialRotationGenerationBump {
		rotates += fmt.Sprintf(", by raising the credential generation to %d on stack %s", plan.CredentialGeneration, plan.StackName)
	}
	serviceRotationLine(out, "Rotates", rotates)
	switch {
	case plan.Rotations == 1:
		serviceRotationLine(out, "Earlier", "1 rotation of this credential took effect before this one")
	case plan.Rotations > 1:
		serviceRotationLine(out, "Earlier", fmt.Sprintf("%d rotations of this credential took effect before this one", plan.Rotations))
	}
	statements := plan.Statements
	serviceRotationLine(out, "What happens", statements.WhatHappens)
	serviceRotationLine(out, "Breaks", statements.Breaks)
	serviceRotationLine(out, "Not affected", statements.NotAffected)
	serviceRotationLine(out, "Other copies", statements.OtherCopies)
	serviceRotationLine(out, "Ankra's check", statements.Heal)
	if len(plan.Consumers) == 0 {
		serviceRotationLine(out, "Applications", "none connected")
	} else {
		_, _ = fmt.Fprintln(out, "  Applications:")
		for _, consumer := range plan.Consumers {
			applicationName := consumer.ApplicationName
			breaks := "not affected"
			if consumer.Breaks {
				breaks = serviceRotationConsumerBreaks(consumer)
			}
			_, _ = fmt.Fprintf(out, "    %s  application %s, cluster %s, namespace %s: %s (%s)\n", consumer.ID,
				names.consumerApplication(consumer.ApplicationID, &applicationName), names.cluster(consumer.ClusterID),
				consumer.Namespace, breaks, consumer.Credential)
			if consumer.Statement != "" {
				_, _ = fmt.Fprintf(out, "      %s\n", consumer.Statement)
			}
		}
	}
	serviceRotationLine(out, "Digest", rotation.Digest)
}

// printServiceCredentialRotationReceipt shows a confirmed rotation: its state
// and effect, what it came back with, and what to do next.
func printServiceCredentialRotationReceipt(out io.Writer, serviceName string, rotation client.ServiceOwnerCredentialRotation) {
	_, _ = fmt.Fprintf(out, "\nThe owner credential rotation of service %q is confirmed (rotation %s, confirmed %s).\n",
		serviceName, rotation.ID, valueOr(rotation.ConfirmedAt, "-"))
	serviceRotationLine(out, "State", rotation.State)
	effect := valueOr(rotation.Effect, "unknown")
	if rotation.EffectiveAt != nil {
		effect += " at " + *rotation.EffectiveAt
	}
	serviceRotationLine(out, "Effect", effect)
	if rotation.Outcome != nil {
		serviceRotationLine(out, "Outcome", serviceRotationOutcomeText(rotation))
	}
	switch valueOr(rotation.Effect, "") {
	case client.ServiceOwnerCredentialRotationTaken:
		if rotation.Plan.Breaking > 0 {
			_, _ = fmt.Fprintf(out, "Deploy each application marked as breaking above now: until its next deploy it cannot connect to %q. "+
				"One on another cluster needs the new credential copied to it by hand.\n", serviceName)
		}
		if rotation.State != client.ServiceOwnerCredentialRotationSettled {
			_, _ = fmt.Fprintln(out, "The rotation settles once the service's readiness check has passed with the new Secret; --wait follows it there.")
		}
	case client.ServiceOwnerCredentialRotationLapsed:
		_, _ = fmt.Fprintln(out, "The rotation did not take effect: nothing changed, and the old credential still works.")
	case client.ServiceOwnerCredentialRotationAwaiting:
		_, _ = fmt.Fprintf(out, "Ankra has not seen the new Secret yet. Once it has, 'ankra services get %s' marks each application on the "+
			"owner credential as needing a deploy; --wait follows the rotation there.\n", serviceName)
	}
}

// serviceRotationLine prints one labelled line of a rotation review or
// receipt; an empty value prints nothing.
func serviceRotationLine(out io.Writer, label string, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "  %-14s %s\n", label+":", value)
}
