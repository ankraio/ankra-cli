package cmd

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ankra/internal/client"
)

type wafCommandMock struct {
	zone      string
	hostname  string
	policy    client.WAFPolicy
	rule      client.WAFRuleInput
	query     client.WAFEventQuery
	history   client.WAFHistoryQuery
	inherited bool
}

func (mock *wafCommandMock) settings() *client.WAFSettings {
	source := "acme.ankra.cc"
	return &client.WAFSettings{ZoneName: mock.zone, WAF: mock.policy, Inherits: mock.inherited,
		Effective: client.WAFEffectivePolicy{Mode: "monitor", Sensitivity: "standard", Source: "zone", SourceZone: &source},
		Hostnames: []client.WAFHostnamePolicy{{Hostname: "sparql." + mock.zone, WAF: client.WAFPolicy{Mode: "off", Sensitivity: "standard"}, SetAtZone: mock.zone}}}
}

func (mock *wafCommandMock) UpdateZoneWAF(_ context.Context, zone string, policy client.WAFPolicy) (*client.WAFSettings, error) {
	mock.zone, mock.policy = zone, policy
	return mock.settings(), nil
}

func (mock *wafCommandMock) InheritZoneWAF(_ context.Context, zone string) (*client.WAFSettings, error) {
	mock.zone, mock.inherited = zone, true
	return mock.settings(), nil
}

func (mock *wafCommandMock) SetHostnameWAF(_ context.Context, zone string, hostname string, policy client.WAFPolicy) (*client.WAFSettings, error) {
	mock.zone, mock.hostname, mock.policy = zone, hostname, policy
	return mock.settings(), nil
}

func (mock *wafCommandMock) CreateZoneWAFRule(_ context.Context, zone string, input client.WAFRuleInput) (*client.WAFRule, error) {
	mock.zone, mock.rule = zone, input
	path := input.PathPrefix
	return &client.WAFRule{ID: "rule-1", SetAtZone: zone, Action: input.Action, PathPrefix: &path, RuleIDs: input.RuleIDs, Enabled: true}, nil
}

func (mock *wafCommandMock) ListZoneWAFEvents(_ context.Context, zone string, query client.WAFEventQuery) (*client.WAFEventPage, error) {
	mock.zone, mock.query = zone, query
	next := "next-page"
	return &client.WAFEventPage{Events: []client.WAFEvent{{Hostname: "sparql." + zone, Outcome: "blocked", Reason: "rule_denied", Method: "GET", Path: "/sparql",
		ClientAddress: "2001:db8::7", RuleIDs: []int{942100, 942151}, Count: 3}}, NextCursor: &next}, nil
}

func (mock *wafCommandMock) ListZoneWAFHistory(_ context.Context, zone string, query client.WAFHistoryQuery) (*client.WAFHistoryPage, error) {
	mock.zone, mock.history = zone, query
	next := "older"
	name, hostname, path, enabled := "Jane Doe", "sparql."+zone, "/sparql", true
	return &client.WAFHistoryPage{Entries: []client.WAFHistoryEntry{
		{ID: "e1", Action: "rule_removed", Hostname: &hostname, Rule: &client.WAFHistoryRule{ID: "r1", Summary: "skip_rules /sparql"},
			Before: &client.WAFHistoryState{Action: "skip_rules", Hostname: &hostname, PathPrefix: &path, Methods: []string{"POST"}, RuleIDs: []int{942151}, Enabled: &enabled},
			Actor:  client.WAFHistoryActor{Kind: "platform_user", Name: &name}},
		{ID: "e2", Action: "zone_set", Before: &client.WAFHistoryState{Mode: "block", Sensitivity: "standard"},
			After: &client.WAFHistoryState{Mode: "monitor", Sensitivity: "standard"}, Actor: client.WAFHistoryActor{Kind: "ankra"}},
		{ID: "e3", Action: "hostname_removed", Hostname: &hostname, Before: &client.WAFHistoryState{Mode: "off", Sensitivity: "standard"},
			Actor: client.WAFHistoryActor{Kind: "cloud_user", Email: func() *string { email := "ops@acme.test"; return &email }()}},
	}, NextCursor: &next}, nil
}

func runWAFCommand(t *testing.T, command interface {
	SetArgs([]string)
	Execute() error
}, args ...string) error {
	t.Helper()
	command.SetArgs(args)
	return command.Execute()
}

