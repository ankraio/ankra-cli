package cmd

// macOS runners for Ankra Pipelines: this Mac becomes a node of one of the
// organisation's clusters that runs steps declared with `runs_on: macos`. The
// runner itself is ankra-macos-runner (the agent repository,
// go/cmd/ankra-macos-runner); these commands install it as a launchd service.
// A CI job on a Mac executes repository code on that Mac.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

const (
	macOSRunnerLabel           = "io.ankra.macos-runner"
	macOSRunnerModeVM          = "vm"
	macOSRunnerModeHost        = "host"
	macOSRunnerModeHybrid      = "hybrid"
	macOSRunnerDefaultHostUser = "_ankrarunner"
)

// macOSRunnerPaths are where the runner lives on the Mac; tests point them
// into a temporary directory.
type macOSRunnerPaths struct {
	Binary         string
	ConfigDir      string
	LaunchDaemon   string
	LogDirectory   string
	StateDirectory string
}

func (paths macOSRunnerPaths) ConfigFile() string {
	return filepath.Join(paths.ConfigDir, "config.yaml")
}

func (paths macOSRunnerPaths) Kubeconfig() string {
	return filepath.Join(paths.StateDirectory, "kubeconfig")
}

var defaultMacOSRunnerPaths = macOSRunnerPaths{
	Binary:         "/usr/local/bin/ankra-macos-runner",
	ConfigDir:      "/Library/Application Support/Ankra/macos-runner",
	LaunchDaemon:   "/Library/LaunchDaemons/" + macOSRunnerLabel + ".plist",
	LogDirectory:   "/Library/Logs/Ankra",
	StateDirectory: "/Library/Application Support/Ankra/macos-runner/state",
}

// macOSRunnerSystem is what the install touches outside its files: the
// commands it runs, whether it runs as root, and the macOS accounts.
type macOSRunnerSystem struct {
	Run             func(ctx context.Context, name string, arguments ...string) ([]byte, error)
	IsRoot          func() bool
	HasUser         func(name string) bool
	OperatingSystem string
}

var defaultMacOSRunnerSystem = macOSRunnerSystem{
	Run: func(ctx context.Context, name string, arguments ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, arguments...).CombinedOutput()
	},
	IsRoot: func() bool { return os.Geteuid() == 0 },
	HasUser: func(name string) bool {
		_, lookupError := user.Lookup(name)
		return lookupError == nil
	},
	OperatingSystem: runtime.GOOS,
}

type macOSRunnerInstallOptions struct {
	ClusterID               string
	ClusterName             string
	Mode                    string
	AllowedRepositoryIDs    []string
	NodeName                string
	NodeAddress             string
	AdministratorKubeconfig string
	RunnerBinary            string
	HostUser                string
	VMImage                 string
	MaxJobs                 int
	IsDryRun                bool
}

func newPipelineRunnersCommand() *cobra.Command {
	runnersCommand := &cobra.Command{
		Use:   "runners",
		Short: "Manage self-hosted pipeline runners",
	}
	runnersCommand.AddCommand(newPipelineRunnersMacOSCommand())
	return runnersCommand
}

func newPipelineRunnersMacOSCommand() *cobra.Command {
	macOSCommand := &cobra.Command{
		Use:   "macos",
		Short: "Install this Mac as a macOS runner for steps with runs_on: macos",
		Long: `Make this Mac a node of one of your clusters that runs pipeline steps
declared with 'runs_on: macos'.

A CI job on a Mac executes repository code on that Mac. In vm mode (the
default) every job runs in its own Tart virtual machine that is deleted
afterwards. In host mode jobs run on the Mac itself as an unprivileged
account, and only repositories you allow-list run there, never a fork. Hybrid
runs allow-listed repositories on the host and everything else in a virtual
machine.

macOS steps run only when the organisation's pipelines_macos_runners flag is
on and the cluster is in the organisation's CI pool
('ankra org ci-settings pool add <cluster>').`,
	}
	macOSCommand.AddCommand(
		newPipelineRunnersMacOSInstallCommand(),
		newPipelineRunnersMacOSUninstallCommand(),
		newPipelineRunnersMacOSStatusCommand(),
	)
	return macOSCommand
}

