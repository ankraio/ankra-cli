package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ankra/internal/client"
	"ankra/internal/pages"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// The prefixes a share subject is named with; a subject with none is a
// member. A domain is named by an @ before it.
const (
	pagesSubjectRolePrefix    = "role:"
	pagesSubjectProjectPrefix = "project:"
	pagesSubjectGroupPrefix   = "group:"
	pagesSubjectGuestPrefix   = "guest:"
	pagesSubjectDomainPrefix  = "@"
)

// pagesMaxGroupLength is the longest group value the platform takes, in
// characters.
const pagesMaxGroupLength = 256

// pagesMaxShareSubjects is how many subjects one share may name: the
// platform's limit for one request.
const pagesMaxShareSubjects = 50

// pagesSharingHistoryDefault is how many History lines 'ankra pages sharing'
// prints.
const pagesSharingHistoryDefault = 10

const pagesShareSubjectsHelp = `A subject is one of:

  <address>          a member of your organisation, by their address, by
                     the id 'ankra org members -o json' lists, or by their
                     sign-in user id (such as auth0|...)
  role:<name>        every member who holds the organisation role, by its
                     name or slug (role:admin, role:"Release managers")
  project:<name>     every member who can reach the project, by its name
                     or id
  group:<name>       the members your single sign-on put in the group at
                     their last sign-in, named as your identity provider
                     sends it (group:Finance)
  guest:<address>    one person outside your organisation, who opens the
                     site with a one-time code sent to that address
  @<domain>          everyone who proves an address at the domain with
                     such a code (@partner.example)`

var pagesShareCmd = &cobra.Command{
	Use:   "share <site> <subject>...",
	Short: "Share a site with members, groups, roles, projects, guests or domains",
	Long: `Share a site with members of your organisation, a single sign-on group,
everyone holding an organisation role, everyone who can reach a project, or
people outside the organisation: guests by address and whole email domains.
A site set to named ('ankra pages access <site> named') opens only to the
people it is shared with, and a site with a password opens to them without
it, after Ankra sign-in. Sharing a site set to organisation or public changes
who can open it only once it is set to named; a guest or a domain opens a
site set to organisation or named, and a site with a password takes none.

` + pagesShareSubjectsHelp + `

Several subjects can be shared with at once (at most 50): all of them are
shared with, or none, and a refusal names each subject it refused.

--until gives every grant of the share an end: a date (access ends when that
day ends, in your time zone) or an RFC 3339 time. Without it the grants never
end; 'ankra pages unshare' ends one at any time.

A guest's or a domain's access always ends: a share that names one needs
--until, at most your organisation's longest from now (90 days unless
'ankra pages rules' says 30). The rules can also limit who may add guests and
which domains they come from. A plain address is always a member: someone
outside the organisation is shared with only when named guest:<address>, and
an address a member holds is shared with as that member. A share with a guest
or a domain opens the site outside your organisation, so it asks first;
--yes skips the question, and a run with no terminal needs it.

Ankra emails each member and guest shared with a link to the site, unless
they stopped these emails, and the command says when an email did not go; a
group, role, project or domain is emailed to nobody. Sharing needs the
permission to deploy the site.`,
	Example: `  ankra pages share handbook ada@example.com
  ankra pages share handbook role:admin project:Marketing
  ankra pages share handbook ada@example.com --until 2026-12-31
  ankra pages share handbook group:Finance
  ankra pages share handbook guest:pat@partner.example --until 2027-01-31
  ankra pages share handbook @partner.example --until 2027-01-31 --yes
  ankra pages share handbook role:viewer -o json`,
	Args: cobra.RangeArgs(2, pagesMaxShareSubjects+1),
	RunE: runPagesShare,
}

var pagesUnshareCmd = &cobra.Command{
	Use:   "unshare <site> <subject>",
	Short: "Stop sharing a site with a member, group, role, project, guest or domain",
	Long: `Stop sharing a site with one subject: the people it named lose access on
their next request, unless another grant or the site's audience still lets
them in. The site's History keeps the removed grant.

` + pagesShareSubjectsHelp + `

A grant can also be named by its id, as 'ankra pages sharing <site> -o json'
lists it; that is the way to remove a grant whose member has left.

An address names a person, with or without guest: in front: every grant that
names them is removed, their member grant and their guest grant, and the
command lists what may still let them in (a domain grant, a group, role or
project they may hold, or the site's audience). Ankra shows guests'
addresses only to people who may share sites across the organisation; when
it shows you none, whether a guest grant is the person's cannot be told, so
nothing is removed (exit 8) and the grants are named by id.

The command asks first; --yes skips the question, and a run with no terminal
needs it.`,
	Example: `  ankra pages unshare handbook ada@example.com
  ankra pages unshare handbook role:admin --yes
  ankra pages unshare handbook guest:pat@partner.example --yes
  ankra pages unshare handbook 0b7c4d92-5f6a-4b8c-9d0e-1f2a3b4c5d6e`,
	Args: cobra.ExactArgs(2),
	RunE: runPagesUnshare,
}

var pagesSharingCmd = &cobra.Command{
	Use:   "sharing <site>",
	Short: "Show who can open a site, who it is shared with and its History",
	Long: `Show who can open a site: its audience and where that comes from, whether it
is open to people outside the organisation and since when, everyone it is
shared with (with when each grant ends and who added it), and the newest
lines of the site's History.

--history sets how many History lines are printed (default 10, at most 100,
0 for none). -o json and -o yaml print the platform's documents under
"sharing" and "history".

Reading needs the permission to read the site. Addresses of members are shown
to people who may list the organisation's members, and guests' addresses to
people who may share the site; others see names, or "A guest".`,
	Example: `  ankra pages sharing handbook
  ankra pages sharing handbook --history 0
  ankra pages sharing handbook -o json`,
	Args: cobra.ExactArgs(1),
	RunE: runPagesSharing,
}

// pagesSharingDocument is what 'ankra pages sharing -o json|yaml' prints.
type pagesSharingDocument struct {
	Sharing any `json:"sharing" yaml:"sharing"`
	History any `json:"history,omitempty" yaml:"history,omitempty"`
}

