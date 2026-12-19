package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

// mismatchedService is a Service whose targetPort (8081) is not the port its
// pods listen on: the broken release `describe service` has to make visible.
func mismatchedService() map[string]interface{} {
	return objectMap(map[string]interface{}{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata": map[string]interface{}{
			"name":              "sample",
			"namespace":         "sample",
			"creationTimestamp": "2026-12-18T09:00:00Z",
		},
		"spec": map[string]interface{}{
			"type":      "ClusterIP",
			"clusterIP": "10.43.12.7",
			"selector":  map[string]interface{}{"app": "sample", "tier": "web"},
			"ports": []interface{}{
				map[string]interface{}{
					"name": "http", "protocol": "TCP", "port": float64(80), "targetPort": float64(8081),
				},
			},
		},
	})
}

func sampleEndpoints(subsets ...interface{}) map[string]interface{} {
	return objectMap(map[string]interface{}{
		"apiVersion": "v1",
		"kind":       "Endpoints",
		"metadata": map[string]interface{}{
			"name":              "sample",
			"namespace":         "sample",
			"creationTimestamp": "2026-12-18T09:00:00Z",
		},
		"subsets": subsets,
	})
}

func endpointsSubset(readyIPs []string, notReadyIPs []string) map[string]interface{} {
	addressList := func(ips []string) []interface{} {
		addresses := make([]interface{}, 0, len(ips))
		for _, ip := range ips {
			addresses = append(addresses, map[string]interface{}{
				"ip":        ip,
				"targetRef": map[string]interface{}{"kind": "Pod", "name": "sample-" + ip},
			})
		}
		return addresses
	}
	return map[string]interface{}{
		"addresses":         addressList(readyIPs),
		"notReadyAddresses": addressList(notReadyIPs),
		"ports": []interface{}{
			map[string]interface{}{"name": "http", "port": float64(8081), "protocol": "TCP"},
		},
	}
}

func TestGetEndpointsTakesTheNamespaceShorthandAndListsReadyAddresses(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, findClusterGetSubcommand(t, "endpoints"))
	mock := newDebugVerbsMock()
	mock.responses["Endpoints"] = client.ResourceResponseItem{
		Status: "success", Kind: "Endpoints", Version: "v1",
		Items: []interface{}{sampleEndpoints(endpointsSubset([]string{"10.42.0.7"}, []string{"10.42.0.9"}))},
	}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "get", "endpoints", "-n", "sample"); executeError != nil {
			t.Fatalf("get endpoints -n failed: %v", executeError)
		}
	})

	if len(mock.requests) != 1 {
		t.Fatalf("expected one read, got %d", len(mock.requests))
	}
	request := mock.requests[0]
	if request.Kind != "Endpoints" || request.Resource != "endpoints" || request.Namespace != "sample" {
		t.Errorf("request = %+v, want Endpoints with the explicit plural in namespace sample", request)
	}
	if !strings.Contains(output, "10.42.0.7:8081") {
		t.Errorf("output = %q, want the ready address with its port", output)
	}
	if strings.Contains(output, "10.42.0.9") {
		t.Errorf("output = %q, want the address that is not ready left out of the listing", output)
	}
}

func TestEndpointsSummaryCountsPastTheFirstFewAndSaysNoneWhenEmpty(t *testing.T) {
	cases := []struct {
		name      string
		endpoints map[string]interface{}
		want      string
	}{
		{name: "no_subsets", endpoints: sampleEndpoints(), want: "<none>"},
		{name: "only_not_ready", endpoints: sampleEndpoints(endpointsSubset(nil, []string{"10.42.0.9"})), want: "<none>"},
		{
			name:      "more_than_the_limit",
			endpoints: sampleEndpoints(endpointsSubset([]string{"10.42.0.1", "10.42.0.2", "10.42.0.3", "10.42.0.4", "10.42.0.5"}, nil)),
			want:      "10.42.0.1:8081,10.42.0.2:8081,10.42.0.3:8081 + 2 more",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := endpointsSummary(testCase.endpoints); got != testCase.want {
				t.Errorf("endpointsSummary() = %q, want %q", got, testCase.want)
			}
		})
	}
}

