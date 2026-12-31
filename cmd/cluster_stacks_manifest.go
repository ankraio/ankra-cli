package cmd

import (
	"context"
	"regexp"
	"strings"
	"time"

	"ankra/internal/client"

	"gopkg.in/yaml.v3"
)

// fillStackManifestIdentities keeps the listing as the source for every
// observation. When it elides bodies, a single optional GET can supply the
// missing identities. Never copy a body or an error into the output.
func fillStackManifestIdentities(ctx context.Context, clusterID string, stack *client.ClusterStackListItem, remaining []client.ClusterStackListItem) {
	missing := uniqueStackManifests(stack.Manifests)
	for i := range stack.Manifests {
		m := &stack.Manifests[i]
		if m.ManifestBase64 != "" {
			fillManifestFromBody(m, m.ManifestBase64)
			delete(missing, m.Name)
		} else if (m.Kind != "" && m.Namespace != "") || (stackPartDraft(m.StackPartReport) && stack.DraftID == "") {
			delete(missing, m.Name)
		}
	}
	if len(missing) == 0 || !stackHasManifestView(stack) {
		return
	}
	// The command has always selected the first case-insensitive match.
	// Keep that result, but don't query a possibly ambiguous name.
	for i := range remaining {
		if strings.EqualFold(remaining[i].Name, stack.Name) {
			return
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	view, err := apiClient.GetStackManifestView(ctx, clusterID, stack.Name)
	if err != nil || view == nil || view.Name != stack.Name || view.DraftID != stack.DraftID || !stackHasManifestView(view) {
		return
	}
	details := uniqueStackManifests(view.Manifests)
	for name, listed := range missing {
		detail := details[name]
		if detail == nil || listed.Draft != detail.Draft ||
			stackPartDraft(listed.StackPartReport) != stackPartDraft(detail.StackPartReport) {
			continue
		}
		// A member added by this draft has no deployed resource ID on
		// the named read. Otherwise a changed ID means a different row.
		if listed.ResourceID != detail.ResourceID && !(listed.Draft && detail.Draft && detail.ResourceID == "") {
			continue
		}
		fillManifestFromBody(listed, detail.ManifestBase64)
	}
}

// A draft-only stack has no row at the named endpoint. A dirty stack
// without its draft ID can't be correlated with another read.
func stackHasManifestView(stack *client.ClusterStackListItem) bool {
	if stackDraftOnly(stack) || strings.TrimSpace(stack.Name) == "" || stack.Name == "." || stack.Name == ".." {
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
	stackManifestKind      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
	stackManifestNamespace = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
)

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
	if m.Namespace == "" && ns.Tag == "!!str" && stackManifestNamespace.MatchString(ns.Value) {
		m.Namespace = ns.Value
	}
}
