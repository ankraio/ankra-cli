package cmd

import (
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// A value given as a flag stays in the shell history and shows in the process
// list for as long as the command runs. This guard walks the whole command
// tree and fails when a flag that reads as taking a credential has no way to
// give the value that is not an argument: a --<name>-stdin or --<name>-file
// flag beside it. A flag that only looks like one is listed below with the
// reason, so the exception is a decision somebody wrote down.

// secretFlagWords are the words that make a flag name read as taking a
// credential: --api-key, --token, --client-secret, --password.
var secretFlagWords = map[string]bool{
	"key": true, "token": true, "secret": true, "password": true, "passphrase": true,
}

// flagNameLooksSecret reports whether a flag name reads as taking a
// credential: one of its words is a secretFlagWords entry, or it is a webhook
// URL, which carries its token in the address.
func flagNameLooksSecret(name string) bool {
	words := strings.Split(name, "-")
	for _, word := range words {
		if secretFlagWords[word] {
			return true
		}
	}
	return words[len(words)-1] == "url" && strings.Contains(name, "webhook")
}

// secretFlagHasSaferSibling reports whether the command offers a way to give
// the flag's value that is not an argument: --<name>-stdin or --<name>-file.
// A flag that is itself such a way (--token-file, --private-key-file) names a
// file, not the value.
func secretFlagHasSaferSibling(command *cobra.Command, name string) bool {
	if strings.HasSuffix(name, "-file") || strings.HasSuffix(name, "-stdin") {
		return true
	}
	return command.Flags().Lookup(name+"-stdin") != nil || command.Flags().Lookup(name+"-file") != nil
}

// secretLookingFlag is one flag the walk found: a string flag whose name
// reads as taking a credential, with no stdin or file flag beside it.
type secretLookingFlag struct {
	commandPath string
	name        string
}

func (flag secretLookingFlag) String() string {
	return flag.commandPath + " --" + flag.name
}

// secretLookingStringFlags lists every such flag under root, each on the
// command that declares it.
func secretLookingStringFlags(root *cobra.Command) []secretLookingFlag {
	var found []secretLookingFlag
	var walk func(command *cobra.Command)
	walk = func(command *cobra.Command) {
		command.LocalFlags().VisitAll(func(flag *pflag.Flag) {
			switch flag.Value.Type() {
			case "string", "stringArray", "stringSlice":
			default:
				return
			}
			if !flagNameLooksSecret(flag.Name) || secretFlagHasSaferSibling(command, flag.Name) {
				return
			}
			found = append(found, secretLookingFlag{commandPath: command.CommandPath(), name: flag.Name})
		})
		for _, subcommand := range command.Commands() {
			walk(subcommand)
		}
	}
	walk(root)
	sort.Slice(found, func(left, right int) bool { return found[left].String() < found[right].String() })
	return found
}

// secretFlagNamesThatHoldNoSecret are flag names that carry a secret word and
// are, by their own wording, something else on every command that has them:
// a name, an id, a public half, a count.
var secretFlagNamesThatHoldNoSecret = map[string]string{
	"access-key-id":            "the public identifier of an access key pair; the secret half has its own input",
	"demo-tls-secret":          "the name of a Kubernetes Secret, not its content",
	"generate-key":             "which keys a generated Secret gets; a fixed value there is documented as non-secret",
	"generate-secret":          "the name of a Secret the profile generates, not a value",
	"idempotency-key":          "a deduplication key the caller makes up",
	"password-secret":          "the name of the repository secret that holds the password",
	"project-key":              "a Jira project key such as PLAT",
	"public-key":               "a public key is the half that is handed out",
	"pull-secret":              "the name of an image pull secret",
	"registry-password-secret": "the name of the repository secret that holds the password",
	"registry-pull-secret":     "the name of an image pull secret",
	"registry-username-secret": "the name of the repository secret that holds the user name",
	"request-key":              "a UUID that identifies a request for retries",
	"secret-env":               "NAME=<organisation secret name or id>; the entry stores a reference and the value stays in the secret",
	"secret-reference":         "name=<credential grant id>; the command refuses a value",
	"set-secret":               "name=<organisation secret name or id>; the value never leaves Ankra",
	"ssh-key-credential-id":    "the id of a stored SSH key credential",
	"ssh-key-credential-ids":   "the ids of stored SSH key credentials",
	"token-hard-cap":           "a number of model tokens",
	"token-id":                 "the id of a Proxmox VE API token, such as root@pam!ankra; its secret is asked for",
	"token-soft-cap":           "a number of model tokens",
	"username-secret":          "the name of the repository secret that holds the user name",
}

// secretFlagExceptions are single flags, as "<command path> --<flag>", that
// read as taking a credential and are left without a stdin or file flag, each
// with the reason.
var secretFlagExceptions = map[string]string{
	"ankra --token": "the API token for one invocation; ANKRA_API_TOKEN and 'ankra login' are the ways that keep it out of the arguments",

	"ankra ai anthropic set --api-key":                        "omitting the flag reads the key from stdin or a hidden prompt (resolveSecretInput)",
	"ankra ai endpoints create --api-key":                     "omitting the flag reads the key from stdin or a hidden prompt (resolveSecretInput)",
	"ankra ai openai set --api-key":                           "omitting the flag reads the key from stdin or a hidden prompt (resolveSecretInput)",
	"ankra ai openrouter set --api-key":                       "omitting the flag reads the key from stdin or a hidden prompt (resolveSecretInput)",
	"ankra org dns credentials create --webhook-provider-url": "omitting the flag reads the URL from stdin or a hidden prompt (resolveSecretInput)",
	"ankra org mcp-servers add --secret-header":               "given as Key alone, the value comes from a hidden prompt or a line of stdin",

	"ankra ai models create --key":                   "the catalogue key that names the model",
	"ankra ai models update --key":                   "the catalogue key that names the model",
	"ankra cluster encrypt addon --key":              "the name of the YAML key to encrypt, not key material",
	"ankra cluster encrypt manifest --key":           "the name of the YAML key to encrypt, not key material",
	"ankra secrets adopt --key":                      "the name of the key under the Secret's data to adopt",
	"ankra credentials scaleway create --access-key": "the public identifier of the key pair; the secret key is asked for",
}

func TestEverySecretLookingFlagHasAStdinOrFileFlagOrAReason(t *testing.T) {
	found := secretLookingStringFlags(rootCmd)
	if len(found) == 0 {
		t.Fatal("the walk found no flag at all, so it checks nothing")
	}
	usedNames, usedExceptions := map[string]bool{}, map[string]bool{}
	for _, flag := range found {
		if _, isHarmlessName := secretFlagNamesThatHoldNoSecret[flag.name]; isHarmlessName {
			usedNames[flag.name] = true
			continue
		}
		if _, isException := secretFlagExceptions[flag.String()]; isException {
			usedExceptions[flag.String()] = true
			continue
		}
		t.Errorf("%s reads as taking a credential, and a flag value stays in the shell history and the process list. "+
			"Add --%s-stdin (readSecretFromStdinOrPrompt) or --%s-file beside it, "+
			"or list it in secretFlagExceptions with the reason it needs neither",
			flag, flag.name, flag.name)
	}
	for name := range secretFlagNamesThatHoldNoSecret {
		if !usedNames[name] {
			t.Errorf("secretFlagNamesThatHoldNoSecret lists --%s, which no command has any more: remove the entry", name)
		}
	}
	for entry := range secretFlagExceptions {
		if !usedExceptions[entry] {
			t.Errorf("secretFlagExceptions lists %q, which the walk no longer finds (the flag is gone, or has a stdin or file flag now): remove the entry", entry)
		}
	}
}

func TestSecretFlagExceptionsAllCarryAReason(t *testing.T) {
	for name, reason := range secretFlagNamesThatHoldNoSecret {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("secretFlagNamesThatHoldNoSecret[%q] has no reason", name)
		}
	}
	for entry, reason := range secretFlagExceptions {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("secretFlagExceptions[%q] has no reason", entry)
		}
	}
}

