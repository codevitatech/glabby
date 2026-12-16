package consent_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.com/codevita-solutions/glabby/internal/ui/components/consent"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
	"gitlab.com/codevita-solutions/glabby/internal/ui/uitest"
)

func TestNoticeEnterAndEscContinue(t *testing.T) {
	for _, k := range []string{"enter", "esc"} {
		if got := consent.New().Update(uitest.Key(k)); got != consent.Yes {
			t.Fatalf("%s = %v, want Yes (counts on)", k, got)
		}
	}
	if !strings.Contains(ansi.Strip(consent.New().View(80)), "[ enter  ok, continue ]") {
		t.Fatal("continue button missing")
	}
}

func TestNoticeNTurnsOff(t *testing.T) {
	for _, k := range []string{"n", "N"} {
		if got := consent.New().Update(uitest.Key(k)); got != consent.No {
			t.Fatalf("%s = %v, want No (counts off)", k, got)
		}
	}
}

func TestNoticeYAnswersNothing(t *testing.T) {
	for _, k := range []string{"y", "Y"} {
		if got := consent.New().Update(uitest.Key(k)); got != consent.None {
			t.Fatalf("%s = %v, want None", k, got)
		}
	}
}

func TestNoticeKeys(t *testing.T) {
	cases := []struct {
		name string
		key  tea.Msg
		want consent.Result
	}{
		{"tab does nothing", uitest.Key("tab"), consent.None},
		{"right does nothing", uitest.Key("right"), consent.None},
		{"l does nothing", uitest.Key("l"), consent.None},
		{"space does nothing", uitest.Key("space"), consent.None},
		{"other keys do nothing", uitest.Key("q"), consent.None},
		{"a pasted enter does not answer", uitest.Paste("\n"), consent.None},
		{"a pasted n does not answer", uitest.Paste("n"), consent.None},
		{"an unbracketed multi-rune n does not answer", uitest.Key("nn"), consent.None},
		{"not a key", tea.WindowSizeMsg{Width: 1}, consent.None},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := consent.New().Update(tc.key); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConsentWidth(t *testing.T) {
	uitest.ForWidths(t, []int{80, 118, 200}, func(t *testing.T, w int) {
		lines := strings.Split(consent.New().View(w), "\n")
		for _, l := range lines {
			if got := ansi.StringWidth(l); got != consent.Width {
				t.Fatalf("line is %d wide, want %d: %q", got, consent.Width, ansi.Strip(l))
			}
		}
	})
}

func TestConsentFitsEverySize(t *testing.T) {
	m := consent.New()
	uitest.CheckScreen(t, func(w, h int) string {
		body := make([]string, h)
		return strings.Join(m.Overlay(body, w), "\n")
	})
}

func TestConsentText(t *testing.T) {
	uitest.Golden(t, "testdata/consent.golden", ansi.Strip(consent.New().View(80))+"\n")
}

func TestIgnoredShowsOnlyTheThreeFixedHints(t *testing.T) {
	cases := map[string]string{"enter": "wait a second, then press enter", "n": "wait a second, then press n", "esc": "wait a second, then press esc"}
	for key, want := range cases {
		m := consent.New()
		m.Ignored(uitest.Key(key))
		if !strings.Contains(ansi.Strip(m.View(80)), want) {
			t.Errorf("no %q after an ignored %s", want, key)
		}
	}
	for _, key := range []string{"q", "y", "tab", "Y", "yy", "space"} {
		m := consent.New()
		m.Ignored(uitest.Key(key))
		if strings.Contains(ansi.Strip(m.View(80)), "wait a second") {
			t.Errorf("a hint appeared for %q", key)
		}
	}
	m := consent.New()
	m.Ignored(uitest.Paste("n"))
	m.Ignored(tea.WindowSizeMsg{Width: 1})
	if strings.Contains(ansi.Strip(m.View(80)), "wait a second") {
		t.Error("a hint appeared for something that is not a key")
	}
}

func TestIgnoredReplacesTheHintAndIsNotAnAnswer(t *testing.T) {
	m := consent.New()
	m.Ignored(uitest.Key("enter"))
	m.Ignored(uitest.Key("n"))
	out := ansi.Strip(m.View(80))
	if strings.Contains(out, "then press enter") || !strings.Contains(out, "then press n") {
		t.Fatalf("the hint was not replaced:\n%s", out)
	}
	m.Ignored(uitest.Key("enter"))
	m.Ignored(uitest.Key("q")) // another swallowed key clears it
	if strings.Contains(ansi.Strip(m.View(80)), "wait a second") {
		t.Fatal("an unrelated key left the hint")
	}
	m.Ignored(uitest.Key("n"))
	m.ClearHint()
	if strings.Contains(ansi.Strip(m.View(80)), "wait a second") {
		t.Fatal("ClearHint left the hint")
	}
	if got := m.Update(uitest.Key("q")); got != consent.None {
		t.Fatalf("an ignored key turned into an answer: %v", got)
	}
}

// The hint takes the empty row above the buttons: the box does not change
// size, and every other row is the same.
func TestHintKeepsTheBoxTheSame(t *testing.T) {
	for _, w := range []int{80, 118} {
		plain := strings.Split(ansi.Strip(consent.New().View(w)), "\n")
		m := consent.New()
		m.Ignored(uitest.Key("esc"))
		hinted := strings.Split(ansi.Strip(m.View(w)), "\n")
		if len(plain) != len(hinted) {
			t.Fatalf("width %d: %d rows became %d", w, len(plain), len(hinted))
		}
		changed := 0
		for i := range plain {
			if ansi.StringWidth(plain[i]) != ansi.StringWidth(hinted[i]) {
				t.Fatalf("row %d changed width", i)
			}
			if plain[i] != hinted[i] {
				changed++
			}
		}
		if changed != 1 {
			t.Fatalf("width %d: %d rows differ, want only the hint row", w, changed)
		}
	}
}

func TestConsentHintText(t *testing.T) {
	m := consent.New()
	m.Ignored(uitest.Key("enter"))
	uitest.Golden(t, "testdata/consent_hint.golden", ansi.Strip(m.View(80))+"\n")
}

func TestConsentWithHintFitsEverySize(t *testing.T) {
	m := consent.New()
	m.Ignored(uitest.Key("esc"))
	uitest.CheckScreen(t, func(w, h int) string {
		body := make([]string, h)
		return strings.Join(m.Overlay(body, w), "\n")
	})
}

func TestConsentWithHintWidth(t *testing.T) {
	m := consent.New()
	m.Ignored(uitest.Key("esc"))
	uitest.ForWidths(t, []int{80, 118, 200}, func(t *testing.T, w int) {
		for _, l := range strings.Split(m.View(w), "\n") {
			if got := ansi.StringWidth(l); got != consent.Width {
				t.Fatalf("line is %d wide, want %d: %q", got, consent.Width, ansi.Strip(l))
			}
		}
	})
}

// With colours on, enter is the highlighted button and n is the dim one, and
// the sent and never labels are green and red.
func TestConsentColours(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev); _ = theme.Apply("") })
	for _, name := range []string{"", "tech-innovation"} {
		if err := theme.Apply(name); err != nil {
			t.Fatal(err)
		}
		out := consent.New().View(80)
		ok, off := theme.Badge.Render("[ enter  ok, continue ]"), theme.Dim.Render("[ n  turn off ]")
		if !strings.Contains(out, ok) {
			t.Errorf("theme %q: enter is not the highlighted button", name)
		}
		if !strings.Contains(out, off) || strings.Contains(out, theme.Badge.Render("[ n  turn off ]")) {
			t.Errorf("theme %q: n is highlighted", name)
		}
		sent := lipgloss.NewStyle().Foreground(theme.ColorOK).Bold(true).Render("sent")
		never := lipgloss.NewStyle().Foreground(theme.ColorFail).Bold(true).Render("never")
		if !strings.Contains(out, sent) || !strings.Contains(out, never) {
			t.Errorf("theme %q: the sent/never labels are not OK/Fail coloured", name)
		}
		if sent == never {
			t.Errorf("theme %q: the two label colours are the same", name)
		}
	}
}

