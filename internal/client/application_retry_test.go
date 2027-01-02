package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRetryApplicationSendsOnlyWhatIsStated(t *testing.T) {
	const applicationID = "4d5e6f7a-8b9c-4d0e-8f1a-2b3c4d5e6f7a"
	for _, example := range []struct {
		name    string
		request RetryApplicationRequest
		body    string
	}{
		{"nothing stated sends no body", RetryApplicationRequest{}, ""},
		{"a database the owner has", RetryApplicationRequest{DatabasePreference: "own"}, `{"database_preference":"own"}`},
		{"one Ankra creates", RetryApplicationRequest{DatabasePreference: "ankra"}, `{"database_preference":"ankra"}`},
	} {
		t.Run(example.name, func(t *testing.T) {
			var method, path, body string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				sent, readError := io.ReadAll(request.Body)
				if readError != nil {
					t.Errorf("read request body: %v", readError)
				}
				method, path, body = request.Method, request.URL.Path, string(sent)
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(`{"status":"accepted"}`))
			}))
			t.Cleanup(server.Close)
			if _, retryError := New("test-token", server.URL).RetryApplication(context.Background(), applicationID, example.request); retryError != nil {
				t.Fatalf("RetryApplication: %v", retryError)
			}
			if method != http.MethodPost || path != "/api/v1/org/applications/"+applicationID+"/retry" {
				t.Errorf("request = %s %s", method, path)
			}
			if body != example.body {
				t.Errorf("body = %q, want %q", body, example.body)
			}
		})
	}
}
