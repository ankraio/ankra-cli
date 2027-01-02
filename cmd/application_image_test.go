package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
)

// imageRenameServer is a fake platform that answers the image-rename route
// with the answers it is given, in order, repeating the last one. Its handler
// runs on the server's goroutines, so what it records is guarded.
type imageRenameServer struct {
	answers []imageRenameServerAnswer
	// onRequest, when set, runs before the answer to the request it numbers
	// (1 for the first).
	onRequest func(requestNumber int)

	// mutex guards methods, paths and bodies.
	mutex   sync.Mutex
	methods []string
	paths   []string
	bodies  []map[string]any
}

// imageRenameServerAnswer is one answer: a status and its JSON body.
type imageRenameServerAnswer struct {
	status int
	body   string
}

func (fake *imageRenameServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(request.Body).Decode(&body)
		fake.mutex.Lock()
		fake.methods = append(fake.methods, request.Method)
		fake.paths = append(fake.paths, request.URL.Path)
		fake.bodies = append(fake.bodies, body)
		requestNumber := len(fake.paths)
		fake.mutex.Unlock()
		if fake.onRequest != nil {
			fake.onRequest(requestNumber)
		}
		answer := fake.answers[min(requestNumber, len(fake.answers))-1]
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(answer.status)
		_, _ = writer.Write([]byte(answer.body))
	}))
	t.Cleanup(server.Close)
	return server
}

// requests answers how many requests the fake received, and fails the test
// when one was not the rename route with the expected name.
func (fake *imageRenameServer) requests(t *testing.T, name string) int {
	t.Helper()
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	for index, path := range fake.paths {
		if fake.methods[index] != http.MethodPost || path != "/api/v1/org/applications/"+testApplicationID+"/image-rename" {
			t.Errorf("request %d = %s %s", index+1, fake.methods[index], path)
		}
		if body := fake.bodies[index]; len(body) != 1 || body["name"] != name {
			t.Errorf("request %d body = %v, want only the name %q", index+1, body, name)
		}
	}
	return len(fake.paths)
}

// runImageRename runs `application image rename` against client, with
// stdout and stderr apart and the command's context ctx. Like the root
// command, it prints no usage text after an error.
func runImageRename(t *testing.T, ctx context.Context, apiClientUnderTest any, input string, arguments ...string) (string, string, error) {
	t.Helper()
	previousClient := apiClient
	apiClient = adaptMockClient(apiClientUnderTest)
	t.Cleanup(func() { apiClient = previousClient })

	applicationCommand := newApplicationCommand()
	applicationCommand.SilenceUsage = true
	var stdout, stderr bytes.Buffer
	applicationCommand.SetOut(&stdout)
	applicationCommand.SetErr(&stderr)
	applicationCommand.SetIn(strings.NewReader(input))
	applicationCommand.SetArgs(append([]string{"image", "rename"}, arguments...))
	executeError := applicationCommand.ExecuteContext(ctx)
	return stdout.String(), stderr.String(), executeError
}

func imageRenameProgress(copied int, total int) imageRenameServerAnswer {
	return imageRenameServerAnswer{status: http.StatusAccepted, body: fmt.Sprintf(`{"application_id":%q,`+
		`"previous_image_repository":"registry.ankra.test/org-acme/shop",`+
		`"image_repository":"registry.ankra.test/org-acme/webshop","images_copied":%d,"images_to_copy":%d,`+
		`"detail":"Ankra has copied %d of the %d images."}`, testApplicationID, copied, total, copied, total)}
}

const imageRenamedBody = `{"application_id":"` + testApplicationID + `","already_renamed":false,` +
	`"previous_component":"shop","component":"webshop",` +
	`"previous_image_repository":"registry.ankra.test/org-acme/shop",` +
	`"image_repository":"registry.ankra.test/org-acme/webshop","earlier_image_repositories":[],` +
	`"repository_follow_up":"Rename the component to webshop in the repository."}`

