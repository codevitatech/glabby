//go:build unix

package download

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil/fsutiltest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// TestOpenDownloadRootRefusesFIFO simulates a FIFO (or a symlink to a FIFO)
// swapped in at download_dir right after dirPath's Stat check.
func TestOpenDownloadRootRefusesFIFO(t *testing.T) {
	fifo, link := fsutiltest.FIFOLink(t)
	reg := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(reg, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{fifo, link, reg} {
		fsutiltest.Within(t, fifo, func() {
			r, err := openDownloadRoot(p)
			if r != nil {
				_ = r.Close()
			}
			if err == nil {
				t.Errorf("openDownloadRoot(%s) succeeded on a non-directory", filepath.Base(p))
			}
		})
	}
}

func TestTargetAllowsSymlinkedDownloadDir(t *testing.T) {
	realDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "Downloads")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("no symlink: %v", err)
	}
	m := New(linkDir, true, 1<<20)
	r := areq("g/p", "j", 1, model.Artifact{Name: "a.zip", Type: "archive"})
	got, err := m.Target(r)
	if err != nil || filepath.Dir(got) != linkDir {
		t.Fatalf("Target = %q, %v", got, err)
	}
	body := func(context.Context, int64) (io.ReadCloser, int64, error) {
		return io.NopCloser(strings.NewReader("ok")), 2, nil
	}
	saved, err := m.Run(withOpen(r, body))
	if err != nil || filepath.Dir(saved) != linkDir {
		t.Fatalf("Run = %q, %v", saved, err)
	}
}
