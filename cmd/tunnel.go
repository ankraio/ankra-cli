package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const tunnelRequestTimeout = 60 * time.Second

var tunnelCmd = &cobra.Command{
	Use:   "tunnel",
	Short: "Publish a service that has no public address on a hostname of yours",
	Long: `An Ankra Tunnel gives a service that only has outbound internet access, such as one on a laptop, behind NAT or in a
private network, a public HTTPS hostname in one of your organisation's Ankra Cloud DNS zones.

You run a small connector next to the service. It dials out, and requests to the hostname reach the service through it,
so no port has to be opened. 'ankra tunnel create' prints the command that starts the connector.

A <tunnel> argument is a tunnel's name or its id. Creating and changing tunnels needs an organisation admin.`,
	Example: `  # Publish what listens on port 3000 of this machine, then run the printed command here
  ankra tunnel create production --hostname app.example.com=http://localhost:3000
  ankra tunnel get production`,
}

func tunnelContext(command *cobra.Command) (context.Context, context.CancelFunc) {
	return context.WithTimeout(command.Context(), tunnelRequestTimeout)
}

// findTunnel reads the tunnel a <tunnel> argument names. An id is read directly, a name is looked up in the list.
func findTunnel(command *cobra.Command, reference string) (client.Tunnel, error) {
	ctx, cancel := tunnelContext(command)
	defer cancel()
	if identifier, parseError := uuid.Parse(reference); parseError == nil {
		answer, readError := apiClient.GetTunnel(ctx, identifier.String())
		if readError != nil {
			return client.Tunnel{}, fmt.Errorf("get tunnel %q: %w", reference, readError)
		}
		return answer.Tunnel, nil
	}
	list, listError := apiClient.ListTunnels(ctx)
	if listError != nil {
		return client.Tunnel{}, fmt.Errorf("find tunnel %q: %w", reference, listError)
	}
	for _, tunnel := range list.Items {
		if tunnel.Name == reference {
			return tunnel, nil
		}
	}
	return client.Tunnel{}, withExitCode(exitNotFound, fmt.Errorf("there is no tunnel named %q in this organisation; 'ankra tunnel list' shows them", reference))
}

// findChangeableTunnel reads a tunnel and refuses one Ankra runs for a cluster, which the platform keeps read-only.
func findChangeableTunnel(command *cobra.Command, reference string) (client.Tunnel, error) {
	tunnel, findError := findTunnel(command, reference)
	if findError != nil {
		return client.Tunnel{}, findError
	}
	if tunnel.ManagedClusterID != nil {
		return client.Tunnel{}, fmt.Errorf("change tunnel %q: %w", tunnel.Name, client.NewTunnelRefusal(http.StatusConflict, client.TunnelReasonManagedByPlatform))
	}
	return tunnel, nil
}

func newTunnelListCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "list",
		Short:   "List the organisation's tunnels",
		Long:    "List the organisation's tunnels, newest first, with their status, public hostnames and connected connectors.",
		Example: "  ankra tunnel list\n  ankra tunnel list -o json",
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx, cancel := tunnelContext(command)
			defer cancel()
			list, listError := apiClient.ListTunnels(ctx)
			if listError != nil {
				return fmt.Errorf("list tunnels: %w", listError)
			}
			if isRendered, renderError := renderStructured(command, list); isRendered || renderError != nil {
				return renderError
			}
			return printTunnels(command.OutOrStdout(), list.Items)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newTunnelGetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "get <tunnel>",
		Short:   "Show a tunnel's status, hostnames and connectors",
		Long:    "Show a tunnel: whether a connector is connected, the hostnames it publishes and where each goes, and the connectors connected now. The token is never shown; 'ankra tunnel rotate-token' makes a new one.",
		Example: "  ankra tunnel get production",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			tunnelID := arguments[0]
			if _, parseError := uuid.Parse(tunnelID); parseError != nil {
				tunnel, findError := findTunnel(command, tunnelID)
				if findError != nil {
					return findError
				}
				tunnelID = tunnel.ID
			}
			ctx, cancel := tunnelContext(command)
			defer cancel()
			answer, readError := apiClient.GetTunnel(ctx, tunnelID)
			if readError != nil {
				return fmt.Errorf("get tunnel %q: %w", arguments[0], readError)
			}
			return printTunnelAnswer(command, answer)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

type deletedTunnel struct {
	ID      string `json:"id" yaml:"id"`
	Name    string `json:"name" yaml:"name"`
	Deleted bool   `json:"deleted" yaml:"deleted"`
}

func newTunnelDeleteCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "delete <tunnel>",
		Short: "Delete a tunnel, so its hostnames stop reaching your service",
		Long: "Delete a tunnel. Its hostnames stop reaching your service, its connectors are disconnected and its token stops working. " +
			"Asks first; --yes skips the question.",
		Example: "  ankra tunnel delete production\n  ankra tunnel delete production --yes",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			tunnel, findError := findChangeableTunnel(command, arguments[0])
			if findError != nil {
				return findError
			}
			consequence := "It publishes no hostname, and its token stops working."
			if len(tunnel.Hostnames) > 0 {
				consequence = "These hostnames stop reaching your service, and its token stops working: " + tunnelHostnameNames(tunnel.Hostnames) + "."
			}
			question := fmt.Sprintf("Delete tunnel %q? %s [y/N]: ", tunnel.Name, consequence)
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), question, mustFlagBool(command, "yes")); confirmError != nil {
				return confirmError
			}
			ctx, cancel := tunnelContext(command)
			defer cancel()
			if deleteError := apiClient.DeleteTunnel(ctx, tunnel.ID); deleteError != nil {
				return fmt.Errorf("delete tunnel %q: %w", tunnel.Name, deleteError)
			}
			if isRendered, renderError := renderStructured(command, deletedTunnel{ID: tunnel.ID, Name: tunnel.Name, Deleted: true}); isRendered || renderError != nil {
				return renderError
			}
			_, writeError := fmt.Fprintf(command.OutOrStdout(), "Tunnel %q deleted.\n", tunnel.Name)
			return writeError
		},
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

// isTunnelOutcomeUnknown says whether a failed create or rotation may have happened anyway: the answer was lost,
// unreadable or a server failure, rather than a refusal.
func isTunnelOutcomeUnknown(requestError error) bool {
	var refusal *client.TunnelRefusalError
	var permissionDenied *client.PermissionDeniedError
	var billingRestricted *client.BillingRestrictedError
	if isRefusedBeforeSending(requestError) || errors.Is(requestError, client.ErrUnauthorized) || errors.Is(requestError, client.ErrTunnelsNotAvailable) ||
		errors.As(requestError, &refusal) || errors.As(requestError, &permissionDenied) || errors.As(requestError, &billingRestricted) {
		return false
	}
	var unexpected *client.UnexpectedResponseError
	if errors.As(requestError, &unexpected) {
		return unexpected.StatusCode < 400 || unexpected.StatusCode >= 500
	}
	return true
}

func normalizedTunnelHostname(hostname string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
}

func init() {
	tunnelCmd.AddCommand(newTunnelListCommand(), newTunnelGetCommand(), newTunnelCreateCommand(), newTunnelUpdateCommand(),
		newTunnelAddHostnameCommand(), newTunnelRemoveHostnameCommand(), newTunnelRotateTokenCommand(), newTunnelDeleteCommand())
	rootCmd.AddCommand(tunnelCmd)
}
