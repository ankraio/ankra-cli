package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestManagedCreate_BatteryFlagsAreSentOnlyWhenSet pins that an unset
// --include-networking or --include-dns leaves the field out of the request,
// so the platform's default (on) decides and an older platform receives the
// request it always did.
func TestManagedCreate_BatteryFlagsAreSentOnlyWhenSet(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "ankracloud_k8s", "--dev-cluster", "--node-pool-count", "1")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	request := mock.createRequests[0]
	if request.IncludeNetworking != nil || request.IncludeDNS != nil {
		t.Fatalf("unset battery flags sent include_networking=%v include_dns=%v, want both omitted",
			request.IncludeNetworking, request.IncludeDNS)
	}
	encoded, marshalError := json.Marshal(request)
	if marshalError != nil {
		t.Fatalf("encoding the request: %v", marshalError)
	}
	if strings.Contains(string(encoded), "include_networking") || strings.Contains(string(encoded), "include_dns") {
		t.Fatalf("request body %s carries a battery field nobody set", encoded)
	}
}

// TestManagedCreate_BatteryFlagsOptOut pins the opt-out: an explicit false
// reaches the platform as false.
func TestManagedCreate_BatteryFlagsOptOut(t *testing.T) {
	mock := &managedClusterMock{}
	resetConfirmFlag(t, managedCreateCmd)
	output, runError := runWithInput(t, mock, "",
		managedCreateArgs("--provider", "transip", "--include-networking=false", "--include-dns=false")...)
	if runError != nil {
		t.Fatalf("execute failed: %v\noutput: %s", runError, output)
	}
	request := mock.createRequests[0]
	if request.IncludeNetworking == nil || *request.IncludeNetworking {
		t.Errorf("include_networking = %v, want an explicit false", request.IncludeNetworking)
	}
	if request.IncludeDNS == nil || *request.IncludeDNS {
		t.Errorf("include_dns = %v, want an explicit false", request.IncludeDNS)
	}
}
