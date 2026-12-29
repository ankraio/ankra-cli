package client

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func tunnelTestClient(t *testing.T, answer func(writer http.ResponseWriter, request *http.Request)) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(answer))
	t.Cleanup(server.Close)
	return New("synthetic", server.URL)
}

func TestTunnelRequestsCarryTheChosenOrganisation(t *testing.T) {
	organisation := uuid.NewString()
	api := tunnelTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get(orgOverrideHeader) != organisation || request.Header.Get("Authorization") != "Bearer synthetic" {
			t.Errorf("%s %s lost the organisation or the token", request.Method, request.URL.Path)
		}
		if request.Method == http.MethodDelete {
			writer.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(writer, `{"tunnel":{"id":"one"},"token":"aktn_synthetic"}`)
	})
	api.SetOrganisationOverride(organisation)
	if _, createError := api.CreateTunnel(t.Context(), "production", nil); createError != nil {
		t.Error(createError)
	}
	if _, readError := api.GetTunnel(t.Context(), "one"); readError != nil {
		t.Error(readError)
	}
	if deleteError := api.DeleteTunnel(t.Context(), "one"); deleteError != nil {
		t.Error(deleteError)
	}
}

func TestTunnelListRefusesAnIncompleteAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"repeated page": `{"items":[],"next_cursor":"again"}`,
		"no items":      `{"next_cursor":null}`,
		"not JSON":      `<html>`,
	} {
		t.Run(name, func(t *testing.T) {
			api := tunnelTestClient(t, func(writer http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(writer, body) })
			list, listError := api.ListTunnels(t.Context())
			var unexpected *UnexpectedResponseError
			if list != nil || !errors.As(listError, &unexpected) {
				t.Fatalf("answered %v, %v", list, listError)
			}
		})
	}
}

func TestTunnelAnswersWithoutTheirDocumentAreErrors(t *testing.T) {
	api := tunnelTestClient(t, func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, `{"token":"aktn_synthetic"}`)
	})
	if _, readError := api.GetTunnel(t.Context(), "one"); readError == nil {
		t.Error("a read without a tunnel is no error")
	}
	if _, rotateError := api.RotateTunnelToken(t.Context(), "one"); rotateError == nil || strings.Contains(rotateError.Error(), "aktn_") {
		t.Errorf("a rotation without a tunnel answers %v", rotateError)
	}
}
