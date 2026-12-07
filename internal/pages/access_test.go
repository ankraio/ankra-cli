package pages

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func settle(t *testing.T, fake *pagestest.Server, mode string) (*AccessResult, string, error) {
	t.Helper()
	progress := new(bytes.Buffer)
	result, settleError := SettleAccess(context.Background(), newAPI(fake), "docs", mode, progress)
	return result, progress.String(), settleError
}

func TestParseAccessModeTakesThePlatformsNamesAndTheAmericanSpelling(t *testing.T) {
	for typed, want := range map[string]string{"public": "public", "Organisation": "organisation",
		"organization": "organisation", " password ": "password"} {
		if got, parseError := ParseAccessMode(typed); parseError != nil || got != want {
			t.Errorf("ParseAccessMode(%q) = %q, %v; want %q", typed, got, parseError, want)
		}
	}
	if _, parseError := ParseAccessMode("private"); parseError == nil ||
		!strings.Contains(parseError.Error(), "public, organisation, password") {
		t.Errorf("ParseAccessMode(private) = %v, want a refusal naming the modes", parseError)
	}
}

// A new site is created and given its setting before anything is uploaded,
// so its first version can never go live more open than asked.
func TestSettleAccessCreatesANewSiteAndSetsItBeforeTheDeploy(t *testing.T) {
	fake := pagestest.New(t)

	result, progress, settleError := settle(t, fake, client.PagesAccessPublic)
	if settleError != nil {
		t.Fatalf("settle: %v", settleError)
	}
	want := []string{
		"GET /api/v1/org/pages/sites/docs",
		"POST /api/v1/org/pages/sites",
		"PUT /api/v1/org/pages/sites/docs/access",
	}
	if requests := fake.Requests(); !slices.Equal(requests, want) {
		t.Fatalf("requests = %v, want %v", requests, want)
	}
	if !result.CreatedSite || !result.Set || result.Access.Mode != client.PagesAccessPublic ||
		result.Access.DecidedBy != client.PagesAccessDecidedBySite {
		t.Errorf("result = %+v", result)
	}
	if state := fake.Access("docs"); !state.HasOwnSetting || state.Mode != client.PagesAccessPublic {
		t.Errorf("site access = %+v, want its own public setting", state)
	}
	if bodies := fake.AccessBodies(); len(bodies) != 1 || len(bodies[0]) != 1 || bodies[0]["mode"] != "public" {
		t.Errorf("access bodies = %v, want only the mode, so the previews setting is kept", bodies)
	}
	if !strings.Contains(progress, "Created site docs.") {
		t.Errorf("progress = %q", progress)
	}
}

func TestSettleAccessSetsASiteTheDefaultStillDecides(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	result, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
	if settleError != nil {
		t.Fatalf("settle: %v", settleError)
	}
	if result.CreatedSite || !result.Set || !fake.Access("docs").HasOwnSetting {
		t.Errorf("result = %+v; access %+v", result, fake.Access("docs"))
	}
}

// A site whose production _access file could not be read has no setting of
// its own, so --access gives it one rather than guessing.
func TestSettleAccessSetsASiteWhoseAudienceIsUnknown(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.MakeAccessUnknown("docs")

	result, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
	if settleError != nil || !result.Set || fake.Access("docs").Mode != client.PagesAccessOrganisation {
		t.Fatalf("settle = %+v, %v", result, settleError)
	}
}

func TestSettleAccessLeavesASiteWhoseOwnSettingIsTheOneAsked(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.SetAccess("docs", client.PagesAccessOrganisation, false, "")

	result, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
	if settleError != nil {
		t.Fatalf("settle: %v", settleError)
	}
	if result.Set || result.Access.Mode != client.PagesAccessOrganisation {
		t.Errorf("result = %+v", result)
	}
	if requests := fake.Requests(); !slices.Equal(requests, []string{"GET /api/v1/org/pages/sites/docs"}) {
		t.Errorf("requests = %v, want only the read", requests)
	}
}

