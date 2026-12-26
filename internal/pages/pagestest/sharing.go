package pagestest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"
)

// The sharing and rules routes of the fake (cluster pagesitesapi sharing.go
// and rules.go): grants of members, roles, projects, single sign-on groups,
// guests and domains (held to an end, and refused on a site with a password,
// as usecase/pagesites guests.go does), share emails, share candidates, a
// site's History, and the organisation's Pages rules with dry run, version
// and Undo of the latest change of a rule. Every route answers 404
// pages_sharing_unavailable until EnableSharing.

const (
	rulesPath             = "/api/v1/org/pages/rules"
	shareCandidatesPath   = "/api/v1/org/pages/share-candidates"
	projectsPath          = "/api/v1/org/projects"
	organisationRolesPath = "/api/v1/org/organisation/roles"
	organisationsPath     = "/api/v1/org/organisation"
)

// OrganisationID is the id of the fake's organisation, the one the caller
// acts in.
const OrganisationID = "0f0f0f0f-0000-4000-8000-000000000001"

// sharingUnavailableMessage is the platform's sentence while pages_sharing is
// off.
const sharingUnavailableMessage = "Sharing a site with named people is not available for this organisation yet."

// Actor is the name the fake records as whoever acts.
const Actor = "ada@example.com"

type sharingState struct {
	enabled     bool
	lacksRoutes bool
	members     []client.PagesShareCandidateMember
	// memberIDs is each member's id in the organisation's member list, by
	// their sign-in user id: the platform lists members by another id than
	// the one a grant names them by.
	memberIDs map[string]string
	// memberStatus is a member's status in the member list, by sign-in user
	// id, when it is not active; such a member is no share candidate.
	memberStatus map[string]string
	builtinRoles []client.PagesOrganisationRole
	customRoles  []client.PagesOrganisationRole
	rolesRefused bool
	// membersRefused makes the organisation's member list answer 500.
	membersRefused bool
	projects       []client.PagesShareCandidateProject
	// groups are the single sign-on groups the organisation knows.
	groups []string
	// guestRefusals refuses a guest or a domain at a domain, as the
	// organisation's rules would.
	guestRefusals map[string]client.PagesGrantRefusal
	// emailsLimited answers every share email as not sent: the daily limit
	// is reached.
	emailsLimited bool
	// guestAddressesHidden shows guests as the platform shows them to a
	// caller who may not share sites at the organisation itself: no address,
	// named "A guest".
	guestAddressesHidden bool
	// membersHidden answers as the platform answers a caller who may not
	// list the organisation's members (HideMembers).
	membersHidden bool
	grants        map[string][]client.PagesGrant
	history       map[string][]client.PagesHistoryItem
	grantBodies   []map[string]any
	rules         client.PagesRules
	rulesVersion  int
	changes       []client.PagesRuleChange
	ruleBodies    []map[string]any
	nextID        int
	// actsOnUnholdBy makes the fake a platform that holds releasing a held
	// version to the unhold_by rule (cluster#8183, ActOnUnholdBy).
	actsOnUnholdBy bool
	releaseHolders []ReleaseHolder
	callerIsAdmin  bool
	// savedReleasers and dryRunReleasers are how a saved change's answer and
	// a dry run's give their releasers: "" as a list, "unknown", "null" or
	// "absent" (AnswerReleasers).
	savedReleasers  string
	dryRunReleasers string
	// releasersShown caps a change's releasers list, with
	// releasers_left_out counting the rest; 0 lists every one
	// (CapReleasers).
	releasersShown int
}

// AnswerReleasers makes a saved change's answer (saved) and a dry run's
// (dryRun) say it could not read their releasers: an empty list with
// releasers_unknown ("unknown", as cluster#8183 says it), null ("null") or
// no list ("absent"); "" lists them.
func (fake *Server) AnswerReleasers(saved string, dryRun string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.savedReleasers, fake.sharing.dryRunReleasers = saved, dryRun
}

// CapReleasers makes a change's answer list at most shown releasers, with
// releasers_left_out counting the rest.
func (fake *Server) CapReleasers(shown int) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.releasersShown = shown
}

// ReleaseHolder is a member who holds security.manage, the permission a
// release asks, and whether they are an owner or admin too.
type ReleaseHolder struct {
	Name    string
	IsAdmin bool
}

// ActOnUnholdBy makes the fake a platform that holds releasing a held version
// to the unhold_by rule while the rules are in force (cluster#8183): every
// rules answer lists in breaking.releasers which of holders a change stops
// from releasing (none on a read), and a release by the CLI's caller, an
// owner or admin when callerIsAdmin, that the rule does not let them make is
// refused with pages_release_not_allowed. Without it the fake is a platform
// from before, which leaves releasers out.
func (fake *Server) ActOnUnholdBy(callerIsAdmin bool, holders ...ReleaseHolder) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.actsOnUnholdBy = true
	fake.sharing.callerIsAdmin = callerIsAdmin
	fake.sharing.releaseHolders = append([]ReleaseHolder(nil), holders...)
}

// isReleaseAllowed is cluster pagesites isReleaseAllowed: rules not in force
// let everyone who holds security.manage release.
func isReleaseAllowed(rules client.PagesRules, isInForce bool, isAdmin bool) bool {
	if !isInForce {
		return true
	}
	switch rules.UnholdBy {
	case "publishers":
		return true
	case "admins":
		return isAdmin
	}
	return false
}

