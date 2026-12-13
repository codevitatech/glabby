package projects

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/gitlab/gitlabtest"
	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/state"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

// drainToasts runs cmd and follow-up commands on v, returning every ToastMsg emitted.
func drainToasts(v *View, cmd tea.Cmd) (*View, []ui.ToastMsg) {
	var toasts []ui.ToastMsg
	for _, msg := range uitest.Msgs(cmd) {
		if tm, ok := msg.(ui.ToastMsg); ok {
			toasts = append(toasts, tm)
			continue
		}
		nv, next := v.Update(msg)
		var more []ui.ToastMsg
		v, more = drainToasts(nv.(*View), next)
		toasts = append(toasts, more...)
	}
	return v, toasts
}

func newClientView(t *testing.T, c gitlab.Client) *View {
	t.Helper()
	rec := state.Recent{Path: filepath.Join(t.TempDir(), "recent.json"), Max: 10}
	d := ui.Deps{Client: c, Context: config.Context{Name: "work", Host: "gitlab.com"}, Recent: rec}
	v := newView(d, func() time.Time { return fixedNow })
	v.debounce = 0
	nv, _ := v.Update(ui.ResizeMsg{Width: 104, Height: 20})
	return nv.(*View)
}

func newHTTPClient(t *testing.T, h http.HandlerFunc) gitlab.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := gitlab.New(srv.URL, "glpat-test", gitlab.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTopLevelGroupsErrorToastsWhenPersonalRowExists(t *testing.T) {
	manyItems := "[" + strings.TrimSuffix(strings.Repeat("{},", 1005), ",") + "]"
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name:   "http 500 sanitised",
			status: http.StatusInternalServerError,
			body:   `{"message":"db down \u001b]52;c;ZXZpbA==\u0007\u001b[31mnow"}`,
			want:   "db down now",
		},
		{
			name:   "limit error",
			status: http.StatusOK,
			body:   manyItems,
			want:   "response has too many items",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runTopLevelGroupsErrorCase(t, tc.status, tc.body, tc.want)
		})
	}
}

func runTopLevelGroupsErrorCase(t *testing.T, status int, body, want string) {
	t.Helper()
	var recoverGroups atomic.Bool
	c := newHTTPClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/user") {
			_, _ = w.Write([]byte(`{"id":7,"username":"alice"}`))
			return
		}
		if recoverGroups.Load() {
			_, _ = w.Write([]byte(`[{"id":1,"full_path":"acme","name":"acme"}]`))
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})

	v := newClientView(t, c)
	v, toasts := drainToasts(v, v.Init())
	assertSingleLoadToast(t, toasts, "could not load groups: ", want)
	if !strings.Contains(screen(v), "alice (personal)") {
		t.Fatalf("personal row missing:\n%s", screen(v))
	}

	// Also verify direct groupsMsg arrival when the personal row is already loaded.
	_, err := c.ListGroups(context.Background(), "", "")
	nv, cmd := v.Update(groupsMsg{parent: "", err: err})
	v = nv.(*View)
	_, direct := drainToasts(v, cmd)
	assertSingleLoadToast(t, direct, "could not load groups: ", want)

	recoverGroups.Store(true)
	_, rcmd := press(v, "r")
	v, rtoasts := drainToasts(v, rcmd)
	if len(rtoasts) != 0 || !strings.Contains(screen(v), "▸ acme/") {
		t.Fatalf("retry toasts=%v screen:\n%s", rtoasts, screen(v))
	}
}

func assertSingleLoadToast(t *testing.T, toasts []ui.ToastMsg, prefix, substr string) {
	t.Helper()
	if len(toasts) != 1 {
		t.Fatalf("toasts = %#v, want 1", toasts)
	}
	got := toasts[0].Text
	if !strings.HasPrefix(got, prefix) || !strings.Contains(got, substr) {
		t.Fatalf("toast = %q, want prefix %q and %q", got, prefix, substr)
	}
	if strings.ContainsAny(got, "\x1b\x07\r\n") || strings.Contains(got, "52;") {
		t.Fatalf("unsanitised toast = %q", got)
	}
}

