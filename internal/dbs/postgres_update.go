package dbs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

func (m *Engines) PostgresVersion(ctx context.Context) (string, error) {
	e, err := engineFor(PostgresDockerEngine)
	if err != nil {
		return "", err
	}
	e.prefix = m.prefix
	if _, _, err := m.endpoint(ctx, e); err != nil {
		return "", err
	}
	out, err := m.docker(ctx, nil, nil, "exec", e.container(), "psql", "-XAt", "-U", "postgres", "-d", "postgres", "-c", "SHOW server_version")
	if err != nil {
		return "", errors.New("could not read the PostgreSQL Docker server version")
	}
	return "PostgreSQL Docker " + strings.TrimSpace(string(out)), nil
}

// UpdatePostgres applies the latest image in the existing PostgreSQL major
// release. The caller serializes updates. Both containers use the same volume
// and port, and the old container is stopped before the replacement starts.
func (m *Engines) UpdatePostgres(ctx context.Context) (string, error) {
	e, err := engineFor(PostgresDockerEngine)
	if err != nil {
		return "", err
	}
	e.prefix = m.prefix
	old, err := m.inspect(ctx, e)
	if err != nil || !old.Running || old.Labels["id.runova.db-engine"] != e.ID {
		return "", errors.New("the managed PostgreSQL Docker container must be running")
	}
	if old.ImageRef != e.Image || len(old.Mounts) != 1 || old.Mounts[0].Type != "volume" ||
		old.Mounts[0].Name != e.container() || old.Mounts[0].Destination != e.volume {
		return "", errors.New("the current image or data mount differs from the Runova PostgreSQL configuration")
	}
	host, port, err := e.privateBinding(old)
	if err != nil {
		return "", err
	}
	if _, err := m.PostgresVersion(ctx); err != nil {
		return "", err
	}
	if _, err := m.docker(ctx, nil, nil, "pull", e.Image); err != nil {
		return "", fmt.Errorf("could not pull %s: %w", e.Image, err)
	}
	image, err := m.docker(ctx, nil, nil, "image", "inspect", "--format", "{{.Id}}", e.Image)
	if err != nil {
		return "", fmt.Errorf("could not inspect the pulled image: %w", err)
	}
	if old.Image == strings.TrimSpace(string(image)) {
		return m.PostgresVersion(ctx)
	}
	return m.replacePostgres(ctx, e, old.ID, old.Image, net.JoinHostPort(host, strconv.Itoa(port))+":"+strconv.Itoa(e.port))
}

func (m *Engines) replacePostgres(ctx context.Context, e Engine, oldID, oldImage, mapping string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Give Docker time to finish each state change even if the caller cancels.
	switchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	name := e.container()
	staged, previous := name+"-update", name+"-previous"
	// Record the tag so future updates can verify the existing image family.
	args := append([]string{"create", "--pull=never"}, e.containerArgs(staged, mapping)...)
	out, err := m.docker(switchCtx, nil, nil, append(args, e.Image)...)
	if err != nil {
		return "", fmt.Errorf("could not stage the replacement container: %w", err)
	}
	newID := strings.TrimSpace(string(out))
	renamed := false
	rollback := func(cause error) (string, error) {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
		defer cancel()
		if _, err := m.docker(recovery, nil, nil, "rm", "-f", newID); err != nil {
			return "", errors.Join(cause, fmt.Errorf("could not remove %s; recover %s manually: %w", newID, previous, err))
		}
		if !renamed {
			return "", cause
		}
		for _, args := range [][]string{{"rename", oldID, name}, {"start", oldID}} {
			if _, err := m.docker(recovery, nil, nil, args...); err != nil {
				return "", errors.Join(cause, fmt.Errorf("could not recover container %s: %w", oldID, err))
			}
		}
		if err := m.waitReady(recovery, e); err != nil {
			return "", errors.Join(cause, err)
		}
		return "", fmt.Errorf("update failed; the previous container is running again: %w", cause)
	}

	if _, err := m.docker(switchCtx, nil, nil, "rename", oldID, previous); err != nil {
		return rollback(fmt.Errorf("could not reserve the previous container name: %w", err))
	}
	renamed = true
	for _, args := range [][]string{{"stop", "--timeout", "60", oldID}, {"rename", newID, name}, {"start", newID}} {
		if _, err := m.docker(switchCtx, nil, nil, args...); err != nil {
			return rollback(fmt.Errorf("docker %s failed: %w", args[0], err))
		}
	}
	if err := m.waitReady(ctx, e); err != nil {
		return rollback(err)
	}
	version, err := m.PostgresVersion(ctx)
	if err != nil {
		return rollback(err)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if _, err := m.docker(cleanup, nil, nil, "rm", oldID); err != nil {
		return version, fmt.Errorf("update applied; remove the stopped container %s (image %s) before the next update: %w", previous, oldImage, err)
	}
	return version, nil
}
