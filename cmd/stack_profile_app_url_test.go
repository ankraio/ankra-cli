package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

const appAddress = "https://shop.${{ ankra.cluster_domain }}"

func TestDraftsAnnotateAppURLStoresTheAddressAndKeepsTheRest(t *testing.T) {
	resetStackProfileDraftAuthoringFlags(t)
	mock := &stackProfileDraftMock{draft: gpuChatDraft()}
	setMockClient(t, mock)

	var commandError error
	stdout := captureStdout(t, func() {
		_, commandError = executeCommand("stack-profiles", "drafts", "annotate", "draft-1", "--app-url", " "+appAddress+" ")
	})
	if commandError != nil {
		t.Fatal(commandError)
	}
	request := mock.updateRequest
	if request == nil || request.AppURL == nil || *request.AppURL != appAddress {
		t.Fatalf("written draft = %+v", request)
	}
	if string(request.Spec) != `{"stacks":[]}` || len(request.Parameters) != 3 || request.Version != 3 {
		t.Errorf("the rest of the draft changed: %+v", request)
	}
	if !strings.Contains(stdout, appAddress) || !strings.Contains(stdout, "drafts publish draft-1") {
		t.Errorf("output = %s", stdout)
	}
}

func TestDraftsAnnotateAppURLRemovesTheAddress(t *testing.T) {
	resetStackProfileDraftAuthoringFlags(t)
	draft := gpuChatDraft()
	address := appAddress
	draft.AppURL = &address
	mock := &stackProfileDraftMock{draft: draft}
	setMockClient(t, mock)

	var commandError error
	stdout := captureStdout(t, func() {
		_, commandError = executeCommand("stack-profiles", "drafts", "annotate", "draft-1", "--app-url", "")
	})
	if commandError != nil {
		t.Fatal(commandError)
	}
	if mock.updateRequest.AppURL == nil || *mock.updateRequest.AppURL != "" {
		t.Errorf("an empty address must be sent, got %+v", mock.updateRequest)
	}
	if !strings.Contains(stdout, "Removed the app address") {
		t.Errorf("output = %s", stdout)
	}
}

func TestDraftsAnnotateAppURLSaysWhenThePlatformDidNotStoreIt(t *testing.T) {
	resetStackProfileDraftAuthoringFlags(t)
	setMockClient(t, &stackProfileDraftMock{draft: gpuChatDraft(), ignoresAppURL: true})
	_, commandError := executeCommand("stack-profiles", "drafts", "annotate", "draft-1", "--app-url", appAddress)
	if commandError == nil || !strings.Contains(commandError.Error(), "was not stored") {
		t.Errorf("error = %v", commandError)
	}
}

func TestDraftsAnnotateNeedsAParameterOrTheAddressAndNotBoth(t *testing.T) {
	for title, flags := range map[string][]string{
		"neither":            {"--title", "Size"},
		"both":               {"--parameter", "model_id", "--app-url", appAddress},
		"a parameter's flag": {"--title", "Size", "--app-url", appAddress},
	} {
		t.Run(title, func(t *testing.T) {
			resetStackProfileDraftAuthoringFlags(t)
			mock := &stackProfileDraftMock{draft: gpuChatDraft()}
			setMockClient(t, mock)
			arguments := append([]string{"stack-profiles", "drafts", "annotate", "draft-1"}, flags...)
			if _, commandError := executeCommand(arguments...); commandError == nil || mock.updateRequest != nil {
				t.Errorf("error = %v, written = %+v", commandError, mock.updateRequest)
			}
		})
	}
}

func TestDraftsGetShowsTheAppAddress(t *testing.T) {
	draft := gpuChatDraft()
	mock := &stackProfileDraftMock{draft: draft}
	setMockClient(t, mock)
	read := func() string {
		return captureStdout(t, func() {
			_, _ = executeCommand("stack-profiles", "drafts", "get", "draft-1")
		})
	}
	if stdout := read(); strings.Contains(stdout, "App address") {
		t.Errorf("a draft without one says nothing about it, got: %s", stdout)
	}
	address := appAddress
	draft.AppURL = &address
	if stdout := read(); !strings.Contains(stdout, "App address: "+appAddress) {
		t.Errorf("output = %s", stdout)
	}
}

func TestAnOtherDraftEditLeavesTheAddressOut(t *testing.T) {
	encoded, marshalError := json.Marshal(client.UpdateStackProfileDraftRequest{Spec: json.RawMessage(`{}`), Version: 1})
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	if strings.Contains(string(encoded), "app_url") {
		t.Errorf("a save that does not change the address must not send it: %s", encoded)
	}
}

func TestCreateAndSaveVersionSendTheAppAddressOnlyWhenGiven(t *testing.T) {
	const clusterID = "33333333-3333-4333-8333-333333333333"
	const profileID = "11111111-1111-4111-8111-111111111111"
	commands := map[string][]string{
		"create": {"stack-profiles", "create", "--name", "shop", "--stack", "shop", "--cluster", clusterID},
		"save":   {"stack-profiles", "save-version", profileID, "--stack", "shop", "--cluster", clusterID},
	}
	for name, arguments := range commands {
		for _, test := range []struct {
			title string
			flags []string
			want  *string
		}{
			{"left out", nil, nil},
			{"given", []string{"--app-url", appAddress}, stringPointerTo(appAddress)},
			{"given with spaces around it", []string{"--app-url", " " + appAddress + " "}, stringPointerTo(appAddress)},
			{"empty", []string{"--app-url", ""}, stringPointerTo("")},
		} {
			t.Run(name+" "+test.title, func(t *testing.T) {
				resetAppURLFlags(t)
				mock := &stackProfileManageMock{}
				setMockClient(t, mock)
				_, commandError := executeCommand(append(append([]string{}, arguments...), test.flags...)...)
				if commandError != nil {
					t.Fatal(commandError)
				}
				var sent *string
				if name == "create" {
					sent = mock.createRequest.AppURL
				} else {
					sent = mock.saveRequest.AppURL
				}
				if (sent == nil) != (test.want == nil) || (sent != nil && *sent != *test.want) {
					t.Errorf("sent %v, want %v", sent, test.want)
				}
			})
		}
	}
}

func stringPointerTo(value string) *string { return &value }

// resetAppURLFlags clears the flags cobra keeps between two runs in one
// process.
func resetAppURLFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		for _, command := range []struct {
			flag interface{ Set(string, string) error }
		}{
			{stackProfilesCreateCmd.Flags()}, {stackProfilesSaveVersionCmd.Flags()},
		} {
			_ = command.flag.Set("app-url", "")
		}
		stackProfilesCreateCmd.Flags().Lookup("app-url").Changed = false
		stackProfilesSaveVersionCmd.Flags().Lookup("app-url").Changed = false
	}
	reset()
	t.Cleanup(reset)
}
