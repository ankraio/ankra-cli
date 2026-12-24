package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// `ankra services rotate-credential` runs here against the in-memory platform
// of managed_services_test.go, through the real client, so every test sees
// the exact prepare and confirm requests a real platform would receive.

// The platform's own sentences (cluster serviceruntime
// credentialrotationstatements.go), which the CLI must print as sent.
const (
	fakeRotationWhatHappens = "Ankra first reads that CloudNativePG owns the Secret postgresql-app in namespace orders-db and will create it " +
		"again, then deletes it on the service's cluster."
	fakeRotationBreaks      = "1 connected application environment connects with the owner credential (each marked as breaking in this review)."
	fakeRotationNotAffected = "Applications that connect with a database role of their own are not affected."
	fakeRotationOtherCopies = "Every other copy of the old password stops working too."
	fakeRotationHeal        = "Ankra's own check of the database reads the new Secret."
	fakeRotationConsumer    = "Connects with the owner credential. From the rotation until its next deploy it cannot open new connections to the database."
)

// servePrepareRotation answers a rotation prepare the way the platform does:
// a review with a fresh id, digest and expiry, refusing a request without the
// generation.
func (platform *fakeServicesPlatform) servePrepareRotation(writer http.ResponseWriter, bodyBytes []byte) {
	t := platform.t
	var body client.ServiceOwnerCredentialRotationRequest
	if decodeError := json.Unmarshal(bodyBytes, &body); decodeError != nil || body.ExpectedGeneration < 1 {
		fakeServiceJSON(t, writer, http.StatusUnprocessableEntity, map[string]any{"detail": "Invalid service admission request"})
		return
	}
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	if platform.rotations == nil {
		platform.rotations = map[string]map[string]any{}
	}
	id := fmt.Sprintf("d0000000-0000-4000-8000-%012d", len(platform.rotations)+1)
	plan := map[string]any{"schema_version": 1, "instance_id": fakeServiceInstanceID, "organisation_id": "o", "actor_id": "a",
		"service_name": "orders-db", "cluster_id": fakeServiceClusterID, "generation": body.ExpectedGeneration,
		"expires_at": "2026-12-12T10:10:00Z", "secret_name": "postgresql-app", "owner_role": "app", "secret_uid": "uid-1", "rotations": 0,
		"consumers": []any{map[string]any{"id": fakeServiceConsumerID, "application_id": fakeServiceApplication, "application_name": "storefront",
			"cluster_id": fakeServiceClusterID, "namespace": "orders", "on_service_cluster": true, "credential": "owner", "breaks": true,
			"statement": fakeRotationConsumer}},
		"breaking": 1,
		"statements": map[string]any{"what_happens": fakeRotationWhatHappens, "breaks": fakeRotationBreaks, "not_affected": fakeRotationNotAffected,
			"other_copies": fakeRotationOtherCopies, "heal": fakeRotationHeal}}
	if platform.rotationMethod != "" {
		plan["method"], plan["credential_generation"], plan["stack_name"] = platform.rotationMethod, 4, "orders-db"
		plan["secret_name"] = "valkey-credentials"
	}
	rotation := map[string]any{"id": id, "instance_id": fakeServiceInstanceID, "plan": plan, "digest": "sha256:" + strings.Repeat("c", 63) + fmt.Sprint(len(platform.rotations)),
		"state": "pending", "created_at": "2026-12-12T10:00:00Z", "expires_at": "2026-12-12T10:10:00Z", "confirmed_at": nil,
		"settled_at": nil, "outcome": nil, "effect": nil, "effective_at": nil}
	platform.rotations[id] = rotation
	fakeServiceJSON(t, writer, http.StatusOK, rotation)
}

// serveConfirmRotation answers a confirmation, first or repeated, with the
// next state and effect of rotationProgress (in_progress and awaiting when
// none is set), refusing a digest that is not the reviewed one.
func (platform *fakeServicesPlatform) serveConfirmRotation(writer http.ResponseWriter, id string, bodyBytes []byte) {
	t := platform.t
	var body struct{ Digest string }
	_ = json.Unmarshal(bodyBytes, &body)
	platform.mutex.Lock()
	defer platform.mutex.Unlock()
	stored, known := platform.rotations[id]
	switch {
	case !known:
		fakeServiceJSON(t, writer, http.StatusNotFound, map[string]any{"detail": "Service credential rotation not found"})
		return
	case platform.rotationConfirmConflict || body.Digest != stored["digest"]:
		fakeServiceJSON(t, writer, http.StatusConflict, map[string]any{"detail": "The rotation changed since it was reviewed; review it again"})
		return
	}
	if platform.rotationConfirms > 0 && platform.rotationAskFailures > 0 {
		platform.rotationAskFailures--
		fakeServiceJSON(t, writer, http.StatusBadGateway, map[string]any{"detail": "Bad gateway"})
		return
	}
	progress := [2]string{"in_progress", "awaiting"}
	if len(platform.rotationProgress) > 0 {
		progress = platform.rotationProgress[min(platform.rotationConfirms, len(platform.rotationProgress)-1)]
	}
	platform.rotationConfirms++
	confirmed := map[string]any{}
	for key, value := range stored {
		confirmed[key] = value
	}
	confirmed["state"], confirmed["effect"], confirmed["confirmed_at"] = progress[0], progress[1], "2026-12-12T10:01:00Z"
	if progress[1] == "taken" {
		confirmed["effective_at"] = "2026-12-12T10:02:00Z"
	}
	switch {
	case progress[0] == "settled" && progress[1] == "lapsed":
		confirmed["outcome"] = map[string]any{"secret": "refused", "note": "The cluster refused to delete postgresql-app.", "observed_at": "2026-12-12T10:01:01Z"}
	case progress[0] == "settled":
		confirmed["outcome"] = map[string]any{"secret": "regenerated", "note": "The readiness check passed with it.", "observed_at": "2026-12-12T10:09:00Z"}
	}
	fakeServiceJSON(t, writer, http.StatusOK, confirmed)
}

