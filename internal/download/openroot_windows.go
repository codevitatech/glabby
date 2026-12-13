//go:build windows

package download

import "os"

func openDownloadRoot(dir string) (*os.Root, error) {
	return os.OpenRoot(dir)
}