func TestApplicationImageRenameRepeatsTheRequestUntilTheCopyIsDone(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{
		imageRenameProgress(4, 10), imageRenameProgress(9, 10), {http.StatusOK, imageRenamedBody}}}
	server := fake.start(t)
	stdout, stderr, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
		testApplicationID, " webshop ", "--yes")
	if renameError != nil {
		t.Fatalf("rename error = %v", renameError)
	}
	if requests := fake.requests(t, "webshop"); requests != 3 {
		t.Errorf("requests = %d, want 3", requests)
	}
	for _, expected := range []string{
		"Renaming the image of " + testApplicationID + " to webshop:",
		"running the same command again continues the copy",
		"Copied 4 of 10 images to registry.ankra.test/org-acme/webshop.\n" +
			"Copied 9 of 10 images to registry.ankra.test/org-acme/webshop.\n" +
			"Renamed the image of " + testApplicationID + " from shop to webshop.\n" +
			"It publishes at registry.ankra.test/org-acme/webshop now; the images at " +
			"registry.ankra.test/org-acme/shop stay there.\n" +
			"\nIn the repository: Rename the component to webshop in the repository.\n",
	} {
		if !strings.Contains(stdout, expected) {
			t.Errorf("stdout lacks %q:\n%s", expected, stdout)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestApplicationImageRenameSaysWhenTheImageAlreadyHasTheName(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{{http.StatusOK, `{"already_renamed":true,` +
		`"previous_component":"webshop","component":"webshop",` +
		`"previous_image_repository":"registry.ankra.test/org-acme/webshop",` +
		`"image_repository":"registry.ankra.test/org-acme/webshop","repository_follow_up":""}`}}}
	server := fake.start(t)
	stdout, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
		testApplicationID, "webshop", "--yes")
	if renameError != nil {
		t.Fatalf("rename error = %v", renameError)
	}
	expected := "The image of " + testApplicationID + " is already named webshop, at " +
		"registry.ankra.test/org-acme/webshop. Nothing was renamed.\n"
	if !strings.HasSuffix(stdout, expected) {
		t.Errorf("stdout = %q, want it to end with %q", stdout, expected)
	}
}

func TestApplicationImageRenameAsksFirstAndSendsNothingWhenDeclined(t *testing.T) {
	for input, isConfirmed := range map[string]bool{"n\n": false, "\n": false, "": false, "y\n": true, "yes\n": true} {
		fake := &imageRenameServer{answers: []imageRenameServerAnswer{{http.StatusOK, imageRenamedBody}}}
		server := fake.start(t)
		stdout, stderr, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), input,
			testApplicationID, "webshop")
		if !strings.Contains(stdout, "Renaming the image of "+testApplicationID+" to webshop:") {
			t.Errorf("%q: the plan was not said before the question: %q", input, stdout)
		}
		if !strings.Contains(stderr, "Rename the image of "+testApplicationID+" to webshop? [y/N] ") {
			t.Errorf("%q: stderr = %q, want the question", input, stderr)
		}
		requests := fake.requests(t, "webshop")
		if isConfirmed {
			if renameError != nil || requests != 1 {
				t.Errorf("%q: error = %v after %d requests", input, renameError, requests)
			}
			continue
		}
		if exitCodeFor(renameError) != exitCancelled || requests != 0 {
			t.Errorf("%q: error = %v (exit %d) after %d requests, want exit 4 and none sent", input, renameError,
				exitCodeFor(renameError), requests)
		}
	}
}

func TestApplicationImageRenameStopsWhenTheCountStandsStill(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{imageRenameProgress(2, 10), imageRenameProgress(5, 10)}}
	server := fake.start(t)
	stdout, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
		testApplicationID, "webshop", "--yes")
	if requests := fake.requests(t, "webshop"); requests != 2+imageRenameStalledAnswers {
		t.Errorf("requests = %d, want the moving answers and %d that did not move", requests, imageRenameStalledAnswers)
	}
	if exitCodeFor(renameError) != exitWaiting {
		t.Fatalf("error = %v (exit %d), want exit 9", renameError, exitCodeFor(renameError))
	}
	for _, expected := range []string{"at 5 of 10 images", "Nothing was renamed yet", "run the same command again"} {
		if !strings.Contains(renameError.Error(), expected) {
			t.Errorf("error %q lacks %q", renameError, expected)
		}
	}
	if strings.Count(stdout, "Copied 5 of 10 images") != 1+imageRenameStalledAnswers || strings.Contains(stdout, "Renamed") {
		t.Errorf("stdout = %q", stdout)
	}
}

// Ctrl-C during a request: the command stops, says the same command
// continues, and sends nothing more.
func TestApplicationImageRenameCtrlCLeavesWhatTheSameCommandContinues(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{imageRenameProgress(3, 10)}}
	fake.onRequest = func(requestNumber int) {
		if requestNumber == 2 {
			cancel()
		}
	}
	server := fake.start(t)
	_, _, renameError := runImageRename(t, ctx, client.New("token", server.URL), "", testApplicationID, "webshop", "--yes")
	if requests := fake.requests(t, "webshop"); requests != 2 {
		t.Errorf("requests = %d, want the one Ctrl-C stopped to be the last", requests)
	}
	if exitCodeFor(renameError) != exitWaiting {
		t.Fatalf("error = %v (exit %d), want exit 9", renameError, exitCodeFor(renameError))
	}
	for _, expected := range []string{"after 3 of 10 images were copied", "Run the same command again",
		"continues the copy"} {
		if !strings.Contains(renameError.Error(), expected) {
			t.Errorf("error %q lacks %q", renameError, expected)
		}
	}
}

