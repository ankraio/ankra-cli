package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"

	"ankra/internal/client"
)

// The plain environment values of an application: the variables its workloads
// read that are not secrets. Unlike an environment secret, a value can be
// read back.

func newApplicationEnvValuesCommand() *cobra.Command {
	envValuesCommand := &cobra.Command{
		Use:     "env-values",
		Aliases: []string{"env-value"},
		Short:   "Manage the plain environment values an application's workloads read",
		Long: `Manage the plain environment values an application's workloads read, such as
LOG_LEVEL. A value can be read back by anyone who may read the application, so
a password or a token belongs in 'ankra application env-secrets' instead.

A value is shared by every environment, or set for one with --environment. An
environment uses its own value when it has one, and the shared one otherwise.

A change reaches what is running only when you apply it:
'ankra application env-secrets apply <application>' applies the values and the
secrets together.`,
		Example: `  ankra application env-values list shop --environment production
  ankra application env-values set shop LOG_LEVEL --value info
  ankra application env-values set shop LOG_LEVEL --value debug --environment staging
  ankra application env-values inherit shop LOG_LEVEL --environment staging`,
	}
	envValuesCommand.AddCommand(
		newApplicationEnvValuesListCommand(),
		newApplicationEnvValuesSetCommand(),
		newApplicationEnvValuesDeleteCommand(),
		newApplicationEnvValuesInheritCommand(),
	)
	return envValuesCommand
}

const envValuesApplyHint = "This does not change what is running. Apply it with 'ankra application env-secrets apply %s'.\n"

// applicationEnvironmentFromFlag resolves the application argument and an
// optional --environment. The environment id is "" when the flag is left out;
// a flag given blank is refused rather than read as "every environment".
func applicationEnvironmentFromFlag(command *cobra.Command, arguments []string) (string, string, error) {
	applicationID, resolveError := resolveApplicationArgument(command, arguments)
	if resolveError != nil {
		return "", "", resolveError
	}
	if !command.Flags().Changed("environment") {
		return applicationID, "", nil
	}
	reference, _ := command.Flags().GetString("environment")
	environmentID, environmentError := resolveApplicationAlertEnvironment(command, applicationID, reference)
	return applicationID, environmentID, environmentError
}

func newApplicationEnvValuesListCommand() *cobra.Command {
	listCommand := newOperationCommand(operationCommand{
		use:     "list <application>",
		aliases: []string{"ls"},
		short:   "List an application's plain environment values",
		long: `List an application's plain environment values: the shared ones, or with
--environment the ones that environment runs with and where each comes from.`,
		example: `  ankra application env-values list shop
  ankra application env-values list shop --environment production -o json`,
		arguments: cobra.ExactArgs(1),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			applicationID, environmentID, resolveError := applicationEnvironmentFromFlag(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, listError := apiClient.ListApplicationEnvValues(command.Context(), applicationID, environmentID)
			if listError != nil {
				return nil, fmt.Errorf("reading the environment values: %w", listError)
			}
			return document, nil
		},
		human: printApplicationEnvValues,
	})
	listCommand.Flags().String("environment", "", "What this environment runs with, by name or id; without it, the shared values")
	return listCommand
}

func printApplicationEnvValues(out io.Writer, document json.RawMessage) error {
	var view struct {
		Values []struct {
			Key       string                               `json:"key"`
			Value     *string                              `json:"value"`
			Source    string                               `json:"source"`
			Status    string                               `json:"status"`
			UpdatedAt *string                              `json:"updated_at"`
			UpdatedBy *client.ApplicationAlertAcknowledger `json:"updated_by"`
		} `json:"values"`
	}
	if decodeError := decodeDocument(document, &view); decodeError != nil {
		return decodeError
	}
	if len(view.Values) == 0 {
		_, _ = fmt.Fprintln(out, "No plain environment values are set.")
		return nil
	}
	rows := make([]table.Row, 0, len(view.Values))
	for _, entry := range view.Values {
		value := "-"
		switch entry.Status {
		case "disabled":
			value = "(turned off here)"
		case "not_set":
			value = "(not set)"
		default:
			if entry.Value != nil {
				value = savedLogSearchPlainWords(*entry.Value)
			}
		}
		changed := "-"
		if entry.UpdatedAt != nil {
			changed = applicationAlertMoment(*entry.UpdatedAt)
		}
		rows = append(rows, table.Row{entry.Key, value, orDash(entry.Source), changed, personName(entry.UpdatedBy)})
	}
	renderRoundedTable(out, table.Row{"Key", "Value", "From", "Changed", "By"}, rows)
	return nil
}

