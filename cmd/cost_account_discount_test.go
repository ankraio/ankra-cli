package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"ankra/internal/client"
)

const (
	hetznerAccountID = "0b6c8a52-1d2e-4f3a-9b1c-000000000001"
	upcloudAccountID = "0b6c8a52-1d2e-4f3a-9b1c-000000000002"
	twinAccountID    = "0b6c8a52-1d2e-4f3a-9b1c-000000000003"
	ankraCloudID     = "0b6c8a52-1d2e-4f3a-9b1c-000000000004"
)

// accountSettingsJSON is the settings read of a platform with per-account
// discounts (ankra-pmyd49): Hetzner states 20, UpCloud states none, the
// Ankra Cloud account is listed under the provider's name, and two clusters
// are priced through no account.
const accountSettingsJSON = `{"effective_discount_pct":5,"currency":"eur","include_network_egress_estimate":false,` +
	`"analysed_cluster_limit":8,"display_currency":"eur","fx_rates":{"eur":1},"account_discounts":[` +
	`{"credential_id":"` + hetznerAccountID + `","credential_name":"hetzner main","provider":"hetzner","cluster_count":3,` +
	`"discount_pct":20,"applied_discount_pct":20,"source":"account"},` +
	`{"credential_id":"` + upcloudAccountID + `","credential_name":"upcloud-prod","provider":"upcloud","cluster_count":1,` +
	`"discount_pct":null,"applied_discount_pct":0,"source":"list_price"},` +
	`{"credential_id":"` + ankraCloudID + `","credential_name":"Ankra Cloud","provider":"ankracloud","cluster_count":0,` +
	`"discount_pct":7.25,"applied_discount_pct":7.25,"source":"account"}` +
	`],"everything_else_cluster_count":2}`

// accountSettingsServer answers the settings read with read and records
// every settings write's raw body.
type accountSettingsServer struct {
	mutex sync.Mutex
	read  string
	puts  []map[string]json.RawMessage
}

func newAccountSettingsServer(t *testing.T, read string) (*accountSettingsServer, *client.Client) {
	t.Helper()
	recorder := &accountSettingsServer{read: read}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.Method + " " + request.URL.Path {
		case "GET /api/v1/org/cloud-cost/settings":
			recorder.mutex.Lock()
			body := recorder.read
			recorder.mutex.Unlock()
			_, _ = writer.Write([]byte(body))
		case "PUT /api/v1/org/cloud-cost/settings":
			raw, _ := io.ReadAll(request.Body)
			body := map[string]json.RawMessage{}
			if decodeError := json.Unmarshal(raw, &body); decodeError != nil {
				t.Errorf("the settings write is not a JSON object: %v: %s", decodeError, raw)
			}
			recorder.mutex.Lock()
			recorder.puts = append(recorder.puts, body)
			recorder.mutex.Unlock()
			// The route answers the stored settings with the accounts as they
			// now stand; the fixture's read stands in for them.
			_, _ = writer.Write([]byte(read))
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return recorder, client.New("test-token", server.URL)
}

func (recorder *accountSettingsServer) writes() []map[string]json.RawMessage {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]map[string]json.RawMessage{}, recorder.puts...)
}

type sentAccountDiscount struct {
	CredentialID string           `json:"credential_id"`
	DiscountPct  *json.RawMessage `json:"discount_pct"`
}

func sentAccountDiscounts(t *testing.T, write map[string]json.RawMessage) []sentAccountDiscount {
	t.Helper()
	raw, present := write["account_discounts"]
	if !present {
		t.Fatalf("the write carries no account_discounts: %v", write)
	}
	var entries []map[string]json.RawMessage
	if decodeError := json.Unmarshal(raw, &entries); decodeError != nil {
		t.Fatalf("account_discounts is not a list of objects: %v: %s", decodeError, raw)
	}
	sent := make([]sentAccountDiscount, 0, len(entries))
	for _, entry := range entries {
		discount, hasDiscount := entry["discount_pct"]
		if !hasDiscount || len(entry) != 2 {
			t.Fatalf("each entry carries exactly credential_id and discount_pct (null clears): %s", raw)
		}
		var credentialID string
		_ = json.Unmarshal(entry["credential_id"], &credentialID)
		sent = append(sent, sentAccountDiscount{CredentialID: credentialID, DiscountPct: &discount})
	}
	return sent
}