func runPagesShare(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	endsAt, untilError := pagesUntilFlag(cmd, time.Now())
	if untilError != nil {
		return untilError
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	action := "share site " + siteName
	subjects := make([]client.PagesGrantSubject, 0, len(args)-1)
	labelOf := map[client.PagesGrantSubject]string{}
	isMemberNamed := map[string]bool{}
	var outside []string
	for _, argument := range args[1:] {
		subject, label, resolveError := resolvePagesShareSubject(ctx, argument)
		if resolveError != nil {
			return pagesSubjectError(action, siteName, resolveError)
		}
		if _, isNamed := labelOf[subject]; isNamed {
			continue
		}
		// One member named by address and by member id is one subject: the
		// label is their address, which no two accounts hold in the same case.
		if subject.Kind == client.PagesGrantMember && strings.Contains(label, "@") {
			if isMemberNamed[label] {
				continue
			}
			isMemberNamed[label] = true
		}
		labelOf[subject] = label
		subjects = append(subjects, subject)
		if pagesIsOutsideKind(subject.Kind) {
			outside = append(outside, label)
		}
	}
	until := "with no end"
	if endsAt != nil {
		until = "until " + pagesTimestamp(*endsAt)
	}
	if len(outside) > 0 {
		if endsAt == nil {
			return withExitCode(exitUsage, fmt.Errorf(
				"%s: a guest's or a domain's access always ends, so sharing with %s needs --until, at most your organisation's longest from now (90 days unless 'ankra pages rules' says 30); nothing was shared",
				action, strings.Join(outside, ", ")))
		}
		if confirmError := confirmOrganisationChange(cmd, fmt.Sprintf(
			"Site %s will open to people outside your organisation: %s, %s. They sign in with a one-time code sent to their address, and each guest gets an email from you with a link.",
			siteName, strings.Join(outside, ", "), until)); confirmError != nil {
			return confirmError
		}
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	result, shareError := apiClient.AddPagesGrants(writeContext, siteName, client.PagesAddGrantsRequest{
		Subjects: subjects, EndsAt: endsAt})
	if shareError != nil {
		return pagesError(action, siteName, pagesShareRefusalNamingSubjects(shareError, siteName, labelOf))
	}
	if written, renderError := renderStructured(cmd, result); written || renderError != nil {
		return renderError
	}
	labels, labelsNote := pagesSharedLabels(subjects, labelOf, result.Grants)
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Shared site %s with %s, %s.\n", siteName, strings.Join(labels, ", "), until)
	if labelsNote != "" {
		_, _ = fmt.Fprintln(out, labelsNote)
	}
	renderPagesShareEmails(out, result, pagesHiddenGuestAddresses(subjects, result.Grants))
	renderPagesShareReach(cmd, siteName, result.Grants)
	return nil
}

// pagesSharedLabels names what a share shared with, as the command was
// given it, and answers a sentence to add when that cannot be told for
// every subject. A guest whose address a member of the organisation holds is
// shared with as that member: the platform makes a member grant for them
// instead of a guest grant (design D10). Which guests that happened to is read
// from the kinds of the grants the platform made, never from an address it
// left out: it shows guests' addresses only to callers who may share sites
// at the organisation itself, and makes no promise about the order of the
// grants it answers. Every subject makes one grant, so the member grants
// beyond the members named are the guests that became members.
func pagesSharedLabels(subjects []client.PagesGrantSubject, labelOf map[client.PagesGrantSubject]string,
	grants []client.PagesGrant) ([]string, string) {
	guestSubjects, memberSubjects, memberGrants, hiddenGuestGrants := 0, 0, 0, 0
	shownGuestAddresses := map[string]bool{}
	for _, subject := range subjects {
		switch subject.Kind {
		case client.PagesGrantGuest:
			guestSubjects++
		case client.PagesGrantMember:
			memberSubjects++
		}
	}
	for _, grant := range grants {
		switch {
		case grant.Kind == client.PagesGrantMember:
			memberGrants++
		case grant.Kind == client.PagesGrantGuest && grant.Email == "":
			hiddenGuestGrants++
		case grant.Kind == client.PagesGrantGuest:
			shownGuestAddresses[strings.ToLower(grant.Email)] = true
		}
	}
	becameMembers := memberGrants - memberSubjects
	labels := make([]string, 0, len(subjects))
	notKnown := 0
	for _, subject := range subjects {
		if subject.Kind != client.PagesGrantGuest || becameMembers <= 0 ||
			shownGuestAddresses[strings.ToLower(subject.Email)] {
			labels = append(labels, labelOf[subject])
			continue
		}
		if becameMembers >= guestSubjects || hiddenGuestGrants == 0 {
			labels = append(labels, subject.Email+" (an address a member of your organisation holds, so shared with as that member)")
			continue
		}
		notKnown++
		labels = append(labels, subject.Email)
	}
	if notKnown == 0 {
		return labels, ""
	}
	return labels, fmt.Sprintf(
		"%d of the %d addresses named as guests belong to members of your organisation, and were shared with as those members. Ankra shows guests' addresses only to people who may share sites across the organisation, so which ones cannot be told here.",
		becameMembers, guestSubjects)
}

// pagesHiddenGuestAddresses answers the addresses the caller typed that
// the share's guest grants with a withheld address stand for, or nil when
// that cannot be told: the guest subjects no shown address matches, when
// none of the share's guests became a member, so that each of them made one
// of those grants. Which of them made which grant is not told when there are
// several.
func pagesHiddenGuestAddresses(subjects []client.PagesGrantSubject, grants []client.PagesGrant) []string {
	memberSubjects, memberGrants, hiddenGuestGrants := 0, 0, 0
	shownGuestAddresses := map[string]bool{}
	for _, grant := range grants {
		switch {
		case grant.Kind == client.PagesGrantMember:
			memberGrants++
		case grant.Kind == client.PagesGrantGuest && grant.Email == "":
			hiddenGuestGrants++
		case grant.Kind == client.PagesGrantGuest:
			shownGuestAddresses[strings.ToLower(grant.Email)] = true
		}
	}
	var addresses []string
	for _, subject := range subjects {
		switch {
		case subject.Kind == client.PagesGrantMember:
			memberSubjects++
		case subject.Kind == client.PagesGrantGuest && !shownGuestAddresses[strings.ToLower(subject.Email)]:
			addresses = append(addresses, subject.Email)
		}
	}
	if hiddenGuestGrants == 0 || memberGrants != memberSubjects || len(addresses) != hiddenGuestGrants {
		return nil
	}
	return addresses
}

// renderPagesShareEmails says which share emails went and which did not:
// the grant is made either way, and someone whose email did not go needs
// the link from the sharer. A guest grant whose address the platform
// withheld is named by the address the caller typed when the share tells
// which that is (hiddenAddresses): by it alone when there is one, and when
// there are several, by all of them on one line if every one of their
// emails had the same outcome.
func renderPagesShareEmails(out io.Writer, result *client.PagesAddGrantsResult, hiddenAddresses []string) {
	labelOf := map[string]string{}
	var hiddenGrantIDs []string
	for _, grant := range result.Grants {
		labelOf[grant.ID] = pagesGrantLabel(grant)
		if grant.Kind == client.PagesGrantGuest && grant.Email == "" {
			hiddenGrantIDs = append(hiddenGrantIDs, grant.ID)
		}
	}
	groupedLabel := ""
	if len(hiddenAddresses) > 0 && len(hiddenAddresses) == len(hiddenGrantIDs) {
		guests := make([]string, 0, len(hiddenAddresses))
		for _, address := range hiddenAddresses {
			guests = append(guests, "guest "+address)
		}
		outcomes := map[string]bool{}
		emailed := 0
		for _, email := range result.Emails {
			if slices.Contains(hiddenGrantIDs, email.GrantID) {
				outcomes[email.Outcome+"\x00"+email.Message] = true
				emailed++
			}
		}
		switch {
		case len(hiddenGrantIDs) == 1:
			labelOf[hiddenGrantIDs[0]] = guests[0]
		case len(outcomes) == 1 && emailed == len(hiddenGrantIDs):
			groupedLabel = strings.Join(guests, ", ")
		}
	}
	isGroupSaid := false
	for _, email := range result.Emails {
		label := labelOf[email.GrantID]
		if groupedLabel != "" && slices.Contains(hiddenGrantIDs, email.GrantID) {
			if isGroupSaid {
				continue
			}
			label, isGroupSaid = groupedLabel, true
		}
		if label == "" {
			label = "grant " + email.GrantID
		}
		if email.Outcome == client.PagesShareEmailQueued {
			_, _ = fmt.Fprintf(out, "Ankra emails %s a link to the site.\n", label)
			continue
		}
		message := email.Message
		if message == "" {
			message = "send them the link yourself"
		}
		_, _ = fmt.Fprintf(out, "No email went to %s: %s\n", label, message)
	}
}

// pagesShareRefusalNamingSubjects rewrites a refused share so each refusal
// names the subject it refers to, as this command was given it: the
// platform echoes the subject's ids, which say nothing to the person who
// typed an address or a role's name. Any other error is answered as it is.
func pagesShareRefusalNamingSubjects(shareError error, siteName string,
	labelOf map[client.PagesGrantSubject]string) error {
	refusal, isRefusal := client.AsPagesError(shareError)
	if !isRefusal || len(refusal.Refusals) == 0 {
		return shareError
	}
	// The rewritten refusal carries no subject list, which its message now
	// holds, so it takes the code their common reason gives first.
	named := *pagesRefusalByItsSubjects(refusal)
	named.Refusals = make([]client.PagesGrantRefusal, 0, len(refusal.Refusals))
	var builder strings.Builder
	builder.WriteString("the site could not be shared, and nothing was shared:")
	for _, subjectRefusal := range refusal.Refusals {
		label := labelOf[subjectRefusal.Subject]
		if label == "" {
			echoed := subjectRefusal.Subject
			label = strings.TrimSpace(echoed.Kind + " " + echoed.UserID + echoed.Role + echoed.ProjectID + echoed.Group +
				echoed.Email + echoed.Domain)
		}
		builder.WriteString("\n  - " + label + ": " + subjectRefusal.Message)
		if next := pagesGuestRefusalNextStep(subjectRefusal.Code, siteName); next != "" {
			builder.WriteString(" " + next)
		}
	}
	named.Message = builder.String()
	return &named
}

// pagesGuestRefusalNextStep is what to do about a refusal of a guest or a
// domain, or "" when the platform's own sentence says it.
func pagesGuestRefusalNextStep(code string, siteName string) string {
	switch code {
	case client.PagesCodeGuestsNotAllowed:
		return "The guests_by rule decides that, and an owner or admin can change it with 'ankra pages rules set guests_by'."
	case client.PagesCodeGuestDomainNotAllowed:
		return "An owner or admin can change where guests come from with 'ankra pages rules set guest_domains'."
	case client.PagesCodeOpenMailDomain:
		return "Name each person as guest:<address> instead."
	case client.PagesCodeGrantEndRequired:
		return "Give the share an end with --until."
	case client.PagesCodeGrantEndTooLate:
		return "Give an earlier --until."
	case client.PagesCodeGuestsNeedAudience:
		return fmt.Sprintf("'ankra pages access %s organisation' or 'ankra pages access %s named' does that.",
			siteName, siteName)
	}
	return ""
}

// renderPagesShareReach says, after a share, whether the grants decide who
// opens the site yet. A named site opens only to the people it is shared
// with; a site with a password opens to the members its grants name as well
// as to anyone with the password; a site open to the organisation opens to
// its guests and domains at once, and to the rest of its grants once it is
// named. It goes by the grants the platform made, so a guest whose address a
// member holds counts as the member. A read that fails says so on stderr, as
// not known rather than as nothing to report; the share itself succeeded
// either way.
func renderPagesShareReach(cmd *cobra.Command, siteName string, grants []client.PagesGrant) {
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
			"The share is saved, but whether it opens the site yet could not be read (%v); 'ankra pages sharing %s' shows it.\n",
			sharingError, siteName)
		return
	}
	out := cmd.OutOrStdout()
	hasOutside, hasInside := false, false
	for _, grant := range grants {
		if pagesIsOutsideKind(grant.Kind) {
			hasOutside = true
		} else {
			hasInside = true
		}
	}
	switch sharing.Access.Mode {
	case client.PagesAccessNamed:
		_, _ = fmt.Fprintf(out, "They can open it now. 'ankra pages sharing %s' shows everyone who can.\n", siteName)
		return
	case client.PagesAccessPassword:
		_, _ = fmt.Fprintf(out, "They can open it now, signed in to Ankra, without its password. 'ankra pages sharing %s' shows who it is shared with.\n", siteName)
		return
	case client.PagesAccessOrganisation:
		if hasOutside {
			_, _ = fmt.Fprintln(out, "The guests can open it now, with a one-time code sent to their address.")
		}
		if !hasInside {
			return
		}
	}
	audience := pages.DescribeAudience(sharing.Access.Mode)
	switch {
	case sharing.Access.Mode == client.PagesAccessOrganisation && hasOutside:
		_, _ = fmt.Fprintf(out, "Site %s is open to %s, so the grants for people in your organisation change nothing yet; 'ankra pages access %s named' opens it only to the people it is shared with.\n",
			siteName, audience, siteName)
	case !hasInside:
		_, _ = fmt.Fprintf(out, "Site %s is open to %s, so the grants change nothing while it is; set to organisation or named, it opens to the guests with a one-time code.\n",
			siteName, audience)
	default:
		_, _ = fmt.Fprintf(out, "Site %s is open to %s, so the grants change nothing yet; 'ankra pages access %s named' opens it only to the people it is shared with.\n",
			siteName, audience, siteName)
	}
}

