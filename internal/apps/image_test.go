package apps

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"runova/internal/artifact"
	"runova/internal/docker"
	"runova/internal/folders"
	"runova/internal/imageref"
	"runova/internal/store"
)

func mustRef(t *testing.T, s string) imageref.Ref {
	t.Helper()
	r, err := imageref.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func envNames(r artifact.Report) []string {
	var n []string
	for _, e := range r.Env {
		n = append(n, e.Name)
	}
	return n
}

func TestImageReportNineguard(t *testing.T) {
	cfg := docker.ImageConfig{User: "10001:10001", ExposedPorts: []string{"8080/tcp"}, Volumes: []string{"/data"},
		Env: []string{"NINEGUARD_PORT=8080", "NINEGUARD_AUTH_ENABLED=true"}}
	r := imageReport(mustRef(t, "ghcr.io/darktama/nineguard:1"), "sha256:abc", cfg)
	if r.Kind != artifact.KindImage || r.Port != 8080 || r.Language != "docker" || r.Digest != "sha256:abc" ||
		r.ImageRef != "ghcr.io/darktama/nineguard:1" || r.ImageUser != "10001:10001" {
		t.Fatalf("report = %+v", r)
	}
	if len(r.Folders) != 0 || len(r.Warnings) != 0 || len(r.Problems) != 0 {
		t.Fatalf("folders/warnings/problems = %v %v %v", r.Folders, r.Warnings, r.Problems)
	}
	if got := envNames(r); !slices.Equal(got, []string{"NINEGUARD_AUTH_ENABLED", "NINEGUARD_PORT"}) {
		t.Fatalf("env = %v", got)
	}
	if r.Env[1].Default != "8080" {
		t.Fatalf("default = %q", r.Env[1].Default)
	}
}

func TestImageReport9router(t *testing.T) {
	cfg := docker.ImageConfig{ExposedPorts: []string{"20128/tcp"}, Entrypoint: []string{"/entrypoint.sh"},
		Cmd: []string{"node", "custom-server.js"}, WorkingDir: "/app"}
	r := imageReport(mustRef(t, "ghcr.io/decolua/9router"), "sha256:d", cfg)
	if r.Port != 20128 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "root") {
		t.Fatalf("report = %+v", r)
	}
	if !reflect.DeepEqual(r.Entrypoint, cfg.Entrypoint) || !reflect.DeepEqual(r.Cmd, cfg.Cmd) || r.WorkingDir != "/app" {
		t.Fatalf("entrypoint/cmd = %v %v", r.Entrypoint, r.Cmd)
	}
}

func TestImageReportPorts(t *testing.T) {
	ref := mustRef(t, "nginx")
	if r := imageReport(ref, "sha256:d", docker.ImageConfig{User: "1"}); r.Port != 8080 || r.PortSource != "bawaan" {
		t.Fatalf("no ports: %d %q", r.Port, r.PortSource)
	}
	if r := imageReport(ref, "sha256:d", docker.ImageConfig{User: "1", ExposedPorts: []string{"9000/tcp", "3000/tcp", "53/udp"}}); r.Port != 3000 {
		t.Fatalf("port = %d", r.Port)
	}
}

func TestImageReportFolders(t *testing.T) {
	cfg := docker.ImageConfig{User: "1", Volumes: []string{"/data", "/data/x", "/var/lib/app"}}
	r := imageReport(mustRef(t, "nginx"), "sha256:d", cfg)
	if len(r.Folders) != 2 || r.Folders[0].Path != "x" || r.Folders[1].Path != "/var/lib/app" || !r.Folders[0].Required || !r.Folders[1].Required {
		t.Fatalf("folders = %+v, want required x and /var/lib/app", r.Folders)
	}
	r = imageReport(mustRef(t, "nginx"), "sha256:d", docker.ImageConfig{User: "1", Volumes: []string{"/etc/app"}})
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "/etc/app") {
		t.Fatalf("problems = %v", r.Problems)
	}
}

func TestImageReportSecretEnv(t *testing.T) {
	r := imageReport(mustRef(t, "nginx"), "sha256:d", docker.ImageConfig{User: "1", Env: []string{"API_KEY_SECRET=hunter2", "PATH=/bin", "MODE=x"}})
	if got := envNames(r); !slices.Equal(got, []string{"API_KEY_SECRET", "MODE"}) {
		t.Fatalf("env = %v", got)
	}
	if !r.Env[0].Secret || r.Env[0].Default != "" || r.Env[1].Secret {
		t.Fatalf("env = %+v", r.Env)
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"node custom-server.js", []string{"node", "custom-server.js"}},
		{`sh -c 'echo "a b"'`, []string{"sh", "-c", `echo "a b"`}},
		{"  ", nil},
		{"", nil},
	}
	for _, c := range cases {
		got, err := SplitCommand(c.in)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("SplitCommand(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	if _, err := SplitCommand(`"a 'b`); err == nil {
		t.Error("unterminated quote accepted")
	}
}

func TestRequireImageFolders(t *testing.T) {
	rep := artifact.Report{Folders: []artifact.DetectedFolder{{Folder: folders.Folder{Path: "/var/lib/app", Dir: "app"}, Required: true}}}
	app := []folders.Folder{{Path: "/var/lib/app", Dir: "app"}}
	if err := requireImageFolders(artifact.KindImage, rep, app, []string{"/var/lib/app"}); err != nil {
		t.Fatal(err)
	}
	if err := requireImageFolders(artifact.KindImage, rep, app, []string{"/var/lib/app", "storage"}); err == nil ||
		!strings.Contains(err.Error(), "App image: tulis path absolut, misalnya /app/data atau /data/storage") {
		t.Fatalf("relative accepted: %v", err)
	}
	for _, p := range []string{"/app/data", "/data/storage"} {
		if err := requireImageFolders(artifact.KindImage, artifact.Report{}, nil, []string{p}); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := requireImageFolders(artifact.KindImage, rep, nil, nil); err == nil || !strings.Contains(err.Error(), "/var/lib/app") {
		t.Fatalf("missing required accepted: %v", err)
	}
	if err := requireImageFolders(artifact.KindJar, rep, nil, []string{"storage"}); err != nil {
		t.Fatalf("non-image kind: %v", err)
	}
}

func TestImageHealthTimeout(t *testing.T) {
	s := &Service{}
	if got := s.healthTimeoutFor(store.App{Kind: artifact.KindImage}); got != 120*time.Second {
		t.Errorf("image health timeout = %v, want 120s", got)
	}
	s.HealthTimeout = time.Second
	if got := s.healthTimeoutFor(store.App{Kind: artifact.KindImage}); got != time.Second {
		t.Errorf("override = %v", got)
	}
}
