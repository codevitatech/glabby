package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.com/codevita-solutions/glabby/internal/poller"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

func TestLightRuleIsExactlyWidth(t *testing.T) {
	if got, want := ansi.Strip(LightRule(12, 0, false)), "──•───•───•─"; got != want {
		t.Fatalf("rule = %q, want %q", got, want)
	}
	if got := LightRule(0, 0, true); got != "" {
		t.Fatalf("zero width = %q", got)
	}
	if got := ansi.StringWidth(LightRule(101, 7, true)); got != 101 {
		t.Fatalf("width = %d, want 101", got)
	}
}

func TestLightAtChasesForward(t *testing.T) {
	for n := range 8 {
		if got := LightAt(n, 7, 1, false); got != n%lightColours {
			t.Fatalf("still bulb %d = %d, want %d", n, got, n%lightColours)
		}
	}
	cases := []struct{ n, f, dir, want int }{
		{0, 0, 1, 0},
		{1, 0, 1, 1},
		{1, 3, 1, 0}, // one step later bulb 1 has bulb 0's colour: the chase runs forward
		{1, 2, 1, 1}, // a step is 3 ticks
		{0, 3, 1, 5},
		{0, 3, -1, 1}, // backwards
		{5, 9, -1, 2},
	}
	for _, c := range cases {
		if got := LightAt(c.n, c.f, c.dir, true); got != c.want {
			t.Fatalf("LightAt(%d, %d, %d) = %d, want %d", c.n, c.f, c.dir, got, c.want)
		}
	}
}

func TestLightColoursAreThemeRolesAndNeighboursDiffer(t *testing.T) {
	t.Cleanup(func() { _ = theme.Apply("") })
	for _, name := range theme.Names() {
		if err := theme.Apply(name); err != nil {
			t.Fatal(err)
		}
		want := []any{theme.ColorFail, theme.ColorPending, theme.ColorOK, theme.ColorRunning, theme.ColorManual, theme.ColorInfo}
		for n := range lightColours {
			if LightColor(n) != want[n] {
				t.Fatalf("%s: colour %d = %v, want %v", name, n, LightColor(n), want[n])
			}
			if LightColor(n) == LightColor(n+1) {
				t.Fatalf("%s: bulbs %d and %d share %v", name, n, n+1, LightColor(n))
			}
		}
	}
}

func TestDecemberLightsLastUntilDayEnds(t *testing.T) {
	s, top := labShell(t, &spyCelebrator{d: time.Second}, labOn)
	clock := dec15
	s.celeb.now = func() time.Time { return clock }
	if strings.Contains(ansi.Strip(s.separator()), "•") {
		t.Fatal("lights before any celebration")
	}
	s.Update(CelebrateMsg{Kind: CelebrateDecember})
	if l, ok := top.got[len(top.got)-1].(LightsMsg); !ok || l.Frames != s.celeb.until {
		t.Fatalf("top view got %#v, want LightsMsg{%d}", top.got, s.celeb.until)
	}
	s.frame = 1
	if got, want := s.separator(), LightRule(s.width, 1, true); got != want {
		t.Fatalf("during the carol the rule = %q, want the chasing lights", ansi.Strip(got))
	}
	// After the carol the bulbs stay lit and still.
	s.frame = s.celeb.until + 40
	if got, want := s.separator(), LightRule(s.width, s.frame, false); got != want {
		t.Fatalf("after the carol = %q, want still lights", ansi.Strip(got))
	}
	// Busy: the sweep wins.
	s.inFlight = map[poller.Key]int{"k": 1}
	if strings.Contains(ansi.Strip(s.separator()), "•") {
		t.Fatal("lights over the busy sweep")
	}
	s.inFlight = nil
	// The next day they are gone.
	clock = clock.Add(24 * time.Hour)
	if strings.Contains(ansi.Strip(s.separator()), "•") {
		t.Fatal("lights on the next day")
	}
}

func TestProductionCelebrationHasNoLights(t *testing.T) {
	s, top := labShell(t, &spyCelebrator{d: time.Second}, labOn)
	s.celeb.now = func() time.Time { return dec15 }
	s.Update(CelebrateMsg{Kind: CelebrateProduction, Name: "production"})
	s.frame = 1
	if strings.Contains(ansi.Strip(s.separator()), "•") {
		t.Fatal("lights for a production deploy")
	}
	for _, m := range top.got {
		if _, ok := m.(LightsMsg); ok {
			t.Fatal("LightsMsg for a production deploy")
		}
	}
}

func TestLightRuleIsPlainWithoutColour(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	if r := LightRule(40, 5, true); strings.Contains(r, "\x1b") || ansi.Strip(r) != r {
		t.Fatalf("NO_COLOR rule has escapes: %q", r)
	}
}

func TestDecemberLightsUseLocalCalendarDay(t *testing.T) {
	ist := time.FixedZone("Europe/Istanbul", 3*60*60)
	cases := []struct {
		name    string
		lit, at time.Time
		on      bool
	}{
		// Same UTC date, next local day.
		{"after local midnight", time.Date(2026, 12, 15, 23, 30, 0, 0, ist), time.Date(2026, 12, 16, 0, 10, 0, 0, ist), false},
		// Different UTC dates, same local day.
		{"same local day", time.Date(2026, 12, 16, 1, 0, 0, 0, ist), time.Date(2026, 12, 16, 23, 0, 0, 0, ist), true},
	}
	for _, c := range cases {
		cs := celebState{lit: c.lit.UTC()}
		if on, _ := cs.lights(c.at, 0); on != c.on {
			t.Fatalf("%s: on = %v, want %v", c.name, on, c.on)
		}
	}
}

func TestDecemberLightsWhenTheCarolIsRefused(t *testing.T) {
	s, _ := labShell(t, &spyCelebrator{d: 3 * time.Second}, labOn)
	s.celeb.now = func() time.Time { return dec15 }
	s.Update(CelebrateMsg{Kind: CelebrateProduction, Name: "production"})
	s.frame = 5 // the production glint still runs
	s.Update(CelebrateMsg{Kind: CelebrateDecember, Toast: "✓ pipeline #4 passed · merry christmas"})
	if got, want := s.separator(), LightRule(s.width, s.frame, false); got != want {
		t.Fatalf("rule = %q, want still lights", ansi.Strip(got))
	}
}
