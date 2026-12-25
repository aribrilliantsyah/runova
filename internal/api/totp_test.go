package api_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"runova/internal/api"
	"runova/internal/secret"
)

func TestAuthenticatorEnrollmentAndReplay(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(t.TempDir(), "key")
	if err := secret.GenerateKey(path); err != nil {
		t.Fatal(err)
	}
	box, err := secret.LoadKey(path)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Close()
	e.srv = httptest.NewServer(api.New(api.Config{Store: e.store, Now: e.clock.Now, Box: box, DataDir: e.dataDir}))
	t.Cleanup(e.srv.Close)
	old := e.login("admin", adminPassword)
	current := e.login("admin", adminPassword)
	setup := current.do("POST", "/api/me/totp/setup", map[string]string{"password": adminPassword})
	if setup.status != 200 {
		t.Fatalf("setup: %d %s", setup.status, setup.body)
	}
	var seed map[string]string
	setup.into(t, &seed)
	if !strings.HasPrefix(seed["qr"], "data:image/png;base64,") {
		t.Fatal("QR missing")
	}
	code := func() string {
		value, err := totp.GenerateCode(seed["secret"], e.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if got := current.do("POST", "/api/me/totp/enable", map[string]string{"password": adminPassword, "code": code()}); got.status != 200 {
		t.Fatalf("enable: %d %s", got.status, got.body)
	}
	if got := old.do("GET", "/api/me", nil); got.status != http.StatusUnauthorized {
		t.Fatal("old session survived")
	}
	key := map[string]string{"name": "laptop", "password": adminPassword}
	if got := current.do("POST", "/api/me/mcp-keys", key); got.status != http.StatusBadRequest {
		t.Fatal("key issued without the authenticator code")
	}
	key["code"] = code()
	if got := current.do("POST", "/api/me/mcp-keys", key); got.status != http.StatusBadRequest {
		t.Fatal("key issued with a reused authenticator code")
	}
	e.clock.advance(30 * time.Second)
	key["code"] = code()
	if got := current.do("POST", "/api/me/mcp-keys", key); got.status != http.StatusCreated {
		t.Fatalf("key creation: %d", got.status)
	}
	login := map[string]string{"username": "admin", "password": adminPassword}
	if got := e.client().do("POST", "/api/login", login); got.status != http.StatusPreconditionRequired {
		t.Fatal("missing code accepted")
	}
	e.clock.advance(30 * time.Second)
	login["code"] = code()
	if got := e.client().do("POST", "/api/login", login); got.status != 200 {
		t.Fatalf("login: %d %s", got.status, got.body)
	}
	if got := e.client().do("POST", "/api/login", login); got.status != 401 {
		t.Fatal("reused code accepted")
	}
	e.clock.advance(30 * time.Second)
	if got := current.do("POST", "/api/me/totp/disable", map[string]string{"password": adminPassword, "code": code()}); got.status != 200 {
		t.Fatalf("disable: %d %s", got.status, got.body)
	}
	delete(login, "code")
	if got := e.client().do("POST", "/api/login", login); got.status != 200 {
		t.Fatal("login after disabling MFA failed")
	}
}
