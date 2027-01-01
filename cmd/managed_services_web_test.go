package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"ankra/internal/client"
)

// fakeServicePublishedStatement is the sentence a plan carries for a service
// it publishes on the internet, word for word as the platform writes it.
const fakeServicePublishedStatement = "This service is published on the internet at https://uptime.cluster.org.ankra.cc. " +
	"Installing it adds a DNS record for that name and requests a certificate for it from the cluster's certificate issuer. " +
	"Anyone on the internet can open this address; the service itself decides what they see and who can sign in."

// The review shown before the question names the address a setup opens on the
// internet, with the sentence the person approves. Without it a person
// confirmed a public service from the command line and was never told
// (ankra-otrxtu.48.16).
func TestServicesSetupSaysBeforeConfirmingThatTheServiceIsOnTheInternet(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	platform.planPublicHostnames = map[string]any{
		"hostnames": []string{"uptime.cluster.org.ankra.cc"}, "statement": fakeServicePublishedStatement}

	stdout, stderr, runError := runServicesCommand(t, platform, "n\n",
		"setup", "orders-db", "--package", "postgresql", "--cluster", fakeServiceClusterID, "--consumer", fakeServiceConsumerID)
	if runError == nil {
		t.Fatal("a setup answered no must not be confirmed")
	}
	shown := stdout + stderr
	for _, expected := range []string{"  On internet:    https://uptime.cluster.org.ankra.cc\n", "                  " + fakeServicePublishedStatement + "\n"} {
		if !strings.Contains(shown, expected) {
			t.Errorf("the review shown before the question lacks %q:\n%s", expected, shown)
		}
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("nothing may be confirmed after a no, got %d confirms", len(confirms))
	}
}

// A review another person confirms names the address too, before its question,
// and -o json carries the block; a review that publishes nothing shows none.
func TestServicesReviewsSayThatTheServiceIsOnTheInternet(t *testing.T) {
	platform := newFakeServicesPlatform(t)
	stdout, _, runError := runServicesCommand(t, platform, "", "reviews", "get", fakeServiceReviewID)
	if runError != nil {
		t.Fatal(runError)
	}
	if strings.Contains(stdout, "On internet:") {
		t.Errorf("a review that publishes nothing must not show an address:\n%s", stdout)
	}

	platform.planPublicHostnames = map[string]any{
		"hostnames": []string{"uptime.cluster.org.ankra.cc"}, "statement": fakeServicePublishedStatement}
	stdout, stderr, runError := runServicesCommand(t, platform, "n\n", "reviews", "confirm", fakeServiceReviewID, "--digest", fakeServiceReviewDigest)
	if runError == nil {
		t.Fatal("a confirmation answered no must not go through")
	}
	// The command stops at the no, so what it printed came before the question.
	if !strings.Contains(stderr, "as reviewed above?") {
		t.Fatalf("the confirmation must ask its question:\n%s", stderr)
	}
	if !strings.Contains(stdout, "  On internet:    https://uptime.cluster.org.ankra.cc\n") || !strings.Contains(stdout, fakeServicePublishedStatement) {
		t.Errorf("the address and its sentence must be shown before the question is answered:\n%s", stdout)
	}
	if confirms := platform.requests(http.MethodPost, "/confirm"); len(confirms) != 0 {
		t.Fatalf("nothing may be confirmed after a no, got %d confirms", len(confirms))
	}

	stdout, _, runError = runServicesCommand(t, platform, "", "reviews", "get", fakeServiceReviewID, "-o", "json")
	if runError != nil {
		t.Fatal(runError)
	}
	var summary client.ServiceReviewSummary
	if decodeError := json.Unmarshal([]byte(stdout), &summary); decodeError != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", decodeError, stdout)
	}
	if summary.PublicHostnames == nil || len(summary.PublicHostnames.Hostnames) != 1 || summary.PublicHostnames.Statement != fakeServicePublishedStatement {
		t.Errorf("-o json must carry the review's public_hostnames block, got %+v", summary.PublicHostnames)
	}
}

