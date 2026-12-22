package prompt

import (
	"slices"
	"strings"
)

// The secrets of redact_cli.go that stand in code, and AWS access key ids.

// subscripts masks the string of ["DB_PASSWORD"] = "x".
func (c *cliScan) subscripts() {
	s := c.s
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '[' {
			c.subscript(i)
		}
	}
}

// subscript looks at the "[" at i; the quotes may be escaped.
func (c *cliScan) subscript(i int) {
	s := c.s
	q := i + 1 + backslashes(s, i+1)
	if q >= len(s) || !isQuote(s[q]) {
		return
	}
	n := strings.IndexByte(s[q+1:min(len(s), q+1+maxPairName)], s[q])
	if n < 0 {
		return
	}
	name := strings.TrimRight(s[q+1:q+1+n], "\\")
	j := q + 1 + n + 1
	if !isNameText(name) || !isSecretName(name) || j >= len(s) || s[j] != ']' {
		return
	}
	if p, ok := assignedAt(s, j+1); ok && !isWorkingDirectory(name, s[p:]) {
		c.assigned(p)
	}
}

// quotedAt returns where the string at p starts, after a prefix such as b"x",
// r'x' or f"x", with the backslashes of an escaped quote.
func quotedAt(s string, p int) (int, bool) {
	for n := 0; n < 2 && p+1 < len(s) && strings.IndexByte("bBfFrRuU", s[p]) >= 0; n++ {
		p++
	}
	if p >= len(s) {
		return p, false
	}
	q := p + backslashes(s, p)
	return p, q < len(s) && isQuote(s[q])
}

// assignedAt returns the value of "=", ":=", "+=" or "||=" at i.
func assignedAt(s string, i int) (int, bool) {
	i = skipSpaces(s, i)
	for n := 0; n < 2 && i < len(s) && strings.IndexByte(":+|?", s[i]) >= 0; n++ {
		i++
	}
	if i >= len(s) || s[i] != '=' || i+1 < len(s) && s[i+1] == '=' {
		return 0, false
	}
	return skipSpaces(s, i+1), true
}

// assigned masks a quoted value, or a bare one with a digit that is not a call.
func (c *cliScan) assigned(p int) {
	s := c.s
	if p >= len(s) {
		return
	}
	if q, ok := quotedAt(s, p); ok {
		c.value(q, false)
		return
	}
	end := p
	for end < len(s) && !isCredentialBoundary(s[end]) {
		end++
	}
	if strings.ContainsAny(s[p:end], "0123456789") && (end >= len(s) || s[end] != '(' && s[end] != '[') {
		c.value(p, false)
	}
}

// isNameText reports whether v can be the name of a variable or a property.
func isNameText(v string) bool {
	for i := range len(v) {
		if ch := v[i]; !isIdentifierByte(ch) && ch != '.' && ch != ':' && ch != '/' {
			return false
		}
	}
	return v != ""
}

// callWords are in the names of calls that take a name and then its value.
var callWords = []string{"set", "put", "env", "prop", "default"}

// callArguments masks the string that follows a sensitive string argument, as
// in setProperty("db.password", "x").
func (c *cliScan) callArguments() {
	s := c.s
	for i := 0; ; {
		at := strings.IndexByte(s[i:], ',')
		if at < 0 {
			return
		}
		comma := i + at
		i = comma + 1
		if open, name, ok := secretArgumentBefore(s, comma); ok && isSettingCall(s, open) {
			c.stringArgument(i, name)
		}
	}
}

// stringArgument masks the string that starts the argument after from, the one
// after the argument name.
func (c *cliScan) stringArgument(from int, name string) {
	s, p := c.s, from
	for p < len(s) && strings.IndexByte(" \t\r\n", s[p]) >= 0 {
		if s[p] == '\n' {
			p = nextLineText(s, p+1)
			continue
		}
		p++
	}
	q, ok := quotedAt(s, p)
	if !ok {
		// Code on a removed line may have become a string.
		if p, ok = addedValue(s, from, p); ok {
			q, ok = quotedAt(s, p)
		}
	}
	if ok && !isScheme(s[q:]) && !isWorkingDirectory(name, s[q:]) {
		c.value(q, false)
		c.newSide(from, q)
	}
}

// isScheme reports whether the string at the start of rest only names how to
// authenticate, as in Header.Set("Authorization", "Bearer "+token).
func isScheme(rest string) bool {
	for _, scheme := range [...]string{"Bearer ", "Basic ", "Token ", "token "} {
		if strings.HasPrefix(rest[1:], scheme) && strings.HasPrefix(rest[1+len(scheme):], rest[:1]) {
			return true
		}
	}
	return false
}

// secretArgumentBefore returns the opening quote of a sensitive string that
// ends right before the comma.
func secretArgumentBefore(s string, comma int) (int, string, bool) {
	end := comma - 1
	for end >= 0 && isBlank(s[end]) {
		end--
	}
	if end < 0 || !isQuote(s[end]) {
		return 0, "", false
	}
	from := max(0, end-maxPairName)
	n := strings.LastIndexByte(s[from:end], s[end])
	if n < 0 {
		return 0, "", false
	}
	name := strings.TrimRight(s[from+n+1:end], "\\")
	return from + n, name, isNameText(name) && isSecretName(name)
}

// isSettingCall reports whether the argument at i belongs to a call whose name
// holds one of callWords. An element of a list or a set is no argument.
func isSettingCall(s string, i int) bool {
	depth := 0
	for j := i - 1; j >= max(0, i-maxCallLookAhead); j-- {
		switch s[j] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth == 0 {
				return s[j] == '(' && isSetterName(s, j)
			}
			depth--
		}
	}
	return false
}

// isSetterName reports whether the name that ends at end holds one of
// callWords. Set and Set.of build a set.
func isSetterName(s string, end int) bool {
	start := end
	for start > max(0, end-maxStagePrefix) && (isIdentifierByte(s[start-1]) || s[start-1] == '.') {
		start--
	}
	if s[start:end] == "Set" || s[start:end] == "Set.of" {
		return false
	}
	name := strings.ToLower(s[start:end])
	return slices.ContainsFunc(callWords, func(word string) bool { return strings.Contains(name, word) })
}

// awsKeyIDs masks AKIA or ASIA and 16 upper case letters or digits.
func (c *cliScan) awsKeyIDs() {
	const length = 20
	s := c.s
	for _, prefix := range [...]string{"AKIA", "ASIA"} {
		for i := 0; ; {
			at := strings.Index(s[i:], prefix)
			if at < 0 {
				break
			}
			start := i + at
			i = start + len(prefix)
			if end := start + length; isWholeKeyID(s, start, end) {
				c.spans = append(c.spans, span{start, end})
			}
		}
	}
}

// isWholeKeyID reports whether s[start:end] is a word of upper case letters and
// digits.
func isWholeKeyID(s string, start, end int) bool {
	if end > len(s) || start > 0 && isWordByte(s[start-1]) || end < len(s) && isWordByte(s[end]) {
		return false
	}
	return strings.Trim(s[start:end], "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == ""
}
