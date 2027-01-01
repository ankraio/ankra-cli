package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// Setting a service up: prepare a review (the platform resolves and stores a
// plan with a digest, and changes nothing), show the plan, and confirm it by
// that digest only after a yes at the prompt or --yes.

// serviceNamePattern is the platform's rule for service names, regions and
// data boundaries: lower-case words joined by single hyphens.
var serviceNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// serviceReviewPlanView is the part of a setup plan the CLI shows. The plan
// itself is kept and rendered exactly as the platform sent it under -o.
type serviceReviewPlanView struct {
	Name             string            `json:"name"`
	Mode             string            `json:"mode"`
	Region           string            `json:"region"`
	DataBoundary     string            `json:"data_boundary"`
	ServiceClusterID string            `json:"service_cluster_id"`
	ClusterID        string            `json:"cluster_id"`
	PackageDigest    string            `json:"package_digest"`
	ExpiresAt        string            `json:"expires_at"`
	Parameters       map[string]int64  `json:"parameters"`
	SecretReferences map[string]string `json:"secret_references"`
	Consumers        []struct {
		ID            string `json:"id"`
		ApplicationID string `json:"application_id"`
		// ApplicationName is the application's name when the plan carries
		// one; the listing names it otherwise.
		ApplicationName *string `json:"application_name"`
		ClusterID       string  `json:"cluster_id"`
		Namespace       string  `json:"namespace"`
		BindingKind     string  `json:"binding_kind"`
		Region          string  `json:"region"`
		DataBoundary    string  `json:"data_boundary"`
	} `json:"consumers"`
	// Source is the service this one is created from. A plan for a service
	// that starts empty carries none, and so does every plan of a platform
	// from before services could be created from an archive.
	Source *client.ServiceReviewSource `json:"source"`
	// BackupVault is the backup vault the plan names: the one --backup-vault
	// asked for, or the platform's own choice for a service created from
	// another one. A plan that names none carries none.
	BackupVault *client.ServiceReviewBackupVault `json:"backup_vault"`
	// Backups is what the plan says the install does about the service's
	// backups: backed up into a vault, or not backed up and why. A plan
	// that says nothing carries none, and so does every plan of a platform
	// from before a plan said it.
	Backups *client.ServiceReviewBackups `json:"backups"`
	// PublicHostnames is what the setup publishes on the internet. A plan
	// that publishes nothing carries none.
	PublicHostnames *client.ServiceReviewPublicHostnames `json:"public_hostnames"`
}

func parseServiceReviewPlan(plan map[string]any) (serviceReviewPlanView, error) {
	var view serviceReviewPlanView
	encoded, marshalError := json.Marshal(plan)
	if marshalError != nil {
		return view, marshalError
	}
	return view, json.Unmarshal(encoded, &view)
}

func formatServiceParameters(parameters map[string]int64) string {
	if len(parameters) == 0 {
		return "none"
	}
	names := make([]string, 0, len(parameters))
	for name := range parameters {
		names = append(names, name)
	}
	sort.Strings(names)
	pairs := make([]string, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, fmt.Sprintf("%s=%d", name, parameters[name]))
	}
	return strings.Join(pairs, ", ")
}

func serviceSortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// printServiceReviewPlan shows a prepared setup review: what confirming it
// would set up, where, for whom, and the digest a confirmation carries.
func printServiceReviewPlan(out io.Writer, names *serviceNames, packageLabel string, review client.ServiceReview) {
	plan, parseError := parseServiceReviewPlan(review.Plan)
	_, _ = fmt.Fprintf(out, "Setup review %s\n", review.ID)
	if parseError != nil {
		_, _ = fmt.Fprintf(out, "  (the plan could not be read for display: %v; -o json shows it as sent)\n", parseError)
	} else {
		_, _ = fmt.Fprintf(out, "  Service:        %s\n", plan.Name)
		_, _ = fmt.Fprintf(out, "  Package:        %s\n", packageLabel)
		_, _ = fmt.Fprintf(out, "  Mode:           %s\n", plan.Mode)
		serviceCluster := plan.ServiceClusterID
		if serviceCluster == "" || serviceCluster == "00000000-0000-0000-0000-000000000000" {
			serviceCluster = plan.ClusterID
		}
		_, _ = fmt.Fprintf(out, "  Cluster:        %s\n", names.clusterWithID(serviceCluster))
		_, _ = fmt.Fprintf(out, "  Location:       region %s, data boundary %s\n", plan.Region, plan.DataBoundary)
		_, _ = fmt.Fprintf(out, "  Parameters:     %s\n", formatServiceParameters(plan.Parameters))
		if len(plan.SecretReferences) == 0 {
			_, _ = fmt.Fprintln(out, "  Secret inputs:  none")
		} else {
			_, _ = fmt.Fprintf(out, "  Secret inputs:  %s (credential references; no values)\n",
				strings.Join(serviceSortedKeys(plan.SecretReferences), ", "))
		}
		printServiceReviewPublicHostnames(out, plan.PublicHostnames)
		printServiceReviewSource(out, plan.Source)
		printServiceReviewBackups(out, plan.Backups, plan.BackupVault)
		if len(plan.Consumers) == 0 {
			_, _ = fmt.Fprintln(out, "  Consumers:      none ('ankra services connect' adds an application once the service runs)")
		} else {
			_, _ = fmt.Fprintln(out, "  Consumers:")
		}
		for _, consumer := range plan.Consumers {
			binding := consumer.BindingKind
			if binding == "" {
				binding = "binding"
			}
			_, _ = fmt.Fprintf(out, "    %s  application %s, cluster %s, namespace %s (%s)\n", consumer.ID,
				names.consumerApplication(consumer.ApplicationID, consumer.ApplicationName), names.cluster(consumer.ClusterID), consumer.Namespace, binding)
		}
		if plan.ExpiresAt != "" {
			_, _ = fmt.Fprintf(out, "  Expires:        %s\n", plan.ExpiresAt)
		}
	}
	if review.Capacity != nil {
		_, _ = fmt.Fprintf(out, "  Capacity:       %s\n", formatServiceCapacity(*review.Capacity))
	}
	_, _ = fmt.Fprintf(out, "  Digest:         %s\n", review.Digest)
}

