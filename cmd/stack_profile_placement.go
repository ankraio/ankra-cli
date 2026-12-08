package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The placement commands: one rule per organisation and profile naming, by
// cluster labels, the clusters the profile belongs on, and the plan of what
// keeping it applied there would do. The platform answers 404 while the
// organisation's fleet_placement flag is off.

var stackProfilesPlacementCmd = &cobra.Command{
	Use:   "placement",
	Short: "Place a profile on every cluster whose labels match",
	Long: `A placement names, by cluster labels, the clusters a profile belongs on: every
cluster carrying all the selector's labels (the environment key matches the
cluster's environment). It can cap how many clusters carry the profile and
spread them across the values of one label, and holds the fleet on a pinned
version or on the profile's current one.

'placement plan' shows what keeping the profile applied would do on each
cluster. A plan never removes anything: a cluster that stops matching keeps
its deployment.`,
}

var stackProfilesPlacementGetCmd = &cobra.Command{
	Use:   "get [profile-id|profile-name]",
	Short: "Show the profile's placement",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		payload, getError := apiClient.GetStackProfilePlacement(cmd.Context(), profileID)
		if getError != nil {
			return fmt.Errorf("reading stack profile placement: %w", getError)
		}
		return renderApplicationPayload(cmd, payload)
	},
}

var stackProfilesPlacementSetCmd = &cobra.Command{
	Use:   "set [profile-id|profile-name]",
	Short: "Create or replace the profile's placement",
	Long: `Create or replace the profile's placement. Every --selector label must be on a
cluster for it to match. Secret parameters are bound only to secret slots
(--set-secret); a placement is replayed on every cluster it reaches and never
carries a secret value. Setting a placement changes no cluster: read
'placement plan' for what keeping the profile applied would do.`,
	Example: `  ankra stack-profiles placement set payments --selector team=payments --selector environment=production
  ankra stack-profiles placement set edge-cache --selector tier=edge --max-clusters 6 --spread-by zone --version 3`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		setRequest, requestError := placementRequestFromFlags(cmd)
		if requestError != nil {
			return requestError
		}
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		payload, setError := apiClient.SetStackProfilePlacement(cmd.Context(), profileID, setRequest)
		if setError != nil {
			return fmt.Errorf("setting stack profile placement: %w", setError)
		}
		return renderApplicationPayload(cmd, payload)
	},
}

var stackProfilesPlacementDeleteCmd = &cobra.Command{
	Use:   "delete [profile-id|profile-name]",
	Short: "Remove the profile's placement",
	Long:  `Remove the profile's placement. Deployments already made stay on their clusters.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		yes, _ := cmd.Flags().GetBool("yes")
		if confirmError := confirmPrompt(
			cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Remove the placement of stack profile %q? Deployments already made stay on their "+
				"clusters, but no cluster gains the profile from it any more. [y/N]: ", args[0]),
			yes,
		); confirmError != nil {
			return confirmError
		}
		payload, deleteError := apiClient.DeleteStackProfilePlacement(cmd.Context(), profileID)
		if deleteError != nil {
			return fmt.Errorf("removing stack profile placement: %w", deleteError)
		}
		return renderApplicationPayload(cmd, payload)
	},
}

var stackProfilesPlacementPlanCmd = &cobra.Command{
	Use:   "plan [profile-id|profile-name]",
	Short: "Show what keeping the profile applied would do on each cluster",
	Long: `Show, for every cluster the placement matches and every cluster carrying the
profile, what keeping it applied would do:

  apply              create a reviewable stack draft
  roll_out           roll the deployment out in place to the target version
  awaiting_review    a draft from the profile is open; review and deploy it
  in_sync            runs the target version
  held_by_limit      matches, but --max-clusters is reached
  no_longer_matches  carries the profile but no longer matches; left as it is

The plan changes nothing.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, formatError := structuredFormatFromFlags(cmd)
		if formatError != nil {
			return formatError
		}
		profileID, resolveError := resolveStackProfileID(apiClient, args[0])
		if resolveError != nil {
			return resolveError
		}
		payload, planError := apiClient.PlanStackProfilePlacement(cmd.Context(), profileID)
		if planError != nil {
			return fmt.Errorf("planning stack profile placement: %w", planError)
		}
		if format != outputDefault {
			return renderApplicationPayload(cmd, payload)
		}
		var plan placementPlan
		if decodeError := json.Unmarshal(payload, &plan); decodeError != nil {
			return fmt.Errorf("parsing placement plan: %w", decodeError)
		}
		renderPlacementPlan(cmd.OutOrStdout(), plan)
		return nil
	},
}

type placementPlanEntry struct {
	ClusterName     string  `json:"cluster_name"`
	SpreadValue     *string `json:"spread_value"`
	Action          string  `json:"action"`
	StackName       *string `json:"stack_name"`
	DeployedVersion *int    `json:"deployed_version"`
	IsDeprecated    bool    `json:"deprecated"`
}

