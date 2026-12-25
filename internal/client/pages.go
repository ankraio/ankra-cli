package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"
)

// Ankra Pages (ankra-pwj130): static sites an organisation deploys and Ankra
// serves at <site>.<pages domain>. A deployment is immutable; an alias
// (production, or a preview name) points the site at one ready deployment,
// so rolling back or promoting is moving an alias.

// PagesSite is one site as the platform answers it.
type PagesSite struct {
	ID   string `json:"id" yaml:"id"`
	Name string `json:"name" yaml:"name"`
	// URL is the production address; empty while the platform has no Pages
	// domain configured.
	URL             string `json:"url" yaml:"url"`
	IsTakenDown     bool   `json:"is_taken_down" yaml:"is_taken_down"`
	TakenDownReason string `json:"taken_down_reason,omitempty" yaml:"taken_down_reason,omitempty"`
	CreatedAt       string `json:"created_at" yaml:"created_at"`
	UpdatedAt       string `json:"updated_at" yaml:"updated_at"`
	// Access is who can open the site. Nil on a platform older than site
	// access settings, which answers no access field.
	Access *PagesSiteAccess `json:"access,omitempty" yaml:"access,omitempty"`
	// Transfer is what the site served this month and last. Nil when the
	// platform does not measure it (no Pages edge reports what it serves,
	// or a platform older than per-site transfer), and for a site limited to
	// named people, of which the platform tells nobody. Never zero.
	Transfer *PagesSiteTransfer `json:"transfer,omitempty" yaml:"transfer,omitempty"`
}

// PagesSiteTransfer is the bytes a site served in the current UTC month and
// the one before, as the Pages edges have reported them so far: a lower
// bound. Zero is a month the edges reported nothing of the site, which is
// measured, not unknown.
type PagesSiteTransfer struct {
	// Month is the first instant (UTC) of the month BytesServed counts.
	Month       time.Time `json:"month" yaml:"month"`
	BytesServed int64     `json:"bytes_served" yaml:"bytes_served"`
	// PreviousMonth is the first instant (UTC) of the month before Month.
	PreviousMonth            time.Time `json:"previous_month" yaml:"previous_month"`
	PreviousMonthBytesServed int64     `json:"previous_month_bytes_served" yaml:"previous_month_bytes_served"`
}

// The audiences a site can answer.
const (
	// PagesAccessPublic opens the site to everyone with its address.
	PagesAccessPublic = "public"
	// PagesAccessOrganisation asks for Ankra sign-in as a member of the
	// organisation that owns the site.
	PagesAccessOrganisation = "organisation"
	// PagesAccessPassword asks for the site's password over HTTP basic
	// authentication.
	PagesAccessPassword = "password"
)

// Where a site's audience comes from (PagesSiteAccess.DecidedBy).
const (
	// PagesAccessDecidedBySite is the site's own setting.
	PagesAccessDecidedBySite = "site"
	// PagesAccessDecidedByVersion is the _access file of the version
	// production serves: the site has no setting of its own yet.
	PagesAccessDecidedByVersion = "version"
	// PagesAccessDecidedByDefault is the platform's default: the site has no
	// setting of its own yet and production serves no _access file.
	PagesAccessDecidedByDefault = "default"
	// PagesAccessDecidedByUnknown means the _access file of the version
	// production serves could not be read, so Mode is empty: the audience is
	// not known, which is not the same as public.
	PagesAccessDecidedByUnknown = "unknown"
)

// PagesSiteAccess is who can open a site, on every alias, and where that
// comes from.
type PagesSiteAccess struct {
	RawDocument `json:"-" yaml:"-"`
	// Mode is PagesAccessPublic, PagesAccessOrganisation or
	// PagesAccessPassword; empty when DecidedBy is PagesAccessDecidedByUnknown.
	Mode      string `json:"mode,omitempty" yaml:"mode,omitempty"`
	DecidedBy string `json:"decided_by,omitempty" yaml:"decided_by,omitempty"`
	// PreviewsOrganisationOnly keeps every alias but production to members of
	// the organisation whatever Mode says.
	PreviewsOrganisationOnly bool `json:"previews_organisation_only" yaml:"previews_organisation_only"`
	// Username is the user name a password-protected site is opened with.
	Username string `json:"username,omitempty" yaml:"username,omitempty"`
	// PasswordRotatedAt is when the password was last minted or chosen.
	PasswordRotatedAt string `json:"password_rotated_at,omitempty" yaml:"password_rotated_at,omitempty"`
	// AllowedNetworks is the site's own list of networks it opens from,
	// whatever Mode says; empty for anywhere the organisation's Pages rules
	// allow. Nil when the platform holds no site to networks of its own yet.
	AllowedNetworks *[]string `json:"allowed_networks,omitempty" yaml:"allowed_networks,omitempty"`
}

// PagesSiteAccessRequest sets who can open a site. Password, RotatePassword
// go with PagesAccessPassword only: with neither, Ankra mints a password for
// a site that has none and keeps the one it has otherwise. A nil
// PreviewsOrganisationOnly keeps the site's previews setting.
type PagesSiteAccessRequest struct {
	Mode                     string `json:"mode"`
	Password                 string `json:"password,omitempty"`
	RotatePassword           bool   `json:"rotate_password,omitempty"`
	PreviewsOrganisationOnly *bool  `json:"previews_organisation_only,omitempty"`
}

