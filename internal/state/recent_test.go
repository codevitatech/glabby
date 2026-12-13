package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
