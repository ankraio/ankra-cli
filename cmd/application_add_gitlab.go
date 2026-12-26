package cmd

import (
	"errors"
	"net/url"
	"strings"

	"ankra/internal/client"
)

// A self-managed host need not contain 'gitlab'. Treat it as a candidate
// only: applicationCredentials must confirm the instance before creation.
func parseGitLabApplicationRemote(raw string) (repositoryRemote, error) {
	host, path, err := splitRemoteURL(raw)
	if err != nil || host == "" {
		return repositoryRemote{}, errApplicationRemoteHostUnsupported
	}
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return repositoryRemote{}, errApplicationRemoteHostUnsupported
		}
		switch parsed.Scheme {
		case "https":
			host = strings.TrimSuffix(parsed.Host, ":443")
		case "ssh", "git+ssh", "ssh+git": // SSH ports are not HTTPS ports.
		default:
			return repositoryRemote{}, errApplicationRemoteHostUnsupported
		}
	}
	if strings.EqualFold(host, "altssh.gitlab.com") {
		host = "gitlab.com"
	}
	return repositoryRemoteFromPath(host, repositoryProviderGitLab, path)
}

func applicationCredentials(repo *localApplicationRepository) ([]client.Credential, error) {
	provider := applicationRepositoryHostFor(repo.Provider).provider
	credentials, err := apiClient.ListCredentials(&provider)
	if err != nil || repo.Provider != repositoryProviderGitLab {
		return credentials, err
	}
	// Older servers omit gitlab_url. Fail closed rather than requesting
	// credential details (which require permission to reveal secrets).
	var matches []client.Credential
	var namespace string
	for _, credential := range credentials {
		if credential.Provider != repositoryProviderGitLab || credential.GitLabURL == nil {
			continue
		}
		instance, err := url.Parse(*credential.GitLabURL)
		if err != nil || instance.Scheme != "https" || instance.User != nil || instance.RawQuery != "" || instance.Fragment != "" || !strings.EqualFold(strings.TrimSuffix(instance.Host, ":443"), repo.GitLabInstance) {
			continue
		}
		owner := repo.Owner
		if prefix := strings.Trim(instance.Path, "/"); prefix != "" {
			var found bool
			owner, found = strings.CutPrefix(owner, prefix+"/")
			if !found || owner == "" {
				continue
			}
		}
		if namespace != "" && namespace != owner {
			return nil, errors.New("multiple GitLab instance paths match this remote")
		}
		namespace = owner
		matches = append(matches, credential)
	}
	if len(matches) == 0 {
		return nil, errors.New("no GitLab credential matches the remote instance; connect it under Credentials first")
	}
	repo.Owner = namespace
	return matches, nil
}
