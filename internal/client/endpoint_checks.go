package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// EndpointProbeRequest asks for one HTTP answer of a public endpoint. A zero
// value is left out, so the platform's default applies.
type EndpointProbeRequest struct {
	URL             string `json:"url"`
	Method          string `json:"method,omitempty"`
	HostHeader      string `json:"host_header,omitempty"`
	FollowRedirects bool   `json:"follow_redirects,omitempty"`
	TimeoutSeconds  int    `json:"timeout_seconds,omitempty"`
}

// EndpointProbe is what the endpoint answered, or where the attempt failed.
// An endpoint that is down is an answer with Reachable false.
type EndpointProbe struct {
	RawDocument `json:"-" yaml:"-"`

	URL               string            `json:"url"`
	Method            string            `json:"method"`
	Reachable         bool              `json:"reachable"`
	FailureStage      string            `json:"failure_stage"`
	Error             string            `json:"error"`
	StatusCode        int               `json:"status_code"`
	StatusText        string            `json:"status_text"`
	LatencyMS         *int64            `json:"latency_ms"`
	ResolvedIP        string            `json:"resolved_ip"`
	Port              int               `json:"port"`
	FinalURL          string            `json:"final_url"`
	RedirectsFollowed int               `json:"redirects_followed"`
	Headers           map[string]string `json:"headers"`
	BodySnippet       string            `json:"body_snippet"`
	BodyTruncated     bool              `json:"body_truncated"`
	TLS               *EndpointProbeTLS `json:"tls"`
}

// EndpointProbeTLS is the certificate an HTTPS endpoint presented, there also
// when it does not verify.
type EndpointProbeTLS struct {
	Version             string   `json:"version"`
	CertificateVerified bool     `json:"certificate_verified"`
	CertificateError    string   `json:"certificate_error"`
	Subject             string   `json:"subject"`
	Issuer              string   `json:"issuer"`
	DNSNames            []string `json:"dns_names"`
	NotAfter            string   `json:"not_after"`
	DaysUntilExpiry     *int     `json:"days_until_expiry"`
}

// RequestPathTraceRequest asks where a URL breaks. Without ClusterID the
// platform works out the cluster from the hostname.
type RequestPathTraceRequest struct {
	URL       string `json:"url"`
	ClusterID string `json:"cluster_id,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

// RequestPathTrace is the hops that were walked and the verdict.
type RequestPathTrace struct {
	RawDocument `json:"-" yaml:"-"`

	URL     string `json:"url"`
	Cluster *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"cluster"`
	ClusterHint string             `json:"cluster_hint"`
	Hops        []RequestPathHop   `json:"hops"`
	Verdict     RequestPathVerdict `json:"verdict"`
	Truncated   bool               `json:"truncated"`
}

