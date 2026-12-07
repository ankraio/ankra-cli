package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"ankra/internal/client"
)

type projectWAFCommandMock struct {
	project   string
	ruleID    string
	policy    client.WAFPolicy
	rule      client.WAFRuleInput
	inherited bool
	deleted   bool
}

func (mock *projectWAFCommandMock) settings() *client.ProjectWAFSettings {
	if mock.inherited || mock.policy.Mode == "" {
		return &client.ProjectWAFSettings{ProjectID: "p-1", Inherits: true}
	}
	policy := mock.policy
	return &client.ProjectWAFSettings{ProjectID: "p-1", WAF: &policy}
}

func (mock *projectWAFCommandMock) GetProjectWAF(_ context.Context, project string) (*client.ProjectWAFSettings, error) {
	mock.project = project
	return mock.settings(), nil
}

func (mock *projectWAFCommandMock) SetProjectWAF(_ context.Context, project string, policy client.WAFPolicy) (*client.ProjectWAFSettings, error) {
	mock.project, mock.policy, mock.inherited = project, policy, false
	return mock.settings(), nil
}

func (mock *projectWAFCommandMock) InheritProjectWAF(_ context.Context, project string) (*client.ProjectWAFSettings, error) {
	mock.project, mock.inherited = project, true
	return mock.settings(), nil
}

func (mock *projectWAFCommandMock) projectRule(input client.WAFRuleInput, ruleID string) *client.WAFRule {
	projectID, path := "p-1", input.PathPrefix
	return &client.WAFRule{ID: ruleID, ProjectID: &projectID, Action: input.Action, PathPrefix: &path, Enabled: true}
}

func (mock *projectWAFCommandMock) ListProjectWAFRules(_ context.Context, project string) (*client.WAFRules, error) {
	mock.project = project
	return &client.WAFRules{Rules: []client.WAFRule{*mock.projectRule(client.WAFRuleInput{Action: "block", PathPrefix: "/wp-admin"}, "rule-1")}}, nil
}

func (mock *projectWAFCommandMock) CreateProjectWAFRule(_ context.Context, project string, input client.WAFRuleInput) (*client.WAFRule, error) {
	mock.project, mock.rule = project, input
	return mock.projectRule(input, "rule-1"), nil
}

func (mock *projectWAFCommandMock) UpdateProjectWAFRule(_ context.Context, project string, ruleID string, input client.WAFRuleInput) (*client.WAFRule, error) {
	mock.project, mock.ruleID, mock.rule = project, ruleID, input
	return mock.projectRule(input, ruleID), nil
}

func (mock *projectWAFCommandMock) DeleteProjectWAFRule(_ context.Context, project string, ruleID string) error {
	mock.project, mock.ruleID, mock.deleted = project, ruleID, true
	return nil
}

func TestWAFProjectSetGetAndInheritNameTheProjectPolicy(t *testing.T) {
	previous := apiClient
	mock := &projectWAFCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	invalid := newWAFProjectCommand()
	invalid.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, invalid, "set", "payments", "--mode", "loud"); exitCodeFor(runError) != exitUsage || mock.project != "" {
		t.Fatalf("an unknown mode was sent: %v", runError)
	}
	set := newWAFProjectCommand()
	output := &bytes.Buffer{}
	set.SetOut(output)
	if runError := runWAFCommand(t, set, "set", "payments", "--mode", "block", "--sensitivity", "strict"); runError != nil {
		t.Fatal(runError)
	}
	if mock.project != "payments" || mock.policy != (client.WAFPolicy{Mode: "block", Sensitivity: "strict"}) || !strings.Contains(output.String(), "Policy: block/strict") {
		t.Fatalf("set = %+v; output %q", mock, output.String())
	}
	inherit := newWAFProjectCommand()
	output.Reset()
	inherit.SetOut(output)
	if runError := runWAFCommand(t, inherit, "inherit", "payments"); runError != nil || !mock.inherited ||
		!strings.Contains(output.String(), "its zones follow the zones above them") {
		t.Fatalf("inherit = %v; output %q", runError, output.String())
	}
	get := newWAFProjectCommand()
	output.Reset()
	get.SetOut(output)
	if runError := runWAFCommand(t, get, "get", "payments", "-o", "json"); runError != nil || !strings.Contains(output.String(), `"inherits": true`) ||
		!strings.Contains(output.String(), `"waf": null`) {
		t.Fatalf("get json = %v; output %q", runError, output.String())
	}
}

func TestWAFProjectRulesValidateAndNameTheProject(t *testing.T) {
	previous := apiClient
	mock := &projectWAFCommandMock{}
	apiClient = adaptMockClient(mock)
	defer func() { apiClient = adaptMockClient(previous) }()

	allowEverything := newWAFProjectCommand()
	allowEverything.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, allowEverything, "rules", "add", "payments", "--action", "allow"); exitCodeFor(runError) != exitUsage || mock.project != "" {
		t.Fatalf("an allow rule without a condition was sent: %v", runError)
	}
	add := newWAFProjectCommand()
	output := &bytes.Buffer{}
	add.SetOut(output)
	if runError := runWAFCommand(t, add, "rules", "add", "payments", "--action", "block", "--path", "/wp-admin", "--hostname", "shop.acme.ankra.cc"); runError != nil {
		t.Fatal(runError)
	}
	if mock.project != "payments" || mock.rule.PathPrefix != "/wp-admin" || mock.rule.Hostname != "shop.acme.ankra.cc" ||
		!strings.Contains(output.String(), "Rule rule-1 added at project p-1") {
		t.Fatalf("add = %+v; output %q", mock.rule, output.String())
	}
	list := newWAFProjectCommand()
	output.Reset()
	list.SetOut(output)
	if runError := runWAFCommand(t, list, "rules", "list", "payments"); runError != nil || !strings.Contains(output.String(), "rule-1\tproject p-1\tblock; path /wp-admin") {
		t.Fatalf("list = %v; output %q", runError, output.String())
	}
	update := newWAFProjectCommand()
	update.SetOut(&bytes.Buffer{})
	if runError := runWAFCommand(t, update, "rules", "update", "payments", "rule-9", "--action", "block", "--path", "/xmlrpc.php", "--disabled"); runError != nil ||
		mock.ruleID != "rule-9" || mock.rule.Enabled == nil || *mock.rule.Enabled {
		t.Fatalf("update = %v %+v", runError, mock.rule)
	}
	remove := newWAFProjectCommand()
	output.Reset()
	remove.SetOut(output)
	if runError := runWAFCommand(t, remove, "rules", "delete", "payments", "rule-9"); runError != nil || !mock.deleted || !strings.Contains(output.String(), "Rule rule-9 deleted.") {
		t.Fatalf("delete = %v; output %q", runError, output.String())
	}
}
