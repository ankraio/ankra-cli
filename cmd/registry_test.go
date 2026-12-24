package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ankra/internal/client"
)

type registryRobotsMock struct {
	createRequest *client.CreateRegistryRobotRequest
	// updateRequest is the projects change the command sent; updated answers it
	// and updateFail refuses it instead.
	updateRequest *client.UpdateRegistryRobotProjectsRequest
	updated       *client.RegistryRobotProjectsUpdated
	updateFail    error
	current       *client.RegistryRobot
	rotated       string
	deleted       string
	fail          error
	// list, when set, is what the listing answers instead of the one
	// member's robot of the fixture.
	list *client.RegistryRobotList
	// warning rides the create and rotate answers when set.
	warning string
	// projects is what the projects listing answers; projectsError what the
	// project routes fail with instead.
	projects       *client.RegistryProjectList
	projectsError  error
	createdProject string
	deletedProject string
	// createdPublic is whether the create asked for a public project;
	// visibilitySet records each visibility change as "<name>=<public>".
	createdPublic bool
	visibilitySet []string
	// ignoresPublic answers a public create with no public field, the way a
	// platform that predates public projects does.
	ignoresPublic bool
	// listFail, when set, is what the listing answers instead of a list.
	listFail error
	// created, when set, is the create answer instead of the fixture.
	created *client.RegistryRobotWithSecret
	// deleteFail, when set, is what a delete answers.
	deleteFail error
	// integratedProjects is what an integrated registry's project listing
	// answers; integratedListedWith records the registry and credential it
	// was asked with.
	integratedProjects   *client.RegistryProjectList
	integratedListedWith []string
}

// registryProjectsFixture is an organisation with its own project and one
// extra project.
func registryProjectsFixture() *client.RegistryProjectList {
	return &client.RegistryProjectList{
		Projects: []client.RegistryProject{
			{Name: "default", Project: "org-abc", Host: "artifact.ankra.cloud", IsDefault: true,
				RepositoryCount: 12, RobotCount: 3, CreatedAt: "2026-07-22T17:16:00.000Z"},
			{Name: "staging", Project: "org-abc-staging", Host: "artifact.ankra.cloud", RepositoryCount: 1, RobotCount: 1},
		},
		TotalCount: 2, ExtraProjectLimit: 5,
	}
}

func (mock *registryRobotsMock) ListRegistryProjects(context.Context) (*client.RegistryProjectList, error) {
	if mock.projectsError != nil {
		return nil, mock.projectsError
	}
	if mock.projects != nil {
		return mock.projects, nil
	}
	return registryProjectsFixture(), nil
}

func (mock *registryRobotsMock) ListIntegratedRegistryProjects(_ context.Context, registryName string,
	adminCredentialName string) (*client.RegistryProjectList, error) {
	mock.integratedListedWith = []string{registryName, adminCredentialName}
	if mock.integratedProjects != nil {
		return mock.integratedProjects, nil
	}
	return &client.RegistryProjectList{Registry: registryName, TotalCount: 2, Projects: []client.RegistryProject{
		{Name: "platform-charts", Project: "platform-charts", Host: "artifact.example-org.dev", RepositoryCount: 4, RobotCount: 1},
		{Name: "workspace-images", Project: "workspace-images", Host: "artifact.example-org.dev", RepositoryCount: 9},
	}}, nil
}

func (mock *registryRobotsMock) CreateRegistryProject(_ context.Context, projectName string,
	isPublic bool) (*client.RegistryProject, error) {
	if mock.projectsError != nil {
		return nil, mock.projectsError
	}
	mock.createdProject, mock.createdPublic = projectName, isPublic
	created := &client.RegistryProject{Name: projectName, Project: "org-abc-" + projectName, Host: "artifact.ankra.cloud"}
	if !mock.ignoresPublic {
		created.Public = &isPublic
	}
	return created, nil
}

func (mock *registryRobotsMock) SetRegistryProjectVisibility(_ context.Context, projectName string,
	isPublic bool) (*client.RegistryProject, error) {
	if mock.projectsError != nil {
		return nil, mock.projectsError
	}
	if projectName == "default" {
		return nil, errors.New("The organisation's own registry project holds every image it keeps private and cannot be made public")
	}
	mock.visibilitySet = append(mock.visibilitySet, projectName+"="+strconv.FormatBool(isPublic))
	return &client.RegistryProject{Name: projectName, Project: "org-abc-" + projectName, Host: "artifact.ankra.cloud",
		Public: &isPublic}, nil
}

func (mock *registryRobotsMock) DeleteRegistryProject(_ context.Context, projectName string) error {
	if mock.projectsError != nil {
		return mock.projectsError
	}
	mock.deletedProject = projectName
	return nil
}

// unservedRouteError is what the client answers for a route the platform
// does not register: a 404 that carries no detail of the backend's own.
func unservedRouteError(t *testing.T) error {
	t.Helper()
	_, routeError := unservedRouteClient(t).ListRegistryProjects(context.Background())
	if routeError == nil {
		t.Fatal("an unregistered route must answer an error")
	}
	return routeError
}

// registryRobotFleetFixture is a listing as a platform that manages robots
// answers it: two of the member's own, the organisation's two, and an
// application's.
func registryRobotFleetFixture() *client.RegistryRobotList {
	expiresAt := "2026-01-01T00:00:00Z"
	return &client.RegistryRobotList{
		Robots: []client.RegistryRobot{
			{Name: "jenkins", Kind: "user", RobotName: "robot$org-abc+user-jenkins", Host: "artifact.ankra.cloud",
				Project: "org-abc", Projects: []string{"org-abc"}, Scope: "push",
				Permissions: []string{"repository:pull", "repository:push"}, Description: "Jenkins",
				CredentialName: "ankra-harbor-robot-jenkins", CreatedAt: "2026-09-14T12:00:00Z"},
			{Name: "cleanup", Kind: "user", RobotName: "robot$org-abc+user-cleanup", Host: "artifact.ankra.cloud",
				Project: "org-abc", Projects: []string{"org-abc"}, Scope: "custom",
				Permissions:    []string{"repository:pull", "artifact:delete"},
				CredentialName: "ankra-harbor-robot-cleanup", CreatedAt: "2025-10-01T00:00:00Z", ExpiresAt: &expiresAt},
			{Name: "ci", Kind: "organisation", Managed: true, RobotName: "robot$org-abc+ci", Host: "artifact.ankra.cloud",
				Project: "org-abc", Projects: []string{"org-abc"}, Scope: "push",
				Permissions:    []string{"repository:pull", "repository:push"},
				Description:    "Managed by Ankra: the push and pull login the organisation's builds publish with.",
				CredentialName: "ankra-harbor-ci", CreatedAt: "2026-07-22T17:16:00Z"},
			{Name: "pull", Kind: "organisation", Managed: true, RobotName: "robot$org-abc+pull", Host: "artifact.ankra.cloud",
				Project: "org-abc", Projects: []string{"org-abc"}, Scope: "pull", Permissions: []string{"repository:pull"},
				CredentialName: "ankra-harbor-pull", CreatedAt: "2026-07-22T17:16:00Z"},
			{Name: "app-0b7c4d06", Kind: "application", Managed: true, RobotName: "robot$commerce-images+app-0b7c4d06",
				Host: "artifact.customer.test", Project: "commerce-images", Projects: []string{"commerce-images"},
				Scope: "push", Permissions: []string{"repository:pull", "repository:push"},
				Application:    &client.RegistryRobotApplication{ID: "0b7c4d06", Name: "commerce"},
				CredentialName: "ankra-harbor-app-0b7c4d06", CreatedAt: "2026-08-25T09:17:40Z"},
		},
		TotalCount: 5,
		Registry:   &client.RegistryRobotRegistry{Host: "artifact.ankra.cloud", Project: "org-abc"},
		AvailablePermissions: []client.RegistryRobotPermission{
			{Permission: "repository:pull", Label: "Pull", Description: "Pull images and charts from the project."},
			{Permission: "artifact:delete", Label: "Delete artifacts", Description: "Delete artifacts, which a cleanup job needs."},
		},
	}
}

