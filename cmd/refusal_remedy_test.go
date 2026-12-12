package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ankra/internal/client"
)

const refusalCredentialID = "0b7c4d03-5f6a-4b8c-9d0e-1f2a3b4c5d6e"

func TestRefusalRemedyLinePerKind(t *testing.T) {
	limits := func(values map[string]int64) *client.RefusalTarget { return &client.RefusalTarget{Limits: values} }
	for _, testCase := range []struct {
		name   string
		remedy client.RefusalRemedy
		want   string
	}{
		{"quota on the built-in account", client.RefusalRemedy{Kind: client.RemedyRequestQuota, CredentialSource: client.RefusalCredentialBuiltIn,
			Target: limits(map[string]int64{"cores": 14, "memory_mebibytes": 28673})},
			"Request a higher limit with: ankra cluster managed quota request --cores 14 --memory-gb 29"},
		{"quota on a stored credential", client.RefusalRemedy{Kind: client.RemedyRequestQuota, CredentialSource: client.RefusalCredentialStored,
			CredentialID: refusalCredentialID, Target: limits(map[string]int64{"servers": 12, "storage_gibibytes": 500, "private_networks": 3})},
			"Request a higher limit with: ankra cluster managed quota request --credential-id " + refusalCredentialID +
				" --servers 12 --storage-gb 500 --private-networks 3"},
		{"quota on an unknown credential", client.RefusalRemedy{Kind: client.RemedyRequestQuota, CredentialSource: client.RefusalCredentialUnknown,
			Target: limits(map[string]int64{"cores": 14})},
			"Request a higher limit with: ankra cluster managed quota request --credential-id <credential id> --cores 14\n" +
				"Ankra could not tell which Ankra Cloud credential this is about. Put its id in --credential-id: " +
				"without it the request raises the limits of the organisation's built-in account."},
		{"a credential id that is not one shell word", client.RefusalRemedy{Kind: client.RemedyRequestQuota,
			CredentialSource: client.RefusalCredentialStored, CredentialID: "a; reboot", Target: limits(map[string]int64{"cores": 14})},
			"Request a higher limit with: ankra cluster managed quota request --credential-id 'a; reboot' --cores 14"},
		{"a limit the command has no flag for", client.RefusalRemedy{Kind: client.RemedyRequestQuota,
			Target: limits(map[string]int64{"cores": 14, "quantum_cores": 2})}, ""},
		{"quota raised at the provider", client.RefusalRemedy{Kind: client.RemedyRequestQuota, Instruction: "Raise the limit in the provider's console."},
			"Raise the limit in the provider's console."},
		{"quota raised at the provider's page", client.RefusalRemedy{Kind: client.RemedyRequestQuota, Instruction: "Ask the provider.",
			Target: &client.RefusalTarget{URL: "https://example.com/quotas"}}, "Ask the provider. https://example.com/quotas"},
		{"merge train", client.RefusalRemedy{Kind: client.RemedyUseMergeTrain, Target: &client.RefusalTarget{PullRequestNumber: 12}},
			"Add it to the merge train, from a checkout of the repository: ankra pipeline train add 12"},
		{"merge train without a pull request", client.RefusalRemedy{Kind: client.RemedyUseMergeTrain}, ""},
		{"fix input", client.RefusalRemedy{Kind: client.RemedyFixInput, Target: &client.RefusalTarget{URL: "https://example.com/pull/12"}},
			"Fix it at: https://example.com/pull/12"},
		{"grant permission", client.RefusalRemedy{Kind: client.RemedyGrantPermission, RequiredPermission: "clusters.write"},
			"This needs the clusters.write permission: ask an organisation admin for it."},
		{"change plan", client.RefusalRemedy{Kind: client.RemedyChangePlan, Instruction: "Pick a smaller plan."}, "Pick a smaller plan."},
		{"free capacity", client.RefusalRemedy{Kind: client.RemedyFreeCapacity}, ""},
		{"wait", client.RefusalRemedy{Kind: client.RemedyWait}, ""},
		{"none", client.RefusalRemedy{Kind: client.RemedyNone, Instruction: "ignored"}, ""},
		{"a kind this CLI does not know", client.RefusalRemedy{Kind: "ring_a_bell", Instruction: "ignored"}, ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			lines := refusalRemedyLines(&client.Refusal{Code: "refused", Remedy: testCase.remedy}, "The sentence.")
			if got := strings.Join(lines, "\n"); got != testCase.want {
				t.Errorf("got  %q\nwant %q", got, testCase.want)
			}
		})
	}
}

