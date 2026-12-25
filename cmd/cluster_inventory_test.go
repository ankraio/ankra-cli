package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"

	"github.com/spf13/pflag"
)

const inventoryTestClusterID = "0f2f8d3a-5b39-4f43-9a1c-6b0f1e2d3c4b"

// inventoryMock answers the inventory pages it holds, in order, and records
// every request it was sent.
type inventoryMock struct {
	requests []client.NamespaceInventoryOptions
	pages    []client.NamespaceInventory
	failure  error
}

func (m *inventoryMock) GetNamespaceInventory(clusterID string, options client.NamespaceInventoryOptions) (*client.NamespaceInventory, error) {
	m.requests = append(m.requests, options)
	if m.failure != nil {
		return nil, m.failure
	}
	if len(m.requests) > len(m.pages) {
		return nil, errors.New("no more pages")
	}
	page := m.pages[len(m.requests)-1]
	return &page, nil
}

func runClusterInventory(t *testing.T, mock *inventoryMock, arguments ...string) (string, string, error) {
	t.Helper()
	setMockClient(t, mock)
	clusterInventoryCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if sliceValue, isSlice := flag.Value.(pflag.SliceValue); isSlice {
			_ = sliceValue.Replace(nil)
		} else {
			_ = flag.Value.Set(flag.DefValue)
		}
		flag.Changed = false
	})
	output := new(bytes.Buffer)
	errorOutput := new(bytes.Buffer)
	rootCmd.SetOut(output)
	rootCmd.SetErr(errorOutput)
	rootCmd.SetArgs(append([]string{"cluster", "inventory"}, arguments...))
	executeError := rootCmd.Execute()
	return output.String(), errorOutput.String(), executeError
}

// shopInventory is one namespace with an object of each common verdict, a
// release, a Secret shown by key name and a type the platform could not read.
func shopInventory() client.NamespaceInventory {
	return client.NamespaceInventory{
		ClusterID: inventoryTestClusterID, Namespaces: []string{"shop"},
		ReadAt:       time.Date(2026, 12, 11, 14, 5, 0, 0, time.UTC),
		Summary:      map[string]int{"part_of_release": 1, "generated": 1, "secret": 1, "loose": 1},
		TotalObjects: 4,
		Releases: []client.NamespaceInventoryRelease{{Name: "cache", Namespace: "shop", Status: "deployed",
			Revision: 3, Chart: "redis-19.0.1", AppVersion: "7.2.4"}},
		Objects: []client.NamespaceInventoryObject{
			{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "shop", Name: "web", Verdict: "loose", Carried: true,
				Evidence: []client.NamespaceInventoryEvidence{{Rule: "loose", Detail: "nothing claims it"}}},
			{APIVersion: "v1", Kind: "Service", Namespace: "shop", Name: "cache", Verdict: "part_of_release", Carried: false,
				Reason: "travels with release cache", Release: &client.NamespaceInventoryReleaseID{Name: "cache", Namespace: "shop"},
				Evidence: []client.NamespaceInventoryEvidence{{Rule: "helm_release", Detail: "meta.helm.sh/release-name=cache"}}},
			{APIVersion: "v1", Kind: "Pod", Namespace: "shop", Name: "web-7d9c-abcde", Verdict: "generated", Carried: false,
				Evidence: []client.NamespaceInventoryEvidence{{Rule: "owner_reference", Detail: "owned by ReplicaSet web-7d9c"}}},
			{APIVersion: "v1", Kind: "Secret", Namespace: "shop", Name: "api-key", Verdict: "secret", Carried: true,
				SecretKeys: []string{"token", "url"},
				Evidence:   []client.NamespaceInventoryEvidence{{Rule: "secret", Detail: "type Opaque"}}},
		},
		NotRead: []client.NamespaceInventoryTypeNote{{APIVersion: "batch/v1", Kind: "CronJob",
			Namespaces: []string{"shop"}, Reason: "the agent did not answer in time"}},
		ReadFromStoredCopy: []client.NamespaceInventoryTypeNote{{APIVersion: "v1", Kind: "Secret",
			Reason: "key names from the synced copy; values are never read", ListedAt: &secretsListedAt}},
	}
}

// secretsListedAt is when the shop inventory's stored Secrets were last
// listed in full, in another zone than UTC.
var secretsListedAt = time.Date(2026, 12, 11, 14, 50, 0, 0, time.FixedZone("CET", 3600))

