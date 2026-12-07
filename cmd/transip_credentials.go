package cmd

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// transIPPrivateKeyReadLimit caps what is read as a private key. A TransIP
// key is under 2 KiB of PEM, so anything far larger is the wrong file.
const transIPPrivateKeyReadLimit = 64 << 10

// transIPAccountScopeWarning is the scope warning the platform gives on the
// credential: TransIP cannot narrow a key pair.
const transIPAccountScopeWarning = "A TransIP API key pair reaches the whole TransIP account, domains and invoices included: " +
	"TransIP cannot limit it to Kubernetes, to one cluster or to reading. " +
	"Make it in an account that holds only what Ankra should manage."

// transIPAllowlistNote is what a key pair with TransIP's IP allowlist on
// needs from the person creating the credential.
const transIPAllowlistNote = "If the key pair only accepts whitelisted IP addresses (TransIP's default), " +
	"the IPv4 addresses Ankra calls from must be on its list in the TransIP control panel (My Account, API); " +
	"a refused create names the address Ankra called from when TransIP reports it."

// transIPNotEnabledHint says why a TransIP route answered not found.
const transIPNotEnabledHint = "TransIP is in closed beta and is not enabled for this organisation " +
	"(the transip_provider feature flag is off); ask Ankra to turn it on"

var transIPCredentialCmd = &cobra.Command{
	Use:   "transip",
	Short: "Manage TransIP credentials (closed beta)",
	Long: `List and create TransIP API credentials, for TransIP Kubernetes
('ankra cluster managed create --provider transip').

TransIP is in closed beta: these commands answer not found until Ankra turns
on the transip_provider feature flag for your organisation.

A TransIP credential is the login of your TransIP control panel account and
the private key of an API key pair made in the control panel (My Account,
API). Two things to know before you make one:

- ` + transIPAccountScopeWarning + `
- ` + transIPAllowlistNote,
}

var transIPCredentialListCmd = &cobra.Command{
	Use:   "list",
	Short: "List TransIP API credentials",
	RunE: func(cmd *cobra.Command, args []string) error {
		credentials, listError := apiClient.ListTransIPCredentials()
		if listError != nil {
			return fmt.Errorf("listing TransIP credentials: %w", withTransIPNotEnabledHint(client.ManagedK8sProviderTransIP, listError))
		}
		if credentials == nil {
			credentials = []client.Credential{}
		}
		if handled, renderError := renderStructured(cmd, credentials); renderError != nil {
			return renderError
		} else if handled {
			return nil
		}

		if len(credentials) == 0 {
			fmt.Println("No TransIP credentials found.")
			return nil
		}

		credentialsTable := table.NewWriter()
		credentialsTable.SetOutputMirror(os.Stdout)
		credentialsTable.SetStyle(table.StyleRounded)
		credentialsTable.AppendHeader(table.Row{"ID", "Name", "Available", "Created"})
		credentialsTable.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMin: 36},
			{Number: 2, WidthMin: 20},
			{Number: 3, WidthMin: 10},
			{Number: 4, WidthMin: 15},
		})
		for _, credential := range credentials {
			available := "yes"
			if !credential.Available {
				available = "no"
			}
			credentialsTable.AppendRow(table.Row{credential.ID, credential.Name, available, formatTimeAgo(credential.CreatedAt)})
		}
		credentialsTable.Render()
		return nil
	},
}

var transIPCredentialCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a TransIP API credential from a key pair's private key",
	Long: `Create a TransIP credential from the login of your TransIP control panel
account and the private key of a TransIP API key pair.

The private key is read from a file (--private-key-file) or from stdin
(--private-key-stdin), never from a flag value, so it stays out of shell
history and the process list. It is sent to Ankra once, stored in Vault, and
never printed. TransIP shows a private key only once, when the key pair is
made: keep it in a secret manager, and never put it in Git.

Before anything is stored, Ankra signs in to TransIP with the key pair. The
create is refused, and nothing is stored, when the key is not an RSA private
key in PEM, when TransIP refuses the login or the key pair, when the key pair
only accepts whitelisted IP addresses and Ankra's address is not on the list
(the refusal names the address to add), or when the API is switched off for
the account.

` + transIPAccountScopeWarning + `

` + transIPAllowlistNote + `

TransIP is in closed beta: the command answers not found until Ankra turns
on the transip_provider feature flag for your organisation.

Examples:
  ankra credentials transip create --name transip-prod --login my-login --private-key-file ~/transip/ankra.key
  cat ankra.key | ankra credentials transip create --name transip-prod --login my-login --private-key-stdin`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		name = strings.TrimSpace(name)
		if name == "" {
			return withExitCode(exitUsage, errors.New("--name must name the credential"))
		}
		login, _ := cmd.Flags().GetString("login")
		login = strings.TrimSpace(login)
		if login == "" {
			return withExitCode(exitUsage, errors.New("--login must name the TransIP control panel login the key pair belongs to"))
		}
		privateKey, keyError := readTransIPPrivateKey(cmd)
		if keyError != nil {
			return keyError
		}

		errorOutput := cmd.ErrOrStderr()
		_, _ = fmt.Fprintln(errorOutput, "Note: "+transIPAccountScopeWarning)
		_, _ = fmt.Fprintln(errorOutput, "Note: "+transIPAllowlistNote)

		result, createError := apiClient.CreateTransIPCredential(client.CreateTransIPCredentialRequest{
			Name:       name,
			Login:      login,
			PrivateKey: privateKey,
		})
		if createError != nil {
			return fmt.Errorf("creating TransIP credential: %w", withTransIPNotEnabledHint(client.ManagedK8sProviderTransIP, createError))
		}
		if !result.Success {
			message := "failed to create TransIP credential:"
			for _, resourceError := range result.Errors {
				message += fmt.Sprintf("\n  - %s: %s", resourceError.Key, resourceError.Message)
			}
			return errors.New(message)
		}

		fmt.Printf("TransIP credential '%s' created successfully!\n", name)
		if result.ID != "" {
			fmt.Printf("  Credential ID: %s\n", result.ID)
			fmt.Printf("\nCreate a cluster with it:\n  ankra cluster managed create --provider transip --credential-id %s --name <name> --location <zone> --node-pool-size <size>\n", result.ID)
		}
		return nil
	},
}

