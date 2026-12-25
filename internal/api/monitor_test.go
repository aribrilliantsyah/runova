package api_test

import (
	"net/http"
	"testing"
	"time"

	"runova/internal/store"
)

func TestServerMonitor(t *testing.T) {
	e := newEnv(t)
	const path = "/api/server/monitor"
	user := e.addUser("operator", "operator-password", store.RoleUser)
	if got := e.client().do("GET", path, nil); got.status != http.StatusUnauthorized {
		t.Fatalf("anonymous access: %d", got.status)
	}
	if got := e.login(user.Username, "operator-password").do("GET", path, nil); got.status != http.StatusForbidden {
		t.Fatalf("regular user access: %d", got.status)
	}
	now := e.clock.Now()
	for _, a := range []store.Activity{
		{Action: store.ActLoginFailed, At: now.Add(-20 * time.Minute).UnixMilli(), IP: "192.0.2.12"},
		{Action: store.ActLoginFailed, At: now.Add(-5 * time.Minute).UnixMilli(), IP: "192.0.2.1"},
		{Action: store.ActLoginFailed, At: now.UnixMilli(), IP: "192.0.2.1"},
		{Action: store.ActLoginFailed, At: now.UnixMilli(), IP: "192.0.2.2"},
	} {
		if err := e.store.Log(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	got := e.login("admin", adminPassword).do("GET", path, nil)
	if got.status != http.StatusOK {
		t.Fatalf("admin access: %d: %s", got.status, got.body)
	}
	var snapshot struct {
		At           int64
		Counts       store.MonitorCounts
		LoginHistory []int `json:"login_history"`
	}
	got.into(t, &snapshot)
	if snapshot.At != now.UnixMilli() || snapshot.Counts.Users != 2 || snapshot.Counts.FailedLogins != 3 || snapshot.Counts.FailedLoginIPs != 2 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	if len(snapshot.LoginHistory) != 15 || snapshot.LoginHistory[9] != 1 || snapshot.LoginHistory[14] != 2 {
		t.Fatalf("unexpected login history: %v", snapshot.LoginHistory)
	}
}
