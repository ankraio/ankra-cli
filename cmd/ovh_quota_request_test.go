package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"ankra/internal/client"
)

type ovhQuotaRequestMock struct {
	tiers        *client.OvhQuotaTierReport
	tiersError   error
	outcome      *client.QuotaIncreaseOutcome
	requestError error
	tierReads    []string
	requests     []client.QuotaIncreaseRequest
	credentials  []string
}

func (mock *ovhQuotaRequestMock) GetOvhQuotaTiers(credentialID, region string) (*client.OvhQuotaTierReport, error) {
	mock.tierReads = append(mock.tierReads, credentialID+"/"+region)
	return mock.tiers, mock.tiersError
}

func (mock *ovhQuotaRequestMock) RequestOvhQuotaIncrease(_ context.Context, credentialID string,
	request client.QuotaIncreaseRequest) (*client.QuotaIncreaseOutcome, error) {
	mock.credentials = append(mock.credentials, credentialID)
	mock.requests = append(mock.requests, request)
	return mock.outcome, mock.requestError
}

func ovhTierLimits(vcpus, instances, memory, volume float64) []client.QuotaTierLimit {
	return []client.QuotaTierLimit{
		{Dimension: "vcpus", Unit: "count", Limit: quotaFloat(vcpus)},
		{Dimension: "instances", Unit: "count", Limit: quotaFloat(instances)},
		{Dimension: "memory_gb", Unit: "GB", Limit: quotaFloat(memory)},
		{Dimension: "volume_gb", Unit: "GB", Limit: quotaFloat(volume)},
		{Dimension: "networks", Unit: "count"},
	}
}

// de1TierReport is DE1 on 2026-12-11: 64 vCPUs, and tiers above it, one of
// which lowers the volume allowance.
func de1TierReport() *client.OvhQuotaTierReport {
	return &client.OvhQuotaTierReport{
		Provider: "ovh",
		Region:   "DE1",
		Current:  ovhTierLimits(64, 20, 256, 4000),
		Tiers: []client.OvhQuotaTier{
			{Name: "quota-64", Limits: ovhTierLimits(64, 20, 256, 4000), IsCurrent: true, Lowers: []string{}},
			{Name: "small-disk", Limits: ovhTierLimits(128, 40, 512, 1000), Lowers: []string{"volume_gb"}},
			{Name: "quota-128", Limits: ovhTierLimits(128, 40, 512, 8000), Lowers: []string{}},
			{Name: "quota-256", Limits: ovhTierLimits(256, 60, 1024, 10000), Lowers: []string{}},
		},
		CostImplication: "OVHcloud bills a manual quota increase immediately, as a purchase of Public Cloud credit.",
	}
}

func appliedDE1Outcome() *client.QuotaIncreaseOutcome {
	return &client.QuotaIncreaseOutcome{
		Provider: "ovh", Status: client.QuotaIncreaseApplied, Submitted: true, Dimension: "vcpus", Location: "DE1",
		PreviousLimit: quotaFloat(64), RequestedLimit: 128, NewLimit: quotaFloat(128),
		ProviderRequestID: "op-1", ProviderState: "completed", ProviderTier: "quota-128",
		TierChanges: []client.QuotaTierChange{
			{Dimension: "vcpus", Unit: "count", Previous: quotaFloat(64), New: quotaFloat(128)},
			{Dimension: "memory_gb", Unit: "GB", Previous: quotaFloat(256), New: quotaFloat(512)},
		},
		CostImplication: "OVHcloud bills a manual quota increase immediately",
		Detail:          "OVHcloud switched DE1 to quota tier quota-128.",
	}
}

// runOvhQuotaCommand runs a command with the mock, answering a prompt with
// input only when interactive is set, and returns stdout and stderr apart.
func runOvhQuotaCommand(t *testing.T, mock *ovhQuotaRequestMock, interactive bool, input string,
	arguments ...string) (string, string, error) {
	t.Helper()
	withTempHome(t)
	setMockClient(t, mock)
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return interactive }
	t.Cleanup(func() { promptIsInteractive = previous })
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(stderr)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(arguments)
	t.Cleanup(func() { resetTreeFlags(t, quotaCommandTree()...) })
	runError := rootCmd.Execute()
	return stdout.String(), stderr.String(), runError
}