// PagesSiteAccessChange is a site's access after a change. Password is set
// only when Ankra minted one in this change; the platform never answers it
// again except through RevealPagesSitePassword.
type PagesSiteAccessChange struct {
	RawDocument              `json:"-" yaml:"-"`
	Mode                     string `json:"mode" yaml:"mode"`
	DecidedBy                string `json:"decided_by,omitempty" yaml:"decided_by,omitempty"`
	PreviewsOrganisationOnly bool   `json:"previews_organisation_only" yaml:"previews_organisation_only"`
	Username                 string `json:"username,omitempty" yaml:"username,omitempty"`
	PasswordRotatedAt        string `json:"password_rotated_at,omitempty" yaml:"password_rotated_at,omitempty"`
	Password                 string `json:"password,omitempty" yaml:"password,omitempty"`
	// AllowedNetworks is PagesSiteAccess's: a change of who opens the site
	// keeps the networks it opens from.
	AllowedNetworks *[]string `json:"allowed_networks,omitempty" yaml:"allowed_networks,omitempty"`
}

// Access answers the change as the site's access, without the password.
func (change PagesSiteAccessChange) Access() PagesSiteAccess {
	return PagesSiteAccess{Mode: change.Mode, DecidedBy: change.DecidedBy,
		PreviewsOrganisationOnly: change.PreviewsOrganisationOnly, Username: change.Username,
		PasswordRotatedAt: change.PasswordRotatedAt, AllowedNetworks: change.AllowedNetworks}
}

// PagesSitePassword is the credential that opens a password-protected site.
type PagesSitePassword struct {
	RawDocument       `json:"-" yaml:"-"`
	Username          string `json:"username" yaml:"username"`
	Password          string `json:"password" yaml:"password"`
	PasswordRotatedAt string `json:"password_rotated_at,omitempty" yaml:"password_rotated_at,omitempty"`
}

// PagesSiteList is the organisation's sites, oldest first.
type PagesSiteList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []PagesSite `json:"items" yaml:"items"`
}

// PagesAlias is one alias of a site and the deployment it serves.
type PagesAlias struct {
	Name         string `json:"name" yaml:"name"`
	DeploymentID string `json:"deployment_id" yaml:"deployment_id"`
	URL          string `json:"url" yaml:"url"`
	UpdatedAt    string `json:"updated_at" yaml:"updated_at"`
}

// PagesSiteDetail is a site with its aliases.
type PagesSiteDetail struct {
	RawDocument `json:"-" yaml:"-"`
	PagesSite   `yaml:",inline"`
	Aliases     []PagesAlias `json:"aliases" yaml:"aliases"`
}

// Alias answers the site's alias of that name and whether it has one.
func (detail PagesSiteDetail) Alias(name string) (PagesAlias, bool) {
	for _, alias := range detail.Aliases {
		if alias.Name == name {
			return alias, true
		}
	}
	return PagesAlias{}, false
}

// Deployment statuses. A deployment still uploading when its upload window
// closes answers expired: it can no longer be finalized.
const (
	PagesDeploymentUploading = "uploading"
	PagesDeploymentReady     = "ready"
	PagesDeploymentExpired   = "expired"
)

// PagesDefaultAlias is the alias a deployment goes live under when none is
// named: the site's own address.
const PagesDefaultAlias = "production"

// PagesDeployment is one immutable deployment of a site.
type PagesDeployment struct {
	RawDocument `json:"-" yaml:"-"`
	ID          string `json:"id" yaml:"id"`
	SiteID      string `json:"site_id" yaml:"site_id"`
	Status      string `json:"status" yaml:"status"`
	// Alias is the alias the deployment went live under, or goes live under
	// once it is finalized. Moving an alias later does not change it.
	Alias      string `json:"alias" yaml:"alias"`
	Source     string `json:"source" yaml:"source"`
	FileCount  int    `json:"file_count" yaml:"file_count"`
	TotalBytes int64  `json:"total_bytes" yaml:"total_bytes"`
	// URL is the alias's address once the deployment is ready; empty before,
	// and while the platform has no Pages domain configured.
	URL             string `json:"url" yaml:"url"`
	CreatedAt       string `json:"created_at" yaml:"created_at"`
	ReadyAt         string `json:"ready_at,omitempty" yaml:"ready_at,omitempty"`
	UploadExpiresAt string `json:"upload_expires_at,omitempty" yaml:"upload_expires_at,omitempty"`
	ErrorMessage    string `json:"error_message,omitempty" yaml:"error_message,omitempty"`
	// SiteAccess is who can open the site once this deployment is live. A
	// deploy that puts a version live answers it; nil on any other answer,
	// and on a platform older than site access settings.
	SiteAccess *PagesSiteAccess `json:"site_access,omitempty" yaml:"site_access,omitempty"`
	// Notices are sentences the platform has for the person deploying, such
	// as an _access file it ignored because the site has its own setting.
	Notices []string `json:"notices,omitempty" yaml:"notices,omitempty"`
	// UnpublishedExpiresAt is until when a deployment stored without going
	// live can be put behind an alias; empty on any other.
	UnpublishedExpiresAt string `json:"unpublished_expires_at,omitempty" yaml:"unpublished_expires_at,omitempty"`
	// Hold is why the deployment is held (PagesDeploymentHeld), or was before
	// it was released; nil on one never held.
	Hold *PagesHold `json:"hold,omitempty" yaml:"hold,omitempty"`
	// LinkCheck is what the deployment's own pages link to and load. The
	// deployments list sets it on a deployment the platform has read; nil
	// means nothing is known about its links, not that they all work.
	LinkCheck *PagesLinkCheck `json:"link_check,omitempty" yaml:"link_check,omitempty"`
}

