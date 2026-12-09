package cmd

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

const staffBillingTestOrganisation = "3f6c1d2e-8a4b-4c5d-9e0f-1a2b3c4d5e6f"

type fakeStaffBillingClient struct {
	baseURL        string
	sessionToken   string
	calls          int
	organisationID string
	planName       string
	billingCycle   string
	reason         string
	change         *client.OrganisationPlanChange
	failure        error
}

func (fake *fakeStaffBillingClient) ChangeOrganisationPlan(_ context.Context, organisationID string, planName string, billingCycle string, reason string) (*client.OrganisationPlanChange, error) {
	fake.calls++
	fake.organisationID, fake.planName, fake.billingCycle, fake.reason = organisationID, planName, billingCycle, reason
	return fake.change, fake.failure
}

// installFakeStaffBillingClient swaps the staff billing client factory, sets
// a staff session and resets the command's flags after the test (cobra keeps
// flag values between executions of the shared root command).
func installFakeStaffBillingClient(t *testing.T, fake *fakeStaffBillingClient) {
	t.Helper()
	t.Setenv(envAnkraStaffSession, "staff-session-token")
	t.Setenv(envAnkraBaseURL, "https://platform.example.test")
	previousFactory := newStaffBillingClient
	newStaffBillingClient = func(baseURL string, sessionToken string) staffBillingClient {
		fake.baseURL, fake.sessionToken = baseURL, sessionToken
		return fake
	}
	t.Cleanup(func() {
		newStaffBillingClient = previousFactory
		for name, defaultValue := range map[string]string{"plan": "", "reason": "", "output": "", "billing-cycle": "monthly"} {
			if flag := orgBillingPlanSetCmd.Flags().Lookup(name); flag != nil {
				_ = flag.Value.Set(defaultValue)
				flag.Changed = false
			}
		}
	})
}

func TestOrgBillingPlanSetSendsThePlanAndReasonWithTheStaffSession(t *testing.T) {
	fake := &fakeStaffBillingClient{change: &client.OrganisationPlanChange{Status: "ok", Message: "Plan changed to free"}}
	installFakeStaffBillingClient(t, fake)

	output, runError := executeCommand("org", "billing", "plan", "set", staffBillingTestOrganisation,
		"--plan", "free", "--reason", "card-free cluster create agreed")
	if runError != nil {
		t.Fatalf("plan set: %v\n%s", runError, output)
	}
	if fake.calls != 1 || fake.organisationID != staffBillingTestOrganisation || fake.planName != "free" ||
		fake.billingCycle != "monthly" || fake.reason != "card-free cluster create agreed" ||
		fake.sessionToken != "staff-session-token" || fake.baseURL != "https://platform.example.test" {
		t.Fatalf("fake = %+v", fake)
	}
	for _, fragment := range []string{staffBillingTestOrganisation, "free plan", "monthly", "card-free cluster create agreed", "audit log"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output %q does not contain %q", output, fragment)
		}
	}
}

func TestOrgBillingPlanSetRefusesBadInvocationsBeforeCallingThePlatform(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		arguments []string
		fragment  string
	}{
		{"organisation name instead of id", []string{"datum", "--plan", "free", "--reason", "x"}, "not an organisation id"},
		{"missing plan", []string{staffBillingTestOrganisation, "--reason", "x"}, "--plan is required"},
		{"missing reason", []string{staffBillingTestOrganisation, "--plan", "free"}, "--reason is required"},
		{"blank reason", []string{staffBillingTestOrganisation, "--plan", "free", "--reason", "   "}, "--reason is required"},
		{"unknown billing cycle", []string{staffBillingTestOrganisation, "--plan", "free", "--reason", "x", "--billing-cycle", "weekly"}, "--billing-cycle"},
		{"over-long reason", []string{staffBillingTestOrganisation, "--plan", "free", "--reason", strings.Repeat("x", 1001)}, "at most 1000"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &fakeStaffBillingClient{}
			installFakeStaffBillingClient(t, fake)
			arguments := append([]string{"org", "billing", "plan", "set"}, testCase.arguments...)
			_, runError := executeCommand(arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.fragment) {
				t.Fatalf("error = %v, want it to contain %q", runError, testCase.fragment)
			}
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("exit code = %d, want %d", exitCodeFor(runError), exitUsage)
			}
			if fake.calls != 0 {
				t.Fatalf("the platform was called %d times", fake.calls)
			}
		})
	}
}

func TestOrgBillingPlanSetNeedsAStaffSession(t *testing.T) {
	fake := &fakeStaffBillingClient{}
	installFakeStaffBillingClient(t, fake)
	t.Setenv(envAnkraStaffSession, "")

	_, runError := executeCommand("org", "billing", "plan", "set", staffBillingTestOrganisation,
		"--plan", "free", "--reason", "x")
	if runError == nil || !strings.Contains(runError.Error(), envAnkraStaffSession) || exitCodeFor(runError) != exitAuth {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if fake.calls != 0 {
		t.Fatalf("the platform was called %d times", fake.calls)
	}
}

func TestOrgBillingPlanSetTellsANonStaffSessionItIsForStaffOnly(t *testing.T) {
	fake := &fakeStaffBillingClient{failure: &client.UnexpectedResponseError{StatusCode: http.StatusForbidden, Detail: "Access denied: staff only"}}
	installFakeStaffBillingClient(t, fake)

	_, runError := executeCommand("org", "billing", "plan", "set", staffBillingTestOrganisation,
		"--plan", "free", "--reason", "x")
	if runError == nil || !strings.Contains(runError.Error(), "Ankra staff only") || exitCodeFor(runError) != exitForbidden {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestOrgBillingPlanSetClassifiesARefusedPlanAsUsage(t *testing.T) {
	fake := &fakeStaffBillingClient{failure: &client.UnexpectedResponseError{StatusCode: http.StatusConflict,
		Detail: "The organisation has 1 paid playground(s); they must be destroyed before moving to a free-of-charge plan."}}
	installFakeStaffBillingClient(t, fake)

	_, runError := executeCommand("org", "billing", "plan", "set", staffBillingTestOrganisation,
		"--plan", "free", "--reason", "x")
	var unexpected *client.UnexpectedResponseError
	if runError == nil || !errors.As(runError, &unexpected) || exitCodeFor(runError) != exitUsage {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}
