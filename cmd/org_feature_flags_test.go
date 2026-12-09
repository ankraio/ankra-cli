package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const staffFeatureFlagsTestOrganisation = "ebd4ef7e-c8d3-408e-b539-7a6443df77a0"

type fakeStaffFeatureFlagsClient struct {
	baseURL        string
	sessionToken   string
	calls          []string
	organisationID string
	flagKey        string
	enabled        bool
	reason         string
	registry       *client.FeatureFlagRegistry
	assignments    *client.FeatureFlagAssignments
	assignment     *client.FeatureFlagAssignmentSet
	cleared        *client.FeatureFlagAssignmentClear
	failure        error
}

func (fake *fakeStaffFeatureFlagsClient) ListFeatureFlags(_ context.Context) (*client.FeatureFlagRegistry, error) {
	fake.calls = append(fake.calls, "registry")
	return fake.registry, fake.failure
}

func (fake *fakeStaffFeatureFlagsClient) ListFeatureFlagAssignments(_ context.Context, organisationID string, flagKey string) (*client.FeatureFlagAssignments, error) {
	fake.calls = append(fake.calls, "list")
	fake.organisationID, fake.flagKey = organisationID, flagKey
	return fake.assignments, fake.failure
}

func (fake *fakeStaffFeatureFlagsClient) SetFeatureFlagAssignment(_ context.Context, organisationID string, flagKey string, enabled bool, reason string) (*client.FeatureFlagAssignmentSet, error) {
	fake.calls = append(fake.calls, "assign")
	fake.organisationID, fake.flagKey, fake.enabled, fake.reason = organisationID, flagKey, enabled, reason
	return fake.assignment, fake.failure
}

func (fake *fakeStaffFeatureFlagsClient) ClearFeatureFlagAssignment(_ context.Context, organisationID string, flagKey string, reason string) (*client.FeatureFlagAssignmentClear, error) {
	fake.calls = append(fake.calls, "unassign")
	fake.organisationID, fake.flagKey, fake.reason = organisationID, flagKey, reason
	return fake.cleared, fake.failure
}

// installFakeStaffFeatureFlagsClient swaps the client factory, sets a staff
// session and resets the flags the commands read after the test (cobra
// keeps flag values between executions of the shared root command).
func installFakeStaffFeatureFlagsClient(t *testing.T, fake *fakeStaffFeatureFlagsClient) {
	t.Helper()
	t.Setenv(envAnkraStaffSession, "staff-session-token")
	t.Setenv(envAnkraBaseURL, "https://platform.example.test")
	previousFactory := newStaffFeatureFlagsClient
	newStaffFeatureFlagsClient = func(baseURL string, sessionToken string) staffFeatureFlagsClient {
		fake.baseURL, fake.sessionToken = baseURL, sessionToken
		return fake
	}
	t.Cleanup(func() {
		newStaffFeatureFlagsClient = previousFactory
		if flag := rootCmd.PersistentFlags().Lookup("org"); flag != nil {
			_ = flag.Value.Set("")
			flag.Changed = false
		}
		for _, command := range []*cobra.Command{orgFeatureFlagsRegistryCmd, orgFeatureFlagsListCmd,
			orgFeatureFlagsAssignCmd, orgFeatureFlagsUnassignCmd} {
			for name, defaultValue := range map[string]string{"reason": "", "output": "", "flag": "", "enabled": "true"} {
				if flag := command.Flags().Lookup(name); flag != nil {
					_ = flag.Value.Set(defaultValue)
					flag.Changed = false
				}
			}
		}
	})
}

func TestOrgFeatureFlagsAssignSendsTheFlagOrganisationAndReasonWithTheStaffSession(t *testing.T) {
	organisationName := "Datum"
	fake := &fakeStaffFeatureFlagsClient{assignment: &client.FeatureFlagAssignmentSet{Assignment: client.FeatureFlagAssignment{
		OrganisationID: staffFeatureFlagsTestOrganisation, OrganisationName: &organisationName,
		FlagKey: "ankra_cloud_quota_management", Enabled: true}}}
	installFakeStaffFeatureFlagsClient(t, fake)

	output, runError := executeCommand("org", "feature-flags", "assign", "ankra_cloud_quota_management",
		"--org", staffFeatureFlagsTestOrganisation, "--reason", "quota trial agreed")
	if runError != nil {
		t.Fatalf("assign: %v\n%s", runError, output)
	}
	if strings.Join(fake.calls, ",") != "assign" || fake.organisationID != staffFeatureFlagsTestOrganisation ||
		fake.flagKey != "ankra_cloud_quota_management" || !fake.enabled || fake.reason != "quota trial agreed" ||
		fake.sessionToken != "staff-session-token" || fake.baseURL != "https://platform.example.test" {
		t.Fatalf("fake = %+v", fake)
	}
	for _, fragment := range []string{"ankra_cloud_quota_management is on", "Datum", "quota trial agreed", "audit log"} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("output %q does not contain %q", output, fragment)
		}
	}
}

func TestOrgFeatureFlagsAssignCanPinAFlagOff(t *testing.T) {
	fake := &fakeStaffFeatureFlagsClient{assignment: &client.FeatureFlagAssignmentSet{Assignment: client.FeatureFlagAssignment{
		OrganisationID: staffFeatureFlagsTestOrganisation, FlagKey: "projects", Enabled: false}}}
	installFakeStaffFeatureFlagsClient(t, fake)

	output, runError := executeCommand("org", "feature-flags", "assign", "projects", "--enabled=false",
		"--org", staffFeatureFlagsTestOrganisation, "--reason", "customer asked")
	if runError != nil {
		t.Fatalf("assign: %v\n%s", runError, output)
	}
	if fake.enabled || !strings.Contains(output, "projects is off") {
		t.Fatalf("enabled = %v output = %q", fake.enabled, output)
	}
}

