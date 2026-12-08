package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

type registryImagesMock struct {
	repositories *client.RegistryStorageRepositories
	// pages answers the image listing in order; queries records each call.
	pages     []*client.RegistryImagePage
	listError error
	queries   []client.RegistryImagesQuery
}

func (mock *registryImagesMock) ListRegistryStorageRepositories(context.Context) (*client.RegistryStorageRepositories, error) {
	return mock.repositories, nil
}

func (mock *registryImagesMock) ListRegistryImages(_ context.Context, query client.RegistryImagesQuery) (*client.RegistryImagePage, error) {
	mock.queries = append(mock.queries, query)
	if mock.listError != nil {
		return nil, mock.listError
	}
	if len(mock.pages) == 0 {
		return nil, nil
	}
	page := mock.pages[0]
	mock.pages = mock.pages[1:]
	return page, nil
}

func registryImagesPageFixture(nextCursor *string) *client.RegistryImagePage {
	severity := "High"
	completedAt := "2026-12-08T09:02:00Z"
	pulledAt := "2026-12-08T09:19:00Z"
	total := int64(3)
	return &client.RegistryImagePage{
		Project: "default", Repository: "storefront/api", Path: "org-1/storefront/api", TotalCount: &total,
		NextCursor: nextCursor,
		Images: []client.RegistryImage{
			{Digest: "sha256:0123456789abcdef0123", Tags: []string{"v2", "latest"}, SizeBytes: 700 << 20,
				PushedAt: "2026-12-08T09:00:00Z", PulledAt: &pulledAt,
				Scan: &client.RegistryImageScan{Status: client.RegistryImageScanSucceeded, Severity: &severity, Total: 5,
					Fixable: 3, SeverityCounts: map[string]int{"High": 2, "Low": 3}, CompletedAt: &completedAt}},
			{Digest: "sha256:fedcba", SizeBytes: 1024, PushedAt: "2026-12-01T09:00:00Z"},
		},
	}
}

// A repository's images show their tags, a short digest, the compressed
// size, push and pull time and the scan, and the next page's command.
func TestRegistryImagesOfARepositoryTable(t *testing.T) {
	cursor := "cGFnZToy"
	mock := &registryImagesMock{pages: []*client.RegistryImagePage{registryImagesPageFixture(&cursor)}}
	output, runError := runRegistryCommand(t, mock, "", "images", "--repository", "/storefront/api", "--project", "builds")
	if runError != nil {
		t.Fatalf("images --repository: %v", runError)
	}
	mustContain(t, output, "org-1/storefront/api", "v2, latest", "sha256:0123456789ab", "700 MiB", "2026-12-08 09:00 UTC",
		"2026-12-08 09:19 UTC", "2 high, 3 low (3 fixable)", "(untagged)", "never", "not scanned",
		"Showing 2 of 3 images", "--repository storefront/api --project builds --cursor cGFnZToy")
	mustNotContain(t, output, "sha256:0123456789abc")
	if len(mock.queries) != 1 || mock.queries[0].Repository != "storefront/api" || mock.queries[0].Project != "builds" {
		t.Errorf("queries = %+v", mock.queries)
	}
}

// --all follows the cursors and -o json prints the whole listing as one page.
func TestRegistryImagesAllFollowsTheCursors(t *testing.T) {
	cursor := "cGFnZToy"
	mock := &registryImagesMock{pages: []*client.RegistryImagePage{registryImagesPageFixture(&cursor),
		registryImagesPageFixture(nil)}}
	stdout, _, runError := runRegistryCommandSplit(t, mock, "", "images", "--repository", "storefront/api", "--all",
		"--limit", "2", "-o", "json")
	if runError != nil {
		t.Fatalf("images --all: %v", runError)
	}
	var decoded client.RegistryImagePage
	if unmarshalError := json.Unmarshal([]byte(stdout), &decoded); unmarshalError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", unmarshalError, stdout)
	}
	if len(decoded.Images) != 4 || decoded.NextCursor != nil {
		t.Errorf("decoded = %+v, want both pages and no next cursor", decoded)
	}
	if len(mock.queries) != 2 || mock.queries[1].Cursor != cursor || mock.queries[1].Limit != 2 {
		t.Errorf("queries = %+v", mock.queries)
	}
}

