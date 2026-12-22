package prompt

import "strings"

// xmlElementValue parses "<name>value</name>" at i (s[i] == '<') for a
// sensitive name and returns the [start, end) of the trimmed value.
func xmlElementValue(s string, i int, rule nameRule) (start, end int, ok bool) {
	j := i + 1
	for j < len(s) && (isIdentifierByte(s[j]) || s[j] == '.' || s[j] == ':') {
		j++
	}
	if j == i+1 || j >= len(s) || s[j] != '>' || !rule.sensitive(s[i+1:j]) {
		return 0, 0, false
	}
	name := s[i+1 : j]
	if strings.EqualFold(name, "key") || strings.EqualFold(name, "name") {
		return 0, 0, false // these name a value (a plist key); they do not hold one
	}
	closing := strings.IndexAny(s[j+1:], "<\n")
	if closing < 0 {
		return 0, 0, false
	}
	valueEnd := j + 1 + closing
	tail := s[valueEnd:]
	if len(tail) < len(name)+3 || tail[:2] != "</" || !strings.EqualFold(tail[2:2+len(name)], name) || tail[2+len(name)] != '>' {
		return 0, 0, false
	}
	value := strings.TrimSpace(s[j+1 : valueEnd])
	if value == "" || value == maskToken {
		return 0, 0, false
	}
	start = j + 1 + strings.Index(s[j+1:valueEnd], value)
	return start, start + len(value), true
}

// dockerEnvValue parses "ENV NAME value" (the space form, not NAME=value) at
// the start of the line at i and returns the [start, end) of the value.
func dockerEnvValue(s string, i int, rule nameRule) (start, end int, ok bool) {
	nameEnd, ok := dockerEnvName(s, i, rule)
	if !ok {
		return 0, 0, false
	}
	start = skipSpaces(s, nameEnd)
	end = lineEndAt(s, start)
	for end > start && (s[end-1] == '\r' || s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	if end <= start || s[start] == '=' || strings.Trim(s[start:end], "\"'") == maskToken {
		return 0, 0, false
	}
	return start, end, true
}

// dockerEnvName returns the end of the sensitive NAME of "ENV NAME value".
// The instruction starts the line, after indentation or one diff marker that
// is directly followed by ENV ("+ENV"; "- ENV is required" is prose), or after
// the prefix of a build trace (dockerTracePrefix) with ENV in capitals.
func dockerEnvName(s string, i int, rule nameRule) (int, bool) {
	j, exact := dockerKeywordStart(s, i)
	if j+4 > len(s) || s[j+3] != ' ' && s[j+3] != '\t' {
		return 0, false
	}
	if word := s[j : j+3]; word != "ENV" && (exact || !strings.EqualFold(word, "ENV")) {
		return 0, false
	}
	nameStart := skipSpaces(s, j+3)
	j = nameStart
	for j < len(s) && (isIdentifierByte(s[j]) || s[j] == '.') {
		j++
	}
	if j == nameStart || j >= len(s) || s[j] != ' ' && s[j] != '\t' || !rule.sensitive(s[nameStart:j]) {
		return 0, false
	}
	return j, true
}

// dockerKeywordStart returns where the instruction word of the line at i
// starts, and whether it must be written in capitals (after a trace prefix).
func dockerKeywordStart(s string, i int) (int, bool) {
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		return i + 1, false // a diff marker: added or removed line
	}
	j := skipSpaces(s, i)
	if k, exact := dockerTracePrefix(s, j); k > j {
		return k, exact
	}
	return j, false
}

// dockerTracePrefix returns the position after the prefix a build tool puts
// before an instruction: the legacy builder's "Step 3/7 : ", BuildKit's
// " > [build 3/7] " and "#5 [3/7] " stages, a "  3 | " gutter or ">>> ". It
// returns j when there is none. exact is true for the prefixes that prose can
// also start with, where only a capital ENV counts. Every look-ahead is
// bounded by the prefix itself.
func dockerTracePrefix(s string, j int) (pos int, exact bool) {
	switch {
	case strings.HasPrefix(s[j:], "Step "):
		k := skipDigits(s, j+len("Step "))
		if k < len(s) && s[k] == '/' {
			k = skipSpaces(s, skipDigits(s, k+1))
			if k < len(s) && s[k] == ':' {
				return skipSpaces(s, k+1), false
			}
		}
	case strings.HasPrefix(s[j:], ">>>"):
		return skipSpaces(s, j+len(">>>")), true
	case strings.HasPrefix(s[j:], "> ["):
		return stagePrefixEnd(s, j+len("> ["), j), false
	case strings.HasPrefix(s[j:], "#") && skipDigits(s, j+1) > j+1 && strings.HasPrefix(s[skipDigits(s, j+1):], " ["):
		return stagePrefixEnd(s, skipDigits(s, j+1)+len(" ["), j), false
	case j < len(s) && s[j] >= '0' && s[j] <= '9':
		if k := skipSpaces(s, skipDigits(s, j)); k < len(s) && s[k] == '|' {
			return skipSpaces(s, k+1), true
		}
	}
	return j, false
}

