package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"runova/internal/api"
	"runova/internal/dbx"
)

// fakeDBX stands in for every DBX container and keeps what reached it.
type fakeDBX struct {
	mu   sync.Mutex
	seen []*http.Request
}

func (f *fakeDBX) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, p, isAPI := strings.Cut(r.URL.Path, "/api/")
	if p == "auth/login" {
		http.SetCookie(w, &http.Cookie{Name: "dbx_session", Value: "inner"})
		return
	}
	if p == "auth/check" || p == "connection/save" {
		return
	}
	f.mu.Lock()
	f.seen = append(f.seen, r.Clone(context.Background()))
	f.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "dbx_session", Value: "leak"})
	w.Header().Set("Access-Control-Allow-Origin", "*")
	switch {
	case p == "events":
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: hi\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	case !isAPI:
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<script>let a=1</script><script src="x.js"></script>`)
	default:
		if _, err := io.Copy(io.Discard, r.Body); err == nil {
			io.WriteString(w, "ok")
		}
	}
}

func (f *fakeDBX) take() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.seen
	f.seen = nil
	return out
}

type dbxEnv struct {
	*dbEnv
	up     *fakeDBX
	svc    *dbx.Service
	cancel context.CancelFunc
	budi   *client
	budiID int64
}

const dbxDomain = "dbx.porto.ex.id"

func newDBXEnv(t *testing.T, domain string) *dbxEnv {
	t.Helper()
	e := &dbxEnv{dbEnv: newDBEnv(t), up: &fakeDBX{}}
	up := httptest.NewServer(e.up)
	e.svc = &dbx.Service{Engine: e.engine, DBs: e.dbs, Now: e.clock.Now, Address: func(int) string { return strings.TrimPrefix(up.URL, "http://") }}
	e.engine.AddImage(dbx.Image)
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.srv.Close()
	e.srv = httptest.NewServer(api.New(api.Config{Store: e.store, Now: e.clock.Now, DataDir: e.dataDir, Apps: e.appEnv.svc, DBs: e.dbs, Context: ctx, DBX: e.svc}))
	t.Cleanup(func() { cancel(); e.srv.Close(); up.Close() })
	v, err := e.store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v.DBXEnabled, v.DBXDomain, v.PanelDomain = true, domain, "panel.prodak.id"
	if err := e.store.SetSettings(ctx, v); err != nil {
		t.Fatal(err)
	}
	u, c := e.userWithRole("budi")
	e.budi, e.budiID = c, u.ID
	if r := c.do("POST", "/api/databases", obj{"suffix": "app"}); r.status != 201 && r.status != 200 {
		t.Fatalf("create database: %d %s", r.status, r.body)
	}
	return e
}

// open presses the button and returns the address.
func (e *dbxEnv) open() string {
	e.t.Helper()
	r := e.budi.do("POST", "/api/dbx", nil)
	if r.status != 200 {
		e.t.Fatalf("open: %d %s", r.status, r.body)
	}
	var out struct{ URL string }
	r.into(e.t, &out)
	return out.URL
}

// at sends a request as if it came for host, with only this cookie.
func (e *dbxEnv) at(method, host, target, cookie, body string, hdr ...string) (int, http.Header, string) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	p, q, _ := strings.Cut(target, "?")
	req.URL.Opaque, req.URL.RawQuery = p, q
	req.Host = host
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

// enter opens DBX on its own host and returns the cookie and the instance's path.
func (e *dbxEnv) enter() (cookie, base string) {
	e.t.Helper()
	target := strings.TrimPrefix(e.open(), "https://"+dbxDomain)
	status, h, page := e.at("GET", dbxDomain, target, "", "")
	if status != 200 || h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" {
		e.t.Fatalf("open page: %d %v", status, h)
	}
	set := h.Get("Set-Cookie")
	for _, want := range []string{"__Host-runova_dbx=", "Path=/", "HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(set, want) {
			e.t.Errorf("Set-Cookie %q lacks %s", set, want)
		}
	}
	if status, _, _ := e.at("GET", dbxDomain, target, "", ""); status != 403 {
		e.t.Errorf("the ticket worked twice: %d", status)
	}
	cookie, _, _ = strings.Cut(set, ";")
	base = e.svc.Of(e.budiID).Path()
	if !strings.Contains(page, "url="+base+`"`) {
		e.t.Fatalf("page = %s", page)
	}
	return cookie, base
}

func panelCookie(e *dbxEnv, c *client) string {
	u, _ := url.Parse(e.srv.URL)
	for _, ck := range c.c.Jar.Cookies(u) {
		return ck.Name + "=" + ck.Value
	}
	e.t.Fatal("no session cookie")
	return ""
}

