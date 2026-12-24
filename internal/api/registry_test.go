package api_test

import (
	"context"
	"runova/internal/docker"
	"strconv"
	"strings"
	"testing"

	"runova/internal/store"
)

func TestRegistryCredentialLifecycle(t *testing.T) {
	e := newImageAPI(t)
	r := e.c.do("POST", "/api/registry-credentials", obj{"host": "GHCR.io", "username": "budi", "token": imgToken})
	if r.status != 201 || strings.Contains(string(r.body), imgToken) || strings.Contains(string(r.body), "token") {
		t.Fatalf("add = %d %s", r.status, r.body)
	}
	var added struct {
		ID       int64  `json:"id"`
		Host     string `json:"host"`
		Username string `json:"username"`
	}
	r.into(t, &added)
	if added.Host != "ghcr.io" || added.Username != "budi" || added.ID == 0 {
		t.Fatalf("added = %+v", added)
	}

	r = e.c.do("GET", "/api/registry-credentials", nil)
	var list []obj
	r.into(t, &list)
	if r.status != 200 || len(list) != 1 || list[0]["host"] != "ghcr.io" || list[0]["created_at"] == nil {
		t.Fatalf("list = %d %s", r.status, r.body)
	}
	if strings.Contains(string(r.body), imgToken) || strings.Contains(string(r.body), "token") || strings.Contains(string(r.body), "user_id") {
		t.Fatalf("list exposes more than id, host, username, created_at: %s", r.body)
	}

	if r := e.c.do("POST", "/api/registry-credentials", obj{"host": "ghcr.io", "username": "budi", "token": "other"}); r.status != 409 {
		t.Fatalf("second credential for a host = %d %s", r.status, r.body)
	}
	for name, body := range map[string]obj{
		"no token":   {"host": "ghcr.io", "username": "u", "token": ""},
		"no user":    {"host": "ghcr.io", "username": "", "token": "t"},
		"scheme":     {"host": "https://ghcr.io", "username": "u", "token": "t"},
		"path":       {"host": "ghcr.io/kantor", "username": "u", "token": "t"},
		"not a host": {"host": "kantor", "username": "u", "token": "t"},
	} {
		if r := e.c.do("POST", "/api/registry-credentials", body); r.status != 400 {
			t.Errorf("%s = %d %s", name, r.status, r.body)
		}
	}

	// The login is only ever stored sealed and never shows in the activity.
	acts := e.c.do("GET", "/api/activity", nil)
	if !strings.Contains(string(acts.body), store.ActRegistryAdd) || !strings.Contains(string(acts.body), "ghcr.io") ||
		!strings.Contains(string(acts.body), "budi") || strings.Contains(string(acts.body), imgToken) {
		t.Fatalf("activity = %s", acts.body)
	}

	path := "/api/registry-credentials/" + strconv.FormatInt(added.ID, 10)
	if r := e.c.do("DELETE", path, nil); r.status != 204 {
		t.Fatalf("delete = %d %s", r.status, r.body)
	}
	if r := e.c.do("DELETE", path, nil); r.status != 404 {
		t.Fatalf("delete twice = %d", r.status)
	}
	if r := e.c.do("DELETE", "/api/registry-credentials/abc", nil); r.status != 404 {
		t.Fatalf("delete bad id = %d", r.status)
	}
	acts = e.c.do("GET", "/api/activity", nil)
	if !strings.Contains(string(acts.body), store.ActRegistryDelete) || strings.Contains(string(acts.body), imgToken) {
		t.Fatalf("activity after delete = %s", acts.body)
	}
}

func TestRegistryCredentialInUse(t *testing.T) {
	e := newImageAPI(t)
	id := e.c.addCredential("ghcr.io", imgToken)
	var up uploadResult
	e.c.inspect(imgRepo+":1", int(id)).into(t, &up)
	r := e.c.do("POST", "/api/apps", obj{"upload_id": up.ID, "name": "kantor", "memory_mb": 256, "registry_credential_id": int(id)})
	if r.status != 201 {
		t.Fatalf("create = %d %s", r.status, r.body)
	}
	r = e.c.do("DELETE", "/api/registry-credentials/"+strconv.Itoa(int(id)), nil)
	if r.status != 409 || !strings.Contains(r.errMsg(t), "kantor") || strings.Contains(string(r.body), imgToken) {
		t.Fatalf("delete in use = %d %s", r.status, r.body)
	}
}

// createImageApp makes the "kantor" image app, optionally with a credential.
func (e *imageAPI) createImageApp(cred any) int64 {
	e.c.e.t.Helper()
	var up uploadResult
	e.c.inspect(imgRepo+":1", nil).into(e.c.e.t, &up)
	body := obj{"upload_id": up.ID, "name": "kantor", "memory_mb": 256}
	if cred != nil {
		body["registry_credential_id"] = cred
	}
	r := e.c.do("POST", "/api/apps", body)
	if r.status != 201 {
		e.c.e.t.Fatalf("create = %d %s", r.status, r.body)
	}
	var created struct{ App store.App }
	r.into(e.c.e.t, &created)
	e.c.waitStatus(created.App.ID, "running")
	e.deploys.Wait()
	return created.App.ID
}

