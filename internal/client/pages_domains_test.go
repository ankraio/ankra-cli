package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// A platform without the custom domain routes answers 404 with no Pages code
// or 405; both read as custom domains not being available, never as Ankra
// Pages missing altogether.
func TestPagesCustomDomainRoutesAPlatformLacksReadAsUnavailable(t *testing.T) {
	for _, statusCode := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(statusCode)
			_, _ = writer.Write([]byte(`{"detail":"Not Found"}`))
		}))
		apiClient := New("token", server.URL)
		_, listError := apiClient.ListPagesCustomDomains(context.Background(), "docs")
		_, addError := apiClient.AddPagesCustomDomain(context.Background(), "docs", "www.example.com")
		_, verifyError := apiClient.VerifyPagesCustomDomain(context.Background(), "docs", "www.example.com")
		removeError := apiClient.RemovePagesCustomDomain(context.Background(), "docs", "www.example.com")
		_, setError := apiClient.SetPagesPrimaryCustomDomain(context.Background(), "docs", "www.example.com")
		clearError := apiClient.ClearPagesPrimaryCustomDomain(context.Background(), "docs", "www.example.com")
		server.Close()
		for _, requestError := range []error{setError, clearError} {
			if !IsPagesError(requestError, PagesCodePrimaryDomainUnavailable) {
				t.Errorf("status %d answered %#v, want %s", statusCode, requestError, PagesCodePrimaryDomainUnavailable)
			}
		}
		for _, requestError := range []error{listError, addError, verifyError, removeError} {
			if !IsPagesError(requestError, PagesCodeCustomDomainsUnavailable) {
				t.Errorf("status %d answered %#v, want %s", statusCode, requestError, PagesCodeCustomDomainsUnavailable)
			}
		}
	}
}

// The documents below are what the cluster's custom domain and site create
// routes write (pagesitesapi customDomainNotVerifiedResponse and
// siteNameHeldResponse).
func TestPagesNotVerifiedAndHeldRefusalsCarryTheirDetails(t *testing.T) {
	notVerified := []byte(`{"type":"about:blank","title":"The hostname is not verified yet: No TXT record was found. DNS changes can take a few minutes to appear.",` +
		`"status":409,"detail":"pages_domain_not_verified","reason":"pages_domain_not_verified","code":"pages_domain_not_verified",` +
		`"message":"The hostname is not verified yet: No TXT record was found. DNS changes can take a few minutes to appear.",` +
		`"missing":["No TXT record was found."]}`)
	refusal, isRefusal := AsPagesError(pagesErrorFromResponse(http.StatusConflict, notVerified))
	if !isRefusal || refusal.Code != PagesCodeDomainNotVerified ||
		!slices.Equal(refusal.Missing, []string{"No TXT record was found."}) || string(refusal.Document) != string(notVerified) {
		t.Errorf("not verified decoded as %#v", refusal)
	}

	held := []byte(`{"type":"about:blank","title":"That site name belonged to a site another organisation deleted.","status":409,` +
		`"detail":"pages_site_name_held","reason":"pages_site_name_held","code":"pages_site_name_held",` +
		`"message":"That site name belonged to a site another organisation deleted.","held_until":"2027-01-09T10:30:00Z"}`)
	refusal, isRefusal = AsPagesError(pagesErrorFromResponse(http.StatusConflict, held))
	if !isRefusal || refusal.Code != PagesCodeSiteNameHeld ||
		!refusal.HeldUntil.Equal(time.Date(2027, 1, 9, 10, 30, 0, 0, time.UTC)) {
		t.Errorf("held decoded as %#v", refusal)
	}
}
