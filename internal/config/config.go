// Package config reads Runova's environment configuration.
package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Listen        string
	DataDir       string
	SecretKeyPath string
	// DockerHost is the Engine address, "unix:///path"; empty means the default socket.
	DockerHost string
	// CaddyAdmin is the URL of Caddy's admin API.
	CaddyAdmin string
	// PGDSN is the admin connection to PostgreSQL.
	PGDSN string
	// PGHBAPath is the pg_hba.d file Runova writes.
	PGHBAPath          string
	PostgresDockerOnly bool
	// FakeBackends replaces Docker, Caddy and PostgreSQL with in-memory fakes (development and UI tests only).
	FakeBackends bool
	// DevChmod opens app data folders with chmod 0777 instead of chown, for a development process
	// that is not root (local end-to-end tests only; refused for the production data directory).
	DevChmod bool
	// DevSeed fills a fresh development database with sample users, apps and activity
	// (RUNOVA_DEV_SEED=1; only together with FakeBackends, never on production data).
	DevSeed bool
	// GitHub and Repo say where releases are published (RUNOVA_GITHUB, RUNOVA_REPO);
	// tests point GitHub at a local server.
	GitHub string
	Repo   string
	// TelegramAPI is Telegram's bot API (RUNOVA_TELEGRAM_API); tests point it at a local server.
	TelegramAPI string
}

// Load reads configuration through getenv, falling back to the defaults.
func Load(getenv func(string) string) Config {
	get := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	dataDir := get("RUNOVA_DATA", "/var/lib/runova")
	dockerOnly := getenv("RUNOVA_POSTGRES_MODE") == "docker"
	if getenv("RUNOVA_POSTGRES_MODE") == "" {
		_, err := os.Stat(filepath.Join(dataDir, ".postgres-docker-ready"))
		dockerOnly = err == nil
	}
	pgHBA := getenv("RUNOVA_PG_HBA")
	if pgHBA == "" {
		pgHBA = defaultPGHBA("/etc/postgresql")
	}
	return Config{
		Listen:             get("RUNOVA_LISTEN", "127.0.0.1:7070"),
		DataDir:            dataDir,
		PostgresDockerOnly: dockerOnly,
		SecretKeyPath:      get("RUNOVA_SECRET_KEY", "/etc/runova/secret.key"),
		DockerHost:         get("RUNOVA_DOCKER_HOST", ""),
		CaddyAdmin:         get("RUNOVA_CADDY_ADMIN", "http://127.0.0.1:2019"),
		PGDSN:              get("RUNOVA_PG_DSN", "host=/var/run/postgresql user=runova dbname=postgres"),
		PGHBAPath:          pgHBA,
		FakeBackends:       getenv("RUNOVA_FAKE_BACKENDS") == "1",
		DevChmod:           getenv("RUNOVA_DEV_CHMOD") == "1",
		DevSeed:            getenv("RUNOVA_DEV_SEED") == "1",
		GitHub:             get("RUNOVA_GITHUB", "https://github.com"),
		Repo:               get("RUNOVA_REPO", "aribrilliantsyah/runova"),
		TelegramAPI:        get("RUNOVA_TELEGRAM_API", "https://api.telegram.org"),
	}
}

// defaultPGHBA also covers CLI commands invoked without the service environment.
// Prefer the historical 18 path when both clusters are present.
func defaultPGHBA(root string) string {
	current := filepath.Join(root, "18", "main", "pg_hba.d", "runova.conf")
	if _, err := os.Stat(current); err == nil {
		return current
	}
	noble := filepath.Join(root, "16", "main", "pg_hba.d", "runova.conf")
	if _, err := os.Stat(noble); err == nil {
		return noble
	}
	return current
}

func (c Config) DBPath() string { return filepath.Join(c.DataDir, "runova.db") }

// CaddyAdminListen is CaddyAdmin as the host:port Caddy listens on, which
// Runova writes back into the configuration it loads.
func (c Config) CaddyAdminListen() string {
	u, err := url.Parse(c.CaddyAdmin)
	if err != nil || u.Host == "" {
		return strings.TrimPrefix(strings.TrimPrefix(c.CaddyAdmin, "http://"), "https://")
	}
	return u.Host
}

// BackupDir is where PostgreSQL backups are kept.
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backup") }
