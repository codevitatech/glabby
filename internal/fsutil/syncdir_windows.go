//go:build !unix

package fsutil

import "os"

// syncDir is best effort; a directory cannot be synced on Windows.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
