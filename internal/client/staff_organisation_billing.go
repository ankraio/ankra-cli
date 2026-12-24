package client

// The staff lever on an organisation's billing plan: the platform's
// /admin/api/billing/orgs/{org_id}/plan route, the one the admin portal's
// billing page calls. Like the staff recovery routes it admits a signed-in
// staff session and refuses API tokens, so it goes through
// StaffSessionClient.

import (
	"context"
	"net/http"
	neturl "net/url"
)

// OrganisationPlanChange is the platform's answer to a staff plan change.
type OrganisationPlanChange struct {
	RawDocument
	Status  string `json:"status"`
	Message string `json:"message"`
}

// ChangeOrganisationPlan moves the organisation to planName on
// billingCycle ("monthly" or "annual"). reason is recorded on the billing
// ledger row and on the organisation's audit log row the change writes,
// with the staff member the session belongs to.
func (c *StaffSessionClient) ChangeOrganisationPlan(ctx context.Context, organisationID string, planName string, billingCycle string, reason string) (*OrganisationPlanChange, error) {
	body := map[string]any{"plan_name": planName, "billing_cycle": billingCycle, "reason": reason}
	var change OrganisationPlanChange
	path := "/admin/api/billing/orgs/" + neturl.PathEscape(organisationID) + "/plan"
	if requestError := c.send(ctx, http.MethodPost, path, body, &change); requestError != nil {
		return nil, requestError
	}
	return &change, nil
}