func TestCostSettingsGetListsEveryAccountThenEverythingElse(t *testing.T) {
	_, realClient := newAccountSettingsServer(t, accountSettingsJSON)
	output, executeError := runCostSettingsAgainst(t, realClient, "cost", "settings", "get")
	if executeError != nil {
		t.Fatalf("cost settings get failed: %v", executeError)
	}
	lines := strings.Split(output, "\n")
	expectedRows := [][]string{
		{"hetzner main (Hetzner Cloud)", "20%", "3 clusters"},
		{"upcloud-prod (UpCloud)", "none set: list price", "1 cluster"},
		{"Ankra Cloud", "7.25%", "0 clusters"},
		{"Everything else", "5%", "2 clusters priced through no provider account"},
	}
	for _, row := range expectedRows {
		found := false
		for _, line := range lines {
			if strings.HasPrefix(line, "  "+row[0]) && strings.Contains(line, row[1]) && strings.HasSuffix(strings.TrimRight(line, " "), row[2]) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("no row %q:\n%s", row, output)
		}
	}
	if strings.Contains(output, "Ankra Cloud (Ankra Cloud)") {
		t.Fatalf("the Ankra Cloud account is named once:\n%s", output)
	}
	if !strings.Contains(output, "Discounts off list price (a cluster carries the discount of the cloud provider account it is priced through):") {
		t.Fatalf("the list says what a cluster carries:\n%s", output)
	}
	// The columns line up: every row's discount starts at the same offset.
	offsets := map[int]bool{}
	for _, row := range expectedRows {
		for _, line := range lines {
			if strings.HasPrefix(line, "  "+row[0]) {
				offsets[strings.Index(line, row[1])] = true
			}
		}
	}
	if len(offsets) != 1 {
		t.Fatalf("the discount column is not aligned:\n%s", output)
	}
}

func TestCostSettingsSetStatesAndClearsAccountsByNameOrID(t *testing.T) {
	recorder, realClient := newAccountSettingsServer(t, accountSettingsJSON)
	_, executeError := runCostSettingsAgainst(t, realClient, "cost", "settings", "set",
		"--account-discount", "Hetzner Main=12.5", "--account-discount", upcloudAccountID+"=7.25%")
	if executeError != nil {
		t.Fatalf("cost settings set --account-discount failed: %v", executeError)
	}
	_, executeError = runCostSettingsAgainst(t, realClient, "cost", "settings", "set",
		"--account-discount", "hetzner main=none", "--account-discount", "upcloud-prod=None")
	if executeError != nil {
		t.Fatalf("clearing with none (any case) failed: %v", executeError)
	}
	writes := recorder.writes()
	if len(writes) != 2 {
		t.Fatalf("two writes expected, got %d", len(writes))
	}
	stated := sentAccountDiscounts(t, writes[0])
	if len(stated) != 2 || stated[0].CredentialID != hetznerAccountID || string(*stated[0].DiscountPct) != "12.5" ||
		stated[1].CredentialID != upcloudAccountID || string(*stated[1].DiscountPct) != "7.25" {
		t.Fatalf("a name (any case) and an id resolve to the accounts' ids with their figures: %+v", writes[0])
	}
	if string(writes[0]["effective_discount_pct"]) != "5" || string(writes[0]["currency"]) != `"eur"` {
		t.Fatalf("the other settings are restated as read: %v", writes[0])
	}
	cleared := sentAccountDiscounts(t, writes[1])
	if len(cleared) != 2 || string(*cleared[0].DiscountPct) != "null" || string(*cleared[1].DiscountPct) != "null" {
		t.Fatalf("none clears the account (null): %v", writes[1])
	}
}

// The route keeps every account a write does not name, so a write that
// changes something else must not restate the accounts a read listed: a
// restatement could put back a figure someone changed in between.
func TestCostSettingsSetWithoutAccountDiscountSendsNoAccounts(t *testing.T) {
	recorder, realClient := newAccountSettingsServer(t, accountSettingsJSON)
	output, executeError := runCostSettingsAgainst(t, realClient, "cost", "settings", "set", "--discount", "6")
	if executeError != nil {
		t.Fatalf("cost settings set --discount failed: %v", executeError)
	}
	writes := recorder.writes()
	if _, present := writes[0]["account_discounts"]; present {
		t.Fatalf("--discount alone must not send account_discounts: %v", writes[0])
	}
	if _, present := writes[0]["everything_else_cluster_count"]; present {
		t.Fatalf("the read-only cluster count is never sent: %v", writes[0])
	}
	if string(writes[0]["effective_discount_pct"]) != "6" {
		t.Fatalf("--discount sets the Everything else figure: %v", writes[0])
	}
	if !strings.Contains(output, "Cost settings updated.") || !strings.Contains(output, "hetzner main (Hetzner Cloud)") {
		t.Fatalf("the saved settings list the accounts:\n%s", output)
	}
}

