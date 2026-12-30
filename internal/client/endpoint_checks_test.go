package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func endpointCheckServer(t *testing.T, status int, headers map[string]string, answer string) (*Client, *map[string]any) {
	t.Helper()
	sent := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("Authorization = %q", request.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(request.Body)
		clear(sent)
		if decodeError := json.Unmarshal(body, &sent); decodeError != nil {
			t.Errorf("request body: %v", decodeError)
		}
		sent["path"] = request.Method + " " + request.URL.Path
		for name, value := range headers {
			writer.Header().Set(name, value)
		}
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return New("test-token", server.URL), &sent
}

func TestEndpointChecksSendOnlyTheFieldsThatAreSet(t *testing.T) {
	apiClient, sent := endpointCheckServer(t, http.StatusOK, nil, `{"reachable":true}`)
	for _, testCase := range []struct {
		send func() error
		want map[string]any
	}{
		{func() error {
			_, probeError := apiClient.ProbeEndpoint(context.Background(), EndpointProbeRequest{URL: "https://a.test"})
			return probeError
		}, map[string]any{"path": "POST /api/v1/org/endpoint-probes", "url": "https://a.test"}},
		{func() error {
			_, probeError := apiClient.ProbeEndpoint(context.Background(), EndpointProbeRequest{URL: "https://a.test",
				Method: "HEAD", HostHeader: "b.test", FollowRedirects: true, TimeoutSeconds: 5})
			return probeError
		}, map[string]any{"path": "POST /api/v1/org/endpoint-probes", "url": "https://a.test", "method": "HEAD",
			"host_header": "b.test", "follow_redirects": true, "timeout_seconds": float64(5)}},
		{func() error {
			_, traceError := apiClient.TraceRequestPath(context.Background(), RequestPathTraceRequest{URL: "a.test"})
			return traceError
		}, map[string]any{"path": "POST /api/v1/org/request-path-traces", "url": "a.test"}},
	} {
		if sendError := testCase.send(); sendError != nil {
			t.Fatal(sendError)
		}
		if !reflect.DeepEqual(*sent, testCase.want) {
			t.Errorf("sent %v, want %v", *sent, testCase.want)
		}
	}
}

func TestAnEndpointFailureTextLosesItsURLQueryInTheDocumentToo(t *testing.T) {
	apiClient, _ := endpointCheckServer(t, http.StatusOK, nil,
		`{"url":"https://a.test/x?token=s3cret","reachable":false,"failure_stage":"connect","error":"Get \"https://a.test/x?token=s3cret\u0026b=1\": connection refused","latency_ms":9007199254740993,"new_field":"kept","headers":{"error":"https://a.test/?kept=1"}}`)
	probe, probeError := apiClient.ProbeEndpoint(context.Background(), EndpointProbeRequest{URL: "https://a.test/x?token=s3cret"})
	if probeError != nil {
		t.Fatal(probeError)
	}
	const want = `Get "https://a.test/x": connection refused`
	var document map[string]any
	if decodeError := json.Unmarshal(probe.RawJSON(), &document); decodeError != nil {
		t.Fatal(decodeError)
	}
	if probe.Error != want || document["error"] != want {
		t.Fatalf("error = %q, in the document %q", probe.Error, document["error"])
	}
	for _, kept := range []string{"9007199254740993", `"new_field":"kept"`, "?kept=1"} {
		if !strings.Contains(string(probe.RawJSON()), kept) {
			t.Errorf("the document lost %s: %s", kept, probe.RawJSON())
		}
	}
}

func TestATraceKeepsItsDocumentWhenNoFailureTextNamesAQuery(t *testing.T) {
	const answer = `{"url":"https://a.test/?q=1","hops":[{"hop":"http","summary":"answered 200","evidence":{"location":"https://b.test/?next=1"}}]}`
	apiClient, _ := endpointCheckServer(t, http.StatusOK, nil, answer)
	trace, traceError := apiClient.TraceRequestPath(context.Background(), RequestPathTraceRequest{URL: "https://a.test/?q=1"})
	if traceError != nil {
		t.Fatal(traceError)
	}
	if string(trace.RawJSON()) != answer {
		t.Fatalf("the document changed: %s", trace.RawJSON())
	}
}

func TestEndpointCheckRefusals(t *testing.T) {
	apiClient, _ := endpointCheckServer(t, http.StatusTooManyRequests, map[string]string{"Retry-After": "60"},
		`{"detail":"Rate limit exceeded for this token."}`)
	_, limitError := apiClient.ProbeEndpoint(context.Background(), EndpointProbeRequest{URL: "https://a.test"})
	var limited *RateLimitedError
	if !errors.As(limitError, &limited) || limited.RetryAfterSeconds != 60 ||
		limitError.Error() != "Rate limit exceeded for this token. Try again in 60 seconds." {
		t.Fatalf("a 429 answered %v", limitError)
	}

	apiClient, _ = endpointCheckServer(t, http.StatusBadRequest, nil, `{"detail":"Blocked: https://a.test/x?token=s3cret"}`)
	_, refusal := apiClient.ProbeEndpoint(context.Background(), EndpointProbeRequest{URL: "https://a.test/x?token=s3cret"})
	var unexpected *UnexpectedResponseError
	if !errors.As(refusal, &unexpected) || unexpected.StatusCode != http.StatusBadRequest ||
		strings.Contains(refusal.Error()+unexpected.Detail, "s3cret") || !strings.Contains(refusal.Error(), "https://a.test/x") {
		t.Fatalf("a refused address answered %v", refusal)
	}

	apiClient, _ = endpointCheckServer(t, http.StatusUnauthorized, nil, `{"detail":"no"}`)
	if _, authError := apiClient.TraceRequestPath(context.Background(), RequestPathTraceRequest{URL: "a.test"}); !errors.Is(authError, ErrUnauthorized) {
		t.Fatalf("a 401 answered %v", authError)
	}
}

func TestTheAskedURLLosesItsSecretsWithoutASchemeToo(t *testing.T) {
	const asked = "user:pa55@a.test/x?token=s3cret"
	apiClient, _ := endpointCheckServer(t, http.StatusBadRequest, nil, `{"detail":"'`+asked+`' is not a URL."}`)
	_, refusal := apiClient.TraceRequestPath(context.Background(), RequestPathTraceRequest{URL: asked})
	if refusal == nil || strings.Contains(refusal.Error(), "s3cret") || strings.Contains(refusal.Error(), "pa55") ||
		!strings.Contains(refusal.Error(), "a.test/x") {
		t.Fatalf("a refused URL answered %v", refusal)
	}
}
