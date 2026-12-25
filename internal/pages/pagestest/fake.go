// Package pagestest is an in-memory fake of the Ankra Pages API
// (cluster go/internal/pagesitesapi, openapi.json /api/v1/org/pages/...) and
// of the object store its presigned uploads point at, for tests that drive
// the real client against it. It answers the platform's shapes and codes,
// and records every request and every protocol mistake a client makes (a
// bearer token sent to the storage host, an upload whose bytes do not hash to
// its name).
package pagestest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ankra/internal/client"
)

// Token is the bearer token the fake accepts.
const Token = "pages-test-token"

// Domain is the Pages domain site URLs are built under.
const Domain = "pages.example"

const sitesPrefix = "/api/v1/org/pages/sites"

const usagePath = "/api/v1/org/pages/usage"

// The limits the fake answers on the usage route: the platform's defaults.
const (
	SitesLimit           = 25
	StoredBytesLimit     = int64(10 << 30)
	DeploymentBytesLimit = int64(1 << 30)
)

// TransferMonth is the month the fake's usage counts transfer in: its clock
// runs in December 2026.
var TransferMonth = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// Server is the fake. Its methods are safe to call while a client runs.
type Server struct {
	URL    string
	server *httptest.Server
	// mutex guards every field below.
	mutex         sync.Mutex
	sites         map[string]*fakeSite
	blobs         map[string]int64
	deployments   []*fakeDeployment
	lostUploads   map[string]int
	takenByOthers map[string]bool
	requests      []string
	uploads       []string
	violations    []string
	sequence      int
	gitSources    map[string]client.PagesGitSource
	unreadable    map[string]bool
	gitBodies     []map[string]any
	// transferBytes is what the edges reported served this month; nil while
	// no edge reports, as the platform answers it.
	transferBytes *int64
	// isConfinedToProject makes the caller one held to a project, whom the
	// usage route refuses.
	isConfinedToProject bool
	// uploadsInFlight and peakUploads count the uploads the store is
	// handling now and the most it handled at once.
	uploadsInFlight int
	peakUploads     int
	// uploadGate, while set, holds every upload until holdUploadsUntil are
	// in flight at once.
	uploadGate       chan struct{}
	holdUploadsUntil int
	// lacksSiteAccess makes the fake a platform older than site access
	// settings: no access fields, and no access routes.
	lacksSiteAccess bool
	// lacksSiteNetworks makes the fake a platform older than networks of a
	// site's own.
	lacksSiteNetworks bool
	// lacksSiteHeaders makes the fake a platform older than settings for what
	// browsers and search engines are told of a site.
	lacksSiteHeaders bool
	// headerChanges is the body of every change of a site's headers, as sent.
	headerChanges []string
	// accessBodies is every access request body, decoded as sent.
	accessBodies []map[string]any
	// mintedPasswords counts the passwords the fake minted.
	mintedPasswords int
	// siteTransfers is what each site served this month and last; a site
	// with none answers transfer null, as an unmetered platform does.
	siteTransfers map[string]client.PagesSiteTransfer
	// traffic is the visits the fake counted (traffic.go).
	traffic trafficState
	// heldNames is the names another organisation deleted a site of, with
	// when each is free again.
	heldNames map[string]time.Time
	// customDomainsEnabled switches adding and verifying hostnames on, as
	// PAGES_CUSTOM_DOMAINS_ENABLED does; reportsDomainsSwitch makes the list
	// say so in its enabled field.
	customDomainsEnabled bool
	reportsDomainsSwitch bool
	// lacksDomainRoutes makes the fake a platform with no custom domain
	// routes at all.
	lacksDomainRoutes bool
	// domains is each site's hostnames, in the order they were claimed.
	domains map[string][]*fakeDomain
	// publishedRecords is the hostnames whose TXT and routing records are in
	// place.
	publishedRecords map[string]bool
	// domainBodies is every add request body, decoded as sent.
	domainBodies []map[string]any
	// sharing is the organisation's sharing state: grants, members, roles,
	// projects and the Pages rules (sharing.go).
	sharing sharingState
	// deployFindings, while set, holds every deploy over them.
	deployFindings []client.PagesFinding
}

// fakeDomain is one hostname a site claims.
type fakeDomain struct {
	hostname     string
	created      time.Time
	verified     *time.Time
	lastChecked  *time.Time
	checkMessage string
	// answered is what the platform answers of the hostname beside its
	// status (state, certificate_problem, next_check_at), as a test set it.
	answered  map[string]any
	isPrimary bool
}

// The missing-record sentences a verification answers, as the platform words
// them.
const (
	MissingTXTFormat     = "No TXT record _ankra-pages.%s with the value %s was found."
	MissingRoutingFormat = "%s does not resolve. Point it at %s with a CNAME record."
)

// DefaultAccess is the audience the fake gives a site with no setting of its
// own: the managed edge's default.
const DefaultAccess = client.PagesAccessOrganisation

// PasswordUsername is the user name every password-protected site answers.
const PasswordUsername = "ankra"

// IgnoredAccessFileNotice is the notice a live deploy answers when it
// carried an _access file the site's own setting overrides.
const IgnoredAccessFileNotice = "The deployment's _access file was ignored: the site has its own access setting. Change it with the site's access setting."

// uploadHoldTimeout is how long HoldUploadsUntil waits for a client that
// never sends that many uploads together before it lets them through.
const uploadHoldTimeout = 10 * time.Second

type fakeSite struct {
	id      string
	name    string
	aliases map[string]string
	// moves is each alias's recorded moves, oldest first, as the platform
	// keeps them for a rollback.
	moves   map[string][]aliasMove
	created time.Time
	// access is the site's own setting; nil while it has none, when the
	// platform default (or unknownAccess) decides.
	access *siteAccess
	// unknownAccess makes a site with no setting of its own answer that its
	// production version's _access file could not be read.
	unknownAccess bool
	// networks is the site's own list of networks it opens from.
	networks []string
	// headers is what browsers and search engines are told of the site; nil
	// for a site nobody changed.
	headers *client.PagesSiteHeaders
}

// siteAccess is a site's own access setting.
type siteAccess struct {
	mode                     string
	previewsOrganisationOnly bool
	password                 string
	passwordRotatedAt        time.Time
}

// AccessState is a site's access as the fake holds it.
type AccessState struct {
	// HasOwnSetting is false while the platform default decides.
	HasOwnSetting            bool
	Mode                     string
	PreviewsOrganisationOnly bool
	Password                 string
}

// aliasMove is one move of an alias: the deployment it served before (empty
// for the move that created it) and the one it serves after.
type aliasMove struct {
	from string
	to   string
}

// moveAlias points the alias at the deployment and records the move, the one
// way every write here moves an alias; serving it already moves nothing.
func (site *fakeSite) moveAlias(alias string, deploymentID string) {
	served := site.aliases[alias]
	if served == deploymentID {
		return
	}
	site.aliases[alias] = deploymentID
	if site.moves == nil {
		site.moves = map[string][]aliasMove{}
	}
	site.moves[alias] = append(site.moves[alias], aliasMove{from: served, to: deploymentID})
}

type fakeDeployment struct {
	id       string
	siteName string
	alias    string
	status   string
	source   string
	files    []client.PagesManifestFile
	missing  map[string]int64
	created  time.Time
	// findings are what the deployment is, or was, held over.
	findings []client.PagesFinding
	// isStoredOnly is a deployment released without going live.
	isStoredOnly bool
	// linkCheck is what its pages link to; nil on one nothing has read.
	linkCheck *client.PagesLinkCheck
}

