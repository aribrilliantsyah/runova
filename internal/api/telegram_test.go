package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"runova/internal/api"
	"runova/internal/store"
	"runova/internal/telegram"
)

func TestTelegramEndpoints(t *testing.T) {
	const token = "4242:abcdefghijklmnopqrstuvwxyz012345"
	e := newDBEnv(t)
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"ok":true,"result":{"id":4242,"username":"kantor_bot"}}`))
	}))
	defer tg.Close()
	e.srv.Close()
	svc := &telegram.Service{Store: e.store, Box: e.svc.Box, API: tg.URL, Now: e.clock.Now}
	e.srv = httptest.NewServer(api.New(api.Config{Store: e.store, Now: e.clock.Now, DataDir: e.dataDir, Telegram: svc}))
	defer e.srv.Close()
	admin := e.login("admin", adminPassword)
	u := e.addUser("budi", "budi-password-1", store.RoleUser)
	budi := e.login("budi", "budi-password-1")

	if r := budi.do("POST", "/api/telegram/link", nil); r.status != 409 {
		t.Errorf("link without a bot: %d", r.status)
	}
	if r := budi.do("PUT", "/api/telegram/bot", obj{"token": token}); r.status != 403 {
		t.Errorf("bot set by a user: %d", r.status)
	}
	if r := budi.do("DELETE", "/api/telegram/bot", nil); r.status != 403 {
		t.Errorf("bot removed by a user: %d", r.status)
	}
	if r := admin.do("PUT", "/api/telegram/bot", obj{"token": "salah"}); r.status != 400 {
		t.Errorf("bad token: %d", r.status)
	}
	if r := admin.do("PUT", "/api/telegram/bot", obj{"token": token}); r.status != 200 || strings.Contains(string(r.body), "abcdef") {
		t.Fatalf("set bot: %d %s", r.status, r.body)
	}
	if r := budi.do("POST", "/api/telegram/link", nil); r.status != 200 || !strings.Contains(string(r.body), "https://t.me/kantor_bot?start=") {
		t.Errorf("link: %d %s", r.status, r.body)
	}
	if err := e.store.LinkTelegram(context.Background(), u.ID, store.TelegramChat{ChatID: 991199, Name: "@budi", LinkedAt: 5}); err != nil {
		t.Fatal(err)
	}
	var st struct {
		Bot    string
		Chat   *struct{ Name string }
		Linked int
	}
	r := budi.do("GET", "/api/telegram", nil)
	r.into(t, &st)
	if st.Bot != "kantor_bot" || st.Chat == nil || st.Chat.Name != "@budi" || st.Linked != 0 || strings.Contains(string(r.body), "991199") {
		t.Errorf("status = %s", r.body)
	}
	admin.do("GET", "/api/telegram", nil).into(t, &st)
	if st.Linked != 1 {
		t.Errorf("admin sees %d linked", st.Linked)
	}
	budi.do("DELETE", "/api/telegram/link", nil)
	admin.do("DELETE", "/api/telegram/bot", nil)
	if r := budi.do("GET", "/api/telegram", nil); !strings.Contains(string(r.body), `"bot":"","chat":null`) {
		t.Errorf("after removing: %s", r.body)
	}
	acts, _ := e.store.ActivityList(context.Background(), store.ActivityFilter{Limit: 20})
	names := ""
	for _, a := range acts {
		names += a.Action + " "
		if strings.Contains(a.Target+a.Detail, "abcdef") {
			t.Error("the token is in the activity log")
		}
	}
	if !strings.Contains(names, store.ActTelegramBot) || !strings.Contains(names, store.ActTelegramUnlink) {
		t.Errorf("activity = %s", names)
	}
}
