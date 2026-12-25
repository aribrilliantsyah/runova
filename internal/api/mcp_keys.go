package api

import (
	"errors"
	"net/http"
	"strings"

	"runova/internal/auth"
	"runova/internal/store"
)

func (s *server) listMCPKeys(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	keys, err := s.store.MCPKeys(r.Context(), u.ID, s.now())
	if err != nil {
		serverError(w, r, err)
		return
	}
	factor, err := s.store.TOTP(r.Context(), u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys, "totp_enabled": err == nil && factor.Enabled()})
}

func (s *server) createMCPKey(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Password, Code string }
	if !decode(w, r, &in) {
		return
	}
	u := auth.FromContext(r.Context())
	ctx := r.Context()
	scope := "mcp-key:" + u.Username
	if _, locked, err := s.reserveAttempt(ctx, scope, "panel"); err != nil {
		serverError(w, r, err)
		return
	} else if locked {
		writeError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan. Coba lagi dalam 15 menit.")
		return
	}
	_, hash, err := s.store.UserByUsername(ctx, u.Username)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if !auth.CheckPassword(hash, in.Password) {
		writeError(w, http.StatusBadRequest, "Password saat ini salah")
		return
	}
	factor, err := s.store.TOTP(ctx, u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		serverError(w, r, err)
		return
	}
	if err == nil && factor.Enabled() {
		step, err := s.checkTOTP(ctx, factor, strings.TrimSpace(in.Code))
		if err == nil {
			err = s.store.UseTOTP(ctx, u.ID, factor.Secret, step)
		}
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusBadRequest, "Kode Authenticator salah, kedaluwarsa, atau sudah dipakai")
			return
		}
		if err != nil {
			serverError(w, r, err)
			return
		}
	}
	if err := s.throttle.Reset(ctx, scope, "panel"); err != nil {
		serverError(w, r, err)
		return
	}
	name := strings.TrimSpace(in.Name)
	key, err := s.store.CreateMCPKey(ctx, u.ID, name, s.now())
	switch {
	case errors.Is(err, store.ErrMCPKeyName):
		writeError(w, http.StatusBadRequest, "Nama koneksi harus 1–48 huruf, angka, garis bawah, atau tanda hubung")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "Nama koneksi MCP sudah dipakai")
	case err != nil:
		serverError(w, r, err)
	default:
		s.record(r, u, "mcp.key.create", name, "")
		writeJSON(w, http.StatusCreated, map[string]string{"key": key})
	}
}

func (s *server) revokeMCPKey(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	name := r.PathValue("name")
	err := s.store.RevokeMCPKey(r.Context(), u.ID, name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Koneksi MCP tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.record(r, u, "mcp.key.revoke", name, "")
	writeJSON(w, http.StatusOK, okBody)
}
