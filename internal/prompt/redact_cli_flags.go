package prompt

import "strings"

// The flags and names of redact_cli.go that need no command.

// isSecretName reports whether a flag, a key or an argument names a secret.
func isSecretName(name string) bool { return isSensitiveName(name) || isShortName(name) }

// longFlags masks the value of --password x and of --from-literal=password=x.
// The form --password=x is the variable pass's.
func (c *cliScan) longFlags() {
	s := c.s
	for i := 0; ; {
		at := strings.Index(s[i:], "--")
		if at < 0 {
			return
		}
		dash := i + at
		i = dash + 2
		if dash == 0 || !isIdentifierByte(s[dash-1]) {
			i = c.longFlag(dash)
		}
	}
}

// longFlag looks at the "--" at dash and returns where its name ends.
func (c *cliScan) longFlag(dash int) int {
	s := c.s
	j := dash + 2
	for j < len(s) && (isIdentifierByte(s[j]) || s[j] == '.') {
		j++
	}
	name := s[dash+2 : j]
	switch {
	case name == "from-literal":
		c.fromLiteral(j)
	case j >= len(s) || strings.IndexByte(" \t\r\n,\\\"'`", s[j]) < 0 || closesCodeSpan(s, dash, j):
	case isSecretName(name) && !strings.HasSuffix(name, "-stdin"):
		p, ok := skipToValue(s, j, isListItem(s, dash))
		if ok && !isHelpText(s[p:], name) && !isWorkingDirectory(name, s[p:]) {
			c.value(p, false)
			c.newSide(j, p)
		}
	}
	return j
}

// closesCodeSpan reports whether the flag from dash to j is followed by the
// backtick that ends a Markdown code span, so that no value follows. In a list
// of strings, [`--password`, `x`], one does.
func closesCodeSpan(s string, dash, j int) bool {
	if s[j] != '`' {
		return false
	}
	list := dash >= 2 && (s[dash-2] == '[' || s[dash-2] == '(') && strings.HasPrefix(s[j:], "`, `")
	return !list || strings.HasPrefix(s[j:], "`, `-") || strings.HasPrefix(s[j:], "`, `_")
}

// isHelpText reports whether rest, after --name, describes the flag instead of
// giving it a value: "string   Password" or "PASSWORD".
func isHelpText(rest, name string) bool {
	for _, kind := range [...]string{"string  ", "strings  ", "stringArray  "} {
		if strings.HasPrefix(rest, kind) {
			return true
		}
	}
	upper := strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	for _, placeholder := range [...]string{upper, upper[strings.LastIndexByte(upper, '_')+1:]} {
		after, ok := strings.CutPrefix(rest, placeholder)
		if ok && (after == "" || strings.IndexByte(" \t\r\n]", after[0]) >= 0) {
			return true
		}
	}
	return false
}

// fromLiteral masks x in --from-literal=password=x, whose "=" at j or blank
// follows the flag.
func (c *cliScan) fromLiteral(j int) {
	s := c.s
	if j < len(s) && s[j] == '=' {
		j++
	} else if p, ok := skipToValue(s, j, isListItem(s, j)); ok {
		j = p
	}
	quote := -1
	if j < len(s) && isQuote(s[j]) {
		quote = j
		j++
	}
	k := j
	for k < min(len(s), j+maxPairName) && (isIdentifierByte(s[k]) || s[k] == '.') {
		k++
	}
	if k >= len(s) || s[k] != '=' || !isSecretName(s[j:k]) {
		return
	}
	v := k + 1
	if quote < 0 || v < len(s) && isQuote(s[v]) && s[v] != s[quote] {
		c.glued(v, false)
	} else {
		c.quotedRest(v, s[quote])
	}
}

// quotedRest masks "password=a b": the value ends with the quote before the
// name, or with the line.
func (c *cliScan) quotedRest(v int, quote byte) {
	s := c.s
	if v < c.done {
		return
	}
	end := v
	for end < len(s) && s[end] != '\n' && (s[end] != quote || escapedAt(s, end)) {
		end++
	}
	c.mask(v, trimCR(s, v, end))
}

// npmAuth masks the value of _authToken, _auth and _password of an .npmrc line
// or an npm command.
func (c *cliScan) npmAuth() {
	s := c.s
	for i := 0; ; {
		at := strings.Index(s[i:], "_")
		if at < 0 {
			return
		}
		start := i + at
		i = start + 1
		if start > 0 && isIdentifierByte(s[start-1]) {
			continue
		}
		for _, name := range [...]string{"_authToken", "_auth", "_password"} {
			if strings.HasPrefix(s[start:], name) {
				c.npmValue(start + len(name))
				break
			}
		}
	}
}

// npmValue masks the value after a name of npmAuth that ends at j: "=" or a
// blank leads to it.
func (c *cliScan) npmValue(j int) {
	s := c.s
	if j >= len(s) || s[j] == '`' {
		return
	}
	if s[j] == '=' {
		c.glued(skipSpaces(s, j+1), false)
		return
	}
	if q, _ := pastOwnQuote(s, j); q < len(s) && isBlank(s[q]) {
		if p, ok := skipToValue(s, q, false); ok {
			c.value(p, false)
		}
	}
}
