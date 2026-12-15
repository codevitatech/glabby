package ui

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"gitlab.com/codevita-solutions/glabby/internal/experiments"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

// LightsMsg tells the top view that the December lights chase for Frames ticks
// (the carol's length). The pipeline graph lights its stage arrows.
type LightsMsg struct {
	Frames int
}

const (
	lightColours = 6 // fail, pending, ok, running, manual, info
	lightEvery   = 4 // one bulb every 4 cells of the rule
	lightFirst   = 2 // the first bulb's cell
	lightStep    = 3 // ticks per chase step
	lightBulb    = "•"
)

// LightColor is the theme role of colour n (mod 6): red, yellow, green, blue,
// purple, cyan. Roles, not fixed colours, so every theme and NO_COLOR apply.
func LightColor(n int) lipgloss.Color {
	switch ((n % lightColours) + lightColours) % lightColours {
	case 0:
		return theme.ColorFail
	case 1:
		return theme.ColorPending
	case 2:
		return theme.ColorOK
	case 3:
		return theme.ColorRunning
	case 4:
		return theme.ColorManual
	default:
		return theme.ColorInfo
	}
}

// LightAt is the colour of bulb n at tick frame f. Still, bulb n has colour n;
// moving, the colours step one bulb every 3 ticks, forward for dir 1 and
// backward for dir -1.
func LightAt(n, f, dir int, moving bool) int {
	if moving {
		n -= dir * (f / lightStep)
	}
	return ((n % lightColours) + lightColours) % lightColours
}

// LightBulb is bulb n at tick frame f.
func LightBulb(n, f, dir int, moving bool) string {
	return lipgloss.NewStyle().Foreground(LightColor(LightAt(n, f, dir, moving))).Render(lightBulb)
}

// LightRule is a rule of width cells: the border wire with a bulb every 4 cells.
func LightRule(width, f int, moving bool) string {
	var b strings.Builder
	wire := 0
	flush := func() {
		if wire > 0 {
			b.WriteString(theme.Border.Render(strings.Repeat("─", wire)))
			wire = 0
		}
	}
	for x := range max(width, 0) {
		if x%lightEvery != lightFirst {
			wire++
			continue
		}
		flush()
		b.WriteString(LightBulb(x/lightEvery, f, 1, moving))
	}
	flush()
	return b.String()
}

// lights reports whether the December lights are on at now and tick frame,
// and whether they still chase: on from a December celebration until the
// calendar day ends in now's location, chasing while its carol plays. Kept in
// memory only.
func (c *celebState) lights(now time.Time, frame int) (on, moving bool) {
	if c.lit.IsZero() {
		return false, false
	}
	y1, m1, d1 := c.lit.In(now.Location()).Date()
	y2, m2, d2 := now.Date()
	if y1 != y2 || m1 != m2 || d1 != d2 {
		return false, false
	}
	return true, c.kind == CelebrateDecember && c.active(frame)
}

// decemberLights is lights for the shell's clock and frame, with celebrate on.
func (s *Shell) decemberLights() (on, moving bool) {
	if !s.deps.Experiment(experiments.Celebrate) {
		return false, false
	}
	return s.celeb.lights(s.celeb.clock(), s.frame)
}
