package telemetry

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
)

func linkedVictim(t *testing.T, name string) (path, victim string) {
	t.Helper()
	dir := t.TempDir()
	victim = filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, name)
	if err := os.Symlink(victim, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return path, victim
}

func assertVictimUntouched(t *testing.T, path, victim string) {
	t.Helper()
	if b, _ := os.ReadFile(victim); string(b) != "precious" {
		t.Errorf("the symlink target was written: %q", b)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("the symlink was kept (%v, %v)", fi, err)
	}
}

// Only config.yaml follows its symlink; the telemetry store is replaced.
func TestStoreReplacesASymlink(t *testing.T) {
	path, victim := linkedVictim(t, "telemetry.json")
	if err := NewFileStore(path).Update(func(d *Data) { d.Gen++ }); err != nil {
		t.Fatal(err)
	}
	assertVictimUntouched(t, path, victim)
}

func TestInstallIDReplacesASymlink(t *testing.T) {
	path, victim := linkedVictim(t, idFile)
	if _, err := InstallID(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	assertVictimUntouched(t, path, victim)
}

func TestStoreLoadRefusesSymlinkToRegularFile(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg.json")
	if err := os.WriteFile(reg, []byte(`{"gen":9,"days":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "telemetry.json")
	if err := os.Symlink(reg, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := NewFileStore(link).Load(); !errors.Is(err, fsutil.ErrNotRegular) {
		t.Fatalf("Load err = %v, want ErrNotRegular", err)
	}
}

func TestReadInstallIDRefusesSymlinkAndBoundsRead(t *testing.T) {
	id, err := NewInstallID()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg")
	if err := os.WriteFile(reg, []byte(id+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkDir := t.TempDir()
	if err := os.Symlink(reg, filepath.Join(linkDir, idFile)); err == nil {
		if got, ok := ReadInstallID(linkDir); ok || got != "" {
			t.Fatalf("ReadInstallID followed symlink: %q, %v", got, ok)
		}
	}

	atDir := t.TempDir()
	pad := func(n int) []byte { return append([]byte(id), bytes.Repeat([]byte(" "), n-len(id))...) }
	if err := os.WriteFile(filepath.Join(atDir, idFile), pad(fsutil.MaxReadSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := ReadInstallID(atDir); !ok || got != id {
		t.Fatalf("at MaxReadSize: got %q, %v; want %q", got, ok, id)
	}

	overDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(overDir, idFile), pad(fsutil.MaxReadSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := ReadInstallID(overDir); ok || got != "" {
		t.Fatalf("over MaxReadSize: got %q, %v; want refused", got, ok)
	}
}
