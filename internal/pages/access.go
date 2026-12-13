package pages

import (
	"context"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"
)

// AccessModes lists the audiences a site can answer, in the order help text
// names them.
var AccessModes = []string{client.PagesAccessPublic, client.PagesAccessOrganisation, client.PagesAccessPassword}

// SiteAccessModes lists the audiences 'ankra pages access' sets: every
// deploy audience and named, which opens a site only to the members, roles
// and projects it is shared with. A deploy never asks for named: a site with
// no grants yet would open to nobody.
var SiteAccessModes = append(append([]string(nil), AccessModes...), client.PagesAccessNamed)

// ParseAccessMode answers the platform's name for a deploy audience a person
// typed. The American spelling of organisation is taken as it.
func ParseAccessMode(value string) (string, error) {
	return parseMode(value, AccessModes)
}

// ParseSiteAccessMode is ParseAccessMode for a site's own setting, which
// also takes named. A refusal names the deploy audiences only: named stays
// out of help until Pages sharing opens to customers (pages_sharing.go).
func ParseSiteAccessMode(value string) (string, error) {
	return parseMode(value, SiteAccessModes)
}

func parseMode(value string, modes []string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(value))
	if mode == "organization" {
		mode = client.PagesAccessOrganisation
	}
	for _, known := range modes {
		if mode == known {
			return mode, nil
		}
	}
	return "", fmt.Errorf("%q is not an access mode: use %s", value, strings.Join(AccessModes, ", "))
}

// DescribeAudience answers who can open a site in a given mode, as a phrase
// that follows "open to": "everyone", "people in your organisation", ...
// An empty mode is the audience the platform could not read.
func DescribeAudience(mode string) string {
	switch mode {
	case client.PagesAccessPublic:
		return "everyone with the address"
	case client.PagesAccessOrganisation:
		return "people in your organisation, after Ankra sign-in"
	case client.PagesAccessPassword:
		return "anyone with the site's password"
	case client.PagesAccessNamed:
		return "only the members, roles and projects it is shared with"
	case "":
		return "an audience Ankra could not read"
	}
	return mode
}

// AccessAPI is the slice of the Ankra API client that settles a site's
// access before a deploy.
type AccessAPI interface {
	GetPagesSite(ctx context.Context, siteName string) (*client.PagesSiteDetail, error)
	CreatePagesSite(ctx context.Context, name string) (*client.PagesSite, error)
	SetPagesSiteAccess(ctx context.Context, siteName string, request client.PagesSiteAccessRequest) (*client.PagesSiteAccessChange, error)
}

// AccessResult says what SettleAccess did. With an error, only CreatedSite
// means anything: Access is then the zero value, not an audience the
// platform answered.
type AccessResult struct {
	// Access is the site's access once settled; the zero value when
	// SettleAccess returned an error.
	Access client.PagesSiteAccess
	// CreatedSite is true when the site did not exist and was created to
	// carry the setting. It is set on an error too: the site then exists
	// with nothing deployed to it.
	CreatedSite bool
	// Set is true when this call stored the setting, false when the site
	// had it as its own already.
	Set bool
	// MintedPassword is true when Ankra minted a password for the site in
	// this call. The password itself is left out on purpose: a deploy's
	// output lands in CI logs, and the password can be revealed later.
	MintedPassword bool
}

// AccessConflictError refuses to deploy to a site whose own access setting
// is not the one asked for: a deploy never changes an audience someone set
// on purpose, and never goes live under a different one than asked.
type AccessConflictError struct {
	Site    string
	Asked   string
	Current client.PagesSiteAccess
}

func (conflict *AccessConflictError) Error() string {
	return fmt.Sprintf("site %s is open to %s (%s, its own setting), not to %s as --access %s asks; "+
		"change the site with 'ankra pages access %s %s', or deploy without --access to keep its setting",
		conflict.Site, DescribeAudience(conflict.Current.Mode), conflict.Current.Mode, DescribeAudience(conflict.Asked),
		conflict.Asked, conflict.Site, conflict.Asked)
}

// SettleAccess makes sure the site answers mode before a deploy sends a
// single file, so the first version never goes live more open than asked.
// A site that does not exist is created first. A site with no setting of its
// own (the default, or production's _access file, decides today) gets mode
// as its setting. A site whose own setting is mode is left as it is, and one
// whose own setting is another mode is refused with an AccessConflictError:
// changing an audience is 'ankra pages access', not a side effect of a
// deploy. A site whose access comes from a source this CLI does not know is
// refused too, for the same reason. A platform without site access settings
// answers a PagesError with client.PagesCodeAccessNotAvailable, and nothing
// is set.
func SettleAccess(ctx context.Context, api AccessAPI, siteName string, mode string, progress io.Writer) (*AccessResult, error) {
	if progress == nil {
		progress = io.Discard
	}
	result := &AccessResult{}
	site, getError := api.GetPagesSite(ctx, siteName)
	if client.IsPagesError(getError, client.PagesCodeSiteNotFound) {
		_, createError := api.CreatePagesSite(ctx, siteName)
		switch {
		case createError == nil:
			result.CreatedSite = true
			_, _ = fmt.Fprintf(progress, "Created site %s.\n", siteName)
			site, getError = nil, nil
		case client.IsPagesError(createError, client.PagesCodeSiteNameTaken):
			// Taken by a deploy of this organisation that created it a moment
			// ago, or by another organisation: reading it again tells which.
			site, getError = api.GetPagesSite(ctx, siteName)
			if client.IsPagesError(getError, client.PagesCodeSiteNotFound) {
				return nil, createError
			}
		default:
			return nil, createError
		}
	}
	if getError != nil {
		return nil, getError
	}
	if site != nil {
		current := site.Access
		if current == nil {
			return nil, &client.PagesError{Code: client.PagesCodeAccessNotAvailable,
				Message: "This Ankra platform does not report who can open a Pages site yet."}
		}
		switch current.DecidedBy {
		case client.PagesAccessDecidedBySite:
			if current.Mode != mode {
				return nil, &AccessConflictError{Site: siteName, Asked: mode, Current: *current}
			}
			result.Access = *current
			return result, nil
		case client.PagesAccessDecidedByVersion, client.PagesAccessDecidedByDefault, client.PagesAccessDecidedByUnknown:
			// No setting of its own yet: --access gives it one below.
		default:
			// A source this CLI does not know may be a setting someone chose,
			// which a deploy must not overwrite.
			return nil, fmt.Errorf("the platform says the access of site %s is decided by %q, which this version of the CLI "+
				"does not know, so --access does not change it and nothing was deployed; set it with 'ankra pages access %s %s', "+
				"or update the CLI", siteName, current.DecidedBy, siteName, mode)
		}
	}
	change, setError := api.SetPagesSiteAccess(ctx, siteName, client.PagesSiteAccessRequest{Mode: mode})
	if setError != nil {
		return result, setError
	}
	result.Set = true
	result.Access = change.Access()
	result.MintedPassword = change.Password != ""
	return result, nil
}
