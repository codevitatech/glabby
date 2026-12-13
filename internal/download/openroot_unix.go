//go:build unix

package download

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// openDownloadRoot opens dir as an *os.Root without blocking when dir was
// swapped for a FIFO after Stat. The trailing slash alone already makes the
// lookup refuse a FIFO; the first O_DIRECTORY|O_NONBLOCK open and the SameFile
// check are kept as defence in depth. Steps: it opens dir first with O_DIRECTORY|O_NONBLOCK
// and checks the descriptor, then opens the Root with a trailing slash (so path
// lookup itself requires a directory and never opens a FIFO) and verifies both
// descriptors refer to the same directory.
func openDownloadRoot(dir string) (*os.Root, error) {
	d, err := os.OpenFile(dir, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	dfi, err := d.Stat()
	if err != nil {
		return nil, err
	}
	if !dfi.IsDir() {
		return nil, errors.New("not a directory")
	}
	slashDir := dir
	if !strings.HasSuffix(slashDir, "/") {
		slashDir += "/"
	}
	root, err := os.OpenRoot(slashDir)
	if err != nil {
		return nil, err
	}
	rfi, err := root.Stat(".")
	if err != nil || !os.SameFile(dfi, rfi) {
		_ = root.Close()
		return nil, errors.New("download dir changed while opening")
	}
	return root, nil
}
