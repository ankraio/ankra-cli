package cmd

import (
	"strings"
	"testing"
)

func TestBoxSSHConfigResolvesNamesOnlyWhenGenerated(t *testing.T) {
	previous := baseURL
	baseURL = "https://platform.example"
	t.Cleanup(func() { baseURL = previous })
	out, _ := runBoxCommand(t, "ssh-config demo", "", 0, boxLookup)
	if !strings.HasPrefix(out, "Host ankra-box-demo\n") || !strings.Contains(out, " box ssh-proxy "+boxTestID+" ") || strings.Contains(out, "synthetic") {
		t.Fatal("expected pinned config with no credentials")
	}
	next := boxRead("", `{"boxes":[],"next_cursor":"more"}`)
	out, _ = runBoxCommand(t, "ssh-config", "", 0, next, boxRead("?cursor=more", boxTestList))
	if strings.Count(out, "Host ankra-box-demo\n") != 1 {
		t.Error("did not list all pages")
	}
	runBoxCommand(t, "ssh-config unknown", "", exitNotFound, boxRead("?name=unknown", `{"boxes":[]}`))
}
