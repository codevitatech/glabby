package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/fsutil"
)

const (
	// maxBestFile bounds what is read: the file holds a few short numbers.
	maxBestFile = 4 << 10
	// maxBestScore clamps scores, stored and recorded.
	maxBestScore = 1_000_000
)

var gameName = regexp.MustCompile(`^[a-z]{1,16}$`)

// Best remembers the best score per game in play.json beside celebrated.json.
// The file is read once, at construction.
type Best struct {
	path   string
	mu     sync.Mutex
	scores map[string]int
}

// DefaultBest returns the store backed by $XDG_STATE_HOME/<app>/play.json.
func DefaultBest() (*Best, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home dir: %w", err)
		}
		base = filepath.Join(home, ".local", "state")
	}
	return NewBest(filepath.Join(base, app.Name, "play.json")), nil
}

// NewBest reads path (an own regular file, at most 4 KiB, a JSON object of
// game name to score). Anything else (missing, unreadable, a symlink, a FIFO,
// too large, invalid) counts as no best score; the next Record replaces it.
func NewBest(path string) *Best {
	b := &Best{path: path, scores: map[string]int{}}
	data, err := fsutil.ReadOwnFile(path)
	if err != nil || len(data) > maxBestFile {
		return b
	}
	var raw map[string]int
	if json.Unmarshal(data, &raw) != nil {
		return b
	}
	for g, s := range raw {
		if gameName.MatchString(g) {
			b.scores[g] = clampScore(s)
		}
	}
	return b
}

func clampScore(s int) int { return min(max(s, 0), maxBestScore) }

// Get returns the best score of game, 0 when none. Safe on a nil Best.
func (b *Best) Get(game string) int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.scores[game]
}

// Record stores score when it beats the best of game and reports whether it
// did. The score is clamped to [0, 1e6]; the game name must be [a-z]{1,16}.
// The file is replaced atomically with mode 0600. A failed write returns the
// error; the in-memory best still counts for this run. Safe on a nil Best.
func (b *Best) Record(game string, score int) (newBest bool, err error) {
	if !gameName.MatchString(game) {
		return false, errors.New("invalid game name")
	}
	if b == nil {
		return false, nil
	}
	score = clampScore(score)
	b.mu.Lock()
	defer b.mu.Unlock()
	if score <= b.scores[game] {
		return false, nil
	}
	b.scores[game] = score
	data, err := json.Marshal(b.scores)
	if err != nil {
		return true, fmt.Errorf("encode best score: %w", err)
	}
	if err := fsutil.TightenDir(filepath.Dir(b.path)); err != nil {
		return true, fmt.Errorf("save best score: %w", err)
	}
	if err := fsutil.WriteFileAtomic(b.path, data, 0o600); err != nil {
		return true, fmt.Errorf("save best score: %w", err)
	}
	return true, nil
}
