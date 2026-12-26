package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

var apiClient APIClient

const (
	// annotationRequiresAuth controls whether the persistent pre-run hook
	// resolves API credentials before invoking a command's RunE. Commands
	// that do not call the Ankra API (login, logout, version, completion,
	// help) set this to "false" so users can invoke them without a token.
	annotationRequiresAuth = "ankra.requires_auth"

	// annotationDryRunOffline marks a command whose --dry-run mode performs
	// no API calls, so it may run without credentials when --dry-run is set.
	// Commands whose --dry-run still calls the API (for example
	// `cluster addons upgrade --dry-run`, which diffs against live cluster
	// state) must NOT set this annotation.
	annotationDryRunOffline = "ankra.dry_run_offline"

	envAnkraAPIToken     = "ANKRA_API_TOKEN"
	envAnkraBaseURL      = "ANKRA_BASE_URL"
	envAnkraOrg          = "ANKRA_ORG"
	envAllowInsecureHTTP = "ANKRA_ALLOW_INSECURE_HTTP"
	defaultBaseURL       = "https://platform.ankra.app"
)

func newAPIClient() APIClient {
	return client.New(apiToken, baseURL)
}

var (
	apiToken string
	baseURL  string
	cfgFile  string
	version  = "0.7.0"
)

var rootCmd = &cobra.Command{
	Use:   "ankra",
	Short: "CLI for the Ankra platform",
	Long: `Ankra CLI allows you to manage clusters, applications, operations,
addons, persistent selection, and more.

A command the CLI does not know is dispatched to an external plugin: an
executable named ankra-<command> in ~/.ankra/plugins or on PATH, kubectl
style. 'ankra plugins' lists what is installed.

Every request to the Ankra API names the CLI and its version (its
User-Agent) and the command path, never its arguments or flags. When the CLI
runs under a coding agent (Claude Code, Codex, Cursor, Gemini CLI, ...) it
also names the agent and a digest of the agent's session (never the session
id), so your organisation's audit log shows which agent ran what. Set
ANKRA_AGENT=<name>[/<version>] to name an agent the CLI does not detect.
DO_NOT_TRACK=1 or ANKRA_TELEMETRY=off sends the User-Agent only.

When a project is selected (--project, ANKRA_PROJECT or 'ankra project switch')
and the platform says a read did not apply it, the CLI warns once on stderr,
because that answer may cover the whole organisation. Commands that belong to
the organisation by design never warn. ANKRA_PROJECT_SCOPE_WARNING=off silences
the warning.`,
	SilenceUsage:      true,
	PersistentPreRunE: persistentPreRunE,
}

// SetVersion lets the main package override the build-time version string,
// typically from a -ldflags injection in CI.
func SetVersion(v string) {
	if v == "" {
		return
	}
	version = v
	rootCmd.Version = v
	client.SetVersion(v)
}

func Execute() {
	rootCmd.Version = version
	client.SetVersion(version)
	wrapArgsValidators(rootCmd)
	wrapProviderKindRefusals(rootCmd)
	if handled, exitCode := dispatchExternalPlugin(os.Args[1:]); handled {
		os.Exit(exitCode)
	}
	executedCommand, err := rootCmd.ExecuteC()
	if err != nil {
		printRefusalRemedies(os.Stderr, err)
		printBillingRestrictedHint(os.Stderr, err)
		printOrganisationSelectionHint(os.Stderr, err)
		printSupportHintForUnexpectedError(os.Stderr, executedCommand, err)
		os.Exit(exitCodeFor(err))
	}
}

// supportHintMessage is shown after an unexpected platform response so users
// (and agents driving the CLI) know they can file a bug without leaving the
// terminal. Expected failures (auth, not-found, validation, usage errors)
// never trigger it.
const supportHintMessage = `
If this looks like a bug, report it from the terminal:
  ankra support create --category bug --subject "<short summary>" --description "<command you ran + the error above>"
Attach screenshots with 'ankra support attach' and track replies with 'ankra support get'.`