// PagesLinkCheck is what the pages and stylesheets of a deployment link to and
// load, read from the files as they are stored.
type PagesLinkCheck struct {
	CheckedAt     string `json:"checked_at" yaml:"checked_at"`
	ReadFileCount int    `json:"read_file_count" yaml:"read_file_count"`
	// UnreadFileCount is how many pages and stylesheets were not read whole.
	// Only when it is 0 is what was found all there is.
	UnreadFileCount int `json:"unread_file_count" yaml:"unread_file_count"`
	BrokenLinkCount int `json:"broken_link_count" yaml:"broken_link_count"`
	// BrokenLinks are at most 50 of BrokenLinkCount.
	BrokenLinks      []PagesBrokenLink `json:"broken_links" yaml:"broken_links"`
	OutsideHostCount int               `json:"outside_host_count" yaml:"outside_host_count"`
	// OutsideHosts are at most 50 of OutsideHostCount.
	OutsideHosts []PagesOutsideHost `json:"outside_hosts" yaml:"outside_hosts"`
}

// PagesBrokenLink is a path of the site that its own files name and that
// answers no page or file.
type PagesBrokenLink struct {
	Path string `json:"path" yaml:"path"`
	// Page is the first file, by path, that names it.
	Page string `json:"page" yaml:"page"`
	// PageCount is how many files name it.
	PageCount int `json:"page_count" yaml:"page_count"`
}

// PagesOutsideHost is another host a deployment's pages load files from.
type PagesOutsideHost struct {
	Host string `json:"host" yaml:"host"`
	// Loads are the kinds of file: fonts, frames, images, media, scripts,
	// styles or other.
	Loads []string `json:"loads" yaml:"loads"`
}

// PagesDeploymentList is a site's newest deployments, newest first.
type PagesDeploymentList struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []PagesDeployment `json:"items" yaml:"items"`
	// NextCursor reads the next page; nil on the last one.
	NextCursor *string `json:"next_cursor,omitempty" yaml:"next_cursor,omitempty"`
}

// PagesManifestFile is one file a manifest deploy declares.
type PagesManifestFile struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

// PagesDeploymentRequest is a manifest deploy: every file of the site with
// its hash and size. The platform answers an upload for each file the
// organisation does not hold yet.
type PagesDeploymentRequest struct {
	Files  []PagesManifestFile `json:"files"`
	Alias  string              `json:"alias,omitempty"`
	Source string              `json:"source,omitempty"`
}

// PagesUpload is one file the platform still waits for: send exactly
// SizeBytes bytes with Method to URL before the upload window closes. The URL
// is the whole credential. Headers, when the platform sends any, are signed
// into the URL and must go with the upload.
type PagesUpload struct {
	SHA256    string            `json:"sha256" yaml:"sha256"`
	SizeBytes int64             `json:"size_bytes" yaml:"size_bytes"`
	Method    string            `json:"method" yaml:"method"`
	URL       string            `json:"url" yaml:"url"`
	Headers   map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
}

// PagesCreatedDeployment is a manifest deploy just recorded. Uploads is empty
// when the organisation already held every file, in which case the
// deployment is ready and live.
type PagesCreatedDeployment struct {
	Deployment PagesDeployment `json:"deployment" yaml:"deployment"`
	Uploads    []PagesUpload   `json:"uploads" yaml:"uploads"`
}

// PagesGitProviderGitHub is the one provider a site can deploy from today.
const PagesGitProviderGitHub = "github"

// PagesGitSource is the repository a site deploys from on every push: a push
// to ProductionBranch goes live in production, and with Previews on a push to
// any other branch, and a pull request from the same repository, deploys
// under an alias of its own. Every deploy runs as the member who connected it.
type PagesGitSource struct {
	RawDocument      `json:"-" yaml:"-"`
	SiteName         string `json:"site_name" yaml:"site_name"`
	Provider         string `json:"provider" yaml:"provider"`
	RepositoryOwner  string `json:"repository_owner" yaml:"repository_owner"`
	RepositoryName   string `json:"repository_name" yaml:"repository_name"`
	ProductionBranch string `json:"production_branch" yaml:"production_branch"`
	// RootDirectory is the directory of the repository the site is served
	// from, relative to its root; empty for the root itself.
	RootDirectory string `json:"root_directory" yaml:"root_directory"`
	Previews      bool   `json:"previews" yaml:"previews"`
	CreatedAt     string `json:"created_at" yaml:"created_at"`
	UpdatedAt     string `json:"updated_at" yaml:"updated_at"`
}

// PagesGitSourceRequest connects a repository to a site, or replaces the one
// it has. The platform stores the request whole: a nil Previews is stored as
// on, not as the setting the site had, so a caller changing one field sends
// the others as they are.
type PagesGitSourceRequest struct {
	Provider         string `json:"provider,omitempty"`
	RepositoryOwner  string `json:"repository_owner"`
	RepositoryName   string `json:"repository_name"`
	ProductionBranch string `json:"production_branch"`
	RootDirectory    string `json:"root_directory"`
	Previews         *bool  `json:"previews,omitempty"`
}

