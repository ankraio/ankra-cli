package cmd

import (
	"strings"
	"testing"
)

func TestDNSDeleteDeclinedExitsCancelled(t *testing.T) {
	mock := dnsFixture()
	_, standardError, err := runDNS(t, mock, "n\n", "dns", "delete", "example.com", "app.example.com")
	if exitCodeFor(err) != exitCancelled {
		t.Fatalf("err = %v, want exit %d", err, exitCancelled)
	}
	if len(mock.cloudflareDeleteCalls) != 0 {
		t.Error("a declined delete was sent")
	}
	if !strings.Contains(standardError, "Delete A app.example.com -> 203.0.113.10 from example.com") {
		t.Errorf("prompt = %s", standardError)
	}
}

func TestDNSDeleteWithYesRoutesAnAvuraRecord(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "delete", "avura.example", "app", "--yes")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.avuraDeleteCalls) != 1 || mock.avuraDeleteCalls[0] != "avura-domain-1/avura-record-1" {
		t.Errorf("deletes = %v", mock.avuraDeleteCalls)
	}
}

func TestDNSDeleteRefusesARecordExternalDNSOwns(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "delete", "acme.ankra.app", "org-2", "--yes")
	if err == nil || !strings.Contains(err.Error(), "published by external-dns") {
		t.Fatalf("err = %v", err)
	}
	if len(mock.organisationDeletes) != 0 {
		t.Error("an external-dns record was deleted")
	}
}

func TestDNSDeleteRefusesAClusterZone(t *testing.T) {
	_, _, err := runDNS(t, dnsFixture(), "", "dns", "delete", "production.acme.ankra.cc", "c-1", "--yes")
	if err == nil || !strings.Contains(err.Error(), "Ingress or Service") {
		t.Fatalf("err = %v", err)
	}
}