func TestClusterInventory_PrintsCountsThenObjectsByVerdict(t *testing.T) {
	mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}

	output, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.requests) != 1 || len(mock.requests[0].Namespaces) != 1 || mock.requests[0].Namespaces[0] != "shop" {
		t.Fatalf("requests = %+v", mock.requests)
	}
	countsAt := strings.Index(output, "VERDICT")
	looseGroupAt := strings.Index(output, "\nloose (1)")
	releaseGroupAt := strings.Index(output, "\npart_of_release (1)")
	if countsAt < 0 || releaseGroupAt < 0 || looseGroupAt < 0 || countsAt > releaseGroupAt || releaseGroupAt > looseGroupAt {
		t.Fatalf("the counts come first, then the groups in verdict order:\n%s", output)
	}
	for _, want := range []string{
		"Namespaces:  shop", "Objects:     4", "2026-12-11 14:05 UTC",
		"meta.helm.sh/release-name=cache; travels with release cache",
		"keys: token, url", "owned by ReplicaSet web-7d9c",
		"Helm releases (1)", "redis-19.0.1",
		"Read from the platform's synced copy:",
		"Secret (v1): key names from the synced copy; values are never read (last listed in full 2026-12-11 13:50 UTC)",
		"Not read (none of these types' objects is listed above):",
		"CronJob (batch/v1) in shop: the agent did not answer in time",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output lacks %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "\nmanaged (") {
		t.Errorf("a verdict with no objects gets no group:\n%s", output)
	}
}

func TestClusterInventory_ReadsEveryPageIntoOneAnswer(t *testing.T) {
	first := shopInventory()
	second := shopInventory()
	first.Objects, second.Objects = first.Objects[:2], second.Objects[2:]
	first.Truncated, first.Continue = true, "cursor-2"
	mock := &inventoryMock{pages: []client.NamespaceInventory{first, second}}

	output, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID,
		"--namespace", "shop,billing", "--page-size", "2", "-o", "json")
	if executeError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", executeError, output)
	}
	if len(mock.requests) != 2 || mock.requests[0].Limit != 2 || mock.requests[0].Continue != "" ||
		mock.requests[1].Continue != "cursor-2" || len(mock.requests[1].Namespaces) != 2 {
		t.Fatalf("requests = %+v", mock.requests)
	}
	var whole client.NamespaceInventory
	if decodeError := json.Unmarshal([]byte(output), &whole); decodeError != nil {
		t.Fatalf("-o json must print one parseable document: %v\n%s", decodeError, output)
	}
	if len(whole.Objects) != 4 || whole.Truncated || whole.Continue != "" {
		t.Fatalf("the answer holds every page and no cursor: %+v", whole)
	}
}

func TestClusterInventory_RefusesPagesThatDoNotAddUpToTheCount(t *testing.T) {
	first := shopInventory()
	second := shopInventory()
	first.Objects, second.Objects = first.Objects[:2], second.Objects[1:]
	first.Truncated, first.Continue = true, "cursor-2"
	mock := &inventoryMock{pages: []client.NamespaceInventory{first, second}}

	output, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID,
		"--namespace", "shop", "--page-size", "2", "-o", "json")
	if executeError == nil || !strings.Contains(executeError.Error(), "added up to 5 objects, not the 4") {
		t.Fatalf("pages that repeat an object must be refused, got %v\n%s", executeError, output)
	}
}

// TestClusterInventory_IsListedNowThatThePreviewIsOpen pins that the command
// is in `ankra cluster --help` and the command tree now that the platform's
// namespace_to_stack flag is on for every organisation, and that it runs.
// It was hidden while the flag was closed to customers (ankra-ekcw03).
func TestClusterInventory_IsListedNowThatThePreviewIsOpen(t *testing.T) {
	if clusterInventoryCmd.Hidden {
		t.Fatal("ankra cluster inventory is listed in help now that namespace_to_stack is open to every organisation")
	}
	isInTree := false
	for _, path := range runnableCommandPaths(rootCmd) {
		if path == "ankra cluster inventory" {
			isInTree = true
		}
	}
	if !isInTree {
		t.Fatal("a listed command must be in the command tree")
	}
	mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}
	if _, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop"); executeError != nil {
		t.Fatalf("the command runs: %v", executeError)
	}
}

func TestClusterInventory_RefusesWithoutANamespace(t *testing.T) {
	mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", ",")
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("no namespace is a usage error (exit 2), got %v", executeError)
	}
	if len(mock.requests) != 0 {
		t.Fatalf("nothing is read before the namespaces are named: %+v", mock.requests)
	}
}

