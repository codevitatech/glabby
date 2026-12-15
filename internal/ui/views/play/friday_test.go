package play

import (
	"reflect"
	"testing"
)

const testWidth = 80

func runBot(seed uint32) *Game {
	g := NewGame(seed, testWidth)
	for g.over == "" {
		Bot(g)
		g.Step()
	}
	return g
}

func TestDeterministic(t *testing.T) {
	run := func() []Snapshot {
		g := NewGame(42, testWidth)
		var out []Snapshot
		for i := 0; g.over == ""; i++ {
			if i%7 == 0 {
				g.Lane(i%3 - 1)
			}
			g.Step()
			out = append(out, g.Snapshot())
		}
		return out
	}
	if a, b := run(), run(); !reflect.DeepEqual(a, b) {
		t.Fatal("same seed and inputs gave different snapshots")
	}
	if reflect.DeepEqual(NewGame(1, testWidth).Snapshot(), NewGame(2, testWidth).Snapshot()) {
		t.Fatal("different seeds gave the same first snapshot")
	}
}

func hazardAt(s Snapshot, lane int) bool {
	for _, o := range s.Objects {
		if o.Lane == lane && o.Kind != OK && o.X <= hit1 && o.X+o.W > hit0 {
			return true
		}
	}
	return false
}

// step returns the lanes reachable after this tick: clear of freezes and
// flaky jobs (either face) over the car's columns, one lane per tick from a
// lane reachable on the previous tick.
func step(s Snapshot, reach [Lanes]bool) (next [Lanes]bool, ok bool) {
	for l := range Lanes {
		if hazardAt(s, l) {
			continue
		}
		for d := -1; d <= 1; d++ {
			if p := l + d; p >= 0 && p < Lanes && reach[p] {
				next[l], ok = true, true
			}
		}
	}
	return next, ok
}

// TestEscapable: for 500 seeds, at every tick a car that may move one lane
// per tick can follow clear lanes from the start lane to the end.
func TestEscapable(t *testing.T) {
	for seed := range uint32(500) {
		g := NewGame(seed, testWidth)
		reach := [Lanes]bool{false, true, false}
		for g.over == "" {
			g.Step()
			var ok bool
			if reach, ok = step(g.Snapshot(), reach); !ok {
				t.Fatalf("seed %d tick %d: no reachable clear lane", seed, g.tick)
			}
		}
	}
}

func TestSpeedAndEnd(t *testing.T) {
	g := NewGame(1, testWidth)
	if g.Snapshot().Distance != 0 {
		t.Fatal("distance starts at 0")
	}
	for range 600 {
		g.Step()
	}
	s := g.Snapshot()
	// 0.9 + 0.8*t/600 per tick sums to 540 + 0.8*600/2 = 780 cells.
	if s.Over == "" && (s.Tick != Ticks || s.Distance < 775 || s.Distance > 785) {
		t.Fatalf("end state %+v", s)
	}
	if g := runBot(5); g.Snapshot().Over == OverWeekend && g.Snapshot().Tick != Ticks {
		t.Fatal("weekend before 17:00")
	}
}

func place(g *Game, o Object) {
	g.objs = []Object{o}
	g.hits, g.grace, g.score = 0, 0, 0
}

func TestScoringPerLane(t *testing.T) {
	for lane, mul := range Mult {
		g := NewGame(1, testWidth)
		g.lane = lane
		place(g, Object{Lane: lane, X: hit1, W: 8, Kind: OK, Name: "lint"})
		g.moveCell()
		if g.score != 10*mul || len(g.objs) != 0 {
			t.Fatalf("lane %d: score %d objs %d", lane, g.score, len(g.objs))
		}
	}
}

func TestFlakyFaces(t *testing.T) {
	g := NewGame(1, testWidth)
	g.lane, g.tick = 2, 0
	place(g, Object{Lane: 2, X: hit1 + 1, W: 7, Kind: Flaky, Name: "e2e", phase: 0}) // green
	g.moveCell()
	if g.score != 75 || g.msg != "+75 caught green" {
		t.Fatalf("green: %d %q", g.score, g.msg)
	}
	place(g, Object{Lane: 2, X: hit1 + 1, W: 7, Kind: Flaky, Name: "e2e", phase: 6}) // red
	g.moveCell()
	if g.hits != 1 || g.msg != "rollback: flaky job" || len(g.objs) != 0 || g.over != "" {
		t.Fatalf("red: hits %d %q", g.hits, g.msg)
	}
}

func TestGraceAndIncident(t *testing.T) {
	g := NewGame(1, testWidth)
	g.lane = 0
	place(g, Object{Lane: 0, X: hit1, W: 12, Kind: Freeze, Name: "freeze"})
	g.moveCell()
	if g.hits != 1 || g.grace != graceLen || g.msg != "rollback: change freeze" || len(g.objs) != 1 {
		t.Fatalf("first hit: %+v", g.Snapshot())
	}
	g.moveCell()
	if g.hits != 1 {
		t.Fatal("hit during grace counted")
	}
	for want := 2; want <= maxHits; want++ {
		g.grace = 0
		g.moveCell()
		if g.hits != want {
			t.Fatalf("hits %d want %d", g.hits, want)
		}
	}
	if g.over != OverIncident {
		t.Fatalf("over %q", g.over)
	}
	g.Step()
	if g.tick != 0 {
		t.Fatal("stepped after the game ended")
	}
}

func TestWeekendBonusAndFriday(t *testing.T) {
	end := func(hits int) *Game {
		g := NewGame(3, testWidth)
		g.objs, g.next = nil, 1<<30
		g.tick, g.hits = Ticks-1, hits
		g.Step()
		return g
	}
	g := end(0)
	if g.over != OverWeekend || g.bonus != 500 || g.score != 500 {
		t.Fatalf("clean: %+v", g.Snapshot())
	}
	g.Finish(false)
	if g.bonus != 500 {
		t.Fatal("non-Friday changed the bonus")
	}
	g.Finish(true)
	g.Finish(true)
	if g.bonus != 1000 || g.score != 1000 {
		t.Fatalf("friday: %+v", g.Snapshot())
	}
	if g := end(1); g.bonus != 0 || g.score != 0 {
		t.Fatalf("with hit: %+v", g.Snapshot())
	}
}

func TestLaneClampAndSmoothing(t *testing.T) {
	g := NewGame(1, testWidth)
	g.Lane(-5)
	g.Lane(-1)
	if g.lane != 0 {
		t.Fatalf("lane %d", g.lane)
	}
	g.Lane(9)
	if g.lane != Lanes-1 {
		t.Fatalf("lane %d", g.lane)
	}
	g.Lane(-2)
	g.Step()
	if y := g.Snapshot().CarY; y != 0.5 {
		t.Fatalf("carY %v", y)
	}
}

func TestBotPlayable(t *testing.T) {
	incidents := 0
	for seed := range uint32(200) {
		if runBot(seed).over == OverIncident {
			incidents++
		}
	}
	t.Logf("bot incidents: %d/200", incidents)
	if incidents > 20 {
		t.Fatalf("bot hit an incident in %d of 200 games", incidents)
	}
}
