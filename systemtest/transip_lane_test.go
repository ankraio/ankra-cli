package systemtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTransIPAnkra is an ankra whose platform and TransIP account keep state:
// $FAKE_DIR/ankra holds one "<id> <name> <created|imported> <TransIP's id>"
// line per cluster Ankra lists, $FAKE_DIR/account one "<TransIP's id> <name>"
// line per cluster that runs at TransIP. A create adds to both, a disconnect
// takes the cluster out of Ankra only, a delete out of both.
//
// Files that change its answers: account-unreadable and account-incomplete
// (the discover listing), import-fails-once, delete-leaves-account (a delete
// that removes Ankra's record only) and delete-ignores-provenance.
const fakeTransIPAnkra = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_DIR/calls"
touch "$FAKE_DIR/ankra" "$FAKE_DIR/account"
command="$*"
flag() {
  wanted="$1"; shift
  while [ $# -gt 0 ]; do
    if [ "$1" = "$wanted" ]; then printf '%s' "$2"; return; fi
    shift
  done
}
drop() { grep -v "$2" "$FAKE_DIR/$1" > "$FAKE_DIR/$1.next"; mv "$FAKE_DIR/$1.next" "$FAKE_DIR/$1"; }
case "$command" in
  "cluster list -o json")
    awk 'BEGIN{printf "["} {printf "%s{\"id\":\"%s\",\"name\":\"%s\"}", (NR>1?",":""), $1, $2} END{print "]"}' "$FAKE_DIR/ankra" ;;
  "cluster list"*)
    echo "│ NAME │ STATE │ KUBEVERSION │"
    while read -r id name rest; do echo "│ $name │ online │ $(cat "$FAKE_DIR/version" 2>/dev/null) │"; done < "$FAKE_DIR/ankra" ;;
  "cluster managed options "*) cat "$FAKE_DIR/options.json" ;;
  "cluster managed discover "*)
    [ ! -f "$FAKE_DIR/account-unreadable" ] || exit 1
    incomplete=false
    [ ! -f "$FAKE_DIR/account-incomplete" ] || incomplete=true
    printf '{"clusters":['
    separator=""
    while read -r provider_id name; do
      imported=false
      if grep -q " $provider_id\$" "$FAKE_DIR/ankra"; then imported=true; fi
      printf '%s{"provider_cluster_id":"%s","name":"%s","already_imported":%s}' "$separator" "$provider_id" "$name" "$imported"
      separator=","
    done < "$FAKE_DIR/account"
    printf '],"incomplete":%s}\n' "$incomplete" ;;
  "cluster managed status "*)
    awk -v id="$4" '$1==id{printf "{\"provider_cluster_id\":\"%s\"}\n", $4}' "$FAKE_DIR/ankra" ;;
  "cluster managed create "*)
    echo "id-created $(flag --name "$@") created k8new" >> "$FAKE_DIR/ankra"
    echo "k8new $(flag --name "$@" | cut -c1-21)" >> "$FAKE_DIR/account"
    flag --kubernetes-version "$@" > "$FAKE_DIR/version"
    echo 1 > "$FAKE_DIR/nodes"
    echo "  Cluster ID: id-created" ;;
  "cluster managed import "*)
    if [ -f "$FAKE_DIR/import-fails-once" ]; then
      rm "$FAKE_DIR/import-fails-once"
      echo "Error: importing managed cluster: status 502" >&2
      exit 1
    fi
    provider_id="$(flag --provider-cluster-id "$@")"
    echo "id-of-$provider_id $(flag --name "$@") imported $provider_id" >> "$FAKE_DIR/ankra"
    echo "  Cluster ID: id-of-$provider_id" ;;
  "cluster managed disconnect "*) drop ankra "^$4 " ;;
  "cluster managed delete "*)
    line="$(grep "^$4 " "$FAKE_DIR/ankra")"
    case "$line $command" in
      *" imported "*"--force"*|*" created "*) ;;
      *)
        if [ ! -f "$FAKE_DIR/delete-ignores-provenance" ]; then
          echo "Error: deprovision managed cluster: status 400: Imported managed clusters require explicit force to delete the provider cluster; use disconnect to retain it" >&2
          exit 1
        fi ;;
    esac
    drop ankra "^$4 "
    if [ -f "$FAKE_DIR/delete-leaves-account" ]; then rm "$FAKE_DIR/delete-leaves-account"; else drop account "^${line##* } "; fi ;;
  "cluster managed node-pool scale "*) flag --count "$@" > "$FAKE_DIR/nodes" ;;
  "cluster managed node-pool add "*) echo 3 > "$FAKE_DIR/nodes" ;;
  "cluster managed node-pool delete "*) echo 1 > "$FAKE_DIR/nodes" ;;
  "cluster managed upgrade "*)
    flag --version "$@" > "$FAKE_DIR/version"
    echo "Managed cluster $4 upgrade to Kubernetes $(flag --version "$@") started."
    echo "Operation: 0d7e7c1e-5d55-4c39-8f43-2a9b7c4f1e20 (follow it with 'ankra cluster operations list 0d7e7c1e-5d55-4c39-8f43-2a9b7c4f1e20')" ;;
  "cluster operations list -o json") echo "[]" ;;
  "cluster operations list "*" -o json") echo '{"execution":{"id":"'"$4"'","status":"success"},"steps":[]}' ;;
  "cluster get nodes "*"-o json"*) echo '{"resource_responses":[{"items":[]}]}' ;;
  "cluster get nodes"*) i=0; while [ "$i" -lt "$(cat "$FAKE_DIR/nodes" 2>/dev/null || echo 1)" ]; do echo "node-$i Ready"; i=$((i+1)); done ;;