// A deploy never changes an audience someone set: a site set to public is not
// closed by a deploy's --access organisation, and one set to organisation is
// not opened by --access public. Either way nothing is written.
func TestSettleAccessRefusesASiteWhoseOwnSettingIsAnother(t *testing.T) {
	for _, current := range []string{client.PagesAccessPublic, client.PagesAccessPassword} {
		fake := pagestest.New(t)
		fake.AddSite("docs")
		fake.SetAccess("docs", current, false, "a-long-enough-password")

		_, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
		var conflict *AccessConflictError
		if !errors.As(settleError, &conflict) || conflict.Current.Mode != current ||
			!strings.Contains(settleError.Error(), "ankra pages access docs organisation") {
			t.Fatalf("site set to %s: settle error = %v, want the conflict", current, settleError)
		}
		if bodies := fake.AccessBodies(); len(bodies) != 0 || fake.Access("docs").Mode != current {
			t.Errorf("site set to %s: access written %v, now %+v", current, bodies, fake.Access("docs"))
		}
	}
}

func TestSettleAccessReportsAMintedPasswordWithoutHoldingIt(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	result, progress, settleError := settle(t, fake, client.PagesAccessPassword)
	if settleError != nil {
		t.Fatalf("settle: %v", settleError)
	}
	minted := fake.Access("docs").Password
	if !result.MintedPassword || minted == "" || strings.Contains(progress, minted) {
		t.Errorf("result = %+v; progress %q carries the password %q", result, progress, minted)
	}
}

func TestSettleAccessOnAPlatformWithoutSiteAccessSetsNothing(t *testing.T) {
	fake := pagestest.New(t)
	fake.LackSiteAccess()
	fake.AddSite("docs")

	_, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
	if !client.IsPagesError(settleError, client.PagesCodeAccessNotAvailable) {
		t.Fatalf("settle error = %v, want access not available", settleError)
	}
	if requests := fake.Requests(); !slices.Equal(requests, []string{"GET /api/v1/org/pages/sites/docs"}) {
		t.Errorf("requests = %v, want only the read", requests)
	}
}

func TestSettleAccessOnAPlatformWithoutSiteAccessSaysItCreatedTheSite(t *testing.T) {
	fake := pagestest.New(t)
	fake.LackSiteAccess()

	result, _, settleError := settle(t, fake, client.PagesAccessOrganisation)
	if !client.IsPagesError(settleError, client.PagesCodeAccessNotAvailable) {
		t.Fatalf("settle error = %v, want access not available", settleError)
	}
	if result == nil || !result.CreatedSite || !fake.HasSite("docs") {
		t.Errorf("result = %+v, site created %v", result, fake.HasSite("docs"))
	}
}

// A name another organisation holds is refused as the deploy refuses it; a
// name this organisation's concurrent deploy just took is that site.
func TestSettleAccessTellsANameTakenElsewhereFromOneJustCreatedHere(t *testing.T) {
	fake := pagestest.New(t)
	fake.TakeName("docs")
	if _, _, settleError := settle(t, fake, client.PagesAccessOrganisation); !client.IsPagesError(settleError,
		client.PagesCodeSiteNameTaken) {
		t.Fatalf("settle error = %v, want the name-taken refusal", settleError)
	}
}

// driftedAccessAPI answers a site whose access comes from a source this CLI
// does not know, and records whether anything was written.
type driftedAccessAPI struct {
	wrote bool
}

func (api *driftedAccessAPI) GetPagesSite(context.Context, string) (*client.PagesSiteDetail, error) {
	site := &client.PagesSiteDetail{}
	site.Name = "docs"
	site.Access = &client.PagesSiteAccess{Mode: client.PagesAccessPublic, DecidedBy: "project"}
	return site, nil
}

func (api *driftedAccessAPI) CreatePagesSite(context.Context, string) (*client.PagesSite, error) {
	api.wrote = true
	return &client.PagesSite{}, nil
}

func (api *driftedAccessAPI) SetPagesSiteAccess(context.Context, string, client.PagesSiteAccessRequest) (*client.PagesSiteAccessChange, error) {
	api.wrote = true
	return &client.PagesSiteAccessChange{}, nil
}

// A source of the audience the CLI does not know may be a setting someone
// chose, so --access refuses rather than overwrite it.
func TestSettleAccessRefusesAnAccessSourceItDoesNotKnow(t *testing.T) {
	api := &driftedAccessAPI{}
	_, settleError := SettleAccess(context.Background(), api, "docs", client.PagesAccessOrganisation, nil)
	if settleError == nil || !strings.Contains(settleError.Error(), `decided by "project"`) || api.wrote {
		t.Fatalf("settle error = %v; wrote %v", settleError, api.wrote)
	}
}
