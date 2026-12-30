package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
	"ankra/internal/hiddenunicode"
)

const (
	endpointProbeDefaultTimeout = 10 * time.Second
	endpointProbeMaximumTimeout = 30 * time.Second
	// endpointAnswerMargin is how long the platform gets on top of the
	// probe's own time limit.
	endpointAnswerMargin = 30 * time.Second
	endpointTraceTimeout = 2 * time.Minute
)

var endpointCmd = &cobra.Command{
	Use:   "endpoint",
	Short: "Check a public URL from outside, or find where it breaks",
	Long: `Check a public HTTP or HTTPS endpoint, or walk a URL from DNS to the Pods behind
it. The requests come from the Ankra platform, not from this machine, so they
show what the internet sees.`,
	Example: `  ankra endpoint probe https://app.example.com
  ankra endpoint trace https://app.example.com`,
}

func newEndpointProbeCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "probe <url>",
		Short: "Ask a public endpoint for one answer: status, latency, headers and certificate",
		Long: `Ask a public HTTP or HTTPS endpoint for one answer and show it: the status, how
long it took, the headers, the start of the body, and the certificate.

An endpoint that is down is an answer too: the command says where the attempt
failed and exits 0. In a script, read "reachable" and "status_code" from
-o json. Private and internal addresses are refused (exit 2). Redirects are
shown and not followed unless you pass --follow-redirects.

-o json keeps the URL, the final URL and the headers whole. A secret that is in
the URL is in that output too, so mind where you store it.

Quote a URL that has a ? or a & in it. A token may make a limited number of
checks a minute.`,
		Example: `  ankra endpoint probe https://app.example.com
  ankra endpoint probe http://203.0.113.10 --host-header app.example.com
  ankra endpoint probe https://app.example.com/health --method HEAD -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runEndpointProbe(command, arguments[0])
		},
	}
	command.Flags().String("method", http.MethodGet, "HTTP method: GET or HEAD")
	command.Flags().String("host-header", "", "Host header and TLS server name to send instead of the URL's host")
	command.Flags().Bool("follow-redirects", false, "Follow up to 5 redirects and show the last answer")
	command.Flags().Duration("timeout", endpointProbeDefaultTimeout, "How long the endpoint gets to answer, in whole seconds from 1s to 30s")
	registerStructuredOutputFlags(command)
	return command
}

func newEndpointTraceCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "trace <url>",
		Short: "Walk a URL from DNS to the Pods behind it and name the first broken hop",
		Long: `Walk one URL hop by hop and name the first broken one: DNS, TCP, TLS and the HTTP
answer, then inside the cluster the route, the certificate, the Service, its
endpoints and its Pods.

Ankra works out the cluster from the hostname. Pass --cluster to name it; the
selected cluster is not used. Reading inside a cluster needs permission to read
its Kubernetes resources there.

A broken path is an answer: the command exits 0. In a script, read
"verdict.outcome" from -o json: broken, healthy or inconclusive. A hop that is
"unknown" was not read, which is not a finding.

-o json keeps the URL whole. A secret that is in the URL is in that output too,
so mind where you store it.`,
		Example: `  ankra endpoint trace https://app.example.com
  ankra endpoint trace app.example.com --cluster prod --namespace web
  ankra endpoint trace https://app.example.com -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			return runEndpointTrace(command, arguments[0])
		},
	}
	command.Flags().String("cluster", "", "Cluster to look in, by name or ID (default: worked out from the hostname)")
	command.Flags().String("namespace", "", "Look for the route in this namespace only")
	registerStructuredOutputFlags(command)
	return command
}

// endpointURLArgument refuses an empty URL. No message repeats what was
// typed: a URL can carry a credential.
func endpointURLArgument(typed string) (string, error) {
	target := strings.TrimSpace(typed)
	if target == "" {
		return "", withExitCode(exitUsage, errors.New("the URL is empty; give one such as https://app.example.com"))
	}
	return target, nil
}

func endpointProbeRequestFromFlags(command *cobra.Command, typed string) (client.EndpointProbeRequest, error) {
	target, targetError := endpointURLArgument(typed)
	if targetError != nil {
		return client.EndpointProbeRequest{}, targetError
	}
	method, _ := command.Flags().GetString("method")
	method = strings.ToUpper(strings.TrimSpace(method))
	if method != http.MethodGet && method != http.MethodHead {
		return client.EndpointProbeRequest{}, withExitCode(exitUsage, errors.New("--method takes GET or HEAD"))
	}
	timeout, _ := command.Flags().GetDuration("timeout")
	if timeout < time.Second || timeout > endpointProbeMaximumTimeout || timeout%time.Second != 0 {
		return client.EndpointProbeRequest{}, withExitCode(exitUsage, errors.New("--timeout takes whole seconds from 1s to 30s"))
	}
	hostHeader, _ := command.Flags().GetString("host-header")
	followRedirects, _ := command.Flags().GetBool("follow-redirects")
	return client.EndpointProbeRequest{URL: target, Method: method, HostHeader: strings.TrimSpace(hostHeader),
		FollowRedirects: followRedirects, TimeoutSeconds: int(timeout / time.Second)}, nil
}

