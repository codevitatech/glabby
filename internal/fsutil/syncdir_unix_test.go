//go:build unix

package fsutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A FIFO that replaces the directory between the rename and the directory
// sync must not hang the write: a plain open of a FIFO blocks for a writer.
func TestWriteFileAtomicDirSwappedForFIFODoesNotHang(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	afterRename = func(d string) {
		if err := os.Rename(d, d+".moved"); err != nil {
			t.Error(err)
			return
		}
		if err := mkfifo(d); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { afterRename = nil })
	done := make(chan error, 1)
	go func() { done <- WriteFileAtomic(filepath.Join(dir, "f"), []byte("x"), 0o600) }()
	select {
	case err := <-done: // an error or nil is fine; a hang is not
		_ = err
	case <-time.After(2 * time.Second):
		t.Fatal("WriteFileAtomic hung on a FIFO standing in for the directory")
		// the blocked goroutine is released by opening the FIFO for writing
	}
}
