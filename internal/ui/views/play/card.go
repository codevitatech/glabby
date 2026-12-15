package play

import (
	"fmt"
	"strconv"
	"time"

	"github.com/charmbracelet/lipgloss"

	"gitlab.com/codevita-solutions/glabby/internal/model"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

// cardKind is the modal card on top of the scene, if any.
type cardKind int

const (
	cardNone cardKind = iota
	cardPause
	cardPipeline
	cardOver
)

// statusWord is the user-facing word of a terminal pipeline status.
func statusWord(s model.Status) string {
	if s == model.StatusSuccess {
		return "passed"
	}
	return string(s)
}

func plural(n int) string {
	if n == 1 {
		return "1 rollback"
	}
	return strconv.Itoa(n) + " rollbacks"
}

// cardBox renders the lines of a card as a rounded, centred box. The first
// line is the title, the last the keys.
func cardBox(lines []string) string {
	for i, l := range lines {
		switch i {
		case 0:
			lines[i] = theme.Accent.Bold(true).Render(l)
		case len(lines) - 1:
			lines[i] = theme.Dim.Render(l)
		}
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(theme.ColorBorder).
		Padding(0, 2).Align(lipgloss.Center).
		Render(lipgloss.JoinVertical(lipgloss.Center, lines...))
}

// card returns the box for the view's current card, "" when none.
func (v *View) card() string {
	s := v.game.Snapshot()
	tail := []string{"score " + strconv.Itoa(s.Score)}
	if v.deps.Best != nil {
		tail = append(tail, "best "+strconv.Itoa(v.best))
		if v.newBest {
			tail[1] = "new best"
		}
	}
	switch v.shown {
	case cardPause:
		return cardBox([]string{"paused", "", "[space] Resume  [r] Again  [esc] Pipeline"})
	case cardPipeline:
		lines := []string{fmt.Sprintf("pipeline #%d %s", v.w.IID, statusWord(v.pipeStatus))}
		if v.pipeDur > 0 {
			lines = append(lines, v.pipeDur.Round(time.Second).String())
		}
		return cardBox(append(append(lines, tail...), "", "[enter] Pipeline  [c] Continue  [r] Again"))
	case cardOver:
		return cardBox(append(append(overLines(s), tail...), "", "[r] Again  [enter] Pipeline"))
	}
	return ""
}

// overLines are the head of the game-over card.
func overLines(s Snapshot) []string {
	if s.Over == OverIncident {
		return []string{"incident", "at " + clock(s.Tick)}
	}
	lines := []string{"17:00 · weekend", "no rollback"}
	if s.Hits > 0 {
		lines[1] = plural(s.Hits)
	}
	if s.Bonus > 0 {
		lines = append(lines, "weekend bonus +"+strconv.Itoa(s.Bonus))
	}
	return lines
}
