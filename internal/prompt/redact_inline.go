package prompt

import (
	"slices"
	"sort"
	"strings"
)

// cleanAndRedactInline cleans and redacts a field that is shown on one line.
// The block rules need its newlines, and a key over its value is only seen once
// the lines are joined (#290). So both texts are redacted: the joined one, which
// also hides what the text with newlines hides. The two results are never fed
// into one another, since a marker can take away the key or the quote that the
// other one needs.
func cleanAndRedactInline(s string) (string, int) {
	s = Clean(s) // drops "\r" and every NUL, so a NUL below is a marker
	flat := strings.ReplaceAll(s, "\n", " ")
	var blocks []span
	if flat != s {
		out, _, t := redactTracked(s, sentinel, true, nil)
		blocks = t.sources(out)
	}
	out, _, _ := redactTracked(flat, sentinel, true, blocks)
	return strings.ReplaceAll(out, sentinel, maskToken), strings.Count(out, sentinel)
}

// sources returns the text of the input that each sentinel in out stands for.
func (t *tracker) sources(out string) []span {
	var spans []span
	for p := 0; ; p++ {
		i := strings.Index(out[p:], sentinel)
		if i < 0 {
			return spans
		}
		p += i
		v := span{p, p + 1}
		for _, edits := range slices.Backward(t.history) {
			v = span{origin(edits, v.start, false), origin(edits, v.end, true)}
		}
		spans = append(spans, v)
	}
}

// origin maps a position of a pass's output back to its input; inside a marker
// it moves to the start, or for the end of a span to the end, of what the marker
// replaced.
func origin(edits []edit, p int, isEnd bool) int {
	i := sort.Search(len(edits), func(i int) bool {
		return edits[i].newStart > p || isEnd && edits[i].newStart == p
	})
	if i == 0 {
		return p
	}
	e := edits[i-1]
	switch {
	case p >= e.newStart+e.n:
		return p - e.newStart - e.n + e.end
	case isEnd:
		return e.end
	default:
		return e.start
	}
}