// releaseRefusalLocked is the platform's refusal of a release the unhold_by
// rule does not let the caller make; empty when it lets them.
func (fake *Server) releaseRefusalLocked() string {
	rules := fake.rulesLocked()
	// The platform holds a release to the rules only while the organisation's
	// pages_sharing flag is on.
	if !fake.sharing.actsOnUnholdBy || !fake.sharing.enabled ||
		isReleaseAllowed(rules, fake.sharing.rulesVersion > 0, fake.sharing.callerIsAdmin) {
		return ""
	}
	who := "Your organisation's Pages rules let nobody put a held version live."
	if rules.UnholdBy == "admins" {
		who = "Your organisation's Pages rules let only owners and admins put a held version live."
	}
	return who + " An owner or admin can change who may on the Pages Rules page, or with " +
		"'ankra pages rules set unhold_by <publishers|admins|nobody>'."
}

// releasersLocked are the holders a change of key to value, from the rules as
// they stand, stops from releasing, as cluster breakingReleasers lists them;
// nil on a platform from before cluster#8183.
func (fake *Server) releasersLocked(key string, value json.RawMessage) []client.PagesBreakingReleaser {
	if !fake.sharing.actsOnUnholdBy {
		return nil
	}
	before, wasInForce := fake.rulesLocked(), fake.sharing.rulesVersion > 0
	before.GuestDomains = append([]string(nil), before.GuestDomains...)
	before.Networks = append([]string(nil), before.Networks...)
	after := withRule(before, key, value)
	why := "the rules would let nobody put a held version live"
	if after.UnholdBy == "admins" {
		why = "they are not an owner or admin, and the rules would let only owners and admins put a held version live"
	}
	releasers := []client.PagesBreakingReleaser{}
	for _, holder := range fake.sharing.releaseHolders {
		if isReleaseAllowed(before, wasInForce, holder.IsAdmin) && !isReleaseAllowed(after, true, holder.IsAdmin) {
			releasers = append(releasers, client.PagesBreakingReleaser{
				Member: client.PagesPublisher{Kind: "member", Name: holder.Name}, Why: why})
		}
	}
	return releasers
}

// EnableSharing turns the organisation's pages_sharing flag on.
func (fake *Server) EnableSharing() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.enabled = true
}

// LackSharingRoutes makes the fake a platform with no sharing or rules routes
// at all.
func (fake *Server) LackSharingRoutes() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.lacksRoutes = true
}

// AddMember adds a member of the organisation that can be shared with.
func (fake *Server) AddMember(userID string, name string, email string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.members = append(fake.sharing.members, client.PagesShareCandidateMember{UserID: userID, Name: name,
		Email: email})
	if fake.sharing.memberIDs == nil {
		fake.sharing.memberIDs = map[string]string{}
	}
	fake.sharing.memberIDs[userID] = fmt.Sprintf("0e0e0e0e-0000-4000-8000-%012d", len(fake.sharing.members))
}

// RefuseMemberList makes the organisation's member list answer 500.
func (fake *Server) RefuseMemberList() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.membersRefused = true
}

// SetMemberStatus sets a member's status in the organisation's member list,
// such as "left" or "pending"; a member who is not active is no share
// candidate.
func (fake *Server) SetMemberStatus(userID string, status string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if fake.sharing.memberStatus == nil {
		fake.sharing.memberStatus = map[string]string{}
	}
	fake.sharing.memberStatus[userID] = status
}

// OrganisationMemberID answers the id the organisation's member list
// ('ankra org members -o json') gives the member with the sign-in user id.
func (fake *Server) OrganisationMemberID(userID string) string {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.sharing.memberIDs[userID]
}

// AddBuiltinRole adds a built-in role, which a grant names by slug.
func (fake *Server) AddBuiltinRole(slug string, name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.builtinRoles = append(fake.sharing.builtinRoles, client.PagesOrganisationRole{Slug: slug, Name: name,
		IsBuiltin: true})
}

// AddCustomRole adds a custom role, which a grant names by id.
func (fake *Server) AddCustomRole(id string, slug string, name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.customRoles = append(fake.sharing.customRoles, client.PagesOrganisationRole{ID: id, Slug: slug,
		Name: name})
}

// RefuseRoleList makes the organisation's role list answer 403, as it does
// to a member without members.read.
func (fake *Server) RefuseRoleList() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.rolesRefused = true
}

// AddProject adds a project that can be shared with.
func (fake *Server) AddProject(projectID string, name string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.projects = append(fake.sharing.projects, client.PagesShareCandidateProject{ProjectID: projectID,
		Name: name})
}

// AddGroup adds a single sign-on group the organisation knows: one a sign-in
// asserted, or one mapped to a role.
func (fake *Server) AddGroup(group string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.groups = append(fake.sharing.groups, group)
}

// RefuseGuestsAt refuses every guest and domain at the domain with the code
// and message, as the organisation's Pages rules or the platform's lists
// would.
func (fake *Server) RefuseGuestsAt(domain string, code string, message string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if fake.sharing.guestRefusals == nil {
		fake.sharing.guestRefusals = map[string]client.PagesGrantRefusal{}
	}
	fake.sharing.guestRefusals[domain] = client.PagesGrantRefusal{Code: code, Message: message}
}

// LimitShareEmails answers every share email as held back by the daily
// limit; the grants are made all the same.
func (fake *Server) LimitShareEmails() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.emailsLimited = true
}

// Grants answers the site's live grants.
func (fake *Server) Grants(siteName string) []client.PagesGrant {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]client.PagesGrant(nil), fake.sharing.grants[siteName]...)
}