esac
exit 0
`

const transIPOptions = `{"version_options":[{"version":"1.9.4"},{"version":"1.34.1","is_default":true},{"version":"1.34.0"},{"version":"1.33.5"},{"version":"1.33.4"}]}`

var transIPEnvironment = map[string]string{
	"TRANSIP_CREDENTIAL_ID":  "transip-credential",
	"RUN_ID":                 "261204160000",
	"TRANSIP_ONLINE_TIMEOUT": "2",
	"ONLINE_TIMEOUT":         "2",
	"DEPROVISION_TIMEOUT":    "2",
	"TRANSIP_LEAK_TIMEOUT":   "1",
}

func (run laneRun) stateFile(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(run.fakeDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// wantNoResult fails on any result line that starts with one of the outcomes.
func (run laneRun) wantNoResult(t *testing.T, outcomes ...string) {
	t.Helper()
	for _, line := range run.results {
		for _, outcome := range outcomes {
			if strings.HasPrefix(line, outcome) {
				t.Errorf("unexpected result %q", line)
			}
		}
	}
	if t.Failed() {
		t.Logf("output:\n%s", run.output)
	}
}

// TestTransIPLaneEndToEnd runs the whole lane: every step passes, and both
// Ankra and the TransIP account are as they were before it. A cluster with
// another name in the same account is never touched.
func TestTransIPLaneEndToEnd(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"options.json": transIPOptions,
		"ankra":        "id-shop shop created k8shop\n",
		"account":      "k8shop shop\n",
	}, transIPEnvironment, "run_managed_provider transip\n")

	run.wantNoResult(t, "FAIL", "UNASSERTED", "SKIP")
	for _, step := range []string{
		"managed/transip online",
		"managed/transip node-pool scale up 1->3",
		"managed/transip node-pool add",
		"managed/transip k8s upgrade -> 1.34.1",
		"managed/transip disconnect (still running at TransIP",
		"managed/transip import (online",
		"managed/transip delete of an imported cluster without --force is refused",
		"managed/transip delete -> removed",
		"managed/transip nothing left in the TransIP account",
	} {
		run.wantResult(t, step, "PASS")
	}
	if !strings.Contains(run.calls, "--kubernetes-version 1.33.5") {
		t.Errorf("the create did not pin the newest version of the minor before the newest; calls:\n%s", run.calls)
	}
	if strings.Contains(run.output, "force-delete fallback") {
		t.Errorf("the delete needed its fallback; output:\n%s", run.output)
	}
	if got := run.stateFile(t, "ankra"); got != "id-shop shop created k8shop\n" {
		t.Errorf("Ankra holds %q after the run, want only the cluster that was there", got)
	}
	if got := run.stateFile(t, "account"); got != "k8shop shop\n" {
		t.Errorf("the TransIP account holds %q after the run, want only the cluster that was there", got)
	}
}

// TestTransIPSweepRemovesWhatAKilledRunLeft: a run killed while its cluster
// was in Ankra leaves it there; one killed between the disconnect and the
// import leaves a cluster only TransIP knows. The next run removes both, and
// nothing whose name is not the lane's.
func TestTransIPSweepRemovesWhatAKilledRunLeft(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"ankra": "id-shop shop created k8shop\n" +
			"id-left systest-transip-261201030000 created k8left\n" +
			"id-doks systest-doks-261201030000 created doks-1\n",
		"account": "k8shop shop\nk8left systest-transip-26120\nk8lost systest-transip-26113\nk8mine systest-transipx\n",
	}, transIPEnvironment, `transip_sweep managed/transip
`)
	run.wantResult(t, "sweep removed leftover clusters", "PASS", "systest-transip-261201030000", "k8lost")
	run.wantNoResult(t, "FAIL", "UNASSERTED")
	if got, want := run.stateFile(t, "ankra"), "id-shop shop created k8shop\nid-doks systest-doks-261201030000 created doks-1\n"; got != want {
		t.Errorf("Ankra holds %q, want %q", got, want)
	}
	if got, want := run.stateFile(t, "account"), "k8shop shop\nk8mine systest-transipx\n"; got != want {
		t.Errorf("the TransIP account holds %q, want %q", got, want)
	}
}

// TestTransIPUnreadableAccountIsNotAClean: an account that could not be read,
// or was read in part, cannot say that nothing is left.
func TestTransIPUnreadableAccountIsNotAClean(t *testing.T) {
	for _, state := range []string{"account-unreadable", "account-incomplete"} {
		t.Run(state, func(t *testing.T) {
			run := runLaneOn(t, fakeTransIPAnkra, map[string]string{state: "", "account": ""}, transIPEnvironment, `
