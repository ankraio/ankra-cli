package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const oneTimeCredentialHelp = `Without --endpoint the test uses the source the cluster already has. A credential
you give here is used for this test only and is not stored; it is read from stdin
or a hidden prompt, never from a flag. Without one, the source's stored credential
is used, also when you name another endpoint. The command exits 1 when the test
fails.`

func registerSourceTestFlags(command *cobra.Command) {
	command.Flags().String("endpoint", "", "Address to test (default: the source the cluster has)")
	command.Flags().String("credential-name", "", "Stored credential of the cluster to test with")
	command.Flags().String("tenant-id", "", "Tenant to query")
	command.Flags().String("username", "", "User to test with; the password is read from --password-stdin or a hidden prompt")
	command.Flags().Bool("password-stdin", false, "Read the password for --username from stdin")
	command.Flags().Bool("token-stdin", false, "Read a bearer token to test with from stdin")
	command.Flags().Bool("verify-tls", false, "Check the endpoint's TLS certificate")
}

// sourceTestFromFlags reads what to test. The secret is read last, so a usage
// error never consumes stdin or shows a prompt.
func sourceTestFromFlags(command *cobra.Command) (client.ObservabilitySourceTest, error) {
	test := client.ObservabilitySourceTest{}
	test.Endpoint, _ = command.Flags().GetString("endpoint")
	test.CredentialName, _ = command.Flags().GetString("credential-name")
	test.TenantID, _ = command.Flags().GetString("tenant-id")
	if command.Flags().Changed("verify-tls") {
		verify, _ := command.Flags().GetBool("verify-tls")
		test.VerifySSL = &verify
	}
	username, _ := command.Flags().GetString("username")
	hasPasswordOnStdin, _ := command.Flags().GetBool("password-stdin")
	hasTokenOnStdin, _ := command.Flags().GetBool("token-stdin")
	switch {
	case hasTokenOnStdin && (username != "" || hasPasswordOnStdin):
		return test, withExitCode(exitUsage, errors.New("test with a token (--token-stdin) or with a user (--username), not both"))
	case hasPasswordOnStdin && username == "":
		return test, withExitCode(exitUsage, errors.New("--password-stdin needs --username"))
	case test.CredentialName != "" && (hasTokenOnStdin || username != ""):
		return test, withExitCode(exitUsage, errors.New("test with a stored credential (--credential-name) or with one you give here, not both"))
	case hasTokenOnStdin:
		token, readError := readSecretFromStdin(command, "token-stdin", "token")
		if readError != nil {
			return test, readError
		}
		test.Credential = &client.ObservabilitySourceCredential{Token: token}
	case username != "":
		password, readError := readSecretFromStdinOrPrompt(command, "password-stdin", "password")
		if readError != nil {
			return test, readError
		}
		test.Credential = &client.ObservabilitySourceCredential{Username: username, Password: password}
	}
	return test, nil
}

func runSourceTest(command *cobra.Command, sourceName string, run func(ctx context.Context, cluster client.ClusterListItem) (*client.ObservabilitySourceProbe, error)) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	probe, testError := run(ctx, cluster)
	if testError != nil {
		return clusterSettingRouteError("testing the "+sourceName, cluster, testError)
	}
	if format != outputDefault {
		if encodeError := encodeStructured(command.OutOrStdout(), format, probe); encodeError != nil {
			return encodeError
		}
	}
	if !probe.OK {
		reason := probe.Message
		if probe.UpstreamStatusCode != nil {
			reason = fmt.Sprintf("%s (it answered %d)", reason, *probe.UpstreamStatusCode)
		}
		return withExitCode(exitError, fmt.Errorf("the %s of cluster '%s' failed the test: %s", sourceName, cluster.Name, reason))
	}
	if format == outputDefault {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "The %s of cluster '%s' answered.\n", sourceName, cluster.Name)
		if probe.SampleCount != nil {
			_, _ = fmt.Fprintf(command.OutOrStdout(), "The test query read %d %s.\n", *probe.SampleCount, pluralise(*probe.SampleCount, "result", "results"))
		}
	}
	return nil
}