// readTransIPPrivateKey reads the private key from --private-key-file or
// --private-key-stdin (exactly one) and returns the one PEM block that holds
// it, re-encoded, so text around the block and any later block are never
// sent. It refuses, before anything is sent, a --private-key-file value that
// is key material itself (the PEM given where its path belongs), and what
// does not parse as an unencrypted RSA private key. No message quotes what
// was read nor names a private key's PEM label, and the error of an open
// that failed names the reason, not the path, since the path is what a
// mistaken value would be.
func readTransIPPrivateKey(cmd *cobra.Command) (client.TransIPPrivateKey, error) {
	keyFile, _ := cmd.Flags().GetString("private-key-file")
	keyFile = strings.TrimSpace(keyFile)
	isFromStdin, _ := cmd.Flags().GetBool("private-key-stdin")
	switch {
	case keyFile != "" && isFromStdin:
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, errors.New("pass one of --private-key-file or --private-key-stdin, not both"))
	case keyFile == "" && !isFromStdin:
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, errors.New(
			"the private key is read from a file or from stdin, never a flag value: pass --private-key-file <path> or --private-key-stdin"))
	}

	source := "stdin"
	reader := cmd.InOrStdin()
	if keyFile != "" {
		if isTransIPKeyMaterial(keyFile) {
			return client.TransIPPrivateKey{}, withExitCode(exitUsage, errors.New(
				"--private-key-file takes the path of the file that holds the key, and the value given is key material, not a path: "+
					"write the key to a file and pass its path, or pipe it with --private-key-stdin"))
		}
		source = keyFile
		keyHandle, openError := os.Open(keyFile)
		if openError != nil {
			return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf("open the private key file: %w", withoutPath(openError)))
		}
		defer func() { _ = keyHandle.Close() }()
		reader = keyHandle
	}

	raw, readError := io.ReadAll(io.LimitReader(reader, transIPPrivateKeyReadLimit+1))
	if readError != nil {
		return client.TransIPPrivateKey{}, fmt.Errorf("read the private key from %s: %w", source, withoutPath(readError))
	}
	if len(raw) > transIPPrivateKeyReadLimit {
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
			"%s holds more than 64 KiB, and a TransIP private key is under 2 KiB: is it the right file?", source))
	}
	content := strings.TrimSpace(string(raw))
	if content == "" {
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf("no private key was read from %s", source))
	}
	block, _ := pem.Decode([]byte(armouredTransIPPrivateKey(content)))
	if block == nil {
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
			"%s holds no PEM-encoded key, nor a key without its BEGIN and END lines: give the private key TransIP showed when the key pair was made", source))
	}
	if block.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED") {
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
			"%s holds a passphrase-protected key, and Ankra needs the unencrypted RSA private key TransIP showed", source))
	}
	if block.Type != "PRIVATE KEY" && block.Type != "RSA PRIVATE KEY" {
		if strings.Contains(block.Type, "PRIVATE KEY") {
			return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
				"%s holds a private key of another kind, and TransIP signs with an unencrypted RSA private key", source))
		}
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
			"%s holds a PEM block labelled %q, and TransIP signs with an unencrypted RSA private key", source, block.Type))
	}
	if !isRSAPrivateKey(block) {
		return client.TransIPPrivateKey{}, withExitCode(exitUsage, fmt.Errorf(
			"%s holds a key block that does not parse as an RSA private key, and TransIP signs with one", source))
	}
	return client.NewTransIPPrivateKey(string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))), nil
}