// Without colours the default button carries a mark; with any colour profile
// the highlight is enough and the row is unchanged.
func TestNoticeNoColourMarksEnter(t *testing.T) {
	prev := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	const marked, plain = "[ n  turn off ]    > [ enter  ok, continue ] <", "[ n  turn off ]  [ enter  ok, continue ]"
	for profile, want := range map[termenv.Profile]string{
		termenv.Ascii: marked, termenv.ANSI: plain, termenv.ANSI256: plain, termenv.TrueColor: plain,
	} {
		lipgloss.SetColorProfile(profile)
		out := ansi.Strip(consent.New().View(80))
		if !strings.Contains(out, want) || strings.Contains(out, "> [ enter") != (want == marked) {
			t.Errorf("profile %v:\n%s", profile, out)
		}
	}
}

func TestConsentNeverRowHasNoIPAndNoteSaysWhy(t *testing.T) {
	out := ansi.Strip(consent.New().View(80))
	flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(out)), " ")
	if strings.Contains(flat, "never IP address") || strings.Contains(flat, "does not read") {
		t.Fatalf("old promise still on screen:\n%s", out)
	}
	want := "the counts carry no IP address; like any server, the receiver sees the address the connection comes from"
	if !strings.Contains(flat, want) {
		t.Fatalf("note missing:\n%s", out)
	}
}

// With less room the box drops spacers, then the note, then the links; the
// button row stays until nothing can fit, and Shown says when it is clipped.
func TestNoticeShrinksToKeepTheButtons(t *testing.T) {
	m := consent.New()
	for _, h := range []int{15, 13, 11, 10} {
		body := make([]string, h)
		out := ansi.Strip(strings.Join(m.Overlay(body, 80), "\n"))
		if !m.Shown(80, h) || !strings.Contains(out, "ok, continue") || !strings.Contains(out, "└") {
			t.Errorf("height %d: buttons or border clipped (shown=%v):\n%s", h, m.Shown(80, h), out)
		}
	}
	for _, h := range []int{3, 5, 7, 9} {
		if m.Shown(80, h) {
			t.Errorf("height %d reported as fully shown", h)
		}
	}
	if !m.Shown(80, 40) {
		t.Error("the full box does not fit 40 rows")
	}
}