// observabilityWriteError words a change of a cluster's observability settings
// that did not work, or whose outcome is not known. check is the command that
// shows it.
func observabilityWriteError(operation string, check string, cluster client.ClusterListItem, writeError error) error {
	if unconfirmed := unconfirmedWrite(operation+" for cluster '"+cluster.Name+"'", check+" --cluster "+cluster.Name, writeError); unconfirmed != nil {
		return unconfirmed
	}
	return clusterSettingRouteError(operation, cluster, writeError)
}

var errAnswerWithoutOutcome = errors.New("the answer does not say what was done")

// observabilityRemovalCommand builds a command that removes one source or one
// stored credential after a confirmation. check is the command that shows
// whether it is gone.
func observabilityRemovalCommand(command *cobra.Command, operation string, check string,
	consequence func(cluster client.ClusterListItem, arguments []string) string,
	done string,
	remove func(ctx context.Context, clusterID string, arguments []string) (*client.ObservabilityRemoval, error),
) *cobra.Command {
	command.RunE = func(command *cobra.Command, arguments []string) error {
		format, formatError := structuredFormatFromFlags(command)
		if formatError != nil {
			return formatError
		}
		cluster, resolveError := resolveActiveCluster(command)
		if resolveError != nil {
			return resolveError
		}
		if confirmError := confirmOrganisationChange(command, consequence(cluster, arguments)); confirmError != nil {
			return confirmError
		}
		ctx, cancel := hostedLogsContext(command)
		defer cancel()
		removal, removeError := remove(ctx, cluster.ID, arguments)
		if removeError == nil && removal.MarkedForDeletionAt == "" {
			removeError = errAnswerWithoutOutcome
		}
		if removeError != nil {
			return observabilityWriteError(operation, check, cluster, removeError)
		}
		if format != outputDefault {
			return encodeStructured(command.OutOrStdout(), format, removal)
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "%s cluster '%s'.\n", done, cluster.Name)
		return nil
	}
	command.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterMetricsSourceTestCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "test",
		Short: "Test the cluster's metrics source, or one you are about to add",
		Long: `Run a read-only query against a metrics source through the cluster's agent.
Nothing is stored.

` + oneTimeCredentialHelp,
		Example: `  ankra cluster metrics source test
  ankra cluster metrics source test --endpoint http://prometheus.monitoring.svc:9090
  printf %s "$TOKEN" | ankra cluster metrics source test --endpoint https://metrics.example.com --token-stdin`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			test, flagError := sourceTestFromFlags(command)
			if flagError != nil {
				return flagError
			}
			return runSourceTest(command, "metrics source", func(ctx context.Context, cluster client.ClusterListItem) (*client.ObservabilitySourceProbe, error) {
				return apiClient.TestClusterMetricsSource(ctx, cluster.ID, test)
			})
		},
	}
	registerSourceTestFlags(command)
	registerStructuredOutputFlags(command)
	return command
}

func newClusterMetricsSourceRemoveCommand() *cobra.Command {
	return observabilityRemovalCommand(&cobra.Command{
		Use:   "remove",
		Short: "Remove the cluster's metrics source",
		Long: `Remove the cluster's metrics source. Metrics pages, metric alerts and
'ankra cluster metrics query' then have no Prometheus to read for this cluster.
The stored credentials stay; 'ankra cluster metrics source delete-credential'
deletes one.`,
		Example: `  ankra cluster metrics source remove --cluster prod`,
		Args:    cobra.NoArgs,
	}, "removing the metrics source", "ankra cluster metrics source",
		func(cluster client.ClusterListItem, _ []string) string {
			return fmt.Sprintf("This removes the metrics source of cluster '%s'. Ankra then has no Prometheus to read for it.", cluster.Name)
		},
		"Removed the metrics source of",
		func(ctx context.Context, clusterID string, _ []string) (*client.ObservabilityRemoval, error) {
			return apiClient.RemoveClusterMetricsSource(ctx, clusterID)
		})
}