func printSupportHintForUnexpectedError(out io.Writer, executedCommand *cobra.Command, err error) {
	var unexpectedResponse *client.UnexpectedResponseError
	if !errors.As(err, &unexpectedResponse) {
		return
	}
	// Only nudge toward a bug report for server-side failures (5xx) or a
	// response with no status code. Caller-actionable 4xx responses (bad
	// request, unauthorized, forbidden, not found, conflict, ...) are user
	// errors, not platform bugs, so suggesting `ankra support create` for them
	// is misleading.
	if unexpectedResponse.StatusCode != 0 && unexpectedResponse.StatusCode < 500 {
		return
	}
	if executedCommand != nil && strings.HasPrefix(executedCommand.CommandPath(), "ankra support") {
		return
	}
	_, _ = fmt.Fprintln(out, supportHintMessage)
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().
		StringVar(&cfgFile, "config", "", "config file (default is $HOME/.ankra.yaml)")
	rootCmd.PersistentFlags().
		String("token", "", "API token for authentication (or set ANKRA_API_TOKEN)")
	rootCmd.PersistentFlags().
		String("base-url", "", "Base URL for the Ankra API (or set ANKRA_BASE_URL)")
	rootCmd.PersistentFlags().
		String("org", "", "Organisation name or ID to run this command against, overriding the selected organisation (or set ANKRA_ORG)")
	rootCmd.PersistentFlags().
		String("project", "", "Project slug, name or ID to run this command in, overriding the selected project (or set ANKRA_PROJECT)")

	_ = viper.BindPFlag("token", rootCmd.PersistentFlags().Lookup("token"))
	_ = viper.BindPFlag("base-url", rootCmd.PersistentFlags().Lookup("base-url"))
	_ = viper.BindPFlag("config", rootCmd.PersistentFlags().Lookup("config"))

	viper.SetDefault("base-url", defaultBaseURL)

	rootCmd.CompletionOptions.DisableDefaultCmd = true

	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return withExitCode(exitUsage, err)
	})
}

// setRequiresAuth attaches the auth requirement annotation to a command.
// Subcommands inherit the value via commandRequiresAuth walking up the
// parent chain. The annotation is consulted from persistentPreRunE before
// resolving credentials.
func setRequiresAuth(cmd *cobra.Command, required bool) {
	if cmd == nil {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	if required {
		cmd.Annotations[annotationRequiresAuth] = "true"
	} else {
		cmd.Annotations[annotationRequiresAuth] = "false"
	}
}

// commandRequiresAuth resolves the auth requirement for a command by walking
// up the command tree. Defaults to true (auth required) so any new command
// is fail-safe. Cobra's built-in help command and hidden shell-completion
// helper are always treated as auth-free since they never call the API.
func commandRequiresAuth(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	switch cmd.Name() {
	case "help", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return false
	}
	for current := cmd; current != nil; current = current.Parent() {
		if current.Annotations == nil {
			continue
		}
		if value, ok := current.Annotations[annotationRequiresAuth]; ok {
			return value != "false"
		}
	}
	return true
}

// setDryRunOffline marks a command as having a fully offline --dry-run mode
// (no API calls), so credentials are not required when --dry-run is set.
func setDryRunOffline(cmd *cobra.Command) {
	if cmd == nil {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotationDryRunOffline] = "true"
}

// commandDryRunSkipsAuth reports whether a command may skip credential
// resolution because it was invoked with --dry-run and its dry-run mode is
// known to make no API calls (opted in via annotationDryRunOffline). It
// deliberately only short-circuits auth for commands that validate purely
// locally; dry-run modes that still hit the API keep requiring a token.
func commandDryRunSkipsAuth(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	if cmd.Flags().Lookup("dry-run") == nil {
		return false
	}
	value, err := cmd.Flags().GetBool("dry-run")
	if err != nil || !value {
		return false
	}
	for current := cmd; current != nil; current = current.Parent() {
		if current.Annotations == nil {
			continue
		}
		if current.Annotations[annotationDryRunOffline] == "true" {
			return true
		}
	}
	return false
}

// configExtSupported reports whether a config file's extension is a format
// viper can parse on its own. An explicit --config file with an unfamiliar or
// missing extension (for example `--config /run/ankra/worker1`) otherwise reads
// as empty, silently dropping the saved token and base URL. Callers fall back to
// YAML in that case -- the only format the CLI ever writes.
func configExtSupported(path string) bool {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	if ext == "" {
		return false
	}
	for _, supported := range viper.SupportedExts {
		if strings.EqualFold(ext, supported) {
			return true
		}
	}
	return false
}

func initConfig() {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
		if !configExtSupported(cfgFile) {
			viper.SetConfigType("yaml")
		}
	} else if home, err := os.UserHomeDir(); err == nil {
		viper.SetConfigFile(homeConfigFile(home))
		viper.SetConfigType("yaml")
	}
	viper.AutomaticEnv()
	if err := viper.BindEnv("token", envAnkraAPIToken); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Could not bind token environment variable: %v\n", err)
	}
	if err := viper.BindEnv("base-url", envAnkraBaseURL); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Could not bind base-url environment variable: %v\n", err)
	}
	_ = viper.ReadInConfig()
}