// PutGrant gives the site a grant as it is, one made outside the CLI or
// before the site's audience changed. An empty id or subject state is filled
// in.
func (fake *Server) PutGrant(siteName string, grant client.PagesGrant) client.PagesGrant {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if grant.ID == "" {
		grant.ID = fake.newIDLocked()
	}
	if grant.SubjectState == "" {
		grant.SubjectState = client.PagesSubjectCurrent
	}
	if fake.sharing.grants == nil {
		fake.sharing.grants = map[string][]client.PagesGrant{}
	}
	fake.sharing.grants[siteName] = append(fake.sharing.grants[siteName], grant)
	return grant
}

// HideGuestAddresses makes the fake answer guests as the platform answers
// them to a caller without deploy rights at the organisation itself (cluster
// usecase/pagesites sharing.go grantView): with no address, named "A guest".
func (fake *Server) HideGuestAddresses() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.guestAddressesHidden = true
}

// HideMembers makes the fake answer as the platform answers a caller who may
// not list the organisation's members (cluster usecase/pagesites sharing.go
// subjectVisibility): a member's grant has no member id and does not show
// their address, and the share candidates find a member only by their whole
// address. The organisation's member list still answers.
func (fake *Server) HideMembers() {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.sharing.membersHidden = true
}

// grantViewsLocked is the grants as the caller is shown them. A member's
// grant has their member id only while they are an active member, and only
// for a caller who may list members.
func (fake *Server) grantViewsLocked(grants []client.PagesGrant) []client.PagesGrant {
	views := make([]client.PagesGrant, 0, len(grants))
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantGuest && fake.sharing.guestAddressesHidden {
			grant.Email, grant.Name, grant.IsNameHidden = "", "A guest", true
		}
		if _, isInactive := fake.sharing.memberStatus[grant.UserID]; grant.Kind == client.PagesGrantMember &&
			!isInactive && !fake.sharing.membersHidden {
			grant.MemberID = fake.sharing.memberIDs[grant.UserID]
		}
		if grant.Kind == client.PagesGrantMember && fake.sharing.membersHidden {
			grant.Name = ""
		}
		views = append(views, grant)
	}
	return views
}

// LoseGrantSubjects makes the subject of each of the site's grants one the
// organisation no longer has: a member who left, a deleted role or project.
func (fake *Server) LoseGrantSubjects(siteName string) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for index := range fake.sharing.grants[siteName] {
		fake.sharing.grants[siteName][index].SubjectState = client.PagesSubjectGone
	}
}

// GrantBodies answers every share request body, decoded as sent.
func (fake *Server) GrantBodies() []map[string]any {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]map[string]any(nil), fake.sharing.grantBodies...)
}

// RuleBodies answers every rule change request body, decoded as sent.
func (fake *Server) RuleBodies() []map[string]any {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return append([]map[string]any(nil), fake.sharing.ruleBodies...)
}

// Rules answers the organisation's rules and their version.
func (fake *Server) Rules() (client.PagesRules, int) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	return fake.rulesLocked(), fake.sharing.rulesVersion
}

// ChangeRuleBehindTheCLI makes a rule change as another member would,
// between two of the client's requests.
func (fake *Server) ChangeRuleBehindTheCLI(key string, value any) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	encoded, _ := json.Marshal(value)
	fake.saveRuleLocked(key, encoded, "")
}

func (fake *Server) rulesLocked() client.PagesRules {
	if fake.sharing.rulesVersion == 0 {
		return client.PagesRules{PublicBy: "publishers", GuestsBy: "publishers", GuestDomains: []string{},
			GuestLongestDays: 90, UnholdBy: "admins", Networks: []string{}, DefaultAudience: client.PagesAccessOrganisation}
	}
	return fake.sharing.rules
}

func (fake *Server) newIDLocked() string {
	fake.sharing.nextID++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", fake.sharing.nextID)
}