// TestServicesRotateCredentialShowsTheReviewAndConfirmsNothingWithReviewOnly
// proves the review: it is prepared with the generation the single read
// answered, every statement of the platform's is printed as sent with each
// connected environment and whether it breaks, nothing is confirmed, and
// under -o json stdout carries the review document alone.
func TestServicesRotateCredentialShowsTheReviewAndConfirmsNothingWithReviewOnly(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, stderr, runError := runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--review-only")
	if runError != nil {
		t.Fatalf("rotate-credential --review-only: %v\n%s", runError, stderr)
	}
	for _, sentence := range []string{fakeRotationWhatHappens, fakeRotationBreaks, fakeRotationNotAffected, fakeRotationOtherCopies,
		fakeRotationHeal, fakeRotationConsumer, "storefront", "BREAKS until its next deploy", "Nothing changed"} {
		if !strings.Contains(stdout, sentence) {
			t.Fatalf("the review does not show %q:\n%s", sentence, stdout)
		}
	}
	prepares := platform.requests(http.MethodPost, "/credential-rotations")
	if len(prepares) != 1 || prepares[0].body != `{"expected_generation":2}` {
		t.Fatalf("prepares = %+v", prepares)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("--review-only confirmed: %+v", confirms)
	}
	stdout, stderr, runError = runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--review-only", "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var document client.ServiceOwnerCredentialRotation
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil || document.Plan.Statements.Breaks != fakeRotationBreaks {
		t.Fatalf("stdout under -o json is not the review alone (%v):\n%s", decodeError, stdout)
	}
	if !strings.Contains(stderr, fakeRotationWhatHappens) {
		t.Fatalf("the human review goes to stderr under -o json:\n%s", stderr)
	}
}

// TestServicesRotateCredentialConfirmsOnlyWithAYes proves the confirmation:
// without a terminal and without --yes nothing is confirmed and it exits 4; a
// declined prompt exits 4; --yes confirms the reviewed digest once and prints
// the receipt; a 409 says nothing changed.
func TestServicesRotateCredentialConfirmsOnlyWithAYes(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	_, _, runError := runServicesCommand(t, platform, "", "rotate-credential", "orders-db")
	if exitCodeFor(runError) != exitCancelled || !strings.Contains(runError.Error(), "needs a yes") {
		t.Fatalf("no terminal and no --yes = %v", runError)
	}
	interactivePrompt(t)
	_, stderr, runError := runServicesCommand(t, platform, "n\n", "rotate-credential", "orders-db")
	if !errors.Is(runError, errCancelled) || !strings.Contains(stderr, "1 connected application environment breaks (marked above)") {
		t.Fatalf("a declined prompt = %v\n%s", runError, stderr)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("nothing is confirmed without a yes: %+v", confirms)
	}
	stdout, _, runError := runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--yes")
	if runError != nil {
		t.Fatal(runError)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 1 || !strings.Contains(confirms[0].body, `"digest":"sha256:`) {
		t.Fatalf("confirms = %+v", confirms)
	}
	if !strings.Contains(stdout, "is confirmed") || !strings.Contains(stdout, "awaiting") || !strings.Contains(stdout, "has not seen the new Secret yet") {
		t.Fatalf("the receipt:\n%s", stdout)
	}
	platform.rotationConfirmConflict = true
	_, _, runError = runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "nothing changed") {
		t.Fatalf("a refused confirmation = %v", runError)
	}
}

