package api

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"

	"runova/internal/auth"
	"runova/internal/store"
)

// inspectState is one user's image check in flight; the panel polls its progress.
type inspectState struct{ done, total atomic.Int64 }

func (s *server) imageRoutes(mux *http.ServeMux, user func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/images/inspect", user(s.inspectImage))
	mux.HandleFunc("GET /api/images/inspect/progress", user(s.inspectProgress))
}

// inspectImage pulls and reviews an image into a waiting upload (spec §2). A
// user checks one image at a time: a second request meanwhile is a 409.
func (s *server) inspectImage(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	var in struct {
		Ref          string `json:"ref"`
		CredentialID *int64 `json:"credential_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	// Another user's credential is not found, the same as for deleting it.
	if in.CredentialID != nil {
		if _, err := s.store.RegistryCredential(r.Context(), *in.CredentialID, u.ID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, credNotFound)
			return
		} else if err != nil {
			serverError(w, r, err)
			return
		}
	}
	st := &inspectState{}
	if _, busy := s.inspects.LoadOrStore(u.ID, st); busy {
		writeError(w, http.StatusConflict, "Masih ada pemeriksaan image yang berjalan")
		return
	}
	defer s.inspects.Delete(u.ID)

	up, err := s.apps.InspectImage(r.Context(), u, in.Ref, in.CredentialID, func(done, total int64) {
		st.done.Store(done)
		st.total.Store(total)
	})
	if err != nil {
		if r.Context().Err() != nil && errors.Is(err, context.Canceled) {
			return // the client hung up; nobody reads an answer
		}
		appError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, uploadResponse{
		ID: up.ID, Report: up.Report, AllowedJava: []int{}, DBEnv: uploadDBEnv(up.Report),
	})
}

func (s *server) inspectProgress(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	out := struct {
		Active bool  `json:"active"`
		Done   int64 `json:"done"`
		Total  int64 `json:"total"`
	}{}
	if v, ok := s.inspects.Load(u.ID); ok {
		st := v.(*inspectState)
		out.Active, out.Done, out.Total = true, st.done.Load(), st.total.Load()
	}
	writeJSON(w, http.StatusOK, out)
}

// imagesBytes is the size of the images the apps run, each digest counted once
// (apps share layers and often a whole image).
func (s *server) imagesBytes(ctx context.Context, list []store.App) (int64, error) {
	var total int64
	seen := map[string]bool{}
	for _, a := range list {
		if a.Kind != "image" || a.CurrentDeploymentID == nil {
			continue
		}
		d, err := s.store.Deployment(ctx, *a.CurrentDeploymentID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if seen[d.ImageDigest] {
			continue
		}
		seen[d.ImageDigest] = true
		total += d.Report.Size
	}
	return total, nil
}