func runEndpointProbe(command *cobra.Command, typed string) error {
	probe, requestError := endpointProbeRequestFromFlags(command, typed)
	if requestError != nil {
		return requestError
	}
	ctx, cancel := context.WithTimeout(commandContext(command),
		time.Duration(probe.TimeoutSeconds)*time.Second+endpointAnswerMargin)
	defer cancel()
	answer, probeError := apiClient.ProbeEndpoint(ctx, probe)
	if probeError != nil {
		return endpointCheckError("probing the endpoint", probeError)
	}
	if isRendered, renderError := renderStructured(command, answer); renderError != nil || isRendered {
		return renderError
	}
	printEndpointProbe(command.OutOrStdout(), answer)
	return nil
}

func runEndpointTrace(command *cobra.Command, typed string) error {
	target, targetError := endpointURLArgument(typed)
	if targetError != nil {
		return targetError
	}
	trace := client.RequestPathTraceRequest{URL: target}
	namespace, _ := command.Flags().GetString("namespace")
	trace.Namespace = strings.TrimSpace(namespace)
	if command.Flags().Changed("cluster") {
		clusterArgument, _ := command.Flags().GetString("cluster")
		if strings.TrimSpace(clusterArgument) == "" {
			return withExitCode(exitUsage, errors.New("--cluster is empty; name a cluster or leave the flag out"))
		}
		clusterID, resolveError := resolveClusterArg(strings.TrimSpace(clusterArgument))
		if resolveError != nil {
			return resolveError
		}
		trace.ClusterID = clusterID
	}
	ctx, cancel := context.WithTimeout(commandContext(command), endpointTraceTimeout)
	defer cancel()
	answer, traceError := apiClient.TraceRequestPath(ctx, trace)
	if traceError != nil {
		return endpointCheckError("tracing the URL", traceError)
	}
	if isRendered, renderError := renderStructured(command, answer); renderError != nil || isRendered {
		return renderError
	}
	printRequestPathTrace(command.OutOrStdout(), answer)
	return nil
}

