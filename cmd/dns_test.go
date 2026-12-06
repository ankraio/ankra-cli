package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/pflag"
)

// dnsGroupMock serves the DNS overview and every record family `ankra dns` routes
// to, and records the writes so tests can assert which family was called.
type dnsGroupMock struct {
	domains        []client.DNSDomain
	domainErrors   []client.DNSDomainError
	listDomainsErr error

	clusterPages   map[string]*client.ClusterDNSZoneRecordsPage
	clusterCursors []string

	avuraDomains []client.AvuraDomain
	avuraRecords []client.AvuraRecord

	organisationRecords []client.DnsRecord
	cloudflareRecords   []client.CloudflareRecord
	verification        []client.CustomDNSZoneVerification

	cloudflareListCalls    []string
	cloudflareCreateCalls  []client.CreateCloudflareRecordInput
	cloudflareUpdateCalls  []string
	cloudflareDeleteCalls  []string
	organisationCreates    []string
	organisationUpdates    []string
	organisationDeletes    []string
	avuraCreateCalls       []client.CreateAvuraRecordInput
	avuraUpdateCalls       []string
	avuraDeleteCalls       []string
	avuraRecordDomainCalls []string
}

func (m *dnsGroupMock) ListDNSDomains(ctx context.Context) (*client.DNSDomainsResult, error) {
	if m.listDomainsErr != nil {
		return nil, m.listDomainsErr
	}
	return &client.DNSDomainsResult{Items: m.domains, Errors: m.domainErrors}, nil
}

func (m *dnsGroupMock) ListClusterDNSZoneRecords(ctx context.Context, clusterID, cursor string) (*client.ClusterDNSZoneRecordsPage, error) {
	m.clusterCursors = append(m.clusterCursors, cursor)
	page, ok := m.clusterPages[cursor]
	if !ok {
		return &client.ClusterDNSZoneRecordsPage{}, nil
	}
	return page, nil
}

func (m *dnsGroupMock) ListAvuraDomains(ctx context.Context) (*client.AvuraDomainsResult, error) {
	return &client.AvuraDomainsResult{Items: m.avuraDomains}, nil
}

func (m *dnsGroupMock) ListAvuraRecords(ctx context.Context, domainID string) (*client.AvuraRecordsResult, error) {
	m.avuraRecordDomainCalls = append(m.avuraRecordDomainCalls, domainID)
	return &client.AvuraRecordsResult{Items: m.avuraRecords}, nil
}

func (m *dnsGroupMock) CreateAvuraRecord(ctx context.Context, domainID string, input client.CreateAvuraRecordInput) (*client.AvuraRecord, error) {
	m.avuraCreateCalls = append(m.avuraCreateCalls, input)
	return &client.AvuraRecord{ID: "avura-new", Name: input.Name, RecordType: input.RecordType, Content: input.Content}, nil
}

func (m *dnsGroupMock) UpdateAvuraRecord(ctx context.Context, domainID, recordID, content string, ttl *int) (*client.AvuraRecord, error) {
	m.avuraUpdateCalls = append(m.avuraUpdateCalls, recordID)
	return &client.AvuraRecord{ID: recordID, Name: "app.avura.example", RecordType: "A", Content: content}, nil
}

func (m *dnsGroupMock) DeleteAvuraRecord(ctx context.Context, domainID, recordID string) error {
	m.avuraDeleteCalls = append(m.avuraDeleteCalls, domainID+"/"+recordID)
	return nil
}

func (m *dnsGroupMock) VerifyOrganisationCustomDNSZones(ctx context.Context) (*client.CustomDNSZoneVerificationResult, error) {
	return &client.CustomDNSZoneVerificationResult{Zones: m.verification}, nil
}

func (m *dnsGroupMock) ListOrganisationDnsRecords(ctx context.Context) (*client.DnsRecordsListResult, error) {
	return &client.DnsRecordsListResult{Items: m.organisationRecords}, nil
}

func (m *dnsGroupMock) CreateOrganisationDnsRecord(ctx context.Context, name, recordType, content string, ttl *int) (*client.DnsRecord, error) {
	m.organisationCreates = append(m.organisationCreates, name)
	return &client.DnsRecord{ID: "org-new", Name: name, RecordType: recordType, Content: content, State: "pending"}, nil
}

func (m *dnsGroupMock) UpdateOrganisationDnsRecord(ctx context.Context, recordID, content string, ttl *int) (*client.DnsRecord, error) {
	m.organisationUpdates = append(m.organisationUpdates, recordID)
	return &client.DnsRecord{ID: recordID, Name: "chat.acme.ankra.app", RecordType: "CNAME", Content: content, State: "pending"}, nil
}

