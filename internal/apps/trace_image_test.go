package apps

import (
	"errors"
	"strings"
	"testing"

	"runova/internal/artifact"
	"runova/internal/docker"
	"runova/internal/store"
)

func logOf(text string) []docker.LogLine { return []docker.LogLine{{Text: text}} }

func TestImageHint(t *testing.T) {
	rep := artifact.Report{Kind: artifact.KindImage, Cmd: []string{"node", "custom-server.js"}}
	for _, tc := range []struct {
		name, log, title string
		hints            []string
		ok               bool
	}{
		{"su-exec", "su-exec: setgroups: Operation not permitted", "Entrypoint image butuh root", []string{"Perintah start", "node custom-server.js"}, true},
		{"gosu", "error: failed switching to 'app': operation not permitted\ngosu: setgroups", "Entrypoint image butuh root", []string{"Perintah start"}, true},
		{"eacces", "Error: EACCES: permission denied, mkdir '/app/data/db'", "App menulis ke folder yang tidak boleh ditulis", []string{"/app/data"}, true},
		{"readonly", "open /var/cache/x/a.tmp: Read-only file system", "App menulis ke folder yang tidak boleh ditulis", []string{"/var/cache/x"}, true},
		{"unrelated", "listening failed: boom", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			title, hint, ok := imageHint(logOf(tc.log), rep)
			if ok != tc.ok || title != tc.title {
				t.Fatalf("imageHint = %q, %q, %v; want %q, ok=%v", title, hint, ok, tc.title, tc.ok)
			}
			for _, h := range tc.hints {
				if !strings.Contains(hint, h) {
					t.Errorf("hint %q lacks %q", hint, h)
				}
			}
		})
	}
}

func TestImageHintNoSuggestion(t *testing.T) {
	// /etc is a system folder: no saved folder can be suggested, the hint says to use /data.
	_, hint, ok := imageHint(logOf("EACCES: permission denied, open '/etc/app.conf'"), artifact.Report{})
	if !ok || strings.Contains(hint, "Tambahkan /etc") || !strings.Contains(hint, "/data") {
		t.Fatalf("hint = %q, ok = %v", hint, ok)
	}
}

func TestDiagnoseImageApp(t *testing.T) {
	app := store.App{Kind: artifact.KindImage, MemoryMB: 256}
	d := store.Deployment{Report: artifact.Report{Cmd: []string{"node", "custom-server.js"}}}
	exit := &stepError{step: stepStart, err: errors.New("exited"), state: &docker.ContainerState{ExitCode: 1}}

	p := diagnose(app, d, exit, logOf("su-exec: setgroups: Operation not permitted"), 1)
	if p.Title != "Entrypoint image butuh root" || !strings.Contains(p.Hint, "node custom-server.js") {
		t.Fatalf("problem = %+v", p)
	}
	if p.ExitCode == nil || *p.ExitCode != 1 || p.Kind != "exited" {
		t.Fatalf("exit code / kind lost: %+v", p)
	}
	// no match: the old diagnosis stays.
	if p := diagnose(app, d, exit, logOf("boom"), 1); p.Title != "Aplikasi berhenti sendiri (exit code 1)" {
		t.Fatalf("unmatched log changed the diagnosis: %+v", p)
	}
	// OOM wins over a log line.
	oom := &stepError{step: stepStart, err: errors.New("oom"), state: &docker.ContainerState{ExitCode: 137, OOMKilled: true}}
	if p := diagnose(app, d, oom, logOf("EACCES: permission denied, mkdir '/app/x'"), 1); !strings.HasPrefix(p.Title, "Memori habis") {
		t.Fatalf("oom diagnosis replaced: %+v", p)
	}
	// image pull failure.
	pull := atStep(stepImage, errors.New("pull image: unauthorized"))
	if p := diagnose(app, d, pull, nil, 1); p.Title != "Image tidak bisa diunduh dari registry" || strings.Contains(p.Hint, "Docker Hub") {
		t.Fatalf("pull problem = %+v", p)
	}
	// jar apps are untouched.
	jar := store.App{Kind: artifact.KindJar, MemoryMB: 256}
	if p := diagnose(jar, d, exit, logOf("EACCES: permission denied, mkdir '/app/x'"), 1); p.Title != "Aplikasi berhenti sendiri (exit code 1)" {
		t.Fatalf("jar diagnosis changed: %+v", p)
	}
	if p := diagnose(jar, d, atStep(stepImage, errors.New("x")), nil, 1); p.Title != "Image runtime tidak bisa disiapkan" {
		t.Fatalf("jar image step changed: %+v", p)
	}
}
