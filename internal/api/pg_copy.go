package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"runova/internal/auth"
	"runova/internal/dbs"
	"runova/internal/store"
)

const maxPGCopyBatch = 25

type pgCopyJob struct {
	ID        int64  `json:"database_id"`
	State     string `json:"state"`
	Database  string `json:"database,omitempty"`
	Container string `json:"container,omitempty"`
	Error     string `json:"error,omitempty"`
}

type pgCopyState struct {
	mu      sync.Mutex
	running bool
	jobs    []pgCopyJob
}

func (s *server) pgCopyStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit != 25 && limit != 50 && limit != 100 {
		limit = 25
	}
	offset = max(0, offset)
	list, total, err := s.store.DatabasePage(r.Context(), clip(strings.TrimSpace(q.Get("q")), 100), offset, limit)
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.pgCopy.mu.Lock()
	running, jobs := s.pgCopy.running, slices.Clone(s.pgCopy.jobs)
	s.pgCopy.mu.Unlock()
	writeJSON(w, http.StatusOK, struct {
		Databases []store.DatabaseRow `json:"databases"`
		Total     int                 `json:"total"`
		Running   bool                `json:"running"`
		Jobs      []pgCopyJob         `json:"jobs"`
	}{list, total, running, jobs})
}

func (s *server) startPGCopy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID  int64   `json:"database_id"`
		IDs []int64 `json:"database_ids"`
	}
	if !decode(w, r, &body) {
		return
	}
	ids := body.IDs
	if body.ID != 0 && len(ids) == 0 {
		ids = []int64{body.ID}
	}
	if len(ids) == 0 || len(ids) > maxPGCopyBatch || body.ID != 0 && len(body.IDs) > 0 {
		writeError(w, http.StatusBadRequest, "Pilih 1 sampai 25 database")
		return
	}
	sources := make([]store.Database, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			writeError(w, http.StatusBadRequest, "Database dipilih lebih dari sekali")
			return
		}
		seen[id] = true
		db, err := s.store.Database(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Database tidak ditemukan")
			return
		}
		if err != nil {
			serverError(w, r, err)
			return
		}
		if db.Engine != dbs.HostEngine {
			writeError(w, http.StatusBadRequest, "Pilih database PostgreSQL host untuk migrasi")
			return
		}
		sources = append(sources, db)
	}
	s.pgCopy.mu.Lock()
	if s.pgCopy.running {
		s.pgCopy.mu.Unlock()
		writeError(w, http.StatusConflict, "Migrasi PostgreSQL sedang berjalan")
		return
	}
	jobs := make([]pgCopyJob, len(sources))
	for i, db := range sources {
		jobs[i] = pgCopyJob{ID: db.ID, State: "queued", Database: db.Name}
	}
	s.pgCopy.running, s.pgCopy.jobs = true, slices.Clone(jobs)
	s.pgCopy.mu.Unlock()
	for _, db := range sources {
		s.record(r, auth.FromContext(r.Context()), "db.docker-copy", db.Name, "")
	}
	s.deploys.Add(1)
	go s.runPGCopies(sources, jobs)
	writeJSON(w, http.StatusAccepted, map[string]int{"queued": len(sources)})
}

func (s *server) runPGCopies(sources []store.Database, jobs []pgCopyJob) {
	defer s.deploys.Done()
	for i, db := range sources {
		job := jobs[i]
		job.State = "running"
		s.pgCopy.mu.Lock()
		s.pgCopy.jobs[i] = job
		s.pgCopy.mu.Unlock()

		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Hour)
		var err error
		if ctx.Err() == nil {
			job.Container, err = s.copyDBToDocker(ctx, db)
		} else {
			err = ctx.Err()
		}
		cancel()
		job.State = "ready"
		if err != nil {
			job.State = "failed"
			job.Error = err.Error()
			slog.Warn("PostgreSQL Docker copy failed", "database", db.Name, "error", err)
		}
		s.pgCopy.mu.Lock()
		s.pgCopy.jobs[i] = job
		s.pgCopy.mu.Unlock()
	}
	s.pgCopy.mu.Lock()
	s.pgCopy.running = false
	s.pgCopy.mu.Unlock()
}
