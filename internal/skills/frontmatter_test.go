package skills

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// frontmatter returns the YAML between the opening and closing "---" lines.
func frontmatter(t *testing.T, name, content string) string {
	t.Helper()
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		t.Fatalf("%s: no opening --- line", name)
	}
	block, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatalf("%s: no closing --- line", name)
	}
	return block
}

// Rendered command files must keep their description intact when a YAML
// parser reads them. A plain scalar holding ": " (for example "Stand up a new
// Ankra cluster: provider, region, ...") is misread, and the Claude plugin
// directory flags it.
func TestRenderedWorkflowDescriptionsParseAsYAML(t *testing.T) {
	for _, format := range []string{"markdown", "copilot"} {
		for _, workflow := range Workflows() {
			content, err := renderWorkflow(format, workflow)
			if err != nil {
				t.Fatalf("%s/%s: %v", format, workflow.Name, err)
			}
			var meta map[string]any
			if err := yaml.Unmarshal([]byte(frontmatter(t, workflow.Name, content)), &meta); err != nil {
				t.Fatalf("%s/%s: frontmatter is not valid YAML: %v", format, workflow.Name, err)
			}
			if got := meta["description"]; got != workflow.Description {
				t.Errorf("%s/%s: description parsed as %#v, want %q", format, workflow.Name, got, workflow.Description)
			}
		}
	}

	tricky := Workflow{Name: "tricky", Description: `a: b # c "quoted" \ back`, Body: "body"}
	content, err := renderWorkflow("markdown", tricky)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := yaml.Unmarshal([]byte(frontmatter(t, "tricky", content)), &meta); err != nil {
		t.Fatal(err)
	}
	if meta["description"] != tricky.Description {
		t.Errorf("description parsed as %#v, want %q", meta["description"], tricky.Description)
	}
}

// Every bundled skill's frontmatter must parse, with name and description as
// plain strings.
func TestEmbeddedSkillFrontmatterParsesAsYAML(t *testing.T) {
	fsys, err := EmbeddedFS()
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(fsys, "*/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no embedded SKILL.md files found")
	}
	for _, file := range files {
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			t.Fatal(err)
		}
		var meta map[string]any
		if err := yaml.Unmarshal([]byte(frontmatter(t, file, string(data))), &meta); err != nil {
			t.Errorf("%s: frontmatter is not valid YAML: %v", file, err)
			continue
		}
		if name, _ := meta["name"].(string); name != path.Dir(file) {
			t.Errorf("%s: name parsed as %#v, want %q", file, meta["name"], path.Dir(file))
		}
		if description, _ := meta["description"].(string); strings.TrimSpace(description) == "" {
			t.Errorf("%s: description parsed as %#v, want a non-empty string", file, meta["description"])
		}
	}
}

// List reads descriptions as YAML values: a quoted description comes back
// without its quotes, and invalid YAML still lists through the line read.
func TestParseFrontmatterUnquotesAndFallsBack(t *testing.T) {
	cases := []struct{ content, name, description string }{
		{"---\nname: a\ndescription: \"Encrypt: with SOPS \\\"and\\\" AGE\"\n---\nbody", "a", `Encrypt: with SOPS "and" AGE`},
		{"---\nname: b\ndescription: plain text\n---\n", "b", "plain text"},
		{"---\nname: c\ndescription: not: valid: yaml\n---\n", "c", "not: valid: yaml"},
		{"no frontmatter", "", ""},
	}
	for _, c := range cases {
		name, description := parseFrontmatter(c.content)
		if name != c.name || description != c.description {
			t.Errorf("parseFrontmatter(%q) = %q, %q; want %q, %q", c.content, name, description, c.name, c.description)
		}
	}

	fsys, err := EmbeddedFS()
	if err != nil {
		t.Fatal(err)
	}
	list, err := List(fsys)
	if err != nil {
		t.Fatal(err)
	}
	for _, skill := range list {
		if strings.HasPrefix(skill.Description, `"`) || strings.HasSuffix(skill.Description, `"`) {
			t.Errorf("%s: listed description keeps its YAML quotes: %q", skill.Name, skill.Description)
		}
	}
}
