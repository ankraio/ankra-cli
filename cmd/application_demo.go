package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// newApplicationDemoCommand groups the ephemeral demo-workspace verbs behind
// `ankra application demo ...`. The demo mutations skip CSRF on the bearer
// path, so they are safe to drive from the CLI with a PAT.
func newApplicationDemoCommand() *cobra.Command {
	demoCommand := &cobra.Command{
		Use:   "demo",
		Short: "Manage ephemeral demo workspaces for an application",
		Long:  "Deploy, inspect, and stop short-lived demo workspaces for a branch or pull request of an application.",
	}
	demoCommand.AddCommand(
		newApplicationDemoListCommand(),
		newApplicationDemoBuildCommand(),
		newApplicationDemoFixBuildCommand(),
		newApplicationDemoDeployCommand(),
		newApplicationDemoStopCommand(),
		newApplicationDemoDetailCommand(),
		newApplicationDemoLogsCommand(),
		newApplicationDemoConfigCommand(),
		newApplicationDemoFixCommand(),
	)
	return demoCommand
}

func newApplicationDemoDetailCommand() *cobra.Command {
	detailCommand := &cobra.Command{
		Use:   "detail <application-id> <workspace-id>",
		Short: "Show a demo workspace's record, provisioning steps, and failure detail",
		Long: `Show a demo workspace's record, its components, provisioning steps, and
failure detail. The default rendering summarises the demo; -o json or
-o yaml emit the full payload, including the resource inventory and the
Kubernetes events behind a stalled step.`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, detailError := apiClient.GetApplicationDemoDetail(command.Context(),
				applicationID, strings.TrimSpace(arguments[1]))
			if detailError != nil {
				return detailError
			}
			return renderApplicationDemoDetail(command, payload)
		},
	}
	registerStructuredOutputFlags(detailCommand)
	return detailCommand
}

