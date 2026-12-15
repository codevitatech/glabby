package play

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	minW, minH = 60, 20 // smallest terminal the game runs in
	maxSky     = 10     // sky rows at most; they shrink first
	laneRows   = 4      // divider plus three rows
	roadRows   = Lanes * laneRows
	hudRows    = 1
	barCells   = 20
	wideHUD    = 90
)

// noColor reports the NO_COLOR convention at render time.
func noColor() bool { return os.Getenv("NO_COLOR") != "" }

// carPixels is the 10 x 4 pixel car, nose to the right: roof D, glass I,
// body A, brake light F, headlight P, tyres D.
var carPixels = [4]string{
	"...DDDD...",
	"FAAIIIIAAP",
	"FAAAAAAAAP",
	".DD....DD.",
}

func carColor(b byte) lipgloss.Color {
	switch b {
	case 'A':
		return theme.ColorAccent
	case 'I':
		return theme.ColorInfo
	case 'D':
		return theme.ColorDim
	case 'F':
		return theme.ColorFail
	case 'P':
		return theme.ColorPending
	}
	return ""
}

// clock is the in-game time: 16:00 at the start, 17:00 at Ticks.
func clock(tick int) string {
	if tick >= Ticks {
		return "17:00"
	}
	return fmt.Sprintf("16:%02d", tick*60/Ticks)
}

// hud is the one-line status row.
func hud(s Snapshot, width, best int, showBest bool) string {
	acc, dim := theme.Accent, theme.Dim
	parts := []string{acc.Bold(true).Render(clock(s.Tick))}
	if width >= wideHUD {
		f := min(s.Tick*barCells/Ticks, barCells)
		parts = append(parts, acc.Render(strings.Repeat("▰", f))+dim.Render(strings.Repeat("▱", barCells-f))+" "+dim.Render("17:00"))
	}
	lives := max(maxHits-1-s.Hits, 0)
	parts = append(parts, dim.Render("rollbacks ")+theme.Warn.Render(strings.Repeat("●", lives)+strings.Repeat("○", maxHits-1-lives)))
	parts = append(parts, "score "+acc.Bold(true).Render(strconv.Itoa(s.Score)))
	if width >= wideHUD && showBest {
		parts = append(parts, dim.Render("best "+strconv.Itoa(max(best, 0))))
	}
	return ansi.Truncate(strings.Join(parts, "  "), width, "")
}

// scene paints sky and road for a body of width x rows and returns its lines.
func scene(s Snapshot, width, rows int) []string {
	sky := min(maxSky, max(rows-hudRows-roadRows, 0))
	g := newGrid(width, sky+roadRows)
	paintSky(g, sky, s)
	paintRoad(g, sky, s)
	return g.lines()
}

func hash(a, b int) uint32 {
	h := uint32(a&0xffff)*2654435761 ^ uint32(b&0xffff)*40503
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	return h
}

// skyPixel is the colour of sky pixel (x, y), "" for open sky: the sun, then
// two city layers on top, back to front.
func skyPixel(x, y, ph, sx, sy, pct int, dist int) lipgloss.Color {
	var c lipgloss.Color
	if dx, dy := x-sx, y-sy; dx*dx+dy*dy <= 9 {
		c = theme.ColorAccent2
	}
	for _, l := range [2]struct {
		div, maxH int
		body      lipgloss.Color
	}{{3, ph * 3 / 5, theme.ColorBorder}, {2, ph * 2 / 5, theme.ColorDim}} {
		wx := x + dist/l.div
		h := 2 + int(hash(wx/7, l.maxH)%uint32(max(l.maxH-1, 1))) //nolint:gosec // a small positive modulus
		if wx%7 == 6 || y < ph-h {
			continue
		}
		c = l.body
		if wx%3 == 1 && y%3 == 1 && int(hash(wx, y)%100) >= pct {
			c = theme.ColorPending
		}
	}
	return c
}

// paintSky draws the sun and two scrolling city layers; windows go dark as the
// afternoon runs out.
func paintSky(g *grid, rows int, s Snapshot) {
	ph := rows * 2
	frac := float64(s.Tick) / Ticks
	sx, sy, pct := g.w*3/4, int(float64(ph)*(0.25+0.55*frac)), int(frac*100)
	for y := range rows {
		for x := range g.w {
			g.pixels(x, y,
				skyPixel(x, 2*y, ph, sx, sy, pct, s.Distance),
				skyPixel(x, 2*y+1, ph, sx, sy, pct, s.Distance))
		}
	}
}

// paintRoad draws the lanes, objects, finish line and the car.
func paintRoad(g *grid, y0 int, s Snapshot) {
	for lane := range Lanes {
		paintLane(g, y0+lane*laneRows, lane, lane == s.Lane)
	}
	if left := Ticks - s.Tick; left <= 60 {
		paintFinish(g, y0, hit1+int(float64(left)*1.7))
	}
	for _, o := range s.Objects {
		paintObject(g, y0+o.Lane*laneRows, o)
	}
	paintCar(g, y0, s)
}

// paintLane draws a lane's divider with its name and multiplier; the current
// lane is bold and gets the selection background.
func paintLane(g *grid, y, lane int, cur bool) {
	for x := range g.w {
		g.put(x, y, '─', theme.ColorBorder, "", false)
	}
	label, fg := fmt.Sprintf(" %s ×%d ", LaneNames[lane], Mult[lane]), theme.ColorDim
	if cur {
		fg = theme.ColorAccent
		g.fillBg(0, y+1, g.w, y+laneRows, theme.ColorSelected)
	}
	g.text(2, y, label, fg, "", cur)
}

// paintFinish draws the two-column checker finish line at x.
func paintFinish(g *grid, y0, x int) {
	for dx := range 2 {
		for y := y0; y < y0+roadRows; y++ {
			if (dx+y)%2 == 0 {
				g.put(x+dx, y, '█', theme.ColorAccent2, "", false)
			} else {
				g.put(x+dx, y, '░', theme.ColorDim, "", false)
			}
		}
	}
}

func paintObject(g *grid, y int, o Object) {
	if o.Kind == Freeze {
		for r := 1; r <= 3; r++ {
			for i := range o.W {
				ch := '▚'
				if (i+r)%2 == 1 {
					ch = '▞'
				}
				g.put(o.X+i, y+r, ch, theme.ColorPending, "", false)
			}
		}
		g.text(o.X+2, y+2, " FREEZE ", theme.ColorOnAccent, theme.ColorPending, true)
		return
	}
	mark, bg := "✓", theme.ColorOK
	if !o.Green() {
		mark, bg = "✕", theme.ColorFail
	}
	g.text(o.X, y+2, " "+mark+" "+o.Name+" ", theme.ColorOnAccent, bg, false)
}

func paintCar(g *grid, y0 int, s Snapshot) {
	top := y0 + int(math.Round(laneRows*s.CarY)) + 1
	blink := s.Grace > 0 && (s.Tick/2)%2 == 0 // hidden half of the time in grace
	switch {
	case blink:
	case noColor():
		g.text(carCol, top+1, "[o=o>", "", "", false)
	default:
		for r := range 2 {
			for x := range carWidth {
				g.pixels(carCol+x, top+r, carColor(carPixels[2*r][x]), carColor(carPixels[2*r+1][x]))
			}
		}
	}
	if s.MsgLeft > 0 && s.Message != "" {
		fg := theme.ColorOK
		if strings.HasPrefix(s.Message, "rollback") {
			fg = theme.ColorFail
		}
		g.text(carCol+carWidth+1, top, s.Message, fg, "", true)
	}
}
