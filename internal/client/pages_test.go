package client

import (
	"errors"
	"net/http"
	"slices"
	"testing"
)

// The documents below are byte for byte what the Pages routes write
// (cluster go/internal/pagesitesapi: writeCoded and the 409 uploads-missing
// answer), so the shared envelope decoder is pinned to the Pages wire shape.
func TestPagesRefusalsDecodeFromThePlatformsProblemDocument(t *testing.T) {
	siteNotFound := []byte(`{"code":"pages_site_not_found","detail":"pages_site_not_found","message":"Site not found.",` +
		`"reason":"pages_site_not_found","status":404,"title":"Site not found.","type":"about:blank"}`)
	refusal, isPagesRefusal := AsPagesError(pagesErrorFromResponse(http.StatusNotFound, siteNotFound))
	if !isPagesRefusal || refusal.Code != PagesCodeSiteNotFound || refusal.Message != "Site not found." ||
		refusal.StatusCode != http.StatusNotFound {
		t.Errorf("site not found decoded as %#v", refusal)
	}

	uploadsMissing := []byte(`{"type":"about:blank","title":"1 file has not been uploaded yet, or was uploaded with a different size.",` +
		`"status":409,"detail":"pages_uploads_missing","reason":"pages_uploads_missing","code":"pages_uploads_missing",` +
		`"message":"1 file has not been uploaded yet, or was uploaded with a different size.",` +
		`"missing_sha256":["9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"]}`)
	refusal, isPagesRefusal = AsPagesError(pagesErrorFromResponse(http.StatusConflict, uploadsMissing))
	if !isPagesRefusal || refusal.Code != PagesCodeUploadsMissing ||
		!slices.Equal(refusal.MissingSHA256, []string{"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}) {
		t.Errorf("uploads missing decoded as %#v", refusal)
	}
}

func TestPagesResponsesWithoutAPagesCodeKeepTheirClass(t *testing.T) {
	if refusal, _ := AsPagesError(pagesErrorFromResponse(http.StatusNotFound, []byte(`{"detail":"Not Found"}`))); refusal == nil ||
		refusal.Code != PagesCodeNotAvailable {
		t.Errorf("a 404 from a platform without the Pages routes = %#v, want pages_not_available", refusal)
	}
	var permissionDenied *PermissionDeniedError
	if !errors.As(pagesErrorFromResponse(http.StatusForbidden, []byte(`{"detail":"Not allowed in this organisation"}`)),
		&permissionDenied) {
		t.Error("a 403 without a Pages code is not a permission refusal")
	}
	if !errors.Is(pagesErrorFromResponse(http.StatusUnauthorized, nil), ErrUnauthorized) {
		t.Error("a 401 is not ErrUnauthorized")
	}
	if IsPagesError(pagesErrorFromResponse(http.StatusInternalServerError, []byte("boom")), PagesCodeNotAvailable) {
		t.Error("a 500 read as a Pages refusal")
	}
}