func TestDBXOnItsOwnHost(t *testing.T) {
	e := newDBXEnv(t, dbxDomain)
	cookie, base := e.enter()

	status, h, _ := e.at("GET", dbxDomain, base, cookie+"; other=1", "", "Authorization", "Bearer x", "If-None-Match", "y")
	csp := h.Get("Content-Security-Policy")
	if status != 200 || h.Get("Set-Cookie") != "" || h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("page: %d %v", status, h)
	}
	// echo -n 'let a=1' | openssl dgst -sha256 -binary | base64
	if strings.Count(csp, "'sha256-") != 1 || !strings.Contains(csp, "connect-src "+dbxDomain+base+";") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %s", csp)
	}
	got := e.up.take()
	if len(got) != 1 || got[0].Header.Get("Cookie") != "dbx_session=inner" || got[0].Header.Get("Authorization") != "" || got[0].Header.Get("If-None-Match") != "" {
		t.Fatalf("upstream saw %d requests, %v", len(got), got[0].Header)
	}
	if status, _, body := e.at("POST", dbxDomain, base+"api/query/execute", cookie, "{}", "Origin", "https://"+dbxDomain); status != 200 || body != "ok" {
		t.Errorf("query: %d %s", status, body)
	}
	e.up.take()

	session := panelCookie(e, e.budi)
	_, aniC := e.userWithRole("ani")
	for name, c := range map[string]struct {
		method, host, target, cookie string
		want                         int
	}{
		"no cookie":                {"GET", dbxDomain, base, "", 401},
		"panel cookie on DBX host": {"GET", dbxDomain, base, session, 401},
		"DBX cookie on the panel":  {"GET", "panel.prodak.id", "/api/me", cookie, 401},
		"unknown code":             {"GET", dbxDomain, "/dbx/00/", cookie, 404},
		"panel page on DBX host":   {"GET", dbxDomain, "/", cookie, 404},
		"panel API on DBX host":    {"GET", dbxDomain, "/api/me", session, 404},
		"DBX on the panel host":    {"GET", "panel.prodak.id", base, session, 404},
		"other user on panel host": {"GET", "panel.prodak.id", base, panelCookie(e, aniC), 404},
		"plugins":                  {"GET", dbxDomain, base + "api/plugins", cookie, 403},
		"AI":                       {"POST", dbxDomain, base + "api/ai/chat", cookie, 403},
		"backups":                  {"GET", dbxDomain, base + "api/database-backups", cookie, 403},
		"login":                    {"POST", dbxDomain, base + "api/auth/login", cookie, 403},
		"mcp":                      {"GET", dbxDomain, base + "mcp", cookie, 403},
		"mcp connection":           {"POST", dbxDomain, base + "api/connection/mcp/add", cookie, 403},
		"plugin query":             {"POST", dbxDomain, base + "api/query/plugin-estimated-plan", cookie, 403},
		"group is not a prefix":    {"GET", dbxDomain, base + "api/schemas", cookie, 403},
		"dot dot":                  {"GET", dbxDomain, base + "api/schema/../plugins", cookie, 403},
		"encoded dot dot":          {"GET", dbxDomain, base + "api/schema/%2e%2e/plugins", cookie, 403},
		"encoded slash":            {"GET", dbxDomain, base + "api/schema%2f..%2fplugins", cookie, 403},
		"double slash":             {"GET", dbxDomain, base + "/api/plugins", cookie, 403},
		"api without a slash":      {"GET", dbxDomain, base + "api", cookie, 403},
		"write outside the API":    {"POST", dbxDomain, base + "x", cookie, 403},
	} {
		if status, _, body := e.at(c.method, c.host, c.target, c.cookie, ""); status != c.want {
			t.Errorf("%s: %d %s, want %d", name, status, body, c.want)
		}
	}
	if status, _, _ := e.at("POST", dbxDomain, base+"api/query/execute", cookie, "{}", "Origin", "https://app.porto.ex.id"); status != 403 {
		t.Errorf("write from a sibling app: %d", status)
	}
	if status, _, _ := e.at("GET", dbxDomain, base+"api/schema/tables", cookie, "", "Connection", "Upgrade", "Upgrade", "websocket"); status != 403 {
		t.Errorf("upgrade: %d", status)
	}
	if n := len(e.up.take()); n != 0 {
		t.Errorf("%d refused requests reached DBX", n)
	}
	if status, h, _ := e.at("GET", dbxDomain, base, "", "", "Accept", "text/html"); status != 401 || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Errorf("a page load without a login gets a page: %d %v", status, h)
	}
}

func TestDBXTicketExpires(t *testing.T) {
	e := newDBXEnv(t, dbxDomain)
	target := strings.TrimPrefix(e.open(), "https://"+dbxDomain)
	e.clock.advance(31 * time.Second)
	if status, _, _ := e.at("GET", dbxDomain, target, "", ""); status != 403 {
		t.Errorf("old ticket: %d", status)
	}
	target = strings.TrimPrefix(e.open(), "https://"+dbxDomain)
	e.budi.do("POST", "/api/logout", nil)
	if status, _, _ := e.at("GET", dbxDomain, target, "", ""); status != 401 {
		t.Errorf("ticket of an ended session: %d", status)
	}
}

