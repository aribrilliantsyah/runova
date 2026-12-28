package dbs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"runova/internal/store"
)

const (
	HostEngine           = "postgres-host"
	PostgresDockerEngine = "postgres-docker"
)

type Engine struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	Ready       bool   `json:"ready"`
	port        int
	volume      string
	passwordVar string
	client      string
	prefix      string
}

var dockerEngines = []Engine{
	{ID: PostgresDockerEngine, Name: "PostgreSQL Docker", Image: "docker.io/library/postgres:18-bookworm", port: 5432, volume: "/var/lib/postgresql", passwordVar: "POSTGRES_PASSWORD", client: "psql"},
	{ID: "mariadb", Name: "MariaDB", Image: "docker.io/library/mariadb:11.4", port: 3306, volume: "/var/lib/mysql", passwordVar: "MARIADB_ROOT_PASSWORD", client: "mariadb"},
	{ID: "mysql", Name: "MySQL", Image: "docker.io/library/mysql:8.4", port: 3306, volume: "/var/lib/mysql", passwordVar: "MYSQL_ROOT_PASSWORD", client: "mysql"},
}

type Engines struct {
	DockerHost string
	prefix     string
}

func (e Engine) container() string {
	if e.prefix != "" {
		return e.prefix + e.ID
	}
	return "runova-db-" + e.ID
}
func (e Engine) postgres() bool { return e.ID == PostgresDockerEngine }

func (m *Engines) docker(ctx context.Context, input io.Reader, env []string, args ...string) ([]byte, error) {
	host := m.DockerHost
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	if !strings.HasPrefix(host, "unix:///") {
		return nil, errors.New("Setup database membutuhkan Docker lokal")
	}
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", host}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = input
	return cmd.Output()
}

type engineState struct {
	ID, Image, ImageRef string
	Mounts              []struct {
		Type, Name, Destination string
	}
	Running bool
	Labels  map[string]string
	Ports   map[string][]struct{ HostIP, HostPort string }
}

func (m *Engines) inspect(ctx context.Context, e Engine) (engineState, error) {
	var st engineState
	out, err := m.docker(ctx, nil, nil, "inspect", "--type", "container", "-f", `{"ID":{{json .Id}},"Image":{{json .Image}},"ImageRef":{{json .Config.Image}},"Mounts":{{json .Mounts}},"Running":{{.State.Running}},"Labels":{{json .Config.Labels}},"Ports":{{json .NetworkSettings.Ports}}}`, e.container())
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(out, &st)
	return st, err
}
func (m *Engines) endpoint(ctx context.Context, e Engine) (host string, port int, err error) {
	st, err := m.inspect(ctx, e)
	if err != nil || !st.Running || st.Labels["id.runova.db-engine"] != e.ID {
		return "", 0, invalid("Engine database belum siap")
	}
	return e.privateBinding(st)
}

func (e Engine) privateBinding(st engineState) (string, int, error) {
	bindings := st.Ports[strconv.Itoa(e.port)+"/tcp"]
	if len(bindings) != 1 {
		return "", 0, invalid("Pemetaan port engine tidak valid")
	}
	ip, err := netip.ParseAddr(bindings[0].HostIP)
	port, portErr := strconv.Atoi(bindings[0].HostPort)
	if err != nil || !ip.Is4() || !ip.IsPrivate() || portErr != nil || port <= 0 {
		return "", 0, invalid("Pemetaan port engine tidak privat")
	}
	return ip.String(), port, nil
}