func TestCostSettingsSetRefusesAnAccountDiscountItCannotPlace(t *testing.T) {
	twinRead := strings.Replace(accountSettingsJSON, `],"everything_else_cluster_count"`,
		`,{"credential_id":"`+twinAccountID+`","credential_name":"HETZNER MAIN","provider":"hetzner","cluster_count":1,`+
			`"discount_pct":null,"applied_discount_pct":0,"source":"list_price"}],"everything_else_cluster_count"`, 1)
	cases := []struct {
		name     string
		read     string
		args     []string
		exitCode int
		says     string
	}{
		{"no equals sign", accountSettingsJSON, []string{"--account-discount", "hetzner main 20"}, exitUsage, `"<account>=<percent>"`},
		{"no account", accountSettingsJSON, []string{"--account-discount", "=20"}, exitUsage, "names no account"},
		{"no percent", accountSettingsJSON, []string{"--account-discount", "upcloud-prod="}, exitUsage,
			`gives no percent; give one, such as "upcloud-prod=20", or "upcloud-prod=none" to clear it`},
		{"over 100", accountSettingsJSON, []string{"--account-discount", "hetzner main=140"}, exitUsage, "between 0 and 100"},
		{"negative", accountSettingsJSON, []string{"--account-discount", "hetzner main=-1"}, exitUsage, "between 0 and 100"},
		{"not a number", accountSettingsJSON, []string{"--account-discount", "hetzner main=twenty"}, exitUsage, "between 0 and 100"},
		{"not a number", accountSettingsJSON, []string{"--account-discount", "hetzner main=NaN"}, exitUsage, "between 0 and 100"},
		{"unknown account", accountSettingsJSON, []string{"--account-discount", "aws-prod=10"}, exitNotFound,
			`no cloud provider account is named "aws-prod"; the accounts are: hetzner main (Hetzner Cloud), upcloud-prod (UpCloud), Ankra Cloud`},
		{"named twice", accountSettingsJSON, []string{"--account-discount", "hetzner main=10", "--account-discount", hetznerAccountID + "=12"},
			exitUsage, "names hetzner main (Hetzner Cloud) twice"},
		{"a name two accounts share", twinRead, []string{"--account-discount", "hetzner main=10"}, exitUsage,
			"2 provider accounts are named \"hetzner main\"; name the one you mean by its id: " + hetznerAccountID + " (Hetzner Cloud), " + twinAccountID},
		{"no accounts", `{"effective_discount_pct":5,"currency":"eur","include_network_egress_estimate":false,"account_discounts":[],"everything_else_cluster_count":4}`,
			[]string{"--account-discount", "hetzner main=10"}, exitNotFound, "priced through no provider account, so --discount (Everything else)"},
		{"accounts unread", `{"effective_discount_pct":5,"currency":"eur","include_network_egress_estimate":false,"account_discounts":null,"everything_else_cluster_count":null}`,
			[]string{"--account-discount", "hetzner main=10"}, exitError, "did not list the provider accounts"},
	}
	for _, testCase := range cases {
		recorder, realClient := newAccountSettingsServer(t, testCase.read)
		args := append([]string{"cost", "settings", "set"}, testCase.args...)
		_, executeError := runCostSettingsAgainst(t, realClient, args...)
		if executeError == nil {
			t.Fatalf("%s: expected a refusal", testCase.name)
		}
		if code := exitCodeFor(executeError); code != testCase.exitCode {
			t.Fatalf("%s: exit code %d, want %d (%v)", testCase.name, code, testCase.exitCode, executeError)
		}
		if !strings.Contains(executeError.Error(), testCase.says) {
			t.Fatalf("%s: the refusal does not say %q: %v", testCase.name, testCase.says, executeError)
		}
		if len(recorder.writes()) != 0 {
			t.Fatalf("%s: nothing is written on a refusal, got %v", testCase.name, recorder.writes())
		}
	}
}

func TestCostSettingsGetWithoutAccountsSaysTheOneDiscountCoversEveryCluster(t *testing.T) {
	_, realClient := newAccountSettingsServer(t,
		`{"effective_discount_pct":12.5,"currency":"usd","include_network_egress_estimate":false,"account_discounts":null,"everything_else_cluster_count":null}`)
	output, executeError := runCostSettingsAgainst(t, realClient, "cost", "settings", "get")
	if executeError != nil {
		t.Fatalf("cost settings get failed: %v", executeError)
	}
	if !strings.Contains(output, "Discount off list price: 12.5% on every cluster's figures") || strings.Contains(output, "Everything else") {
		t.Fatalf("unread accounts leave one discount on every cluster:\n%s", output)
	}
}

