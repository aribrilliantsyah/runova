package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"runova/internal/secret"
	"runova/internal/store"
)

const token = "4242:abcdefghijklmnopqrstuvwxyz012345"

// bot is a fake Telegram.
type bot struct {
	mu      sync.Mutex
	token   string
	id      int64
	updates []map[string]any
	sent    []string // "chat: text"
	refuse  *apiError
	polls   int
}

func (b *bot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	answer := func(code int, desc string, retry int, result any) {
		json.NewEncoder(w).Encode(map[string]any{"ok": code == 0, "error_code": code, "description": desc, "result": result, "parameters": map[string]int{"retry_after": retry}})
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/bot"+b.token+"/")
	if !ok {
		answer(401, "Unauthorized", 0, nil)
		return
	}
	var in struct {
		ChatID int64 `json:"chat_id"`
		Text   string
		Offset int64
	}
	json.NewDecoder(r.Body).Decode(&in)
	switch rest {
	case "getMe":
		answer(0, "", 0, map[string]any{"id": b.id, "username": "runova_test_bot"})
	case "sendMessage":
		if b.refuse != nil {
			answer(b.refuse.Code, b.refuse.Text, b.refuse.RetryAfter, nil)
			return
		}
		b.sent = append(b.sent, in.Text)
		answer(0, "", 0, map[string]any{})
	case "getUpdates":
		b.polls++
		out := []map[string]any{}
		for _, u := range b.updates {
			if int64(u["update_id"].(int)) >= in.Offset {
				out = append(out, u)
			}
		}
		b.updates = out
		answer(0, "", 0, out)
	}
}

func (b *bot) write(id int, chatType, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.updates = append(b.updates, map[string]any{"update_id": id, "message": map[string]any{
		"text": text, "chat": map[string]any{"id": 77, "type": chatType}, "from": map[string]any{"username": "budi_tele", "first_name": "Budi"}}})
}

func (b *bot) set(f func()) { b.mu.Lock(); defer b.mu.Unlock(); f() }

func (b *bot) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.sent
	b.sent = nil
	return out
}

