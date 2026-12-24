// Package telegram sends users' notifications to their own Telegram chat
// through one bot per server. The queue is the notifications table itself, so
// whatever reaches the panel's bell reaches Telegram.
//
// Runova only ever calls Telegram; there is no webhook, so a server without a
// public address works too. The bot takes no commands.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"runova/internal/auth"
	"runova/internal/secret"
	"runova/internal/store"
)

const (
	// LinkTTL is how long a link to connect a chat works.
	LinkTTL  = 10 * time.Minute
	keepFor  = 24 * time.Hour // undelivered messages older than this are dropped
	every    = 3 * time.Second
	longPoll = 20 // seconds one getUpdates waits
	maxText  = 3500
	batch    = 20
)

var (
	// ErrToken is a token Telegram does not accept.
	ErrToken = errors.New("Token ditolak Telegram. Salin lagi token dari @BotFather")
	// ErrUnreachable means Telegram did not answer.
	ErrUnreachable = errors.New("Server tidak bisa menghubungi Telegram. Coba lagi")
	// ErrNoBot means the admin has not set a bot.
	ErrNoBot = errors.New("Admin belum memasang bot Telegram di server ini")

	tokenRE = regexp.MustCompile(`^([0-9]{1,20}):[A-Za-z0-9_-]{20,100}$`)
)

// Service sends the queue and connects chats. Store and Box are required.
type Service struct {
	Store *store.Store
	Box   *secret.Box
	// API is the address of Telegram's bot API; empty means https://api.telegram.org.
	API string
	Now func() time.Time
	// Every is the pause between looks at the queue; 0 means 3 seconds.
	Every time.Duration

	mu    sync.Mutex
	links map[string]link // by hashed code
	last  string          // why the last call failed, "" when it did not
}

type link struct {
	user    store.User
	expires time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// apiError is a refusal by Telegram.
type apiError struct {
	Code       int
	Text       string
	RetryAfter int
}

func (e *apiError) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Text) }

var client = &http.Client{Timeout: (longPoll + 20) * time.Second}

// call runs one method of the bot API. Errors never contain the token, which
// is part of every address.
func (s *Service) call(ctx context.Context, token, method string, in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	base := s.API
	if base == "" {
		base = "https://api.telegram.org"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New("telegram: bad request address")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err // drops the address
		}
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	defer resp.Body.Close()
	var body struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Code        int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return fmt.Errorf("telegram %s: status %d without a JSON answer", method, resp.StatusCode)
	}
	if !body.OK {
		return &apiError{body.Code, strings.ReplaceAll(body.Description, token, "***"), body.Parameters.RetryAfter}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body.Result, out); err != nil {
		return fmt.Errorf("telegram %s: unexpected answer", method)
	}
	return nil
}

// SetBot checks the token with Telegram and makes it the server's bot.
func (s *Service) SetBot(ctx context.Context, token string) (username string, err error) {
	token = strings.TrimSpace(token)
	m := tokenRE.FindStringSubmatch(token)
	if m == nil {
		return "", ErrToken
	}
	var me struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if err := s.call(ctx, token, "getMe", struct{}{}, &me); err != nil {
		if e, ok := errors.AsType[*apiError](err); ok && (e.Code == 401 || e.Code == 404) {
			return "", ErrToken
		}
		slog.Warn("check telegram bot", "err", err)
		return "", ErrUnreachable
	}
	if strconv.FormatInt(me.ID, 10) != m[1] || me.Username == "" {
		return "", ErrToken
	}
	enc, err := s.Box.Seal([]byte(token))
	if err != nil {
		return "", errors.New("seal telegram token")
	}
	if err := s.Store.SetTelegramBot(ctx, store.TelegramBot{BotID: me.ID, Username: me.Username, TokenEnc: enc}); err != nil {
		return "", err
	}
	s.forget()
	return me.Username, nil
}

// RemoveBot takes the bot and every linked chat off the server.
func (s *Service) RemoveBot(ctx context.Context) error {
	s.forget()
	return s.Store.DeleteTelegramBot(ctx)
}

func (s *Service) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links, s.last = nil, ""
}