// serveSharing answers the sharing and rules routes; false leaves the
// request to the other routes.
func (fake *Server) serveSharing(writer http.ResponseWriter, request *http.Request) bool {
	path := request.URL.Path
	switch {
	case path == projectsPath && request.Method == http.MethodGet:
		projects := make([]map[string]any, 0, len(fake.sharing.projects))
		for _, project := range fake.sharing.projects {
			projects = append(projects, map[string]any{"id": project.ProjectID, "name": project.Name})
		}
		writeJSON(writer, http.StatusOK, map[string]any{"projects": projects})
		return true
	case path == organisationRolesPath && request.Method == http.MethodGet:
		if fake.sharing.rolesRefused {
			writeJSON(writer, http.StatusForbidden, map[string]any{"code": "permission_denied",
				"detail": "permission_denied"})
			return true
		}
		roles := append(append([]client.PagesOrganisationRole{}, fake.sharing.builtinRoles...),
			fake.sharing.customRoles...)
		writeJSON(writer, http.StatusOK, map[string]any{"roles": roles})
		return true
	case path == organisationsPath && request.Method == http.MethodGet:
		writeJSON(writer, http.StatusOK, []map[string]any{{"organisation_id": OrganisationID, "name": "Example",
			"user_current": true, "status": "active", "role": "admin"}})
		return true
	case strings.HasPrefix(path, organisationsPath+"/") && request.Method == http.MethodGet &&
		!strings.Contains(strings.TrimPrefix(path, organisationsPath+"/"), "/"):
		fake.organisation(writer)
		return true
	}
	isOrganisationRoute := path == rulesPath || path == shareCandidatesPath
	var siteName string
	var rest []string
	if !isOrganisationRoute {
		trimmed := strings.Trim(strings.TrimPrefix(path, sitesPrefix), "/")
		segments := strings.Split(trimmed, "/")
		if !strings.HasPrefix(path, sitesPrefix+"/") || len(segments) < 2 {
			return false
		}
		switch segments[1] {
		case "sharing", "grants", "history":
		default:
			return false
		}
		siteName, rest = segments[0], segments[1:]
	}
	if fake.sharing.lacksRoutes {
		http.NotFound(writer, request)
		return true
	}
	if !fake.sharing.enabled {
		writeProblem(writer, http.StatusNotFound, client.PagesCodeSharingUnavailable, sharingUnavailableMessage, nil)
		return true
	}
	switch {
	case path == shareCandidatesPath && request.Method == http.MethodGet:
		fake.shareCandidates(writer, request.URL.Query().Get("q"))
	case path == rulesPath && request.Method == http.MethodGet:
		writeJSON(writer, http.StatusOK, fake.rulesAnswerLocked(nil, false, nil))
	case path == rulesPath && request.Method == http.MethodPut:
		fake.setRule(writer, request)
	case len(rest) == 1 && rest[0] == "sharing" && request.Method == http.MethodGet:
		fake.withSite(writer, siteName, func(site *fakeSite) { fake.getSharing(writer, site) })
	case len(rest) == 1 && rest[0] == "history" && request.Method == http.MethodGet:
		fake.withSite(writer, siteName, func(site *fakeSite) { fake.getHistory(writer, request, site) })
	case len(rest) == 1 && rest[0] == "grants" && request.Method == http.MethodPost:
		fake.withSite(writer, siteName, func(site *fakeSite) { fake.addGrants(writer, request, site) })
	case len(rest) == 2 && rest[0] == "grants" && request.Method == http.MethodDelete:
		fake.withSite(writer, siteName, func(site *fakeSite) { fake.removeGrant(writer, site, rest[1]) })
	default:
		http.NotFound(writer, request)
	}
	return true
}

// organisation answers the organisation with its member list as the platform
// does (usecase/organisation OrganisationFull): each member under users, by
// their id in the organisation, never by the sign-in user id a grant names.
func (fake *Server) organisation(writer http.ResponseWriter) {
	if fake.sharing.membersRefused {
		writeJSON(writer, http.StatusInternalServerError, map[string]any{"detail": "the member list is unavailable"})
		return
	}
	users := make([]map[string]any, 0, len(fake.sharing.members))
	for _, member := range fake.sharing.members {
		var displayName, email any
		if member.Name != "" {
			displayName = member.Name
		}
		if member.Email != "" {
			email = member.Email
		}
		status := "active"
		if recorded, isSet := fake.sharing.memberStatus[member.UserID]; isSet {
			status = recorded
		}
		users = append(users, map[string]any{"id": fake.sharing.memberIDs[member.UserID], "invite_id": nil,
			"email": email, "status": status, "role": "member", "user_current": false,
			"display_name": displayName})
	}
	writeJSON(writer, http.StatusOK, map[string]any{"organisation_id": OrganisationID, "name": "Example",
		"slug": "example", "users": users, "created_at": "2026-01-01T00:00:00"})
}

// shareCandidates answers as the platform's share box does
// (usecase/pagesites ShareCandidates over enginekit/pagesites
// sharecandidates.go): members whose name or address holds the query, the
// built-in roles whose name or slug holds it, by slug, then custom roles whose
// name or slug holds it, by id, and projects whose name holds it, by id; at
// most five of each kind, in name order. Ids never match.
func (fake *Server) shareCandidates(writer http.ResponseWriter, query string) {
	lowered := strings.ToLower(strings.TrimSpace(query))
	candidates := client.PagesShareCandidates{Members: []client.PagesShareCandidateMember{},
		Roles: []client.PagesShareCandidateRole{}, Projects: []client.PagesShareCandidateProject{}}
	holds := func(values ...string) bool {
		for _, value := range values {
			if lowered == "" || strings.Contains(strings.ToLower(value), lowered) {
				return true
			}
		}
		return false
	}
	members := append([]client.PagesShareCandidateMember(nil), fake.sharing.members...)
	sort.SliceStable(members, func(left, right int) bool {
		return strings.ToLower(members[left].Name) < strings.ToLower(members[right].Name)
	})
	for _, member := range members {
		if _, isInactive := fake.sharing.memberStatus[member.UserID]; isInactive || member.Email == "" {
			continue
		}
		if fake.sharing.membersHidden && !strings.EqualFold(member.Email, lowered) {
			continue
		}
		if holds(member.Name, member.Email) && len(candidates.Members) < 5 {
			candidates.Members = append(candidates.Members, member)
		}
	}
	for _, role := range fake.sharing.builtinRoles {
		if holds(role.Name, role.Slug) && len(candidates.Roles) < 5 {
			candidates.Roles = append(candidates.Roles, client.PagesShareCandidateRole{Role: role.Slug, Name: role.Name,
				IsBuiltin: true})
		}
	}
	custom := append([]client.PagesOrganisationRole(nil), fake.sharing.customRoles...)
	sort.SliceStable(custom, func(left, right int) bool {
		return strings.ToLower(custom[left].Name) < strings.ToLower(custom[right].Name)
	})
	for _, role := range custom {
		if holds(role.Name, role.Slug) && len(candidates.Roles) < 5 {
			candidates.Roles = append(candidates.Roles, client.PagesShareCandidateRole{Role: role.ID, Name: role.Name})
		}
	}
	projects := append([]client.PagesShareCandidateProject(nil), fake.sharing.projects...)
	sort.SliceStable(projects, func(left, right int) bool {
		return strings.ToLower(projects[left].Name) < strings.ToLower(projects[right].Name)
	})
	for _, project := range projects {
		if holds(project.Name) && len(candidates.Projects) < 5 {
			candidates.Projects = append(candidates.Projects, project)
		}
	}
	writeJSON(writer, http.StatusOK, candidates)
}

