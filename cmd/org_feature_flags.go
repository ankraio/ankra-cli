package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// `ankra org feature-flags` is the Ankra staff lever that turns a feature
// flag on or off for one customer organisation. Like `ankra org billing plan
// set` it never uses the saved login: the platform admits only a signed-in
// staff session on these routes (ANKRA_STAFF_SESSION), and organisations are
// taken by id because a staff member is normally not a member of them. The
// platform writes every assign and unassign to the organisation's audit log
// with the staff member and the reason.

// staffFeatureFlagsClient is the slice of client.StaffSessionClient the
// feature flag commands use; tests replace newStaffFeatureFlagsClient.
type staffFeatureFlagsClient interface {
	ListFeatureFlags(ctx context.Context) (*client.FeatureFlagRegistry, error)
	ListFeatureFlagAssignments(ctx context.Context, organisationID string, flagKey string) (*client.FeatureFlagAssignments, error)
	SetFeatureFlagAssignment(ctx context.Context, organisationID string, flagKey string, enabled bool, reason string) (*client.FeatureFlagAssignmentSet, error)
	ClearFeatureFlagAssignment(ctx context.Context, organisationID string, flagKey string, reason string) (*client.FeatureFlagAssignmentClear, error)
}

var newStaffFeatureFlagsClient = func(baseURL string, sessionToken string) staffFeatureFlagsClient {
	return client.NewStaffSessionClient(baseURL, sessionToken)
}

var orgFeatureFlagsCmd = &cobra.Command{
	Annotations: map[string]string{annotationRequiresAuth: "false"},
	Use:         "feature-flags",
	Short:       "Turn feature flags on or off for an organisation (Ankra staff only)",
	Long: `Read the feature flag registry and change a customer organisation's
feature flag assignments. Ankra staff only: the platform admits a signed-in
staff session (ANKRA_STAFF_SESSION, the ankra_session cookie of your
admin-portal sign-in) and refuses API tokens and non-staff sessions. --org
takes the customer organisation's UUID; the selected organisation and
ANKRA_ORG are not used.

  ankra org feature-flags registry                 every flag and its default
  ankra org feature-flags list [--org <id>]        assignments that override a default
  ankra org feature-flags assign <flag> --org <id> --reason <text>
  ankra org feature-flags unassign <flag> --org <id> --reason <text>`,
}

var orgFeatureFlagsRegistryCmd = &cobra.Command{
	Use:   "registry",
	Short: "List every feature flag and its default (Ankra staff only)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		flagsClient, ctx, cancel, clientError := staffFeatureFlagsClientFor(cmd)
		if clientError != nil {
			return clientError
		}
		defer cancel()
		registry, listError := flagsClient.ListFeatureFlags(ctx)
		if listError != nil {
			return staffFeatureFlagsError("listing the feature flags", listError)
		}
		if rendered, renderError := renderStructured(cmd, registry); rendered || renderError != nil {
			return renderError
		}
		writer := table.NewWriter()
		writer.SetOutputMirror(cmd.OutOrStdout())
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"Flag", "Default", "Description"})
		for _, flag := range registry.Items {
			writer.AppendRow(table.Row{flag.Key, onOff(flag.DefaultEnabled), flag.Description})
		}
		writer.Render()
		return nil
	},
}

var orgFeatureFlagsListCmd = &cobra.Command{
	Use:   "list [--org <organisation_id>] [--flag <key>]",
	Short: "List feature flag assignments that override a default (Ankra staff only)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		organisationID, organisationError := optionalOrganisationIDFlag(cmd)
		if organisationError != nil {
			return organisationError
		}
		flagKey, _ := cmd.Flags().GetString("flag")
		flagsClient, ctx, cancel, clientError := staffFeatureFlagsClientFor(cmd)
		if clientError != nil {
			return clientError
		}
		defer cancel()
		assignments, listError := flagsClient.ListFeatureFlagAssignments(ctx, organisationID, strings.TrimSpace(flagKey))
		if listError != nil {
			return staffFeatureFlagsError("listing the feature flag assignments", listError)
		}
		if rendered, renderError := renderStructured(cmd, assignments); rendered || renderError != nil {
			return renderError
		}
		if len(assignments.Items) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No assignments: every flag follows its default.")
			return nil
		}
		writer := table.NewWriter()
		writer.SetOutputMirror(cmd.OutOrStdout())
		writer.SetStyle(table.StyleRounded)
		writer.AppendHeader(table.Row{"Organisation", "Organisation ID", "Flag", "Value", "Updated"})
		for _, assignment := range assignments.Items {
			organisationName := "-"
			if assignment.OrganisationName != nil {
				organisationName = *assignment.OrganisationName
			}
			writer.AppendRow(table.Row{organisationName, assignment.OrganisationID, assignment.FlagKey,
				onOff(assignment.Enabled), assignment.UpdatedAt})
		}
		writer.Render()
		return nil
	},
}