// PagesUsage is what the organisation holds in Ankra Pages against its
// limits, and what its sites served this month. The platform reads it from a
// read replica, so it can trail a change by the replication delay.
type PagesUsage struct {
	RawDocument          `json:"-" yaml:"-"`
	SitesUsed            int   `json:"sites_used" yaml:"sites_used"`
	SitesLimit           int   `json:"sites_limit" yaml:"sites_limit"`
	StoredBytesUsed      int64 `json:"stored_bytes_used" yaml:"stored_bytes_used"`
	StoredBytesLimit     int64 `json:"stored_bytes_limit" yaml:"stored_bytes_limit"`
	DeploymentBytesLimit int64 `json:"deployment_bytes_limit" yaml:"deployment_bytes_limit"`
	// TransferMonth is the first instant (UTC) of the month TransferBytes
	// counts.
	TransferMonth time.Time `json:"transfer_month" yaml:"transfer_month"`
	// TransferBytes is the bytes the organisation's sites served since
	// TransferMonth as the edges have reported them so far: a lower bound.
	// Nil when no edge can report transfer, which means not known, not zero.
	TransferBytes *int64 `json:"transfer_bytes" yaml:"transfer_bytes"`
	// TransferSitesLeftOut is how many sites are limited to named people,
	// whose bytes TransferBytes leaves out. 0 does not say that nothing is
	// left out: what a site served while it was limited stays out once it is
	// opened. Nil when TransferBytes is, and on a platform that counts every
	// site.
	TransferSitesLeftOut *int `json:"transfer_sites_left_out,omitempty" yaml:"transfer_sites_left_out,omitempty"`
	// SiteDomain is the domain sites are served under; empty while the
	// platform has none configured.
	SiteDomain string `json:"site_domain" yaml:"site_domain"`
}

// The platform's Pages error codes, the stable reason a caller branches on.
const (
	PagesCodeSiteNotFound    = "pages_site_not_found"
	PagesCodeSiteNameInvalid = "pages_site_name_invalid"
	PagesCodeSiteNameTaken   = "pages_site_name_taken"
	// PagesCodeSiteNameHeld refuses a name another organisation deleted a
	// site of within the hold period; PagesError.HeldUntil says until when.
	PagesCodeSiteNameHeld           = "pages_site_name_held"
	PagesCodeSiteLimitReached       = "pages_site_limit_reached"
	PagesCodeSiteTakenDown          = "pages_site_taken_down"
	PagesCodeAliasNameInvalid       = "pages_alias_name_invalid"
	PagesCodeManifestInvalid        = "pages_manifest_invalid"
	PagesCodeArchiveInvalid         = "pages_archive_invalid"
	PagesCodeArchiveTooLarge        = "pages_archive_too_large"
	PagesCodeDeploymentNotFound     = "pages_deployment_not_found"
	PagesCodeDeploymentNotUploading = "pages_deployment_not_uploading"
	PagesCodeDeploymentNotReady     = "pages_deployment_not_ready"
	PagesCodeUploadsMissing         = "pages_uploads_missing"
	PagesCodeStorageUnavailable     = "pages_storage_unavailable"
	PagesCodeStorageLimitReached    = "pages_storage_limit_reached"
	PagesCodeOpenUploadsLimit       = "pages_open_uploads_limit"
	PagesCodeInvalidRequest         = "pages_invalid_request"
	// The codes of the routes that connect a site to a Git repository.
	PagesCodeGitProviderUnsupported   = "pages_git_provider_unsupported"
	PagesCodeGitRepositoryInvalid     = "pages_git_repository_invalid"
	PagesCodeGitBranchInvalid         = "pages_git_branch_invalid"
	PagesCodeGitRootDirectoryInvalid  = "pages_git_root_directory_invalid"
	PagesCodeGitRepositoryNotReadable = "pages_git_repository_not_readable"
	PagesCodeGitNotConnected          = "pages_git_not_connected"
	PagesCodeGitProviderUnavailable   = "pages_git_provider_unavailable"
	PagesCodeGitConnectorNotPermitted = "pages_git_connector_not_permitted"
	PagesCodeAliasNotFound            = "pages_alias_not_found"
	PagesCodeAliasMoved               = "pages_alias_moved"
	PagesCodeNoEarlierDeployment      = "pages_alias_no_earlier_deployment"
	PagesCodeEarlierDeploymentGone    = "pages_alias_earlier_deployment_not_ready"
	// PagesCodeUsageOrganisationOnly refuses the usage read to a member or
	// token held to one project: the totals are the whole organisation's.
	PagesCodeUsageOrganisationOnly = "pages_usage_organisation_only"
	// The codes of the routes that set and reveal who can open a site.
	PagesCodeAccessModeInvalid        = "pages_access_mode_invalid"
	PagesCodePasswordInvalid          = "pages_password_invalid"
	PagesCodePipelineCredentialScope  = "pages_pipeline_credential_scope"
	PagesCodePasswordStoreUnavailable = "pages_password_store_unavailable"
	PagesCodeSiteNotPasswordProtected = "pages_site_not_password_protected"
	PagesCodePasswordNotRetrievable   = "pages_password_not_retrievable"
	// The codes of the routes that attach custom domains to a site.
	PagesCodeDomainInvalid      = "pages_domain_invalid"
	PagesCodeDomainNotFound     = "pages_domain_not_found"
	PagesCodeDomainClaimed      = "pages_domain_claimed"
	PagesCodeDomainTaken        = "pages_domain_taken"
	PagesCodeDomainLimitReached = "pages_domain_limit_reached"
	// PagesCodeDomainNotVerified is a verification that did not find every
	// record; PagesError.Missing says what, one sentence each. The hostname
	// stays pending.
	PagesCodeDomainNotVerified  = "pages_domain_not_verified"
	PagesCodeDomainLookupFailed = "pages_domain_lookup_failed"
	// PagesCodeDomainNotServing refuses to send visitors to a hostname that
	// does not serve the site.
	PagesCodeDomainNotServing = "pages_domain_not_serving"
	// PagesCodePrimaryDomainUnavailable is this client's own code for a
	// platform without the route that chooses the primary custom domain.
	PagesCodePrimaryDomainUnavailable = "pages_primary_domain_unavailable"
	// PagesCodeCustomDomainsUnavailable is the platform's own answer while
	// it has custom domains switched off, and the CLI's for a platform with
	// no custom domain routes at all.
	PagesCodeCustomDomainsUnavailable = "pages_custom_domains_unavailable"
	// PagesCodeNotAvailable is the CLI's own code for a 404 that carries no
	// Pages code: the platform answering has no Pages routes at all.
	PagesCodeNotAvailable = "pages_not_available"
	// PagesCodeAccessNotAvailable is the CLI's own code for a platform that
	// has Pages but not site access settings: its access routes answer 404
	// without a Pages code, or 405.
	PagesCodeAccessNotAvailable = "pages_access_not_available"
	// PagesCodeNetworksInvalid refuses a site's own networks: an entry that is
	// no network, or a list that lets nobody in.
	PagesCodeNetworksInvalid = "pages_networks_invalid"
	// PagesCodeNetworksNotAvailable is the CLI's own code for a platform that
	// has no networks of a site's own.
	PagesCodeNetworksNotAvailable = "pages_networks_not_available"
)

