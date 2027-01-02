package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ankra/internal/boxssh"
	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func addBoxSSH() {
	boxCmd.AddCommand(&cobra.Command{
		Use: "ssh <box>", Short: "Connect to a box using local OpenSSH",
		Long:    "Open a shell as box using ssh and ssh-keygen. A paused box can take longer to connect. Each connection uses a temporary key. The first connection saves the host key for that platform and Box ID. Later connections check it, even when you change how you select your organisation.",
		Example: "  ankra box ssh checkout", Args: cobra.ExactArgs(1), RunE: runBoxSSH,
	}, &cobra.Command{
		Use: "ssh-config [box]", Short: "Print OpenSSH entries for one box or this project's boxes",
		Long:    "Print OpenSSH configuration for scp and remote editors. Save it as a separate file and select it with -F or your editor's SSH config setting. Connect to ankra-box-NAME. Each entry identifies a specific box. Generate it again if you replace that box or move the CLI. The proxy uses your current Ankra login.",
		Example: "  ankra box ssh-config checkout > boxes.conf\n  scp -F boxes.conf app.txt ankra-box-checkout:app.txt",
		Args:    cobra.MaximumNArgs(1), RunE: runBoxSSHConfig,
	}, &cobra.Command{
		Use: "ssh-proxy <id> <pin>", Hidden: true, Args: cobra.ExactArgs(2), RunE: runBoxSSHProxy,
	})
}

func boxSSHConfig(ctx context.Context, cmd *cobra.Command, args []string) (string, error) {
	// A persisted proxy command must never inherit a command-line token or
	// silently substitute a different identity for a one-off login.
	for _, flag := range []string{"token", "config", "base-url"} {
		if cmd.Root().PersistentFlags().Changed(flag) {
			return "", boxUsageError("use ankra login or environment credentials for Box SSH so OpenSSH can use the same login")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	var text strings.Builder
	names := make(map[string]bool)
	add := func(b client.Box) error {
		if names[b.Name] {
			return errors.New("duplicate box name in this project")
		}
		names[b.Name] = true
		target, err := boxssh.New(home, baseURL, b.ID)
		if err != nil {
			return err
		}
		entry, err := target.Config(executable, b.Name, apiClient.OrganisationOverride(), apiClient.ProjectOverride())
		if err != nil {
			return err
		}
		text.WriteString(entry)
		return nil
	}
	if len(args) > 0 {
		b, err := resolveBox(ctx, args[0])
		if err != nil {
			return "", err
		}
		if err := add(b); err != nil {
			return "", err
		}
		return text.String(), nil
	}
	var query client.BoxQuery
	seen := map[string]bool{}
	for {
		page, err := apiClient.ListBoxes(ctx, query)
		if err != nil {
			return "", err
		}
		for _, b := range page.Boxes {
			if err := add(b); err != nil {
				return "", err
			}
		}
		query.Cursor = page.NextCursor
		if query.Cursor == "" {
			return text.String(), nil
		}
		if seen[query.Cursor] {
			return "", errors.New("box listing did not advance")
		}
		seen[query.Cursor] = true
	}
}

func runBoxSSHConfig(cmd *cobra.Command, args []string) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
	defer cancel()
	config, err := boxSSHConfig(ctx, cmd, args)
	if err != nil {
		return boxCommandError(err)
	}
	_, err = io.WriteString(cmd.OutOrStdout(), config)
	return err
}

func runBoxSSH(cmd *cobra.Command, args []string) (result error) {
	cmd.SilenceErrors = false
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
	config, err := boxSSHConfig(ctx, cmd, args)
	cancel()
	if err != nil {
		return boxCommandError(err)
	}
	tmp, err := os.MkdirTemp("", "ankra-box-ssh-")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.RemoveAll(tmp); removeErr != nil {
			result = errors.Join(result, removeErr)
		}
	}()
	path := filepath.Join(tmp, "config")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		return err
	}
	child := exec.CommandContext(cmd.Context(), "ssh", "-F", path, "ankra-box-"+args[0])
	child.Stdin, child.Stdout, child.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	err = child.Run()
	var failed *exec.ExitError
	if errors.As(err, &failed) && failed.ExitCode() > 0 {
		cmd.SilenceErrors = true
		return withExitCode(failed.ExitCode(), errExecSilent)
	}
	return err
}

func runBoxSSHProxy(cmd *cobra.Command, args []string) (result error) {
	id, err := uuid.Parse(args[0])
	if err != nil || id.String() != args[0] {
		return boxUsageError("expected a box ID")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	target, err := boxssh.New(home, baseURL, id)
	if err != nil {
		return err
	}
	if !target.Matches(args[1]) {
		return errors.New("the Box SSH configuration belongs to a different platform or box")
	}
	ctx, stop := boxssh.ProxyContext(cmd.Context())
	defer stop()
	public, cleanup, err := target.Start(ctx)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, cleanup()) }()
	connection, err := apiClient.OpenBoxSSH(ctx, id, public)
	if err != nil {
		return boxCommandError(err)
	}
	defer func() { _ = connection.Close() }()
	if err := target.Pin(connection.HostKey); err != nil {
		return err
	}
	return connection.Relay(ctx, cmd.InOrStdin(), cmd.OutOrStdout())
}