// personName is a person the platform names, "-" when it names nobody.
func personName(person *client.ApplicationAlertAcknowledger) string {
	if person == nil {
		return "-"
	}
	return orDash(stringValue(person.Name))
}

func newApplicationEnvValuesSetCommand() *cobra.Command {
	setCommand := newOperationCommand(operationCommand{
		use:   "set <application> <KEY>",
		short: "Set one plain environment value",
		long: `Set one plain environment value, for every environment or for one.

The value comes from --value or from stdin. It is stored as plain text that
can be read back. A value that looks like a password, a key or a token is
refused: store it with 'ankra application env-secrets set', or pass
--confirm-plain when it is no secret.

A key that already holds an environment secret is refused.`,
		example: `  ankra application env-values set shop LOG_LEVEL --value info
  ankra application env-values set shop LOG_LEVEL --value debug --environment staging
  ankra application env-values set shop FEATURES < features.json`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			key := strings.TrimSpace(arguments[1])
			if keyError := validateEnvSecretKey(key); keyError != nil {
				return nil, keyError
			}
			value, valueError := plainValueFromFlagOrStdin(command, key)
			if valueError != nil {
				return nil, valueError
			}
			confirmPlain, _ := command.Flags().GetBool("confirm-plain")
			applicationID, environmentID, resolveError := applicationEnvironmentFromFlag(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			document, setError := apiClient.SetApplicationEnvValue(command.Context(), applicationID, environmentID, key, value, confirmPlain)
			if setError != nil {
				if !confirmPlain && strings.Contains(setError.Error(), "confirm_plain") {
					return nil, withExitCode(exitUsage, fmt.Errorf(
						"%s looks like a secret, and a plain value can be read back by anyone who may read the application: "+
							"store it with 'ankra application env-secrets set', or pass --confirm-plain when it is no secret: %w", key, setError))
				}
				return nil, fmt.Errorf("setting %s: %w", key, setError)
			}
			_, _ = fmt.Fprintf(command.ErrOrStderr(), envValuesApplyHint, strings.TrimSpace(arguments[0]))
			return document, nil
		},
		human: func(out io.Writer, _ json.RawMessage) error {
			_, _ = fmt.Fprintln(out, "Value set.")
			return nil
		},
	})
	setCommand.Flags().String("value", "", "The value; without it, the value is read from stdin")
	setCommand.Flags().String("environment", "", "Set it for this environment only, by name or id; without it, for every environment")
	setCommand.Flags().Bool("confirm-plain", false, "Store it as plain text even when it looks like a secret")
	return setCommand
}

// plainValueFromFlagOrStdin reads a value that is not a secret from --value,
// or from what is piped in, less the one newline a pipe adds.
func plainValueFromFlagOrStdin(command *cobra.Command, key string) (string, error) {
	value, _ := command.Flags().GetString("value")
	if !command.Flags().Changed("value") {
		if promptIsInteractive(command.InOrStdin()) {
			return "", withExitCode(exitUsage, fmt.Errorf("pass the value of %s with --value, or pipe it on stdin", key))
		}
		content, readError := readDocumentFile(command, "-")
		if readError != nil {
			return "", readError
		}
		value = withoutOneTrailingNewline(string(content))
	}
	if value == "" {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"the value of %s is empty: pass a value, or remove the key with 'ankra application env-values delete'", key))
	}
	return value, nil
}

