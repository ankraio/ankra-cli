package cmd

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// importDocumentStacks is the part of a ClusterInfrastructureAsCode
// document the import command reads before sending it: the stacks under
// spec.stacks, by name.
type importDocumentStacks struct {
	Spec struct {
		Stacks []struct {
			Name string `yaml:"name"`
		} `yaml:"stacks"`
	} `yaml:"spec"`
}

// refuseMultipleStackImport refuses a document holding more than one stack.
// A stack profile is exactly one stack, and platforms before the matching
// server-side refusal kept the first stack and dropped the rest without a
// word, so the check runs here too, naming every stack the file carries.
// A document that does not parse is left to the platform, which answers
// with its own validation message.
func refuseMultipleStackImport(content []byte) error {
	var document importDocumentStacks
	if unmarshalError := yaml.Unmarshal(content, &document); unmarshalError != nil {
		return nil
	}
	stacks := document.Spec.Stacks
	if len(stacks) <= 1 {
		return nil
	}
	stackNames := make([]string, 0, len(stacks))
	for _, stack := range stacks {
		name := strings.TrimSpace(stack.Name)
		if name == "" {
			stackNames = append(stackNames, "(unnamed)")
			continue
		}
		stackNames = append(stackNames, fmt.Sprintf("%q", name))
	}
	return withExitCode(exitUsage, fmt.Errorf(
		"the file holds %d stacks (%s), but a stack profile holds exactly one stack: split it into one file per stack and import each as its own profile",
		len(stacks), strings.Join(stackNames, ", ")))
}