func TestOvhQuotaTiersListsWhatEachTierSetsAndLowers(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport()}
	stdout, stderr, runError := runOvhQuotaCommand(t, mock, false, "",
		"credentials", "ovh", "quotas", "tiers", quotaCredentialID, "--region", "de1")
	if runError != nil {
		t.Fatalf("tiers: %v\n%s", runError, stderr)
	}
	if len(mock.tierReads) != 1 || mock.tierReads[0] != quotaCredentialID+"/DE1" {
		t.Fatalf("tier reads = %v, want the credential in DE1", mock.tierReads)
	}
	for _, fragment := range []string{"Limits in DE1 now", "quota-128", "small-disk", "current", "volume storage",
		"512 GiB", "ankra credentials ovh quotas request", "Cost: OVHcloud bills"} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("the tier listing does not carry %q:\n%s", fragment, stdout)
		}
	}
}

func TestOvhQuotaTiersNeedsARegion(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport()}
	_, _, runError := runOvhQuotaCommand(t, mock, false, "", "credentials", "ovh", "quotas", "tiers", quotaCredentialID)
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--region is required") {
		t.Fatalf("error = %v (exit %d), want the usage error naming --region", runError, exitCodeFor(runError))
	}
	if len(mock.tierReads) != 0 {
		t.Fatalf("the platform was read without a region")
	}
}

// TestOvhQuotaRequestExplainsTheTierAndTheCostBeforeAsking is the DE1 raise
// as a person runs it: the explanation names the tier the platform will
// take, everything it changes and the cost line, and the request is sent
// only after the yes.
func TestOvhQuotaRequestExplainsTheTierAndTheCostBeforeAsking(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: appliedDE1Outcome()}
	stdout, stderr, runError := runOvhQuotaCommand(t, mock, true, "y\n",
		"credentials", "ovh", "quotas", "request", quotaCredentialID,
		"--region", "DE1", "--dimension", "vcpus", "--limit", "128", "--reason", "CI pool growth")
	if runError != nil {
		t.Fatalf("request: %v\n%s", runError, stderr)
	}
	for _, fragment := range []string{"from 64 to at least 128", "expected quota-128", "Cores 64 -> 128",
		"Memory 256 GiB -> 512 GiB", "Cost: OVHcloud bills", "Raise it? [y/N]"} {
		if !strings.Contains(stderr, fragment) {
			t.Errorf("the confirmation does not carry %q:\n%s", fragment, stderr)
		}
	}
	if strings.Contains(stderr, "expected small-disk") {
		t.Errorf("the preview picked the tier that lowers the volume allowance:\n%s", stderr)
	}
	want := client.QuotaIncreaseRequest{Dimension: "vcpus", NewLimit: 128, Location: "DE1", Reason: "CI pool growth"}
	if len(mock.requests) != 1 || mock.requests[0] != want || mock.credentials[0] != quotaCredentialID {
		t.Fatalf("requests = %+v, want %+v", mock.requests, want)
	}
	for _, fragment := range []string{"switched DE1 to quota tier quota-128", "Tier quota-128 sets:", "op-1 (completed)"} {
		if !strings.Contains(stdout, fragment) {
			t.Errorf("the outcome does not carry %q:\n%s", fragment, stdout)
		}
	}
}

func TestOvhQuotaRequestDeclinedRaisesNothing(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: appliedDE1Outcome()}
	_, _, runError := runOvhQuotaCommand(t, mock, true, "n\n",
		"credentials", "ovh", "quotas", "request", quotaCredentialID, "--region", "DE1", "--dimension", "vcpus", "--limit", "128")
	if !errors.Is(runError, errCancelled) || exitCodeFor(runError) != exitCancelled {
		t.Fatalf("error = %v, want the declined confirmation (exit 4)", runError)
	}
	if len(mock.requests) != 0 {
		t.Fatalf("a declined request was sent: %+v", mock.requests)
	}
}