func TestRefusalRemedyIsNotSaidTwice(t *testing.T) {
	quota := client.RefusalRemedy{Kind: client.RemedyRequestQuota, Target: &client.RefusalTarget{Limits: map[string]int64{"cores": 14}}}
	train := client.RefusalRemedy{Kind: client.RemedyUseMergeTrain, Target: &client.RefusalTarget{PullRequestNumber: 12}}
	refused := &client.Refusal{Remedy: quota, Additional: []client.Refusal{{Remedy: quota}, {Remedy: train}}}

	if lines := refusalRemedyLines(refused, "Too many cores."); len(lines) != 2 {
		t.Errorf("a remedy shared by two refusals is one line: %q", lines)
	}
	refused.Additional = append(refused.Additional, client.Refusal{Remedy: client.RefusalRemedy{Kind: client.RemedyRequestQuota,
		Target: &client.RefusalTarget{Limits: map[string]int64{"cores": 15}}}})
	printed := "Too many cores. Request a higher limit with `ankra cluster managed quota request --cores 14`."
	if lines := refusalRemedyLines(refused, printed); len(lines) != 1 || !strings.Contains(lines[0], "train add 12") {
		t.Errorf("a command the sentence already carries must not be printed again: %q", lines)
	}
}

func TestARemedyThatOnlyStartsLikeThePrintedOneIsStillSaid(t *testing.T) {
	for text, want := range map[string]bool{
		"Run ankra pipeline train add 1.":                                true,
		"Run ankra pipeline train add 1":                                 true,
		"Run ankra pipeline train add 12.":                               false,
		"Run ankra pipeline train add 1 --head-sha abc":                  false,
		"Not ankra pipeline train add 12 but ankra pipeline train add 1": true,
	} {
		if got := isStatedIn(text, "ankra pipeline train add 1"); got != want {
			t.Errorf("%q: stated %v, want %v", text, got, want)
		}
	}
}

// The refusal has to survive the request, the command's own wrapping and the
// exit code to reach the terminal.
func TestRefusalReachesTheTerminalFromEveryWriteLane(t *testing.T) {
	status, body := http.StatusBadRequest, `{"detail":"The change needs 8 cores and 6 are left.","refusal":{"code":"quota_exceeded",`+
		`"message":"The change needs 8 cores and 6 are left.","limit":{"dimension":"cores","limit":10,"in_use":4,"needed":8,"unit":"count"},`+
		`"remedy":{"kind":"request_quota","target":{"limits":{"cores":12}},"credential_source":"built_in"}}}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	platform := client.New("test-token", server.URL)

	_, createError := platform.CreateManagedCluster(client.ManagedK8sProviderAnkraCloudK8s, client.CreateManagedClusterRequest{})
	_, readError := platform.ReadClusterNodes(t.Context(), testClusterID)
	for lane, laneError := range map[string]error{
		"a write": fmt.Errorf("creating the cluster: %w", createError), "a read": withExitCode(exitError, readError)} {
		var out bytes.Buffer
		printRefusalRemedies(&out, laneError)
		if want := "Request a higher limit with: ankra cluster managed quota request --cores 12\n"; out.String() != want {
			t.Errorf("%s: printed %q, want %q (error %v)", lane, out.String(), want, laneError)
		}
	}

	status, body = http.StatusConflict, `{"detail":"This repository merges through its merge train.","refusal":{"code":"setup_merges_through_train",`+
		`"message":"This repository merges through its merge train.","remedy":{"kind":"use_merge_train","target":{"pull_request_number":12}}}}`
	_, mergeError := platform.MergeApplicationSetupPullRequest(t.Context(), refusalCredentialID)
	mergeError = setupPullRequestRouteError("merging the setup pull request", mergeError)
	var out bytes.Buffer
	printRefusalRemedies(&out, mergeError)
	if exitCodeFor(mergeError) != exitBlocked || !strings.Contains(out.String(), "ankra pipeline train add 12") {
		t.Errorf("exit %d, printed %q", exitCodeFor(mergeError), out.String())
	}
}

func TestErrorsWithoutAStructuredRefusalPrintNoRemedy(t *testing.T) {
	var out bytes.Buffer
	printRefusalRemedies(&out, errors.New("plain"))
	for _, body := range []string{`{"detail":"No."}`, `{"detail":"No.","refusal":"text"}`, `{"detail":"No.","refusal":{"from":"v1","to":"v3"}}`} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusConflict)
			_, _ = writer.Write([]byte(body))
		}))
		_, readError := client.New("test-token", server.URL).ReadClusterNodes(t.Context(), testClusterID)
		server.Close()
		if readError == nil || readError.Error() != "No." {
			t.Errorf("%s: error %v, want the sentence", body, readError)
		}
		printRefusalRemedies(&out, readError)
	}
	if out.Len() != 0 {
		t.Errorf("printed %q", out.String())
	}
}
