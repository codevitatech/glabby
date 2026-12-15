//go:build unix

package state

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil/fsutiltest"
)

func TestBestFileMode(t *testing.T) {
	p := bestPath(t)
	if _, err := NewBest(p).Record("friday", 12); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

func TestBestRefusesNonRegularFiles(t *testing.T) {
	fifo, link := fsutiltest.FIFOLink(t)
	for _, p := range []string{fifo, link} {
		fsutiltest.Within(t, fifo, func() {
			b := NewBest(p)
			if b.Get("friday") != 0 {
				t.Errorf("%s: best from a non-regular file", filepath.Base(p))
			}
		})
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret.json")
	if err := os.WriteFile(secret, []byte(`{"friday": 999}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sl := filepath.Join(dir, "play.json")
	if err := os.Symlink(secret, sl); err != nil {
		t.Skip(err)
	}
	b := NewBest(sl)
	if b.Get("friday") != 0 {
		t.Fatal("followed a symlink")
	}
	if _, err := b.Record("friday", 5); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(secret); string(data) != `{"friday": 999}` {
		t.Fatalf("symlink target overwritten: %s", data)
	}
}