// PagesError is a refusal from the Pages routes with the platform's code and
// sentence.
type PagesError struct {
	StatusCode int
	Code       string
	Message    string
	// MissingSHA256 lists, on PagesCodeUploadsMissing, the hashes the
	// platform still waits for.
	MissingSHA256 []string
	// Missing says, on PagesCodeDomainNotVerified, what the check did not
	// find, one sentence each.
	Missing []string
	// HeldUntil is, on PagesCodeSiteNameHeld, when the name is free to every
	// organisation again; zero when the platform did not say.
	HeldUntil time.Time
	// Refusals lists, on a share the platform refused, why each subject was
	// refused; nothing of the share was written.
	Refusals []PagesGrantRefusal
	// Document is the refusal as the platform answered it, for structured
	// output; nil for a refusal the CLI made up.
	Document json.RawMessage
}

func (pagesError *PagesError) Error() string {
	switch {
	case pagesError.Message != "":
		return pagesError.Message
	case pagesError.Code != "":
		return pagesError.Code
	}
	return fmt.Sprintf("Ankra Pages request failed with status %d", pagesError.StatusCode)
}

// IsPagesError reports whether err is a Pages refusal with the code.
func IsPagesError(err error, code string) bool {
	pagesError, isPagesError := AsPagesError(err)
	return isPagesError && pagesError.Code == code
}

// AsPagesError unwraps a Pages refusal from err.
func AsPagesError(err error) (*PagesError, bool) {
	var pagesError *PagesError
	if errors.As(err, &pagesError) {
		return pagesError, true
	}
	return nil, false
}

const pagesSitesPath = "/api/v1/org/pages/sites"

const pagesUsagePath = "/api/v1/org/pages/usage"

// pagesSource is the deployment source the platform records for the CLI.
const pagesSource = "cli"

// pagesRequestTimeout bounds one Pages request. A one-request deploy stores
// every file before it answers and a finalize checks every upload, so the
// Pages lane has no response-header deadline; this is the bound instead.
const pagesRequestTimeout = 5 * time.Minute

// newPagesHTTPClient is the lane every Pages API request rides: the shared
// client's chain (path check, scope headers, token-expiry warning, retries of
// idempotent reads) over a transport of its own with no response-header
// deadline, kept for the client's lifetime so a deploy's requests share one
// connection.
func (c *Client) newPagesHTTPClient() *http.Client {
	return &http.Client{
		Timeout: pagesRequestTimeout,
		Transport: &scopeOverrideTransport{
			base: &tokenExpiryTransport{
				base:    &retryTransport{base: &http.Transport{}},
				warning: c.tokenExpiryWarning,
			},
			orgID:               &c.orgOverride,
			projectID:           &c.projectOverride,
			baseURL:             &c.BaseURL,
			projectScopeWarning: c.projectScopeWarning,
		},
	}
}

// pagesHTTPClient answers the Pages lane, or the shared client for a Client
// not built by New.
func (c *Client) pagesHTTPClient() *http.Client {
	if c.pagesHTTP != nil {
		return c.pagesHTTP
	}
	return c.HTTP
}

func (c *Client) pagesSiteURL(siteName string) string {
	return c.BaseURL + pagesSitesPath + "/" + neturl.PathEscape(siteName)
}

