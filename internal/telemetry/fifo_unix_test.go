//go:build unix

package telemetry

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil/fsutiltest"
)

func TestTelemetryRefusesFIFOAndEndlessFiles(t *testing.T) {
	fifo, link := fsutiltest.FIFOLink(t)
	paths := []string{fifo, link}
	if _, err := os.Stat("/dev/zero"); err == nil {
		paths = append(paths, "/dev/zero")
	}
	for _, p := range paths {
		fsutiltest.Within(t, fifo, func() {
			if _, err := NewFileStore(p).Load(); !errors.Is(err, fsutil.ErrNotRegular) {
				t.Errorf("Load(%s) err = %v, want ErrNotRegular", filepath.Base(p), err)
			}
		})
	}

	idDir := t.TempDir()
	idFIFO := filepath.Join(idDir, idFile)
	if err := syscall.Mkfifo(idFIFO, 0o600); err != nil {
		t.Skipf("no fifo: %v", err)
	}
	linkDir := t.TempDir()
	if err := os.Symlink(idFIFO, filepath.Join(linkDir, idFile)); err != nil {
		t.Skipf("no symlink: %v", err)
	}
	for _, d := range []string{idDir, linkDir} {
		fsutiltest.Within(t, idFIFO, func() {
			if got, ok := ReadInstallID(d); ok || got != "" {
				t.Errorf("ReadInstallID(%s) = %q, %v", d, got, ok)
			}
		})
	}
}
