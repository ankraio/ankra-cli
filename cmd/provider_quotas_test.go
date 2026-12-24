package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

const quotaCredentialID = "7d2f6a10-3b4c-4d5e-8f90-a1b2c3d4e5f6"

type providerQuotaMock struct {
	report       *client.ClusterQuotaReport
	capacity     *client.CredentialCapacity
	readError    error
	credentials  []client.Credential
	cluster      client.ClusterListItem
	readProvider string
	readID       string
	accountReads []string
	clusterReads int
	listedFor    []string
}

func (mock *providerQuotaMock) GetCredentialQuotas(provider, credentialID string) (*client.ClusterQuotaReport, error) {
	mock.readProvider, mock.readID = provider, credentialID
	return mock.report, mock.readError
}

func (mock *providerQuotaMock) GetCredentialCapacity(provider, credentialID string) (*client.CredentialCapacity, error) {
	mock.readProvider, mock.readID = provider, credentialID
	return mock.capacity, mock.readError
}

func (mock *providerQuotaMock) GetClusterQuotas(kind, clusterID string) (*client.ClusterQuotaReport, error) {
	mock.clusterReads++
	mock.readProvider, mock.readID = kind, clusterID
	return mock.report, mock.readError
}

func (mock *providerQuotaMock) GetAnkraCloudAccountQuotas(credentialID string) (*client.ClusterQuotaReport, error) {
	mock.accountReads = append(mock.accountReads, credentialID)
	return mock.report, mock.readError
}

func (mock *providerQuotaMock) GetClusterByID(clusterID string) (client.ClusterListItem, error) {
	return mock.cluster, nil
}

func (mock *providerQuotaMock) ListCredentials(provider *string) ([]client.Credential, error) {
	if provider == nil {
		mock.listedFor = append(mock.listedFor, "")
	} else {
		mock.listedFor = append(mock.listedFor, *provider)
	}
	return mock.credentials, nil
}

// quotaCommandTree is every command the quota tests run, so each test leaves
// their flags at the defaults: the provider quota and capacity commands are
// built in a loop and live only under their parents.
func quotaCommandTree() []*cobra.Command {
	commands := []*cobra.Command{clusterQuotasCmd}
	var walk func(command *cobra.Command)
	walk = func(command *cobra.Command) {
		commands = append(commands, command)
		for _, child := range command.Commands() {
			walk(child)
		}
	}
	walk(credentialsCmd)
	return commands
}

func runQuotaCommand(t *testing.T, mock any, arguments ...string) (string, error) {
	t.Helper()
	var runError error
	var cobraOutput string
	standardOutput := captureStdout(t, func() {
		cobraOutput, runError = runConfirmCommand(t, mock, "", quotaCommandTree(), arguments...)
	})
	return standardOutput + cobraOutput, runError
}

func regionQuotaReport(provider string) *client.ClusterQuotaReport {
	instances := client.QuotaDimension{Dimension: "instances", Scope: "region", Location: "GRA11", Unit: "count",
		Used: quotaFloat(18), Limit: quotaFloat(20), Remaining: quotaFloat(2), UtilisationPercent: quotaFloat(90)}
	cores := client.QuotaDimension{Dimension: "vcpus", Scope: "region", Location: "GRA11", Unit: "count", Limit: quotaFloat(40)}
	return &client.ClusterQuotaReport{
		Provider: provider, LimitsExposed: true,
		Dimensions: []client.QuotaDimension{instances, cores},
		Pressured:  []client.QuotaDimension{instances},
		Increase: client.QuotaIncreasePath{Mechanism: "provider_support", Instructions: "open a support ticket asking for more instances",
			CostImplication: "a higher limit is free; what runs in it is billed"},
	}
}

