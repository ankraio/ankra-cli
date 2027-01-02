package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// Upgrading a running managed service to another version of its package
// (ankra-t5jf5.34.4.12.19). Like a reconfiguration it is two steps on the
// platform: prepare an upgrade review (the platform works out both versions,
// the restart and what the new version changes, and stores the plan with a
// digest; nothing changes), show it, and confirm it by that digest only after
// a yes at the prompt or --yes.

func newServicesUpgradeCommand() *cobra.Command {
	upgradeCommand := &cobra.Command{
		Use:   "upgrade <service>",
		Short: "Upgrade a running service to a newer version of its package: review what it does, then confirm",
		Long: `Upgrade a running managed service to a newer version of its package. Without
--to it moves to the newest version your organisation can use; --to names
another, by version (1.1.0) or by package version id. 'ankra services packages
list' lists the versions. An upgrade only moves forward, except when the last
upgrade of the service failed: then it can go back to the version it ran
before. The Day 2 line of 'ankra services get <service>' says whether Ankra
upgrades the service at all.

It is two steps on the platform. First an upgrade review is prepared: the
platform works out what the upgrade does and stores that plan with a digest
for ten minutes. Preparing changes nothing. An upgrade the platform refuses is
refused here, in its words, and nothing changes. The review shows:

  Package, Engine  the versions it moves from and to, and the engine image
  Restart          whether the service keeps answering while it restarts
  Changes          what each version in between says it changed
  Applications     every connected application; each keeps its address and
                   credentials
  Backups          the backup policy the service keeps, whether it is
                   backed up after the upgrade, and the newest complete
                   restore point
  Effects          what happens to the running service, in the platform's
                   words

The service changes only when you confirm the review: at the prompt, or with
--yes. Without a terminal to ask on, --yes is required. --review-only shows
the review and confirms nothing. Confirming writes the service's stack; the
deploy that follows applies the upgrade, and the receipt names that operation
so you can follow it with 'ankra cluster operations list <operation> --watch'.`,
		Example: `  ankra services upgrade orders-db
  ankra services upgrade orders-db --review-only
  ankra services upgrade orders-db --to 1.11.0
  ankra services upgrade cache --cluster prod -o json --yes`,
		Args: cobra.ExactArgs(1),
		RunE: runServicesUpgrade,
	}
	upgradeCommand.Flags().String("to", "", "The package version to move to: a version (1.1.0) or a package version id (default: the newest)")
	upgradeCommand.Flags().String("cluster", "", "The cluster the service runs on, when its name is not unique (name or id)")
	upgradeCommand.Flags().Bool("review-only", false, "Prepare and show the upgrade review, but do not confirm it")
	upgradeCommand.Flags().BoolP("yes", "y", false, "Confirm the reviewed upgrade without asking")
	registerStructuredOutputFlags(upgradeCommand)
	return upgradeCommand
}

// serviceUpgradeFlagsError refuses flags that cannot go together, and an
// empty --to, which would otherwise read as "the newest".
func serviceUpgradeFlagsError(command *cobra.Command) error {
	reviewOnly, _ := command.Flags().GetBool("review-only")
	yes, _ := command.Flags().GetBool("yes")
	if reviewOnly && yes {
		return withExitCode(exitUsage, errors.New("--review-only confirms nothing, so it cannot be combined with --yes"))
	}
	if target, _ := command.Flags().GetString("to"); command.Flags().Changed("to") && strings.TrimSpace(target) == "" {
		return withExitCode(exitUsage, errors.New("--to takes a version such as 1.1.0, or a package version id; leave it out for the newest version"))
	}
	return nil
}

// resolveServiceUpgradeTarget turns --to into a package version id: an id as
// given, or a version of the package the service runs, from the publisher
// that published it. Another publisher's package of the same name is never
// matched.
func resolveServiceUpgradeTarget(ctx context.Context, instance client.ServiceInstance, target string) (string, error) {
	target = strings.TrimSpace(target)
	if looksLikeUUID(target) {
		return target, nil
	}
	packages, listError := listAllServicePackages(ctx)
	if listError != nil {
		return "", listError
	}
	var running *client.ServicePackageSummary
	for index := range packages {
		if packages[index].ID == instance.PackageVersionID {
			running = &packages[index]
			break
		}
	}
	if running == nil {
		return "", withExitCode(exitNotFound, fmt.Errorf("the catalogue does not list the package version service %q runs (%s), so version %q "+
			"cannot be looked up; pass the id of the version to move to instead", instance.Name, instance.PackageVersionID, target))
	}
	for _, servicePackage := range packages {
		if servicePackage.Name == running.Name && servicePackage.PublisherID == running.PublisherID && servicePackage.Version == target {
			return servicePackage.ID, nil
		}
	}
	return "", withExitCode(exitNotFound, fmt.Errorf("package %s has no version %q your organisation can use; service %q runs %s - "+
		"run 'ankra services packages list' to see the versions", running.Name, target, instance.Name, running.Version))
}

