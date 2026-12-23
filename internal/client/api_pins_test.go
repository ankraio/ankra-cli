package client

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAPIPinsRequireTrustAndAcceptRotation(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	pin := func(key []byte) string {
		digest := sha256.Sum256(key)
		return "sha256/" + base64.StdEncoding.EncodeToString(digest[:])
	}
	current := pin(server.Certificate().RawSubjectPublicKeyInfo)
	backup := pin([]byte("backup"))
	trusted := server.Client().Transport
	for _, test := range []struct {
		name string
		pins string
		want error
	}{
		{"wrong key", backup, errPinMismatch},
		{"empty", "", errInvalidPins},
		{"malformed backup", current + ",sha256/AA==", errInvalidPins},
		{"rotation", backup + ", " + current, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(apiPinsEnv, test.pins)
			client := &http.Client{Transport: pinAPITransport(trusted)}
			defer client.CloseIdleConnections()
			response, requestError := client.Get(server.URL)
			if response != nil {
				_ = response.Body.Close()
			}
			if !errors.Is(requestError, test.want) {
				t.Fatalf("got %v, want %v", requestError, test.want)
			}
		})
	}
	t.Setenv(apiPinsEnv, current)
	client := &http.Client{Transport: pinAPITransport(&http.Transport{})}
	if response, requestError := client.Get(server.URL); requestError == nil {
		_ = response.Body.Close()
		t.Fatal("pin replaced normal CA verification")
	}
	if hits.Load() != 1 {
		t.Fatalf("server received %d requests, only rotation should reach it", hits.Load())
	}
}

func TestAllAPILanesFailClosedWithPins(t *testing.T) {
	server, hits := newCountingServer(t, nil)
	for _, pins := range []string{"invalid", "sha256/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="} {
		t.Setenv(apiPinsEnv, pins)
		for lane, clients := range apiClientLanes(New("token", server.URL)) {
			for _, client := range clients {
				response, requestError := client.Post(server.URL+"/api/v1/clusters", "application/json", nil)
				if response != nil {
					_ = response.Body.Close()
				}
				if requestError == nil || (pins == "invalid" && !errors.Is(requestError, errInvalidPins)) {
					t.Errorf("%s: expected pin refusal, got %v", lane, requestError)
				}
			}
		}
	}
	if hits.Load() != 0 {
		t.Fatal("plaintext request reached the server")
	}
}