func (fake *Server) getSharing(writer http.ResponseWriter, site *fakeSite) {
	access := fake.accessView(site)
	mode, _ := access["mode"].(string)
	isOutside := mode == client.PagesAccessPublic || mode == client.PagesAccessPassword
	grants := fake.grantViewsLocked(fake.sharing.grants[site.name])
	writeJSON(writer, http.StatusOK, map[string]any{"access": access, "is_open_outside": isOutside,
		"outside_since": nil, "grants": grants})
}

func (fake *Server) getHistory(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	limit := 50
	if raw := request.URL.Query().Get("limit"); raw != "" {
		parsed, parseError := strconv.Atoi(raw)
		if parseError != nil {
			writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "limit must be a number.", nil)
			return
		}
		limit = parsed
	}
	lines := fake.sharing.history[site.name]
	items := make([]client.PagesHistoryItem, 0, len(lines))
	for index := len(lines) - 1; index >= 0 && len(items) < limit; index-- {
		items = append(items, lines[index])
	}
	var nextCursor *string
	if len(lines) > limit {
		cursor := "more"
		nextCursor = &cursor
	}
	writeJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

func (fake *Server) recordLocked(site *fakeSite, action string, details map[string]any) {
	if fake.sharing.history == nil {
		fake.sharing.history = map[string][]client.PagesHistoryItem{}
	}
	fake.sharing.history[site.name] = append(fake.sharing.history[site.name], client.PagesHistoryItem{
		ID: fake.newIDLocked(), Action: action, At: fake.clockLocked(),
		Actor: client.PagesPublisher{Kind: "member", Name: Actor}, Details: details})
}

func (fake *Server) addGrants(writer http.ResponseWriter, request *http.Request, site *fakeSite) {
	raw, readError := io.ReadAll(request.Body)
	var decoded map[string]any
	if readError != nil || json.Unmarshal(raw, &decoded) != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	fake.sharing.grantBodies = append(fake.sharing.grantBodies, decoded)
	var body client.PagesAddGrantsRequest
	_ = json.Unmarshal(raw, &body)
	if body.EndsAt != nil && !body.EndsAt.After(time.Now()) {
		writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeGrantEndInvalid,
			"ends_at must be in the future, or null for a grant that never ends.", nil)
		return
	}
	var refusals []client.PagesGrantRefusal
	added := make([]client.PagesGrant, 0, len(body.Subjects))
	isNamed := map[client.PagesGrantSubject]bool{}
	for _, requested := range body.Subjects {
		if refusal := fake.refuseGuestLocked(site, requested, body.EndsAt); refusal != nil {
			refusals = append(refusals, *refusal)
			continue
		}
		subject := fake.memberByMemberIDLocked(fake.asMemberWhenOneHoldsItLocked(requested))
		name, isKnown := fake.subjectNameLocked(subject)
		switch {
		case !isKnown:
			refusals = append(refusals, client.PagesGrantRefusal{Subject: requested, Code: client.PagesCodeGrantSubjectInvalid,
				Message: "No such " + subject.Kind + " in the organisation."})
			continue
		case isNamed[subject]:
			refusals = append(refusals, client.PagesGrantRefusal{Subject: requested, Code: client.PagesCodeGrantSubjectInvalid,
				Message: "This id belongs to a member the request already names."})
			continue
		case fake.hasGrantLocked(site.name, subject):
			refusals = append(refusals, client.PagesGrantRefusal{Subject: requested, Code: client.PagesCodeGrantExists,
				Message: "The site is already shared with " + name + "."})
			continue
		}
		isNamed[subject] = true
		added = append(added, client.PagesGrant{ID: fake.newIDLocked(), Kind: subject.Kind, UserID: subject.UserID,
			Role: subject.Role, ProjectID: subject.ProjectID, Group: subject.Group, Email: subject.Email,
			Domain: subject.Domain, Name: name, SubjectState: client.PagesSubjectCurrent,
			EndsAt: body.EndsAt, Owner: client.PagesPublisher{Kind: "member", Name: Actor},
			CreatedBy: client.PagesPublisher{Kind: "member", Name: Actor}, CreatedAt: fake.clockLocked(), Source: "cli"})
	}
	if len(refusals) > 0 {
		statusCode, code, message := http.StatusUnprocessableEntity, refusals[0].Code, refusals[0].Message
		allExist, allGuestsNotAllowed := true, true
		for _, refusal := range refusals {
			allExist = allExist && refusal.Code == client.PagesCodeGrantExists
			allGuestsNotAllowed = allGuestsNotAllowed && refusal.Code == client.PagesCodeGuestsNotAllowed
		}
		switch {
		case allExist:
			statusCode = http.StatusConflict
		case allGuestsNotAllowed:
			statusCode = http.StatusForbidden
		}
		if len(refusals) > 1 {
			message = fmt.Sprintf("%d subjects were refused.", len(refusals))
			if !allExist {
				code = client.PagesCodeGrantSubjectInvalid
			}
		}
		title := "The site could not be shared: " + message
		writeJSON(writer, statusCode, map[string]any{"type": "about:blank", "title": title, "status": statusCode,
			"detail": code, "reason": code, "code": code, "message": title, "refusals": refusals})
		return
	}
	if fake.sharing.grants == nil {
		fake.sharing.grants = map[string][]client.PagesGrant{}
	}
	fake.sharing.grants[site.name] = append(fake.sharing.grants[site.name], added...)
	fake.recordLocked(site, "pages.shared", map[string]any{"count": len(added)})
	emails := make([]client.PagesShareEmail, 0)
	for _, grant := range added {
		if grant.Kind != client.PagesGrantMember && grant.Kind != client.PagesGrantGuest {
			continue
		}
		email := client.PagesShareEmail{GrantID: grant.ID, Outcome: client.PagesShareEmailQueued,
			Message: "The email is on its way."}
		if fake.sharing.emailsLimited {
			email.Outcome = "limited"
			email.Message = "Ankra sent no email: the daily limit on share emails is reached. Send them the link yourself."
		}
		emails = append(emails, email)
	}
	writeJSON(writer, http.StatusCreated, map[string]any{"grants": fake.grantViewsLocked(added), "emails": emails})
}

