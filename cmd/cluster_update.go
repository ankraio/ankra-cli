package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// 'ankra cluster update' changes what an existing cluster is for. Until this
// command the environment label and reporting level could be set only by
// 'ankra cluster aws create --environment' or in the portal, and an
// ImportCluster file cannot carry them either: the platform applies an
// import's environment only when the call creates the cluster, because GitOps
// re-applies the same file on every sync and would otherwise revert a later
// change on a schedule (PLA-913).

// clusterEnvironmentNameLimit is the platform's limit on an environment name.
// The platform counts it in bytes (Go len), so the check here does too: a
// rune count would pass a non-ASCII name the platform then refuses.
const clusterEnvironmentNameLimit = 50

// clusterCriticalities are the reporting levels the platform accepts, loudest
// first.
var clusterCriticalities = []string{"production", "staging", "development", "disposable"}

// presetEnvironmentReportingLevels pairs each preset environment with the
// reporting level the portal's environment control writes alongside it, so a
// cluster moved to development here is graded the way the same move in the
// portal grades it. An environment that is not a preset has no pairing.
var presetEnvironmentReportingLevels = map[string]string{
	"production":  "production",
	"staging":     "staging",
	"development": "development",
	"testing":     "development",
	"local":       "disposable",
}

// clusterDescriptionLimit is the platform's limit on a cluster description,
// in characters after surrounding whitespace is trimmed.
const clusterDescriptionLimit = 1000

// clusterEnvironmentReasonLimit is the platform's limit on the reason an
// environment change carries, in characters after surrounding whitespace is
// trimmed.
const clusterEnvironmentReasonLimit = 500

// clusterEnvironmentReasonBreaks are the characters the platform refuses in a
// reason, every one a reader may break a line at: LF, VT, FF, CR, NEL and the
// Unicode line and paragraph separators.
const clusterEnvironmentReasonBreaks = "\n\v\f\r\u0085\u2028\u2029"

// clusterUpdateOutput is the structured (-o json/yaml) shape of an update.
// Environment is absent when the update did not set one, Criticality when it
// left the stored level alone, and Description when it did not set one (an
// empty string is a cleared description).
type clusterUpdateOutput struct {
	ClusterID   string  `json:"cluster_id"`
	ClusterName string  `json:"cluster_name"`
	Environment string  `json:"environment,omitempty"`
	Criticality *string `json:"criticality,omitempty"`
	Description *string `json:"description,omitempty"`
}

var clusterUpdateCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "update <cluster>",
	Short: "Change a cluster's environment, reporting level and description",
	Long: `Set the environment of an existing cluster - production, staging, development,
testing, local, or a name of your own - the reporting level its insights
are graded at, and its description. Name --environment, --description or both.

--description replaces the cluster's description, the free text shown with
it in the portal and in 'ankra cluster get': at most 1000 characters, and
--description "" clears it. It changes nothing else about the cluster.

The environment is what alert rules, dynamic cluster groups and the cluster
list filter on; 'local' also stops offline alerts for the cluster. The
reporting level decides how severe the cluster's findings are graded:
production reports everything the scan finds, and staging, development and
disposable each need a wider blast radius before an issue is treated as
critical.

A preset environment brings its usual reporting level, the same pairing the
portal writes: production, staging and development keep their own name,
testing is graded as development and local as disposable. --criticality
overrides it. An environment of your own leaves the reporting level as it is
unless --criticality is given.

The environment also decides who upgrades the cluster's add-ons when a newer
chart fixes a vulnerability (the organisation's Security fixes for add-ons
setting, for production and for the rest). A change that lets Ankra upgrade
them on its own once automatic upgrades start, where it did not before, takes
an organisation owner or admin and --reason, one line kept in the audit log; without it the
platform changes nothing and says so.

An ImportCluster file can declare the environment too, as metadata.environment:
'ankra cluster apply' creates a new cluster with it, and fills it in on an
existing cluster only where nobody chose the label yet. A value set here is
never reverted by a file, so it stays until it is changed here or in the
portal. Who chose a label is recorded from the credential: your own token
records you, a service account records automation.

The cluster is given by name or id, as the argument or with --cluster. An
update never falls back to the cluster selected with 'ankra cluster select':
that selection is shared by every shell and agent session on the machine,
and the environment decides dynamic cluster groups and the access they
grant, alert silencing ('local') and whether Ankra AI may remediate the
cluster on its own (never on production), so a relabel aimed at the wrong
cluster could switch that on for a production cluster.`,
	Example: `  ankra cluster update so-infrastructure --environment development
  ankra cluster update --cluster eu-qa-01 --environment eu-qa --criticality staging
  ankra cluster update eu-qa-01 --environment staging --reason "Moved to the staging pool"
  ankra cluster update so-infrastructure --description "Shared CI runners, EU"
  ankra cluster update so-infrastructure --description ""
  ankra cluster update 0b7c4d10-5f6a-4b8c-9d0e-1f2a3b4c5d6e --environment production -o json`,
	// The cluster argument may be left out for --cluster, which the run
	// reads itself, by name or id, as it always has; named nowhere, the
	// resolver refuses before the run (clusterMustBeNamed).
	Args: cobra.MaximumNArgs(1),
	RunE: runClusterUpdate,
})