// TestServicesRotateCredentialWaitFollowsTheRotationUntilItSettles proves
// --wait: it asks again with the same digest until the rotation has settled
// and taken effect, printing the outcome, and a rotation that lapsed exits
// non-zero with what it came back with.
func TestServicesRotateCredentialWaitFollowsTheRotationUntilItSettles(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.rotationMethod = client.ServiceOwnerCredentialRotationGenerationBump
	platform.rotationProgress = [][2]string{{"in_progress", "awaiting"}, {"in_progress", "taken"}, {"settled", "taken"}}
	stdout, stderr, runError := runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--yes", "--wait")
	if runError != nil {
		t.Fatalf("--wait: %v\n%s", runError, stderr)
	}
	confirms := platform.requests(http.MethodPost, "/confirm")
	if len(confirms) != 3 {
		t.Fatalf("--wait asks until the rotation settles: %d confirmations", len(confirms))
	}
	for _, confirm := range confirms[1:] {
		if confirm.body != confirms[0].body {
			t.Fatalf("--wait asks with the reviewed digest: %q, then %q", confirms[0].body, confirm.body)
		}
	}
	for _, phrase := range []string{"raising the credential generation to 4 on stack orders-db", "State:", "settled", "regenerated",
		"Deploy each application marked as breaking above now"} {
		if !strings.Contains(stdout, phrase) {
			t.Fatalf("the receipt does not say %q:\n%s", phrase, stdout)
		}
	}
	lapsed := newFakeServicesPlatform(t)
	lapsed.rotationProgress = [][2]string{{"settled", "lapsed"}}
	_, _, runError = runServicesCommand(t, lapsed, "", "rotate-credential", "orders-db", "--yes", "--wait")
	if runError == nil || !strings.Contains(runError.Error(), "did not take effect") || !strings.Contains(runError.Error(), "refused") {
		t.Fatalf("a lapsed rotation = %v", runError)
	}
	// Without --wait a rotation the confirmation already answers as lapsed
	// (a PostgreSQL delete the cluster refused) fails too: nothing changed.
	stdout, _, runError = runServicesCommand(t, lapsed, "", "rotate-credential", "orders-db", "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "nothing changed") || !strings.Contains(stdout, "did not take effect") {
		t.Fatalf("a lapsed rotation without --wait = %v\n%s", runError, stdout)
	}
}

// TestServicesRotateCredentialWaitFollowsAPostgreSQLRotationAndOutlastsAFailedAsk
// proves --wait in the order a PostgreSQL rotation takes (settled as soon as
// its delete answered, its effect awaiting, then taken) and that an ask that
// fails is asked again rather than read as a failed rotation.
func TestServicesRotateCredentialWaitFollowsAPostgreSQLRotationAndOutlastsAFailedAsk(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.rotationProgress = [][2]string{{"settled", "awaiting"}, {"settled", "awaiting"}, {"settled", "taken"}}
	platform.rotationAskFailures = 1
	stdout, stderr, runError := runServicesCommand(t, platform, "", "rotate-credential", "orders-db", "--yes", "--wait")
	if runError != nil {
		t.Fatalf("--wait: %v\n%s", runError, stderr)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 4 {
		t.Fatalf("--wait asks until the effect is taken, once more after the failed ask: %d confirmations", len(confirms))
	}
	if !strings.Contains(stderr, "asking where it has got to failed") || !strings.Contains(stdout, "taken") {
		t.Fatalf("a failed ask is said and asked again:\n%s\n%s", stderr, stdout)
	}
}

// TestServicesRotateCredentialRefusesFlagsThatCannotGoTogether proves the
// usage refusals exit 2 before anything is prepared.
func TestServicesRotateCredentialRefusesFlagsThatCannotGoTogether(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	for _, arguments := range [][]string{{"--review-only", "--yes"}, {"--review-only", "--wait"}, {"--yes", "--wait", "--timeout", "0s"},
		{"--yes", "--timeout", "1m"}} {
		_, _, runError := runServicesCommand(t, platform, "", append([]string{"rotate-credential", "orders-db"}, arguments...)...)
		if exitCodeFor(runError) != exitUsage {
			t.Fatalf("%v = %v, want exit 2", arguments, runError)
		}
	}
	if prepares := platform.requests(http.MethodPost, "/credential-rotations"); len(prepares) != 0 {
		t.Fatalf("a usage refusal prepared a review: %+v", prepares)
	}
}

// TestServiceRotationSaysHowEachEnvironmentRecovers proves the review does
// not tell a person to deploy an environment a deploy cannot fix: one on
// another cluster breaks until the new credential is copied to it by hand.
func TestServiceRotationSaysHowEachEnvironmentRecovers(t *testing.T) {
	if breaks := serviceRotationConsumerBreaks(client.ServiceOwnerCredentialRotationConsumer{Credential: "owner"}); breaks != "BREAKS until its next deploy" {
		t.Fatalf("an environment on the owner credential: %q", breaks)
	}
	if breaks := serviceRotationConsumerBreaks(client.ServiceOwnerCredentialRotationConsumer{Credential: "other_cluster"}); !strings.Contains(breaks, "copied to it by hand") {
		t.Fatalf("an environment on another cluster: %q", breaks)
	}
}
