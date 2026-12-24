package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

type securityMock struct {
	overview        *client.SecurityOverview
	findings        *client.SecurityFindingList
	findingsOptions *client.SecurityFindingsOptions
	detail          *client.SecurityFindingDetail
	advisory        *client.SecurityAdvisory
	clusters        *client.SecurityClusterList
}

func (m *securityMock) GetSecurityOverview(client.SecurityOverviewOptions) (*client.SecurityOverview, error) {
	return m.overview, nil
}

func (m *securityMock) ListSecurityFindings(options client.SecurityFindingsOptions) (*client.SecurityFindingList, error) {
	m.findingsOptions = &options
	return m.findings, nil
}

func (m *securityMock) GetSecurityFinding(string) (*client.SecurityFindingDetail, error) {
	return m.detail, nil
}

func (m *securityMock) GetSecurityAdvisory(string) (*client.SecurityAdvisory, error) {
	return m.advisory, nil
}

func (m *securityMock) ListSecurityClusters(client.SecurityClustersOptions) (*client.SecurityClusterList, error) {
	return m.clusters, nil
}

func securityCommandTree() []*cobra.Command {
	return []*cobra.Command{
		securityOverviewCmd, securityFindingsCmd, securityFindingCmd, securityAdvisoryCmd, securityClustersCmd,
		securityNamespacesCmd, securityPodsCmd, securitySbomCmd, securitySbomImagesCmd, securitySbomImageCmd,
		securityWorkloadsCmd, securityDispositionsCmd, securityDispositionsPreviewCmd, securityDispositionsCreateCmd,
		securityDispositionsUpdateCmd, securityDispositionsRevokeCmd, securityComplianceCmd,
		securityComplianceFrameworksCmd, securityComplianceFrameworksEnableCmd, securityComplianceFrameworksDisableCmd,
		securityComplianceFrameworkReportCmd, securityComplianceExportCmd, securityBenchmarksCmd,
		securityBenchmarksResourcesCmd, securityViolationsCmd, securityNetworkExposureCmd, securityPolicyModeCmd,
		securityEnableBaselineCmd, securityAddonCmd,
		securityStacksCmd, securityStackCmd, securityPodCmd, securityAccessCmd,
		securityHistoryCmd, securityReportScheduleCmd, securityReportScheduleSetCmd, securityReportScheduleSendCmd,
		securityFixCandidatesCmd, securityImagesCmd, securityImagesDeclaredCmd,
		securityFixPerformanceCmd, securitySettingsCmd, securitySettingsGetCmd, securitySettingsSetCmd,
	}
}

func runSecurityCommand(t *testing.T, mock any, args ...string) (string, error) {
	t.Helper()
	withTempHome(t)
	setMockClient(t, mock)
	stdout := new(bytes.Buffer)
	rootCmd.SetOut(stdout)
	rootCmd.SetErr(new(bytes.Buffer))
	rootCmd.SetArgs(args)
	t.Cleanup(func() { resetTreeFlags(t, securityCommandTree()...) })
	executeError := rootCmd.Execute()
	return stdout.String(), executeError
}

func securityFloatPointer(value float64) *float64 { return &value }

func exploitedFinding() client.SecurityFinding {
	return client.SecurityFinding{
		ID:                 "632d93d6-f07b-4618-ad37-ae453409e928",
		Provider:           "trivy_operator",
		CVEID:              "CVE-2025-24813",
		PackageType:        "maven",
		PackageName:        "org.apache.tomcat.embed:tomcat-embed-core",
		Severity:           "CRITICAL",
		FirstSeenAt:        "2026-08-01T00:00:00Z",
		LastSeenAt:         "2026-08-28T20:00:00Z",
		Occurrences:        4,
		AffectedClusters:   1,
		AffectedWorkloads:  4,
		FixableOccurrences: 4,
		DispositionCounts:  client.SecurityDispositionCounts{Open: 4},
		SecurityExploitIntelligence: client.SecurityExploitIntelligence{
			KnownExploited:       true,
			KevDateAdded:         stringPointer("2025-04-01"),
			KevDueDate:           stringPointer("2025-04-22"),
			KevRansomwareUse:     true,
			EPSSScore:            securityFloatPointer(0.997),
			EPSSPercentile:       securityFloatPointer(0.999),
			KevVendorProject:     stringPointer("Apache"),
			KevProduct:           stringPointer("Tomcat"),
			KevVulnerabilityName: stringPointer("Apache Tomcat Path Equivalence Vulnerability"),
			KevRequiredAction:    stringPointer("Apply mitigations per vendor instructions."),
		},
	}
}