func newApplicationEnvValuesDeleteCommand() *cobra.Command {
	deleteCommand := newOperationCommand(operationCommand{
		use:   "delete <application> <KEY>",
		short: "Remove a shared value, or turn a key off in one environment",
		long: `Remove a shared value, or with --environment turn the key off in that
environment, so its workloads do not get it even when a shared value is set.
'inherit' goes back to the shared value instead.

It asks first; --yes skips the question.`,
		example: `  ankra application env-values delete shop LOG_LEVEL
  ankra application env-values delete shop LOG_LEVEL --environment production --yes`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			key := strings.TrimSpace(arguments[1])
			if keyError := validateEnvSecretKey(key); keyError != nil {
				return nil, keyError
			}
			applicationID, environmentID, resolveError := applicationEnvironmentFromFlag(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			question := fmt.Sprintf("Remove the shared value of %s from application %q? [y/N]: ", key, strings.TrimSpace(arguments[0]))
			if environmentID != "" {
				environment, _ := command.Flags().GetString("environment")
				question = fmt.Sprintf("Turn %s off in environment %q of application %q? [y/N]: ", key,
					strings.TrimSpace(environment), strings.TrimSpace(arguments[0]))
			}
			yes, _ := command.Flags().GetBool("yes")
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), question, yes); confirmError != nil {
				return nil, confirmError
			}
			document, deleteError := apiClient.DeleteApplicationEnvValue(command.Context(), applicationID, environmentID, key)
			if deleteError != nil {
				return nil, fmt.Errorf("removing %s: %w", key, deleteError)
			}
			_, _ = fmt.Fprintf(command.ErrOrStderr(), envValuesApplyHint, strings.TrimSpace(arguments[0]))
			return document, nil
		},
		human: func(out io.Writer, _ json.RawMessage) error {
			_, _ = fmt.Fprintln(out, "Value removed.")
			return nil
		},
	})
	deleteCommand.Flags().String("environment", "", "Turn the key off in this environment only, by name or id")
	deleteCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return deleteCommand
}

func newApplicationEnvValuesInheritCommand() *cobra.Command {
	inheritCommand := newOperationCommand(operationCommand{
		use:   "inherit <application> <KEY> --environment <environment>",
		short: "Make one environment use the shared value again",
		long: `Make one environment use the shared value again. The environment's own value,
or that the key was turned off there, is dropped.

It asks first; --yes skips the question.`,
		example:   `  ankra application env-values inherit shop LOG_LEVEL --environment staging`,
		arguments: cobra.ExactArgs(2),
		invoke: func(command *cobra.Command, arguments []string) (json.RawMessage, error) {
			key := strings.TrimSpace(arguments[1])
			if keyError := validateEnvSecretKey(key); keyError != nil {
				return nil, keyError
			}
			applicationID, environmentID, resolveError := applicationEnvironmentFromFlag(command, arguments)
			if resolveError != nil {
				return nil, resolveError
			}
			if environmentID == "" {
				return nil, withExitCode(exitUsage, errors.New("--environment is required: only an environment can use the shared value again"))
			}
			environment, _ := command.Flags().GetString("environment")
			yes, _ := command.Flags().GetBool("yes")
			if confirmError := confirmPrompt(command.InOrStdin(), command.ErrOrStderr(), fmt.Sprintf(
				"Drop what environment %q sets for %s and use the shared value? [y/N]: ", strings.TrimSpace(environment), key), yes); confirmError != nil {
				return nil, confirmError
			}
			document, inheritError := apiClient.InheritApplicationEnvValue(command.Context(), applicationID, environmentID, key)
			if inheritError != nil {
				return nil, fmt.Errorf("using the shared value of %s: %w", key, inheritError)
			}
			_, _ = fmt.Fprintf(command.ErrOrStderr(), envValuesApplyHint, strings.TrimSpace(arguments[0]))
			return document, nil
		},
		human: func(out io.Writer, _ json.RawMessage) error {
			_, _ = fmt.Fprintln(out, "The environment uses the shared value.")
			return nil
		},
	})
	inheritCommand.Flags().String("environment", "", "The environment, by name or id (required)")
	inheritCommand.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt")
	return inheritCommand
}
