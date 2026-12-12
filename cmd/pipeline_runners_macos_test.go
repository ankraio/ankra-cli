package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordedCommand struct {
	name      string
	arguments []string
}

func macOSRunnerTestPaths(t *testing.T) macOSRunnerPaths {
	t.Helper()
	root := t.TempDir()
	return macOSRunnerPaths{
		Binary:         filepath.Join(root, "bin", "ankra-macos-runner"),
		ConfigDir:      filepath.Join(root, "config"),
		LaunchDaemon:   filepath.Join(root, "io.ankra.macos-runner.plist"),
		LogDirectory:   filepath.Join(root, "logs"),
		StateDirectory: filepath.Join(root, "config", "state"),
	}
}

func macOSRunnerTestSystem(commands *[]recordedCommand, failing string) macOSRunnerSystem {
	return macOSRunnerSystem{
		Run: func(_ context.Context, name string, arguments ...string) ([]byte, error) {
			*commands = append(*commands, recordedCommand{name: name, arguments: arguments})
			if failing != "" && (name == failing || (len(arguments) > 0 && arguments[0] == failing)) {
				return []byte("refused"), errors.New("exit status 1")
			}
			return []byte("state = running\n"), nil
		},
		IsRoot:          func() bool { return true },
		HasUser:         func(name string) bool { return name == "_ankrarunner" },
		OperatingSystem: "darwin",
	}
}

func macOSRunnerTestOptions(t *testing.T) macOSRunnerInstallOptions {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "ankra-macos-runner-darwin-arm64")
	if writeError := os.WriteFile(binary, []byte("#!/bin/sh\n"), 0o755); writeError != nil {
		t.Fatalf("write binary: %v", writeError)
	}
	return macOSRunnerInstallOptions{
		ClusterID: "abd454f9-ec46-494c-a420-a8851e77904a", ClusterName: "mac-mini", Mode: macOSRunnerModeHybrid,
		AllowedRepositoryIDs: []string{"repository-trusted"}, NodeAddress: "0.250.250.254",
		AdministratorKubeconfig: "/Users/someone/.orbstack/k8s/config.yml", RunnerBinary: binary,
		HostUser: macOSRunnerDefaultHostUser,
	}
}

func TestMacOSRunnerInstallWritesTheServiceAndBootstraps(t *testing.T) {
	paths := macOSRunnerTestPaths(t)
	commands := []recordedCommand{}
	var output bytes.Buffer
	options := macOSRunnerTestOptions(t)
	if installError := runMacOSRunnerInstall(context.Background(), &output, options, paths,
		macOSRunnerTestSystem(&commands, "")); installError != nil {
		t.Fatalf("install: %v", installError)
	}
	configuration, readError := os.ReadFile(paths.ConfigFile())
	if readError != nil {
		t.Fatalf("read config: %v", readError)
	}
	for _, want := range []string{"node_name: mac-mini-macos-runner", "mode: hybrid", "- repository-trusted",
		"node_address: 0.250.250.254", "executes repository code on that Mac"} {
		if !strings.Contains(string(configuration), want) {
			t.Fatalf("config lacks %q:\n%s", want, configuration)
		}
	}
	launchDaemon, _ := os.ReadFile(paths.LaunchDaemon)
	if !strings.Contains(string(launchDaemon), "<string>"+paths.Binary+"</string>") {
		t.Fatalf("plist = %s", launchDaemon)
	}
	if len(commands) != 3 || commands[0].name != paths.Binary || commands[0].arguments[0] != "bootstrap" ||
		commands[2].arguments[0] != "bootstrap" || commands[2].name != "launchctl" {
		t.Fatalf("commands = %+v", commands)
	}
	if !strings.Contains(output.String(), "ankra org ci-settings pool add mac-mini") {
		t.Fatalf("output = %s", output.String())
	}
}

func TestMacOSRunnerInstallDryRunChangesNothing(t *testing.T) {
	paths := macOSRunnerTestPaths(t)
	commands := []recordedCommand{}
	system := macOSRunnerTestSystem(&commands, "")
	system.IsRoot = func() bool { return false }
	options := macOSRunnerTestOptions(t)
	options.IsDryRun = true
	options.NodeName = "studio"
	var output bytes.Buffer
	if installError := runMacOSRunnerInstall(context.Background(), &output, options, paths, system); installError != nil {
		t.Fatalf("dry run: %v", installError)
	}
	if len(commands) != 0 {
		t.Fatalf("a dry run ran %+v", commands)
	}
	if _, statError := os.Stat(paths.ConfigFile()); statError == nil {
		t.Fatal("a dry run wrote the configuration")
	}
	if !strings.Contains(output.String(), "1. would install") || !strings.Contains(output.String(), "node_name: studio") {
		t.Fatalf("output = %s", output.String())
	}
}

