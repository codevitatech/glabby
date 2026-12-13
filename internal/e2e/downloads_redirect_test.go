//go:build linux

package e2e

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// followed says what the app does with each kind of redirect target of a
// download: it follows a hop to another https place (host name, port,
// userinfo), without the token, and refuses a hop down to http.
var followed = map[string]bool{"other port": true, "other host name": true, "userinfo": true, "http scheme": false}

// TestDownloadRedirectsToStorageWithoutTheToken redirects the job log, an
// artifact and a package file to object storage on other places.
func TestDownloadRedirectsToStorageWithoutTheToken(t *testing.T) {
	t.Parallel()
	routes := []struct {
		name string
		kind fileKind
	}{
		{"trace", fileKind{"trace", "trace", []string{"?#1428", "\r", "?compile", "\r"}, nil}},
		{"artifact", artifactKind},
		{"package", packageKind},
	}
	for _, r := range routes {
		for _, kind := range redirectKinds {
			for _, status := range []int{302, 307} {
				t.Run(r.name+"/"+kind+" "+strconv.Itoa(status), func(t *testing.T) {
					t.Parallel()
					rw := newRedirectWorld(t, func(rw *redirectWorld) responder {
						red := redirectTo(r.kind.route, status, rw.target(kind))
						if r.kind.list == nil {
							return red
						}
						return both(r.kind.list("data.txt", []byte(storageBody)), red)
					})
					checkStorageRedirect(t, rw, r.kind, kind)
				})
			}
		}
	}
}

func TestStorageRedirectBackToGitLab(t *testing.T) {
	t.Parallel()
	rw := newRedirectWorld(t, func(rw *redirectWorld) responder {
		return redirectTo("trace", 302, rw.otherTLS.url()+"/storage/x")
	})
	rw.otherTLS.script = func(_ string, w http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path != "/storage/x" {
			return false
		}
		w.Header().Set("Location", rw.gl.url()+"/storage/back")
		w.WriteHeader(http.StatusFound)
		return true
	}
	s := rw.start()
	s.mustSeeUI(8 * time.Second)
	s.drive([]string{"?#1428", "\r", "?compile", "\r"})
	s.mustSee("STORAGE-OK", 6*time.Second)
	if n := rw.gl.count("other:GET /storage/back"); n != 1 {
		t.Fatalf("GitLab saw %d storage return requests; want one", n)
	}
	if bad := rw.leaks("other port"); len(bad) != 0 {
		t.Fatalf("token leaked to storage: %v", bad)
	}
	cleanScreen(t, s, false)
	s.quit()
}

func checkStorageRedirect(t *testing.T, rw *redirectWorld, fk fileKind, kind string) {
	t.Helper()
	var s *session
	var mark int
	if fk.list == nil {
		s = rw.start()
		s.mustSeeUI(8 * time.Second)
		s.drive(fk.keys)
	} else {
		s, mark = fk.begin(rw.world)
	}
	waitCount(t, rw.gl, fk.route) // the redirect was served
	want := followed[kind]
	if fk.list == nil {
		if got := s.waitText("STORAGE-OK", 4*time.Second); got != want {
			t.Fatalf("trace from storage shown=%v, want %v", got, want)
		}
	} else if got := s.outcome(mark, 8*time.Second); (got == "saved") != want {
		t.Fatalf("download outcome %q, followed should be %v", got, want)
	}
	if bad := rw.leaks(kind); len(bad) != 0 {
		t.Fatalf("token leaked: %v", bad)
	}
	other := rw.otherTLS.count("") + rw.otherHTTP.count("")
	if kind == "http scheme" && rw.otherHTTP.count("") != 0 {
		t.Fatal("a request went down to plain http")
	}
	if want && fk.list != nil && other == 0 && kind == "other port" {
		t.Fatal("the redirect was never followed")
	}
	if strings.Contains(string(s.rawOut()), leakProbePart) {
		t.Fatal("token on screen")
	}
	cleanScreen(t, s, true)
	s.quit()
}
