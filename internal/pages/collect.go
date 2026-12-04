package pages

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// File is one file of a site: its path from the site root, its size and the
// SHA-256 of its bytes, and how to read it again for an upload.
type File struct {
	Path      string
	SizeBytes int64
	SHA256    string
	open      func() (readSeekCloser, error)
}

type readSeekCloser interface {
	io.ReadSeeker
	io.Closer
}

// memoryFile is a file read into memory: a zip entry, which cannot seek.
type memoryFile struct {
	*bytes.Reader
}

func (memoryFile) Close() error { return nil }

// Bundle is everything Collect read: the site's files sorted by path, and
// what it did on the way that the person deploying should hear about.
type Bundle struct {
	Files      []File
	TotalBytes int64
	// EntryPath is the path a single non-HTML file is deployed at, so the
	// address printed can name it; empty for a directory, a zip or an HTML
	// file, which deploy an index.html.
	EntryPath string
	// Skipped names the entries left out: hidden files and folders, the
	// metadata macOS adds, node_modules.
	Skipped []string
	// StrippedFolder is the one folder a zip wrapped every entry in, which
	// Collect removed so the site's files sit at its root.
	StrippedFolder string
	closers        []io.Closer
}

// Close releases what the bundle holds open (a zip archive).
func (bundle *Bundle) Close() error {
	var closeErrors []error
	for _, closer := range bundle.closers {
		closeErrors = append(closeErrors, closer.Close())
	}
	bundle.closers = nil
	return errors.Join(closeErrors...)
}

// SourceRefusedError is Collect refusing what it was given: a path that does
// not exist, a .jsx or .tsx component that needs a build first, a file over
// the limits, a path the platform would refuse. The fix is in what is
// deployed, not in trying again; a file that could not be read is reported
// as the read error instead.
type SourceRefusedError struct {
	Message string
}

func (refusal *SourceRefusedError) Error() string { return refusal.Message }

func refuse(format string, arguments ...any) error {
	return &SourceRefusedError{Message: fmt.Sprintf(format, arguments...)}
}

// Collect reads a directory, a single file or a .zip into the files of a
// site and hashes each one. A directory deploys its files by their paths
// under it; a single HTML file deploys as index.html and any other file under
// its own name; a zip deploys its entries. Hidden files and folders (except
// .well-known), the metadata macOS adds and node_modules are left out. It
// refuses a .jsx or .tsx file, a link to a directory, a path the platform
// would refuse, and anything over the limits.
func Collect(source string, limits Limits) (*Bundle, error) {
	limits = limits.orDefault()
	info, statError := os.Stat(source)
	if errors.Is(statError, fs.ErrNotExist) {
		return nil, refuse("%q does not exist", source)
	}
	if statError != nil {
		return nil, fmt.Errorf("read %q: %w", source, statError)
	}
	collector := &collector{limits: limits, bundle: &Bundle{}, seen: map[string]bool{}}
	var collectError error
	switch extension := strings.ToLower(filepath.Ext(source)); {
	case info.IsDir():
		collectError = collector.directory(source)
	case extension == ".jsx" || extension == ".tsx":
		return nil, refuse(
			"%q is a %s component, and deploying one needs a build the CLI does not do yet: build it and deploy the output directory",
			source, extension)
	case extension == ".zip":
		collectError = collector.zipArchive(source)
	case !info.Mode().IsRegular():
		return nil, refuse("%q is not a regular file or a directory", source)
	default:
		collectError = collector.singleFile(source, extension)
	}
	if collectError != nil {
		_ = collector.bundle.Close()
		return nil, collectError
	}
	if len(collector.bundle.Files) == 0 {
		_ = collector.bundle.Close()
		return nil, refuse("%q holds no files to deploy", source)
	}
	sort.Slice(collector.bundle.Files, func(left, right int) bool {
		return collector.bundle.Files[left].Path < collector.bundle.Files[right].Path
	})
	return collector.bundle, nil
}

type collector struct {
	limits Limits
	bundle *Bundle
	seen   map[string]bool
}

