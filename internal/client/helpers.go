package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const maxResponseBodySize = 10 * 1024 * 1024

type Pagination struct {
	TotalCount int `json:"total_count"`
	TotalPages int `json:"total_pages"`
	Page       int `json:"page"`
	PageSize   int `json:"page_size"`
}

func readResponseBody(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBodySize))
}

// truncateForError truncates a body string for inclusion in an error
// message. Use redactedBodyForError for any caller that may render the
// response into stdout/stderr or onwards to logs.
func truncateForError(body []byte, maxLen int) string {
	s := string(body)
	if len(s) > maxLen {
		return s[:maxLen] + "... (truncated)"
	}
	return s
}

// redactedBodyForError redacts likely secret material in a JSON response
// body and returns a truncated string suitable for inclusion in an error
// message. The redaction is a best-effort defensive measure: API responses
// should not echo secrets back, but the CLI surfaces these strings to
// terminals, CI logs, and bug reports, so the small overhead is justified.
func redactedBodyForError(body []byte, maxLen int) string {
	redacted := redactSensitiveJSON(body)
	return truncateForError(redacted, maxLen)
}

func closeBody(resp *http.Response) {
	if closeErr := resp.Body.Close(); closeErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to close response body: %v\n", closeErr)
	}
}

func (c *Client) getJSON(url string, target interface{}) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer closeBody(resp)
	if resp.StatusCode != http.StatusOK {
		body, _ := readResponseBody(resp)
		return readErrorFromResponse(resp.StatusCode, resp.Status, body)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodySize)).Decode(target)
}

// readErrorFromResponse is the error a read (getJSON and the reads built
// like it) answers for any status but 200: ErrUnauthorized for a 401, the
// RBAC and billing refusals, then the platform's own reason, so the user
// reads why the read failed and not only that it did. The reason is the
// body's `detail` sentence, else its problem+json `title` when that says
// more than the status line, else the redacted, truncated body. Only an
// empty body leaves the bare "unexpected status: <status>". The status
// code rides on the *UnexpectedResponseError either way, so the exit code
// a script sees does not change.
//
// getJSON answered the bare status line for every refusal from the first
// release on, so `ankra cluster proxmox hosts` printed "unexpected status:
// 400 Bad Request" where the platform had said the Proxmox VE API refused
// the connection (ankra-ujbj6s.1; ankra-fx388 was closed against a platform
// pull request that never changed the CLI).
func readErrorFromResponse(statusCode int, status string, body []byte) error {
	if statusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if denied := PermissionDeniedFromResponse(statusCode, body); denied != nil {
		return denied
	}
	if restricted := BillingRestrictedFromResponse(body); restricted != nil {
		return restricted
	}
	if strings.TrimSpace(status) == "" {
		status = strings.TrimSpace(fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)))
	}
	unexpected := "unexpected status: " + status
	if detail := strings.TrimSpace(detailFromBody(body)); detail != "" {
		if statusCode == http.StatusNotFound && detail == RouterNotFoundDetail {
			// The router's answer for a path it does not serve says
			// nothing on its own, so the message keeps the status line;
			// Detail still records it for the callers that tell a
			// route the platform does not serve from a handler's 404.
			return &UnexpectedResponseError{StatusCode: statusCode, message: unexpected, Detail: detail}
		}
		return newBackendRefusalError(statusCode, detail, body)
	}
	if title := titleFromBody(body); title != "" && !strings.EqualFold(title, http.StatusText(statusCode)) {
		return newUnexpectedResponseErrorWithMessage(statusCode, unexpected+": "+title)
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed != "" {
		return newUnexpectedResponseErrorWithMessage(statusCode,
			unexpected+": "+redactedBodyForError([]byte(trimmed), readErrorBodyLimit))
	}
	return newUnexpectedResponseErrorWithMessage(statusCode, unexpected)
}

// readErrorBodyLimit caps the body a read's error quotes when the body
// carries no detail or title: enough for a proxy's one-line answer, short
// enough that an HTML error page does not bury the status line.
const readErrorBodyLimit = 300

// titleFromBody extracts the problem+json (RFC 9457) `title` string from an
// error body, "" when the body is not JSON or has no string title.
func titleFromBody(body []byte) string {
	var parsed struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Title)
}

