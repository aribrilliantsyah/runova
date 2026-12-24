package apps_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"runova/internal/artifact"
	"runova/internal/docker"
	"runova/internal/docker/dockertest"
	"runova/internal/store"
)

// pullSpy wraps the fake engine to see what a pull was asked for and to make
// it slow or fail in ways the fake cannot.
type pullSpy struct {
	*dockertest.Fake
	opts docker.PullOptions
	hook func(ctx context.Context) error
}

func (p *pullSpy) PullImageWith(ctx context.Context, ref string, opt docker.PullOptions) error {
	p.opts = opt
	if p.hook != nil {
		if err := p.hook(ctx); err != nil {
			return err
		}
	}
	return p.Fake.PullImageWith(ctx, ref, opt)
}

const (
	digA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var amd64 = []docker.Platform{{OS: "linux", Architecture: "amd64"}}

type imageEnv struct {
	*testEnv
	spy  *pullSpy
	user store.User
}

func newImageEnv(t *testing.T, allow ...string) *imageEnv {
	t.Helper()
	e := newTestEnv(t)
	spy := &pullSpy{Fake: e.engine}
	e.svc.Engine = spy
	set, err := e.store.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	set.Runtimes["image"] = true
	set.ImagesAllowlist = allow
	if err := e.store.SetSettings(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	return &imageEnv{testEnv: e, spy: spy, user: e.addUser("budi", store.RoleUser, roomyQuota)}
}

// register makes the registry know repo:tag as digest, for Distribution (by tag) and the engine (pinned).
func (e *imageEnv) register(repo, tag, digest string, platforms []docker.Platform, cfg docker.ImageConfig) string {
	info := docker.DistributionInfo{Digest: digest, Platforms: platforms}
	e.engine.AddImageConfig(repo+":"+tag, cfg, info)
	pinned := repo + "@" + digest
	e.engine.AddImageConfig(pinned, cfg, info)
	return pinned
}

func (e *imageEnv) imageUploads() []store.Upload {
	e.t.Helper()
	ups, err := e.store.ImageUploads(context.Background(), e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return ups
}

func (e *imageEnv) credential(host, token string) int64 {
	e.t.Helper()
	enc, err := e.svc.Box.Seal([]byte(token))
	if err != nil {
		e.t.Fatal(err)
	}
	c, err := e.store.CreateRegistryCredential(context.Background(), store.RegistryCredential{
		UserID: e.user.ID, Host: host, Username: "budi", TokenEnc: enc, CreatedAt: 1})
	if err != nil {
		e.t.Fatal(err)
	}
	return c.ID
}

var nineguardCfg = docker.ImageConfig{User: "10001:10001", ExposedPorts: []string{"8080/tcp"}, Size: 5 << 20}

func TestInspectImageSuccess(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	pinned := e.register("ghcr.io/kantor/app", "v1", digA, amd64, nineguardCfg)
	var done, total int64
	up, err := e.svc.InspectImage(context.Background(), e.user, " ghcr.io/kantor/app:v1 ", nil, func(d, t int64) { done, total = d, t })
	if err != nil {
		t.Fatal(err)
	}
	if up.Report.Kind != artifact.KindImage || up.Report.Digest != digA || up.Report.ImageRef != "ghcr.io/kantor/app:v1" || up.ArtifactPath != "" || up.UserID != e.user.ID {
		t.Fatalf("upload = %+v", up)
	}
	if got := e.imageUploads(); len(got) != 1 || got[0].ID != up.ID {
		t.Fatalf("stored uploads = %+v", got)
	}
	if !slices.Contains(e.engine.Calls(), "pull "+pinned) {
		t.Fatalf("calls = %v", e.engine.Calls())
	}
	if e.spy.opts.Platform != "linux/amd64" || e.spy.opts.MaxBytes != 2048<<20 || e.spy.opts.Progress == nil {
		t.Fatalf("pull options = %+v", e.spy.opts)
	}
	e.spy.opts.Progress(3, 9)
	if done != 3 || total != 9 {
		t.Fatalf("progress not forwarded: %d/%d", done, total)
	}
}

func TestInspectImageRefusedBeforeEngine(t *testing.T) {
	cases := map[string]struct {
		runtime bool
		allow   []string
		ref     string
		want    string
	}{
		"runtime off":   {false, []string{"ghcr.io/kantor/*"}, "ghcr.io/kantor/app:v1", "Deploy image belum dinyalakan admin"},
		"empty list":    {true, nil, "ghcr.io/kantor/app:v1", "Image ini tidak diizinkan di server ini"},
		"outside list":  {true, []string{"ghcr.io/kantor/*"}, "ghcr.io/kantor/a/b:v1", "Image ini tidak diizinkan di server ini. Yang diizinkan: ghcr.io/kantor/*"},
		"malformed ref": {true, []string{"ghcr.io/kantor/*"}, "https://ghcr.io/kantor/app", "Referensi image"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := newImageEnv(t, c.allow...)
			set, _ := e.store.Settings(context.Background())
			set.Runtimes["image"] = c.runtime
			if err := e.store.SetSettings(context.Background(), set); err != nil {
				t.Fatal(err)
			}
			_, err := e.svc.InspectImage(context.Background(), e.user, c.ref, nil, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if calls := e.engine.Calls(); len(calls) != 0 {
				t.Fatalf("engine was called: %v", calls)
			}
		})
	}
}

func TestInspectImagePlatform(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	e.register("ghcr.io/kantor/app", "v1", digA, []docker.Platform{{OS: "linux", Architecture: "arm64"}}, nineguardCfg)
	_, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Image ini tidak tersedia untuk linux/amd64. Tersedia: linux/arm64") {
		t.Fatalf("err = %v", err)
	}
	if got := e.engine.CallsWithPrefix("pull"); len(got) != 0 {
		t.Fatalf("pulled anyway: %v", got)
	}
	if len(e.imageUploads()) != 0 {
		t.Fatal("upload stored")
	}
}

// The engine reports no platforms for a plain OCI manifest: the pulled image decides.
func TestInspectImagePlatformUnknown(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	good, bad := nineguardCfg, nineguardCfg
	good.Platform = docker.Platform{OS: "linux", Architecture: "amd64"}
	bad.Platform = docker.Platform{OS: "linux", Architecture: "arm64"}
	e.register("ghcr.io/kantor/good", "v1", digA, nil, good)
	pinned := e.register("ghcr.io/kantor/bad", "v1", digB, nil, bad)
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/good:v1", nil, nil); err != nil {
		t.Fatalf("amd64 image refused: %v", err)
	}
	_, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/bad:v1", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "tidak tersedia untuk linux/amd64. Tersedia: linux/arm64") {
		t.Fatalf("err = %v", err)
	}
	if !slices.Contains(e.engine.Removed(), pinned) {
		t.Fatalf("refused image kept: %v", e.engine.Removed())
	}
	if got := e.imageUploads(); len(got) != 1 {
		t.Fatalf("uploads = %+v", got)
	}
}

