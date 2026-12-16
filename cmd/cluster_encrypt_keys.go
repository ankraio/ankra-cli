package cmd

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// encryptDocumentKeys is what an encrypt reads from the document it is about
// to seal before it decides which key a --key value or an encrypted_paths
// entry names: the name of every key at any depth, and the names of the keys
// at each document path.
//
// SOPS matches key names, never paths, so the CLI used to reduce a dotted
// --key to its last segment without looking at the document. That is right
// for "data.password" and wrong for a key whose own name holds dots:
// "opensearch_security.openid.client_secret" became "client_secret", which
// names no key, so nothing could seal it (support 1395, ankra-tfzjpm). The
// platform resolves a declared entry against the same document (the cluster
// repo's clusterengine.ResolveEncryptionKeys on its encrypt route, and
// EncryptedPathSelector.WithDocumentKeyNames in its push and store lanes,
// ankra-zti7g8), and this is the CLI's side of that rule.
//
// The zero value has read no document. Every lookup on it settles nothing, so
// each caller falls back to the reading it made before the CLI read the
// document.
type encryptDocumentKeys struct {
	names  map[string]bool
	byPath map[string][]string
}

// indexEncryptDocumentKeys reads every document of a (possibly
// multi-document) YAML stream. A stream that stops parsing keeps what it read
// before the failure: this only picks key names, and the post-encrypt
// verification is what refuses content that does not parse.
func indexEncryptDocumentKeys(content string) encryptDocumentKeys {
	keys := encryptDocumentKeys{names: map[string]bool{}, byPath: map[string][]string{}}
	decoder := yaml.NewDecoder(strings.NewReader(content))
	for {
		var document any
		if decodeErr := decoder.Decode(&document); decodeErr != nil {
			return keys
		}
		keys.addKeys(document, "")
	}
}

// addKeys walks one decoded document the way the platform's WalkDocumentKeys
// does: both mapping shapes yaml.v3 produces (one non-string key turns a
// mapping into map[any]any), a key rendered the way SOPS sees it, list
// elements contributing a bracket index to the path, and the sops metadata
// key skipped only at the top level.
func (keys encryptDocumentKeys) addKeys(node any, prefix string) {
	visit := func(keyName string, value any) {
		if keyName == sopsMetadataKey && prefix == "" {
			return
		}
		documentPath := keyName
		if prefix != "" {
			documentPath = prefix + "." + keyName
		}
		keys.names[keyName] = true
		canonicalPath := canonicalEncryptDocumentPath(documentPath)
		if !slices.Contains(keys.byPath[canonicalPath], keyName) {
			keys.byPath[canonicalPath] = append(keys.byPath[canonicalPath], keyName)
		}
		keys.addKeys(value, documentPath)
	}
	switch typedNode := node.(type) {
	case map[string]any:
		names := make([]string, 0, len(typedNode))
		for keyName := range typedNode {
			names = append(names, keyName)
		}
		sort.Strings(names)
		for _, keyName := range names {
			visit(keyName, typedNode[keyName])
		}
	case map[any]any:
		type renderedEntry struct {
			name  string
			value any
		}
		entries := make([]renderedEntry, 0, len(typedNode))
		for rawKey, value := range typedNode {
			entries = append(entries, renderedEntry{name: fmt.Sprintf("%v", rawKey), value: value})
		}
		sort.Slice(entries, func(first, second int) bool { return entries[first].name < entries[second].name })
		for _, entry := range entries {
			visit(entry.name, entry.value)
		}
	case []any:
		for index, item := range typedNode {
			keys.addKeys(item, fmt.Sprintf("%s[%d]", prefix, index))
		}
	}
}

var (
	encryptPathIndexedSegment = regexp.MustCompile(`^([^\[\]]+)((?:\[[0-9]+\])+)$`)
	encryptPathIndex          = regexp.MustCompile(`\[([0-9]+)\]`)
)

// canonicalEncryptDocumentPath spells list indices as segments ("certs[0].key"
// becomes "certs.0.key"), so both index spellings the platform admits name the
// same key. It mirrors the platform's clusterengine.CanonicalDocumentPath.
func canonicalEncryptDocumentPath(path string) string {
	segments := strings.Split(path, ".")
	expanded := make([]string, 0, len(segments))
	for _, segment := range segments {
		match := encryptPathIndexedSegment.FindStringSubmatch(segment)
		if match == nil {
			expanded = append(expanded, segment)
			continue
		}
		expanded = append(expanded, match[1])
		for _, indexMatch := range encryptPathIndex.FindAllStringSubmatch(match[2], -1) {
			expanded = append(expanded, indexMatch[1])
		}
	}
	return strings.Join(expanded, ".")
}

