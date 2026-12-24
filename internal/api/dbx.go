package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"runova/internal/auth"
	"runova/internal/dbx"
	"runova/internal/store"
)

const (
	// dbxCookie is the DBX host's own login. The __Host- prefix keeps apps on
	// sibling subdomains from planting one for the parent domain.
	dbxCookie     = "__Host-runova_dbx"
	dbxTicketTTL  = 30 * time.Second
	dbxLoginTTL   = 8 * time.Hour
	dbxRecheck    = 30 * time.Second
	dbxMaxBody    = 60 << 20 // DBX keeps a whole upload in memory
	dbxMaxIndex   = 1 << 20
	dbxClosed     = "Sesi DBX berakhir. Buka lagi dari halaman Database di Runova."
	dbxNotAllowed = "Fitur ini tidak tersedia di DBX Runova"
)

// The part of DBX's API that PostgreSQL work needs; everything else is
// refused, so a feature a later DBX adds stays closed until it is listed here.
// Checked against the routes of the version dbx.Image pins. Closed on purpose:
// logins, plugins, agents, JDBC drivers, AI, MCP, cloud sync, SSH, tunnels,
// scheduled backups and the update check.
//
// connection/save stays open: connection/connect takes a whole configuration
// anyway, and the container's network reaches nothing but this server.
var (
	dbxGroups = []string{
		"data-compare", "dialect", "docs", "export", "history", "import", "layout", "query", "saved-sql",
		"schema", "schema-diff", "sql-file", "tab-runtime-cache", "task-runs", "transfer",
	}
	dbxPaths = []string{
		"app-settings/history-retention-limit", "app-settings/max-retries", "app-settings/pinned-tree-node-ids",
		"app-settings/sql-file-upload-max-bytes", "app-settings/web-capabilities", "auth/check",
		"connection/check-health", "connection/close-database", "connection/connect", "connection/connect-info",
		"connection/database-info", "connection/database-info/save", "connection/disconnect",
		"connection/identifier-quote", "connection/idle-closed-events", "connection/is-open", "connection/list",
		"connection/liveness-events", "connection/parameters", "connection/prewarm", "connection/save",
		"connection/session-credential-status", "connection/test", "connection/test-info",
		"connection/write-unlock", "connection/write-unlock/lock", "connection/write-unlock/state",
		"events", "migration/status", "system/fonts", "version",
	}
	// dbxPassive are requests an unattended tab makes; they do not keep DBX running.
	dbxPassive = []string{
		"api/connection/check-health", "api/connection/idle-closed-events", "api/connection/is-open",
		"api/connection/liveness-events", "api/events",
	}
	inlineScriptRE = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
	scriptSrcRE    = regexp.MustCompile(`(?i)\ssrc\s*=`)
)

// dbxAllowed says whether a request below an instance's address may reach DBX.
func dbxAllowed(method, rest string) bool {
	p, isAPI := strings.CutPrefix(rest, "api/")
	if !isAPI {
		first, _, _ := strings.Cut(rest, "/")
		return (method == http.MethodGet || method == http.MethodHead) && first != "api" && first != "mcp"
	}
	if strings.HasPrefix(p, "query/plugin-") {
		return false
	}
	first, _, _ := strings.Cut(p, "/")
	return slices.Contains(dbxGroups, first) || slices.Contains(dbxPaths, p)
}

// dbxTicket carries a panel login to the DBX host, once.
type dbxTicket struct {
	session string // hash of the Runova session, as stored
	expires time.Time
}

// dbxLogins are the tickets and the DBX host's logins, both by hashed token.
// Each only points at a Runova session, which every request checks again.
type dbxLogins struct {
	mu      sync.Mutex
	tickets map[string]dbxTicket
	logins  map[string]dbxTicket
}