// New starts a fake, closed when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	fake := &Server{sites: map[string]*fakeSite{}, blobs: map[string]int64{}, lostUploads: map[string]int{},
		takenByOthers: map[string]bool{}, gitSources: map[string]client.PagesGitSource{}, unreadable: map[string]bool{},
		siteTransfers: map[string]client.PagesSiteTransfer{}, heldNames: map[string]time.Time{},
		domains: map[string][]*fakeDomain{}, publishedRecords: map[string]bool{}}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.serve))
	fake.URL = fake.server.URL
	t.Cleanup(fake.server.Close)
	return fake
}

// AddSite creates a site of the test's organisation.
func (fake *Server) AddSite(name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.addSiteLocked(name)
}

// SetAccess gives the site its own access setting, with password as its
// password in password mode.
func (fake *Server) SetAccess(siteName string, mode string, previewsOrganisationOnly bool, password string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	access := &siteAccess{mode: mode, previewsOrganisationOnly: previewsOrganisationOnly}
	if mode == client.PagesAccessPassword {
		access.password, access.passwordRotatedAt = password, fake.clockLocked()
	}
	fake.sites[siteName].access = access
}

// MakeAccessUnknown makes a site with no setting of its own answer that its
// production version's _access file could not be read.
func (fake *Server) MakeAccessUnknown(siteName string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sites[siteName].unknownAccess = true
}

// Access answers the site's access as the fake holds it.
func (fake *Server) Access(siteName string) AccessState {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	site, exists := fake.sites[siteName]
	if !exists || site.access == nil {
		return AccessState{Mode: DefaultAccess}
	}
	return AccessState{HasOwnSetting: true, Mode: site.access.mode,
		PreviewsOrganisationOnly: site.access.previewsOrganisationOnly, Password: site.access.password}
}

// AccessBodies answers every access request body, decoded as sent, so a test
// can tell a field left out from one sent empty.
func (fake *Server) AccessBodies() []map[string]any {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]map[string]any(nil), fake.accessBodies...)
}

// LackSiteNetworks makes the fake a platform older than networks of a site's
// own: no access document names them, and the route answers 404 without a
// Pages code.
func (fake *Server) LackSiteNetworks() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lacksSiteNetworks = true
}

// SiteNetworks answers the site's own networks as the fake holds them.
func (fake *Server) SiteNetworks(siteName string) []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]string{}, fake.sites[siteName].networks...)
}

// SetSiteNetworks gives the site networks of its own.
func (fake *Server) SetSiteNetworks(siteName string, networks ...string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sites[siteName].networks = networks
}

// LackSiteHeaders makes the fake a platform older than settings for what
// browsers and search engines are told of a site: its headers routes answer 404
// without a Pages code.
func (fake *Server) LackSiteHeaders() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lacksSiteHeaders = true
}

// SetSiteHeaders gives the site the headers the fake answers.
func (fake *Server) SetSiteHeaders(siteName string, headers client.PagesSiteHeaders) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sites[siteName].headers = &headers
}

// HeaderChanges answers the body of every change of a site's headers, in order.
func (fake *Server) HeaderChanges() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]string(nil), fake.headerChanges...)
}

// siteHeaders reads the site's headers, or changes the settings a PUT names as
// cluster SetSiteHeaders does: a setting left out is kept, and a body that
// names none is refused.
func (fake *Server) siteHeaders(writer http.ResponseWriter, request *http.Request, siteName string) {
	var body struct {
		IsIndexingAllowed *bool `json:"is_indexing_allowed"`
		IsFramingAllowed  *bool `json:"is_framing_allowed"`
	}
	if request.Method == http.MethodPut {
		content, _ := io.ReadAll(request.Body)
		fake.headerChanges = append(fake.headerChanges, strings.TrimSpace(string(content)))
		decodeError := json.Unmarshal(content, &body)
		if decodeError != nil || (body.IsIndexingAllowed == nil && body.IsFramingAllowed == nil) {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest,
				"Send is_indexing_allowed, is_framing_allowed, or both.", nil)
			return
		}
	}
	fake.withSite(writer, siteName, func(site *fakeSite) {
		if site.headers == nil {
			site.headers = &client.PagesSiteHeaders{IsIndexingAllowed: true, IndexingBlockedBy: []string{},
				LiveVersion: client.PagesLiveVersionHeaders{State: client.PagesLiveHeadersNone, Headers: []client.PagesFileHeader{}}}
		}
		if body.IsIndexingAllowed != nil {
			site.headers.IsIndexingAllowed = *body.IsIndexingAllowed
			site.headers.IndexingBlockedBy = []string{}
			if !*body.IsIndexingAllowed {
				site.headers.IndexingBlockedBy = []string{client.PagesIndexingBlockedBySite}
			}
		}
		if body.IsFramingAllowed != nil {
			site.headers.IsFramingAllowed = *body.IsFramingAllowed
		}
		writeJSON(writer, http.StatusOK, site.headers)
	})
}

// setNetworks sets the site's own networks as cluster SetSiteNetworks does:
// an address is a network of one, bits past the prefix are refused, and so is
// a list that shares no address with the organisation's networks rule.
func (fake *Server) setNetworks(writer http.ResponseWriter, request *http.Request, siteName string) {
	var body struct {
		AllowedNetworks *[]string `json:"allowed_networks"`
	}
	if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil || body.AllowedNetworks == nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest,
			"allowed_networks is required: the networks the site opens from, or an empty list for anywhere.", nil)
		return
	}
	networks := []string{}
	for _, entry := range *body.AllowedNetworks {
		network, parseError := parseNetwork(entry)
		if parseError != nil {
			writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeNetworksInvalid, parseError.Error(), nil)
			return
		}
		networks = append(networks, network.String())
	}
	fake.withSite(writer, siteName, func(site *fakeSite) {
		if !shareAnAddress(networks, fake.rulesLocked().Networks) {
			writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeNetworksInvalid,
				"No address is in both this list and your organisation's networks, so nobody could open the site.", nil)
			return
		}
		site.networks = networks
		writeJSON(writer, http.StatusOK, fake.accessView(site))
	})
}

func parseNetwork(entry string) (netip.Prefix, error) {
	if address, addressError := netip.ParseAddr(entry); addressError == nil {
		return netip.PrefixFrom(address, address.BitLen()), nil
	}
	network, networkError := netip.ParsePrefix(entry)
	if networkError != nil || network != network.Masked() {
		return netip.Prefix{}, fmt.Errorf("allowed_networks: %q is not a network such as 203.0.113.0/24", entry)
	}
	return network, nil
}

// shareAnAddress reports whether two lists of networks have an address in
// common; an empty list is everywhere.
func shareAnAddress(some []string, others []string) bool {
	if len(some) == 0 || len(others) == 0 {
		return true
	}
	for _, one := range some {
		for _, other := range others {
			if netip.MustParsePrefix(one).Overlaps(netip.MustParsePrefix(other)) {
				return true
			}
		}
	}
	return false
}

// LackSiteAccess makes the fake a platform older than site access settings:
// sites and deploys answer no access fields, and the access routes answer
// 404 without a Pages code.
func (fake *Server) LackSiteAccess() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lacksSiteAccess = true
}

// TakeName makes a site name held by another organisation.
func (fake *Server) TakeName(name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.takenByOthers[name] = true
}

// ReportTransfer makes the edges have reported bytes served this month.
func (fake *Server) ReportTransfer(bytes int64) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.transferBytes = &bytes
}

// SetSiteTransfer makes the edges have reported the bytes the site served
// this month and last.
func (fake *Server) SetSiteTransfer(siteName string, thisMonth int64, lastMonth int64) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.siteTransfers[siteName] = client.PagesSiteTransfer{Month: TransferMonth, BytesServed: thisMonth,
		PreviousMonth: TransferMonth.AddDate(0, -1, 0), PreviousMonthBytesServed: lastMonth}
}

