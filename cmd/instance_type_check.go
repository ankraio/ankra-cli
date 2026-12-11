package cmd

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// The platform stores a day-2 instance type as given and does not check it
// against the provider's catalog, so a name the provider does not offer is
// refused by the provider - on a stopped cluster only at its next start,
// after the command reported success. Where the platform serves a catalog
// for an existing cluster on the token surface, the CLI checks the name
// against it before sending anything (ankra-ujbj6s.16).

// skipTypeCheckFlag sends the instance type without that check.
const skipTypeCheckFlag = "skip-type-check"

const skipTypeCheckUsage = "Send the instance type without checking it against the provider's catalog first. " +
	"For when the catalog cannot be read: a name the provider does not offer is then refused by the provider " +
	"itself, on a stopped cluster only at its next start"

// maxInstanceTypeSuggestions caps the near matches a refusal lists.
const maxInstanceTypeSuggestions = 5

// maxListedPlanIDs is the largest ID catalog a refusal lists whole. An ID is
// near no other ID, so five of them would be an arbitrary subset that may
// leave out the one meant: a catalog this short is listed in full, a longer
// one not at all (the refusal names the command that lists it).
const maxListedPlanIDs = 10

// instanceTypeChoice is one entry of a provider's catalog: value is what the
// request sends, label how the catalog names it when that differs (a
// Morpheus service plan is sent by ID and known by name).
type instanceTypeChoice struct {
	value string
	label string
}

// instanceTypeCatalog is the catalog a day-2 resize on one provider is
// checked against.
type instanceTypeCatalog struct {
	// provider is the display name, noun what one entry is called.
	provider string
	noun     string
	// listCommand lists the catalog for the cluster, %s being the cluster.
	listCommand string
	// numericID says the value is an ID, not a name: a value that is not
	// one is refused whether or not the catalog can be read.
	numericID bool
	// uncheckedWhenNotServed sends the value unchecked, with a note, when
	// the platform does not serve the catalog route (the router's bare 404,
	// isRouteAbsent): refusing would block every resize on the provider
	// until it does. A handler's own 404 (no such cluster) is still a
	// failed read, and a value that is not an ID is still refused.
	uncheckedWhenNotServed bool
	read                   func(clusterID string) ([]instanceTypeChoice, error)
}

// instanceTypeCatalogFor returns the catalog for a cluster kind, and false
// for a provider whose day-2 catalog the CLI does not read yet: those send
// the value unchecked, as before.
func instanceTypeCatalogFor(kind string) (instanceTypeCatalog, bool) {
	switch kind {
	case string(cloudClusterKindAws):
		return instanceTypeCatalog{
			provider:    "AWS",
			noun:        "instance type",
			listCommand: "ankra cluster aws instance-types --cluster %s",
			read: func(clusterID string) ([]instanceTypeChoice, error) {
				catalog, readError := apiClient.ListAwsClusterInstanceTypes(clusterID)
				if readError != nil {
					return nil, readError
				}
				choices := make([]instanceTypeChoice, 0, len(catalog.InstanceTypes))
				for _, instanceType := range catalog.InstanceTypes {
					choices = append(choices, instanceTypeChoice{value: instanceType.Name})
				}
				return choices, nil
			},
		}, true
	case string(cloudClusterKindAnkraCloud):
		return instanceTypeCatalog{
			provider:    "Ankra Cloud",
			noun:        "plan",
			listCommand: "ankra cluster ankracloud plans --cluster %s",
			read: func(clusterID string) ([]instanceTypeChoice, error) {
				catalog, readError := apiClient.ListAnkraCloudClusterPlans(clusterID)
				if readError != nil {
					return nil, readError
				}
				choices := make([]instanceTypeChoice, 0, len(catalog.Plans))
				for _, plan := range catalog.Plans {
					choices = append(choices, instanceTypeChoice{value: plan.Name})
				}
				return choices, nil
			},
		}, true
	case string(cloudClusterKindMorpheus):
		return instanceTypeCatalog{
			provider:    "HPE Morpheus",
			noun:        "service plan ID",
			listCommand: "ankra cluster morpheus plans --cluster %s",
			numericID:   true,
			// The per-cluster plan list is not served to API tokens on
			// every platform yet (ankra-ujbj6s.6).
			uncheckedWhenNotServed: true,
			read: func(clusterID string) ([]instanceTypeChoice, error) {
				plans, readError := apiClient.ListMorpheusClusterPlans(clusterID)
				if readError != nil {
					return nil, readError
				}
				choices := make([]instanceTypeChoice, 0, len(plans))
				for _, plan := range plans {
					choices = append(choices, instanceTypeChoice{value: strconv.FormatInt(plan.ID, 10), label: plan.Name})
				}
				return choices, nil
			},
		}, true
	}
	return instanceTypeCatalog{}, false
}

