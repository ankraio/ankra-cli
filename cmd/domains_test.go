package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"ankra/internal/client"
)

const (
	domainsTestPath     = "/api/v1/org/domains"
	domainsTestPurchase = "4b7c4d15-5f6a-4b8c-9d0e-1f2a3b4c5d6e"
	domainsTestNumber   = "placeholder-number"
	domainsTestOffer    = `{"name":"northstar.dev","is_available":true,"is_premium":false,"currency":"EUR","price_cents":1205,"renewal_cents":1500,"registration_agreement_url":"https://agreement.example","requires_identification_number":false,"suggestions":[]}`
	domainsTestOwned    = `{"purchases":[{"id":"` + domainsTestPurchase + `","name":"northstar.dev","status":"active","expires_at":"2027-12-26T00:00:00Z","auto_renew":true,"root_status":"not_requested","cloud_domain_id":"dom/1","landing_page":true,"landing_mode":"ankra","registrant_verification":{"status":"pending","deadline":"2027-01-09T00:00:00Z"}}],"registrations_unavailable":false}`
	domainsTestSettings = `{"settings":{"mode":"custom","headline":"Soon","paragraph":"","buttons":[{"label":"Contact","url":"https://northstar.example"}],"accent":"#1f4fd8","powered_by_ankra":false,"pages_site":null,"logo":{"content_type":"image/png","sha256":"aa","url":"/x"},"updated_at":null}}`
	domainsTestPerson   = "name: Ada Example\nemail: ada@northstar.example\nphone: \"+46.700000000\"\nstreet: Example Street 1\ncity: Stockholm\npostal_code: 01122\ncountry_code: SE\n"
)

func newDomainsTestServer(t *testing.T) *clusterParityServer {
	t.Helper()
	return newClusterParityServer(t, map[string]string{
		"GET " + domainsTestPath + "/purchases":             `{"purchases":[],"registrations_unavailable":false}`,
		"GET " + domainsTestPath + "/availability":          domainsTestOffer,
		"POST " + domainsTestPath + "/purchase":             `{"purchase":{"id":"` + domainsTestPurchase + `","name":"northstar.dev","status":"pending","root_status":"not_requested"}}`,
		"GET " + domainsTestPath + "/landing-page":          domainsTestSettings,
		"PUT " + domainsTestPath + "/landing-page":          domainsTestSettings,
		"POST " + domainsTestPath + "/landing-page/preview": `{"preview":{"preview_url":"https://preview.example","expires_at":"2026-12-26T12:00:00Z"}}`,
	})
}

func runDomains(t *testing.T, input string, isTerminal bool, arguments ...string) (string, string, error) {
	t.Helper()
	previous := promptIsInteractive
	promptIsInteractive = func(io.Reader) bool { return isTerminal }
	t.Cleanup(func() { promptIsInteractive = previous })
	command := newDomainsCommand()
	command.SilenceErrors, command.SilenceUsage = true, true
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	command.SetOut(stdout)
	command.SetErr(stderr)
	command.SetIn(strings.NewReader(input))
	command.SetArgs(arguments)
	runError := command.Execute()
	return stdout.String(), stderr.String(), runError
}

func domainPurchases(server *clusterParityServer) []map[string]any {
	purchases := []map[string]any{}
	for _, request := range server.seen() {
		if request.method == http.MethodPost && request.path == domainsTestPath+"/purchase" {
			purchases = append(purchases, request.body)
		}
	}
	return purchases
}

func registrantFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "registrant.yaml")
	if writeError := os.WriteFile(path, []byte(content), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	return path
}