// HoldName makes a site name one another organisation deleted a site of, held
// until the moment given.
func (fake *Server) HoldName(name string, until time.Time) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.heldNames[name] = until
}

// EnableCustomDomains switches adding and verifying hostnames on.
func (fake *Server) EnableCustomDomains() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.customDomainsEnabled = true
}

// ReportCustomDomainsSwitch makes the domain list say in its enabled field
// whether custom domains are on.
func (fake *Server) ReportCustomDomainsSwitch() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.reportsDomainsSwitch = true
}

// LackDomainRoutes makes the fake a platform older than custom domains: the
// domain routes answer 404 without a Pages code.
func (fake *Server) LackDomainRoutes() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lacksDomainRoutes = true
}

// AddCustomDomain makes the site claim the hostname, verified or pending.
func (fake *Server) AddCustomDomain(siteName string, hostname string, isVerified bool) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	domain := &fakeDomain{hostname: hostname, created: fake.clockLocked()}
	if isVerified {
		verified := fake.clockLocked()
		domain.verified = &verified
	}
	fake.domains[siteName] = append(fake.domains[siteName], domain)
}

// AnswerDomain makes the platform answer the fields for the hostname beside
// its status, such as its state and certificate_problem.
func (fake *Server) AnswerDomain(siteName string, hostname string, fields map[string]any) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if domain, _ := fake.findDomainLocked(siteName, hostname); domain != nil {
		domain.answered = fields
	}
}

// PrimaryDomain answers the hostname the site's visitors are sent to, empty
// when there is none.
func (fake *Server) PrimaryDomain(siteName string) string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for _, domain := range fake.domains[siteName] {
		if domain.isPrimary {
			return domain.hostname
		}
	}
	return ""
}

// PublishRecords puts the hostname's TXT and routing records in place, so
// the next verification finds them.
func (fake *Server) PublishRecords(hostname string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.publishedRecords[hostname] = true
}

// CustomDomains answers the site's hostnames with their status.
func (fake *Server) CustomDomains(siteName string) map[string]string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	statuses := map[string]string{}
	for _, domain := range fake.domains[siteName] {
		statuses[domain.hostname] = domainStatus(domain)
	}
	return statuses
}

// DomainBodies answers every add request body, decoded as sent.
func (fake *Server) DomainBodies() []map[string]any {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]map[string]any(nil), fake.domainBodies...)
}

// DomainToken is the ownership token the fake gives a hostname.
func DomainToken(hostname string) string {
	return "token-" + strings.ReplaceAll(hostname, ".", "-")
}

// ConfineToProject makes the caller a member or token held to one project.
func (fake *Server) ConfineToProject() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.isConfinedToProject = true
}

// HoldBlob makes the organisation already hold content.
func (fake *Server) HoldBlob(content []byte) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.blobs[Hash(content)] = int64(len(content))
}

// LoseUploads makes the store acknowledge the next times uploads of the
// content without keeping them, so a finalize finds them missing.
func (fake *Server) LoseUploads(content []byte, times int) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.lostUploads[Hash(content)] = times
}

// AddDeployment records a deployment of the site made for the alias, newer
// than every one before it, and answers its id. A ready deployment does not
// move the alias; PointAlias does.
func (fake *Server) AddDeployment(siteName string, alias string, status string) string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.insertDeploymentLocked(siteName, alias, status, "cli", nil).id
}

// CheckLinks records what the pages of a deployment link to and load.
func (fake *Server) CheckLinks(siteName string, deploymentID string, check client.PagesLinkCheck) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.findDeploymentLocked(siteName, deploymentID).linkCheck = &check
}

// PointAlias points an alias of the site at a deployment.
func (fake *Server) PointAlias(siteName string, alias string, deploymentID string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sites[siteName].moveAlias(alias, deploymentID)
}

// AliasTarget answers the deployment an alias of the site serves.
func (fake *Server) AliasTarget(siteName string, alias string) string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	site, exists := fake.sites[siteName]
	if !exists {
		return ""
	}
	return site.aliases[alias]
}

// ConnectGit makes the site deploy from the source, as if a member had
// connected it.
func (fake *Server) ConnectGit(siteName string, source client.PagesGitSource) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	source.SiteName = siteName
	source.Provider = client.PagesGitProviderGitHub
	source.CreatedAt = fake.clockLocked().Format(time.RFC3339)
	source.UpdatedAt = source.CreatedAt
	fake.gitSources[siteName] = source
}

// GitSource answers the repository the site deploys from, and whether it has
// one.
func (fake *Server) GitSource(siteName string) (client.PagesGitSource, bool) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	source, connected := fake.gitSources[siteName]
	return source, connected
}

// GitBodies answers every connect request body, decoded as sent, so a test
// can tell a field left out from one sent empty.
func (fake *Server) GitBodies() []map[string]any {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]map[string]any(nil), fake.gitBodies...)
}

// RefuseRepository makes the repository one Ankra's GitHub App cannot read.
func (fake *Server) RefuseRepository(owner string, name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.unreadable[strings.ToLower(owner+"/"+name)] = true
}

// HasSite reports whether the organisation has the site.
func (fake *Server) HasSite(name string) bool {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	_, exists := fake.sites[name]
	return exists
}

// DeployedFiles answers a deployment's files, path to sha256.
func (fake *Server) DeployedFiles(deploymentID string) map[string]string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	files := map[string]string{}
	for _, deployment := range fake.deployments {
		if deployment.id == deploymentID {
			for _, file := range deployment.files {
				files[file.Path] = file.SHA256
			}
		}
	}
	return files
}

// HoldUploadsUntil makes the store hold every upload until count of them are
// in flight at once and then let them all through, so a test sees how many
// uploads a client sends together rather than how fast the store answered. A
// client that never sends that many together is let through after
// uploadHoldTimeout, and that is recorded as a violation.
func (fake *Server) HoldUploadsUntil(count int) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.uploadGate = make(chan struct{})
	fake.holdUploadsUntil = count
}

// PeakUploads answers the most uploads the store handled at once.
func (fake *Server) PeakUploads() int {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.peakUploads
}

// Requests answers every request so far as "METHOD path?query", storage ones
// as "PUT /storage/<sha256>".
func (fake *Server) Requests() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]string(nil), fake.requests...)
}

// Uploads answers the hashes the store received, in order.
func (fake *Server) Uploads() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]string(nil), fake.uploads...)
}

// Violations answers the protocol mistakes the client made.
func (fake *Server) Violations() []string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]string(nil), fake.violations...)
}

// Hash is the sha256 the platform names content by.
func Hash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// DeploymentID is the fake's id for its nth deployment: a made-up id.
func DeploymentID(sequence int) string {
	return fmt.Sprintf("0b7c4d%02x-5f6a-4b8c-9d0e-1f2a3b4c5d%02x", sequence%256, sequence%256)
}

func (fake *Server) addSiteLocked(name string) *fakeSite {
	fake.sequence++
	site := &fakeSite{id: fmt.Sprintf("0b7c4dff-5f6a-4b8c-9d0e-1f2a3b4c5d%02x", fake.sequence%256), name: name,
		aliases: map[string]string{}, created: fake.clockLocked()}
	fake.sites[name] = site
	return site
}

func (fake *Server) clockLocked() time.Time {
	fake.sequence++
	return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC).Add(time.Duration(fake.sequence) * time.Minute)
}

func (fake *Server) insertDeploymentLocked(siteName string, alias string, status string, source string,
	files []client.PagesManifestFile) *fakeDeployment {
	deployment := &fakeDeployment{id: DeploymentID(len(fake.deployments) + 1), siteName: siteName, alias: alias,
		status: status, source: source, files: files, created: fake.clockLocked()}
	fake.deployments = append(fake.deployments, deployment)
	return deployment
}

