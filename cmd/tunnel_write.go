package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const tunnelHostnameFlagHelp = "A hostname and where its requests go, as <hostname>=<origin URL>; repeat for several"

func tunnelUsageError(format string, values ...any) error {
	return withExitCode(exitUsage, fmt.Errorf(format, values...))
}

// parseTunnelHostname reads <hostname>=<origin URL>. An origin that is refused is not repeated: it may hold a password.
func parseTunnelHostname(value string) (client.TunnelHostnameInput, error) {
	hostname, origin, hasOrigin := strings.Cut(value, "=")
	hostname, origin = normalizedTunnelHostname(hostname), strings.TrimSpace(origin)
	if !hasOrigin || hostname == "" || origin == "" {
		return client.TunnelHostnameInput{}, tunnelUsageError("give a hostname as <hostname>=<origin URL>, such as app.example.com=http://localhost:3000")
	}
	parsed, parseError := url.Parse(origin)
	if parseError != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return client.TunnelHostnameInput{}, tunnelUsageError("the origin of %s must be an http or https URL without a login, query or fragment, such as http://localhost:3000", hostname)
	}
	return client.TunnelHostnameInput{Hostname: hostname, OriginURL: parsed.String()}, nil
}

func tunnelHostnamesFromFlags(command *cobra.Command) ([]client.TunnelHostnameInput, error) {
	values, flagError := command.Flags().GetStringArray("hostname")
	if flagError != nil {
		return nil, flagError
	}
	hostnames := make([]client.TunnelHostnameInput, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		hostname, parseError := parseTunnelHostname(value)
		if parseError != nil {
			return nil, parseError
		}
		if seen[hostname.Hostname] {
			return nil, tunnelUsageError("--hostname names %s more than once", hostname.Hostname)
		}
		seen[hostname.Hostname] = true
		hostnames = append(hostnames, hostname)
	}
	return hostnames, nil
}

// tunnelTokenFile is the file --token-file names. It is created before anything is sent, so a path that cannot be
// written costs neither a created tunnel nor a working token. The zero value is a command without the flag.
type tunnelTokenFile struct {
	path string
	file *os.File
}

func openTunnelTokenFile(command *cobra.Command) (*tunnelTokenFile, error) {
	path := mustFlagString(command, "token-file")
	if path == "" {
		if command.Flags().Changed("token-file") {
			return nil, tunnelUsageError("--token-file needs a path")
		}
		return &tunnelTokenFile{}, nil
	}
	file, createError := createTokenFile(path)
	if errors.Is(createError, os.ErrExist) {
		return nil, tunnelUsageError("--token-file %q already exists; pass a new path so an existing secret is never overwritten", path)
	}
	if createError != nil {
		return nil, fmt.Errorf("create --token-file, nothing was changed: %w", createError)
	}
	return &tunnelTokenFile{path: path, file: file}, nil
}

// discard removes the file when it did not get a token.
func (tokenFile *tunnelTokenFile) discard() {
	if tokenFile.file == nil {
		return
	}
	_ = tokenFile.file.Close()
	_ = os.Remove(tokenFile.path)
}

func registerTunnelTokenFileFlag(command *cobra.Command) {
	command.Flags().String("token-file", "", "Write the token to this new file (mode 0600) instead of printing it")
}

// deliverTunnelToken hands the minted token over once: to the token file, or else in the one document or text printed.
func deliverTunnelToken(command *cobra.Command, minted *client.MintedTunnel, tokenFile *tunnelTokenFile, headline string, replacesConnector bool) error {
	if tokenFile.file != nil {
		if writeError := writeTokenFile(tokenFile.file, minted.Token); writeError != nil {
			tokenFile.discard()
			return fmt.Errorf("%s, but its token could not be written to %s: %w; the token cannot be read back, so run "+
				"'ankra tunnel rotate-token %s' for a new one", headline, tokenFile.path, writeError, minted.Tunnel.Name)
		}
		document, documentError := tunnelDocumentWithTokenFile(minted, tokenFile.path)
		if documentError != nil {
			return documentError
		}
		if isRendered, renderError := renderStructured(command, document); isRendered || renderError != nil {
			return renderError
		}
	} else if isRendered, renderError := renderStructured(command, minted); isRendered || renderError != nil {
		return renderError
	}
	return printMintedTunnel(command.OutOrStdout(), minted, tokenFile.path, headline, replacesConnector)
}

