package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPGHBA(t *testing.T) {
	root := t.TempDir()
	path16 := filepath.Join(root, "16", "main", "pg_hba.d", "runova.conf")
	path18 := filepath.Join(root, "18", "main", "pg_hba.d", "runova.conf")
	if got := defaultPGHBA(root); got != path18 {
		t.Fatalf("without a managed cluster: got %s, want %s", got, path18)
	}
	for _, want := range []string{path16, path18} {
		if err := os.MkdirAll(filepath.Dir(want), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if got := defaultPGHBA(root); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}