func registryRobotFixture() client.RegistryRobot {
	return client.RegistryRobot{
		Name: "jenkins", RobotName: "robot$org-abc+user-jenkins", Host: "artifact.ankra.cloud",
		Project: "org-abc", Scope: "push", Description: "Jenkins", CredentialName: "ankra-harbor-robot-jenkins",
		CreatedAt: "2026-09-14T12:00:00Z",
	}
}

func (mock *registryRobotsMock) CreateRegistryRobot(_ context.Context, request client.CreateRegistryRobotRequest) (*client.RegistryRobotWithSecret, error) {
	mock.createRequest = &request
	if mock.fail != nil {
		return nil, mock.fail
	}
	if mock.created != nil {
		return mock.created, nil
	}
	return &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret",
		DockerLogin: "docker login artifact.ankra.cloud -u 'robot$org-abc+user-jenkins' -p 's3cret'",
		Warning:     mock.warning}, nil
}

func (mock *registryRobotsMock) ListRegistryRobots(context.Context) (*client.RegistryRobotList, error) {
	if mock.listFail != nil {
		return nil, mock.listFail
	}
	if mock.list != nil {
		return mock.list, nil
	}
	return &client.RegistryRobotList{Robots: []client.RegistryRobot{registryRobotFixture()}, TotalCount: 1}, nil
}

func (mock *registryRobotsMock) GetRegistryRobot(_ context.Context, robotName string) (*client.RegistryRobot, error) {
	if mock.current != nil {
		return mock.current, nil
	}
	if mock.list != nil {
		for _, robot := range mock.list.Robots {
			if robot.Name == robotName {
				return &robot, nil
			}
		}
	}
	robot := registryRobotFixture()
	return &robot, nil
}

func (mock *registryRobotsMock) RotateRegistryRobotSecret(_ context.Context, robotName string) (*client.RegistryRobotWithSecret, error) {
	mock.rotated = robotName
	return &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "r0tated",
		DockerLogin: "docker login ...", Warning: mock.warning}, nil
}

func (mock *registryRobotsMock) UpdateRegistryRobotProjects(_ context.Context, _ string,
	request client.UpdateRegistryRobotProjectsRequest) (*client.RegistryRobotProjectsUpdated, error) {
	mock.updateRequest = &request
	if mock.updateFail != nil {
		return nil, mock.updateFail
	}
	return mock.updated, nil
}

func (mock *registryRobotsMock) DeleteRegistryRobot(_ context.Context, robotName string) error {
	mock.deleted = robotName
	return mock.deleteFail
}

func runRegistryCommand(t *testing.T, mockClient any, input string, arguments ...string) (string, error) {
	t.Helper()
	stdout, stderr, runError := runRegistryCommandSplit(t, mockClient, input, arguments...)
	return stdout + stderr, runError
}

// runRegistryCommandSplit captures stdout and stderr separately, so a test
// can prove that stdout carries nothing but the answer under -o json.
func runRegistryCommandSplit(t *testing.T, mockClient any, input string, arguments ...string) (string, string, error) {
	t.Helper()
	previousClient := apiClient
	apiClient = adaptMockClient(mockClient)
	t.Cleanup(func() { apiClient = adaptMockClient(previousClient) })

	registryCommand := newRegistryCommand()
	var stdout, stderr bytes.Buffer
	registryCommand.SetOut(&stdout)
	registryCommand.SetErr(&stderr)
	registryCommand.SetIn(strings.NewReader(input))
	registryCommand.SetArgs(arguments)
	runError := registryCommand.Execute()
	return stdout.String(), stderr.String(), runError
}

func TestRegistryRobotsCommandsRegistered(t *testing.T) {
	registryCommand := newRegistryCommand()
	var robots []string
	for _, subcommand := range registryCommand.Commands() {
		if subcommand.Name() != "robots" {
			continue
		}
		for _, robotSubcommand := range subcommand.Commands() {
			robots = append(robots, robotSubcommand.Name())
		}
	}
	for _, expected := range []string{"create", "list", "permissions", "get", "rotate", "delete"} {
		found := false
		for _, name := range robots {
			if name == expected {
				found = true
			}
		}
		if !found {
			t.Fatalf("registry robots %s is not registered (have %v)", expected, robots)
		}
	}
}

// The secret is printed exactly once, the login command reads it from stdin
// rather than carrying it, and the flags reach the wire as the request the
// platform expects. The platform's docker_login embeds the secret as -p; that
// line must never reach the human output, or the secret lands in the shell
// history the moment it is pasted.
func TestRegistryRobotsCreateShowsTheSecretOnce(t *testing.T) {
	mock := &registryRobotsMock{}
	output, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--scope", "pull", "--description", "Jenkins")
	if runError != nil {
		t.Fatalf("create: %v", runError)
	}
	if mock.createRequest == nil || mock.createRequest.Name != "jenkins" || mock.createRequest.Scope != "pull" ||
		mock.createRequest.Description != "Jenkins" {
		t.Fatalf("request = %+v", mock.createRequest)
	}
	if occurrences := strings.Count(output, "s3cret"); occurrences != 1 {
		t.Fatalf("the secret appears %d times, want exactly once:\n%s", occurrences, output)
	}
	for _, expected := range []string{"will not be shown again", "docker login 'artifact.ankra.cloud' -u 'robot$org-abc+user-jenkins' --password-stdin"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("output lacks %q:\n%s", expected, output)
		}
	}
	for _, forbidden := range []string{"-p 's3cret'", "-p s3cret"} {
		if strings.Contains(output, forbidden) {
			t.Fatalf("the secret-bearing docker login reached the human output (%q):\n%s", forbidden, output)
		}
	}
	loginLine := ""
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "docker login") {
			loginLine = line
		}
	}
	if loginLine == "" || strings.Contains(loginLine, "s3cret") {
		t.Fatalf("the printed login line must exist and must not carry the secret: %q", loginLine)
	}
}