func (m *dnsGroupMock) DeleteOrganisationDnsRecord(ctx context.Context, recordID string) error {
	m.organisationDeletes = append(m.organisationDeletes, recordID)
	return nil
}

func (m *dnsGroupMock) ListCloudflareDomains(ctx context.Context, credentialName, domainName string) (*client.CloudflareDomainsListResult, error) {
	return &client.CloudflareDomainsListResult{Items: []client.CloudflareDomain{{ID: "cf-zone-1", Name: "example.com"}}}, nil
}

func (m *dnsGroupMock) ListCloudflareRecords(ctx context.Context, credentialName, domainID, nameFilter, typeFilter string) (*client.CloudflareRecordsListResult, error) {
	m.cloudflareListCalls = append(m.cloudflareListCalls, credentialName+"|"+domainID+"|"+nameFilter+"|"+typeFilter)
	var matched []client.CloudflareRecord
	for _, record := range m.cloudflareRecords {
		if nameFilter != "" && !strings.EqualFold(record.Name, nameFilter) {
			continue
		}
		matched = append(matched, record)
	}
	return &client.CloudflareRecordsListResult{Items: matched}, nil
}

func (m *dnsGroupMock) CreateCloudflareRecord(ctx context.Context, credentialName, domainID string, input client.CreateCloudflareRecordInput) (*client.CloudflareRecord, error) {
	m.cloudflareCreateCalls = append(m.cloudflareCreateCalls, input)
	return &client.CloudflareRecord{ID: "cf-new", Name: input.Name, RecordType: input.RecordType, Content: input.Content}, nil
}

func (m *dnsGroupMock) UpdateCloudflareRecord(ctx context.Context, credentialName, domainID, recordID string, input client.UpdateCloudflareRecordInput) (*client.CloudflareRecord, error) {
	m.cloudflareUpdateCalls = append(m.cloudflareUpdateCalls, recordID)
	return &client.CloudflareRecord{ID: recordID, Name: "app.example.com", RecordType: "A", Content: input.Content}, nil
}

func (m *dnsGroupMock) DeleteCloudflareRecord(ctx context.Context, credentialName, domainID, recordID string) error {
	m.cloudflareDeleteCalls = append(m.cloudflareDeleteCalls, recordID)
	return nil
}

// dnsFixture reaches one zone of every family.
func dnsFixture() *dnsGroupMock {
	return &dnsGroupMock{
		domains: []client.DNSDomain{
			{
				Name: "example.com", Provider: client.DNSProviderCloudflare, Scope: client.DNSScopeOrganisation,
				CredentialName: textPointer("production"), ZoneID: textPointer("cf-zone-1"),
				State: "active", RecordAccess: client.DNSRecordAccessReadWrite,
			},
			{
				Name: "acme.ankra.app", Provider: client.DNSProviderAnkraCloud, Scope: client.DNSScopeOrganisation,
				State: "active", RecordAccess: client.DNSRecordAccessReadWrite,
			},
			{
				Name: "production.acme.ankra.cc", Provider: client.DNSProviderAnkra, Scope: client.DNSScopeCluster,
				ClusterID: textPointer("cluster-1"), ClusterName: textPointer("production"),
				State: "active", RecordAccess: client.DNSRecordAccessRead, ExternalDNS: true,
			},
			{
				Name: "avura.example", Provider: client.DNSProviderAvura, Scope: client.DNSScopeOrganisation,
				ZoneID: textPointer("avura-zone-9"), State: "active", RecordAccess: client.DNSRecordAccessReadWrite,
			},
			{
				Name: "customer.example", Provider: client.DNSProviderCustom, Scope: client.DNSScopeOrganisation,
				CredentialName: textPointer("route53-prod"), State: "active", RecordAccess: client.DNSRecordAccessNone,
				ExternalDNS: true,
			},
		},
		clusterPages: map[string]*client.ClusterDNSZoneRecordsPage{
			"": {
				FQDN: "production.acme.ankra.cc", Provider: "ankra",
				Items: []client.ClusterDNSZoneRecord{{
					ID: textPointer("c-1"), Name: "api.production.acme.ankra.cc", RecordType: "A",
					Content: "203.0.113.5", TTL: 300, Source: "external-dns", Owner: textPointer("abc123"),
				}},
				NextCursor: textPointer("page-2"),
			},
			"page-2": {
				Items: []client.ClusterDNSZoneRecord{{
					Name: "production.acme.ankra.cc", RecordType: "NS", Content: "ns1.ankra.cc", TTL: 3600, Source: "system",
				}},
			},
		},
		avuraDomains: []client.AvuraDomain{{ID: "avura-domain-1", Name: "avura.example", ZoneID: "avura-zone-9"}},
		avuraRecords: []client.AvuraRecord{{ID: "avura-record-1", Name: "app.avura.example", RecordType: "A", Content: "198.51.100.1"}},
		organisationRecords: []client.DnsRecord{
			{ID: "org-1", Name: "chat.acme.ankra.app", RecordType: "CNAME", Content: "lb.example.net", State: "active", Source: "user"},
			{ID: "org-2", Name: "web.acme.ankra.app", RecordType: "A", Content: "203.0.113.9", State: "active", Source: "external-dns"},
		},
		cloudflareRecords: []client.CloudflareRecord{
			{ID: "cf-1", Name: "app.example.com", RecordType: "A", Content: "203.0.113.10", TTL: 300, ManagedBy: "ankra"},
			{ID: "cf-2", Name: "legacy.example.com", RecordType: "A", Content: "198.51.100.7", IsTTLAutomatic: true, ManagedBy: "external"},
		},
	}
}

