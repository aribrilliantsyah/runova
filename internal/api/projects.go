package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"runova/internal/auth"
	"runova/internal/store"
)

func (s *server) listProjects(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.Projects(r.Context(), auth.FromContext(r.Context()).ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		writeError(w, http.StatusBadRequest, "Nama proyek harus berisi 1–64 karakter")
		return
	}
	p, err := s.store.CreateProject(r.Context(), auth.FromContext(r.Context()).ID, name)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "Nama proyek sudah dipakai")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *server) project(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "Proyek tidak ditemukan")
		return
	}
	p, err := s.store.Project(r.Context(), auth.FromContext(r.Context()).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Proyek tidak ditemukan")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) canUseProject(w http.ResponseWriter, r *http.Request, user int64, id *int64) bool {
	if id == nil {
		return true
	}
	_, err := s.store.Project(r.Context(), user, *id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "Proyek tidak ditemukan")
		return false
	}
	if err != nil {
		serverError(w, r, err)
		return false
	}
	return true
}
