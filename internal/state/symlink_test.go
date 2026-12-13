package state

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
)

// victim makes a file that a hostile symlink points to.
func victim(t *testing.T) (dir, victimPath string) {
	t.Helper()
	dir = t.TempDir()
	victimPath = filepath.Join(dir, "victim")
	if err := os.WriteFile(victimPath, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, victimPath
}

// Only config.yaml follows its symlink; recent.json refuses a symlink on read
// and replaces one on write.
func TestRecentRefusesSymlinkToRegularFile(t *testing.T) {
	dir, v := victim(t)
	const targetJSON = `{"work":["secret/proj"]}`
	if err := os.WriteFile(v, []byte(targetJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "recent.json")
	if err := os.Symlink(v, p); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	r := Recent{Path: p}
	if got, err := r.List("work"); !errors.Is(err, fsutil.ErrNotRegular) || len(got) != 0 {
		t.Fatalf("List = %v, %v; want ErrNotRegular", got, err)
	}
	if err := r.Add("work", "g/p"); err != nil {
		t.Fatalf("Add = %v; want it to heal the link", err)
	}
	if b, _ := os.ReadFile(v); string(b) != targetJSON {
		t.Errorf("the symlink target was changed: %q", b)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("recent.json is still not a regular file: %v, %v", fi, err)
	}
	if got, err := r.List("work"); err != nil || len(got) != 1 || got[0] != "g/p" {
		t.Fatalf("List after heal = %v, %v", got, err)
	}
}

func TestRecentWriteReplacesASymlink(t *testing.T) {
	dir, v := victim(t)
	p := filepath.Join(dir, "recent.json")
	if err := os.Symlink(v, p); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := (Recent{Path: p}).write(map[string][]string{"work": {"g/p"}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(v); string(b) != "precious" {
		t.Errorf("the symlink target was written: %q", b)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the symlink was kept: %v, %v", fi, err)
	}
}

// A symlinked celebrated file counts as unreadable: nothing is written.
func TestCelebratedNeverWritesThroughASymlink(t *testing.T) {
	dir, v := victim(t)
	p := filepath.Join(dir, "celebrated.json")
	if err := os.Symlink(v, p); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	c := NewCelebrated(p)
	if c.FirstToday(time.Now()) {
		t.Error("celebrated through a symlink")
	}
	if b, _ := os.ReadFile(v); string(b) != "precious" {
		t.Errorf("the symlink target was written: %q", b)
	}
	if fi, _ := os.Lstat(p); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
}

// A link that appears after the start is replaced by the first write.
func TestCelebratedReplacesASymlinkThatAppearsLater(t *testing.T) {
	dir, v := victim(t)
	p := filepath.Join(dir, "celebrated.json")
	c := NewCelebrated(p)
	if err := os.Symlink(v, p); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !c.FirstToday(time.Now()) {
		t.Fatal("the first celebration of a fresh file was refused")
	}
	if b, _ := os.ReadFile(v); string(b) != "precious" {
		t.Errorf("the symlink target was written: %q", b)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the symlink was kept: %v, %v", fi, err)
	}
}