// The login line is built from the robot's own host and login; without both
// there is no safe line, and the answer is empty rather than the platform's
// secret-bearing docker_login.
func TestRegistryRobotLoginCommandNeverCarriesTheSecret(t *testing.T) {
	robot := registryRobotFixture()
	if got, want := registryRobotLoginCommand(&robot),
		"docker login 'artifact.ankra.cloud' -u 'robot$org-abc+user-jenkins' --password-stdin"; got != want {
		t.Fatalf("login = %q, want %q", got, want)
	}
	noHost := registryRobotFixture()
	noHost.Host = " "
	if got := registryRobotLoginCommand(&noHost); got != "" {
		t.Fatalf("login without a host = %q, want nothing", got)
	}
	noLogin := registryRobotFixture()
	noLogin.RobotName = ""
	if got := registryRobotLoginCommand(&noLogin); got != "" {
		t.Fatalf("login without a robot login = %q, want nothing", got)
	}
}

// -o json keeps stdout parseable and carries the secret as a field.
func TestRegistryRobotsCreateJSONCarriesTheSecret(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "create", "jenkins", "-o", "json")
	if runError != nil {
		t.Fatalf("create -o json: %v", runError)
	}
	var decoded map[string]any
	if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", unmarshalError, output)
	}
	if decoded["secret"] != "s3cret" || decoded["name"] != "jenkins" ||
		decoded["docker_login"] != "docker login artifact.ankra.cloud -u 'robot$org-abc+user-jenkins' -p 's3cret'" {
		t.Fatalf("decoded = %v", decoded)
	}
}

func TestRegistryRobotsListAndGet(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "list")
	if runError != nil || !strings.Contains(output, "jenkins") || strings.Contains(output, "s3cret") {
		t.Fatalf("list: error=%v output=\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "get", "jenkins")
	if runError != nil || !strings.Contains(output, "ankra-harbor-robot-jenkins") || strings.Contains(output, "s3cret") {
		t.Fatalf("get: error=%v output=\n%s", runError, output)
	}
}

func TestRegistryRobotsRotateConfirmsFirstThenShowsTheNewSecret(t *testing.T) {
	mock := &registryRobotsMock{}
	_, runError := runRegistryCommand(t, mock, "n\n", "robots", "rotate", "jenkins")
	if exitCodeFor(runError) != exitCancelled || mock.rotated != "" {
		t.Fatalf("a declined prompt must cancel without calling the API: error=%v rotated=%q", runError, mock.rotated)
	}
	output, runError := runRegistryCommand(t, mock, "", "robots", "rotate", "jenkins", "--yes")
	if runError != nil || mock.rotated != "jenkins" || strings.Count(output, "r0tated") != 1 {
		t.Fatalf("rotate --yes: error=%v rotated=%q output=\n%s", runError, mock.rotated, output)
	}
	mock.rotated = ""
	if _, runError := runRegistryCommand(t, mock, "", "robots", "rotate", "jenkins", "-y"); runError != nil || mock.rotated != "jenkins" {
		t.Fatalf("rotate -y: error=%v rotated=%q", runError, mock.rotated)
	}
}

// A script piping 'rotate -o json' must get the JSON and nothing else on
// stdout: the confirmation prompt belongs on stderr, where it is seen by a
// person and ignored by jq.
func TestRegistryRobotsRotateJSONKeepsThePromptOffStdout(t *testing.T) {
	mock := &registryRobotsMock{}
	stdout, stderr, runError := runRegistryCommandSplit(t, mock, "y\n", "robots", "rotate", "jenkins", "-o", "json")
	if runError != nil || mock.rotated != "jenkins" {
		t.Fatalf("rotate -o json: error=%v rotated=%q\nstdout=%s\nstderr=%s", runError, mock.rotated, stdout, stderr)
	}
	var decoded map[string]any
	if unmarshalError := json.Unmarshal([]byte(stdout), &decoded); unmarshalError != nil {
		t.Fatalf("stdout is not JSON only: %v\n%s", unmarshalError, stdout)
	}
	if decoded["secret"] != "r0tated" {
		t.Fatalf("decoded = %v", decoded)
	}
	if !strings.Contains(stderr, "Rotate the secret of robot account \"jenkins\"?") {
		t.Fatalf("the prompt did not reach stderr:\n%s", stderr)
	}
}

// A scope outside the vocabulary is refused locally, before any request.
func TestRegistryRobotsCreateRefusesAnUnknownScope(t *testing.T) {
	mock := &registryRobotsMock{}
	_, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--scope", "admin")
	if exitCodeFor(runError) != exitUsage || !strings.Contains(runError.Error(), "--scope must be") || mock.createRequest != nil {
		t.Fatalf("error=%v request=%+v", runError, mock.createRequest)
	}
	if _, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--scope", " PULL "); runError != nil ||
		mock.createRequest == nil || mock.createRequest.Scope != "pull" {
		t.Fatalf("scope is normalised before the request: error=%v request=%+v", runError, mock.createRequest)
	}
}

func TestRegistryRobotsDeleteConfirmsFirst(t *testing.T) {
	mock := &registryRobotsMock{}
	_, runError := runRegistryCommand(t, mock, "n\n", "robots", "delete", "jenkins")
	if exitCodeFor(runError) != exitCancelled || mock.deleted != "" {
		t.Fatalf("a declined prompt must cancel without calling the API: error=%v deleted=%q", runError, mock.deleted)
	}
	output, runError := runRegistryCommand(t, mock, "", "robots", "delete", "jenkins", "--yes")
	if runError != nil || mock.deleted != "jenkins" || !strings.Contains(output, "revoked") {
		t.Fatalf("delete --yes: error=%v deleted=%q output=\n%s", runError, mock.deleted, output)
	}
	mock.deleted = ""
	if _, runError := runRegistryCommand(t, mock, "", "robots", "delete", "jenkins", "-y"); runError != nil || mock.deleted != "jenkins" {
		t.Fatalf("delete -y: error=%v deleted=%q", runError, mock.deleted)
	}
}

// 'delete -o json' answers JSON only on stdout; the prompt goes to stderr.
func TestRegistryRobotsDeleteJSONKeepsThePromptOffStdout(t *testing.T) {
	mock := &registryRobotsMock{}
	stdout, stderr, runError := runRegistryCommandSplit(t, mock, "y\n", "robots", "delete", "jenkins", "-o", "json")
	if runError != nil || mock.deleted != "jenkins" {
		t.Fatalf("delete -o json: error=%v deleted=%q\nstdout=%s\nstderr=%s", runError, mock.deleted, stdout, stderr)
	}
	var decoded map[string]any
	if unmarshalError := json.Unmarshal([]byte(stdout), &decoded); unmarshalError != nil {
		t.Fatalf("stdout is not JSON only: %v\n%s", unmarshalError, stdout)
	}
	if decoded["deleted"] != true || decoded["name"] != "jenkins" {
		t.Fatalf("decoded = %v", decoded)
	}
	if !strings.Contains(stderr, "Revoke robot account \"jenkins\"?") {
		t.Fatalf("the prompt did not reach stderr:\n%s", stderr)
	}
}

func TestRegistryRobotsCreateRelaysTheBackendRefusal(t *testing.T) {
	mock := &registryRobotsMock{fail: errors.New("A robot with that name already exists in this organisation")}
	_, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins")
	if runError == nil || !strings.Contains(runError.Error(), "already exists") {
		t.Fatalf("error = %v", runError)
	}
}

// The listing shows the robots Ankra manages beside the member's own: every
// login Ankra has recorded for the organisation's images, each with its kind,
// what it may do, the project it is bound to and when it expires. A managed
// robot on a registry the organisation runs itself shows that registry's
// project.
func TestRegistryRobotsListShowsManagedRobotsBesideTheMembersOwn(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "", "robots", "list")
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, expected := range []string{
		"Registry project: artifact.ankra.cloud/org-abc",
		"robot$org-abc+ci", "robot$org-abc+pull", "robot$commerce-images+app-0b7c4d06",
		"organisation", "application", "commerce-images",
		"push and pull", "repository:pull, artifact:delete",
		"never", "2026-01-01T00:00:00Z (expired)",
		"managed by Ankra",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("listing lacks %q:\n%s", expected, output)
		}
	}
}

