// Package pages is the client side of an Ankra Pages deploy (ankra-pwj130).
//
// It reads a directory, a single file or a zip into the files of a site
// (Collect), hashes each one, and deploys them (Deploy): in one request as a
// gzipped tar when the site fits the platform's one-request limits, otherwise
// through a manifest, uploading only the files the organisation does not hold
// yet straight to the object store, DefaultUploadConcurrency at a time.
//
// Nothing here prints for a person: the command layer (cmd/pages.go) owns the
// output. Progress lines a person may wait on go to Options.Progress.
package pages

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DeploymentListLimit is the most deployments of a site the platform lists
// in one page.
const DeploymentListLimit = 100

// Limits are the platform's deploy limits (cluster
// go/internal/usecase/pagesites/pagesites.go). The CLI checks them before it
// sends anything, so a site that cannot deploy is refused with its reason
// instead of after an upload, and uses the one-request ones to choose the
// deploy path.
type Limits struct {
	// InlineArchiveBytes bounds the body of a one-request deploy.
	InlineArchiveBytes int64
	// InlineExpandedBytes bounds what a one-request archive expands to.
	InlineExpandedBytes int64
	// InlineFileBytes bounds one file of a one-request deploy.
	InlineFileBytes int64
	// FilesPerDeployment bounds the files of any deployment.
	FilesPerDeployment int
	// FileBytes bounds one file of any deployment.
	FileBytes int64
	// DeploymentBytes bounds one deployment's bytes.
	DeploymentBytes int64
}

// DefaultLimits are the platform's limits today.
func DefaultLimits() Limits {
	return Limits{
		InlineArchiveBytes:  16 << 20,
		InlineExpandedBytes: 64 << 20,
		InlineFileBytes:     10 << 20,
		FilesPerDeployment:  20000,
		FileBytes:           25 << 20,
		DeploymentBytes:     1 << 30,
	}
}

func (limits Limits) orDefault() Limits {
	if limits == (Limits{}) {
		return DefaultLimits()
	}
	return limits
}

// Name lengths: a site answers at <site>.<domain> and an alias at
// <alias>--<site>.<domain>, inside one 63-character DNS label.
const (
	MaxSiteNameLength  = 40
	MaxAliasNameLength = 20
	// MaxPathLength bounds one path of a site.
	MaxPathLength = 1024
)

// reservedPathPrefix is kept free for paths Ankra's edge answers itself.
const reservedPathPrefix = "_ankra/"

var labelPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// ValidateSiteName checks the shape of a site name: one lower-case DNS label
// of 2 to MaxSiteNameLength characters without "--". The platform also
// keeps a few names for itself and refuses those when the site is created.
func ValidateSiteName(name string) error {
	if len(name) < 2 || len(name) > MaxSiteNameLength || !labelPattern.MatchString(name) {
		return fmt.Errorf("%q is not a site name: a site name is 2 to %d characters of lower-case letters, digits and hyphens, and starts and ends with a letter or digit",
			name, MaxSiteNameLength)
	}
	if strings.Contains(name, "--") {
		return fmt.Errorf("%q is not a site name: a site name cannot contain two hyphens in a row", name)
	}
	return nil
}

// ValidateAliasName checks an alias: one lower-case DNS label of 1 to
// MaxAliasNameLength characters without "--".
func ValidateAliasName(name string) error {
	if name == "" || len(name) > MaxAliasNameLength || !labelPattern.MatchString(name) || strings.Contains(name, "--") {
		return fmt.Errorf("%q is not an alias: an alias is 1 to %d characters of lower-case letters, digits and single hyphens, and starts and ends with a letter or digit",
			name, MaxAliasNameLength)
	}
	return nil
}

// DefaultSiteName derives the site name a deploy uses when none is given:
// the directory's name, or the file's name without its extension, in lower
// case with every run of other characters made one hyphen. It answers an
// error saying to pass --site when nothing usable is left.
func DefaultSiteName(source string) (string, error) {
	base := source
	if absolute, absoluteError := filepath.Abs(source); absoluteError == nil {
		base = absolute
	}
	base = filepath.Base(base)
	isDirectory := false
	if info, statError := os.Stat(source); statError == nil {
		isDirectory = info.IsDir()
	}
	if extension := filepath.Ext(base); !isDirectory && extension != "" && extension != base {
		base = strings.TrimSuffix(base, extension)
	}
	var builder strings.Builder
	lastWasHyphen := true
	for _, character := range strings.ToLower(base) {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			builder.WriteRune(character)
			lastWasHyphen = false
			continue
		}
		if !lastWasHyphen {
			builder.WriteByte('-')
			lastWasHyphen = true
		}
	}
	name := strings.Trim(builder.String(), "-")
	if len(name) > MaxSiteNameLength {
		name = strings.Trim(name[:MaxSiteNameLength], "-")
	}
	if ValidateSiteName(name) != nil {
		return "", fmt.Errorf("cannot name a site after %q: pass --site with a name of 2 to %d lower-case letters, digits and hyphens",
			filepath.Base(source), MaxSiteNameLength)
	}
	return name, nil
}

// validatePath accepts the paths the platform accepts: a clean relative path
// of valid UTF-8 without control characters or backslashes, and nothing under
// the reserved prefix.
func validatePath(sitePath string) error {
	if sitePath == "" || len(sitePath) > MaxPathLength {
		return fmt.Errorf("the path %q is not 1 to %d bytes long", sitePath, MaxPathLength)
	}
	if !utf8.ValidString(sitePath) {
		return fmt.Errorf("the path %q is not valid UTF-8", sitePath)
	}
	for _, character := range sitePath {
		if unicode.IsControl(character) || character == '\\' {
			return fmt.Errorf("the path %q holds a control character or a backslash", sitePath)
		}
	}
	if strings.HasPrefix(sitePath, "/") || strings.HasSuffix(sitePath, "/") || path.Clean(sitePath) != sitePath ||
		sitePath == "." || sitePath == ".." || strings.HasPrefix(sitePath, "../") {
		return fmt.Errorf("the path %q is not relative to the site root", sitePath)
	}
	if strings.HasPrefix(sitePath, reservedPathPrefix) {
		return fmt.Errorf("the path %q is under %q, which Ankra Pages keeps for itself", sitePath, reservedPathPrefix)
	}
	return nil
}