func TestCostClusterSaysWhichAccountItsDiscountWasSetFor(t *testing.T) {
	name := "hetzner main"
	id := hetznerAccountID
	ankraCloud := "Ankra Cloud"
	cases := []struct {
		account *client.ClusterDiscountAccount
		says    string
	}{
		{&client.ClusterDiscountAccount{CredentialID: &id, CredentialName: &name, Provider: "hetzner"},
			`20% discount applied, set for the Hetzner Cloud account "hetzner main"`},
		{&client.ClusterDiscountAccount{Provider: "hetzner", CredentialOutsideProjects: true},
			"20% discount applied, set for a Hetzner Cloud account ·"},
		{&client.ClusterDiscountAccount{CredentialID: &id, CredentialName: &ankraCloud, Provider: "ankracloud"},
			"20% discount applied, set for the Ankra Cloud account ·"},
		{nil, "20% discount applied ·"},
	}
	for _, testCase := range cases {
		cost := &client.ClusterCost{
			HasData: true,
			Summary: &client.ClusterCostSummary{Provider: "hetzner", Currency: "eur", TotalNodeCount: 1, PricedNodeCount: 1,
				ConfidenceLevel: "high", SnapshotAt: "2026-12-03T13:00:00", AppliedDiscountPct: 20},
			Trend:           []client.CostTrendPoint{},
			Namespaces:      []client.NamespaceCost{},
			DiscountAccount: testCase.account,
		}
		output, executeError := runCostCommand(t, &costMock{clusterCost: cost}, "cost", "cluster", costClusterID)
		if executeError != nil {
			t.Fatalf("cost cluster failed: %v", executeError)
		}
		if !strings.Contains(output, testCase.says) {
			t.Fatalf("the rate line lacks %q:\n%s", testCase.says, output)
		}
		if testCase.account != nil && testCase.account.CredentialOutsideProjects && strings.Contains(output, "hetzner main") {
			t.Fatalf("an account outside the reader's projects is never named:\n%s", output)
		}
	}
}

// A name carrying hidden characters is shown without them (costAccountLabel),
// so the name a person copies from the listing must resolve; and an account
// that only looks like another once they are stripped is refused with both
// ids rather than picked.
func TestCostSettingsSetMatchesTheNameTheListingShows(t *testing.T) {
	hiddenRead := strings.Replace(accountSettingsJSON, `"credential_name":"upcloud-prod"`, `"credential_name":"upcloud\u200b-prod"`, 1)
	recorder, realClient := newAccountSettingsServer(t, hiddenRead)
	output, executeError := runCostSettingsAgainst(t, realClient, "cost", "settings", "get")
	if executeError != nil || !strings.Contains(output, "  upcloud-prod (UpCloud)") {
		t.Fatalf("the listing shows the name without its hidden character (%v):\n%s", executeError, output)
	}
	if _, executeError = runCostSettingsAgainst(t, realClient, "cost", "settings", "set", "--account-discount", "upcloud-prod=9"); executeError != nil {
		t.Fatalf("the name the listing shows must resolve: %v", executeError)
	}
	if sent := sentAccountDiscounts(t, recorder.writes()[0]); len(sent) != 1 || sent[0].CredentialID != upcloudAccountID {
		t.Fatalf("the shown name resolves to its account: %v", recorder.writes()[0])
	}

	lookalikeRead := strings.Replace(accountSettingsJSON, `],"everything_else_cluster_count"`,
		`,{"credential_id":"`+twinAccountID+`","credential_name":"hetzner\u200b main","provider":"hetzner","cluster_count":1,`+
			`"discount_pct":null,"applied_discount_pct":0,"source":"list_price"}],"everything_else_cluster_count"`, 1)
	lookalikeRecorder, lookalikeClient := newAccountSettingsServer(t, lookalikeRead)
	_, executeError = runCostSettingsAgainst(t, lookalikeClient, "cost", "settings", "set", "--account-discount", "hetzner main=10")
	if executeError == nil || exitCodeFor(executeError) != exitUsage || !strings.Contains(executeError.Error(), twinAccountID) {
		t.Fatalf("a lookalike name is refused with both ids, got %v", executeError)
	}
	if len(lookalikeRecorder.writes()) != 0 {
		t.Fatalf("nothing is written for a name two accounts read as: %v", lookalikeRecorder.writes())
	}
}