func (fake *Server) findDeploymentLocked(siteName string, deploymentID string) *fakeDeployment {
	for _, deployment := range fake.deployments {
		if strings.EqualFold(deployment.id, deploymentID) && deployment.siteName == siteName {
			return deployment
		}
	}
	return nil
}

func siteURL(siteName string, alias string) string {
	if alias == client.PagesDefaultAlias {
		return "https://" + siteName + "." + Domain
	}
	return "https://" + alias + "--" + siteName + "." + Domain
}

func (fake *Server) siteView(site *fakeSite) map[string]any {
	view := map[string]any{"id": site.id, "name": site.name, "url": siteURL(site.name, client.PagesDefaultAlias),
		"is_taken_down": false, "created_at": site.created, "updated_at": site.created}
	if !fake.lacksSiteAccess {
		view["access"] = fake.accessView(site)
	}
	if transfer, isMetered := fake.siteTransfers[site.name]; isMetered && !isNamed(site) {
		view["transfer"] = transfer
	} else {
		view["transfer"] = nil
	}
	return view
}

// accessView is the site's access as the platform answers it: its own
// setting, or the default (unknown when its production version's _access
// file could not be read).
func (fake *Server) accessView(site *fakeSite) map[string]any {
	view := audienceView(site)
	if !fake.lacksSiteNetworks {
		view["allowed_networks"] = append([]string{}, site.networks...)
	}
	return view
}

func audienceView(site *fakeSite) map[string]any {
	if site.access == nil {
		if site.unknownAccess {
			return map[string]any{"decided_by": client.PagesAccessDecidedByUnknown, "previews_organisation_only": false}
		}
		return map[string]any{"mode": DefaultAccess, "decided_by": client.PagesAccessDecidedByDefault,
			"previews_organisation_only": false}
	}
	view := map[string]any{"mode": site.access.mode, "decided_by": client.PagesAccessDecidedBySite,
		"previews_organisation_only": site.access.previewsOrganisationOnly}
	if site.access.mode == client.PagesAccessPassword {
		view["username"] = PasswordUsername
		view["password_rotated_at"] = site.access.passwordRotatedAt
	}
	return view
}

// liveView is a deploy's answer once the deployment is live under alias: the
// deployment with the site's access and the deploy's notices. The first
// production deploy of a site with no setting of its own records one, from
// the archive's _access file when it carried a valid one, else the default.
func (fake *Server) liveView(site *fakeSite, deployment *fakeDeployment, alias string, accessFile string) map[string]any {
	view := fake.deploymentView(deployment, alias)
	if fake.lacksSiteAccess {
		return view
	}
	notices := make([]string, 0)
	hasAccessFile := false
	for _, file := range deployment.files {
		hasAccessFile = hasAccessFile || file.Path == "_access"
	}
	switch {
	case site.access != nil && hasAccessFile:
		notices = append(notices, IgnoredAccessFileNotice)
	case site.access == nil && alias == client.PagesDefaultAlias:
		mode := DefaultAccess
		if accessFile == client.PagesAccessPublic || accessFile == client.PagesAccessOrganisation {
			mode = accessFile
		}
		site.access = &siteAccess{mode: mode}
		site.unknownAccess = false
	}
	view["site_access"] = fake.accessView(site)
	view["notices"] = notices
	return view
}

func (fake *Server) deploymentView(deployment *fakeDeployment, alias string) map[string]any {
	var totalBytes int64
	for _, file := range deployment.files {
		totalBytes += file.SizeBytes
	}
	siteID := ""
	if site, exists := fake.sites[deployment.siteName]; exists {
		siteID = site.id
	}
	view := map[string]any{"id": deployment.id, "site_id": siteID,
		"status": deployment.status, "alias": deployment.alias, "source": deployment.source,
		"file_count": len(deployment.files), "total_bytes": totalBytes, "url": "", "created_at": deployment.created,
		"ready_at": nil, "upload_expires_at": nil}
	switch deployment.status {
	case client.PagesDeploymentReady:
		view["url"] = siteURL(deployment.siteName, alias)
		view["ready_at"] = deployment.created
	case client.PagesDeploymentHeld:
	default:
		view["upload_expires_at"] = deployment.created.Add(time.Hour)
	}
	if len(deployment.findings) > 0 {
		view["hold"] = client.PagesHold{Reason: "secrets", Message: HoldMessage, Findings: deployment.findings}
	}
	if deployment.isStoredOnly {
		view["unpublished_expires_at"] = deployment.created.Add(24 * time.Hour)
	}
	return view
}

func writeJSON(writer http.ResponseWriter, statusCode int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(statusCode)
	_ = json.NewEncoder(writer).Encode(value)
}

// writeProblem answers the platform's problem document: the code in detail,
// reason and code, the sentence in title and message.
func writeProblem(writer http.ResponseWriter, statusCode int, code string, message string, missing []string) {
	document := map[string]any{"type": "about:blank", "title": message, "status": statusCode, "detail": code,
		"reason": code, "code": code, "message": message}
	if missing != nil {
		document["missing_sha256"] = missing
	}
	writer.Header().Set("Content-Type", "application/problem+json")
	writer.WriteHeader(statusCode)
	_ = json.NewEncoder(writer).Encode(document)
}

func (fake *Server) serve(writer http.ResponseWriter, request *http.Request) {
	if strings.HasPrefix(request.URL.Path, "/storage/") {
		fake.storeUpload(writer, request)
		return
	}
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	record := request.Method + " " + request.URL.Path
	if request.URL.RawQuery != "" {
		record += "?" + request.URL.RawQuery
	}
	fake.requests = append(fake.requests, record)
	if request.Header.Get("Authorization") != "Bearer "+Token {
		writeJSON(writer, http.StatusUnauthorized, map[string]string{"detail": "Not authenticated"})
		return
	}
	if request.URL.Path == usagePath && request.Method == http.MethodGet {
		fake.usage(writer)
		return
	}
	if fake.serveTraffic(writer, request) {
		return
	}
	if fake.serveSharing(writer, request) {
		return
	}
	if !strings.HasPrefix(request.URL.Path, sitesPrefix) {
		http.NotFound(writer, request)
		return
	}
	rest := strings.Trim(strings.TrimPrefix(request.URL.Path, sitesPrefix), "/")
	var segments []string
	if rest != "" {
		segments = strings.Split(rest, "/")
	}
	switch {
	case len(segments) == 0 && request.Method == http.MethodGet:
		fake.listSites(writer)
	case len(segments) == 0 && request.Method == http.MethodPost:
		fake.createSite(writer, request)
	case len(segments) == 1 && request.Method == http.MethodGet:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.getSite(writer, site) })
	case len(segments) == 1 && request.Method == http.MethodDelete:
		fake.withSite(writer, segments[0], func(site *fakeSite) {
			delete(fake.sites, site.name)
			writer.WriteHeader(http.StatusNoContent)
		})
	case len(segments) == 2 && segments[1] == "deploy" && request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.deployArchive(writer, request, site) })
	case len(segments) == 2 && segments[1] == "deployments" && request.Method == http.MethodGet:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.listDeployments(writer, request, site) })
	case len(segments) == 2 && segments[1] == "deployments" && request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.createDeployment(writer, request, site) })
	case len(segments) == 4 && segments[1] == "deployments" && segments[3] == "finalize" &&
		request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.finalize(writer, site, segments[2]) })
	case len(segments) == 4 && segments[1] == "deployments" && segments[3] == "release" &&
		request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.release(writer, request, site, segments[2]) })
	case len(segments) == 3 && segments[1] == "deployments" && request.Method == http.MethodDelete:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.erase(writer, site, segments[2]) })
	case len(segments) >= 2 && segments[1] == "domains" && fake.lacksDomainRoutes:
		http.NotFound(writer, request)
	case len(segments) >= 2 && len(segments) <= 4 && segments[1] == "domains":
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.serveDomains(writer, request, site, segments[2:]) })
	case len(segments) == 2 && segments[1] == "git":
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.serveGit(writer, request, site) })
	case len(segments) == 2 && segments[1] == "headers" && !fake.lacksSiteHeaders &&
		(request.Method == http.MethodGet || request.Method == http.MethodPut):
		fake.siteHeaders(writer, request, segments[0])
	case len(segments) == 2 && segments[1] == "networks" && request.Method == http.MethodPut &&
		!fake.lacksSiteNetworks && !fake.lacksSiteAccess:
		fake.setNetworks(writer, request, segments[0])
	case fake.lacksSiteAccess && len(segments) >= 2 && segments[1] == "access":
		http.NotFound(writer, request)
	case len(segments) == 2 && segments[1] == "access" && request.Method == http.MethodPut:
		fake.setAccess(writer, request, segments[0])
	case len(segments) == 4 && segments[1] == "access" && segments[2] == "password" && segments[3] == "reveal" &&
		request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.revealPassword(writer, site) })
	case len(segments) == 3 && segments[1] == "aliases" && request.Method == http.MethodPut:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.setAlias(writer, request, site, segments[2]) })
	case len(segments) == 4 && segments[1] == "aliases" && segments[3] == "rollback" &&
		request.Method == http.MethodPost:
		fake.withSite(writer, segments[0], func(site *fakeSite) { fake.rollbackAlias(writer, request, site, segments[2]) })
	default:
		http.NotFound(writer, request)
	}
}

