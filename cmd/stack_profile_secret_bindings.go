package cmd

import (
	"context"
	"fmt"
	"strings"

	"ankra/internal/client"
)

// secretSlotParameterBindings turns --set-secret entries (name=secret, the
// secret given by its name, id or sentinel as 'ankra secrets list' shows it)
// into parameter bindings carrying the organisation secret's
// ${SECRET_SLOT:<id>} sentinel. The value never leaves Ankra: the platform
// checks the secret belongs to the organisation when the profile is
// applied, and substitutes the value only when it seals the manifest or
// addon values for delivery. Each reference is resolved against the
// organisation's secrets here, so a typo is named before anything is sent.
func secretSlotParameterBindings(ctx context.Context, setSecrets []string) ([]client.ParameterBinding, error) {
	bindings := []client.ParameterBinding{}
	for _, entry := range setSecrets {
		name, reference, splitError := splitParameterAssignment(entry, "--set-secret")
		if splitError != nil {
			return nil, withExitCode(exitUsage, splitError)
		}
		slot, resolveError := resolveSecretSlotWithinBudget(ctx, reference)
		if resolveError != nil {
			return nil, fmt.Errorf("--set-secret %q: %w", name, resolveError)
		}
		bindings = append(bindings, client.ParameterBinding{
			Name:     name,
			Value:    secretSlotSentinel(slot),
			Explicit: true,
		})
	}
	return bindings, nil
}

// secretSlotSentinel is the slot's sentinel as the platform reported it,
// built from its id when an older platform left the field out.
func secretSlotSentinel(slot *client.SecretSlot) string {
	if sentinel := strings.TrimSpace(slot.Sentinel); sentinel != "" {
		return sentinel
	}
	return "${SECRET_SLOT:" + slot.SlotID + "}"
}