func TestOrgFeatureFlagsUnassignSendsTheReasonAndSaysWhenNothingWasAssigned(t *testing.T) {
	fake := &fakeStaffFeatureFlagsClient{cleared: &client.FeatureFlagAssignmentClear{Success: false}}
	installFakeStaffFeatureFlagsClient(t, fake)

	output, runError := executeCommand("org", "feature-flags", "unassign", "ankra_cloud_quota_management",
		"--org", staffFeatureFlagsTestOrganisation, "--reason", "trial over")
	if runError != nil {
		t.Fatalf("unassign: %v\n%s", runError, output)
	}
	if strings.Join(fake.calls, ",") != "unassign" || fake.reason != "trial over" ||
		fake.organisationID != staffFeatureFlagsTestOrganisation {
		t.Fatalf("fake = %+v", fake)
	}
	if !strings.Contains(output, "had no assignment") {
		t.Fatalf("output = %q", output)
	}
}

func TestOrgFeatureFlagsListFiltersByOrganisationAndRendersJSON(t *testing.T) {
	fake := &fakeStaffFeatureFlagsClient{assignments: &client.FeatureFlagAssignments{Items: []client.FeatureFlagAssignment{{
		OrganisationID: staffFeatureFlagsTestOrganisation, FlagKey: "ankra_cloud_quota_management", Enabled: true}}}}
	installFakeStaffFeatureFlagsClient(t, fake)

	output, runError := executeCommand("org", "feature-flags", "list", "--org", staffFeatureFlagsTestOrganisation, "-o", "json")
	if runError != nil {
		t.Fatalf("list: %v\n%s", runError, output)
	}
	if fake.organisationID != staffFeatureFlagsTestOrganisation || fake.flagKey != "" {
		t.Fatalf("fake = %+v", fake)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output is not JSON: %v\n%s", decodeError, output)
	}
}

func TestOrgFeatureFlagsRegistryListsEveryFlag(t *testing.T) {
	fake := &fakeStaffFeatureFlagsClient{registry: &client.FeatureFlagRegistry{Items: []client.FeatureFlagDefinition{{
		Key: "ankra_cloud_quota_management", Description: "Quota management", DefaultEnabled: false}}}}
	installFakeStaffFeatureFlagsClient(t, fake)

	output, runError := executeCommand("org", "feature-flags", "registry")
	if runError != nil {
		t.Fatalf("registry: %v\n%s", runError, output)
	}
	if !strings.Contains(output, "ankra_cloud_quota_management") || !strings.Contains(output, "off") {
		t.Fatalf("output = %q", output)
	}
}

func TestOrgFeatureFlagsRefuseBadInvocationsBeforeCallingThePlatform(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		arguments []string
		fragment  string
	}{
		{"organisation name instead of id", []string{"assign", "projects", "--org", "datum", "--reason", "x"}, "not an organisation id"},
		{"missing organisation", []string{"assign", "projects", "--reason", "x"}, "--org is required"},
		{"missing reason", []string{"unassign", "projects", "--org", staffFeatureFlagsTestOrganisation}, "--reason is required"},
		{"blank flag", []string{"assign", " ", "--org", staffFeatureFlagsTestOrganisation, "--reason", "x"}, "flag key is required"},
		{"over-long reason", []string{"assign", "projects", "--org", staffFeatureFlagsTestOrganisation, "--reason", strings.Repeat("x", 1001)}, "at most 1000"},
		{"list with an organisation name", []string{"list", "--org", "datum"}, "not an organisation id"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &fakeStaffFeatureFlagsClient{}
			installFakeStaffFeatureFlagsClient(t, fake)
			arguments := append([]string{"org", "feature-flags"}, testCase.arguments...)
			_, runError := executeCommand(arguments...)
			if runError == nil || !strings.Contains(runError.Error(), testCase.fragment) {
				t.Fatalf("error = %v, want it to contain %q", runError, testCase.fragment)
			}
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("exit code = %d, want %d", exitCodeFor(runError), exitUsage)
			}
			if len(fake.calls) != 0 {
				t.Fatalf("the platform was called: %v", fake.calls)
			}
		})
	}
}

func TestOrgFeatureFlagsNeedAStaffSession(t *testing.T) {
	fake := &fakeStaffFeatureFlagsClient{}
	installFakeStaffFeatureFlagsClient(t, fake)
	t.Setenv(envAnkraStaffSession, "")

	_, runError := executeCommand("org", "feature-flags", "registry")
	if runError == nil || !strings.Contains(runError.Error(), envAnkraStaffSession) || exitCodeFor(runError) != exitAuth {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
	if len(fake.calls) != 0 {
		t.Fatalf("the platform was called: %v", fake.calls)
	}
}

func TestOrgFeatureFlagsClassifyRefusals(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		status   int
		exitCode int
		fragment string
	}{
		{"non-staff session", http.StatusForbidden, exitForbidden, "Ankra staff only"},
		{"unregistered flag", http.StatusUnprocessableEntity, exitUsage, "assigning the feature flag"},
		{"projects still needed", http.StatusConflict, exitUsage, "assigning the feature flag"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fake := &fakeStaffFeatureFlagsClient{failure: &client.UnexpectedResponseError{StatusCode: testCase.status, Detail: "refused"}}
			installFakeStaffFeatureFlagsClient(t, fake)
			_, runError := executeCommand("org", "feature-flags", "assign", "projects",
				"--org", staffFeatureFlagsTestOrganisation, "--reason", "x")
			if runError == nil || !strings.Contains(runError.Error(), testCase.fragment) || exitCodeFor(runError) != testCase.exitCode {
				t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
			}
		})
	}
}
