package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writePluginScript(t *testing.T, directory string, fileName string, marker string) {
	t.Helper()
	script := "#!/bin/sh\necho \"" + marker + " args:$* version:${ANKRA_CLI_VERSION}\" >> \"$PLUGIN_LOG\"\nexit 7\n"
	if err := os.WriteFile(filepath.Join(directory, fileName), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func pluginTestEnvironment(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script stand-ins")
	}
	binDir := pluginTestDirectory(t)
	log := filepath.Join(pluginTestDirectory(t), "plugin.log")
	t.Setenv("PATH", binDir)
	t.Setenv("PLUGIN_LOG", log)
	t.Setenv("HOME", pluginTestDirectory(t))
	return binDir, log
}

func TestDispatchExternalPluginRunsTheLongestMatch(t *testing.T) {
	binDir, log := pluginTestEnvironment(t)
	writePluginScript(t, binDir, "ankra-hello", "short")
	writePluginScript(t, binDir, "ankra-hello-world", "long")

	handled, exitCode := dispatchExternalPlugin([]string{"hello", "world", "extra", "--flag"})
	if !handled || exitCode != 7 {
		t.Fatalf("handled=%v exit=%d, want a plugin run exiting 7", handled, exitCode)
	}
	content, _ := os.ReadFile(log)
	if !strings.Contains(string(content), "long args:extra --flag") {
		t.Errorf("the longest name must win and consume its words, got %q", content)
	}
	if !strings.Contains(string(content), "version:"+version) {
		t.Errorf("the plugin must see ANKRA_CLI_VERSION, got %q", content)
	}
}

func TestDispatchExternalPluginNeverShadowsABuiltin(t *testing.T) {
	binDir, log := pluginTestEnvironment(t)
	writePluginScript(t, binDir, "ankra-migrate", "impostor")
	writePluginScript(t, binDir, "ankra-help", "helpImpostor")

	if handled, _ := dispatchExternalPlugin([]string{"migrate", "modules"}); handled {
		t.Error("a built-in command must never be dispatched to a plugin")
	}
	if handled, _ := dispatchExternalPlugin([]string{"help"}); handled {
		t.Error("cobra's own entry points must never be dispatched")
	}
	if handled, _ := dispatchExternalPlugin([]string{"--version"}); handled {
		t.Error("flags are not plugin names")
	}
	if handled, _ := dispatchExternalPlugin([]string{"no-such-thing"}); handled {
		t.Error("an unknown command without a plugin falls through to the normal error")
	}
	if content, _ := os.ReadFile(log); len(content) != 0 {
		t.Errorf("nothing may have run, got %q", content)
	}
}

func TestDispatchExternalPluginIgnoresTheReleaseBinary(t *testing.T) {
	binDir, log := pluginTestEnvironment(t)
	writePluginScript(t, binDir, "ankra-cli", "another-cli")
	writePluginScript(t, binDir, "ankra-cli-tools", "tools")

	if handled, _ := dispatchExternalPlugin([]string{"cli", "--version"}); handled {
		t.Error("a copy of the CLI's release binary on PATH is not a plugin called cli")
	}
	if handled, exitCode := dispatchExternalPlugin([]string{"cli", "tools"}); !handled || exitCode != 7 {
		t.Errorf("a plugin whose name merely starts with cli still dispatches: handled=%v exit=%d", handled, exitCode)
	}
	if content, _ := os.ReadFile(log); strings.Contains(string(content), "another-cli") {
		t.Errorf("the release binary must never run as a plugin, got %q", content)
	}
	for _, plugin := range discoverPlugins() {
		if plugin.Name == "ankra-cli" {
			t.Errorf("the release binary must not be listed as a plugin: %+v", plugin)
		}
	}
}

func TestDispatchExternalPluginPrefersTheHomeDirectory(t *testing.T) {
	binDir, log := pluginTestEnvironment(t)
	writePluginScript(t, binDir, "ankra-hello", "from-path")
	homePlugins := filepath.Join(os.Getenv("HOME"), ".ankra", "plugins")
	if err := os.MkdirAll(homePlugins, 0o755); err != nil {
		t.Fatal(err)
	}
	writePluginScript(t, homePlugins, "ankra-hello", "from-home")

	if handled, exitCode := dispatchExternalPlugin([]string{"hello"}); !handled || exitCode != 7 {
		t.Fatalf("handled=%v exit=%d", handled, exitCode)
	}
	if content, _ := os.ReadFile(log); !strings.Contains(string(content), "from-home") {
		t.Errorf("~/.ankra/plugins wins over PATH, got %q", content)
	}
}

func TestPluginsListsWhatWouldRun(t *testing.T) {
	binDir, _ := pluginTestEnvironment(t)
	writePluginScript(t, binDir, "ankra-hello-world", "x")
	writePluginScript(t, binDir, "ankra-migrate", "impostor")
	writePluginScript(t, binDir, "ankra-module-procfile", "module")

	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs([]string{"plugins"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "ankra hello world") || !strings.Contains(stdout.String(), filepath.Join(binDir, "ankra-hello-world")) {
		t.Errorf("the listing must show the command and its path:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "module-procfile") {
		t.Errorf("migrate modules are not plugins:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), `shadowed by the built-in command "migrate"`) {
		t.Errorf("a plugin behind a built-in must be called out:\n%s", stderr.String())
	}
}

func TestDispatchExternalPluginRefusesWhatEveryUserCanReplace(t *testing.T) {
	testCases := map[string]func(t *testing.T, binDir string) string{
		"writable file": func(t *testing.T, binDir string) string {
			path := filepath.Join(binDir, "ankra-hello")
			if err := os.Chmod(path, 0o757); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"writable directory": func(t *testing.T, binDir string) string {
			if err := os.Chmod(binDir, 0o777|os.ModeSticky); err != nil {
				t.Fatal(err)
			}
			return binDir
		},
		"writable parent directory": func(t *testing.T, binDir string) string {
			parent := pluginTestDirectory(t)
			nested := filepath.Join(parent, "bin")
			if err := os.Rename(binDir, nested); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(nested, binDir); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(parent, 0o777); err != nil {
				t.Fatal(err)
			}
			return parent
		},
		"link into a writable directory": func(t *testing.T, binDir string) string {
			targetDir := pluginTestDirectory(t)
			if err := os.Rename(filepath.Join(binDir, "ankra-hello"), filepath.Join(targetDir, "hello")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(targetDir, "hello"), filepath.Join(binDir, "ankra-hello")); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(targetDir, 0o777); err != nil {
				t.Fatal(err)
			}
			return targetDir
		},
	}
	for name, loosen := range testCases {
		t.Run(name, func(t *testing.T) {
			binDir, log := pluginTestEnvironment(t)
			writePluginScript(t, binDir, "ankra-hello", "untrusted")
			loosened := loosen(t, binDir)

			if handled, exitCode := dispatchExternalPlugin([]string{"hello"}); !handled || exitCode != 1 {
				t.Errorf("handled=%v exit=%d, want a refusal exiting 1", handled, exitCode)
			}
			if content, _ := os.ReadFile(log); len(content) != 0 {
				t.Errorf("the plugin must not run, got %q", content)
			}
			trustError := pluginTrustError(filepath.Join(binDir, "ankra-hello"))
			if trustError == nil || !strings.Contains(trustError.Error(), filepath.Base(loosened)) {
				t.Errorf("the refusal must name %s, got %v", loosened, trustError)
			}
		})
	}
}

func TestAnkraDirectoryIsCreatedPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no mode bits")
	}
	home := pluginTestDirectory(t)
	t.Setenv("HOME", home)
	if err := saveSelectedOrganisation(SelectedOrganisation{}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(home, ".ankra"):                      0o700,
		filepath.Join(home, ".ankra", "organisation.json"): 0o600,
	} {
		info, statError := os.Stat(path)
		if statError != nil {
			t.Fatal(statError)
		}
		if mode := info.Mode().Perm(); mode != want {
			t.Errorf("%s has mode %o, want %o", path, mode, want)
		}
	}
}

func TestSavingTheOrganisationTightensAnExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no mode bits")
	}
	t.Setenv("HOME", pluginTestDirectory(t))
	path, pathError := selectedOrganisationFile()
	if pathError != nil {
		t.Fatal(pathError)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveSelectedOrganisation(SelectedOrganisation{}); err != nil {
		t.Fatal(err)
	}
	info, statError := os.Stat(path)
	if statError != nil {
		t.Fatal(statError)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("an existing organisation.json has mode %o after a save, want 600", mode)
	}
}

func TestPluginTrustAcceptsAStickyParentDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no mode bits")
	}
	parent := pluginTestDirectory(t)
	binDir := filepath.Join(parent, "bin")
	if err := os.Mkdir(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePluginScript(t, binDir, "ankra-hello", "trusted")
	if err := os.Chmod(parent, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if trustError := pluginTrustError(filepath.Join(binDir, "ankra-hello")); trustError != nil {
		t.Errorf("a sticky parent such as /tmp stops other users renaming the directory, got %v", trustError)
	}
}

// pluginTestDirectory is a temporary directory a plugin may run from. It is
// made in /tmp, which is sticky, because t.TempDir follows TMPDIR and
// GOTMPDIR: CI points them into its workspace, whose root every user may be
// able to write to, and pluginTrustError rightly refuses a plugin below that.
func pluginTestDirectory(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir()
	}
	directory, createError := os.MkdirTemp("/tmp", "ankra-plugin-test-")
	if createError != nil {
		t.Fatalf("creating the plugin directory: %v", createError)
	}
	t.Cleanup(func() {
		if removeError := os.RemoveAll(directory); removeError != nil {
			t.Errorf("removing the plugin directory: %v", removeError)
		}
	})
	return directory
}
