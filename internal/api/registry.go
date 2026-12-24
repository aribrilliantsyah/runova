package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"runova/internal/auth"
	"runova/internal/store"
)

const credNotFound = "Kredensial registry tidak ditemukan"

func (s *server) registryRoutes(mux *http.ServeMux, user func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/registry-credentials", user(s.listCredentials))
	mux.HandleFunc("POST /api/registry-credentials", user(s.addCredential))
	mux.HandleFunc("PUT /api/registry-credentials/{id}", user(s.updateCredential))
	mux.HandleFunc("DELETE /api/registry-credentials/{id}", user(s.deleteCredential))
}

// credentialView is all the API ever says about a credential: the token is not part of it.
type credentialView struct {
	ID        int64  `json:"id"`
	Host      string `json:"host"`
	Username  string `json:"username"`
	CreatedAt int64  `json:"created_at"`
}

func viewOf(c store.RegistryCredential) credentialView {
	return credentialView{c.ID, c.Host, c.Username, c.CreatedAt}
}

func (s *server) listCredentials(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	list, err := s.store.RegistryCredentials(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	out := make([]credentialView, len(list))
	for i, c := range list {
		out[i] = viewOf(c)
	}
	writeJSON(w, http.StatusOK, out)
}

// registryHost normalizes the host the way image references name it, so a
// credential matches the registry of the image it is for.
func registryHost(raw string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(raw))
	switch h {
	case "index.docker.io", "registry-1.docker.io":
		h = "docker.io"
	}
	ok := h != "" && !strings.ContainsAny(h, "/@ \t") &&
		(h == "docker.io" || h == "localhost" || strings.ContainsAny(h, ".:"))
	return h, ok
}

func (s *server) addCredential(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	var in struct{ Host, Username, Token string }
	if !decode(w, r, &in) {
		return
	}
	host, ok := registryHost(in.Host)
	if !ok {
		writeError(w, http.StatusBadRequest, "Host registry tidak valid, tulis seperti ghcr.io (tanpa https:// dan path)")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || in.Token == "" || len(in.Username) > 255 || len(in.Token) > 4096 {
		writeError(w, http.StatusBadRequest, "Username dan token wajib diisi")
		return
	}
	enc, err := s.apps.Box.Seal([]byte(in.Token))
	if err != nil {
		serverError(w, r, errors.New("seal registry token"))
		return
	}
	c, err := s.store.CreateRegistryCredential(r.Context(), store.RegistryCredential{
		UserID: u.ID, Host: host, Username: in.Username, TokenEnc: enc, CreatedAt: s.now().UnixMilli(),
	})
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "Kamu sudah punya kredensial untuk "+host+". Hapus yang lama dulu")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.record(r, u, store.ActRegistryAdd, host, c.Username)
	writeJSON(w, http.StatusCreated, viewOf(c))
}

// updateCredential replaces the username and token of the user's own credential,
// so an expired token can be renewed while apps still use the login.
func (s *server) updateCredential(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, credNotFound)
		return
	}
	var in struct{ Username, Token string }
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || in.Token == "" || len(in.Username) > 255 || len(in.Token) > 4096 {
		writeError(w, http.StatusBadRequest, "Username dan token wajib diisi")
		return
	}
	enc, err := s.apps.Box.Seal([]byte(in.Token))
	if err != nil {
		serverError(w, r, errors.New("seal registry token"))
		return
	}
	c, err := s.store.UpdateRegistryCredential(r.Context(), id, u.ID, in.Username, enc)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, credNotFound)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.record(r, u, store.ActRegistryUpdate, c.Host, c.Username)
	writeJSON(w, http.StatusOK, viewOf(c))
}

func (s *server) deleteCredential(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, credNotFound)
		return
	}
	c, err := s.store.RegistryCredential(r.Context(), id, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, credNotFound)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	names, err := s.store.AppsUsingCredential(r.Context(), id)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if len(names) > 0 {
		writeError(w, http.StatusConflict, "Kredensial masih dipakai app: "+strings.Join(names, ", "))
		return
	}
	if err := s.store.DeleteRegistryCredential(r.Context(), id, u.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, credNotFound)
			return
		}
		// An app took the credential between the check and the delete.
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.record(r, u, store.ActRegistryDelete, c.Host, c.Username)
	w.WriteHeader(http.StatusNoContent)
}