func runPagesUnshare(cmd *cobra.Command, args []string) error {
	siteName, argument := args[0], strings.TrimSpace(args[1])
	action := "unshare site " + siteName
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		return pagesError(action, siteName, sharingError)
	}
	var removing []client.PagesGrant
	label, memberUserID := "", ""
	if address, isAddress := pagesUnshareAddress(sharing.Grants, argument); isAddress {
		found, userID, findError := findPagesPersonGrants(ctx, sharing.Grants, address)
		if findError != nil {
			return pagesSubjectError(action, siteName, findError)
		}
		removing, memberUserID, label = found, userID, pagesPersonGrantsLabel(address, found)
	} else {
		grant, findError := findPagesGrant(ctx, sharing.Grants, argument)
		if findError != nil {
			return pagesSubjectError(action, siteName, findError)
		}
		removing, label = []client.PagesGrant{grant}, pagesGrantLabel(grant)
	}
	if confirmError := confirmOrganisationChange(cmd, fmt.Sprintf(
		"Site %s will no longer be shared with %s; the people it named lose access on their next request unless something else lets them in.",
		siteName, label)); confirmError != nil {
		return confirmError
	}
	writeContext, cancelWrite := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancelWrite()
	removed := map[string]bool{}
	for _, grant := range removing {
		if removeError := apiClient.RemovePagesGrant(writeContext, siteName, grant.ID); removeError != nil {
			if len(removed) > 0 {
				return pagesError(action+" (the other grants of "+label+" were removed)", siteName, removeError)
			}
			return pagesError(action, siteName, removeError)
		}
		removed[grant.ID] = true
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Site %s is no longer shared with %s.\n", siteName, label)
	var still []string
	switch {
	case len(removing) == 1 && removing[0].Kind == client.PagesGrantDomain:
		still = pagesDomainStillOpens(sharing, removed, removing[0].Domain)
	case memberUserID != "" || pagesIsPersonGrant(removing):
		address := pagesPersonAddress(argument)
		isMember := memberUserID != ""
		for _, grant := range removing {
			if address == "" && grant.Kind == client.PagesGrantGuest {
				address = grant.Email
			}
			isMember = isMember || grant.Kind == client.PagesGrantMember
		}
		still = pagesPersonStillOpens(siteName, sharing, removed, address, isMember)
	}
	if len(still) > 0 {
		_, _ = fmt.Fprintln(out, "They may still open it through:")
		for _, line := range still {
			_, _ = fmt.Fprintln(out, "  - "+line)
		}
	}
	return nil
}

// pagesUnshareAddress answers the address an unshare argument names a
// person by: a plain address, or guest:<address>. A grant's id is not one.
func pagesUnshareAddress(grants []client.PagesGrant, argument string) (string, bool) {
	for _, grant := range grants {
		if strings.EqualFold(grant.ID, argument) {
			return "", false
		}
	}
	kind, name, splitError := splitPagesSubject(argument)
	if splitError != nil {
		return "", false
	}
	if kind == client.PagesGrantGuest || (kind == client.PagesGrantMember && strings.Contains(name, "@")) {
		return name, true
	}
	return "", false
}

// pagesPersonAddress is the address an argument names, or "" for none.
func pagesPersonAddress(argument string) string {
	_, name, splitError := splitPagesSubject(argument)
	if splitError != nil || !strings.Contains(name, "@") {
		return ""
	}
	return name
}

func pagesIsPersonGrant(grants []client.PagesGrant) bool {
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantMember || grant.Kind == client.PagesGrantGuest {
			return true
		}
	}
	return false
}

// findPagesPersonGrants finds every grant of the site that names the person
// with the address: their guest grant, and their member grant when a member
// of the organisation holds the address. Both can exist (a guest who joined
// later, or one shared with by address before), and the person keeps access
// while either does, so unsharing a person removes both. memberUserID is the
// member's sign-in user id or member id, empty when no active member holds
// the address.
//
// The platform shows guests' addresses only to people who may share sites at
// the organisation itself: when it showed none and nothing else names the
// person, whether the site is shared with them cannot be told, which is said,
// with the grants that might be theirs, rather than "not shared".
func findPagesPersonGrants(ctx context.Context, grants []client.PagesGrant,
	address string) (found []client.PagesGrant, memberUserID string, findError error) {
	isFound := map[string]bool{}
	add := func(grant client.PagesGrant) {
		if !isFound[grant.ID] {
			isFound[grant.ID] = true
			found = append(found, grant)
		}
	}
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantGuest && grant.Email != "" && strings.EqualFold(grant.Email, address) {
			add(grant)
		}
	}
	subject, _, resolveError := resolvePagesShareMember(ctx, address)
	var notFound *pagesSubjectNotFoundError
	var ambiguous *pagesSubjectUsageError
	switch {
	case resolveError == nil:
		memberUserID = subject.UserID
	case errors.As(resolveError, &notFound):
	case errors.As(resolveError, &ambiguous):
		// Two accounts hold the address in two cases: only a grant that names
		// it as written is theirs.
	default:
		return nil, "", resolveError
	}
	namedMember := ""
	for _, grant := range grants {
		if grant.Kind != client.PagesGrantMember {
			continue
		}
		isNamed := pagesGrantSubjectMatches(client.PagesGrantMember, grant.UserID, grant.Name, address)
		if (memberUserID != "" && pagesGrantIsOfMember(grant, memberUserID)) || isNamed {
			add(grant)
		}
		if isNamed {
			namedMember = grant.UserID
		}
	}
	if ambiguous != nil {
		if namedMember == "" {
			return nil, "", resolveError
		}
		memberUserID = namedMember
	}
	if len(found) > 0 {
		return found, memberUserID, nil
	}
	if hidden := pagesHiddenGuestGrantIDs(grants, nil); len(hidden) > 0 {
		return nil, "", &pagesSubjectBlockedError{fmt.Sprintf(
			"no grant you are shown names %s, but Ankra shows guests' addresses only to people who may share sites across the organisation, and the site has guests you are not shown the address of (grants %s): whether one is theirs cannot be told here, so nothing was removed. Remove a grant by its id, or ask an owner or admin",
			address, strings.Join(hidden, ", "))}
	}
	return nil, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
		"the site is not shared with %s; 'ankra pages sharing <site>' lists its grants", address)}
}

