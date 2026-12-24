package client

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetCostSettings_ReadsEachAccountsDiscountAndTellsUnreadFromNone(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"effective_discount_pct":5,"currency":"eur","include_network_egress_estimate":false,` +
			`"account_discounts":[{"credential_id":"c1","credential_name":"hetzner main","provider":"hetzner","cluster_count":3,` +
			`"discount_pct":20,"applied_discount_pct":20,"source":"account"},{"credential_id":"c2","credential_name":"upcloud-prod",` +
			`"provider":"upcloud","cluster_count":1,"discount_pct":null,"applied_discount_pct":0,"source":"list_price"}],` +
			`"everything_else_cluster_count":2}`))
	}
	settings, err := newTestClient(t, handler).GetCostSettings()
	if err != nil {
		t.Fatalf("GetCostSettings: %v", err)
	}
	if len(settings.AccountDiscounts) != 2 || settings.EverythingElseClusterCount == nil || *settings.EverythingElseClusterCount != 2 {
		t.Fatalf("the accounts did not decode: %+v", settings)
	}
	hetzner, upcloud := settings.AccountDiscounts[0], settings.AccountDiscounts[1]
	if hetzner.CredentialID != "c1" || hetzner.CredentialName != "hetzner main" || hetzner.Provider != "hetzner" ||
		hetzner.ClusterCount != 3 || hetzner.DiscountPct == nil || *hetzner.DiscountPct != 20 || hetzner.Source != CostDiscountSourceAccount {
		t.Fatalf("an account with a figure did not decode: %+v", hetzner)
	}
	if upcloud.DiscountPct != nil || upcloud.AppliedDiscountPct != 0 || upcloud.Source != CostDiscountSourceListPrice {
		t.Fatalf("an account with no figure reads as nil, at list price: %+v", upcloud)
	}

	for _, document := range []string{
		`{"effective_discount_pct":5,"currency":"eur","account_discounts":null,"everything_else_cluster_count":null}`,
		`{"effective_discount_pct":5,"currency":"eur"}`,
	} {
		body := document
		unread, err := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }).GetCostSettings()
		if err != nil {
			t.Fatalf("GetCostSettings: %v", err)
		}
		if unread.AccountDiscounts != nil || unread.EverythingElseClusterCount != nil {
			t.Fatalf("unread or absent accounts must read as nil, not as no accounts: %+v", unread)
		}
	}

	none, err := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"effective_discount_pct":5,"currency":"eur","account_discounts":[],"everything_else_cluster_count":4}`))
	}).GetCostSettings()
	if err != nil {
		t.Fatalf("GetCostSettings: %v", err)
	}
	if none.AccountDiscounts == nil || len(none.AccountDiscounts) != 0 {
		t.Fatalf("an organisation with no provider account reads as an empty list, not nil: %+v", none)
	}
}

// account_discounts goes out only for changes: the route keeps the accounts a
// body does not name, so the accounts a read listed must never be restated.
func TestUpdateCostSettings_SendsAccountDiscountsOnlyForChanges(t *testing.T) {
	twenty := 20.0
	testClient, body := capturePutBody(t)
	if _, err := testClient.UpdateCostSettings(CostSettings{Currency: "eur", EffectiveDiscountPct: 5,
		AccountDiscounts: []CostAccountDiscount{{CredentialID: "c1", DiscountPct: &twenty}}}); err != nil {
		t.Fatalf("UpdateCostSettings: %v", err)
	}
	if _, present := (*body)["account_discounts"]; present || len(*body) != 3 {
		t.Fatalf("the accounts a read listed are not restated: %v", *body)
	}

	testClient, body = capturePutBody(t)
	if _, err := testClient.UpdateCostSettings(CostSettings{Currency: "eur", EffectiveDiscountPct: 5,
		AccountDiscountChanges: []AccountDiscountChange{{CredentialID: "c1", DiscountPct: &twenty}, {CredentialID: "c2"}}}); err != nil {
		t.Fatalf("UpdateCostSettings: %v", err)
	}
	var sent []map[string]json.RawMessage
	if err := json.Unmarshal((*body)["account_discounts"], &sent); err != nil {
		t.Fatalf("account_discounts is not a list: %v: %v", err, *body)
	}
	if len(sent) != 2 || string(sent[0]["credential_id"]) != `"c1"` || string(sent[0]["discount_pct"]) != "20" ||
		string(sent[1]["credential_id"]) != `"c2"` || string(sent[1]["discount_pct"]) != "null" {
		t.Fatalf("a stated figure is sent as the number and a cleared one as null: %s", (*body)["account_discounts"])
	}
}
