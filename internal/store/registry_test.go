package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"runova/internal/artifact"
	"runova/internal/store"
)

func newCred(t *testing.T, s *store.Store, u store.User, host string) store.RegistryCredential {
	t.Helper()
	c, err := s.CreateRegistryCredential(context.Background(), store.RegistryCredential{
		UserID: u.ID, Host: host, Username: "budi", TokenEnc: "sealed-token", CreatedAt: 5,
	})
	if err != nil {
		t.Fatalf("CreateRegistryCredential: %v", err)
	}
	return c
}

func TestRegistryCredentialJSONHasNoToken(t *testing.T) {
	raw, err := json.Marshal(store.RegistryCredential{ID: 1, Host: "ghcr.io", Username: "budi", TokenEnc: "sealed-token-xyz"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sealed-token-xyz") || strings.Contains(strings.ToLower(string(raw)), "token") {
		t.Fatalf("credential JSON leaks the token: %s", raw)
	}
}

func TestRegistryCredentialOwnershipAndUnique(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a := mustUser(t, s, "andi", store.RoleUser)
	b := mustUser(t, s, "budi", store.RoleUser)
	c := newCred(t, s, a, "ghcr.io")
	_, err := s.CreateRegistryCredential(ctx, store.RegistryCredential{UserID: a.ID, Host: "ghcr.io", Username: "x", TokenEnc: "y"})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("same user and host: %v, want ErrConflict", err)
	}
	newCred(t, s, b, "ghcr.io")
	got, err := s.RegistryCredential(ctx, c.ID, a.ID)
	if err != nil || got.TokenEnc != "sealed-token" || got.Host != "ghcr.io" {
		t.Fatalf("RegistryCredential = %+v, %v", got, err)
	}
	if _, err := s.RegistryCredential(ctx, c.ID, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another user's credential: %v, want ErrNotFound", err)
	}
	if list, err := s.RegistryCredentials(ctx, a.ID); err != nil || len(list) != 1 {
		t.Fatalf("RegistryCredentials = %v, %v", list, err)
	}
	if err := s.DeleteRegistryCredential(ctx, c.ID, b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete by another user: %v, want ErrNotFound", err)
	}
}