func newApplicationDemoLogsCommand() *cobra.Command {
	logsCommand := &cobra.Command{
		Use:   "logs <application-id> <workspace-id>",
		Short: "Fetch a bounded tail of the demo container's logs",
		Long: `Fetch a bounded tail of the demo container's logs. One-shot: the command
returns after the fetch instead of following the stream.

A multi-component demo runs one pod per component, and without a selector
the backend reads whichever pod it finds first. --component picks the pod
belonging to that component; --pod addresses one by name (from
` + "`ankra application demo detail`" + `) when a component has more than one.`,
		Example: `  ankra application demo logs <app-id> <workspace-id> --tail 500
  ankra application demo logs <app-id> <workspace-id> --component crm-api`,
		Args: cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			workspaceID := strings.TrimSpace(arguments[1])
			tailLines, _ := command.Flags().GetInt("tail")
			componentName, _ := command.Flags().GetString("component")
			componentName = strings.TrimSpace(componentName)
			podName, _ := command.Flags().GetString("pod")
			podName = strings.TrimSpace(podName)
			if componentName != "" && podName != "" {
				return withExitCode(exitUsage, errors.New("--component and --pod are mutually exclusive"))
			}
			if componentName != "" {
				resolved, resolveError := resolveDemoComponentPod(command, applicationID, workspaceID, componentName)
				if resolveError != nil {
					return resolveError
				}
				podName = resolved
			}
			payload, logsError := apiClient.GetApplicationDemoLogs(command.Context(),
				applicationID, workspaceID, podName, tailLines)
			if logsError != nil {
				return logsError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	logsCommand.Flags().Int("tail", 200, "Number of log lines from the end")
	logsCommand.Flags().String("component", "", "Read the pod belonging to this component of a multi-component demo")
	logsCommand.Flags().String("pod", "", "Read this pod by name (default: the demo's own pod)")
	registerStructuredOutputFlags(logsCommand)
	return logsCommand
}

// resolveDemoComponentPod maps a component name to the pod whose logs to
// read. The logs endpoint addresses pods, not components, so the selector is
// resolved here from the detail payload's inventory, whose Pod entries carry
// the component they belong to. A ready pod wins over a present one: a
// redeploy leaves the previous rollout's pods in the inventory, and their
// logs describe the code that was replaced.
func resolveDemoComponentPod(command *cobra.Command, applicationID string,
	workspaceID string, componentName string) (string, error) {
	payload, detailError := apiClient.GetApplicationDemoDetail(command.Context(), applicationID, workspaceID)
	if detailError != nil {
		return "", detailError
	}
	var detail demoDetailDocument
	if unmarshalError := json.Unmarshal(payload, &detail); unmarshalError != nil {
		return "", fmt.Errorf("parsing demo detail: %w", unmarshalError)
	}

	candidate := ""
	componentHasPod := false
	for _, resource := range detail.Inspection.Resources {
		if resource.Kind != "Pod" || !strings.EqualFold(resource.Component, componentName) {
			continue
		}
		componentHasPod = true
		if !resource.Present {
			continue
		}
		if resource.Status == "ready" {
			return resource.Name, nil
		}
		if candidate == "" {
			candidate = resource.Name
		}
	}
	if candidate != "" {
		return candidate, nil
	}
	if componentHasPod {
		return "", withExitCode(exitNotFound, fmt.Errorf(
			"component %q has no pod on the cluster yet; run 'ankra application demo detail %s %s' for its provisioning state",
			componentName, applicationID, workspaceID))
	}
	known := detail.Demo.componentNames()
	if len(known) == 0 {
		return "", withExitCode(exitNotFound, fmt.Errorf(
			"this demo records no components, so --component %q cannot be resolved", componentName))
	}
	return "", withExitCode(exitNotFound, fmt.Errorf(
		"component %q is not part of this demo; it runs: %s", componentName, strings.Join(known, ", ")))
}

func newApplicationDemoConfigCommand() *cobra.Command {
	configCommand := &cobra.Command{
		Use:   "config",
		Short: "Read or update the application's saved demo defaults",
	}
	configCommand.AddCommand(
		newApplicationDemoConfigGetCommand(),
		newApplicationDemoConfigSetCommand(),
		newApplicationDemoConfigRotatePasswordCommand(),
	)
	return configCommand
}

// newApplicationDemoConfigRotatePasswordCommand mints a new password for an
// application's protected demos. The answer is the only place the plaintext
// is ever shown; Ankra stores its hash and nothing else.
func newApplicationDemoConfigRotatePasswordCommand() *cobra.Command {
	rotateCommand := &cobra.Command{
		Use:   "rotate-password <application-id>",
		Short: "Mint a new password for the application's protected demos (shown once)",
		Long: `Mint a new shared password for every demo of the application that launches
behind Ankra's edge password guard. The password is printed exactly once: Ankra
keeps only its bcrypt hash and never shows it again. Running demos keep the
previous password until their next redeploy (a pull request push redeploys its
preview). Turn protection on first with 'demo config set --protected'.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, rotateError := apiClient.RotateApplicationDemoProtection(command.Context(), applicationID)
			if rotateError != nil {
				return rotateError
			}
			// The same once-only notice the set path prints: a piped or
			// structured answer must never be the only place the password
			// appears without a word that it will not be shown again.
			password, readError := demoRotatedPassword(payload)
			switch {
			case readError != nil:
				command.PrintErrln("The rotation's answer could not be read; a password may have been minted. Inspect the JSON output below before retrying.")
			case password == "":
				command.PrintErrln("The rotation answered no password; nothing was shown. Check the JSON output and retry.")
			default:
				command.PrintErrf("Demo password rotated (shown once, store it now): preview / %s\n", password)
			}
			return renderApplicationPayload(command, payload)
		},
	}
	registerStructuredOutputFlags(rotateCommand)
	return rotateCommand
}

func newApplicationDemoConfigGetCommand() *cobra.Command {
	getCommand := &cobra.Command{
		Use:   "get <application-id>",
		Short: "Show the saved demo defaults (env, database, migration command, extensions, access)",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			format, formatError := structuredFormatFromFlags(command)
			if formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, getError := apiClient.GetApplicationDemoConfig(command.Context(), applicationID)
			if getError != nil {
				return getError
			}
			if renderError := renderApplicationPayload(command, payload); renderError != nil {
				return renderError
			}
			if format == outputDefault {
				if access := demoConfigAccess(payload); access != "" {
					command.PrintErrf("Preview access: %s.\n", demoAccessDescription(access))
				}
			}
			return nil
		},
	}
	registerStructuredOutputFlags(getCommand)
	return getCommand
}

// demoConfigDocument is the demo-config wire shape this command edits. The
// dependency blocks (stack profile, base stack) are deliberately absent:
// the PUT preserves keys the body does not carry, and this command must
// never rewrite designations it does not manage.
type demoConfigDocument struct {
	Env                []map[string]any `json:"env"`
	Database           bool             `json:"database"`
	MigrateCommand     *string          `json:"migrate_command,omitempty"`
	DatabaseExtensions *[]string        `json:"database_extensions,omitempty"`
	// Protected is written only when --protected was given: turning it on
	// mints the shared demo password, which the answer carries exactly once
	// as generated_password.
	Protected *bool `json:"protected,omitempty"`
	// Access is who may open a preview: open (anyone with the link) or
	// organisation (Ankra sign-in, members only). It is sent only when
	// --access was given: the platform keeps what is saved for a body without
	// it, and takes a body with it as somebody's choice.
	Access *string `json:"access,omitempty"`
}

// setEnvironmentEntry stores one env entry, replacing the value of an entry
// that already has the name. A secret entry's value is the reference to an
// organisation secret, never the secret's value.
func (document *demoConfigDocument) setEnvironmentEntry(name string, value string, isSecret bool) {
	isReplaced := false
	for _, existing := range document.Env {
		if existingName, _ := existing["name"].(string); existingName == name {
			existing["value"] = value
			if isSecret {
				existing["secret"] = true
			}
			isReplaced = true
		}
	}
	if !isReplaced {
		document.Env = append(document.Env, map[string]any{"name": name, "value": value, "secret": isSecret})
	}
}

// demoSecretEnvironmentEntries turns --secret-env entries (NAME=<secret>, the
// secret given by its name, id or sentinel as 'ankra secrets list' shows it)
// into env entries that carry the organisation secret's ${SECRET_SLOT:<id>}
// sentinel. The secret's value never passes through this command: the
// platform reads it when a demo is deployed. plainNames are the names --env
// and --env-file set in the same run; a name given both ways is refused. No
// error repeats an entry or a reference, since a value typed where the
// secret's name belongs would otherwise be echoed.
func demoSecretEnvironmentEntries(command *cobra.Command, plainNames map[string]bool) ([]demoEnvironmentEntry, error) {
	secretFlags, _ := command.Flags().GetStringArray("secret-env")
	type secretReference struct {
		name      string
		reference string
	}
	references := make([]secretReference, 0, len(secretFlags))
	seenNames := map[string]bool{}
	for position, entry := range secretFlags {
		name, reference, isAssignment := strings.Cut(entry, "=")
		name, reference = strings.TrimSpace(name), strings.TrimSpace(reference)
		if !isAssignment || name == "" || reference == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"--secret-env entry %d must be NAME=<secret name or id>; 'ankra secrets list' shows the secrets", position+1))
		}
		if seenNames[name] {
			return nil, withExitCode(exitUsage, fmt.Errorf("--secret-env sets %s more than once: give it once", name))
		}
		if plainNames[name] {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"%s is set both by --secret-env and by --env or --env-file: an entry is a reference to a secret or a plain value, so give it once", name))
		}
		seenNames[name] = true
		references = append(references, secretReference{name: name, reference: reference})
	}
	entries := make([]demoEnvironmentEntry, 0, len(references))
	for _, wanted := range references {
		slot, resolveError := resolveSecretSlotWithinBudget(command.Context(), wanted.reference)
		if resolveError != nil {
			return nil, fmt.Errorf("--secret-env %s: %w", wanted.name, resolveError)
		}
		entries = append(entries, demoEnvironmentEntry{name: wanted.name, value: secretSlotSentinel(slot)})
	}
	return entries, nil
}

// demoEnvironmentFileLimit bounds what --env-file reads.
const demoEnvironmentFileLimit = 1 << 20

// demoEnvironmentEntry is one NAME=VALUE line of an --env-file.
type demoEnvironmentEntry struct {
	name  string
	value string
}

// demoEnvironmentFileEntries reads the entries --env-file names, from the
// file or from stdin for '-', and none when the flag is not set. It is the
// way to set many plain entries at once. A terminal on stdin is refused, since
// the values typed there would show on screen, and no error quotes a line: it
// names the line number.
func demoEnvironmentFileEntries(command *cobra.Command) ([]demoEnvironmentEntry, error) {
	if !command.Flags().Changed("env-file") {
		return nil, nil
	}
	path, _ := command.Flags().GetString("env-file")
	if path == "" {
		return nil, withExitCode(exitUsage, errors.New("--env-file is empty: give the file of NAME=VALUE lines, or '-' for stdin"))
	}
	source := "stdin"
	input := command.InOrStdin()
	if path == "-" {
		if promptIsInteractive(input) {
			return nil, withExitCode(exitUsage, errors.New(
				"--env-file - reads the entries piped into the command, but stdin is a terminal, where the values would show as you type them; pipe them in, or name a file"))
		}
	} else {
		file, openError := os.Open(path) // #nosec G304 -- the user names the file to read
		if openError != nil {
			return nil, withExitCode(exitUsage, fmt.Errorf("--env-file: %w", openError))
		}
		defer func() { _ = file.Close() }()
		source, input = path, file
	}
	content, readError := io.ReadAll(io.LimitReader(input, demoEnvironmentFileLimit+1))
	if readError != nil {
		return nil, fmt.Errorf("reading the env entries from %s: %w", source, readError)
	}
	if len(content) > demoEnvironmentFileLimit {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"the env entries from %s are larger than %d bytes, so nothing was changed", source, demoEnvironmentFileLimit))
	}
	entries, parseError := parseDemoEnvironmentLines(string(content), source)
	if parseError != nil {
		return nil, parseError
	}
	if len(entries) == 0 {
		return nil, withExitCode(exitUsage, fmt.Errorf("no NAME=VALUE entry was read from %s, so nothing was changed", source))
	}
	return entries, nil
}

// parseDemoEnvironmentLines reads NAME=VALUE lines the way an env file is
// written: blank lines and # comments are skipped, a leading "export " is
// dropped, and one pair of quotes around a value is removed.
func parseDemoEnvironmentLines(content string, source string) ([]demoEnvironmentEntry, error) {
	var entries []demoEnvironmentEntry
	for lineIndex, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, isAssignment := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		name = strings.TrimSpace(name)
		if !isAssignment || name == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf(
				"line %d of %s is not NAME=VALUE, so nothing was changed", lineIndex+1, source))
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		entries = append(entries, demoEnvironmentEntry{name: name, value: value})
	}
	return entries, nil
}

const (
	demoAccessOpen         = "open"
	demoAccessOrganisation = "organisation"
)

// demoAccessFromFlag validates --access before anything is fetched, so a
// typo fails as a usage error instead of a platform refusal.
func demoAccessFromFlag(command *cobra.Command) (string, error) {
	value, _ := command.Flags().GetString("access")
	access := strings.ToLower(strings.TrimSpace(value))
	if access != demoAccessOpen && access != demoAccessOrganisation {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"--access must be %q (anyone with the link) or %q (members of the organisation sign in with Ankra), got %q",
			demoAccessOpen, demoAccessOrganisation, value))
	}
	return access, nil
}

// demoAccessDescription is the one-line meaning of an access value, shared by
// `demo config get` and `application previews`.
func demoAccessDescription(access string) string {
	switch access {
	case demoAccessOrganisation:
		return "organisation: visitors sign in with Ankra and must belong to the organisation, and to the project when the application has one"
	case demoAccessOpen:
		return "open: anyone with the link can open a preview"
	default:
		return access
	}
}

// demoAccessProtectionConflict refuses a configuration the platform would
// refuse: the organisation sign-in and the shared password are alternatives.
// The message names the flag that resolves it, which depends on which half
// this command changed and which half was already saved.
func demoAccessProtectionConflict(document demoConfigDocument, accessChanged bool) error {
	if document.Access == nil || *document.Access != demoAccessOrganisation ||
		document.Protected == nil || !*document.Protected {
		return nil
	}
	if accessChanged {
		return withExitCode(exitUsage, errors.New(
			"previews are password-protected, which cannot be combined with --access organisation: add --protected=false to replace the password with the organisation sign-in"))
	}
	return withExitCode(exitUsage, errors.New(
		"previews sit behind the organisation sign-in, which cannot be combined with the password: add --access open to replace the sign-in with the password"))
}

// demoConfigAccess reads the access a demo-config answer carries; empty when
// the platform does not report one.
func demoConfigAccess(payload json.RawMessage) string {
	var answer struct {
		Access string `json:"access"`
	}
	if unmarshalError := json.Unmarshal(payload, &answer); unmarshalError != nil {
		return ""
	}
	return answer.Access
}

func newApplicationDemoConfigSetCommand() *cobra.Command {
	setCommand := &cobra.Command{
		Use:   "set <application-id>",
		Short: "Update the saved demo defaults, preserving everything you do not name",
		Long: `Update the application's saved demo defaults. The command fetches the
current configuration first and applies only the flags you set: --env
entries override by name, everything else is carried forward. An entry that
is saved as a secret stays one when you give it a new value; remove it first
to save it as an ordinary entry.

--env-file reads the entries from a file of NAME=VALUE lines, or from stdin
with '-'. Blank lines and lines starting with # are skipped, a leading
'export ' is dropped and one pair of quotes around a value is removed. An
--env entry of the same name wins over the file.

Values given with --env and --env-file are stored readable: 'demo config get'
and the answer this command prints show them. For a credential, use
--secret-env NAME=<secret>: store the value once with 'ankra secrets create',
which reads it from stdin or a hidden prompt, and name that secret here by
its name or id. The entry then holds a reference to the secret, and the value
is read only when a demo is deployed. A name is given by --secret-env or by
--env/--env-file, not both.

--access organisation puts every preview behind the organisation sign-in:
visitors sign in with Ankra and must belong to the organisation, and to the
project when the application has one. It needs https on the staging cluster.
It cannot be combined with the password protection (--protected): choose one.`,
		Example: `  ankra application demo config set <app-id> --database=true --env DATABASE_URL='${{ ankra.demo_database.url }}'
  ankra application demo config set <app-id> --env-file demo.env
  ankra secrets create demo-api-token < token.txt   # store the credential once
  ankra application demo config set <app-id> --secret-env API_TOKEN=demo-api-token
  ankra application demo config set <app-id> --migrate-command 'pnpm run db:migrate' --database-extension vector
  ankra application demo config set <app-id> --protected=true   # prints the minted password once
  ankra application demo config set <app-id> --access organisation`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			access := ""
			if command.Flags().Changed("access") {
				validated, accessError := demoAccessFromFlag(command)
				if accessError != nil {
					return accessError
				}
				access = validated
			}
			if access == demoAccessOrganisation && command.Flags().Changed("protected") && mustFlagBool(command, "protected") {
				return withExitCode(exitUsage, errors.New(
					"--access organisation and --protected=true cannot be combined: previews use either the organisation sign-in or the shared password, choose one"))
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			currentPayload, getError := apiClient.GetApplicationDemoConfig(command.Context(), applicationID)
			if getError != nil {
				return getError
			}
			var document demoConfigDocument
			if unmarshalError := json.Unmarshal(currentPayload, &document); unmarshalError != nil {
				return unmarshalError
			}
			if document.Env == nil {
				document.Env = []map[string]any{}
			}

			fileEntries, fileError := demoEnvironmentFileEntries(command)
			if fileError != nil {
				return fileError
			}
			plainNames := map[string]bool{}
			for _, entry := range fileEntries {
				document.setEnvironmentEntry(entry.name, entry.value, false)
				plainNames[entry.name] = true
			}
			environmentFlags, _ := command.Flags().GetStringArray("env")
			for _, entry := range environmentFlags {
				name, value, found := strings.Cut(entry, "=")
				name = strings.TrimSpace(name)
				if !found || name == "" {
					return withExitCode(exitUsage, errors.New("--env entries must be NAME=VALUE"))
				}
				document.setEnvironmentEntry(name, value, false)
				plainNames[name] = true
			}
			secretEntries, secretError := demoSecretEnvironmentEntries(command, plainNames)
			if secretError != nil {
				return secretError
			}
			for _, entry := range secretEntries {
				document.setEnvironmentEntry(entry.name, entry.value, true)
			}
			removeFlags, _ := command.Flags().GetStringArray("remove-env")
			for _, name := range removeFlags {
				name = strings.TrimSpace(name)
				kept := document.Env[:0]
				for _, existing := range document.Env {
					if existingName, _ := existing["name"].(string); existingName != name {
						kept = append(kept, existing)
					}
				}
				document.Env = kept
			}
			if command.Flags().Changed("database") {
				document.Database, _ = command.Flags().GetBool("database")
			}
			if command.Flags().Changed("migrate-command") {
				migrateCommand, _ := command.Flags().GetString("migrate-command")
				document.MigrateCommand = &migrateCommand
			}
			if command.Flags().Changed("database-extension") {
				extensions, _ := command.Flags().GetStringArray("database-extension")
				document.DatabaseExtensions = &extensions
			}
			if command.Flags().Changed("protected") {
				protected, _ := command.Flags().GetBool("protected")
				document.Protected = &protected
			}
			if access != "" {
				document.Access = &access
			}
			if conflictError := demoAccessProtectionConflict(document, access != ""); conflictError != nil {
				return conflictError
			}
			if access == "" {
				document.Access = nil
			}

			body, marshalError := json.Marshal(document)
			if marshalError != nil {
				return marshalError
			}
			payload, updateError := apiClient.UpdateApplicationDemoConfig(command.Context(), applicationID, body)
			if updateError != nil {
				return updateError
			}
			if command.Flags().Changed("protected") && document.Protected != nil && !*document.Protected {
				command.PrintErrln("Demo protection is off: the shared password is cleared and new launches answer without a login. Running demos keep their guard until their next redeploy.")
			}
			if access != "" {
				command.PrintErrf("Preview access set to %s.\n", demoAccessDescription(access))
			}
			if command.Flags().Changed("protected") && document.Protected != nil && *document.Protected {
				// The one time this password is visible anywhere. It goes to
				// stderr so a piped JSON answer stays a JSON answer. No
				// password in the answer means protection was already on
				// (nothing was minted), which is said rather than left silent.
				generated, readError := demoGeneratedPassword(payload)
				switch {
				case readError != nil:
					// Never assert a state that was not observed: an unreadable
					// answer may still carry a password the user must see.
					command.PrintErrln("The answer could not be read; a password may have been minted. Inspect the JSON output below.")
				case generated == "":
					command.PrintErrln("Protection was already on, so no new password was minted; run 'demo config rotate-password' to get one.")
				default:
					command.PrintErrf("Demo password minted (shown once, store it now): preview / %s\n", generated)
				}
			}
			return renderApplicationPayload(command, payload)
		},
	}
	setCommand.Flags().Bool("protected", false, "Put every demo behind Ankra's edge password guard (--protected=false turns it off); turning it on prints the minted password once")
	setCommand.Flags().String("access", demoAccessOpen, "Who may open a preview: open (anyone with the link) or organisation (members sign in with Ankra; needs https on the staging cluster)")
	setCommand.Flags().StringArray("env", nil, "Set an env entry as NAME=VALUE (repeatable; overrides by name). The value is stored readable; for a credential use --secret-env")
	setCommand.Flags().String("env-file", "", "Read env entries from a file of NAME=VALUE lines, or '-' for stdin. The values are stored readable, as with --env; for a credential use --secret-env")
	setCommand.Flags().StringArray("secret-env", nil, "Set an env entry that refers to an organisation secret, as NAME=<secret name or id> (repeatable). The value stays in the secret and is never shown by 'demo config get'")
	setCommand.Flags().StringArray("remove-env", nil, "Remove an env entry by name (repeatable)")
	setCommand.Flags().Bool("database", false, "Provision the throwaway per-demo Postgres")
	setCommand.Flags().String("migrate-command", "", "Command that provisions a fresh demo database's schema (empty clears)")
	setCommand.Flags().StringArray("database-extension", nil, "Postgres extension the demo database creates at initdb (repeatable; replaces the saved list)")
	registerStructuredOutputFlags(setCommand)
	return setCommand
}

func newApplicationDemoFixCommand() *cobra.Command {
	fixCommand := &cobra.Command{
		Use:   "fix <application-id> <workspace-id>",
		Short: "Dispatch the AI pre-setup mission for a failed demo",
		Args:  cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, fixError := apiClient.FixApplicationDemo(command.Context(),
				applicationID, strings.TrimSpace(arguments[1]))
			if fixError != nil {
				return fixError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	registerStructuredOutputFlags(fixCommand)
	return fixCommand
}

func newApplicationDemoListCommand() *cobra.Command {
	listCommand := &cobra.Command{
		Use:   "list <application-id>",
		Short: "List the application's active demo workspaces",
		Long: `List the application's active demo workspaces, one row each, with the
components every demo runs. -o json or -o yaml emit the full payload,
including the TTL policy and the staging cluster's status.`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, listError := apiClient.GetApplicationDemos(command.Context(), applicationID)
			if listError != nil {
				return listError
			}
			return renderApplicationDemoList(command, payload)
		},
	}
	registerStructuredOutputFlags(listCommand)
	return listCommand
}

func newApplicationDemoBuildCommand() *cobra.Command {
	buildCommand := &cobra.Command{
		Use:   "build <application-id>",
		Short: "Check whether a branch has a demo-ready container image",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			branch, _ := command.Flags().GetString("branch")
			branch = strings.TrimSpace(branch)
			if branch == "" {
				return withExitCode(exitUsage, errors.New("--branch is required"))
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, buildError := apiClient.CheckApplicationDemoBuild(command.Context(), applicationID, branch)
			if buildError != nil {
				return buildError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	buildCommand.Flags().String("branch", "", "Repository branch to inspect (required)")
	registerStructuredOutputFlags(buildCommand)
	return buildCommand
}

// newApplicationDemoFixBuildCommand is the remedy for the answer `demo build`
// gives. Its sibling `demo fix` repairs a demo whose container crashed; this
// one repairs the case where there is no image to run at all.
func newApplicationDemoFixBuildCommand() *cobra.Command {
	fixBuildCommand := &cobra.Command{
		Use:   "fix-build <application-id>",
		Short: "Fix a branch that has no demo-ready container image",
		Long: `Fix a branch that has no demo-ready container image.

This is what to run when 'demo build' reports that no image exists for a
branch. Ankra applies its own deterministic fixes first (publish-readiness
auto-fix, failed-run rerun, failed-setup retry) and, when those cannot produce
an image, dispatches a one-shot mission agent that investigates the repository
and opens a pull request with the fix.

The answer points at the dispatched mission rather than carrying its result,
so follow the agent run it names.`,
		Example: `  ankra application demo build <application-id> --branch feature/checkout
  ankra application demo fix-build <application-id> --branch feature/checkout`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			branch := strings.TrimSpace(mustFlagString(command, "branch"))
			if branch == "" {
				return withExitCode(exitUsage,
					errors.New("--branch is required: the branch whose build is missing"))
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, fixError := apiClient.FixApplicationBuild(command.Context(),
				applicationID, branch)
			if fixError != nil {
				return fixError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	fixBuildCommand.Flags().String("branch", "", "Repository branch whose build is missing (required)")
	registerStructuredOutputFlags(fixBuildCommand)
	return fixBuildCommand
}

func newApplicationDemoDeployCommand() *cobra.Command {
	deployCommand := &cobra.Command{
		Use:   "deploy <application-id>",
		Short: "Deploy an ephemeral demo workspace",
		Long: `Deploy a short-lived demo workspace for a branch or pull request.

All flags are optional; only the flags you set are sent, so the backend
applies its own defaults for the rest.

A monorepo demo runs every recorded component as its own pod by default.
--component narrows that to the components you name, and the per-component
override flags (--component-tag, --component-port, --component-path) tune
one component each. Because selection and overrides ride the same request
field, an override may only name a component that --component selects: to
tune one component of a full launch, list them all.`,
		Example: `  ankra application demo deploy <app-id> --branch feature/login
  ankra application demo deploy <app-id> --pr-number 42 --ttl-hours 8
  ankra application demo deploy <app-id> --branch main \
    --component crm-frontend --component crm-api \
    --component-port crm-api=8090 --component-path crm-api=/api \
    --entry-component crm-frontend`,
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			demoRequest := client.DeployApplicationDemoRequest{}
			if command.Flags().Changed("branch") {
				branch, _ := command.Flags().GetString("branch")
				demoRequest.Branch = &branch
			}
			if command.Flags().Changed("pr-number") {
				prNumber, _ := command.Flags().GetInt("pr-number")
				demoRequest.PRNumber = &prNumber
			}
			if command.Flags().Changed("image-tag") {
				imageTag, _ := command.Flags().GetString("image-tag")
				demoRequest.ImageTag = &imageTag
			}
			if command.Flags().Changed("ttl-hours") {
				ttlHours, _ := command.Flags().GetInt("ttl-hours")
				demoRequest.TTLHours = &ttlHours
			}
			if command.Flags().Changed("container-port") {
				containerPort, _ := command.Flags().GetInt("container-port")
				demoRequest.ContainerPort = &containerPort
			}
			components, componentsError := demoComponentsFromFlags(command)
			if componentsError != nil {
				return componentsError
			}
			demoRequest.Components = components
			if command.Flags().Changed("entry-component") {
				entryComponent, _ := command.Flags().GetString("entry-component")
				demoRequest.EntryComponent = &entryComponent
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, deployError := apiClient.DeployApplicationDemo(command.Context(), applicationID, demoRequest)
			if deployError != nil {
				return deployError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	deployCommand.Flags().String("branch", "", "Repository branch to deploy")
	deployCommand.Flags().Int("pr-number", 0, "Pull request number to deploy")
	deployCommand.Flags().String("image-tag", "", "Explicit container image tag to deploy")
	deployCommand.Flags().Int("ttl-hours", 0, "Lifetime of the demo workspace in hours")
	deployCommand.Flags().Int("container-port", 0, "Container port to expose")
	deployCommand.Flags().StringArray("component", nil,
		"Component of a monorepo to deploy (repeatable; omitted deploys every component)")
	deployCommand.Flags().StringArray("component-tag", nil,
		"Image tag for one selected component as NAME=TAG (repeatable)")
	deployCommand.Flags().StringArray("component-port", nil,
		"Container port for one selected component as NAME=PORT (repeatable)")
	deployCommand.Flags().StringArray("component-path", nil,
		"Ingress path prefix for one selected component as NAME=/prefix (repeatable; empty keeps it in-cluster only)")
	deployCommand.Flags().String("entry-component", "",
		"Component that owns the demo host's root path (default: the backend's entry heuristic)")
	registerStructuredOutputFlags(deployCommand)
	return deployCommand
}

// demoComponentsFromFlags builds the request's components[] from --component
// and the per-component override flags. It returns nil when no component was
// named, which is how the backend is told to deploy every recorded one.
//
// The overrides are keyed by component name rather than positionally so the
// flags read the same way in any order, and every override must name a
// selected component: components[] carries the selection as well as the
// overrides, so an override for an unlisted component would silently narrow
// the launch to that component alone.
func demoComponentsFromFlags(command *cobra.Command) ([]client.DeployApplicationDemoComponent, error) {
	names, _ := command.Flags().GetStringArray("component")
	imageTags, tagError := demoComponentOverrides(command, "component-tag")
	if tagError != nil {
		return nil, tagError
	}
	ports, portError := demoComponentOverrides(command, "component-port")
	if portError != nil {
		return nil, portError
	}
	paths, pathError := demoComponentOverrides(command, "component-path")
	if pathError != nil {
		return nil, pathError
	}

	positionByName := map[string]int{}
	components := make([]client.DeployApplicationDemoComponent, 0, len(names))
	for _, rawName := range names {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return nil, withExitCode(exitUsage, errors.New("--component cannot be empty"))
		}
		if _, duplicate := positionByName[name]; duplicate {
			return nil, withExitCode(exitUsage, fmt.Errorf("--component %q is listed more than once", name))
		}
		positionByName[name] = len(components)
		components = append(components, client.DeployApplicationDemoComponent{Name: name})
	}

	for _, override := range []struct {
		flagName string
		values   map[string]string
		apply    func(*client.DeployApplicationDemoComponent, string) error
	}{
		{"component-tag", imageTags, func(component *client.DeployApplicationDemoComponent, value string) error {
			component.ImageTag = &value
			return nil
		}},
		{"component-port", ports, func(component *client.DeployApplicationDemoComponent, value string) error {
			port, conversionError := strconv.Atoi(strings.TrimSpace(value))
			if conversionError != nil {
				return fmt.Errorf("--component-port %q is not a number", value)
			}
			component.ContainerPort = &port
			return nil
		}},
		{"component-path", paths, func(component *client.DeployApplicationDemoComponent, value string) error {
			component.IngressPath = &value
			return nil
		}},
	} {
		for name, value := range override.values {
			position, selected := positionByName[name]
			if !selected {
				return nil, withExitCode(exitUsage, fmt.Errorf(
					"--%s names component %q, which --component does not select; add --component %s",
					override.flagName, name, name))
			}
			if applyError := override.apply(&components[position], value); applyError != nil {
				return nil, withExitCode(exitUsage, applyError)
			}
		}
	}
	if len(components) == 0 {
		return nil, nil
	}
	return components, nil
}

// demoComponentOverrides parses one repeatable NAME=VALUE override flag.
// A repeated name overrides by name, matching --env on `demo config set`.
func demoComponentOverrides(command *cobra.Command, flagName string) (map[string]string, error) {
	entries, _ := command.Flags().GetStringArray(flagName)
	if len(entries) == 0 {
		return nil, nil
	}
	values := make(map[string]string, len(entries))
	for _, entry := range entries {
		name, value, found := strings.Cut(entry, "=")
		name = strings.TrimSpace(name)
		if !found || name == "" {
			return nil, withExitCode(exitUsage, fmt.Errorf("--%s entries must be NAME=VALUE", flagName))
		}
		values[name] = value
	}
	return values, nil
}

func newApplicationDemoStopCommand() *cobra.Command {
	stopCommand := &cobra.Command{
		Use:   "stop <application-id> <workspace-id>",
		Short: "Stop and tear down a demo workspace",
		Args:  cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, arguments []string) error {
			if _, formatError := structuredFormatFromFlags(command); formatError != nil {
				return formatError
			}
			workspaceID := strings.TrimSpace(arguments[1])
			if workspaceID == "" {
				return withExitCode(exitUsage, errors.New("workspace id cannot be empty"))
			}
			applicationID, resolveError := resolveApplicationArgument(command, arguments)
			if resolveError != nil {
				return resolveError
			}
			payload, stopError := apiClient.StopApplicationDemo(command.Context(), applicationID, workspaceID)
			if stopError != nil {
				return stopError
			}
			return renderApplicationPayload(command, payload)
		},
	}
	registerStructuredOutputFlags(stopCommand)
	return stopCommand
}

// demoGeneratedPassword reads the once-only generated_password a demo-config
// answer carries after protection was turned on; empty otherwise (protection
// was already on, or the answer was not a configuration echo).
func demoGeneratedPassword(payload json.RawMessage) (string, error) {
	var answer struct {
		GeneratedPassword string `json:"generated_password"`
	}
	if unmarshalError := json.Unmarshal(payload, &answer); unmarshalError != nil {
		return "", unmarshalError
	}
	return answer.GeneratedPassword, nil
}

// demoRotatedPassword reads the once-only password a rotation answers. The
// rotate route answers {username, password, rotated_at, detail}, a different
// shape from the configuration echo's generated_password on purpose: one is
// a credential receipt, the other a configuration with a receipt attached.
func demoRotatedPassword(payload json.RawMessage) (string, error) {
	var answer struct {
		Password string `json:"password"`
	}
	if unmarshalError := json.Unmarshal(payload, &answer); unmarshalError != nil {
		return "", unmarshalError
	}
	return answer.Password, nil
}
