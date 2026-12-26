package cmd

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const (
	serviceAlertsTestServiceID = "2c9a7e5d-4b1f-4d8e-a6c3-1e2f3a4b5c6d"
	serviceAlertsTestAlertID   = "8d1e4f2a-6b3c-4d5e-9f7a-1c2b3d4e5f6a"
	serviceAlertsTestSlackID   = "3f6c2a8e-1b4d-4c7a-9e2f-5d8b7a6c4e1f"
	serviceAlertsTestService   = "/api/v1/org/service-admission/instances/" + serviceAlertsTestServiceID
	serviceAlertsTestPath      = serviceAlertsTestService + "/alerts"
	serviceAlertsTestInstance  = `{"id":"` + serviceAlertsTestServiceID + `","name":"orders-db","cluster_id":"c1"}`
	serviceAlertsTestAlert     = `{"alert_id":"` + serviceAlertsTestAlertID + `","rule_id":"r","name":"A disk is 90% full or more","own":true,
		"says":"When a disk is 90% full or more, for 10 minutes","condition":{"signal":"disk_above","hold_minutes":10,"threshold_percent":90},
		"severity":"critical","send_to":[{"integration_id":"` + serviceAlertsTestSlackID + `","type":"slack","label":"ops-slack"}],
		"enabled":true,"last_firing":null,"evaluation":"unknown","unknown_reason":"disk_not_measured"}`
)

func requireSentBody(t *testing.T, request clusterParityRequest, wanted string) {
	t.Helper()
	var expected map[string]any
	if decodeError := json.Unmarshal([]byte(wanted), &expected); decodeError != nil {
		t.Fatalf("the wanted body is not JSON: %v", decodeError)
	}
	if !reflect.DeepEqual(request.body, expected) {
		t.Errorf("%s %s body = %v, want %v", request.method, request.path, request.body, expected)
	}
}

func lastClusterParityRequest(t *testing.T, server *clusterParityServer) clusterParityRequest {
	t.Helper()
	requests := server.seen()
	if len(requests) == 0 {
		t.Fatal("nothing was sent")
	}
	return requests[len(requests)-1]
}

