//go:build unix

package state

import (
	"errors"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil/fsutiltest"
)

func TestRecentRefusesFIFO(t *testing.T) {
	fifo, link := fsutiltest.FIFOLink(t)
	for _, p := range []string{fifo, link} {
		r := Recent{Path: p}
		fsutiltest.Within(t, fifo, func() {
			if _, err := r.List("work"); !errors.Is(err, fsutil.ErrNotRegular) {
				t.Errorf("List err = %v", err)
			}
		})
	}
	// Add must not hang on the FIFO either; it replaces the entry (link first,
	// so the FIFO itself is still there for the second round).
	for _, p := range []string{link, fifo} {
		fsutiltest.Within(t, fifo, func() {
			if err := (Recent{Path: p}).Add("work", "g/p"); err != nil {
				t.Errorf("Add err = %v", err)
			}
		})
	}
}
