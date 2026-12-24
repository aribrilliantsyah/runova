package dbs_test

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"runova/internal/pg"
	"runova/internal/pg/pgtest"
	"runova/internal/store"
)

func TestDockerCopyRoundTrip(t *testing.T) {
	dsn := pgtest.StartPG(t)
	ctx := t.Context()
	admin, err := pg.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	env, err := pg.ClientEnv(dsn)
	if err != nil {
		t.Fatal(err)
	}
	users, err := pg.NewUsers(dsn)
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	e.svc.PG, e.svc.PGEnv, e.svc.Users = admin, env, users
	u := e.user(t, "budi", store.RoleUser)
	db, err := e.svc.Create(ctx, u, "staging")
	if err != nil {
		t.Fatal(err)
	}
	conn := connectAsUser(t, ctx, e, dsn, u, db.Name)
	if _, err = conn.Exec(ctx, `CREATE TABLE invoices (id int PRIMARY KEY); INSERT INTO invoices VALUES (1), (2)`); err != nil {
		t.Fatal(err)
	}

	name, err := e.svc.DockerCopy(ctx, "", db)
	if name != "" {
		t.Cleanup(func() {
			if out, err := exec.Command("docker", "rm", "-f", name).CombinedOutput(); err != nil {
				t.Errorf("remove test container: %s %v", out, err)
			}
			if out, err := exec.Command("docker", "volume", "rm", name).CombinedOutput(); err != nil {
				t.Errorf("remove test volume: %s %v", out, err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	check := func(args ...string) string {
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %s %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	if got := check("inspect", "-f", "{{.HostConfig.NetworkMode}}/{{.State.Running}}", name); got != "none/false" {
		t.Fatalf("expected isolated, stopped container: %s", got)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO invoices VALUES (3)`); err != nil {
		t.Fatal(err)
	}
	check("start", name)
	deadline := time.Now().Add(10 * time.Second)
	for exec.CommandContext(ctx, "docker", "exec", name, "pg_isready", "-h", "127.0.0.1").Run() != nil {
		if time.Now().After(deadline) {
			t.Fatal("copied database did not restart")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := check("exec", name, "psql", "-XAtq", "-U", "runova_copy", "-d", db.Name, "-c", "SELECT count(*) FROM invoices"); got != "2" {
		t.Fatalf("staged snapshot count: %s", got)
	}
}