// pagesHiddenGuestGrantIDs answers the ids of the live guest grants whose
// address the platform did not show, leaving out the removed ones.
func pagesHiddenGuestGrantIDs(grants []client.PagesGrant, removed map[string]bool) []string {
	var hidden []string
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantGuest && grant.Email == "" && !grant.HasEnded && !removed[grant.ID] {
			hidden = append(hidden, grant.ID)
		}
	}
	return hidden
}

// pagesPersonGrantsLabel names the grants an unshare of a person removes.
func pagesPersonGrantsLabel(address string, grants []client.PagesGrant) string {
	if len(grants) == 1 {
		return pagesGrantLabel(grants[0])
	}
	kinds := make([]string, 0, len(grants))
	for _, grant := range grants {
		kinds = append(kinds, "their "+grant.Kind+" grant")
	}
	return address + " (" + strings.Join(kinds, " and ") + ")"
}

// pagesPersonStillOpens answers what, of what the caller is shown, may still
// let the person with the address open the site once the grants that name
// them are removed: a domain grant for their address's domain, a guest grant
// whose address is not shown, and for a member a group, role or project
// grant they may hold, or the site's audience. Whether a member holds a
// group, role or project cannot be read here, so it is said as may.
func pagesPersonStillOpens(siteName string, sharing *client.PagesSharing, removed map[string]bool, address string,
	isMember bool) []string {
	_, domain, _ := strings.Cut(strings.ToLower(address), "@")
	var lines, held []string
	for _, grant := range sharing.Grants {
		if removed[grant.ID] || grant.HasEnded || grant.SubjectState == client.PagesSubjectGone {
			continue
		}
		switch grant.Kind {
		case client.PagesGrantDomain:
			if domain != "" && strings.EqualFold(grant.Domain, domain) {
				lines = append(lines, fmt.Sprintf("everyone at %s; 'ankra pages unshare %s @%s' ends that",
					grant.Domain, siteName, grant.Domain))
			}
		case client.PagesGrantRole, client.PagesGrantProject, client.PagesGrantGroup:
			if isMember {
				held = append(held, pagesGrantLabel(grant))
			}
		}
	}
	if hidden := pagesHiddenGuestGrantIDs(sharing.Grants, removed); len(hidden) > 0 {
		lines = append(lines, fmt.Sprintf("a guest grant whose address Ankra does not show you, which may be theirs (%s)",
			strings.Join(hidden, ", ")))
	}
	if len(held) > 0 {
		lines = append(lines, fmt.Sprintf("%s, if they hold it; 'ankra pages sharing %s' lists the grants",
			strings.Join(held, ", "), siteName))
	}
	switch mode := sharing.Access.Mode; {
	case mode == client.PagesAccessPublic, mode == client.PagesAccessPassword,
		mode == client.PagesAccessOrganisation && isMember:
		lines = append(lines, "the site's audience: "+pages.DescribeAudience(mode))
	}
	return lines
}

// pagesDomainStillOpens answers who at the domain keeps access once its
// domain grant is removed: the guests at it with a grant of their own, and
// guests whose address the caller is not shown, who may be among them.
func pagesDomainStillOpens(sharing *client.PagesSharing, removed map[string]bool, domain string) []string {
	var lines []string
	for _, grant := range sharing.Grants {
		if removed[grant.ID] || grant.HasEnded || grant.Kind != client.PagesGrantGuest || grant.Email == "" {
			continue
		}
		if _, at, _ := strings.Cut(strings.ToLower(grant.Email), "@"); strings.EqualFold(at, domain) {
			lines = append(lines, "guest "+grant.Email+", by a grant of their own")
		}
	}
	if hidden := pagesHiddenGuestGrantIDs(sharing.Grants, removed); len(hidden) > 0 {
		lines = append(lines, fmt.Sprintf("guest grants whose address Ankra does not show you, which may be at %s (%s)",
			domain, strings.Join(hidden, ", ")))
	}
	return lines
}

func runPagesSharing(cmd *cobra.Command, args []string) error {
	if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
		return formatError
	}
	siteName := args[0]
	historyLimit, _ := cmd.Flags().GetInt("history")
	if historyLimit < 0 || historyLimit > 100 {
		return withExitCode(exitUsage, fmt.Errorf("--history takes 0 to 100 lines, not %d", historyLimit))
	}
	action := "show the sharing of site " + siteName
	ctx, cancel := context.WithTimeout(cmd.Context(), pagesRequestTimeout)
	defer cancel()
	sharing, sharingError := apiClient.GetPagesSharing(ctx, siteName)
	if sharingError != nil {
		return pagesError(action, siteName, sharingError)
	}
	var history *client.PagesSiteHistory
	if historyLimit > 0 {
		read, historyError := apiClient.GetPagesSiteHistory(ctx, siteName, historyLimit)
		if historyError != nil {
			return pagesError("read the History of site "+siteName, siteName, historyError)
		}
		history = read
	}
	if format, _ := structuredFormatFromFlags(cmd); format != outputDefault {
		document := pagesSharingDocument{Sharing: structuredDocumentFor(format, sharing)}
		if history != nil {
			document.History = structuredDocumentFor(format, history)
		}
		_, renderError := renderStructured(cmd, document)
		return renderError
	}
	renderPagesSharing(cmd.OutOrStdout(), siteName, sharing, history)
	return nil
}

func renderPagesSharing(out io.Writer, siteName string, sharing *client.PagesSharing, history *client.PagesSiteHistory) {
	access := sharing.Access
	mode := access.Mode
	if mode == "" {
		mode = "unknown"
	}
	_, _ = fmt.Fprintf(out, "Site:      %s\n", siteName)
	_, _ = fmt.Fprintf(out, "Access:    %s (%s)\n", mode, pages.DescribeAudience(access.Mode))
	_, _ = fmt.Fprintf(out, "Set by:    %s\n", pagesAccessDecidedBy(access.DecidedBy))
	renderPagesOwnNetworks(out, &access)
	_, _ = fmt.Fprintf(out, "Outside:   %s\n", pagesOutsideLine(sharing))
	_, _ = fmt.Fprintln(out)
	switch {
	case len(sharing.Grants) == 0 && access.Mode == client.PagesAccessNamed:
		_, _ = fmt.Fprintf(out, "Site %s is shared with nobody yet, so nobody can open it. Share it with 'ankra pages share %s <subject>'.\n",
			siteName, siteName)
	case len(sharing.Grants) == 0:
		_, _ = fmt.Fprintf(out, "Site %s is shared with nobody. Share it with 'ankra pages share %s <subject>'.\n", siteName, siteName)
	default:
		switch access.Mode {
		case client.PagesAccessNamed:
			_, _ = fmt.Fprintln(out, "Only these can open it:")
		case client.PagesAccessPassword:
			_, _ = fmt.Fprintln(out, pagesPasswordSharedWithHeader(sharing.Grants))
		case client.PagesAccessOrganisation:
			_, _ = fmt.Fprintf(out, "Shared with (guests and domains open it now; the others once the site is set to named with 'ankra pages access %s named'):\n",
				siteName)
		default:
			_, _ = fmt.Fprintf(out, "Shared with (this decides who can open it once the site is set to named with 'ankra pages access %s named'):\n",
				siteName)
		}
		renderPagesGrants(out, sharing.Grants)
	}
	if history == nil {
		return
	}
	_, _ = fmt.Fprintln(out)
	if len(history.Items) == 0 {
		_, _ = fmt.Fprintln(out, "History: nothing recorded yet.")
		return
	}
	_, _ = fmt.Fprintln(out, "History, newest first:")
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"WHEN", "WHO", "WHAT"})
	for _, item := range history.Items {
		writer.AppendRow(table.Row{pagesTimestamp(item.At), pagesPublisherName(item.Actor), pagesHistoryWhat(item)})
	}
	writer.Render()
	if history.NextCursor != nil {
		_, _ = fmt.Fprintln(out, "Older lines are not shown; --history prints up to 100.")
	}
}

