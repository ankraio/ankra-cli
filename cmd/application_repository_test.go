package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

type applicationRepositoryMock struct {
	payload json.RawMessage

	calls         int
	applicationID string
	request       client.MoveApplicationRepositoryRequest
}

func (mock *applicationRepositoryMock) MoveApplicationRepository(_ context.Context, applicationID string, moveRequest client.MoveApplicationRepositoryRequest) (json.RawMessage, error) {
	mock.calls++
	mock.applicationID = applicationID
	mock.request = moveRequest
	return mock.payload, nil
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
		"  ankra application repository move other-id acme/webshop  # \"shop-admin\"\n"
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

func TestApplicationRepositoryMoveAcceptsTheNamesGitHubAllows(t *testing.T) {
	for argument, expected := range map[string]client.MoveApplicationRepositoryRequest{
		"acme-co/web.shop":  {Owner: "acme-co", Name: "web.shop"},
		"Acme/-web_shop-":   {Owner: "Acme", Name: "-web_shop-"},
		"acme/.github":      {Owner: "acme", Name: ".github"},
		"acme/webshop.v2.0": {Owner: "acme", Name: "webshop.v2.0"},
	} {
		request, nameError := repositoryMoveRequestFromArgument(argument)
		if nameError != nil || request != expected {
			t.Errorf("%q = %+v, %v; want %+v", argument, request, nameError, expected)
		}
	}
}

// applicationRepositoryByNameMock also answers the listing a name is looked up in.
type applicationRepositoryByNameMock struct {
	applicationRepositoryMock
	applicationLookupMock
}

func TestApplicationRepositoryMoveTakesTheApplicationsName(t *testing.T) {
	mockClient := &applicationRepositoryByNameMock{
		applicationRepositoryMock: applicationRepositoryMock{payload: json.RawMessage(`{"already_moved":false,` +
			`"previous_repository":"acme/shop","repository":"acme/webshop","pipeline_repository_moved":false,` +
			`"image_base":"shop","applications_at_previous_repository":[]}`)},
		applicationLookupMock: applicationLookupMock{listPayload: applicationListingPayload(
			[2]string{testApplicationID, "shop"}, [2]string{"3cd57498-062c-4dd8-878a-cd0372e5fcf6", "shop-admin"})},
	}
	output, executeError := runApplicationCommand(t, mockClient, "repository", "move", "shop", "acme/webshop")
	if executeError != nil {
		t.Fatalf("repository move error = %v", executeError)
	}
	if mockClient.applicationID != testApplicationID {
		t.Errorf("moved %q, want the application named shop", mockClient.applicationID)
	}
	expected := "Moved shop from acme/shop to acme/webshop.\nIts images keep their paths, named after shop.\n"
	if output != expected {
		t.Errorf("output = %q, want %q", output, expected)
	}
}

// The platform's answers, through the real client: the message once and as
// the platform wrote it, and an exit code a script can act on.
func TestApplicationRepositoryMoveFailures(t *testing.T) {
	for _, testCase := range []struct {
		status   int
		detail   string
		exitCode int
	}{
		{http.StatusBadRequest, "Give the repository's new owner and name as GitHub shows them.", exitUsage},
		{http.StatusNotFound, "Application not found", exitNotFound},
		{http.StatusConflict, "GitHub still has a repository at acme/shop. Nothing was moved.", exitBlocked},
		{http.StatusBadGateway, "GitHub did not answer about acme/shop. Nothing was moved; try again.", exitError},
	} {
		var method, path string
		var body map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			method, path = request.Method, request.URL.Path
			_ = json.NewDecoder(request.Body).Decode(&body)
			writer.Header().Set("Content-Type", "application/json")
			writer.WriteHeader(testCase.status)
			_ = json.NewEncoder(writer).Encode(map[string]string{"detail": testCase.detail})
		}))
		output, moveError := runApplicationCommand(t, client.New("token", server.URL), "repository", "move",
			testApplicationID, "acme/webshop")
		server.Close()
		if method != http.MethodPost || path != "/api/v1/org/applications/"+testApplicationID+"/repository-move" {
			t.Errorf("%d: request = %s %s", testCase.status, method, path)
		}
		if len(body) != 2 || body["owner"] != "acme" || body["name"] != "webshop" {
			t.Errorf("%d: body = %v", testCase.status, body)
		}
		if moveError == nil || strings.Count(moveError.Error(), testCase.detail) != 1 {
			t.Errorf("%d: error = %v, want the platform's message once", testCase.status, moveError)
		}
		if exitCodeFor(moveError) != testCase.exitCode {
			t.Errorf("%d: exit code = %d, want %d", testCase.status, exitCodeFor(moveError), testCase.exitCode)
		}
		if strings.Contains(output, "Moved") {
			t.Errorf("%d: a failed move reads as done: %q", testCase.status, output)
		}
	}
}