var orgFeatureFlagsAssignCmd = &cobra.Command{
	Use:   "assign <flag> --org <organisation_id> --reason <text>",
	Short: "Turn a feature flag on (or off with --enabled=false) for an organisation (Ankra staff only)",
	Long: `Assign the flag to the organisation: on by default, off with
--enabled=false. The assignment overrides the flag's default until it is
unassigned. The change, your staff identity and --reason are written to the
organisation's audit log.

Examples:
  ankra org feature-flags assign ankra_cloud_quota_management --org 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e --reason "quota management trial agreed in ticket PLA-123"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		flagKey, organisationID, reason, inputError := staffAssignmentInput(cmd, args[0])
		if inputError != nil {
			return inputError
		}
		enabled, _ := cmd.Flags().GetBool("enabled")
		flagsClient, ctx, cancel, clientError := staffFeatureFlagsClientFor(cmd)
		if clientError != nil {
			return clientError
		}
		defer cancel()
		assignment, setError := flagsClient.SetFeatureFlagAssignment(ctx, organisationID, flagKey, enabled, reason)
		if setError != nil {
			return staffFeatureFlagsError("assigning the feature flag", setError)
		}
		if rendered, renderError := renderStructured(cmd, assignment); rendered || renderError != nil {
			return renderError
		}
		organisationName := organisationID
		if assignment.Assignment.OrganisationName != nil {
			organisationName = fmt.Sprintf("%s (%s)", *assignment.Assignment.OrganisationName, organisationID)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Feature flag %s is %s for organisation %s.\n",
			assignment.Assignment.FlagKey, onOff(assignment.Assignment.Enabled), organisationName)
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  Reason: %s (recorded in the organisation's audit log)\n", reason)
		return nil
	},
}

var orgFeatureFlagsUnassignCmd = &cobra.Command{
	Use:   "unassign <flag> --org <organisation_id> --reason <text>",
	Short: "Remove an organisation's feature flag assignment so the flag follows its default (Ankra staff only)",
	Long: `Remove the organisation's assignment of the flag: the flag follows its
registry default again. The change, your staff identity and --reason are
written to the organisation's audit log.

Examples:
  ankra org feature-flags unassign ankra_cloud_quota_management --org 0b7c4d01-5f6a-4b8c-9d0e-1f2a3b4c5d6e --reason "trial over"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		flagKey, organisationID, reason, inputError := staffAssignmentInput(cmd, args[0])
		if inputError != nil {
			return inputError
		}
		flagsClient, ctx, cancel, clientError := staffFeatureFlagsClientFor(cmd)
		if clientError != nil {
			return clientError
		}
		defer cancel()
		cleared, clearError := flagsClient.ClearFeatureFlagAssignment(ctx, organisationID, flagKey, reason)
		if clearError != nil {
			return staffFeatureFlagsError("unassigning the feature flag", clearError)
		}
		if rendered, renderError := renderStructured(cmd, cleared); rendered || renderError != nil {
			return renderError
		}
		if !cleared.Success {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Organisation %s had no assignment of %s: the flag already follows its default.\n",
				organisationID, flagKey)
			return nil
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Feature flag %s follows its default again for organisation %s.\n", flagKey, organisationID)
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  Reason: %s (recorded in the organisation's audit log)\n", reason)
		return nil
	},
}