// refuseGuestLocked refuses a guest or a domain as the platform does: a
// domain anyone can get an address at, a site that opens with a password,
// a share with no end, and whatever RefuseGuestsAt set for its domain.
func (fake *Server) refuseGuestLocked(site *fakeSite, subject client.PagesGrantSubject,
	endsAt *time.Time) *client.PagesGrantRefusal {
	refuse := func(code string, message string) *client.PagesGrantRefusal {
		return &client.PagesGrantRefusal{Subject: subject, Code: code, Message: message}
	}
	domain := subject.Domain
	switch subject.Kind {
	case client.PagesGrantGuest:
		_, domain, _ = strings.Cut(subject.Email, "@")
	case client.PagesGrantDomain:
		if domain == "gmail.com" {
			return refuse(client.PagesCodeOpenMailDomain, "Anyone can get a gmail.com address: add people one by one.")
		}
	default:
		return nil
	}
	if refusal, isRefused := fake.sharing.guestRefusals[domain]; isRefused {
		return refuse(refusal.Code, refusal.Message)
	}
	if site.access != nil && site.access.mode == client.PagesAccessPassword {
		return refuse(client.PagesCodeGuestsNeedAudience, "A site that opens with a password takes no guests yet. "+
			"Open it to your organisation, or to only the people you add, first.")
	}
	if endsAt == nil {
		return refuse(client.PagesCodeGrantEndRequired, "A guest's access always ends: give ends_at.")
	}
	if latest := time.Now().Add(90 * 24 * time.Hour); endsAt.After(latest) {
		return refuse(client.PagesCodeGrantEndTooLate, "Your organisation's rules let a guest keep access 90 days at "+
			"most, so ends_at is at most "+latest.UTC().Format(time.RFC3339)+".")
	}
	return nil
}

// asMemberWhenOneHoldsItLocked turns a guest whose address a member holds
// into that member, as the platform does (design D10).
func (fake *Server) asMemberWhenOneHoldsItLocked(subject client.PagesGrantSubject) client.PagesGrantSubject {
	if subject.Kind != client.PagesGrantGuest {
		return subject
	}
	for _, member := range fake.sharing.members {
		if strings.EqualFold(member.Email, subject.Email) {
			return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: member.UserID}
		}
	}
	return subject
}

// memberByMemberIDLocked names an active member given by the id the member
// list answers by their sign-in user id, which a grant is stored with.
func (fake *Server) memberByMemberIDLocked(subject client.PagesGrantSubject) client.PagesGrantSubject {
	if subject.Kind != client.PagesGrantMember {
		return subject
	}
	for userID, memberID := range fake.sharing.memberIDs {
		if _, isInactive := fake.sharing.memberStatus[userID]; !isInactive && strings.EqualFold(memberID, subject.UserID) {
			return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: userID}
		}
	}
	return subject
}

func (fake *Server) subjectNameLocked(subject client.PagesGrantSubject) (string, bool) {
	switch subject.Kind {
	case client.PagesGrantMember:
		for _, member := range fake.sharing.members {
			if member.UserID == subject.UserID {
				return member.Email, true
			}
		}
	case client.PagesGrantRole:
		for _, role := range fake.sharing.builtinRoles {
			if role.Slug == subject.Role {
				return role.Name, true
			}
		}
		for _, role := range fake.sharing.customRoles {
			if role.ID == subject.Role {
				return role.Name, true
			}
		}
	case client.PagesGrantProject:
		for _, project := range fake.sharing.projects {
			if project.ProjectID == subject.ProjectID {
				return project.Name, true
			}
		}
	case client.PagesGrantGroup:
		for _, group := range fake.sharing.groups {
			if group == subject.Group {
				return group, true
			}
		}
	case client.PagesGrantGuest:
		return subject.Email, true
	case client.PagesGrantDomain:
		return subject.Domain, true
	}
	return "", false
}

func (fake *Server) hasGrantLocked(siteName string, subject client.PagesGrantSubject) bool {
	for _, grant := range fake.sharing.grants[siteName] {
		if grant.Kind == subject.Kind && grant.UserID == subject.UserID && grant.Role == subject.Role &&
			grant.ProjectID == subject.ProjectID && grant.Group == subject.Group && grant.Email == subject.Email &&
			grant.Domain == subject.Domain {
			return true
		}
	}
	return false
}

