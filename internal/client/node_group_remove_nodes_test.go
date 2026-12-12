package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// remove_nodes is sent only when nodes are named, so a scale or an
// autoscaling write that names none is byte-identical to one sent before the
// field existed (ankra-ujbj6s.21).
func TestScaleAndAutoscalingSendRemoveNodesOnlyWhenNamed(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		bodies = append(bodies, string(body))
		_, _ = responseWriter.Write([]byte(`{"group_name":"ci-large"}`))
	}))
	defer server.Close()
	apiClient := New("test-token", server.URL)
	ctx := context.Background()

	_, _, _ = apiClient.ScaleHetznerNodeGroup(ctx, "cluster-1", "ci-large", 2, DrainOptions{}, true)
	_, _, _ = apiClient.ScaleAnkraCloudNodeGroup(ctx, "cluster-1", "ci-large", 2,
		DrainOptions{RemoveNodes: []string{"ci-large-3", "ci-large-4"}}, true)
	_, _, _ = apiClient.UpdateHetznerNodeGroupAutoscaling(ctx, "cluster-1", "ci-large",
		NodeGroupAutoscalingRequest{Enabled: true, MinCount: 1, MaxCount: 3}, true)
	_, _, _ = apiClient.UpdateHetznerNodeGroupAutoscaling(ctx, "cluster-1", "ci-large",
		NodeGroupAutoscalingRequest{Enabled: true, MinCount: 1, MaxCount: 2, RemoveNodes: []string{"ci-large-3"}}, true)

	want := []string{
		`{"count":2}`,
		`{"count":2,"remove_nodes":["ci-large-3","ci-large-4"]}`,
		`{"enabled":true,"min_count":1,"max_count":3}`,
		`{"enabled":true,"min_count":1,"max_count":2,"remove_nodes":["ci-large-3"]}`,
	}
	if len(bodies) != len(want) {
		t.Fatalf("requests = %d, want %d: %q", len(bodies), len(want), bodies)
	}
	for index, body := range bodies {
		if body != want[index] {
			t.Errorf("request %d body = %s, want %s", index, body, want[index])
		}
	}
}