// isLeftOut reports whether a file or folder name is not part of a site:
// hidden entries (".git", ".DS_Store", "._" metadata) except .well-known,
// the folder macOS adds to a zip, and node_modules. "." and ".." are not
// names but steps out of a path, so the path check refuses them instead.
func isLeftOut(name string) bool {
	if name == ".well-known" || name == "." || name == ".." {
		return false
	}
	return strings.HasPrefix(name, ".") || name == "__MACOSX" || name == "node_modules"
}

// add hashes one file and records it, checking the path and the limits.
func (collector *collector) add(sitePath string, open func() (readSeekCloser, error), declaredSize int64) error {
	if pathError := validatePath(sitePath); pathError != nil {
		return refuse("cannot deploy %s", pathError)
	}
	if collector.seen[sitePath] {
		return refuse("cannot deploy the path %q twice", sitePath)
	}
	collector.seen[sitePath] = true
	if len(collector.bundle.Files) >= collector.limits.FilesPerDeployment {
		return refuse("a site holds at most %d files; this one has more", collector.limits.FilesPerDeployment)
	}
	if declaredSize > collector.limits.FileBytes {
		return fileTooLarge(sitePath, declaredSize, collector.limits.FileBytes)
	}
	reader, openError := open()
	if openError != nil {
		return fmt.Errorf("read %q: %w", sitePath, openError)
	}
	defer func() { _ = reader.Close() }()
	hasher := sha256.New()
	sizeBytes, copyError := io.Copy(hasher, io.LimitReader(reader, collector.limits.FileBytes+1))
	if copyError != nil {
		return fmt.Errorf("read %q: %w", sitePath, copyError)
	}
	if sizeBytes > collector.limits.FileBytes {
		return fileTooLarge(sitePath, sizeBytes, collector.limits.FileBytes)
	}
	collector.bundle.TotalBytes += sizeBytes
	if collector.bundle.TotalBytes > collector.limits.DeploymentBytes {
		return refuse("a deployment holds at most %d bytes; this site holds more", collector.limits.DeploymentBytes)
	}
	collector.bundle.Files = append(collector.bundle.Files, File{Path: sitePath, SizeBytes: sizeBytes,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), open: open})
	return nil
}

func fileTooLarge(sitePath string, sizeBytes int64, limit int64) error {
	return refuse("%q is %d bytes; one file of a site is at most %d bytes", sitePath, sizeBytes, limit)
}

func openFromDisk(filePath string) func() (readSeekCloser, error) {
	return func() (readSeekCloser, error) {
		file, openError := os.Open(filePath)
		if openError != nil {
			return nil, openError
		}
		return file, nil
	}
}

// singleFile deploys one file: an HTML page as the site's index.html, any
// other file under its own name.
func (collector *collector) singleFile(source string, extension string) error {
	name := filepath.Base(source)
	sitePath := name
	if extension == ".html" || extension == ".htm" {
		sitePath = "index.html"
	} else {
		collector.bundle.EntryPath = name
	}
	info, statError := os.Stat(source)
	if statError != nil {
		return fmt.Errorf("read %q: %w", source, statError)
	}
	return collector.add(sitePath, openFromDisk(source), info.Size())
}

// directory deploys every file under root by its path from root. Links to
// files are followed; a link to a folder is refused rather than skipped, so
// a site never deploys with part of it silently missing.
func (collector *collector) directory(root string) error {
	resolvedRoot, resolveError := filepath.EvalSymlinks(root)
	if resolveError != nil {
		return fmt.Errorf("read %q: %w", root, resolveError)
	}
	return filepath.WalkDir(resolvedRoot, func(filePath string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return fmt.Errorf("read %q: %w", filePath, walkError)
		}
		if filePath == resolvedRoot {
			return nil
		}
		relative, relativeError := filepath.Rel(resolvedRoot, filePath)
		if relativeError != nil {
			return relativeError
		}
		sitePath := filepath.ToSlash(relative)
		if isLeftOut(entry.Name()) {
			if entry.IsDir() {
				collector.bundle.Skipped = append(collector.bundle.Skipped, sitePath+"/")
				return filepath.SkipDir
			}
			collector.bundle.Skipped = append(collector.bundle.Skipped, sitePath)
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, statError := os.Stat(filePath)
		if statError != nil {
			return fmt.Errorf("read %q: %w", sitePath, statError)
		}
		if info.IsDir() {
			return refuse("%q is a link to a folder, which deploy does not follow: copy the files in, or deploy that folder", sitePath)
		}
		if !info.Mode().IsRegular() {
			return refuse("%q is not a regular file", sitePath)
		}
		return collector.add(sitePath, openFromDisk(filePath), info.Size())
	})
}

