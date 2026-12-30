package deployfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Refusals a caller tells apart.
var (
	ErrRepositoryNotFound = errors.New("the repository was not found on public GitHub; it is private, moved or not there")
	ErrRefNotFound        = errors.New("the repository has no such branch, tag or commit")
	ErrNoDeployFile       = errors.New("the repository has no " + Path + " at that commit, so there is nothing to install")
	ErrRateLimited        = errors.New("GitHub answers no more requests from this address for now; try again later")
)

var (
	ownerPattern  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	namePattern   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	refPattern    = regexp.MustCompile(`^[A-Za-z0-9._\-/]{1,200}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Repository is a repository on github.com.
type Repository struct {
	Owner string
	Name  string
}

func (repository Repository) String() string { return repository.Owner + "/" + repository.Name }

// ParseRepository reads owner/name or a github.com address.
func ParseRepository(value string) (Repository, error) {
	trimmed := strings.TrimSuffix(strings.TrimSpace(value), "/")
	trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "https://"), "github.com/")
	owner, name, _ := strings.Cut(strings.TrimSuffix(trimmed, ".git"), "/")
	if !ownerPattern.MatchString(owner) || !namePattern.MatchString(name) || name == "." || name == ".." {
		return Repository{}, fmt.Errorf("%q is not a GitHub repository: give it as owner/name", value)
	}
	return Repository{Owner: owner, Name: name}, nil
}

// Reader reads public GitHub. It holds no token and sends nothing about the
// person or their organisation.
type Reader struct {
	APIURL string
	RawURL string
	HTTP   *http.Client
}

// NewReader reads github.com. A redirect is not followed: a repository that
// moved reads as not found, rather than as another one.
func NewReader() *Reader {
	return &Reader{APIURL: "https://api.github.com", RawURL: "https://raw.githubusercontent.com", HTTP: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Fetched is what a repository deploys at one commit.
type Fetched struct {
	Repository Repository
	Commit     string
	File       *File
}

// Read reads the deploy file and every manifest it names, at the commit ref
// names or, without one, at the head of the default branch.
func (reader *Reader) Read(ctx context.Context, repository Repository, ref string) (*Fetched, error) {
	commit, commitError := reader.commit(ctx, repository, ref)
	if commitError != nil {
		return nil, commitError
	}
	content, fileError := reader.file(ctx, repository, commit, Path, ErrNoDeployFile)
	if fileError != nil {
		return nil, fileError
	}
	file, parseError := Parse(content)
	if parseError != nil {
		return nil, parseError
	}
	fetched := &Fetched{Repository: repository, Commit: commit, File: file}
	if file.Spec.Stack == nil {
		return fetched, nil
	}
	total := 0
	for index := range file.Spec.Stack.Manifests {
		manifest := &file.Spec.Stack.Manifests[index]
		text, manifestError := reader.file(ctx, repository, commit, manifest.FromFile,
			fmt.Errorf("%s names %s, which is not in the repository", Path, manifest.FromFile))
		if manifestError != nil {
			return nil, manifestError
		}
		if total += len(text); total > TotalByteLimit {
			return nil, fmt.Errorf("the manifests together are larger than %d MiB", TotalByteLimit/1024/1024)
		}
		if strings.TrimSpace(string(text)) == "" {
			return nil, fmt.Errorf("%s is empty", manifest.FromFile)
		}
		manifest.Text = string(text)
	}
	return fetched, nil
}

func (reader *Reader) commit(ctx context.Context, repository Repository, ref string) (string, error) {
	base := reader.APIURL + "/repos/" + neturl.PathEscape(repository.Owner) + "/" + neturl.PathEscape(repository.Name)
	body, readError := reader.get(ctx, base, "application/vnd.github+json", ErrRepositoryNotFound)
	if readError != nil {
		return "", readError
	}
	var described struct {
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
	}
	if decodeError := json.Unmarshal(body, &described); decodeError != nil || described.DefaultBranch == "" {
		return "", errors.New("GitHub's answer about the repository could not be read")
	}
	if described.Private {
		return "", ErrRepositoryNotFound
	}
	wanted := ref
	if wanted == "" {
		wanted = described.DefaultBranch
	} else if !refPattern.MatchString(wanted) || !isRepositoryPath(wanted) {
		return "", ErrRefNotFound
	}
	commit, commitError := reader.get(ctx, base+"/commits/"+escapePath(wanted), "application/vnd.github.sha", ErrRefNotFound)
	if commitError != nil {
		return "", commitError
	}
	sha := strings.TrimSpace(string(commit))
	if !commitPattern.MatchString(sha) {
		return "", errors.New("GitHub's answer about the commit could not be read")
	}
	return sha, nil
}

func escapePath(path string) string {
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		segments[index] = neturl.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}

func (reader *Reader) file(ctx context.Context, repository Repository, commit string, path string, notFound error) ([]byte, error) {
	target := reader.RawURL + "/" + neturl.PathEscape(repository.Owner) + "/" + neturl.PathEscape(repository.Name) + "/" + commit + "/" + escapePath(path)
	content, readError := reader.get(ctx, target, "text/plain", notFound)
	if readError != nil {
		return nil, readError
	}
	if !utf8.Valid(content) {
		return nil, fmt.Errorf("%s is not text", path)
	}
	return content, nil
}

func (reader *Reader) get(ctx context.Context, target string, accept string, notFound error) ([]byte, error) {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("User-Agent", "ankra-cli")
	response, sendError := reader.HTTP.Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("GitHub could not be reached: %w", sendError)
	}
	defer func() { _ = response.Body.Close() }()
	switch {
	case response.StatusCode == http.StatusOK:
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusUnprocessableEntity,
		response.StatusCode >= 300 && response.StatusCode < 400:
		return nil, notFound
	case response.StatusCode == http.StatusTooManyRequests,
		response.StatusCode == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, ErrRateLimited
	default:
		return nil, fmt.Errorf("GitHub answered with status %d", response.StatusCode)
	}
	content, readError := io.ReadAll(io.LimitReader(response.Body, FileByteLimit+1))
	if readError != nil {
		return nil, fmt.Errorf("reading GitHub's answer: %w", readError)
	}
	if len(content) > FileByteLimit {
		return nil, fmt.Errorf("a file of the repository is larger than %d KiB: %s", FileByteLimit/1024, strings.TrimPrefix(target, reader.RawURL))
	}
	return content, nil
}