// formatServiceCapacity renders the capacity verdict as its state and the
// platform's reason. An unknown verdict is the one to read before
// confirming: the install may still hit the cluster's quota.
func formatServiceCapacity(capacity client.ServiceCapacity) string {
	state := capacity.State
	if state == "" {
		state = "not reported"
	}
	if capacity.State == "unknown" {
		state += " (the install may still hit the cluster's quota)"
	}
	if capacity.Reason == "" {
		return state
	}
	return state + " - " + capacity.Reason
}

// printServiceReviewSummary shows a stored review as the history read
// projects it: the selection and destinations, never secret references.
func printServiceReviewSummary(out io.Writer, names *serviceNames, review client.ServiceReviewSummary) {
	_, _ = fmt.Fprintf(out, "Setup review %s of service %q\n", review.ID, review.Name)
	state := review.State
	if review.State == "pending" || review.State == "expired" {
		state += " (window ends " + review.ExpiresAt + ")"
	}
	_, _ = fmt.Fprintf(out, "  State:          %s\n", state)
	_, _ = fmt.Fprintf(out, "  Package:        %s\n", names.packageVersion(review.PackageVersionID))
	_, _ = fmt.Fprintf(out, "  Mode:           %s\n", review.Mode)
	_, _ = fmt.Fprintf(out, "  Cluster:        %s\n", names.clusterWithID(review.ClusterID))
	_, _ = fmt.Fprintf(out, "  Location:       region %s, data boundary %s\n", review.Region, review.DataBoundary)
	_, _ = fmt.Fprintf(out, "  Parameters:     %s\n", formatServiceParameters(review.Parameters))
	if len(review.SecretInputs) == 0 {
		_, _ = fmt.Fprintln(out, "  Secret inputs:  none")
	} else {
		_, _ = fmt.Fprintf(out, "  Secret inputs:  %s\n", strings.Join(review.SecretInputs, ", "))
	}
	printServiceReviewPublicHostnames(out, review.PublicHostnames)
	printServiceReviewSource(out, review.Source)
	printServiceReviewBackups(out, review.Backups, review.BackupVault)
	if len(review.Destinations) == 0 {
		_, _ = fmt.Fprintln(out, "  Destinations:   none ('ankra services connect' adds an application once the service runs)")
	} else {
		_, _ = fmt.Fprintln(out, "  Destinations:")
	}
	for _, destination := range review.Destinations {
		_, _ = fmt.Fprintf(out, "    application %s, cluster %s, namespace %s\n",
			names.application(destination.ApplicationID), names.cluster(destination.ClusterID), destination.Namespace)
	}
	_, _ = fmt.Fprintf(out, "  Created:        %s\n", review.CreatedAt)
	_, _ = fmt.Fprintf(out, "  Digest:         %s\n", review.Digest)
	if review.ExecutionID != nil {
		_, _ = fmt.Fprintf(out, "  Execution:      %s (confirmed %s)\n", *review.ExecutionID, valueOr(review.ConfirmedAt, "-"))
	}
}

// parseServiceAssignments reads repeated name=value flags.
func parseServiceAssignments(flagName string, entries []string) (map[string]string, error) {
	assignments := map[string]string{}
	for _, entry := range entries {
		name, value, found := strings.Cut(entry, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !found || name == "" || value == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s %q: expected name=value", flagName, entry))
		}
		if _, duplicate := assignments[name]; duplicate {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s names %q twice", flagName, name))
		}
		assignments[name] = value
	}
	return assignments, nil
}