func TestServicesAlerts(t *testing.T) {
	run := func(t *testing.T, input string, arguments ...string) (string, string, error) {
		return runFreshCommand(t, newServicesAlertsCommand(), apiClient, input, arguments...)
	}
	t.Run("list", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
			"GET " + serviceAlertsTestPath: `{"alerts":[` + serviceAlertsTestAlert + `],"truncated":true,"limit":100}`})
		stdout, _, runError := run(t, "", "list", serviceAlertsTestServiceID)
		if runError != nil {
			t.Fatal(runError)
		}
		for _, wanted := range []string{"A disk is 90% full or more", "critical", "disk_not_measured", "ops-slack", "Showing the first 100"} {
			if !strings.Contains(stdout, wanted) {
				t.Errorf("output lacks %q:\n%s", wanted, stdout)
			}
		}
		server.responses["GET "+serviceAlertsTestPath] = `{"alerts":[],"truncated":false,"limit":100}`
		if stdout, _, _ = run(t, "", "list", serviceAlertsTestServiceID); !strings.Contains(stdout, "No alerts on this service.") {
			t.Errorf("empty list reads %q", stdout)
		}
	})
	t.Run("a platform that keeps the surface closed says so", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance})
		_, _, runError := run(t, "", "list", serviceAlertsTestServiceID)
		if exitCodeFor(runError) != exitNotFound || !strings.Contains(runError.Error(), "not open to this organisation yet") {
			t.Errorf("error = %v (exit %d)", runError, exitCodeFor(runError))
		}
		server.responses["GET "+serviceAlertsTestPath] = `{"detail":"permission_denied","permission":"alerts.read"}`
		server.statuses["GET "+serviceAlertsTestPath] = http.StatusForbidden
		if _, _, runError = run(t, "", "list", serviceAlertsTestServiceID); exitCodeFor(runError) != exitForbidden {
			t.Errorf("error = %v (exit %d)", runError, exitCodeFor(runError))
		}
	})
	t.Run("create", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance, "POST " + serviceAlertsTestPath: serviceAlertsTestAlert})
		if _, _, runError := run(t, "", "create", serviceAlertsTestServiceID, "--signal", "not_answering", "--send-to", serviceAlertsTestSlackID); runError != nil {
			t.Fatal(runError)
		}
		requireSentBody(t, lastClusterParityRequest(t, server), `{"condition":{"signal":"not_answering","hold_minutes":1},"send_to":["`+serviceAlertsTestSlackID+`"]}`)
		sent := len(server.seen())
		for _, arguments := range [][]string{
			{"--signal", "disk_above"}, {"--signal", "backup_failed", "--threshold-percent", "90"},
		} {
			_, _, runError := run(t, "", append([]string{"create", serviceAlertsTestServiceID, "--send-to", serviceAlertsTestSlackID}, arguments...)...)
			if exitCodeFor(runError) != exitUsage {
				t.Errorf("%v: %v (exit %d)", arguments, runError, exitCodeFor(runError))
			}
		}
		if len(server.seen()) != sent {
			t.Error("a refused create sent a request")
		}
	})
	t.Run("update keeps what is not given", func(t *testing.T) {
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
			"GET " + serviceAlertsTestPath:                                  `{"alerts":[` + serviceAlertsTestAlert + `]}`,
			"PUT " + serviceAlertsTestPath + "/" + serviceAlertsTestAlertID: serviceAlertsTestAlert})
		update := []string{"update", serviceAlertsTestServiceID, serviceAlertsTestAlertID}
		if _, _, runError := run(t, "", append(update, "--hold-minutes", "5")...); runError != nil {
			t.Fatal(runError)
		}
		requireSentBody(t, lastClusterParityRequest(t, server), `{"name":"A disk is 90% full or more","condition":{"signal":"disk_above","hold_minutes":5,"threshold_percent":90},"send_to":["`+serviceAlertsTestSlackID+`"]}`)
		if _, _, runError := run(t, "", append(update, "--threshold-percent", "80")...); runError != nil {
			t.Fatal(runError)
		}
		requireSentBody(t, lastClusterParityRequest(t, server), `{"condition":{"signal":"disk_above","hold_minutes":10,"threshold_percent":80},"send_to":["`+serviceAlertsTestSlackID+`"]}`)
		if _, _, runError := run(t, "", append(update, "--signal", "backup_failed", "--name", "Backups")...); runError != nil {
			t.Fatal(runError)
		}
		requireSentBody(t, lastClusterParityRequest(t, server), `{"name":"Backups","condition":{"signal":"backup_failed","hold_minutes":10},"send_to":["`+serviceAlertsTestSlackID+`"]}`)
		if _, _, runError := run(t, "", update...); exitCodeFor(runError) != exitUsage {
			t.Errorf("an update with nothing to change: %v", runError)
		}
		if _, _, runError := run(t, "", "update", serviceAlertsTestServiceID, "other", "--hold-minutes", "5"); exitCodeFor(runError) != exitNotFound {
			t.Errorf("an unknown alert: %v", runError)
		}
	})
	t.Run("delete asks first and reads the outcome", func(t *testing.T) {
		alertPath := serviceAlertsTestPath + "/" + serviceAlertsTestAlertID
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
			"GET " + serviceAlertsTestPath: `{"alerts":[` + serviceAlertsTestAlert + `]}`, "DELETE " + alertPath: `{"success":true,"message":""}`})
		_, stderr, runError := run(t, "n\n", "delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID)
		if exitCodeFor(runError) != exitCancelled || !strings.Contains(stderr, "orders-db") || lastClusterParityRequest(t, server).method != http.MethodGet {
			t.Errorf("declined delete: %v, %q", runError, stderr)
		}
		if _, _, runError = run(t, "", "delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--yes"); runError != nil {
			t.Fatal(runError)
		}
		if lastClusterParityRequest(t, server).method != http.MethodDelete {
			t.Error("the alert was not deleted")
		}
		server.responses["DELETE "+alertPath] = `{"success":false,"message":"still referenced"}`
		if _, _, runError = run(t, "", "delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--yes"); runError == nil || !strings.Contains(runError.Error(), "still referenced") {
			t.Errorf("an alert the platform kept reads as deleted: %v", runError)
		}
	})
	t.Run("--yes skips the question and nothing else", func(t *testing.T) {
		alertPath := serviceAlertsTestPath + "/" + serviceAlertsTestAlertID
		server := newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
			"DELETE " + alertPath: `{"success":true,"message":""}`})
		for _, scenario := range []struct {
			list     string
			exitCode int
			says     string
		}{
			{`{"alerts":[` + strings.Replace(serviceAlertsTestAlert, `"own":true`, `"own":false`, 1) + `]}`, exitUsage, "was not made for this service"},
			{`{"alerts":[]}`, exitNotFound, "has no alert"},
			{`{"alerts":[],"truncated":true,"limit":100}`, exitError, "could not be checked"},
		} {
			server.responses["GET "+serviceAlertsTestPath] = scenario.list
			_, _, runError := run(t, "", "delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--yes")
			if exitCodeFor(runError) != scenario.exitCode || !strings.Contains(runError.Error(), scenario.says) {
				t.Errorf("%s: %v (exit %d)", scenario.list, runError, exitCodeFor(runError))
			}
			if last := lastClusterParityRequest(t, server); last.method != http.MethodGet {
				t.Errorf("%s: sent %s %s", scenario.list, last.method, last.path)
			}
		}
	})
	t.Run("a write with an unreadable answer is not a failure", func(t *testing.T) {
		alertPath := serviceAlertsTestPath + "/" + serviceAlertsTestAlertID
		create := []string{"create", serviceAlertsTestServiceID, "--signal", "not_answering", "--send-to", serviceAlertsTestSlackID}
		update := []string{"update", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--hold-minutes", "5"}
		remove := []string{"delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--yes"}
		for _, scenario := range []struct {
			arguments []string
			route     string
			answers   []string
		}{
			{create, "POST " + serviceAlertsTestPath, []string{"", `"made"`}},
			{update, "PUT " + alertPath, []string{"", `[]`}},
			{remove, "DELETE " + alertPath, []string{"", `[]`, `{}`}},
		} {
			for _, answer := range scenario.answers {
				newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
					"GET " + serviceAlertsTestPath: `{"alerts":[` + serviceAlertsTestAlert + `]}`, scenario.route: answer})
				_, _, runError := run(t, "", scenario.arguments...)
				if exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "may or may not have been done") ||
					!strings.Contains(runError.Error(), "ankra services alerts list") {
					t.Errorf("%s answered %q: %v (exit %d)", scenario.route, answer, runError, exitCodeFor(runError))
				}
			}
		}
	})
	t.Run("a bare 404 on one alert does not close the surface", func(t *testing.T) {
		newClusterParityServer(t, map[string]string{"GET " + serviceAlertsTestService: serviceAlertsTestInstance,
			"GET " + serviceAlertsTestPath: `{"alerts":[` + serviceAlertsTestAlert + `]}`})
		for _, arguments := range [][]string{
			{"update", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--hold-minutes", "5"},
			{"delete", serviceAlertsTestServiceID, serviceAlertsTestAlertID, "--yes"},
		} {
			_, _, runError := run(t, "", arguments...)
			if exitCodeFor(runError) != exitNotFound || strings.Contains(runError.Error(), "not open") || !strings.Contains(runError.Error(), "may be deleted already") {
				t.Errorf("%v: %v (exit %d)", arguments, runError, exitCodeFor(runError))
			}
		}
	})
}

