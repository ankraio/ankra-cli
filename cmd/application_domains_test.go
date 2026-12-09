package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

const domainsEnvironmentsPayload = `{
  "environments": [
    {
      "id": "env-production", "name": "production",
      "custom_domains": {
        "read_state": "ok", "certificates_read_state": "ok", "dns_read_state": "ok",
        "domains": [
          {"host": "app.example.com", "cluster_id": "cluster-1", "namespace": "web", "certificate": "ready",
           "dns": {"id": "dns-app", "state": "existing_record",
                   "message": "app.example.com already has an A record Ankra does not own, so Ankra left it.",
                   "is_managed": false, "provider": "cloudflare", "credential_name": "cloudflare-main", "zone": "example.com",
                   "existing_records": [{"id": "r1", "name": "app.example.com", "type": "A", "content": "192.0.2.10", "proxied": true, "ttl": 1}],
                   "desired_records": [
                     {"name": "app.example.com", "type": "CNAME", "content": "app.abc.ankra.cc", "proxied": false, "ttl": 1},
                     {"name": "_ankra-owner.app.example.com", "type": "TXT", "content": "heritage=ankra,owner=o1", "proxied": false, "ttl": 1}],
                   "take_over": {"is_available": true, "confirmation": "replace app.example.com"}}},
          {"host": "www.example.com", "cluster_id": "cluster-1", "namespace": "web", "certificate": "ready",
           "dns": {"id": "dns-www", "state": "managed", "message": "Ankra manages the DNS record of www.example.com in Cloudflare.",
                   "is_managed": true, "existing_records": [], "desired_records": [],
                   "take_over": {"is_available": false, "confirmation": "replace www.example.com"}}},
          {"host": "new.example.com", "cluster_id": "cluster-1", "namespace": "web", "certificate": "pending", "dns": null}
        ]
      }
    }
  ]
}`

const takenOverPayload = `{"id": "dns-app", "state": "taken_over",
  "message": "Ankra took over the DNS record of app.example.com in Cloudflare.", "is_managed": true,
  "existing_records": [], "desired_records": [], "take_over": {"is_available": false, "confirmation": "replace app.example.com"}}`

type applicationDomainsMock struct {
	takeOverError       error
	environmentsPayload string

	takeOverCalls        int
	takeOverDNSID        string
	takeOverConfirmation string
}

func (mock *applicationDomainsMock) GetApplicationEnvironments(context.Context, string) (json.RawMessage, error) {
	if mock.environmentsPayload != "" {
		return json.RawMessage(mock.environmentsPayload), nil
	}
	return json.RawMessage(domainsEnvironmentsPayload), nil
}

func (mock *applicationDomainsMock) TakeOverApplicationCustomDomainDNS(_ context.Context, _ string, dnsID string,
	confirmation string) (json.RawMessage, error) {
	mock.takeOverCalls++
	mock.takeOverDNSID = dnsID
	mock.takeOverConfirmation = confirmation
	if mock.takeOverError != nil {
		return nil, mock.takeOverError
	}
	return json.RawMessage(takenOverPayload), nil
}

func TestApplicationDomainsListsEachDomainsDNSStateAndSentence(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	output, executeError := runApplicationCommand(t, mockClient, "domains", testApplicationID)
	if executeError != nil {
		t.Fatalf("domains error = %v", executeError)
	}
	for _, expected := range []string{"DNS", "existing_record", "Ankra does not own", "managed",
		"new.example.com", "not decided yet"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output lacks %q:\n%s", expected, output)
		}
	}
	if mockClient.takeOverCalls != 0 {
		t.Errorf("listing took over %d domains", mockClient.takeOverCalls)
	}
}

func TestApplicationDomainsJSONIsOneEntryPerDomain(t *testing.T) {
	output, executeError := runApplicationCommand(t, &applicationDomainsMock{}, "domains", testApplicationID, "-o", "json")
	if executeError != nil {
		t.Fatalf("domains error = %v", executeError)
	}
	var entries []applicationDomainEntry
	if decodeError := json.Unmarshal([]byte(output), &entries); decodeError != nil {
		t.Fatalf("output is not a JSON array: %v\n%s", decodeError, output)
	}
	if len(entries) != 3 || entries[0].DNS == nil || entries[0].DNS.State != "existing_record" ||
		entries[0].EnvironmentName != "production" || entries[2].DNS != nil {
		t.Errorf("entries = %+v", entries)
	}
}

func TestApplicationDomainsOneDomainShowsRecordsAndTheExactCommand(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	output, executeError := runApplicationCommand(t, mockClient, "domains", testApplicationID, "APP.example.com.")
	if executeError != nil {
		t.Fatalf("domains error = %v", executeError)
	}
	for _, expected := range []string{"192.0.2.10", "Records Ankra would write", "app.abc.ankra.cc",
		"_ankra-owner.app.example.com",
		"--take-over --confirm 'replace app.example.com'"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output lacks %q:\n%s", expected, output)
		}
	}
	if mockClient.takeOverCalls != 0 {
		t.Errorf("showing a domain took it over")
	}
}

func TestApplicationDomainsTakeOverWithoutConfirmChangesNothing(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	output, executeError := runApplicationCommand(t, mockClient, "domains", testApplicationID, "app.example.com", "--take-over")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v (exit %d), want a usage error", executeError, exitCodeFor(executeError))
	}
	if mockClient.takeOverCalls != 0 {
		t.Fatalf("take-over sent without --confirm")
	}
	if !strings.Contains(output, "--confirm 'replace app.example.com'") {
		t.Errorf("output lacks the exact command:\n%s", output)
	}
}