func runClusterUpdate(cmd *cobra.Command, args []string) error {
	environmentFlag, _ := cmd.Flags().GetString("environment")
	criticalityFlag, _ := cmd.Flags().GetString("criticality")
	descriptionFlag, _ := cmd.Flags().GetString("description")
	reasonFlag, _ := cmd.Flags().GetString("reason")
	isSettingEnvironment := cmd.Flags().Changed("environment")
	isSettingDescription := cmd.Flags().Changed("description")
	if !isSettingEnvironment && !isSettingDescription {
		if cmd.Flags().Changed("criticality") {
			return withExitCode(exitUsage, errors.New("--criticality is set together with --environment"))
		}
		if cmd.Flags().Changed("reason") {
			return withExitCode(exitUsage, errReasonWithoutEnvironment)
		}
		return withExitCode(exitUsage, errors.New("name what to change: --environment (production, staging, development, testing, local, or a name of your own), --description, or both"))
	}
	var environment, criticality string
	if isSettingEnvironment {
		var inputError error
		environment, criticality, inputError = resolveClusterUpdateInput(environmentFlag, criticalityFlag)
		if inputError != nil {
			return withExitCode(exitUsage, inputError)
		}
	} else if cmd.Flags().Changed("criticality") {
		return withExitCode(exitUsage, errors.New("--criticality is set together with --environment"))
	} else if cmd.Flags().Changed("reason") {
		return withExitCode(exitUsage, errReasonWithoutEnvironment)
	}
	reason, reasonError := clusterEnvironmentReason(reasonFlag, cmd.Flags().Changed("reason"))
	if reasonError != nil {
		return withExitCode(exitUsage, reasonError)
	}
	description := strings.TrimSpace(descriptionFlag)
	if length := utf8.RuneCountInString(description); isSettingDescription && length > clusterDescriptionLimit {
		return withExitCode(exitUsage, fmt.Errorf(
			"--description is %d characters without its surrounding whitespace; it can be at most %d", length, clusterDescriptionLimit))
	}
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}

	clusterID, clusterName, _, resolveError := resolveClusterFromArgsWithKind(cmd, args)
	if resolveError != nil {
		return resolveError
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output := clusterUpdateOutput{ClusterID: clusterID, ClusterName: clusterName}
	if isSettingEnvironment {
		result, updateError := apiClient.SetClusterEnvironment(ctx, clusterID, environment, criticality, reason)
		if isEnvironmentReasonRequired(updateError) {
			// The platform's sentence already says nothing was changed.
			return fmt.Errorf("updating cluster %q: %w\nRun it again with --reason \"<one line>\"", clusterName, updateError)
		}
		if updateError != nil {
			return fmt.Errorf("updating cluster %q: %w", clusterName, updateError)
		}
		output.Environment, output.Criticality = result.Environment, result.Criticality
	}
	if isSettingDescription {
		described, describeError := apiClient.SetClusterDescription(ctx, clusterID, description)
		if describeError != nil {
			if isSettingEnvironment {
				return fmt.Errorf("cluster %q: the environment was set to %q, but setting the description failed: %w",
					clusterName, output.Environment, describeError)
			}
			return fmt.Errorf("updating cluster %q: %w", clusterName, describeError)
		}
		output.Description = &described.Description
	}
	if rendered, renderError := renderStructured(cmd, output); rendered || renderError != nil {
		return renderError
	}

	out := cmd.OutOrStdout()
	if isSettingEnvironment {
		_, _ = fmt.Fprintf(out, "Cluster '%s' environment set to '%s'.\n", clusterName, output.Environment)
		if output.Criticality != nil {
			_, _ = fmt.Fprintf(out, "Reporting level: %s.\n", *output.Criticality)
		} else {
			_, _ = fmt.Fprintln(out, "Reporting level unchanged; set one with --criticality.")
		}
	}
	if output.Description != nil {
		if *output.Description == "" {
			_, _ = fmt.Fprintf(out, "Cluster '%s' description cleared.\n", clusterName)
		} else {
			_, _ = fmt.Fprintf(out, "Cluster '%s' description set to '%s'.\n", clusterName, *output.Description)
		}
	}
	return nil
}

