package prompt

import "strings"

// What a command reads from its standard input.

// redirect handles the "<<<" or "<<" at i: what it gives goes to the command of
// the line, which --password-stdin may name before or after it.
func (w *commandScan) redirect(i int) {
	if strings.HasPrefix(w.s[i:], "<<<") {
		p := skipSpaces(w.s, i+len("<<<"))
		if w.stdinSeen {
			w.argument(p, false)
		} else {
			w.here = append(w.here, p)
		}
		return
	}
	w.document = i
	if w.stdinSeen {
		w.hereDocument()
	}
}

// stdin masks what echo, printf, a here-string or a here-document give to
// --password-stdin.
func (w *commandScan) stdin() {
	w.stdinSeen = true
	if w.echo >= 0 && w.quotedPipe > w.echo {
		w.piped = append(w.piped, span{w.echo, w.quotedPipe})
		w.echo = -1
	}
	for _, args := range w.piped {
		w.echoArguments(args)
	}
	w.piped = w.piped[:0]
	for _, p := range w.here {
		w.argument(p, false)
	}
	w.here = w.here[:0]
	if w.document >= 0 {
		w.hereDocument()
	}
}

// collapsedNote ends the line of a command in a GitLab trace whose other lines
// are not printed.
const collapsedNote = "# collapsed multi-line command"

// maxDocument bounds the lines of a here-document.
const maxDocument = 4096

// hereDocument masks the lines of the here-document marked at w.document, up to
// its closing word.
func (w *commandScan) hereDocument() {
	s := w.s
	if w.document < w.documentDone {
		return // one per line, and none inside a body that was read
	}
	mark := s[w.document+len("<<") : min(len(s), w.document+maxItemPrefix)]
	mark = strings.TrimLeft(strings.TrimPrefix(mark, "-"), " \t\"'\\")
	n := 0
	for n < len(mark) && isIdentifierByte(mark[n]) {
		n++
	}
	if n == 0 {
		return
	}
	line := lineEndAt(s, w.document) + 1
	if strings.HasSuffix(strings.TrimRight(s[w.document:line-1], " \t\r"), collapsedNote) {
		w.documentDone = line
		return
	}
	for limit := line + maxDocument; line < min(len(s), limit); {
		end := lineEndAt(s, line)
		start := nextLineText(s, line)
		text := strings.TrimRight(s[min(start, end):end], " \t\r")
		if text == mark[:n] {
			break
		}
		w.mask(start, start+len(text))
		line = end + 1
	}
	w.documentDone = line
}

func (w *commandScan) echoArguments(args span) {
	s := w.s
	// The arguments lie before what a later flag may have masked already; each
	// list is read once.
	done := w.done
	w.done = w.echoDone
	defer func() { w.echoDone, w.done = w.done, max(done, w.done) }()
	for p := args.start; p < args.end; {
		switch s[p] {
		case ' ', '\t', '\r', '\n', '\\', '>':
			p++
			continue
		case '-':
			end := wordEnd(s, p, true)
			if isEchoOption(s[p:end]) {
				p = end
			} else {
				p = max(p+1, w.glued(p, true))
			}
			continue
		}
		if end, ok := formatEnd(s, p); ok {
			p = end
			continue
		}
		p = max(p+1, w.value(p, true))
	}
}

// formatEnd returns the end of a printf format at p that holds no text of its
// own, such as '%s\n'.
func formatEnd(s string, p int) (int, bool) {
	quote := byte(0)
	if isQuote(s[p]) {
		quote = s[p]
		p++
	}
	verbs := 0
	for p+1 < len(s) && (s[p] == '%' || s[p] == '\\') && strings.IndexByte("sdqbntr", s[p+1]) >= 0 {
		p += 2
		verbs++
	}
	if quote != 0 {
		if p >= len(s) || s[p] != quote {
			return 0, false
		}
		p++
	}
	return p, verbs > 0 && (p >= len(s) || strings.IndexByte(" \t\r\n|", s[p]) >= 0)
}

// isEchoOption reports whether word is -n, -e, -E, a combination of them or
// "--": anything else that starts with "-" is printed.
func isEchoOption(word string) bool {
	return word == "--" || len(word) > 1 && strings.Trim(word[1:], "neE") == ""
}