func putTicket(m *map[string]dbxTicket, session string, now time.Time, ttl time.Duration) string {
	if *m == nil {
		*m = map[string]dbxTicket{}
	}
	for k, t := range *m {
		if !now.Before(t.expires) {
			delete(*m, k)
		}
	}
	tok := auth.NewToken()
	(*m)[auth.HashToken(tok)] = dbxTicket{session, now.Add(ttl)}
	return tok
}

func (l *dbxLogins) issue(session string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return putTicket(&l.tickets, session, now, dbxTicketTTL)
}

// redeem uses up a ticket and returns a login for the same Runova session.
func (l *dbxLogins) redeem(ticket string, now time.Time) (login, session string, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := auth.HashToken(ticket)
	t, found := l.tickets[key]
	delete(l.tickets, key)
	if !found || !now.Before(t.expires) {
		return "", "", false
	}
	return putTicket(&l.logins, t.session, now, dbxLoginTTL), t.session, true
}

func (l *dbxLogins) session(login string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.logins[auth.HashToken(login)]; ok && now.Before(t.expires) {
		return t.session
	}
	return ""
}

func cookieValue(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil {
		return c.Value
	}
	return ""
}

// panelSession is the stored hash of the request's panel session, "" without one.
func panelSession(r *http.Request) string {
	if v := cookieValue(r, auth.CookieName); v != "" {
		return auth.HashToken(v)
	}
	return ""
}

// openDBX starts the user's DBX, or refreshes it, and answers with its address.
func (s *server) openDBX(w http.ResponseWriter, r *http.Request) {
	u := auth.FromContext(r.Context())
	v, err := s.store.Settings(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	if !v.DBXEnabled {
		writeError(w, http.StatusNotFound, "DBX tidak dinyalakan di server ini")
		return
	}
	in, err := s.dbx.Open(r.Context(), u)
	switch {
	case errors.Is(err, dbx.ErrFull), errors.Is(err, dbx.ErrNoImage):
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	case errors.Is(err, dbx.ErrNoDatabase):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		dbError(w, r, err)
		return
	}
	s.record(r, u, store.ActDBDBX, u.Username, "")
	address := in.Path()
	if v.DBXDomain != "" {
		address = "https://" + v.DBXDomain + "/open?t=" + s.dbxLogins.issue(panelSession(r), s.now())
	}
	writeJSON(w, http.StatusOK, struct {
		URL string `json:"url"`
	}{address})
}

// dbxStatus tells the admin whether the image is there, or how far its download is.
func (s *server) dbxStatus(w http.ResponseWriter, r *http.Request) {
	ready, pull, err := s.dbx.Ready(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Ready bool     `json:"ready"`
		Pull  dbx.Pull `json:"pull"`
	}{ready, pull})
}

// stopDBX ends the user's instance after a change that invalidates it. A
// failure is logged: every request is checked on its own anyway.
func (s *server) stopDBX(ctx context.Context, userID int64) {
	if s.dbx == nil {
		return
	}
	if err := s.dbx.StopUser(context.WithoutCancel(ctx), userID); err != nil {
		slog.Error("stop dbx", "user", userID, "err", err)
	}
}

// applyDBX follows a settings change: the image is downloaded when DBX is
// turned on, and running instances end when it is turned off or moves.
func (s *server) applyDBX(ctx context.Context, was, is store.Settings) {
	if s.dbx == nil {
		return
	}
	if is.DBXEnabled {
		go s.dbx.Prepare(s.ctx)
	}
	if was.DBXEnabled && (!is.DBXEnabled || was.DBXDomain != is.DBXDomain) {
		if err := s.dbx.StopAll(context.WithoutCancel(ctx)); err != nil {
			slog.Error("stop dbx", "err", err)
		}
	}
}