func TestDeleteCredentialInUse(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u := mustUser(t, s, "andi", store.RoleUser)
	c := newCred(t, s, u, "ghcr.io")
	app, err := s.CreateApp(ctx, store.App{
		UserID: u.ID, Name: "nineguard", Kind: artifact.Kind("image"), InternalPort: 8080, IPPort: 20000, MemoryMB: 128,
		Status: store.AppStopped, DeployMode: "stopstart", RegistryCredentialID: &c.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.DeleteRegistryCredential(ctx, c.ID, u.ID)
	if err == nil || !strings.Contains(err.Error(), "nineguard") {
		t.Fatalf("delete in use: %v, want an error naming the app", err)
	}
	if names, _ := s.AppsUsingCredential(ctx, c.ID); len(names) != 1 || names[0] != "nineguard" {
		t.Fatalf("AppsUsingCredential = %v", names)
	}
	if err := s.DeleteApp(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRegistryCredential(ctx, c.ID, u.ID); err != nil {
		t.Fatalf("delete unused: %v", err)
	}
	if _, err := s.RegistryCredential(ctx, c.ID, u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete: %v, want ErrNotFound", err)
	}
}

func TestImageDeploymentRoundTrip(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u := mustUser(t, s, "andi", store.RoleUser)
	c := newCred(t, s, u, "ghcr.io")
	app, err := s.CreateApp(ctx, store.App{
		UserID: u.ID, Name: "router", Kind: artifact.Kind("image"), InternalPort: 20128, IPPort: 20000, MemoryMB: 128,
		Status: store.AppStopped, DeployMode: "stopstart", StartCmd: []string{"node", "custom-server.js"}, RegistryCredentialID: &c.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.App(ctx, app.ID)
	if err != nil || fmt.Sprint(got.StartCmd) != "[node custom-server.js]" || got.RegistryCredentialID == nil || *got.RegistryCredentialID != c.ID {
		t.Fatalf("App = %+v, %v", got, err)
	}
	d, err := s.CreateDeployment(ctx, store.Deployment{
		AppID: app.ID, SHA256: "sha256:aa", Status: store.DeployPending, CreatedAt: 1,
		ImageRef: "ghcr.io/x/router:1", ImageDigest: "sha256:aa", StartCmd: []string{"node", "custom-server.js"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gd, err := s.Deployment(ctx, d.ID)
	if err != nil || gd.ImageRef != "ghcr.io/x/router:1" || gd.ImageDigest != "sha256:aa" || fmt.Sprint(gd.StartCmd) != "[node custom-server.js]" {
		t.Fatalf("Deployment = %+v, %v", gd, err)
	}
	// An artifact deployment keeps a nil-safe, empty StartCmd.
	plain := newDeployment(t, s, newApp(t, s, u, "plain", 20001, 128))
	if g, _ := s.Deployment(ctx, plain.ID); len(g.StartCmd) != 0 {
		t.Fatalf("StartCmd of a plain deployment = %v", g.StartCmd)
	}
}

func TestImageRefsInUse(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u := mustUser(t, s, "andi", store.RoleUser)
	mk := func(name string, port int) store.App {
		a, err := s.CreateApp(ctx, store.App{UserID: u.ID, Name: name, Kind: artifact.Kind("image"), InternalPort: 8080, IPPort: port, Status: store.AppStopped, DeployMode: "stopstart"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	dep := func(a store.App, ref, digest string) int64 {
		d, err := s.CreateDeployment(ctx, store.Deployment{AppID: a.ID, Status: store.DeploySuperseded, CreatedAt: 1, ImageRef: ref, ImageDigest: digest})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	// App A: shared digest is its 5th from last; the 4th from last digest is out of the window.
	a := mk("a", 20000)
	dep(a, "ghcr.io/x/shared:1", "sha256:shared") // 5th from last
	dep(a, "ghcr.io/x/old:1", "sha256:old")       // 4th from last
	dep(a, "ghcr.io/x/n1:1", "sha256:n1")
	dep(a, "ghcr.io/x/n2:1", "sha256:n2")
	dep(a, "ghcr.io/x/n3:1", "sha256:n3")
	b := mk("b", 20001)
	dep(b, "ghcr.io/x/shared:2", "sha256:shared") // newest of B
	// App C runs its oldest deployment; three failed deploys came after it.
	c := mk("c", 20003)
	if err := s.ActivateDeployment(ctx, c.ID, dep(c, "ghcr.io/x/running:1", "sha256:running")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		dep(c, "ghcr.io/x/failed:1", "sha256:failed")
	}
	// A plain artifact deployment has no image and must not appear.
	newDeployment(t, s, newApp(t, s, u, "jar", 20002, 128))

	if err := s.CreateUpload(ctx, store.Upload{ID: "u1", UserID: u.ID, Report: artifact.Report{Kind: "image"}, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	store.InsertImageUpload(t, s, "u2", u.ID, "ghcr.io/x/pending:v1", "sha256:pending")

	got, err := s.ImageRefsInUse(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ghcr.io/x/shared@sha256:shared", "ghcr.io/x/n1@sha256:n1", "ghcr.io/x/n3@sha256:n3", "ghcr.io/x/pending@sha256:pending", "ghcr.io/x/running@sha256:running"} {
		if !got[want] {
			t.Errorf("%s missing from %v", want, got)
		}
	}
	if got["ghcr.io/x/old@sha256:old"] {
		t.Errorf("a digest only in the 4th-from-last deployment must not be kept: %v", got)
	}
	if len(got) != 7 {
		t.Errorf("got %d refs, want 7: %v", len(got), got)
	}
}

func TestImageUploads(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	u := mustUser(t, s, "andi", store.RoleUser)
	o := mustUser(t, s, "budi", store.RoleUser)
	for id, k := range map[string]artifact.Kind{"a": "image", "b": artifact.KindJar} {
		if err := s.CreateUpload(ctx, store.Upload{ID: id, UserID: u.ID, Report: artifact.Report{Kind: k}, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateUpload(ctx, store.Upload{ID: "c", UserID: o.ID, Report: artifact.Report{Kind: "image"}, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ImageUploads(ctx, u.ID)
	if err != nil || len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("ImageUploads = %v, %v", got, err)
	}
}
