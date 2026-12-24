package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDNSRecordsRoutesACloudflareZoneToCloudflare(t *testing.T) {
	mock := dnsFixture()
	standardOutput, _, err := runDNS(t, mock, "", "dns", "records", "example.com")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.cloudflareListCalls) != 1 || mock.cloudflareListCalls[0] != "production|cf-zone-1||" {
		t.Errorf("cloudflare list calls = %v", mock.cloudflareListCalls)
	}
	for _, want := range []string{"app.example.com", "ankra", "external", "PROXY", "Auto"} {
		if !strings.Contains(standardOutput, want) {
			t.Errorf("expected %q, got: %s", want, standardOutput)
		}
	}
}

func TestDNSRecordsRoutesTheOrganisationZoneAndShowsTheSource(t *testing.T) {
	mock := dnsFixture()
	standardOutput, _, err := runDNS(t, mock, "", "dns", "records", "acme.ankra.app")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.cloudflareListCalls) != 0 {
		t.Errorf("an Ankra zone was routed to Cloudflare")
	}
	if !strings.Contains(standardOutput, "chat.acme.ankra.app") || !strings.Contains(standardOutput, "external-dns") {
		t.Errorf("output = %s", standardOutput)
	}
}

func TestDNSRecordsFollowsTheClusterZoneCursorAndNamesTheOwner(t *testing.T) {
	mock := dnsFixture()
	standardOutput, _, err := runDNS(t, mock, "", "dns", "records", "production.acme.ankra.cc")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if strings.Join(mock.clusterCursors, ",") != ",page-2" {
		t.Errorf("cursors = %v, want the first page then page-2", mock.clusterCursors)
	}
	if !strings.Contains(standardOutput, "external-dns (abc123)") || !strings.Contains(standardOutput, "system") {
		t.Errorf("output = %s", standardOutput)
	}
}

func TestDNSRecordsRoutesAnAvuraZoneByItsDomainID(t *testing.T) {
	mock := dnsFixture()
	standardOutput, _, err := runDNS(t, mock, "", "dns", "records", "avura.example")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.avuraRecordDomainCalls) != 1 || mock.avuraRecordDomainCalls[0] != "avura-domain-1" {
		t.Errorf("avura calls = %v", mock.avuraRecordDomainCalls)
	}
	if !strings.Contains(standardOutput, "app.avura.example") {
		t.Errorf("output = %s", standardOutput)
	}
}

func TestDNSRecordsRefusesACustomZoneNamingTheCredential(t *testing.T) {
	_, _, err := runDNS(t, dnsFixture(), "", "dns", "records", "customer.example")
	if err == nil {
		t.Fatal("expected a refusal for a custom zone")
	}
	if !strings.Contains(err.Error(), `credential "route53-prod"`) || !strings.Contains(err.Error(), "ankra dns verify customer.example") {
		t.Errorf("err = %v", err)
	}
	if code := exitCodeFor(err); code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
}

func TestDNSRecordsUnknownZoneIsNotFound(t *testing.T) {
	_, _, err := runDNS(t, dnsFixture(), "", "dns", "records", "nowhere.example")
	if exitCodeFor(err) != exitNotFound {
		t.Fatalf("err = %v, want exit %d", err, exitNotFound)
	}
}

func TestDNSRecordsJSONCarriesTheZoneAndOwners(t *testing.T) {
	standardOutput, _, err := runDNS(t, dnsFixture(), "", "dns", "records", "production.acme.ankra.cc", "-o", "json", "--type", "a")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	var document dnsRecordsDocument
	if decodeError := json.Unmarshal([]byte(standardOutput), &document); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, standardOutput)
	}
	if document.Zone != "production.acme.ankra.cc" || document.ClusterName != "production" || len(document.Items) != 1 {
		t.Fatalf("document = %+v", document)
	}
	if document.Items[0].Owner != "external-dns" || document.Items[0].OwnerID != "abc123" {
		t.Errorf("record = %+v", document.Items[0])
	}
}
