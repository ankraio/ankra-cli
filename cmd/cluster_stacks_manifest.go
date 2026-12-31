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
	if len(missing) == 0 || !validStackReadKey(stack.Name) {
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
	details := uniqueStackManifests(readStackManifestDetails(ctx, clusterID, stack))
	for name, listed := range missing {
		detail := details[name]
		if detail == nil || listed.Draft != detail.Draft ||
			stackPartDraft(listed.StackPartReport) != stackPartDraft(detail.StackPartReport) {
			continue
		}
		// The named view has no deployed ID for a draft addition. The
		// draft-only route does return the member's ID. With no ID in
		// either reply (older servers), we can only match by name and
		// draft markers. None of these checks pins a content revision.
		addition := stack.Lifecycle == "deployed_dirty" && listed.Draft &&
			listed.State == "creating" && detail.State == "creating" && detail.ResourceID == ""
		if listed.ResourceID != detail.ResourceID && !addition {
			continue
		}
		fillManifestFromBody(listed, detail.ManifestBase64)
	}
}

func validStackReadKey(key string) bool {
	return strings.TrimSpace(key) != "" && key != "." && key != ".."
}

func readStackManifestDetails(ctx context.Context, clusterID string, stack *client.ClusterStackListItem) []client.StackManifest {
	if stackDraftOnly(stack) {
		// A draft-only stack has no row at the named endpoint. The draft
		// endpoint returns its own members with no lifecycle decoration.
		if (stack.Lifecycle != "" && stack.Lifecycle != "draft_only") || !validStackReadKey(stack.DraftID) {
			return nil
		}
		draft, err := apiClient.GetClusterStackDraft(ctx, clusterID, stack.DraftID)
		if err != nil || draft.Name() != stack.Name || draft.DraftID() != stack.DraftID {
			return nil
		}
		if lifecycle := draft.Lifecycle(); lifecycle != "" && lifecycle != "draft_only" {
			return nil
		}
		var manifests []client.StackManifest
		if json.Unmarshal(draft["manifests"], &manifests) != nil {
			return nil
		}
		return manifests
	}

	// An open draft of a deployed stack may only hold its edits. The
	// named view overlays them on the unchanged members like the listing.
	if !hasDeployedManifestView(stack) {
		return nil
	}
	view, err := apiClient.GetStackManifestView(ctx, clusterID, stack.Name)
	if err != nil || view == nil || view.Name != stack.Name || view.DraftID != stack.DraftID || !hasDeployedManifestView(view) {
		return nil
	}
	return view.Manifests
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
