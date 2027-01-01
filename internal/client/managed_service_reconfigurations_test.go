package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testServiceReconfigurationID = "e0000000-0000-4000-8000-000000000001"

// Lane parity: prepare, confirm and the parameters read hit the exact bearer
// routes of openapi.json (/api/v1/org/service-admission/instances/
// {instance_id}/reconfigurations, .../{reconfiguration_id}/confirm and
// .../postgresql-parameters) with the bodies the platform requires: a setting
// or parameter returned to its default is sent as null, a map with nothing in it
// is left out, and a request the platform would refuse is refused before
// anything is sent.
func TestServiceReconfigurationLaneParity(t *testing.T) {
	var calls []recordedServiceCall
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		bodyBytes, _ := io.ReadAll(request.Body)
		calls = append(calls, recordedServiceCall{request.Method, request.URL.Path, request.URL.RawQuery, string(bodyBytes)})
		if request.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("missing bearer token on %s %s", request.Method, request.URL.Path)
		}
		if strings.HasSuffix(request.URL.Path, "/postgresql-parameters") {
			jsonResponse(t, writer, http.StatusOK, map[string]any{"name": "orders-db", "generation": 4, "postgresql_major": 18,
				"changeable": true, "parameters": []map[string]any{{"name": "random_page_cost", "type": "real", "minimum": "0",
					"default": "4", "value": "1.1", "effective": "1.1", "context": "user"}},
				"unlisted": map[string]string{"legacy_setting": "on"}, "not_offered": []map[string]string{{"name": "port", "reason": "CloudNativePG sets it."}}})
			return
		}
		jsonResponse(t, writer, http.StatusOK, map[string]any{"id": testServiceReconfigurationID, "digest": "sha256:" + strings.Repeat("a", 64),
			"state": "pending", "operation_id": nil, "capacity": map[string]any{"state": "unchecked", "reason": "Not a playground."},
			"plan": map[string]any{"name": "orders-db", "changes": []map[string]any{{"parameter": "memory_mib", "from": 1024, "to": 2048, "unit": "MiB"}},
				"postgresql": map[string]any{"postgresql_major": 18, "restart": true, "shared_memory_from_mib": 129, "shared_memory_to_mib": 513,
					"changes": []map[string]any{{"name": "shared_buffers", "from": nil, "to": "512MB", "default": "128MB", "restart": true},
						{"name": "work_mem", "from": "8MB", "to": nil, "default": "4MB", "restart": false}},
					"loaded": []map[string]any{{"name": "pg_stat_statements", "is_extension": true}}}}})
	})
	ctx := context.Background()
	sharedBuffers := "512MB"
	prepared, prepareError := client.PrepareServiceReconfiguration(ctx, testServiceInstanceID, ServiceReconfigurationRequest{ExpectedGeneration: 4,
		Parameters: map[string]int64{"memory_mib": 2048}, PostgreSQLParameters: map[string]*string{"shared_buffers": &sharedBuffers, "work_mem": nil}})
	if prepareError != nil {
		t.Fatal(prepareError)
	}
	postgresql := prepared.Plan.PostgreSQL
	if postgresql == nil || !postgresql.Restart || len(postgresql.Changes) != 2 || postgresql.Changes[0].From != nil ||
		postgresql.Changes[1].To != nil || len(postgresql.Loaded) != 1 || !postgresql.Loaded[0].IsExtension ||
		postgresql.SharedMemoryToMiB != 513 || prepared.Capacity == nil || prepared.Capacity.State != "unchecked" || prepared.OperationID != nil {
		t.Fatalf("decoded = %+v (postgresql %+v)", prepared, postgresql)
	}
	if _, prepareError := client.PrepareServiceReconfiguration(ctx, testServiceInstanceID, ServiceReconfigurationRequest{ExpectedGeneration: 4,
		Parameters: map[string]int64{"instances": 3}}); prepareError != nil {
		t.Fatal(prepareError)
	}
	if _, confirmError := client.ConfirmServiceReconfiguration(ctx, testServiceInstanceID, testServiceReconfigurationID, "sha256:abc"); confirmError != nil {
		t.Fatal(confirmError)
	}
	parameters, readError := client.GetServicePostgreSQLParameters(ctx, testServiceInstanceID)
	if readError != nil {
		t.Fatal(readError)
	}
	if !parameters.Changeable || len(parameters.Parameters) != 1 || parameters.Parameters[0].Maximum != "" ||
		parameters.Parameters[0].Value == nil || *parameters.Parameters[0].Value != "1.1" || parameters.Unlisted["legacy_setting"] != "on" ||
		len(parameters.NotOffered) != 1 {
		t.Fatalf("decoded = %+v", parameters)
	}
	always := "always"
	if _, prepareError := client.PrepareServiceReconfiguration(ctx, testServiceInstanceID, ServiceReconfigurationRequest{ExpectedGeneration: 4,
		Settings: map[string]*string{"sync_interval": &always, "max_payload": nil}}); prepareError != nil {
		t.Fatal(prepareError)
	}
	instance := "/api/v1/org/service-admission/instances/" + testServiceInstanceID
	expected := []recordedServiceCall{
		{http.MethodPost, instance + "/reconfigurations", "",
			`{"expected_generation":4,"parameters":{"memory_mib":2048},"postgresql_parameters":{"shared_buffers":"512MB","work_mem":null}}`},
		{http.MethodPost, instance + "/reconfigurations", "", `{"expected_generation":4,"parameters":{"instances":3}}`},
		{http.MethodPost, instance + "/reconfigurations/" + testServiceReconfigurationID + "/confirm", "", `{"digest":"sha256:abc"}`},
		{http.MethodGet, instance + "/postgresql-parameters", "", ""},
		{http.MethodPost, instance + "/reconfigurations", "", `{"expected_generation":4,"settings":{"max_payload":null,"sync_interval":"always"}}`},
	}
	if len(calls) != len(expected) {
		t.Fatalf("expected %d calls, got %d: %+v", len(expected), len(calls), calls)
	}
	for index, want := range expected {
		if calls[index] != want {
			t.Errorf("call %d = %+v, want %+v", index, calls[index], want)
		}
	}
	for _, refused := range []ServiceReconfigurationRequest{
		{Parameters: map[string]int64{"instances": 3}},
		{ExpectedGeneration: 4},
		{ExpectedGeneration: 4, Parameters: map[string]int64{}, PostgreSQLParameters: map[string]*string{}},
	} {
		if _, refusal := client.PrepareServiceReconfiguration(ctx, testServiceInstanceID, refused); refusal == nil {
			t.Errorf("the prepare %+v is sent", refused)
		}
	}
	if _, refused := client.ConfirmServiceReconfiguration(ctx, testServiceInstanceID, testServiceReconfigurationID, ""); refused == nil {
		t.Fatal("a confirmation without the reviewed digest is sent")
	}
	if len(calls) != len(expected) {
		t.Fatalf("a refused request reached the platform: %+v", calls)
	}
}

