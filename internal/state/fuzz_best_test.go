package state

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzBestJSON checks that any play.json content loads without a panic, every
// kept game name is [a-z]{1,16} and every score sits in [0, 1e6], and that a
// recorded score survives a reload.
func FuzzBestJSON(f *testing.F) {
	for _, seed := range []string{
		`{"snake":42,"tetris":7}`,
		`{"snake":-5,"x":99999999999,"BAD":3,"toolongnametoolongname":1}`,
		`{"a":1e400}`, `{"snake":"7"}`, `[]`, `null`, `{`, ``,
		`{"snake":9223372036854775807,"b":-9223372036854775808}`,
	} {
		f.Add([]byte(seed))
	}
	path := filepath.Join(f.TempDir(), "play.json")
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal("write play fixture")
		}
		checkBest(t, path, len(body))
	})
}

func checkBest(t *testing.T, path string, size int) {
	t.Helper()
	b := NewBest(path)
	for g, s := range b.scores {
		if !gameName.MatchString(g) || s < 0 || s > maxBestScore || b.Get(g) != s {
			t.Fatalf("kept %q = %d", g, s)
		}
	}
	if size > maxBestFile && len(b.scores) != 0 {
		t.Fatal("an oversized file was read")
	}
	if _, err := b.Record("fuzz", 1<<40); err != nil {
		t.Fatal("record failed")
	}
	if got := NewBest(path).Get("fuzz"); got != maxBestScore {
		t.Fatalf("reloaded score %d", got)
	}
}
