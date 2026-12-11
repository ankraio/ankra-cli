package client

import (
	"net/http"
	"testing"
)

func TestStopScalewayCluster(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if request.URL.Path != "/api/v1/clusters/scaleway/cluster-123/stop" {
			t.Errorf("path = %s, want /api/v1/clusters/scaleway/cluster-123/stop", request.URL.Path)
		}
		jsonResponse(t, responseWriter, http.StatusOK, ProviderStopClusterResponse{
			Success:   true,
			ClusterID: "cluster-123",
		})
	})

	result, stopError := testClient.StopScalewayCluster("cluster-123", StopClusterOptions{Force: false})
	if stopError != nil {
		t.Fatalf("StopScalewayCluster: %v", stopError)
	}
	if !result.Success {
		t.Error("Success = false, want true")
	}
	if result.ClusterID != "cluster-123" {
		t.Errorf("ClusterID = %q, want cluster-123", result.ClusterID)
	}
}

func TestStartScalewayCluster(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if request.URL.Path != "/api/v1/clusters/scaleway/cluster-123/start" {
			t.Errorf("path = %s, want /api/v1/clusters/scaleway/cluster-123/start", request.URL.Path)
		}
		if scope := request.URL.Query().Get("scope"); scope != "control_plane" {
			t.Errorf("scope = %q, want control_plane", scope)
		}
		jsonResponse(t, responseWriter, http.StatusOK, ProviderStartClusterResult{
			MarkedToStartAt:   "2026-07-20T09:00:00Z",
			Scope:             "control_plane",
			CreatedOperations: 2,
		})
	})

	result, startError := testClient.StartScalewayCluster("cluster-123", StartClusterOptions{Scope: "control_plane"})
	if startError != nil {
		t.Fatalf("StartScalewayCluster: %v", startError)
	}
	if result.Scope != "control_plane" {
		t.Errorf("Scope = %q, want control_plane", result.Scope)
	}
	if result.CreatedOperations != 2 {
		t.Errorf("CreatedOperations = %d, want 2", result.CreatedOperations)
	}
}

// The catalog routes answer in the platform's shape (cluster
// go/internal/usecase/providers/scaleway_catalogs.go, ScalewayInstanceType
// and ScalewayGatewayType); the CLI read cpus, memory_gb and monthly_price,
// which the platform never sent, so every row was 0 vCPU, 0 GB and 0.00
// (ankra-ujbj6s.3).
func TestScalewayCatalogsDecodeThePlatformsShape(t *testing.T) {
	testClient := newTestClient(t, func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/api/v1/clusters/scaleway/instance-types":
			if request.URL.Query().Get("zone") != "fr-par-1" || request.URL.Query().Get("credential_id") != "cred-1" {
				t.Errorf("query = %s, want credential_id=cred-1 and zone=fr-par-1", request.URL.RawQuery)
			}
			_, _ = responseWriter.Write([]byte(`{"instance_types":[
				{"name":"BASIC2-A2C-4G","vcpus":2,"memory_bytes":4294967296,"arch":"x86_64","hourly_eur":0.0378,"monthly_eur":27.59,"available":true},
				{"name":"DEV1-S","vcpus":2,"memory_bytes":2147483648,"arch":"x86_64","hourly_eur":0.0088,"monthly_eur":6.42,"available":false}
			],"pricing_complete":true}`))
		case "/api/v1/clusters/scaleway/gateway-types":
			_, _ = responseWriter.Write([]byte(`{"gateway_types":[
				{"name":"VPC-GW-S","bandwidth":100000000,"zone":"fr-par-1"}
			],"pricing_complete":false,"incomplete_reasons":["public gateway and flexible IP pricing is not exposed by the gateway API"]}`))
		default:
			t.Errorf("unexpected path %s", request.URL.Path)
		}
	})

	instanceTypes, listError := testClient.ListScalewayInstanceTypes("cred-1", "", "fr-par-1")
	if listError != nil {
		t.Fatalf("ListScalewayInstanceTypes: %v", listError)
	}
	want := []ScalewayInstanceType{
		{Name: "BASIC2-A2C-4G", VCPUs: 2, MemoryBytes: 4294967296, Arch: "x86_64", HourlyEUR: 0.0378, MonthlyEUR: 27.59, Available: true},
		{Name: "DEV1-S", VCPUs: 2, MemoryBytes: 2147483648, Arch: "x86_64", HourlyEUR: 0.0088, MonthlyEUR: 6.42, Available: false},
	}
	if len(instanceTypes.InstanceTypes) != len(want) {
		t.Fatalf("instance types = %+v, want %+v", instanceTypes.InstanceTypes, want)
	}
	for index, instanceType := range instanceTypes.InstanceTypes {
		if instanceType != want[index] {
			t.Errorf("instance type %d = %+v, want %+v", index, instanceType, want[index])
		}
	}
	if !instanceTypes.PricingComplete {
		t.Error("PricingComplete = false, want true")
	}

	gatewayTypes, gatewayError := testClient.ListScalewayGatewayTypes("cred-1", "", "fr-par-1")
	if gatewayError != nil {
		t.Fatalf("ListScalewayGatewayTypes: %v", gatewayError)
	}
	if len(gatewayTypes.GatewayTypes) != 1 ||
		gatewayTypes.GatewayTypes[0] != (ScalewayGatewayType{Name: "VPC-GW-S", Bandwidth: 100000000, Zone: "fr-par-1"}) {
		t.Errorf("gateway types = %+v", gatewayTypes.GatewayTypes)
	}
	if gatewayTypes.PricingComplete || len(gatewayTypes.IncompleteReason) != 1 {
		t.Errorf("pricing = complete %v, reasons %v; want incomplete with the platform's reason",
			gatewayTypes.PricingComplete, gatewayTypes.IncompleteReason)
	}
}
