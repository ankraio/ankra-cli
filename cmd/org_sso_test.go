package cmd

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	ssoOrganisationID = "0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	ssoDomainID       = "0b7c4d42-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	ssoMemberID       = "0b7c4d43-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	ssoPath           = "/api/v1/org/organisation/" + ssoOrganisationID + "/sso"
	ssoSecret         = "sso-secret-value"
	ssoNotConfigured  = `{"is_available":true,"connection":null,"domains":[],"group_mappings":[],"redirect_uri":"https://login.example.com/callback","sign_in_url":null}`
)

func ssoSettings(enforcement string) string {
	return `{"is_available":true,"redirect_uri":"https://login.example.com/callback","sign_in_url":"https://ankra.example.com/sso",
		"governed_member_count":7,"suspended_member_count":2,
		"connection":{"id":"c1","strategy":"oidc","issuer":"https://idp.example.com","client_id":"ankra","is_enabled":true,"enforcement":"` + enforcement + `",
			"jit_enabled":true,"jit_default_role":"read-only","reverify_interval_hours":24,"break_glass_user_ids":["` + ssoMemberID + `"],"last_login_at":null},
		"domains":[{"id":"` + ssoDomainID + `","domain":"example.com","is_verified":false,"verification_record_name":"_ankra-challenge.example.com","verification_record_value":"ankra-domain-verification=abc"}],
		"group_mappings":[{"id":"g1","group":"platform-admins","role":"admin"}]}`
}

func newSSOServer(t *testing.T, settings string) *organisationParityServer {
	t.Helper()
	recorder := newOrganisationParityServer(t, map[string]string{
		"GET " + ssoPath: settings,
		"PUT " + ssoPath: ssoSettings("optional"), "PATCH " + ssoPath: ssoSettings("optional"),
		"DELETE " + ssoPath:                                       `{"success":true,"message":"Single sign-on was removed."}`,
		"POST " + ssoPath + "/domains":                            ssoSettings("optional"),
		"POST " + ssoPath + "/domains/" + ssoDomainID + "/verify": strings.Replace(ssoSettings("optional"), `"is_verified":false`, `"is_verified":true`, 1),
		"DELETE " + ssoPath + "/domains/" + ssoDomainID:           ssoSettings("optional"),
		"PUT " + ssoPath + "/group-mappings":                      ssoSettings("optional"),
		"GET /api/v1/org/organisation":                            `[{"organisation_id":"` + ssoOrganisationID + `","name":"Acme","user_current":true}]`,
		"GET /api/v1/org/organisation/" + ssoOrganisationID:       `{"organisation_id":"` + ssoOrganisationID + `","users":[{"id":"` + ssoMemberID + `","email":"ada@example.com"}]}`,
	})
	return recorder
}

// ssoPrompts makes the command believe it runs in a terminal; the answers
// come from the input the command is run with.
func ssoPrompts(t *testing.T) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return true }
	t.Cleanup(func() { promptIsInteractive = previous })
}

func ssoWrites(recorder *organisationParityServer) []organisationParityRequest {
	writes := []organisationParityRequest{}
	for _, request := range recorder.seen() {
		if request.method != http.MethodGet {
			writes = append(writes, request)
		}
	}
	return writes
}

func requireSSOExit(t *testing.T, runError error, expected int) {
	t.Helper()
	if runError == nil || exitCodeFor(runError) != expected {
		t.Fatalf("expected exit %d, got %v (exit %d)", expected, runError, exitCodeFor(runError))
	}
}

func TestOrgSSOShow(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("required"))
	stdout, _, runError := runOrganisationParityCommand(t, "", "org", "sso", "show")
	if runError != nil {
		t.Fatalf("show failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"on, required for members", "https://idp.example.com", "as read-only", "every 24 hours", "7, suspended: 2",
		"example.com", "_ankra-challenge.example.com", "ankra-domain-verification=abc", "platform-admins", ssoMemberID})

	recorder.responses["GET "+ssoPath] = ssoNotConfigured
	stdout, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "show")
	if runError != nil {
		t.Fatalf("show failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"not configured", "https://login.example.com/callback"})

	recorder.responses["GET "+ssoPath] = `{"detail":"Single sign-on cannot be managed with a service account token"}`
	recorder.statuses["GET "+ssoPath] = http.StatusForbidden
	_, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "show")
	requireSSOExit(t, runError, exitForbidden)
	assertContainsAll(t, runError.Error(), []string{"service account token"})
}

