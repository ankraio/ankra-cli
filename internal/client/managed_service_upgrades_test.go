package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testServiceUpgradeID = "e1000000-0000-4000-8000-000000000001"

// Lane parity: prepare and confirm hit the exact bearer routes of
// openapi.json (/api/v1/org/service-admission/instances/{instance_id}/
// upgrades and .../{upgrade_id}/confirm) with the bodies the platform
// requires: the target is left out for the newest version, and a request the
// platform would refuse is refused before anything is sent.
func TestServiceUpgradeLaneParity(t *testing.T) {
	var calls []recordedServiceCall
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		bodyBytes, _ := io.ReadAll(request.Body)
		calls = append(calls, recordedServiceCall{request.Method, request.URL.Path, request.URL.RawQuery, string(bodyBytes)})
		if request.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("missing bearer token on %s %s", request.Method, request.URL.Path)
		}
		jsonResponse(t, writer, http.StatusOK, map[string]any{"id": testServiceUpgradeID, "digest": "sha256:" + strings.Repeat("a", 64),
			"state": "pending", "operation_id": nil, "backup_observation": nil, "warnings": []string{"w"},
			"plan": map[string]any{"name": "orders-db", "rollback": true, "from": map[string]any{"package_version": "1.1.0"},
				"to":         map[string]any{"package_version": "1.0.0", "profile_version": 2, "engine_version": "18.5"},
				"changelog":  []map[string]any{{"profile_version": 3, "changelog": nil}},
				"disruption": map[string]any{"instances": 1, "restart": "single_instance"},
				"protection": map[string]any{"outcome": "unprotected", "reason": "no_vault", "vault": ""}}})
	})
	ctx := context.Background()
	prepared, prepareError := client.PrepareServiceUpgrade(ctx, testServiceInstanceID, ServiceUpgradeRequest{ExpectedGeneration: 4})
	if prepareError != nil {
		t.Fatal(prepareError)
	}
	plan := prepared.Plan
	if !plan.Rollback || plan.To.ProfileVersion != 2 || plan.To.EngineVersion != "18.5" || len(plan.Changelog) != 1 || plan.Changelog[0].Changelog != nil ||
		plan.Disruption.Restart != ServiceUpgradeRestartSingleInstance || plan.Protection == nil || plan.Protection.Reason != "no_vault" ||
		prepared.BackupObservation != nil || prepared.OperationID != nil || len(prepared.Warnings) != 1 {
		t.Fatalf("decoded = %+v", prepared)
	}
	target := "a5e62beb-0000-4000-8000-000000000110"
	if _, prepareError := client.PrepareServiceUpgrade(ctx, testServiceInstanceID,
		ServiceUpgradeRequest{ExpectedGeneration: 4, TargetVersionID: &target}); prepareError != nil {
		t.Fatal(prepareError)
	}
	if _, confirmError := client.ConfirmServiceUpgrade(ctx, testServiceInstanceID, testServiceUpgradeID, "sha256:abc"); confirmError != nil {
		t.Fatal(confirmError)
	}
	instance := "/api/v1/org/service-admission/instances/" + testServiceInstanceID
	expected := []recordedServiceCall{
		{http.MethodPost, instance + "/upgrades", "", `{"expected_generation":4}`},
		{http.MethodPost, instance + "/upgrades", "", `{"expected_generation":4,"target_version_id":"` + target + `"}`},
		{http.MethodPost, instance + "/upgrades/" + testServiceUpgradeID + "/confirm", "", `{"digest":"sha256:abc"}`},
	}
	if _, refused := client.PrepareServiceUpgrade(ctx, testServiceInstanceID, ServiceUpgradeRequest{}); refused == nil {
		t.Error("a prepare without the generation is sent")
	}
	if _, refused := client.ConfirmServiceUpgrade(ctx, testServiceInstanceID, testServiceUpgradeID, ""); refused == nil {
		t.Error("a confirmation without the reviewed digest is sent")
	}
	if len(calls) != len(expected) {
		t.Fatalf("expected %d calls, got %d: %+v", len(expected), len(calls), calls)
	}
	for index, want := range expected {
		if calls[index] != want {
			t.Errorf("call %d = %+v, want %+v", index, calls[index], want)
		}
	}
}