// Without --repository the repositories are listed, filtered to --project.
func TestRegistryImagesListsTheRepositories(t *testing.T) {
	mock := &registryImagesMock{repositories: &client.RegistryStorageRepositories{Status: "complete",
		Repositories: []client.RegistryStorageRepository{
			{Name: "storefront/api", Project: "default", ArtifactCount: 12, SizeBytes: gib(3), LastPushedAt: "2026-12-08T09:00:00Z"},
			{Name: "tools/runner", Project: "builds", ArtifactCount: 2, SizeBytes: 1024},
		}}}
	output, runError := runRegistryCommand(t, mock, "", "images", "--project", "builds")
	if runError != nil {
		t.Fatalf("images: %v", runError)
	}
	mustContain(t, output, "tools/runner", "ankra registry images --repository <repository>")
	mustNotContain(t, output, "storefront/api")

	output, runError = runRegistryCommand(t, mock, "", "images")
	if runError != nil {
		t.Fatalf("images: %v", runError)
	}
	mustContain(t, output, "storefront/api", "3 GiB", "tools/runner")
}

// The paging flags need a repository, and a missing repository is a
// not-found that names how to list them.
func TestRegistryImagesRefusals(t *testing.T) {
	if _, runError := runRegistryCommand(t, &registryImagesMock{}, "", "images", "--all"); exitCodeFor(runError) != exitUsage {
		t.Errorf("--all without --repository: %v", runError)
	}
	if _, runError := runRegistryCommand(t, &registryImagesMock{}, "", "images", "--repository", "a", "--limit", "101"); exitCodeFor(runError) != exitUsage {
		t.Errorf("--limit 101: %v", runError)
	}
	unserved := &registryImagesMock{listError: client.NewUnexpectedResponseError(404, "404 page not found")}
	if _, runError := runRegistryCommand(t, unserved, "", "images", "--repository", "a"); runError == nil ||
		!strings.Contains(runError.Error(), "does not serve registry image listings yet") {
		t.Errorf("an unregistered route must say so: %v", runError)
	}
	missing := &registryImagesMock{listError: &client.UnexpectedResponseError{StatusCode: 404,
		Detail: "Registry repository not found"}}
	_, runError := runRegistryCommand(t, missing, "", "images", "--repository", "gone")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "'ankra registry images' lists them") {
		t.Errorf("a missing repository: %v", runError)
	}
	if _, runError := runRegistryCommand(t, &registryImagesMock{}, "", "images", "--repository", "a"); runError == nil ||
		!strings.Contains(runError.Error(), "answered nothing") {
		t.Errorf("a nil answer must be an error: %v", runError)
	}
}

func TestRegistryImageScanCell(t *testing.T) {
	critical := "Critical"
	cases := []struct {
		scan *client.RegistryImageScan
		want string
	}{
		{nil, "not scanned"},
		{&client.RegistryImageScan{Status: client.RegistryImageScanRunning}, "scanning"},
		{&client.RegistryImageScan{Status: client.RegistryImageScanFailed}, "scan failed"},
		{&client.RegistryImageScan{Status: client.RegistryImageScanSucceeded}, "clean"},
		{&client.RegistryImageScan{Status: client.RegistryImageScanSucceeded, Severity: &critical, Total: 4,
			SeverityCounts: map[string]int{"Low": 1, "Critical": 2, "Negligible": 1}}, "2 critical, 1 low, 1 negligible"},
	}
	for _, testCase := range cases {
		if got := registryImageScanCell(testCase.scan); got != testCase.want {
			t.Errorf("registryImageScanCell(%+v) = %q, want %q", testCase.scan, got, testCase.want)
		}
	}
}