func (fake *Server) removeGrant(writer http.ResponseWriter, site *fakeSite, grantID string) {
	grants := fake.sharing.grants[site.name]
	for index, grant := range grants {
		if grant.ID == grantID {
			fake.sharing.grants[site.name] = append(grants[:index:index], grants[index+1:]...)
			fake.recordLocked(site, "pages.unshared", map[string]any{"grant_id": grantID})
			writer.WriteHeader(http.StatusNoContent)
			return
		}
	}
	writeProblem(writer, http.StatusNotFound, client.PagesCodeGrantNotFound, "Grant not found.", nil)
}

// rulesAnswerLocked is the rules as the platform answers them, with change
// set on a change's answer and releasers the members it stops from releasing.
func (fake *Server) rulesAnswerLocked(change *client.PagesRuleChange, dryRun bool,
	releasers []client.PagesBreakingReleaser) map[string]any {
	rules := fake.rulesLocked()
	if change != nil && dryRun {
		rules = withRule(rules, change.Key, change.To)
	}
	breakingSites := []client.PagesBreakingSite{}
	if rules.PublicBy == "nobody" {
		for _, name := range sortedSiteNames(fake.sites) {
			site := fake.sites[name]
			if site.access != nil && (site.access.mode == client.PagesAccessPublic || site.access.mode == client.PagesAccessPassword) {
				breakingSites = append(breakingSites, client.PagesBreakingSite{Name: name, URL: siteURL(name, client.PagesDefaultAlias),
					Audience: site.access.mode, DecidedBy: client.PagesAccessDecidedBySite,
					Why: "the rules let nobody open a site to anyone"})
			}
		}
	}
	changes := make([]client.PagesRuleChange, 0, len(fake.sharing.changes))
	undone := map[string]bool{}
	for index := len(fake.sharing.changes) - 1; index >= 0 && len(changes) < 5; index-- {
		changes = append(changes, fake.sharing.changes[index])
	}
	for _, listed := range changes {
		if listed.Undoes != "" {
			undone[listed.Undoes] = true
		}
	}
	for index := range changes {
		changes[index].IsUndone = undone[changes[index].ID]
	}
	var updatedAt any
	if fake.sharing.rulesVersion > 0 {
		updatedAt = fake.clockLocked()
	}
	breaking := map[string]any{"sites": breakingSites, "guests": []any{}}
	if !fake.lacksSiteNetworks {
		closedSites := []client.PagesClosedSite{}
		for _, name := range sortedSiteNames(fake.sites) {
			if networks := fake.sites[name].networks; !shareAnAddress(networks, rules.Networks) {
				closedSites = append(closedSites, client.PagesClosedSite{Name: name,
					URL: siteURL(name, client.PagesDefaultAlias), AllowedNetworks: networks,
					Why: "its own networks share no address with the networks the rules allow, so nobody can open it"})
			}
		}
		breaking["closed_sites"] = closedSites
	}
	if fake.sharing.actsOnUnholdBy {
		if releasers == nil {
			releasers = []client.PagesBreakingReleaser{}
		}
		leftOut := 0
		if shown := fake.sharing.releasersShown; shown > 0 && len(releasers) > shown {
			leftOut = len(releasers) - shown
			releasers = releasers[:shown]
		}
		breaking["releasers"], breaking["releasers_left_out"], breaking["releasers_unknown"] = releasers, leftOut, false
		how := fake.sharing.savedReleasers
		if dryRun {
			how = fake.sharing.dryRunReleasers
		}
		if change != nil && how != "" {
			breaking["releasers"], breaking["releasers_left_out"] = []client.PagesBreakingReleaser{}, 0
			switch how {
			case "unknown":
				breaking["releasers_unknown"] = true
			case "null":
				breaking["releasers"] = nil
				delete(breaking, "releasers_left_out")
				delete(breaking, "releasers_unknown")
			default:
				delete(breaking, "releasers")
				delete(breaking, "releasers_left_out")
				delete(breaking, "releasers_unknown")
			}
		}
	}
	return map[string]any{"rules": rules, "version": fake.sharing.rulesVersion, "in_force": fake.sharing.rulesVersion > 0,
		"updated_at": updatedAt, "breaking": breaking, "change": change, "dry_run": dryRun, "changes": changes}
}

