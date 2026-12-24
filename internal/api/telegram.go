package api

import (
	"errors"
	"net/http"

	"runova/internal/auth"
	"runova/internal/store"
	"runova/internal/telegram"
)

func (s *server) telegramRoutes(mux *http.ServeMux, user, admin func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/telegram", user(s.telegramStatus))
	mux.HandleFunc("POST /api/telegram/link", user(s.linkTelegram))
	mux.HandleFunc("DELETE /api/telegram/link", user(s.unlinkTelegram))
	mux.HandleFunc("PUT /api/telegram/bot", admin(s.setTelegramBot))
	mux.HandleFunc("DELETE /api/telegram/bot", admin(s.removeTelegramBot))
}

func telegramError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, telegram.ErrToken):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, telegram.ErrNoBot):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, telegram.ErrUnreachable):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		serverError(w, r, err)
	}
}

// telegramStatus names the server's bot and the caller's linked account. The
// token is never part of an answer.
func (s *server) telegramStatus(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	out := struct {
		Bot   string              `json:"bot"`
		Chat  *store.TelegramChat `json:"chat"`
		Error string              `json:"error"`
		// Linked is how many users connected; admins only.
		Linked int `json:"linked"`
	}{Error: s.telegram.LastError()}
	bot, err := s.store.TelegramBot(r.Context())
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		serverError(w, r, err)
		return
	}
	out.Bot = bot.Username
	chat, err := s.store.TelegramChat(r.Context(), u.ID)
	switch {
	case err == nil:
		out.Chat = &chat
	case !errors.Is(err, store.ErrNotFound):
		serverError(w, r, err)
		return
	}
	if u.IsAdmin() {
		if out.Linked, err = s.store.TelegramChatCount(r.Context()); err != nil {
			serverError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) linkTelegram(w http.ResponseWriter, r *http.Request) {
	address, err := s.telegram.Link(r.Context(), auth.FromContext(r.Context()))
	if err != nil {
		telegramError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{address})
}

func (s *server) unlinkTelegram(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	was, err := s.store.UnlinkTelegram(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if was {
		s.record(r, u, store.ActTelegramUnlink, "", "")
	}
	writeJSON(w, http.StatusOK, okBody)
}

func (s *server) setTelegramBot(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if !decode(w, r, &in) {
		return
	}
	name, err := s.telegram.SetBot(r.Context(), in.Token)
	if err != nil {
		telegramError(w, r, err)
		return
	}
	s.record(r, auth.FromContext(r.Context()), store.ActTelegramBot, "@"+name, "dipasang")
	writeJSON(w, http.StatusOK, struct {
		Bot string `json:"bot"`
	}{name})
}

func (s *server) removeTelegramBot(w http.ResponseWriter, r *http.Request) {
	bot, err := s.store.TelegramBot(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, okBody)
		return
	}
	if err == nil {
		err = s.telegram.RemoveBot(r.Context())
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	s.record(r, auth.FromContext(r.Context()), store.ActTelegramBot, "@"+bot.Username, "dilepas")
	writeJSON(w, http.StatusOK, okBody)
}
