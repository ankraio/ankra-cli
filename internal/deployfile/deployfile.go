// Package deployfile reads what a public GitHub repository deploys: its
// .ankra/deploy.yaml and the manifests the file names, all at one commit.
//
// The file is anyone's to write, so it is read strictly: a key the format does
// not have is refused, so a later version of it is never read as this one, and
// a path that leaves the repository is never asked for.
package deployfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Path is where a repository keeps its deploy file.
const Path = ".ankra/deploy.yaml"

// The limits the format has.
const (
	FileByteLimit  = 256 * 1024
	TotalByteLimit = 2 * 1024 * 1024
	manifestLimit  = 60
	inputLimit     = 30
	stackNameLimit = 53
)

var (
	stackNamePattern    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	inputNamePattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	manifestNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
	variableNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	repositoryCharacter = regexp.MustCompile(`^[A-Za-z0-9._@+\-/]+$`)
	uuidPattern         = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	referencePattern    = regexp.MustCompile(`\$\{\{\s*ankra\.([A-Z][A-Z0-9_]*)\s*\}\}`)
)

// File is a deploy file. Exactly one of Spec.Stack and Spec.Profile is set.
type File struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	} `yaml:"metadata"`
	Spec struct {
		URL     string   `yaml:"url"`
		Inputs  []Input  `yaml:"inputs"`
		Stack   *Stack   `yaml:"stack"`
		Profile *Profile `yaml:"profile"`
	} `yaml:"spec"`
}

// Input is a value the file asks for.
type Input struct {
	Name        string  `yaml:"name"`
	Label       string  `yaml:"label"`
	Description string  `yaml:"description"`
	Secret      bool    `yaml:"secret"`
	Required    bool    `yaml:"required"`
	Generate    bool    `yaml:"generate"`
	Default     *string `yaml:"default"`
}

// Stack is a stack the file declares itself.
type Stack struct {
	Description string               `yaml:"description"`
	Variables   map[string]yaml.Node `yaml:"variables"`
	Manifests   []Manifest           `yaml:"manifests"`
}

// Manifest is one manifest of the stack; Text is its content once read.
type Manifest struct {
	Name     string   `yaml:"name"`
	FromFile string   `yaml:"from_file"`
	Parents  []Parent `yaml:"parents"`
	Text     string   `yaml:"-"`
}

// Parent is a manifest that has to be ready first.
type Parent struct {
	Name string `yaml:"name"`
	Kind string `yaml:"kind"`
}

// Profile is a published stack profile version, pinned.
type Profile struct {
	Organisation string `yaml:"organisation"`
	ID           string `yaml:"id"`
	Version      int    `yaml:"version"`
}

// Parse reads a deploy file, or says the first thing wrong with it.
func Parse(content []byte) (*File, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	var file File
	if decodeError := decoder.Decode(&file); decodeError != nil {
		return nil, fmt.Errorf("%s is not a valid deploy file: %w", Path, decodeError)
	}
	if extraError := decoder.Decode(new(yaml.Node)); !errors.Is(extraError, io.EOF) {
		return nil, fmt.Errorf("%s holds more than one YAML document", Path)
	}
	if checkError := file.check(); checkError != nil {
		return nil, fmt.Errorf("%s: %w", Path, checkError)
	}
	return &file, nil
}

// IsStackName says whether a name is one a stack can have.
func IsStackName(name string) bool {
	return len(name) <= stackNameLimit && stackNamePattern.MatchString(name)
}

func (file *File) check() error {
	switch {
	case file.APIVersion != "ankra.io/v1":
		return fmt.Errorf("apiVersion has to be ankra.io/v1, not %q", file.APIVersion)
	case file.Kind != "Deploy":
		return fmt.Errorf("kind has to be Deploy, not %q", file.Kind)
	case !IsStackName(file.Metadata.Name):
		return fmt.Errorf("metadata.name %q has to be lowercase letters, digits and dashes, at most %d", file.Metadata.Name, stackNameLimit)
	case (file.Spec.Stack == nil) == (file.Spec.Profile == nil):
		return errors.New("spec needs exactly one of stack and profile")
	}
	if file.Spec.Profile != nil {
		if len(file.Spec.Inputs) > 0 {
			return errors.New("spec.inputs is not allowed next to spec.profile, which asks for its own parameters")
		}
		return file.Spec.Profile.check()
	}
	if inputsError := checkInputs(file.Spec.Inputs); inputsError != nil {
		return inputsError
	}
	return file.Spec.Stack.check()
}