// The platform's refusals, through the real client: its sentence once, no
// raw body, no bug-report hint for the registry's answers, and an exit code a
// script can act on.
func TestApplicationImageRenameRefusals(t *testing.T) {
	for _, testCase := range []struct {
		status       int
		body         string
		expected     string
		exitCode     int
		isUnexpected bool
	}{
		{http.StatusBadRequest, `{"detail":"An image name is at most 63 characters."}`,
			"An image name is at most 63 characters.", exitUsage, true},
		{http.StatusNotFound, `{"detail":"Application not found"}`, "Application not found", exitNotFound, true},
		{http.StatusConflict, `{"detail":"This application has 2 components. Nothing was changed."}`,
			"This application has 2 components. Nothing was changed.", exitBlocked, true},
		{http.StatusBadGateway, `{"detail":"The registry did not copy an image. Nothing was renamed; try again."}`,
			"The registry did not copy an image. Nothing was renamed; try again.", exitError, false},
		{http.StatusServiceUnavailable, `{"detail":"The registry answers too slowly to rename this ` +
			`application's image now. Nothing was changed; try again later."}`, "The registry answers too slowly " +
			"to rename this application's image now. Nothing was changed; try again later.", exitError, false},
		{http.StatusNotFound, `{"detail":"Not Found"}`, "this Ankra platform cannot rename application images yet",
			exitError, false},
		{http.StatusMethodNotAllowed, `{"detail":"Method Not Allowed"}`,
			"this Ankra platform cannot rename application images yet", exitError, false},
	} {
		fake := &imageRenameServer{answers: []imageRenameServerAnswer{{testCase.status, testCase.body}}}
		server := fake.start(t)
		stdout, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
			testApplicationID, "webshop", "--yes")
		if requests := fake.requests(t, "webshop"); requests != 1 {
			t.Errorf("%d: requests = %d, want one", testCase.status, requests)
		}
		if renameError == nil || strings.Count(renameError.Error(), testCase.expected) != 1 ||
			strings.Contains(renameError.Error(), "{") || strings.Contains(renameError.Error(), "status") {
			t.Errorf("%d: error = %v, want %q once and no body", testCase.status, renameError, testCase.expected)
		}
		if exitCodeFor(renameError) != testCase.exitCode {
			t.Errorf("%d: exit code = %d, want %d", testCase.status, exitCodeFor(renameError), testCase.exitCode)
		}
		var unexpected *client.UnexpectedResponseError
		if errors.As(renameError, &unexpected) != testCase.isUnexpected {
			t.Errorf("%d: error is an unexpected response = %v, want %v (the bug-report hint reads it)",
				testCase.status, !testCase.isUnexpected, testCase.isUnexpected)
		}
		if strings.Contains(stdout, "Renamed") {
			t.Errorf("%d: a refused rename reads as done: %q", testCase.status, stdout)
		}
	}
}

func TestApplicationImageRenameStructuredOutputIsTheAnswerAlone(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{imageRenameProgress(4, 10), {http.StatusOK, imageRenamedBody}}}
	server := fake.start(t)
	stdout, stderr, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
		testApplicationID, "webshop", "--yes", "-o", "json")
	if renameError != nil {
		t.Fatalf("rename error = %v", renameError)
	}
	var answer map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &answer); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v in %q", decodeError, stdout)
	}
	if answer["component"] != "webshop" || answer["repository_follow_up"] == "" {
		t.Errorf("answer = %v", answer)
	}
	if !strings.Contains(stderr, "Renaming the image of") || !strings.Contains(stderr, "Copied 4 of 10 images") {
		t.Errorf("stderr = %q, want the plan and the progress", stderr)
	}
}

