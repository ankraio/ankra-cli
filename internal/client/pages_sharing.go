package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

// Sharing an Ankra Pages site with members, single sign-on groups,
// organisation roles, projects, guests by address and whole email domains,
// and the organisation's Pages rules (ankra-pwj130.93.21 and
// ankra-pwj130.93.41, the sharing design's slice 11). Every route here
// answers 404 with PagesCodeSharingUnavailable while the organisation's
// pages_sharing flag is off.

// PagesAccessNamed opens a site only to the people it is shared with.
const PagesAccessNamed = "named"

// Grant kinds (PagesGrant.Kind, PagesGrantSubject.Kind).
const (
	PagesGrantMember  = "member"
	PagesGrantRole    = "role"
	PagesGrantProject = "project"
	// PagesGrantGroup lets in the members the organisation's single sign-on
	// put in a group at their last sign-in.
	PagesGrantGroup = "group"
	// PagesGrantGuest lets in one person outside the organisation, with a
	// one-time code sent to their address.
	PagesGrantGuest = "guest"
	// PagesGrantDomain lets in anyone who proves an address at an email
	// domain the same way.
	PagesGrantDomain = "domain"
)

// Grant subject states (PagesGrant.SubjectState).
const (
	// PagesSubjectCurrent is a subject that exists as named.
	PagesSubjectCurrent = "current"
	// PagesSubjectGone is a member who left, or a role or project that was
	// deleted: the grant opens the site to nobody.
	PagesSubjectGone = "gone"
	// PagesSubjectUnknown is a subject the organisation has no record of.
	PagesSubjectUnknown = "unknown"
)

// The sharing and rules error codes.
const (
	PagesCodeSharingUnavailable   = "pages_sharing_unavailable"
	PagesCodeGrantSubjectInvalid  = "pages_grant_subject_invalid"
	PagesCodeGrantKindUnavailable = "pages_grant_kind_unavailable"
	PagesCodeGrantExists          = "pages_grant_exists"
	PagesCodeGrantLimit           = "pages_grant_limit"
	PagesCodeGrantNotFound        = "pages_grant_not_found"
	PagesCodeGrantEndInvalid      = "pages_grant_end_invalid"
	PagesCodeRulesStale           = "pages_rules_stale"
	PagesCodeRuleInvalid          = "pages_rule_invalid"
	PagesCodePublicNotAllowed     = "pages_public_not_allowed"
	// PagesCodeRulesOrganisationOnly refuses a rule change to a member or
	// token held to one project: the rules hold every site.
	PagesCodeRulesOrganisationOnly = "pages_rules_organisation_only"
	// The refusals of a guest or a domain (cluster usecase/pagesites
	// guests.go).
	PagesCodeGuestsNotAllowed      = "pages_guests_not_allowed"
	PagesCodeGuestDomainNotAllowed = "pages_guest_domain_not_allowed"
	PagesCodeOpenMailDomain        = "pages_open_mail_domain"
	PagesCodeDisposableAddress     = "pages_disposable_address"
	PagesCodeGrantEndRequired      = "pages_grant_end_required"
	PagesCodeGrantEndTooLate       = "pages_grant_end_too_late"
	// PagesCodeGuestsNeedAudience refuses a guest or a domain on a site with
	// a password, or one with no setting of its own.
	PagesCodeGuestsNeedAudience = "pages_guests_need_audience"
)

// PagesPublisher is who did something, as the sharing routes name them.
type PagesPublisher struct {
	// Kind is member, service_account, pipeline or unknown.
	Kind string `json:"kind" yaml:"kind"`
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
}