// A kind with no listing under `cluster get` leaves its flags to the parent,
// whose "unknown shorthand flag: 'n'" used to be the whole answer.
func TestGetKindWithoutAListingPointsAtGetResources(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := newDebugVerbsMock()
	setMockClient(t, mock)

	_, executeError := executeCommand("cluster", "get", "pvc", "-n", "default")
	if executeError == nil {
		t.Fatal("a kind with no listing must fail")
	}
	if got := exitCodeFor(executeError); got != exitUsage {
		t.Errorf("exit code = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(executeError.Error(), "ankra cluster get resources <kind>") {
		t.Errorf("error = %q, want it to name `cluster get resources`", executeError.Error())
	}
	if len(mock.requests) != 0 {
		t.Errorf("nothing should be read, got %d requests", len(mock.requests))
	}
}

func TestGetSubcommandFlagErrorsAreTheRootCommandsOwn(t *testing.T) {
	writeSelectedClusterJSON(t)
	mock := newDebugVerbsMock()
	setMockClient(t, mock)

	for _, arguments := range [][]string{
		{"cluster", "get", "pods", "--bogus"},
		{"cluster", "get", "services", "--bogus"},
		{"cluster", "get", "endpoints", "--bogus"},
		{"cluster", "get", "resources", "pvc", "--bogus"},
	} {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			_, executeError := executeCommand(arguments...)
			if executeError == nil {
				t.Fatal("an unknown flag must fail")
			}
			if got := exitCodeFor(executeError); got != exitUsage {
				t.Errorf("exit code = %d, want %d", got, exitUsage)
			}
			if got := executeError.Error(); got != "unknown flag: --bogus" {
				t.Errorf("error = %q, want cobra's own text with nothing added", got)
			}
		})
	}
	if len(mock.requests) != 0 {
		t.Errorf("nothing should be read, got %d requests", len(mock.requests))
	}
}

func TestDescribeServiceShowsPortsSelectorAndEndpoints(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterDescribeCmd)
	mock := newDebugVerbsMock()
	mock.responses["Service"] = client.ResourceResponseItem{
		Status: "success", Kind: "Service", Version: "v1",
		Items: []interface{}{mismatchedService()},
	}
	mock.responses["Endpoints"] = client.ResourceResponseItem{
		Status: "success", Kind: "Endpoints", Version: "v1",
		Items: []interface{}{sampleEndpoints(endpointsSubset([]string{"10.42.0.7"}, []string{"10.42.0.9"}))},
	}
	mock.responses["Event"] = client.ResourceResponseItem{Status: "success", Kind: "Event", Version: "v1", Items: []interface{}{}}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "describe", "service", "sample", "-n", "sample"); executeError != nil {
			t.Fatalf("describe service failed: %v", executeError)
		}
	})
	plain := stripANSICodes(output)

	for _, expected := range []string{
		"Service/sample", "ClusterIP", "10.43.12.7", "app=sample, tier=web",
		"TARGET PORT", "8081", "10.42.0.7", "http:8081/TCP", "pod/sample-10.42.0.7", "10.42.0.9", "false",
	} {
		if !strings.Contains(plain, expected) {
			t.Errorf("describe service output is missing %q\n%s", expected, plain)
		}
	}

	if len(mock.requests) != 3 {
		t.Fatalf("expected a service, an event and an endpoints read, got %d requests", len(mock.requests))
	}
	endpointsRequest := mock.requests[2]
	if endpointsRequest.Kind != "Endpoints" || endpointsRequest.Resource != "endpoints" ||
		endpointsRequest.Name != "sample" || endpointsRequest.Namespace != "sample" {
		t.Errorf("endpoints request = %+v, want the Endpoints named after the Service in its namespace", endpointsRequest)
	}
}