func runServicesUpgrade(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	if flagsError := serviceUpgradeFlagsError(command); flagsError != nil {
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
		return fmt.Errorf("service %q was retired at %s, so there is nothing to upgrade", instance.Name, *instance.ReleasedAt)
	}
	request := client.ServiceUpgradeRequest{ExpectedGeneration: instance.Generation}
	if target, _ := command.Flags().GetString("to"); target != "" {
		targetVersionID, targetError := resolveServiceUpgradeTarget(ctx, *instance, target)
		if targetError != nil {
			return targetError
		}
		request.TargetVersionID = &targetVersionID
	}
	upgrade, prepareError := apiClient.PrepareServiceUpgrade(ctx, instance.ID, request)
	if prepareError != nil {
		return fmt.Errorf("%w - nothing changed", prepareError)
	}

	human := serviceHumanWriter(command)
	printServiceUpgradePlan(human, newServiceNames(command), *upgrade)
	if reviewOnly, _ := command.Flags().GetBool("review-only"); reviewOnly {
		if _, renderError := renderStructured(command, upgrade); renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(human, "\nNothing changed. Run the command again without --review-only to upgrade the service; "+
			"each run prepares a new review (this one is open until %s).\n", upgrade.ExpiresAt)
		return nil
	}
	if upgrade.Digest == "" {
		// The confirmation names the reviewed plan by its digest; a review
		// without one cannot be confirmed, and nothing has been sent.
		return fmt.Errorf("the platform's review of upgrade %s carries no digest, so it cannot be confirmed; nothing changed", upgrade.ID)
	}
	if confirmError := confirmServiceUpgrade(command, *upgrade); confirmError != nil {
		return confirmError
	}
	confirmed, confirmError := apiClient.ConfirmServiceUpgrade(ctx, instance.ID, upgrade.ID, upgrade.Digest)
	if confirmError != nil {
		return serviceUpgradeConfirmError(confirmError, instance.Name)
	}
	if confirmed.ConfirmedAt == nil {
		// A 200 that does not record the confirmation is not read as one.
		return fmt.Errorf("the platform answered the confirmation of upgrade %s without recording it as confirmed (state %s); "+
			"check with 'ankra services get %s' before upgrading it again", confirmed.ID, confirmed.State, instance.Name)
	}
	if rendered, renderError := renderStructured(command, confirmed); rendered || renderError != nil {
		return renderError
	}
	printServiceUpgradeReceipt(command.OutOrStdout(), *confirmed)
	return nil
}

// serviceUpgradeConfirmError says what a failed confirmation means for the
// service. A refusal changed nothing. No answer, or a server error, may come
// after the stack was written, so it is never reported as "nothing changed".
func serviceUpgradeConfirmError(confirmError error, serviceName string) error {
	var unexpected *client.UnexpectedResponseError
	switch {
	case errors.As(confirmError, &unexpected) && unexpected.StatusCode == http.StatusConflict:
		return fmt.Errorf("%w - nothing changed: the platform refused the confirmation for the reason above; when the service "+
			"changed since the upgrade was reviewed or the review expired, run the command again to review it again", confirmError)
	case errors.As(confirmError, &unexpected) && unexpected.StatusCode < http.StatusInternalServerError:
		return fmt.Errorf("%w - nothing changed", confirmError)
	}
	return fmt.Errorf("%w - the upgrade may have started: run 'ankra services get %s' to see the version it runs "+
		"before upgrading it again", confirmError, serviceName)
}