// homeConfigFile is the config file read when --config is not given: the
// first of $HOME/.ankra.<ext> that exists, trying the formats viper reads in
// viper's own order, then a bare $HOME/.ankra file. With none of them it names
// $HOME/.ankra.yaml, whose read then fails quietly like any absent config.
//
// That is the lookup viper.AddConfigPath(home) with SetConfigName(".ankra")
// made, done here because viper keeps every path ever added for the life of
// the process and searches all of them, first added first. One command per
// process never noticed. Anything that runs the root command many times in
// one process did: the package's tests run it thousands of times, most under
// their own temporary HOME, and each run stat-ed 13 names in every HOME seen
// before it, so the suite slowed down with the square of its size and could
// read an earlier HOME's config first (ankra-hq41xb.28).
func homeConfigFile(home string) string {
	for _, extension := range viper.SupportedExts {
		if candidate := filepath.Join(home, ".ankra."+extension); isConfigFileCandidate(candidate) {
			return candidate
		}
	}
	if bare := filepath.Join(home, ".ankra"); isConfigFileCandidate(bare) {
		return bare
	}
	return filepath.Join(home, ".ankra.yaml")
}

// isConfigFileCandidate is viper's own test for a config file: path exists
// (following symlinks) and is not a directory. ~/.ankra is normally the
// CLI's state directory, so the bare name is skipped there.
func isConfigFileCandidate(path string) bool {
	info, statError := os.Stat(path)
	return statError == nil && !info.IsDir()
}

// persistentPreRunE resolves API credentials for any command that requires
// authentication. It runs after Cobra has resolved the actual target
// command, so positional arguments cannot accidentally bypass auth (the
// previous implementation scanned os.Args[1:]).
func persistentPreRunE(cmd *cobra.Command, _ []string) error {
	// The command path, never its arguments, names this invocation on the
	// platform's side (client attribution), so the requests an agent makes
	// can be read as the commands it ran.
	client.SetInvocationCommand(cmd.CommandPath())
	client.SetInvocationOrganisationLevel(commandIsOrganisationLevel(cmd))
	// A mistyped -o is refused before the command does anything, so a write
	// never lands only to fail at rendering its answer.
	if outputError := validateStructuredOutputFlag(cmd); outputError != nil {
		return outputError
	}
	if !commandRequiresAuth(cmd) || commandDryRunSkipsAuth(cmd) {
		return nil
	}

	resolved, err := resolveCredentials(cmd)
	if err != nil {
		return err
	}

	apiToken = resolved.token
	baseURL = resolved.baseURL
	if apiClient == nil {
		apiClient = newAPIClient()
	}

	if err := applyOrganisationOverride(cmd, resolved.source); err != nil {
		return err
	}
	if err := applyProjectOverride(cmd, resolved.source); err != nil {
		return err
	}
	return nil
}

// applyOrganisationOverride scopes every API request of this invocation to
// one organisation without changing the persistently selected one. An explicit
// `--org` flag or ANKRA_ORG (an organisation name or ID, the flag winning) is
// resolved and sent. Without one, the organisation saved by `ankra org switch`
// is sent, so commands run in the organisation `ankra org current` reports
// rather than in the server-side current organisation, which the portal and
// other sessions can move.
func applyOrganisationOverride(cmd *cobra.Command, tokenSource credentialSource) error {
	organisationScopedByLocalSelection = false
	organisationScopeTokenSource = tokenSource
	orgValue := ""
	if flag, _ := flagValue(cmd.Root().PersistentFlags().Lookup("org")); flag != "" {
		orgValue = flag
	} else {
		orgValue = os.Getenv(envAnkraOrg)
	}
	orgValue = strings.TrimSpace(orgValue)
	if orgValue == "" {
		applyLocalOrganisationSelection(cmd, tokenSource)
		return nil
	}
	orgID, err := resolveOrgFlagToID(orgValue)
	if err != nil {
		return err
	}
	apiClient.SetOrganisationOverride(orgID)
	return nil
}

type resolvedCredentials struct {
	token   string
	baseURL string
	// source records where the token came from (flag, config file, or
	// environment), so `ankra login status` can report it.
	source credentialSource
}

// credentialSource explains where a credential pair came from for diagnostics.
type credentialSource string

const (
	sourceFlag       credentialSource = "flag"
	sourceConfigFile credentialSource = "config"
	sourceEnv        credentialSource = "env"
)

