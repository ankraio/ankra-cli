package client

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// transIPTestPrivateKey is a well-formed PEM block that is not a key: the
// client only carries it, and generating it keeps a key-shaped literal out
// of the repository.
func transIPTestPrivateKey(t *testing.T) string {
	t.Helper()
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: bytes.Repeat([]byte("ankra-cli test material, not a TransIP key. "), 12),
	}))
}

// transIPKeyBodyLines are the base64 lines of a PEM key: what must never
// appear in anything the CLI prints.
func transIPKeyBodyLines(pemText string) []string {
	var lines []string
	for _, line := range strings.Split(pemText, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "-----") {
			lines = append(lines, line)
		}
	}
	return lines
}

func requireNoTransIPKeyMaterial(t *testing.T, where, text, pemText string) {
	t.Helper()
	if strings.Contains(text, "PRIVATE KEY") {
		t.Errorf("%s carries the PEM marker: %q", where, text)
	}
	for _, line := range transIPKeyBodyLines(pemText) {
		if len(line) >= 16 && strings.Contains(text, line) {
			t.Errorf("%s carries a line of the private key: %q", where, text)
			return
		}
	}
}

func TestCreateTransIPCredentialSendsLoginAndPrivateKey(t *testing.T) {
	privateKey := transIPTestPrivateKey(t)
	var receivedBody map[string]any
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/v1/credentials/transip" {
			t.Errorf("request = %s %s, want POST /api/v1/credentials/transip", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("Authorization = %q, want the bearer token", request.Header.Get("Authorization"))
		}
		receivedBody = decodeAnkraCloudBody(t, request)
		jsonResponse(t, responseWriter, http.StatusCreated, map[string]any{
			"success": true, "id": "6f1c2a43-3f3e-4c1e-9a55-0f4d1e2b7c10", "name": "transip-prod", "errors": []any{},
		})
	})

	result, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
		Name:       "transip-prod",
		Login:      "example-login",
		PrivateKey: NewTransIPPrivateKey(privateKey),
	})
	if createError != nil {
		t.Fatalf("CreateTransIPCredential: %v", createError)
	}
	if !result.Success || result.ID != "6f1c2a43-3f3e-4c1e-9a55-0f4d1e2b7c10" || result.Name != "transip-prod" {
		t.Errorf("result = %+v, want success with the id and name", result)
	}
	if len(receivedBody) != 3 {
		t.Errorf("body has %d members, want exactly name, login and private_key", len(receivedBody))
	}
	if receivedBody["name"] != "transip-prod" || receivedBody["login"] != "example-login" {
		t.Errorf("name/login = %v/%v, want transip-prod/example-login", receivedBody["name"], receivedBody["login"])
	}
	if receivedBody["private_key"] != privateKey {
		t.Error("private_key is not the PEM that was given")
	}
}

func TestTransIPPrivateKeyNeverPrintsLogsOrEncodes(t *testing.T) {
	privateKey := transIPTestPrivateKey(t)
	request := CreateTransIPCredentialRequest{Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(privateKey)}
	type holder struct {
		Request CreateTransIPCredentialRequest
		Pointer *CreateTransIPCredentialRequest
		Key     TransIPPrivateKey
	}
	nested := holder{Request: request, Pointer: &request, Key: request.PrivateKey}

	subjects := map[string]any{
		"key": request.PrivateKey, "key pointer": &request.PrivateKey,
		"request": request, "request pointer": &request, "nested": nested,
	}
	for subjectName, subject := range subjects {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%d", "%x", "%q", "%p", "%T"} {
			requireNoTransIPKeyMaterial(t, subjectName+" "+verb, fmt.Sprintf(verb, subject), privateKey)
		}
		encoded, marshalError := json.Marshal(subject)
		if marshalError != nil {
			t.Fatalf("json.Marshal(%s): %v", subjectName, marshalError)
		}
		requireNoTransIPKeyMaterial(t, subjectName+" json", string(encoded), privateKey)
	}

	for _, handlerName := range []string{"text", "json"} {
		var output bytes.Buffer
		var handler slog.Handler = slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})
		if handlerName == "json" {
			handler = slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})
		}
		logger := slog.New(handler)
		logger.Debug("create", "request", request, "key", request.PrivateKey, "nested", nested)
		logger.Debug("create", slog.Any("request", &request))
		requireNoTransIPKeyMaterial(t, "slog "+handlerName, output.String(), privateKey)
	}

	// Not vacuous: the redacted forms still say what they hold.
	if printed := fmt.Sprintf("%+v", request); !strings.Contains(printed, "example-login") || !strings.Contains(printed, "[redacted]") {
		t.Errorf("%%+v = %q, want the login and [redacted]", printed)
	}
	if NewTransIPPrivateKey("").String() != "[none]" {
		t.Errorf("an empty key prints %q, want [none]", NewTransIPPrivateKey("").String())
	}
	if request.PrivateKey.PEM() != privateKey {
		t.Error("PEM() does not hand the key back")
	}
}

func TestCreateTransIPCredentialRefusalCarriesTheSentence(t *testing.T) {
	sentence := "TransIP refused the request: this key pair only accepts whitelisted IP addresses, and Ankra called from 203.0.113.7. " +
		"Add 203.0.113.7 to the IP whitelist of the account's API settings in the TransIP control panel."
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusBadRequest, map[string]string{"detail": sentence})
	})

	_, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
		Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(transIPTestPrivateKey(t)),
	})
	var unexpected *UnexpectedResponseError
	if !errors.As(createError, &unexpected) || unexpected.StatusCode != http.StatusBadRequest {
		t.Fatalf("error = %v, want a 400", createError)
	}
	if createError.Error() != sentence {
		t.Errorf("error = %q, want the platform's sentence", createError.Error())
	}
}

