package api

import (
	"context"
	"net/http"
	"time"

	"runova/internal/auth"
)

type engineSetup struct {
	Engine string `json:"engine"`
	State  string `json:"state"`
	Error  string `json:"error,omitempty"`
}

func (s *server) databaseEngineStatus(w http.ResponseWriter, r *http.Request) {
	engines := s.dbs.DockerEngineCatalog(r.Context())
	s.engineMu.Lock()
	setup := s.engineSetup
	s.engineMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"engines": engines, "setup": setup, "pg_host_disabled": s.dbs.PG == nil})
}

func (s *server) setupDatabaseEngine(w http.ResponseWriter, r *http.Request) {
	if s.dbs.Engines == nil {
		writeError(w, http.StatusServiceUnavailable, "Setup membutuhkan Docker lokal")
		return
	}
	var in struct{ Engine string }
	if !decode(w, r, &in) {
		return
	}
	switch in.Engine {
	case "postgres-docker", "mariadb", "mysql":
	default:
		writeError(w, http.StatusBadRequest, "Engine database tidak dikenal")
		return
	}
	s.engineMu.Lock()
	if s.engineSetup.State == "running" {
		s.engineMu.Unlock()
		writeError(w, http.StatusConflict, "Setup engine sedang berjalan")
		return
	}
	job := engineSetup{Engine: in.Engine, State: "running"}
	s.engineSetup = job
	s.engineMu.Unlock()
	s.record(r, auth.FromContext(r.Context()), "db.engine.setup", in.Engine, "")
	s.deploys.Add(1)
	go func(job engineSetup) {
		defer s.deploys.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Minute)
		defer cancel()
		err := s.dbs.Engines.Setup(ctx, job.Engine)
		job.State = "ready"
		if err != nil {
			job.State = "failed"
			job.Error = err.Error()
		}
		s.engineMu.Lock()
		s.engineSetup = job
		s.engineMu.Unlock()
	}(job)
	writeJSON(w, http.StatusAccepted, job)
}