func (profile *Profile) check() error {
	if profile.Organisation == "" || !uuidPattern.MatchString(profile.ID) || profile.Version < 1 {
		return errors.New("spec.profile needs the publishing organisation, the profile's id and a version")
	}
	return nil
}

func checkInputs(inputs []Input) error {
	if len(inputs) > inputLimit {
		return fmt.Errorf("spec.inputs has %d inputs, more than the %d allowed", len(inputs), inputLimit)
	}
	seen := map[string]bool{}
	for _, input := range inputs {
		switch {
		case !inputNamePattern.MatchString(input.Name) || len(input.Name) > 64:
			return fmt.Errorf("the input name %q has to be capital letters, digits and underscores", input.Name)
		case seen[input.Name]:
			return fmt.Errorf("the input %s is declared twice", input.Name)
		case strings.TrimSpace(input.Label) == "":
			return fmt.Errorf("the input %s has no label", input.Name)
		case input.Generate && !input.Secret:
			return fmt.Errorf("the input %s is generated but not a secret", input.Name)
		case input.Generate && input.Default != nil:
			return fmt.Errorf("the input %s is generated, so it cannot have a default", input.Name)
		}
		seen[input.Name] = true
	}
	return nil
}

func (stack *Stack) check() error {
	if len(stack.Manifests) == 0 || len(stack.Manifests) > manifestLimit {
		return fmt.Errorf("spec.stack.manifests needs 1 to %d manifests", manifestLimit)
	}
	for name, value := range stack.Variables {
		if !variableNamePattern.MatchString(name) {
			return fmt.Errorf("the variable name %q is not valid", name)
		}
		if value.Kind != yaml.ScalarNode || value.ShortTag() == "!!null" {
			return fmt.Errorf("the variable %s has to be text, a number or true or false", name)
		}
	}
	names := map[string]bool{}
	for _, manifest := range stack.Manifests {
		switch {
		case !manifestNamePattern.MatchString(manifest.Name) || len(manifest.Name) > 253:
			return fmt.Errorf("the manifest name %q is not valid", manifest.Name)
		case names[manifest.Name]:
			return fmt.Errorf("the manifest %s is declared twice", manifest.Name)
		case !isRepositoryPath(manifest.FromFile):
			return fmt.Errorf("the manifest %s: from_file has to be a path inside the repository", manifest.Name)
		}
		names[manifest.Name] = true
	}
	for _, manifest := range stack.Manifests {
		for _, parent := range manifest.Parents {
			if parent.Kind != "manifest" || parent.Name == manifest.Name || !names[parent.Name] {
				return fmt.Errorf("the manifest %s names %q as its parent, which is not another manifest of the file", manifest.Name, parent.Name)
			}
		}
	}
	return nil
}

// isRepositoryPath says whether a path names one file under the repository
// root and nothing else.
func isRepositoryPath(path string) bool {
	if len(path) > 512 || !repositoryCharacter.MatchString(path) {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// StackVariables are the stack's variables as text, without those a secret
// input of the same name takes the place of.
func (file *File) StackVariables() map[string]string {
	variables := map[string]string{}
	for name, value := range file.Spec.Stack.Variables {
		variables[name] = value.Value
	}
	for _, input := range file.Spec.Inputs {
		if input.Secret {
			delete(variables, input.Name)
		}
	}
	return variables
}

// WithSecretReferences puts each stored secret's reference where the text
// names the secret input, as ${{ ankra.NAME }}.
func WithSecretReferences(text string, references map[string]string) string {
	return referencePattern.ReplaceAllStringFunc(text, func(whole string) string {
		if reference, isSecret := references[referencePattern.FindStringSubmatch(whole)[1]]; isSecret {
			return reference
		}
		return whole
	})
}
