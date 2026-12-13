// Package state persists small pieces of UI state (recently used projects).
package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
)

const (
	defaultMax                 = 10
	maxRecentEntriesPerContext = 1000
)

// Recent stores the most recently used projects per context in a JSON file.
// A zero Path disables persistence (List is empty, Add does nothing).
type Recent struct {
	Path string
	Max  int
}

// DefaultRecent returns $XDG_STATE_HOME/<app>/recent.json, falling back to ~/.local/state.
func DefaultRecent() (Recent, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Recent{}, fmt.Errorf("resolve home dir: %w", err)
		}
		base = filepath.Join(home, ".local", "state")
	}
	return Recent{Path: filepath.Join(base, app.Name, "recent.json"), Max: defaultMax}, nil
}

func (r Recent) limit() int {
	if r.Max <= 0 {
		return defaultMax
	}
	return r.Max
}

func (r Recent) read() (map[string][]string, error) {
	data, err := fsutil.ReadOwnFile(r.Path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read recent projects: %w", err)
	}
	m := map[string][]string{}
	if err := decodeRecent(data, m); err != nil {
		return nil, fmt.Errorf("%s: not valid JSON", filepath.Base(r.Path))
	}
	return m, nil
}

func decodeRecent(data []byte, m map[string][]string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return nil
	}
	open, ok := token.(json.Delim)
	if !ok || open != '{' {
		return errors.New("recent projects must be an object")
	}
	if err := decodeRecentObject(dec, m); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing recent projects data")
	}
	return nil
}

func decodeRecentObject(dec *json.Decoder, m map[string][]string) error {
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyToken.(string)
		if !ok {
			return errors.New("recent context name must be a string")
		}
		token, err := dec.Token()
		if err != nil {
			return err
		}
		open, ok := token.(json.Delim)
		if !ok || open != '[' {
			return errors.New("recent projects must be arrays")
		}
		list, err := decodeRecentArray(dec)
		if err != nil {
			return err
		}
		m[key] = list
	}
	token, err := dec.Token()
	if err != nil || token != json.Delim('}') {
		return errors.New("invalid recent projects object")
	}
	return nil
}

func decodeRecentArray(dec *json.Decoder) ([]string, error) {
	list := make([]string, 0, maxRecentEntriesPerContext)
	count := 0
	for dec.More() {
		entry, err := dec.Token()
		if err != nil {
			return nil, err
		}
		project, ok := entry.(string)
		if !ok {
			return nil, errors.New("recent project must be a string")
		}
		count++
		if count <= maxRecentEntriesPerContext {
			list = append(list, project)
		}
	}
	token, err := dec.Token()
	if err != nil || token != json.Delim(']') {
		return nil, errors.New("invalid recent projects array")
	}
	return list, nil
}

// List returns the context's projects, most recent first, at most Max of them;
// a missing file is empty. A file longer than Max (edited by hand) is cut here,
// because the picker rebuilds its rows on every key and frame.
func (r Recent) List(context string) ([]string, error) {
	if r.Path == "" {
		return nil, nil
	}
	m, err := r.read()
	if err != nil {
		return nil, err
	}
	return m[context][:min(len(m[context]), r.limit())], nil
}

// Add records project as the most recent one of context (deduplicated, capped at Max).
func (r Recent) Add(context, project string) error {
	if r.Path == "" || project == "" {
		return nil
	}
	m, err := r.read()
	if errors.Is(err, fsutil.ErrNotRegular) {
		// A link or special file in place of recent.json: start empty; the
		// atomic write replaces the entry and never follows it.
		m, err = map[string][]string{}, nil
	}
	if err != nil {
		return err
	}
	list := slices.DeleteFunc(slices.Clone(m[context]), func(p string) bool { return p == project })
	list = append([]string{project}, list...)
	if len(list) > r.limit() {
		list = list[:r.limit()]
	}
	m[context] = list
	return r.write(m)
}

func (r Recent) write(m map[string][]string) error {
	data, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode recent projects: %w", err)
	}
	if err := fsutil.TightenDir(filepath.Dir(r.Path)); err != nil { // app-owned
		return fmt.Errorf("save recent projects: %w", err)
	}
	if err := fsutil.WriteFileAtomic(r.Path, data, 0o600); err != nil {
		return fmt.Errorf("save recent projects: %w", err)
	}
	return nil
}
