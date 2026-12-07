package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"ankra/internal/client"
	"ankra/internal/pages/pagestest"
)

func TestPagesGitConnectsARepositoryWithThePlatformDefaults(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	stdout, stderr, runError := runPages(t, fake, "", "git", "connect", "docs",
		"--repository", "https://github.com/acme/handbook.git")
	if runError != nil {
		t.Fatalf("connect: %v\n%s%s", runError, stdout, stderr)
	}
	source, connected := fake.GitSource("docs")
	if !connected || source.RepositoryOwner != "acme" || source.RepositoryName != "handbook" ||
		source.ProductionBranch != "main" || source.RootDirectory != "" || !source.Previews {
		t.Fatalf("stored source = %+v (connected %v)", source, connected)
	}
	bodies := fake.GitBodies()
	if len(bodies) != 1 {
		t.Fatalf("connect bodies = %v", bodies)
	}
	if _, sentPreviews := bodies[0]["previews"]; sentPreviews {
		t.Errorf("a first connect without --previews sent previews: %v", bodies[0])
	}
	if bodies[0]["provider"] != client.PagesGitProviderGitHub {
		t.Errorf("provider = %v", bodies[0]["provider"])
	}
	for _, want := range []string{"github.com/acme/handbook", "Production branch: main", "push to main"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}
}

func TestPagesGitConnectKeepsTheSettingsAFlagLeavesOut(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ConnectGit("docs", client.PagesGitSource{RepositoryOwner: "acme", RepositoryName: "handbook",
		ProductionBranch: "trunk", RootDirectory: "public", Previews: false})

	_, _, runError := runPages(t, fake, "", "git", "connect", "docs", "--repository", "Acme/Handbook", "--root", "site")
	if runError != nil {
		t.Fatalf("connect: %v", runError)
	}
	source, _ := fake.GitSource("docs")
	if source.ProductionBranch != "trunk" || source.RootDirectory != "site" || source.Previews {
		t.Fatalf("a setting the caller left out was reset: %+v", source)
	}
	if body := fake.GitBodies()[0]; body["previews"] != false {
		t.Errorf("previews off was not sent on, so the platform would turn it on: %v", body)
	}
}

func TestPagesGitConnectToAnotherRepositoryStartsFromItsDefaults(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ConnectGit("docs", client.PagesGitSource{RepositoryOwner: "acme", RepositoryName: "old",
		ProductionBranch: "trunk", RootDirectory: "public", Previews: false})

	_, _, runError := runPages(t, fake, "", "git", "connect", "docs", "--repository", "acme/new")
	if runError != nil {
		t.Fatalf("connect: %v", runError)
	}
	source, _ := fake.GitSource("docs")
	if source.RepositoryName != "new" || source.ProductionBranch != "main" || source.RootDirectory != "" || source.Previews {
		t.Fatalf("source = %+v, want main from the root with previews kept off", source)
	}
}

func TestPagesGitConnectTakesTheFlagsItIsGiven(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ConnectGit("docs", client.PagesGitSource{RepositoryOwner: "acme", RepositoryName: "handbook",
		ProductionBranch: "trunk", RootDirectory: "public", Previews: false})

	_, _, runError := runPages(t, fake, "", "git", "connect", "docs", "--repository", "acme/handbook",
		"--branch", "release", "--root", "", "--previews")
	if runError != nil {
		t.Fatalf("connect: %v", runError)
	}
	source, _ := fake.GitSource("docs")
	if source.ProductionBranch != "release" || source.RootDirectory != "" || !source.Previews {
		t.Fatalf("source = %+v", source)
	}
}

func TestPagesGitConnectRefusesARepositoryItCannotNameBeforeAsking(t *testing.T) {
	for _, repository := range []string{"gitlab.com/acme/handbook", "acme", "acme/handbook/extra", "https://github.com/acme"} {
		t.Run(repository, func(t *testing.T) {
			fake := pagestest.New(t)
			fake.AddSite("docs")
			_, _, runError := runPages(t, fake, "", "git", "connect", "docs", "--repository", repository)
			if exitCodeFor(runError) != exitUsage {
				t.Fatalf("error = %v (exit %d), want a usage error", runError, exitCodeFor(runError))
			}
			if requests := fake.Requests(); len(requests) != 0 {
				t.Errorf("asked the platform anyway: %v", requests)
			}
		})
	}
}

func TestPagesGitConnectPassesTheRepositoryRefusalOn(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.RefuseRepository("acme", "secret")

	_, _, runError := runPages(t, fake, "", "git", "connect", "docs", "--repository", "acme/secret")
	if runError == nil || !strings.Contains(runError.Error(), "Install the Ankra GitHub App") {
		t.Fatalf("error = %v", runError)
	}
	if _, connected := fake.GitSource("docs"); connected {
		t.Error("an unreadable repository was connected")
	}
}

func TestPagesGitShowNamesTheCommandWhenNothingIsConnected(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")

	_, _, runError := runPages(t, fake, "", "git", "show", "docs")
	if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "ankra pages git connect docs") {
		t.Fatalf("error = %v (exit %d)", runError, exitCodeFor(runError))
	}
}

func TestPagesGitShowPrintsTheSourceAsJSON(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ConnectGit("docs", client.PagesGitSource{RepositoryOwner: "acme", RepositoryName: "handbook",
		ProductionBranch: "main", Previews: true})

	stdout, _, runError := runPages(t, fake, "", "git", "show", "docs", "-o", "json")
	if runError != nil {
		t.Fatalf("show: %v", runError)
	}
	var document map[string]any
	if decodeError := json.Unmarshal([]byte(stdout), &document); decodeError != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", decodeError, stdout)
	}
	if document["repository_owner"] != "acme" || document["site_name"] != "docs" {
		t.Fatalf("document = %v", document)
	}
}

func TestPagesGitDisconnectConfirmsFirst(t *testing.T) {
	fake := pagestest.New(t)
	fake.AddSite("docs")
	fake.ConnectGit("docs", client.PagesGitSource{RepositoryOwner: "acme", RepositoryName: "handbook",
		ProductionBranch: "main", Previews: true})

	_, _, declinedError := runPages(t, fake, "n\n", "git", "disconnect", "docs")
	if _, connected := fake.GitSource("docs"); exitCodeFor(declinedError) != exitCancelled || !connected {
		t.Fatalf("declined: %v (exit %d), still connected %v", declinedError, exitCodeFor(declinedError), connected)
	}
	stdout, _, runError := runPages(t, fake, "", "git", "disconnect", "docs", "--yes")
	if _, connected := fake.GitSource("docs"); runError != nil || connected ||
		!strings.Contains(stdout, "no longer deploys from a repository") {
		t.Fatalf("disconnect --yes: %v, still connected %v, stdout %q", runError, connected, stdout)
	}
}

func TestParsePagesGitRepositoryReadsTheWaysAGitHubRepositoryIsWritten(t *testing.T) {
	for _, value := range []string{"acme/handbook", " acme/handbook ", "github.com/acme/handbook",
		"https://github.com/acme/handbook", "https://github.com/acme/handbook/", "https://github.com/acme/handbook.git",
		"http://www.github.com/acme/handbook", "git@github.com:acme/handbook.git"} {
		owner, name, parseError := parsePagesGitRepository(value)
		if parseError != nil || owner != "acme" || name != "handbook" {
			t.Errorf("%q = %q, %q, %v", value, owner, name, parseError)
		}
	}
}