func TestAlertsStopSetting(t *testing.T) {
	const (
		policyPath  = "/api/v1/org/alerts/stop-policy"
		clusterPath = policyPath + "/clusters/" + testClusterID
		policy      = `{"organisation":{"on_stop":"close","quiet_minutes":15,"source":"default","environment":null},
			"environments":[{"environment":"production","on_stop":"keep_open","quiet_minutes":null,"cluster_count":3}],
			"clusters":[{"cluster_id":"c1","cluster_name":"staging","environment":"test","on_stop":"close","quiet_minutes":5}],"environment_labels":["production"]}`
		clusterAnswer = `{"cluster_id":"c1","environment":"test","effective":{"on_stop":"keep_open","quiet_minutes":null,"source":"cluster","environment":null},
			"inherited":{"on_stop":"close","quiet_minutes":30,"source":"environment","environment":"test"}}`
	)
	newServer := func(t *testing.T) *clusterParityServer {
		return newClusterParityServer(t, map[string]string{"GET " + policyPath: policy, "PUT " + policyPath: policy,
			"PUT " + policyPath + "/environments": policy, "DELETE " + policyPath + "/environments": policy,
			"GET " + clusterPath: clusterAnswer, "PUT " + clusterPath: clusterAnswer, "DELETE " + clusterPath: clusterAnswer})
	}
	run := func(t *testing.T, arguments ...string) (string, error) {
		stdout, _, runError := runFreshCommand(t, newAlertsStopSettingCommand(), apiClient, "", arguments...)
		return stdout, runError
	}
	t.Run("get", func(t *testing.T) {
		newServer(t)
		stdout, runError := run(t, "get")
		if runError != nil {
			t.Fatal(runError)
		}
		for _, wanted := range []string{"closes after 15 quiet minutes", "Ankra's default", "production (3 clusters)", "stays open until", "staging", "closes after 5"} {
			if !strings.Contains(stdout, wanted) {
				t.Errorf("output lacks %q:\n%s", wanted, stdout)
			}
		}
		if stdout, runError = run(t, "get", "--cluster", testClusterID); runError != nil {
			t.Fatal(runError)
		}
		for _, wanted := range []string{"stays open until", "the cluster's own setting", "closes after 30 quiet minutes", "environment test"} {
			if !strings.Contains(stdout, wanted) {
				t.Errorf("output lacks %q:\n%s", wanted, stdout)
			}
		}
	})
	t.Run("set and unset reach the scope that is named", func(t *testing.T) {
		server := newServer(t)
		for _, step := range []struct {
			arguments []string
			method    string
			path      string
			query     string
			body      string
		}{
			{[]string{"set", "--on-stop", "close", "--quiet-minutes", "30"}, "PUT", policyPath, "", `{"on_stop":"close","quiet_minutes":30}`},
			{[]string{"set", "--environment", "production", "--on-stop", "keep-open"}, "PUT", policyPath + "/environments", "", `{"environment":"production","on_stop":"keep_open"}`},
			{[]string{"set", "--cluster", testClusterID, "--on-stop", "keep-open"}, "PUT", clusterPath, "", `{"on_stop":"keep_open"}`},
			{[]string{"unset", "--environment", "a b"}, "DELETE", policyPath + "/environments", "environment=a+b", ""},
			{[]string{"unset", "--cluster", testClusterID}, "DELETE", clusterPath, "", ""},
		} {
			if _, runError := run(t, step.arguments...); runError != nil {
				t.Fatalf("%v: %v", step.arguments, runError)
			}
			last := lastClusterParityRequest(t, server)
			if last.method != step.method || last.path != step.path || last.query != step.query {
				t.Errorf("%v sent %s %s?%s", step.arguments, last.method, last.path, last.query)
			}
			if step.body != "" {
				requireSentBody(t, last, step.body)
			}
		}
	})
	t.Run("a change with an unreadable answer is not a failure", func(t *testing.T) {
		server := newServer(t)
		for _, answer := range []string{"", `[]`} {
			server.responses["PUT "+policyPath], server.responses["DELETE "+clusterPath] = answer, answer
			for _, arguments := range [][]string{{"set", "--on-stop", "keep-open"}, {"unset", "--cluster", testClusterID}} {
				_, runError := run(t, arguments...)
				if exitCodeFor(runError) != exitError || !strings.Contains(runError.Error(), "may or may not have been done") ||
					!strings.Contains(runError.Error(), "ankra alerts stop-setting get") {
					t.Errorf("%v answered %q: %v (exit %d)", arguments, answer, runError, exitCodeFor(runError))
				}
			}
		}
	})
	t.Run("refusals send no change", func(t *testing.T) {
		server := newServer(t)
		for _, arguments := range [][]string{
			{"set"}, {"set", "--on-stop", "close"}, {"set", "--on-stop", "close", "--quiet-minutes", "4"},
			{"set", "--on-stop", "keep-open", "--quiet-minutes", "30"},
			{"set", "--on-stop", "keep-open", "--environment", ""},
			{"set", "--on-stop", "keep-open", "--cluster", ""},
			{"set", "--on-stop", "keep-open", "--cluster", testClusterID, "--environment", "production"},
			{"unset"},
		} {
			if _, runError := run(t, arguments...); exitCodeFor(runError) != exitUsage {
				t.Errorf("%v: %v (exit %d)", arguments, runError, exitCodeFor(runError))
			}
		}
		if requests := server.seen(); len(requests) != 0 {
			t.Errorf("sent %v", requests)
		}
		server.statuses["PUT "+policyPath] = http.StatusForbidden
		server.responses["PUT "+policyPath] = `{"detail":"permission_denied","permission":"alerts.manage"}`
		if _, runError := run(t, "set", "--on-stop", "keep-open"); exitCodeFor(runError) != exitForbidden {
			t.Errorf("without the permission: %v", runError)
		}
	})
}
