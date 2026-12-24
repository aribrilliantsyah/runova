package dbx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"runova/internal/docker"
	"runova/internal/docker/dockertest"
	"runova/internal/store"
)

type fakeDBs struct{ names []string }

func (f *fakeDBs) Login(_ context.Context, u store.User) (string, string, []string, error) {
	return u.Username, "rolepw", f.names, nil
}
func (f *fakeDBs) Port() int { return 5432 }

// env is a service whose containers are all served by one fake DBX.
type env struct {
	svc    *Service
	engine *dockertest.Fake
	dbs    *fakeDBs
	now    time.Time

	mu     sync.Mutex
	saved  []map[string]any
	broken bool // every request fails, like a container that died
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{engine: dockertest.New(), dbs: &fakeDBs{names: []string{"budi_app", "budi_toko"}}, now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.broken {
			w.WriteHeader(502)
			return
		}
		password := ""
		for _, c := range e.engine.Containers() {
			for _, v := range c.Spec.Env {
				if p, ok := strings.CutPrefix(v, "DBX_PASSWORD="); ok && strings.HasPrefix(r.URL.Path, base(c)+"/") {
					password = p
				}
			}
		}
		_, path, _ := strings.Cut(r.URL.Path, "/api/")
		switch {
		case password == "":
			w.WriteHeader(404)
		case path == "auth/check":
		case path == "auth/login":
			var in struct{ Password string }
			json.NewDecoder(r.Body).Decode(&in)
			if in.Password != password {
				w.WriteHeader(401)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "dbx_session", Value: "s-" + password[:4]})
		case r.Header.Get("Cookie") != "dbx_session=s-"+password[:4]:
			w.WriteHeader(401)
		case path == "connection/save":
			var in struct{ Configs []map[string]any }
			json.NewDecoder(r.Body).Decode(&in)
			e.saved = append(e.saved, in.Configs...)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	e.engine.AddImage(Image)
	e.svc = &Service{
		Engine: e.engine, DBs: e.dbs, Now: func() time.Time { return e.now },
		Address: func(int) string { return strings.TrimPrefix(srv.URL, "http://") },
	}
	return e
}

func base(c dockertest.Container) string {
	for _, v := range c.Spec.Env {
		if p, ok := strings.CutPrefix(v, "DBX_PUBLIC_BASE_PATH="); ok {
			return p
		}
	}
	return "?"
}

func user(id int64) store.User { return store.User{ID: id, Username: "budi"} }

func (e *env) open(t *testing.T, id int64) *Instance {
	t.Helper()
	in, err := e.svc.Open(context.Background(), user(id))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestOpenStartsALockedDownContainer(t *testing.T) {
	e := newEnv(t)
	in := e.open(t, 7)
	list := e.engine.Containers()
	if len(list) != 1 {
		t.Fatalf("containers = %d", len(list))
	}
	s := list[0].Spec
	if s.User != "100007:100007" || !s.ReadOnly || s.MemoryBytes != 256<<20 || s.HostPort != 0 || len(s.Binds) != 0 || len(s.ExtraHosts) != 0 {
		t.Errorf("spec = %+v", s)
	}
	if s.Labels[Label] != "7" || s.Labels["runova.app"] != "" {
		t.Errorf("labels = %v", s.Labels)
	}
	if s.Network != "runova-dbx-0" || s.IP != "172.30.255.2" || !slices.Contains(e.engine.Calls(), "internal network runova-dbx-0 172.30.255.0/28") {
		t.Errorf("network %q ip %q calls %v", s.Network, s.IP, e.engine.Calls())
	}
	for _, dir := range []string{"/app/data", "/tmp"} {
		if o := s.Tmpfs[dir]; !strings.Contains(o, "size=64m") || !strings.Contains(o, "uid=100007") {
			t.Errorf("tmpfs %s = %q", dir, o)
		}
	}
	c := e.saved[0]
	if c["host"] != "172.30.255.1" || c["username"] != "budi" || c["password"] != "rolepw" || c["idle_disconnect_secs"] != 60.0 {
		t.Errorf("connection = %v", c)
	}
	if len(in.Code) != 32 || in.Cookie() == "" {
		t.Errorf("code %q cookie %q", in.Code, in.Cookie())
	}
}

func TestOpenAgainReusesAndSyncsDatabases(t *testing.T) {
	e := newEnv(t)
	first := e.open(t, 7)
	e.dbs.names = []string{"budi_baru"}
	if e.open(t, 7) != first {
		t.Error("second open made a new instance")
	}
	last := e.saved[len(e.saved)-1]
	if v := last["visible_databases"].([]any); len(v) != 1 || v[0] != "budi_baru" || last["id"] != e.saved[0]["id"] {
		t.Errorf("saved = %v", last)
	}
}

func TestConcurrentOpensMakeOneContainer(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := e.svc.Open(context.Background(), user(7)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(e.engine.CallsWithPrefix("create ")); n != 1 {
		t.Errorf("creates = %d", n)
	}
}

func TestFindOnlyForTheOwner(t *testing.T) {
	e := newEnv(t)
	a, b := e.open(t, 1), e.open(t, 2)
	if e.svc.Find(1, a.Code) != a || e.svc.Find(1, b.Code) != nil || e.svc.Find(3, a.Code) != nil || e.svc.Find(1, "") != nil {
		t.Error("Find mixes up owners")
	}
}

func TestSlots(t *testing.T) {
	e := newEnv(t)
	for id := range int64(MaxInstances) {
		e.open(t, id+1)
	}
	if _, err := e.svc.Open(context.Background(), user(9)); !errors.Is(err, ErrFull) {
		t.Fatalf("err = %v, want ErrFull", err)
	}
	if err := e.svc.StopUser(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if in := e.open(t, 9); in.slot != 1 {
		t.Errorf("slot = %d, want the freed 1", in.slot)
	}
}

func TestOpenRefusals(t *testing.T) {
	e := newEnv(t)
	e.dbs.names = nil
	if _, err := e.svc.Open(context.Background(), user(1)); !errors.Is(err, ErrNoDatabase) {
		t.Errorf("no database: %v", err)
	}
	e = newEnv(t)
	e.engine.RemoveImage(context.Background(), Image)
	if _, err := e.svc.Open(context.Background(), user(1)); !errors.Is(err, ErrNoImage) {
		t.Errorf("no image: %v", err)
	}
}

func TestFailedStartLeavesNothing(t *testing.T) {
	e := newEnv(t)
	e.broken = true
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := e.svc.Open(ctx, user(1))
	if err == nil || len(e.engine.Containers()) != 0 || e.svc.Of(1) != nil {
		t.Errorf("err %v, containers %d", err, len(e.engine.Containers()))
	}
	if strings.Contains(err.Error(), "rolepw") {
		t.Errorf("error leaks the password: %v", err)
	}
}

func TestDeadInstanceIsReplaced(t *testing.T) {
	e := newEnv(t)
	old := e.open(t, 1)
	// Docker lost the container: its address answers 404 from now on.
	e.engine.RemoveContainer(context.Background(), containerName(old.slot))
	if in := e.open(t, 1); in == old || in.Code == old.Code {
		t.Error("dead instance was reused")
	}
}

func TestStopIdle(t *testing.T) {
	e := newEnv(t)
	in := e.open(t, 1)
	running := func() bool { return e.svc.Of(1) != nil && len(e.engine.Containers()) == 1 }
	step := func(d time.Duration) bool {
		e.now = e.now.Add(d)
		if err := e.svc.StopIdle(context.Background()); err != nil {
			t.Fatal(err)
		}
		return running()
	}
	if !step(14 * time.Minute) {
		t.Fatal("stopped before the idle limit")
	}
	done := in.Use(e.svc.now)
	if !step(time.Hour) {
		t.Fatal("stopped during a request")
	}
	done()
	done() // a second call must not count twice
	if !step(14 * time.Minute) {
		t.Fatal("the end of a request is activity")
	}
	if step(time.Minute) {
		t.Fatal("still running after 15 idle minutes")
	}
	in = e.open(t, 1)
	defer in.Use(e.svc.now)()
	if step(8 * time.Hour) {
		t.Error("still running after the age limit")
	}
}

func TestCleanRemovesOnlyDBX(t *testing.T) {
	e := newEnv(t)
	e.engine.Add(dockertest.Container{Name: "runova-dbx-2", Spec: docker.ContainerSpec{Labels: map[string]string{Label: "4"}}})
	e.engine.Add(dockertest.Container{Name: "runova-app", Spec: docker.ContainerSpec{Labels: map[string]string{"runova.app": "1"}}})
	if err := e.svc.Clean(context.Background()); err != nil {
		t.Fatal(err)
	}
	if l := e.engine.Containers(); len(l) != 1 || l[0].Name != "runova-app" {
		t.Errorf("left = %v", l)
	}
}
