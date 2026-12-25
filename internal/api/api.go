// Package api serves Runova's JSON API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"runova/internal/apps"
	"runova/internal/auth"
	"runova/internal/dbs"
	"runova/internal/dbx"
	"runova/internal/secret"
	"runova/internal/store"
	"runova/internal/telegram"
	"runova/internal/update"
)

type Config struct {
	Store   *store.Store
	Now     func() time.Time
	DataDir string
	// Apps serves the application endpoints; without it they are not registered.
	Apps *apps.Service
	// Context bounds background work started by requests (deploys); nil means context.Background().
	Context context.Context
	// TerminalIdle closes a terminal WebSocket after this long without traffic; 0 means 30 minutes.
	TerminalIdle time.Duration
	// DBs serves the database endpoints and runs the user role hooks; without it neither exists.
	DBs *dbs.Service
	// Deploys, when set, tracks the background deploys the API starts so the
	// caller can wait for them at shutdown.
	Deploys *sync.WaitGroup
	// Static is the web panel (index.html, css/, js/, ...); without it only the API is served.
	Static fs.FS
	// Health probes Docker, Caddy and PostgreSQL for the Server page; a nil probe reports "not configured".
	Health Health
	// Update serves GET /api/update; without it the endpoint is not registered.
	Update *update.Checker
	// DBX opens databases in DBX; without it (or without DBs) the feature does not exist.
	DBX *dbx.Service
	// Telegram serves the /api/telegram endpoints; without it they are not registered.
	Telegram *telegram.Service
	// Box encrypts Authenticator secrets.
	Box *secret.Box
	// CopyDBToDocker enables admin-only PostgreSQL snapshots to Docker.
	CopyDBToDocker func(context.Context, store.Database) (string, error)
}

type server struct {
	store     *store.Store
	now       func() time.Time
	dataDir   string
	apps      *apps.Service
	ctx       context.Context
	idle      time.Duration
	sessions  *auth.Sessions
	throttle  *auth.Throttle
	loginMu   sync.Mutex // serializes the login throttle's check-and-count
	dbs       *dbs.Service
	deploys   *sync.WaitGroup
	stats     statsCache
	health    Health
	update    *update.Checker
	inspects  sync.Map // user ID → *inspectState of the image check in flight
	telegram  *telegram.Service
	dbx       *dbx.Service
	dbxLogins dbxLogins
	views     sync.Map // "actor/app" → time.Time of the last recorded admin log view

	box            *secret.Box
	copyDBToDocker func(context.Context, store.Database) (string, error)
	pgCopy         pgCopyState
	engineMu       sync.Mutex
	engineSetup    engineSetup
}

// New builds the API handler; every route lives under /api.
func New(cfg Config) http.Handler {
	dummyHash() // pay the one-time bcrypt cost now, not on the first unknown-user login
	s := &server{
		copyDBToDocker: cfg.CopyDBToDocker,

		box:      cfg.Box,
		store:    cfg.Store,
		now:      cfg.Now,
		dataDir:  cfg.DataDir,
		apps:     cfg.Apps,
		dbs:      cfg.DBs,
		deploys:  cfg.Deploys,
		ctx:      cfg.Context,
		idle:     cfg.TerminalIdle,
		health:   cfg.Health,
		update:   cfg.Update,
		dbx:      cfg.DBX,
		telegram: cfg.Telegram,
		sessions: &auth.Sessions{Store: cfg.Store, Now: cfg.Now},
		throttle: &auth.Throttle{Store: cfg.Store, Now: cfg.Now},
	}
	if s.deploys == nil {
		s.deploys = new(sync.WaitGroup)
	}
	if s.ctx == nil {
		s.ctx = context.Background()
	}
	if s.idle <= 0 {
		s.idle = defaultTerminalIdle
	}
	user := func(h http.HandlerFunc) http.HandlerFunc { return s.sessions.Require(false, writeError, h) }
	admin := func(h http.HandlerFunc) http.HandlerFunc { return s.sessions.Require(true, writeError, h) }

	mux := http.NewServeMux()
	mux.Handle("/mcp", s.mcpHandler())
	mux.HandleFunc("GET /api/projects", user(s.listProjects))
	mux.HandleFunc("POST /api/projects", user(s.createProject))
	mux.HandleFunc("GET /api/projects/{id}", user(s.project))
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", user(s.logout))
	mux.HandleFunc("GET /api/me", user(s.me))
	mux.HandleFunc("POST /api/me/password", user(s.changePassword))
	mux.HandleFunc("GET /api/me/mcp-keys", user(s.listMCPKeys))
	mux.HandleFunc("POST /api/me/mcp-keys", user(s.createMCPKey))
	mux.HandleFunc("DELETE /api/me/mcp-keys/{name}", user(s.revokeMCPKey))
	if s.box != nil {
		mux.HandleFunc("GET /api/me/totp", user(s.totpStatus))
		mux.HandleFunc("POST /api/me/totp/{action}", user(s.totpSettings))
	}

	mux.HandleFunc("GET /api/users", admin(s.listUsers))
	mux.HandleFunc("POST /api/users", admin(s.createUser))
	mux.HandleFunc("GET /api/users/{id}", admin(s.userDetail))
	mux.HandleFunc("PATCH /api/users/{id}", admin(s.updateUser))
	mux.HandleFunc("POST /api/users/{id}/password", admin(s.resetPassword))
	mux.HandleFunc("DELETE /api/users/{id}", admin(s.deleteUser))

	mux.HandleFunc("GET /api/settings", admin(s.getSettings))
	mux.HandleFunc("PUT /api/settings", admin(s.putSettings))
	mux.HandleFunc("GET /api/server", admin(s.serverStatus))
	mux.HandleFunc("GET /api/server/monitor", admin(s.serverMonitor))
	if s.copyDBToDocker != nil {
		mux.HandleFunc("GET /api/server/postgres-copy", admin(s.pgCopyStatus))
		mux.HandleFunc("POST /api/server/postgres-copy", admin(s.startPGCopy))
	}
	mux.HandleFunc("GET /api/info", user(s.info))
	if s.update != nil {
		mux.HandleFunc("GET /api/update", admin(s.updateStatus))
	}

	mux.HandleFunc("GET /api/activity", user(s.activity))
	mux.HandleFunc("GET /api/activity/search", user(s.activitySearch))

	mux.HandleFunc("POST /api/uploads", user(s.upload))
	mux.HandleFunc("DELETE /api/uploads/{id}", user(s.deleteUpload))

	mux.HandleFunc("GET /api/notifications", user(s.notifications))
	mux.HandleFunc("POST /api/notifications/read", user(s.readNotifications))
	if s.apps != nil {
		s.appRoutes(mux, user)
		s.imageRoutes(mux, user)
		s.registryRoutes(mux, user)
	}
	if s.apps != nil {
		s.hostingRoutes(mux, user, admin)
	}
	if s.telegram != nil {
		s.telegramRoutes(mux, user, admin)
	}
	if s.dbs != nil {
		s.dbRoutes(mux, user, admin)
	}
	if s.dbx != nil {
		mux.HandleFunc("POST /api/dbx", user(s.openDBX))
		mux.HandleFunc("GET /api/dbx", admin(s.dbxStatus))
	}

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Tidak ditemukan")
	})
	panel := sameOrigin(mux)
	if cfg.Static != nil {
		p := newPanel(cfg.Static)
		p.routes(mux)
		panel = p.stamp(panel)
	}
	if s.dbx != nil {
		return s.splitDBX(panel)
	}
	return panel
}

