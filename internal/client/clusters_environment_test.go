package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The environment write is the portal's route: PATCH with the environment, and
// the criticality only when one is given, so an environment-only change leaves
// the stored reporting level alone.
func TestSetClusterEnvironmentSendsTheCriticalityOnlyWhenGiven(t *testing.T) {
	for name, testCase := range map[string]struct {
		criticality string
		reason      string
		wantBody    map[string]any
		response    map[string]any
	}{
		"environment and level": {"development", "",
			map[string]any{"environment": "development", "criticality": "development"},
			map[string]any{"environment": "development", "criticality": "development"}},
		"environment alone": {"", "",
			map[string]any{"environment": "development"},
			map[string]any{"environment": "development"}},
		"environment with a reason": {"", "Moved to the staging pool.",
			map[string]any{"environment": "development", "reason": "Moved to the staging pool."},
			map[string]any{"environment": "development"}},
	} {
		var receivedMethod, receivedPath string
		var receivedBody []byte
		testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			receivedMethod, receivedPath = r.Method, r.URL.Path
			receivedBody, _ = io.ReadAll(r.Body)
			jsonResponse(t, w, http.StatusOK, testCase.response)
		})
		result, setError := testClient.SetClusterEnvironment(context.Background(), "cluster-id", "development", testCase.criticality, testCase.reason)
		if setError != nil {
			t.Fatalf("%s: unexpected error %v", name, setError)
		}
		if receivedMethod != http.MethodPatch || receivedPath != "/api/v1/org/clusters/imported/cluster-id/environment" {
			t.Errorf("%s: request = %s %s, want PATCH /api/v1/org/clusters/imported/cluster-id/environment",
				name, receivedMethod, receivedPath)
		}
		var decoded map[string]any
		if decodeError := json.Unmarshal(receivedBody, &decoded); decodeError != nil {
			t.Fatalf("%s: body is not JSON: %v", name, decodeError)
		}
		if !reflect.DeepEqual(decoded, testCase.wantBody) {
			t.Errorf("%s: body = %v, want %v", name, decoded, testCase.wantBody)
		}
		if result.Environment != "development" {
			t.Errorf("%s: environment = %q, want development", name, result.Environment)
		}
		if gotLevel := result.Criticality != nil; gotLevel != (testCase.criticality != "") {
			t.Errorf("%s: criticality decoded = %v, want present only when sent", name, result.Criticality)
		}
	}
}

// A refusal carries the platform's detail, not a bare status code.
func TestSetClusterEnvironmentRefusalCarriesTheDetail(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusNotFound, map[string]any{"detail": "Cluster not found"})
	})
	_, setError := testClient.SetClusterEnvironment(context.Background(), "cluster-id", "development", "", "")
	if setError == nil || !strings.Contains(setError.Error(), "Cluster not found") {
		t.Fatalf("expected the platform detail, got %v", setError)
	}
}

// A write that needs a reason is refused with a code the commands branch on.
func TestSetClusterEnvironmentRefusalCarriesTheReasonRequiredCode(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, http.StatusUnprocessableEntity, map[string]any{
			"detail": "Say in one line why.", "error_code": "ADDON_AUTOFIX_REASON_REQUIRED"})
	})
	_, setError := testClient.SetClusterEnvironment(context.Background(), "cluster-id", "staging", "staging", "")
	var refusal *UnexpectedResponseError
	if !errors.As(setError, &refusal) || refusal.ErrorCode != AddonAutofixReasonRequiredErrorCode ||
		!strings.Contains(setError.Error(), "Say in one line why.") {
		t.Fatalf("expected the platform's refusal with its code, got %v", setError)
	}
}

// The description write is PATCH .../description with the text as given; an
// empty description is sent, not dropped, because it clears the description.
func TestSetClusterDescriptionSendsTheTextEvenWhenEmpty(t *testing.T) {
	for _, description := range []string{"Shared CI runners", ""} {
		var receivedMethod, receivedPath string
		var receivedBody []byte
		testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			receivedMethod, receivedPath = r.Method, r.URL.Path
			receivedBody, _ = io.ReadAll(r.Body)
			jsonResponse(t, w, http.StatusOK, map[string]any{"cluster_id": "cluster-id", "description": description,
				"previous_description": "old", "changed": true})
		})
		result, setError := testClient.SetClusterDescription(context.Background(), "cluster-id", description)
		if setError != nil {
			t.Fatalf("%q: unexpected error %v", description, setError)
		}
		if receivedMethod != http.MethodPatch || receivedPath != "/api/v1/org/clusters/imported/cluster-id/description" {
			t.Errorf("%q: request = %s %s", description, receivedMethod, receivedPath)
		}
		var decoded map[string]any
		if decodeError := json.Unmarshal(receivedBody, &decoded); decodeError != nil {
			t.Fatalf("%q: body is not JSON: %v", description, decodeError)
		}
		if !reflect.DeepEqual(decoded, map[string]any{"description": description}) {
			t.Errorf("%q: body = %v", description, decoded)
		}
		if result.Description != description || result.PreviousDescription != "old" || !result.Changed {
			t.Errorf("%q: result = %+v", description, result)
		}
	}
}
