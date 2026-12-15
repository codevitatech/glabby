package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bestPath(t *testing.T) string { return filepath.Join(t.TempDir(), "sub", "play.json") }

func writeBest(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "play.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBestMissingFile(t *testing.T) {
	b := NewBest(bestPath(t))
	if got := b.Get("friday"); got != 0 {
		t.Fatalf("Get = %d", got)
	}
}

func TestBestValidFile(t *testing.T) {
	b := NewBest(writeBest(t, `{"friday": 420}`))
	if got := b.Get("friday"); got != 420 {
		t.Fatalf("Get = %d", got)
	}
	if got := b.Get("other"); got != 0 {
		t.Fatalf("other = %d", got)
	}
}

func TestBestBrokenFilesCountAsNone(t *testing.T) {
	big := `{"friday": 5, "x": "` + strings.Repeat("a", 10<<20) + `"}`
	for name, content := range map[string]string{
		"invalid": "{nope", "empty": "", "huge": big, "wrong type": `{"friday": "x"}`, "array": `[1]`,
	} {
		p := writeBest(t, content)
		b := NewBest(p)
		if got := b.Get("friday"); got != 0 {
			t.Errorf("%s: Get = %d", name, got)
		}
		nb, err := b.Record("friday", 7)
		if err != nil || !nb {
			t.Fatalf("%s: Record = %v, %v", name, nb, err)
		}
		if got := NewBest(p).Get("friday"); got != 7 {
			t.Errorf("%s: after repair = %d", name, got)
		}
	}
}

func TestBestRecordLowerHigher(t *testing.T) {
	p := bestPath(t)
	b := NewBest(p)
	if nb, err := b.Record("friday", 100); err != nil || !nb {
		t.Fatalf("first = %v, %v", nb, err)
	}
	if nb, err := b.Record("friday", 100); err != nil || nb {
		t.Fatalf("equal = %v, %v", nb, err)
	}
	if nb, err := b.Record("friday", 50); err != nil || nb {
		t.Fatalf("lower = %v, %v", nb, err)
	}
	if got := NewBest(p).Get("friday"); got != 100 {
		t.Fatalf("stored = %d", got)
	}
	if nb, err := b.Record("friday", 150); err != nil || !nb {
		t.Fatalf("higher = %v, %v", nb, err)
	}
	if got := NewBest(p).Get("friday"); got != 150 {
		t.Fatalf("stored = %d", got)
	}
	data, _ := os.ReadFile(p)
	if strings.TrimSpace(string(data)) != `{"friday":150}` {
		t.Fatalf("file = %s", data)
	}
}

func TestBestKeepsOtherGames(t *testing.T) {
	p := writeBest(t, `{"friday": 9}`)
	b := NewBest(p)
	if _, err := b.Record("other", 4); err != nil {
		t.Fatal(err)
	}
	n := NewBest(p)
	if n.Get("friday") != 9 || n.Get("other") != 4 {
		t.Fatalf("got %d %d", n.Get("friday"), n.Get("other"))
	}
}

func TestBestClamp(t *testing.T) {
	p := bestPath(t)
	b := NewBest(p)
	if nb, err := b.Record("friday", -5); err != nil || nb {
		t.Fatalf("negative = %v, %v", nb, err)
	}
	if nb, err := b.Record("friday", 1<<40); err != nil || !nb {
		t.Fatalf("huge = %v, %v", nb, err)
	}
	if got := b.Get("friday"); got != 1_000_000 {
		t.Fatalf("clamped = %d", got)
	}
	if got := NewBest(writeBest(t, `{"friday": 99999999999}`)).Get("friday"); got != 1_000_000 {
		t.Fatalf("loaded clamp = %d", got)
	}
	if got := NewBest(writeBest(t, `{"friday": -3}`)).Get("friday"); got != 0 {
		t.Fatalf("loaded negative = %d", got)
	}
}

func TestBestBadGameName(t *testing.T) {
	p := bestPath(t)
	b := NewBest(p)
	for _, g := range []string{"", "Friday", "a1", "../x", strings.Repeat("a", 17), "fri day"} {
		if _, err := b.Record(g, 5); err == nil {
			t.Errorf("Record(%q) accepted", g)
		}
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("file written for a bad name")
	}
	if got := b.Get("../x"); got != 0 {
		t.Fatalf("Get bad = %d", got)
	}
}

func TestBestNilSafe(t *testing.T) {
	var b *Best
	if b.Get("friday") != 0 {
		t.Fatal("nil Get")
	}
	if nb, err := b.Record("friday", 5); nb || err != nil {
		t.Fatalf("nil Record = %v, %v", nb, err)
	}
}

func TestDefaultBestPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	b, err := DefaultBest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Record("friday", 3); err != nil {
		t.Fatal(err)
	}
	c, _ := DefaultCelebrated()
	if filepath.Dir(b.path) != filepath.Dir(c.path) || filepath.Base(b.path) != "play.json" {
		t.Fatalf("path = %s", b.path)
	}
}