func parseJSON(data []byte, target interface{}) error {
	return json.Unmarshal(data, target)
}

// sendJSON issues an authenticated JSON request and decodes the response
// into target (nil target discards the body). Non-2xx responses surface the
// backend's detail string, and RBAC 403s map to PermissionDeniedError.
func (c *Client) sendJSON(method string, url string, payload any, target any) error {
	return c.sendJSONContext(context.Background(), method, url, payload, target)
}

// sendJSONContext is sendJSON bound to a caller's context, so a command that
// owns a deadline or a cancellable context can stop the request instead of
// waiting out the shared client's timeout.
func (c *Client) sendJSONContext(ctx context.Context, method string, url string, payload any, target any) error {
	return c.sendJSONThrough(ctx, c.HTTP, method, url, payload, target)
}

// sendJSONSlow is sendJSONContext for a call the platform answers only once
// a job it dispatched reports or its wait budget runs out, which can be past
// the shared client's 30s response-header timeout: it rides
// httpClientForSlowWrite and is bounded by ctx instead.
func (c *Client) sendJSONSlow(ctx context.Context, method string, url string, payload any, target any) error {
	return c.sendJSONThrough(ctx, c.httpClientForSlowWrite(), method, url, payload, target)
}

// sendJSONThrough is the shared body of sendJSONContext and sendJSONSlow.
func (c *Client) sendJSONThrough(ctx context.Context, httpClient *http.Client, method string, url string, payload any, target any) error {
	var bodyReader *bytes.Reader
	if payload != nil {
		encoded, marshalError := json.Marshal(payload)
		if marshalError != nil {
			return fmt.Errorf("marshal request: %w", marshalError)
		}
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	request, requestError := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if requestError != nil {
		return fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Content-Type", "application/json")

	body, sendError := c.sendAuthenticated(httpClient, request)
	if sendError != nil {
		return sendError
	}
	if target == nil {
		return nil
	}
	if unmarshalError := decodeKeepingRawDocument(body, target); unmarshalError != nil {
		return fmt.Errorf("parse response: %w", unmarshalError)
	}
	return nil
}

// getAccepting reads url with a GET bound to ctx, asking for the media type
// accept names, and answers the body of a 2xx. It is for a route that can
// answer something other than JSON, such as a report rendered as markdown;
// it goes the way every JSON call goes (sendAuthenticated), so a refusal
// reads as it does there.
func (c *Client) getAccepting(ctx context.Context, url string, accept string) ([]byte, error) {
	request, requestError := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	request.Header.Set("Accept", accept)
	return c.sendAuthenticated(c.HTTP, request)
}

// sendAuthenticated sends request with the client's bearer token through
// httpClient and answers the body of a 2xx, or the error errorFromResponse
// answers for any other status. JSON calls (sendJSONThrough) and others
// (getAccepting) alike go through it.
func (c *Client) sendAuthenticated(httpClient *http.Client, request *http.Request) ([]byte, error) {
	statusCode, body, exchangeError := c.exchangeAuthenticated(httpClient, request)
	if exchangeError != nil {
		return nil, exchangeError
	}
	if responseError := errorFromResponse(statusCode, body); responseError != nil {
		return nil, responseError
	}
	return body, nil
}

// exchangeAuthenticated sends request with the client's bearer token through
// httpClient and answers the status and the whole body, whatever the status.
// It is the one place such a request is sent and its answer read: a caller
// whose refusal is a document of its own reads that document first, and
// hands every other answer to errorFromResponse.
func (c *Client) exchangeAuthenticated(httpClient *http.Client, request *http.Request) (int, []byte, error) {
	request.Header.Set("Authorization", "Bearer "+c.Token)
	response, doError := httpClient.Do(request)
	if doError != nil {
		return 0, nil, fmt.Errorf("request failed: %w", doError)
	}
	defer closeBody(response)

	body, readError := readResponseBody(response)
	if readError != nil {
		return 0, nil, fmt.Errorf("read response: %w", readError)
	}
	return response.StatusCode, body, nil
}

// errorFromResponse is the error sendJSON answers for a status that is not
// 2xx, nil for a 2xx: ErrUnauthorized for a 401, the RBAC and billing
// refusals, the backend's detail sentence, else the redacted body, each of the
// last two with the body's error_code when it named one. A caller
// that reads one refusal's body as a document of its own (the Overview
// layout's 409) answers that one first and hands every other status here.
func errorFromResponse(statusCode int, body []byte) error {
	if statusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if statusCode >= 200 && statusCode < 300 {
		return nil
	}
	if denied := PermissionDeniedFromResponse(statusCode, body); denied != nil {
		return denied
	}
	if restricted := BillingRestrictedFromResponse(body); restricted != nil {
		return restricted
	}
	errorCode := ""
	if decoded, isAPIError := DecodeAPIErrorBody(body); isAPIError {
		errorCode = decoded.ErrorCode
	}
	if detail := detailFromBody(body); detail != "" {
		// Carries the body's error_code (and its refusal) itself.
		return newBackendRefusalError(statusCode, detail, body)
	}
	unexpected := newUnexpectedResponseError("request failed", statusCode, redactedBodyForError(body, 500))
	unexpected.ErrorCode = errorCode
	if statusCode == http.StatusConflict {
		// Kept only for a 409, the one answer a caller reads as a
		// document (ResolveCloudWasteBatch); every other body is
		// dropped with the request.
		unexpected.body = body
	}
	return unexpected
}

// detailFromBody extracts the FastAPI `detail` string from a JSON error
// body, returning "" when the body is not JSON or carries no string detail.
// FastAPI's HTTPException serialises its message as {"detail": "..."}, so
// surfacing it gives the user the backend's human-readable reason (for
// example "A sync is already in progress for this registry.").
func detailFromBody(body []byte) string {
	var parsed struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	return parsed.Detail
}

// PermissionDeniedFromResponse parses the platform RBAC 403 body
// ({"detail": "permission_denied", "permission": ...}) into a
// *PermissionDeniedError; nil for any other body, so legacy 403s keep
// their existing handling.
func PermissionDeniedFromResponse(statusCode int, body []byte) *PermissionDeniedError {
	if statusCode != http.StatusForbidden {
		return nil
	}
	var parsed struct {
		Detail     string `json:"detail"`
		Permission string `json:"permission"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Detail != "permission_denied" {
		return nil
	}
	return &PermissionDeniedError{Permission: parsed.Permission}
}

// sensitiveKeyFragments lists case-insensitive substrings that mark a JSON
// field as carrying credential material. A match triggers redaction of the
// associated value before the body is included in any error message.
var sensitiveKeyFragments = []string{
	"token",
	"secret",
	"password",
	"passwd",
	"authorization",
	"private_key",
	"privatekey",
	"api_key",
	"apikey",
	"access_key",
	"accesskey",
	"client_secret",
	"clientsecret",
	"consumer_key",
	"consumerkey",
	"refresh_token",
	"refreshtoken",
	"id_token",
	"idtoken",
	"session",
	"cookie",
	"credential",
}

// redactSensitiveJSON walks a JSON document (if the body parses as JSON)
// and replaces values whose key contains any sensitive-key fragment with
// "<redacted>". If the body is not valid JSON or the walk fails, the
// original body is returned unchanged.
func redactSensitiveJSON(body []byte) []byte {
	trimmed := []byte(strings.TrimSpace(string(body)))
	if len(trimmed) == 0 {
		return body
	}
	switch trimmed[0] {
	case '{', '[':
	default:
		return body
	}

	var decoded interface{}
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return body
	}
	redacted := redactJSONValue(decoded, false)

	var buf strings.Builder
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(redacted); err != nil {
		return body
	}
	out := strings.TrimRight(buf.String(), "\n")
	return []byte(out)
}

func redactJSONValue(value interface{}, parentSensitive bool) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(typed))
		for key, child := range typed {
			childSensitive := parentSensitive || keyLooksSensitive(key)
			out[key] = redactJSONValue(child, childSensitive)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(typed))
		for index, child := range typed {
			out[index] = redactJSONValue(child, parentSensitive)
		}
		return out
	default:
		if parentSensitive && value != nil {
			return "<redacted>"
		}
		return value
	}
}

func keyLooksSensitive(key string) bool {
	lower := strings.ToLower(key)
	for _, fragment := range sensitiveKeyFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}