// ListPagesSites answers the organisation's sites.
func (c *Client) ListPagesSites(ctx context.Context) (*PagesSiteList, error) {
	var out PagesSiteList
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.BaseURL+pagesSitesPath, nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// GetPagesUsage answers the organisation's Pages usage against its limits. A
// caller held to one project is refused with PagesCodeUsageOrganisationOnly.
func (c *Client) GetPagesUsage(ctx context.Context) (*PagesUsage, error) {
	var out PagesUsage
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.BaseURL+pagesUsagePath, nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// CreatePagesSite creates a site. A name another live site holds, in any
// organisation, is PagesCodeSiteNameTaken; a name another organisation
// deleted a site of within the hold period is PagesCodeSiteNameHeld, with
// PagesError.HeldUntil.
func (c *Client) CreatePagesSite(ctx context.Context, name string) (*PagesSite, error) {
	var out PagesSite
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.BaseURL+pagesSitesPath,
		map[string]string{"name": name}, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// GetPagesSite answers the site with its aliases. Its Access keeps the
// platform's own access document, for structured output.
func (c *Client) GetPagesSite(ctx context.Context, siteName string) (*PagesSiteDetail, error) {
	var out PagesSiteDetail
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesSiteURL(siteName), nil, &out); requestError != nil {
		return nil, requestError
	}
	if out.Access != nil {
		var fields map[string]json.RawMessage
		if json.Unmarshal(out.RawJSON(), &fields) == nil && len(fields["access"]) > 0 {
			out.Access.keepRawJSON(fields["access"])
		}
	}
	return &out, nil
}

// SetPagesSiteAccess sets who can open the site, on every alias. The answer
// carries a password only when Ankra minted one in this change. A platform
// without site access settings is a PagesError with
// PagesCodeAccessNotAvailable.
func (c *Client) SetPagesSiteAccess(ctx context.Context, siteName string,
	request PagesSiteAccessRequest) (*PagesSiteAccessChange, error) {
	var out PagesSiteAccessChange
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.pagesSiteURL(siteName)+"/access", request,
		&out); requestError != nil {
		return nil, unknownOutcome(pagesAccessRouteError(requestError), "set the access of site "+siteName,
			"ankra pages access "+siteName, "replace a password Ankra minted in the first call")
	}
	return &out, nil
}

// SetPagesSiteNetworks sets the networks the site opens from, as a whole
// list, at every alias; an empty list clears it. A platform without them is a
// PagesError with PagesCodeNetworksNotAvailable.
func (c *Client) SetPagesSiteNetworks(ctx context.Context, siteName string, networks []string) (*PagesSiteAccess, error) {
	if networks == nil {
		networks = []string{}
	}
	var out PagesSiteAccess
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.pagesSiteURL(siteName)+"/networks",
		map[string][]string{"allowed_networks": networks}, &out); requestError != nil {
		if refusal, isRefusal := AsPagesError(pagesAccessRouteError(requestError)); isRefusal && refusal.Code == PagesCodeAccessNotAvailable {
			return nil, &PagesError{StatusCode: refusal.StatusCode, Code: PagesCodeNetworksNotAvailable,
				Message: "This Ankra platform cannot hold a Pages site to networks of its own yet."}
		}
		return nil, unknownOutcome(requestError, "set the networks of site "+siteName, "ankra pages networks "+siteName,
			"replace a list somebody else set in between")
	}
	return &out, nil
}

// RevealPagesSitePassword answers the password that opens a
// password-protected site, as Ankra keeps it.
func (c *Client) RevealPagesSitePassword(ctx context.Context, siteName string) (*PagesSitePassword, error) {
	var out PagesSitePassword
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/access/password/reveal", nil,
		&out); requestError != nil {
		return nil, pagesAccessRouteError(requestError)
	}
	return &out, nil
}