// confirmServiceUpgrade asks for a yes before the upgrade is confirmed. --yes
// skips the question. Without a terminal to ask on, --yes is required: the
// refusal exits 4 like a declined prompt, and says how to go on. The question
// and its answer go to stderr, so -o json|yaml stays parseable.
func confirmServiceUpgrade(command *cobra.Command, upgrade client.ServiceUpgrade) error {
	if yes, _ := command.Flags().GetBool("yes"); yes {
		return nil
	}
	plan := upgrade.Plan
	errOut := command.ErrOrStderr()
	if !promptIsInteractive(command.InOrStdin()) {
		return withExitCode(exitCancelled, fmt.Errorf("nothing changed: upgrading service %q needs a yes, and there is no terminal "+
			"to ask on; read the review and run the command again with --yes to upgrade it (--review-only shows the review without asking)",
			plan.Name))
	}
	action := "Upgrade"
	if plan.Rollback {
		action = "Roll back"
	}
	prompt := fmt.Sprintf("\n%s service %q from %s to %s as reviewed above?", action, plan.Name, plan.From.PackageVersion, plan.To.PackageVersion)
	switch plan.Disruption.Restart {
	case client.ServiceUpgradeRestartRolling:
	case client.ServiceUpgradeRestartSingleInstance:
		prompt += " It is unavailable while it restarts."
	default:
		prompt += " Ankra cannot say whether it stays available meanwhile."
	}
	if promptError := confirmPrompt(command.InOrStdin(), errOut, prompt+" [y/N]: ", false); promptError != nil {
		if errors.Is(promptError, errCancelled) {
			_, _ = fmt.Fprintln(errOut, "Nothing changed: the service stays on its version.")
			return promptError
		}
		return fmt.Errorf("reading the confirmation: %w", promptError)
	}
	return nil
}

// serviceUpgradeMove is a value an upgrade moves: from and to, or the one
// value with a note when both sides are the same.
func serviceUpgradeMove(from string, to string) string {
	switch {
	case from == to && from == "":
		return ""
	case from == to:
		return from + " (does not change)"
	}
	return fmt.Sprintf("%s -> %s", serviceUpgradeKnown(from), serviceUpgradeKnown(to))
}

// serviceUpgradeKnown is a value, or that the platform sent none.
func serviceUpgradeKnown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}

// serviceUpgradeBackupPolicy is the backup policy the upgrade keeps. A policy
// that could not be read is said to be unreadable, never absent.
func serviceUpgradeBackupPolicy(backups client.ServiceUpgradeBackups) string {
	switch {
	case backups.Policy == "absent":
		return "none: the service's stack declares no backup policy"
	case backups.Policy != "declared":
		return "unknown: the stack's backup policy could not be read"
	case !backups.Enabled:
		return "turned off in the stack's backup policy"
	}
	return fmt.Sprintf("into vault %s, schedule %s", serviceUpgradeKnown(backups.Vault), serviceUpgradeKnown(backups.Schedule))
}

// serviceUpgradeProtection is whether the service is backed up from the
// upgrade on, and where; for an unprotected one, why it has no vault. Empty
// when the review carries no outcome: the platform sends one only when the
// upgrade gives the service backups it did not have, and any other upgrade
// keeps the policy the Backups line shows.
func serviceUpgradeProtection(protection *client.ServiceUpgradeProtection) string {
	if protection == nil {
		return ""
	}
	switch protection.Outcome {
	case "protected":
		return "backed up into vault " + serviceUpgradeKnown(protection.Vault)
	case "off_playground":
		return "NOT backed up: the service runs on a playground"
	case "backups_not_enabled":
		return "NOT backed up: backups are not enabled for the organisation"
	case "unprotected":
		switch protection.Reason {
		case "no_vault":
			return "NOT backed up: the organisation has no verified backup vault"
		case "many_vaults":
			return "NOT backed up: the organisation has more than one verified backup vault, and none is chosen for the service"
		}
		return strings.TrimSuffix("NOT backed up: "+protection.Reason, ": ")
	}
	return strings.TrimSpace(serviceUpgradeKnown(protection.Outcome) + " " + protection.Reason)
}

// serviceUpgradeRestorePoint is what the platform last saw of the service's
// backups. A review without an observation says so: no answer is not "no
// restore point".
func serviceUpgradeRestorePoint(observation *client.ServiceUpgradeBackupObservation) string {
	if observation == nil {
		return "unknown: the platform sent no observation of the service's backups"
	}
	restorePoint := observation.State
	if observation.LastCompleteRestorePointAt != nil {
		restorePoint += ", newest complete one " + *observation.LastCompleteRestorePointAt
	} else if observation.State != "unknown" {
		restorePoint += ", no complete one yet"
	}
	if observation.Stale {
		restorePoint += ", older than its schedule allows"
	}
	if observation.NotCapturing {
		restorePoint += ", not being taken now"
	}
	if observation.Reason != "" {
		restorePoint += ": " + observation.Reason
	}
	return restorePoint
}

