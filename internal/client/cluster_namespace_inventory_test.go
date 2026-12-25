package client

import (
	"net/http"
	"reflect"
	"testing"
)

func TestGetNamespaceInventory_SendsEveryNamespaceAndThePage(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/v1/clusters/cluster-1/namespace-inventory" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if !reflect.DeepEqual(query["namespace"], []string{"shop", "billing"}) || query.Get("limit") != "50" ||
			query.Get("continue") != "cursor-2" {
			t.Errorf("query = %v", query)
		}
		jsonResponse(t, w, http.StatusOK, NamespaceInventory{
			ClusterID: "cluster-1", Namespaces: []string{"billing", "shop"}, TotalObjects: 1,
			Summary: map[string]int{"secret": 1},
			Objects: []NamespaceInventoryObject{{APIVersion: "v1", Kind: "Secret", Namespace: "shop", Name: "api-key",
				Verdict: "secret", Carried: true, SecretKeys: []string{"token"}}},
			NotRead: []NamespaceInventoryTypeNote{{APIVersion: "v1", Kind: "Event", Reason: "Events are not read"}},
		})
	}
	testClient := newTestClient(t, handler)

	inventory, err := testClient.GetNamespaceInventory("cluster-1",
		NamespaceInventoryOptions{Namespaces: []string{"shop", "billing"}, Limit: 50, Continue: "cursor-2"})
	if err != nil {
		t.Fatalf("GetNamespaceInventory: %v", err)
	}
	if inventory.TotalObjects != 1 || len(inventory.Objects) != 1 || inventory.Objects[0].SecretKeys[0] != "token" ||
		len(inventory.NotRead) != 1 {
		t.Fatalf("inventory = %+v", inventory)
	}
}

func TestGetNamespaceInventory_OmitsAnUnsetPage(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Has("limit") || query.Has("continue") {
			t.Errorf("an unset page must not be sent, got %v", query)
		}
		jsonResponse(t, w, http.StatusOK, NamespaceInventory{ClusterID: "cluster-1"})
	}
	if _, err := newTestClient(t, handler).GetNamespaceInventory("cluster-1",
		NamespaceInventoryOptions{Namespaces: []string{"shop"}}); err != nil {
		t.Fatalf("GetNamespaceInventory: %v", err)
	}
}

func TestGetNamespaceInventory_SurfacesNotFound(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"Not Found"}`))
	}
	if _, err := newTestClient(t, handler).GetNamespaceInventory("cluster-1",
		NamespaceInventoryOptions{Namespaces: []string{"shop"}}); err == nil {
		t.Fatal("a 404 must be an error, not an empty inventory")
	}
}