func (m *Engines) catalog(ctx context.Context) []Engine {
	out := append([]Engine(nil), dockerEngines...)
	for i, e := range out {
		e.prefix = m.prefix
		host, port, err := m.endpoint(ctx, e)
		if err == nil {
			c, err := (&net.Dialer{Timeout: 250 * time.Millisecond}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			out[i].Ready = err == nil
			if err == nil {
				c.Close()
			}
		}
	}
	return out
}

func engineFor(id string) (Engine, error) {
	for _, e := range dockerEngines {
		if e.ID == id {
			return e, nil
		}
	}
	return Engine{}, invalid("Engine database tidak dikenal")
}

// Setup starts one shared engine on the private Docker bridge address.
func (m *Engines) Setup(ctx context.Context, id string) error {
	e, err := engineFor(id)
	if err != nil {
		return err
	}
	e.prefix = m.prefix
	if st, err := m.inspect(ctx, e); err == nil {
		if st.Labels["id.runova.db-engine"] != id {
			return invalid("Nama container sudah dipakai")
		}
		if !st.Running {
			if _, err := m.docker(ctx, nil, nil, "start", e.container()); err != nil {
				return invalid("Container engine gagal dinyalakan")
			}
		}
		return m.waitReady(ctx, e)
	}
	if _, err := m.docker(ctx, nil, nil, "volume", "inspect", e.container()); err == nil {
		return invalid("Volume engine sudah ada. Pulihkan container sebelumnya untuk memakai datanya.")
	}
	raw, err := m.docker(ctx, nil, nil, "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}")
	if err != nil {
		return invalid("Docker bridge tidak tersedia")
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(raw)))
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return invalid("Docker bridge harus memiliki IPv4 privat")
	}
	password, err := randomPassword()
	if err != nil {
		return err
	}
	mapping := net.JoinHostPort(ip.String(), "") + ":" + strconv.Itoa(e.port)
	args := append([]string{"run", "-d"}, e.containerArgs(e.container(), mapping)...)
	if _, err := m.docker(ctx, nil, []string{e.passwordVar + "=" + password}, append(args, "--env", e.passwordVar, e.Image)...); err != nil {
		return invalid("Gagal menyiapkan engine Docker. Periksa image, ruang disk, dan akses Docker.")
	}
	return m.waitReady(ctx, e)
}

func (e Engine) containerArgs(name, mapping string) []string {
	return []string{"--name", name, "--label", "id.runova.db-engine=" + e.ID, "--restart", "unless-stopped",
		"--memory", "768m", "--mount", "type=volume,source=" + e.container() + ",target=" + e.volume, "-p", mapping}
}

func (m *Engines) waitReady(ctx context.Context, e Engine) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		if host, port, err := m.endpoint(ctx, e); err == nil {
			c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			if err == nil {
				c.Close()
				if err := m.sql(ctx, e, "SELECT 1;"); err == nil {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return invalid("Engine belum siap. Periksa log container di server.")
		case <-time.After(time.Second):
		}
	}
}

func (m *Engines) sql(ctx context.Context, e Engine, sql string) error {
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"exec", "-i", e.container()}
	if e.postgres() {
		args = append(args, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", "postgres")
	} else {
		cmd := `MYSQL_PWD="$` + e.passwordVar + `" exec ` + e.client + ` --user=root --batch`
		args = append(args, "sh", "-c", cmd)
	}
	if _, err := m.docker(bounded, strings.NewReader(sql), nil, args...); err != nil {
		return invalid("Engine Docker gagal menjalankan operasi database")
	}
	return nil
}