func TestCredentialQuotasReadEveryProviderThePlatformReports(t *testing.T) {
	for _, provider := range client.QuotaProviders {
		mock := &providerQuotaMock{report: regionQuotaReport(provider)}
		output, runError := runQuotaCommand(t, mock, "credentials", provider, "quotas", quotaCredentialID)
		if runError != nil {
			t.Fatalf("%s quotas: %v\n%s", provider, runError, output)
		}
		if mock.readProvider != provider || mock.readID != quotaCredentialID {
			t.Fatalf("%s quotas read %s/%s", provider, mock.readProvider, mock.readID)
		}
		for _, fragment := range []string{"WHERE", "GRA11", "Instances", "18", "20", "Cores", "unknown",
			"Near or at the limit: instances.", "To raise a limit: open a support ticket", "Cost: a higher limit is free"} {
			if !strings.Contains(output, fragment) {
				t.Fatalf("%s quotas must carry %q, got:\n%s", provider, fragment, output)
			}
		}
	}
}

func TestCredentialQuotasResolveANameWithinTheProvider(t *testing.T) {
	ovhID := "11111111-2222-4333-8444-555555555555"
	mock := &providerQuotaMock{report: regionQuotaReport("ovh"), credentials: []client.Credential{
		{ID: "99999999-2222-4333-8444-555555555555", Name: "production", Provider: "hetzner"},
		{ID: ovhID, Name: "production", Provider: "ovh"},
	}}
	if output, runError := runQuotaCommand(t, mock, "credentials", "ovh", "quotas", "production"); runError != nil {
		t.Fatalf("quotas by name: %v\n%s", runError, output)
	}
	if mock.readID != ovhID {
		t.Fatalf("read credential %q, want the OVHcloud one %q", mock.readID, ovhID)
	}
	if len(mock.listedFor) != 1 || mock.listedFor[0] != "ovh" {
		t.Fatalf("listed credentials for %q, want one list filtered to ovh", mock.listedFor)
	}
}

func TestCredentialQuotasUnknownNameIsNotFound(t *testing.T) {
	mock := &providerQuotaMock{credentials: []client.Credential{{ID: quotaCredentialID, Name: "production", Provider: "hetzner"}}}
	_, runError := runQuotaCommand(t, mock, "credentials", "ovh", "quotas", "production")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra credentials ovh list") {
		t.Fatalf("error = %v (exit %d), want not found pointing at the list", runError, exitCodeFor(runError))
	}
}

func TestCredentialQuotasStructuredOutputKeepsAnUnknownFigureNull(t *testing.T) {
	mock := &providerQuotaMock{report: regionQuotaReport("ovh")}
	output, runError := runQuotaCommand(t, mock, "credentials", "ovh", "quotas", quotaCredentialID, "-o", "json")
	if runError != nil {
		t.Fatalf("quotas -o json: %v\n%s", runError, output)
	}
	var decoded map[string]any
	if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil {
		t.Fatalf("stdout must be the JSON report: %v\n%s", decodeError, output)
	}
	dimensions, _ := decoded["dimensions"].([]any)
	if len(dimensions) != 2 {
		t.Fatalf("dimensions = %v", decoded["dimensions"])
	}
	if used, present := dimensions[1].(map[string]any)["used"]; !present || used != nil {
		t.Fatalf("an unreported figure must be null, not 0: %v", dimensions[1])
	}
}

func TestCredentialQuotasKeepThePlatformNotFound(t *testing.T) {
	mock := &providerQuotaMock{readError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Credential not found"}}
	_, runError := runQuotaCommand(t, mock, "credentials", "hetzner", "quotas", quotaCredentialID)
	if runError == nil || exitCodeFor(runError) != exitNotFound {
		t.Fatalf("error = %v (exit %d), want exit 3", runError, exitCodeFor(runError))
	}
}

func TestCredentialCapacityPrintsTheProviderDocument(t *testing.T) {
	document := `{"measurement_version":1,"provider":"upcloud","upcloud":{"cores":{"limit":100,"used":12}}}`
	for _, format := range []string{"", "json"} {
		mock := &providerQuotaMock{capacity: &client.CredentialCapacity{RawDocument: client.NewRawDocument([]byte(document)),
			MeasurementVersion: 1, Provider: "upcloud"}}
		arguments := []string{"credentials", "upcloud", "capacity", quotaCredentialID}
		if format != "" {
			arguments = append(arguments, "-o", format)
		}
		output, runError := runQuotaCommand(t, mock, arguments...)
		if runError != nil {
			t.Fatalf("capacity %q: %v\n%s", format, runError, output)
		}
		if mock.readProvider != "upcloud" || mock.readID != quotaCredentialID {
			t.Fatalf("capacity read %s/%s", mock.readProvider, mock.readID)
		}
		if format == "json" {
			var decoded map[string]any
			if decodeError := json.Unmarshal([]byte(output), &decoded); decodeError != nil || decoded["upcloud"] == nil {
				t.Fatalf("-o json must be the platform's document: %v\n%s", decodeError, output)
			}
			continue
		}
		for _, fragment := range []string{"provider: upcloud", "upcloud:", "cores:", "limit: 100"} {
			if !strings.Contains(output, fragment) {
				t.Fatalf("capacity must print the document as YAML with %q, got:\n%s", fragment, output)
			}
		}
	}
}

func TestAWSQuotasSayTheyAreNotReportedYet(t *testing.T) {
	_, runError := runQuotaCommand(t, &providerQuotaMock{}, "credentials", "aws", "quotas", quotaCredentialID)
	if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "AWS Service Quotas") {
		t.Fatalf("error = %v (exit %d), want exit 2 naming AWS Service Quotas", runError, exitCodeFor(runError))
	}
}