func newPipelineRunnersMacOSInstallCommand() *cobra.Command {
	options := macOSRunnerInstallOptions{}
	clusterFlag := ""
	installCommand := &cobra.Command{
		Use:   "install --cluster <cluster>",
		Short: "Install the macOS runner on this Mac as a launchd service",
		Long: `Install ankra-macos-runner on this Mac as the launchd service
io.ankra.macos-runner, joined to the cluster --cluster names.

It copies --binary to /usr/local/bin/ankra-macos-runner, writes
/Library/Application Support/Ankra/macos-runner/config.yaml, creates the
runner's least-privilege identity in the cluster with --admin-kubeconfig, and
loads /Library/LaunchDaemons/io.ankra.macos-runner.plist. Run it with sudo.
--dry-run prints every step and changes nothing.

Host and hybrid mode run jobs as --host-user (default _ankrarunner), an
account the install does not create. Create it first:

  sudo sysadminctl -addUser _ankrarunner -fullName "Ankra runner" -password - -home /var/empty
  sudo dscl . -create /Users/_ankrarunner IsHidden 1

Virtual machine mode needs Tart: brew install cirruslabs/cli/tart.`,
		Example: `  # The mac-mini (OrbStack): Ankra's own repositories on the host, everything else in a VM
  sudo ankra pipeline runners macos install --cluster mac-mini --mode hybrid \
      --allow-repository <repository-id> --node-address 0.250.250.254 \
      --admin-kubeconfig ~/.orbstack/k8s/config.yml --binary ./ankra-macos-runner-darwin-arm64`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			if strings.TrimSpace(clusterFlag) == "" {
				return errors.New("--cluster is required")
			}
			clusterID, resolveError := resolveClusterID(clusterFlag)
			if resolveError != nil {
				return resolveError
			}
			options.ClusterID = clusterID
			options.ClusterName = clusterFlag
			return runMacOSRunnerInstall(command.Context(), command.OutOrStdout(), options,
				defaultMacOSRunnerPaths, defaultMacOSRunnerSystem)
		},
	}
	flags := installCommand.Flags()
	flags.StringVar(&clusterFlag, "cluster", "", "the cluster (name or id) the Mac joins as a node")
	flags.StringVar(&options.Mode, "mode", macOSRunnerModeVM, "vm, host or hybrid")
	flags.StringArrayVar(&options.AllowedRepositoryIDs, "allow-repository", nil,
		"a pipeline repository id whose jobs may run on the host (repeatable)")
	flags.StringVar(&options.NodeName, "node-name", "", "the node name (default <cluster>-macos-runner)")
	flags.StringVar(&options.NodeAddress, "node-address", "",
		"the address the cluster's API server reaches this Mac at (OrbStack: 0.250.250.254)")
	flags.StringVar(&options.AdministratorKubeconfig, "admin-kubeconfig", "",
		"a kubeconfig for the cluster allowed to create RBAC objects, used once to create the runner's identity")
	flags.StringVar(&options.RunnerBinary, "binary", "", "the ankra-macos-runner binary to install")
	flags.StringVar(&options.HostUser, "host-user", macOSRunnerDefaultHostUser, "the unprivileged account host-mode jobs run as")
	flags.StringVar(&options.VMImage, "vm-image", "", "the Tart image each job's virtual machine is cloned from")
	flags.IntVar(&options.MaxJobs, "max-jobs", 0, "jobs at once (default 1 in host mode, 2 otherwise)")
	flags.BoolVar(&options.IsDryRun, "dry-run", false, "print every step and change nothing")
	return installCommand
}

func validateMacOSRunnerInstall(options macOSRunnerInstallOptions, system macOSRunnerSystem) error {
	if system.OperatingSystem != "darwin" {
		return fmt.Errorf("a macOS runner installs only on macOS, not %s", system.OperatingSystem)
	}
	switch options.Mode {
	case macOSRunnerModeVM, macOSRunnerModeHost, macOSRunnerModeHybrid:
	default:
		return fmt.Errorf("--mode %q is not one of vm, host, hybrid", options.Mode)
	}
	if options.Mode == macOSRunnerModeHost && len(options.AllowedRepositoryIDs) == 0 {
		return errors.New("host mode needs --allow-repository: only allow-listed repositories run on the host, never a fork")
	}
	if options.Mode != macOSRunnerModeVM {
		if options.HostUser == "" || options.HostUser == "root" {
			return errors.New("--host-user must name an unprivileged account, never root")
		}
		if !system.HasUser(options.HostUser) {
			return fmt.Errorf("the account %s does not exist; create it first (see 'ankra pipeline runners macos install --help')",
				options.HostUser)
		}
	}
	if strings.TrimSpace(options.NodeAddress) == "" {
		return errors.New("--node-address is required: the address the cluster's API server reaches this Mac at")
	}
	if options.RunnerBinary == "" {
		return errors.New("--binary is required: the ankra-macos-runner binary to install")
	}
	if options.AdministratorKubeconfig == "" {
		return errors.New("--admin-kubeconfig is required to create the runner's identity in the cluster")
	}
	if options.MaxJobs < 0 {
		return errors.New("--max-jobs must be at least 1")
	}
	if !options.IsDryRun && !system.IsRoot() {
		return errors.New("installing a launchd service needs root: run it with sudo, or pass --dry-run")
	}
	return nil
}

