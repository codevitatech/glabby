//go:build unix

package state

import (
	"os"
	"path/filepath"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil/fsutiltest"
)

func TestCelebratedRefusesNonRegularFiles(t *testing.T) {
	fifo, fifoLink := fsutiltest.FIFOLink(t)
	dir := t.TempDir()
	zeroLink := filepath.Join(dir, "zero.json")
	if err := os.Symlink("/dev/zero", zeroLink); err != nil {
		t.Skipf("no symlink: %v", err)
	}
	paths := []string{fifo, fifoLink, zeroLink}
	if _, err := os.Stat("/dev/zero"); err == nil {
		paths = append(paths, "/dev/zero")
	}
	for _, p := range paths {
		fsutiltest.Within(t, fifo, func() {
			if NewCelebrated(p).FirstToday(dec15) {
				t.Errorf("%s: a non-regular state file celebrated", filepath.Base(p))
			}
		})
	}
}