// checkServiceSetupAgainstContract refuses, before any review is stored, a
// mode the package does not offer and parameters it does not declare or
// that fall outside its bounds. The platform refuses the same; saying so
// here names the bounds instead of answering a bare 422.
func checkServiceSetupAgainstContract(detail client.ServicePackageDetail, mode string, parameters map[string]int64,
	secretReferences map[string]string) error {
	if _, offered := detail.Contract.Profiles[mode]; !offered {
		return withExitCode(exitUsage, fmt.Errorf("package %s %s does not run in %s mode (it offers: %s)",
			detail.Name, detail.Version, mode, strings.Join(servicePackageModes(detail.Contract), ", ")))
	}
	declared := map[string]client.ServicePackageParameter{}
	for _, parameter := range detail.Contract.Parameters {
		declared[parameter.Name] = parameter
	}
	for _, name := range serviceSortedKeys(parameters) {
		parameter, known := declared[name]
		if !known {
			return withExitCode(exitUsage, fmt.Errorf("package %s %s has no parameter %q ('ankra services packages get %s' lists them)",
				detail.Name, detail.Version, name, detail.ID))
		}
		if value := parameters[name]; value < parameter.Minimum || value > parameter.Maximum {
			return withExitCode(exitUsage, fmt.Errorf("--param %s=%d is outside %d-%d %s",
				name, value, parameter.Minimum, parameter.Maximum, parameter.Unit))
		}
	}
	secrets := map[string]client.ServicePackageSecret{}
	for _, secret := range detail.Contract.Secrets {
		secrets[secret.Name] = secret
	}
	for _, name := range serviceSortedKeys(secretReferences) {
		secret, declared := secrets[name]
		if !declared {
			return withExitCode(exitUsage, fmt.Errorf("package %s %s has no secret input %q ('ankra services packages get %s' lists them)",
				detail.Name, detail.Version, name, detail.ID))
		}
		if !slices.Contains(secret.Modes, mode) {
			return withExitCode(exitUsage, fmt.Errorf("secret input %q of package %s %s is not used in %s mode (only: %s)",
				name, detail.Name, detail.Version, mode, strings.Join(secret.Modes, ", ")))
		}
	}
	// Every secret input the mode uses is required: the platform resolves a
	// grant for each and refuses the plan without one.
	for _, secret := range detail.Contract.Secrets {
		if _, supplied := secretReferences[secret.Name]; !supplied && slices.Contains(secret.Modes, mode) {
			return withExitCode(exitUsage, fmt.Errorf("package %s %s needs the secret input %q in %s mode: "+
				"pass --secret-reference %s=<credential grant id>", detail.Name, detail.Version, secret.Name, mode, secret.Name))
		}
	}
	return nil
}

// serviceSourceNewestPoint is how a restore without a moment is said: the
// source's backups are replayed as far as they reach.
const serviceSourceNewestPoint = "the newest point its backups reach"

// printServiceReviewSource says which service a reviewed setup is created
// from and as of when, then the sentence the platform asks the person to
// approve. It prints nothing for a setup that starts empty.
func printServiceReviewSource(out io.Writer, source *client.ServiceReviewSource) {
	if source == nil {
		return
	}
	asOf := serviceSourceNewestPoint
	if source.Moment != nil && *source.Moment != "" {
		asOf = *source.Moment
	}
	_, _ = fmt.Fprintf(out, "  Created from:   service %s (%s), as of %s\n", source.InstanceName, source.InstanceID, asOf)
	if source.Statement != "" {
		_, _ = fmt.Fprintf(out, "                  %s\n", source.Statement)
	}
}

// printServiceReviewPublicHostnames says where a reviewed setup opens the
// service on the internet, one address per row, then the sentence the platform
// asks the person to approve. It prints nothing for a plan that publishes
// nothing.
func printServiceReviewPublicHostnames(out io.Writer, published *client.ServiceReviewPublicHostnames) {
	if published == nil {
		return
	}
	for _, hostname := range published.Hostnames {
		_, _ = fmt.Fprintf(out, "  On internet:    https://%s\n", hostname)
	}
	if published.Statement != "" {
		_, _ = fmt.Fprintf(out, "                  %s\n", published.Statement)
	}
}

// printServiceReviewBackupVault names the backup vault a reviewed setup is
// backed up into, then the sentence the platform asks the person to approve.
// It prints nothing for a plan that names no vault.
func printServiceReviewBackupVault(out io.Writer, vault *client.ServiceReviewBackupVault) {
	if vault == nil || vault.Name == "" {
		return
	}
	_, _ = fmt.Fprintf(out, "  Backup vault:   %s\n", vault.Name)
	if vault.Statement != "" {
		_, _ = fmt.Fprintf(out, "                  %s\n", vault.Statement)
	}
}

// printServiceReviewBackups says what a reviewed setup does about the
// service's backups, on the row a named backup vault has always had. A plan
// that says the service is backed up shows the vault and the platform's
// sentence, whether the request named the vault or the platform took the
// organisation's one. A plan that says it is not backed up shows that on the
// same row, then the platform's sentence: why, and what changes it. Before a
// plan said this, an organisation with one vault and one with several read
// the same review, and only the first was backed up.
//
// A plan that says nothing (a package that keeps no backups, backups not
// enabled, an older platform) prints what its backup vault block names, which
// is nothing when it names none: the CLI never fills in an answer the
// platform did not give. A state this CLI does not know is shown as the
// platform sent it.
func printServiceReviewBackups(out io.Writer, backups *client.ServiceReviewBackups, vault *client.ServiceReviewBackupVault) {
	if backups == nil || (vault != nil && vault.Name != "" && backups.State == client.ServiceBackupsOn) {
		printServiceReviewBackupVault(out, vault)
		return
	}
	switch {
	case backups.State == client.ServiceBackupsOn && backups.Vault != "":
		printServiceReviewBackupVault(out, &client.ServiceReviewBackupVault{Name: backups.Vault, Statement: backups.Statement})
		return
	case backups.State == client.ServiceBackupsOff:
		_, _ = fmt.Fprintln(out, "  Backup vault:   none, this service is not backed up")
	default:
		_, _ = fmt.Fprintf(out, "  Backups:        %s\n", backups.State)
	}
	if backups.Statement != "" {
		_, _ = fmt.Fprintf(out, "                  %s\n", backups.Statement)
	}
}