func commandContext(command *cobra.Command) context.Context {
	if ctx := command.Context(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// endpointCheckError gives a check that was not made its exit code: a target
// or a value the platform refuses is a usage error, and a check that ran out
// of time a timeout. An endpoint that is down never comes here.
func endpointCheckError(operation string, checkError error) error {
	if errors.Is(checkError, context.DeadlineExceeded) {
		return withExitCode(exitWaitTimeout, fmt.Errorf("%s: no answer in time", operation))
	}
	var unexpected *client.UnexpectedResponseError
	if errors.As(checkError, &unexpected) {
		switch {
		case unexpected.StatusCode == http.StatusNotFound && unexpected.Detail == routeAbsentDetail:
			return withExitCode(exitError, fmt.Errorf("%s: this Ankra platform does not serve this check yet (it answered 404)", operation))
		case unexpected.StatusCode == http.StatusBadRequest, unexpected.StatusCode == http.StatusRequestEntityTooLarge:
			return withExitCode(exitUsage, fmt.Errorf("%s: %w", operation, checkError))
		case unexpected.StatusCode == http.StatusGatewayTimeout:
			return withExitCode(exitWaitTimeout, fmt.Errorf("%s: %w", operation, checkError))
		}
	}
	return fmt.Errorf("%s: %w", operation, checkError)
}

// endpointText makes text from an endpoint or a cluster safe for a terminal:
// one line, without control characters or hidden Unicode.
func endpointText(text string) string {
	visible, _ := hiddenunicode.Line(text)
	return strings.TrimSpace(strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, visible))
}

// endpointDisplayURL is a URL without its user information, query and
// fragment.
func endpointDisplayURL(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, parseError := url.Parse(raw)
	if parseError != nil {
		return endpointText(client.WithoutURLSecrets(raw))
	}
	parsed.User, parsed.RawQuery, parsed.ForceQuery, parsed.Fragment, parsed.RawFragment = nil, "", false, "", ""
	return endpointText(parsed.String())
}

func printEndpointProbe(out io.Writer, probe *client.EndpointProbe) {
	_, _ = fmt.Fprintf(out, "%s %s\n", endpointText(probe.Method), endpointDisplayURL(probe.URL))
	if probe.Reachable {
		_, _ = fmt.Fprintf(out, "Status:      %s\n", endpointText(fmt.Sprintf("%d %s", probe.StatusCode, probe.StatusText)))
	} else {
		_, _ = fmt.Fprintf(out, "Down:        failed at %s: %s\n", orDash(endpointText(probe.FailureStage)),
			orDash(endpointText(client.WithoutURLSecrets(probe.Error))))
	}
	if probe.LatencyMS != nil {
		_, _ = fmt.Fprintf(out, "Latency:     %d ms\n", *probe.LatencyMS)
	}
	if probe.ResolvedIP != "" {
		_, _ = fmt.Fprintf(out, "Address:     %s\n", endpointText(probe.ResolvedIP))
	}
	if probe.FinalURL != "" {
		_, _ = fmt.Fprintf(out, "Final URL:   %s (redirects followed: %d)\n", endpointDisplayURL(probe.FinalURL), probe.RedirectsFollowed)
	}
	if probe.TLS != nil {
		_, _ = fmt.Fprintf(out, "Certificate: %s\n", endpointCertificateText(probe.TLS))
	}
	if len(probe.Headers) > 0 {
		names := make([]string, 0, len(probe.Headers))
		for name := range probe.Headers {
			names = append(names, name)
		}
		slices.Sort(names)
		_, _ = fmt.Fprintln(out, "\nHeaders:")
		for _, name := range names {
			_, _ = fmt.Fprintf(out, "  %s: %s\n", endpointText(name), endpointText(probe.Headers[name]))
		}
	}
	if probe.BodySnippet != "" {
		_, _ = fmt.Fprintln(out, "\nBody:")
		for _, line := range strings.Split(strings.TrimRight(probe.BodySnippet, "\r\n"), "\n") {
			_, _ = fmt.Fprintf(out, "  %s\n", endpointText(line))
		}
		if probe.BodyTruncated {
			_, _ = fmt.Fprintln(out, "  (only the start is shown)")
		}
	}
}

func endpointCertificateText(certificate *client.EndpointProbeTLS) string {
	text := "verified"
	if !certificate.CertificateVerified {
		text = "NOT verified"
		if certificate.CertificateError != "" {
			text += ": " + certificate.CertificateError
		}
	}
	if certificate.Subject != "" {
		text += "; for " + certificate.Subject
	}
	if certificate.Issuer != "" {
		text += "; issued by " + certificate.Issuer
	}
	if certificate.NotAfter != "" {
		text += "; valid until " + certificate.NotAfter
		if certificate.DaysUntilExpiry != nil {
			text += fmt.Sprintf(" (%d days)", *certificate.DaysUntilExpiry)
		}
	}
	return endpointText(text)
}

func printRequestPathTrace(out io.Writer, trace *client.RequestPathTrace) {
	_, _ = fmt.Fprintf(out, "URL:     %s\n", endpointDisplayURL(trace.URL))
	switch {
	case trace.Cluster != nil:
		_, _ = fmt.Fprintf(out, "Cluster: %s\n", endpointText(trace.Cluster.Name))
	case trace.ClusterHint != "":
		_, _ = fmt.Fprintf(out, "Cluster: not known. %s\n", endpointText(trace.ClusterHint))
	default:
		_, _ = fmt.Fprintln(out, "Cluster: not known")
	}
	verdict := endpointText(trace.Verdict.Outcome)
	if trace.Verdict.Hop != "" {
		verdict += " at " + endpointText(trace.Verdict.Hop)
	}
	_, _ = fmt.Fprintf(out, "Verdict: %s\n", verdict)
	if trace.Verdict.Cause != "" {
		_, _ = fmt.Fprintf(out, "Why:     %s\n", endpointText(client.WithoutURLSecrets(trace.Verdict.Cause)))
	}
	rows := make([]table.Row, 0, len(trace.Hops))
	for _, hop := range trace.Hops {
		rows = append(rows, table.Row{endpointText(hop.Hop), endpointText(hop.Status),
			endpointText(client.WithoutURLSecrets(hop.Summary)), fmt.Sprintf("%d ms", hop.ElapsedMS)})
	}
	if len(rows) > 0 {
		renderRoundedTable(out, table.Row{"Hop", "Status", "Summary", "Took"}, rows)
	}
	if trace.Truncated {
		_, _ = fmt.Fprintln(out, "The answer was shortened, so some evidence is missing.")
	}
}

func init() {
	endpointCmd.AddCommand(newEndpointProbeCommand(), newEndpointTraceCommand())
	rootCmd.AddCommand(endpointCmd)
}