func TestDomainsSearchCheckAndList(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/search"] = `{"query":"northstar","results":[{"name":"northstar.dev","availability":"available","currency":"EUR","price_cents":1205,"renewal_cents":1500,"is_purchasable":true},{"name":"northstar.example","availability":"unknown","currency":"","price_cents":null,"renewal_cents":null,"is_purchasable":false}]}`
	stdout, _, runError := runDomains(t, "", false, "search", "northstar")
	if runError != nil || !strings.Contains(stdout, "12.05 EUR") || strings.Contains(stdout, "0.00") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	stdout, _, runError = runDomains(t, "", false, "check", "northstar.dev")
	if runError != nil || !strings.Contains(stdout, "12.05 EUR") || !strings.Contains(stdout, "15.00 EUR") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	stdout, _, runError = runDomains(t, "", false, "list")
	if runError != nil || !strings.Contains(stdout, "bought no domains") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	server.responses["GET "+domainsTestPath+"/purchases"] = domainsTestOwned
	stdout, _, runError = runDomains(t, "", false, "list")
	if runError != nil || !strings.Contains(stdout, "northstar.dev") || !strings.Contains(stdout, "pending until 2027-01-09") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	for status, wanted := range map[int]int{http.StatusUnauthorized: exitAuth, http.StatusNotFound: exitNotFound} {
		server.statuses["GET "+domainsTestPath+"/purchases"] = status
		server.responses["GET "+domainsTestPath+"/purchases"] = `{"detail":"Not Found"}`
		if _, _, runError = runDomains(t, "", false, "list"); exitCodeFor(runError) != wanted {
			t.Fatalf("status %d answered %v", status, runError)
		}
	}
}

func TestDomainsBuyShowsThePriceAndBuysOnce(t *testing.T) {
	server := newDomainsTestServer(t)
	stdout, stderr, runError := runDomains(t, "y\nNorthstar.dev\n24.10 eur\n", true, "buy", "Northstar.dev.", "--years", "2", "--registrant", registrantFile(t, domainsTestPerson))
	if runError != nil {
		t.Fatalf("%v\n%s", runError, stderr)
	}
	for _, wanted := range []string{"24.10 EUR, charged to your organisation now", "automatic, every year, at 15.00 EUR a year, charged 30 days before it expires", "https://agreement.example", "Ada Example"} {
		if !strings.Contains(stderr, wanted) {
			t.Fatalf("missing %q in:\n%s", wanted, stderr)
		}
	}
	if !strings.Contains(stdout, "The purchase of northstar.dev was accepted. It is not registered yet.") || strings.Contains(stdout, "Bought") {
		t.Fatal(stdout)
	}
	purchases := domainPurchases(server)
	sent, _ := json.Marshal(purchases)
	if string(sent) != `[{"accept_registration_agreement":true,"name":"northstar.dev","registrant":{"city":"Stockholm","country_code":"SE","email":"ada@northstar.example","name":"Ada Example","phone":"+46.700000000","postal_code":"01122","street":"Example Street 1"},"use_as_ankra_domain":false,"years":2}]` {
		t.Fatalf("sent %s", sent)
	}
}

func TestDomainsBuySaysBoughtOnlyOnceRegistered(t *testing.T) {
	for status, wanted := range map[string]string{
		`"active"`:  "Bought northstar.dev.",
		`"pending"`: "The purchase of northstar.dev was accepted. It is not registered yet.",
		`"failed"`:  "northstar.dev was not registered.",
		`null`:      "The purchase of northstar.dev was accepted. It is not registered yet.",
	} {
		server := newDomainsTestServer(t)
		server.responses["POST "+domainsTestPath+"/purchase"] = `{"purchase":{"name":"northstar.dev","status":` + status + `}}`
		stdout, stderr, runError := runDomains(t, "", false, "buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson),
			"--accept-registration-agreement", "--confirm-domain", "northstar.dev", "--confirm-price", "12.05 EUR")
		if runError != nil || !strings.HasPrefix(stdout, wanted) {
			t.Fatalf("status %s: %v\n%s\n%s", status, runError, stdout, stderr)
		}
	}
}