// LastError says why Telegram cannot be used right now, "" when it can.
func (s *Service) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *Service) result(err error) {
	msg := ""
	if err != nil {
		msg = "Telegram tidak bisa dihubungi dari server ini"
		if e, ok := errors.AsType[*apiError](err); ok {
			switch e.Code {
			case 401, 404:
				msg = "Token bot tidak berlaku lagi. Pasang token baru"
			case 409:
				msg = "Bot ini juga dipakai program lain. Buat bot khusus untuk Runova"
			default:
				msg = "Telegram menolak permintaan: " + e.Text
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = msg
}

// Link returns an address that connects the user's Telegram account when they
// open it and press Start. A new link replaces the user's earlier one.
func (s *Service) Link(ctx context.Context, u store.User) (string, error) {
	bot, err := s.Store.TelegramBot(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrNoBot
	}
	if err != nil {
		return "", err
	}
	code := auth.NewToken() // 64 characters, the most a start parameter holds
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links == nil {
		s.links = map[string]link{}
	}
	for k, l := range s.links {
		if l.user.ID == u.ID || !s.now().Before(l.expires) {
			delete(s.links, k)
		}
	}
	s.links[auth.HashToken(code)] = link{u, s.now().Add(LinkTTL)}
	return "https://t.me/" + bot.Username + "?start=" + code, nil
}

func (s *Service) linking() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.links {
		if s.now().Before(l.expires) {
			return true
		}
	}
	return false
}

func (s *Service) redeem(code string) (store.User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := auth.HashToken(code)
	l, ok := s.links[key]
	delete(s.links, key)
	return l.user, ok && s.now().Before(l.expires)
}

// token returns the bot's token, "" when no bot is set.
func (s *Service) token(ctx context.Context) (string, error) {
	b, err := s.Store.TelegramBot(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	raw, err := s.Box.Open(b.TokenEnc)
	return string(raw), err
}

// Run sends the queue and answers people who connect until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { s.loop(ctx, s.send) })
	wg.Go(func() { s.loop(ctx, s.listen) })
	wg.Wait()
}

// loop repeats step, waiting longer after a failure.
func (s *Service) loop(ctx context.Context, step func(ctx context.Context, token string) (called bool, err error)) {
	pause := s.Every
	if pause <= 0 {
		pause = every
	}
	for {
		wait := pause
		token, err := s.token(ctx)
		called := false
		if err == nil && token != "" {
			called, err = step(ctx, token)
		}
		if ctx.Err() != nil {
			return
		}
		if called || err != nil {
			s.result(err)
		}
		if err != nil {
			slog.Warn("telegram", "err", err)
			wait = 10 * pause
			if e, ok := errors.AsType[*apiError](err); ok && e.RetryAfter > 0 {
				wait = max(wait, time.Duration(e.RetryAfter)*time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type outgoing struct {
	ChatID  int64  `json:"chat_id"`
	Text    string `json:"text"`
	Preview struct {
		Disabled bool `json:"is_disabled"`
	} `json:"link_preview_options"`
}

// say sends plain text: no parse mode, so app names and errors cannot become markup.
func (s *Service) say(ctx context.Context, token string, chat int64, text string) error {
	out := outgoing{ChatID: chat, Text: text}
	out.Preview.Disabled = true
	return s.call(ctx, token, "sendMessage", out, nil)
}

// send delivers what waits. A message is taken off the queue after Telegram
// accepted it, so a crash in between repeats one rather than losing it.
func (s *Service) send(ctx context.Context, token string) (called bool, err error) {
	list, err := s.Store.PendingTelegram(ctx, s.now().Add(-keepFor).UnixMilli(), batch)
	if err != nil || len(list) == 0 {
		return false, err
	}
	settings, err := s.Store.Settings(ctx)
	if err != nil {
		return false, err
	}
	gone := map[int64]bool{}
	for _, m := range list {
		if gone[m.UserID] {
			continue
		}
		err := s.say(ctx, token, m.ChatID, Text(m.Notification, settings.PanelDomain))
		e, refused := errors.AsType[*apiError](err)
		switch {
		case err == nil:
		case refused && (e.Code == 403 || e.Code == 400 && strings.Contains(e.Text, "chat not found")):
			// The user blocked the bot or deleted the chat.
			gone[m.UserID] = true
			if err := s.disconnected(ctx, m.UserID); err != nil {
				return true, err
			}
			continue
		case refused && e.Code == 400:
			slog.Warn("telegram message refused", "notification", m.ID, "err", err) // it would be refused again
		default:
			return true, err
		}
		if err := s.Store.TelegramSent(ctx, m.ID); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (s *Service) disconnected(ctx context.Context, userID int64) error {
	if _, err := s.Store.UnlinkTelegram(ctx, userID); err != nil {
		return err
	}
	return s.Store.Notify(ctx, store.Notification{
		UserID: userID, At: s.now().UnixMilli(), Level: store.LevelWarning, Title: "Telegram terputus",
		Body: "Bot tidak bisa lagi mengirim ke akun Telegram-mu, mungkin karena diblokir. Hubungkan lagi lewat menu akun.",
	})
}

// Text is the message for a notification.
func Text(n store.Notification, panelDomain string) string {
	mark := map[store.NotificationLevel]string{store.LevelError: "🔴 ", store.LevelWarning: "🟡 "}[n.Level]
	text := mark + n.Title
	if n.Body != "" {
		text += "\n" + n.Body
	}
	if r := []rune(text); len(r) > maxText {
		text = string(r[:maxText]) + "…"
	}
	if panelDomain != "" && n.AppID != nil {
		text += "\n\nhttps://" + panelDomain + "/#/apps/" + strconv.FormatInt(*n.AppID, 10)
	}
	return text
}

// listen waits for people to press Start, only while somebody is connecting.
func (s *Service) listen(ctx context.Context, token string) (called bool, err error) {
	offset := int64(0)
	for s.linking() {
		next, err := s.updates(ctx, token, offset, longPoll)
		if err != nil {
			return true, err
		}
		called, offset = true, next
	}
	if offset > 0 { // tell Telegram the last ones are handled
		_, err = s.updates(ctx, token, offset, 0)
	}
	return called, err
}

func (s *Service) updates(ctx context.Context, token string, offset int64, wait int) (next int64, err error) {
	var list []struct {
		ID      int64 `json:"update_id"`
		Message struct {
			Text string `json:"text"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			From struct {
				Username  string `json:"username"`
				FirstName string `json:"first_name"`
			} `json:"from"`
		} `json:"message"`
	}
	if err := s.call(ctx, token, "getUpdates", map[string]any{"offset": offset, "timeout": wait, "allowed_updates": []string{"message"}}, &list); err != nil {
		return offset, err
	}
	for _, u := range list {
		offset = u.ID + 1
		m := u.Message
		code, ok := strings.CutPrefix(m.Text, "/start ")
		if !ok || m.Chat.Type != "private" { // a group would show one user's apps to others
			continue
		}
		user, ok := s.redeem(strings.TrimSpace(code))
		text := "Link ini sudah tidak berlaku. Buka Runova → menu akun → Notifikasi Telegram, lalu tekan Hubungkan lagi."
		if ok {
			name := m.From.FirstName
			if m.From.Username != "" {
				name = "@" + m.From.Username
			}
			if err := s.Store.LinkTelegram(ctx, user.ID, store.TelegramChat{ChatID: m.Chat.ID, Name: name, LinkedAt: s.now().UnixMilli()}); err != nil {
				return offset, err
			}
			if err := s.Store.Log(ctx, store.Activity{At: s.now().UnixMilli(), ActorID: &user.ID, ActorName: user.Username, Action: store.ActTelegramLink, Target: name}); err != nil {
				slog.Error("record activity", "action", store.ActTelegramLink, "err", err)
			}
			text = "Terhubung ke akun Runova \"" + user.Username + "\". Notifikasi aplikasimu akan dikirim ke sini. Untuk berhenti, putuskan dari Runova atau blokir bot ini."
		}
		if err := s.say(ctx, token, m.Chat.ID, text); err != nil {
			slog.Warn("telegram answer", "err", err)
		}
	}
	return offset, nil
}