transip_sweep managed/transip
transip_assert_nothing_left managed/transip
`)
			run.wantResult(t, "managed/transip sweep", "UNASSERTED", "could not be read")
			run.wantResult(t, "nothing left in the TransIP account", "UNASSERTED", "could not be read")
			run.wantNoResult(t, "PASS")
		})
	}
}

// TestTransIPClusterLeftAfterTheDeleteFailsAndIsRemoved: the delete took the
// cluster out of Ankra only. The run fails on it, and removes it.
func TestTransIPClusterLeftAfterTheDeleteFailsAndIsRemoved(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"options.json":          transIPOptions,
		"delete-leaves-account": "",
	}, transIPEnvironment, "run_managed_provider transip\n")
	run.wantResult(t, "left in the TransIP account after the delete", "FAIL", "k8new")
	run.wantResult(t, "sweep removed leftover clusters", "PASS", "k8new")
	if got := run.stateFile(t, "account"); got != "" {
		t.Errorf("the TransIP account still holds %q", got)
	}
}

// TestTransIPUnnamedClusterFailsTheRunAndIsKept: a create that was cut short
// leaves a cluster without a name, which TransIP lists under its own id. The
// run names it and does not touch it: it may be somebody else's. One that is
// in Ankra is not a leak.
func TestTransIPUnnamedClusterFailsTheRunAndIsKept(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"ankra":   "id-shop shop imported k8shop\n",
		"account": "k8shop k8shop\nk8half k8half\nk8named k8half\n",
	}, transIPEnvironment, `transip_assert_nothing_left managed/transip
`)
	run.wantResult(t, "clusters without a name that are not in Ankra: k8half;", "FAIL")
	run.wantNoResult(t, "PASS", "UNASSERTED")
	if got, want := run.stateFile(t, "account"), "k8shop k8shop\nk8half k8half\nk8named k8half\n"; got != want {
		t.Errorf("the TransIP account holds %q, want it untouched: %q", got, want)
	}
}

// TestTransIPFailedImportLeavesNothingBehind: the cluster was disconnected and
// its import failed, so Ankra no longer knows it and the ordinary delete has
// nothing to delete.
func TestTransIPFailedImportLeavesNothingBehind(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"options.json":      transIPOptions,
		"import-fails-once": "",
	}, transIPEnvironment, "run_managed_provider transip\n")
	run.wantResult(t, "managed/transip import", "FAIL")
	run.wantResult(t, "sweep removed leftover clusters", "PASS", "k8new")
	run.wantResult(t, "nothing left in the TransIP account", "PASS")
	if got := run.stateFile(t, "account"); got != "" {
		t.Errorf("the TransIP account still holds %q", got)
	}
}

// TestTransIPPlainDeleteOfAnImportedClusterHasToBeRefused: an accepted one
// deleted a cluster Ankra did not create without being told to.
func TestTransIPPlainDeleteOfAnImportedClusterHasToBeRefused(t *testing.T) {
	run := runLaneOn(t, fakeTransIPAnkra, map[string]string{
		"options.json":              transIPOptions,
		"delete-ignores-provenance": "",
	}, transIPEnvironment, "run_managed_provider transip\n")
	run.wantResult(t, "delete of an imported cluster without --force was accepted", "FAIL")
}

func TestTransIPVersionsComeFromTransIPsList(t *testing.T) {
	cases := []struct{ name, options, want string }{
		{"the newest, from the newest of the minor before it", transIPOptions, "create=1.33.5 upgrade=1.34.1"},
		{"one minor", `{"version_options":[{"version":"1.34.9"},{"version":"1.34.10"},{"version":"1.34.8"}]}`, "create=1.34.9 upgrade=1.34.10"},
		{"only one version", `{"version_options":[{"version":"1.34.1"}]}`, "create=1.34.1 upgrade="},
		{"no version", `{"version_options":[]}`, "unreadable"},
		{"not a listing", `oops`, "unreadable"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			run := runLaneOn(t, fakeTransIPAnkra, map[string]string{"options.json": testCase.options}, transIPEnvironment, `
if transip_pick_versions; then echo "create=$TRANSIP_CREATE_VERSION upgrade=$TRANSIP_UPGRADE_VERSION"; else echo unreadable; fi
`)
			if got := strings.TrimSpace(run.output); got != testCase.want {
				t.Errorf("got %q, want %q", got, testCase.want)
			}
		})
	}
}