func TestSecurityFindingsDefaultsToActionableExploitabilityAndMapsFlags(t *testing.T) {
	mock := &securityMock{findings: &client.SecurityFindingList{
		Result:       []client.SecurityFinding{exploitedFinding()},
		Pagination:   client.SecurityPagination{Page: 1, PageSize: 25, TotalPages: 1, TotalCount: 1},
		Facets:       client.SecurityFindingFacets{Exploited: []client.SecurityFacetCount{{Value: "known_exploited", Count: 22}}},
		Intelligence: client.SecurityIntelligenceStatus{KevSyncedAt: stringPointer("2026-08-28T20:13:11Z"), KevListed: 1685},
	}}

	output, executeError := runSecurityCommand(t, mock, "security", "findings")
	if executeError != nil {
		t.Fatalf("security findings failed: %v", executeError)
	}
	options := mock.findingsOptions
	if options == nil || options.Sort != "exploitability" || options.Order != "desc" ||
		strings.Join(options.Statuses, ",") != "open,acknowledged" || options.KnownExploited != nil || options.Fixable != nil {
		t.Fatalf("default options = %+v", options)
	}
	for _, expected := range []string{"CVE-2025-24813", "KEV", "deadline passed 2025-04-22", "ransomware", "EPSS 100% (top 1%)",
		"22 findings are on CISA's Known Exploited Vulnerabilities catalog"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}

	_, executeError = runSecurityCommand(t, mock, "security", "findings",
		"--known-exploited", "--severity", "critical,high", "--status", "any", "--fixable", "false",
		"--sort", "epss", "--order", "asc", "--page", "3", "--page-size", "50", "--search", "tomcat", "--namespace", "shop")
	if executeError != nil {
		t.Fatalf("security findings with flags failed: %v", executeError)
	}
	options = mock.findingsOptions
	if options.KnownExploited == nil || !*options.KnownExploited || options.Fixable == nil || *options.Fixable ||
		options.Statuses != nil || strings.Join(options.Severities, ",") != "critical,high" ||
		options.Sort != "epss" || options.Order != "asc" || options.Page != 3 || options.PageSize != 50 ||
		options.Search != "tomcat" || options.Namespace != "shop" {
		t.Fatalf("mapped options = %+v", options)
	}
}

func TestSecurityFindingsRejectsAnUnknownFixableValue(t *testing.T) {
	mock := &securityMock{findings: &client.SecurityFindingList{}}
	_, executeError := runSecurityCommand(t, mock, "security", "findings", "--fixable", "maybe")
	if executeError == nil || !strings.Contains(executeError.Error(), "--fixable must be true, false or any") {
		t.Fatalf("expected a usage error, got %v", executeError)
	}
	if exitCodeFor(executeError) != exitUsage {
		t.Fatalf("expected exit code %d, got %d", exitUsage, exitCodeFor(executeError))
	}
}

func TestSecurityFindingsStructuredOutputIsTheApiDocument(t *testing.T) {
	mock := &securityMock{findings: &client.SecurityFindingList{
		Result:     []client.SecurityFinding{exploitedFinding()},
		Pagination: client.SecurityPagination{Page: 1, PageSize: 25, TotalPages: 1, TotalCount: 1},
	}}
	output, executeError := runSecurityCommand(t, mock, "security", "findings", "-o", "json")
	if executeError != nil {
		t.Fatalf("security findings -o json failed: %v", executeError)
	}
	var decoded map[string]any
	if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
		t.Fatalf("output is not JSON: %v\n%s", unmarshalError, output)
	}
	first := decoded["result"].([]any)[0].(map[string]any)
	if first["known_exploited"] != true || first["kev_due_date"] != "2025-04-22" ||
		first["kev_required_action"] != "Apply mitigations per vendor instructions." || first["epss_score"] != 0.997 {
		t.Fatalf("structured row lacks the exploit intelligence: %+v", first)
	}
}