func TestPatchAppRegistryCredential(t *testing.T) {
	e := newImageAPI(t)
	first := int(e.c.addCredential("ghcr.io", imgToken))
	other := int(e.c.addCredential("docker.io", "other-token"))
	id := e.createImageApp(first)
	path := appPath(id, "")
	credOf := func() any {
		var b struct{ App store.App }
		e.c.do("GET", path, nil).into(t, &b)
		if b.App.RegistryCredentialID == nil {
			return nil
		}
		return int(*b.App.RegistryCredentialID)
	}

	if r := e.c.do("PATCH", path, obj{"registry_credential_id": other}); r.status != 400 || !strings.Contains(r.errMsg(t), "docker.io") {
		t.Fatalf("host mismatch = %d %s", r.status, r.body)
	}
	foreign := int(e.login2().addCredential("ghcr.io", "ani-token"))
	if r := e.c.do("PATCH", path, obj{"registry_credential_id": foreign}); r.status != 404 {
		t.Fatalf("foreign credential = %d %s", r.status, r.body)
	}
	if r := e.c.do("PATCH", path, obj{"registry_credential_id": 99999}); r.status != 404 {
		t.Fatalf("unknown credential = %d %s", r.status, r.body)
	}
	if credOf() != first {
		t.Fatalf("a refused change moved the credential: %v", credOf())
	}

	if r := e.c.do("PATCH", path, obj{"registry_credential_id": nil}); r.status != 200 || strings.Contains(string(r.body), `"redeploy_required":true`) || credOf() != nil {
		t.Fatalf("clear = %d %s", r.status, r.body)
	}
	if r := e.c.do("PATCH", path, obj{"memory_mb": 256}); r.status != 200 {
		t.Fatalf("unrelated patch = %d", r.status)
	}
	if credOf() != nil {
		t.Fatalf("a patch without the field changed the credential")
	}
	if r := e.c.do("PATCH", path, obj{"registry_credential_id": first}); r.status != 200 || credOf() != first {
		t.Fatalf("set = %d %s", r.status, r.body)
	}
}

func TestRotateRegistryToken(t *testing.T) {
	e := newImageAPI(t)
	logs := captureLogs(t)
	const fresh = "fresh-token-777"
	id := int(e.c.addCredential("ghcr.io", imgToken))
	appID := e.createImageApp(id)

	var pulled []string
	e.hook.pull = func(a docker.RegistryAuth) { pulled = append(pulled, a.Password) }
	redeploy := func() {
		t.Helper()
		e.engine.RemoveImage(context.Background(), imgRepo+"@"+imgDigest) // the server lost the image: the deploy pulls again
		if r := e.c.do("POST", appPath(appID, "/deploy"), nil); r.status != 202 {
			t.Fatalf("deploy = %d %s", r.status, r.body)
		}
		e.deploys.Wait()
	}
	path := "/api/registry-credentials/" + strconv.Itoa(id)
	r := e.c.do("PUT", path, obj{"username": "budi2", "token": fresh})
	var v obj
	r.into(t, &v)
	if r.status != 200 || v["username"] != "budi2" || v["host"] != "ghcr.io" || strings.Contains(string(r.body), fresh) {
		t.Fatalf("put = %d %s", r.status, r.body)
	}
	redeploy()
	if len(pulled) != 1 || pulled[0] != fresh {
		t.Fatalf("the next pull used %v, want the new token", pulled)
	}
	for _, p := range []string{"/api/registry-credentials", "/api/activity?limit=50"} {
		if body := e.c.do("GET", p, nil).body; strings.Contains(string(body), fresh) || strings.Contains(string(body), imgToken) {
			t.Fatalf("%s leaks a token: %s", p, body)
		}
	}
	acts := e.c.do("GET", "/api/activity", nil)
	if !strings.Contains(string(acts.body), store.ActRegistryUpdate) || !strings.Contains(string(acts.body), "budi2") {
		t.Fatalf("activity = %s", acts.body)
	}
	if strings.Contains(logs.String(), fresh) {
		t.Fatalf("log has the token")
	}

	for name, c := range map[string]struct {
		cl   *client
		path string
		body obj
		want int
	}{
		"foreign":  {e.login2(), path, obj{"username": "x", "token": "y"}, 404},
		"no token": {e.c, path, obj{"username": "x", "token": ""}, 400},
		"unknown":  {e.c, "/api/registry-credentials/9999", obj{"username": "x", "token": "y"}, 404},
	} {
		if r := c.cl.do("PUT", c.path, c.body); r.status != c.want {
			t.Errorf("%s = %d %s", name, r.status, r.body)
		}
	}
}

func (e *imageAPI) login2() *client {
	e.addUser("ani", "ani-password-1", store.RoleUser)
	return e.login("ani", "ani-password-1")
}
