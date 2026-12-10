package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"ankra/internal/client"
)

const hubCatalogueFixture = `{
  "generated_at": "2026-12-08T09:00:00Z",
  "addons": [{"kind": "addon", "name": "traefik", "display_name": "Traefik", "description": null,
    "category": "networking", "icon_url": null, "website_url": null, "documentation_url": null}],
  "stack_profiles": [{"kind": "stack_profile", "id": "6d4f0d7e-8c7b-4f1e-9a51-3f2a1a0b9c11", "name": "observability",
    "description": null, "category": "monitoring", "tags": [], "logo_url": null, "current_version": 3,
    "publisher_name": "Acme", "publisher_slug": "acme", "publisher_is_ankra": false, "publisher_verified": true,
    "updated_at": "2026-12-08T09:00:00Z"}],
  "mcp_servers": [{"kind": "mcp_server", "key": "sentry", "display_name": "Sentry", "description": "Errors",
    "docs_url": "https://docs.sentry.io", "transport": "http", "is_hosted": true}]
}`

// serveHubCatalogue points the CLI at a fake platform answering the public
// catalogue with the given status, and records whether a credential was sent.
func serveHubCatalogue(t *testing.T, status int) *bool {
	t.Helper()
	sawAuthorization := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != client.HubCataloguePath {
			http.NotFound(writer, request)
			return
		}
		if request.Header.Get("Authorization") != "" {
			sawAuthorization = true
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = writer.Write([]byte(hubCatalogueFixture))
		} else {
			_, _ = writer.Write([]byte(`{"detail":"Not Found"}`))
		}
	}))
	t.Cleanup(server.Close)
	previousBaseURL := viper.GetString("base-url")
	viper.Set("base-url", server.URL)
	t.Cleanup(func() { viper.Set("base-url", previousBaseURL) })
	return &sawAuthorization
}

func resetHubListFlags(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		_ = hubListCmd.Flags().Set("kind", "")
		_ = hubListCmd.Flags().Set("output", "")
	})
}

func TestHubListShowsEveryKindWithoutSigningIn(t *testing.T) {
	sawAuthorization := serveHubCatalogue(t, http.StatusOK)
	resetHubListFlags(t)
	output, executeError := executeCommand("hub", "list")
	if executeError != nil {
		t.Fatalf("hub list failed: %v\n%s", executeError, output)
	}
	for _, expected := range []string{"traefik", "observability", "Acme (verified)", "sentry"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}
	if *sawAuthorization {
		t.Fatal("browsing Ankra Hub must not send a credential")
	}
}

func TestHubListFiltersOneKindAsJSON(t *testing.T) {
	serveHubCatalogue(t, http.StatusOK)
	resetHubListFlags(t)
	output, executeError := executeCommand("hub", "list", "--kind", "mcp_server", "-o", "json")
	if executeError != nil {
		t.Fatalf("hub list failed: %v\n%s", executeError, output)
	}
	var catalogue client.HubCatalogue
	if decodeError := json.Unmarshal([]byte(output), &catalogue); decodeError != nil {
		t.Fatalf("output is not JSON: %v\n%s", decodeError, output)
	}
	if len(catalogue.MCPServers) != 1 || len(catalogue.Addons) != 0 || len(catalogue.StackProfiles) != 0 {
		t.Fatalf("filtered catalogue = %+v", catalogue)
	}
}

func TestHubListRefusesAnUnknownKind(t *testing.T) {
	serveHubCatalogue(t, http.StatusOK)
	resetHubListFlags(t)
	_, executeError := executeCommand("hub", "list", "--kind", "chart")
	if exitCodeFor(executeError) != exitUsage {
		t.Fatalf("exit code = %d, want %d (%v)", exitCodeFor(executeError), exitUsage, executeError)
	}
}

func TestHubListExitsNotFoundWhileHubIsUnavailable(t *testing.T) {
	serveHubCatalogue(t, http.StatusNotFound)
	resetHubListFlags(t)
	_, executeError := executeCommand("hub", "list")
	if exitCodeFor(executeError) != exitNotFound {
		t.Fatalf("exit code = %d, want %d (%v)", exitCodeFor(executeError), exitNotFound, executeError)
	}
}
