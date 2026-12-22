package prompt

import "strings"

// An error message quotes a body before a colon (parse '{"password":"x"}':
// bad), and the variable pass reads all of it as one quoted key and jumps over
// it (#289). The text between the quotes is looked at here, with the value
// rules of that pass. It only adds spans, so what the key itself hides stays
// hidden.

// quotedScan is the look inside quoted text. It has its own state, so where the
// scan of the text goes on, and what that hides, do not change. The scan never
// goes back into the quotes of a key, so each byte of quoted text is looked at
// once.
type quotedScan struct {
	// m holds the blocks and the spans found inside quotes; nil until needed.
	m *extraMasker
	// pair is armed by a "name" key with a secret's name, for the "value" keys
	// that follow in the same quoted text.
	pair bool
	// bare is the last value without quotes. Keys inside it end where it ends,
	// which is not scanned again.
	bare span
}

// look looks at the positions between the quotes of the key k, also those
// inside further quotes.
func (q *quotedScan) look(s, marker string, rule nameRule, k credKey) {
	if q.m == nil {
		q.m = newExtraMasker(s, marker, rule)
	}
	q.pair = false
	closing := k.end - 1
	for i := k.start; i < closing; {
		if i >= q.m.skip.start && i < q.m.skip.end {
			i = q.m.skip.end
			continue
		}
		i = q.step(i, closing)
	}
}

// spans adds what was found inside quotes to found.
func (q *quotedScan) spans(found []span) []span {
	if q.m == nil {
		return found
	}
	return append(found, q.m.spans...)
}

// step looks at position i of quoted text that closes at closing and returns
// the next position to look at. Escaped JSON is left to insideQuoted.
func (q *quotedScan) step(i, closing int) int {
	m, s := q.m, q.m.s
	if s[i] == '<' {
		q.tag(i)
	}
	k, ok := parseCredentialKey(s, i)
	if !ok {
		if parent, ok := parseDottedParent(s, i); ok {
			m.openParent(parent)
		}
		return nextScanPosition(s, i)
	}
	m.openParent(k)
	next := k.end
	if k.quoted {
		next = k.start // its inside is looked at too
	}
	// A value that starts at the closing quote or later is not in this text.
	if k.valueStart >= closing {
		return next
	}
	if strings.EqualFold(k.name, "value") && !k.walrus && k.sep == ':' && m.inNest(k.start) {
		if end, ok := m.maskNested(k); ok {
			return max(next, end)
		}
	}
	q.value(k)
	return next
}

// value masks the value of a sensitive key, or of the "value" key of an
// armed pair.
func (q *quotedScan) value(k credKey) {
	m, s := q.m, q.m.s
	isValue := !k.walrus && strings.EqualFold(k.name, "value")
	if !k.walrus && !isValue {
		q.name(k)
	}
	paired := isValue && q.pair
	if !paired && !m.rule.sensitive(k.name) {
		return
	}
	start := k.valueStart
	if start >= q.bare.start && start < q.bare.end {
		m.add(start, q.bare.end)
		return
	}
	end := credentialValueEnd(s, start)
	if !isQuote(s[start]) {
		q.bare = span{start, end}
	}
	if end <= start || !isLiteralValue(s, start, end, k.walrus || paired) || !q.pair && isReadable(s, k, end) {
		return
	}
	if isQuote(s[start]) && end-start >= 2 && s[end-1] == s[start] {
		start, end = start+1, end-1
		m.pastEscapedQuote(span{start, end})
	}
	m.add(start, end)
}

// name arms the pair from "name": "DB_PASSWORD". A later harmless "name"
// ends it; a harmless "key" is a sibling of the name.
func (q *quotedScan) name(k credKey) {
	m := q.m
	isName := strings.EqualFold(k.name, "name")
	if !isName && !strings.EqualFold(k.name, "key") {
		return
	}
	limit := min(len(m.s), k.valueStart+maxPairName)
	end := credentialValueEnd(m.s[:limit], k.valueStart)
	v := strings.Trim(m.s[k.valueStart:end], "\"'")
	switch {
	case end == limit && limit < len(m.s):
		// Too long for a name, and too long to judge again at every key.
		q.pair = q.pair && !isName
	case v != maskToken && m.rule.sensitive(v):
		q.pair = true
	case isName:
		q.pair = false
	}
}

// tag masks the value of an XML element, a plist pair or a tag with key
// and value attributes at the '<' at i.
func (q *quotedScan) tag(i int) {
	m := q.m
	if start, end, ok := xmlElementValue(m.s, i, m.rule); ok {
		m.add(start, end)
	} else if start, end, ok := plistValue(m.s, i, m.rule); ok {
		m.add(start, end)
	} else if start, end, _, ok := xmlTagValue(m.s, i, m.rule); ok {
		m.add(start, end)
	}
}