// checkServiceReviewBackupVault refuses a review that would not back the
// service up into the vault --backup-vault named. A platform from before a
// setup could name its vault ignores the request field and plans without it;
// confirming that plan would set up a service that is backed up somewhere
// the person did not ask for, or nowhere. A plan that cannot be read is
// refused too: it is not known to name the vault.
func checkServiceReviewBackupVault(review client.ServiceReview, asked string) error {
	nothing := fmt.Sprintf("nothing was set up, and review %s expires by itself in ten minutes", review.ID)
	plan, parseError := parseServiceReviewPlan(review.Plan)
	if parseError != nil {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan could not be read (%v), so it is not known to back the service up "+
			"into the backup vault %s - %s", parseError, asked, nothing))
	}
	if plan.BackupVault == nil || plan.BackupVault.Name == "" {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan does not name the backup vault %s: this platform cannot name a "+
			"setup's backup vault yet, and confirming the plan would not back the service up into it - %s", asked, nothing))
	}
	if plan.BackupVault.Name != asked {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan backs the service up into the backup vault %s, not into %s - %s",
			plan.BackupVault.Name, asked, nothing))
	}
	return nil
}

// parseServiceSourceMoment reads --at: nil when it was not given, the moment
// in UTC otherwise. A moment without --from is a usage error, and so is a
// value that is not RFC 3339 with its zone, because a time without a zone
// would restore to a moment the person did not mean.
func parseServiceSourceMoment(value string, hasSource bool) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if !hasSource {
		return nil, withExitCode(exitUsage, errors.New("--at needs --from: it is the moment another service's backups are restored to"))
	}
	moment, parseError := time.Parse(time.RFC3339, value)
	if parseError != nil {
		return nil, withExitCode(exitUsage, fmt.Errorf("--at %q: expected a time in RFC 3339 with its zone, for example 2026-11-18T09:30:00Z", value))
	}
	moment = moment.UTC()
	return &moment, nil
}

// checkServiceReviewSource refuses a review that would not create the
// service from the source and moment --from and --at named. A platform from
// before services could be created from an archive ignores those request
// fields and answers a plan for an empty service; confirming that plan would
// set up a service without the data the person asked for. A plan that cannot
// be read is refused too: it is not known to name the source.
func checkServiceReviewSource(review client.ServiceReview, source client.ServiceInstance, moment *time.Time) error {
	nothing := fmt.Sprintf("nothing was set up, and review %s expires by itself in ten minutes", review.ID)
	plan, parseError := parseServiceReviewPlan(review.Plan)
	if parseError != nil {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan could not be read (%v), so it is not known to create the service "+
			"from %s - %s", parseError, source.Name, nothing))
	}
	if plan.Source == nil {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan does not create the service from %s: this platform cannot create "+
			"a service from another service's backups yet, and confirming the plan would set up an empty service - %s", source.Name, nothing))
	}
	if plan.Source.InstanceID != source.ID {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan creates the service from %s, not from %s (%s) - %s",
			plan.Source.InstanceID, source.Name, source.ID, nothing))
	}
	planned := serviceSourceNewestPoint
	var plannedMoment *time.Time
	if plan.Source.Moment != nil && *plan.Source.Moment != "" {
		planned = *plan.Source.Moment
		parsed, momentError := time.Parse(time.RFC3339, *plan.Source.Moment)
		if momentError != nil {
			return withExitCode(exitBlocked, fmt.Errorf("the platform's plan restores %s as of %q, which does not read as a time - %s",
				source.Name, planned, nothing))
		}
		plannedMoment = &parsed
	}
	asked := serviceSourceNewestPoint
	if moment != nil {
		asked = moment.Format(time.RFC3339Nano)
	}
	if (moment == nil) != (plannedMoment == nil) || (moment != nil && !moment.Equal(*plannedMoment)) {
		return withExitCode(exitBlocked, fmt.Errorf("the platform's plan restores %s as of %s, not as of %s - %s",
			source.Name, planned, asked, nothing))
	}
	return nil
}

