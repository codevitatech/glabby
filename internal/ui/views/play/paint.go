package play

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// cell is one terminal cell of the scene. Empty colours mean "leave unset".
type cell struct {
	r      rune
	fg, bg lipgloss.Color
	bold   bool
}

// grid is a cell canvas; the scene is painted into it and serialised once.
type grid struct {
	w, h int
	c    [][]cell
}

func newGrid(w, h int) *grid {
	g := &grid{w: w, h: h, c: make([][]cell, h)}
	for y := range g.c {
		g.c[y] = make([]cell, w)
		for x := range g.c[y] {
			g.c[y][x].r = ' '
		}
	}
	return g
}

func (g *grid) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= g.w || y >= g.h {
		return nil
	}
	return &g.c[y][x]
}

// put writes one rune; an empty bg keeps the background underneath.
func (g *grid) put(x, y int, r rune, fg, bg lipgloss.Color, bold bool) {
	if c := g.at(x, y); c != nil {
		keep := c.bg
		*c = cell{r: r, fg: fg, bg: bg, bold: bold}
		if bg == "" {
			c.bg = keep
		}
	}
}

// text writes s from x; every rune is one cell wide.
func (g *grid) text(x, y int, s string, fg, bg lipgloss.Color, bold bool) {
	for _, r := range s {
		g.put(x, y, r, fg, bg, bold)
		x++
	}
}

// fillBg sets the background of a rectangle.
func (g *grid) fillBg(x0, y0, x1, y1 int, bg lipgloss.Color) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if c := g.at(x, y); c != nil {
				c.bg = bg
			}
		}
	}
}

// pixels paints two vertically stacked pixels into one cell with half blocks.
// An empty colour is transparent.
func (g *grid) pixels(x, y int, top, bot lipgloss.Color) {
	switch {
	case top == "" && bot == "":
	case top == bot:
		g.put(x, y, '█', top, "", false)
	case bot == "":
		g.put(x, y, '▀', top, "", false)
	case top == "":
		g.put(x, y, '▄', bot, "", false)
	default:
		g.put(x, y, '▀', top, bot, false)
	}
}

// style is the lipgloss style of a cell's colours.
func (c cell) style() lipgloss.Style {
	st := lipgloss.NewStyle().Bold(c.bold)
	if c.fg != "" {
		st = st.Foreground(c.fg)
	}
	if c.bg != "" {
		st = st.Background(c.bg)
	}
	return st
}

// line serialises one row, one styled run per colour change.
func line(row []cell) string {
	var b, run strings.Builder
	var cur cell
	flush := func() {
		if run.Len() > 0 {
			b.WriteString(cur.style().Render(run.String()))
			run.Reset()
		}
	}
	for i, c := range row {
		if i == 0 || c.fg != cur.fg || c.bg != cur.bg || c.bold != cur.bold {
			flush()
			cur = c
		}
		run.WriteRune(c.r)
	}
	flush()
	return b.String()
}

// lines serialises the grid.
func (g *grid) lines() []string {
	out := make([]string, g.h)
	for y, row := range g.c {
		out[y] = line(row)
	}
	return out
}