// transIPArmourLine is a BEGIN or END line of a PEM block.
var transIPArmourLine = regexp.MustCompile(`-----(BEGIN|END) [A-Z0-9 ]*-----`)

// armouredTransIPPrivateKey is the key read, as PEM. TransIP's control panel
// copies a new key pair's private key without its BEGIN and END lines, so a
// key pasted from it into a file or piped in is only its base64 body. Such a
// body, or one that kept only one of its lines, gets them back when it
// parses as a PKCS #8 or a PKCS #1 private key, labelled by the form that
// parsed. Everything else is returned as it was read, for the checks after
// it to refuse in their own words.
func armouredTransIPPrivateKey(content string) string {
	if block, _ := pem.Decode([]byte(content)); block != nil {
		return content
	}
	body := strings.Join(strings.Fields(transIPArmourLine.ReplaceAllString(content, "")), "")
	der, decodeError := base64.RawStdEncoding.DecodeString(strings.TrimRight(body, "="))
	if decodeError != nil || len(der) == 0 {
		return content
	}
	blockType := ""
	if _, pkcs8Error := x509.ParsePKCS8PrivateKey(der); pkcs8Error == nil {
		blockType = "PRIVATE KEY"
	} else if _, pkcs1Error := x509.ParsePKCS1PrivateKey(der); pkcs1Error == nil {
		blockType = "RSA PRIVATE KEY"
	} else {
		return content
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}))
}

// isTransIPKeyMaterial reports whether a --private-key-file value is key
// material rather than a path: a PEM marker or a line break, which no path
// a person types carries, is the key given where its path belongs.
func isTransIPKeyMaterial(value string) bool {
	return strings.ContainsAny(value, "\r\n") || strings.Contains(value, "-----") || strings.Contains(value, "PRIVATE KEY")
}

// withoutPath is a file error without the path it names: the reason (no
// such file, permission denied, name too long) stays, so errors.Is still
// matches it, and a path that was really part of a key is never printed.
func withoutPath(fileError error) error {
	var pathError *fs.PathError
	if errors.As(fileError, &pathError) {
		return pathError.Err
	}
	return fileError
}

// isRSAPrivateKey reports whether a PEM block parses as an RSA private key:
// PKCS #1 under "RSA PRIVATE KEY", PKCS #8 holding an RSA key under
// "PRIVATE KEY". The parse errors are dropped, never shown.
func isRSAPrivateKey(block *pem.Block) bool {
	if block.Type == "RSA PRIVATE KEY" {
		_, parseError := x509.ParsePKCS1PrivateKey(block.Bytes)
		return parseError == nil
	}
	parsed, parseError := x509.ParsePKCS8PrivateKey(block.Bytes)
	if parseError != nil {
		return false
	}
	_, isRSA := parsed.(*rsa.PrivateKey)
	return isRSA
}

// withTransIPNotEnabledHint adds the closed-beta reason to the bare
// not-found answer of a TransIP route whose path names nothing of its own
// (the credential listing and create, a managed create, discover or
// import). The platform answers exactly {"detail":"Not Found"} while the
// organisation's transip_provider flag is off, and a platform without the
// route answers the same or no detail at all; a not-found that carries a
// sentence of its own (a credential that does not exist) is the platform's
// answer and gets no hint. The not-found exit code stays.
func withTransIPNotEnabledHint(provider client.ManagedK8sProvider, err error) error {
	if provider != client.ManagedK8sProviderTransIP {
		return err
	}
	var unexpected *client.UnexpectedResponseError
	if errors.As(err, &unexpected) && unexpected.StatusCode == http.StatusNotFound &&
		(unexpected.Detail == "" || unexpected.Detail == transIPBareNotFoundDetail) {
		return fmt.Errorf("%w (%s)", err, transIPNotEnabledHint)
	}
	return err
}

// transIPBareNotFoundDetail is the detail of the platform's answer for a
// TransIP route while the transip_provider flag is off, the same detail its
// router gives a path it does not serve.
const transIPBareNotFoundDetail = "Not Found"

func init() {
	transIPCredentialCreateCmd.Flags().String("name", "", "Credential name (required)")
	transIPCredentialCreateCmd.Flags().String("login", "", "Login of the TransIP control panel account the key pair belongs to (required)")
	transIPCredentialCreateCmd.Flags().String("private-key-file", "", "Path to the key pair's private key (PEM); the key is never passed as a flag value")
	transIPCredentialCreateCmd.Flags().Bool("private-key-stdin", false, "Read the key pair's private key (PEM) from stdin")
	_ = transIPCredentialCreateCmd.MarkFlagRequired("name")
	_ = transIPCredentialCreateCmd.MarkFlagRequired("login")

	registerStructuredOutputFlags(transIPCredentialListCmd)

	transIPCredentialCmd.AddCommand(transIPCredentialListCmd)
	transIPCredentialCmd.AddCommand(transIPCredentialCreateCmd)
	credentialsCmd.AddCommand(transIPCredentialCmd)
}