func isNamed(site *fakeSite) bool {
	return site.access != nil && site.access.mode == client.PagesAccessNamed
}

// usage answers the organisation's usage as the platform does: its live
// sites, every stored file once, and transfer as null while no edge reports.
func (fake *Server) usage(writer http.ResponseWriter) {
	if fake.isConfinedToProject {
		writeProblem(writer, http.StatusForbidden, client.PagesCodeUsageOrganisationOnly,
			"Ankra Pages usage is the organisation's. A member or token held to one project cannot read it.", nil)
		return
	}
	var storedBytes int64
	for _, size := range fake.blobs {
		storedBytes += size
	}
	var sitesLeftOut *int
	if fake.transferBytes != nil {
		count := 0
		for _, site := range fake.sites {
			if isNamed(site) {
				count++
			}
		}
		sitesLeftOut = &count
	}
	writeJSON(writer, http.StatusOK, map[string]any{"sites_used": len(fake.sites), "sites_limit": SitesLimit,
		"stored_bytes_used": storedBytes, "stored_bytes_limit": StoredBytesLimit,
		"deployment_bytes_limit": DeploymentBytesLimit, "transfer_month": TransferMonth,
		"transfer_bytes": fake.transferBytes, "transfer_sites_left_out": sitesLeftOut, "site_domain": Domain})
}

// serveGit answers the site's git source routes as the platform does: GET
// and DELETE on a site with no source are pages_git_not_connected, and PUT
// stores the request whole, a left-out previews as on.
func (fake *Server) serveGit(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	source, connected := fake.gitSources[site.name]
	switch request.Method {
	case http.MethodGet:
		if !connected {
			writeProblem(writer, http.StatusNotFound, client.PagesCodeGitNotConnected,
				"No Git repository is connected to this site.", nil)
			return
		}
		writeJSON(writer, http.StatusOK, source)
	case http.MethodDelete:
		if !connected {
			writeProblem(writer, http.StatusNotFound, client.PagesCodeGitNotConnected,
				"No Git repository is connected to this site.", nil)
			return
		}
		delete(fake.gitSources, site.name)
		writer.WriteHeader(http.StatusNoContent)
	case http.MethodPut:
		fake.connectGit(writer, request, site)
	default:
		http.NotFound(writer, request)
	}
}

func (fake *Server) connectGit(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	raw, readError := io.ReadAll(request.Body)
	if readError != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The body could not be read.", nil)
		return
	}
	var body map[string]any
	var parsed client.PagesGitSourceRequest
	if json.Unmarshal(raw, &body) != nil || json.Unmarshal(raw, &parsed) != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The body is not JSON.", nil)
		return
	}
	fake.gitBodies = append(fake.gitBodies, body)
	switch {
	case parsed.Provider != "" && parsed.Provider != client.PagesGitProviderGitHub:
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeGitProviderUnsupported,
			"A site can deploy from a GitHub repository only.", nil)
		return
	case parsed.RepositoryOwner == "" || parsed.RepositoryName == "":
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeGitRepositoryInvalid,
			"Name the repository by its owner and name.", nil)
		return
	case parsed.ProductionBranch == "":
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeGitBranchInvalid,
			`Name the production branch, like "main".`, nil)
		return
	case fake.unreadable[strings.ToLower(parsed.RepositoryOwner+"/"+parsed.RepositoryName)]:
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeGitRepositoryNotReadable,
			fmt.Sprintf("Ankra cannot read the GitHub repository %s/%s. Install the Ankra GitHub App on it, then connect it again.",
				parsed.RepositoryOwner, parsed.RepositoryName), nil)
		return
	}
	previews := true
	if parsed.Previews != nil {
		previews = *parsed.Previews
	}
	now := fake.clockLocked().Format(time.RFC3339)
	created := now
	if existing, connected := fake.gitSources[site.name]; connected {
		created = existing.CreatedAt
	}
	source := client.PagesGitSource{SiteName: site.name, Provider: client.PagesGitProviderGitHub,
		RepositoryOwner: parsed.RepositoryOwner, RepositoryName: parsed.RepositoryName,
		ProductionBranch: parsed.ProductionBranch, RootDirectory: strings.Trim(parsed.RootDirectory, "/"),
		Previews: previews, CreatedAt: created, UpdatedAt: now}
	fake.gitSources[site.name] = source
	writeJSON(writer, http.StatusOK, source)
}

