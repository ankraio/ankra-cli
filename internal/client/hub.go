package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// HubCataloguePath is the public Ankra Hub catalogue. It takes no credential.
const HubCataloguePath = "/api/v1/hub/catalogue"

// ErrHubUnavailable is answered while Ankra Hub is not available on the
// platform yet (the route answers 404).
var ErrHubUnavailable = errors.New("the platform does not offer Ankra Hub yet")

// HubAddon is one curated add-on. Name is what a stack installs it by.
type HubAddon struct {
	Kind             string  `json:"kind"`
	Name             string  `json:"name"`
	DisplayName      string  `json:"display_name"`
	Description      *string `json:"description"`
	Category         *string `json:"category"`
	IconURL          *string `json:"icon_url"`
	WebsiteURL       *string `json:"website_url"`
	DocumentationURL *string `json:"documentation_url"`
}

// HubStackProfile is one public stack profile of Ankra or a verified
// publisher. ID is what a launch instantiates.
type HubStackProfile struct {
	Kind              string   `json:"kind"`
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       *string  `json:"description"`
	Category          string   `json:"category"`
	Tags              []string `json:"tags"`
	LogoURL           *string  `json:"logo_url"`
	CurrentVersion    int      `json:"current_version"`
	PublisherName     string   `json:"publisher_name"`
	PublisherSlug     *string  `json:"publisher_slug"`
	PublisherIsAnkra  bool     `json:"publisher_is_ankra"`
	PublisherVerified bool     `json:"publisher_verified"`
	UpdatedAt         string   `json:"updated_at"`
}

// HubMCPServer is one curated MCP server. Key is the adapter key a
// registration pairs with.
type HubMCPServer struct {
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	DocsURL     string `json:"docs_url"`
	Transport   string `json:"transport"`
	IsHosted    bool   `json:"is_hosted"`
}

// HubCatalogue is the public Ankra Hub document.
type HubCatalogue struct {
	GeneratedAt   string            `json:"generated_at"`
	Addons        []HubAddon        `json:"addons"`
	StackProfiles []HubStackProfile `json:"stack_profiles"`
	MCPServers    []HubMCPServer    `json:"mcp_servers"`
}

// hubHTTPClient reads the catalogue behind the client's path check.
var hubHTTPClient = NewGuardedHTTPClient(30 * time.Second)

// FetchHubCatalogue reads the public catalogue from the platform at baseURL
// without a credential, so it works before `ankra login`.
func FetchHubCatalogue(ctx context.Context, baseURL string) (*HubCatalogue, error) {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+HubCataloguePath, nil)
	if requestError != nil {
		return nil, requestError
	}
	request.Header.Set("Accept", "application/json")
	response, responseError := hubHTTPClient.Do(request)
	if responseError != nil {
		return nil, responseError
	}
	defer closeBody(response)
	if response.StatusCode == http.StatusNotFound {
		return nil, ErrHubUnavailable
	}
	if response.StatusCode != http.StatusOK {
		return nil, newUnexpectedResponseErrorWithMessage(response.StatusCode,
			fmt.Sprintf("unexpected status: %s", response.Status))
	}
	var catalogue HubCatalogue
	if decodeError := json.NewDecoder(io.LimitReader(response.Body, maxResponseBodySize)).Decode(&catalogue); decodeError != nil {
		return nil, fmt.Errorf("decode Ankra Hub catalogue: %w", decodeError)
	}
	return &catalogue, nil
}
