package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// FuzzRecentJSON checks malformed-file handling, the visible list cap and
// Add/List persistence round-trips for valid recent-project files.
func FuzzRecentJSON(f *testing.F) {
	for _, seed := range []string{
		`{}`,
		`{"work":["group/one","group/two","group/three","group/four"]}`,
		`{"work":[`,
		`null`,
	} {
		f.Add([]byte(seed))
	}

	path := filepath.Join(f.TempDir(), "recent.json")
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		checkRecentJSON(t, path, body)
	})
}

func checkRecentJSON(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal("write recent fixture")
	}
	var decoded map[string][]string
	decodeErr := json.Unmarshal(body, &decoded)
	r := Recent{Path: path, Max: 3}
	got, err := r.List("work")
	if decodeErr != nil {
		if err == nil {
			t.Fatal("Recent.List accepted invalid JSON")
		}
		return
	}
	if err != nil {
		t.Fatal("Recent.List rejected valid JSON")
	}
	want := decoded["work"][:min(len(decoded["work"]), 3)]
	if !slices.Equal(got, want) {
		t.Fatal("Recent.List returned incorrect or uncapped entries")
	}
	if decoded == nil {
		return
	}
	if err := r.Add("work", "fuzz/project"); err != nil {
		t.Fatal("Recent.Add rejected a valid recent file")
	}
	roundTrip, err := r.List("work")
	if err != nil || len(roundTrip) == 0 || roundTrip[0] != "fuzz/project" || len(roundTrip) > 3 {
		t.Fatal("Recent.Add/List round-trip failed")
	}
}

// FuzzCelebratedJSON checks that malformed and oversized state is repaired,
// valid dates persist, and a recorded day cannot be celebrated twice.
func FuzzCelebratedJSON(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(`{"day":"2026-12-14"}`),
		[]byte(`{"day":"2026-12-15"}`),
		[]byte(`{}`),
		[]byte(`not json`),
		[]byte(`{"day":"2026-12-14","pad":"` + strings.Repeat("x", maxCelebratedFile) + `"}`),
	} {
		if len(seed) > 64<<10 {
			f.Fatalf("celebrated seed exceeds the 64 KiB limit")
		}
		f.Add(seed)
	}

	path := filepath.Join(f.TempDir(), "celebrated.json")
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		checkCelebratedJSON(t, path, body)
	})
}

func checkCelebratedJSON(t *testing.T, path string, body []byte) {
	t.Helper()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal("write celebrated fixture")
	}
	var decoded celebratedFile
	decodeErr := json.Unmarshal(body, &decoded)
	valid := len(body) <= maxCelebratedFile && decodeErr == nil && decoded.Day != ""
	wantFirst := valid && decoded.Day != now.Format(dayLayout)
	if got := NewCelebrated(path).FirstToday(now); got != wantFirst {
		t.Fatal("FirstToday disagrees with the stored day or repair state")
	}
	if NewCelebrated(path).FirstToday(now) {
		t.Fatal("a celebrated day repeated after reload")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("read repaired celebrated state")
	}
	var persisted celebratedFile
	if json.Unmarshal(saved, &persisted) != nil || persisted.Day != now.Format(dayLayout) {
		t.Fatal("celebrated state did not round-trip")
	}
}
