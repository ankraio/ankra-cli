package pages

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func bundlePaths(bundle *Bundle) []string {
	paths := make([]string, 0, len(bundle.Files))
	for _, file := range bundle.Files {
		paths = append(paths, file.Path)
	}
	return paths
}

func writeFile(t *testing.T, name string, content string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), name)
	if writeError := os.WriteFile(target, []byte(content), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	return target
}

func writeZip(t *testing.T, name string, entries map[string]string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), name)
	archive, createError := os.Create(target)
	if createError != nil {
		t.Fatal(createError)
	}
	zipWriter := zip.NewWriter(archive)
	names := make([]string, 0, len(entries))
	for entryName := range entries {
		names = append(names, entryName)
	}
	slices.Sort(names)
	for _, entryName := range names {
		entryWriter, entryError := zipWriter.Create(entryName)
		if entryError != nil {
			t.Fatal(entryError)
		}
		if _, writeError := entryWriter.Write([]byte(entries[entryName])); writeError != nil {
			t.Fatal(writeError)
		}
	}
	if closeError := zipWriter.Close(); closeError != nil {
		t.Fatal(closeError)
	}
	if closeError := archive.Close(); closeError != nil {
		t.Fatal(closeError)
	}
	return target
}

func TestCollectDeploysASingleHTMLFileAsTheIndex(t *testing.T) {
	bundle := collectSite(t, writeFile(t, "Report.html", "<h1>report</h1>"))
	if paths := bundlePaths(bundle); !slices.Equal(paths, []string{"index.html"}) || bundle.EntryPath != "" {
		t.Errorf("paths = %v, entry %q", paths, bundle.EntryPath)
	}
}

func TestCollectDeploysAnyOtherSingleFileUnderItsOwnName(t *testing.T) {
	bundle := collectSite(t, writeFile(t, "deck.pdf", "%PDF-1.7"))
	if paths := bundlePaths(bundle); !slices.Equal(paths, []string{"deck.pdf"}) || bundle.EntryPath != "deck.pdf" {
		t.Errorf("paths = %v, entry %q", paths, bundle.EntryPath)
	}
}

func TestCollectRefusesAComponentThatNeedsABuild(t *testing.T) {
	for _, name := range []string{"App.jsx", "App.TSX"} {
		_, collectError := Collect(writeFile(t, name, "export default () => null"), Limits{})
		var refusal *SourceRefusedError
		if !errors.As(collectError, &refusal) || !strings.Contains(collectError.Error(), "build") {
			t.Errorf("%s: collect error = %v, want the build refusal", name, collectError)
		}
	}
}

func TestCollectReadsAZipByItsEntriesAndDropsTheFolderItWasZippedIn(t *testing.T) {
	source := writeZip(t, "site.zip", map[string]string{
		"dist/index.html":            "<h1>zip</h1>",
		"dist/assets/app.js":         "app()",
		"dist/.DS_Store":             "junk",
		"__MACOSX/dist/._index.html": "junk",
	})
	bundle := collectSite(t, source)
	if paths := bundlePaths(bundle); !slices.Equal(paths, []string{"assets/app.js", "index.html"}) {
		t.Errorf("paths = %v", paths)
	}
	if bundle.StrippedFolder != "dist/" || !slices.Equal(bundle.Skipped, []string{"__MACOSX/", "dist/.DS_Store"}) {
		t.Errorf("stripped %q, skipped %v", bundle.StrippedFolder, bundle.Skipped)
	}
	if bundle.Files[1].SHA256 == "" || bundle.Files[1].SizeBytes != int64(len("<h1>zip</h1>")) {
		t.Errorf("index.html = %+v", bundle.Files[1])
	}
}

func TestCollectKeepsAZipWhoseEntriesSitAtItsRoot(t *testing.T) {
	bundle := collectSite(t, writeZip(t, "site.zip", map[string]string{"index.html": "a", "docs/page.html": "b"}))
	if paths := bundlePaths(bundle); !slices.Equal(paths, []string{"docs/page.html", "index.html"}) || bundle.StrippedFolder != "" {
		t.Errorf("paths = %v, stripped %q", paths, bundle.StrippedFolder)
	}
}

func TestCollectRefusesAZipEntryOutsideTheSite(t *testing.T) {
	for _, entry := range []string{"../escape.html", "/etc/passwd", "_ankra/health"} {
		_, collectError := Collect(writeZip(t, "bad.zip", map[string]string{entry: "x", "index.html": "y"}), Limits{})
		if collectError == nil {
			t.Errorf("%s: collected, want a refusal", entry)
		}
	}
}