func newClusterMetricsCredentialDeleteCommand() *cobra.Command {
	return observabilityRemovalCommand(&cobra.Command{
		Use:   "delete-credential <credential_name>",
		Short: "Delete a stored credential of the cluster's metrics source",
		Long: `Delete a stored metrics source credential of the cluster. A source that still
uses it can no longer sign in. 'ankra cluster metrics source' names the
credential in use.`,
		Example: `  ankra cluster metrics source delete-credential prometheus-login --cluster prod`,
		Args:    cobra.ExactArgs(1),
	}, "deleting the metrics credential", "ankra cluster metrics source",
		func(cluster client.ClusterListItem, arguments []string) string {
			return fmt.Sprintf("This deletes metrics credential '%s' of cluster '%s'. Its secret cannot be brought back, and a source that uses it can no longer sign in.", arguments[0], cluster.Name)
		},
		"Deleted the metrics credential of",
		func(ctx context.Context, clusterID string, arguments []string) (*client.ObservabilityRemoval, error) {
			return apiClient.DeleteClusterMetricsCredential(ctx, clusterID, arguments[0])
		})
}

func newClusterLogSourceCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "log-source",
		Short: "Show, test and change the log store Ankra reads for a cluster",
		Long: `Show, test and change the log store Ankra reads for a cluster, such as Loki or
OpenSearch. A log store you run elsewhere is declared in the cluster YAML
(spec.log_source) and added with 'ankra cluster apply'; one that Ankra found on
the cluster can be connected with 'connect-detected'.`,
		Example: `  ankra cluster log-source show
  ankra cluster log-source detected`,
	}
	command.AddCommand(
		newClusterLogSourceShowCommand(),
		newClusterLogSourceTestCommand(),
		newClusterLogSourceDetectedCommand(),
		newClusterLogSourceConnectDetectedCommand(),
		newClusterLogSourceRemoveCommand(),
		newClusterLogCredentialDeleteCommand(),
	)
	return command
}

func newClusterLogSourceShowCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "show",
		Short: "Show the cluster's log source",
		Long: `Show the cluster's log source: provider, endpoint, state and the credential it
uses. The credential's password and token are never returned. A cluster without
a log source exits 3.`,
		Example: `  ankra cluster log-source show --cluster prod -o json`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			source, getError := apiClient.GetClusterLogSource(ctx, cluster.ID)
			if getError != nil {
				return clusterSettingRouteError("reading the log source", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, source)
			}
			printClusterLogSource(command.OutOrStdout(), source)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printClusterLogSource(out io.Writer, source *client.ClusterLogSource) {
	_, _ = fmt.Fprintf(out, "Provider:    %s\n", source.Provider)
	_, _ = fmt.Fprintf(out, "Endpoint:    %s\n", source.Endpoint)
	_, _ = fmt.Fprintf(out, "State:       %s\n", source.State)
	_, _ = fmt.Fprintf(out, "TLS checked: %s\n", yesOrNo(source.VerifySSL))
	for _, optional := range []struct {
		label string
		value *string
	}{
		{"Tenant:      ", source.TenantID},
		{"Index:       ", source.IndexPattern},
		{"Credential:  ", source.CredentialName},
	} {
		if optional.value != nil && *optional.value != "" {
			_, _ = fmt.Fprintf(out, "%s%s\n", optional.label, *optional.value)
		}
	}
}

func newClusterLogSourceTestCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "test",
		Short: "Test the cluster's log source, or one you are about to add",
		Long: `Run a read-only query against a log store through the cluster's agent. Nothing
is stored. To test one the cluster does not have yet, give --provider and
--endpoint.

` + oneTimeCredentialHelp,
		Example: `  ankra cluster log-source test
  ankra cluster log-source test --provider loki --endpoint http://loki.logging.svc:3100`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			test, flagError := sourceTestFromFlags(command)
			if flagError != nil {
				return flagError
			}
			test.Provider, _ = command.Flags().GetString("provider")
			test.IndexPattern, _ = command.Flags().GetString("index-pattern")
			return runSourceTest(command, "log source", func(ctx context.Context, cluster client.ClusterListItem) (*client.ObservabilitySourceProbe, error) {
				return apiClient.TestClusterLogSource(ctx, cluster.ID, test)
			})
		},
	}
	registerSourceTestFlags(command)
	command.Flags().String("provider", "", "Kind of log store, such as loki or opensearch")
	command.Flags().String("index-pattern", "", "Index pattern to query, for a log store that has indices")
	registerStructuredOutputFlags(command)
	return command
}

func newClusterLogSourceDetectedCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "detected",
		Short: "Show the log store Ankra found on the cluster",
		Long: `Show the log store Ankra found among the cluster's add-ons, and whether you can
connect it with 'ankra cluster log-source connect-detected'.`,
		Example: `  ankra cluster log-source detected --cluster prod`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			detected, getError := apiClient.GetDetectedClusterLogSource(ctx, cluster.ID)
			if getError != nil {
				return clusterSettingRouteError("reading the detected log store", cluster, getError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, detected)
			}
			printDetectedLogSource(command.OutOrStdout(), cluster, detected)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func printDetectedLogSource(out io.Writer, cluster client.ClusterListItem, detected *client.DetectedLogSource) {
	if detected.Candidate == nil {
		_, _ = fmt.Fprintf(out, "Ankra found no log store on cluster '%s'.\n", cluster.Name)
	} else {
		_, _ = fmt.Fprintf(out, "Found:    %s at %s\n", detected.Candidate.Provider, detected.Candidate.EndpointHost)
		if detected.Candidate.AddonName != "" {
			_, _ = fmt.Fprintf(out, "Add-on:   %s\n", detected.Candidate.AddonName)
		}
	}
	if existing := detected.ExistingSource; existing != nil {
		_, _ = fmt.Fprintf(out, "In use:   %s at %s\n", existing.Provider, existing.EndpointHost)
	}
	switch {
	case detected.Candidate == nil:
	case detected.CanConnect == nil:
		_, _ = fmt.Fprintf(out, "Whether you can connect it could not be checked: %s\n", optionalText(detected.ConnectBlockedReason))
	case *detected.CanConnect:
		_, _ = fmt.Fprintln(out, "Connect it with 'ankra cluster log-source connect-detected'.")
	default:
		_, _ = fmt.Fprintf(out, "It cannot be connected: %s\n", optionalText(detected.ConnectBlockedReason))
	}
}

func newClusterLogSourceConnectDetectedCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "connect-detected",
		Short: "Connect the log store Ankra found on the cluster",
		Long: `Connect the log store Ankra found on the cluster as its log source. Ankra first
runs a read-only query against it and registers it only when that answers. It
needs an organisation admin, a cluster without a log source, and a log store that
takes no credential.`,
		Example: `  ankra cluster log-source connect-detected --cluster prod`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			cluster, resolveError := resolveActiveCluster(command)
			if resolveError != nil {
				return resolveError
			}
			ctx, cancel := hostedLogsContext(command)
			defer cancel()
			detected, getError := apiClient.GetDetectedClusterLogSource(ctx, cluster.ID)
			if getError != nil {
				return clusterSettingRouteError("reading the detected log store", cluster, getError)
			}
			if detected.Candidate == nil {
				return withExitCode(exitNotFound, fmt.Errorf("no log store was found on cluster '%s'", cluster.Name))
			}
			if detected.CanConnect == nil {
				return withExitCode(exitBlocked, fmt.Errorf(
					"whether you can connect the log store on cluster '%s' could not be checked: %s. Nothing was changed. Check again with 'ankra cluster log-source detected --cluster %s'",
					cluster.Name, optionalText(detected.ConnectBlockedReason), cluster.Name))
			}
			if !*detected.CanConnect {
				return withExitCode(exitBlocked, fmt.Errorf("the log store on cluster '%s' cannot be connected: %s", cluster.Name, optionalText(detected.ConnectBlockedReason)))
			}
			connected, connectError := apiClient.ConnectDetectedClusterLogSource(ctx, cluster.ID, detected.Candidate.Fingerprint)
			if connectError == nil && connected.Provider == "" {
				connectError = errAnswerWithoutOutcome
			}
			if connectError != nil {
				return observabilityWriteError("connecting the detected log store", "ankra cluster log-source show", cluster, connectError)
			}
			if format != outputDefault {
				return encodeStructured(command.OutOrStdout(), format, connected)
			}
			_, _ = fmt.Fprintf(command.OutOrStdout(), "Cluster '%s' now reads its logs from %s at %s.\n", cluster.Name, connected.Provider, connected.EndpointHost)
			return nil
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterLogSourceRemoveCommand() *cobra.Command {
	return observabilityRemovalCommand(&cobra.Command{
		Use:   "remove",
		Short: "Remove the cluster's log source",
		Long: `Remove the cluster's log source. Ankra then has no log store to search for this
cluster; the logs themselves are not touched. The stored credentials stay;
'ankra cluster log-source delete-credential' deletes one.`,
		Example: `  ankra cluster log-source remove --cluster prod`,
		Args:    cobra.NoArgs,
	}, "removing the log source", "ankra cluster log-source show",
		func(cluster client.ClusterListItem, _ []string) string {
			return fmt.Sprintf("This removes the log source of cluster '%s'. Ankra then has no log store to search for it.", cluster.Name)
		},
		"Removed the log source of",
		func(ctx context.Context, clusterID string, _ []string) (*client.ObservabilityRemoval, error) {
			return apiClient.RemoveClusterLogSource(ctx, clusterID)
		})
}

func newClusterLogCredentialDeleteCommand() *cobra.Command {
	return observabilityRemovalCommand(&cobra.Command{
		Use:   "delete-credential <credential_name>",
		Short: "Delete a stored credential of the cluster's log source",
		Long: `Delete a stored log store credential of the cluster. A log source that still
uses it can no longer sign in. 'ankra cluster log-source show' names the
credential in use.`,
		Example: `  ankra cluster log-source delete-credential loki-login --cluster prod`,
		Args:    cobra.ExactArgs(1),
	}, "deleting the log store credential", "ankra cluster log-source show",
		func(cluster client.ClusterListItem, arguments []string) string {
			return fmt.Sprintf("This deletes log store credential '%s' of cluster '%s'. Its secret cannot be brought back, and a log source that uses it can no longer sign in.", arguments[0], cluster.Name)
		},
		"Deleted the log store credential of",
		func(ctx context.Context, clusterID string, arguments []string) (*client.ObservabilityRemoval, error) {
			return apiClient.DeleteClusterLogCredential(ctx, clusterID, arguments[0])
		})
}

func newClusterLogViewerCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "log-viewer",
		Short: "Link the cluster to the log viewer your team already uses",
		Long: `Link the cluster to the log viewer your team already uses, such as Grafana,
Kibana or Datadog. Ankra shows the link beside the cluster's logs.`,
		Example: `  ankra cluster log-viewer show
  ankra cluster log-viewer set --name Grafana --url https://grafana.example.com/explore`,
	}
	command.AddCommand(newClusterLogViewerShowCommand(), newClusterLogViewerSetCommand(), newClusterLogViewerRemoveCommand())
	return command
}

func newClusterLogViewerShowCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "show",
		Short: "Show the cluster's log viewer link",
		Long: `Show the cluster's log viewer link. A cluster without one exits 3.

This read needs a personal token without scopes that is not limited to a
project.`,
		Example: `  ankra cluster log-viewer show --cluster prod`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runLogViewerCommand(command, "reading the log viewer link", func(ctx context.Context, clusterID string) (*client.ExternalLogViewer, error) {
				return apiClient.GetExternalLogViewer(ctx, clusterID)
			}, func(operation string, _ string, cluster client.ClusterListItem, readError error) error {
				return clusterSettingRouteError(operation, cluster, readError)
			})
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newClusterLogViewerSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "set",
		Short:   "Set the cluster's log viewer link",
		Long:    `Set the cluster's log viewer link. It replaces the one the cluster has.`,
		Example: `  ankra cluster log-viewer set --name Grafana --url https://grafana.example.com/explore --cluster prod`,
		Args:    cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			viewerName, nameError := requiredTextFlag(command, "name", "what the link is called")
			if nameError != nil {
				return nameError
			}
			viewerURL, urlError := requiredTextFlag(command, "url", "where the link goes, with http:// or https://")
			if urlError != nil {
				return urlError
			}
			return runLogViewerCommand(command, "setting the log viewer link", func(ctx context.Context, clusterID string) (*client.ExternalLogViewer, error) {
				return apiClient.SetExternalLogViewer(ctx, clusterID, client.ExternalLogViewer{URLTemplate: viewerURL, DisplayName: viewerName})
			}, observabilityWriteError)
		},
	}
	command.Flags().String("name", "", "What the link is called, such as Grafana (required)")
	command.Flags().String("url", "", "Where the link goes (required)")
	registerStructuredOutputFlags(command)
	return command
}

func runLogViewerCommand(command *cobra.Command, operation string, run func(ctx context.Context, clusterID string) (*client.ExternalLogViewer, error),
	describe func(operation string, check string, cluster client.ClusterListItem, viewerError error) error) error {
	format, formatError := structuredFormatFromFlags(command)
	if formatError != nil {
		return formatError
	}
	cluster, resolveError := resolveActiveCluster(command)
	if resolveError != nil {
		return resolveError
	}
	ctx, cancel := hostedLogsContext(command)
	defer cancel()
	viewer, viewerError := run(ctx, cluster.ID)
	if viewerError == nil && viewer.URLTemplate == "" {
		viewerError = errors.New("the answer does not name the link")
	}
	if viewerError != nil {
		return describe(operation, "ankra cluster log-viewer show", cluster, viewerError)
	}
	if format != outputDefault {
		return encodeStructured(command.OutOrStdout(), format, viewer)
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "Cluster '%s' links to %s: %s\n", cluster.Name, viewer.DisplayName, viewer.URLTemplate)
	return nil
}

func newClusterLogViewerRemoveCommand() *cobra.Command {
	return observabilityRemovalCommand(&cobra.Command{
		Use:     "remove",
		Short:   "Remove the cluster's log viewer link",
		Example: `  ankra cluster log-viewer remove --cluster prod`,
		Args:    cobra.NoArgs,
	}, "removing the log viewer link", "ankra cluster log-viewer show",
		func(cluster client.ClusterListItem, _ []string) string {
			return fmt.Sprintf("This removes the log viewer link of cluster '%s' for everyone who can see the cluster.", cluster.Name)
		},
		"Removed the log viewer link of",
		func(ctx context.Context, clusterID string, _ []string) (*client.ObservabilityRemoval, error) {
			return apiClient.RemoveExternalLogViewer(ctx, clusterID)
		})
}

func init() {
	clusterMetricsSourceCmd.AddCommand(
		newClusterMetricsSourceTestCommand(),
		newClusterMetricsSourceRemoveCommand(),
		newClusterMetricsCredentialDeleteCommand(),
	)
	clusterCmd.AddCommand(newClusterLogSourceCommand(), newClusterLogViewerCommand())
}
