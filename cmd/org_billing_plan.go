package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// `ankra org billing plan set` is the Ankra staff lever that moves a
// customer organisation to another billing plan, for example to the free
// plan so an organisation can create a cluster without a card. Like the
// staff recovery commands it never uses the saved login: the platform admits
// only a signed-in staff session on this route, read from
// ANKRA_STAFF_SESSION, and the organisation is taken by id because a staff
// member is normally not a member of it. The platform records the change,
// the staff member and the reason in the organisation's audit log.

const maximumPlanChangeReasonLength = 1000

// staffBillingClient is the slice of client.StaffSessionClient the billing
// plan command uses; tests replace newStaffBillingClient.
type staffBillingClient interface {
	ChangeOrganisationPlan(ctx context.Context, organisationID string, planName string, billingCycle string, reason string) (*client.OrganisationPlanChange, error)
}

var newStaffBillingClient = func(baseURL string, sessionToken string) staffBillingClient {
	return client.NewStaffSessionClient(baseURL, sessionToken)
}

var orgBillingPlanCmd = &cobra.Command{
	Annotations: map[string]string{annotationRequiresAuth: "false"},
	Use:         "plan",
	Short:       "Change an organisation's billing plan (Ankra staff only)",
	Long: `Change a customer organisation's billing plan. Ankra staff only: the
platform admits a signed-in staff session (ANKRA_STAFF_SESSION, the
ankra_session cookie of your admin-portal sign-in) and refuses API tokens and
non-staff sessions.`,
}

var orgBillingPlanSetCmd = &cobra.Command{
	Use:   "set <organisation_id> --plan <name> --reason <text>",
	Short: "Move an organisation to another billing plan (Ankra staff only)",
	Long: `Move the organisation to --plan on --billing-cycle (monthly by default).
The change, your staff identity and --reason are written to the
organisation's audit log and the billing ledger.

Moving a pay-as-you-go organisation without a card to the free plan lifts the
no-payment-method restriction on creating clusters; the free plan's own
limits apply instead. The platform refuses a free-of-charge plan while the
organisation still holds paid playgrounds or registry storage blocks.

Examples:
  ankra org billing plan set 3f6c1d2e-8a4b-4c5d-9e0f-1a2b3c4d5e6f --plan free --reason "card-free cluster create agreed in ticket PLA-123"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		organisationID := strings.TrimSpace(args[0])
		if _, parseError := uuid.Parse(organisationID); parseError != nil {
			return withExitCode(exitUsage, fmt.Errorf(
				"%q is not an organisation id: staff billing commands take the organisation's UUID, not its name", args[0]))
		}
		planName, _ := cmd.Flags().GetString("plan")
		planName = strings.TrimSpace(planName)
		if planName == "" {
			return withExitCode(exitUsage, errors.New("--plan is required: the name of the billing plan, for example free"))
		}
		billingCycle, _ := cmd.Flags().GetString("billing-cycle")
		if billingCycle != "monthly" && billingCycle != "annual" {
			return withExitCode(exitUsage, fmt.Errorf("--billing-cycle must be monthly or annual, got %q", billingCycle))
		}
		reason, reasonError := requiredReasonFlag(cmd)
		if reasonError != nil {
			return reasonError
		}
		if len(reason) > maximumPlanChangeReasonLength {
			return withExitCode(exitUsage, fmt.Errorf("--reason must be at most %d characters", maximumPlanChangeReasonLength))
		}
		sessionToken, baseURL, credentialsError := staffSessionCredentials(cmd)
		if credentialsError != nil {
			return credentialsError
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), staffRecoveryTimeout)
		defer cancel()
		change, changeError := newStaffBillingClient(baseURL, sessionToken).
			ChangeOrganisationPlan(ctx, organisationID, planName, billingCycle, reason)
		if changeError != nil {
			return staffBillingPlanError(changeError)
		}
		if rendered, renderError := renderStructured(cmd, change); rendered || renderError != nil {
			return renderError
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Organisation %s is on the %s plan (%s billing).\n",
			organisationID, planName, billingCycle)
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  Reason: %s (recorded in the organisation's audit log)\n", reason)
		return nil
	},
}

// staffBillingPlanError classifies a refusal: a non-staff session is told
// plainly that the command is for Ankra staff, and a request the platform
// rejected as invalid (an unknown or retired plan, paid resources that block
// a free plan) is fixed by changing the invocation or the organisation.
func staffBillingPlanError(requestError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(requestError, &unexpected) {
		switch unexpected.StatusCode {
		case http.StatusForbidden:
			return withExitCode(exitForbidden, fmt.Errorf(
				"changing an organisation's billing plan is for Ankra staff only, and the platform refused this session: %w", requestError))
		case http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity:
			return withExitCode(exitUsage, fmt.Errorf("changing the billing plan: %w", requestError))
		}
	}
	return fmt.Errorf("changing the billing plan: %w", requestError)
}

func init() {
	orgBillingPlanSetCmd.Flags().String("plan", "", "billing plan to move the organisation to, e.g. free (required)")
	orgBillingPlanSetCmd.Flags().String("billing-cycle", "monthly", "billing cycle: monthly or annual")
	orgBillingPlanSetCmd.Flags().String("reason", "", "why the plan is changed (audited, required)")
	registerStructuredOutputFlags(orgBillingPlanSetCmd)
	orgBillingPlanCmd.AddCommand(orgBillingPlanSetCmd)
}
