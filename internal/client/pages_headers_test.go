package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A platform without the headers route is named as one, on the read and on the
// change: a change it does not know was never made, so it is not answered as one
// whose outcome is unknown.
func TestPagesSiteHeadersNamesAPlatformWithoutThem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte("404 page not found\n"))
	}))
	defer server.Close()
	platform := New("member-token", server.URL)

	if _, readError := platform.GetPagesSiteHeaders(context.Background(), "docs"); !IsPagesError(readError, PagesCodeHeadersNotAvailable) {
		t.Errorf("the read answers %v", readError)
	}
	isFramingAllowed := true
	if _, setError := platform.SetPagesSiteHeaders(context.Background(), "docs",
		PagesSiteHeadersRequest{IsFramingAllowed: &isFramingAllowed}); !IsPagesError(setError, PagesCodeHeadersNotAvailable) {
		t.Errorf("the change answers %v", setError)
	}
}