func TestAnkraCloudCredentialQuotasDefaultToTheBuiltInCredential(t *testing.T) {
	mock := &providerQuotaMock{report: nearlyFullQuotaReport()}
	output, runError := runQuotaCommand(t, mock, "credentials", "ankracloud", "quotas")
	if runError != nil {
		t.Fatalf("ankracloud quotas: %v\n%s", runError, output)
	}
	if len(mock.accountReads) != 1 || mock.accountReads[0] != "" {
		t.Fatalf("account reads = %q, want one with no credential", mock.accountReads)
	}
	if !strings.Contains(output, "Servers") || !strings.Contains(output, "(full)") {
		t.Fatalf("output = %s", output)
	}
	if _, runError := runQuotaCommand(t, mock, "credentials", "ankracloud", "quotas", quotaCredentialID); runError != nil {
		t.Fatalf("ankracloud quotas <credential>: %v", runError)
	}
	if mock.accountReads[1] != quotaCredentialID {
		t.Fatalf("account reads = %q, want the named credential second", mock.accountReads)
	}
}

func TestClusterQuotasReadTheClusterProviderRoute(t *testing.T) {
	for _, kind := range []string{"hetzner", "ovh", "upcloud", "digitalocean", "scaleway", "proxmox", "morpheus", "ankracloud"} {
		mock := &providerQuotaMock{report: regionQuotaReport(kind), cluster: client.ClusterListItem{ID: testClusterID, Kind: kind}}
		output, runError := runQuotaCommand(t, mock, "cluster", "quotas", testClusterID)
		if runError != nil {
			t.Fatalf("%s cluster quotas: %v\n%s", kind, runError, output)
		}
		if mock.readProvider != kind || mock.readID != testClusterID || !strings.Contains(output, "Instances") {
			t.Fatalf("%s cluster quotas read %s/%s:\n%s", kind, mock.readProvider, mock.readID, output)
		}
	}
}

func TestClusterQuotasStructuredOutputIsTheReport(t *testing.T) {
	mock := &providerQuotaMock{report: regionQuotaReport("hetzner"), cluster: client.ClusterListItem{ID: testClusterID, Kind: "hetzner"}}
	output, runError := runQuotaCommand(t, mock, "cluster", "quotas", testClusterID, "-o", "yaml")
	if runError != nil {
		t.Fatalf("cluster quotas -o yaml: %v\n%s", runError, output)
	}
	if !strings.HasPrefix(output, "provider: hetzner") || strings.Contains(output, "To raise a limit") {
		t.Fatalf("stdout must be the YAML report alone, got:\n%s", output)
	}
}

func TestClusterQuotasRefuseAClusterWithoutAProviderQuota(t *testing.T) {
	cases := map[string]string{"aws": "AWS Service Quotas", "imported": "has no provider quota Ankra reads",
		"ankracloud_k8s": "ankra cluster managed quota"}
	for kind, want := range cases {
		mock := &providerQuotaMock{cluster: client.ClusterListItem{ID: testClusterID, Kind: kind}}
		_, runError := runQuotaCommand(t, mock, "cluster", "quotas", testClusterID)
		if runError == nil || exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), want) || mock.clusterReads != 0 {
			t.Fatalf("%s: error = %v (exit %d), %d reads; want exit 2 with %q and no read",
				kind, runError, exitCodeFor(runError), mock.clusterReads, want)
		}
	}
}

