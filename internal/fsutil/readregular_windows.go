//go:build windows

package fsutil

import (
	"os"

	"golang.org/x/sys/windows"
)

// openRegular opens path and checks the type of the open handle.
func openRegular(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return checkRegular(f)
}

// openOwn opens path without following a reparse point (symlink or junction):
// FILE_FLAG_OPEN_REPARSE_POINT opens the link itself, so a link swapped in after
// the caller's Lstat is not followed, and checkRegular then refuses it because
// the handle reports ModeSymlink.
func openOwn(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return checkRegular(os.NewFile(uintptr(h), path))
}