// A refusal or a registry failure after some copies is an error alone: the
// progress before it is not its answer. A copy that stopped early prints the
// progress it reached.
func TestApplicationImageRenameStructuredOutputAfterProgress(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		last     imageRenameServerAnswer
		exitCode int
		isAnswer bool
	}{
		{"refused", imageRenameServerAnswer{http.StatusConflict, `{"detail":"A build is running. Nothing was renamed."}`},
			exitBlocked, false},
		{"registry failure", imageRenameServerAnswer{http.StatusBadGateway,
			`{"detail":"The registry did not copy an image. Nothing was renamed."}`}, exitError, false},
		{"stalled", imageRenameProgress(4, 10), exitWaiting, true},
	} {
		fake := &imageRenameServer{answers: []imageRenameServerAnswer{imageRenameProgress(4, 10), testCase.last}}
		server := fake.start(t)
		stdout, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
			testApplicationID, "webshop", "--yes", "-o", "json")
		if exitCodeFor(renameError) != testCase.exitCode {
			t.Errorf("%s: error = %v (exit %d), want exit %d", testCase.name, renameError, exitCodeFor(renameError),
				testCase.exitCode)
		}
		if !testCase.isAnswer {
			if stdout != "" {
				t.Errorf("%s: stdout = %q, want nothing", testCase.name, stdout)
			}
			continue
		}
		var progress map[string]any
		if decodeError := json.Unmarshal([]byte(stdout), &progress); decodeError != nil {
			t.Errorf("%s: stdout is not JSON: %v in %q", testCase.name, decodeError, stdout)
		} else if progress["images_copied"] != float64(4) {
			t.Errorf("%s: progress = %v, want the 4 copied images", testCase.name, progress)
		}
	}
}

func TestApplicationImageRenameStructuredOutputNeedsYes(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{{http.StatusOK, imageRenamedBody}}}
	server := fake.start(t)
	_, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "y\n",
		testApplicationID, "webshop", "-o", "json")
	if exitCodeFor(renameError) != exitUsage || fake.requests(t, "webshop") != 0 {
		t.Errorf("error = %v (exit %d), want a usage error and nothing sent", renameError, exitCodeFor(renameError))
	}
}

// imageRenameByNameMock answers the listing a name is looked up in and the
// rename, recording the application the rename was sent for.
type imageRenameByNameMock struct {
	applicationLookupMock
	renamedApplicationID string
}

func (mock *imageRenameByNameMock) RenameApplicationImage(_ context.Context, applicationID string, renameRequest client.RenameApplicationImageRequest) (*client.ApplicationImageRenameAnswer, error) {
	mock.renamedApplicationID = applicationID
	if renameRequest.Name != "webshop" {
		return nil, fmt.Errorf("renamed to %q", renameRequest.Name)
	}
	return &client.ApplicationImageRenameAnswer{Document: json.RawMessage(imageRenamedBody)}, nil
}

func TestApplicationImageRenameTakesTheApplicationsName(t *testing.T) {
	mockClient := &imageRenameByNameMock{applicationLookupMock: applicationLookupMock{listPayload: applicationListingPayload(
		[2]string{testApplicationID, "shop"}, [2]string{"3cd57498-062c-4dd8-878a-cd0372e5fcf6", "shop-admin"})}}
	stdout, _, renameError := runImageRename(t, context.Background(), mockClient, "", "shop", "webshop", "--yes")
	if renameError != nil {
		t.Fatalf("rename error = %v", renameError)
	}
	if mockClient.renamedApplicationID != testApplicationID {
		t.Errorf("renamed %q, want the application named shop", mockClient.renamedApplicationID)
	}
	if !strings.Contains(stdout, "Renamed the image of shop from shop to webshop.") {
		t.Errorf("stdout = %q", stdout)
	}
}

// imageRenameInterruptedMock answers the rename as written at the moment
// Ctrl-C arrives.
type imageRenameInterruptedMock struct {
	applicationLookupMock
	interrupt context.CancelFunc
}

func (mock *imageRenameInterruptedMock) RenameApplicationImage(context.Context, string, client.RenameApplicationImageRequest) (*client.ApplicationImageRenameAnswer, error) {
	mock.interrupt()
	return &client.ApplicationImageRenameAnswer{Document: json.RawMessage(imageRenamedBody)}, nil
}

// A rename whose answer arrives together with Ctrl-C is written, so it is
// reported as renamed and not as stopped.
func TestApplicationImageRenameReportsTheAnswerThatArrivesWithCtrlC(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stdout, _, renameError := runImageRename(t, ctx, &imageRenameInterruptedMock{interrupt: cancel}, "",
		testApplicationID, "webshop", "--yes")
	if renameError != nil {
		t.Fatalf("rename error = %v, want the rename reported", renameError)
	}
	if !strings.Contains(stdout, "Renamed the image of "+testApplicationID+" from shop to webshop.") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestApplicationImageRenameRefusesAnEmptyName(t *testing.T) {
	fake := &imageRenameServer{answers: []imageRenameServerAnswer{{http.StatusOK, imageRenamedBody}}}
	server := fake.start(t)
	_, _, renameError := runImageRename(t, context.Background(), client.New("token", server.URL), "",
		testApplicationID, "  ", "--yes")
	if exitCodeFor(renameError) != exitUsage || fake.requests(t, "") != 0 {
		t.Errorf("error = %v (exit %d), want a usage error and nothing sent", renameError, exitCodeFor(renameError))
	}
}
