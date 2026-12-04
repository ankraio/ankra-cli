package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// transIPRedacted is what every rendering of a TransIP private key shows.
const transIPRedacted = "[redacted]"

// TransIPPrivateKey holds the private key (PEM) of a TransIP API key pair on
// its way to the platform. It is not a storage type: every fmt verb, slog and
// encoding/json see "[redacted]", and only PEM hands the key out: to the one
// request body that sends it, and inside this package to IsEmpty and to the
// comparison that keeps the key out of an answer. A request that carries one
// can therefore be printed or logged through fmt, slog or encoding/json, a
// test failure included, without the key in it; a dumper that follows
// pointers past those methods would reach it, and none is a dependency.
type TransIPPrivateKey struct {
	// pem sits behind a pointer for the one path that skips Format: %p on a
	// value is a bad verb, and fmt then prints the value's fields without
	// calling any method. A pointer field prints as an address there.
	pem *string
}

// NewTransIPPrivateKey wraps a PEM private key.
func NewTransIPPrivateKey(pem string) TransIPPrivateKey {
	return TransIPPrivateKey{pem: &pem}
}

// PEM returns the key itself. Call it only to send the key.
func (key TransIPPrivateKey) PEM() string {
	if key.pem == nil {
		return ""
	}
	return *key.pem
}

// IsEmpty reports whether no key is held.
func (key TransIPPrivateKey) IsEmpty() bool {
	return strings.TrimSpace(key.PEM()) == ""
}

// String is the redacted form: it says whether a key is held, never what it is.
func (key TransIPPrivateKey) String() string {
	if key.IsEmpty() {
		return "[none]"
	}
	return transIPRedacted
}

// GoString keeps %#v redacted.
func (key TransIPPrivateKey) GoString() string {
	return key.String()
}

// Format writes the redacted form for every verb. A value receiver covers
// the value, a pointer and a struct that nests either.
func (key TransIPPrivateKey) Format(state fmt.State, _ rune) {
	_, _ = io.WriteString(state, key.String())
}

// LogValue keeps slog redacted.
func (key TransIPPrivateKey) LogValue() slog.Value {
	return slog.StringValue(key.String())
}

// MarshalJSON keeps encoding/json redacted. The request body is built by
// hand in CreateTransIPCredential, not from this.
func (key TransIPPrivateKey) MarshalJSON() ([]byte, error) {
	return json.Marshal(key.String())
}

// CreateTransIPCredentialRequest is what `ankra credentials transip create`
// sends to POST /api/v1/credentials/transip: the control panel login of the
// TransIP account (not secret) and the private key of an API key pair. The
// key is write-only on the platform: no read, listing or log carries it.
type CreateTransIPCredentialRequest struct {
	Name       string            `json:"name"`
	Login      string            `json:"login"`
	PrivateKey TransIPPrivateKey `json:"-"`
}

// transIPCredentialCreateBody is the wire body of the create, the one place
// the key leaves its redacting type. It is never printed or logged.
type transIPCredentialCreateBody struct {
	Name       string `json:"name"`
	Login      string `json:"login"`
	PrivateKey string `json:"private_key"`
}

// CreateTransIPCredentialResponse is the platform's CredentialCreateResult.
type CreateTransIPCredentialResponse struct {
	Success bool            `json:"success"`
	ID      string          `json:"id,omitempty"`
	Name    string          `json:"name,omitempty"`
	Errors  []ResourceError `json:"errors,omitempty"`
}

// ListTransIPCredentials reads GET /api/v1/credentials/transip: metadata
// only, neither the login nor the key. It answers 404 while the
// organisation's transip_provider flag is off.
func (c *Client) ListTransIPCredentials() ([]Credential, error) {
	endpoint := c.BaseURL + "/api/v1/credentials/transip"
	var credentials []Credential
	if listError := c.getJSON(endpoint, &credentials); listError != nil {
		return nil, listError
	}
	return credentials, nil
}

// CreateTransIPCredential stores a TransIP key pair. The platform signs in to
// TransIP with it before anything is stored and answers 400 with the reason
// when it cannot (a key that is not PEM, a login or key pair TransIP refuses,
// an allowlist without Ankra's address, the API switched off). It answers 404
// while the organisation's transip_provider flag is off.
func (c *Client) CreateTransIPCredential(createRequest CreateTransIPCredentialRequest) (*CreateTransIPCredentialResponse, error) {
	endpoint := c.BaseURL + "/api/v1/credentials/transip"
	payload, marshalError := json.Marshal(transIPCredentialCreateBody{
		Name:       createRequest.Name,
		Login:      createRequest.Login,
		PrivateKey: createRequest.PrivateKey.PEM(),
	})
	if marshalError != nil {
		return nil, fmt.Errorf("marshal request: %w", marshalError)
	}

	httpRequest, requestError := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if requestError != nil {
		return nil, fmt.Errorf("create request: %w", requestError)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Authorization", "Bearer "+c.Token)

	httpResponse, sendError := c.HTTP.Do(httpRequest)
	if sendError != nil {
		return nil, fmt.Errorf("request failed: %w", sendError)
	}
	defer closeBody(httpResponse)

	body, readError := readResponseBody(httpResponse)
	if readError != nil {
		return nil, fmt.Errorf("read response: %w", readError)
	}
	if httpResponse.StatusCode != http.StatusOK && httpResponse.StatusCode != http.StatusCreated {
		return nil, errorFromResponse(httpResponse.StatusCode, withoutTransIPPrivateKey(body, createRequest.PrivateKey))
	}

	var result CreateTransIPCredentialResponse
	if decodeError := json.Unmarshal(body, &result); decodeError != nil {
		return nil, fmt.Errorf("parse response: %w", decodeError)
	}
	if !result.Success && transIPAnswerQuotesKey(body, createRequest.PrivateKey) {
		result.Errors = []ResourceError{{Key: "private_key", Message: transIPKeyQuotedMessage}}
	}
	return &result, nil
}

// transIPKeyQuotedMessage replaces an answer that quotes the key.
const transIPKeyQuotedMessage = "The platform's answer quoted the private key, so it is not shown."

// transIPKeyQuotedDetail is transIPKeyQuotedMessage as an error body.
const transIPKeyQuotedDetail = `{"detail":"` + transIPKeyQuotedMessage + `"}`

// withoutTransIPPrivateKey is an error body that cannot carry the key: an
// answer that quotes it is replaced as a whole.
func withoutTransIPPrivateKey(body []byte, key TransIPPrivateKey) []byte {
	if transIPAnswerQuotesKey(body, key) {
		return []byte(transIPKeyQuotedDetail)
	}
	return body
}

// transIPAnswerQuotesKey reports whether an answer to the create carries the
// key: the PEM marker, or any line of the key of 16 characters or more, raw
// or with JSON's escaped slash. A validation answer can echo the request it
// refused, in an error status or in a 2xx with success false, and the JSON
// redaction on the way to a message only catches the key under a key name
// it knows, so the whole answer is what is compared.
func transIPAnswerQuotesKey(body []byte, key TransIPPrivateKey) bool {
	text := string(body)
	if strings.Contains(text, "PRIVATE KEY") {
		return true
	}
	for _, line := range strings.Split(key.PEM(), "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 16 || strings.HasPrefix(line, "-----") {
			continue
		}
		if strings.Contains(text, line) || strings.Contains(text, strings.ReplaceAll(line, "/", `\/`)) {
			return true
		}
	}
	return false
}
