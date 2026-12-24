package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

func TestDNSZonesListsEveryFamilyAndWarnsOnProviderErrors(t *testing.T) {
	mock := dnsFixture()
	mock.domainErrors = []client.DNSDomainError{{Provider: "cloudflare", Detail: "token expired"}}
	standardOutput, standardError, err := runDNS(t, mock, "", "dns", "zones")
	if err != nil {
		t.Fatalf("a provider error must not fail the listing: %v", err)
	}
	for _, want := range []string{"example.com", "acme.ankra.app", "production.acme.ankra.cc", "avura.example", "customer.example", "read_write", "EXTERNAL-DNS"} {
		if !strings.Contains(standardOutput, want) {
			t.Errorf("expected %q in the table, got: %s", want, standardOutput)
		}
	}
	if !strings.Contains(standardError, "Warning: could not read cloudflare zones: token expired") {
		t.Errorf("expected the provider error on stderr, got: %s", standardError)
	}
}

func TestDNSZonesFiltersByProviderAndCluster(t *testing.T) {
	standardOutput, _, err := runDNS(t, dnsFixture(), "", "dns", "zones", "--cluster", "production")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if !strings.Contains(standardOutput, "production.acme.ankra.cc") || strings.Contains(standardOutput, "example.com ") {
		t.Errorf("cluster filter output = %s", standardOutput)
	}
	standardOutput, _, err = runDNS(t, dnsFixture(), "", "dns", "zones", "--provider", "avura")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if !strings.Contains(standardOutput, "avura.example") || strings.Contains(standardOutput, "acme.ankra.app") {
		t.Errorf("provider filter output = %s", standardOutput)
	}
}

func TestDNSZonesJSONStaysParseable(t *testing.T) {
	mock := dnsFixture()
	mock.domainErrors = []client.DNSDomainError{{Provider: "avura", Detail: "unreachable"}}
	standardOutput, _, err := runDNS(t, mock, "", "dns", "zones", "-o", "json")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	var document client.DNSDomainsResult
	if decodeError := json.Unmarshal([]byte(standardOutput), &document); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, standardOutput)
	}
	if len(document.Items) != 5 || len(document.Errors) != 1 {
		t.Errorf("document = %+v", document)
	}
}

// An Ankra API that predates the overview answers 404; the user is told to
// update the platform, not shown a raw status.
func TestDNSZonesExplainsAnOlderPlatform(t *testing.T) {
	mock := dnsFixture()
	mock.listDomainsErr = client.ErrDNSOverviewNotServed
	_, _, err := runDNS(t, mock, "", "dns", "zones")
	if err == nil || !strings.Contains(err.Error(), "does not serve the DNS overview yet; update the platform") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "ankra org cloudflare") {
		t.Errorf("expected the older commands as the fallback, got: %v", err)
	}
}