// sameOrigin rejects state-changing requests whose Origin header names another host.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeError(w, http.StatusForbidden, "Origin tidak diizinkan")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

var okBody = struct {
	OK bool `json:"ok"`
}{true}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "Terjadi kesalahan di server")
}

const bodyLimit = 1 << 20

// decode reads a JSON body into v; on failure it writes the error response and returns false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Body harus berupa JSON (application/json)")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, bodyLimit)).Decode(v); err != nil {
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			writeError(w, http.StatusRequestEntityTooLarge, "Data terlalu besar")
		} else {
			writeError(w, http.StatusBadRequest, "JSON tidak valid")
		}
		return false
	}
	return true
}

// pathID parses the {id} path value; it writes 404 and returns false when invalid.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "Pengguna tidak ditemukan")
		return 0, false
	}
	return id, true
}

// clientIP is the address of the client behind the proxies listed in settings.
func (s *server) clientIP(r *http.Request) string {
	settings, err := s.store.Settings(r.Context())
	if err != nil {
		slog.Error("read trusted proxies", "err", err)
	}
	return auth.ClientIP(r, auth.ParseTrusted(settings.TrustedProxies))
}

// record appends an activity entry; a failure is logged but never fails the request.
func (s *server) record(r *http.Request, actor store.User, action, target, detail string) {
	a := store.Activity{
		At: s.now().UnixMilli(), ActorName: actor.Username, Action: action,
		Target: target, Detail: detail, IP: s.clientIP(r),
	}
	if actor.ID != 0 {
		a.ActorID = &actor.ID
	}
	// The action already happened; log it even if the client has hung up.
	if err := s.store.Log(context.WithoutCancel(r.Context()), a); err != nil {
		slog.Error("record activity", "action", action, "err", err)
	}
}

// adminViewEvery is how often viewing the same app's live log is recorded
// per admin: the panel reopens the stream on every tab switch and restart.
const adminViewEvery = 10 * time.Minute

// recordAdminView records an admin reading someone else's app (live log,
// file download) with the target "owner/app". The owner's own reads are not
// recorded; repeated log views within adminViewEvery count once.
func (s *server) recordAdminView(r *http.Request, actor store.User, appID int64, action, detail string) {
	app, owner, err := s.apps.Get(r.Context(), actor, appID)
	if err != nil || app.UserID == actor.ID {
		return
	}
	if action == store.ActLogView {
		key := fmt.Sprintf("%d/%d", actor.ID, appID)
		now := s.now()
		if last, ok := s.views.Load(key); ok && now.Sub(last.(time.Time)) < adminViewEvery {
			return
		}
		s.views.Store(key, now)
	}
	s.record(r, actor, action, apps.Target(actor, owner, app), detail)
}