func TestOrgSSOConfigureKeepsTheSecretOutOfEverythingButTheRequest(t *testing.T) {
	recorder := newSSOServer(t, ssoNotConfigured)
	configure := []string{"org", "sso", "configure", "--issuer", "https://idp.example.com", "--client-id", "ankra"}

	_, _, runError := runOrganisationParityCommand(t, "", configure...)
	requireSSOExit(t, runError, exitUsage)
	_, _, runError = runOrganisationParityCommand(t, ssoSecret, "org", "sso", "configure", "--client-secret-stdin", "--client-id", "ankra")
	requireSSOExit(t, runError, exitUsage)
	if len(ssoWrites(recorder)) != 0 {
		t.Fatal("a usage error must send no change")
	}

	stdout, stderr, runError := runOrganisationParityCommand(t, ssoSecret+"\n", append(configure, "--client-secret-stdin")...)
	if runError != nil {
		t.Fatalf("the first configure asks nothing: %v", runError)
	}
	body := recorder.last(t).body
	if body["client_secret"] != ssoSecret || body["issuer"] != "https://idp.example.com" || body["client_id"] != "ankra" {
		t.Fatal("the request must carry the issuer, the client id and the secret")
	}
	requireSecretOnlyInRequest(t, ssoSecret, stdout, stderr, runError)

	recorder.responses["GET "+ssoPath] = ssoSettings("optional")
	_, _, runError = runOrganisationParityCommand(t, ssoSecret, append(configure, "--client-secret-stdin")...)
	requireSSOExit(t, runError, exitUsage)
	if len(ssoWrites(recorder)) != 1 {
		t.Fatal("replacing the secret must be confirmed first")
	}
	assertContainsAll(t, runError.Error(), []string{"replaces the single sign-on client secret"})
	_, _, runError = runOrganisationParityCommand(t, ssoSecret, "org", "sso", "configure", "--issuer", "https://other.example.com", "--client-id", "ankra", "--client-secret-stdin")
	requireSSOExit(t, runError, exitUsage)
	assertContainsAll(t, runError.Error(), []string{"https://idp.example.com", "https://other.example.com", "only from an owner in the browser"})
	recorder.responses["PUT "+ssoPath] = `{"detail":"An API token cannot change which identity provider signs in to this organisation"}`
	recorder.statuses["PUT "+ssoPath] = http.StatusForbidden
	stdout, stderr, runError = runOrganisationParityCommand(t, ssoSecret, append(configure, "--client-secret-stdin", "--yes")...)
	requireSSOExit(t, runError, exitForbidden)
	assertContainsAll(t, runError.Error(), []string{"cannot change which identity provider"})
	requireSecretOnlyInRequest(t, ssoSecret, stdout, stderr, runError)
}

func TestOrgSSOConfigurePromptsMaskedInATerminal(t *testing.T) {
	recorder := newSSOServer(t, ssoNotConfigured)
	ssoPrompts(t)
	previous := maskedSecretPrompt
	maskedSecretPrompt = func(string) (string, error) { return ssoSecret, nil }
	t.Cleanup(func() { maskedSecretPrompt = previous })
	stdout, stderr, runError := runOrganisationParityCommand(t, "", "org", "sso", "configure", "--issuer", "https://idp.example.com", "--client-id", "ankra")
	if runError != nil || recorder.last(t).body["client_secret"] != ssoSecret {
		t.Fatalf("the prompted secret must be sent: %v", runError)
	}
	requireSecretOnlyInRequest(t, ssoSecret, stdout, stderr, runError)
}