// checkedInstanceTypeKinds are the kinds instanceTypeCatalogFor knows.
var checkedInstanceTypeKinds = []cloudClusterKind{cloudClusterKindAws, cloudClusterKindAnkraCloud, cloudClusterKindMorpheus}

// instanceTypeCatalogForProvider looks a catalog up by the provider's display
// name, which is all a provider command group's constructor is given.
func instanceTypeCatalogForProvider(provider string) (instanceTypeCatalog, bool) {
	return instanceTypeCatalogFor(providerKindForLabel(provider))
}

// providerKindForLabel is the cluster kind whose provider family label
// (providerFamilies, the one table of them) is label. The control-plane
// commands are built from the label they print; resolving it here keys the
// catalog on the kind, as checkInstanceType does, and a label that is no
// provider's panics while the command tree is built, which fails every test,
// instead of leaving set-instance-type quietly unchecked.
func providerKindForLabel(label string) string {
	for kind, family := range providerFamilies {
		if family.label == label {
			return kind
		}
	}
	panic(fmt.Sprintf("%q is no provider family's label (providerFamilies)", label))
}

// registerSkipTypeCheckFlag adds --skip-type-check to the commands that send
// a day-2 instance type.
func registerSkipTypeCheckFlag(commands ...*cobra.Command) {
	for _, command := range commands {
		command.Flags().Bool(skipTypeCheckFlag, false, skipTypeCheckUsage)
	}
}

// checkInstanceType refuses, before anything is sent, an instance type the
// cluster's provider does not offer, naming the near matches. A provider the
// CLI has no day-2 catalog for passes unchecked. --skip-type-check skips the
// catalog read; a Morpheus value that is not an ID is refused even then,
// because the platform reads it as a number and fails on anything else.
func checkInstanceType(command *cobra.Command, kind, clusterID, instanceType string) error {
	catalog, known := instanceTypeCatalogFor(kind)
	if !known {
		return nil
	}
	instanceType = strings.TrimSpace(instanceType)
	if instanceType == "" {
		return withExitCode(exitUsage, errors.New("the instance type is blank; name the one to use"))
	}
	skip, _ := command.Flags().GetBool(skipTypeCheckFlag)
	if catalog.numericID && !isPlanID(instanceType) {
		return catalog.notAnIDError(clusterID, instanceType, skip)
	}
	if skip {
		return nil
	}
	choices, readError := catalog.read(clusterID)
	if readError != nil && catalog.uncheckedWhenNotServed && isRouteAbsent(readError) {
		_, _ = fmt.Fprintf(command.ErrOrStderr(),
			"Note: the platform does not list cluster %s's %s %ss yet, so %q is sent without checking the cluster can use it.\n",
			clusterID, catalog.provider, catalog.noun, instanceType)
		return nil
	}
	if readError != nil {
		return fmt.Errorf("could not read the %s %ss for cluster %s to check %q: %w\n"+
			"Re-run with --%s to send it unchecked", catalog.provider, catalog.noun, clusterID, instanceType,
			readError, skipTypeCheckFlag)
	}
	for _, choice := range choices {
		if choice.value == instanceType {
			return nil
		}
	}
	var message strings.Builder
	fmt.Fprintf(&message, "%q is not one of the %s %ss this cluster can use", instanceType, catalog.provider, catalog.noun)
	if suggestions := nearInstanceTypes(instanceType, choices, catalog.numericID); len(suggestions) > 0 {
		if catalog.numericID {
			fmt.Fprintf(&message, "\nIts %ss: %s", catalog.noun, strings.Join(suggestions, ", "))
		} else {
			fmt.Fprintf(&message, "\nDid you mean: %s?", strings.Join(suggestions, ", "))
		}
	}
	fmt.Fprintf(&message, "\nList them with: "+catalog.listCommand, clusterID)
	fmt.Fprintf(&message, "\nIf the catalog is wrong, --%s sends it unchecked.", skipTypeCheckFlag)
	return withExitCode(exitUsage, errors.New(message.String()))
}