type env struct {
	*Service
	bot  *bot
	user store.User
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "runova.db"))
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "key")
	if err := secret.GenerateKey(key); err != nil {
		t.Fatal(err)
	}
	box, err := secret.LoadKey(key)
	if err != nil {
		t.Fatal(err)
	}
	b := &bot{token: token, id: 4242}
	srv := httptest.NewServer(b)
	t.Cleanup(func() { srv.Close(); st.Close() })
	e := &env{bot: b, now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	e.Service = &Service{Store: st, Box: box, API: srv.URL, Now: func() time.Time { return e.now }}
	e.user, err = st.CreateUser(context.Background(), store.NewUser{Username: "budi", PasswordHash: "x", Role: store.RoleUser,
		Quota: store.Quota{Apps: 3, MemoryMB: 1024, Databases: 3, PGConnections: 20, DiskMB: 1024}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// connect sets the bot and links budi's chat.
func (e *env) connect(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.SetBot(ctx, token); err != nil {
		t.Fatal(err)
	}
	address, err := e.Link(ctx, e.user)
	if err != nil {
		t.Fatal(err)
	}
	_, code, _ := strings.Cut(address, "?start=")
	e.bot.write(1, "private", "/start "+code)
	if _, err := e.listen(ctx, token); err != nil {
		t.Fatal(err)
	}
	if got := e.bot.take(); len(got) != 1 || !strings.Contains(got[0], `Terhubung ke akun Runova "budi"`) {
		t.Fatalf("answer = %q", got)
	}
}

func (e *env) notify(t *testing.T, title string) {
	t.Helper()
	app := int64(7)
	if err := e.Store.Notify(context.Background(), store.Notification{UserID: e.user.ID, At: e.now.UnixMilli(), Level: store.LevelError, Title: title, Body: "sebab", AppID: &app}); err != nil {
		t.Fatal(err)
	}
}

func TestSetBot(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	for _, bad := range []string{"", "abc", "4242:pendek", "4242:abcdefghijklmnopqrstuvwxyz01/../x", "4242:tokenyangtidakdikenaltelegram"} {
		if _, err := e.SetBot(ctx, bad); !errors.Is(err, ErrToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := e.Link(ctx, e.user); !errors.Is(err, ErrNoBot) {
		t.Errorf("link without a bot: %v", err)
	}
	if name, err := e.SetBot(ctx, " "+token+"\n"); err != nil || name != "runova_test_bot" {
		t.Fatalf("SetBot = %q, %v", name, err)
	}
	b, _ := e.Store.TelegramBot(ctx)
	if strings.Contains(b.TokenEnc, "abcdefgh") {
		t.Error("the token is stored in the clear")
	}
}

func TestNotificationsReachTheLinkedChat(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.notify(t, "sebelum terhubung")
	e.connect(t)
	e.notify(t, "Deploy toko #3 gagal")
	settings, _ := e.Store.Settings(ctx)
	settings.PanelDomain = "panel.ex.id"
	if err := e.Store.SetSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second look must not send it again
		if _, err := e.send(ctx, token); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.bot.take(); len(got) != 1 || got[0] != "🔴 Deploy toko #3 gagal\nsebab\n\nhttps://panel.ex.id/#/apps/7" {
		t.Errorf("sent %q", got)
	}
	if was, err := e.Store.UnlinkTelegram(ctx, e.user.ID); !was || err != nil {
		t.Fatal(was, err)
	}
	e.notify(t, "sesudah putus")
	e.send(ctx, token)
	if got := e.bot.take(); len(got) != 0 {
		t.Errorf("sent after unlinking: %q", got)
	}
}

func TestLinkIsForOnePersonOnce(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	if _, err := e.SetBot(ctx, token); err != nil {
		t.Fatal(err)
	}
	code := func() string {
		a, err := e.Link(ctx, e.user)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(a, "https://t.me/runova_test_bot?start=")
	}
	linked := func() bool { _, err := e.Store.TelegramChat(ctx, e.user.ID); return err == nil }
	poll := func() {
		if _, err := e.updates(ctx, token, 0, 0); err != nil {
			t.Fatal(err)
		}
		e.bot.set(func() { e.bot.updates = nil })
	}
	old := code()
	fresh := code()
	e.bot.write(1, "private", "/start "+old)
	e.bot.write(2, "group", "/start "+fresh)
	e.bot.write(3, "private", "halo")
	poll()
	if linked() {
		t.Fatal("a replaced code or a group connected")
	}
	e.now = e.now.Add(LinkTTL)
	e.bot.write(4, "private", "/start "+fresh)
	poll()
	if linked() {
		t.Fatal("an expired code connected")
	}
	c := code()
	e.bot.write(5, "private", "/start "+c)
	poll()
	if !linked() {
		t.Fatal("not connected")
	}
	if _, ok := e.redeem(c); ok {
		t.Error("the code works twice")
	}
	e.bot.set(func() { e.bot.polls = 0 })
	if _, err := e.listen(ctx, token); err != nil || e.bot.polls != 0 {
		t.Errorf("polls = %d (%v), want none while nobody connects", e.bot.polls, err)
	}
}

func TestRefusals(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.connect(t)
	pending := func() int {
		l, err := e.Store.PendingTelegram(ctx, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	e.notify(t, "satu")
	e.bot.set(func() { e.bot.refuse = &apiError{429, "Too Many Requests", 9} })
	_, err := e.send(ctx, token)
	if ae, ok := errors.AsType[*apiError](err); !ok || ae.RetryAfter != 9 || pending() != 1 {
		t.Errorf("rate limit: %v, %d waiting", err, pending())
	}
	e.bot.set(func() { e.bot.refuse = &apiError{400, "Bad Request: message text is empty", 0} })
	if _, err := e.send(ctx, token); err != nil || pending() != 0 {
		t.Errorf("a message Telegram never accepts must not block the queue: %v, %d", err, pending())
	}
	e.notify(t, "lama")
	e.now = e.now.Add(25 * time.Hour)
	e.bot.set(func() { e.bot.refuse = nil })
	e.send(ctx, token)
	if got := e.bot.take(); len(got) != 0 {
		t.Errorf("day-old news sent: %q", got)
	}
	e.notify(t, "dua")
	e.notify(t, "tiga")
	e.bot.set(func() { e.bot.refuse = &apiError{403, "Forbidden: bot was blocked by the user", 0} })
	if _, err := e.send(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.TelegramChat(ctx, e.user.ID); !errors.Is(err, store.ErrNotFound) || pending() != 0 {
		t.Errorf("blocked bot: %v, %d waiting", err, pending())
	}
	if l, _ := e.Store.Notifications(ctx, e.user.ID, 1); l[0].Title != "Telegram terputus" {
		t.Errorf("bell = %+v", l[0])
	}
}

func TestAnotherBotDropsChats(t *testing.T) {
	e, ctx := newEnv(t), context.Background()
	e.connect(t)
	next := "4242:" + strings.Repeat("n", 30)
	e.bot.set(func() { e.bot.token = next })
	if _, err := e.SetBot(ctx, next); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Store.TelegramChatCount(ctx); n != 1 {
		t.Error("a new token of the same bot dropped the chats")
	}
	other := "9:" + strings.Repeat("o", 30)
	e.bot.set(func() { e.bot.token, e.bot.id = other, 9 })
	if _, err := e.SetBot(ctx, other); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Store.TelegramChatCount(ctx); n != 0 {
		t.Error("chats of another bot were kept")
	}
}

func TestErrorsNeverNameTheToken(t *testing.T) {
	e := newEnv(t)
	e.API = "http://127.0.0.1:1"
	err := e.call(context.Background(), token, "getMe", struct{}{}, nil)
	if err == nil || strings.Contains(err.Error(), "abcdefgh") {
		t.Errorf("err = %v", err)
	}
}

func TestRun(t *testing.T) {
	e := newEnv(t)
	e.Every = 5 * time.Millisecond
	e.connect(t)
	e.notify(t, "lewat Run")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(e.bot.take()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("nothing sent")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}