func TestOrgSSODomains(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("optional"))
	stdout, _, runError := runOrganisationParityCommand(t, "", "org", "sso", "domain", "add", "example.com")
	if runError != nil || recorder.last(t).body["domain"] != "example.com" {
		t.Fatalf("add failed: %v", runError)
	}
	assertContainsAll(t, stdout, []string{"_ankra-challenge.example.com", "ankra-domain-verification=abc"})
	if _, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "verify", "Example.com"); runError != nil {
		t.Fatalf("verify failed: %v", runError)
	}
	if last := recorder.last(t); last.path != ssoPath+"/domains/"+ssoDomainID+"/verify" {
		t.Fatalf("unexpected request %+v", last)
	}
	sent := len(ssoWrites(recorder))
	_, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "verify", "other.example")
	requireSSOExit(t, runError, exitNotFound)
	_, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "remove", "example.com")
	requireSSOExit(t, runError, exitUsage)
	recorder.responses["GET "+ssoPath] = ssoSettings("required")
	_, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "verify", "example.com")
	requireSSOExit(t, runError, exitUsage)
	assertContainsAll(t, runError.Error(), []string{"have to sign in through the provider"})
	if len(ssoWrites(recorder)) != sent {
		t.Fatal("an unconfirmed change must not be sent")
	}
	if _, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "remove", ssoDomainID, "--yes"); runError != nil {
		t.Fatalf("remove failed: %v", runError)
	}
	recorder.responses["POST "+ssoPath+"/domains/"+ssoDomainID+"/verify"] = `{"detail":"No TXT record with the expected value was found"}`
	recorder.statuses["POST "+ssoPath+"/domains/"+ssoDomainID+"/verify"] = http.StatusUnprocessableEntity
	_, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "domain", "verify", "example.com", "--yes")
	requireSSOExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"No TXT record"})
}

func TestOrgSSOGroupsSet(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("optional"))
	for _, flags := range [][]string{{}, {"--map", "admins"}, {"--map", "=admin"}, {"--map", "admins=admin", "--clear"}} {
		_, _, runError := runOrganisationParityCommand(t, "", append([]string{"org", "sso", "groups", "set", "--yes"}, flags...)...)
		requireSSOExit(t, runError, exitUsage)
	}
	_, _, runError := runOrganisationParityCommand(t, "", "org", "sso", "groups", "set", "--map", "admins=admin")
	requireSSOExit(t, runError, exitUsage)
	if len(ssoWrites(recorder)) != 0 {
		t.Fatal("an unconfirmed or malformed change must not be sent")
	}
	if _, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "groups", "set", "--yes",
		"--map", "cn=admins,dc=example=admin", "--map", "developers=member"); runError != nil {
		t.Fatalf("set failed: %v", runError)
	}
	mappings, _ := recorder.last(t).body["mappings"].([]any)
	first, _ := mappings[0].(map[string]any)
	if len(mappings) != 2 || first["group"] != "cn=admins,dc=example" || first["role"] != "admin" {
		t.Fatalf("unexpected mappings %+v", mappings)
	}
	if _, _, runError = runOrganisationParityCommand(t, "", "org", "sso", "groups", "set", "--clear", "--yes"); runError != nil {
		t.Fatalf("clear failed: %v", runError)
	}
	if mappings, isSent := recorder.last(t).body["mappings"].([]any); !isSent || len(mappings) != 0 {
		t.Fatalf("clearing sends an empty list, got %s", recorder.last(t).raw)
	}
}

func TestOrgSSOPolicyWarnsAndConfirms(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("optional"))
	ssoPrompts(t)
	require := []string{"org", "sso", "policy", "--enforcement", "required", "--reverify-hours", "12", "--break-glass", "ADA@example.com"}
	_, stderr, runError := runOrganisationParityCommand(t, "n\n", require...)
	requireSSOExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"Acme", "locked out", "12 hours is suspended", "only ada@example.com can always sign in"})
	for _, flags := range [][]string{{}, {"--enabled", "yes"}, {"--enforcement", "strict"}, {"--default-role", "owner"}, {"--reverify-hours", "0"}, {"--reverify-hours", "721"}} {
		_, _, runError = runOrganisationParityCommand(t, "y\n", append([]string{"org", "sso", "policy"}, flags...)...)
		requireSSOExit(t, runError, exitUsage)
	}
	_, _, runError = runOrganisationParityCommand(t, "y\n", "org", "sso", "policy", "--break-glass", "nobody@example.com")
	requireSSOExit(t, runError, exitNotFound)
	if len(ssoWrites(recorder)) != 0 {
		t.Fatal("a declined or malformed change must not be sent")
	}
	if _, _, runError = runOrganisationParityCommand(t, "y\n", require...); runError != nil {
		t.Fatalf("policy failed: %v", runError)
	}
	body := recorder.last(t).body
	breakGlass, _ := body["break_glass_user_ids"].([]any)
	if len(body) != 3 || body["enforcement"] != "required" || body["reverify_interval_hours"] != float64(12) || len(breakGlass) != 1 || breakGlass[0] != ssoMemberID {
		t.Fatalf("only what was named is sent, got %+v", body)
	}
	_, stderr, runError = runOrganisationParityCommand(t, "y\n", "org", "sso", "policy", "--enabled", "off")
	if runError != nil || recorder.last(t).body["is_enabled"] != false {
		t.Fatalf("switching off sends false: %v", runError)
	}
	assertContainsAll(t, stderr, []string{"7 members under it now need another way"})

	recorder.responses["PATCH "+ssoPath] = `{"detail":"Sign in through single sign-on successfully once before requiring it"}`
	recorder.statuses["PATCH "+ssoPath] = http.StatusConflict
	_, _, runError = runOrganisationParityCommand(t, "y\n", require...)
	requireSSOExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"successfully once before requiring it"})
}