func TestMacOSRunnerInstallRefusesUnsafeOrIncompleteRequests(t *testing.T) {
	commands := []recordedCommand{}
	for name, change := range map[string]func(*macOSRunnerInstallOptions, *macOSRunnerSystem){
		"not macOS":    func(_ *macOSRunnerInstallOptions, system *macOSRunnerSystem) { system.OperatingSystem = "linux" },
		"unknown mode": func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.Mode = "bare" },
		"host without allow": func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) {
			options.Mode = macOSRunnerModeHost
			options.AllowedRepositoryIDs = nil
		},
		"root host user":      func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.HostUser = "root" },
		"missing host user":   func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.HostUser = "_nobody_here" },
		"no node address":     func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.NodeAddress = "" },
		"no binary":           func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.RunnerBinary = "" },
		"no admin kubeconfig": func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.AdministratorKubeconfig = "" },
		"negative max jobs":   func(options *macOSRunnerInstallOptions, _ *macOSRunnerSystem) { options.MaxJobs = -1 },
		"not root": func(_ *macOSRunnerInstallOptions, system *macOSRunnerSystem) {
			system.IsRoot = func() bool { return false }
		},
	} {
		options := macOSRunnerTestOptions(t)
		system := macOSRunnerTestSystem(&commands, "")
		change(&options, &system)
		if installError := runMacOSRunnerInstall(context.Background(), &bytes.Buffer{}, options,
			macOSRunnerTestPaths(t), system); installError == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
	vmOptions := macOSRunnerTestOptions(t)
	vmOptions.Mode = macOSRunnerModeVM
	vmOptions.HostUser = ""
	vmOptions.AllowedRepositoryIDs = nil
	vmOptions.VMImage = "ghcr.io/cirruslabs/macos-sequoia-base:latest"
	vmOptions.MaxJobs = 1
	vmOptions.ClusterName = vmOptions.ClusterID
	paths := macOSRunnerTestPaths(t)
	if installError := runMacOSRunnerInstall(context.Background(), &bytes.Buffer{}, vmOptions, paths,
		macOSRunnerTestSystem(&commands, "")); installError != nil {
		t.Fatalf("vm mode without a host user: %v", installError)
	}
	configuration, _ := os.ReadFile(paths.ConfigFile())
	if !strings.Contains(string(configuration), "node_name: ankra-macos-runner") ||
		!strings.Contains(string(configuration), "vm_image: ghcr.io/cirruslabs/macos-sequoia-base:latest") {
		t.Fatalf("config = %s", configuration)
	}
}

func TestMacOSRunnerInstallReportsAFailedStep(t *testing.T) {
	commands := []recordedCommand{}
	options := macOSRunnerTestOptions(t)
	installError := runMacOSRunnerInstall(context.Background(), &bytes.Buffer{}, options, macOSRunnerTestPaths(t),
		macOSRunnerTestSystem(&commands, "bootstrap"))
	if installError == nil || !strings.Contains(installError.Error(), "refused") {
		t.Fatalf("install = %v", installError)
	}
	options.RunnerBinary = filepath.Join(t.TempDir(), "absent")
	if installError = runMacOSRunnerInstall(context.Background(), &bytes.Buffer{}, options, macOSRunnerTestPaths(t),
		macOSRunnerTestSystem(&commands, "")); installError == nil {
		t.Fatal("a missing binary was installed")
	}
}

func TestMacOSRunnerUninstallAndStatus(t *testing.T) {
	paths := macOSRunnerTestPaths(t)
	commands := []recordedCommand{}
	system := macOSRunnerTestSystem(&commands, "")
	var output bytes.Buffer
	if statusError := runMacOSRunnerStatus(context.Background(), &output, paths, system); statusError != nil ||
		!strings.Contains(output.String(), "Not installed") {
		t.Fatalf("status before install = %q, %v", output.String(), statusError)
	}
	if installError := runMacOSRunnerInstall(context.Background(), &bytes.Buffer{}, macOSRunnerTestOptions(t), paths, system); installError != nil {
		t.Fatalf("install: %v", installError)
	}
	output.Reset()
	if statusError := runMacOSRunnerStatus(context.Background(), &output, paths, system); statusError != nil ||
		!strings.Contains(output.String(), "Service: running") {
		t.Fatalf("status = %q, %v", output.String(), statusError)
	}
	output.Reset()
	if uninstallError := runMacOSRunnerUninstall(context.Background(), &output, paths,
		macOSRunnerTestSystem(&commands, "bootout")); uninstallError != nil {
		t.Fatalf("uninstall: %v", uninstallError)
	}
	if _, statError := os.Stat(paths.LaunchDaemon); statError == nil {
		t.Fatal("the launch daemon survived uninstall")
	}
	if _, statError := os.Stat(paths.ConfigFile()); statError != nil {
		t.Fatal("uninstall removed the configuration")
	}
	system.IsRoot = func() bool { return false }
	if uninstallError := runMacOSRunnerUninstall(context.Background(), &output, paths, system); uninstallError == nil {
		t.Fatal("uninstall without root was accepted")
	}
}

func TestPipelineRunnersMacOSCommandTree(t *testing.T) {
	command := newPipelineRunnersCommand()
	macOS, _, findError := command.Find([]string{"macos", "install"})
	if findError != nil || macOS.Name() != "install" || macOS.Flags().Lookup("allow-repository") == nil {
		t.Fatalf("install command = %v, %v", macOS, findError)
	}
	install := newPipelineRunnersMacOSInstallCommand()
	install.SetArgs([]string{})
	install.SetOut(&bytes.Buffer{})
	install.SetErr(&bytes.Buffer{})
	if executeError := install.Execute(); executeError == nil || !strings.Contains(executeError.Error(), "--cluster") {
		t.Fatalf("install without --cluster = %v", executeError)
	}
}
