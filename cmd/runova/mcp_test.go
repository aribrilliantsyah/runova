package main

import (
	"strings"
	"testing"
)

func TestMCPKeyLifecycle(t *testing.T) {
	env := map[string]string{"RUNOVA_DATA": t.TempDir()}
	if r := runIn(t, env, "admin", "create", "owner"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	call := func(args ...string) result { return runIn(t, env, append([]string{"mcp"}, args...)...) }
	key := call("create", "owner", "desktop")
	if key.code != 0 || !strings.HasPrefix(key.stdout, "rnv_mcp_") {
		t.Fatal("key issuance failed")
	}
	list := call("list", "owner")
	if list.code != 0 || !strings.HasPrefix(list.stdout, "desktop\t") || strings.Contains(list.stdout, "rnv_mcp_") {
		t.Fatal("unexpected connection list")
	}
	if r := call("revoke", "owner", "desktop"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if r := call("list", "owner"); r.code != 0 || r.stdout != "" {
		t.Fatal("revoked key still listed")
	}
	if r := call("create", "owner", "desktop"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if r := runIn(t, env, "admin", "reset-password", "owner"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if r := call("list", "owner"); r.code != 0 || r.stdout != "" {
		t.Fatal("password reset retained key")
	}
}