// pagesPasswordSharedWithHeader introduces the grants of a site with a
// password. They let members in past the password, a guest or domain grant
// too when it covers a member's verified address (the broker's
// decideByAddress); someone outside the organisation has no way in but the
// password while the site has one. The platform adds no guest or domain to
// such a site, but a site that has them can be given a password.
func pagesPasswordSharedWithHeader(grants []client.PagesGrant) string {
	for _, grant := range grants {
		if pagesIsOutsideKind(grant.Kind) {
			return "Shared with (the people in your organisation these grants name open it signed in to Ankra, without the password; anyone outside it needs the password):"
		}
	}
	return "Shared with (they open it signed in to Ankra, without the password):"
}

// pagesIsOutsideKind reports whether a grant kind opens a site to people
// outside the organisation.
func pagesIsOutsideKind(kind string) bool {
	return kind == client.PagesGrantGuest || kind == client.PagesGrantDomain
}

func renderPagesGrants(out io.Writer, grants []client.PagesGrant) {
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	writer.AppendHeader(table.Row{"KIND", "WHO", "ENDS", "ADDED BY", "ADDED"})
	for _, grant := range grants {
		writer.AppendRow(table.Row{grant.Kind, pagesGrantWho(grant), pagesGrantEnds(grant),
			pagesPublisherName(grant.CreatedBy), pagesTimestamp(grant.CreatedAt)})
	}
	writer.Render()
}

// pagesOutsideLine says whether people outside the organisation can open the
// site, and since when.
func pagesOutsideLine(sharing *client.PagesSharing) string {
	switch {
	case sharing.IsOpenOutside == nil:
		return "not known: Ankra could not read who opens the site"
	case !*sharing.IsOpenOutside:
		return "no, only people in your organisation can open it"
	case sharing.OutsideSince == nil:
		return "yes, since before Ankra recorded it"
	case sharing.OutsideSinceBy != nil && pagesPublisherName(*sharing.OutsideSinceBy) != "-":
		return fmt.Sprintf("yes, since %s (opened by %s)", pagesTimestamp(*sharing.OutsideSince),
			pagesPublisherName(*sharing.OutsideSinceBy))
	}
	return "yes, since " + pagesTimestamp(*sharing.OutsideSince)
}

// pagesGrantWho names a grant's subject, saying when it no longer exists.
func pagesGrantWho(grant client.PagesGrant) string {
	name := grant.Name
	if name == "" {
		switch grant.Kind {
		case client.PagesGrantMember:
			name = grant.UserID
		case client.PagesGrantRole:
			name = grant.Role
		case client.PagesGrantProject:
			name = grant.ProjectID
		case client.PagesGrantGroup:
			name = grant.Group
		case client.PagesGrantGuest:
			name = grant.Email
		case client.PagesGrantDomain:
			name = grant.Domain
		}
	}
	name = pagesTerminalText(name)
	switch grant.SubjectState {
	case client.PagesSubjectGone:
		return name + " (gone: opens nothing)"
	case client.PagesSubjectUnknown:
		return name + " (unknown)"
	}
	return name
}

func pagesGrantEnds(grant client.PagesGrant) string {
	switch {
	case grant.EndsAt == nil:
		return "never"
	case grant.HasEnded:
		return "ended " + pagesTimestamp(*grant.EndsAt)
	}
	return pagesTimestamp(*grant.EndsAt)
}

// pagesGrantLabel names a grant the way a sentence does.
func pagesGrantLabel(grant client.PagesGrant) string {
	who := pagesGrantWho(grant)
	switch grant.Kind {
	case client.PagesGrantRole:
		return "role " + who
	case client.PagesGrantProject:
		return "project " + who
	case client.PagesGrantGroup:
		return "group " + who
	case client.PagesGrantGuest:
		if grant.Email == "" {
			return "a guest whose address Ankra does not show you (grant " + grant.ID + ")"
		}
		return "guest " + who
	case client.PagesGrantDomain:
		return "everyone at " + who
	}
	return who
}

func pagesPublisherName(publisher client.PagesPublisher) string {
	switch {
	case publisher.Name != "":
		return pagesTerminalText(publisher.Name)
	case publisher.Kind == "pipeline":
		return "a pipeline"
	case publisher.Kind == "ankra":
		return "Ankra"
	}
	return "-"
}

// pagesHistoryWhat says what a History line records.
func pagesHistoryWhat(item client.PagesHistoryItem) string {
	what := strings.TrimPrefix(item.Action, "pages.")
	what = strings.ReplaceAll(what, "_", " ")
	if item.Action == pagesHistoryMovedToProject {
		return fmt.Sprintf("%s: %s -> %s", what, pagesHistoryProject(item.From), pagesHistoryProject(item.To))
	}
	if item.Action == pagesHistoryNetworksChanged {
		return fmt.Sprintf("%s: %s -> %s", what, pagesHistoryNetworks(item.From), pagesHistoryNetworks(item.To))
	}
	if item.Action == pagesHistoryHeadersChanged {
		return fmt.Sprintf("%s: %s -> %s", what, pagesHistoryHeaders(item.From), pagesHistoryHeaders(item.To))
	}
	if item.From != nil || item.To != nil {
		what += fmt.Sprintf(": %s -> %s", pagesHistoryValue(item.From), pagesHistoryValue(item.To))
	}
	return what
}

// pagesHistoryMovedToProject is the action of a site's move to another project.
const pagesHistoryMovedToProject = "move_to_project"

// pagesHistoryNetworksChanged is the action of a change of the networks a
// site opens from.
const pagesHistoryNetworksChanged = "pages.networks_changed"

// pagesHistoryHeadersChanged is the action of a change of what browsers and
// search engines are told of a site.
const pagesHistoryHeadersChanged = "pages.headers_changed"

// pagesHistoryHeaders is one side of such a change, in the words of 'pages
// headers'. A side in another shape is printed as it came.
func pagesHistoryHeaders(value any) string {
	settings, isSettings := value.(map[string]any)
	isIndexingAllowed, hasIndexing := settings["is_indexing_allowed"].(bool)
	isFramingAllowed, hasFraming := settings["is_framing_allowed"].(bool)
	if !isSettings || !hasIndexing || !hasFraming {
		return pagesHistoryValue(value)
	}
	word := func(isAllowed bool) string {
		if isAllowed {
			return pagesHeadersAllow
		}
		return pagesHeadersBlock
	}
	return fmt.Sprintf("search engines %s, frames %s", word(isIndexingAllowed), word(isFramingAllowed))
}

// pagesHistoryNetworks is one side of such a change; a site with no list
// opened from anywhere.
func pagesHistoryNetworks(value any) string {
	if networks, isList := value.([]any); isList && len(networks) == 0 {
		return "anywhere"
	}
	return pagesHistoryValue(value)
}

// pagesHistoryProject is one side of a move: the platform sends the project's
// name, an empty one for no project, and leaves out one the caller cannot see.
func pagesHistoryProject(value any) string {
	switch value {
	case nil:
		return "a project you cannot see"
	case "":
		return "the whole organisation"
	}
	return pagesHistoryValue(value)
}

func pagesHistoryValue(value any) string {
	if value == nil {
		return "none"
	}
	if entries, isList := value.([]any); isList {
		words := make([]string, 0, len(entries))
		for _, entry := range entries {
			words = append(words, fmt.Sprint(entry))
		}
		if len(words) == 0 {
			return "none"
		}
		return pagesTerminalText(strings.Join(words, ", "))
	}
	return pagesTerminalText(fmt.Sprint(value))
}

// pagesTerminalText makes a value safe for a terminal. What a person named
// something, and a path a visitor asked for, can carry an escape sequence that
// would rewrite the reader's screen: anything that does not print is written
// as Go writes it in a string.
func pagesTerminalText(value string) string {
	if strings.IndexFunc(value, func(character rune) bool { return !unicode.IsPrint(character) }) < 0 {
		return value
	}
	quoted := strconv.Quote(value)
	return quoted[1 : len(quoted)-1]
}