// resolveCredentials picks the active token and base URL using a single
// source of truth. Token and base URL are resolved together so that a saved
// login token is never silently combined with an env-supplied base URL
// pointing at another platform.
//
// Precedence:
//  1. Explicit --token flag pairs with the explicit --base-url flag (or
//     viper default).
//  2. Saved config file (written by `ankra login`).
//  3. Environment variables (ANKRA_API_TOKEN + optional ANKRA_BASE_URL).
func resolveCredentials(cmd *cobra.Command) (resolvedCredentials, error) {
	tokenFlag := cmd.Root().PersistentFlags().Lookup("token")
	baseURLFlag := cmd.Root().PersistentFlags().Lookup("base-url")

	flagToken, flagTokenSet := flagValue(tokenFlag)
	flagBaseURL, flagBaseURLSet := flagValue(baseURLFlag)

	savedToken, savedBaseURL := readSavedCredentials()
	envToken := os.Getenv(envAnkraAPIToken)
	envBaseURL := os.Getenv(envAnkraBaseURL)

	allowInsecureHTTP := os.Getenv(envAllowInsecureHTTP) == "1"

	var (
		token       string
		rawBaseURL  string
		tokenOrigin credentialSource
	)

	switch {
	case flagTokenSet && flagToken != "":
		token = flagToken
		tokenOrigin = sourceFlag
		switch {
		case flagBaseURLSet && flagBaseURL != "":
			rawBaseURL = flagBaseURL
		case envBaseURL != "":
			rawBaseURL = envBaseURL
		case savedBaseURL != "":
			rawBaseURL = savedBaseURL
		default:
			rawBaseURL = defaultBaseURL
		}
	case savedToken != "":
		token = savedToken
		tokenOrigin = sourceConfigFile
		switch {
		case flagBaseURLSet && flagBaseURL != "":
			rawBaseURL = flagBaseURL
		case savedBaseURL != "":
			rawBaseURL = savedBaseURL
		default:
			rawBaseURL = defaultBaseURL
		}
		if envToken != "" && envToken != savedToken {
			fmt.Fprintln(os.Stderr,
				"Note: ANKRA_API_TOKEN env var is set but differs from saved login token. Using login token.")
			fmt.Fprintln(os.Stderr,
				"To use the env var instead, run `ankra logout` to clear saved credentials.")
		}
		if envBaseURL != "" && envBaseURL != savedBaseURL {
			fmt.Fprintln(os.Stderr,
				"Note: ANKRA_BASE_URL is set but ignored because a saved login token is in use.")
			fmt.Fprintln(os.Stderr,
				"Run `ankra logout` and re-authenticate, or override with --base-url to switch platforms.")
		}
	case envToken != "":
		token = envToken
		tokenOrigin = sourceEnv
		switch {
		case flagBaseURLSet && flagBaseURL != "":
			rawBaseURL = flagBaseURL
		case envBaseURL != "":
			rawBaseURL = envBaseURL
		default:
			rawBaseURL = defaultBaseURL
		}
	default:
		return resolvedCredentials{}, withExitCode(exitAuth, errors.New(
			"not logged in: run `ankra login`, or provide a token via --token or ANKRA_API_TOKEN"))
	}

	normalized, err := client.NormalizeBaseURL(rawBaseURL, allowInsecureHTTP)
	if err != nil {
		return resolvedCredentials{}, fmt.Errorf("invalid Ankra base URL: %w", err)
	}

	if tokenOrigin == sourceEnv && envBaseURL == "" && (flagBaseURL == "" || !flagBaseURLSet) {
		fmt.Fprintf(os.Stderr,
			"Note: using default base URL %s because ANKRA_BASE_URL is not set.\n", normalized)
	}

	return resolvedCredentials{token: token, baseURL: normalized, source: tokenOrigin}, nil
}

func flagValue(flag *pflag.Flag) (string, bool) {
	if flag == nil {
		return "", false
	}
	return flag.Value.String(), flag.Changed
}

// readSavedCredentials returns the token and base URL stored in
// $HOME/.ankra.yaml (or the explicit --config file), if any. Errors are
// swallowed because the config file is optional, but a permission
// warning is emitted if the file is group- or world-readable.
func readSavedCredentials() (string, string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", ""
	}
	v := viper.New()
	if cfgFile != "" {
		v.SetConfigFile(cfgFile)
		if !configExtSupported(cfgFile) {
			v.SetConfigType("yaml")
		}
	} else {
		v.SetConfigName(".ankra")
		v.SetConfigType("yaml")
		v.AddConfigPath(home)
	}
	if err := v.ReadInConfig(); err != nil {
		return "", ""
	}

	if used := v.ConfigFileUsed(); used != "" {
		warnIfConfigFileLoose(used)
	}

	return v.GetString("token"), v.GetString("base-url")
}

// warnIfConfigFileLoose emits a one-line stderr warning if the config
// file at path is group- or world-accessible. The warning is rate-
// limited to a single emission per process so it does not spam scripts.
var loosePermsWarned = make(map[string]bool)

func warnIfConfigFileLoose(path string) {
	if loosePermsWarned[path] {
		return
	}
	loosePermsWarned[path] = true
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	mode := info.Mode().Perm()
	if mode&0o077 != 0 {
		fmt.Fprintf(os.Stderr,
			"Warning: %s has permissions %#o; expected 0600. Run `chmod 600 %s` or re-run `ankra login` to fix.\n",
			path, mode, path)
	}
}
