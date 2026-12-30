package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

type applicationRepositoryMock struct {
	payload json.RawMessage
	err     error

	calls         int
	applicationID string
	request       client.MoveApplicationRepositoryRequest
}

func (mock *applicationRepositoryMock) MoveApplicationRepository(_ context.Context, applicationID string, moveRequest client.MoveApplicationRepositoryRequest) (json.RawMessage, error) {
	mock.calls++
	mock.applicationID = applicationID
	mock.request = moveRequest
	return mock.payload, mock.err
}

const movedApplicationPayload = `{"application_id":"` + testApplicationID + `","already_moved":false,` +
	`"previous_repository":"acme/shop","repository":"acme/webshop","pipeline_repository_moved":true,` +
	`"image_base":"shop","applications_at_previous_repository":[{"id":"other-id","name":"shop-admin"}],"added_later":1}`

func TestApplicationRepositoryMoveSendsTheNameAndSaysWhatMoved(t *testing.T) {
	mockClient := &applicationRepositoryMock{payload: json.RawMessage(movedApplicationPayload)}
	output, executeError := runApplicationCommand(t, mockClient, "repository", "move", testApplicationID, " acme/webshop ")
	if executeError != nil {
		t.Fatalf("repository move error = %v", executeError)
	}
	expectedRequest := client.MoveApplicationRepositoryRequest{Owner: "acme", Name: "webshop"}
	if mockClient.calls != 1 || mockClient.applicationID != testApplicationID || mockClient.request != expectedRequest {
		t.Errorf("calls = %d for %q with %+v", mockClient.calls, mockClient.applicationID, mockClient.request)
	}
	expected := "Moved " + testApplicationID + " from acme/shop to acme/webshop.\n" +
		"Its pipeline repository moved with it.\n" +
		"Its images keep their paths, named after shop.\n" +
		"\nStill at acme/shop, each needs its own move:\n" +
		"  ankra application repository move other-id acme/webshop  # shop-admin\n"
	if output != expected {
		t.Errorf("output = %q, want %q", output, expected)
	}
}

func TestApplicationRepositoryMoveSaysNothingChangedWhenAlreadyThere(t *testing.T) {
	mockClient := &applicationRepositoryMock{payload: json.RawMessage(`{"already_moved":true,"previous_repository":"",` +
		`"repository":"acme/webshop","image_base":"shop","applications_at_previous_repository":[]}`)}
	output, executeError := runApplicationCommand(t, mockClient, "repository", "move", testApplicationID, "acme/webshop")
	if executeError != nil {
		t.Fatalf("repository move error = %v", executeError)
	}
	if expected := testApplicationID + " is already at acme/webshop. Nothing was changed.\n"; output != expected {
		t.Errorf("output = %q, want %q", output, expected)
	}
}

func TestApplicationRepositoryMoveStructuredOutputIsTheWholeAnswer(t *testing.T) {
	mockClient := &applicationRepositoryMock{payload: json.RawMessage(movedApplicationPayload)}
	output, executeError := runApplicationCommand(t, mockClient, "repository", "move", testApplicationID, "acme/webshop", "-o", "json")
	if executeError != nil {
		t.Fatalf("repository move error = %v", executeError)
	}
	var answer map[string]any
	if decodeError := json.Unmarshal([]byte(output), &answer); decodeError != nil {
		t.Fatalf("output is not JSON: %v in %q", decodeError, output)
	}
	if answer["added_later"] != float64(1) || answer["repository"] != "acme/webshop" {
		t.Errorf("answer = %v", answer)
	}
}

func TestApplicationRepositoryMoveRefusesWhatIsNotOwnerAndName(t *testing.T) {
	for _, name := range []string{"webshop", "/webshop", "acme/", "acme/web/shop", "https://github.com/acme/webshop",
		"git@github.com:acme/webshop", "acme/web shop", " "} {
		mockClient := &applicationRepositoryMock{}
		_, executeError := runApplicationCommand(t, mockClient, "repository", "move", testApplicationID, name)
		if executeError == nil || exitCodeFor(executeError) != exitUsage {
			t.Errorf("%q: error = %v, want a usage error", name, executeError)
		}
		if mockClient.calls != 0 {
			t.Errorf("%q: the move was sent", name)
		}
	}
}

func TestApplicationRepositoryMoveFailsWithThePlatformsError(t *testing.T) {
	mockClient := &applicationRepositoryMock{err: errors.New("GitHub still has a repository at acme/shop")}
	output, executeError := runApplicationCommand(t, mockClient, "repository", "move", testApplicationID, "acme/webshop")
	if executeError == nil || !strings.Contains(executeError.Error(), "GitHub still has a repository at acme/shop") {
		t.Errorf("error = %v", executeError)
	}
	if strings.Contains(output, "Moved") {
		t.Errorf("a refused move reads as done: %q", output)
	}
}

func TestMoveApplicationRepositoryRequestAndRefusal(t *testing.T) {
	const refusal = "GitHub still has a repository at acme/shop, so nothing was moved."
	var method, path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		method, path = request.Method, request.URL.Path
		_ = json.NewDecoder(request.Body).Decode(&body)
		writer.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(writer).Encode(map[string]string{"detail": refusal})
	}))
	defer server.Close()
	platform := client.New("token", server.URL)
	_, moveError := platform.MoveApplicationRepository(context.Background(), testApplicationID,
		client.MoveApplicationRepositoryRequest{Owner: "acme", Name: "webshop"})
	if method != http.MethodPost || path != "/api/v1/org/applications/"+testApplicationID+"/repository-move" {
		t.Errorf("request = %s %s", method, path)
	}
	if len(body) != 2 || body["owner"] != "acme" || body["name"] != "webshop" {
		t.Errorf("body = %v", body)
	}
	if moveError == nil || !strings.Contains(moveError.Error(), refusal) || exitCodeFor(moveError) != exitError {
		t.Errorf("error = %v (exit %d)", moveError, exitCodeFor(moveError))
	}
}