// splitDBX sends DBX traffic to its own handler before the panel's routes see
// it: with a DBX domain only that host serves DBX, and it serves nothing of
// the panel. Without one, DBX sits below the panel's address.
func (s *server) splitDBX(panel http.Handler) http.Handler {
	own := sameOrigin(http.HandlerFunc(s.dbxHost))
	below := sameOrigin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.proxyDBX(w, r, panelSession(r))
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, err := s.store.Settings(r.Context())
		if err != nil {
			serverError(w, r, err)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		switch {
		case v.DBXDomain != "" && strings.EqualFold(strings.TrimSuffix(host, "."), v.DBXDomain):
			own.ServeHTTP(w, r)
		case !strings.HasPrefix(r.URL.Path, dbx.PathPrefix):
			panel.ServeHTTP(w, r)
		case v.DBXEnabled && v.DBXDomain == "":
			below.ServeHTTP(w, r)
		default:
			dbxError(w, r, http.StatusNotFound, dbxClosed)
		}
	})
}

// dbxHost serves the DBX domain: /open trades a ticket for its cookie, the
// rest is DBX itself.
func (s *server) dbxHost(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/open" && r.Method == http.MethodGet:
		login, session, ok := s.dbxLogins.redeem(r.URL.Query().Get("t"), s.now())
		if !ok {
			dbxError(w, r, http.StatusForbidden, dbxClosed)
			return
		}
		u, err := s.store.SessionUser(r.Context(), session, s.now().UnixMilli())
		if err != nil {
			s.dbxSessionError(w, r, err)
			return
		}
		in := s.dbx.Of(u.ID)
		if in == nil {
			dbxError(w, r, http.StatusNotFound, dbxClosed)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: dbxCookie, Value: login, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		// A page, not a redirect: after a redirect the browser still counts the
		// panel as the origin of the navigation and holds back the Strict cookie
		// when the two domains are different sites.
		dbxPage(w, http.StatusOK, `<meta http-equiv="refresh" content="0;url=`+html.EscapeString(in.Path())+`">`, "Membuka DBX…")
	case strings.HasPrefix(r.URL.Path, dbx.PathPrefix):
		s.proxyDBX(w, r, s.dbxLogins.session(cookieValue(r, dbxCookie), s.now()))
	default:
		dbxError(w, r, http.StatusNotFound, "Tidak ditemukan")
	}
}

func (s *server) dbxSessionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		dbxError(w, r, http.StatusUnauthorized, dbxClosed)
		return
	}
	serverError(w, r, err)
}

// dbxError answers a page load with a small page and everything else with JSON.
func dbxError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
		dbxPage(w, status, "", msg)
		return
	}
	writeError(w, status, msg)
}

func dbxPage(w http.ResponseWriter, status int, head, msg string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	io.WriteString(w, `<!doctype html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">`+
		head+`<title>DBX</title></head><body><p>`+html.EscapeString(msg)+`</p></body></html>`)
}

// dbxTransport never goes through HTTP_PROXY: the containers are on this server.
var dbxTransport = &http.Transport{
	DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	MaxIdleConnsPerHost: 8,
	IdleConnTimeout:     30 * time.Second,
}

