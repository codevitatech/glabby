package app

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// oldPath is the project's home before v1.1.0. It is built from parts so this
// file does not match itself.
var oldPath = "yagizkambak" + "/" + "glabby"

// oldPathAllowed lists the lines that may still name the old home: history.
var oldPathAllowed = map[string]string{
	"CHANGELOG.md": "First public release, published at https://gitlab.com/" + oldPath + ".",
}

// skipDirs are not part of the shipped tree: plans keep history, testdata
// holds fixtures, bin and dist hold build output.
var skipDirs = map[string]bool{"plans": true, "testdata": true, "vendor": true, "bin": true, "dist": true}

// TestNoOldProjectPath fails on any file that still names the old project
// path, so a link or import cannot be left behind after the move (#201).
func TestNoOldProjectPath(t *testing.T) {
	fsys := os.DirFS(filepath.Join("..", ".."))
	var found []string
	err := fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && skipDir(rel, d.Name()):
			return fs.SkipDir
		case !d.Type().IsRegular():
			return nil
		}
		lines, err := oldPathLines(fsys, rel)
		found = append(found, lines...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) > 0 {
		t.Errorf("%d lines still name %s:\n%s", len(found), oldPath, strings.Join(found, "\n"))
	}
}

func skipDir(rel, name string) bool {
	return rel != "." && (strings.HasPrefix(name, ".") || skipDirs[name])
}

// oldPathLines returns "file:line" for each line of rel that names the old
// path and is not on the allow-list.
func oldPathLines(fsys fs.FS, rel string) ([]string, error) {
	b, err := fs.ReadFile(fsys, rel)
	if err != nil {
		return nil, err
	}
	var found []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), len(b)+1)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if strings.Contains(line, oldPath) && strings.TrimSpace(line) != oldPathAllowed[rel] {
			found = append(found, rel+":"+strconv.Itoa(n))
		}
	}
	return found, sc.Err()
}