func newServicesSetupCommand() *cobra.Command {
	setupCommand := &cobra.Command{
		Use:     "setup <name>",
		Aliases: []string{"create"},
		Short:   "Set up a managed service: review the plan, then confirm it",
		Long: `Set up a managed service on a cluster, in two steps.

First a review is prepared: the platform resolves the package, the cluster's
placement policy and every consumer, and stores the plan with a digest for ten
minutes. Preparing changes nothing. The plan is shown, and the service is set
up only when you confirm it: at the prompt, or with --yes. The confirmation
carries the digest of the plan you saw, so a plan that changed in between is
refused rather than deployed.

--review-only stops after the review and prints the command that confirms it
('ankra services reviews confirm <id> --digest <digest>'), for a person or a
pipeline that approves separately.

The name becomes the service's namespace on the cluster: lower-case letters,
digits and single hyphens, starting with a letter. Ankra's engines also need
it to be at most 36 characters and not a system namespace (default, kube-*,
ankra*, cert-manager, ...); the platform refuses any other name when the
review is prepared, before anything is stored.

In customer mode (the default), leave out --consumer to start without an
application. Use 'ankra services connect' to add one later. Existing mode
needs at least one --consumer from 'ankra services consumers bind'.
The region and data boundary default to the cluster's placement policy. Parameters
(--param) default to the package's defaults; 'ankra services packages get
<package>' lists them with their bounds.

--package with a name alone sets up the package's newest version; a name two
publishers share is refused, so pass name@version or the id. A version
of an Ankra package older than the oldest one a new service can use is
refused, and the refusal names that oldest version. So is a cluster whose Ankra
agent is older than 2.1.1347 or has not reported its version: upgrade it with
'ankra cluster agent upgrade'. A service that already runs is not changed.

--from creates a PostgreSQL or OneUptime service from the backups of another
service of the same package in the organisation, named by its name or id. The
new service starts with the other's data as of --at (a time in RFC 3339, for
example 2026-11-18T09:30:00Z), or as of the newest point its backups reach
when --at is left out. Only the database of a OneUptime service is backed up,
so the new one starts without the other's logs, metrics and traces, and while
both run, both check the same monitors and both send notifications. It also
gets a copy of the other's encryption key, so creating one takes the
permission kubernetes.secrets_reveal on the other's cluster, and a service
whose key Ankra does not keep is refused. The moment must be inside the
window Ankra can confirm from the other service's backups: the platform
refuses any other moment, and a window it could not read. The other service is not changed and may be retired or on
a cluster that no longer exists, as long as its backups are still kept. A
name that an active and a retired service share, or two of either, is refused
with the id of each: pass the id of the one you mean. The review names the
source and the moment before anything is set up. The new
service starts with no applications: connect them with 'ankra services
connect' once it runs. --consumer is refused with --from.

--backup-vault names the backup vault the service is backed up into ('ankra
backup vaults list'). An organisation with more than one verified vault needs
it, because the platform does not choose between them. A service created with
--from is always backed up into the vault that holds the other service's
backups, so there --backup-vault is accepted only when it names that vault.
The review names the vault before anything is set up.

A service with a web application of its own, such as OneUptime, is published on
the internet under the cluster's public domain. The review names the address
before anything is set up.

Confirming starts the deployment; it is not proof that the service is ready.
Follow it with 'ankra services get <name>'.`,
		Example: `  ankra services setup orders-db --package postgresql --cluster prod
  ankra services setup orders-db --package postgresql --cluster prod --consumer 0b7c4d19-5f6a-4b8c-9d0e-1f2a3b4c5d6f
  ankra services setup orders-db --package postgresql@1.11.0 --consumer <id> --param storage_gib=20 --param instances=3
  ankra services setup orders-db --package postgresql --consumer <id> --review-only
  ankra services setup orders-db --package postgresql --consumer <id> --yes -o json
  ankra services setup orders-db-copy --package postgresql --cluster prod --from orders-db --at 2026-11-18T09:30:00Z
  ankra services setup uptime-restored --package oneuptime --cluster prod --from uptime
  ankra services setup orders-db --package postgresql --consumer <id> --backup-vault production-backups`,
		Args: cobra.ExactArgs(1),
		RunE: runServicesSetup,
	}
	setupCommand.Flags().String("package", "", "The package to set up: name, name@version or id ('ankra services packages list')")
	setupCommand.Flags().String("cluster", "", "The cluster to run the service on (name or id; default: the selected cluster)")
	setupCommand.Flags().StringSlice("consumer", nil, "Consumer binding id the service is for (repeatable; 'ankra services consumers bind')")
	setupCommand.Flags().String("mode", "customer", "Operating mode: customer (runs on your cluster) or existing")
	setupCommand.Flags().String("region", "", "Physical region (default: the cluster's placement policy)")
	setupCommand.Flags().String("data-boundary", "", "Data boundary (default: the cluster's placement policy)")
	setupCommand.Flags().StringArray("param", nil, "Package parameter as name=value (repeatable)")
	setupCommand.Flags().StringArray("secret-reference", nil, "Secret input as name=<credential grant id> (repeatable); values are never accepted")
	setupCommand.Flags().String("from", "", "Create the service from the backups of this PostgreSQL or OneUptime service (name or id)")
	setupCommand.Flags().String("at", "", "With --from: the moment to restore to, in RFC 3339 (default: the newest point the other service's backups reach)")
	setupCommand.Flags().String("backup-vault", "", "Backup vault the service is backed up into (name; 'ankra backup vaults list'); needed when the organisation has more than one verified vault")
	setupCommand.Flags().Bool("review-only", false, "Prepare and show the review, but do not confirm it")
	setupCommand.Flags().BoolP("yes", "y", false, "Confirm the reviewed plan without asking")
	_ = setupCommand.MarkFlagRequired("package")
	registerStructuredOutputFlags(setupCommand)
	return setupCommand
}