func TestFlagNameLooksSecret(t *testing.T) {
	for name, want := range map[string]bool{
		"api-key":              true,
		"token":                true,
		"client-secret":        true,
		"password":             true,
		"webhook-provider-url": true,
		"webhook-url":          true,
		"base-url":             false,
		"keyring":              false,
		"name":                 false,
		"tokens":               false,
	} {
		if got := flagNameLooksSecret(name); got != want {
			t.Errorf("flagNameLooksSecret(%q) = %v, want %v", name, got, want)
		}
	}
}

// The guard has to fail on the thing it exists for: a command that takes a
// credential as a flag and offers nothing else.
func TestSecretFlagGuardFindsAFlagOnlyCredential(t *testing.T) {
	root := &cobra.Command{Use: "tool"}
	flagOnly := &cobra.Command{Use: "connect", Run: func(*cobra.Command, []string) {}}
	flagOnly.Flags().String("api-token", "", "")
	withStdin := &cobra.Command{Use: "rotate", Run: func(*cobra.Command, []string) {}}
	withStdin.Flags().String("password", "", "")
	withStdin.Flags().Bool("password-stdin", false, "")
	withFile := &cobra.Command{Use: "import", Run: func(*cobra.Command, []string) {}}
	withFile.Flags().String("private-key-file", "", "")
	notText := &cobra.Command{Use: "limit", Run: func(*cobra.Command, []string) {}}
	notText.Flags().Int("token-budget", 0, "")
	root.AddCommand(flagOnly, withStdin, withFile, notText)

	found := secretLookingStringFlags(root)
	if len(found) != 1 || found[0].String() != "tool connect --api-token" {
		t.Fatalf("found = %v, want only the flag-only credential", found)
	}
}