func TestDescribeServiceSaysWhenNothingIsBehindIt(t *testing.T) {
	cases := []struct {
		name      string
		endpoints *client.ResourceResponseItem
		want      string
	}{
		{name: "no_endpoints_object", endpoints: nil, want: "no Endpoints object"},
		{
			name: "no_addresses",
			endpoints: &client.ResourceResponseItem{
				Status: "success", Kind: "Endpoints", Version: "v1", Items: []interface{}{sampleEndpoints()},
			},
			want: "No addresses are behind this Service.",
		},
		{
			name: "none_ready",
			endpoints: &client.ResourceResponseItem{
				Status: "success", Kind: "Endpoints", Version: "v1",
				Items: []interface{}{sampleEndpoints(endpointsSubset(nil, []string{"10.42.0.9"}))},
			},
			want: "No address is ready",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writeSelectedClusterJSON(t)
			resetCommandFlags(t, clusterDescribeCmd)
			mock := newDebugVerbsMock()
			mock.responses["Service"] = client.ResourceResponseItem{Items: []interface{}{mismatchedService()}}
			if testCase.endpoints != nil {
				mock.responses["Endpoints"] = *testCase.endpoints
			}
			setMockClient(t, mock)

			output := captureStdout(t, func() {
				if _, executeError := executeCommand("cluster", "describe", "service", "sample", "-n", "sample"); executeError != nil {
					t.Fatalf("describe service failed: %v", executeError)
				}
			})
			if !strings.Contains(stripANSICodes(output), testCase.want) {
				t.Errorf("output is missing %q\n%s", testCase.want, output)
			}
		})
	}
}

// A refused Endpoints read must not fail the description of a Service that
// was read, nor read as a Service with nothing behind it.
func TestDescribeServiceReportsAnEndpointsReadThatFailed(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterDescribeCmd)
	forbidden := `endpoints "sample" is forbidden`
	mock := newDebugVerbsMock()
	mock.responses["Service"] = client.ResourceResponseItem{Items: []interface{}{mismatchedService()}}
	mock.responses["Endpoints"] = client.ResourceResponseItem{Status: "error", ErrorResponse: &forbidden}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "describe", "service", "sample", "-n", "sample", "-o", "json"); executeError != nil {
			t.Fatalf("describe service -o json failed: %v", executeError)
		}
	})

	var decoded describeResult
	if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
		t.Fatalf("describe -o json must emit parseable JSON: %v\n%s", unmarshalError, output)
	}
	if decoded.Endpoints != nil {
		t.Errorf("endpoints = %+v, want none when the read failed", decoded.Endpoints)
	}
	if !strings.Contains(decoded.EndpointsError, forbidden) {
		t.Errorf("endpoints_error = %q, want the platform's reason", decoded.EndpointsError)
	}
}

func TestDescribeServiceJSONCarriesTheEndpoints(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterDescribeCmd)
	mock := newDebugVerbsMock()
	mock.responses["Service"] = client.ResourceResponseItem{Items: []interface{}{mismatchedService()}}
	mock.responses["Endpoints"] = client.ResourceResponseItem{
		Items: []interface{}{sampleEndpoints(endpointsSubset([]string{"10.42.0.7"}, nil))},
	}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "describe", "service", "sample", "-n", "sample", "-o", "json"); executeError != nil {
			t.Fatalf("describe service -o json failed: %v", executeError)
		}
	})

	var decoded describeResult
	if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
		t.Fatalf("describe -o json must emit parseable JSON: %v\n%s", unmarshalError, output)
	}
	if got := endpointsSummary(decoded.Endpoints); got != "10.42.0.7:8081" {
		t.Errorf("endpoints in the structured output = %q, want the ready address", got)
	}
}

// A custom resource that shares the name (a Knative Service) is not a core
// Service: it has no Endpoints object of its own name to read.
func TestDescribeCustomServiceKindReadsNoEndpoints(t *testing.T) {
	writeSelectedClusterJSON(t)
	resetCommandFlags(t, clusterDescribeCmd)
	mock := newDebugVerbsMock()
	mock.responses["Service"] = client.ResourceResponseItem{
		Items: []interface{}{objectMap(map[string]interface{}{
			"apiVersion": "serving.knative.dev/v1",
			"metadata":   map[string]interface{}{"name": "sample", "namespace": "sample"},
		})},
	}
	setMockClient(t, mock)

	output := captureStdout(t, func() {
		if _, executeError := executeCommand("cluster", "describe", "service", "sample", "-n", "sample",
			"--group", "serving.knative.dev"); executeError != nil {
			t.Fatalf("describing a custom Service kind failed: %v", executeError)
		}
	})

	if len(mock.requests) != 2 {
		t.Fatalf("expected the object and its events only, got %d requests", len(mock.requests))
	}
	if strings.Contains(stripANSICodes(output), "Endpoints") {
		t.Errorf("a custom Service kind must not print an Endpoints section:\n%s", output)
	}
}