func TestSubgroupLoadErrorToastsWhenOtherRowsExist(t *testing.T) {
	t.Run("projects fail after groups load", func(t *testing.T) {
		c := fakeClient()
		c.ListGroupProjectsFn = func(_ context.Context, group, _ string) (model.Page[model.Project], error) {
			if group == "acme" {
				return model.Page[model.Project]{}, errors.New("proj \x1b[31m500\x1b[0m")
			}
			return model.Page[model.Project]{}, nil
		}
		v := newTestView(t, c)
		v, cmd := press(v, "enter")
		v, toasts := drainToasts(v, cmd)
		assertSingleLoadToast(t, toasts, "could not load projects: ", "proj 500")
		if !strings.Contains(screen(v), "▸ shop/") {
			t.Fatalf("loaded group row hidden:\n%s", screen(v))
		}
	})

	t.Run("groups fail when projects load", func(t *testing.T) {
		c := fakeClient()
		c.ListGroupsFn = func(_ context.Context, parent, _ string) (model.Page[model.Group], error) {
			if parent == "" {
				return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "acme", Name: "acme"}}}, nil
			}
			return model.Page[model.Group]{}, errors.New("subgroups \x1b]52;c;ZXZpbA==\x07\x1b[31m502\x1b[0m")
		}
		v := newTestView(t, c)
		v, cmd := press(v, "enter")
		v, toasts := drainToasts(v, cmd)
		assertSingleLoadToast(t, toasts, "could not load groups: ", "subgroups 502")
		if !strings.Contains(screen(v), "acme/site") {
			t.Fatalf("loaded project row hidden:\n%s", screen(v))
		}
	})
}

func TestEmptyLevelLoadErrorShowsInlineWithoutToast(t *testing.T) {
	c := fakeClient()
	c.ListGroupsFn = func(_ context.Context, parent, _ string) (model.Page[model.Group], error) {
		if parent == "" {
			return model.Page[model.Group]{}, errors.New("root 503")
		}
		return model.Page[model.Group]{}, nil
	}
	v := newClientView(t, c)
	v, toasts := drainToasts(v, v.Init())
	if len(toasts) != 0 {
		t.Fatalf("empty root emitted toast: %#v", toasts)
	}
	if got := v.emptyText(); got != "could not load: root 503" {
		t.Fatalf("emptyText = %q", got)
	}
	if !strings.Contains(screen(v), "could not load: root 503") {
		t.Fatalf("inline error missing:\n%s", screen(v))
	}

	// Deeper empty level where groups return 0 items and projects fail.
	c2 := fakeClient()
	c2.ListGroupsFn = func(_ context.Context, parent, _ string) (model.Page[model.Group], error) {
		if parent == "" {
			return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "empty", Name: "empty"}}}, nil
		}
		return model.Page[model.Group]{}, nil
	}
	c2.ListGroupProjectsFn = func(context.Context, string, string) (model.Page[model.Project], error) {
		return model.Page[model.Project]{}, errors.New("projects 503")
	}
	v2 := newTestView(t, c2)
	v2, cmd := press(v2, "enter")
	v2, toasts = drainToasts(v2, cmd)
	if len(toasts) != 0 || v2.emptyText() != "could not load: projects 503" {
		t.Fatalf("empty subgroup toasts=%#v emptyText=%q", toasts, v2.emptyText())
	}

	// Deeper empty level where groups fail first and projects succeed with 0 items.
	c3 := fakeClient()
	c3.ListGroupsFn = func(_ context.Context, parent, _ string) (model.Page[model.Group], error) {
		if parent == "" {
			return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "empty2", Name: "empty2"}}}, nil
		}
		return model.Page[model.Group]{}, errors.New("subgroups 503")
	}
	c3.ListGroupProjectsFn = func(context.Context, string, string) (model.Page[model.Project], error) {
		return model.Page[model.Project]{}, nil
	}
	v3 := newTestView(t, c3)
	v3, cmd = press(v3, "enter")
	v3, toasts = drainToasts(v3, cmd)
	if len(toasts) != 0 || v3.emptyText() != "could not load: subgroups 503" {
		t.Fatalf("empty2 subgroup toasts=%#v emptyText=%q", toasts, v3.emptyText())
	}
}