// errReasonWithoutEnvironment refuses a --reason that has nothing to explain:
// the platform keeps one for an environment change only.
var errReasonWithoutEnvironment = errors.New("--reason says why the environment changes, so it is set together with --environment")

// clusterEnvironmentReason is --reason as the platform takes it: trimmed, one
// line of at most 500 characters. Empty when the flag was not given.
func clusterEnvironmentReason(reasonFlag string, isGiven bool) (string, error) {
	if !isGiven {
		return "", nil
	}
	reason := strings.TrimSpace(reasonFlag)
	if reason == "" {
		return "", errors.New("--reason needs a value: say in one line why the environment changes")
	}
	if strings.ContainsAny(reason, clusterEnvironmentReasonBreaks) {
		return "", errors.New("--reason must be one line")
	}
	if length := utf8.RuneCountInString(reason); length > clusterEnvironmentReasonLimit {
		return "", fmt.Errorf("--reason is %d characters; it can be at most %d", length, clusterEnvironmentReasonLimit)
	}
	return reason, nil
}

// isEnvironmentReasonRequired reports whether the platform refused an
// environment write for want of a reason.
func isEnvironmentReasonRequired(updateError error) bool {
	var refusal *client.UnexpectedResponseError
	return errors.As(updateError, &refusal) && refusal.ErrorCode == client.AddonAutofixReasonRequiredErrorCode
}

// resolveClusterUpdateInput turns the flags into what the platform is sent.
// A preset environment, matched case-insensitively, is sent as the preset
// itself so the stored label is the one the portal writes and alert rules
// match; any other name is sent as typed. The criticality is --criticality
// when given, else the preset's pairing, else empty (not sent).
func resolveClusterUpdateInput(environmentFlag string, criticalityFlag string) (string, string, error) {
	environment := strings.TrimSpace(environmentFlag)
	if environment == "" {
		return "", "", errors.New("--environment needs a value: production, staging, development, testing, local, or a name of your own")
	}
	if len(environment) > clusterEnvironmentNameLimit {
		return "", "", fmt.Errorf("--environment must be at most %d bytes (a letter outside ASCII counts as two or more)",
			clusterEnvironmentNameLimit)
	}
	pairedLevel, isPreset := presetEnvironmentReportingLevels[strings.ToLower(environment)]
	if isPreset {
		environment = strings.ToLower(environment)
	}

	criticality := strings.ToLower(strings.TrimSpace(criticalityFlag))
	if criticality == "" {
		return environment, pairedLevel, nil
	}
	for _, accepted := range clusterCriticalities {
		if criticality == accepted {
			return environment, criticality, nil
		}
	}
	return "", "", fmt.Errorf("--criticality must be one of: %s", strings.Join(clusterCriticalities, ", "))
}

func init() {
	clusterUpdateCmd.Flags().String("environment", "",
		"Environment: production, staging, development, testing, local, or a name of your own")
	clusterUpdateCmd.Flags().String("criticality", "",
		"Reporting level: production, staging, development or disposable (default: the preset environment's own level; unchanged for a name of your own)")
	clusterUpdateCmd.Flags().String("reason", "",
		"Why the environment changes, in one line of at most 500 characters, kept in the audit log; needed only when the change would let Ankra upgrade the cluster's add-ons on its own, once automatic upgrades start")
	clusterUpdateCmd.Flags().String("description", "",
		"Cluster description, at most 1000 characters once surrounding whitespace is dropped; --description \"\" clears it")
	registerStructuredOutputFlags(clusterUpdateCmd)
	clusterCmd.AddCommand(clusterUpdateCmd)
}
