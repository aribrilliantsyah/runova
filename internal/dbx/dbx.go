// Package dbx runs DBX (github.com/t8y2/dbx), a web database client, once per
// user and on demand: a locked down container on its own internal network,
// already connected to the user's databases with the user's own role.
package dbx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"runova/internal/docker"
	"runova/internal/store"
)

const (
	// Image is DBX 0.6.84. A new version needs its routes checked first.
	Image = "t8y2/dbx@sha256:3672e69af693237a705b876916677a6d5409f6e4bd0cf8e6625f275d9f560031"
	// Label marks DBX containers with the owner's id. They do not carry
	// "runova.app", so the app reconciler leaves them alone.
	Label = "runova.dbx"
	// MaxInstances run at the same time, outside the users' memory quotas.
	MaxInstances = 3
	// PathPrefix is followed by the instance's code in every DBX address.
	PathPrefix = "/dbx/"

	memoryBytes  = 256 << 20
	tmpfsOptions = "rw,noexec,nosuid,nodev,size=64m"
	port         = 4224
	idleLimit    = 15 * time.Minute
	ageLimit     = 8 * time.Hour
	startLimit   = 30 * time.Second
	uidBase      = 100000
)

var (
	// ErrFull means MaxInstances other users have DBX open.
	ErrFull = errors.New("DBX sedang dipakai penuh. Coba lagi beberapa menit lagi.")
	// ErrNoDatabase means there is nothing to open.
	ErrNoDatabase = errors.New("Belum ada database. Buat database dulu.")
	// ErrNoImage means the image is not on the server yet.
	ErrNoImage = errors.New("DBX belum siap di server ini. Hubungi admin.")
)

// Databases is what DBX needs from the database service; *dbs.Service implements it.
type Databases interface {
	Login(ctx context.Context, u store.User) (role, password string, names []string, err error)
	Port() int
}

// Service owns the running instances. Engine and DBs are required.
type Service struct {
	Engine docker.Engine
	DBs    Databases
	Now    func() time.Time
	// Address overrides where an instance listens (host:port), for tests.
	Address func(slot int) string

	// ponytail: one lock for every start and stop. A start takes about a
	// second and at most MaxInstances run; use a lock per user if that changes.
	lifecycle sync.Mutex
	pullMu    sync.Mutex // guards pull
	pull      Pull
	mu        sync.RWMutex // guards slots
	slots     [MaxInstances]*Instance
}

// Instance is one user's running DBX.
type Instance struct {
	UserID int64
	// Code selects the instance in the address. It is not a secret that
	// protects it: every request also needs the owner's session.
	Code string
	// Upstream is the http address of the container.
	Upstream *url.URL

	slot     int
	password string
	started  time.Time

	mu       sync.Mutex
	cookie   string
	active   int
	lastUsed time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func containerName(slot int) string { return "runova-dbx-" + strconv.Itoa(slot) }

// Each slot has a fixed /28 in 172.30.255.0/24, which no user network takes
// (store.NetIndex ends at 254) and pg_hba already covers.
func slotNet(slot int) (subnet, gateway, ip string) {
	base := slot * 16
	at := func(n int) string { return "172.30.255." + strconv.Itoa(base+n) }
	return at(0) + "/28", at(1), at(2)
}

// Open returns the user's instance with its connection matching their current
// databases, starting it when needed.
func (s *Service) Open(ctx context.Context, u store.User) (*Instance, error) {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()

	role, password, names, err := s.DBs.Login(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, ErrNoDatabase
	}
	if in := s.Of(u.ID); in != nil {
		if err := s.connect(ctx, in, role, password, names); err == nil {
			in.touch(s.now())
			return in, nil
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// It died or lost its state; its data is disposable, so start over.
		if err := s.remove(ctx, in); err != nil {
			return nil, err
		}
	}
	return s.start(ctx, u, role, password, names)
}

func (s *Service) start(ctx context.Context, u store.User, role, password string, names []string) (_ *Instance, err error) {
	slot := s.freeSlot()
	if slot < 0 {
		return nil, ErrFull
	}
	if ok, err := s.Engine.ImageExists(ctx, Image); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNoImage
	}
	subnet, _, ip := slotNet(slot)
	name := containerName(slot)
	addr := ip + ":" + strconv.Itoa(port)
	if s.Address != nil {
		addr = s.Address(slot)
	}
	now := s.now()
	in := &Instance{
		UserID: u.ID, Code: token(), Upstream: &url.URL{Scheme: "http", Host: addr},
		slot: slot, password: token(), started: now, lastUsed: now,
	}
	if err := s.Engine.EnsureInternalNetwork(ctx, name, subnet); err != nil {
		return nil, err
	}
	// Whatever an earlier failure left under this name.
	if err := s.Engine.RemoveContainer(ctx, name); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			if rerr := s.Engine.RemoveContainer(context.WithoutCancel(ctx), name); rerr != nil {
				slog.Error("remove failed dbx container", "container", name, "err", rerr)
			}
		}
	}()
	uid := strconv.FormatInt(uidBase+u.ID, 10)
	owned := tmpfsOptions + ",mode=0700,uid=" + uid + ",gid=" + uid
	id, err := s.Engine.CreateContainer(ctx, name, docker.ContainerSpec{
		Image: Image, User: uid + ":" + uid, ReadOnly: true, MemoryBytes: memoryBytes,
		Labels:  map[string]string{Label: strconv.FormatInt(u.ID, 10)},
		Network: name, IP: ip,
		Tmpfs: map[string]string{"/app/data": owned, "/tmp": owned},
		Env: []string{
			"HOME=/tmp", "DBX_BACKUP_ROOT=/app/data/backups",
			"DBX_PASSWORD=" + in.password, "DBX_PUBLIC_BASE_PATH=" + strings.TrimSuffix(in.Path(), "/"),
		},
	})
	if err != nil {
		return nil, err
	}
	if err := s.Engine.StartContainer(ctx, id); err != nil {
		return nil, err
	}
	if err := s.waitReady(ctx, in); err != nil {
		return nil, err
	}
	if err := s.connect(ctx, in, role, password, names); err != nil {
		return nil, err
	}
	in.touch(s.now())
	s.mu.Lock()
	s.slots[slot] = in
	s.mu.Unlock()
	return in, nil
}