func runServicesSetup(command *cobra.Command, arguments []string) error {
	if _, formatError := structuredFormatFromFlags(command); formatError != nil {
		return formatError
	}
	ctx := command.Context()
	serviceName := strings.TrimSpace(arguments[0])
	if len(serviceName) > 63 || !serviceNamePattern.MatchString(serviceName) {
		return withExitCode(exitUsage, fmt.Errorf("service name %q: use at most 63 lower-case letters, digits and single hyphens, "+
			"starting with a letter (it becomes the service's namespace)", serviceName))
	}
	mode, _ := command.Flags().GetString("mode")
	mode = strings.TrimSpace(mode)
	if mode == "hosted" {
		return withExitCode(exitUsage, errors.New("hosted services cannot be set up yet: the platform refuses hosted plans; use --mode customer"))
	}
	if mode != "customer" && mode != "existing" {
		return withExitCode(exitUsage, fmt.Errorf("--mode %q: expected customer or existing", mode))
	}
	consumerIDs, _ := command.Flags().GetStringSlice("consumer")
	consumers := make([]string, 0, len(consumerIDs))
	for _, consumerID := range consumerIDs {
		consumerID = strings.TrimSpace(consumerID)
		if consumerID == "" {
			return withExitCode(exitUsage, errors.New("--consumer needs a binding id"))
		}
		consumers = append(consumers, consumerID)
	}
	if command.Flags().Changed("consumer") && len(consumers) == 0 {
		return withExitCode(exitUsage, errors.New("--consumer needs a binding id"))
	}
	sourceReference, _ := command.Flags().GetString("from")
	sourceReference = strings.TrimSpace(sourceReference)
	if command.Flags().Changed("from") && sourceReference == "" {
		return withExitCode(exitUsage, errors.New("--from needs a service name or id"))
	}
	momentText, _ := command.Flags().GetString("at")
	sourceMoment, momentError := parseServiceSourceMoment(strings.TrimSpace(momentText), sourceReference != "")
	if momentError != nil {
		return momentError
	}
	switch {
	case sourceReference != "" && len(consumers) != 0:
		return withExitCode(exitUsage, errors.New("--consumer cannot be used with --from: a service created from another service's "+
			"backups starts with no applications; connect them with 'ankra services connect' once it runs"))
	case sourceReference != "" && mode != "customer":
		return withExitCode(exitUsage, errors.New("--from needs --mode customer: only a service that runs on your cluster can be "+
			"created from another service's backups"))
	case mode == "existing" && len(consumers) == 0:
		return withExitCode(exitUsage, errors.New("at least one --consumer is required in existing mode: bind the application namespace that will use "+
			"the service with 'ankra services consumers bind' and pass the id it prints"))
	}
	parameterEntries, _ := command.Flags().GetStringArray("param")
	rawParameters, parameterError := parseServiceAssignments("param", parameterEntries)
	if parameterError != nil {
		return parameterError
	}
	parameters := make(map[string]int64, len(rawParameters))
	for name, raw := range rawParameters {
		value, parseError := strconv.ParseInt(raw, 10, 64)
		if parseError != nil {
			return withExitCode(exitUsage, fmt.Errorf("--param %s=%s: the value must be a whole number", name, raw))
		}
		parameters[name] = value
	}
	secretEntries, _ := command.Flags().GetStringArray("secret-reference")
	secretReferences, secretError := parseServiceAssignments("secret-reference", secretEntries)
	if secretError != nil {
		return secretError
	}
	for name, grantID := range secretReferences {
		if !looksLikeUUID(grantID) {
			return withExitCode(exitUsage, fmt.Errorf("--secret-reference %s: expected a credential grant id, not a value", name))
		}
	}

	packageReference, _ := command.Flags().GetString("package")
	versionID, packageError := resolveServicePackageID(ctx, command.ErrOrStderr(), packageReference)
	if packageError != nil {
		return packageError
	}
	detail, detailError := apiClient.GetServicePackage(ctx, versionID)
	if detailError != nil {
		return detailError
	}
	if contractError := checkServiceSetupAgainstContract(*detail, mode, parameters, secretReferences); contractError != nil {
		return contractError
	}
	// The source is looked up across the organisation, not on --cluster: that
	// flag names where the new service runs, and the source may run elsewhere.
	var source *client.ServiceInstance
	if sourceReference != "" {
		resolved, sourceError := resolveServiceBackupSource(ctx, sourceReference)
		if sourceError != nil {
			return fmt.Errorf("--from: %w", sourceError)
		}
		source = resolved
	}

	clusterFlag, _ := command.Flags().GetString("cluster")
	clusterID, clusterName, clusterError := resolveClusterForCmd(strings.TrimSpace(clusterFlag))
	if clusterError != nil {
		return clusterError
	}
	region, _ := command.Flags().GetString("region")
	dataBoundary, _ := command.Flags().GetString("data-boundary")
	region, dataBoundary = strings.TrimSpace(region), strings.TrimSpace(dataBoundary)
	// A placement policy is optional: a cluster that declares none takes the
	// service in the platform's default location (cluster#4371), and the
	// platform admits no other location there. A platform from before that
	// refuses the prepare with its own 409, said as is.
	policy, policyError := apiClient.GetServiceClusterPolicy(ctx, clusterID)
	switch {
	case policyError == nil:
		if region == "" {
			region = policy.Region
		}
		if dataBoundary == "" {
			dataBoundary = policy.DataBoundary
		}
	case !isServicePolicyMissing(policyError):
		return policyError
	case (region != "" && region != servicesUndeclaredLocation) ||
		(dataBoundary != "" && dataBoundary != servicesUndeclaredLocation):
		return withExitCode(exitUsage, fmt.Errorf("cluster %s declares no placement policy, so a service there uses the "+
			"platform's default location: drop --region and --data-boundary, or declare one first with "+
			"'ankra services policy set --cluster %s --region <region> --data-boundary <boundary>'", clusterName, clusterName))
	default:
		region, dataBoundary = servicesUndeclaredLocation, servicesUndeclaredLocation
	}

	reviewRequest := client.ServiceReviewRequest{
		PackageVersionID: versionID,
		Name:             serviceName,
		Mode:             mode,
		Region:           region,
		DataBoundary:     dataBoundary,
		ClusterID:        clusterID,
		ConsumerIDs:      consumers,
		Parameters:       parameters,
		SecretReferences: secretReferences,
	}
	if source != nil {
		reviewRequest.SourceInstanceID = source.ID
		if sourceMoment != nil {
			reviewRequest.SourceMoment = sourceMoment.Format(time.RFC3339Nano)
		}
	}
	backupVault, _ := command.Flags().GetString("backup-vault")
	backupVault = strings.TrimSpace(backupVault)
	reviewRequest.BackupVault = backupVault
	review, prepareError := apiClient.PrepareServiceReview(ctx, reviewRequest)
	if prepareError != nil {
		return prepareError
	}
	if source != nil {
		if sourceError := checkServiceReviewSource(*review, *source, sourceMoment); sourceError != nil {
			return sourceError
		}
	}
	if backupVault != "" {
		if vaultError := checkServiceReviewBackupVault(*review, backupVault); vaultError != nil {
			return vaultError
		}
	}

	names := newServiceNames(command)
	human := serviceHumanWriter(command)
	printServiceReviewPlan(human, names, detail.Name+" "+detail.Version, *review)
	confirmHint := fmt.Sprintf("ankra services reviews confirm %s --digest %s", review.ID, review.Digest)

	reviewOnly, _ := command.Flags().GetBool("review-only")
	if reviewOnly {
		if rendered, renderError := renderStructured(command, review); rendered || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(human, "\nNothing was set up. Confirm this plan within ten minutes with:\n  %s\n", confirmHint)
		return nil
	}

	yes, _ := command.Flags().GetBool("yes")
	if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(),
		fmt.Sprintf("\nSet up service %q on cluster %s as reviewed above? [y/N]: ", serviceName, clusterName), yes); confirmError != nil {
		if errors.Is(confirmError, errCancelled) {
			_, _ = fmt.Fprintf(command.ErrOrStderr(), "Nothing was set up. The review stays open for ten minutes; confirm it with:\n  %s\n", confirmHint)
		}
		return confirmError
	}
	confirmed, confirmError := apiClient.ConfirmServiceReview(ctx, review.ID, review.Digest)
	if confirmError != nil {
		return serviceReviewConfirmError(confirmError, serviceName)
	}
	if rendered, renderError := renderStructured(command, confirmed); rendered || renderError != nil {
		return renderError
	}
	printServiceSetupReceipt(command.OutOrStdout(), serviceName, clusterName, *confirmed, len(consumers) > 0)
	return nil
}

