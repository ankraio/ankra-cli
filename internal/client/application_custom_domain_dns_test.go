package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestTakeOverApplicationCustomDomainDNSSendsTheConfirmation(t *testing.T) {
	var path string
	var body string
	testClient := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		received, _ := io.ReadAll(request.Body)
		body = string(received)
		path = request.Method + " " + request.URL.Path
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"dns-1","state":"taken_over"}`))
	})

	payload, takeOverError := testClient.TakeOverApplicationCustomDomainDNS(context.Background(), "app-1", "dns-1",
		"replace app.example.com")
	if takeOverError != nil {
		t.Fatalf("take-over error = %v", takeOverError)
	}
	if path != "POST /api/v1/org/applications/app-1/custom-domain-dns/dns-1/take-over" {
		t.Fatalf("path = %q", path)
	}
	if body != `{"confirmation":"replace app.example.com"}` {
		t.Fatalf("body = %q", body)
	}
	if string(payload) != `{"id":"dns-1","state":"taken_over"}` {
		t.Fatalf("payload = %s", payload)
	}
}

func TestTakeOverApplicationCustomDomainDNSKeepsTheRefusalSentenceAndCode(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		code   string
		detail string
	}{
		"mismatch": {http.StatusUnprocessableEntity,
			`{"detail":"The confirmation does not match. Type the exact text shown to take over the existing DNS records.","error_code":"CONFIRMATION_MISMATCH"}`,
			CustomDomainConfirmationMismatchErrorCode,
			"The confirmation does not match. Type the exact text shown to take over the existing DNS records."},
		"foreign owner": {http.StatusConflict,
			`{"detail":"Another owner's ownership record is on this domain, so Ankra will not take it over.","error_code":"FOREIGN_OWNER"}`,
			CustomDomainForeignOwnerErrorCode,
			"Another owner's ownership record is on this domain, so Ankra will not take it over."},
		"unavailable": {http.StatusConflict,
			`{"detail":"Ankra cannot take over this domain's DNS records now; its DNS state says why.","error_code":"TAKE_OVER_UNAVAILABLE"}`,
			CustomDomainTakeOverUnavailableErrorCode,
			"Ankra cannot take over this domain's DNS records now; its DNS state says why."},
		"not found": {http.StatusNotFound, `{"detail":"Custom domain not found"}`, "", "Custom domain not found"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			testClient := newTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				writer.WriteHeader(testCase.status)
				_, _ = writer.Write([]byte(testCase.body))
			})
			_, takeOverError := testClient.TakeOverApplicationCustomDomainDNS(context.Background(), "app-1", "dns-1", "x")
			var unexpected *UnexpectedResponseError
			if !errors.As(takeOverError, &unexpected) {
				t.Fatalf("error = %T %v", takeOverError, takeOverError)
			}
			if unexpected.Error() != testCase.detail || unexpected.ErrorCode != testCase.code ||
				unexpected.StatusCode != testCase.status {
				t.Fatalf("error = %q code %q status %d", unexpected.Error(), unexpected.ErrorCode, unexpected.StatusCode)
			}
		})
	}
}
