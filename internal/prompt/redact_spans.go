package prompt

import (
	"slices"
	"sort"
	"strings"
)

// The passes of redactWith rewrite the text one after another. The rules for
// escaped JSON and expanded variables (redact_extra.go) must only ever add to
// what they hide, so they do not rewrite anything a later pass reads: their
// spans follow the text through every pass and are masked last (#278, #283).

// span is a range [start, end) of the text.
type span struct{ start, end int }

// edit is one replacement: s[start:end] became n bytes at newStart.
type edit struct {
	span
	newStart, n int
}

// tracker carries the markers made so far and the spans still to mask through
// the replacements of each pass.
type tracker struct {
	edits        []edit // of the running pass, left to right
	delta        int
	marks, extra []span
	history      [][]edit // the edits of every pass so far, in order
	reruns       int      // runs of the passes on the text without emphasis
}

// replaced records that the running pass put n bytes in place of s[start:end].
func (t *tracker) replaced(start, end, n int) {
	t.edits = append(t.edits, edit{span{start, end}, start + t.delta, n})
	t.delta += n - (end - start)
}

// position maps a position of the pass's input to its output; inside a replaced
// range it moves to the start, or for the end of a span to the end, of the
// marker.
func (t *tracker) position(p int, isEnd bool) int {
	i := sort.Search(len(t.edits), func(i int) bool {
		return t.edits[i].start > p || isEnd && t.edits[i].start == p
	})
	if i == 0 {
		return p
	}
	e := t.edits[i-1]
	switch {
	case p >= e.end:
		return p - e.end + e.newStart + e.n
	case isEnd:
		return e.newStart + e.n
	default:
		return e.newStart
	}
}

// commit ends a pass.
func (t *tracker) commit() {
	if len(t.edits) == 0 {
		return
	}
	move := func(spans []span) {
		for i, v := range spans {
			spans[i] = span{t.position(v.start, false), t.position(v.end, true)}
		}
	}
	move(t.extra)
	move(t.marks)
	made := make([]span, 0, len(t.edits)+len(t.marks))
	for _, e := range t.edits {
		made = append(made, span{e.newStart, e.newStart + e.n})
	}
	t.marks = union(append(made, t.marks...))
	t.keep()
}

// keep moves the running pass's edits to the history.
func (t *tracker) keep() {
	t.history = append(t.history, slices.Clone(t.edits))
	t.edits, t.delta = t.edits[:0], 0
}

// union sorts spans and joins the overlapping ones.
func union(spans []span) []span {
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	out := spans[:0]
	for _, v := range spans {
		if n := len(out); n > 0 && v.start < out[n-1].end {
			out[n-1].end = max(out[n-1].end, v.end)
			continue
		}
		out = append(out, v)
	}
	return out
}

// group is a run of markers and spans to mask that overlap or touch.
type group struct {
	span
	marks, markEnd int
	grows          bool // a span reaches outside the markers
}

// overlay masks the spans left to mask. A span that overlaps or touches a
// marker becomes one marker with it, counted once.
func (t *tracker) overlay(s, marker string, total int) (string, int) {
	if len(t.extra) == 0 {
		return s, total
	}
	var out strings.Builder
	last := 0
	for _, g := range t.groups() {
		if !g.grows {
			continue
		}
		out.WriteString(s[last:g.start])
		out.WriteString(marker)
		t.replaced(g.start, g.end, len(marker))
		last = g.end
		total += 1 - g.marks
	}
	t.keep()
	out.WriteString(s[last:])
	return out.String(), total
}

func (t *tracker) groups() []group {
	type item struct {
		span
		mark bool
	}
	items := make([]item, 0, len(t.marks)+len(t.extra))
	for _, m := range t.marks {
		items = append(items, item{m, true})
	}
	for _, x := range t.extra {
		items = append(items, item{x, false})
	}
	// A marker goes before a span with the same start, to hold it.
	slices.SortStableFunc(items, func(a, b item) int { return a.start - b.start })
	var groups []group
	for _, v := range items {
		if n := len(groups); n == 0 || v.start > groups[n-1].end {
			groups = append(groups, group{span: v.span, markEnd: -1})
		}
		g := &groups[len(groups)-1]
		g.end = max(g.end, v.end)
		if v.mark {
			g.marks++
			g.markEnd = v.end
		} else if v.end > g.markEnd {
			g.grows = true
		}
	}
	return groups
}

// redactWith is Redact with a chosen marker.
func redactWith(s, marker string) (string, int) {
	return redactPasses(s, marker, true)
}

// redactPasses runs every pass; with extra false, without the rules of
// redact_extra.go, which the tests compare with.
func redactPasses(s, marker string, extra bool) (string, int) {
	out, total, _ := redactTracked(s, marker, extra, nil)
	return out, total
}

// redactTracked is redactPasses that also masks the spans add of s, and returns
// the tracker of the passes.
func redactTracked(s, marker string, extra bool, add []span) (string, int, *tracker) {
	reruns := 0
	if extra {
		add = append(slices.Clone(add), shortSpans(s)...)
		var found []span
		found, reruns = emphasisSpans(s)
		add = append(add, found...)
	}
	out, total, t := runPasses(s, marker, extra, false, add)
	t.reruns = reruns
	return out, total, t
}

// runPasses runs the passes once, with the names of rule.
func runPasses(s, marker string, extra bool, rule nameRule, add []span) (string, int, *tracker) {
	t := &tracker{extra: slices.Clone(add)}
	total := 0
	s, total = redactPrivateKeys(s, total, marker, t)
	t.commit()
	s, total = replaceMatches(headerPattern, s, total, marker, t)
	t.commit()
	before := s
	s, total = redactSensitiveVariables(s, total, marker, t, rule)
	if extra {
		t.extra = append(t.extra, extraSpans(before, marker, t.edits, rule)...)
	}
	t.commit()
	s, total = replaceMatches(gitLabTokenPattern, s, total, marker, t)
	t.commit()
	s, total = replaceMatches(privateKeyPattern, s, total, marker, t)
	t.commit()
	s, total = redactURLUserinfo(s, total, marker, t)
	t.commit()
	s, total = redactBasicAuthFlags(s, total, marker, t)
	t.commit()
	s, total = replaceURLCredentials(s, total, marker, t)
	t.commit()
	s, total = redactEncodedRuns(s, total, marker, t)
	t.commit()
	s, total = t.overlay(s, marker, total)
	return s, total, t
}
