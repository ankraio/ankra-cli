package client

import (
	"context"
	"net/http"
	"testing"
)

// The OVH flavor route takes the credential and the region as query
// parameters and answers the platform's own shape, price null included.
func TestListOvhFlavorsSendsCredentialAndRegion(t *testing.T) {
	testClient, seen := recordingPlatformClient(t, http.StatusOK,
		`{"flavors":[{"name":"b3-16","region":"GRA11","vcpus":4,"ram_mb":16384,"disk_gb":100,"available":true,"price_monthly":61.2},`+
			`{"name":"t2-45","region":"GRA11","vcpus":15,"ram_mb":46080,"disk_gb":400,"available":false,"price_monthly":null}]}`)
	flavors, listError := testClient.ListOvhFlavors(context.Background(), "cred 1", "GRA11")
	if listError != nil {
		t.Fatal(listError)
	}
	requirePlatformCall(t, seen, http.MethodGet, "/api/v1/clusters/ovh/flavors")
	if seen.query != "credential_id=cred+1&region=GRA11" {
		t.Fatalf("query = %q", seen.query)
	}
	if len(flavors.Flavors) != 2 || flavors.Flavors[0].RAMMB != 16384 || flavors.Flavors[0].PriceMonthly == nil ||
		*flavors.Flavors[0].PriceMonthly != 61.2 || flavors.Flavors[1].Available || flavors.Flavors[1].PriceMonthly != nil {
		t.Fatalf("flavors = %+v", flavors.Flavors)
	}
}

// An empty region answers an empty list, never nil, so -o json prints [].
func TestListOvhFlavorsEmptyIsAnEmptyList(t *testing.T) {
	testClient, _ := recordingPlatformClient(t, http.StatusOK, `{"flavors":null}`)
	flavors, listError := testClient.ListOvhFlavors(context.Background(), "c", "BHS5")
	if listError != nil || flavors.Flavors == nil || len(flavors.Flavors) != 0 {
		t.Fatalf("flavors = %+v err = %v", flavors, listError)
	}
}

// The credential route carries the zone that prices the list; the cluster
// route resolves both from the cluster and takes no query.
func TestListUpcloudPlansRoutes(t *testing.T) {
	ctx := context.Background()
	payload := `[{"name":"2xCPU-4GB","family":"","vcpus":2,"memory_gb":4,"storage_gb":80,"current_offering":true,"is_gpu":false,"price_monthly":22},` +
		`{"name":"GPU-8xCPU-64GB-1xL40S","family":"GPU","vcpus":8,"memory_gb":64,"storage_gb":0,"current_offering":true,"is_gpu":true,"gpu_count":1,"gpu_model":"L40S","price_monthly":null}]`

	testClient, seen := recordingPlatformClient(t, http.StatusOK, payload)
	plans, listError := testClient.ListUpcloudPlans(ctx, "cred 1", "fi-hel2")
	if listError != nil || len(plans) != 2 || !plans[1].IsGPU || plans[1].GPUModel != "L40S" || plans[1].PriceMonthly != nil {
		t.Fatalf("plans = %+v err = %v", plans, listError)
	}
	requirePlatformCall(t, seen, http.MethodGet, "/api/v1/clusters/upcloud/plans")
	if seen.query != "credential_id=cred+1&zone=fi-hel2" {
		t.Fatalf("query = %q", seen.query)
	}

	testClient, seen = recordingPlatformClient(t, http.StatusOK, payload)
	plans, listError = testClient.ListUpcloudClusterPlans(ctx, "c1")
	if listError != nil || len(plans) != 2 {
		t.Fatalf("plans = %+v err = %v", plans, listError)
	}
	requirePlatformCall(t, seen, http.MethodGet, "/api/v1/clusters/upcloud/c1/plans")
	if seen.query != "" {
		t.Fatalf("the cluster route takes no query, got %q", seen.query)
	}
}

// A cluster with no UpCloud credential is a 404 with the platform's detail.
func TestListUpcloudClusterPlansNotFound(t *testing.T) {
	testClient, _ := recordingPlatformClient(t, http.StatusNotFound, `{"detail":"Cluster has no associated UpCloud credential"}`)
	if _, listError := testClient.ListUpcloudClusterPlans(context.Background(), "c1"); listError == nil {
		t.Fatal("a 404 must be an error")
	}
}