// keysNamedBy returns the keys an exact entry names in this document when the
// document says more than the entry's spelling does:
//
//   - a key whose own name is exactly the entry ("tls.key" in a TLS Secret,
//     "opensearch_security.openid.client_secret" in a custom resource),
//     together with every key whose full document path is the entry, or
//   - the keys at the entry's full document path, when one of them has a name
//     holding dots ("spec.dashboards.additionalConfig.opensearch_security.openid.client_secret",
//     "data.tls.key"). A key at that path whose name is the entry's last
//     segment is kept too, so the reading that worked before still holds.
//
// A key of exactly the entry's name does not hide the keys at its path: the
// platform's encrypt route selects both (collectKeysToEncrypt matches the key
// name and the document path alike), and the push lane's candidates for the
// entry include the key at its path. Reading only the named key here let an
// earlier declared entry ("x.a.b", naming the key a.b) stand for a declared
// "a.b" that also names the key b under a, so "a.b" was not sent, b stayed
// plaintext under the SOPS metadata, and the push lane refused the document;
// before the document was read, both entries were sent and b was sealed.
//
// nil means the document settles nothing and the entry keeps the reading it
// had before the document was read: the last segment for a --key, the
// section-stripped spelling for a declared entry.
func (keys encryptDocumentKeys) keysNamedBy(entry string) []string {
	keysAtPath := keys.byPath[canonicalEncryptDocumentPath(entry)]
	if keys.names[entry] {
		named := []string{entry}
		for _, keyName := range keysAtPath {
			if keyName != entry {
				named = append(named, keyName)
			}
		}
		return named
	}
	for _, keyName := range keysAtPath {
		if strings.Contains(keyName, ".") {
			return append([]string(nil), keysAtPath...)
		}
	}
	return nil
}

// resolveEncryptKey maps one --key value onto the key names SOPS will match
// in this document: a glob entry verbatim, the keys the document resolves it
// to (keysNamedBy), and otherwise the document-free reading of
// normalizeEncryptKey (the last segment of a dotted value, a leading-dot key
// literally).
func (keys encryptDocumentKeys) resolveEncryptKey(rawKey string) ([]string, error) {
	trimmedKey := strings.TrimSpace(rawKey)
	if trimmedKey != "" && !isEncryptKeyGlob(trimmedKey) {
		if documentKeys := keys.keysNamedBy(trimmedKey); documentKeys != nil {
			return documentKeys, nil
		}
	}
	leafKey, err := normalizeEncryptKey(rawKey)
	if err != nil {
		return nil, err
	}
	return []string{leafKey}, nil
}

// entryKeys returns the key names an encrypted_paths entry stands for when it
// is compared with another entry: the keys the document resolves it to, else
// its section-stripped spelling, which is how the CLI compared entries before
// it read the document ("stringData.PASSWORD" and "PASSWORD" are one key). A
// glob is its own name; globs are compared verbatim.
func (keys encryptDocumentKeys) entryKeys(entry string) []string {
	if isEncryptKeyGlob(entry) {
		return []string{entry}
	}
	if documentKeys := keys.keysNamedBy(entry); documentKeys != nil {
		return documentKeys
	}
	return []string{encryptedPathLeaf(entry)}
}

// containsEntry reports whether entries already record every key entry names,
// however they spell it - a declared full path and the bare name of the key at
// its end are one entry.
func (keys encryptDocumentKeys) containsEntry(entries []string, entry string) bool {
	recorded := map[string]bool{}
	for _, existing := range entries {
		for _, keyName := range keys.entryKeys(existing) {
			recorded[keyName] = true
		}
	}
	for _, keyName := range keys.entryKeys(entry) {
		if !recorded[keyName] {
			return false
		}
	}
	return true
}

// unionEntries merges encrypted_paths lists preserving first-seen order. An
// entry is dropped when every key it names was named by an earlier entry, so
// two spellings of one key are one entry and the first spelling seen is kept.
func (keys encryptDocumentKeys) unionEntries(lists ...[]string) []string {
	seenKeys := map[string]bool{}
	var merged []string
	for _, list := range lists {
		for _, entry := range list {
			entryKeyNames := keys.entryKeys(entry)
			namesNewKey := false
			for _, keyName := range entryKeyNames {
				if !seenKeys[keyName] {
					namesNewKey = true
				}
			}
			if !namesNewKey {
				continue
			}
			for _, keyName := range entryKeyNames {
				seenKeys[keyName] = true
			}
			merged = append(merged, entry)
		}
	}
	return merged
}
