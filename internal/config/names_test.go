package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var hostileNames = map[string]string{
	"newline": "a\nb.yaml",
	"cr":      "a\rb.yaml",
	"esc":     "a\x1b[31mb.yaml",
}

func assertNoControl(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.ContainsAny(err.Error(), "\n\r\x1b") {
		t.Fatalf("error carries a raw control byte: %q", err.Error())
	}
}

func TestSaveErrorEscapesFileName(t *testing.T) {
	for name, base := range hostileNames {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, base)
			if err := os.Mkdir(path, 0o700); err != nil { // a directory in place of the file: the rename fails
				t.Skipf("name not allowed here: %v", err)
			}
			err := (&Config{}).Save(path)
			assertNoControl(t, err)
		})
	}
}

func TestInvalidConfigErrorEscapesFileName(t *testing.T) {
	for name, base := range hostileNames {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), base)
			cfg := &Config{CurrentContext: "ghost"}
			assertNoControl(t, cfg.Validate(path))

			if err := os.WriteFile(path, []byte("contexts:\n  - name: a\n    host: gitlab.com\n"), 0o600); err != nil {
				t.Skipf("name not allowed here: %v", err)
			}
			err := Update(path, func(c *Config) error { c.CurrentContext = "ghost"; return nil })
			assertNoControl(t, err)
		})
	}
}
