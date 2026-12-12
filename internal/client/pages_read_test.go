package client

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// The page read answers the file's bytes with what it is in headers, as the
// platform's GET /api/v1/org/pages/read writes them.
func TestReadPagesPageAnswersTheBytesAndTheirHeaders(t *testing.T) {
	var askedFor string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != pagesReadPath || request.Header.Get("Authorization") != "Bearer member-token" {
			http.NotFound(writer, request)
			return
		}
		askedFor = request.URL.Query().Get("url")
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		writer.Header().Set("X-Ankra-Pages-URL", "https://docs.ankra.page/guide/?part=2")
		writer.Header().Set("X-Ankra-Pages-Site", "docs")
		writer.Header().Set("X-Ankra-Pages-Deployment", "0b8f6c1e-7f43-4c55-9d0d-3c1b2f1e9a10")
		writer.Header().Set("X-Ankra-Pages-File", "guide/index.html")
		writer.Header().Set("X-Ankra-Pages-Status", "200")
		writer.Header().Set("X-Ankra-Pages-Audience", "organisation")
		_, _ = writer.Write([]byte("<h1>Part two</h1>"))
	}))
	defer server.Close()

	page, readError := New("member-token", server.URL).ReadPagesPage(context.Background(),
		"https://docs.ankra.page/guide?part=2&lang=en")
	if readError != nil {
		t.Fatalf("read: %v", readError)
	}
	if askedFor != "https://docs.ankra.page/guide?part=2&lang=en" {
		t.Errorf("asked for %q: the address must reach the platform whole, query and all", askedFor)
	}
	want := PagesPage{URL: "https://docs.ankra.page/guide/?part=2", SiteName: "docs",
		DeploymentID: "0b8f6c1e-7f43-4c55-9d0d-3c1b2f1e9a10", FilePath: "guide/index.html", Status: http.StatusOK,
		ContentType: "text/html; charset=utf-8", Audience: "organisation"}
	got := *page
	got.Content = nil
	if !reflect.DeepEqual(got, want) || string(page.Content) != "<h1>Part two</h1>" {
		t.Errorf("read %#v with %q, want %#v", got, page.Content, want)
	}
}

func TestReadPagesPageAnswersARefusalAsAPagesError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/problem+json")
		writer.WriteHeader(http.StatusForbidden)
		_, _ = writer.Write([]byte(`{"code":"pages_page_access_refused","detail":"pages_page_access_refused",` +
			`"message":"Ankra sign-in would not let you in.","reason":"pages_page_access_refused","status":403}`))
	}))
	defer server.Close()

	_, readError := New("member-token", server.URL).ReadPagesPage(context.Background(), "https://docs.ankra.page/")
	refusal, isPagesRefusal := AsPagesError(readError)
	if !isPagesRefusal || refusal.Code != PagesCodePageAccessRefused || refusal.StatusCode != http.StatusForbidden ||
		refusal.Message != "Ankra sign-in would not let you in." {
		t.Errorf("refusal decoded as %#v (%v)", refusal, readError)
	}
}

// An answer larger than any Pages file is refused, never answered cut short.
func TestReadPagesPageRefusesMoreThanAPagesFileHolds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(bytes.Repeat([]byte("a"), MaxPagesPageBytes+1))
	}))
	defer server.Close()

	_, readError := New("member-token", server.URL).ReadPagesPage(context.Background(), "https://docs.ankra.page/")
	if !errors.Is(readError, ErrPagesPageTooLarge) {
		t.Errorf("an oversize answer read as %v", readError)
	}
}

// A site's password goes over https only: never to a plain http address, and
// never on to one a redirect names.
func TestFetchPagesPageFromEdgeSendsAPasswordOverHTTPSOnly(t *testing.T) {
	var mutex sync.Mutex
	var plainAuthorizations []string
	plain := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mutex.Lock()
		plainAuthorizations = append(plainAuthorizations, request.Header.Get("Authorization"))
		mutex.Unlock()
		_, _ = writer.Write([]byte("plain"))
	}))
	defer plain.Close()
	edge := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if user, password, hasAuth := request.BasicAuth(); !hasAuth || user != "ankra" || password != "open sesame" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		if request.URL.Path == "/moved" {
			http.Redirect(writer, request, plain.URL+"/moved", http.StatusFound)
			return
		}
		_, _ = writer.Write([]byte("launch day"))
	}))
	defer edge.Close()

	page, fetchError := FetchPagesPageFromEdge(context.Background(), edge.Client(), edge.URL+"/", "open sesame")
	if fetchError != nil || string(page.Content) != "launch day" || page.Status != http.StatusOK {
		t.Fatalf("the right password read %#v, %v", page, fetchError)
	}
	if _, fetchError = FetchPagesPageFromEdge(context.Background(), edge.Client(), edge.URL+"/", "wrong"); !errors.Is(
		fetchError, ErrPagesEdgeRefused) {
		t.Errorf("a wrong password answered %v", fetchError)
	}
	if _, fetchError = FetchPagesPageFromEdge(context.Background(), nil, plain.URL+"/", "open sesame"); !errors.Is(
		fetchError, ErrPagesPasswordNeedsHTTPS) {
		t.Errorf("a password for a plain http address answered %v", fetchError)
	}
	if _, fetchError = FetchPagesPageFromEdge(context.Background(), edge.Client(), edge.URL+"/moved",
		"open sesame"); !errors.Is(fetchError, ErrPagesPasswordNeedsHTTPS) {
		t.Errorf("a redirect to plain http with a password answered %v", fetchError)
	}
	mutex.Lock()
	if len(plainAuthorizations) > 0 {
		t.Errorf("the plain http address was sent %q", plainAuthorizations)
	}
	mutex.Unlock()

	page, fetchError = FetchPagesPageFromEdge(context.Background(), nil, plain.URL+"/news", "")
	if fetchError != nil || string(page.Content) != "plain" || !strings.HasSuffix(page.URL, "/news") {
		t.Errorf("an anonymous read answered %#v, %v", page, fetchError)
	}
}
