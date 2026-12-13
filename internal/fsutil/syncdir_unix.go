//go:build unix

package fsutil

import (
	"os"
	"syscall"
)

// syncDir flushes a directory entry, best effort. O_NONBLOCK and O_DIRECTORY
// make a FIFO or any other non-directory that took the directory's place fail
// to open instead of blocking for a writer.
func syncDir(dir string) {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	_ = f.Sync()
	_ = f.Close()
}