func TestSecurityOverviewNeverReadsAnUnsyncedCatalogAsClean(t *testing.T) {
	synced := &client.SecurityOverview{
		Totals:                   client.SecurityTotals{Observed: 10, Actionable: 8},
		KnownExploited:           91,
		KnownExploitedFindings:   22,
		KnownExploitedOverdue:    21,
		KnownExploitedRansomware: 0,
		Intelligence:             client.SecurityIntelligenceStatus{KevSyncedAt: stringPointer("2026-08-28T20:13:11Z"), KevListed: 1685},
		Coverage:                 client.SecurityCoverage{TotalClusters: 27, FreshClusters: 11, StaleClusters: 1, UnscannedClusters: 15},
		Scanner:                  client.SecurityScanner{Status: "degraded"},
	}
	output, executeError := runSecurityCommand(t, &securityMock{overview: synced}, "security", "overview")
	if executeError != nil {
		t.Fatalf("security overview failed: %v", executeError)
	}
	for _, expected := range []string{"22 vulnerabilities in this fleet are being exploited in the wild",
		"21 past CISA's remediation deadline", "11 fresh · 1 stale · 15 unscanned of 27 clusters",
		"ankra security findings --known-exploited"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}

	unsynced := &client.SecurityOverview{Totals: client.SecurityTotals{Actionable: 8}}
	output, executeError = runSecurityCommand(t, &securityMock{overview: unsynced}, "security", "overview")
	if executeError != nil {
		t.Fatalf("security overview (unsynced) failed: %v", executeError)
	}
	if !strings.Contains(output, "the CISA catalog has not been synced yet") || strings.Contains(output, "none of the actionable findings") {
		t.Fatalf("an unsynced catalog must read as unknown, not clean:\n%s", output)
	}
}

func TestSecurityFindingQuotesCisaGuidance(t *testing.T) {
	detail := &client.SecurityFindingDetail{
		Finding: exploitedFinding(),
		Occurrences: []client.SecurityOccurrence{{
			ID: "o1", ClusterID: "c1", ClusterName: "prod", ReportScope: "namespaced", ReportName: "replicaset-carts",
			WorkloadKind: stringPointer("Deployment"), WorkloadNamespace: stringPointer("shop"), WorkloadName: stringPointer("carts"),
			ContainerName: stringPointer("carts"), ImageRef: stringPointer("weaveworksdemos/carts:0.4.8"),
			InstalledVersion: stringPointer("8.5.11"), FixedVersion: stringPointer("9.0.99"),
			ScanState: "active", EffectiveDisposition: "none",
		}},
	}
	output, executeError := runSecurityCommand(t, &securityMock{detail: detail}, "security", "finding", "632d93d6-f07b-4618-ad37-ae453409e928")
	if executeError != nil {
		t.Fatalf("security finding failed: %v", executeError)
	}
	for _, expected := range []string{"Known exploited in the wild (CISA KEV)",
		"Apache Tomcat Path Equivalence Vulnerability (Apache Tomcat)", "listed since 2025-04-01",
		"deadline passed 2025-04-22", "used in ransomware campaigns",
		"CISA required action: Apply mitigations per vendor instructions.", "weaveworksdemos/carts:0.4.8", "9.0.99"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}
}