func TestLoadErrorForLeftLevelDoesNotToast(t *testing.T) {
	c := personalClient()
	c.ListGroupsFn = func(_ context.Context, parent, _ string) (model.Page[model.Group], error) {
		if parent == "" {
			return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "acme", Name: "acme"}}}, nil
		}
		return model.Page[model.Group]{}, errors.New("late groups 500")
	}
	c.ListGroupProjectsFn = func(context.Context, string, string) (model.Page[model.Project], error) {
		return model.Page[model.Project]{}, errors.New("late projects 500")
	}
	v := newTestView(t, c)
	v = do(v, "j") // move from personal row onto acme
	v, openCmd := press(v, "enter")
	if v.Title() != "projects › acme" {
		t.Fatalf("title = %q", v.Title())
	}
	// Leave acme before openCmd's replies arrive.
	v, escCmd := press(v, "esc")
	v, _ = drainToasts(v, escCmd)
	if v.Title() != "projects" {
		t.Fatalf("title after esc = %q", v.Title())
	}
	_, toasts := drainToasts(v, openCmd)
	if len(toasts) != 0 {
		t.Fatalf("reply for left level emitted toast: %#v", toasts)
	}

	// Personal projects failure from a previous context is also ignored.
	v = do(v, "k", "enter") // open personal level in current context "work"
	nv, staleCmd := v.Update(projectsMsg{cx: "old", group: personalKey, err: errors.New("stale 500")})
	_, staleToasts := drainToasts(nv.(*View), staleCmd)
	if len(staleToasts) != 0 {
		t.Fatalf("stale context emitted toast: %#v", staleToasts)
	}

	// A background failure on a parent level while inside a child must not toast on return.
	v2 := do(newTestView(t, fakeClient()), "enter", "enter") // root -> acme -> acme/shop
	nv, bgCmd := v2.Update(groupsMsg{parent: "acme", err: errors.New("parent 500")})
	v2, bgToasts := drainToasts(nv.(*View), bgCmd)
	v2 = do(v2, "esc") // back to acme, which already has shop and site rows
	nv, lateCmd := v2.Update(userMsg{cx: "work", user: model.User{ID: 7, Username: "alice"}})
	_, lateToasts := drainToasts(nv.(*View), lateCmd)
	if len(bgToasts) != 0 || len(lateToasts) != 0 {
		t.Fatalf("left parent level toasted: bg=%#v late=%#v", bgToasts, lateToasts)
	}
}

func TestRetryInFlightDoesNotToastStaleErrorWhenUserArrives(t *testing.T) {
	c := fakeClient()
	c.ListGroupsFn = func(context.Context, string, string) (model.Page[model.Group], error) {
		return model.Page[model.Group]{}, errors.New("initial 503")
	}
	v := newClientView(t, c)
	_ = v.Init() // sets gBusy, recentBusy and meBusy

	// Groups fail while fetchUser is still in flight (gPending=true, levelRows empty).
	nv, gcmd := v.Update(groupsMsg{parent: "", err: errors.New("initial 503")})
	v, toasts := drainToasts(nv.(*View), gcmd)
	if len(toasts) != 0 {
		t.Fatalf("premature toast = %#v", toasts)
	}

	// Pressing r starts a fresh groups fetch; user arriving meanwhile must not toast the old failure.
	c.ListGroupsFn = func(context.Context, string, string) (model.Page[model.Group], error) {
		return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "acme", Name: "acme"}}}, nil
	}
	v, rcmd := press(v, "r")
	nv, ucmd := v.Update(userMsg{cx: "work", user: model.User{ID: 7, Username: "alice"}})
	v, toasts = drainToasts(nv.(*View), ucmd)
	if len(toasts) != 0 {
		t.Fatalf("in-flight retry toasted stale error: %#v", toasts)
	}
	_, toasts = drainToasts(v, rcmd)
	if len(toasts) != 0 {
		t.Fatalf("successful retry toasted: %#v", toasts)
	}
}