func macOSRunnerNodeName(options macOSRunnerInstallOptions) string {
	if options.NodeName != "" {
		return options.NodeName
	}
	name := strings.ToLower(options.ClusterName)
	if name == "" || name == options.ClusterID {
		name = "ankra"
	}
	return name + "-macos-runner"
}

func macOSRunnerConfig(options macOSRunnerInstallOptions, paths macOSRunnerPaths) ([]byte, error) {
	configuration := map[string]any{
		"node_name":       macOSRunnerNodeName(options),
		"kubeconfig":      paths.Kubeconfig(),
		"mode":            options.Mode,
		"node_address":    options.NodeAddress,
		"host_user":       options.HostUser,
		"state_directory": paths.StateDirectory,
	}
	if len(options.AllowedRepositoryIDs) > 0 {
		configuration["allowed_repository_ids"] = options.AllowedRepositoryIDs
	}
	if options.VMImage != "" {
		configuration["vm_image"] = options.VMImage
	}
	if options.MaxJobs > 0 {
		configuration["max_jobs"] = options.MaxJobs
	}
	content, marshalError := yaml.Marshal(configuration)
	if marshalError != nil {
		return nil, fmt.Errorf("encoding the runner configuration: %w", marshalError)
	}
	return append([]byte("# Written by 'ankra pipeline runners macos install'.\n"+
		"# A CI job on a Mac executes repository code on that Mac.\n"), content...), nil
}