// A plan that publishes nothing says nothing about the internet, and one with
// several names shows each.
func TestServicesSetupShowsEveryPublishedAddressAndNothingForAPrivateService(t *testing.T) {
	names := &serviceNames{clustersLoaded: true, clusters: map[string]string{}}
	review := func(published map[string]any) string {
		plan := fakeServiceReview(false)["plan"].(map[string]any)
		if published != nil {
			plan["public_hostnames"] = published
		}
		var out bytes.Buffer
		printServiceReviewPlan(&out, names, "postgresql 1.1.0",
			client.ServiceReview{ID: fakeServiceReviewID, Digest: fakeServiceReviewDigest, Plan: plan})
		return out.String()
	}
	if shown := review(nil); strings.Contains(shown, "On internet:") {
		t.Errorf("a plan that publishes nothing must not show an address:\n%s", shown)
	}
	shown := review(map[string]any{"hostnames": []string{"a.example.ankra.cc", "b.example.ankra.cc"}, "statement": "Both are on the internet."})
	for _, expected := range []string{"On internet:    https://a.example.ankra.cc\n", "On internet:    https://b.example.ankra.cc\n", "Both are on the internet.\n"} {
		if strings.Count(shown, expected) != 1 {
			t.Errorf("the review must show %q once:\n%s", expected, shown)
		}
	}
}

// A running service with a web application shows where it opens and which
// Secret holds the login it was set up with, never a value, and JSON output
// carries the platform's field. Any other service shows no web page.
func TestServicesGetShowsTheWebPageAndItsLogin(t *testing.T) {
	names := &serviceNames{clustersLoaded: true, packagesLoaded: true, applicationsLoaded: true, clusters: map[string]string{fakeServiceClusterID: "prod"}}
	instance := client.ServiceInstance{Name: "uptime", ClusterID: fakeServiceClusterID,
		Connection: &client.ServiceConnection{Namespace: "uptime", Secret: client.ServiceSecretReference{Name: "oneuptime-telemetry", Keys: []string{"headers"}}},
		WebAccess: &client.ServiceWebAccess{URL: "https://uptime.cluster.org.ankra.cc",
			Secret: client.ServiceSecretReference{Name: "oneuptime-admin", Keys: []string{"email", "password"}}}}
	var out bytes.Buffer
	printServiceInstance(&out, names, instance)
	for _, expected := range []string{"  Web page:\n    Address:   https://uptime.cluster.org.ankra.cc\n",
		"    Login:     Secret oneuptime-admin (keys: email, password), as the service was set up\n",
		"ankra cluster get secrets oneuptime-admin -n uptime --cluster prod --reveal\n"} {
		if !strings.Contains(out.String(), expected) {
			t.Errorf("the service lacks %q:\n%s", expected, out.String())
		}
	}
	encoded, marshalError := json.Marshal(instance)
	if marshalError != nil {
		t.Fatal(marshalError)
	}
	if want := `"web_access":{"url":"https://uptime.cluster.org.ankra.cc","secret":{"name":"oneuptime-admin","keys":["email","password"]}}`; !strings.Contains(string(encoded), want) {
		t.Errorf("JSON output lacks %s: %s", want, encoded)
	}

	const restored = "               It was restored from uptime-before, so everyone signs in as they did there.\n"
	if strings.Contains(out.String(), "It was restored from") {
		t.Errorf("a service that started empty has no other service's logins:\n%s", out.String())
	}
	source := "uptime-before"
	instance.WebAccess.RestoredFrom = &source
	out.Reset()
	printServiceInstance(&out, names, instance)
	if !strings.Contains(out.String(), restored) {
		t.Errorf("a restored service lacks %q:\n%s", restored, out.String())
	}

	instance.Connection = nil
	out.Reset()
	printServiceInstance(&out, names, instance)
	if !strings.Contains(out.String(), "ankra cluster get secrets oneuptime-admin -n uptime --cluster prod --reveal\n") {
		t.Errorf("without a connection the login is read from the service's own namespace:\n%s", out.String())
	}

	instance.WebAccess = nil
	out.Reset()
	printServiceInstance(&out, names, instance)
	if strings.Contains(out.String(), "Web page:") {
		t.Errorf("a service without a web application must not show one:\n%s", out.String())
	}
}
