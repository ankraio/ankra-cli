package cmd

import (
	"context"
	"strings"
	"testing"

	"ankra/internal/client"
)

const secretBindingSlotID = "6f1d0d3e-8f7a-4f2b-9c69-0a54d6f5a111"

// stackProfileSecretBindingMock answers the instantiate call and the
// organisation secret listing --set-secret resolves against.
type stackProfileSecretBindingMock struct {
	stackProfileMock
	slots []client.SecretSlot
}

func (m *stackProfileSecretBindingMock) ListSecretSlots(ctx context.Context) (*client.SecretSlotListResult, error) {
	return &client.SecretSlotListResult{Slots: m.slots}, nil
}

func secretBindingSlots() []client.SecretSlot {
	return []client.SecretSlot{{
		SlotID:   secretBindingSlotID,
		Label:    "cms-jwt-secret",
		Sentinel: "${SECRET_SLOT:" + secretBindingSlotID + "}",
	}}
}

func TestStackProfilesApplyBindsOrganisationSecretByName(t *testing.T) {
	resetStackProfileApplyFlags(t)
	mock := &stackProfileSecretBindingMock{slots: secretBindingSlots()}
	setMockClient(t, mock)

	_ = captureStdout(t, func() {
		_, _ = executeCommand("stack-profiles", "apply", "profile-1",
			"--cluster", testClusterUUID,
			"--set-secret", "manifest.cms-env.stringData.JWT_SECRET=cms-jwt-secret",
		)
	})

	if mock.instantiateRequest == nil {
		t.Fatal("expected InstantiateStackProfile to be called")
	}
	bindings := map[string]client.ParameterBinding{}
	for _, binding := range mock.instantiateRequest.Parameters {
		bindings[binding.Name] = binding
	}
	bound := bindings["manifest.cms-env.stringData.JWT_SECRET"]
	if bound.Value != "${SECRET_SLOT:"+secretBindingSlotID+"}" || !bound.Explicit {
		t.Fatalf("binding = %+v, want the secret's sentinel", bound)
	}
}

func TestStackProfilesApplyBindsOrganisationSecretByID(t *testing.T) {
	resetStackProfileApplyFlags(t)
	mock := &stackProfileSecretBindingMock{slots: secretBindingSlots()}
	setMockClient(t, mock)

	_ = captureStdout(t, func() {
		_, _ = executeCommand("stack-profiles", "apply", "profile-1",
			"--cluster", testClusterUUID,
			"--set-secret", "jwt="+secretBindingSlotID,
		)
	})

	if mock.instantiateRequest == nil || len(mock.instantiateRequest.Parameters) != 1 ||
		mock.instantiateRequest.Parameters[0].Value != "${SECRET_SLOT:"+secretBindingSlotID+"}" {
		t.Fatalf("request = %+v, want the secret's sentinel bound to jwt", mock.instantiateRequest)
	}
}

func TestStackProfilesApplyRefusesUnknownOrganisationSecret(t *testing.T) {
	resetStackProfileApplyFlags(t)
	mock := &stackProfileSecretBindingMock{slots: secretBindingSlots()}
	setMockClient(t, mock)

	_, err := executeCommand("stack-profiles", "apply", "profile-1",
		"--cluster", testClusterUUID,
		"--set-secret", "jwt=no-such-secret",
	)
	if err == nil {
		t.Fatal("expected an error for a secret the organisation does not have")
	}
	if exitCodeFor(err) != exitNotFound {
		t.Errorf("exit code = %d, want %d", exitCodeFor(err), exitNotFound)
	}
	if !strings.Contains(err.Error(), `--set-secret "jwt"`) {
		t.Errorf("error must name the parameter, got %v", err)
	}
	if mock.instantiateRequest != nil {
		t.Error("expected no API call when a secret reference cannot be resolved")
	}
}

func TestSecretSlotParameterBindingsRefusesEntryWithoutName(t *testing.T) {
	_, err := secretSlotParameterBindings(context.Background(), []string{"cms-jwt-secret"})
	if err == nil || exitCodeFor(err) != exitUsage {
		t.Fatalf("expected a usage error for an entry without name=, got %v", err)
	}
}

func TestSecretSlotSentinelFallsBackToTheSlotID(t *testing.T) {
	sentinel := secretSlotSentinel(&client.SecretSlot{SlotID: secretBindingSlotID})
	if sentinel != "${SECRET_SLOT:"+secretBindingSlotID+"}" {
		t.Fatalf("sentinel = %q", sentinel)
	}
}