func paginationErrorClient(failPage2 *bool) *gitlabtest.Fake {
	c := fakeClient()
	c.ListGroupsFn = func(_ context.Context, parent, page string) (model.Page[model.Group], error) {
		if parent != "" {
			return model.Page[model.Group]{}, nil
		}
		if page == "" {
			return model.Page[model.Group]{Items: []model.Group{{ID: 1, FullPath: "big", Name: "big"}}, Next: "2"}, nil
		}
		if *failPage2 {
			return model.Page[model.Group]{}, errors.New("groups page 2 boom")
		}
		return model.Page[model.Group]{Items: []model.Group{{ID: 2, FullPath: "more", Name: "more"}}}, nil
	}
	c.ListGroupProjectsFn = func(_ context.Context, group, page string) (model.Page[model.Project], error) {
		if group != "big" {
			return model.Page[model.Project]{}, nil
		}
		if page == "" {
			return model.Page[model.Project]{Items: []model.Project{{ID: 20, FullPath: "big/p1", Name: "p1"}}, Next: "2"}, nil
		}
		if *failPage2 {
			return model.Page[model.Project]{}, errors.New("projects page 2 boom")
		}
		return model.Page[model.Project]{Items: []model.Project{{ID: 21, FullPath: "big/p2", Name: "p2"}}}, nil
	}
	return c
}

func TestPaginationLoadErrorToastsAndKeepsLoadedRows(t *testing.T) {
	failPage2 := true
	c := paginationErrorClient(&failPage2)

	v := newTestView(t, c)
	v, cmd := press(v, "j") // cursor on last group row triggers page 2 of groups
	v, toasts := drainToasts(v, cmd)
	assertSingleLoadToast(t, toasts, "could not load groups: ", "groups page 2 boom")
	if !strings.Contains(screen(v), "▸ big/") {
		t.Fatalf("loaded group page 1 lost:\n%s", screen(v))
	}
	v = assertNoSecondJRefetch(t, v, c.CallNames)

	// Descend into big and trigger page 2 of projects.
	v = do(v, "enter")
	v, cmd = press(v, "j")
	v, toasts = drainToasts(v, cmd)
	assertSingleLoadToast(t, toasts, "could not load projects: ", "projects page 2 boom")
	if !strings.Contains(screen(v), "big/p1") {
		t.Fatalf("loaded project page 1 lost:\n%s", screen(v))
	}
	v = assertNoSecondJRefetch(t, v, c.CallNames)

	// r still retries both failed next pages.
	failPage2 = false
	v = do(v, "r")
	if !strings.Contains(screen(v), "big/p2") {
		t.Fatalf("retry did not load projects page 2:\n%s", screen(v))
	}
	v = do(v, "esc", "r")
	if !strings.Contains(screen(v), "▸ more/") {
		t.Fatalf("retry did not load groups page 2:\n%s", screen(v))
	}
}

func assertNoSecondJRefetch(t *testing.T, v *View, callNames func() []string) *View {
	t.Helper()
	before := len(callNames())
	v, cmd := press(v, "j")
	v, toasts := drainToasts(v, cmd)
	if len(callNames()) != before || len(toasts) != 0 {
		t.Fatalf("second j refetched: calls=%d->%d toasts=%#v", before, len(callNames()), toasts)
	}
	return v
}
