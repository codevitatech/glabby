package play

const botLook = 24 // cells ahead the bot inspects

// Bot makes one decision for the coming tick: it picks the lane with the best
// look-ahead value, avoiding freezes and flaky jobs that will be red when
// they arrive. Call it before Step; tests and an idle demo use it.
func Bot(g *Game) {
	if g.over != "" {
		return
	}
	speed := 0.9 + 0.8*float64(g.tick)/Ticks
	var val [Lanes]float64
	for _, o := range g.objs {
		if o.X > hit1+botLook || o.X+o.W <= hit0 {
			continue
		}
		val[o.Lane] += botValue(g.tick, speed, o)
	}
	best := g.lane
	for l := range Lanes {
		if val[l] > val[best] {
			best = l
		}
	}
	g.Lane(best - g.lane)
}

// botValue rates one object ahead: rewards for chips and green flaky jobs,
// a penalty for hazards that grows steeply as they get close.
func botValue(tick int, speed float64, o Object) float64 {
	eta := 0
	if o.X > hit1 {
		eta = int(float64(o.X-hit1) / speed)
	}
	// A flaky job counts as green only when it stays green while it
	// overlaps the car, from arrival until it has passed.
	greenAll := true
	for k := eta; k <= eta+int(float64(o.W+hit1-hit0)/speed)+1; k++ {
		o.tick = tick + k
		greenAll = greenAll && o.Green()
	}
	mul := float64(Mult[o.Lane])
	switch {
	case o.Kind == OK:
		return 10 * mul
	case o.Kind == Flaky && greenAll:
		return 25 * mul
	}
	return -1000 / float64(1+eta*eta)
}
