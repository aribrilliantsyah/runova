package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"runova/internal/auth"
	"runova/internal/store"
)

type pgCopyJob struct {
	State     string `json:"state"`
	Database  string `json:"database,omitempty"`
	Container string `json:"container,omitempty"`
	Error     string `json:"error,omitempty"`
}

type pgCopyState struct {
	mu  sync.Mutex
	job pgCopyJob
}

func (s *server) pgCopyStatus(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.AllDatabases(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.pgCopy.mu.Lock()
	job := s.pgCopy.job
	s.pgCopy.mu.Unlock()
	writeJSON(w, http.StatusOK, struct {
		Databases []store.Database `json:"databases"`
		Job       pgCopyJob        `json:"job"`
	}{list, job})
}

func (s *server) startPGCopy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID int64 `json:"database_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	db, err := s.store.Database(r.Context(), body.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Database tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.pgCopy.mu.Lock()
	if s.pgCopy.job.State == "running" {
		s.pgCopy.mu.Unlock()
		writeError(w, http.StatusConflict, "Salinan PostgreSQL sedang diproses")
		return
	}
	job := pgCopyJob{State: "running", Database: db.Name}
	s.pgCopy.job = job
	s.pgCopy.mu.Unlock()
	s.record(r, auth.FromContext(r.Context()), "db.docker-copy", db.Name, "")
	s.deploys.Add(1)
	go func(job pgCopyJob) {
		defer s.deploys.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 2*time.Hour)
		defer cancel()
		var err error
		job.Container, err = s.copyDBToDocker(ctx, db)
		job.State = "ready"
		if err != nil {
			job.State = "failed"
			job.Error = err.Error()
			slog.Warn("PostgreSQL Docker copy failed", "database", db.Name, "error", err)
		}
		s.pgCopy.mu.Lock()
		s.pgCopy.job = job
		s.pgCopy.mu.Unlock()
	}(job)
	writeJSON(w, http.StatusAccepted, job)
}