func pagesTimestamp(moment time.Time) string {
	return moment.Local().Format("2006-01-02 15:04 MST")
}

// pagesUntilFlag reads --until: a date, which ends when that day ends in the
// local time zone, or an RFC 3339 time. Nil when the flag is not given. A
// moment that is not after now is refused before anything is sent.
func pagesUntilFlag(cmd *cobra.Command, now time.Time) (*time.Time, error) {
	if !cmd.Flags().Changed("until") {
		return nil, nil
	}
	raw, _ := cmd.Flags().GetString("until")
	raw = strings.TrimSpace(raw)
	var endsAt time.Time
	if day, dayError := time.ParseInLocation("2006-01-02", raw, time.Local); dayError == nil {
		endsAt = day.AddDate(0, 0, 1)
	} else if moment, momentError := time.Parse(time.RFC3339, raw); momentError == nil {
		endsAt = moment
	} else {
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"--until takes a date such as 2026-12-31 or an RFC 3339 time such as 2026-12-31T17:00:00+01:00, not %q", raw))
	}
	if !endsAt.After(now) {
		return nil, withExitCode(exitUsage, fmt.Errorf("--until %s has already passed: give a moment in the future", raw))
	}
	endsAt = endsAt.UTC()
	return &endsAt, nil
}

// pagesSubjectNotFoundError is a subject the organisation has no match for.
// inactiveMemberStatus is set when it is a member who is no longer active,
// whose grants unshare names by grant id.
type pagesSubjectNotFoundError struct {
	message              string
	inactiveMemberStatus string
}

func (notFound *pagesSubjectNotFoundError) Error() string { return notFound.message }

// pagesSubjectBlockedError is a subject whose grants cannot be told apart
// with what the platform shows the caller: nothing is changed.
type pagesSubjectBlockedError struct{ message string }

func (blocked *pagesSubjectBlockedError) Error() string { return blocked.message }

// pagesSubjectUsageError is a subject argument that cannot name anything.
type pagesSubjectUsageError struct{ message string }

func (usage *pagesSubjectUsageError) Error() string { return usage.message }

// pagesSubjectError reports a subject that could not be resolved: not found
// exits 3, a malformed or ambiguous one 2, and a platform refusal as
// pagesError says.
func pagesSubjectError(action string, siteName string, resolveError error) error {
	var notFound *pagesSubjectNotFoundError
	var usage *pagesSubjectUsageError
	var blocked *pagesSubjectBlockedError
	switch {
	case errors.As(resolveError, &notFound):
		return withExitCode(exitNotFound, fmt.Errorf("%s: %s", action, notFound.message))
	case errors.As(resolveError, &blocked):
		return withExitCode(exitBlocked, fmt.Errorf("%s: %s", action, blocked.message))
	case errors.As(resolveError, &usage):
		return withExitCode(exitUsage, fmt.Errorf("%s: %s", action, usage.message))
	}
	return pagesError(action, siteName, resolveError)
}

// splitPagesSubject answers a subject argument's kind and the name after its
// prefix.
func splitPagesSubject(argument string) (string, string, error) {
	argument = strings.TrimSpace(argument)
	lowered := strings.ToLower(argument)
	kind, name := client.PagesGrantMember, argument
	switch {
	case strings.HasPrefix(lowered, pagesSubjectRolePrefix):
		kind, name = client.PagesGrantRole, strings.TrimSpace(argument[len(pagesSubjectRolePrefix):])
	case strings.HasPrefix(lowered, pagesSubjectProjectPrefix):
		kind, name = client.PagesGrantProject, strings.TrimSpace(argument[len(pagesSubjectProjectPrefix):])
	case strings.HasPrefix(lowered, pagesSubjectGroupPrefix):
		kind, name = client.PagesGrantGroup, strings.TrimSpace(argument[len(pagesSubjectGroupPrefix):])
	case strings.HasPrefix(lowered, pagesSubjectGuestPrefix):
		kind, name = client.PagesGrantGuest, strings.TrimSpace(argument[len(pagesSubjectGuestPrefix):])
	case strings.HasPrefix(argument, pagesSubjectDomainPrefix):
		kind, name = client.PagesGrantDomain, strings.TrimSpace(argument[len(pagesSubjectDomainPrefix):])
	}
	if name == "" {
		return "", "", &pagesSubjectUsageError{fmt.Sprintf(
			"%q names no subject: give an address, role:<name>, project:<name>, group:<name>, guest:<address> or @<domain>",
			argument)}
	}
	return kind, name, nil
}

// pagesBuiltinRoleSlugs are the platform's built-in organisation roles, which
// a role grant names by slug.
var pagesBuiltinRoleSlugs = []string{"owner", "admin", "operator", "member", "viewer"}

// pagesShareCandidateCap is how many of each kind the share candidates answer
// at most: a full answer may have left the exact match out.
const pagesShareCandidateCap = 5

// resolvePagesShareSubject turns a subject argument into the subject a share
// names, and answers how to name it in a sentence. An id is sent as it is,
// and so is a built-in role's slug: the platform checks the subject exists.
// A name is matched whole, case aside, never as part of a longer one:
//
//   - a member by their whole address, through the share candidates (the
//     share box's lookup, which finds a member by whole address for anyone
//     who may share), by the id the organisation's member list gives them,
//     or by their sign-in user id (resolvePagesShareMember);
//   - a role by its name or slug: the built-in roles by slug or name, a
//     custom role by name from the share candidates, and by name or slug
//     from the organisation's role list when roles came back but none has
//     that name;
//   - a project by its name, from the projects the caller can see, or by
//     its id.
func resolvePagesShareSubject(ctx context.Context, argument string) (client.PagesGrantSubject, string, error) {
	kind, name, splitError := splitPagesSubject(argument)
	if splitError != nil {
		return client.PagesGrantSubject{}, "", splitError
	}
	switch kind {
	case client.PagesGrantRole:
		return resolvePagesShareRole(ctx, name)
	case client.PagesGrantProject:
		return resolvePagesShareProject(ctx, name)
	case client.PagesGrantGroup:
		return resolvePagesShareGroup(name)
	case client.PagesGrantGuest:
		return resolvePagesShareGuest(name)
	case client.PagesGrantDomain:
		return resolvePagesShareDomain(name)
	}
	return resolvePagesShareMember(ctx, name)
}

// resolvePagesShareGroup names a single sign-on group as it is given: the
// platform compares it exactly, as the identity provider sends it, and
// refuses a group no sign-in has asserted.
func resolvePagesShareGroup(group string) (client.PagesGrantSubject, string, error) {
	if utf8.RuneCountInString(group) > pagesMaxGroupLength || strings.ContainsFunc(group, unicode.IsControl) {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"group:%s is not a group: a group is named as your identity provider sends it, at most %d characters",
			group, pagesMaxGroupLength)}
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantGroup, Group: group}, "group " + group, nil
}

// resolvePagesShareGuest names a guest by one plain address, lower-cased as
// the platform keeps it. Whether a member holds the address is the
// platform's to say: it shares with that member instead.
func resolvePagesShareGuest(address string) (client.PagesGrantSubject, string, error) {
	parsed, parseError := mail.ParseAddress(address)
	if parseError != nil || parsed.Name != "" || parsed.Address != address || strings.Count(address, "@") != 1 {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"guest:%s is not one plain email address such as guest:pat@partner.example", address)}
	}
	address = strings.ToLower(address)
	return client.PagesGrantSubject{Kind: client.PagesGrantGuest, Email: address}, "guest " + address, nil
}

// resolvePagesShareDomain names an email domain, lower-cased. The platform
// checks it is a domain and refuses one anyone can get an address at.
func resolvePagesShareDomain(domain string) (client.PagesGrantSubject, string, error) {
	domain = strings.ToLower(domain)
	if strings.ContainsAny(domain, "@ /:") || !strings.Contains(domain, ".") {
		return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
			"@%s is not an email domain such as @partner.example", domain)}
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantDomain, Domain: domain}, "everyone at " + domain, nil
}