// printServiceUpgradePlan shows an upgrade review: both versions, the
// restart, what the versions in between changed, the connected applications,
// the backups, and every effect in the platform's words.
func printServiceUpgradePlan(out io.Writer, names *serviceNames, upgrade client.ServiceUpgrade) {
	plan := upgrade.Plan
	title := "Upgrade"
	if plan.Rollback {
		title = "Rollback"
	}
	_, _ = fmt.Fprintf(out, "%s review %s of service %q (generation %d)\n", title, upgrade.ID, plan.Name, plan.Generation)
	serviceReconfigurationLine(out, "Cluster", names.clusterWithID(plan.ClusterID))
	state := upgrade.State
	if state == client.ServiceUpgradePending || state == client.ServiceUpgradeExpired {
		state += " (window ends " + upgrade.ExpiresAt + ")"
	}
	serviceReconfigurationLine(out, "State", state)
	serviceReconfigurationLine(out, "Stack", plan.StackName)
	serviceReconfigurationLine(out, "Package", serviceUpgradeMove(plan.From.PackageVersion, plan.To.PackageVersion))
	serviceReconfigurationLine(out, "Engine", serviceUpgradeMove(plan.From.EngineVersion, plan.To.EngineVersion))
	serviceReconfigurationLine(out, "Image", serviceUpgradeMove(plan.From.Image, plan.To.Image))
	serviceReconfigurationLine(out, "Chart", serviceUpgradeMove(plan.From.ChartVersion, plan.To.ChartVersion))
	serviceReconfigurationLine(out, "Restart", plan.Disruption.Summary)
	if len(plan.Changelog) > 0 {
		heading := "Changes"
		if plan.Rollback {
			heading = "Undoes"
		}
		_, _ = fmt.Fprintf(out, "  %s:\n", heading)
		for _, entry := range plan.Changelog {
			_, _ = fmt.Fprintf(out, "    - profile v%d: %s\n", entry.ProfileVersion,
				valueOr(entry.Changelog, "published without saying what it changed"))
		}
	}
	if len(plan.Consumers) == 0 {
		serviceReconfigurationLine(out, "Applications", "none connected")
	} else {
		_, _ = fmt.Fprintln(out, "  Applications, each keeping its address and credentials:")
		for _, consumer := range plan.Consumers {
			_, _ = fmt.Fprintf(out, "    - %s, cluster %s, namespace %s\n", names.consumerApplication(consumer.ApplicationID, nil),
				names.cluster(consumer.ClusterID), consumer.Namespace)
		}
	}
	serviceReconfigurationLine(out, "Backups", serviceUpgradeBackupPolicy(plan.Backups))
	serviceReconfigurationLine(out, "After upgrade", serviceUpgradeProtection(plan.Protection))
	serviceReconfigurationLine(out, "Restore points", serviceUpgradeRestorePoint(upgrade.BackupObservation))
	if len(plan.Effects) > 0 {
		_, _ = fmt.Fprintln(out, "  Effects:")
		for _, effect := range plan.Effects {
			_, _ = fmt.Fprintf(out, "    - %s\n", effect)
		}
	}
	serviceReconfigurationLine(out, "Digest", upgrade.Digest)
}

// printServiceUpgradeReceipt shows a confirmed upgrade, what the rollout
// reported and how to follow the operation that applies it.
func printServiceUpgradeReceipt(out io.Writer, upgrade client.ServiceUpgrade) {
	plan := upgrade.Plan
	action := "upgrade"
	if plan.Rollback {
		action = "rollback"
	}
	_, _ = fmt.Fprintf(out, "\nThe %s of service %q from %s to %s is confirmed (upgrade %s, confirmed %s).\n", action, plan.Name,
		plan.From.PackageVersion, plan.To.PackageVersion, upgrade.ID, valueOr(upgrade.ConfirmedAt, "-"))
	for _, warning := range upgrade.Warnings {
		serviceReconfigurationLine(out, "Warning", warning)
	}
	if upgrade.OperationID != nil {
		serviceReconfigurationLine(out, "Operation", *upgrade.OperationID)
		_, _ = fmt.Fprintf(out, "The deploy that applies it is running; follow it with 'ankra cluster operations list %s --watch'.\n",
			*upgrade.OperationID)
		return
	}
	_, _ = fmt.Fprintln(out, "The service's stack holds the new version; the platform deploys it once the cluster can take an "+
		"operation ('ankra cluster operations list' shows it then).")
}