// PagesGrant is one subject a site is shared with.
type PagesGrant struct {
	ID     string `json:"id" yaml:"id"`
	Kind   string `json:"kind" yaml:"kind"`
	UserID string `json:"user_id,omitempty" yaml:"user_id,omitempty"`
	// MemberID is a member's id in the organisation's member list, answered
	// only to a caller who may list members.
	MemberID  string `json:"member_id,omitempty" yaml:"member_id,omitempty"`
	Role      string `json:"role,omitempty" yaml:"role,omitempty"`
	ProjectID string `json:"project_id,omitempty" yaml:"project_id,omitempty"`
	// Group is a group grant's group, Email a guest's address and Domain a
	// domain grant's domain.
	Group  string `json:"group,omitempty" yaml:"group,omitempty"`
	Email  string `json:"email,omitempty" yaml:"email,omitempty"`
	Domain string `json:"domain,omitempty" yaml:"domain,omitempty"`
	// Name is the member's name (their address to a caller who may list
	// members), the role's or project's name, the group, the guest's name
	// or address, or the domain; empty when the platform does not name it
	// to this caller.
	Name         string `json:"name,omitempty" yaml:"name,omitempty"`
	IsNameHidden bool   `json:"is_name_hidden" yaml:"is_name_hidden"`
	SubjectState string `json:"subject_state" yaml:"subject_state"`
	// EndsAt is when the grant stops opening the site; nil never ends.
	EndsAt    *time.Time     `json:"ends_at" yaml:"ends_at"`
	HasEnded  bool           `json:"has_ended" yaml:"has_ended"`
	Owner     PagesPublisher `json:"owner" yaml:"owner"`
	CreatedBy PagesPublisher `json:"created_by" yaml:"created_by"`
	CreatedAt time.Time      `json:"created_at" yaml:"created_at"`
	// Source is where the grant was made: share (the web app), api, cli, mcp
	// or ask.
	Source string `json:"source" yaml:"source"`
}

// PagesSharing is who a site is shared with.
type PagesSharing struct {
	RawDocument `json:"-" yaml:"-"`
	Access      PagesSiteAccess `json:"access" yaml:"access"`
	// IsOpenOutside says whether people outside the organisation can open
	// the site (public or password); nil when its audience could not be
	// read.
	IsOpenOutside *bool `json:"is_open_outside" yaml:"is_open_outside"`
	// OutsideSince is when the site was opened outside, nil while it is not,
	// and for a site opened before Ankra recorded it.
	OutsideSince   *time.Time      `json:"outside_since" yaml:"outside_since"`
	OutsideSinceBy *PagesPublisher `json:"outside_since_by,omitempty" yaml:"outside_since_by,omitempty"`
	Grants         []PagesGrant    `json:"grants" yaml:"grants"`
}

// PagesGrantSubject names one subject a share adds: user_id for a member,
// role (a built-in role's slug or a custom role's id) for a role, project_id
// for a project, group (as the identity provider sends it) for a group,
// email for a guest and domain for a domain.
type PagesGrantSubject struct {
	Kind      string `json:"kind" yaml:"kind"`
	UserID    string `json:"user_id,omitempty" yaml:"user_id,omitempty"`
	Role      string `json:"role,omitempty" yaml:"role,omitempty"`
	ProjectID string `json:"project_id,omitempty" yaml:"project_id,omitempty"`
	Group     string `json:"group,omitempty" yaml:"group,omitempty"`
	Email     string `json:"email,omitempty" yaml:"email,omitempty"`
	Domain    string `json:"domain,omitempty" yaml:"domain,omitempty"`
}

// PagesGrantRefusal is why one subject of a share was refused.
type PagesGrantRefusal struct {
	Subject PagesGrantSubject `json:"subject" yaml:"subject"`
	Code    string            `json:"code" yaml:"code"`
	Message string            `json:"message" yaml:"message"`
}

// PagesAddGrantsRequest shares a site with subjects, all or nothing. A nil
// EndsAt never ends.
type PagesAddGrantsRequest struct {
	Subjects []PagesGrantSubject `json:"subjects"`
	EndsAt   *time.Time          `json:"ends_at"`
}

// PagesAddGrantsResult is the grants a share added, and what became of the
// share email of each member and guest it added.
type PagesAddGrantsResult struct {
	RawDocument `json:"-" yaml:"-"`
	Grants      []PagesGrant `json:"grants" yaml:"grants"`
	// Emails has one entry per member or guest grant the share emailed; a
	// group, role, project or domain is emailed to nobody.
	Emails []PagesShareEmail `json:"emails,omitempty" yaml:"emails,omitempty"`
}