func TestOvhQuotaRequestWithoutATerminalNeedsYes(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: appliedDE1Outcome()}
	_, _, runError := runOvhQuotaCommand(t, mock, false, "",
		"credentials", "ovh", "quotas", "request", quotaCredentialID, "--region", "DE1", "--dimension", "vcpus", "--limit", "128")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--yes") {
		t.Fatalf("error = %v (exit %d), want exit 2 asking for --yes", runError, exitCodeFor(runError))
	}
	if len(mock.requests) != 0 {
		t.Fatalf("an unconfirmed request was sent: %+v", mock.requests)
	}
}

// TestOvhQuotaRequestWithYesPrintsTheOutcomeAsJSON: --yes skips the prompt
// but still says what it asked for, on stderr, so stdout stays the outcome.
func TestOvhQuotaRequestWithYesPrintsTheOutcomeAsJSON(t *testing.T) {
	mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: appliedDE1Outcome()}
	stdout, stderr, runError := runOvhQuotaCommand(t, mock, false, "",
		"credentials", "ovh", "quotas", "request", quotaCredentialID,
		"--region", "DE1", "--dimension", "vcpus", "--limit", "128", "--yes", "-o", "json")
	if runError != nil {
		t.Fatalf("request: %v\n%s", runError, stderr)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &decoded); decodeError != nil {
		t.Fatalf("stdout is not the JSON outcome: %v\n%s", decodeError, stdout)
	}
	if decoded["status"] != "applied" || decoded["provider_tier"] != "quota-128" || decoded["new_limit"] != 128.0 {
		t.Errorf("outcome = %v", decoded)
	}
	if !strings.Contains(stderr, "Cost:") || strings.Contains(stderr, "[y/N]") {
		t.Errorf("--yes must still explain the cost and must not ask:\n%s", stderr)
	}
}

// TestOvhQuotaRequestExitsWaitingUntilTheLimitIsInForce maps the two
// unfinished outcomes onto exit 9.
func TestOvhQuotaRequestExitsWaitingUntilTheLimitIsInForce(t *testing.T) {
	submitted := appliedDE1Outcome()
	submitted.Status, submitted.ProviderState, submitted.NewLimit = client.QuotaIncreaseSubmitted, "in-progress", quotaFloat(64)
	manual := &client.QuotaIncreaseOutcome{
		Provider: "ovh", Status: client.QuotaIncreaseManualActionRequired, Dimension: "vcpus", Location: "DE1",
		RequestedLimit: 128, Detail: "No quota tier OVHcloud offers this project in DE1 reaches 128 vcpus.",
		Escalation: &client.QuotaEscalation{Provider: "ovh", Dimension: "vcpus",
			Increase:    client.QuotaIncreasePath{Mechanism: "provider_support", Instructions: "open the Quotas tab"},
			RequestText: "Request to increase the vcpus limit in DE1."},
	}
	for name, testCase := range map[string]struct {
		outcome  *client.QuotaIncreaseOutcome
		fragment string
	}{
		"submitted": {submitted, "still applying"},
		"manual":    {manual, "not raised"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: testCase.outcome}
			stdout, _, runError := runOvhQuotaCommand(t, mock, false, "",
				"credentials", "ovh", "quotas", "request", quotaCredentialID,
				"--region", "DE1", "--dimension", "vcpus", "--limit", "128", "--yes")
			if exitCodeFor(runError) != exitWaiting || !strings.Contains(runError.Error(), testCase.fragment) {
				t.Fatalf("error = %v (exit %d), want exit 9 saying %q", runError, exitCodeFor(runError), testCase.fragment)
			}
			if !strings.Contains(stdout, testCase.outcome.Detail) {
				t.Errorf("the outcome was not printed:\n%s", stdout)
			}
		})
	}
}