func TestSecurityClustersFlagsTheKnownExploitedCount(t *testing.T) {
	clusters := &client.SecurityClusterList{
		Result: []client.SecurityClusterPosture{{
			ClusterID: "c1", ClusterName: "prod", Environment: stringPointer("production"),
			ScannerStatus: "fresh", PostureStatus: "critical", Actionable: 8, KnownExploited: 4, FixableSevere: 3,
			Severity: client.SecuritySeverityCounts{Critical: 1, High: 2},
		}},
		Pagination: client.SecurityPagination{Page: 1, PageSize: 50, TotalPages: 1, TotalCount: 1},
	}
	output, executeError := runSecurityCommand(t, &securityMock{clusters: clusters}, "security", "clusters")
	if executeError != nil {
		t.Fatalf("security clusters failed: %v", executeError)
	}
	for _, expected := range []string{"prod", "critical", "KNOWN EXPLOITED", "Page 1 of 1 · 1 clusters"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}
}

func TestSecurityAdvisoryRendersTheParsedRecordAndTheThreeStates(t *testing.T) {
	title := "Glibc: buffer overflow in ld.so leading to privilege escalation"
	description := "A buffer overflow was discovered in the GNU C Library's dynamic loader ld.so."
	score := 7.8
	severity := "HIGH"
	vector := "CVSS:3.1/AV:L/AC:L/PR:L/UI:N/S:U/C:H/I:H/A:H"
	version := "3.1"
	readAt := "2026-08-29T10:28:21Z"
	finding := exploitedFinding()
	finding.CVEID = "CVE-2023-4911"
	finding.PackageName = "libc6"
	fetched := &client.SecurityAdvisory{
		CVEID:  "CVE-2023-4911",
		Status: "fetched",
		Sources: client.SecurityAdvisorySources{
			NVDFetchedAt: &readAt, OSVFetchedAt: &readAt,
			NVDURL: "https://nvd.nist.gov/vuln/detail/CVE-2023-4911", OSVURL: "https://osv.dev/vulnerability/CVE-2023-4911",
		},
		Advisory: &client.SecurityAdvisoryRecord{
			Title: &title, Description: &description,
			CVSSScore: &score, CVSSSeverity: &severity, CVSSVector: &vector, CVSSVersion: &version,
			CWEIDs: []string{"CWE-122", "CWE-787"}, Aliases: []string{"GHSA-m77w-6vjw-wh2f"},
			References: []client.SecurityAdvisoryReference{{URL: "https://access.redhat.com/errata/RHSA-2023:5453", Source: "nvd", Tags: []string{"Patch"}}},
			Affected: []client.SecurityAdvisoryAffected{
				{Source: "nvd", Package: "glibc", Ranges: []client.SecurityAdvisoryVersionRange{{Introduced: "2.34", Fixed: "2.39", Status: "affected"}}},
				{Source: "nvd", Vendor: "Red Hat", Product: "Red Hat Enterprise Linux 8", Package: "glibc",
					Ranges: []client.SecurityAdvisoryVersionRange{{Introduced: "0:2.28-225.el8_8.6", Status: "unaffected"}}},
				{Source: "nvd", Vendor: "Siemens", Product: "SIMATIC S7-1500", Ranges: []client.SecurityAdvisoryVersionRange{{Introduced: "V3.1.5", Status: "affected"}}},
			},
			SSVC: &client.SecurityAdvisorySSVC{Exploitation: "active", Automatable: "no", TechnicalImpact: "total"},
		},
		Intelligence:       finding.SecurityExploitIntelligence,
		IntelligenceStatus: client.SecurityIntelligenceStatus{KevSyncedAt: &readAt, EPSSSyncedAt: &readAt, KevListed: 1685},
		Fleet: client.SecurityAdvisoryFleet{
			Findings: []client.SecurityFinding{finding}, Occurrences: 48, FixableOccurrences: 9, AffectedClusters: 3, AffectedWorkloads: 7,
		},
	}
	output, executeError := runSecurityCommand(t, &securityMock{advisory: fetched}, "security", "advisory", "cve-2023-4911")
	if executeError != nil {
		t.Fatalf("security advisory failed: %v", executeError)
	}
	for _, expected := range []string{
		"CVE-2023-4911", "CVSS 7.8 (3.1)", title, description,
		"Known exploited in the wild (CISA KEV)", "CISA required action: Apply mitigations per vendor instructions.",
		"CISA SSVC: exploitation active · automatable no · technical impact total",
		"Weaknesses: CWE-122, CWE-787", "Also known as: GHSA-m77w-6vjw-wh2f",
		"glibc: 2.34 before 2.39 (fixed in 2.39)",
		"glibc · Red Hat Enterprise Linux 8: fixed from 0:2.28-225.el8_8.6",
		"Siemens SIMATIC S7-1500: V3.1.5 and later",
		"In your fleet: 1 findings · 48 occurrences (9 with a fix) · 3 clusters · 7 workloads",
		"libc6", "[Patch] https://access.redhat.com/errata/RHSA-2023:5453",
		"https://nvd.nist.gov/vuln/detail/CVE-2023-4911",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}

	pending := &client.SecurityAdvisory{CVEID: "CVE-2077-0001", Status: "pending", RequestedAt: &readAt,
		Sources:            client.SecurityAdvisorySources{NVDURL: "https://nvd.nist.gov/vuln/detail/CVE-2077-0001", OSVURL: "https://osv.dev/vulnerability/CVE-2077-0001"},
		IntelligenceStatus: client.SecurityIntelligenceStatus{KevSyncedAt: &readAt}}
	output, executeError = runSecurityCommand(t, &securityMock{advisory: pending}, "security", "advisory", "CVE-2077-0001")
	if executeError != nil || !strings.Contains(output, "fetching this advisory from NVD and OSV now") || !strings.Contains(output, "no current findings") {
		t.Fatalf("a pending advisory must say it is being fetched, got %v:\n%s", executeError, output)
	}
	missing := &client.SecurityAdvisory{CVEID: "CVE-2077-0002", Status: "missing",
		Sources: client.SecurityAdvisorySources{NVDURL: "https://nvd.nist.gov/vuln/detail/CVE-2077-0002", OSVURL: "https://osv.dev/vulnerability/CVE-2077-0002"}}
	output, executeError = runSecurityCommand(t, &securityMock{advisory: missing}, "security", "advisory", "CVE-2077-0002")
	if executeError != nil || !strings.Contains(output, "No public advisory record for this CVE yet") || !strings.Contains(output, "CISA KEV status unknown") {
		t.Fatalf("a missing advisory must say so and keep the KEV state honest, got %v:\n%s", executeError, output)
	}
}

