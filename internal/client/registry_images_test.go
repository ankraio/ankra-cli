package client

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// The listing hits the bearer route of the named project (default when none
// is named), sends the repository, limit and cursor as query parameters, and
// decodes the page with its absent values kept absent.
func TestListRegistryImagesSendsTheQueryAndDecodesThePage(t *testing.T) {
	var requestedPaths []string
	var requestedQueries []string
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		requestedPaths = append(requestedPaths, request.URL.EscapedPath())
		requestedQueries = append(requestedQueries, request.URL.RawQuery)
		if request.Method != http.MethodGet || request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("unexpected request %s with authorization %q", request.Method, request.Header.Get("Authorization"))
		}
		jsonResponse(t, writer, http.StatusOK, map[string]any{
			"project": "default", "repository": "storefront/api", "path": "org-1/storefront/api",
			"total_count": 3, "next_cursor": "cGFnZToy",
			"images": []any{
				map[string]any{"digest": "sha256:abc", "tags": []any{"v2", "latest"}, "size_bytes": 734003200,
					"pushed_at": "2026-12-08T09:00:00Z", "pulled_at": nil,
					"scan": map[string]any{"status": "succeeded", "severity": "High", "total": 5, "fixable": 3,
						"severity_counts": map[string]any{"High": 2, "Low": 3}, "completed_at": "2026-12-08T09:02:00Z"}},
				map[string]any{"digest": "sha256:def", "tags": []any{}, "size_bytes": 1024,
					"pushed_at": "2026-12-01T09:00:00Z", "pulled_at": "2026-12-02T09:00:00Z", "scan": nil},
			},
		})
	})

	page, listError := client.ListRegistryImages(context.Background(), RegistryImagesQuery{Repository: "storefront/api"})
	if listError != nil {
		t.Fatal(listError)
	}
	if page.TotalCount == nil || *page.TotalCount != 3 || page.NextCursor == nil || *page.NextCursor != "cGFnZToy" {
		t.Errorf("page = %+v", page)
	}
	if len(page.Images) != 2 || page.Images[0].PulledAt != nil || page.Images[0].Scan == nil ||
		page.Images[0].Scan.SeverityCounts["Low"] != 3 || page.Images[1].Scan != nil || page.Images[1].PulledAt == nil {
		t.Errorf("images = %+v", page.Images)
	}

	if _, listError := client.ListRegistryImages(context.Background(), RegistryImagesQuery{Project: "builds",
		Repository: "ankra-ci/web", Limit: 10, Cursor: "cGFnZToy"}); listError != nil {
		t.Fatal(listError)
	}
	wantPaths := []string{"/api/v1/org/registry-projects/default/images", "/api/v1/org/registry-projects/builds/images"}
	wantQueries := []string{"repository=storefront%2Fapi", "cursor=cGFnZToy&limit=10&repository=ankra-ci%2Fweb"}
	for index := range wantPaths {
		if requestedPaths[index] != wantPaths[index] || requestedQueries[index] != wantQueries[index] {
			t.Errorf("request %d = %s?%s, want %s?%s", index, requestedPaths[index], requestedQueries[index],
				wantPaths[index], wantQueries[index])
		}
	}
}

// A refusal comes back as the platform's error, never as an empty page.
func TestListRegistryImagesRelaysARefusal(t *testing.T) {
	client := newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		jsonResponse(t, writer, http.StatusNotFound, map[string]any{"detail": "Registry repository not found"})
	})
	page, listError := client.ListRegistryImages(context.Background(), RegistryImagesQuery{Repository: "missing"})
	var unexpected *UnexpectedResponseError
	if page != nil || !errors.As(listError, &unexpected) || unexpected.StatusCode != http.StatusNotFound ||
		unexpected.Detail != "Registry repository not found" {
		t.Errorf("page %+v error %v, want the 404 relayed", page, listError)
	}
}
