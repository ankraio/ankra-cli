package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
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

// The uploader keeps at most its concurrency of connections to the store and
// reuses them from file to file: a deploy pays for each TLS handshake once,
// and uploads past that many wait for a connection instead of opening one
// (ankra-pwj130.73). The store holds the first uploads until that many are in
// flight, so every upload asks for a connection before any is free again.
func TestPagesUploaderReusesAtMostItsConcurrencyOfConnections(t *testing.T) {
	const concurrency = 3
	const uploads = 4 * concurrency
	var mutex sync.Mutex
	connections, inFlight, peak := 0, 0, 0
	allInFlight := make(chan struct{})
	var releaseOnce sync.Once
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)
		mutex.Lock()
		inFlight++
		peak = max(peak, inFlight)
		if inFlight >= concurrency {
			releaseOnce.Do(func() { close(allInFlight) })
		}
		mutex.Unlock()
		select {
		case <-allInFlight:
		case <-time.After(10 * time.Second):
		}
		mutex.Lock()
		inFlight--
		mutex.Unlock()
		writer.WriteHeader(http.StatusOK)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			mutex.Lock()
			connections++
			mutex.Unlock()
		}
	}
	server.Start()
	defer server.Close()

	uploader := NewPagesUploader(concurrency)
	uploadErrors := make(chan error, uploads)
	var group sync.WaitGroup
	for index := range uploads {
		group.Go(func() {
			body := fmt.Appendf(nil, "file %d", index)
			upload := PagesUpload{Method: http.MethodPut, URL: server.URL + "/storage/" + strconv.Itoa(index),
				SizeBytes: int64(len(body))}
			uploadErrors <- uploader.UploadPagesFile(context.Background(), upload, bytes.NewReader(body))
		})
	}
	group.Wait()
	close(uploadErrors)
	for uploadError := range uploadErrors {
		if uploadError != nil {
			t.Fatalf("upload: %v", uploadError)
		}
	}
	mutex.Lock()
	defer mutex.Unlock()
	if connections < 1 || connections > concurrency {
		t.Errorf("%d uploads opened %d connections, want 1 to %d reused", uploads, connections, concurrency)
	}
	if peak > concurrency {
		t.Errorf("the store had %d uploads in flight at once, want at most %d", peak, concurrency)
	}
}

// A platform with Pages but without site access settings answers the access
// routes 404 without a Pages code, or 405 where another route holds the
// path. Neither may read as "no Pages at all" or as a missing site.
func TestPagesAccessRoutesOnAnOlderPlatformAreReportedAsNotAvailable(t *testing.T) {
	for _, statusCode := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(statusCode)
			_, _ = writer.Write([]byte(`{"detail":"Not Found"}`))
		}))
		apiClient := New("token", server.URL)
		_, setError := apiClient.SetPagesSiteAccess(context.Background(), "docs",
			PagesSiteAccessRequest{Mode: PagesAccessOrganisation})
		_, revealError := apiClient.RevealPagesSitePassword(context.Background(), "docs")
		server.Close()
		for name, routeError := range map[string]error{"set": setError, "reveal": revealError} {
			if !IsPagesError(routeError, PagesCodeAccessNotAvailable) {
				t.Errorf("%s answered %d: error = %v, want %s", name, statusCode, routeError, PagesCodeAccessNotAvailable)
			}
		}
	}
}

func TestPagesSiteAccessRequestLeavesOutWhatItKeeps(t *testing.T) {
	encoded, _ := json.Marshal(PagesSiteAccessRequest{Mode: PagesAccessPassword})
	if string(encoded) != `{"mode":"password"}` {
		t.Errorf("a bare mode encodes as %s: an absent previews field keeps the site's setting", encoded)
	}
	organisationOnly := false
	encoded, _ = json.Marshal(PagesSiteAccessRequest{Mode: PagesAccessPublic, PreviewsOrganisationOnly: &organisationOnly})
	if string(encoded) != `{"mode":"public","previews_organisation_only":false}` {
		t.Errorf("previews following the site encodes as %s", encoded)
	}
}

// The site's access keeps the platform's own document, so -o json prints the
// fields the CLI does not know yet, and an audience the platform could not
// read stays without a mode rather than turning into one.
func TestGetPagesSiteKeepsTheAccessDocument(t *testing.T) {
	document := `{"id":"0b7c4dff-5f6a-4b8c-9d0e-1f2a3b4c5d01","name":"docs","url":"https://docs.pages.example",` +
		`"is_taken_down":false,"created_at":"2026-12-07T09:00:00Z","updated_at":"2026-12-07T09:00:00Z",` +
		`"access":{"decided_by":"unknown","previews_organisation_only":false,"added_later":1},"aliases":[]}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(document))
	}))
	defer server.Close()
	site, getError := New("token", server.URL).GetPagesSite(context.Background(), "docs")
	if getError != nil {
		t.Fatalf("get: %v", getError)
	}
	if site.Access == nil || site.Access.Mode != "" || site.Access.DecidedBy != PagesAccessDecidedByUnknown {
		t.Fatalf("access = %+v", site.Access)
	}
	if got := string(site.Access.RawJSON()); got != `{"decided_by":"unknown","previews_organisation_only":false,"added_later":1}` {
		t.Errorf("access document = %s", got)
	}
}
