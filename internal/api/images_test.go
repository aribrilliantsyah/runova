package api_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"

	"runova/internal/docker"
	"runova/internal/store"
)

const (
	imgDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	imgRepo   = "ghcr.io/kantor/app"
	imgToken  = "s3cr3t-registry-token-xyz"
)

// hookEngine overrides the engine calls a test needs to control.
type hookEngine struct {
	docker.Engine
	distribution func(ctx context.Context, ref string, auth docker.RegistryAuth) (docker.DistributionInfo, error)
	exec         func() (docker.ExecSession, error)
	pull         func(auth docker.RegistryAuth)
}

func (h *hookEngine) PullImageWith(ctx context.Context, ref string, o docker.PullOptions) error {
	if h.pull != nil {
		h.pull(o.Auth)
	}
	return h.Engine.PullImageWith(ctx, ref, o)
}

func (h *hookEngine) Distribution(ctx context.Context, ref string, auth docker.RegistryAuth) (docker.DistributionInfo, error) {
	if h.distribution != nil {
		return h.distribution(ctx, ref, auth)
	}
	return h.Engine.Distribution(ctx, ref, auth)
}

func (h *hookEngine) Exec(ctx context.Context, id, user string, cmd []string) (docker.ExecSession, error) {
	if h.exec != nil {
		return h.exec()
	}
	return h.Engine.Exec(ctx, id, user, cmd)
}

type imageAPI struct {
	*appEnv
	hook *hookEngine
	c    *client
	user store.User
}

// newImageAPI enables the image runtime for ghcr.io/kantor/* and registers one image.
func newImageAPI(t *testing.T) *imageAPI {
	t.Helper()
	e := newAppEnv(t, 0)
	hook := &hookEngine{Engine: e.engine}
	e.svc.Engine = hook
	set, err := e.store.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	set.Runtimes["image"] = true
	set.ImagesAllowlist = []string{"ghcr.io/kantor/*"}
	if err := e.store.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	info := docker.DistributionInfo{Digest: imgDigest, Platforms: []docker.Platform{{OS: "linux", Architecture: "amd64"}}}
	cfg := docker.ImageConfig{User: "10001:10001", ExposedPorts: []string{"8080/tcp"}, Size: 5 << 20}
	e.engine.AddImageConfig(imgRepo+":1", cfg, info)
	e.engine.AddImageConfig(imgRepo+"@"+imgDigest, cfg, info)
	user := e.addUser("budi", "budi-password-1", store.RoleUser)
	return &imageAPI{appEnv: e, hook: hook, c: e.login("budi", "budi-password-1"), user: user}
}

func (c *client) inspect(ref string, cred any) resp {
	c.e.t.Helper()
	body := obj{"ref": ref}
	if cred != nil {
		body["credential_id"] = cred
	}
	return c.do("POST", "/api/images/inspect", body)
}

