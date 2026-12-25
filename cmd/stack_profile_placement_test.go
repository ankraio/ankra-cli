package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
)

const placementTestProfileID = "8f2b9c1e-4a5d-4e6f-9a0b-1c2d3e4f5a6b"

// placementMock records the placement calls and answers the plan with a
// fixed document.
type placementMock struct {
	setRequest  *client.SetStackProfilePlacementRequest
	deleteCalls int
	planPayload json.RawMessage
}

func (mock *placementMock) GetStackProfilePlacement(_ context.Context, _ string) (json.RawMessage, error) {
	return json.RawMessage(`{"profile_id":"` + placementTestProfileID + `"}`), nil
}

func (mock *placementMock) SetStackProfilePlacement(_ context.Context, _ string, setRequest client.SetStackProfilePlacementRequest) (json.RawMessage, error) {
	mock.setRequest = &setRequest
	return json.RawMessage(`{"profile_id":"` + placementTestProfileID + `"}`), nil
}

func (mock *placementMock) DeleteStackProfilePlacement(_ context.Context, _ string) (json.RawMessage, error) {
	mock.deleteCalls++
	return json.RawMessage(`{"profile_id":"` + placementTestProfileID + `","deleted":true}`), nil
}

func (mock *placementMock) PlanStackProfilePlacement(_ context.Context, _ string) (json.RawMessage, error) {
	return mock.planPayload, nil
}

func TestStackProfilesPlacementSetMapsFlags(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesPlacementSetCmd)
	mock := &placementMock{}

	_, executeError := runStackProfilesCommand(t, mock, "", "placement", "set", placementTestProfileID,
		"--selector", "team=payments", "--selector", "environment=production",
		"--max-clusters", "4", "--spread-by", "zone", "--version", "v3", "--set", "replicas=2")

	if executeError != nil {
		t.Fatalf("placement set: %v", executeError)
	}
	request := mock.setRequest
	if request == nil {
		t.Fatal("no placement was set")
	}
	if request.Selector["team"] != "payments" || request.Selector["environment"] != "production" {
		t.Errorf("selector = %v", request.Selector)
	}
	if request.MaximumClusters == nil || *request.MaximumClusters != 4 {
		t.Errorf("max clusters = %v", request.MaximumClusters)
	}
	if request.SpreadBy == nil || *request.SpreadBy != "zone" || request.Version == nil || *request.Version != 3 {
		t.Errorf("request = %+v", request)
	}
	if len(request.Parameters) != 1 || request.Parameters[0].Name != "replicas" {
		t.Errorf("parameters = %v", request.Parameters)
	}
}

func TestStackProfilesPlacementSetRequiresASelector(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesPlacementSetCmd)
	mock := &placementMock{}

	_, executeError := runStackProfilesCommand(t, mock, "", "placement", "set", placementTestProfileID)

	if executeError == nil || !strings.Contains(executeError.Error(), "--selector is required") {
		t.Fatalf("error = %v", executeError)
	}
	if mock.setRequest != nil {
		t.Fatal("a placement was set without a selector")
	}
}

func TestStackProfilesPlacementDeleteConfirmsFirst(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesPlacementDeleteCmd)
	mock := &placementMock{}

	if _, executeError := runStackProfilesCommand(t, mock, "n\n", "placement", "delete", placementTestProfileID); executeError == nil {
		t.Fatal("a declined removal did not fail")
	}
	if mock.deleteCalls != 0 {
		t.Fatal("the placement was removed although the prompt was declined")
	}
	if _, executeError := runStackProfilesCommand(t, mock, "", "placement", "delete", placementTestProfileID, "--yes"); executeError != nil {
		t.Fatalf("placement delete: %v", executeError)
	}
	if mock.deleteCalls != 1 {
		t.Errorf("delete calls = %d", mock.deleteCalls)
	}
}

func TestStackProfilesPlacementPlanRendersATable(t *testing.T) {
	resetStackProfileCommandFlags(t, stackProfilesPlacementPlanCmd)
	mock := &placementMock{planPayload: json.RawMessage(`{"target_version":3,"counts":{"apply":1,"roll_out":1},
		"clusters":[
		  {"cluster_name":"eu-1","spread_value":"zone-a","action":"apply","stack_name":null,"deployed_version":null,"deprecated":false},
		  {"cluster_name":"eu-2","spread_value":null,"action":"roll_out","stack_name":"payments","deployed_version":2,"deprecated":true}]}`)}

	output, executeError := runStackProfilesCommand(t, mock, "", "placement", "plan", placementTestProfileID)

	if executeError != nil {
		t.Fatalf("placement plan: %v", executeError)
	}
	for _, expected := range []string{"Target version: v3", "eu-1", "apply", "zone-a", "eu-2", "roll_out", "v2 (deprecated)", "payments"} {
		if !strings.Contains(output, expected) {
			t.Errorf("output lacks %q:\n%s", expected, output)
		}
	}
}
