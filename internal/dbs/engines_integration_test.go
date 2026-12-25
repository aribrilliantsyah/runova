package dbs

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"runova/internal/secret"
	"runova/internal/store"
)

func TestDockerManagedEngines(t *testing.T) {
	if os.Getenv("RUNOVA_ENGINE_TEST") != "1" {
		t.Skip("set RUNOVA_ENGINE_TEST=1 to provision temporary database engines")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	m := &Engines{prefix: "runova-engine-test-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-"}
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "runova.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	key := filepath.Join(dir, "key")
	if err = secret.GenerateKey(key); err != nil {
		t.Fatal(err)
	}
	box, err := secret.LoadKey(key)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Engines: m, Store: st, Box: box}
	owner, err := st.CreateUser(ctx, store.NewUser{Username: "tester", Role: store.RoleUser, Quota: store.Quota{Databases: 3}}, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := st.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.DockerDatabases = map[string]bool{"postgres-docker": true, "mariadb": true, "mysql": true}
	if err = st.SetSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	network := m.prefix + "app"
	if _, err = m.docker(ctx, nil, nil, "network", "create", network); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.docker(context.Background(), nil, nil, "network", "rm", network) })
	for _, engine := range dockerEngines {
		t.Run(engine.ID, func(t *testing.T) {
			engine.prefix = m.prefix
			t.Cleanup(func() {
				m.docker(context.Background(), nil, nil, "rm", "-f", engine.container())
				m.docker(context.Background(), nil, nil, "volume", "rm", engine.container())
			})
			if err := m.Setup(ctx, engine.ID); err != nil {
				t.Fatal(err)
			}
			db, err := s.CreateWithEngine(ctx, owner, "probe", nil, engine.ID)
			if err != nil {
				t.Fatal(err)
			}
			c, err := s.Connection(ctx, owner, db.ID, true)
			if err != nil {
				t.Fatal(err)
			}
			params := []string{"run", "--rm", "--network", network}
			// A second Docker network represents an application container.
			var cmd, pass, query []string
			if engine.postgres() {
				cmd = []string{"psql", "-XAt", "-h", c.Host, "-p", strconv.Itoa(c.Port), "-U", c.User}
				pass = []string{"PGPASSWORD=" + c.Password}
				query = []string{"-d", c.Database, "-c", "SELECT 42"}
			} else {
				cmd = []string{engine.client, "-h", c.Host, "-P", strconv.Itoa(c.Port), "-u", c.User, "-N"}
				pass = []string{"MYSQL_PWD=" + c.Password}
				query = []string{c.Database, "-e", "SELECT 42"}
			}
			envName, _, _ := strings.Cut(pass[0], "=")
			params = append(params, "--env", envName, engine.Image)
			params = append(params, cmd...)
			params = append(params, query...)
			result, err := m.docker(ctx, nil, pass, params...)
			if err != nil {
				if exit, ok := err.(*exec.ExitError); ok {
					t.Log(string(exit.Stderr))
				}
				t.Fatal(err)
			}
			if strings.TrimSpace(string(result)) != "42" {
				t.Fatalf("unexpected response %q", result)
			}
			// An underscore in a MySQL GRANT must not match another database name.
			if !engine.postgres() {
				if err := m.sql(ctx, engine, "CREATE DATABASE testerXprobe;"); err != nil {
					t.Fatal(err)
				}
				neighbor := append([]string(nil), params...)
				neighbor[len(neighbor)-3] = "testerXprobe"
				if _, err := m.docker(ctx, nil, pass, neighbor...); err == nil {
					t.Fatal("database login could access a different database")
				}
			}
			vars, err := s.AppEnv(ctx, store.App{DatabaseID: &db.ID}, nil)
			if err != nil || !strings.Contains(vars[0], net.JoinHostPort(c.Host, strconv.Itoa(c.Port))) {
				t.Fatal("wrong app endpoint")
			}
			if err := s.Delete(ctx, owner, db.ID, db.Name); err != nil {
				t.Fatal(err)
			}
		})
	}
}