func TestDomainsBuySaysItRenewsWithoutARenewalPrice(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/availability"] = strings.Replace(domainsTestOffer, `"renewal_cents":1500`, `"renewal_cents":null`, 1)
	_, stderr, _ := runDomains(t, "n\n", true, "buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson))
	if !strings.Contains(stderr, "automatic, every year; the platform gave no renewal price") {
		t.Fatal(stderr)
	}
}

func TestDomainsBuyWithoutATerminalNeedsBothConfirmations(t *testing.T) {
	complete := []string{"--accept-registration-agreement", "--confirm-domain", "northstar.dev", "--confirm-price", "12.05 EUR"}
	server := newDomainsTestServer(t)
	path := registrantFile(t, domainsTestPerson)
	if _, _, runError := runDomains(t, "", false, append([]string{"buy", "northstar.dev", "--registrant", path}, complete...)...); runError != nil {
		t.Fatal(runError)
	}
	if len(domainPurchases(server)) != 1 {
		t.Fatalf("bought %v", domainPurchases(server))
	}
	for name, testCase := range map[string]struct {
		arguments []string
		exit      int
	}{
		"no agreement":  {complete[1:], exitUsage},
		"no domain":     {[]string{complete[0], complete[3], complete[4]}, exitUsage},
		"no price":      {complete[:3], exitUsage},
		"another price": {[]string{complete[0], complete[1], complete[2], "--confirm-price", "12.00 EUR"}, exitBlocked},
		"no currency":   {[]string{complete[0], complete[1], complete[2], "--confirm-price", "12.05"}, exitBlocked},
		"another name":  {[]string{complete[0], "--confirm-domain", "northstar.com", complete[3], complete[4]}, exitBlocked},
		"no years":      {append([]string{"--years", "0"}, complete...), exitUsage},
	} {
		t.Run(name, func(t *testing.T) {
			refusing := newDomainsTestServer(t)
			_, _, runError := runDomains(t, "", false, append([]string{"buy", "northstar.dev", "--registrant", path}, testCase.arguments...)...)
			if exitCodeFor(runError) != testCase.exit || len(domainPurchases(refusing)) != 0 {
				t.Fatalf("exit %d %v; bought %v", exitCodeFor(runError), runError, domainPurchases(refusing))
			}
		})
	}
}

func TestDomainsBuyDeclined(t *testing.T) {
	path := registrantFile(t, domainsTestPerson)
	for _, input := range []string{"", "n\n", "y\nnorthstar.com\n", "y\nnorthstar.dev\ny\n", "y\nnorthstar.dev\n"} {
		server := newDomainsTestServer(t)
		_, _, runError := runDomains(t, input, true, "buy", "northstar.dev", "--registrant", path)
		if exitCodeFor(runError) != exitCancelled || len(domainPurchases(server)) != 0 {
			t.Fatalf("%q answered %v", input, runError)
		}
	}
}

func TestDomainsBuyRefusesWhatItCannotPriceOrAlreadyHas(t *testing.T) {
	path := registrantFile(t, domainsTestPerson)
	for name, responses := range map[string]map[string]string{
		"taken":            {"/availability": `{"name":"northstar.dev","is_available":false,"reason":"tld_not_offered","suggestions":[{"name":"northstar.example","is_available":true}]}`},
		"no price":         {"/availability": strings.Replace(domainsTestOffer, "1205", "null", 1)},
		"a price of zero":  {"/availability": strings.Replace(domainsTestOffer, "1205", "0", 1)},
		"no currency":      {"/availability": strings.Replace(domainsTestOffer, `"EUR"`, `""`, 1)},
		"another name":     {"/availability": strings.Replace(domainsTestOffer, "northstar.dev", "northstar.com", 1)},
		"bought already":   {"/purchases": domainsTestOwned},
		"status unknown":   {"/purchases": `{"purchases":[{"id":"x","name":"northstar.dev","status":null}],"registrations_unavailable":true}`},
		"not answered yet": {"/purchases": `{"purchases":[{"id":"x","name":"northstar.dev","status":null,"cloud_domain_id":null}],"registrations_unavailable":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			server := newDomainsTestServer(t)
			for route, response := range responses {
				server.responses["GET "+domainsTestPath+route] = response
			}
			_, _, runError := runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, "buy", "northstar.dev", "--registrant", path)
			if exitCodeFor(runError) != exitBlocked || len(domainPurchases(server)) != 0 {
				t.Fatalf("exit %d %v", exitCodeFor(runError), runError)
			}
		})
	}
}

// domainsPriceChange answers a dearer offer from the second reading on.
type domainsPriceChange struct {
	APIClient
	reads int
}

func (changing *domainsPriceChange) CheckDomainName(ctx context.Context, name string) (json.RawMessage, error) {
	changing.reads++
	if changing.reads > 1 {
		return json.RawMessage(strings.Replace(domainsTestOffer, "1205", "9900", 1)), nil
	}
	return json.RawMessage(domainsTestOffer), nil
}

func TestDomainsBuyAgainOnceTheRegistrationIsGone(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/purchases"] = `{"purchases":[{"id":"x","name":"northstar.dev","status":null,"cloud_domain_id":"dom-1"}],"registrations_unavailable":false}`
	_, stderr, runError := runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, "buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson))
	if runError != nil || len(domainPurchases(server)) != 1 {
		t.Fatalf("%v\n%s", runError, stderr)
	}
}

func TestDomainsBuyStopsWhenThePriceChanges(t *testing.T) {
	server := newDomainsTestServer(t)
	previous := apiClient
	apiClient = &domainsPriceChange{APIClient: previous}
	t.Cleanup(func() { apiClient = previous })
	_, _, runError := runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, "buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson))
	if exitCodeFor(runError) != exitBlocked || !strings.Contains(runError.Error(), "from 12.05 EUR to 99.00 EUR") || len(domainPurchases(server)) != 0 {
		t.Fatal(runError)
	}
}

func TestDomainsBuyIsSentOnceWhateverTheAnswer(t *testing.T) {
	path := registrantFile(t, domainsTestPerson)
	for status, isUnknown := range map[int]bool{http.StatusPaymentRequired: false, http.StatusForbidden: false, http.StatusUnauthorized: false, http.StatusServiceUnavailable: false,
		http.StatusBadGateway: true, http.StatusInternalServerError: true, http.StatusGatewayTimeout: true} {
		server := newDomainsTestServer(t)
		server.statuses["POST "+domainsTestPath+"/purchase"] = status
		server.responses["POST "+domainsTestPath+"/purchase"] = `{"detail":"Try again in a moment.","reason":"x"}`
		_, _, runError := runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, "buy", "northstar.dev", "--registrant", path)
		var unknown *client.DomainPurchaseOutcomeUnknownError
		if runError == nil || errors.As(runError, &unknown) != isUnknown || strings.Contains(runError.Error(), "Do not run this again yet") != isUnknown {
			t.Fatalf("status %d answered %v", status, runError)
		}
		if len(domainPurchases(server)) != 1 {
			t.Fatalf("status %d sent %d purchases", status, len(domainPurchases(server)))
		}
	}
}

func TestDomainPurchaseThatLosesItsAnswerIsUnknown(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		connection, _, hijackError := writer.(http.Hijacker).Hijack()
		if hijackError == nil {
			_ = connection.Close()
		}
	}))
	defer server.Close()
	_, purchaseError := client.New("token", server.URL).PurchaseDomain(context.Background(), client.DomainPurchaseRequest{Name: "northstar.dev"})
	var unknown *client.DomainPurchaseOutcomeUnknownError
	if !errors.As(purchaseError, &unknown) || requests.Load() != 1 {
		t.Fatalf("%d requests answered %v", requests.Load(), purchaseError)
	}
}

func TestDomainsBuyKeepsTheIdentificationNumberPrivate(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/availability"] = strings.Replace(domainsTestOffer, `number":false`, `number":true`, 1)
	flags := []string{"buy", "northstar.dev", "--accept-registration-agreement", "--confirm-domain", "northstar.dev", "--confirm-price", "12.05 EUR", "--registrant"}
	if _, _, runError := runDomains(t, "", false, append(flags, registrantFile(t, domainsTestPerson))...); exitCodeFor(runError) != exitUsage {
		t.Fatalf("a missing number answered %v", runError)
	}
	stdout, stderr, runError := runDomains(t, domainsTestNumber+"\n", false, append(flags, registrantFile(t, domainsTestPerson), "--identification-number-stdin")...)
	if runError != nil {
		t.Fatal(runError)
	}
	registrant, _ := domainPurchases(server)[0]["registrant"].(map[string]any)
	if registrant["identification_number"] != domainsTestNumber || strings.Contains(stdout+stderr, domainsTestNumber) {
		t.Fatalf("sent %v, printed\n%s%s", registrant, stdout, stderr)
	}
}

func TestDomainRegistrantFileRefusals(t *testing.T) {
	server := newDomainsTestServer(t)
	for name, content := range map[string]string{
		"unknown key":    domainsTestPerson + "personal_number: " + domainsTestNumber + "\n",
		"missing email":  strings.Replace(domainsTestPerson, "email: ada@northstar.example\n", "", 1),
		"not a mapping":  domainsTestNumber,
		"a list":         domainsTestPerson + "identification_number: [" + domainsTestNumber + "]\n",
		"named twice":    domainsTestPerson + "city: " + domainsTestNumber + "\n",
		"empty":          "",
		"unreadable":     "name: \"" + domainsTestNumber,
		"empty postcode": strings.Replace(domainsTestPerson, "01122", "null", 1),
	} {
		_, stderr, runError := runDomains(t, "", true, "buy", "northstar.dev", "--registrant", registrantFile(t, content))
		if exitCodeFor(runError) != exitUsage || strings.Contains(runError.Error()+stderr, domainsTestNumber) {
			t.Errorf("%s answered %v", name, runError)
		}
	}
	if _, _, runError := runDomains(t, "", true, "buy", "northstar.dev"); exitCodeFor(runError) != exitUsage {
		t.Errorf("no file answered %v", runError)
	}
	if len(server.seen()) != 0 {
		t.Fatalf("sent %+v", server.seen())
	}
}

func TestDomainsSetAndResend(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/purchases"] = domainsTestOwned
	updatePath := domainsTestPath + "/purchases/" + domainsTestPurchase
	server.responses["PATCH "+updatePath] = `{"purchase":{"name":"northstar.dev","status":"active","landing_page":true,"landing_mode":"pages","landing_page_preview_url":"https://preview.example"}}`
	stdout, _, runError := runDomains(t, "", false, "set", "northstar.dev", "--landing-page", "on", "--mode", "default", "--pages-site", "launch")
	if runError != nil || !strings.Contains(stdout, "https://preview.example") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	requests := server.seen()
	if sent, _ := json.Marshal(requests[len(requests)-1].body); string(sent) != `{"landing_mode":null,"landing_page":true,"landing_pages_site":"launch"}` {
		t.Fatalf("sent %s", sent)
	}
	for _, arguments := range [][]string{{"set", "northstar.dev"}, {"set", "northstar.dev", "--landing-page", "maybe"}} {
		if _, _, runError = runDomains(t, "", false, arguments...); exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v answered %v", arguments, runError)
		}
	}
	if _, _, runError = runDomains(t, "", false, "resend-verification", "other.dev"); exitCodeFor(runError) != exitNotFound {
		t.Fatal(runError)
	}
	server.responses["GET "+domainsTestPath+"/purchases"] = strings.Replace(domainsTestOwned, "dom/1", "dom-1", 1)
	resendPath := "POST " + domainsTestPath + "/dom-1/verification-email"
	server.responses[resendPath] = `{"domain":{"id":"dom-1","name":"northstar.dev","status":"active","registrant_verification":{"status":"pending","deadline":null}}}`
	stdout, _, runError = runDomains(t, "", false, "resend-verification", domainsTestPurchase)
	if runError != nil || !strings.Contains(stdout, "Sent the verification email for northstar.dev again") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	server.statuses[resendPath] = http.StatusTooManyRequests
	server.responses[resendPath] = `{"detail":"A verification email was sent less than 10 minutes ago. Try again later.","reason":"verification_email_recently_sent"}`
	if _, _, runError = runDomains(t, "", false, "resend-verification", "northstar.dev"); runError == nil || !strings.Contains(runError.Error(), "less than 10 minutes ago") {
		t.Fatal(runError)
	}
	server.responses["GET "+domainsTestPath+"/purchases"] = `{"purchases":[{"id":"a","name":"northstar.dev","cloud_domain_id":null},{"id":"b","name":"northstar.dev"}]}`
	if _, _, runError = runDomains(t, "", false, "resend-verification", "a"); exitCodeFor(runError) != exitBlocked || !strings.Contains(runError.Error(), "not known yet") {
		t.Fatal(runError)
	}
	if _, _, runError = runDomains(t, "", false, "resend-verification", "northstar.dev"); exitCodeFor(runError) != exitUsage {
		t.Fatal(runError)
	}
}

func TestDomainsLandingPage(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/purchases"] = domainsTestOwned
	stdout, _, runError := runDomains(t, "", false, "landing-page", "get")
	if runError != nil || !strings.Contains(stdout, "Contact (https://northstar.example)") || !strings.Contains(stdout, "image/png") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	if _, _, runError = runDomains(t, "", false, "landing-page", "set", "--headline", "Hello", "--accent", ""); runError != nil {
		t.Fatal(runError)
	}
	requests := server.seen()
	if sent, _ := json.Marshal(requests[len(requests)-1].body); string(sent) != `{"accent":null,"buttons":[{"label":"Contact","url":"https://northstar.example"}],"headline":"Hello","mode":"custom","pages_site":null,"paragraph":"","powered_by_ankra":false}` {
		t.Fatalf("sent %s", sent)
	}
	for _, arguments := range [][]string{{"set"}, {"set", "--button", "Contact"}, {"set", "--button", "Contact=http://northstar.example"}} {
		if _, _, runError = runDomains(t, "", false, append([]string{"landing-page"}, arguments...)...); exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v answered %v", arguments, runError)
		}
	}
	stdout, _, runError = runDomains(t, "", false, "landing-page", "preview", "northstar.dev")
	requests = server.seen()
	if runError != nil || !strings.Contains(stdout, "https://preview.example") || len(requests[len(requests)-1].body) != 1 {
		t.Fatalf("%v %v\n%s", runError, requests[len(requests)-1].body, stdout)
	}
	if _, _, runError = runDomains(t, "", false, "landing-page", "preview", "northstar.dev", "--clear-buttons"); runError != nil {
		t.Fatal(runError)
	}
	requests = server.seen()
	draft, _ := requests[len(requests)-1].body["settings"].(map[string]any)
	if buttons, isList := draft["buttons"].([]any); !isList || len(buttons) != 0 || draft["mode"] != "custom" {
		t.Fatalf("previewed %v", draft)
	}
}

func TestDomainsLandingPageLogo(t *testing.T) {
	stored, contentType, deletes := []byte("placeholder image"), "", 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != domainsTestPath+"/landing-page/logo" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		switch request.Method {
		case http.MethodGet:
			_, _ = writer.Write(stored)
			return
		case http.MethodPut:
			contentType = request.Header.Get("Content-Type")
			stored, _ = io.ReadAll(request.Body)
		case http.MethodDelete:
			deletes++
		}
		_, _ = writer.Write([]byte(domainsTestSettings))
	}))
	t.Cleanup(server.Close)
	previous := apiClient
	apiClient = client.New("token", server.URL)
	t.Cleanup(func() { apiClient = previous })

	directory := t.TempDir()
	for name, size := range map[string]int{"logo.svg": 5, "large.png": domainLandingLogoLimit + 1, "empty.webp": 0, "logo.gif": 5} {
		if writeError := os.WriteFile(filepath.Join(directory, name), bytes.Repeat([]byte("a"), size), 0o600); writeError != nil {
			t.Fatal(writeError)
		}
	}
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "set", filepath.Join(directory, "logo.svg")); runError != nil || contentType != "image/svg+xml" || string(stored) != "aaaaa" {
		t.Fatalf("%v %s %s", runError, contentType, stored)
	}
	for _, name := range []string{"large.png", "empty.webp", "logo.gif", "missing.png"} {
		if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "set", filepath.Join(directory, name)); exitCodeFor(runError) != exitUsage {
			t.Fatalf("%s answered %v", name, runError)
		}
	}
	target := filepath.Join(directory, "copy.svg")
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "download", target); runError != nil {
		t.Fatal(runError)
	}
	if content, _ := os.ReadFile(target); string(content) != "aaaaa" {
		t.Fatalf("wrote %q", content)
	}
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "download", target); exitCodeFor(runError) != exitUsage {
		t.Fatalf("a second download answered %v", runError)
	}
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "delete"); exitCodeFor(runError) != exitUsage || deletes != 0 {
		t.Fatalf("%d deletes, %v", deletes, runError)
	}
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "delete", "--yes"); runError != nil || deletes != 1 {
		t.Fatalf("%d deletes, %v", deletes, runError)
	}
}

func TestDomainWritesWithoutAReadableAnswerAreNotFailures(t *testing.T) {
	logo := filepath.Join(t.TempDir(), "logo.svg")
	if writeError := os.WriteFile(logo, []byte("aaaaa"), 0o600); writeError != nil {
		t.Fatal(writeError)
	}
	for _, testCase := range []struct {
		route     string
		check     string
		arguments []string
	}{
		{"PATCH " + domainsTestPath + "/purchases/" + domainsTestPurchase, "'ankra domains list'", []string{"set", "northstar.dev", "--landing-page", "off"}},
		{"POST " + domainsTestPath + "/dom-1/verification-email", "'ankra domains list'", []string{"resend-verification", "northstar.dev"}},
		{"PUT " + domainsTestPath + "/landing-page", "'ankra domains landing-page get'", []string{"landing-page", "set", "--headline", "Hello"}},
		{"DELETE " + domainsTestPath + "/landing-page/logo", "'ankra domains landing-page get'", []string{"landing-page", "logo", "delete", "--yes"}},
	} {
		server := newDomainsTestServer(t)
		server.responses["GET "+domainsTestPath+"/purchases"] = strings.Replace(domainsTestOwned, "dom/1", "dom-1", 1)
		for answer, status := range map[string]int{"": http.StatusOK, `{}`: http.StatusOK, `{"detail":"It could not be reached just now."}`: http.StatusBadGateway} {
			server.responses[testCase.route], server.statuses[testCase.route] = answer, status
			stdout, _, runError := runDomains(t, "", false, testCase.arguments...)
			if exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "may or may not have been done") || !strings.Contains(runError.Error(), testCase.check) || stdout != "" {
				t.Fatalf("%v with %d %q: %v %s", testCase.arguments, status, answer, runError, stdout)
			}
		}
		server.responses[testCase.route], server.statuses[testCase.route] = `{"detail":"Try again later."}`, http.StatusServiceUnavailable
		if _, _, runError := runDomains(t, "", false, testCase.arguments...); runError == nil || strings.Contains(runError.Error(), "may or may not") {
			t.Fatalf("%v: a refusal is a known outcome: %v", testCase.arguments, runError)
		}
	}
	previous := apiClient
	unreadable := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { _, _ = writer.Write([]byte("<html>")) }))
	t.Cleanup(func() { unreadable.Close(); apiClient = previous })
	apiClient = client.New("token", unreadable.URL)
	if _, _, runError := runDomains(t, "", false, "landing-page", "logo", "set", logo); runError == nil || !strings.Contains(runError.Error(), "may or may not have been done") {
		t.Fatalf("an unreadable answer to a logo: %v", runError)
	}
}

func TestDomainPurchaseAnsweredWithoutADomainIsUnknown(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["POST "+domainsTestPath+"/purchase"] = `{}`
	stdout, _, runError := runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, "buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson))
	if runError == nil || !strings.Contains(runError.Error(), "Do not run this again yet") || stdout != "" {
		t.Fatalf("%v %s", runError, stdout)
	}
}

func TestDomainReadsInPartAreNotADefiniteNo(t *testing.T) {
	server := newDomainsTestServer(t)
	server.responses["GET "+domainsTestPath+"/search"] = `{"results":[{"name":"northstar.example","availability":"unknown","is_purchasable":false}]}`
	stdout, _, runError := runDomains(t, "", false, "search", "northstar")
	if runError != nil || !strings.Contains(stdout, "not known") {
		t.Fatalf("a registry that could not be asked read as no: %v\n%s", runError, stdout)
	}
	server.responses["GET "+domainsTestPath+"/availability"] = `{"name":"northstar.dev","is_available":true,"currency":"EUR","price_cents":1205,"renewal_cents":0,"requires_identification_number":null}`
	stdout, _, runError = runDomains(t, "", false, "check", "northstar.dev")
	if runError != nil || strings.Contains(stdout, "0.00") || !strings.Contains(stdout, "identification number is not known") {
		t.Fatalf("%v\n%s", runError, stdout)
	}
	server.responses["GET "+domainsTestPath+"/availability"] = `{}`
	if stdout, _, runError = runDomains(t, "", false, "check", "northstar.dev"); runError == nil {
		t.Fatalf("an answer that says nothing read as no: %s", stdout)
	}

	server.responses["GET "+domainsTestPath+"/purchases"] = `{}`
	for _, arguments := range [][]string{{"list"}, {"set", "northstar.dev", "--landing-page", "off"},
		{"buy", "northstar.dev", "--registrant", registrantFile(t, domainsTestPerson)}} {
		if stdout, _, runError = runDomains(t, "y\nnorthstar.dev\n12.05 EUR\n", true, arguments...); exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "does not list") {
			t.Fatalf("%v: an unread list read as none: %v %s", arguments, runError, stdout)
		}
	}
	if len(domainPurchases(server)) != 0 {
		t.Fatal("bought without knowing what the organisation has")
	}
	full := strings.TrimSuffix(strings.Repeat(`{"id":"x","name":"other.dev"},`, purchasedDomainListLimit), ",")
	server.responses["GET "+domainsTestPath+"/purchases"] = `{"purchases":[` + full + `]}`
	if _, _, runError = runDomains(t, "", false, "set", "northstar.dev", "--landing-page", "off"); exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "older ones are not listed") {
		t.Fatalf("a list that was cut off read as none: %v", runError)
	}
	if stdout, _, runError = runDomains(t, "", false, "list"); runError != nil || !strings.Contains(stdout, "newest 200") {
		t.Fatalf("a list that was cut off read as whole: %v", runError)
	}

	server.responses["GET "+domainsTestPath+"/landing-page"] = `{}`
	if _, _, runError = runDomains(t, "", false, "landing-page", "set", "--headline", "Hello"); runError == nil {
		t.Fatal("settings that were not read were replaced")
	}
	for _, request := range server.seen() {
		if request.method == http.MethodPut {
			t.Fatalf("wrote over settings that were not read: %+v", request)
		}
	}
}