// setAccess sets the site's access as the platform does: the body is checked
// before the site is looked up, a password goes with password mode only and
// is at least 12 characters, and password mode without one mints a password
// for a site that has none, or on rotate_password, and keeps it otherwise.
func (fake *Server) setAccess(writer http.ResponseWriter, request *http.Request, siteName string) {
	raw, readError := io.ReadAll(request.Body)
	var decoded map[string]any
	if readError != nil || json.Unmarshal(raw, &decoded) != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	fake.accessBodies = append(fake.accessBodies, decoded)
	var body client.PagesSiteAccessRequest
	_ = json.Unmarshal(raw, &body)
	switch {
	case body.Mode == client.PagesAccessNamed && !fake.sharing.enabled:
		writeProblem(writer, http.StatusNotFound, client.PagesCodeSharingUnavailable, sharingUnavailableMessage, nil)
		return
	case body.Mode != client.PagesAccessPublic && body.Mode != client.PagesAccessOrganisation &&
		body.Mode != client.PagesAccessPassword && body.Mode != client.PagesAccessNamed:
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeAccessModeInvalid,
			"mode must be public, organisation, password or named.", nil)
		return
	case (body.Password != "" || body.RotatePassword) && body.Mode != client.PagesAccessPassword:
		writeProblem(writer, http.StatusBadRequest, client.PagesCodePasswordInvalid,
			"A password goes with password mode only.", nil)
		return
	case body.Password != "" && len([]rune(body.Password)) < 12:
		writeProblem(writer, http.StatusBadRequest, client.PagesCodePasswordInvalid,
			"The password must be at least 12 characters.", nil)
		return
	}
	fake.withSite(writer, siteName, func(site *fakeSite) {
		previous := site.access
		access := &siteAccess{mode: body.Mode}
		if previous != nil {
			access.previewsOrganisationOnly = previous.previewsOrganisationOnly
		}
		if body.PreviewsOrganisationOnly != nil {
			access.previewsOrganisationOnly = *body.PreviewsOrganisationOnly
		}
		minted := ""
		if body.Mode == client.PagesAccessPassword {
			switch {
			case body.Password != "":
				access.password, access.passwordRotatedAt = body.Password, fake.clockLocked()
			case previous == nil || previous.password == "" || body.RotatePassword:
				fake.mintedPasswords++
				minted = fmt.Sprintf("minted-password-%02d", fake.mintedPasswords)
				access.password, access.passwordRotatedAt = minted, fake.clockLocked()
			default:
				access.password, access.passwordRotatedAt = previous.password, previous.passwordRotatedAt
			}
		} else if previous != nil {
			// The platform keeps the password across a change of mode, so
			// returning to password mode needs no new one.
			access.password, access.passwordRotatedAt = previous.password, previous.passwordRotatedAt
		}
		site.access = access
		site.unknownAccess = false
		view := fake.accessView(site)
		if minted != "" {
			view["password"] = minted
		}
		writeJSON(writer, http.StatusOK, view)
	})
}

// revealPassword answers the site's password, or refuses a site that is not
// password protected.
func (fake *Server) revealPassword(writer http.ResponseWriter, site *fakeSite) {
	if site.access == nil || site.access.mode != client.PagesAccessPassword {
		writeProblem(writer, http.StatusConflict, client.PagesCodeSiteNotPasswordProtected,
			"The site is not password protected.", nil)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"username": PasswordUsername, "password": site.access.password,
		"password_rotated_at": site.access.passwordRotatedAt})
}

func (fake *Server) withSite(writer http.ResponseWriter, name string, handle func(site *fakeSite)) {
	site, exists := fake.sites[name]
	if !exists {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeSiteNotFound, "Site not found.", nil)
		return
	}
	handle(site)
}

func (fake *Server) listSites(writer http.ResponseWriter) {
	names := make([]string, 0, len(fake.sites))
	for name := range fake.sites {
		names = append(names, name)
	}
	sort.Strings(names)
	items := make([]map[string]any, 0, len(names))
	for _, name := range names {
		items = append(items, fake.siteView(fake.sites[name]))
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items})
}

func (fake *Server) createSite(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	if heldUntil, isHeld := fake.heldNames[body.Name]; isHeld {
		writeJSON(writer, http.StatusConflict, map[string]any{"type": "about:blank", "status": http.StatusConflict,
			"title": "That site name belonged to a site another organisation deleted.", "detail": client.PagesCodeSiteNameHeld,
			"reason": client.PagesCodeSiteNameHeld, "code": client.PagesCodeSiteNameHeld,
			"message": "That site name belonged to a site another organisation deleted.", "held_until": heldUntil})
		return
	}
	if _, exists := fake.sites[body.Name]; exists || fake.takenByOthers[body.Name] {
		writeProblem(writer, http.StatusConflict, client.PagesCodeSiteNameTaken,
			"That site name is taken. Choose another one.", nil)
		return
	}
	writeJSON(writer, http.StatusCreated, fake.siteView(fake.addSiteLocked(body.Name)))
}

func (fake *Server) getSite(writer http.ResponseWriter, site *fakeSite) {
	view := fake.siteView(site)
	names := make([]string, 0, len(site.aliases))
	for name := range site.aliases {
		names = append(names, name)
	}
	sort.Strings(names)
	aliases := make([]map[string]any, 0, len(names))
	for _, name := range names {
		aliases = append(aliases, map[string]any{"name": name, "deployment_id": site.aliases[name],
			"url": siteURL(site.name, name), "updated_at": site.created})
	}
	view["aliases"] = aliases
	writeJSON(writer, http.StatusOK, view)
}

func (fake *Server) listDeployments(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	limit := 20
	if raw := request.URL.Query().Get("limit"); raw != "" {
		parsed, parseError := strconv.Atoi(raw)
		if parseError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "limit must be a whole number.", nil)
			return
		}
		if parsed >= 1 && parsed <= 100 {
			limit = parsed
		}
	}
	newest := len(fake.deployments) - 1
	if cursor := request.URL.Query().Get("cursor"); cursor != "" {
		parsed, parseError := strconv.Atoi(cursor)
		if parseError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "cursor is not one the list answered.", nil)
			return
		}
		newest = parsed
	}
	items := make([]map[string]any, 0)
	var nextCursor *string
	for index := newest; index >= 0; index-- {
		if deployment := fake.deployments[index]; deployment.siteName == site.name {
			if len(items) == limit {
				next := strconv.Itoa(index)
				nextCursor = &next
				break
			}
			view := fake.deploymentView(deployment, deployment.alias)
			if deployment.linkCheck != nil {
				view["link_check"] = deployment.linkCheck
			}
			items = append(items, view)
		}
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

func aliasOf(request *http.Request, declared string) string {
	if declared != "" {
		return declared
	}
	if fromQuery := request.URL.Query().Get("alias"); fromQuery != "" {
		return fromQuery
	}
	return client.PagesDefaultAlias
}

func (fake *Server) deployArchive(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	body, readError := io.ReadAll(http.MaxBytesReader(writer, request.Body, 16<<20))
	if readError != nil {
		writeProblem(writer, http.StatusRequestEntityTooLarge, client.PagesCodeArchiveTooLarge,
			"A one-request deploy is at most 16777216 bytes. Deploy a larger site with a manifest.", nil)
		return
	}
	var reader io.Reader = bytes.NewReader(body)
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		gzipReader, gzipError := gzip.NewReader(reader)
		if gzipError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeArchiveInvalid, "The archive is not a valid gzip stream.", nil)
			return
		}
		reader = gzipReader
	}
	tarReader := tar.NewReader(reader)
	var files []client.PagesManifestFile
	var accessFile string
	for {
		header, nextError := tarReader.Next()
		if nextError == io.EOF {
			break
		}
		if nextError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeArchiveInvalid, "The archive is not a valid tar archive.", nil)
			return
		}
		content, contentError := io.ReadAll(tarReader)
		if contentError != nil || header.Typeflag != tar.TypeReg {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeArchiveInvalid, "The archive holds an entry that is not a file.", nil)
			return
		}
		hash := Hash(content)
		fake.blobs[hash] = int64(len(content))
		filePath := strings.TrimPrefix(header.Name, "./")
		if filePath == "_access" {
			accessFile = strings.TrimSpace(string(content))
		}
		files = append(files, client.PagesManifestFile{Path: filePath, SHA256: hash, SizeBytes: int64(len(content))})
	}
	alias := aliasOf(request, "")
	deployment := fake.insertDeploymentLocked(site.name, alias, client.PagesDeploymentReady,
		request.URL.Query().Get("source"), files)
	if fake.holdLocked(deployment) {
		writeJSON(writer, http.StatusCreated, fake.deploymentView(deployment, alias))
		return
	}
	site.moveAlias(alias, deployment.id)
	writeJSON(writer, http.StatusCreated, fake.liveView(site, deployment, alias, accessFile))
}