func sortedSiteNames(sites map[string]*fakeSite) []string {
	names := make([]string, 0, len(sites))
	for name := range sites {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func ruleValue(rules client.PagesRules, key string) any {
	switch key {
	case client.PagesRulePublicBy:
		return rules.PublicBy
	case client.PagesRuleGuestsBy:
		return rules.GuestsBy
	case client.PagesRuleUnholdBy:
		return rules.UnholdBy
	case client.PagesRuleGuestLongestDays:
		return rules.GuestLongestDays
	case client.PagesRuleDefaultAudience:
		return rules.DefaultAudience
	case client.PagesRuleGuestDomains:
		return rules.GuestDomains
	case client.PagesRuleNetworks:
		return rules.Networks
	}
	return nil
}

func withRule(rules client.PagesRules, key string, raw json.RawMessage) client.PagesRules {
	switch key {
	case client.PagesRulePublicBy:
		_ = json.Unmarshal(raw, &rules.PublicBy)
	case client.PagesRuleGuestsBy:
		_ = json.Unmarshal(raw, &rules.GuestsBy)
	case client.PagesRuleUnholdBy:
		_ = json.Unmarshal(raw, &rules.UnholdBy)
	case client.PagesRuleGuestLongestDays:
		_ = json.Unmarshal(raw, &rules.GuestLongestDays)
	case client.PagesRuleDefaultAudience:
		_ = json.Unmarshal(raw, &rules.DefaultAudience)
	case client.PagesRuleGuestDomains:
		rules.GuestDomains = nil
		_ = json.Unmarshal(raw, &rules.GuestDomains)
	case client.PagesRuleNetworks:
		rules.Networks = nil
		_ = json.Unmarshal(raw, &rules.Networks)
	}
	return rules
}

func ruleWords(key string, raw json.RawMessage) string {
	var value any
	_ = json.Unmarshal(raw, &value)
	if list, isList := value.([]any); isList {
		if len(list) == 0 {
			return "Anywhere"
		}
		parts := make([]string, 0, len(list))
		for _, entry := range list {
			parts = append(parts, fmt.Sprint(entry))
		}
		return strings.Join(parts, ", ")
	}
	switch fmt.Sprint(value) {
	case "publishers":
		return "Anyone who can publish"
	case "admins":
		return "Owners and admins"
	case "nobody":
		return "Nobody"
	}
	if key == client.PagesRuleGuestLongestDays {
		return fmt.Sprintf("%v days", value)
	}
	return fmt.Sprint(value)
}

// saveRuleLocked saves one change and answers it.
func (fake *Server) saveRuleLocked(key string, raw json.RawMessage, undoes string) client.PagesRuleChange {
	current := fake.rulesLocked()
	from, _ := json.Marshal(ruleValue(current, key))
	fake.sharing.rules = withRule(current, key, raw)
	fake.sharing.rulesVersion++
	change := client.PagesRuleChange{ID: fake.newIDLocked(), At: fake.clockLocked(), Actor: Actor, Key: key,
		Text: "Changed " + key, From: from, To: raw, FromWords: ruleWords(key, from), ToWords: ruleWords(key, raw),
		Version: fake.sharing.rulesVersion, Undoes: undoes}
	fake.sharing.changes = append(fake.sharing.changes, change)
	return change
}

func (fake *Server) setRule(writer http.ResponseWriter, request *http.Request) {
	raw, readError := io.ReadAll(request.Body)
	var decoded map[string]any
	if readError != nil || json.Unmarshal(raw, &decoded) != nil {
		writeProblem(writer, http.StatusBadRequest, client.PagesCodeInvalidRequest, "The request body is not valid JSON.", nil)
		return
	}
	fake.sharing.ruleBodies = append(fake.sharing.ruleBodies, decoded)
	var body struct {
		Key             string          `json:"key"`
		Value           json.RawMessage `json:"value"`
		ExpectedVersion *int            `json:"expected_version"`
		DryRun          bool            `json:"dry_run"`
		Undoes          string          `json:"undoes"`
	}
	_ = json.Unmarshal(raw, &body)
	current := fake.rulesLocked()
	if ruleValue(current, body.Key) == nil {
		writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeRuleInvalid, "key must be a Pages rule.", nil)
		return
	}
	if body.ExpectedVersion == nil {
		writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeRuleInvalid, "expected_version is required.", nil)
		return
	}
	if *body.ExpectedVersion != fake.sharing.rulesVersion {
		writeProblem(writer, http.StatusConflict, client.PagesCodeRulesStale,
			"The organisation's Pages rules changed since you read them.", nil)
		return
	}
	if body.Key == client.PagesRuleGuestLongestDays {
		var days int
		if json.Unmarshal(body.Value, &days) != nil || (days != 30 && days != 90) {
			writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeRuleInvalid,
				"guest_longest_days must be 30 or 90.", nil)
			return
		}
	}
	if body.Undoes != "" {
		var latest *client.PagesRuleChange
		for index := range fake.sharing.changes {
			if fake.sharing.changes[index].Key == body.Key {
				latest = &fake.sharing.changes[index]
			}
		}
		if latest == nil || latest.ID != body.Undoes {
			writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeRuleInvalid,
				"An Undo must name the latest change of its rule.", nil)
			return
		}
		var want, got any
		_ = json.Unmarshal(latest.From, &want)
		_ = json.Unmarshal(body.Value, &got)
		if !reflect.DeepEqual(want, got) {
			writeProblem(writer, http.StatusUnprocessableEntity, client.PagesCodeRuleInvalid,
				"An Undo puts back the value the change replaced.", nil)
			return
		}
	}
	var was, asked any
	encodedWas, _ := json.Marshal(ruleValue(current, body.Key))
	_ = json.Unmarshal(encodedWas, &was)
	_ = json.Unmarshal(body.Value, &asked)
	if reflect.DeepEqual(was, asked) {
		writeJSON(writer, http.StatusOK, fake.rulesAnswerLocked(nil, body.DryRun, nil))
		return
	}
	if body.DryRun {
		change := client.PagesRuleChange{Key: body.Key, Text: "Changed " + body.Key, From: encodedWas, To: body.Value,
			FromWords: ruleWords(body.Key, encodedWas), ToWords: ruleWords(body.Key, body.Value),
			Version: fake.sharing.rulesVersion + 1, Undoes: body.Undoes}
		writeJSON(writer, http.StatusOK, fake.rulesAnswerLocked(&change, true, fake.releasersLocked(body.Key, body.Value)))
		return
	}
	releasers := fake.releasersLocked(body.Key, body.Value)
	change := fake.saveRuleLocked(body.Key, body.Value, body.Undoes)
	writeJSON(writer, http.StatusOK, fake.rulesAnswerLocked(&change, false, releasers))
}
