package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func verificationFixture() *dnsGroupMock {
	mock := dnsFixture()
	mock.verification = []client.CustomDNSZoneVerification{
		{
			Zone: "customer.example", CredentialName: "route53-prod", Scope: "organisation", Verdict: "misconfigured",
			Checks: []client.CustomDNSZoneCheck{
				{Check: "credential", State: "passed"},
				{
					Check: "published_hostnames", State: "failed", Observed: "1 of 2 resolve", Expected: "every hostname resolves",
					Hostnames: []client.CustomDNSHostnameProbe{{
						Hostname: "api.customer.example", State: "unresolved",
						RequiredRecord: &client.CustomDNSRequiredRecord{Name: "api.customer.example", Type: "A", Value: "203.0.113.5"},
					}},
				},
			},
		},
		{Zone: "other.example", CredentialName: "cf", Scope: "cluster", ClusterName: "staging", Verdict: "verified"},
	}
	return mock
}

func TestDNSVerifyShowsTheFailingCheckAndTheRecordToCreate(t *testing.T) {
	standardOutput, _, err := runDNS(t, verificationFixture(), "", "dns", "verify")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	for _, want := range []string{
		"customer.example: misconfigured", "published_hostnames failed", "create: api.customer.example A 203.0.113.5",
		"other.example: verified (cluster staging",
	} {
		if !strings.Contains(standardOutput, want) {
			t.Errorf("expected %q, got: %s", want, standardOutput)
		}
	}
	if strings.Contains(standardOutput, "credential passed") {
		t.Errorf("a passing check was listed: %s", standardOutput)
	}
}

func TestDNSVerifyNarrowsToOneZoneAsJSON(t *testing.T) {
	standardOutput, _, err := runDNS(t, verificationFixture(), "", "dns", "verify", "other.example", "-o", "json")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	var document client.CustomDNSZoneVerificationResult
	if decodeError := json.Unmarshal([]byte(standardOutput), &document); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, standardOutput)
	}
	if len(document.Zones) != 1 || document.Zones[0].Zone != "other.example" {
		t.Errorf("document = %+v", document)
	}
}

func TestDNSVerifyUnknownZoneIsNotFound(t *testing.T) {
	_, _, err := runDNS(t, verificationFixture(), "", "dns", "verify", "nowhere.example")
	if exitCodeFor(err) != exitNotFound {
		t.Fatalf("err = %v, want exit %d", err, exitNotFound)
	}
}