// firstImage leaves the user with an older image upload that must survive a failed inspect.
func firstImage(t *testing.T, e *imageEnv) (store.Upload, string) {
	t.Helper()
	pinned := e.register("ghcr.io/kantor/old", "v1", digA, amd64, nineguardCfg)
	old, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/old:v1", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.register("ghcr.io/kantor/new", "v2", digB, amd64, nineguardCfg)
	return old, pinned
}

func requireOldKept(t *testing.T, e *imageEnv, old store.Upload, oldPinned string) {
	t.Helper()
	got := e.imageUploads()
	if len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("uploads after failure = %+v, want only %s", got, old.ID)
	}
	if len(e.engine.Removed()) != 0 {
		t.Fatalf("removed images: %v (old %s must stay)", e.engine.Removed(), oldPinned)
	}
}

func TestInspectImageTooLargeKeepsOldUpload(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	old, oldPinned := firstImage(t, e)
	e.engine.PullErr = fmt.Errorf("pull: %w", docker.ErrImageTooLarge)
	_, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/new:v2", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Image melebihi batas 2048 MB") {
		t.Fatalf("err = %v", err)
	}
	requireOldKept(t, e, old, oldPinned)
}

func TestInspectImageCancelledKeepsOldUpload(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	old, oldPinned := firstImage(t, e)
	ctx, cancel := context.WithCancel(context.Background())
	e.spy.hook = func(ctx context.Context) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	_, err := e.svc.InspectImage(ctx, e.user, "ghcr.io/kantor/new:v2", nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	requireOldKept(t, e, old, oldPinned)
}

func TestInspectImageTimeoutKeepsOldUpload(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	old, oldPinned := firstImage(t, e)
	e.svc.ImagePullTimeout = 20 * time.Millisecond
	e.spy.hook = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	_, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/new:v2", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "melewati batas waktu") {
		t.Fatalf("err = %v", err)
	}
	requireOldKept(t, e, old, oldPinned)
}