func TestSecurityAdvisoryStructuredOutputIsTheApiDocument(t *testing.T) {
	advisory := &client.SecurityAdvisory{CVEID: "CVE-2023-4911", Status: "fetched",
		Fleet: client.SecurityAdvisoryFleet{Findings: []client.SecurityFinding{}}}
	output, executeError := runSecurityCommand(t, &securityMock{advisory: advisory}, "security", "advisory", "CVE-2023-4911", "-o", "json")
	if executeError != nil {
		t.Fatalf("security advisory -o json failed: %v", executeError)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("output is not JSON: %v\n%s", decodeError, output)
	}
	if decoded["cve_id"] != "CVE-2023-4911" || decoded["status"] != "fetched" {
		t.Fatalf("structured output must be the API document, got %v", decoded)
	}
}

type securityScopeMock struct {
	securityMock
	scopes       []string
	clusterLists []client.SecurityClustersOptions
	listedPlain  bool
	clusterPages map[int]*client.SecurityClusterList
}

func (m *securityScopeMock) SetSecurityProjectScope(scope string) { m.scopes = append(m.scopes, scope) }

func (m *securityScopeMock) ListSecurityClusters(options client.SecurityClustersOptions) (*client.SecurityClusterList, error) {
	m.clusterLists = append(m.clusterLists, options)
	if m.clusterPages != nil {
		return m.clusterPages[options.Page], nil
	}
	return m.clusters, nil
}

func (m *securityScopeMock) ListClusters(int, int) (*client.ClusterListResponse, error) {
	m.listedPlain = true
	return &client.ClusterListResponse{}, nil
}