func TestOvhQuotaRequestRefusesWhatItCannotAskFor(t *testing.T) {
	for name, arguments := range map[string][]string{
		"no region":         {"--dimension", "vcpus", "--limit", "128"},
		"no dimension":      {"--region", "DE1", "--limit", "128"},
		"a load balancer":   {"--region", "DE1", "--dimension", "load_balancers", "--limit", "8"},
		"no limit":          {"--region", "DE1", "--dimension", "vcpus"},
		"already that high": {"--region", "DE1", "--dimension", "vcpus", "--limit", "64"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &ovhQuotaRequestMock{tiers: de1TierReport(), outcome: appliedDE1Outcome()}
			_, _, runError := runOvhQuotaCommand(t, mock, false, "",
				append([]string{"credentials", "ovh", "quotas", "request", quotaCredentialID, "--yes"}, arguments...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v (exit %d), want exit 2", runError, exitCodeFor(runError))
			}
			if len(mock.requests) != 0 {
				t.Fatalf("the request was sent: %+v", mock.requests)
			}
		})
	}
}

// TestOvhQuotaRequestKeepsThePlatformsRefusal: the platform's rails answer
// 400 naming the value it would accept, and that sentence has to reach the
// person.
func TestOvhQuotaRequestKeepsThePlatformsRefusal(t *testing.T) {
	refusal := errors.New("One increase may at most double a limit; request 112 now and repeat the call for more.")
	mock := &ovhQuotaRequestMock{tiers: de1TierReport(), requestError: refusal}
	_, _, runError := runOvhQuotaCommand(t, mock, false, "",
		"credentials", "ovh", "quotas", "request", quotaCredentialID, "--region", "DE1", "--dimension", "vcpus",
		"--limit", "128", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "request 112 now") {
		t.Fatalf("error = %v, want the platform's refusal", runError)
	}
}

// TestOvhQuotaRequestStopsWhenOVHDoesNotReportTheCurrentLimit: an unknown
// limit is not a lower one, so the command does not ask to raise it.
func TestOvhQuotaRequestStopsWhenOVHDoesNotReportTheCurrentLimit(t *testing.T) {
	report := de1TierReport()
	for index := range report.Current {
		if report.Current[index].Dimension == "vcpus" {
			report.Current[index].Limit = nil
		}
	}
	mock := &ovhQuotaRequestMock{tiers: report, outcome: appliedDE1Outcome()}
	_, _, runError := runOvhQuotaCommand(t, mock, true, "y\n",
		"credentials", "ovh", "quotas", "request", quotaCredentialID, "--region", "DE1", "--dimension", "vcpus", "--limit", "128")
	if exitCodeFor(runError) != exitBlocked || !strings.Contains(runError.Error(), "does not report the current cores limit") {
		t.Fatalf("error = %v (exit %d), want exit 8 naming the unknown limit", runError, exitCodeFor(runError))
	}
	if len(mock.requests) != 0 {
		t.Fatalf("a raise of an unknown limit was sent: %+v", mock.requests)
	}
}

// TestOvhQuotaRequestSaysWhenATierDoesNotStateTheLimit: a tier silent on the
// limit is unknown, not too small, and the preview says which it is.
func TestOvhQuotaRequestSaysWhenATierDoesNotStateTheLimit(t *testing.T) {
	report := de1TierReport()
	report.Tiers = []client.OvhQuotaTier{{Name: "quota-silent", Lowers: []string{},
		Limits: []client.QuotaTierLimit{{Dimension: "instances", Unit: "count", Limit: quotaFloat(40)}}}}
	manual := &client.QuotaIncreaseOutcome{Provider: "ovh", Status: client.QuotaIncreaseManualActionRequired,
		Dimension: "vcpus", Location: "DE1", RequestedLimit: 128, Detail: "No quota tier reaches 128 vcpus."}
	mock := &ovhQuotaRequestMock{tiers: report, outcome: manual}
	_, stderr, _ := runOvhQuotaCommand(t, mock, false, "",
		"credentials", "ovh", "quotas", "request", quotaCredentialID, "--region", "DE1", "--dimension", "vcpus", "--limit", "128", "--yes")
	for _, fragment := range []string{"No tier OVHcloud allows", "1 of the tiers OVHcloud lists do not state a cores limit"} {
		if !strings.Contains(stderr, fragment) {
			t.Errorf("the preview does not carry %q:\n%s", fragment, stderr)
		}
	}
}