// serviceReviewConfirmError adds the way forward to a confirmation the
// platform refused because the review can no longer be confirmed: the
// ten-minute window ended, or something the plan was resolved from (policy,
// binding, package, name, the backup vaults) changed since. The platform
// answers the first kind as a conflict and a plan that no longer matches
// what would be installed as unprocessable. Either way a new review is
// needed.
func serviceReviewConfirmError(confirmError error, serviceName string) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(confirmError, &unexpected) &&
		(unexpected.StatusCode == http.StatusConflict || unexpected.StatusCode == http.StatusUnprocessableEntity) {
		return fmt.Errorf("%w - nothing was set up: the review expired or what it was resolved from changed since it was prepared; "+
			"run 'ankra services setup %s ...' again to review the current plan", confirmError, serviceName)
	}
	return confirmError
}

// printServiceSetupReceipt says the setup was confirmed and how to follow it.
func printServiceSetupReceipt(out io.Writer, serviceName string, clusterName string, confirmed client.ServiceReview, hasApplications bool) {
	_, _ = fmt.Fprintf(out, "\nService %q is being set up on cluster %s.\n", serviceName, clusterName)
	if confirmed.ExecutionID != nil {
		_, _ = fmt.Fprintf(out, "  Execution:  %s\n", *confirmed.ExecutionID)
	}
	if confirmed.ConfirmedAt != nil {
		_, _ = fmt.Fprintf(out, "  Confirmed:  %s\n", *confirmed.ConfirmedAt)
	}
	_, _ = fmt.Fprintf(out, "Confirming starts the deployment; it does not mean the service is ready. Follow its health and readiness with:\n"+
		"  ankra services get %s --cluster %s\n", serviceName, clusterName)
	if !hasApplications {
		_, _ = fmt.Fprintf(out, "It starts with no applications. Once it is running, bind an application's namespace with "+
			"'ankra services consumers bind' and connect it with:\n  ankra services connect %s --cluster %s --consumer <consumer-id>\n",
			serviceName, clusterName)
		return
	}
	_, _ = fmt.Fprintf(out, "Once it is running, Ankra delivers the connection to each application on cluster %s without a redeploy "+
		"while none of its running pods reads it; otherwise it is left to the application's next deploy. "+
		"'ankra services get %s --cluster %s' shows each application's pickup.\n", clusterName, serviceName, clusterName)
}

func newServicesReviewsCommand() *cobra.Command {
	reviewsCommand := &cobra.Command{
		Use:     "reviews",
		Aliases: []string{"review"},
		Short:   "List, read and confirm your setup reviews",
		Long: `List, read and confirm your own setup reviews.

'ankra services setup' prepares a review and confirms it. A review that was
prepared with --review-only, declined at the prompt, or whose answer was lost
stays pending for ten minutes: find it here and confirm it instead of preparing
another (each person may hold 20 open reviews). An expired review needs a new
setup. Reviews are personal: nobody else sees or confirms yours.`,
	}
	reviewsCommand.AddCommand(newServicesReviewsListCommand())
	reviewsCommand.AddCommand(newServicesReviewsGetCommand())
	reviewsCommand.AddCommand(newServicesReviewsConfirmCommand())
	return reviewsCommand
}