func (fake *Server) createDeployment(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	var body struct {
		Files  []client.PagesManifestFile `json:"files"`
		Alias  string                     `json:"alias"`
		Source string                     `json:"source"`
	}
	if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	if len(body.Files) == 0 {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeManifestInvalid, "A deployment needs at least one file.", nil)
		return
	}
	missing := map[string]int64{}
	for _, file := range body.Files {
		if _, isHeld := fake.blobs[file.SHA256]; !isHeld && file.SizeBytes > 0 {
			missing[file.SHA256] = file.SizeBytes
		}
	}
	alias := aliasOf(request, body.Alias)
	status := client.PagesDeploymentReady
	if len(missing) > 0 {
		status = client.PagesDeploymentUploading
	}
	deployment := fake.insertDeploymentLocked(site.name, alias, status, body.Source, body.Files)
	deployment.missing = missing
	uploads := make([]map[string]any, 0, len(missing))
	for _, hash := range sortedKeys(missing) {
		uploads = append(uploads, map[string]any{"sha256": hash, "size_bytes": missing[hash], "method": "PUT",
			"url": fake.URL + "/storage/" + hash + "?signature=made-up"})
	}
	view := fake.deploymentView(deployment, alias)
	switch {
	case len(missing) > 0:
	case fake.holdLocked(deployment):
		view = fake.deploymentView(deployment, alias)
	default:
		site.moveAlias(alias, deployment.id)
		view = fake.liveView(site, deployment, alias, "")
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"deployment": view, "uploads": uploads})
}

func (fake *Server) finalize(writer http.ResponseWriter, site *fakeSite, deploymentID string) {
	deployment := fake.findDeploymentLocked(site.name, deploymentID)
	if deployment == nil {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeDeploymentNotFound, "Deployment not found.", nil)
		return
	}
	if deployment.status == client.PagesDeploymentReady {
		writeJSON(writer, http.StatusOK, fake.deploymentView(deployment, deployment.alias))
		return
	}
	stillMissing := make([]string, 0)
	for _, hash := range sortedKeys(deployment.missing) {
		if _, isHeld := fake.blobs[hash]; !isHeld {
			stillMissing = append(stillMissing, hash)
		}
	}
	if len(stillMissing) > 0 {
		message := fmt.Sprintf("%d files have not been uploaded yet, or were uploaded with a different size.", len(stillMissing))
		if len(stillMissing) == 1 {
			message = "1 file has not been uploaded yet, or was uploaded with a different size."
		}
		writeProblem(writer, http.StatusConflict, client.PagesCodeUploadsMissing, message, stillMissing)
		return
	}
	if fake.holdLocked(deployment) {
		writeJSON(writer, http.StatusOK, fake.deploymentView(deployment, deployment.alias))
		return
	}
	deployment.status = client.PagesDeploymentReady
	site.moveAlias(deployment.alias, deployment.id)
	writeJSON(writer, http.StatusOK, fake.liveView(site, deployment, deployment.alias, ""))
}

func (fake *Server) setAlias(writer http.ResponseWriter, request *http.Request, site *fakeSite, alias string) {
	var body struct {
		DeploymentID string `json:"deployment_id"`
	}
	if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	deployment := fake.findDeploymentLocked(site.name, body.DeploymentID)
	if deployment == nil {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeDeploymentNotFound, "Deployment not found.", nil)
		return
	}
	if deployment.status == client.PagesDeploymentHeld {
		writeProblem(writer, http.StatusConflict, client.PagesCodeDeploymentHeld, HoldMessage, nil)
		return
	}
	if deployment.status != client.PagesDeploymentReady {
		writeProblem(writer, http.StatusConflict, client.PagesCodeDeploymentNotReady,
			"Only a ready deployment can be put behind an alias.", nil)
		return
	}
	site.moveAlias(alias, deployment.id)
	writeJSON(writer, http.StatusOK, fake.deploymentView(deployment, alias))
}

// rollbackAlias undoes the alias's last move with the platform's refusals:
// an alias the site does not have, one that no longer serves the expected
// deployment, one with no earlier deployment recorded, and one whose earlier
// deployment is no longer ready.
func (fake *Server) rollbackAlias(writer http.ResponseWriter, request *http.Request, site *fakeSite, alias string) {
	var body struct {
		ExpectedDeploymentID string `json:"expected_deployment_id"`
	}
	if raw, readError := io.ReadAll(request.Body); readError != nil || (len(raw) > 0 && json.Unmarshal(raw, &body) != nil) {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	served, hasAlias := site.aliases[alias]
	if !hasAlias {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeAliasNotFound, "Alias not found.", nil)
		return
	}
	if body.ExpectedDeploymentID != "" && body.ExpectedDeploymentID != served {
		writeProblem(writer, http.StatusConflict, client.PagesCodeAliasMoved,
			"The alias no longer serves the deployment you expected. Read the alias again and retry.", nil)
		return
	}
	moves := site.moves[alias]
	if len(moves) == 0 || moves[len(moves)-1].to != served || moves[len(moves)-1].from == "" {
		writeProblem(writer, http.StatusConflict, client.PagesCodeNoEarlierDeployment,
			"This alias has no earlier deployment recorded to return to.", nil)
		return
	}
	earlier := fake.findDeploymentLocked(site.name, moves[len(moves)-1].from)
	if earlier == nil || earlier.status != client.PagesDeploymentReady {
		writeProblem(writer, http.StatusConflict, client.PagesCodeEarlierDeploymentGone,
			"The deployment this alias served before is no longer ready, so the alias cannot return to it.", nil)
		return
	}
	site.moveAlias(alias, earlier.id)
	writeJSON(writer, http.StatusOK, fake.deploymentView(earlier, alias))
}

// storeUpload is the object store: it takes a PUT of the bytes a presigned
// URL names, refuses bytes that do not hash to that name, and records a
// bearer token or an Ankra header sent to it as a violation.
func (fake *Server) storeUpload(writer http.ResponseWriter, request *http.Request) {
	fake.enterUpload()
	defer fake.leaveUpload()
	hash := strings.TrimPrefix(request.URL.Path, "/storage/")
	body, readError := io.ReadAll(request.Body)
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.requests = append(fake.requests, request.Method+" /storage/"+hash)
	if request.Header.Get("Authorization") != "" {
		fake.violations = append(fake.violations, "the upload of "+hash+" carried an Authorization header")
	}
	for name := range request.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-ankra-") {
			fake.violations = append(fake.violations, "the upload of "+hash+" carried "+name)
		}
	}
	if request.Method != http.MethodPut || readError != nil {
		writer.WriteHeader(http.StatusBadRequest)
		return
	}
	if request.ContentLength != int64(len(body)) {
		fake.violations = append(fake.violations, "the upload of "+hash+" was not sent with its exact length")
	}
	if Hash(body) != hash {
		writer.WriteHeader(http.StatusBadRequest)
		fake.violations = append(fake.violations, "the upload of "+hash+" carried other bytes")
		return
	}
	fake.uploads = append(fake.uploads, hash)
	if fake.lostUploads[hash] > 0 {
		fake.lostUploads[hash]--
		writer.WriteHeader(http.StatusOK)
		return
	}
	fake.blobs[hash] = int64(len(body))
	writer.WriteHeader(http.StatusOK)
}

// enterUpload counts an upload in and, while HoldUploadsUntil holds them,
// waits until enough are in flight together.
func (fake *Server) enterUpload() {
	fake.mutex.Lock()
	fake.uploadsInFlight++
	fake.peakUploads = max(fake.peakUploads, fake.uploadsInFlight)
	gate := fake.uploadGate
	if gate != nil && fake.uploadsInFlight >= fake.holdUploadsUntil {
		close(gate)
		fake.uploadGate = nil
	}
	fake.mutex.Unlock()
	if gate == nil {
		return
	}
	timer := time.NewTimer(uploadHoldTimeout)
	defer timer.Stop()
	select {
	case <-gate:
	case <-timer.C:
		fake.mutex.Lock()
		if fake.uploadGate == gate {
			close(gate)
			fake.uploadGate = nil
			fake.violations = append(fake.violations, fmt.Sprintf(
				"the client never had %d uploads in flight at once; the most was %d", fake.holdUploadsUntil, fake.peakUploads))
		}
		fake.mutex.Unlock()
	}
}

