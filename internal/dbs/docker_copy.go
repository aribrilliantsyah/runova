package dbs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"runova/internal/store"
)

const copyImage = "docker.io/library/postgres:18-bookworm"

// DockerCopy streams a managed database into an isolated PostgreSQL instance.
// Source connections and the panel's PostgreSQL configuration are unchanged.
func (s *Service) DockerCopy(ctx context.Context, host string, db store.Database) (string, error) {
	owner, err := s.Store.User(ctx, db.UserID)
	if err != nil {
		return "", err
	}
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	if !strings.HasPrefix(host, "unix:///") {
		return "", errors.New("Salinan Docker membutuhkan socket Docker lokal")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return "", errors.New("Docker CLI belum tersedia di server")
	}
	run := func(ctx context.Context, input io.Reader, env []string, args ...string) error {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", host}, args...)...)
		cmd.Stdin = input
		cmd.Env = append(os.Environ(), env...)
		return cmd.Run()
	}

	var entropy [32]byte
	rand.Read(entropy[:])
	name := "runova-pg-copy-" + hex.EncodeToString(entropy[:8])
	password := hex.EncodeToString(entropy[8:])
	if err := run(ctx, nil, nil, "pull", "--quiet", copyImage); err != nil {
		return "", errors.New("Gagal mengunduh image PostgreSQL 18")
	}

	keep := false
	defer func() {
		if keep {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = run(cleanup, nil, nil, "rm", "-f", name)
		_ = run(cleanup, nil, nil, "volume", "rm", name)
	}()
	if err := run(ctx, nil, nil, "volume", "create", "--label", "id.runova.pg-copy=1", name); err != nil {
		return name, errors.New("Gagal menyiapkan volume PostgreSQL")
	}
	if err := run(ctx, nil, []string{"POSTGRES_PASSWORD=" + password}, "run", "-d", "--name", name,
		"--network", "none", "--memory", "512m", "--cpus", "1", "--label", "id.runova.pg-copy=1",
		"--volume", name+":/var/lib/postgresql", "--env", "POSTGRES_PASSWORD", copyImage); err != nil {
		return name, errors.New("Gagal menyalakan PostgreSQL Docker")
	}
	ready, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		if err := run(ready, nil, nil, "exec", name, "pg_isready", "-h", "127.0.0.1"); err == nil {
			break
		}
		select {
		case <-ready.Done():
			return name, errors.New("PostgreSQL Docker belum siap")
		case <-time.After(time.Second):
		}
	}

	// Restore under an unprivileged database owner. Grants and roles from
	// the original cluster are not imported into this isolated instance.
	if err := run(ctx, nil, nil, "exec", name, "createuser", "-U", "postgres", "runova_copy"); err != nil {
		return name, errors.New("Gagal membuat akun database tujuan")
	}
	if err := run(ctx, nil, nil, "exec", name, "createdb", "-U", "postgres", "-O", "runova_copy", "--", db.Name); err != nil {
		return name, errors.New("Gagal membuat database tujuan")
	}
	copyCtx, stop := context.WithCancel(ctx)
	defer stop()
	input, output := io.Pipe()
	dump := make(chan error, 1)
	go func() {
		_, err := s.Export(copyCtx, owner, db.ID, func(string) io.Writer { return output })
		_ = output.CloseWithError(err)
		dump <- err
	}()
	restoreErr := run(copyCtx, input, nil, "exec", "-i", name, "pg_restore", "-U", "runova_copy", "--no-owner", "--no-acl", "--exit-on-error", "--single-transaction", "-d", db.Name)
	_ = input.Close()
	stop()
	dumpErr := <-dump
	if dumpErr != nil || restoreErr != nil {
		return name, errors.New("Salinan gagal saat membaca sumber atau memulihkan tujuan. Periksa akses database dan ekstensi PostgreSQL.")
	}
	if err := run(ctx, nil, nil, "exec", name, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "runova_copy", "-d", db.Name, "-c", "SELECT 1"); err != nil {
		return name, errors.New("Tidak bisa memverifikasi salinan PostgreSQL")
	}
	// Leave the staged instance stopped, with its volume available for inspection.
	if err := run(ctx, nil, nil, "stop", name); err != nil {
		return name, errors.New("Gagal menghentikan PostgreSQL Docker")
	}
	keep = true
	return name, nil
}