func newServicesReviewsListCommand() *cobra.Command {
	listCommand := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your setup reviews, newest first",
		Example: "  ankra services reviews list\n  ankra services reviews list --state pending",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			state, _ := command.Flags().GetString("state")
			state = strings.TrimSpace(state)
			if state != "" && state != "pending" && state != "expired" && state != "confirmed" {
				return withExitCode(exitUsage, fmt.Errorf("--state %q: expected pending, expired or confirmed", state))
			}
			reviews, listError := collectServicePages(func(after string) ([]client.ServiceReviewSummary, *string, error) {
				page, pageError := apiClient.ListServiceReviews(command.Context(), client.ServicePageOptions{Limit: servicePageLimit, After: after})
				if pageError != nil {
					return nil, nil, pageError
				}
				return page.Items, page.NextCursor, nil
			})
			if listError != nil {
				return listError
			}
			shown := make([]client.ServiceReviewSummary, 0, len(reviews))
			for _, review := range reviews {
				if state == "" || review.State == state {
					shown = append(shown, review)
				}
			}
			if rendered, renderError := renderStructured(command, shown); rendered || renderError != nil {
				return renderError
			}
			out := command.OutOrStdout()
			if len(shown) == 0 {
				_, _ = fmt.Fprintln(out, "No setup reviews.")
				return nil
			}
			names := newServiceNames(command)
			reviewTable := table.NewWriter()
			reviewTable.SetOutputMirror(out)
			reviewTable.SetStyle(table.StyleRounded)
			reviewTable.AppendHeader(table.Row{"ID", "Service", "Cluster", "Package", "State", "Created", "Expires"})
			for _, review := range shown {
				reviewTable.AppendRow(table.Row{review.ID, review.Name, names.cluster(review.ClusterID),
					names.packageVersion(review.PackageVersionID), review.State, review.CreatedAt, review.ExpiresAt})
			}
			reviewTable.Render()
			return nil
		},
	}
	listCommand.Flags().String("state", "", "Only reviews in this state: pending, expired or confirmed")
	registerStructuredOutputFlags(listCommand)
	return listCommand
}

func newServicesReviewsGetCommand() *cobra.Command {
	getCommand := &cobra.Command{
		Use:     "get <review-id>",
		Short:   "Show one of your setup reviews",
		Example: "  ankra services reviews get 0b7c4d1b-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			review, getError := apiClient.GetServiceReview(command.Context(), strings.TrimSpace(arguments[0]))
			if getError != nil {
				return getError
			}
			if rendered, renderError := renderStructured(command, review); rendered || renderError != nil {
				return renderError
			}
			printServiceReviewSummary(command.OutOrStdout(), newServiceNames(command), *review)
			return nil
		},
	}
	registerStructuredOutputFlags(getCommand)
	return getCommand
}

func newServicesReviewsConfirmCommand() *cobra.Command {
	confirmCommand := &cobra.Command{
		Use:   "confirm <review-id>",
		Short: "Confirm one of your pending setup reviews, which sets the service up",
		Long: `Confirm one of your pending setup reviews by its digest. This is the step that
sets the service up.

The review is shown and confirmed after a yes at the prompt, or with --yes.
--digest names the digest you reviewed (setup --review-only prints it); a
review whose digest differs is refused, because it is not the plan you saw.
Without --digest the digest of the review shown is the one confirmed. A
review that already expired needs a new 'ankra services setup'.`,
		Example: "  ankra services reviews confirm 0b7c4d1b-5f6a-4b8c-9d0e-1f2a3b4c5d6e --digest sha256:4e86...\n" +
			"  ankra services reviews confirm 0b7c4d1b-5f6a-4b8c-9d0e-1f2a3b4c5d6e --digest sha256:4e86... --yes",
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			ctx := command.Context()
			reviewID := strings.TrimSpace(arguments[0])
			review, getError := apiClient.GetServiceReview(ctx, reviewID)
			if getError != nil {
				return getError
			}
			names := newServiceNames(command)
			human := serviceHumanWriter(command)
			printServiceReviewSummary(human, names, *review)
			switch review.State {
			case "expired":
				return fmt.Errorf("review %s expired at %s and can no longer be confirmed: prepare a new one with 'ankra services setup %s'",
					review.ID, review.ExpiresAt, review.Name)
			case "confirmed":
				if rendered, renderError := renderStructured(command, review); rendered || renderError != nil {
					return renderError
				}
				_, _ = fmt.Fprintf(human, "\nReview %s was already confirmed; nothing more to do.\n", review.ID)
				return nil
			}
			digest, _ := command.Flags().GetString("digest")
			digest = strings.TrimSpace(digest)
			if digest != "" && digest != review.Digest {
				return fmt.Errorf("review %s has digest %s, not %s: it is not the plan you reviewed, so it was not confirmed",
					review.ID, review.Digest, digest)
			}
			yes, _ := command.Flags().GetBool("yes")
			clusterLabel := names.cluster(review.ClusterID)
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(),
				fmt.Sprintf("\nSet up service %q on cluster %s as reviewed above? [y/N]: ", review.Name, clusterLabel), yes); confirmError != nil {
				return confirmError
			}
			confirmed, confirmError := apiClient.ConfirmServiceReview(ctx, review.ID, review.Digest)
			if confirmError != nil {
				return serviceReviewConfirmError(confirmError, review.Name)
			}
			if rendered, renderError := renderStructured(command, confirmed); rendered || renderError != nil {
				return renderError
			}
			printServiceSetupReceipt(command.OutOrStdout(), review.Name, clusterLabel, *confirmed, len(review.Destinations) > 0)
			return nil
		},
	}
	confirmCommand.Flags().String("digest", "", "The digest you reviewed (sha256:...); refused if the review's differs")
	confirmCommand.Flags().BoolP("yes", "y", false, "Confirm without asking")
	registerStructuredOutputFlags(confirmCommand)
	return confirmCommand
}