type placementPlan struct {
	TargetVersion int                  `json:"target_version"`
	Counts        map[string]int       `json:"counts"`
	Clusters      []placementPlanEntry `json:"clusters"`
}

func renderPlacementPlan(output io.Writer, plan placementPlan) {
	_, _ = fmt.Fprintf(output, "Target version: v%d\n\n", plan.TargetVersion)
	if len(plan.Clusters) == 0 {
		_, _ = fmt.Fprintln(output, "No cluster matches the placement and none carries the profile.")
		return
	}
	writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(writer, "CLUSTER\tACTION\tDEPLOYED\tSTACK\tSPREAD")
	for _, entry := range plan.Clusters {
		deployed := "-"
		if entry.DeployedVersion != nil {
			deployed = fmt.Sprintf("v%d", *entry.DeployedVersion)
			if entry.IsDeprecated {
				deployed += " (deprecated)"
			}
		}
		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\n", entry.ClusterName, entry.Action, deployed,
			valueOrDash(entry.StackName), valueOrDash(entry.SpreadValue))
	}
	_ = writer.Flush()
}

func valueOrDash(value *string) string {
	if value == nil || *value == "" {
		return "-"
	}
	return *value
}

// placementRequestFromFlags builds the PUT body from the set command's flags.
func placementRequestFromFlags(cmd *cobra.Command) (client.SetStackProfilePlacementRequest, error) {
	setRequest := client.SetStackProfilePlacementRequest{Selector: map[string]string{}}
	selectorEntries, _ := cmd.Flags().GetStringArray("selector")
	if len(selectorEntries) == 0 {
		return setRequest, withExitCode(exitUsage, errors.New("--selector is required: name at least one cluster label, for example --selector team=payments"))
	}
	for _, entry := range selectorEntries {
		key, value, splitError := splitParameterAssignment(entry, "--selector")
		if splitError != nil {
			return setRequest, withExitCode(exitUsage, splitError)
		}
		setRequest.Selector[key] = strings.TrimSpace(value)
	}
	if cmd.Flags().Changed("max-clusters") {
		maximumClusters, _ := cmd.Flags().GetInt("max-clusters")
		setRequest.MaximumClusters = &maximumClusters
	}
	if cmd.Flags().Changed("spread-by") {
		spreadBy, _ := cmd.Flags().GetString("spread-by")
		setRequest.SpreadBy = &spreadBy
	}
	if cmd.Flags().Changed("version") {
		versionText, _ := cmd.Flags().GetString("version")
		version, parseError := parseProfileVersionFlag(versionText)
		if parseError != nil {
			return setRequest, withExitCode(exitUsage, parseError)
		}
		if version > 0 {
			setRequest.Version = &version
		}
	}
	if cmd.Flags().Changed("stack-name") {
		stackName, _ := cmd.Flags().GetString("stack-name")
		setRequest.StackName = &stackName
	}
	setValues, _ := cmd.Flags().GetStringArray("set")
	bindings, bindingsError := buildParameterBindings(setValues, nil, nil)
	if bindingsError != nil {
		return setRequest, withExitCode(exitUsage, bindingsError)
	}
	setSecrets, _ := cmd.Flags().GetStringArray("set-secret")
	secretBindings, secretError := secretSlotParameterBindings(cmd.Context(), setSecrets)
	if secretError != nil {
		return setRequest, secretError
	}
	setRequest.Parameters = append(bindings, secretBindings...)
	return setRequest, nil
}

func init() {
	stackProfilesPlacementSetCmd.Flags().StringArray("selector", nil, "A cluster label every matched cluster carries: key=value (repeatable; environment=<name> matches the cluster's environment)")
	stackProfilesPlacementSetCmd.Flags().Int("max-clusters", 0, "Cap how many clusters carry the profile (default: no cap)")
	stackProfilesPlacementSetCmd.Flags().String("spread-by", "", "Spread new clusters across the values of this cluster label, e.g. zone")
	stackProfilesPlacementSetCmd.Flags().String("version", "", "Hold the fleet on this version, e.g. v3 (default: follow the current version)")
	stackProfilesPlacementSetCmd.Flags().String("stack-name", "", "Stack name the profile is launched under")
	stackProfilesPlacementSetCmd.Flags().StringArray("set", nil, "Bind a parameter: name=value (repeatable; not for secrets)")
	stackProfilesPlacementSetCmd.Flags().StringArray("set-secret", nil, "Bind a secret parameter to a secret slot: name=<slot id or name> (repeatable)")
	stackProfilesPlacementDeleteCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(
		stackProfilesPlacementGetCmd,
		stackProfilesPlacementSetCmd,
		stackProfilesPlacementDeleteCmd,
		stackProfilesPlacementPlanCmd,
	)
	stackProfilesPlacementCmd.AddCommand(
		stackProfilesPlacementGetCmd,
		stackProfilesPlacementSetCmd,
		stackProfilesPlacementDeleteCmd,
		stackProfilesPlacementPlanCmd,
	)
	stackProfilesCmd.AddCommand(stackProfilesPlacementCmd)
}
