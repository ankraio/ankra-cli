package cmd

import (
	"strings"
	"testing"
)

func TestDNSUpdateRefusesARecordExternalDNSOwns(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "update", "acme.ankra.app", "web", "203.0.113.99")
	if err == nil || !strings.Contains(err.Error(), "published by external-dns") ||
		!strings.Contains(err.Error(), "change the Ingress/Service instead") {
		t.Fatalf("err = %v", err)
	}
	if len(mock.organisationUpdates) != 0 {
		t.Error("an external-dns record was updated")
	}
}

func TestDNSUpdateResolvesAnOrganisationRecordByName(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "update", "acme.ankra.app", "chat", "lb2.example.net")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.organisationUpdates) != 1 || mock.organisationUpdates[0] != "org-1" {
		t.Errorf("updates = %v", mock.organisationUpdates)
	}
}

func TestDNSUpdateRoutesACloudflareRecord(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "update", "example.com", "app.example.com", "203.0.113.11")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.cloudflareUpdateCalls) != 1 || mock.cloudflareUpdateCalls[0] != "cf-1" {
		t.Errorf("updates = %v", mock.cloudflareUpdateCalls)
	}
}

func TestDNSUpdateRoutesAnAvuraRecordByID(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "update", "avura.example", "avura-record-1", "198.51.100.3")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.avuraUpdateCalls) != 1 || mock.avuraUpdateCalls[0] != "avura-record-1" {
		t.Errorf("updates = %v", mock.avuraUpdateCalls)
	}
}