// changeDatabase receives generated identifiers and passwords restricted to ASCII.
func (m *Engines) changeDatabase(ctx context.Context, d store.Database, password string, create bool) error {
	e, err := engineFor(d.Engine)
	if err != nil {
		return err
	}
	e.prefix = m.prefix
	if _, _, err := m.endpoint(ctx, e); err != nil {
		return err
	}
	var makeUser, makeDB, authorize, dropDB, dropUser string
	if e.postgres() {
		makeUser = fmt.Sprintf(`CREATE ROLE "%s" LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEDB NOCREATEROLE;`, d.EngineUser, password)
		makeDB = fmt.Sprintf(`CREATE DATABASE "%s" OWNER "%s";`, d.Name, d.EngineUser)
		authorize = fmt.Sprintf(`REVOKE ALL PRIVILEGES ON DATABASE "%s" FROM PUBLIC;`, d.Name)
		dropDB = fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE);`, d.Name)
		dropUser = fmt.Sprintf(`DROP ROLE IF EXISTS "%s";`, d.EngineUser)
	} else {
		makeUser = fmt.Sprintf("CREATE USER '%s'@'%%' IDENTIFIED BY '%s';", d.EngineUser, password)
		makeDB = fmt.Sprintf("CREATE DATABASE `%s`;", d.Name)
		grantName := strings.ReplaceAll(d.Name, "_", "\\_")
		authorize = fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%';", grantName, d.EngineUser)
		dropDB = fmt.Sprintf("DROP DATABASE IF EXISTS `%s`;", d.Name)
		dropUser = fmt.Sprintf("DROP USER IF EXISTS '%s'@'%%';", d.EngineUser)
	}
	if !create {
		return m.sql(ctx, e, dropDB+"\n"+dropUser)
	}
	if err := m.sql(ctx, e, makeUser); err != nil {
		return err
	}
	if err := m.sql(ctx, e, makeDB); err != nil {
		return errors.Join(err, m.sql(context.WithoutCancel(ctx), e, dropUser))
	}
	if err := m.sql(ctx, e, authorize); err != nil {
		return errors.Join(err, m.sql(context.WithoutCancel(ctx), e, dropDB+"\n"+dropUser))
	}
	return nil
}

func (s *Service) DockerEngineCatalog(ctx context.Context) []Engine {
	if s.Engines == nil {
		return nil
	}
	return s.Engines.catalog(ctx)
}

func (s *Service) createDockerDatabase(ctx context.Context, d store.Database, enabled bool) (store.Database, error) {
	if !enabled || s.Engines == nil {
		return store.Database{}, invalid("Admin belum mengaktifkan engine database ini")
	}
	if _, err := engineFor(d.Engine); err != nil {
		return store.Database{}, err
	}
	password, err := randomPassword()
	if err != nil {
		return store.Database{}, err
	}
	login, err := randomPassword()
	if err != nil {
		return store.Database{}, err
	}
	d.EngineUser = "rnv_" + strings.ToLower(login[:24])
	d.EnginePassword, err = s.Box.Seal([]byte(password))
	if err != nil {
		return store.Database{}, err
	}
	if err := s.Engines.changeDatabase(ctx, d, password, true); err != nil {
		return store.Database{}, err
	}
	result, err := s.Store.CreateDatabase(ctx, d)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		defer cancel()
		return store.Database{}, errors.Join(err, s.Engines.changeDatabase(cleanup, d, "", false))
	}
	return result, nil
}

func (s *Service) dockerConnection(ctx context.Context, d store.Database, reveal bool) (ConnInfo, error) {
	if s.Engines == nil {
		return ConnInfo{}, invalid("Engine Docker tidak tersedia")
	}
	e, err := engineFor(d.Engine)
	if err != nil {
		return ConnInfo{}, err
	}
	e.prefix = s.Engines.prefix
	host, port, err := s.Engines.endpoint(ctx, e)
	if err != nil {
		return ConnInfo{}, err
	}
	c := ConnInfo{Host: host, Port: port, Database: d.Name, User: d.EngineUser}
	if reveal {
		password, err := s.Box.Open(d.EnginePassword)
		if err != nil {
			return ConnInfo{}, err
		}
		c.Password = string(password)
	}
	return c, nil
}

func (s *Service) AvailableEngines(settings store.Settings, hostDown bool) []Engine {
	out := []Engine{}
	if !settings.PostgreSQLCreateDisabled && !hostDown {
		out = append(out, Engine{ID: HostEngine, Name: "PostgreSQL host", Ready: true})
	}
	if s.Engines != nil {
		for _, e := range dockerEngines {
			if settings.DockerDatabases[e.ID] {
				out = append(out, e)
			}
		}
	}
	return out
}

func (s *Service) DeleteDockerDatabases(ctx context.Context, u store.User) error {
	list, err := s.Store.DatabasesByUser(ctx, u.ID)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Engine == HostEngine {
			continue
		}
		if err := s.Delete(ctx, u, d.ID, d.Name); err != nil {
			return err
		}
	}
	return nil
}