// stagePrefixEnd returns the position after the "]" that closes a stage text
// such as "[build 3/7]" whose text starts at from, or none (the fallback) when
// there is no "]" near.
func stagePrefixEnd(s string, from, none int) int {
	end := min(len(s), from+maxStagePrefix)
	if k := strings.IndexAny(s[from:end], "]\n"); k >= 0 && s[from+k] == ']' {
		return skipSpaces(s, from+k+1)
	}
	return none
}

// maxStagePrefix bounds the "[build 3/7]" stage text of a BuildKit line.
const maxStagePrefix = 80

func skipDigits(s string, i int) int {
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

// plistValue parses a property list pair "<key>API_TOKEN</key>" followed (on
// the same or the next line) by "<string>value</string>" for a sensitive key
// and returns the [start, end) of the value.
func plistValue(s string, i int, rule nameRule) (start, end int, ok bool) {
	const open, closing = "<key>", "</key>"
	if !strings.HasPrefix(s[i:], open) {
		return 0, 0, false
	}
	nameEnd := strings.Index(s[i+len(open):min(len(s), i+len(open)+maxTagLength)], closing)
	if nameEnd < 0 || !rule.sensitive(s[i+len(open):i+len(open)+nameEnd]) {
		return 0, 0, false
	}
	j := i + len(open) + nameEnd + len(closing)
	j = skipBlanks(s, j)
	const stringOpen, stringClose = "<string>", "</string>"
	if !strings.HasPrefix(s[j:], stringOpen) {
		return 0, 0, false
	}
	start = j + len(stringOpen)
	n := strings.IndexByte(s[start:], '<')
	if n <= 0 || !strings.HasPrefix(s[start+n:], stringClose) {
		return 0, 0, false
	}
	value := strings.TrimSpace(s[start : start+n])
	if value == "" || value == maskToken {
		return 0, 0, false
	}
	start += strings.Index(s[start:start+n], value)
	return start, start + len(value), true
}

// maxTagLength bounds how far a tag or a name is searched, so a hostile line
// of "<" stays linear.
const maxTagLength = 4096

// xmlTagValue handles a tag with a key (or name) attribute and a value
// attribute, in any order, quote style or case, over one or more lines:
// <add key="ApiKey" value="abc" />. The key text is never masked; the value
// content is (end > start) when the key is sensitive. tagEnd is the position
// after the tag.
func xmlTagValue(s string, i int, rule nameRule) (start, end, tagEnd int, ok bool) {
	limit := min(len(s), i+maxTagLength)
	j := i + 1
	for j < limit && isTagNameByte(s[j]) {
		j++
	}
	if j == i+1 {
		return 0, 0, 0, false
	}
	key, value, tagEnd, ok := tagKeyValue(s, j, limit)
	if !ok {
		return 0, 0, 0, false
	}
	return tagValueResult(s, key, value, tagEnd, rule)
}

// tagKeyValue reads the attributes from j to the end of the tag and returns the
// spans of the key (or name) and of the value attribute.
func tagKeyValue(s string, j, limit int) (key, value [2]int, tagEnd int, ok bool) {
	haveKey, haveValue := false, false
	for {
		j = skipBlanks(s, j)
		if j >= limit {
			return key, value, 0, false
		}
		if s[j] == '/' && j+1 < len(s) && s[j+1] == '>' {
			j++
		}
		if s[j] == '>' {
			return key, value, j + 1, haveKey && haveValue
		}
		name, span, next, ok := tagAttribute(s, j, limit)
		if !ok {
			return key, value, 0, false
		}
		switch {
		case strings.EqualFold(name, "key") || strings.EqualFold(name, "name"):
			key, haveKey = span, true
		case strings.EqualFold(name, "value"):
			value, haveValue = span, true
		}
		j = next
	}
}

func isTagNameByte(b byte) bool { return isIdentifierByte(b) || b == ':' || b == '.' }

// tagAttribute parses name="value" (either quote) at j and returns the name,
// the [start, end) of the value and the position after it.
func tagAttribute(s string, j, limit int) (name string, span [2]int, next int, ok bool) {
	nameStart := j
	for j < limit && isTagNameByte(s[j]) {
		j++
	}
	name = s[nameStart:j]
	if name == "" {
		return "", span, 0, false
	}
	nameEnd := j
	j = skipBlanks(s, j)
	if j >= limit || s[j] != '=' {
		return "", span, nameEnd, true // a bare attribute (required): skipped
	}
	j = skipBlanks(s, j+1)
	if j >= limit || s[j] != '"' && s[j] != '\'' {
		return "", span, 0, false
	}
	n := strings.IndexByte(s[j+1:limit], s[j])
	if n < 0 {
		return "", span, 0, false
	}
	return name, [2]int{j + 1, j + 1 + n}, j + n + 2, true
}

// skipBlanks skips spaces, tabs and line breaks. In a diff, every line starts
// with a marker, so one "+" or "-" after a line break is skipped too.
func skipBlanks(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\r':
			i++
		case '\n':
			i++
			if i < len(s) && (s[i] == '+' || s[i] == '-') {
				i++
			}
		default:
			return i
		}
	}
	return i
}

func tagValueResult(s string, key, value [2]int, tagEnd int, rule nameRule) (start, end, after int, ok bool) {
	v := s[value[0]:value[1]]
	if !rule.sensitive(s[key[0]:key[1]]) || strings.TrimSpace(v) == "" || v == maskToken {
		return value[0], value[0], tagEnd, true
	}
	return value[0], value[1], tagEnd, true
}