// zipArchive deploys the entries of a zip. When every entry sits in one
// folder and none at the root - what zipping a folder produces - that
// folder is removed, so the site's index.html is at its root.
func (collector *collector) zipArchive(source string) error {
	reader, openError := zip.OpenReader(source)
	if openError != nil {
		return refuse("%q is not a zip archive: %v", source, openError)
	}
	collector.bundle.closers = append(collector.bundle.closers, reader)
	type zipEntry struct {
		sitePath string
		file     *zip.File
	}
	entries := make([]zipEntry, 0, len(reader.File))
	for _, file := range reader.File {
		name := strings.TrimPrefix(strings.ReplaceAll(file.Name, "\\", "/"), "./")
		mode := file.Mode()
		if strings.HasSuffix(name, "/") || mode.IsDir() {
			continue
		}
		if leftOut := firstLeftOutSegment(name); leftOut != "" {
			collector.bundle.Skipped = appendOnce(collector.bundle.Skipped, leftOut)
			continue
		}
		if mode&fs.ModeSymlink != 0 {
			return refuse("the zip entry %q is a link: zip the files themselves", name)
		}
		if !mode.IsRegular() {
			return refuse("the zip entry %q is not a regular file", name)
		}
		entries = append(entries, zipEntry{sitePath: name, file: file})
	}
	folder := commonFolder(entries, func(entry zipEntry) string { return entry.sitePath })
	if folder != "" {
		collector.bundle.StrippedFolder = folder
	}
	for _, entry := range entries {
		zipFile := entry.file
		open := func() (readSeekCloser, error) {
			entryReader, entryError := zipFile.Open()
			if entryError != nil {
				return nil, entryError
			}
			defer func() { _ = entryReader.Close() }()
			content, readError := io.ReadAll(io.LimitReader(entryReader, collector.limits.FileBytes+1))
			if readError != nil {
				return nil, readError
			}
			return memoryFile{Reader: bytes.NewReader(content)}, nil
		}
		// The size the zip declares is only a first check, refused with that
		// size; add bounds the read itself, since a header can lie. A size
		// past int64 is held at its maximum, which is still refused.
		declaredSize := int64(min(zipFile.UncompressedSize64, uint64(math.MaxInt64)))
		if addError := collector.add(strings.TrimPrefix(entry.sitePath, folder), open, declaredSize); addError != nil {
			return addError
		}
	}
	return nil
}

// firstLeftOutSegment answers the path up to the first segment that is not
// part of a site, or "" when every segment is.
func firstLeftOutSegment(name string) string {
	segments := strings.Split(name, "/")
	for index, segment := range segments {
		if isLeftOut(segment) {
			prefix := strings.Join(segments[:index+1], "/")
			if index < len(segments)-1 {
				prefix += "/"
			}
			return prefix
		}
	}
	return ""
}

func appendOnce(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// commonFolder answers "<folder>/" when every path sits under that one
// folder and none at the root, and "" otherwise.
func commonFolder[T any](entries []T, pathOf func(T) string) string {
	folder := ""
	for _, entry := range entries {
		entryPath := pathOf(entry)
		first, _, isNested := strings.Cut(entryPath, "/")
		if !isNested {
			return ""
		}
		if folder == "" {
			folder = first
		} else if folder != first {
			return ""
		}
	}
	if folder == "" || path.Clean(folder) != folder || folder == ".." {
		return ""
	}
	return folder + "/"
}