// PagesShareEmailQueued is a share email on its way; any other outcome
// (suppressed, limited, no_address) went to nobody, and the grant was made
// all the same.
const PagesShareEmailQueued = "queued"

// PagesShareEmail is what became of one grant's share email.
type PagesShareEmail struct {
	GrantID string `json:"grant_id" yaml:"grant_id"`
	Outcome string `json:"outcome" yaml:"outcome"`
	// Message says it to the sharer; for anything but queued it says to
	// send the link themselves.
	Message string `json:"message" yaml:"message"`
}

// PagesShareCandidateMember is a member a site can be shared with.
type PagesShareCandidateMember struct {
	UserID string `json:"user_id" yaml:"user_id"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Email  string `json:"email" yaml:"email"`
}

// PagesShareCandidateRole is a role a site can be shared with.
type PagesShareCandidateRole struct {
	Role      string `json:"role" yaml:"role"`
	Name      string `json:"name" yaml:"name"`
	IsBuiltin bool   `json:"is_builtin" yaml:"is_builtin"`
}

// PagesShareCandidateProject is a project a site can be shared with.
type PagesShareCandidateProject struct {
	ProjectID string `json:"project_id" yaml:"project_id"`
	Name      string `json:"name" yaml:"name"`
}

// PagesShareCandidates is what a share can name for a query: at most five
// of each kind.
type PagesShareCandidates struct {
	RawDocument `json:"-" yaml:"-"`
	Members     []PagesShareCandidateMember  `json:"members" yaml:"members"`
	Roles       []PagesShareCandidateRole    `json:"roles" yaml:"roles"`
	Projects    []PagesShareCandidateProject `json:"projects" yaml:"projects"`
	// MembersByAddressOnly is true when the caller may not list the
	// organisation's members: a member is then found by their whole address
	// only.
	MembersByAddressOnly bool `json:"members_by_address_only" yaml:"members_by_address_only"`
}

// PagesHistoryItem is one line of a site's History.
type PagesHistoryItem struct {
	ID     string         `json:"id" yaml:"id"`
	Action string         `json:"action" yaml:"action"`
	At     time.Time      `json:"at" yaml:"at"`
	Actor  PagesPublisher `json:"actor" yaml:"actor"`
	// From and To are what the change moved from and to, for an access
	// change and a grant's end change.
	From    any            `json:"from,omitempty" yaml:"from,omitempty"`
	To      any            `json:"to,omitempty" yaml:"to,omitempty"`
	Details map[string]any `json:"details" yaml:"details"`
}

// PagesSiteHistory is one page of a site's History, newest first.
type PagesSiteHistory struct {
	RawDocument `json:"-" yaml:"-"`
	Items       []PagesHistoryItem `json:"items" yaml:"items"`
	NextCursor  *string            `json:"next_cursor" yaml:"next_cursor"`
}

// Rule keys, as the platform names them.
const (
	PagesRulePublicBy         = "public_by"
	PagesRuleGuestsBy         = "guests_by"
	PagesRuleGuestDomains     = "guest_domains"
	PagesRuleGuestLongestDays = "guest_longest_days"
	PagesRuleUnholdBy         = "unhold_by"
	PagesRuleNetworks         = "networks"
	PagesRuleDefaultAudience  = "default_audience"
)

// PagesRuleKeys lists the rules in the order the Rules page shows them.
var PagesRuleKeys = []string{PagesRulePublicBy, PagesRuleGuestsBy, PagesRuleGuestDomains, PagesRuleGuestLongestDays,
	PagesRuleUnholdBy, PagesRuleNetworks, PagesRuleDefaultAudience}

// PagesRules is the organisation's Pages rules.
type PagesRules struct {
	PublicBy         string   `json:"public_by" yaml:"public_by"`
	GuestsBy         string   `json:"guests_by" yaml:"guests_by"`
	GuestDomains     []string `json:"guest_domains" yaml:"guest_domains"`
	GuestLongestDays int      `json:"guest_longest_days" yaml:"guest_longest_days"`
	UnholdBy         string   `json:"unhold_by" yaml:"unhold_by"`
	Networks         []string `json:"networks" yaml:"networks"`
	DefaultAudience  string   `json:"default_audience" yaml:"default_audience"`
}

// PagesBreakingSite is a site open to anyone while the rules let nobody open
// one.
type PagesBreakingSite struct {
	Name      string `json:"name" yaml:"name"`
	URL       string `json:"url" yaml:"url"`
	Audience  string `json:"audience" yaml:"audience"`
	DecidedBy string `json:"decided_by" yaml:"decided_by"`
	Why       string `json:"why" yaml:"why"`
}

// PagesBreakingGuest is a guest or a whole domain the rules no longer allow.
type PagesBreakingGuest struct {
	Site    string     `json:"site" yaml:"site"`
	GrantID string     `json:"grant_id" yaml:"grant_id"`
	Kind    string     `json:"kind" yaml:"kind"`
	Subject string     `json:"subject" yaml:"subject"`
	EndsAt  *time.Time `json:"ends_at" yaml:"ends_at"`
	Why     string     `json:"why" yaml:"why"`
}

// PagesBreakingReleaser is a member who can put a held version live before a
// rule change and could not after it: they hold security.manage, and the
// unhold_by rule the change puts in force refuses them.
type PagesBreakingReleaser struct {
	// Member is the member, named as the platform names them to the caller.
	Member PagesPublisher `json:"member" yaml:"member"`
	// Why is the platform's reason the change takes releasing from them.
	Why string `json:"why" yaml:"why"`
}

// PagesClosedSite is a site nobody can open: its own networks share no
// address with the networks the rules allow.
type PagesClosedSite struct {
	Name            string   `json:"name" yaml:"name"`
	URL             string   `json:"url" yaml:"url"`
	AllowedNetworks []string `json:"allowed_networks" yaml:"allowed_networks"`
	Why             string   `json:"why" yaml:"why"`
}

// PagesRulesBreaking is what breaks a rule set.
type PagesRulesBreaking struct {
	Sites  []PagesBreakingSite  `json:"sites" yaml:"sites"`
	Guests []PagesBreakingGuest `json:"guests" yaml:"guests"`
	// ClosedSites are the sites the networks rule leaves open to nobody. They
	// break no rule: the two lists together let nobody in. A platform where a
	// site has no networks of its own leaves the field out.
	ClosedSites []PagesClosedSite `json:"closed_sites,omitempty" yaml:"closed_sites,omitempty"`
	// Releasers are the members a rule change, dry run or saved, stops from
	// putting a held version live, the first 100 (cluster#8183). Saving the
	// first rule of any key puts the default unhold_by (admins) in force, so
	// that change lists them too. A read lists none, as an empty, non-nil
	// slice; a platform that does not hold a release to unhold_by leaves the
	// field out, and it decodes as nil, as a null does.
	Releasers []PagesBreakingReleaser `json:"releasers,omitempty" yaml:"releasers,omitempty"`
	// ReleasersLeftOut is how many more members than Releasers lists the
	// change stops.
	ReleasersLeftOut int `json:"releasers_left_out,omitempty" yaml:"releasers_left_out,omitempty"`
	// ReleasersUnknown is true when the change was saved but whom it stops
	// could not be read: Releasers is then empty and says nothing about them.
	// A dry run that cannot read them fails instead.
	ReleasersUnknown bool `json:"releasers_unknown,omitempty" yaml:"releasers_unknown,omitempty"`
}

// PagesRuleChange is one saved rule change.
type PagesRuleChange struct {
	ID        string          `json:"id" yaml:"id"`
	At        time.Time       `json:"at" yaml:"at"`
	Actor     string          `json:"actor" yaml:"actor"`
	Key       string          `json:"key" yaml:"key"`
	Text      string          `json:"text" yaml:"text"`
	From      json.RawMessage `json:"from" yaml:"-"`
	To        json.RawMessage `json:"to" yaml:"-"`
	FromWords string          `json:"from_words" yaml:"from_words"`
	ToWords   string          `json:"to_words" yaml:"to_words"`
	// Version is the rules' version the change produced.
	Version int `json:"version" yaml:"version"`
	// Undoes is the change this one put back, if it was an Undo.
	Undoes   string `json:"undoes,omitempty" yaml:"undoes,omitempty"`
	IsUndone bool   `json:"undone" yaml:"undone"`
}

// PagesRulesAnswer is the organisation's rules with what breaks them and
// the latest changes.
type PagesRulesAnswer struct {
	RawDocument `json:"-" yaml:"-"`
	Rules       PagesRules `json:"rules" yaml:"rules"`
	// Version is what a change names as expected_version: 0 while the
	// organisation has saved no rule.
	Version int `json:"version" yaml:"version"`
	// InForce is false while the organisation has saved no rule: the rules
	// are the defaults and no site is held to them yet.
	InForce   bool               `json:"in_force" yaml:"in_force"`
	UpdatedAt *time.Time         `json:"updated_at" yaml:"updated_at"`
	Breaking  PagesRulesBreaking `json:"breaking" yaml:"breaking"`
	// Change is what a change changed, or would change on a dry run; nil on
	// a read and on a change to the value the rule already has.
	Change  *PagesRuleChange  `json:"change" yaml:"change"`
	DryRun  bool              `json:"dry_run" yaml:"dry_run"`
	Changes []PagesRuleChange `json:"changes" yaml:"changes"`
}

// PagesRuleRequest changes one rule. ExpectedVersion is the version the
// change was made against, the current one; Undoes names the change an Undo
// puts back, whose from is Value.
type PagesRuleRequest struct {
	Key             string          `json:"key"`
	Value           json.RawMessage `json:"value"`
	ExpectedVersion int             `json:"expected_version"`
	DryRun          bool            `json:"dry_run,omitempty"`
	Undoes          string          `json:"undoes,omitempty"`
}

const pagesRulesPath = "/api/v1/org/pages/rules"

const pagesShareCandidatesPath = "/api/v1/org/pages/share-candidates"

// GetPagesSharing answers who the site is shared with.
func (c *Client) GetPagesSharing(ctx context.Context, siteName string) (*PagesSharing, error) {
	var out PagesSharing
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.pagesSiteURL(siteName)+"/sharing", nil,
		&out); requestError != nil {
		return nil, pagesSharingRouteError(requestError)
	}
	return &out, nil
}

// AddPagesGrants shares the site with the subjects, all or nothing. A
// refused subject is a PagesError carrying every refusal in Refusals, and
// nothing is shared.
func (c *Client) AddPagesGrants(ctx context.Context, siteName string,
	request PagesAddGrantsRequest) (*PagesAddGrantsResult, error) {
	var out PagesAddGrantsResult
	if requestError := c.doPagesJSON(ctx, http.MethodPost, c.pagesSiteURL(siteName)+"/grants", request,
		&out); requestError != nil {
		return nil, unknownOutcome(pagesSharingRouteError(requestError), "share site "+siteName, "ankra pages sharing "+siteName,
			"be refused as already shared")
	}
	return &out, nil
}

// RemovePagesGrant stops sharing the site with one grant's subject.
func (c *Client) RemovePagesGrant(ctx context.Context, siteName string, grantID string) error {
	return pagesSharingRouteError(c.doPagesJSON(ctx, http.MethodDelete,
		c.pagesSiteURL(siteName)+"/grants/"+neturl.PathEscape(grantID), nil, nil))
}

// GetPagesSiteHistory answers the newest lines of the site's History, at
// most limit of them (0 for the platform's default).
func (c *Client) GetPagesSiteHistory(ctx context.Context, siteName string, limit int) (*PagesSiteHistory, error) {
	target := c.pagesSiteURL(siteName) + "/history"
	if limit > 0 {
		target += "?limit=" + strconv.Itoa(limit)
	}
	var out PagesSiteHistory
	if requestError := c.doPagesJSON(ctx, http.MethodGet, target, nil, &out); requestError != nil {
		return nil, pagesSharingRouteError(requestError)
	}
	return &out, nil
}

// ListPagesShareCandidates answers the members, roles and projects whose
// name holds the query. It needs the permission to deploy a site.
func (c *Client) ListPagesShareCandidates(ctx context.Context, query string) (*PagesShareCandidates, error) {
	var out PagesShareCandidates
	if requestError := c.doPagesJSON(ctx, http.MethodGet,
		c.BaseURL+pagesShareCandidatesPath+"?q="+neturl.QueryEscape(query), nil, &out); requestError != nil {
		return nil, pagesSharingRouteError(requestError)
	}
	return &out, nil
}

// GetPagesRules answers the organisation's Pages rules, what breaks them and
// the latest changes.
func (c *Client) GetPagesRules(ctx context.Context) (*PagesRulesAnswer, error) {
	var out PagesRulesAnswer
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.BaseURL+pagesRulesPath, nil, &out); requestError != nil {
		return nil, pagesSharingRouteError(requestError)
	}
	return &out, nil
}

// SetPagesRule changes one rule, or on a dry run answers what the change
// would be and break without saving it.
func (c *Client) SetPagesRule(ctx context.Context, request PagesRuleRequest) (*PagesRulesAnswer, error) {
	var out PagesRulesAnswer
	if requestError := c.doPagesJSON(ctx, http.MethodPut, c.BaseURL+pagesRulesPath, request,
		&out); requestError != nil {
		requestError = pagesSharingRouteError(requestError)
		if request.DryRun {
			return nil, requestError
		}
		return nil, unknownOutcome(requestError, "change the Pages rule "+request.Key, "ankra pages rules",
			"be refused as stale")
	}
	return &out, nil
}

// pagesSharingRouteError tells a platform without the sharing and rules
// routes from one that refused the request: such a platform answers 404
// without a Pages code (which reads as no Pages at all) or 405. Both read as
// sharing not being available, like an organisation that has it off.
func pagesSharingRouteError(requestError error) error {
	if requestError == nil {
		return nil
	}
	var unexpected *UnexpectedResponseError
	isMethodNotAllowed := errors.As(requestError, &unexpected) && unexpected.StatusCode == http.StatusMethodNotAllowed
	if IsPagesError(requestError, PagesCodeNotAvailable) || isMethodNotAllowed {
		statusCode := http.StatusNotFound
		if isMethodNotAllowed {
			statusCode = http.StatusMethodNotAllowed
		}
		return &PagesError{StatusCode: statusCode, Code: PagesCodeSharingUnavailable,
			Message: "Sharing a site with named people is not available on this Ankra platform yet."}
	}
	return requestError
}

// PagesOrganisationRole is one role of the organisation, built-in or custom,
// as GET /api/v1/org/organisation/roles answers it. A role grant names a
// built-in role by its slug and a custom role by its id.
type PagesOrganisationRole struct {
	ID        string `json:"id" yaml:"id"`
	Slug      string `json:"slug" yaml:"slug"`
	Name      string `json:"name" yaml:"name"`
	IsBuiltin bool   `json:"builtin" yaml:"builtin"`
}

const organisationRolesPath = "/api/v1/org/organisation/roles"

// ListOrganisationRoles answers every role of the organisation, built-in and
// custom. It needs members.read, which a member who may share a site does
// not always hold: a share falls back to it only when the share candidates
// may have left a role out.
func (c *Client) ListOrganisationRoles(ctx context.Context) ([]PagesOrganisationRole, error) {
	var out struct {
		Roles []PagesOrganisationRole `json:"roles"`
	}
	if requestError := c.doPagesJSON(ctx, http.MethodGet, c.BaseURL+organisationRolesPath, nil,
		&out); requestError != nil {
		return nil, requestError
	}
	return out.Roles, nil
}