func TestOrgSSOWritesWithoutAReadableAnswerAreNotFailures(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("optional"))
	verifyPath := ssoPath + "/domains/" + ssoDomainID + "/verify"
	expectUnknown := func(arguments ...string) {
		t.Helper()
		stdout, _, runError := runOrganisationParityCommand(t, ssoSecret, append([]string{"org", "sso"}, arguments...)...)
		requireSSOExit(t, runError, exitError)
		assertContainsAll(t, runError.Error(), []string{"may or may not have been done", "ankra org sso show"})
		if stdout != "" {
			t.Errorf("%v printed a result: %q", arguments, stdout)
		}
	}
	for _, answer := range []string{"", `{}`} {
		for _, route := range []string{"PUT " + ssoPath, "PATCH " + ssoPath, "DELETE " + ssoPath, "POST " + ssoPath + "/domains",
			"POST " + verifyPath, "DELETE " + ssoPath + "/domains/" + ssoDomainID, "PUT " + ssoPath + "/group-mappings"} {
			recorder.responses[route] = answer
		}
		expectUnknown("configure", "--issuer", "https://idp.example.com", "--client-id", "ankra", "--client-secret-stdin", "--yes")
		expectUnknown("policy", "--enabled", "on", "--yes")
		expectUnknown("domain", "add", "example.org")
		expectUnknown("domain", "verify", "example.com")
		expectUnknown("domain", "remove", "example.com", "--yes")
		expectUnknown("groups", "set", "--clear", "--yes")
		expectUnknown("delete", "--yes")
	}
	recorder.responses["POST "+verifyPath] = ssoSettings("optional")
	expectUnknown("domain", "verify", "example.com")

	recorder.responses["DELETE "+ssoPath] = `{"success":false,"message":"It is in use."}`
	_, _, runError := runOrganisationParityCommand(t, "", "org", "sso", "delete", "--yes")
	requireSSOExit(t, runError, exitError)
	assertContainsAll(t, runError.Error(), []string{"did not remove", "It is in use."})
}

func TestOrgSSODelete(t *testing.T) {
	recorder := newSSOServer(t, ssoSettings("required"))
	ssoPrompts(t)
	_, stderr, runError := runOrganisationParityCommand(t, "n\n", "org", "sso", "delete")
	requireSSOExit(t, runError, exitCancelled)
	assertContainsAll(t, stderr, []string{"Acme", "7 members", "2 suspended stay suspended"})
	if len(ssoWrites(recorder)) != 0 {
		t.Fatal("a declined delete must not be sent")
	}
	stdout, _, runError := runOrganisationParityCommand(t, "y\n", "org", "sso", "delete")
	if runError != nil || recorder.last(t).method != http.MethodDelete || !strings.Contains(stdout, "was removed") {
		t.Fatalf("delete failed: %v %q", runError, stdout)
	}
	recorder.responses["GET "+ssoPath] = ssoNotConfigured
	for _, arguments := range [][]string{{"delete"}, {"policy", "--enabled", "on"}, {"domain", "add", "example.com"}, {"groups", "set", "--clear"}} {
		_, _, runError = runOrganisationParityCommand(t, "y\n", append([]string{"org", "sso"}, arguments...)...)
		requireSSOExit(t, runError, exitNotFound)
	}
}