func TestSecurityFindingsAllProjectsSetsTheScopeBeforeTheRead(t *testing.T) {
	t.Run("with the flag", func(t *testing.T) {
		mock := &securityScopeMock{securityMock: securityMock{findings: &client.SecurityFindingList{}}}
		if _, executeError := runSecurityCommand(t, mock, "security", "findings", "--all-projects", "-o", "json"); executeError != nil {
			t.Fatalf("security findings --all-projects: %v", executeError)
		}
		if len(mock.scopes) != 1 || mock.scopes[0] != client.CostProjectScopeAll {
			t.Fatalf("--all-projects sets the scope to all once, got %q", mock.scopes)
		}
	})
	t.Run("without the flag", func(t *testing.T) {
		mock := &securityScopeMock{securityMock: securityMock{findings: &client.SecurityFindingList{}}}
		if _, executeError := runSecurityCommand(t, mock, "security", "findings", "-o", "json"); executeError != nil {
			t.Fatal(executeError)
		}
		if len(mock.scopes) != 1 || mock.scopes[0] != "" {
			t.Fatalf("without --all-projects the read stays in the current project, got %q", mock.scopes)
		}
	})
}

func TestSecurityAllProjectsResolvesAClusterNameAcrossProjects(t *testing.T) {
	const foreignClusterID = "6f1c1f0e-0000-4000-8000-000000000002"
	mock := &securityScopeMock{securityMock: securityMock{
		findings: &client.SecurityFindingList{},
		clusters: &client.SecurityClusterList{Result: []client.SecurityClusterPosture{
			{ClusterID: "6f1c1f0e-0000-4000-8000-000000000003", ClusterName: "edge-canary"},
			{ClusterID: foreignClusterID, ClusterName: "edge"},
		}},
	}}
	if _, executeError := runSecurityCommand(t, mock, "security", "findings", "--all-projects", "--cluster", "edge", "-o", "json"); executeError != nil {
		t.Fatalf("security findings --all-projects --cluster: %v", executeError)
	}
	if mock.listedPlain {
		t.Fatal("the project's cluster list cannot name a cluster of another project")
	}
	if mock.findingsOptions == nil || mock.findingsOptions.ClusterID != foreignClusterID {
		t.Fatalf("findings options = %+v, want cluster %s", mock.findingsOptions, foreignClusterID)
	}
}

func TestSecurityAllProjectsClusterNameThatMatchesNothingIsNotFound(t *testing.T) {
	mock := &securityScopeMock{securityMock: securityMock{clusters: &client.SecurityClusterList{}}}
	_, executeError := runSecurityCommand(t, mock, "security", "overview", "--all-projects", "--cluster", "nowhere", "-o", "json")
	if executeError == nil || exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("error = %v, want not found", executeError)
	}
}

func securityClusterPage(totalPages int, clusters ...client.SecurityClusterPosture) *client.SecurityClusterList {
	list := &client.SecurityClusterList{Result: clusters}
	list.Pagination.TotalPages = totalPages
	return list
}

// A case variant on the first page must not win over the exact name on a later one.
func TestSecurityAllProjectsClusterNameReadsEveryPage(t *testing.T) {
	const exactID = "0b7c4d0c-1111-4111-8111-111111111111"
	mock := &securityScopeMock{securityMock: securityMock{}, clusterPages: map[int]*client.SecurityClusterList{
		1: securityClusterPage(2, client.SecurityClusterPosture{ClusterID: "22222222-2222-4222-8222-222222222222", ClusterName: "EDGE"}),
		2: securityClusterPage(2, client.SecurityClusterPosture{ClusterID: exactID, ClusterName: "edge"}),
	}}
	cmd := &cobra.Command{}
	cmd.Flags().Bool(securityAllProjectsFlag, true, "")
	setMockClient(t, mock)
	resolved, resolveError := resolveSecurityClusterID(cmd, "edge")
	if resolveError != nil || resolved != exactID {
		t.Fatalf("resolved = %q, %v; want %s", resolved, resolveError, exactID)
	}
}