// RequestPathHop is one step between the caller and the Pods.
type RequestPathHop struct {
	Hop       string `json:"hop"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	ElapsedMS int64  `json:"elapsed_ms"`
}

// RequestPathVerdict names the first broken hop and why.
type RequestPathVerdict struct {
	Outcome string `json:"outcome"`
	Hop     string `json:"hop"`
	Cause   string `json:"cause"`
	NextHop string `json:"next_hop"`
}

// RateLimitedError is a call refused because the token used up its calls for
// now.
type RateLimitedError struct {
	Detail            string
	RetryAfterSeconds int
}

func (e *RateLimitedError) Error() string {
	detail := e.Detail
	if detail == "" {
		detail = "Too many calls with this token."
	}
	if e.RetryAfterSeconds > 0 {
		return fmt.Sprintf("%s Try again in %d seconds.", detail, e.RetryAfterSeconds)
	}
	return detail
}

// ProbeEndpoint asks a public endpoint for one answer and reports it.
func (c *Client) ProbeEndpoint(ctx context.Context, probe EndpointProbeRequest) (*EndpointProbe, error) {
	var answer EndpointProbe
	if postError := c.postEndpointCheck(ctx, "/api/v1/org/endpoint-probes", probe.URL, probe, &answer); postError != nil {
		return nil, postError
	}
	return &answer, nil
}

// TraceRequestPath walks a URL to the first broken hop.
func (c *Client) TraceRequestPath(ctx context.Context, trace RequestPathTraceRequest) (*RequestPathTrace, error) {
	var answer RequestPathTrace
	if postError := c.postEndpointCheck(ctx, "/api/v1/org/request-path-traces", trace.URL, trace, &answer); postError != nil {
		return nil, postError
	}
	return &answer, nil
}

// postEndpointCheck is sendJSONSlow for the two checks. It also reads the
// Retry-After of a 429, and takes the user information and the query out
// of every URL in a failure text: they often carry a credential.
func (c *Client) postEndpointCheck(ctx context.Context, path string, askedURL string, payload any, target any) error {
	clean := failureTextCleaner(askedURL)
	encoded, marshalError := json.Marshal(payload)
	if marshalError != nil {
		return fmt.Errorf("marshal request: %w", marshalError)
	}
	request, requestError := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(encoded))
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	response, sendError := c.httpClientForSlowWrite().Do(request)
	if sendError != nil {
		return fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(response)
	body, readError := readResponseBody(response)
	if readError != nil {
		return fmt.Errorf("read response: %w", readError)
	}
	if response.StatusCode == http.StatusTooManyRequests {
		seconds, _ := strconv.Atoi(strings.TrimSpace(response.Header.Get("Retry-After")))
		return &RateLimitedError{Detail: clean(detailFromBody(body)), RetryAfterSeconds: seconds}
	}
	if responseError := errorFromResponse(response.StatusCode, body); responseError != nil {
		var unexpected *UnexpectedResponseError
		if errors.As(responseError, &unexpected) {
			unexpected.message = clean(unexpected.message)
			unexpected.Detail = clean(unexpected.Detail)
		}
		return responseError
	}
	if decodeError := decodeKeepingRawDocument(withCleanFailureTexts(body, clean), target); decodeError != nil {
		return fmt.Errorf("parse response: %w", decodeError)
	}
	return nil
}

var urlInText = regexp.MustCompile(`((?i:https?)://)(?:[^\s"'<>?#/@]*@)?([^\s"'<>?#]*)(?:[?#][^\s"'<>]*)?`)

// WithoutURLSecrets is text with the user information, the query and the
// fragment of every URL in it taken out.
func WithoutURLSecrets(text string) string {
	return urlInText.ReplaceAllString(text, "$1$2")
}

// failureTextCleaner is WithoutURLSecrets that also knows the URL the caller
// asked about, which may have been given without a scheme.
func failureTextCleaner(askedURL string) func(string) string {
	secrets := []string{}
	address := askedURL
	if start := strings.IndexAny(address, "?#"); start >= 0 {
		secrets = append(secrets, address[start:])
		address = address[:start]
	}
	if start := strings.Index(address, "://"); start >= 0 {
		address = address[start+len("://"):]
	}
	authority, _, _ := strings.Cut(address, "/")
	if end := strings.LastIndex(authority, "@"); end >= 0 {
		secrets = append(secrets, authority[:end+1])
	}
	return func(text string) string {
		cleaned := WithoutURLSecrets(text)
		for _, secret := range secrets {
			if len(secret) > 1 {
				cleaned = strings.ReplaceAll(cleaned, secret, "")
			}
		}
		return cleaned
	}
}

// failureTextFields are the fields of the two answers that word a failure.
var failureTextFields = map[string]bool{"error": true, "summary": true, "cause": true}

// withCleanFailureTexts is the document with its failure texts cleaned. A
// document that needs no change is answered as it is.
func withCleanFailureTexts(body []byte, clean func(string) string) []byte {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var document any
	if decodeError := decoder.Decode(&document); decodeError != nil {
		return body
	}
	if !cleanFailureTexts(document, clean) {
		return body
	}
	var cleaned bytes.Buffer
	encoder := json.NewEncoder(&cleaned)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(document); encodeError != nil {
		return body
	}
	return cleaned.Bytes()
}

func cleanFailureTexts(node any, clean func(string) string) bool {
	hasChanged := false
	switch typed := node.(type) {
	case []any:
		for _, child := range typed {
			hasChanged = cleanFailureTexts(child, clean) || hasChanged
		}
	case map[string]any:
		for name, child := range typed {
			// The endpoint's own headers are its answer, whatever their names.
			if name == "headers" {
				continue
			}
			if text, isText := child.(string); isText && failureTextFields[name] {
				if cleaned := clean(text); cleaned != text {
					typed[name] = cleaned
					hasChanged = true
				}
				continue
			}
			hasChanged = cleanFailureTexts(child, clean) || hasChanged
		}
	}
	return hasChanged
}