// proxyDBX forwards one request to the user's instance. session is the hash of
// the Runova session behind the request; it is checked every time.
func (s *server) proxyDBX(w http.ResponseWriter, r *http.Request, session string) {
	u, err := s.store.SessionUser(r.Context(), session, s.now().UnixMilli())
	if err != nil {
		s.dbxSessionError(w, r, err)
		return
	}
	code, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, dbx.PathPrefix), "/")
	in := s.dbx.Find(u.ID, code)
	if in == nil {
		dbxError(w, r, http.StatusNotFound, dbxClosed)
		return
	}
	// Forward only paths that mean the same to Runova and DBX, so the
	// allowlist judges exactly what DBX will see.
	if clean := path.Clean(r.URL.Path); r.URL.RawPath != "" || strings.Contains(r.URL.Path, `\`) ||
		(r.URL.Path != clean && r.URL.Path != clean+"/") || !dbxAllowed(r.Method, rest) || r.Header.Get("Upgrade") != "" {
		writeError(w, http.StatusForbidden, dbxNotAllowed)
		return
	}
	v, err := s.store.Settings(r.Context())
	if err != nil {
		serverError(w, r, err)
		return
	}
	limit := min(int64(v.UploadLimitMB)<<20, dbxMaxBody)
	tooBig := "Berkas terlalu besar untuk DBX (maksimal " + strconv.FormatInt(limit>>20, 10) + " MB). Pakai restore di halaman Database."
	if r.ContentLength > limit {
		writeError(w, http.StatusRequestEntityTooLarge, tooBig)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if !slices.Contains(dbxPassive, rest) {
		defer in.Use(s.now)()
	}

	// Event streams outlive a logout and a shutdown unless they are cut.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(s.ctx, cancel)()
	go func() {
		t := time.NewTicker(dbxRecheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if _, err := s.store.SessionUser(ctx, session, s.now().UnixMilli()); err != nil || s.dbx.Find(u.ID, code) == nil {
					cancel()
					return
				}
			}
		}
	}()

	proxy := &httputil.ReverseProxy{
		Transport: dbxTransport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = in.Upstream.Scheme, in.Upstream.Host, ""
			for _, name := range []string{"Authorization", "Origin", "Referer"} {
				p.Out.Header.Del(name)
			}
			p.Out.Header.Set("Cookie", in.Cookie())
			if path.Ext(rest) == "" && !strings.HasPrefix(rest, "api/") {
				// The page is read below, and a 304 would give it a policy without hashes.
				for _, name := range []string{"Accept-Encoding", "If-None-Match", "If-Modified-Since"} {
					p.Out.Header.Del(name)
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			return secureDBX(resp, r.Host+in.Path())
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				writeError(w, http.StatusRequestEntityTooLarge, tooBig)
				return
			}
			if ctx.Err() == nil {
				slog.Warn("dbx proxy", "user", u.ID, "err", dropURL(err))
			}
			dbxError(w, r, http.StatusBadGateway, "DBX tidak menjawab. Buka lagi dari halaman Database di Runova.")
		},
	}
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

// dropURL keeps query strings, which may hold SQL, out of the log.
func dropURL(err error) error {
	if e, ok := errors.AsType[*url.Error](err); ok {
		return e.Err
	}
	return err
}

// secureDBX replaces DBX's own security headers. base is the only address its
// scripts may talk to; inline scripts run only when they came with the page.
func secureDBX(resp *http.Response, base string) error {
	h := resp.Header
	for _, name := range []string{"Set-Cookie", "Strict-Transport-Security", "X-Frame-Options", "Content-Security-Policy-Report-Only"} {
		h.Del(name)
	}
	for name := range h {
		if strings.HasPrefix(name, "Access-Control-") {
			h.Del(name)
		}
	}
	scripts := ""
	if strings.HasPrefix(h.Get("Content-Type"), "text/html") && resp.Request.Method == http.MethodGet && h.Get("Content-Encoding") == "" {
		page, err := io.ReadAll(io.LimitReader(resp.Body, dbxMaxIndex+1))
		if err != nil {
			return err
		}
		if len(page) > dbxMaxIndex {
			return errors.New("dbx page too large")
		}
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(page))
		scripts = inlineHashes(page)
		h.Set("Cache-Control", "no-store")
	}
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'"+scripts+
		"; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src "+base+
		"; worker-src 'self' blob:; manifest-src 'self'; frame-src 'none'; form-action 'none'; base-uri 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	return nil
}

// inlineHashes lists the page's inline scripts as CSP sources, each with a leading space.
func inlineHashes(page []byte) string {
	var out strings.Builder
	for _, m := range inlineScriptRE.FindAllSubmatch(page, -1) {
		if scriptSrcRE.Match(m[1]) {
			continue
		}
		// Browsers normalize line ends before hashing.
		sum := sha256.Sum256(bytes.ReplaceAll(m[2], []byte("\r\n"), []byte("\n")))
		out.WriteString(" 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'")
	}
	return out.String()
}
