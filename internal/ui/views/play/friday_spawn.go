package play

var (
	okNames    = []string{"lint", "unit", "build", "scan", "image", "docs"}
	flakyNames = []string{"e2e", "smoke", "perf"}
)

const freezeWidth = 12

// float returns a uniform value in [0,1) from a 32-bit LCG (high bits only).
func (g *Game) float() float64 {
	g.rng = g.rng*1664525 + 1013904223
	return float64(g.rng>>8) / (1 << 24)
}

func (g *Game) intn(n int) int { return int(g.float() * float64(n)) }

// spawn lays out segments while the next one starts just off the right edge.
//
// Escapability (Review Focus 1): every segment has one safe lane holding at
// most a passing chip, and the safe lane of consecutive segments differs by
// at most one. Segments start segLen cells apart and the widest object is
// freezeWidth wide, so with jitter (<= 2) and the car window (hit1-hit0+1 = 8
// cells) two segments never overlap the car at once.
func (g *Game) spawn() {
	for g.next < g.width+4 && g.tick < Ticks-lastSpawn {
		g.spawnSegment(g.next)
		g.next += segLen
	}
}

func (g *Game) spawnSegment(at int) {
	var valid []int
	for l := g.safe - 1; l <= g.safe+1; l++ {
		if l >= 0 && l < Lanes {
			valid = append(valid, l)
		}
	}
	g.safe = valid[g.intn(len(valid))]
	late := float64(g.tick) / Ticks
	for lane := range Lanes {
		x := at + g.intn(3)
		if lane == g.safe {
			if g.float() < 0.8 {
				g.addOK(lane, x)
			}
			continue
		}
		fz := 0.24 + 0.2*late
		if lane == Lanes-1 {
			fz += 0.15 * late
		}
		switch r := g.float(); {
		case r < fz:
			g.objs = append(g.objs, Object{Lane: lane, X: x, W: freezeWidth, Kind: Freeze, Name: "freeze"})
		case r < fz+0.32:
			name := flakyNames[g.intn(len(flakyNames))]
			g.objs = append(g.objs, Object{Lane: lane, X: x, W: len(name) + 4, Kind: Flaky, Name: name, phase: g.intn(12)})
		case r < fz+0.55:
			g.addOK(lane, x)
		}
	}
}

func (g *Game) addOK(lane, x int) {
	name := okNames[g.intn(len(okNames))]
	g.objs = append(g.objs, Object{Lane: lane, X: x, W: len(name) + 4, Kind: OK, Name: name})
}