func TestApplicationDomainsConfirmWithoutTakeOverIsRefused(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	_, executeError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "app.example.com", "--confirm", "replace app.example.com")
	if executeError == nil || exitCodeFor(executeError) != exitUsage || mockClient.takeOverCalls != 0 {
		t.Fatalf("error = %v, calls = %d", executeError, mockClient.takeOverCalls)
	}
}

func TestApplicationDomainsTakeOverSendsTheTextAsTyped(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	output, executeError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "app.example.com", "--take-over", "--confirm", "replace app.example.com")
	if executeError != nil {
		t.Fatalf("take-over error = %v", executeError)
	}
	if mockClient.takeOverCalls != 1 || mockClient.takeOverDNSID != "dns-app" ||
		mockClient.takeOverConfirmation != "replace app.example.com" {
		t.Fatalf("take-over = %+v", mockClient)
	}
	if !strings.Contains(output, "taken_over") || !strings.Contains(output, "Ankra took over") {
		t.Errorf("output = %s", output)
	}
}

func TestApplicationDomainsTakeOverMismatchPrintsThePlatformSentence(t *testing.T) {
	sentence := "The confirmation does not match. Type the exact text shown to take over the existing DNS records."
	refusal := client.NewUnexpectedResponseError(http.StatusUnprocessableEntity, sentence)
	refusal.ErrorCode = client.CustomDomainConfirmationMismatchErrorCode
	mockClient := &applicationDomainsMock{takeOverError: refusal}
	_, executeError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "app.example.com", "--take-over", "--confirm", "replace app.example")
	if executeError == nil || executeError.Error() != sentence || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
	}
	if mockClient.takeOverConfirmation != "replace app.example" {
		t.Errorf("confirmation sent = %q, want it as typed", mockClient.takeOverConfirmation)
	}
}

func TestApplicationDomainsTakeOverRefusedForAnotherOwner(t *testing.T) {
	sentence := "Another owner's ownership record is on this domain, so Ankra will not take it over."
	refusal := client.NewUnexpectedResponseError(http.StatusConflict, sentence)
	refusal.ErrorCode = client.CustomDomainForeignOwnerErrorCode
	_, executeError := runApplicationCommand(t, &applicationDomainsMock{takeOverError: refusal},
		"domains", testApplicationID, "app.example.com", "--take-over", "--confirm", "replace app.example.com")
	if executeError == nil || executeError.Error() != sentence || exitCodeFor(executeError) != exitError {
		t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
	}
}

func TestApplicationDomainsTakeOverNotOfferedIsRefusedBeforeSending(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	_, executeError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "www.example.com", "--take-over", "--confirm", "replace www.example.com")
	if executeError == nil || exitCodeFor(executeError) != exitBlocked || mockClient.takeOverCalls != 0 {
		t.Fatalf("error = %v (exit %d), calls = %d", executeError, exitCodeFor(executeError), mockClient.takeOverCalls)
	}
	if !strings.Contains(executeError.Error(), "Ankra manages the DNS record of www.example.com") {
		t.Errorf("error = %q, want the platform's sentence", executeError)
	}
}

func TestApplicationDomainsUnreadDNSStateIsMarkedAndBlocksTheTakeOver(t *testing.T) {
	unreadPayload := strings.Replace(domainsEnvironmentsPayload, `"dns_read_state": "ok"`, `"dns_read_state": "unknown"`, 1)
	mockClient := &applicationDomainsMock{environmentsPayload: unreadPayload}
	output, executeError := runApplicationCommand(t, mockClient, "domains", testApplicationID)
	if executeError != nil {
		t.Fatalf("domains error = %v", executeError)
	}
	if !strings.Contains(output, "existing_record (last known, not refreshed)") {
		t.Errorf("a stored state reads as current:\n%s", output)
	}
	detail, detailError := runApplicationCommand(t, mockClient, "domains", testApplicationID, "app.example.com")
	if detailError != nil {
		t.Fatalf("detail error = %v", detailError)
	}
	if !strings.Contains(detail, "could not read the current DNS state") || strings.Contains(detail, "--take-over") {
		t.Errorf("the detail does not carry the caveat, or still offers the take-over:\n%s", detail)
	}
	_, takeOverError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "app.example.com", "--take-over", "--confirm", "replace app.example.com")
	if takeOverError == nil || exitCodeFor(takeOverError) != exitBlocked || mockClient.takeOverCalls != 0 {
		t.Fatalf("error = %v (exit %d), calls = %d", takeOverError, exitCodeFor(takeOverError), mockClient.takeOverCalls)
	}
}

func TestApplicationDomainsTakeOverOfAnUndecidedDomainSendsNothing(t *testing.T) {
	mockClient := &applicationDomainsMock{}
	_, executeError := runApplicationCommand(t, mockClient,
		"domains", testApplicationID, "new.example.com", "--take-over", "--confirm", "replace new.example.com")
	if executeError == nil || mockClient.takeOverCalls != 0 {
		t.Fatalf("error = %v, calls = %d", executeError, mockClient.takeOverCalls)
	}
}

func TestApplicationDomainsUnknownDomainIsNotFound(t *testing.T) {
	_, executeError := runApplicationCommand(t, &applicationDomainsMock{}, "domains", testApplicationID, "missing.example.com")
	if exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
	}
	if errors.Is(executeError, errCancelled) {
		t.Fatalf("not found read as cancelled")
	}
}

func TestApplicationDomainsTakeOverNeedsADomain(t *testing.T) {
	_, executeError := runApplicationCommand(t, &applicationDomainsMock{}, "domains", testApplicationID, "--take-over")
	if exitCodeFor(executeError) != exitUsage {
		t.Fatalf("error = %v (exit %d)", executeError, exitCodeFor(executeError))
	}
}
