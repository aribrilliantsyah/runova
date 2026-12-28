package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"runova/internal/config"
	"runova/internal/dbs"
	"runova/internal/store"
)

// dbCmd handles schema inspection and maintenance of the managed Docker PostgreSQL.
func dbCmd(cfg config.Config, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		switch args[0] {
		case "setup-postgres", "update-postgres":
			if err := maintainPostgres(cfg, args[0], stdout); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			return 0
		}
	}
	if len(args) != 1 || args[0] != "version" {
		fmt.Fprint(stderr, usage)
		return 2
	}
	current, latest, err := store.SchemaVersion(cfg.DBPath())
	if err != nil {
		fmt.Fprintf(stderr, "Could not read the schema version: %v\n", err)
		return 1
	}
	switch _, statErr := os.Stat(cfg.DBPath()); {
	case current > 0:
		fmt.Fprintf(stdout, "Database schema: %d\n", current)
	case statErr == nil:
		fmt.Fprintln(stdout, "Database schema: 0 (not migrated yet; migrated when Runova opens it)")
	default:
		fmt.Fprintln(stdout, "Database schema: 0 (not created yet)")
	}
	fmt.Fprintf(stdout, "Highest schema of this binary: %d\n", latest)
	return 0
}

func maintainPostgres(cfg config.Config, action string, stdout io.Writer) error {
	if cfg.FakeBackends {
		return fmt.Errorf("PostgreSQL Docker maintenance requires the real Docker backend")
	}
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signalCtx, 15*time.Minute)
	defer cancel()
	engines := &dbs.Engines{DockerHost: cfg.DockerHost}
	if action == "update-postgres" {
		if os.Geteuid() != 0 {
			return fmt.Errorf("run this command with sudo")
		}
		lock, err := os.OpenFile("/run/lock/runova-postgres-docker.lock", os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer lock.Close()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return fmt.Errorf("could not lock the PostgreSQL Docker update: %w", err)
		}
		fmt.Fprintln(stdout, "Checking for a PostgreSQL Docker patch; replacing the container briefly interrupts connections.")
		version, err := engines.UpdatePostgres(ctx)
		if version != "" {
			fmt.Fprintln(stdout, version)
		}
		return err
	}
	if !cfg.PostgresDockerOnly {
		return fmt.Errorf("setup-postgres requires a Docker-only Runova installation")
	}
	if err := engines.Setup(ctx, dbs.PostgresDockerEngine); err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	settings, err := st.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.DockerDatabases == nil {
		settings.DockerDatabases = make(map[string]bool)
	}
	settings.DockerDatabases[dbs.PostgresDockerEngine] = true
	settings.PostgreSQLCreateDisabled = true
	return st.SetSettings(ctx, settings)
}