func (c *client) addCredential(host, token string) (id float64) {
	c.e.t.Helper()
	r := c.do("POST", "/api/registry-credentials", obj{"host": host, "username": "budi", "token": token})
	if r.status != 201 {
		c.e.t.Fatalf("add credential: %d %s", r.status, r.body)
	}
	var b obj
	r.into(c.e.t, &b)
	return b["id"].(float64)
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func captureLogs(t *testing.T) *syncBuf {
	t.Helper()
	buf := &syncBuf{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func TestInspectImageAndCreateApp(t *testing.T) {
	e := newImageAPI(t)
	r := e.c.inspect(imgRepo+":1", nil)
	if r.status != 200 {
		t.Fatalf("inspect = %d %s", r.status, r.body)
	}
	var up uploadResult
	r.into(t, &up)
	if up.ID == "" || up.Report.Kind != "image" || up.Report.Digest != imgDigest || up.AllowedJava == nil {
		t.Fatalf("upload = %+v", up)
	}
	if got := e.engine.CallsWithPrefix("pull " + imgRepo + "@" + imgDigest); len(got) != 1 {
		t.Fatalf("pulls = %v", e.engine.Calls())
	}

	r = e.c.do("POST", "/api/apps", obj{"upload_id": up.ID, "name": "kantor", "memory_mb": 256, "start_cmd": "node custom-server.js"})
	if r.status != 201 {
		t.Fatalf("create = %d %s", r.status, r.body)
	}
	var created struct{ App store.App }
	r.into(t, &created)
	if want := []string{"node", "custom-server.js"}; strings.Join(created.App.StartCmd, "|") != strings.Join(want, "|") {
		t.Fatalf("start cmd = %v", created.App.StartCmd)
	}
	e.c.waitStatus(created.App.ID, "running")
}

func TestInspectImageRefused(t *testing.T) {
	e := newImageAPI(t)
	r := e.c.inspect("docker.io/library/nginx", nil)
	if r.status != 400 || !strings.Contains(r.errMsg(t), "tidak diizinkan") {
		t.Fatalf("outside allowlist = %d %s", r.status, r.body)
	}
	if got := e.engine.CallsWithPrefix("distribution"); len(got) != 0 {
		t.Fatalf("engine called: %v", got)
	}
	if r := e.c.do("POST", "/api/images/inspect", obj{"ref": ""}); r.status != 400 {
		t.Fatalf("empty ref = %d %s", r.status, r.body)
	}
	if r := e.client().do("POST", "/api/images/inspect", obj{"ref": imgRepo}); r.status != 401 {
		t.Fatalf("anonymous = %d", r.status)
	}
}

func TestInspectImageOthersCredential(t *testing.T) {
	e := newImageAPI(t)
	e.addUser("ani", "ani-password-1", store.RoleUser)
	ani := e.login("ani", "ani-password-1")
	id := ani.addCredential("ghcr.io", imgToken)

	if r := e.c.inspect(imgRepo+":1", id); r.status != 404 {
		t.Fatalf("other's credential on inspect = %d %s", r.status, r.body)
	}
	if got := e.engine.CallsWithPrefix("distribution"); len(got) != 0 {
		t.Fatalf("engine called with another user's credential: %v", got)
	}
	// Nor can it be attached to an app, even from an upload of the user's own.
	up := e.c.inspect(imgRepo+":1", nil)
	var u uploadResult
	up.into(t, &u)
	r := e.c.do("POST", "/api/apps", obj{"upload_id": u.ID, "name": "kantor", "memory_mb": 256, "registry_credential_id": id})
	if r.status != 400 || strings.Contains(string(r.body), imgToken) {
		t.Fatalf("create with other's credential = %d %s", r.status, r.body)
	}
	// Nor can she delete or see his.
	own := e.c.addCredential("ghcr.io", imgToken)
	if r := ani.do("DELETE", "/api/registry-credentials/"+strconv.Itoa(int(own)), nil); r.status != 404 {
		t.Fatalf("delete other's credential = %d", r.status)
	}
}

func TestInspectImageUsesPendingLimit(t *testing.T) {
	e := newImageAPI(t)
	set, _ := e.store.Settings(context.Background())
	set.MaxPendingUploads = 1
	if err := e.store.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	// An image upload is replaced by the next inspect, so it never blocks itself.
	for i := 0; i < 2; i++ {
		if r := e.c.inspect(imgRepo+":1", nil); r.status != 200 {
			t.Fatalf("inspect %d = %d %s", i, r.status, r.body)
		}
	}
	if n, _ := e.store.CountUploads(context.Background(), e.user.ID); n != 1 {
		t.Fatalf("uploads = %d, want 1", n)
	}
	// Another kind of upload fills the limit: an inspect would be the second one.
	if r := e.c.upload("a.bin", staticELF()); r.status != 409 {
		t.Fatalf("upload past the limit = %d %s", r.status, r.body)
	}
	ups, _ := e.store.ImageUploads(context.Background(), e.user.ID)
	if len(ups) != 1 {
		t.Fatalf("image uploads = %d", len(ups))
	}
	if err := e.store.DeleteUpload(context.Background(), ups[0].ID); err != nil {
		t.Fatal(err)
	}
	if r := e.c.upload("a.bin", staticELF()); r.status != 201 {
		t.Fatalf("upload = %d %s", r.status, r.body)
	}
	r := e.c.inspect(imgRepo+":1", nil)
	if r.status != 409 || !strings.Contains(r.errMsg(t), "Hapus unggahan lama") {
		t.Fatalf("inspect past the limit = %d %s", r.status, r.body)
	}
	if got := e.engine.CallsWithPrefix("distribution"); len(got) != 2 {
		t.Fatalf("a refused inspect reached the registry: %v", got)
	}
}

func TestInspectImageOnePerUser(t *testing.T) {
	e := newImageAPI(t)
	var once sync.Once
	entered, release := make(chan struct{}), make(chan struct{})
	e.hook.distribution = func(ctx context.Context, ref string, a docker.RegistryAuth) (docker.DistributionInfo, error) {
		once.Do(func() { close(entered) })
		<-release
		return e.engine.Distribution(ctx, ref, a)
	}
	first := make(chan resp, 1)
	go func() { first <- e.c.inspect(imgRepo+":1", nil) }()
	<-entered

	if r := e.c.inspect(imgRepo+":1", nil); r.status != 409 {
		t.Fatalf("second inspect = %d %s", r.status, r.body)
	}
	r := e.c.do("GET", "/api/images/inspect/progress", nil)
	var p struct {
		Active      bool
		Done, Total int64
	}
	r.into(t, &p)
	if r.status != 200 || !p.Active {
		t.Fatalf("progress = %d %s", r.status, r.body)
	}
	close(release)
	if got := <-first; got.status != 200 {
		t.Fatalf("first inspect = %d %s", got.status, got.body)
	}
	r = e.c.do("GET", "/api/images/inspect/progress", nil)
	r.into(t, &p)
	if p.Active {
		t.Fatalf("progress after the check = %s", r.body)
	}
	if r := e.c.inspect(imgRepo+":1", nil); r.status != 200 {
		t.Fatalf("inspect after the first finished = %d %s", r.status, r.body)
	}
}

func TestInspectImageNeverLeaksToken(t *testing.T) {
	e := newImageAPI(t)
	logs := captureLogs(t)
	id := e.c.addCredential("ghcr.io", imgToken)

	for name, mk := range map[string]func(docker.RegistryAuth) error{
		"unauthorized": func(a docker.RegistryAuth) error {
			return errors.New("unauthorized: bad login " + a.Password + " header " + a.Header())
		},
		"unknown": func(a docker.RegistryAuth) error {
			return errors.New("weird registry failure for " + a.Password + " / " + a.Header())
		},
	} {
		e.hook.distribution = func(_ context.Context, _ string, a docker.RegistryAuth) (docker.DistributionInfo, error) {
			if a.Password != imgToken {
				t.Errorf("%s: the credential did not reach the engine: %+v", name, a)
			}
			return docker.DistributionInfo{}, mk(a)
		}
		r := e.c.inspect(imgRepo+":1", id)
		if r.status < 400 || strings.Contains(string(r.body), imgToken) {
			t.Fatalf("%s: %d %s", name, r.status, r.body)
		}
	}
	for _, path := range []string{"/api/registry-credentials", "/api/activity", "/api/apps"} {
		if r := e.c.do("GET", path, nil); strings.Contains(string(r.body), imgToken) {
			t.Fatalf("%s leaks the token: %s", path, r.body)
		}
	}
	if strings.Contains(logs.String(), imgToken) {
		t.Fatalf("the log has the token: %s", logs.String())
	}
}

func TestServerStatusImages(t *testing.T) {
	e := newImageAPI(t)
	admin := e.login("admin", adminPassword)
	var up uploadResult
	e.c.inspect(imgRepo+":1", nil).into(t, &up)
	r := e.c.do("POST", "/api/apps", obj{"upload_id": up.ID, "name": "kantor", "memory_mb": 256})
	var created struct{ App store.App }
	r.into(t, &created)
	e.c.waitStatus(created.App.ID, "running")
	e.deploys.Wait()

	r = admin.do("GET", "/api/server", nil)
	var s struct {
		Allowlist []string `json:"images_allowlist"`
		MaxMB     int      `json:"image_max_mb"`
		Bytes     int64    `json:"images_bytes"`
	}
	r.into(t, &s)
	if r.status != 200 || len(s.Allowlist) != 1 || s.Allowlist[0] != "ghcr.io/kantor/*" || s.MaxMB != 2048 || s.Bytes != 5<<20 {
		t.Fatalf("server = %d %s", r.status, r.body)
	}
	if r := e.c.do("GET", "/api/server", nil); r.status != 403 {
		t.Fatalf("user on /api/server = %d", r.status)
	}
}

func TestTerminalImageApp(t *testing.T) {
	e := newImageAPI(t)
	var up uploadResult
	e.c.inspect(imgRepo+":1", nil).into(t, &up)
	var created struct{ App store.App }
	e.c.do("POST", "/api/apps", obj{"upload_id": up.ID, "name": "kantor", "memory_mb": 256}).into(t, &created)
	e.c.waitStatus(created.App.ID, "running")
	e.deploys.Wait()

	// A terminal opens for an image app, like for a JAR.
	conn, _, err := e.c.dialWS(appPath(created.App.ID, "/terminal"))
	if err != nil {
		t.Fatalf("image app terminal: %v", err)
	}
	conn.CloseNow()

	e.hook.exec = func() (docker.ExecSession, error) {
		return nil, &docker.Error{Status: 400, Message: `OCI runtime exec failed: exec: "/bin/sh": stat /bin/sh: no such file or directory`}
	}
	_, resp, err := e.c.dialWS(appPath(created.App.ID, "/terminal"))
	if err == nil || resp == nil || resp.StatusCode != 409 {
		t.Fatalf("shell-less image: err=%v resp=%v", err, resp)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Image ini tidak punya shell") || strings.Contains(string(body), "OCI") {
		t.Fatalf("body = %s", body)
	}
}