func TestClusterInventory_RefusesMoreThanTwentyNamespaces(t *testing.T) {
	names := make([]string, 0, 21)
	for index := 1; index <= 21; index++ {
		names = append(names, fmt.Sprintf("ns-%d", index))
	}
	mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", strings.Join(names, ","))
	if executeError == nil || exitCodeFor(executeError) != exitUsage {
		t.Fatalf("21 namespaces is a usage error (exit 2), got %v", executeError)
	}
	if !strings.Contains(executeError.Error(), "at most 20") {
		t.Fatalf("the error names the bound: %v", executeError)
	}
	if len(mock.requests) != 0 {
		t.Fatalf("nothing is read when too many namespaces are named: %+v", mock.requests)
	}
}

func TestClusterInventory_CountsANamespaceNamedTwiceOnce(t *testing.T) {
	names := make([]string, 0, 21)
	for index := 1; index <= 20; index++ {
		names = append(names, fmt.Sprintf("ns-%d", index))
	}
	names = append(names, "ns-1")
	mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID,
		"--namespace", strings.Join(names, ","), "-o", "json")
	if executeError != nil {
		t.Fatalf("20 distinct namespaces, one named twice, is accepted as the platform counts them: %v", executeError)
	}
	if len(mock.requests) != 1 || len(mock.requests[0].Namespaces) != 20 {
		t.Fatalf("the repeat is sent once: %+v", mock.requests)
	}
}

func TestClusterInventory_RefusesAPageSizeOutsideThePlatformsRange(t *testing.T) {
	for _, pageSize := range []string{"-1", "5001"} {
		mock := &inventoryMock{pages: []client.NamespaceInventory{shopInventory()}}
		_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID,
			"--namespace", "shop", "--page-size", pageSize)
		if executeError == nil || exitCodeFor(executeError) != exitUsage {
			t.Fatalf("--page-size %s is a usage error (exit 2), got %v", pageSize, executeError)
		}
		if !strings.Contains(executeError.Error(), "between 1 and 5000") ||
			!strings.Contains(executeError.Error(), "platform's default") {
			t.Fatalf("the error says the range and how to get the default: %v", executeError)
		}
		if len(mock.requests) != 0 {
			t.Fatalf("nothing is read with --page-size %s: %+v", pageSize, mock.requests)
		}
	}
}

func TestClusterInventory_StopsOnACursorThatDoesNotAdvance(t *testing.T) {
	stuck := shopInventory()
	stuck.Truncated, stuck.Continue = true, ""
	mock := &inventoryMock{pages: []client.NamespaceInventory{stuck}}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop")
	if executeError == nil {
		t.Fatal("a truncated page without a cursor must fail, never print a partial inventory as whole")
	}
}

func TestClusterInventory_ExitsThreeWhenThePlatformAnswersNotFound(t *testing.T) {
	mock := &inventoryMock{failure: &client.UnexpectedResponseError{StatusCode: 404}}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop")
	if code := exitCodeFor(executeError); code != exitNotFound {
		t.Fatalf("a 404 (feature off, or no such cluster) must exit %d as the help says, got %d (%v)",
			exitNotFound, code, executeError)
	}
}

func TestClusterInventory_PrintsVerdictsItDoesNotKnowInAStableOrder(t *testing.T) {
	inventory := shopInventory()
	inventory.Objects[0].Verdict = "zeta"
	inventory.Objects[1].Verdict = "alpha"
	mock := &inventoryMock{pages: []client.NamespaceInventory{inventory}}

	output, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop")
	if executeError != nil {
		t.Fatalf("execute failed: %v", executeError)
	}
	alpha, zeta := strings.Index(output, "\nalpha ("), strings.Index(output, "\nzeta (")
	if alpha < 0 || zeta < 0 || alpha > zeta {
		t.Fatalf("verdicts the CLI does not know print after the known ones, sorted by name:\n%s", output)
	}
}

func TestClusterInventory_SurfacesTheReadError(t *testing.T) {
	mock := &inventoryMock{failure: errors.New("Namespaces changed while reading")}

	_, _, executeError := runClusterInventory(t, mock, inventoryTestClusterID, "--namespace", "shop")
	if executeError == nil || !strings.Contains(executeError.Error(), "Namespaces changed while reading") {
		t.Fatalf("error = %v", executeError)
	}
}
