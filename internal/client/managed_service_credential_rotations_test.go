package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testServiceOwnerRotationID = "d0000000-0000-4000-8000-000000000001"

// Lane parity: prepare and confirm hit the exact bearer routes of
// openapi.json (/api/v1/org/service-admission/instances/{instance_id}/
// credential-rotations and .../{rotation_id}/confirm) with the bodies the
// platform requires, a generation-bump plan's fields decode, and a request
// the platform would refuse is refused before anything is sent.
func TestServiceOwnerCredentialRotationLaneParity(t *testing.T) {
	var calls []recordedServiceCall
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		bodyBytes, _ := io.ReadAll(request.Body)
		calls = append(calls, recordedServiceCall{request.Method, request.URL.Path, request.URL.RawQuery, string(bodyBytes)})
		if request.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("missing bearer token on %s %s", request.Method, request.URL.Path)
		}
		jsonResponse(t, writer, http.StatusOK, map[string]any{"id": testServiceOwnerRotationID, "digest": "sha256:" + strings.Repeat("a", 64),
			"state": "in_progress", "effect": "awaiting", "plan": map[string]any{"method": "generation_bump", "credential_generation": 3,
				"stack_name": "cache", "secret_name": "valkey-credentials"}})
	})
	ctx := context.Background()
	prepared, prepareError := client.PrepareServiceOwnerCredentialRotation(ctx, testServiceInstanceID, ServiceOwnerCredentialRotationRequest{ExpectedGeneration: 2})
	if prepareError != nil {
		t.Fatal(prepareError)
	}
	if prepared.Plan.Method != ServiceOwnerCredentialRotationGenerationBump || prepared.Plan.CredentialGeneration != 3 ||
		prepared.Plan.StackName != "cache" || prepared.Effect == nil || *prepared.Effect != ServiceOwnerCredentialRotationAwaiting {
		t.Fatalf("decoded = %+v", prepared)
	}
	if _, confirmError := client.ConfirmServiceOwnerCredentialRotation(ctx, testServiceInstanceID, testServiceOwnerRotationID, "sha256:abc"); confirmError != nil {
		t.Fatal(confirmError)
	}
	rotations := "/api/v1/org/service-admission/instances/" + testServiceInstanceID + "/credential-rotations"
	expected := []recordedServiceCall{
		{http.MethodPost, rotations, "", `{"expected_generation":2}`},
		{http.MethodPost, rotations + "/" + testServiceOwnerRotationID + "/confirm", "", `{"digest":"sha256:abc"}`},
	}
	if len(calls) != len(expected) {
		t.Fatalf("expected %d calls, got %d: %+v", len(expected), len(calls), calls)
	}
	for index, want := range expected {
		if calls[index] != want {
			t.Errorf("call %d = %+v, want %+v", index, calls[index], want)
		}
	}
	if _, refused := client.PrepareServiceOwnerCredentialRotation(ctx, testServiceInstanceID, ServiceOwnerCredentialRotationRequest{}); refused == nil {
		t.Fatal("a prepare without the generation that was read is sent")
	}
	if _, refused := client.ConfirmServiceOwnerCredentialRotation(ctx, testServiceInstanceID, testServiceOwnerRotationID, ""); refused == nil {
		t.Fatal("a confirmation without the reviewed digest is sent")
	}
	if len(calls) != len(expected) {
		t.Fatalf("a refused request reached the platform: %+v", calls)
	}
}