// TestServiceSettingsAreReadAsThePlatformSendsThem proves the settings read:
// its address, the three kinds of setting with their options, bounds and
// pattern, and a service that has none, with the platform's reason.
func TestServiceSettingsAreReadAsThePlatformSendsThem(t *testing.T) {
	documents := []string{
		`{"instance_id":"i","name":"events","engine":"NATS","generation":5,"changeable":true,"needs_newer_version":false,"settings":[
			{"name":"sync_interval","engine_name":"sync_interval","title":"Write to the disk","description":"d","kind":"choice","value":"always",
			 "default":"2m","is_default":false,"options":[{"value":"always","title":"Before confirming","description":"o"}],"minimum":null,"maximum":null,"unit":"","pattern":null},
			{"name":"max_mib","engine_name":"max","title":"Largest","description":"d","kind":"number","value":"10","default":"10","is_default":true,
			 "options":[],"minimum":1,"maximum":64,"unit":"MiB","pattern":null},
			{"name":"origins","engine_name":"o","title":"Sites","description":"d","kind":"text","value":"*","default":"*","is_default":true,
			 "options":[],"minimum":null,"maximum":null,"unit":"","pattern":"^.+$"}]}`,
		`{"instance_id":"i","name":"events","engine":"NATS","generation":5,"changeable":false,"unchangeable_reason":"Update it first.","needs_newer_version":true,"settings":[]}`,
	}
	reads := 0
	client := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/org/service-admission/instances/"+testServiceInstanceID+"/settings" {
			t.Errorf("read %s %s", request.Method, request.URL.Path)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(documents[reads]))
		reads++
	})
	settings, readError := client.GetServiceSettings(context.Background(), testServiceInstanceID)
	if readError != nil {
		t.Fatal(readError)
	}
	if !settings.Changeable || settings.Generation != 5 || len(settings.Settings) != 3 ||
		settings.Settings[0].Kind != ServiceSettingChoice || settings.Settings[0].Options[0].Title != "Before confirming" || settings.Settings[0].Minimum != nil ||
		settings.Settings[1].Kind != ServiceSettingNumber || settings.Settings[1].Maximum == nil || *settings.Settings[1].Maximum != 64 ||
		settings.Settings[2].Kind != ServiceSettingText || settings.Settings[2].Pattern == nil {
		t.Fatalf("decoded = %+v", settings)
	}
	settings, readError = client.GetServiceSettings(context.Background(), testServiceInstanceID)
	if readError != nil || settings.Changeable || !settings.NeedsNewerVersion || settings.UnchangeableReason != "Update it first." {
		t.Fatalf("a service with no settings = %+v, %v", settings, readError)
	}
}