func TestWAFSetAndInheritSendThePolicyAndPrintWhatIsInEffect(t *testing.T) {
	previous := apiClient
	mock := &wafCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	invalid := newWAFSetCommand()
	invalid.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, invalid, "prod.acme.ankra.cc", "--mode", "loud"); exitCodeFor(runError) != exitUsage || mock.zone != "" {
		t.Fatalf("an unknown mode was sent: %v", runError)
	}
	set := newWAFSetCommand()
	output := &bytes.Buffer{}
	set.SetOut(output)
	if runError := runWAFCommand(t, set, "prod.acme.ankra.cc", "--mode", "monitor"); runError != nil {
		t.Fatal(runError)
	}
	if mock.zone != "prod.acme.ankra.cc" || mock.policy != (client.WAFPolicy{Mode: "monitor", Sensitivity: "standard"}) ||
		!strings.Contains(output.String(), "In effect: monitor/standard (from acme.ankra.cc)") || !strings.Contains(output.String(), "sparql.prod.acme.ankra.cc") {
		t.Fatalf("set = %+v; output %q", mock, output.String())
	}
	inherit := newWAFInheritCommand()
	output.Reset()
	inherit.SetOut(output)
	if runError := runWAFCommand(t, inherit, "prod.acme.ankra.cc"); runError != nil || !mock.inherited || !strings.Contains(output.String(), "Own policy: inherits") {
		t.Fatalf("inherit = %v; output %q", runError, output.String())
	}
	hostname := newWAFHostnameCommand()
	hostname.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, hostname, "set", "prod.acme.ankra.cc", "legacy.prod.acme.ankra.cc", "--mode", "off", "--sensitivity", "strict"); runError != nil ||
		mock.hostname != "legacy.prod.acme.ankra.cc" || mock.policy.Sensitivity != "strict" {
		t.Fatalf("hostname set = %v %+v", runError, mock)
	}
}

func TestWAFRulesAddValidatesBeforeSending(t *testing.T) {
	previous := apiClient
	mock := &wafCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	for _, args := range [][]string{
		{"prod.acme.ankra.cc", "--action", "redirect", "--path", "/a"},
		{"prod.acme.ankra.cc", "--action", "skip_rules", "--path", "/sparql"},
		{"prod.acme.ankra.cc", "--action", "allow"},
		{"prod.acme.ankra.cc", "--action", "block", "--path", "/a", "--rule-id", "942151"},
	} {
		command := newWAFRulesCommand()
		command.SetOut(&bytes.Buffer{})
		if runError := runWAFCommand(t, command, append([]string{"add"}, args...)...); exitCodeFor(runError) != exitUsage || mock.zone != "" {
			t.Errorf("%v was sent or not refused as usage: %v", args, runError)
		}
	}
	command := newWAFRulesCommand()
	output := &bytes.Buffer{}
	command.SetOut(output)
	if runError := runWAFCommand(t, command, "add", "prod.acme.ankra.cc", "--action", "skip_rules", "--hostname", "sparql.prod.acme.ankra.cc", "--path", "/sparql",
		"--rule-id", "920420", "--rule-id", "942151", "--description", "SPARQL"); runError != nil {
		t.Fatal(runError)
	}
	if mock.rule.Hostname != "sparql.prod.acme.ankra.cc" || !slices.Equal(mock.rule.RuleIDs, []int{920420, 942151}) || mock.rule.Enabled == nil || !*mock.rule.Enabled ||
		!strings.Contains(output.String(), "rule ids 920420,942151") {
		t.Fatalf("rule = %+v; output %q", mock.rule, output.String())
	}
}

func TestWAFEventsPrintsTheRuleIdsAndTheNextCursor(t *testing.T) {
	previous := apiClient
	mock := &wafCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	tooMany := newWAFEventsCommand()
	tooMany.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, tooMany, "prod.acme.ankra.cc", "--limit", "500"); exitCodeFor(runError) != exitUsage {
		t.Fatalf("limit 500: %v", runError)
	}
	command := newWAFEventsCommand()
	output := &bytes.Buffer{}
	command.SetOut(output)
	if runError := runWAFCommand(t, command, "prod.acme.ankra.cc", "--hostname", "sparql.prod.acme.ankra.cc", "--limit", "20"); runError != nil {
		t.Fatal(runError)
	}
	if mock.query != (client.WAFEventQuery{Hostname: "sparql.prod.acme.ankra.cc", Limit: 20}) || !strings.Contains(output.String(), "rule ids 942100,942151") ||
		!strings.Contains(output.String(), "--cursor next-page") || !strings.Contains(output.String(), "x3") {
		t.Fatalf("events = %+v; output %q", mock.query, output.String())
	}
}