// resolvePagesShareMember resolves a member subject: an address, the member
// id 'ankra org members -o json' lists, or a sign-in user id (such as
// auth0|...), which is sent as it is.
//
// The platform takes either id as the member's user_id. A member id is
// looked up in the member list only to say who it is and to refuse one who
// is no longer active or has no address; it is then sent itself, so it names
// one account even when another holds the same address. An id the member list
// does not have is sent as it is: a sign-in user id may look like one, and
// the platform checks the subject exists.
func resolvePagesShareMember(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	members := &pagesMemberList{}
	if strings.Contains(name, "@") {
		return resolvePagesShareMemberAddress(ctx, name, members)
	}
	asSent := client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: name}
	if !isPagesUUID(name) {
		return asSent, "member " + name, nil
	}
	listed, readError := members.read()
	if readError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf("reading your organisation's members to find member %s: %w",
			name, readError)
	}
	var member *client.OrganisationMember
	for index := range listed {
		if strings.EqualFold(trimmedOptional(listed[index].ID), name) {
			member = &listed[index]
			break
		}
	}
	if member == nil {
		return asSent, "member " + name, nil
	}
	if status := trimmedOptional(member.Status); status != "active" {
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s is not an active member of your organisation (%s), so a site cannot be shared with them",
			name, pagesMemberStatusWord(status)), inactiveMemberStatus: pagesMemberStatusWord(status)}
	}
	address := trimmedOptional(member.Email)
	if address == "" {
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s has no address: a site is shared with people, not with service accounts", name)}
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: trimmedOptional(member.ID)}, address, nil
}

// pagesMemberList reads the organisation's member list once, when it is
// first needed.
type pagesMemberList struct {
	members  []client.OrganisationMember
	readErr  error
	haveRead bool
}

func (list *pagesMemberList) read() ([]client.OrganisationMember, error) {
	if !list.haveRead {
		list.haveRead = true
		list.members, list.readErr = readPagesOrganisationMembers()
	}
	return list.members, list.readErr
}

// resolvePagesShareMemberAddress finds the member with the address in the
// share candidates, compared without case. The platform keeps addresses
// with their case, so two accounts can hold one address in two cases: a
// share then names neither, and asks for an id.
//
// The candidates answer at most five members, by part of the name or the
// address. An answer with fewer is complete: every member with the address
// is in it. A full one may have left some out, so the organisation's member
// list says how many active members hold the address, and when one does and
// the search left them out, their id from the member list names them.
func resolvePagesShareMemberAddress(ctx context.Context, address string,
	members *pagesMemberList) (client.PagesGrantSubject, string, error) {
	found, isFull, lookupError := pagesShareCandidatesWithAddress(ctx, address)
	if lookupError != nil {
		return client.PagesGrantSubject{}, "", lookupError
	}
	switch {
	case len(found) > 1:
		return client.PagesGrantSubject{}, "", pagesMemberAddressAmbiguous(address, found, nil)
	case len(found) == 1 && !isFull:
		return pagesShareMemberSubject(found[0])
	case len(found) == 0 && !isFull:
		return client.PagesGrantSubject{}, "", pagesMemberAddressNotFound(address)
	}
	listed, readError := members.read()
	if readError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf(
			"the platform's member search answers at most %d members, so your organisation's members were read to find %s: %w",
			pagesShareCandidateCap, address, readError)
	}
	var holders []client.OrganisationMember
	for _, member := range listed {
		if strings.EqualFold(trimmedOptional(member.Email), address) && trimmedOptional(member.Status) == "active" {
			holders = append(holders, member)
		}
	}
	switch {
	case len(holders) == 0:
		return client.PagesGrantSubject{}, "", pagesMemberAddressNotFound(address)
	case len(holders) > 1:
		return client.PagesGrantSubject{}, "", pagesMemberAddressAmbiguous(address, found, holders)
	case len(found) == 1:
		return pagesShareMemberSubject(found[0])
	}
	return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: trimmedOptional(holders[0].ID)}, address, nil
}

// pagesShareCandidatesWithAddress asks the share candidates for the address
// and answers every member among them who holds it, compared without case. isFull is true when the answer held as many
// members as the platform answers at most.
func pagesShareCandidatesWithAddress(ctx context.Context,
	address string) ([]client.PagesShareCandidateMember, bool, error) {
	candidates, candidatesError := apiClient.ListPagesShareCandidates(ctx, address)
	if candidatesError != nil {
		return nil, false, candidatesError
	}
	var found []client.PagesShareCandidateMember
	for _, candidate := range candidates.Members {
		if strings.EqualFold(strings.TrimSpace(candidate.Email), address) {
			found = append(found, candidate)
		}
	}
	return found, len(candidates.Members) >= pagesShareCandidateCap, nil
}

func pagesShareMemberSubject(member client.PagesShareCandidateMember) (client.PagesGrantSubject, string, error) {
	return client.PagesGrantSubject{Kind: client.PagesGrantMember, UserID: member.UserID}, member.Email, nil
}

// pagesMemberAddressAmbiguous refuses an address more than one member holds,
// in different cases. It names the sign-in user ids the share candidates
// answered, and the addresses of the members the member list has when the
// search did not answer every one of them.
func pagesMemberAddressAmbiguous(address string, found []client.PagesShareCandidateMember,
	holders []client.OrganisationMember) error {
	userIDs := make([]string, 0, len(found))
	for _, member := range found {
		userIDs = append(userIDs, member.UserID)
	}
	sort.Strings(userIDs)
	message := fmt.Sprintf("more than one member has the address %s: name one by the id 'ankra org members -o json' lists", address)
	if len(userIDs) > 0 {
		message += ", or by their sign-in user id (" + strings.Join(userIDs, ", ") + ")"
	}
	if len(holders) > len(found) {
		addresses := make([]string, 0, len(holders))
		for _, holder := range holders {
			addresses = append(addresses, trimmedOptional(holder.Email))
		}
		sort.Strings(addresses)
		message += fmt.Sprintf("; the member list has %d of them (%s)", len(holders), strings.Join(addresses, ", "))
	}
	return &pagesSubjectUsageError{message}
}

func pagesMemberAddressNotFound(address string) error {
	return &pagesSubjectNotFoundError{message: fmt.Sprintf(
		"no member of your organisation has the address %s; to share with someone outside it, name them guest:%s (with --until)",
		address, address)}
}

// readPagesOrganisationMembers reads the member list of the organisation
// this invocation acts in.
func readPagesOrganisationMembers() ([]client.OrganisationMember, error) {
	organisationID, resolveError := resolveOrganisationID()
	if resolveError != nil {
		return nil, resolveError
	}
	organisation, readError := apiClient.GetOrganisation(organisationID)
	if readError != nil {
		return nil, readError
	}
	return organisation.Members, nil
}

func pagesMemberStatusWord(status string) string {
	if status == "" {
		return "no status"
	}
	return status
}

func resolvePagesShareRole(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	if isPagesUUID(name) {
		return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: strings.ToLower(name)}, "role " + name, nil
	}
	for _, slug := range pagesBuiltinRoleSlugs {
		if strings.EqualFold(slug, name) {
			return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: slug}, "role " + slug, nil
		}
	}
	candidates, candidatesError := apiClient.ListPagesShareCandidates(ctx, name)
	if candidatesError != nil {
		return client.PagesGrantSubject{}, "", candidatesError
	}
	matches := map[string]string{}
	for _, role := range candidates.Roles {
		if strings.EqualFold(role.Name, name) {
			matches[role.Role] = role.Name
		}
	}
	// The share box finds a custom role by its slug too but answers only its
	// id and name, and keeps five: roles that came back with none of that
	// name may hold the slug, or have left the exact one out. The role list
	// carries every role's slug.
	if len(matches) == 0 && len(candidates.Roles) > 0 {
		roles, rolesError := apiClient.ListOrganisationRoles(ctx)
		if rolesError != nil {
			found := make([]string, 0, len(candidates.Roles))
			for _, role := range candidates.Roles {
				found = append(found, role.Name+": "+role.Role)
			}
			return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
				"no role found is named %q, and the organisation's role list, which says their slugs, could not be read (%v): name the role by its id (%s)",
				name, rolesError, strings.Join(found, ", "))}
		}
		for _, role := range roles {
			if strings.EqualFold(role.Name, name) || strings.EqualFold(role.Slug, name) {
				identifier := role.ID
				if role.IsBuiltin {
					identifier = role.Slug
				}
				matches[identifier] = role.Name
			}
		}
	}
	switch len(matches) {
	case 0:
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"your organisation has no role named %q; 'ankra org roles' lists the built-in ones", name)}
	case 1:
		for identifier, roleName := range matches {
			return client.PagesGrantSubject{Kind: client.PagesGrantRole, Role: identifier}, "role " + roleName, nil
		}
	}
	identifiers := make([]string, 0, len(matches))
	for identifier := range matches {
		identifiers = append(identifiers, identifier)
	}
	sort.Strings(identifiers)
	return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
		"more than one role is named %q: name it by its id (%s)", name, strings.Join(identifiers, ", "))}
}