func TestCreateTransIPCredentialNeverEchoesTheKey(t *testing.T) {
	privateKey := transIPTestPrivateKey(t)
	echoes := map[string]func(http.ResponseWriter){
		"validation echo under private_key": func(writer http.ResponseWriter) {
			jsonResponse(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": []any{map[string]any{
				"type": "missing", "loc": []string{"body", "name"}, "msg": "Field required",
				"input": map[string]string{"login": "example-login", "private_key": privateKey},
			}}})
		},
		"echo under another name": func(writer http.ResponseWriter) {
			jsonResponse(t, writer, http.StatusBadRequest, map[string]any{"detail": map[string]any{"errors": []any{
				map[string]string{"key": "body", "message": "could not read " + privateKey},
			}}})
		},
		"detail sentence quoting one line": func(writer http.ResponseWriter) {
			jsonResponse(t, writer, http.StatusBadRequest, map[string]string{
				"detail": "unexpected text " + transIPKeyBodyLines(privateKey)[1] + " in the key",
			})
		},
		"plain text": func(writer http.ResponseWriter) {
			writer.WriteHeader(http.StatusBadGateway)
			_, _ = writer.Write([]byte(privateKey))
		},
	}
	for echoName, answer := range echoes {
		t.Run(echoName, func(t *testing.T) {
			testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
				answer(responseWriter)
			})
			_, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
				Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(privateKey),
			})
			if createError == nil {
				t.Fatal("an error answer was taken as a create")
			}
			requireNoTransIPKeyMaterial(t, "error", createError.Error(), privateKey)
			requireNoTransIPKeyMaterial(t, "error %+v", fmt.Sprintf("%+v", createError), privateKey)
		})
	}
}

// A create the platform refuses can also answer 2xx with success false and
// the reasons in errors[]; the command prints each message, so an answer of
// that shape that quotes the key is replaced like an error answer, and one
// that does not keeps its own reasons.
func TestCreateTransIPCredentialRefusedIn2xxNeverEchoesTheKey(t *testing.T) {
	privateKey := transIPTestPrivateKey(t)
	echoes := map[string]string{
		"a key line in a message": "could not read " + transIPKeyBodyLines(privateKey)[1],
		"the marker in a message": "unexpected -----BEGIN PRIVATE KEY----- block",
	}
	for echoName, message := range echoes {
		t.Run(echoName, func(t *testing.T) {
			testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
				jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
					"success": false, "errors": []any{map[string]string{"key": "private_key", "message": message}},
				})
			})
			result, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
				Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(privateKey),
			})
			if createError != nil || result.Success {
				t.Fatalf("create = %+v, %v, want the refusal as a result", result, createError)
			}
			if len(result.Errors) != 1 || result.Errors[0].Message != transIPKeyQuotedMessage {
				t.Fatalf("errors = %+v, want the one replacement message", result.Errors)
			}
			requireNoTransIPKeyMaterial(t, "errors", fmt.Sprintf("%+v", result.Errors), privateKey)
		})
	}

	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusOK, map[string]any{
			"success": false, "errors": []any{map[string]string{"key": "name", "message": "A credential named transip-prod already exists"}},
		})
	})
	result, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
		Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(privateKey),
	})
	if createError != nil || len(result.Errors) != 1 || result.Errors[0].Message != "A credential named transip-prod already exists" {
		t.Fatalf("a refusal that does not quote the key = %+v, %v, want its own reason", result, createError)
	}
}

func TestCreateTransIPCredentialFlagOffIsNotFound(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusNotFound, map[string]string{"detail": "Not Found"})
	})
	_, createError := testClient.CreateTransIPCredential(CreateTransIPCredentialRequest{
		Name: "transip-prod", Login: "example-login", PrivateKey: NewTransIPPrivateKey(transIPTestPrivateKey(t)),
	})
	var unexpected *UnexpectedResponseError
	if !errors.As(createError, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v, want a 404", createError)
	}
}

func TestListTransIPCredentials(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/credentials/transip" {
			t.Errorf("request = %s %s, want GET /api/v1/credentials/transip", request.Method, request.URL.Path)
		}
		jsonResponse(t, responseWriter, http.StatusOK, []Credential{{ID: "credential-1", Name: "transip-prod", Provider: "transip", Available: true}})
	})

	credentials, listError := testClient.ListTransIPCredentials()
	if listError != nil {
		t.Fatalf("ListTransIPCredentials: %v", listError)
	}
	if len(credentials) != 1 || credentials[0].ID != "credential-1" || credentials[0].Provider != "transip" {
		t.Errorf("credentials = %+v, want credential-1", credentials)
	}
}

func TestListTransIPCredentialsFlagOffIsNotFound(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		jsonResponse(t, responseWriter, http.StatusNotFound, map[string]string{"detail": "Not Found"})
	})
	_, listError := testClient.ListTransIPCredentials()
	var unexpected *UnexpectedResponseError
	if !errors.As(listError, &unexpected) || unexpected.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v, want a 404", listError)
	}
}
