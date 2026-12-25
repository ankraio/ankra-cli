package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"ankra/internal/client"
	"ankra/internal/hiddenunicode"
)

// hubKinds are the entry kinds `ankra hub list --kind` accepts.
var hubKinds = []string{"addon", "stack_profile", "mcp_server"}

var hubCmd = &cobra.Command{
	Use:   "hub",
	Short: "Browse Ankra Hub: add-ons, stack profiles and MCP servers",
	Long: `Browse Ankra Hub, the public catalogue of what an organisation can install
from Ankra: the curated add-ons, the stack profiles Ankra and verified
publishers share, and the curated MCP servers.

Browsing needs no sign-in. Installing an entry uses the command for its kind:
add an add-on to a stack ('ankra cluster stacks'), launch a stack profile
('ankra stack-profiles'), or connect an MCP server
('ankra org mcp-servers add --adapter <key>').`,
	Hidden: true,
}

var hubListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List the Ankra Hub catalogue",
	Example: "  ankra hub list\n  ankra hub list --kind mcp_server\n  ankra hub list -o json",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		kind, _ := cmd.Flags().GetString("kind")
		if kind != "" && !slices.Contains(hubKinds, kind) {
			return withExitCode(exitUsage, fmt.Errorf("--kind must be one of %s", strings.Join(hubKinds, ", ")))
		}
		baseURL := viper.GetString("base-url")
		if baseURL == "" {
			baseURL = defaultBaseURL
		}
		baseURL, normaliseError := client.NormalizeBaseURL(baseURL, os.Getenv(envAllowInsecureHTTP) == "1")
		if normaliseError != nil {
			return fmt.Errorf("invalid base URL: %w", normaliseError)
		}
		requestContext, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
		defer cancel()
		catalogue, catalogueError := client.FetchHubCatalogue(requestContext, baseURL)
		if errors.Is(catalogueError, client.ErrHubUnavailable) {
			return withExitCode(exitNotFound, catalogueError)
		}
		if catalogueError != nil {
			return fmt.Errorf("read the Ankra Hub catalogue: %w", catalogueError)
		}
		filtered := filterHubCatalogue(*catalogue, kind)
		if handled, renderError := renderStructured(cmd, filtered); handled || renderError != nil {
			return renderError
		}
		renderHubCatalogue(cmd, filtered)
		return nil
	},
}

// filterHubCatalogue keeps only the section of the given kind; an empty kind
// keeps every section.
func filterHubCatalogue(catalogue client.HubCatalogue, kind string) client.HubCatalogue {
	if kind == "" {
		return catalogue
	}
	filtered := client.HubCatalogue{
		GeneratedAt:   catalogue.GeneratedAt,
		Addons:        []client.HubAddon{},
		StackProfiles: []client.HubStackProfile{},
		MCPServers:    []client.HubMCPServer{},
	}
	switch kind {
	case "addon":
		filtered.Addons = catalogue.Addons
	case "stack_profile":
		filtered.StackProfiles = catalogue.StackProfiles
	case "mcp_server":
		filtered.MCPServers = catalogue.MCPServers
	}
	return filtered
}

func optionalHubText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// hubText removes invisible Unicode from a catalogue field before it reaches
// the terminal: publisher-written names are untrusted text.
func hubText(value string) string {
	stripped, _ := hiddenunicode.Strip(value)
	return stripped
}

func renderHubCatalogue(cmd *cobra.Command, catalogue client.HubCatalogue) {
	out := cmd.OutOrStdout()
	if len(catalogue.Addons)+len(catalogue.StackProfiles)+len(catalogue.MCPServers) == 0 {
		_, _ = fmt.Fprintln(out, "Ankra Hub lists nothing yet.")
		return
	}
	hubTable := table.NewWriter()
	hubTable.SetOutputMirror(out)
	hubTable.SetStyle(table.StyleRounded)
	hubTable.AppendHeader(table.Row{"KIND", "INSTALL BY", "NAME", "CATEGORY", "PUBLISHER"})
	for _, addon := range catalogue.Addons {
		hubTable.AppendRow(table.Row{"add-on", hubText(addon.Name), hubText(addon.DisplayName),
			hubText(optionalHubText(addon.Category)), "Ankra"})
	}
	for _, profile := range catalogue.StackProfiles {
		publisher := hubText(profile.PublisherName)
		if profile.PublisherVerified && !profile.PublisherIsAnkra {
			publisher += " (verified)"
		}
		hubTable.AppendRow(table.Row{"stack profile", profile.ID, hubText(profile.Name),
			hubText(profile.Category), publisher})
	}
	for _, server := range catalogue.MCPServers {
		hubTable.AppendRow(table.Row{"MCP server", hubText(server.Key), hubText(server.DisplayName),
			server.Transport, ""})
	}
	hubTable.Render()
}

func init() {
	setRequiresAuth(hubCmd, false)
	hubListCmd.Flags().String("kind", "", "Only one kind: "+strings.Join(hubKinds, ", "))
	registerStructuredOutputFlags(hubListCmd)
	hubCmd.AddCommand(hubListCmd)
	rootCmd.AddCommand(hubCmd)
}
