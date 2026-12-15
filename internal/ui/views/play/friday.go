// Package play holds the Labs game "Friday 17:00". The core in this file is
// pure: seeded, one Step per tick (ten per second), no I/O and no clock.
package play

// Game constants, ported from the approved design's prototype.
const (
	// Ticks is the game length: 60 s at 10 ticks per second.
	Ticks = 600
	// Lanes is the number of lanes (review, staging, production).
	Lanes = 3

	carCol    = 2
	carWidth  = 10
	hit0      = carCol + 2
	hit1      = carCol + carWidth - 1
	segLen    = 40
	blinkLen  = 6
	graceLen  = 15
	msgLen    = 12
	maxHits   = 4
	lastSpawn = 30 // no spawn in the last 3 s
)

// LaneNames are the lane labels, top to bottom.
var LaneNames = [Lanes]string{"review", "staging", "production"}

// Mult is the score multiplier per lane.
var Mult = [Lanes]int{1, 2, 3}

// Kind is the type of an obstacle or pickup.
type Kind int

// Object kinds.
const (
	OK Kind = iota
	Flaky
	Freeze
)

// Over values.
const (
	OverWeekend  = "weekend"
	OverIncident = "incident"
)

// Object is one thing on the road, as the renderer sees it.
type Object struct {
	Lane, X, W int
	Kind       Kind
	Name       string
	phase      int
	tick       int
}

// Green reports whether the object is harmless right now: a passing chip
// always, a flaky job on its green face, a freeze never.
func (o Object) Green() bool {
	switch o.Kind {
	case OK:
		return true
	case Flaky:
		return ((o.tick+o.phase)/blinkLen)%2 == 0
	}
	return false
}

// Snapshot is a copy of the game state for the renderer.
type Snapshot struct {
	Lane     int
	CarY     float64 // smoothed lane position
	Objects  []Object
	Score    int
	Hits     int
	Grace    int
	Message  string
	MsgLeft  int
	Tick     int
	Distance int
	Over     string
	Bonus    int
}

// Game is the whole state. Create it with NewGame.
type Game struct {
	rng     uint32
	width   int
	tick    int
	acc     float64
	dist    int
	lane    int
	carY    float64
	objs    []Object
	next    int // x of the next segment start
	safe    int // safe lane of the last spawned segment
	score   int
	hits    int
	grace   int
	msg     string
	msgLeft int
	over    string
	bonus   int
}

// NewGame starts a game for the given seed on a road width cells wide.
func NewGame(seed uint32, width int) *Game {
	if width < 20 {
		width = 20
	}
	g := &Game{rng: seed, width: width, lane: 1, carY: 1, safe: 1, next: width * 4 / 10}
	g.spawn()
	return g
}

// Lane moves the car by delta lanes (clamped); the change is immediate.
func (g *Game) Lane(delta int) {
	if g.over != "" {
		return
	}
	g.lane = min(max(g.lane+delta, 0), Lanes-1)
}

// Step advances one tick.
func (g *Game) Step() {
	if g.over != "" {
		return
	}
	g.acc += 0.9 + 0.8*float64(g.tick)/Ticks
	n := int(g.acc)
	g.acc -= float64(n)
	for i := 0; i < n && g.over == ""; i++ {
		g.moveCell()
	}
	switch target := float64(g.lane); {
	case g.carY < target:
		g.carY = min(g.carY+0.5, target)
	case g.carY > target:
		g.carY = max(g.carY-0.5, target)
	}
	g.grace = max(g.grace-1, 0)
	if g.msgLeft > 0 {
		g.msgLeft--
	}
	g.tick++
	g.spawn()
	if g.over == "" && g.tick >= Ticks {
		g.over = OverWeekend
		if g.hits == 0 {
			g.bonus = 500
			g.score += 500
		}
	}
}

// Finish applies the hidden real-Friday double of the weekend bonus. The
// caller passes the injected clock's verdict; it is idempotent.
func (g *Game) Finish(friday bool) {
	if friday && g.over == OverWeekend && g.bonus == 500 {
		g.bonus = 1000
		g.score += 500
	}
}

// Snapshot copies the state for rendering.
func (g *Game) Snapshot() Snapshot {
	objs := make([]Object, len(g.objs))
	for i, o := range g.objs {
		o.tick = g.tick
		objs[i] = o
	}
	return Snapshot{
		Lane: g.lane, CarY: g.carY, Objects: objs, Score: g.score, Hits: g.hits,
		Grace: g.grace, Message: g.msg, MsgLeft: g.msgLeft, Tick: g.tick, Distance: g.dist,
		Over: g.over, Bonus: g.bonus,
	}
}

func (g *Game) say(s string) { g.msg, g.msgLeft = s, msgLen }

// moveCell scrolls the world one cell and resolves collisions.
func (g *Game) moveCell() {
	g.dist++
	g.next--
	kept := g.objs[:0]
	for _, o := range g.objs {
		o.x(-1)
		if o.X+o.W <= 0 {
			continue
		}
		o.tick = g.tick
		if g.over == "" && o.Lane == g.lane && o.X <= hit1 && o.X+o.W > hit0 {
			if g.touch(o) {
				continue
			}
		}
		kept = append(kept, o)
	}
	g.objs = kept
}

func (o *Object) x(d int) { o.X += d }

// touch resolves a car/object overlap and reports whether the object is
// consumed.
func (g *Game) touch(o Object) bool {
	mul := Mult[o.Lane]
	switch {
	case o.Kind == OK:
		g.score += 10 * mul
		g.say(plus(10 * mul))
		return true
	case o.Kind == Flaky && o.Green():
		g.score += 25 * mul
		g.say(plus(25*mul) + " caught green")
		return true
	case g.grace > 0:
		return false
	}
	g.hits++
	g.grace = graceLen
	if o.Kind == Flaky {
		g.say("rollback: flaky job")
	} else {
		g.say("rollback: change freeze")
	}
	if g.hits >= maxHits {
		g.over = OverIncident
	}
	return o.Kind == Flaky
}

func plus(n int) string {
	d := []byte{}
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return "+" + string(d)
}
