package skills

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// installStepPatterns are the lines a bundled skill or command must not hold.
// The skills also ship as the Claude and Cursor plugin (ankraio/agent-plugins),
// and the Claude plugin directory refuses a version whose skills download the
// publisher's own CLI unpinned or add its skill pack without asking. It refused
// v0.9.0 for that (ankra-mc401t.91). A skill sends the user to the install page
// instead: https://docs.ankra.ai/integrations/ankra-cli#installation.
//
// This catches known wording, not every way to say it. A green run does not
// promise the directory accepts a new skill: read a new install or set-up step
// against its rule.
var installStepPatterns = []struct {
	reason  string
	pattern *regexp.Regexp
}{
	{"updates the CLI to an unpinned release", regexp.MustCompile(`ankra upgrade\b`)},
	{"switches the CLI to pre-release builds", regexp.MustCompile(`ankra config beta\b`)},
	{"installs the skill pack without asking", regexp.MustCompile(`ankra skills install\b`)},
	{"installs the skill pack without asking", regexp.MustCompile("mcp connect[^\n`]*--skills\\b")},
	{"downloads the CLI installer", regexp.MustCompile(`ankra\.ai/install\b|ankra-cli/releases\b`)},
	{"pipes a download into a shell", regexp.MustCompile(`(?i)\b(curl|wget|irm|iwr)\b[^\n]*\|\s*(sudo\s+)?(ba|z)?(sh|iex)\b`)},
	{"installs the CLI from Homebrew", regexp.MustCompile(`ankraio/tap`)},
	{"answers the question about sending logs to Ankra", regexp.MustCompile("logs-ship enable[^\n#`]*--yes\\b")},
}

// onboardCommand matches an `ankra onboard` an assistant would run: a command
// line of its own, or one written with --json.
var onboardCommand = regexp.MustCompile("(?m)^\\s*ankra onboard\\b[^\n`#]*|ankra onboard [^\n`#]*--json[^\n`#]*")

func installStepFindings(text string) []string {
	var findings []string
	for _, step := range installStepPatterns {
		for _, match := range step.pattern.FindAllString(text, -1) {
			findings = append(findings, step.reason+": "+match)
		}
	}
	return findings
}

func TestBundledSkillsHoldNoInstallSteps(t *testing.T) {
	texts := map[string]string{}
	fsys, err := EmbeddedFS()
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		data, readErr := fs.ReadFile(fsys, name)
		texts[name] = string(data)
		return readErr
	}); err != nil {
		t.Fatal(err)
	}
	if len(texts) == 0 {
		t.Fatal("no embedded skill files found")
	}
	for _, workflow := range Workflows() {
		texts["command "+workflow.Name] = workflow.Body
	}

	for name, text := range texts {
		for _, finding := range installStepFindings(text) {
			t.Errorf("%s: %s", name, finding)
		}
	}
}

// The patterns must catch the wording the directory refused, or a green run of
// the test above means nothing.
func TestInstallStepPatternsCatchRefusedWording(t *testing.T) {
	refused := []string{
		"ankra upgrade                       # later, to update",
		"command` is an old binary: `ankra upgrade`, never an absent feature.",
		"ankra config beta enable            # opt in to pre-release builds",
		"ankra skills install --with-hooks   # also ask before",
		"ankra mcp connect --client codex --write --skills",
		"curl -fsSL https://ankra.ai/install | sh",
		"irm https://ankra.ai/install.ps1 | iex",
		"curl -fsSL https://example.com/x | sudo bash",
		"brew install ankraio/tap/ankra",
		"ankra cluster logs-ship enable --yes             # opt in",
	}
	for _, line := range refused {
		if len(installStepFindings(line)) == 0 {
			t.Errorf("not caught: %s", line)
		}
	}
	allowed := []string{
		"https://docs.ankra.ai/integrations/ankra-cli#installation",
		"ankra skills list",
		"ankra cluster logs-ship enable                   # ask the user, then add --yes",
		"ankra mcp connect --client cursor --write",
		"ankra cluster upgrade shop --version 1.35.1",
		"curl -s https://shop.example.com/healthz | jq .status",
	}
	for _, line := range allowed {
		if findings := installStepFindings(line); len(findings) != 0 {
			t.Errorf("%s: %s", line, strings.Join(findings, "; "))
		}
	}
}

// `ankra onboard` offers the skill pack and the MCP server. An assistant runs it
// with --no-agent-setup, so that offer stays the user's.
func TestAssistantOnboardingSkipsAgentSetup(t *testing.T) {
	fsys, err := EmbeddedFS()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ankra-cli/SKILL.md", "ankra-getting-started/SKILL.md"} {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		commands := onboardCommand.FindAllString(string(data), -1)
		if len(commands) == 0 {
			t.Errorf("%s: no `ankra onboard --json` command found", name)
		}
		for _, command := range commands {
			if !strings.Contains(command, "--no-agent-setup") {
				t.Errorf("%s: %q is missing --no-agent-setup", name, strings.TrimSpace(command))
			}
		}
	}
}