func (fake *Server) leaveUpload() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.uploadsInFlight--
}

func sortedKeys(values map[string]int64) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func domainStatus(domain *fakeDomain) string {
	if domain.verified != nil {
		return client.PagesCustomDomainVerified
	}
	return client.PagesCustomDomainPending
}

// domainView is a hostname as the platform answers it: its ownership record,
// and its routing record (an ALIAS for an apex domain).
func domainView(site *fakeSite, domain *fakeDomain) map[string]any {
	isApex := strings.Count(domain.hostname, ".") == 1
	routingType := "CNAME"
	if isApex {
		routingType = "ALIAS"
	}
	view := map[string]any{"hostname": domain.hostname, "is_apex": isApex, "status": domainStatus(domain),
		"url": "https://" + domain.hostname, "created_at": domain.created, "verified_at": domain.verified,
		"last_checked_at": domain.lastChecked,
		"dns_records": []map[string]string{
			{"type": "TXT", "name": "_ankra-pages." + domain.hostname,
				"value": "ankra-pages-verification=" + DomainToken(domain.hostname), "purpose": "ownership"},
			{"type": routingType, "name": domain.hostname, "value": site.name + "." + Domain, "purpose": "routing"},
		}}
	if domain.checkMessage != "" {
		view["last_check_message"] = domain.checkMessage
	}
	if domain.answered != nil {
		view["is_primary"] = domain.isPrimary
	}
	for name, value := range domain.answered {
		view[name] = value
	}
	return view
}

func (fake *Server) findDomainLocked(siteName string, hostname string) (*fakeDomain, int) {
	for index, domain := range fake.domains[siteName] {
		if domain.hostname == hostname {
			return domain, index
		}
	}
	return nil, -1
}

// serveDomains answers a site's custom domain routes as the platform does:
// adding and verifying answer pages_custom_domains_unavailable while custom
// domains are off; listing and removing always work.
func (fake *Server) serveDomains(writer http.ResponseWriter, request *http.Request, site *fakeSite, rest []string) {
	unavailable := func() bool {
		if fake.customDomainsEnabled {
			return false
		}
		writeProblem(writer, http.StatusNotFound, client.PagesCodeCustomDomainsUnavailable,
			"Custom domains are not available for Ankra Pages yet.", nil)
		return true
	}
	switch {
	case len(rest) == 0 && request.Method == http.MethodGet:
		items := make([]map[string]any, 0, len(fake.domains[site.name]))
		for _, domain := range fake.domains[site.name] {
			items = append(items, domainView(site, domain))
		}
		document := map[string]any{"items": items}
		if fake.reportsDomainsSwitch {
			document["enabled"] = fake.customDomainsEnabled
		}
		writeJSON(writer, http.StatusOK, document)
	case len(rest) == 0 && request.Method == http.MethodPost:
		if unavailable() {
			return
		}
		var body map[string]any
		if decodeError := json.NewDecoder(request.Body).Decode(&body); decodeError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
			return
		}
		fake.domainBodies = append(fake.domainBodies, body)
		hostname, _ := body["hostname"].(string)
		if !isASCIIHostname(hostname) {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeDomainInvalid,
				"hostname must be a full domain name of letters, digits and hyphens, such as www.example.com; write an internationalised name in its xn-- form.", nil)
			return
		}
		for _, domains := range fake.domains {
			for _, domain := range domains {
				if domain.hostname == hostname {
					writeProblem(writer, http.StatusConflict, client.PagesCodeDomainClaimed,
						"One of the organisation's sites already claims that hostname.", nil)
					return
				}
			}
		}
		domain := &fakeDomain{hostname: hostname, created: fake.clockLocked()}
		fake.domains[site.name] = append(fake.domains[site.name], domain)
		writeJSON(writer, http.StatusCreated, domainView(site, domain))
	case len(rest) == 2 && rest[1] == "verify" && request.Method == http.MethodPost:
		if unavailable() {
			return
		}
		domain, _ := fake.findDomainLocked(site.name, rest[0])
		if domain == nil {
			writeProblem(writer, http.StatusNotFound, client.PagesCodeDomainNotFound, "Custom domain not found.", nil)
			return
		}
		checked := fake.clockLocked()
		if domain.verified == nil && domain.answered["state"] == client.PagesCustomDomainTaken {
			writeProblem(writer, http.StatusConflict, client.PagesCodeDomainTaken,
				"That hostname already serves another Ankra Pages site.", nil)
			return
		}
		if domain.verified == nil && !fake.publishedRecords[domain.hostname] {
			missing := []string{
				fmt.Sprintf(MissingTXTFormat, domain.hostname, "ankra-pages-verification="+DomainToken(domain.hostname)),
				fmt.Sprintf(MissingRoutingFormat, domain.hostname, site.name+"."+Domain),
			}
			domain.lastChecked, domain.checkMessage = &checked, strings.Join(missing, " ")
			message := "The hostname is not verified yet: " + domain.checkMessage + " DNS changes can take a few minutes to appear."
			writeJSON(writer, http.StatusConflict, map[string]any{"type": "about:blank", "title": message,
				"status": http.StatusConflict, "detail": client.PagesCodeDomainNotVerified,
				"reason": client.PagesCodeDomainNotVerified, "code": client.PagesCodeDomainNotVerified,
				"message": message, "missing": missing})
			return
		}
		if domain.verified == nil {
			domain.verified, domain.lastChecked, domain.checkMessage = &checked, &checked, ""
		}
		writeJSON(writer, http.StatusOK, domainView(site, domain))
	case len(rest) == 2 && rest[1] == "primary" && (request.Method == http.MethodPut || request.Method == http.MethodDelete):
		domain, _ := fake.findDomainLocked(site.name, rest[0])
		if domain == nil {
			writeProblem(writer, http.StatusNotFound, client.PagesCodeDomainNotFound, "Custom domain not found.", nil)
			return
		}
		if request.Method == http.MethodDelete {
			domain.isPrimary = false
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		if domain.answered["state"] != client.PagesCustomDomainServing {
			writeProblem(writer, http.StatusConflict, client.PagesCodeDomainNotServing,
				"Visitors can only be sent to a hostname that serves the site.", nil)
			return
		}
		for _, other := range fake.domains[site.name] {
			other.isPrimary = other == domain
		}
		writeJSON(writer, http.StatusOK, domainView(site, domain))
	case len(rest) == 1 && request.Method == http.MethodDelete:
		_, index := fake.findDomainLocked(site.name, rest[0])
		if index < 0 {
			writeProblem(writer, http.StatusNotFound, client.PagesCodeDomainNotFound, "Custom domain not found.", nil)
			return
		}
		fake.domains[site.name] = append(fake.domains[site.name][:index], fake.domains[site.name][index+1:]...)
		writer.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(writer, request)
	}
}

// isASCIIHostname is the platform's shape check in brief: lowercase ASCII
// letters, digits, hyphens and dots, with at least one dot.
func isASCIIHostname(hostname string) bool {
	if !strings.Contains(hostname, ".") {
		return false
	}
	for _, character := range hostname {
		isLetter := character >= 'a' && character <= 'z'
		isDigit := character >= '0' && character <= '9'
		if !isLetter && !isDigit && character != '-' && character != '.' {
			return false
		}
	}
	return true
}