// Of returns the user's running instance, or nil.
func (s *Service) Of(userID int64) *Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, in := range s.slots {
		if in != nil && in.UserID == userID {
			return in
		}
	}
	return nil
}

func (s *Service) freeSlot() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i, in := range s.slots {
		if in == nil {
			return i
		}
	}
	return -1
}

// Pull is the state of the image download.
type Pull struct {
	Active bool   `json:"active"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error"`
}

func (s *Service) setPull(f func(*Pull)) {
	s.pullMu.Lock()
	defer s.pullMu.Unlock()
	f(&s.pull)
}

// Prepare downloads the image unless the server has it or a download runs.
func (s *Service) Prepare(ctx context.Context) {
	busy := false
	s.setPull(func(p *Pull) {
		if busy = p.Active; !busy {
			*p = Pull{Active: true}
		}
	})
	if busy {
		return
	}
	ok, err := s.Engine.ImageExists(ctx, Image)
	if err == nil && !ok {
		err = s.Engine.PullImageWith(ctx, Image, docker.PullOptions{Progress: func(done, total int64) {
			s.setPull(func(p *Pull) { p.Done, p.Total = done, total })
		}})
	}
	s.setPull(func(p *Pull) {
		p.Active = false
		if err != nil {
			p.Error = "Image DBX gagal diunduh: " + err.Error()
		}
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("pull dbx image", "err", err)
	}
}

// Ready reports whether the image is on the server, and its download.
func (s *Service) Ready(ctx context.Context) (bool, Pull, error) {
	s.pullMu.Lock()
	p := s.pull
	s.pullMu.Unlock()
	ok, err := s.Engine.ImageExists(ctx, Image)
	return ok, p, err
}

// Find returns the instance with this code when it belongs to the user, else nil.
func (s *Service) Find(userID int64, code string) *Instance {
	if in := s.Of(userID); in != nil && in.Code == code {
		return in
	}
	return nil
}

// remove deletes the container, and forgets the instance once it is gone. The
// caller holds lifecycle.
func (s *Service) remove(ctx context.Context, in *Instance) error {
	if err := s.Engine.RemoveContainer(context.WithoutCancel(ctx), containerName(in.slot)); err != nil {
		return err
	}
	s.mu.Lock()
	s.slots[in.slot] = nil
	s.mu.Unlock()
	return nil
}

// removeWhere removes the instances that match and reports every failure.
func (s *Service) removeWhere(ctx context.Context, match func(*Instance) bool) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	s.mu.RLock()
	slots := s.slots
	s.mu.RUnlock()
	var errs []error
	for _, in := range slots {
		if in != nil && match(in) {
			errs = append(errs, s.remove(ctx, in))
		}
	}
	return errors.Join(errs...)
}