// notAnIDError refuses a Morpheus plan given by name, naming the ID of a
// plan of that name when the catalog can be read.
func (catalog instanceTypeCatalog) notAnIDError(clusterID, instanceType string, skip bool) error {
	message := fmt.Sprintf("%s sizes a node by %s, an integer, not %q", catalog.provider, catalog.noun, instanceType)
	if skip {
		// --skip-type-check is for a catalog that cannot be read: do not
		// read it to look the name up.
		return withExitCode(exitUsage, errors.New(message))
	}
	if choices, readError := catalog.read(clusterID); readError == nil {
		for _, choice := range choices {
			if strings.EqualFold(choice.label, instanceType) {
				return withExitCode(exitUsage, fmt.Errorf("%s: the plan %q is ID %s", message, choice.label, choice.value))
			}
		}
		if suggestions := nearInstanceTypes(instanceType, choices, false); len(suggestions) > 0 {
			message += "\nDid you mean: " + strings.Join(suggestions, ", ") + "?"
		}
	}
	return withExitCode(exitUsage, fmt.Errorf("%s\nList them with: "+catalog.listCommand, message, clusterID))
}

// isPlanID is true for a value made of digits only: ParseUint takes no sign.
func isPlanID(value string) bool {
	_, parseError := strconv.ParseUint(value, 10, 64)
	return parseError == nil
}

// nearInstanceTypes returns up to maxInstanceTypeSuggestions catalog entries
// close to the given value: a different case, one containing the other (a
// family such as "m5" or "c7g.2xl"), or a few edits away. An ID has no near
// spelling, so a catalog of IDs (byID) is listed whole up to maxListedPlanIDs
// entries, in the platform's order.
func nearInstanceTypes(value string, choices []instanceTypeChoice, byID bool) []string {
	type candidate struct {
		text  string
		score int
	}
	wanted := strings.ToLower(value)
	var candidates []candidate
	for _, choice := range choices {
		display := choice.value
		key := strings.ToLower(choice.value)
		if choice.label != "" {
			display = fmt.Sprintf("%s (%s)", choice.value, choice.label)
			if byID || !isPlanID(value) {
				key = strings.ToLower(choice.label)
			}
		}
		if byID {
			candidates = append(candidates, candidate{text: display, score: 0})
			continue
		}
		distance := editDistance(wanted, key)
		switch {
		case key == wanted:
			candidates = append(candidates, candidate{text: display, score: 0})
		case strings.Contains(key, wanted) || strings.Contains(wanted, key):
			candidates = append(candidates, candidate{text: display, score: 1 + distance})
		case distance <= max(2, len(wanted)/3):
			candidates = append(candidates, candidate{text: display, score: 100 + distance})
		}
	}
	if byID {
		// An ID is near no other ID: a short catalog is listed whole, in the
		// platform's order, and a long one not at all (the refusal names the
		// command that lists it).
		if len(candidates) > maxListedPlanIDs {
			return nil
		}
		listed := make([]string, 0, len(candidates))
		for _, entry := range candidates {
			listed = append(listed, entry.text)
		}
		return listed
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		if candidates[left].score != candidates[right].score {
			return candidates[left].score < candidates[right].score
		}
		return candidates[left].text < candidates[right].text
	})
	limit := maxInstanceTypeSuggestions
	suggestions := make([]string, 0, limit)
	for index, entry := range candidates {
		if index == limit {
			break
		}
		suggestions = append(suggestions, entry.text)
	}
	return suggestions
}

// editDistance is the Levenshtein distance between two strings, by byte:
// catalog names are ASCII.
func editDistance(left, right string) int {
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for index := range previous {
		previous[index] = index
	}
	for leftIndex := 1; leftIndex <= len(left); leftIndex++ {
		current[0] = leftIndex
		for rightIndex := 1; rightIndex <= len(right); rightIndex++ {
			substitution := previous[rightIndex-1]
			if left[leftIndex-1] != right[rightIndex-1] {
				substitution++
			}
			current[rightIndex] = min(previous[rightIndex]+1, current[rightIndex-1]+1, substitution)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}
