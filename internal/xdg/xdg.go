// Package xdg resolves XDG base directories the way the specification asks:
// "All paths set in these environment variables must be absolute. If an
// implementation encounters a relative path in any of these variables it
// should consider the path invalid and ignore it."
package xdg

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns getenv(name) when it is an absolute path. Otherwise (unset,
// empty or relative) it returns the home directory joined with fallback.
func Dir(getenv func(string) string, name string, fallback ...string) (string, error) {
	if v := getenv(name); v != "" && filepath.IsAbs(v) {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(append([]string{home}, fallback...)...), nil
}

// StateHome is $XDG_STATE_HOME, or ~/.local/state.
func StateHome() (string, error) {
	return Dir(os.Getenv, "XDG_STATE_HOME", ".local", "state")
}

// ConfigHome is $XDG_CONFIG_HOME, or ~/.config.
func ConfigHome() (string, error) {
	return Dir(os.Getenv, "XDG_CONFIG_HOME", ".config")
}
