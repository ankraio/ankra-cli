package cmd

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"ankra/internal/client"

	"gopkg.in/yaml.v3"
)

// Keep every observation from the listing. Fill only missing identities.
// Never copy a detail body or an error into the output.
func fillStackManifestIdentities(ctx context.Context, clusterID string, stack *client.ClusterStackListItem, remaining []client.ClusterStackListItem) {
	unique := uniqueStackManifests(stack.Manifests)
	var drafts, deployed []*client.StackManifest
	for i := range stack.Manifests {
		m := &stack.Manifests[i]
		if m.ManifestBase64 != "" {
			fillManifestFromBody(m, m.ManifestBase64)
			continue
		}
		if unique[m.Name] == nil || (m.Kind != "" && m.Namespace != "") {
			continue
		}
		switch {
		case m.Draft && strings.TrimSpace(m.ResourceID) != "":
			drafts = append(drafts, m)
		case !stackPartDraft(m.StackPartReport):
			deployed = append(deployed, m)
		}
	}
	if (len(drafts) == 0 && len(deployed) == 0) || !validStackReadKey(stack.Name) {
		return
	}
	// The command has always selected the first case-insensitive match.
	// Keep that result, but don't query a possibly ambiguous name.
	for i := range remaining {
		if strings.EqualFold(remaining[i].Name, stack.Name) {
			return
		}
	}

	// Only the draft read shares the listing's draft row IDs. The named
	// view has deployed IDs even for position edits and no ID for additions.
	// Unchanged deployed members, in turn, are absent from the draft read.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if len(drafts) > 0 && ctx.Err() == nil {
		fillMatchingManifests(drafts, readDraftManifests(ctx, clusterID, stack))
	}
	if len(deployed) == 0 || !hasDeployedManifestView(stack) || ctx.Err() != nil {
		return
	}
	view, err := apiClient.GetStackManifestView(ctx, clusterID, stack.Name)
	if err != nil || view == nil || view.Name != stack.Name || view.DraftID != stack.DraftID || !hasDeployedManifestView(view) {
		return
	}
	fillMatchingManifests(deployed, view.Manifests)
}

// Older deployed replies can both lack IDs. Draft rows always need their
// own ID, checked above. A matching ID doesn't pin a content revision.
func fillMatchingManifests(missing []*client.StackManifest, manifests []client.StackManifest) {
	details := uniqueStackManifests(manifests)
	for _, listed := range missing {
		detail := details[listed.Name]
		if detail == nil || listed.ResourceID != detail.ResourceID || listed.Draft != detail.Draft ||
			stackPartDraft(listed.StackPartReport) != stackPartDraft(detail.StackPartReport) {
			continue
		}
		fillManifestFromBody(listed, detail.ManifestBase64)
	}
}

func validStackReadKey(key string) bool {
	return strings.TrimSpace(key) != "" && key != "." && key != ".."
}

func readDraftManifests(ctx context.Context, clusterID string, stack *client.ClusterStackListItem) []client.StackManifest {
	lifecycle := "deployed_dirty"
	if stackDraftOnly(stack) {
		lifecycle = "draft_only"
	}
	if !validStackReadKey(stack.DraftID) || (stack.Lifecycle != "" && stack.Lifecycle != lifecycle) {
		return nil
	}
	draft, err := apiClient.GetClusterStackDraft(ctx, clusterID, stack.DraftID)
	if err != nil || draft.Name() != stack.Name || draft.DraftID() != stack.DraftID {
		return nil
	}
	// The draft endpoint normally leaves lifecycle null and is_draft_only
	// false even for a stack that has never been deployed.
	if got := draft.Lifecycle(); got != "" && got != lifecycle {
		return nil
	}
	if draft.IsDraftOnly() && lifecycle != "draft_only" {
		return nil
	}
	var manifests []client.StackManifest
	if json.Unmarshal(draft["manifests"], &manifests) != nil {
		return nil
	}
	return manifests
}

// A dirty stack without its draft ID can't be correlated with another read.
func hasDeployedManifestView(stack *client.ClusterStackListItem) bool {
	if stackDraftOnly(stack) {
		return false
	}
	switch stack.Lifecycle {
	case "deployed_dirty":
		return stack.DraftID != ""
	case "deployed_clean":
		return stack.DraftID == ""
	case "":
		return true // Older listings omit lifecycle.
	default:
		return false
	}
}

// Exact names link members within a kind. A repeated name or resource ID
// makes a member ambiguous on either side of the lookup.
func uniqueStackManifests(manifests []client.StackManifest) map[string]*client.StackManifest {
	names, ids := make(map[string]int), make(map[string]int)
	for i := range manifests {
		m := &manifests[i]
		names[m.Name]++
		if m.ResourceID != "" {
			ids[m.ResourceID]++
		}
	}
	members := make(map[string]*client.StackManifest, len(manifests))
	for i := range manifests {
		m := &manifests[i]
		if strings.TrimSpace(m.Name) != "" && names[m.Name] == 1 && ids[m.ResourceID] <= 1 {
			members[m.Name] = m
		}
	}
	return members
}

var (
	// Kubernetes checks the lowercased custom resource kind as a DNS-1035
	// label. Preserve the declared case, including any internal hyphens.
	stackManifestKind      = regexp.MustCompile(`^[A-Za-z]([-A-Za-z0-9]{0,61}[A-Za-z0-9])?$`)
	stackManifestNamespace = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	stackNamespaceVariable = regexp.MustCompile(`\$\{\{ *ankra\.\w+ *\}\}`)
)

// Match the platform's NamespaceTemplateResolvable check without resolving
// variables. Display the declaration verbatim, allowing only ordinary spaces
// around a reference in the single-line CLI output.
func declaredStackNamespace(value string) bool {
	return stackManifestNamespace.MatchString(stackNamespaceVariable.ReplaceAllString(value, "a"))
}

// A single identity can't describe several YAML documents. Read only
// string fields, without coercing arbitrary YAML into terminal text.
func fillManifestFromBody(m *client.StackManifest, body string) {
	docs, err := parseManifestDocs(body)
	if err != nil || len(docs) != 1 {
		return
	}
	var object struct {
		Kind     yaml.Node `yaml:"kind"`
		Metadata struct {
			Namespace yaml.Node `yaml:"namespace"`
		} `yaml:"metadata"`
	}
	if err := docs[0].node.Decode(&object); err != nil {
		return
	}
	kind, ns := object.Kind, object.Metadata.Namespace
	if kind.Tag != "!!str" || !stackManifestKind.MatchString(kind.Value) {
		return
	}
	if (m.Kind != "" && m.Kind != kind.Value) || (m.Namespace != "" && ns.Value != "" && m.Namespace != ns.Value) {
		return
	}
	m.Kind = kind.Value
	if m.Namespace == "" && ns.Tag == "!!str" && declaredStackNamespace(ns.Value) {
		m.Namespace = ns.Value
	}
}