// --kind narrows the listing, in the table and in the structured answer
// alike, and a value outside the vocabulary is a usage error before any
// request.
func TestRegistryRobotsListKindFilter(t *testing.T) {
	cases := map[string][]string{
		"all":          {"jenkins", "cleanup", "ci", "pull", "app-0b7c4d06"},
		"user":         {"jenkins", "cleanup"},
		"managed":      {"ci", "pull", "app-0b7c4d06"},
		"organisation": {"ci", "pull"},
		"application":  {"app-0b7c4d06"},
	}
	for kind, wantNames := range cases {
		output, runError := runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "",
			"robots", "list", "--kind", kind, "-o", "json")
		if runError != nil {
			t.Fatalf("list --kind %s: %v", kind, runError)
		}
		var decoded client.RegistryRobotList
		if unmarshalError := json.Unmarshal([]byte(output), &decoded); unmarshalError != nil {
			t.Fatalf("list --kind %s is not JSON: %v\n%s", kind, unmarshalError, output)
		}
		gotNames := []string{}
		for _, robot := range decoded.Robots {
			gotNames = append(gotNames, robot.Name)
		}
		if strings.Join(gotNames, ",") != strings.Join(wantNames, ",") || decoded.TotalCount != len(wantNames) {
			t.Errorf("--kind %s listed %v (total %d), want %v", kind, gotNames, decoded.TotalCount, wantNames)
		}
	}

	output, runError := runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "", "robots", "list", "--kind", "user")
	if runError != nil || strings.Contains(output, "robot$org-abc+ci") || strings.Contains(output, "managed by Ankra") {
		t.Fatalf("--kind user must list no managed robot and no managed footer: error=%v\n%s", runError, output)
	}

	_, usageError := runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "list", "--kind", "system")
	if exitCodeFor(usageError) != exitUsage || !strings.Contains(usageError.Error(), "--kind must be") {
		t.Fatalf("an unknown kind = %v, want a usage error", usageError)
	}
}

// A platform that predates managed robots lists only the member's own, with
// no kind: they read as the member's, and filter as such.
func TestRegistryRobotsListReadsAnOlderPlatformsRobotsAsTheMembersOwn(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "list", "--kind", "user")
	if runError != nil || !strings.Contains(output, "jenkins") || !strings.Contains(output, "user") ||
		strings.Contains(output, "Registry project:") {
		t.Fatalf("list against an older platform: error=%v\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "list", "--kind", "managed")
	if runError != nil || !strings.Contains(output, "No managed robot accounts.") {
		t.Fatalf("list --kind managed against an older platform: error=%v\n%s", runError, output)
	}
}

// --permission states the robot's own grants instead of a preset: the request
// carries them and no scope, repeats and commas both work, and stating a
// scope beside them is refused locally.
func TestRegistryRobotsCreateWithPermissionsAndExpiry(t *testing.T) {
	mock := &registryRobotsMock{list: registryRobotFleetFixture()}
	_, runError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup",
		"--permission", "repository:pull, Artifact:Delete", "--permission", "repository:pull",
		"--expires-in-days", "90")
	if runError != nil {
		t.Fatalf("create with permissions: %v", runError)
	}
	if mock.createRequest == nil || mock.createRequest.Scope != "" || mock.createRequest.ExpiresInDays != 90 ||
		strings.Join(mock.createRequest.Permissions, ",") != "repository:pull,artifact:delete" {
		t.Fatalf("request = %+v", mock.createRequest)
	}
	encoded, _ := json.Marshal(mock.createRequest)
	if string(encoded) != `{"name":"cleanup","permissions":["repository:pull","artifact:delete"],"expires_in_days":90}` {
		t.Fatalf("wire body = %s", encoded)
	}

	mock = &registryRobotsMock{list: registryRobotFleetFixture()}
	_, unknownError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--permission", "member:create")
	if exitCodeFor(unknownError) != exitUsage || !strings.Contains(unknownError.Error(), "choose from: repository:pull, artifact:delete") ||
		mock.createRequest != nil {
		t.Fatalf("a permission the platform does not offer: error=%v request=%+v", unknownError, mock.createRequest)
	}

	mock = &registryRobotsMock{}
	_, bothError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--scope", "pull", "--permission", "artifact:delete")
	if exitCodeFor(bothError) != exitUsage || !strings.Contains(bothError.Error(), "alternatives") || mock.createRequest != nil {
		t.Fatalf("a scope beside permissions: error=%v request=%+v", bothError, mock.createRequest)
	}
	_, negativeError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--expires-in-days", "-3")
	if exitCodeFor(negativeError) != exitUsage || mock.createRequest != nil {
		t.Fatalf("a negative expiry: error=%v request=%+v", negativeError, mock.createRequest)
	}
	_, longError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--expires-in-days", "3651")
	if exitCodeFor(longError) != exitUsage || !strings.Contains(longError.Error(), "1 to 3650 days") || mock.createRequest != nil {
		t.Fatalf("an expiry past the platform's ceiling: error=%v request=%+v", longError, mock.createRequest)
	}
	for _, empty := range []string{"", ",", " , "} {
		_, emptyError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--permission", empty)
		if exitCodeFor(emptyError) != exitUsage || !strings.Contains(emptyError.Error(), "names no permission") ||
			mock.createRequest != nil {
			t.Fatalf("--permission %q must not fall back to a push robot: error=%v request=%+v", empty, emptyError, mock.createRequest)
		}
	}

	mock = &registryRobotsMock{}
	if _, plainError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins"); plainError != nil {
		t.Fatalf("plain create: %v", plainError)
	}
	encoded, _ = json.Marshal(mock.createRequest)
	if string(encoded) != `{"name":"jenkins","scope":"push"}` {
		t.Fatalf("a plain create must keep the wire body an older platform accepts, got %s", encoded)
	}
}