// pagesAccessRouteError tells a platform without the access routes from one
// that refused the request: such a platform answers 404 without a Pages code
// (which reads as no Pages at all) or 405, never a Pages refusal.
func pagesAccessRouteError(requestError error) error {
	var unexpected *UnexpectedResponseError
	isMethodNotAllowed := errors.As(requestError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed
	if IsPagesError(requestError, PagesCodeNotAvailable) || isMethodNotAllowed {
		statusCode := http.StatusNotFound
		if isMethodNotAllowed {
			statusCode = http.StatusMethodNotAllowed
		}
		return &PagesError{StatusCode: statusCode, Code: PagesCodeAccessNotAvailable,
			Message: "This Ankra platform cannot set who can open a Pages site yet."}
	}
	return requestError
}

// DeletePagesSite deletes the site: it stops being served, and its name stays
// the organisation's for the hold period before any other may take it.
func (c *Client) DeletePagesSite(ctx context.Context, siteName string) error {
	return c.doPagesJSON(ctx, http.MethodDelete, c.pagesSiteURL(siteName), nil, nil)
}

// ListPagesDeployments answers the site's newest deployments, newest first.
// A limit of 0 is the platform's default page size.
func (c *Client) ListPagesDeployments(ctx context.Context, siteName string, limit int) (*PagesDeploymentList, error) {
	return c.listPagesDeployments(ctx, siteName, limit, "")
}

// The pages FindPagesDeployment reads at most, and how many deployments each
// holds: the platform's largest page.
const (
	pagesFindPageLimit = 100
	pagesFindPageSize  = 100
)

// FindPagesDeployment answers one deployment as the site's list has it,
// however old it is, and nil when the site has no such deployment. A site
// with more deployments than it reads is an error, never a nil.
func (c *Client) FindPagesDeployment(ctx context.Context, siteName string, deploymentID string) (*PagesDeployment, error) {
	cursor := ""
	for range pagesFindPageLimit {
		list, listError := c.listPagesDeployments(ctx, siteName, pagesFindPageSize, cursor)
		if listError != nil {
			return nil, listError
		}
		for index := range list.Items {
			if strings.EqualFold(list.Items[index].ID, deploymentID) {
				return &list.Items[index], nil
			}
		}
		if list.NextCursor == nil || *list.NextCursor == "" {
			return nil, nil
		}
		cursor = *list.NextCursor
	}
	return nil, fmt.Errorf("deployment %s is not among the newest %d of the site, and older ones were not read",
		deploymentID, pagesFindPageLimit*pagesFindPageSize)
}

func (c *Client) listPagesDeployments(ctx context.Context, siteName string, limit int, cursor string) (*PagesDeploymentList,
	error) {
	query := neturl.Values{}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	target := c.pagesSiteURL(siteName) + "/deployments"
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var out PagesDeploymentList
	if requestError := c.doPagesJSON(ctx, http.MethodGet, target, nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// DeployPagesArchive deploys the site from one tar archive, gzipped or not,
// in one request: the platform stores the files and puts the deployment live
// under the alias (production when empty) before it answers. The platform
// tells the two apart by the gzip magic bytes, not by Content-Type, which
// only labels the body; the CLI's deploy always sends a gzipped tar, and a
// plain one stays accepted here because the API accepts it.
func (c *Client) DeployPagesArchive(ctx context.Context, siteName string, alias string, archive []byte) (*PagesDeployment, error) {
	query := neturl.Values{}
	query.Set("source", pagesSource)
	if alias != "" {
		query.Set("alias", alias)
	}
	target := c.pagesSiteURL(siteName) + "/deploy?" + query.Encode()
	contentType := "application/x-tar"
	if len(archive) >= 2 && archive[0] == 0x1f && archive[1] == 0x8b {
		contentType = "application/gzip"
	}
	body, requestError := c.doPagesRequest(ctx, http.MethodPost, target, archive, contentType)
	if requestError != nil {
		return nil, unknownOutcome(requestError, "deploy site "+siteName,
			"ankra pages deployments "+siteName, "make a second, identical deployment")
	}
	var out PagesDeployment
	if decodeError := decodeKeepingRawDocument(body, &out); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	return &out, nil
}

// CreatePagesDeployment records a manifest deploy and answers the uploads
// the platform still waits for. The CLI always records itself as the
// source.
func (c *Client) CreatePagesDeployment(ctx context.Context, siteName string, request PagesDeploymentRequest) (*PagesCreatedDeployment, error) {
	if request.Source == "" {
		request.Source = pagesSource
	}
	var out PagesCreatedDeployment
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/deployments", request,
		&out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// FinalizePagesDeployment checks the deployment's uploads arrived and puts it
// live. Uploads still missing answer a PagesError with PagesCodeUploadsMissing
// and their hashes; finalizing a deployment that is already ready answers it
// as it is.
func (c *Client) FinalizePagesDeployment(ctx context.Context, siteName string, deploymentID string) (*PagesDeployment, error) {
	var out PagesDeployment
	target := c.pagesSiteURL(siteName) + "/deployments/" + neturl.PathEscape(deploymentID) + "/finalize"
	if requestError := c.doPagesJSON(ctx, http.MethodPost, target, nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// SetPagesAlias points an alias of the site at one of its ready deployments:
// a rollback, or a preview promoted to production.
func (c *Client) SetPagesAlias(ctx context.Context, siteName string, alias string, deploymentID string) (*PagesDeployment, error) {
	var out PagesDeployment
	target := c.pagesSiteURL(siteName) + "/aliases/" + neturl.PathEscape(alias)
	if requestError := c.doPagesJSON(ctx, http.MethodPut, target, map[string]string{"deployment_id": deploymentID},
		&out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// GetPagesGitSource answers the repository the site deploys from. A site
// that deploys from none is a PagesError with PagesCodeGitNotConnected.
func (c *Client) GetPagesGitSource(ctx context.Context, siteName string) (*PagesGitSource, error) {
	var out PagesGitSource
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesSiteURL(siteName)+"/git", nil, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// RollbackPagesAlias undoes the alias's last move: the platform returns it to
// the deployment it served before that move and records the rollback as a
// move, so a second rollback undoes the first. expectedDeploymentID, when
// set, is the deployment the caller saw the alias serve; an alias that has
// moved since is refused with PagesCodeAliasMoved rather than undone.
func (c *Client) RollbackPagesAlias(ctx context.Context, siteName string, alias string,
	expectedDeploymentID string) (*PagesDeployment, error) {
	var out PagesDeployment
	target := c.pagesSiteURL(siteName) + "/aliases/" + neturl.PathEscape(alias) + "/rollback"
	var requestBody any
	if expectedDeploymentID != "" {
		requestBody = map[string]string{"expected_deployment_id": expectedDeploymentID}
	}
	if requestError := c.doPagesJSON(ctx, http.MethodPost, target, requestBody, &out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// ConnectPagesGitSource connects the repository to the site, or replaces the
// one it has. Every deploy from it runs as the caller, so the platform
// refuses a credential that names no member.
func (c *Client) ConnectPagesGitSource(ctx context.Context, siteName string, request PagesGitSourceRequest) (*PagesGitSource, error) {
	var out PagesGitSource
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.pagesSiteURL(siteName)+"/git", request,
		&out); requestError != nil {
		return nil, requestError
	}
	return &out, nil
}

// DisconnectPagesGitSource stops the site deploying from its repository. Its
// deployments and aliases stay.
func (c *Client) DisconnectPagesGitSource(ctx context.Context, siteName string) error {
	return c.doPagesJSON(ctx, http.MethodDelete, c.pagesSiteURL(siteName)+"/git", nil, nil)
}

// doPagesJSON sends an optional JSON body and decodes an optional answer.
func (c *Client) doPagesJSON(ctx context.Context, method string, target string, requestBody any, out any) error {
	var payload []byte
	if requestBody != nil {
		var marshalError error
		payload, marshalError = json.Marshal(requestBody)
		if marshalError != nil {
			return fmt.Errorf("marshal request: %w", marshalError)
		}
	}
	body, requestError := c.doPagesRequest(ctx, method, target, payload, "application/json")
	if requestError != nil {
		return requestError
	}
	if out == nil {
		return nil
	}
	if decodeError := decodeKeepingRawDocument(body, out); decodeError != nil {
		return fmt.Errorf("parse response: %w", decodeError)
	}
	return nil
}

// doPagesRequest sends one request on the Pages lane and maps a refusal to
// ErrUnauthorized, a PermissionDeniedError or a PagesError.
func (c *Client) doPagesRequest(ctx context.Context, method string, target string, payload []byte,
	contentType string) ([]byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}
	request, requestError := http.NewRequestWithContext(ctx, method, target, bodyReader)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	if payload != nil {
		request.Header.Set("Content-Type", contentType)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.Token)

	response, sendError := c.pagesHTTPClient().Do(request)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)
	responseBody, readError := readResponseBody(response)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return responseBody, nil
	}
	return nil, pagesErrorFromResponse(response.StatusCode, responseBody)
}

// pagesErrorFromResponse classifies a non-2xx answer. A 404 without a Pages
// code is a platform with no Pages routes, not a missing site.
func pagesErrorFromResponse(statusCode int, body []byte) error {
	code, message := canvasErrorFromBody(body)
	isPagesCode := strings.HasPrefix(code, "pages_")
	switch {
	case statusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case statusCode == http.StatusForbidden && !isPagesCode:
		if code == "permission_denied" || (code == "" && message == "") {
			return &PermissionDeniedError{}
		}
		if message == "" {
			message = code
		}
		return &PermissionDeniedError{Detail: message}
	case statusCode == http.StatusNotFound && !isPagesCode:
		return &PagesError{StatusCode: statusCode, Code: PagesCodeNotAvailable,
			Message: "Ankra Pages is not available on this Ankra platform."}
	case isPagesCode:
		var details struct {
			MissingSHA256 []string            `json:"missing_sha256"`
			Missing       []string            `json:"missing"`
			HeldUntil     time.Time           `json:"held_until"`
			Refusals      []PagesGrantRefusal `json:"refusals"`
		}
		_ = json.Unmarshal(body, &details)
		var document json.RawMessage
		if json.Valid(body) {
			document = append(json.RawMessage(nil), body...)
		}
		return &PagesError{StatusCode: statusCode, Code: code, Message: message, MissingSHA256: details.MissingSHA256,
			Missing: details.Missing, HeldUntil: details.HeldUntil, Refusals: details.Refusals, Document: document}
	}
	return newUnexpectedResponseError("Ankra Pages request failed", statusCode, truncateForError(body, 500))
}

// pagesUploadTimeout bounds one presigned upload; a file is at most 25 MiB.
const pagesUploadTimeout = 5 * time.Minute

// PagesUploader sends deployment files straight to the object store through
// the presigned URLs a manifest deploy answers. One uploader's HTTP client is
// shared by every upload of a deploy, so parallel uploads reuse connections.
type PagesUploader struct {
	httpClient *http.Client
}

// NewPagesUploader builds an uploader for concurrent uploads. The URLs are
// the whole credential, so it never sends the bearer token or an Ankra
// header: it is a plain transport, not the API client's. It opens at most
// concurrency connections to one store host and keeps every one alive
// between files, so a deploy pays for each TLS handshake once rather than
// once per file, and an upload past that many waits for a connection instead
// of opening another.
func NewPagesUploader(concurrency int) *PagesUploader {
	if concurrency < 1 {
		concurrency = 1
	}
	return &PagesUploader{httpClient: &http.Client{
		Timeout: pagesUploadTimeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			ForceAttemptHTTP2:   true,
			MaxConnsPerHost:     concurrency,
			MaxIdleConnsPerHost: concurrency,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
		},
	}}
}

// UploadPagesFile sends body as the upload describes it, with its exact
// length. A transport failure or a 5xx is retried from the start of the
// body; a refusal is final.
func (uploader *PagesUploader) UploadPagesFile(ctx context.Context, upload PagesUpload, body io.ReadSeeker) error {
	method := upload.Method
	if method == "" {
		method = http.MethodPut
	}
	_, putError := putPresigned(ctx, uploader.httpClient, method, upload.URL, body, upload.SizeBytes, upload.Headers)
	return putError
}
