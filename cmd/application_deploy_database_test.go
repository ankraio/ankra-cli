package cmd

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const databaseSetupRefusal = "The CloudNativePG operator is not installed on this cluster. This application deploys a " +
	"CloudNativePG Cluster (shop-db), which cannot start without that operator. Nothing was deployed. Deploy again " +
	"with Set up the database (prepare_database on the API or the deploy_application tool, --set-up-database on the " +
	"CLI) and Ankra first installs the operator on this cluster as the cloudnative-pg stack."

func TestTheDatabaseConsentRefusalIsRecognisedOnlyAsItself(t *testing.T) {
	withCode := func(statusCode int, code string) error {
		refusal := client.NewUnexpectedResponseError(statusCode, databaseSetupRefusal)
		refusal.ErrorCode = code
		return refusal
	}
	cases := []struct {
		name   string
		answer error
		want   bool
	}{
		{"the consent refusal", withCode(http.StatusConflict, client.DeployDatabaseSetupRequiredErrorCode), true},
		{"the code on another status", withCode(http.StatusUnprocessableEntity,
			client.DeployDatabaseSetupRequiredErrorCode), false},
		{"the sentence without the code", withCode(http.StatusConflict, ""), false},
		{"another conflict code", withCode(http.StatusConflict, "environment_name_taken"), false},
		{"not an API answer", errors.New(databaseSetupRefusal), false},
	}
	for _, testCase := range cases {
		if got := isDeployDatabaseSetupRequired(testCase.answer); got != testCase.want {
			t.Errorf("%s: recognised = %v, want %v", testCase.name, got, testCase.want)
		}
	}
}

// Outside a terminal nothing is installed: the command keeps the refusal and
// names the flag, so a script never sets a database up it did not ask for.
func TestOutsideATerminalTheConsentRefusalNamesTheFlagAndInstallsNothing(t *testing.T) {
	previous := deployDatabaseIsTerminal
	deployDatabaseIsTerminal = func(any) bool { return false }
	t.Cleanup(func() { deployDatabaseIsTerminal = previous })
	command := &cobra.Command{}
	command.SetIn(strings.NewReader("y\n"))
	command.SetErr(&bytes.Buffer{})
	refusal := client.NewUnexpectedResponseError(http.StatusConflict, databaseSetupRefusal)

	payload, deployError := deployAfterDatabaseConsent(command, "app", client.DeployApplicationRequest{}, refusal)

	if payload != nil || deployError == nil {
		t.Fatalf("payload %s, error %v, want the refusal", payload, deployError)
	}
	if !strings.Contains(deployError.Error(), "--set-up-database") || !errors.Is(deployError, refusal) {
		t.Fatalf("error = %v, want the refusal naming --set-up-database", deployError)
	}
}

// At a terminal a person who declines installs nothing and the command ends
// cancelled.
func TestAtATerminalDecliningTheDatabaseSetupCancels(t *testing.T) {
	previous := deployDatabaseIsTerminal
	deployDatabaseIsTerminal = func(any) bool { return true }
	t.Cleanup(func() { deployDatabaseIsTerminal = previous })
	command := &cobra.Command{}
	command.SetIn(strings.NewReader("n\n"))
	prompt := &bytes.Buffer{}
	command.SetErr(prompt)

	_, deployError := deployAfterDatabaseConsent(command, "app", client.DeployApplicationRequest{},
		client.NewUnexpectedResponseError(http.StatusConflict, databaseSetupRefusal))

	if !errors.Is(deployError, errCancelled) {
		t.Fatalf("error = %v, want cancelled", deployError)
	}
	if !strings.Contains(prompt.String(), "Install the CloudNativePG operator on this cluster and deploy?") {
		t.Fatalf("prompt = %q", prompt.String())
	}
}