func TestDBXLoginDiesWithThePanelSession(t *testing.T) {
	e := newDBXEnv(t, dbxDomain)
	cookie, base := e.enter()
	e.budi.do("POST", "/api/logout", nil)
	if status, _, _ := e.at("GET", dbxDomain, base, cookie, ""); status != 401 {
		t.Errorf("after logout: %d", status)
	}
}

func TestDBXBelowThePanel(t *testing.T) {
	e := newDBXEnv(t, "")
	base := e.open()
	if !strings.HasPrefix(base, "/dbx/") {
		t.Fatalf("url = %s", base)
	}
	if status, _, _ := e.at("GET", "10.0.0.1:8443", base, panelCookie(e, e.budi), ""); status != 200 {
		t.Errorf("owner: %d", status)
	}
	if status, _, _ := e.at("GET", "10.0.0.1:8443", base, "", ""); status != 401 {
		t.Errorf("no session: %d", status)
	}
	_, ani := e.userWithRole("ani")
	if status, _, _ := e.at("GET", "10.0.0.1:8443", base, panelCookie(e, ani), ""); status != 404 {
		t.Errorf("another user: %d", status)
	}
}

func TestDBXUploadLimit(t *testing.T) {
	e := newDBXEnv(t, "")
	v, _ := e.store.Settings(context.Background())
	v.UploadLimitMB = 1
	if err := e.store.SetSettings(context.Background(), v); err != nil {
		t.Fatal(err)
	}
	base := e.open()
	big := strings.Repeat("x", 1<<20+1)
	for name, body := range map[string]io.Reader{
		"announced": strings.NewReader(big),
		"streamed":  io.MultiReader(strings.NewReader(big)), // no Content-Length
	} {
		req, _ := http.NewRequest("POST", e.srv.URL+base+"api/import/preview", body)
		req.Header.Set("Cookie", panelCookie(e, e.budi))
		if name == "announced" {
			req.Header.Set("Expect", "100-continue") // refused unread: sending the body would race with the answer
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(name, err)
		}
		res.Body.Close()
		if res.StatusCode != 413 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
}

// An event stream must neither keep DBX running nor hold up a shutdown.
func TestDBXEventStream(t *testing.T) {
	e := newDBXEnv(t, "")
	base := e.open()
	req, _ := http.NewRequest("GET", e.srv.URL+base+"api/events", nil)
	req.Header.Set("Cookie", panelCookie(e, e.budi))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := res.Body.Read(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	e.clock.advance(16 * time.Minute)
	if err := e.svc.StopIdle(context.Background()); err != nil || e.svc.Of(e.budiID) != nil {
		t.Errorf("an unattended tab kept DBX running (%v)", err)
	}
	e.cancel()
	done := make(chan struct{})
	go func() { io.Copy(io.Discard, res.Body); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream outlived the server's context")
	}
}

func TestDBXEndsWithWhatItDependsOn(t *testing.T) {
	e := newDBXEnv(t, "")
	admin := e.login("admin", adminPassword)
	running := func() bool { return e.svc.Of(e.budiID) != nil }

	e.open()
	if r := e.budi.do("POST", "/api/databases/password", nil); r.status != 200 || running() {
		t.Errorf("database password: %d, running %v", r.status, running())
	}
	e.open()
	if r := e.budi.do("POST", "/api/me/password", obj{"current": "budi-password-1", "new": "budi-password-2"}); r.status != 200 || running() {
		t.Errorf("password: %d, running %v", r.status, running())
	}
	e.open()
	var v map[string]any
	admin.do("GET", "/api/settings", nil).into(t, &v)
	v["dbx_enabled"] = false
	if r := admin.do("PUT", "/api/settings", v); r.status != 200 || running() {
		t.Errorf("turned off: %d %s, running %v", r.status, r.body, running())
	}
	if r := e.budi.do("POST", "/api/dbx", nil); r.status != 404 {
		t.Errorf("open while off: %d", r.status)
	}
}

func TestDBXTurnOnDownloadsTheImage(t *testing.T) {
	e := newDBXEnv(t, "")
	ctx := context.Background()
	v, _ := e.store.Settings(ctx)
	v.DBXEnabled = false
	if err := e.store.SetSettings(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err := e.engine.RemoveImage(ctx, dbx.Image); err != nil {
		t.Fatal(err)
	}
	admin := e.login("admin", adminPassword)
	v.DBXEnabled = true
	raw, _ := json.Marshal(v)
	var body map[string]any
	json.Unmarshal(raw, &body)
	if r := admin.do("PUT", "/api/settings", body); r.status != 200 {
		t.Fatalf("turn on: %d %s", r.status, r.body)
	}
	var st struct{ Ready bool }
	for range 200 {
		admin.do("GET", "/api/dbx", nil).into(t, &st)
		if st.Ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !st.Ready {
		t.Error("the image was not downloaded")
	}
	if r := e.budi.do("GET", "/api/dbx", nil); r.status != 403 {
		t.Errorf("status for a user: %d", r.status)
	}
}