func TestCollectRefusesAZipEntryOverTheLimitNamingItsSize(t *testing.T) {
	limits := DefaultLimits()
	limits.FileBytes = 4
	source := writeZip(t, "site.zip", map[string]string{"index.html": "x", "big.bin": "0123456789"})
	_, collectError := Collect(source, limits)
	if collectError == nil || !strings.Contains(collectError.Error(), `"big.bin" is 10 bytes`) {
		t.Fatalf("collect error = %v, want the entry's own size named", collectError)
	}
}

func TestCollectKeepsWellKnownAndLeavesOutNodeModules(t *testing.T) {
	bundle := collectSite(t, writeSite(t, map[string]string{
		"index.html":                  "x",
		".well-known/security.txt":    "contact",
		"node_modules/react/index.js": "react",
		"assets/.hidden/secret.txt":   "s",
		"assets/visible.txt":          "v",
	}))
	if paths := bundlePaths(bundle); !slices.Equal(paths, []string{".well-known/security.txt", "assets/visible.txt", "index.html"}) {
		t.Errorf("paths = %v", paths)
	}
	if !slices.Equal(bundle.Skipped, []string{"assets/.hidden/", "node_modules/"}) {
		t.Errorf("skipped = %v", bundle.Skipped)
	}
}

func TestCollectRefusesALinkToAFolder(t *testing.T) {
	root := writeSite(t, map[string]string{"index.html": "x"})
	if linkError := os.Symlink(t.TempDir(), filepath.Join(root, "linked")); linkError != nil {
		t.Skipf("symlinks unavailable: %v", linkError)
	}
	if _, collectError := Collect(root, Limits{}); collectError == nil || !strings.Contains(collectError.Error(), "link to a folder") {
		t.Fatalf("collect error = %v, want the folder link refused", collectError)
	}
}

func TestEveryInputRefusalIsASourceRefusal(t *testing.T) {
	limits := DefaultLimits()
	limits.FileBytes = 4
	cases := map[string]struct {
		source string
		limits Limits
	}{
		"a path that does not exist":  {filepath.Join(t.TempDir(), "missing"), Limits{}},
		"a zip that is not one":       {writeFile(t, "site.zip", "not a zip"), Limits{}},
		"a path the platform refuses": {writeZip(t, "bad.zip", map[string]string{"_ankra/x": "x", "index.html": "y"}), Limits{}},
		"a file over the limit":       {writeFile(t, "big.txt", "0123456789"), limits},
		"an empty folder":             {t.TempDir(), Limits{}},
	}
	for name, testCase := range cases {
		_, collectError := Collect(testCase.source, testCase.limits)
		var refusal *SourceRefusedError
		if !errors.As(collectError, &refusal) {
			t.Errorf("%s: error = %#v, want a SourceRefusedError", name, collectError)
		}
	}
}

func TestCollectRefusesAnEmptyFolder(t *testing.T) {
	if _, collectError := Collect(t.TempDir(), Limits{}); collectError == nil || !strings.Contains(collectError.Error(), "no files") {
		t.Fatalf("collect error = %v", collectError)
	}
}

func TestDefaultSiteNameComesFromTheFolderOrFileName(t *testing.T) {
	parent := t.TempDir()
	folder := filepath.Join(parent, "My_Site.v2")
	if mkdirError := os.Mkdir(folder, 0o755); mkdirError != nil {
		t.Fatal(mkdirError)
	}
	cases := map[string]string{
		folder: "my-site-v2",
		writeFile(t, "Quarterly Report.html", "x"): "quarterly-report",
		writeFile(t, "site.zip", "x"):              "site",
	}
	for source, want := range cases {
		if got, nameError := DefaultSiteName(source); nameError != nil || got != want {
			t.Errorf("DefaultSiteName(%s) = %q, %v; want %q", filepath.Base(source), got, nameError, want)
		}
	}
	if _, nameError := DefaultSiteName(writeFile(t, "_.html", "x")); nameError == nil ||
		!strings.Contains(nameError.Error(), "--site") {
		t.Errorf("error = %v, want a hint to pass --site", nameError)
	}
}

func TestSiteAndAliasNamesFollowTheDNSLabelRules(t *testing.T) {
	for _, valid := range []string{"docs", "my-site", "a1"} {
		if validationError := ValidateSiteName(valid); validationError != nil {
			t.Errorf("%q: %v", valid, validationError)
		}
	}
	for _, invalid := range []string{"a", "Docs", "-docs", "docs-", "my--site", "my_site", strings.Repeat("a", 41)} {
		if ValidateSiteName(invalid) == nil {
			t.Errorf("%q accepted as a site name", invalid)
		}
	}
	if ValidateAliasName("preview") != nil || ValidateAliasName("p") != nil {
		t.Error("ordinary aliases refused")
	}
	for _, invalid := range []string{"", "Preview", "a--b", strings.Repeat("a", 21)} {
		if ValidateAliasName(invalid) == nil {
			t.Errorf("%q accepted as an alias", invalid)
		}
	}
}