func TestClusterQuotasKeepThePlatformNotFound(t *testing.T) {
	mock := &providerQuotaMock{cluster: client.ClusterListItem{ID: testClusterID, Kind: "ovh"},
		readError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Cluster has no associated credential"}}
	_, runError := runQuotaCommand(t, mock, "cluster", "quotas", testClusterID)
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "reading the quota of cluster") {
		t.Fatalf("error = %v (exit %d), want exit 3", runError, exitCodeFor(runError))
	}
}

func TestAnkraCloudQuotaRequestVerbsHangUnderTheSelfManagedTree(t *testing.T) {
	mock := &managedQuotaMock{}
	output, runError := runAnkraCloudCommand(t, mock, "quota", "request", "--cores", "16")
	if runError != nil {
		t.Fatalf("quota request: %v\n%s", runError, output)
	}
	if len(mock.createRequests) != 1 || mock.createRequests[0].Limits["cores"] != 16 ||
		!strings.Contains(mock.createRequests[0].Reason, "ankra cluster ankracloud quota request") {
		t.Fatalf("request = %+v, want cores 16 and a reason naming the self-managed command", mock.createRequests)
	}
	if !strings.Contains(output, "ankra cluster ankracloud quota requests") || strings.Contains(output, "managed") {
		t.Fatalf("the request must point at the self-managed list, got:\n%s", output)
	}

	staffReason := "approved"
	mock = &managedQuotaMock{requests: []client.AnkraCloudQuotaRequest{{ID: "request-1", State: "approved",
		Limits: map[string]int{"cores": 16}, StaffReason: &staffReason}}}
	output, runError = runAnkraCloudCommand(t, mock, "quota", "requests", "--limit", "5", "--credential-id", quotaCredentialID)
	if runError != nil || mock.listedLimit != 5 || mock.listCredential != quotaCredentialID || !strings.Contains(output, "request-1") {
		t.Fatalf("quota requests: %v (limit %d, credential %q)\n%s", runError, mock.listedLimit, mock.listCredential, output)
	}

	mock = &managedQuotaMock{}
	output, runError = runAnkraCloudCommand(t, mock, "quota", "request", "withdraw", "request-1", "--yes")
	if runError != nil || len(mock.withdrawnIDs) != 1 || !strings.Contains(output, "request-1 is withdrawn") {
		t.Fatalf("quota request withdraw: %v (withdrawn %v)\n%s", runError, mock.withdrawnIDs, output)
	}
}

func TestAnkraCloudQuotaRequestHasNoProviderFlag(t *testing.T) {
	_, runError := runAnkraCloudCommand(t, &managedQuotaMock{}, "quota", "request", "--cores", "16", "--provider", "ankracloud_k8s")
	if runError == nil || !strings.Contains(runError.Error(), "unknown flag: --provider") {
		t.Fatalf("error = %v, want --provider refused on the self-managed tree", runError)
	}
}

func TestAnkraCloudQuotaWithdrawUnknownPointsAtTheSelfManagedList(t *testing.T) {
	mock := &managedQuotaMock{withdrawError: &client.UnexpectedResponseError{StatusCode: 404, Detail: "Quota request not found"}}
	_, runError := runAnkraCloudCommand(t, mock, "quota", "request", "withdraw", "request-9", "--yes")
	if runError == nil || exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra cluster ankracloud quota requests") {
		t.Fatalf("error = %v, want not found pointing at the self-managed list", runError)
	}
}

func TestQuotaAmountsKeepTwoDecimals(t *testing.T) {
	if got := formatQuotaAmount(144.53125, "GB"); got != "144.53 GiB" {
		t.Fatalf("formatQuotaAmount(144.53125) = %q, want 144.53 GiB", got)
	}
	if got := formatQuotaAmount(20, "count"); got != "20" {
		t.Fatalf("formatQuotaAmount(20) = %q, want 20", got)
	}
}
