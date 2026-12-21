package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gitlab.com/codevita-solutions/glabby/internal/app"
)

func TestRecentAddDedupesAndCaps(t *testing.T) {
	r := Recent{Path: filepath.Join(t.TempDir(), "sub", "recent.json"), Max: 3}
	for _, p := range []string{"a/one", "a/two", "a/one", "a/three", "a/four"} {
		if err := r.Add("work", p); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Add("other", "z/proj"); err != nil {
		t.Fatal(err)
	}
	got, err := r.List("work")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/four", "a/three", "a/one"}
	if !slices.Equal(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
	other, _ := r.List("other")
	if !slices.Equal(other, []string{"z/proj"}) {
		t.Fatalf("other context = %v", other)
	}
	fi, err := os.Stat(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %v, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(r.Path))
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %v, want 0700", di.Mode().Perm())
	}
}

func TestRecentDefaultCap(t *testing.T) {
	r := Recent{Path: filepath.Join(t.TempDir(), "recent.json")}
	for i := range 15 {
		if err := r.Add("work", fmt.Sprintf("g/p%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := r.List("work")
	if len(got) != 10 || got[0] != "g/p14" {
		t.Fatalf("List = %v", got)
	}
}

func TestRecentMissingFile(t *testing.T) {
	r := Recent{Path: filepath.Join(t.TempDir(), "nope.json"), Max: 10}
	got, err := r.List("work")
	if err != nil || len(got) != 0 {
		t.Fatalf("List = %v, %v", got, err)
	}
}

func TestDefaultRecentHonoursXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/xdg/state")
	r, err := DefaultRecent()
	if err != nil {
		t.Fatal(err)
	}
	if r.Path != "/xdg/state/glabby/recent.json" || r.Max != 10 {
		t.Fatalf("recent = %+v", r)
	}
}

// A hand-edited or hostile file may hold far more entries than Max; the picker
// redraws its whole list on every key, so List must not hand them all out.
func TestRecentListCapsALongFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recent.json")
	body := `{"work":["a/1","a/2","a/3","a/4"]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Recent{Path: path, Max: 2}.List("work")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a/1", "a/2"}; !slices.Equal(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
}

func TestRecentListCapsAtOneThousandEntries(t *testing.T) {
	var body strings.Builder
	body.WriteString(`{"work":[`)
	for i := range 1001 {
		if i > 0 {
			body.WriteByte(',')
		}
		fmt.Fprintf(&body, "%q", fmt.Sprintf("g/p%d", i))
	}
	body.WriteString(`]}`)
	path := filepath.Join(t.TempDir(), "recent.json")
	if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Recent{Path: path, Max: 1500}.List("work")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1000 {
		t.Fatalf("List length = %d, want 1000", len(got))
	}
	if got[999] != "g/p999" {
		t.Fatalf("last entry = %q, want g/p999", got[999])
	}
}

func TestRecentBrokenJSONErrorHidesContentAndDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secretdir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "recent.json")
	for _, body := range []string{"SECRET_FRAGMENT", `{"work":"SECRET_FRAGMENT"}`, `{"work":[SECRET_FRAGMENT]}`} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		r := Recent{Path: p}
		_, lerr := r.List("work")
		checkParseError(t, body, lerr)
		checkParseError(t, body, r.Add("work", "g/p"))
	}
}

func checkParseError(t *testing.T, body string, err error) {
	t.Helper()
	const want = "recent.json: not valid JSON"
	if err == nil || err.Error() != want {
		t.Fatalf("body %q: err = %v, want %q", body, err, want)
	}
	if strings.Contains(err.Error(), "SECRET_FRAGMENT") || strings.Contains(err.Error(), "secretdir") {
		t.Fatalf("err leaked path or content: %q", err)
	}
	if errors.Unwrap(err) != nil {
		t.Fatalf("err wraps raw json error: %v", errors.Unwrap(err))
	}
}

func TestDefaultPathsIgnoreRelativeXDGStateHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	dir := filepath.Join(home, ".local", "state", app.Name)
	for _, rel := range []string{"state", ".", "./x", "../x", " "} {
		t.Setenv("XDG_STATE_HOME", rel)
		r, err := DefaultRecent()
		if err != nil || r.Path != filepath.Join(dir, "recent.json") {
			t.Fatalf("%q: recent = %+v, err %v", rel, r, err)
		}
		writeDefaults(t, rel)
		for _, name := range []string{"play.json", "celebrated.json"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Fatalf("%q: %s not under home: %v", rel, name, err)
			}
		}
		if entries, _ := os.ReadDir("."); len(entries) != 0 {
			t.Fatalf("%q: files landed in the working directory: %v", rel, entries)
		}
	}
}

// writeDefaults makes the default best and celebrated stores write their files.
func writeDefaults(t *testing.T, rel string) {
	t.Helper()
	b, err := DefaultBest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Record("snake", 3); err != nil {
		t.Fatalf("%q: %v", rel, err)
	}
	c, err := DefaultCelebrated()
	if err != nil {
		t.Fatal(err)
	}
	c.FirstToday(time.Now())
}