func TestInspectImageSecondReplacesFirst(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	old, oldPinned := firstImage(t, e)
	up, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/new:v2", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.imageUploads(); len(got) != 1 || got[0].ID != up.ID || got[0].ID == old.ID {
		t.Fatalf("uploads = %+v", got)
	}
	if !slices.Equal(e.engine.Removed(), []string{oldPinned}) {
		t.Fatalf("removed = %v, want [%s]", e.engine.Removed(), oldPinned)
	}
}

func TestInspectImageSameDigestIsNotRemoved(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	e.register("ghcr.io/kantor/app", "v1", digA, amd64, nineguardCfg)
	e.register("ghcr.io/kantor/app", "latest", digA, amd64, nineguardCfg)
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:latest", nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.engine.Removed()) != 0 || len(e.imageUploads()) != 1 {
		t.Fatalf("removed %v, uploads %d", e.engine.Removed(), len(e.imageUploads()))
	}
}

// Review Focus 3: whatever a registry or the engine says, the token stays out
// of the error, the log and the stored upload.
func TestInspectImageErrorHasNoToken(t *testing.T) {
	const token = "ghp_SuperSecretToken123"
	e := newImageEnv(t, "ghcr.io/kantor/*")
	e.register("ghcr.io/kantor/app", "v1", digA, amd64, nineguardCfg)
	id := e.credential("ghcr.io", token)
	header := docker.RegistryAuth{Username: "budi", Password: token, ServerAddress: "ghcr.io"}.Header()

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	errs := map[string]error{
		"unauthorized":       &docker.Error{Status: 401, Message: "unauthorized: authentication required, X-Registry-Auth " + header + " password " + token},
		"plain unauthorized": errors.New("Head \"https://ghcr.io/v2/kantor/app/manifests/v1\": unauthorized: " + token),
		// What the engine answers (as a 500) when a registry with a basic login gets none.
		"no basic auth": &docker.Error{Status: 500, Message: "Head \"https://ghcr.io/v2/kantor/app/manifests/v1\": no basic auth credentials"},
		"unexpected":    errors.New("boom while using " + header + " and " + token),
	}
	for name, perr := range errs {
		t.Run(name, func(t *testing.T) {
			e.engine.PullErr = perr
			_, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", &id, nil)
			if err == nil {
				t.Fatal("want error")
			}
			if s := fmt.Sprintf("%v %+v", err, err); strings.Contains(s, token) || strings.Contains(s, header) {
				t.Fatalf("error leaks credentials: %s", s)
			}
			if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), header) {
				t.Fatalf("log leaks credentials: %s", logs.String())
			}
		})
	}
	for _, name := range []string{"unauthorized", "no basic auth"} {
		e.engine.PullErr = errs[name]
		if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", &id, nil); err == nil || !strings.Contains(err.Error(), "Image tidak ditemukan atau butuh login registry") {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if len(e.imageUploads()) != 0 {
		t.Fatal("upload stored after failure")
	}
}

func TestInspectImageAuthIsSentAndBoundToHost(t *testing.T) {
	e := newImageEnv(t, "ghcr.io/kantor/*")
	e.register("ghcr.io/kantor/app", "v1", digA, amd64, nineguardCfg)
	id := e.credential("ghcr.io", "tok")
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", &id, nil); err != nil {
		t.Fatal(err)
	}
	if a := e.spy.opts.Auth; a.Username != "budi" || a.Password != "tok" || a.ServerAddress != "ghcr.io" {
		t.Fatalf("auth = %+v", a)
	}
	other := e.credential("quay.io", "other")
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", &other, nil); err == nil || !strings.Contains(err.Error(), "Kredensial") {
		t.Fatalf("a credential for another registry must be refused, got %v", err)
	}
	missing := int64(9999)
	if _, err := e.svc.InspectImage(context.Background(), e.user, "ghcr.io/kantor/app:v1", &missing, nil); err == nil || !strings.Contains(err.Error(), "Kredensial") {
		t.Fatalf("err = %v", err)
	}
}