// Two projects may each hold a cluster of the same name: picking one would answer
// with the wrong cluster's posture.
func TestSecurityAllProjectsSameClusterNameInTwoProjectsIsAmbiguous(t *testing.T) {
	mock := &securityScopeMock{securityMock: securityMock{}, clusterPages: map[int]*client.SecurityClusterList{
		1: securityClusterPage(1,
			client.SecurityClusterPosture{ClusterID: "0b7c4d0c-1111-4111-8111-111111111111", ClusterName: "edge"},
			client.SecurityClusterPosture{ClusterID: "22222222-2222-4222-8222-222222222222", ClusterName: "edge"}),
	}}
	cmd := &cobra.Command{}
	cmd.Flags().Bool(securityAllProjectsFlag, true, "")
	setMockClient(t, mock)
	if _, resolveError := resolveSecurityClusterID(cmd, "edge"); resolveError == nil || exitCodeFor(resolveError) != exitUsage {
		t.Fatalf("error = %v, want an ambiguity refusal", resolveError)
	}
}

func TestSecurityOrganisationDocumentsDoNotTakeAllProjects(t *testing.T) {
	for _, command := range []*cobra.Command{securityComplianceCmd, securityComplianceFrameworksCmd, securityComplianceFrameworkReportCmd,
		securityComplianceExportCmd, securityReportScheduleCmd, securityDispositionsCreateCmd, securityPolicyModeCmd,
		securitySettingsGetCmd, securitySettingsSetCmd} {
		if command.Flags().Lookup(securityAllProjectsFlag) != nil {
			t.Errorf("%s takes --all-projects, but its route takes no project scope", command.CommandPath())
		}
	}
}

func TestSecurityAllProjectsRefusalSaysWhyAndKeepsTheExitCode(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.Flags().Bool(securityAllProjectsFlag, true, "")
	refusal := securityScopeRefusal(cmd, withExitCode(exitForbidden, errors.New("unexpected status: 403 Forbidden")))
	if exitCodeFor(refusal) != exitForbidden || !strings.Contains(refusal.Error(), "--all-projects was refused") {
		t.Fatalf("refusal = %v (exit %d)", refusal, exitCodeFor(refusal))
	}
	other := errors.New("reading security overview: boom")
	if securityScopeRefusal(cmd, other) != other {
		t.Fatal("only a 403 is a refusal of the flag")
	}
	if securityScopeRefusal(cmd, nil) != nil {
		t.Fatal("a read that succeeded has nothing to say")
	}
}

func TestSecurityOverviewUnknownFreshness(t *testing.T) {
	for _, tc := range []struct {
		name       string
		count      *int
		want       string
		structured string
	}{
		{"reported", intPointer(1), "2 fresh · 0 stale · 1 unknown · 1 unscanned of 4 clusters", "1"},
		{"zero", intPointer(0), "2 fresh · 0 stale · 0 unknown · 1 unscanned of 3 clusters", "0"},
		{"legacy", nil, "2 fresh · 0 stale · 1 unscanned of 3 clusters", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			total := 3
			if tc.count != nil {
				total += *tc.count
			}
			mock := &securityMock{overview: &client.SecurityOverview{
				Coverage: client.SecurityCoverage{TotalClusters: total, ScannedClusters: total - 1, FreshClusters: 2, UnknownClusters: tc.count, UnscannedClusters: 1},
				Scanner:  client.SecurityScanner{Status: "degraded", FreshClusters: 2, UnknownClusters: tc.count, UnscannedClusters: 1},
			}}
			out, err := runSecurityCommand(t, mock, "security", "overview")
			if err != nil || !strings.Contains(out, tc.want) || strings.Contains(out, "Fleet is clear") {
				t.Fatalf("overview = %q, err = %v", out, err)
			}
			out, err = runSecurityCommand(t, mock, "security", "overview", "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]json.RawMessage
			if err := json.Unmarshal([]byte(out), &doc); err != nil {
				t.Fatal(err)
			}
			for _, section := range []string{"scanner", "coverage"} {
				var values map[string]json.RawMessage
				if err := json.Unmarshal(doc[section], &values); err != nil {
					t.Fatal(err)
				}
				if got := string(values["unknown_clusters"]); got != tc.structured {
					t.Fatalf("%s unknown_clusters = %q, want %q", section, got, tc.structured)
				}
			}
		})
	}
}
