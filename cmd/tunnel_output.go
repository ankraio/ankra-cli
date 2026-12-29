package cmd

import (
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func tunnelHostnameNames(hostnames []client.TunnelHostname) string {
	names := make([]string, 0, len(hostnames))
	for _, hostname := range hostnames {
		names = append(names, hostname.Hostname)
	}
	return strings.Join(names, ", ")
}

func tunnelLastConnected(tunnel client.Tunnel) string {
	if tunnel.LastConnectedAt == nil {
		return "never"
	}
	return tunnel.LastConnectedAt.Local().Format(time.DateTime)
}

func printTunnels(output io.Writer, tunnels []client.Tunnel) error {
	if len(tunnels) == 0 {
		_, writeError := fmt.Fprintln(output, "No tunnels yet. A tunnel gives a service without a public address a hostname of yours: 'ankra tunnel create --help'.")
		return writeError
	}
	table := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	boxRow(table, "NAME", "STATUS", "HOSTNAMES", "CONNECTORS", "LAST CONNECTED", "ID")
	for _, tunnel := range tunnels {
		hostnames := "-"
		if len(tunnel.Hostnames) > 0 {
			hostnames = tunnel.Hostnames[0].Hostname
		}
		if len(tunnel.Hostnames) > 1 {
			hostnames += fmt.Sprintf(" and %d more", len(tunnel.Hostnames)-1)
		}
		boxRow(table, tunnel.Name, tunnel.Status, hostnames, len(tunnel.Connectors), tunnelLastConnected(tunnel), tunnel.ID)
	}
	return table.Flush()
}

func printTunnelAnswer(command *cobra.Command, answer *client.TunnelResponse) error {
	if isRendered, renderError := renderStructured(command, answer); isRendered || renderError != nil {
		return renderError
	}
	return printTunnel(command.OutOrStdout(), answer.Tunnel)
}

func printTunnel(output io.Writer, tunnel client.Tunnel) error {
	table := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	boxRow(table, "Name:", tunnel.Name)
	boxRow(table, "ID:", tunnel.ID)
	boxRow(table, "Status:", tunnel.Status)
	boxRow(table, "Last connected:", tunnelLastConnected(tunnel))
	if tunnel.ManagedClusterID != nil {
		boxRow(table, "Managed by Ankra:", "for cluster "+*tunnel.ManagedClusterID+", read-only")
	}
	if flushError := table.Flush(); flushError != nil {
		return flushError
	}
	if len(tunnel.Hostnames) == 0 {
		if _, writeError := fmt.Fprintln(output, "\nIt publishes no hostname yet."); writeError != nil {
			return writeError
		}
	} else {
		_, _ = fmt.Fprintln(output)
		boxRow(table, "HOSTNAME", "ORIGIN", "DNS ZONE")
		for _, hostname := range tunnel.Hostnames {
			boxRow(table, "https://"+hostname.Hostname, hostname.OriginURL, hostname.ZoneName)
		}
		if flushError := table.Flush(); flushError != nil {
			return flushError
		}
	}
	if len(tunnel.Connectors) == 0 {
		_, writeError := fmt.Fprintln(output, "\nNo connector is connected.")
		return writeError
	}
	_, _ = fmt.Fprintln(output)
	boxRow(table, "CONNECTOR", "FROM", "CONNECTED SINCE")
	for _, connector := range tunnel.Connectors {
		boxRow(table, connector.Name, connector.Remote, connector.ConnectedAt.Local().Format(time.DateTime))
	}
	return table.Flush()
}

// hasLoopbackOrigin says whether an origin is on the machine the connector runs on, which a container reaches only on
// the host's own network.
func hasLoopbackOrigin(hostnames []client.TunnelHostname) bool {
	for _, hostname := range hostnames {
		origin, parseError := url.Parse(hostname.OriginURL)
		if parseError != nil {
			continue
		}
		address, addressError := netip.ParseAddr(origin.Hostname())
		if strings.EqualFold(origin.Hostname(), "localhost") || (addressError == nil && address.IsLoopback()) {
			return true
		}
	}
	return false
}

// tunnelDockerCommand runs the connector. With a token file the token reaches docker through the environment, so it is
// in no command line and no shell history.
func tunnelDockerCommand(minted *client.MintedTunnel, tokenFilePath string) string {
	environment, token := "", "="+shellWordOrQuoted(minted.Token)
	if tokenFilePath != "" {
		environment, token = `ANKRA_TUNNEL_TOKEN="$(cat -- `+shellWordOrQuoted(tokenFilePath)+")\" \\\n", ""
	}
	network := ""
	if hasLoopbackOrigin(minted.Tunnel.Hostnames) {
		network = "--network host "
	}
	return environment + "docker run -d --name " + shellWordOrQuoted("ankra-tunnel-"+minted.Tunnel.Name) + " --restart unless-stopped " + network + "\\\n" +
		"  -e ANKRA_TUNNEL_RELAY=" + shellWordOrQuoted(minted.Tunnel.Install.RelayAddress) + " \\\n" +
		"  -e ANKRA_TUNNEL_TOKEN" + token + " \\\n" +
		"  " + shellWordOrQuoted(*minted.Tunnel.Install.Image)
}

func printMintedTunnel(output io.Writer, minted *client.MintedTunnel, tokenFilePath string, headline string, replacesConnector bool) error {
	lines := []string{headline + ".", ""}
	for _, hostname := range minted.Tunnel.Hostnames {
		lines = append(lines, "  https://"+pagesTerminalText(hostname.Hostname)+" -> "+pagesTerminalText(hostname.OriginURL))
	}
	if len(minted.Tunnel.Hostnames) == 0 {
		lines = append(lines, "  It publishes no hostname yet: 'ankra tunnel add-hostname "+minted.Tunnel.Name+" <hostname>=<origin URL>' adds one.")
	}
	lines = append(lines, "")
	install := minted.Tunnel.Install
	hasDockerCommand := install.Image != nil && *install.Image != "" && install.RelayAddress != ""
	switch {
	case hasDockerCommand:
		if replacesConnector {
			lines = append(lines, "Remove the connector that runs with the old token:", "", "docker rm -f "+shellWordOrQuoted("ankra-tunnel-"+minted.Tunnel.Name), "")
		}
		lines = append(lines, "Run the connector on a machine that reaches your service:", "", tunnelDockerCommand(minted, tokenFilePath), "")
		if hasLoopbackOrigin(minted.Tunnel.Hostnames) {
			lines = append(lines, "--network host lets the connector reach localhost of that machine. On Docker Desktop, turn on host networking in its settings first.")
		}
	case tokenFilePath == "":
		lines = append(lines, "Token: "+pagesTerminalText(minted.Token), "")
	}
	if tokenFilePath != "" {
		lines = append(lines, "The token is in "+tokenFilePath+" (mode 0600) and cannot be read back from Ankra, so keep that file or store the token as a secret.")
	} else {
		if hasDockerCommand {
			lines = append(lines, "This command contains the tunnel's token, so running it leaves the token in your shell history; --token-file avoids that.")
		}
		lines = append(lines, "The token is shown this once and cannot be read back. Store it as a secret; 'ankra tunnel rotate-token' replaces it.")
	}
	_, writeError := fmt.Fprintln(output, strings.Join(lines, "\n"))
	return writeError
}
