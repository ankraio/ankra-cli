package cmd

import (
	"strings"
	"testing"
)

func TestDNSAddRoutesACloudflareZoneToCloudflare(t *testing.T) {
	mock := dnsFixture()
	standardOutput, _, err := runDNS(t, mock, "", "dns", "add", "example.com", "www", "cname", "app.example.com",
		"--proxied", "--comment", "front door")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.cloudflareCreateCalls) != 1 {
		t.Fatalf("cloudflare creates = %d, want 1", len(mock.cloudflareCreateCalls))
	}
	created := mock.cloudflareCreateCalls[0]
	if created.Name != "www" || created.RecordType != "CNAME" || created.Proxied == nil || !*created.Proxied || created.Comment != "front door" {
		t.Errorf("create = %+v", created)
	}
	if !strings.Contains(standardOutput, "created in example.com (cloudflare)") {
		t.Errorf("output = %s", standardOutput)
	}
}

// Cloudflare refuses a comment over 100 characters; the CLI refuses it first,
// before anything is sent.
func TestDNSAddRefusesACloudflareCommentOverTheLimit(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "example.com", "app", "A", "203.0.113.10",
		"--comment", strings.Repeat("x", 101))
	if err == nil || !strings.Contains(err.Error(), "at most 100") {
		t.Fatalf("err = %v", err)
	}
	if exitCodeFor(err) != exitUsage || len(mock.cloudflareCreateCalls) != 0 {
		t.Errorf("exit = %d, creates = %d", exitCodeFor(err), len(mock.cloudflareCreateCalls))
	}
}

func TestDNSAddRefusesAProxyOnARecordTypeCloudflareCannotProxy(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "example.com", "@", "TXT", "v=spf1 -all", "--proxied")
	if err == nil || !strings.Contains(err.Error(), "only A, AAAA and CNAME") {
		t.Fatalf("err = %v", err)
	}
	if len(mock.cloudflareCreateCalls) != 0 {
		t.Error("a refused record was sent")
	}
}

func TestDNSAddRefusesATTLOutOfRange(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "acme.ankra.app", "chat", "CNAME", "lb.example.net", "--ttl", "10")
	if err == nil || !strings.Contains(err.Error(), "30 to 86400") {
		t.Fatalf("err = %v", err)
	}
	if len(mock.organisationCreates) != 0 {
		t.Error("a refused record was sent")
	}
}

func TestDNSAddRoutesTheOrganisationZoneWithTheLabel(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "acme.ankra.app", "chat.acme.ankra.app", "CNAME", "lb.example.net")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.organisationCreates) != 1 || mock.organisationCreates[0] != "chat" {
		t.Errorf("organisation creates = %v, want the label chat", mock.organisationCreates)
	}
}

func TestDNSAddRefusesCloudflareSettingsOnAnotherProvider(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "acme.ankra.app", "chat", "CNAME", "lb.example.net", "--comment", "x")
	if err == nil || !strings.Contains(err.Error(), "--comment is a Cloudflare setting") {
		t.Fatalf("err = %v", err)
	}
}

func TestDNSAddRoutesAnAvuraZone(t *testing.T) {
	mock := dnsFixture()
	_, _, err := runDNS(t, mock, "", "dns", "add", "avura.example", "api", "A", "198.51.100.2", "--ttl", "600")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(mock.avuraCreateCalls) != 1 || mock.avuraCreateCalls[0].TTL == nil || *mock.avuraCreateCalls[0].TTL != 600 {
		t.Errorf("avura creates = %+v", mock.avuraCreateCalls)
	}
}

func TestDNSAddRefusesAClusterZonePointingAtTheIngress(t *testing.T) {
	_, _, err := runDNS(t, dnsFixture(), "", "dns", "add", "production.acme.ankra.cc", "api", "A", "203.0.113.5")
	if err == nil || !strings.Contains(err.Error(), "external-dns publishes its records") ||
		!strings.Contains(err.Error(), "Ingress or Service") {
		t.Fatalf("err = %v", err)
	}
	if exitCodeFor(err) != exitUsage {
		t.Errorf("exit = %d", exitCodeFor(err))
	}
}

func TestDNSAddRefusesACustomZone(t *testing.T) {
	_, _, err := runDNS(t, dnsFixture(), "", "dns", "add", "customer.example", "api", "A", "203.0.113.5")
	if err == nil || !strings.Contains(err.Error(), "your own DNS account") {
		t.Fatalf("err = %v", err)
	}
}