// StopUser removes the user's instance, if any.
func (s *Service) StopUser(ctx context.Context, userID int64) error {
	return s.removeWhere(ctx, func(in *Instance) bool { return in.UserID == userID })
}

// StopAll removes every instance.
func (s *Service) StopAll(ctx context.Context) error {
	return s.removeWhere(ctx, func(*Instance) bool { return true })
}

// StopIdle removes the instances nobody uses and those that ran too long.
func (s *Service) StopIdle(ctx context.Context) error {
	now := s.now()
	return s.removeWhere(ctx, func(in *Instance) bool { return in.expired(now) })
}

// Clean removes containers of an earlier Runova process: their codes and
// passwords were only in its memory.
func (s *Service) Clean(ctx context.Context) error {
	s.lifecycle.Lock()
	defer s.lifecycle.Unlock()
	list, err := s.Engine.ListContainers(ctx, map[string]string{Label: ""})
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		errs = append(errs, s.Engine.RemoveContainer(ctx, c.ID))
	}
	return errors.Join(errs...)
}

// Run stops idle instances every minute until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.StopIdle(ctx); err != nil && ctx.Err() == nil {
				slog.Error("stop idle dbx", "err", err)
			}
		}
	}
}

// Path is the address of the instance below its host, with a trailing slash.
func (in *Instance) Path() string { return PathPrefix + in.Code + "/" }

// Cookie is the DBX session Runova holds for the user; it never reaches the browser.
func (in *Instance) Cookie() string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.cookie
}

// Use counts a request as activity until the returned function is called.
func (in *Instance) Use(now func() time.Time) (done func()) {
	in.mu.Lock()
	in.active++
	in.lastUsed = now()
	in.mu.Unlock()
	return sync.OnceFunc(func() {
		in.mu.Lock()
		in.active--
		in.lastUsed = now()
		in.mu.Unlock()
	})
}

func (in *Instance) touch(now time.Time) {
	in.mu.Lock()
	in.lastUsed = now
	in.mu.Unlock()
}

func (in *Instance) expired(now time.Time) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return now.Sub(in.started) >= ageLimit || in.active == 0 && now.Sub(in.lastUsed) >= idleLimit
}

func token() string {
	b := make([]byte, 16)
	rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

var client = &http.Client{
	Timeout: 10 * time.Second,
	// Never through HTTP_PROXY: these are containers on this server.
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// call sends one request to DBX's API. Errors name only the path and status:
// bodies may hold the database password.
func (in *Instance) call(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, in.Upstream.String()+in.Path()+"api/"+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c := in.Cookie(); c != "" {
		req.Header.Set("Cookie", c)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("dbx %s: %w", path, err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dbx %s: status %d", path, resp.StatusCode)
	}
	return resp, nil
}

func (s *Service) waitReady(ctx context.Context, in *Instance) error {
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	for {
		_, err := in.call(ctx, http.MethodGet, "auth/check", nil)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dbx did not start: %w", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// connect logs in to DBX and stores the user's one connection, which shows all their databases.
func (s *Service) connect(ctx context.Context, in *Instance, role, password string, names []string) error {
	resp, err := in.call(ctx, http.MethodPost, "auth/login", map[string]string{"password": in.password})
	if err != nil {
		return err
	}
	cookie := ""
	for _, c := range resp.Cookies() {
		if c.Name == "dbx_session" {
			cookie = c.Name + "=" + c.Value
		}
	}
	if cookie == "" {
		return errors.New("dbx auth/login: no session")
	}
	in.mu.Lock()
	in.cookie = cookie
	in.mu.Unlock()

	_, gateway, _ := slotNet(in.slot)
	_, err = in.call(ctx, http.MethodPost, "connection/save", map[string]any{"configs": []map[string]any{{
		"id": "runova", "name": "Runova", "db_type": "postgres", "host": gateway, "port": s.DBs.Port(),
		"username": role, "password": password, "database": names[0], "save_password": true,
		// Only what the sidebar shows; the role decides what can be opened.
		"visible_databases": names,
		// Hand the role's connections back to the user's apps.
		"idle_disconnect_secs": 60,
	}}})
	return err
}