func macOSRunnerLaunchDaemon(paths macOSRunnerPaths) []byte {
	logPath := filepath.Join(paths.LogDirectory, "macos-runner.log")
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + macOSRunnerLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + paths.Binary + `</string>
		<string>run</string>
		<string>--config</string>
		<string>` + paths.ConfigFile() + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>StandardOutPath</key>
	<string>` + logPath + `</string>
	<key>StandardErrorPath</key>
	<string>` + logPath + `</string>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
	</dict>
</dict>
</plist>
`)
}

func runMacOSRunnerInstall(ctx context.Context, output io.Writer, options macOSRunnerInstallOptions,
	paths macOSRunnerPaths, system macOSRunnerSystem) error {
	if validationError := validateMacOSRunnerInstall(options, system); validationError != nil {
		return validationError
	}
	configuration, configurationError := macOSRunnerConfig(options, paths)
	if configurationError != nil {
		return configurationError
	}
	launchDaemon := macOSRunnerLaunchDaemon(paths)
	steps := []struct {
		description string
		apply       func() error
	}{
		{"install " + options.RunnerBinary + " as " + paths.Binary, func() error {
			content, readError := os.ReadFile(options.RunnerBinary)
			if readError != nil {
				return fmt.Errorf("reading %s: %w", options.RunnerBinary, readError)
			}
			if mkdirError := os.MkdirAll(filepath.Dir(paths.Binary), 0o755); mkdirError != nil {
				return mkdirError
			}
			return os.WriteFile(paths.Binary, content, 0o755)
		}},
		{"write " + paths.ConfigFile(), func() error {
			for _, directory := range []string{paths.ConfigDir, paths.StateDirectory, paths.LogDirectory} {
				if mkdirError := os.MkdirAll(directory, 0o700); mkdirError != nil {
					return mkdirError
				}
			}
			return os.WriteFile(paths.ConfigFile(), configuration, 0o600)
		}},
		{"create the runner's identity in the cluster and write " + paths.Kubeconfig(), func() error {
			bootstrapOutput, bootstrapError := system.Run(ctx, paths.Binary, "bootstrap", "--config", paths.ConfigFile(),
				"--admin-kubeconfig", options.AdministratorKubeconfig)
			if bootstrapError != nil {
				return fmt.Errorf("bootstrapping the runner: %w: %s", bootstrapError, strings.TrimSpace(string(bootstrapOutput)))
			}
			return nil
		}},
		{"write " + paths.LaunchDaemon + " and load it", func() error {
			if writeError := os.WriteFile(paths.LaunchDaemon, launchDaemon, 0o644); writeError != nil {
				return writeError
			}
			_, _ = system.Run(ctx, "launchctl", "bootout", "system/"+macOSRunnerLabel)
			loadOutput, loadError := system.Run(ctx, "launchctl", "bootstrap", "system", paths.LaunchDaemon)
			if loadError != nil {
				return fmt.Errorf("loading %s: %w: %s", paths.LaunchDaemon, loadError, strings.TrimSpace(string(loadOutput)))
			}
			return nil
		}},
	}
	for index, step := range steps {
		if options.IsDryRun {
			_, _ = fmt.Fprintf(output, "%d. would %s\n", index+1, step.description)
			continue
		}
		if applyError := step.apply(); applyError != nil {
			return fmt.Errorf("step %d (%s): %w", index+1, step.description, applyError)
		}
		_, _ = fmt.Fprintf(output, "%d. %s: done\n", index+1, step.description)
	}
	if options.IsDryRun {
		_, _ = fmt.Fprintf(output, "\n%s:\n%s", paths.ConfigFile(), configuration)
	}
	_, _ = fmt.Fprintf(output, `
Node %s joins cluster %s in %s mode. A CI job on a Mac executes repository code on that Mac.
Next:
  ankra org ci-settings pool add %s     # put the cluster in the organisation's CI pool
  ankra cluster get nodes               # the node shows Ready within a minute
macOS steps run once the organisation's pipelines_macos_runners flag is on.
`, macOSRunnerNodeName(options), options.ClusterName, options.Mode, options.ClusterName)
	return nil
}

func newPipelineRunnersMacOSUninstallCommand() *cobra.Command {
	return &cobra.Command{
		Use:         "uninstall",
		Short:       "Stop the macOS runner and remove its launchd service",
		Annotations: map[string]string{annotationRequiresAuth: "false"},
		Long: `Stop io.ankra.macos-runner and remove its launchd service and binary. The
configuration and state under /Library/Application Support/Ankra/macos-runner
stay; the node stays registered in the cluster until you delete it.`,
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runMacOSRunnerUninstall(command.Context(), command.OutOrStdout(), defaultMacOSRunnerPaths,
				defaultMacOSRunnerSystem)
		},
	}
}

func runMacOSRunnerUninstall(ctx context.Context, output io.Writer, paths macOSRunnerPaths, system macOSRunnerSystem) error {
	if !system.IsRoot() {
		return errors.New("removing a launchd service needs root: run it with sudo")
	}
	if bootoutOutput, bootoutError := system.Run(ctx, "launchctl", "bootout", "system/"+macOSRunnerLabel); bootoutError != nil {
		_, _ = fmt.Fprintf(output, "launchctl bootout: %s\n", strings.TrimSpace(string(bootoutOutput)))
	}
	for _, path := range []string{paths.LaunchDaemon, paths.Binary} {
		if removeError := os.Remove(path); removeError != nil && !errors.Is(removeError, os.ErrNotExist) {
			return fmt.Errorf("removing %s: %w", path, removeError)
		}
	}
	_, _ = fmt.Fprintf(output, "Removed %s and %s. Configuration and state stay in %s.\n",
		paths.LaunchDaemon, paths.Binary, paths.ConfigDir)
	return nil
}

func newPipelineRunnersMacOSStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:         "status",
		Short:       "Show whether the macOS runner service is installed and running",
		Annotations: map[string]string{annotationRequiresAuth: "false"},
		Args:        cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runMacOSRunnerStatus(command.Context(), command.OutOrStdout(), defaultMacOSRunnerPaths,
				defaultMacOSRunnerSystem)
		},
	}
}

func runMacOSRunnerStatus(ctx context.Context, output io.Writer, paths macOSRunnerPaths, system macOSRunnerSystem) error {
	if _, statError := os.Stat(paths.LaunchDaemon); statError != nil {
		_, _ = fmt.Fprintf(output, "Not installed: %s is absent.\n", paths.LaunchDaemon)
		return nil
	}
	state := "not running"
	if printOutput, printError := system.Run(ctx, "launchctl", "print", "system/"+macOSRunnerLabel); printError == nil {
		for _, line := range strings.Split(string(printOutput), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "state = ") {
				state = strings.TrimPrefix(trimmed, "state = ")
			}
		}
	}
	_, _ = fmt.Fprintf(output, "Installed: %s\nService: %s\nConfiguration: %s\nLog: %s\n", paths.LaunchDaemon, state,
		paths.ConfigFile(), filepath.Join(paths.LogDirectory, "macos-runner.log"))
	return nil
}