// 'permissions' lists what --permission accepts, from the platform's own
// catalogue, and says so plainly when the platform has none to offer.
func TestRegistryRobotsPermissionsListsTheCatalogue(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "", "robots", "permissions")
	if runError != nil || !strings.Contains(output, "artifact:delete") || !strings.Contains(output, "which a cleanup job needs") {
		t.Fatalf("permissions: error=%v\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "", "robots", "permissions", "-o", "json")
	var decoded struct {
		Permissions []client.RegistryRobotPermission `json:"permissions"`
	}
	if runError != nil || json.Unmarshal([]byte(output), &decoded) != nil || len(decoded.Permissions) != 2 {
		t.Fatalf("permissions -o json: error=%v\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "permissions")
	if runError != nil || !strings.Contains(output, "two presets only") {
		t.Fatalf("permissions against an older platform: error=%v\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{}, "", "robots", "permissions", "-o", "json")
	if runError != nil || strings.TrimSpace(output) == "" || !strings.Contains(output, `"permissions": []`) {
		t.Fatalf("permissions -o json against an older platform must answer an empty list, not null: error=%v\n%s", runError, output)
	}
}

// 'get' reads a managed robot by the name the listing gives it and says whose
// it is.
func TestRegistryRobotsGetShowsAManagedRobot(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{list: registryRobotFleetFixture()}, "", "robots", "get", "app-0b7c4d06")
	if runError != nil {
		t.Fatalf("get: %v", runError)
	}
	for _, expected := range []string{"application (managed by Ankra)", "commerce (0b7c4d06)", "artifact.customer.test",
		"commerce-images", "push and pull", "Expires:     never"} {
		if !strings.Contains(output, expected) {
			t.Errorf("get lacks %q:\n%s", expected, output)
		}
	}
}

// A secret the platform could not store is the only copy: the warning reaches
// the person on stderr and never pollutes the structured stdout.
func TestRegistryRobotsRotateRelaysTheOnlyCopyWarning(t *testing.T) {
	const warning = "The registry accepted the new secret, but the platform could not store it"
	stdout, stderr, runError := runRegistryCommandSplit(t, &registryRobotsMock{warning: warning}, "", "robots", "rotate", "jenkins", "--yes")
	if runError != nil || !strings.Contains(stderr, "Warning: "+warning) || strings.Contains(stdout, "Warning:") {
		t.Fatalf("rotate: error=%v\nstdout=%s\nstderr=%s", runError, stdout, stderr)
	}
	stdout, _, runError = runRegistryCommandSplit(t, &registryRobotsMock{warning: warning}, "", "robots", "rotate", "jenkins", "--yes", "-o", "json")
	var decoded map[string]any
	if runError != nil || json.Unmarshal([]byte(stdout), &decoded) != nil || decoded["warning"] != warning {
		t.Fatalf("rotate -o json: error=%v\nstdout=%s", runError, stdout)
	}
}

func TestRegistryRobotSummaries(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	future, past, unreadable := "2026-12-30T12:00:00Z", "2026-10-01T12:00:00Z", "soon"
	expiryCases := []struct {
		expiresAt *string
		want      string
	}{
		{nil, "never"},
		{&future, "2026-12-30T12:00:00Z"},
		{&past, "2026-10-01T12:00:00Z (expired)"},
		{&unreadable, "soon"},
	}
	for _, testCase := range expiryCases {
		if got := registryRobotExpirySummary(client.RegistryRobot{ExpiresAt: testCase.expiresAt}, now); got != testCase.want {
			t.Errorf("expiry summary = %q, want %q", got, testCase.want)
		}
	}
	accessCases := map[string]client.RegistryRobot{
		"push and pull":   {Scope: "push"},
		"pull":            {Scope: "pull"},
		"scan:read":       {Scope: "custom", Permissions: []string{"scan:read"}},
		"custom":          {Scope: "custom"},
		"-":               {},
		"repository:list": {Permissions: []string{"repository:list"}},
	}
	for want, robot := range accessCases {
		if got := registryRobotAccessSummary(robot); got != want {
			t.Errorf("access summary of %+v = %q, want %q", robot, got, want)
		}
	}
	if got := registryRobotProjectsSummary(client.RegistryRobot{Project: "org-abc"}); got != "org-abc" {
		t.Errorf("projects summary of an older platform's robot = %q", got)
	}
	if got := registryRobotProjectsSummary(client.RegistryRobot{}); got != "-" {
		t.Errorf("projects summary of a robot with no recorded project = %q", got)
	}
}

// A platform that predates permissions and expiry ignores the fields it does
// not know and would mint a push-and-pull robot that never expires. The
// create is refused before any robot exists rather than handing out a login
// broader than the one asked for.
func TestRegistryRobotsCreateRefusesPermissionsAndExpiryOnAnOlderPlatform(t *testing.T) {
	for _, arguments := range [][]string{
		{"robots", "create", "cleanup", "--permission", "repository:pull"},
		{"robots", "create", "contractor", "--scope", "pull", "--expires-in-days", "30"},
	} {
		mock := &registryRobotsMock{}
		_, runError := runRegistryCommand(t, mock, "", arguments...)
		if runError == nil || !strings.Contains(runError.Error(), "does not support robot permissions or an expiry yet") ||
			mock.createRequest != nil {
			t.Fatalf("%v against an older platform: error=%v request=%+v", arguments, runError, mock.createRequest)
		}
	}
}

func unservedRouteClient(t *testing.T) *client.Client {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	return &client.Client{BaseURL: server.URL, Token: "test-token", HTTP: server.Client()}
}

func TestRegistryProjectsCommandsRegistered(t *testing.T) {
	registryCommand := newRegistryCommand()
	var projects []string
	for _, subcommand := range registryCommand.Commands() {
		if subcommand.Name() != "projects" {
			continue
		}
		for _, projectSubcommand := range subcommand.Commands() {
			projects = append(projects, projectSubcommand.Name())
		}
	}
	if strings.Join(projects, ",") != "create,delete,list,set-visibility" {
		t.Fatalf("registry projects subcommands = %v", projects)
	}
}

// The listing shows where to push for each project and how much of the limit
// is used; -o json answers the platform's own shape.
// withPublicDownloadsProject is registryProjectsFixture plus a public
// project, so the listing has one project the platform reports public and
// one it reports no visibility for.
func withPublicDownloadsProject() *client.RegistryProjectList {
	list := registryProjectsFixture()
	isPublic := true
	list.Projects = append(list.Projects, client.RegistryProject{Name: "downloads", Project: "org-abc-downloads",
		Host: "artifact.ankra.cloud", Public: &isPublic})
	list.TotalCount = 3
	return list
}

func TestRegistryProjectsList(t *testing.T) {
	output, runError := runRegistryCommand(t, &registryRobotsMock{projects: withPublicDownloadsProject()}, "", "projects", "list")
	if runError != nil {
		t.Fatalf("list: %v", runError)
	}
	for _, expected := range []string{"default", "artifact.ankra.cloud/org-abc", "staging", "artifact.ankra.cloud/org-abc-staging",
		"2 of 5 extra projects used.", "downloads", "yes"} {
		if !strings.Contains(output, expected) {
			t.Errorf("listing lacks %q:\n%s", expected, output)
		}
	}
	output, runError = runRegistryCommand(t, &registryRobotsMock{projects: withPublicDownloadsProject()}, "", "projects", "list", "-o", "json")
	var decoded client.RegistryProjectList
	if runError != nil || json.Unmarshal([]byte(output), &decoded) != nil || len(decoded.Projects) != 3 ||
		!decoded.Projects[0].IsDefault || decoded.ExtraProjectLimit != 5 || decoded.Projects[1].Public != nil ||
		decoded.Projects[2].Public == nil || !*decoded.Projects[2].Public {
		t.Fatalf("list -o json: error=%v\n%s", runError, output)
	}
}

func TestRegistryProjectsCreateAndDelete(t *testing.T) {
	mock := &registryRobotsMock{}
	output, runError := runRegistryCommand(t, mock, "", "projects", "create", " edge ")
	if runError != nil || mock.createdProject != "edge" ||
		!strings.Contains(output, "artifact.ankra.cloud/org-abc-edge") || !strings.Contains(output, "--registry-project edge") {
		t.Fatalf("create: error=%v created=%q\n%s", runError, mock.createdProject, output)
	}

	_, declinedError := runRegistryCommand(t, mock, "n\n", "projects", "delete", "staging")
	if exitCodeFor(declinedError) != exitCancelled || mock.deletedProject != "" {
		t.Fatalf("a declined prompt must cancel without calling the API: error=%v deleted=%q", declinedError, mock.deletedProject)
	}
	stdout, stderr, runError := runRegistryCommandSplit(t, mock, "y\n", "projects", "delete", "staging", "-o", "json")
	var decoded map[string]any
	if runError != nil || mock.deletedProject != "staging" || json.Unmarshal([]byte(stdout), &decoded) != nil ||
		decoded["deleted"] != true || !strings.Contains(stderr, `Delete registry project "staging"?`) {
		t.Fatalf("delete -o json: error=%v deleted=%q\nstdout=%s\nstderr=%s", runError, mock.deletedProject, stdout, stderr)
	}

	refused := &registryRobotsMock{projectsError: errors.New("Robot accounts are still bound to this project; revoke them first")}
	if _, refusedError := runRegistryCommand(t, refused, "", "projects", "delete", "staging", "--yes"); refusedError == nil ||
		!strings.Contains(refusedError.Error(), "still bound") {
		t.Fatalf("a refused delete must relay the platform's sentence, got %v", refusedError)
	}
}

// --public asks for a public project and says who can pull it; a platform
// that answers without the field created it private, and says so as an error.
func TestRegistryProjectsCreatePublic(t *testing.T) {
	mock := &registryRobotsMock{}
	output, runError := runRegistryCommand(t, mock, "", "projects", "create", "downloads", "--public")
	if runError != nil || mock.createdProject != "downloads" || !mock.createdPublic ||
		!strings.Contains(output, "without credentials") {
		t.Fatalf("create --public: error=%v public=%v\n%s", runError, mock.createdPublic, output)
	}
	if _, runError := runRegistryCommand(t, mock, "", "projects", "create", "staging"); runError != nil || mock.createdPublic {
		t.Fatalf("a create without --public must ask for a private project: error=%v public=%v", runError, mock.createdPublic)
	}
	older := &registryRobotsMock{ignoresPublic: true}
	if _, runError := runRegistryCommand(t, older, "", "projects", "create", "downloads", "--public"); runError == nil ||
		!strings.Contains(runError.Error(), "was created private and still exists") ||
		!strings.Contains(runError.Error(), "set-visibility downloads public") {
		t.Fatalf("a platform that ignored --public must be reported, got %v", runError)
	}
}

// set-visibility makes a project public after a confirmation, private
// without one, refuses an unknown visibility before calling the platform, and
// relays the platform's refusal of the default project.
func TestRegistryProjectsSetVisibility(t *testing.T) {
	mock := &registryRobotsMock{}
	_, declinedError := runRegistryCommand(t, mock, "n\n", "projects", "set-visibility", "downloads", "public")
	if exitCodeFor(declinedError) != exitCancelled || len(mock.visibilitySet) != 0 {
		t.Fatalf("a declined prompt must cancel without calling the API: error=%v set=%v", declinedError, mock.visibilitySet)
	}
	output, runError := runRegistryCommand(t, mock, "y\n", "projects", "set-visibility", "downloads", "Public")
	if runError != nil || !strings.Contains(output, "is public") || !strings.Contains(output, "without credentials") {
		t.Fatalf("set-visibility public: error=%v\n%s", runError, output)
	}
	output, runError = runRegistryCommand(t, mock, "", "projects", "set-visibility", "downloads", "private", "-o", "json")
	var decoded client.RegistryProject
	if runError != nil || json.Unmarshal([]byte(output), &decoded) != nil || decoded.Public == nil || *decoded.Public {
		t.Fatalf("set-visibility private -o json: error=%v\n%s", runError, output)
	}
	if strings.Join(mock.visibilitySet, ",") != "downloads=true,downloads=false" {
		t.Fatalf("visibility changes = %v", mock.visibilitySet)
	}
	if _, usageError := runRegistryCommand(t, mock, "", "projects", "set-visibility", "downloads", "open"); exitCodeFor(usageError) != exitUsage {
		t.Fatalf("an unknown visibility is a usage error, got %v", usageError)
	}
	if _, defaultError := runRegistryCommand(t, mock, "", "projects", "set-visibility", "default", "public", "--yes"); defaultError == nil ||
		!strings.Contains(defaultError.Error(), "cannot be made public") {
		t.Fatalf("the default project's refusal must be relayed, got %v", defaultError)
	}
}

// A platform that does not register the projects route says so in words,
// instead of surfacing a bare 404.
func TestRegistryProjectsOnAPlatformThatPredatesThem(t *testing.T) {
	mock := &registryRobotsMock{projectsError: unservedRouteError(t)}
	for _, arguments := range [][]string{
		{"projects", "list"},
		{"projects", "create", "edge"},
		{"projects", "delete", "edge", "--yes"},
		{"robots", "create", "edge-ci", "--registry-project", "edge"},
	} {
		_, runError := runRegistryCommand(t, mock, "", arguments...)
		if runError == nil || !strings.Contains(runError.Error(), "does not serve registry projects yet") {
			t.Errorf("%v against a platform without the route = %v", arguments, runError)
		}
	}
	if mock.createRequest != nil {
		t.Fatalf("a robot was created on a platform that would have ignored --project: %+v", mock.createRequest)
	}
}

// --project binds the robot to one of the organisation's projects: the
// request carries the name, "default" is the organisation's own project and
// is not sent, and a name the organisation does not have is refused before
// any robot exists.
func TestRegistryRobotsCreateOnAProject(t *testing.T) {
	mock := &registryRobotsMock{}
	if _, runError := runRegistryCommand(t, mock, "", "robots", "create", "staging-ci", "--registry-project", " Staging "); runError != nil {
		t.Fatalf("create --project: %v", runError)
	}
	encoded, _ := json.Marshal(mock.createRequest)
	if string(encoded) != `{"name":"staging-ci","scope":"push","project":"staging"}` {
		t.Fatalf("wire body = %s", encoded)
	}

	mock = &registryRobotsMock{projectsError: errors.New("the projects route must not be asked for the default project")}
	if _, runError := runRegistryCommand(t, mock, "", "robots", "create", "main-ci", "--registry-project", "default"); runError != nil {
		t.Fatalf("create --project default: %v", runError)
	}
	encoded, _ = json.Marshal(mock.createRequest)
	if string(encoded) != `{"name":"main-ci","scope":"push"}` {
		t.Fatalf("the default project must not be sent, got %s", encoded)
	}

	mock = &registryRobotsMock{}
	_, missingError := runRegistryCommand(t, mock, "", "robots", "create", "nowhere", "--registry-project", "production")
	if exitCodeFor(missingError) != exitUsage || !strings.Contains(missingError.Error(), "default, staging") ||
		!strings.Contains(missingError.Error(), "ankra registry projects create production") || mock.createRequest != nil {
		t.Fatalf("a project the organisation does not have: error=%v request=%+v", missingError, mock.createRequest)
	}
}

// A robot on an extra project is shown by the name the member addresses the
// project by, with the registry's own name beside it.
func TestRegistryRobotProjectsSummaryNamesAnExtraProject(t *testing.T) {
	cases := map[string]client.RegistryRobot{
		"staging (org-abc-staging)": {ProjectName: "staging", Project: "org-abc-staging", Projects: []string{"org-abc-staging"}},
		"org-abc":                   {ProjectName: "default", Project: "org-abc", Projects: []string{"org-abc"}},
		"commerce-images":           {Project: "commerce-images", Projects: []string{"commerce-images"}},
	}
	for want, robot := range cases {
		if got := registryRobotProjectsSummary(robot); got != want {
			t.Errorf("projects summary of %+v = %q, want %q", robot, got, want)
		}
	}
}

// A token that may create robots (credentials.write) but not read them
// (credentials.read) is not refused by the support check, which reads the
// listing (ankra-0bm15): the create goes ahead and its answer is checked.
func TestRegistryRobotsCreateWithAWriteOnlyToken(t *testing.T) {
	readDenied := &client.PermissionDeniedError{Permission: "credentials.read"}
	expiresAt := time.Now().Add(90 * 24 * time.Hour).UTC().Format(time.RFC3339)
	honoured := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret", DockerLogin: "docker login ..."}
	honoured.Name = "cleanup"
	honoured.Scope = "custom"
	honoured.Permissions = []string{"repository:pull", "artifact:delete"}
	honoured.ExpiresAt = &expiresAt

	mock := &registryRobotsMock{listFail: readDenied, created: honoured}
	output, runError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup",
		"--permission", "repository:pull,artifact:delete", "--expires-in-days", "90")
	if runError != nil || mock.createRequest == nil || mock.deleted != "" || !strings.Contains(output, "s3cret") {
		t.Fatalf("an honoured create from a write-only token: error=%v request=%+v deleted=%q\n%s",
			runError, mock.createRequest, mock.deleted, output)
	}

	// A platform that ignored the fields minted a broader robot that never
	// expires: it is deleted again and its secret never shown.
	ignored := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret", DockerLogin: "docker login ..."}
	ignored.Name = "cleanup"
	mock = &registryRobotsMock{listFail: readDenied, created: ignored}
	output, runError = runRegistryCommand(t, mock, "", "robots", "create", "cleanup",
		"--permission", "repository:pull,artifact:delete", "--expires-in-days", "90")
	if runError == nil || mock.deleted != "cleanup" || strings.Contains(output, "s3cret") ||
		!strings.Contains(runError.Error(), "did not honour --permission and --expires-in-days") ||
		!strings.Contains(runError.Error(), "deleted again") {
		t.Fatalf("an ignored create: error=%v deleted=%q\n%s", runError, mock.deleted, output)
	}

	mock = &registryRobotsMock{listFail: readDenied, created: ignored, deleteFail: errors.New("boom")}
	output, runError = runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--expires-in-days", "30")
	if runError == nil || strings.Contains(output, "s3cret") ||
		!strings.Contains(runError.Error(), "delete it with 'ankra registry robots delete cleanup'") {
		t.Fatalf("an ignored create whose delete failed: error=%v\n%s", runError, output)
	}

	// An answer broader or longer-lived than asked is not honoured either;
	// the repository:pull the platform adds to a push grant is not extra.
	tooLate := time.Now().Add(400 * 24 * time.Hour).UTC().Format(time.RFC3339)
	broader := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret"}
	broader.Name = "cleanup"
	broader.Permissions = []string{"repository:pull", "repository:push", "artifact:delete"}
	broader.ExpiresAt = &tooLate
	mock = &registryRobotsMock{listFail: readDenied, created: broader}
	_, runError = runRegistryCommand(t, mock, "", "robots", "create", "cleanup",
		"--permission", "repository:pull,artifact:delete", "--expires-in-days", "90")
	if runError == nil || mock.deleted != "cleanup" ||
		!strings.Contains(runError.Error(), "did not honour --permission and --expires-in-days") {
		t.Fatalf("a broader, longer-lived answer: error=%v deleted=%q", runError, mock.deleted)
	}
	pushed := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret"}
	pushed.Name = "builder"
	pushed.Permissions = []string{"repository:pull", "repository:push"}
	mock = &registryRobotsMock{listFail: readDenied, created: pushed}
	if _, pushError := runRegistryCommand(t, mock, "", "robots", "create", "builder", "--permission", "repository:push"); pushError != nil ||
		mock.deleted != "" {
		t.Fatalf("push with the pull the platform adds: error=%v deleted=%q", pushError, mock.deleted)
	}

	// Any other listing failure still stops the create before it is sent.
	mock = &registryRobotsMock{listFail: errors.New("platform unavailable")}
	if _, otherError := runRegistryCommand(t, mock, "", "robots", "create", "cleanup", "--expires-in-days", "30"); otherError == nil ||
		mock.createRequest != nil {
		t.Fatalf("a failed support check must stop the create: error=%v request=%+v", otherError, mock.createRequest)
	}
}

// The create help names the permissions a create needs, including the
// credentials.reveal the platform asks for past the two presets.
func TestRegistryRobotsCreateHelpNamesThePermissions(t *testing.T) {
	createCommand := newRegistryRobotsCreateCommand()
	for _, expected := range []string{"credentials.write", "credentials.reveal", "credentials.read"} {
		if !strings.Contains(createCommand.Long, expected) {
			t.Errorf("create help does not mention %s", expected)
		}
	}
}

// --project from a token that may create robots but not read the project
// listing is not refused for it: the create goes ahead, and an answer bound
// to any other project than the one asked for is deleted again with its
// secret never shown.
func TestRegistryRobotsCreateOnAProjectWithAWriteOnlyToken(t *testing.T) {
	readDenied := &client.PermissionDeniedError{Permission: "credentials.read"}
	honoured := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret", DockerLogin: "docker login ..."}
	honoured.Name = "staging-ci"
	honoured.ProjectName = "staging"
	mock := &registryRobotsMock{projectsError: readDenied, created: honoured}
	output, runError := runRegistryCommand(t, mock, "", "robots", "create", "staging-ci", "--registry-project", "staging")
	if runError != nil || mock.createRequest == nil || mock.createRequest.Project != "staging" || mock.deleted != "" ||
		!strings.Contains(output, "s3cret") {
		t.Fatalf("an honoured create from a write-only token: error=%v request=%+v deleted=%q\n%s",
			runError, mock.createRequest, mock.deleted, output)
	}

	ignored := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret", DockerLogin: "docker login ..."}
	ignored.Name = "staging-ci"
	ignored.ProjectName = "default"
	mock = &registryRobotsMock{projectsError: readDenied, created: ignored}
	output, runError = runRegistryCommand(t, mock, "", "robots", "create", "staging-ci", "--registry-project", "staging")
	if runError == nil || mock.deleted != "staging-ci" || strings.Contains(output, "s3cret") ||
		!strings.Contains(runError.Error(), "did not honour --registry-project") ||
		!strings.Contains(runError.Error(), `project "default"`) {
		t.Fatalf("a create bound to another project: error=%v deleted=%q\n%s", runError, mock.deleted, output)
	}
}

// --registry creates the robot on a Harbor the organisation runs itself, with
// the admin credential named beside it; the Ankra registry's project listing
// is never consulted for that registry's project, and "default" is sent as a
// project name like any other there. A platform that predates integrated
// registries ignores the fields and mints on the Ankra registry instead, so
// an answer without the registry is deleted again before its secret is shown.
func TestRegistryRobotsCreateOnAnIntegratedRegistry(t *testing.T) {
	integrated := func(registry string) *client.RegistryRobotWithSecret {
		robot := &client.RegistryRobotWithSecret{RegistryRobot: registryRobotFixture(), Secret: "s3cret", DockerLogin: "docker login ..."}
		robot.Registry = registry
		robot.Host = "artifact.example-org.dev"
		robot.Project = "workspace-images"
		robot.ProjectName = ""
		return robot
	}
	mock := &registryRobotsMock{projectsError: errors.New("the Ankra registry's projects must not be asked about an integrated registry"),
		created: integrated("example-org-harbor")}
	output, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--registry", " example-org-harbor ",
		"--admin-credential", "example-org-harbor-robot-admin", "--registry-project", "Workspace-Images")
	if runError != nil || mock.deleted != "" || !strings.Contains(output, "s3cret") {
		t.Fatalf("create --registry: error=%v deleted=%q\n%s", runError, mock.deleted, output)
	}
	encoded, _ := json.Marshal(mock.createRequest)
	if string(encoded) != `{"name":"jenkins","scope":"push","project":"workspace-images","registry":"example-org-harbor",`+
		`"admin_credential_name":"example-org-harbor-robot-admin"}` {
		t.Fatalf("wire body = %s", encoded)
	}

	mock = &registryRobotsMock{created: integrated("example-org-harbor")}
	if _, runError := runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--registry", "example-org-harbor",
		"--admin-credential", "admin", "--registry-project", "default"); runError != nil || mock.createRequest.Project != "default" {
		t.Fatalf("a project named default on an integrated registry: error=%v request=%+v", runError, mock.createRequest)
	}

	mock = &registryRobotsMock{created: integrated("")}
	output, runError = runRegistryCommand(t, mock, "", "robots", "create", "jenkins", "--registry", "example-org-harbor",
		"--admin-credential", "admin", "--registry-project", "platform-charts")
	if runError == nil || mock.deleted != "jenkins" || strings.Contains(output, "s3cret") ||
		!strings.Contains(runError.Error(), "did not honour --registry") ||
		!strings.Contains(runError.Error(), "ankra helm credentials create") {
		t.Fatalf("a platform that ignored --registry: error=%v deleted=%q\n%s", runError, mock.deleted, output)
	}

	for _, arguments := range [][]string{
		{"robots", "create", "jenkins", "--registry", "example-org-harbor"},
		{"robots", "create", "jenkins", "--admin-credential", "example-org-harbor-robot-admin"},
		{"robots", "create", "jenkins", "--registry", "example-org-harbor", "--admin-credential", "admin"},
	} {
		mock = &registryRobotsMock{}
		_, usageError := runRegistryCommand(t, mock, "", arguments...)
		if exitCodeFor(usageError) != exitUsage || mock.createRequest != nil {
			t.Fatalf("%v: error=%v request=%+v", arguments, usageError, mock.createRequest)
		}
	}
}

// A robot on an integrated registry names that registry and the credential
// it is managed with.
func TestPrintRegistryRobotNamesAnIntegratedRegistry(t *testing.T) {
	robot := registryRobotFixture()
	robot.Host = "artifact.example-org.dev"
	robot.Registry = "example-org-harbor"
	robot.AdminCredentialName = "example-org-harbor-robot-admin"
	command := newRegistryCommand()
	var stdout bytes.Buffer
	command.SetOut(&stdout)
	printRegistryRobot(command, nil, &robot)
	if !strings.Contains(stdout.String(),
		"Registry:    artifact.example-org.dev (integrated as example-org-harbor, managed with example-org-harbor-robot-admin)") {
		t.Fatalf("output:\n%s", stdout.String())
	}
}

// With --registry the projects listed are the integrated registry's own, the
// ones a robot there is bound to by name - not the Ankra registry's. A
// platform that answers the Ankra registry's projects instead is refused.
func TestRegistryProjectsListOnAnIntegratedRegistry(t *testing.T) {
	mock := &registryRobotsMock{projectsError: errors.New("the Ankra registry's projects must not be listed")}
	output, runError := runRegistryCommand(t, mock, "", "projects", "list", "--registry", "example-org-harbor",
		"--admin-credential", "example-org-harbor-robot-admin")
	if runError != nil || !strings.Contains(output, "artifact.example-org.dev/platform-charts") ||
		strings.Contains(output, "extra projects used") ||
		!slices.Equal(mock.integratedListedWith, []string{"example-org-harbor", "example-org-harbor-robot-admin"}) {
		t.Fatalf("list --registry: error=%v asked=%v\n%s", runError, mock.integratedListedWith, output)
	}

	mock = &registryRobotsMock{integratedProjects: registryProjectsFixture()}
	_, olderError := runRegistryCommand(t, mock, "", "projects", "list", "--registry", "example-org-harbor",
		"--admin-credential", "admin")
	if olderError == nil || !strings.Contains(olderError.Error(), "does not list the projects of an integrated registry") {
		t.Fatalf("an older platform answering the Ankra registry's projects: %v", olderError)
	}

	mock = &registryRobotsMock{}
	if _, usageError := runRegistryCommand(t, mock, "", "projects", "list", "--registry", "example-org-harbor"); exitCodeFor(usageError) != exitUsage {
		t.Fatalf("--registry without --admin-credential: %v", usageError)
	}
}