// staffFeatureFlagsClientFor resolves the staff session and the platform
// URL and bounds the request.
func staffFeatureFlagsClientFor(cmd *cobra.Command) (staffFeatureFlagsClient, context.Context, context.CancelFunc, error) {
	sessionToken, baseURL, credentialsError := staffSessionCredentials(cmd)
	if credentialsError != nil {
		return nil, nil, nil, credentialsError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), staffRecoveryTimeout)
	return newStaffFeatureFlagsClient(baseURL, sessionToken), ctx, cancel, nil
}

// optionalOrganisationIDFlag reads the global --org flag as the target
// organisation's UUID; empty when it is not given. ANKRA_ORG and the
// selected organisation are deliberately not read: they name the staff
// member's own organisation, not the customer's.
func optionalOrganisationIDFlag(cmd *cobra.Command) (string, error) {
	organisationID, _ := flagValue(cmd.Root().PersistentFlags().Lookup("org"))
	organisationID = strings.TrimSpace(organisationID)
	if organisationID == "" {
		return "", nil
	}
	if _, parseError := uuid.Parse(organisationID); parseError != nil {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"--org %q is not an organisation id: staff feature flag commands take the organisation's UUID, not its name", organisationID))
	}
	return organisationID, nil
}

// staffAssignmentInput validates what assign and unassign share: the flag
// key, a required --org and a required --reason.
func staffAssignmentInput(cmd *cobra.Command, flagArgument string) (string, string, string, error) {
	flagKey := strings.TrimSpace(flagArgument)
	if flagKey == "" {
		return "", "", "", withExitCode(exitUsage, errors.New("the flag key is required, for example ankra_cloud_quota_management"))
	}
	organisationID, organisationError := optionalOrganisationIDFlag(cmd)
	if organisationError != nil {
		return "", "", "", organisationError
	}
	if organisationID == "" {
		return "", "", "", withExitCode(exitUsage, errors.New("--org is required: the organisation's UUID"))
	}
	reason, reasonError := requiredReasonFlag(cmd)
	if reasonError != nil {
		return "", "", "", reasonError
	}
	if len(reason) > maximumPlanChangeReasonLength {
		return "", "", "", withExitCode(exitUsage, fmt.Errorf("--reason must be at most %d characters", maximumPlanChangeReasonLength))
	}
	return flagKey, organisationID, reason, nil
}

// staffFeatureFlagsError classifies a refusal: a non-staff session is told
// plainly that the command is for Ankra staff, and a request the platform
// rejected (an unregistered flag, a change that would switch projects off
// for an organisation whose members need them) is fixed by changing the
// invocation.
func staffFeatureFlagsError(action string, requestError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(requestError, &unexpected) {
		switch unexpected.StatusCode {
		case http.StatusForbidden:
			return withExitCode(exitForbidden, fmt.Errorf(
				"%s: feature flag assignments are for Ankra staff only, and the platform refused this session: %w", action, requestError))
		case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
			return withExitCode(exitUsage, fmt.Errorf("%s: %w", action, requestError))
		}
	}
	return fmt.Errorf("%s: %w", action, requestError)
}

func init() {
	orgFeatureFlagsListCmd.Flags().String("flag", "", "only this flag's assignments")
	for _, command := range []*cobra.Command{orgFeatureFlagsAssignCmd, orgFeatureFlagsUnassignCmd} {
		command.Flags().String("reason", "", "why the assignment changes (audited, required)")
	}
	orgFeatureFlagsAssignCmd.Flags().Bool("enabled", true, "turn the flag on; --enabled=false pins it off")
	registerStructuredOutputFlags(orgFeatureFlagsRegistryCmd, orgFeatureFlagsListCmd,
		orgFeatureFlagsAssignCmd, orgFeatureFlagsUnassignCmd)
	orgFeatureFlagsCmd.AddCommand(orgFeatureFlagsRegistryCmd, orgFeatureFlagsListCmd,
		orgFeatureFlagsAssignCmd, orgFeatureFlagsUnassignCmd)
	orgCmd.AddCommand(orgFeatureFlagsCmd)
}