// tunnelDocumentWithTokenFile is the platform's answer with the token replaced by the file that holds it.
func tunnelDocumentWithTokenFile(minted *client.MintedTunnel, path string) (client.RawDocument, error) {
	document := map[string]json.RawMessage{}
	raw := []byte(minted.RawJSON())
	if len(raw) == 0 {
		encoded, encodeError := json.Marshal(minted)
		if encodeError != nil {
			return client.RawDocument{}, fmt.Errorf("render tunnel: %w", encodeError)
		}
		raw = encoded
	}
	if decodeError := json.Unmarshal(raw, &document); decodeError != nil {
		return client.RawDocument{}, fmt.Errorf("render tunnel: %w", decodeError)
	}
	encodedPath, pathError := json.Marshal(path)
	if pathError != nil {
		return client.RawDocument{}, fmt.Errorf("render tunnel: %w", pathError)
	}
	delete(document, "token")
	document["token_file"] = encodedPath
	encoded, encodeError := json.Marshal(document)
	if encodeError != nil {
		return client.RawDocument{}, fmt.Errorf("render tunnel: %w", encodeError)
	}
	return client.NewRawDocument(encoded), nil
}

func newTunnelCreateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a tunnel and show how to run its connector",
		Long: `Create a tunnel, which publishes each --hostname on the internet and forwards its requests to the origin URL as the
connector reaches it. The hostname must be in one of your organisation's verified Ankra Cloud DNS zones and have no
A, AAAA or CNAME record yet.

Prints the docker command that starts the connector, with the tunnel's token in it. Run it on a machine that reaches
the origin. The token is shown this once and cannot be read back; --token-file writes it to a new file (mode 0600) and
leaves it out of the output, -o json included. Needs an organisation admin.`,
		Example: `  # Publish what listens on port 3000 of this machine, then run the printed command here
  ankra tunnel create production --hostname app.example.com=http://localhost:3000
  ankra tunnel create production --hostname app.example.com=http://web:8080 --hostname api.example.com=http://api:8080 --token-file ./tunnel-token`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			hostnames, hostnamesError := tunnelHostnamesFromFlags(command)
			if hostnamesError != nil {
				return hostnamesError
			}
			tokenFile, tokenFileError := openTunnelTokenFile(command)
			if tokenFileError != nil {
				return tokenFileError
			}
			ctx, cancel := tunnelContext(command)
			defer cancel()
			minted, createError := apiClient.CreateTunnel(ctx, arguments[0], hostnames)
			if createError != nil {
				tokenFile.discard()
				if isTunnelOutcomeUnknown(createError) {
					return fmt.Errorf("create tunnel %q: %w; it may exist anyway: check 'ankra tunnel list', and if it is there, 'ankra tunnel rotate-token' gives it a token you can use", arguments[0], createError)
				}
				return fmt.Errorf("create tunnel %q: %w", arguments[0], createError)
			}
			return deliverTunnelToken(command, minted, tokenFile, fmt.Sprintf("Tunnel %q created", minted.Tunnel.Name), false)
		},
	}
	command.Flags().StringArray("hostname", nil, tunnelHostnameFlagHelp)
	registerTunnelTokenFileFlag(command)
	registerStructuredOutputFlags(command)
	return command
}

func newTunnelRotateTokenCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "rotate-token <tunnel>",
		Short: "Replace a tunnel's token and disconnect the connectors that use the old one",
		Long: `Replace a tunnel's token, for example when it leaked or was lost. The old token stops working within seconds, and the
tunnel's hostnames do not reach your service until a connector runs with the new one.

Prints the docker command that starts a connector with the new token, which is shown this once; --token-file writes the
token to a new file (mode 0600) and leaves it out of the output, -o json included. Needs an organisation admin.`,
		Example: "  ankra tunnel rotate-token production\n  ankra tunnel rotate-token production --token-file ./tunnel-token",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			tokenFile, tokenFileError := openTunnelTokenFile(command)
			if tokenFileError != nil {
				return tokenFileError
			}
			tunnel, findError := findChangeableTunnel(command, arguments[0])
			if findError != nil {
				tokenFile.discard()
				return findError
			}
			ctx, cancel := tunnelContext(command)
			defer cancel()
			minted, rotateError := apiClient.RotateTunnelToken(ctx, tunnel.ID)
			if rotateError != nil {
				tokenFile.discard()
				if isTunnelOutcomeUnknown(rotateError) {
					return fmt.Errorf("replace the token of tunnel %q: %w; the old token may have stopped working: run the command again for a new one", tunnel.Name, rotateError)
				}
				return fmt.Errorf("replace the token of tunnel %q: %w", tunnel.Name, rotateError)
			}
			return deliverTunnelToken(command, minted, tokenFile, fmt.Sprintf("Token of tunnel %q replaced", minted.Tunnel.Name), true)
		},
	}
	registerTunnelTokenFileFlag(command)
	registerStructuredOutputFlags(command)
	return command
}

func newTunnelUpdateCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "update <tunnel>",
		Short: "Rename a tunnel or replace its complete list of hostnames",
		Long: "Change a tunnel's name, its hostnames or both. The --hostname flags are the complete new list: a hostname you leave out stops reaching your service. " +
			"To change one hostname use 'ankra tunnel add-hostname' or 'ankra tunnel remove-hostname'. Connectors keep running and need no restart. Needs an organisation admin.",
		Example: "  ankra tunnel update production --hostname app.example.com=http://localhost:3000 --hostname api.example.com=http://localhost:4000\n" +
			"  ankra tunnel update production --name staging",
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			change := client.TunnelChange{}
			if command.Flags().Changed("name") {
				name := mustFlagString(command, "name")
				if name == "" {
					return tunnelUsageError("--name needs a value")
				}
				change.Name = &name
			}
			if command.Flags().Changed("hostname") {
				hostnames, hostnamesError := tunnelHostnamesFromFlags(command)
				if hostnamesError != nil {
					return hostnamesError
				}
				change.Hostnames = &hostnames
			}
			if change.Name == nil && change.Hostnames == nil {
				return tunnelUsageError("give --name, --hostname or both")
			}
			tunnel, findError := findChangeableTunnel(command, arguments[0])
			if findError != nil {
				return findError
			}
			return changeTunnel(command, tunnel, change)
		},
	}
	command.Flags().String("name", "", "New name of the tunnel")
	command.Flags().StringArray("hostname", nil, tunnelHostnameFlagHelp+". Replaces the complete list")
	registerStructuredOutputFlags(command)
	return command
}

func changeTunnel(command *cobra.Command, tunnel client.Tunnel, change client.TunnelChange) error {
	ctx, cancel := tunnelContext(command)
	defer cancel()
	answer, updateError := apiClient.UpdateTunnel(ctx, tunnel.ID, change)
	if updateError != nil {
		return fmt.Errorf("change tunnel %q: %w", tunnel.Name, updateError)
	}
	return printTunnelAnswer(command, answer)
}

func tunnelHostnameInputs(hostnames []client.TunnelHostname) []client.TunnelHostnameInput {
	inputs := make([]client.TunnelHostnameInput, 0, len(hostnames)+1)
	for _, hostname := range hostnames {
		inputs = append(inputs, client.TunnelHostnameInput{Hostname: hostname.Hostname, OriginURL: hostname.OriginURL})
	}
	return inputs
}

func newTunnelAddHostnameCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "add-hostname <tunnel> <hostname>=<origin URL>",
		Short: "Publish one more hostname through a tunnel",
		Long: "Publish one more hostname through a tunnel and leave its other hostnames as they are. A hostname the tunnel already publishes with another origin is refused; " +
			"'ankra tunnel update' changes an origin. Needs an organisation admin.",
		Example: "  ankra tunnel add-hostname production api.example.com=http://localhost:4000",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			added, parseError := parseTunnelHostname(arguments[1])
			if parseError != nil {
				return parseError
			}
			tunnel, findError := findChangeableTunnel(command, arguments[0])
			if findError != nil {
				return findError
			}
			for _, hostname := range tunnel.Hostnames {
				if normalizedTunnelHostname(hostname.Hostname) != added.Hostname {
					continue
				}
				if hostname.OriginURL != added.OriginURL {
					return tunnelUsageError("tunnel %q already publishes %s with the origin %s; 'ankra tunnel update' changes it", tunnel.Name, added.Hostname, hostname.OriginURL)
				}
				ctx, cancel := tunnelContext(command)
				defer cancel()
				answer, readError := apiClient.GetTunnel(ctx, tunnel.ID)
				if readError != nil {
					return fmt.Errorf("get tunnel %q: %w", tunnel.Name, readError)
				}
				_, _ = fmt.Fprintf(command.ErrOrStderr(), "Tunnel %q already publishes %s with this origin, so nothing was changed.\n", tunnel.Name, added.Hostname)
				return printTunnelAnswer(command, answer)
			}
			hostnames := append(tunnelHostnameInputs(tunnel.Hostnames), added)
			return changeTunnel(command, tunnel, client.TunnelChange{Hostnames: &hostnames})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newTunnelRemoveHostnameCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "remove-hostname <tunnel> <hostname>",
		Short:   "Stop publishing one hostname through a tunnel",
		Long:    "Stop publishing one hostname through a tunnel and leave its other hostnames as they are. Needs an organisation admin.",
		Example: "  ankra tunnel remove-hostname production api.example.com",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			tunnel, findError := findChangeableTunnel(command, arguments[0])
			if findError != nil {
				return findError
			}
			removed := normalizedTunnelHostname(arguments[1])
			kept := make([]client.TunnelHostname, 0, len(tunnel.Hostnames))
			for _, hostname := range tunnel.Hostnames {
				if normalizedTunnelHostname(hostname.Hostname) != removed {
					kept = append(kept, hostname)
				}
			}
			if len(kept) == len(tunnel.Hostnames) {
				return withExitCode(exitNotFound, fmt.Errorf("tunnel %q does not publish %q; 'ankra tunnel get %s' shows its hostnames", tunnel.Name, arguments[1], tunnel.Name))
			}
			hostnames := tunnelHostnameInputs(kept)
			return changeTunnel(command, tunnel, client.TunnelChange{Hostnames: &hostnames})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}
