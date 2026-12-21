package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.com/codevita-solutions/glabby/internal/download"
	"gitlab.com/codevita-solutions/glabby/internal/ratelimit"
)

func TestAPIGaugeEdgeStats(t *testing.T) {
	cases := []struct {
		name string
		st   ratelimit.Stats
		want string
	}{
		{"observed, zero limit", ratelimit.Stats{Observed: true, Limit: 0, Remaining: 5}, "API —"},
		{"observed, negative limit", ratelimit.Stats{Observed: true, Limit: -1, Remaining: 5}, "API —"},
		{"stale, zero limit", ratelimit.Stats{Limit: 0, Remaining: 5}, "API —"},
		{"remaining above limit", ratelimit.Stats{Observed: true, Limit: 100, Remaining: 500}, "API ▰▰▰▰▰▰ 500/100"},
		{"remaining negative", ratelimit.Stats{Observed: true, Limit: 100, Remaining: -7}, "API ▱▱▱▱▱▱ -7/100"},
		{"remaining zero", ratelimit.Stats{Observed: true, Limit: 100}, "API ▱▱▱▱▱▱ 0/100"},
		{"stale hides numbers", ratelimit.Stats{Limit: 100, Remaining: 500}, "API ▱▱▱▱▱▱ idle"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ansi.Strip(apiGauge(c.st)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestAPIGaugeReadableWithoutColour(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	for _, st := range []ratelimit.Stats{
		{Limit: 2000, Remaining: 1873},
		{Observed: true, Limit: 2000, Remaining: 1873},
		{},
	} {
		got := apiGauge(st)
		if strings.Contains(got, "\x1b") {
			t.Errorf("escapes without colour: %q", got)
		}
		if !strings.HasPrefix(got, "API ") {
			t.Errorf("lost its label: %q", got)
		}
	}
	if got := apiGauge(ratelimit.Stats{Limit: 2000}); !strings.HasSuffix(got, "idle") {
		t.Errorf("idle must be spelled out without colour: %q", got)
	}
}

func TestTopBarIdleWithDownloadFitsEveryWidth(t *testing.T) {
	m := download.New(t.TempDir(), true, 1<<30)
	s, _ := newTestShell(t, ratelimit.Stats{Limit: 2000, Remaining: 1873})
	s.deps.Downloads = m
	release := startDownloadWith(t, m)
	defer close(release)
	for _, w := range []int{80, 100, 118, 200} {
		s.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		bar := ansi.Strip(s.topBar())
		if ansi.StringWidth(bar) > w {
			t.Fatalf("%d cols: bar is %d wide: %q", w, ansi.StringWidth(bar), bar)
		}
		if !strings.Contains(bar, "↓ ") || !strings.Contains(bar, "idle") || !strings.Contains(bar, "⟳") {
			t.Fatalf("%d cols: want download, poll and idle: %q", w, bar)
		}
		if i, j := strings.Index(bar, "↓"), strings.Index(bar, "API"); i > j {
			t.Fatalf("%d cols: download must precede the API part: %q", w, bar)
		}
	}
}

func TestTopBarIdleWithSnowFits(t *testing.T) {
	s, _ := newTestShell(t, ratelimit.Stats{Limit: 2000, Remaining: 1873})
	s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	s.Update(CelebrateMsg{Kind: CelebrateDecember})
	bar := ansi.Strip(s.topBar())
	if ansi.StringWidth(bar) > 100 || !strings.Contains(bar, "idle") {
		t.Fatalf("snow + idle: %q", bar)
	}
}