func resolvePagesShareProject(ctx context.Context, name string) (client.PagesGrantSubject, string, error) {
	if isPagesUUID(name) {
		return client.PagesGrantSubject{Kind: client.PagesGrantProject, ProjectID: strings.ToLower(name)},
			"project " + name, nil
	}
	projects, projectsError := apiClient.ListProjects()
	if projectsError != nil {
		return client.PagesGrantSubject{}, "", fmt.Errorf("reading your projects to find %q: %w", name, projectsError)
	}
	var matches []client.ProjectSummary
	for _, project := range projects {
		if strings.EqualFold(project.Name, name) {
			matches = append(matches, project)
		}
	}
	switch len(matches) {
	case 0:
		return client.PagesGrantSubject{}, "", &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"no project named %q can be shared with by you; 'ankra project list' lists the projects you reach", name)}
	case 1:
		return client.PagesGrantSubject{Kind: client.PagesGrantProject, ProjectID: matches[0].ID},
			"project " + matches[0].Name, nil
	}
	ids := make([]string, 0, len(matches))
	for _, project := range matches {
		ids = append(ids, project.ID)
	}
	return client.PagesGrantSubject{}, "", &pagesSubjectUsageError{fmt.Sprintf(
		"more than one project is named %q: name it by its id (%s)", name, strings.Join(ids, ", "))}
}

// isPagesUUID reports whether text is a uuid, which names a custom role or a
// project directly.
func isPagesUUID(text string) bool {
	return pagesUUIDPattern.MatchString(text)
}

var pagesUUIDPattern = regexp.MustCompile(`^(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// pagesGrantSubjectMatches reports whether a grant's subject id or name is
// the name an argument gives. A member's sign-in user id and address are
// compared with their case: the platform keeps both as they are, and two
// accounts can hold one address in two cases. Anything else is compared
// without case.
func pagesGrantSubjectMatches(kind string, subjectID string, grantName string, name string) bool {
	if kind == client.PagesGrantMember {
		if subjectID == name {
			return true
		}
		if strings.Contains(name, "@") {
			return grantName != "" && grantName == name
		}
		return grantName != "" && strings.EqualFold(grantName, name)
	}
	return strings.EqualFold(subjectID, name) || (grantName != "" && strings.EqualFold(grantName, name))
}

// pagesGrantIsOfMember reports whether a member's grant names the member
// with the id: their sign-in user id, or their id in the organisation's
// member list, which the platform answers only to a caller who may list
// members.
func pagesGrantIsOfMember(grant client.PagesGrant, id string) bool {
	return grant.Kind == client.PagesGrantMember && id != "" &&
		(grant.UserID == id || strings.EqualFold(grant.MemberID, id))
}

// findPagesGrant finds the site's grant a subject argument names: a grant id,
// a grant whose subject's id or name is the argument, or, for an address or
// a role or project name the grants do not show, the subject the share
// candidates resolve it to.
func findPagesGrant(ctx context.Context, grants []client.PagesGrant, argument string) (client.PagesGrant, error) {
	for _, grant := range grants {
		if strings.EqualFold(grant.ID, argument) {
			return grant, nil
		}
	}
	kind, name, splitError := splitPagesSubject(argument)
	if splitError != nil {
		return client.PagesGrant{}, splitError
	}
	var matches []client.PagesGrant
	for _, grant := range grants {
		if grant.Kind != kind {
			continue
		}
		subjectID := map[string]string{client.PagesGrantMember: grant.UserID, client.PagesGrantRole: grant.Role,
			client.PagesGrantProject: grant.ProjectID, client.PagesGrantGroup: grant.Group,
			client.PagesGrantGuest: grant.Email, client.PagesGrantDomain: grant.Domain}[kind]
		if pagesGrantSubjectMatches(kind, subjectID, grant.Name, name) ||
			(kind == client.PagesGrantMember && pagesGrantIsOfMember(grant, name)) {
			matches = append(matches, grant)
		}
	}
	// A guest typed as a plain address: removing a grant opens nothing, so
	// the guest's grant is found without guest: in front, when no member's
	// grant has the address.
	if len(matches) == 0 && kind == client.PagesGrantMember && strings.Contains(name, "@") {
		for _, grant := range grants {
			if grant.Kind == client.PagesGrantGuest && strings.EqualFold(grant.Email, name) {
				matches = append(matches, grant)
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return client.PagesGrant{}, &pagesSubjectUsageError{fmt.Sprintf(
			"more than one grant matches %q: name the grant by its id, as 'ankra pages sharing <site> -o json' lists it", argument)}
	}
	subject, label, resolveError := resolvePagesShareSubject(ctx, argument)
	var notFound *pagesSubjectNotFoundError
	if errors.As(resolveError, &notFound) && notFound.inactiveMemberStatus != "" {
		return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"member %s is no longer an active member of your organisation (%s), so their grant is not found by member: remove it by its grant id, as 'ankra pages sharing <site> -o json' lists it",
			name, notFound.inactiveMemberStatus)}
	}
	if errors.As(resolveError, &notFound) {
		return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
			"the site is not shared with %s; 'ankra pages sharing <site>' lists its grants", name)}
	}
	if resolveError != nil {
		return client.PagesGrant{}, resolveError
	}
	for _, grant := range grants {
		if grant.Kind == subject.Kind && (grant.UserID == subject.UserID || pagesGrantIsOfMember(grant, subject.UserID)) &&
			grant.Role == subject.Role && grant.ProjectID == subject.ProjectID && grant.Group == subject.Group &&
			strings.EqualFold(grant.Email, subject.Email) && strings.EqualFold(grant.Domain, subject.Domain) {
			return grant, nil
		}
	}
	if subject.Kind == client.PagesGrantMember && strings.Contains(label, "@") {
		grant, isFound, lookupError := findPagesGrantByMemberAddress(ctx, grants, label)
		if lookupError != nil || isFound {
			return grant, lookupError
		}
	}
	return client.PagesGrant{}, &pagesSubjectNotFoundError{message: fmt.Sprintf(
		"the site is not shared with %s; 'ankra pages sharing <site>' lists its grants", name)}
}

// findPagesGrantByMemberAddress finds the grant of the member with the
// address when a member's grant came without a member id. The platform
// answers member ids only to a caller who may list the organisation's
// members, while 'ankra org members' prints them to others too. Every grant
// has the member's sign-in user id, which the share candidates answer such a
// caller for the whole address. The address is compared with its case: two
// accounts can hold one address in two cases.
func findPagesGrantByMemberAddress(ctx context.Context, grants []client.PagesGrant,
	address string) (client.PagesGrant, bool, error) {
	var unnamed []client.PagesGrant
	for _, grant := range grants {
		if grant.Kind == client.PagesGrantMember && grant.MemberID == "" {
			unnamed = append(unnamed, grant)
		}
	}
	if len(unnamed) == 0 {
		return client.PagesGrant{}, false, nil
	}
	holders, _, lookupError := pagesShareCandidatesWithAddress(ctx, address)
	if lookupError != nil {
		return client.PagesGrant{}, false, lookupError
	}
	for _, holder := range holders {
		if strings.TrimSpace(holder.Email) != address {
			continue
		}
		for _, grant := range unnamed {
			if grant.UserID == holder.UserID {
				return grant, true, nil
			}
		}
	}
	return client.PagesGrant{}, false, nil
}

func init() {
	registerStructuredOutputFlags(pagesShareCmd, pagesSharingCmd)
	pagesShareCmd.Flags().String("until", "",
		"When the grants end: a date (through that day) or an RFC 3339 time; default never, and required for a guest or a domain")
	pagesShareCmd.Flags().Bool("yes", false, "Skip the question before sharing with guests or a domain")
	pagesUnshareCmd.Flags().Bool("yes", false, "Skip the question before unsharing")
	pagesSharingCmd.Flags().Int("history", pagesSharingHistoryDefault, "How many History lines to print (0 to 100)")
	pagesCmd.AddCommand(pagesShareCmd, pagesUnshareCmd, pagesSharingCmd)
}
