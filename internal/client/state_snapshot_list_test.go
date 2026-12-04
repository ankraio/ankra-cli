package client

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// stateSnapshotListGolden is a GET .../state-snapshots body in the shape the
// cluster's openapi.json declares (StateSnapshotListResponse,
// StateSnapshotListItem, StateSnapshotVault; ankra-hn630j.3): a verified
// pre-upgrade capture in the organisation's own vault, a restorable stop
// capture kept in the Ankra-managed vault, a failed capture that never
// reached a vault, and a trigger this CLI does not know yet.
const stateSnapshotListGolden = `{"cluster_id":"0b7c4d0c-1111-4111-8111-111111111111","snapshots":[` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000004","trigger":"pre_upgrade_worker","trigger_description":"Unknown trigger \"pre_upgrade_worker\"",` +
	`"status":"captured","distribution":"k3s","kube_version":"v1.34.1+k3s1","target_kube_version":null,"verification":"unknown",` +
	`"created_at":"2026-11-30T12:00:00Z","captured_at":"2026-11-30T12:01:00Z","restored_at":null,"expires_at":null,` +
	`"size_bytes":1048576,"restorable":false,"not_restorable_reason":"This version of Ankra does not know its trigger, so it never restores it.",` +
	`"execution_id":null,"vault":{"id":null,"name":null,"ownership":"another_project"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000003","trigger":"pre_upgrade","trigger_description":"Before upgrading the control plane to v1.34.1+k3s1",` +
	`"status":"captured","distribution":"k3s","kube_version":"v1.33.4+k3s1","target_kube_version":"v1.34.1+k3s1","verification":"verified",` +
	`"created_at":"2026-11-30T10:00:00Z","captured_at":"2026-11-30T10:02:00Z","restored_at":null,"expires_at":"2026-12-30T10:02:00Z",` +
	`"size_bytes":12939264,"restorable":false,"not_restorable_reason":"A capture taken before an upgrade cannot be restored by a start yet.",` +
	`"execution_id":"9e1d2c3b-0000-4000-8000-000000000001","vault":{"id":"7a6b5c4d-0000-4000-8000-000000000001","name":"prod-vault","ownership":"organisation"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000002","trigger":"stop","trigger_description":"When the cluster was stopped",` +
	`"status":"captured","distribution":"kubeadm","kube_version":"v1.33.4","target_kube_version":null,"verification":"not_read_back",` +
	`"created_at":"2026-11-29T18:00:00Z","captured_at":"2026-11-29T18:00:40Z","restored_at":null,"expires_at":null,` +
	`"size_bytes":4096,"restorable":true,"not_restorable_reason":null,` +
	`"execution_id":null,"vault":{"id":null,"name":null,"ownership":"ankra_managed"}},` +
	`{"id":"5f3a1c2e-0000-4000-8000-000000000001","trigger":"scheduled","trigger_description":"Routine backup of the running cluster",` +
	`"status":"failed","distribution":"k3s","kube_version":null,"target_kube_version":null,"verification":"failed",` +
	`"created_at":"2026-11-29T06:00:00Z","captured_at":null,"restored_at":null,"expires_at":null,` +
	`"size_bytes":null,"restorable":false,"not_restorable_reason":"Its capture failed.","execution_id":null,"vault":null}` +
	`],"limit":4,"truncated":true}`

// The property names of the cluster's openapi.json schemas, copied from
// StateSnapshotListResponse, StateSnapshotListItem and StateSnapshotVault.
var (
	stateSnapshotListResponseProperties = []string{"cluster_id", "snapshots", "limit", "truncated"}
	stateSnapshotListItemProperties     = []string{
		"id", "trigger", "trigger_description", "status", "distribution", "kube_version",
		"target_kube_version", "verification", "created_at", "captured_at", "restored_at", "expires_at",
		"size_bytes", "restorable", "not_restorable_reason", "execution_id", "vault",
	}
	stateSnapshotVaultProperties = []string{"id", "name", "ownership"}
)

// jsonFieldNames lists the JSON names a struct declares, skipping fields
// tagged out of JSON.
func jsonFieldNames(value any) []string {
	var names []string
	reflected := reflect.TypeOf(value)
	for index := 0; index < reflected.NumField(); index++ {
		name := strings.Split(reflected.Field(index).Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedCopy(values []string) []string {
	copied := append([]string(nil), values...)
	sort.Strings(copied)
	return copied
}

func TestStateSnapshotListTypesCarryEveryOpenAPIProperty(t *testing.T) {
	for _, check := range []struct {
		name  string
		value any
		want  []string
	}{
		{"StateSnapshotList", StateSnapshotList{}, stateSnapshotListResponseProperties},
		{"StateSnapshot", StateSnapshot{}, stateSnapshotListItemProperties},
		{"StateSnapshotVault", StateSnapshotVault{}, stateSnapshotVaultProperties},
	} {
		if got, want := jsonFieldNames(check.value), sortedCopy(check.want); !reflect.DeepEqual(got, want) {
			t.Errorf("%s declares %v; the openapi schema has %v", check.name, got, want)
		}
	}
}

func TestListStateSnapshotsReadsTheProviderRouteWithTheLimit(t *testing.T) {
	var requestedPath, requestedQuery, requestedMethod string
	list, listError := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		requestedMethod, requestedPath, requestedQuery = request.Method, request.URL.Path, request.URL.RawQuery
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(stateSnapshotListGolden))
	}).ListStateSnapshots(context.Background(), "hetzner", "c1", 4)
	if listError != nil {
		t.Fatalf("list: %v", listError)
	}
	if requestedMethod != http.MethodGet || requestedPath != "/api/v1/clusters/hetzner/c1/state-snapshots" ||
		requestedQuery != "limit=4" {
		t.Fatalf("request = %s %s?%s", requestedMethod, requestedPath, requestedQuery)
	}
	if !list.Truncated || list.Limit != 4 || len(list.Snapshots) != 4 {
		t.Fatalf("envelope = %+v", list)
	}
	unknown, upgrade, stop, failed := list.Snapshots[0], list.Snapshots[1], list.Snapshots[2], list.Snapshots[3]
	if unknown.Trigger != "pre_upgrade_worker" || unknown.Vault == nil || unknown.Vault.Ownership != "another_project" ||
		unknown.Vault.Name != nil {
		t.Fatalf("an unknown trigger must decode as it was sent: %+v", unknown)
	}
	if upgrade.TargetKubeVersion == nil || *upgrade.TargetKubeVersion != "v1.34.1+k3s1" || upgrade.Verification != "verified" ||
		upgrade.Vault == nil || upgrade.Vault.Name == nil || *upgrade.Vault.Name != "prod-vault" ||
		upgrade.SizeBytes == nil || *upgrade.SizeBytes != 12939264 {
		t.Fatalf("pre-upgrade capture = %+v", upgrade)
	}
	if !stop.Restorable || stop.NotRestorableReason != nil || stop.CapturedAt == nil {
		t.Fatalf("stop capture = %+v", stop)
	}
	if failed.Vault != nil || failed.SizeBytes != nil || failed.CapturedAt != nil || failed.NotRestorableReason == nil {
		t.Fatalf("failed capture = %+v", failed)
	}
	if got := string(list.ResponseDocument().RawJSON()); got != stateSnapshotListGolden {
		t.Fatalf("the raw document is not the platform's answer:\n%s", got)
	}
}

func TestListStateSnapshotsWithoutALimitLeavesThePlatformDefault(t *testing.T) {
	var requestedQuery string
	_, listError := newTestClient(t, func(writer http.ResponseWriter, request *http.Request) {
		requestedQuery = request.URL.RawQuery
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"cluster_id":"c1","snapshots":[],"limit":50,"truncated":false}`))
	}).ListStateSnapshots(context.Background(), "ankracloud", "c1", 0)
	if listError != nil {
		t.Fatalf("list: %v", listError)
	}
	if requestedQuery != "" {
		t.Fatalf("query = %q, want none", requestedQuery)
	}
}

func TestListStateSnapshotsGoldenRoundTripsThroughTheTypes(t *testing.T) {
	var list StateSnapshotList
	if decodeError := json.Unmarshal([]byte(stateSnapshotListGolden), &list); decodeError != nil {
		t.Fatalf("decode: %v", decodeError)
	}
	encoded, encodeError := json.Marshal(list)
	if encodeError != nil {
		t.Fatalf("encode: %v", encodeError)
	}
	var want, got any
	_ = json.Unmarshal([]byte(stateSnapshotListGolden), &want)
	_ = json.Unmarshal(encoded, &got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the types drop or change a field:\n got %s\nwant %s", encoded, stateSnapshotListGolden)
	}
}
