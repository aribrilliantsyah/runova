package api_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"runova/internal/api"
	"runova/internal/store"
)

func TestPostgresCopyAdminAndSingleJob(t *testing.T) {
	e := newEnv(t)
	u := e.addUser("owner", "owner-password", store.RoleUser)
	db, err := e.store.CreateDatabase(t.Context(), store.Database{UserID: u.ID, Name: "owner_test"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.store.CreateDatabase(t.Context(), store.Database{UserID: u.ID, Name: "owner_second"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		if _, err := e.store.CreateDatabase(t.Context(), store.Database{UserID: u.ID, Name: fmt.Sprintf("owner_extra_%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	var copied []int64
	wait := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var jobs sync.WaitGroup
	e.srv.Close()
	e.srv = httptest.NewServer(api.New(api.Config{Store: e.store, Now: e.clock.Now, Context: ctx, Deploys: &jobs,
		CopyDBToDocker: func(ctx context.Context, selected store.Database) (string, error) {
			copied = append(copied, selected.ID)
			select {
			case <-wait:
				return "test-copy", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
	}))
	t.Cleanup(e.srv.Close)
	owner := e.login("owner", "owner-password")
	admin := e.login("admin", adminPassword)
	const path = "/api/server/postgres-copy"
	data := map[string]int64{"database_id": db.ID}
	if r := owner.do("POST", path, data); r.status != 403 {
		t.Fatalf("non-admin copy status = %d", r.status)
	}
	page := admin.do("GET", path+"?q=OWNER&offset=25&limit=25", nil)
	var list struct {
		Databases []store.DatabaseRow
		Total     int
	}
	page.into(t, &list)
	if page.status != 200 || list.Total != 27 || len(list.Databases) != 2 || list.Databases[0].Owner != "owner" {
		t.Fatalf("search page: %d %s", page.status, page.body)
	}
	filtered := admin.do("GET", path+"?q=second", nil)
	filtered.into(t, &list)
	if list.Total != 1 || len(list.Databases) != 1 || list.Databases[0].ID != second.ID {
		t.Fatalf("database name search: %s", filtered.body)
	}
	if r := admin.do("POST", path, map[string][]int64{"database_ids": {db.ID, second.ID}}); r.status != 202 {
		t.Fatalf("accepted copy status = %d", r.status)
	}
	if r := admin.do("POST", path, data); r.status != 409 {
		t.Fatalf("concurrent copy status = %d", r.status)
	}
	close(wait)
	done := make(chan struct{})
	go func() { jobs.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("copy did not finish")
	}
	if len(copied) != 2 || copied[0] != db.ID || copied[1] != second.ID {
		t.Fatalf("migration order: %v", copied)
	}
	r := admin.do("GET", path, nil)
	if r.status != 200 || !strings.Contains(string(r.body), "test-copy") {
		t.Fatalf("copy result = %d %s", r.status, r.body)
	}
}