func TestWAFErrorsUseTheirExitCodes(t *testing.T) {
	if code := exitCodeFor(fmt.Errorf("get the WAF: %w", client.ErrWAFNotFound)); code != exitNotFound {
		t.Fatalf("not found exit code = %d", code)
	}
	if code := exitCodeFor(&client.WAFRefusalError{Detail: "invalid_waf_rule_action", Reason: "invalid_waf_rule_action"}); code != exitUsage {
		t.Fatalf("refusal exit code = %d", code)
	}
}

func TestWAFHistoryPrintsWhoChangedWhatAndTheNextCursor(t *testing.T) {
	previous := apiClient
	mock := &wafCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	tooMany := newWAFHistoryCommand()
	tooMany.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, tooMany, "prod.acme.ankra.cc", "--limit", "0"); exitCodeFor(runError) != exitUsage || mock.zone != "" {
		t.Fatalf("limit 0 was sent or not refused as usage: %v", runError)
	}
	command := newWAFHistoryCommand()
	output := &bytes.Buffer{}
	command.SetOut(output)
	if runError := runWAFCommand(t, command, "prod.acme.ankra.cc", "--cursor", "c1", "--limit", "20"); runError != nil {
		t.Fatal(runError)
	}
	printed := output.String()
	if mock.zone != "prod.acme.ankra.cc" || mock.history != (client.WAFHistoryQuery{Cursor: "c1", Limit: 20}) {
		t.Fatalf("query = %s %+v", mock.zone, mock.history)
	}
	for _, expected := range []string{
		"WHEN", "Jane Doe", "rule removed", "skip_rules /sparql", "skip_rules /sparql POST rule ids 942151 -> none",
		"Ankra", "zone set", "block/standard -> monitor/standard",
		"ops@acme.test", "hostname removed", "sparql.prod.acme.ankra.cc", "off/standard -> inherited",
		"More: --cursor older",
	} {
		if !strings.Contains(printed, expected) {
			t.Errorf("output lacks %q:\n%s", expected, printed)
		}
	}
	structured := newWAFHistoryCommand()
	structuredOutput := &bytes.Buffer{}
	structured.SetOut(structuredOutput)
	if runError := runWAFCommand(t, structured, "prod.acme.ankra.cc", "-o", "json"); runError != nil ||
		!strings.Contains(structuredOutput.String(), `"next_cursor": "older"`) || strings.Contains(structuredOutput.String(), "More:") {
		t.Fatalf("json = %v; output %q", runError, structuredOutput.String())
	}
}

func TestWAFHistoryNamesOnlyAnkraAsAnkra(t *testing.T) {
	for kind, expected := range map[string]string{"ankra": "Ankra", "platform_user": "a member", "cloud_user": "an Ankra Cloud user", "": "unknown"} {
		if word := wafHistoryActorWord(client.WAFHistoryActor{Kind: kind}); word != expected {
			t.Errorf("%q without name or email reads %q, want %q", kind, word, expected)
		}
	}
	email := "jane@acme.test"
	if word := wafHistoryActorWord(client.WAFHistoryActor{Kind: "platform_user", Email: &email}); word != email {
		t.Errorf("a member with only an email reads %q", word)
	}
}

func TestWAFHistorySaysUnknownWhereAnOldEntryDoesNotSay(t *testing.T) {
	policy := &client.WAFHistoryState{Mode: "off", Sensitivity: "standard"}
	for _, testCase := range []struct {
		entry    client.WAFHistoryEntry
		expected string
	}{
		{client.WAFHistoryEntry{Action: "zone_set", After: policy}, "unknown -> off/standard"},
		{client.WAFHistoryEntry{Action: "hostname_set", After: policy}, "none -> off/standard"},
		{client.WAFHistoryEntry{Action: "zone_inherit", Before: policy}, "off/standard -> inherited"},
		{client.WAFHistoryEntry{Action: "hostname_removed"}, "unknown -> inherited"},
		{client.WAFHistoryEntry{Action: "rule_removed"}, "-"},
		{client.WAFHistoryEntry{Action: "rule_changed", After: &client.WAFHistoryState{Action: "allow"}}, "unknown -> allow"},
	} {
		if change := wafHistoryChange(testCase.entry); change != testCase.expected {
			t.Errorf("%s: %q, want %q", testCase.entry.Action, change, testCase.expected)
		}
	}
}