func resetDNSFlags(t *testing.T) {
	t.Helper()
	for _, flagged := range []interface{ Flags() *pflag.FlagSet }{
		dnsZonesCmd, dnsRecordsCmd, dnsAddCmd, dnsUpdateCmd, dnsDeleteCmd, dnsVerifyCmd,
	} {
		flagged.Flags().VisitAll(func(flag *pflag.Flag) {
			_ = flag.Value.Set(flag.DefValue)
			flag.Changed = false
		})
	}
}

// runDNS runs `ankra <args>` against mock and returns stdout and stderr
// separately, so tests can check that stdout stays parseable.
func runDNS(t *testing.T, mock any, stdin string, args ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, mock)
	resetDNSFlags(t)
	standardOutput := new(bytes.Buffer)
	standardError := new(bytes.Buffer)
	rootCmd.SetOut(standardOutput)
	rootCmd.SetErr(standardError)
	rootCmd.SetIn(strings.NewReader(stdin))
	rootCmd.SetArgs(args)
	executeError := rootCmd.Execute()
	return standardOutput.String(), standardError.String(), executeError
}

func TestDNSFamilyForRoutesEveryProvider(t *testing.T) {
	for _, testCase := range []struct {
		zone client.DNSDomain
		want dnsZoneFamily
	}{
		{client.DNSDomain{Provider: client.DNSProviderCloudflare, Scope: client.DNSScopeOrganisation}, dnsFamilyCloudflare},
		{client.DNSDomain{Provider: client.DNSProviderAnkra, Scope: client.DNSScopeOrganisation}, dnsFamilyOrganisationZone},
		{client.DNSDomain{Provider: client.DNSProviderAnkraCloud, Scope: client.DNSScopeOrganisation}, dnsFamilyOrganisationZone},
		{client.DNSDomain{Provider: client.DNSProviderAnkra, Scope: client.DNSScopeCluster}, dnsFamilyClusterZone},
		{client.DNSDomain{Provider: client.DNSProviderAvura, Scope: client.DNSScopeCluster}, dnsFamilyClusterZone},
		{client.DNSDomain{Provider: client.DNSProviderAvura, Scope: client.DNSScopeOrganisation}, dnsFamilyAvura},
		{client.DNSDomain{Provider: client.DNSProviderCustom, Scope: client.DNSScopeCluster}, dnsFamilyCustom},
		{client.DNSDomain{Provider: "route53", Scope: client.DNSScopeOrganisation}, dnsFamilyUnknown},
	} {
		if got := dnsFamilyFor(testCase.zone); got != testCase.want {
			t.Errorf("dnsFamilyFor(%s/%s) = %d, want %d", testCase.zone.Provider, testCase.zone.Scope, got, testCase.want)
		}
	}
}

func TestDNSIsATopLevelCommand(t *testing.T) {
	for _, command := range rootCmd.Commands() {
		if command.Name() == "dns" {
			return
		}
	}
	t.Fatal("'ankra dns' is not registered at the top level")
}

// The older commands print a pointer to `ankra dns` on stderr, never stdout.
func TestOrgCloudflareHintsAtTheDNSGroupOnStderr(t *testing.T) {
	mock := &cloudflareMock{}
	resetOrgCloudflareFlags(t)
	standardOutput, standardError, err := runDNS(t, mock, "", "org", "cloudflare", "credentials", "-o", "json")
	if err != nil {
		t.Fatalf("execute failed: %v\nstderr: %s", err, standardError)
	}
	if !strings.Contains(standardError, "'ankra dns'") {
		t.Errorf("expected the hint on stderr, got: %s", standardError)
	}
	if strings.Contains(standardOutput, "ankra dns") {
		t.Errorf("the hint leaked into stdout: %s", standardOutput)
	}
}
