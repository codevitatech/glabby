package prompt

import "strings"

// A job trace echoes a command with its secret (docker login --password x),
// and GitLab masks only the variables marked for it (#286). The rules of this
// file and of the redact_cli_*.go files read the text on their own and only collect
// spans, which are masked with those of extraMasker: they add to what is
// hidden and change nothing the other passes read or hide. The flag or the
// name stays, the value goes. A scan must stay linear: it looks a bounded
// distance, or counts a run or reads a line once, or goes on behind what it
// has masked.
type cliScan struct {
	s, marker string
	spans     []span
	// done is where the last mask ends: a value that starts before it is
	// hidden already, and is not read again.
	done int
}

func cliSpans(s, marker string) []span {
	c := &cliScan{s: s, marker: marker}
	for _, rule := range [...]func(){c.longFlags, c.npmAuth, c.subscripts, c.callArguments, c.awsKeyIDs, c.commands} {
		c.done = 0 // each rule walks the text from its start
		rule()
	}
	return c.spans
}

// The commands of a line whose short flags hold a password. A line keeps all
// it has named, since a user may be called like a command (-u docker).
type cliCommand uint8

const (
	registryCommand cliCommand = 1 << iota // docker and its like, before "login"
	loginCommand
	sshpassCommand
	mysqlCommand
	twineCommand // before "upload"
)

var commandNames = map[string]cliCommand{
	"docker": registryCommand, "podman": registryCommand, "buildah": registryCommand,
	"skopeo": registryCommand, "helm": registryCommand, "sshpass": sshpassCommand,
	"mysql": mysqlCommand, "mysqldump": mysqlCommand, "mysqladmin": mysqlCommand, "mariadb": mysqlCommand,
	"mariadb-dump": mysqlCommand, "mariadb-admin": mysqlCommand, "mysqlimport": mysqlCommand,
	"mysqlcheck": mysqlCommand, "mysqlshow": mysqlCommand, "nerdctl": registryCommand,
	"oras": registryCommand, "crane": registryCommand, "oc": registryCommand, "twine": twineCommand,
}

// commandScan follows the commands of a logical line word by word.
type commandScan struct {
	*cliScan
	commandState
	// kept is the command that removed lines of a diff continue, for the added
	// lines that replace them. side is the diff marker of the running line.
	kept commandState
	side byte
	// piped are the argument lists that a pipe has ended, and echoDone is where
	// the last mask in one ends.
	piped    []span
	echoDone int
	// stdinSeen is set by --password-stdin. here are the here-strings before
	// it, document the last here-document mark, documentDone where the last
	// one read ends.
	stdinSeen              bool
	here                   []int
	document, documentDone int
	// The words of the running line, for a command written as a YAML list.
	words int
	item  bool
	// content is the content line after the last comments read, and contentItem
	// its text when it is a list item, or -1.
	content, contentItem int
	// quotedTo is where the quoted argument of the running command ends: a ";",
	// "&" or "|" before it is its text. unclosed is, per kind of quote, the end
	// of a line without a closing one.
	quotedTo, quotedPipe        int
	unclosed, sshpassOpenQuotes [3]int
}

// commandState is what is known of the running command.
type commandState struct {
	seen cliCommand
	// echo is where the arguments of the last echo or printf start, or -1.
	echo int
	// skipNext is set by a sshpass flag that takes an argument.
	skipNext bool
	// finding is set by find, whose -print and -path are no passwords; ran by
	// "docker run", whose -p is a port. docker is set for the word after one.
	finding, ran, docker bool
	lastPipe             bool
}

var noCommand = commandState{echo: -1}

func (c *cliScan) commands() {
	w := &commandScan{cliScan: c, commandState: noCommand, kept: noCommand, document: -1}
	for i := 0; i < len(c.s); {
		i = w.step(i)
	}
}

func (w *commandScan) step(i int) int {
	s := w.s
	switch s[i] {
	case ' ', '\t', '\r', ',':
		return i + 1
	case '\n':
		return w.newline(i)
	case ';', '&', '|':
		return w.operator(i)
	default:
		return w.word(i)
	}
}

func (w *commandScan) operator(i int) int {
	s := w.s
	switch {
	case i < w.quotedTo:
		if s[i] == '|' {
			w.quotedPipe = i // a pipe of sh -c "…", or only text
		}
	case strings.HasPrefix(s[i:], "||"):
		w.reset()
		return i + 2
	case strings.HasPrefix(s[i:], "|&"):
		w.pipe(i)
		return i + 2
	case s[i] == '|':
		w.pipe(i)
	case s[i] == ';' && closesGroup(s, skipSpaces(s, i+1)): // { echo x; } |
	case s[i] == ';' || i == 0 || s[i-1] != '>': // 2>&1 is a redirect
		w.reset()
	}
	return i + 1
}

// reset ends the command and what was piped.
func (w *commandScan) reset() {
	w.commandState, w.piped, w.quotedPipe = noCommand, w.piped[:0], 0
	w.stdinSeen, w.here, w.document = false, w.here[:0], -1
}

func closesGroup(s string, i int) bool { return i < len(s) && (s[i] == '}' || s[i] == ')') }

func (w *commandScan) pipe(i int) {
	if w.echo >= 0 {
		w.piped = append(w.piped, span{w.echo, i})
	}
	w.seen, w.echo, w.skipNext, w.lastPipe = 0, -1, false, true
}

// newline ends the command unless the line goes on: inside a quoted argument,
// after a backslash, a pipe or a comma, before the end of a group, or in a YAML
// list with one word of the command per item.
func (w *commandScan) newline(i int) int {
	s := w.s
	side := w.side
	w.side = lineSide(s, i+1)
	if i < w.quotedTo {
		return i + 1
	}
	before := strings.TrimRight(s[max(0, i-maxCallLookAhead):i], " \t\r")
	alone := w.item && w.words == 1
	item, isItem := w.nextItem(i+1, alone)
	text := nextLineText(s, i+1)
	goesOn := w.lastPipe || alone && isItem || closesGroup(s, text) ||
		strings.HasSuffix(before, "\\") || strings.HasSuffix(before, ",")
	if !goesOn {
		w.reset()
	}
	w.changeSide(side)
	w.words, w.item = 0, isItem
	if isItem {
		return item
	}
	return text
}

// nextItem is nextListItem for the line at p, or with pastComments for the first
// content line from there. Many comments share that line, so it is read once.
func (w *commandScan) nextItem(p int, pastComments bool) (int, bool) {
	if !pastComments {
		return nextListItem(w.s, p)
	}
	if p >= w.content {
		w.content = nextContentLine(w.s, p)
		item, ok := nextListItem(w.s, w.content)
		if !ok {
			item = -1
		}
		w.contentItem = item
	}
	return w.contentItem, w.contentItem >= 0
}

// changeSide keeps the command that goes on into removed lines, and takes it up
// again for the added lines right after them. from is the marker of the line
// that ends.
func (w *commandScan) changeSide(from byte) {
	switch {
	case w.side == '-' && from == '-':
	case w.side == '-':
		w.kept = w.commandState
	default:
		if from == '-' && w.side == '+' && w.commandState == noCommand {
			w.commandState = w.kept
		}
		w.kept = noCommand
	}
}

func (w *commandScan) word(i int) int {
	end := w.wordStop(i)
	raw := w.s[i:end]
	switch {
	case raw == "-" || raw == "+":
		w.item = w.item || raw == "-"
		return end
	case w.item && raw == "#":
		return lineEndAt(w.s, i)
	case strings.HasPrefix(raw, "<<"):
		w.redirect(i)
	}
	if quoted, ok := w.sshpassArgument(i, raw); ok {
		end = quoted
	}
	w.words++
	w.lastPipe = false
	w.openQuote(i, raw)
	w.judge(i, raw, strings.Trim(raw, "\"'`()[]{}$\\"))
	return end
}

// sshpassArgument returns the end of a quoted argument of sshpass, as in
// -P "Enter pass", which is one word though it holds blanks.
func (w *commandScan) sshpassArgument(i int, raw string) (int, bool) {
	glued := len(raw) > 2 && raw[0] == '-' && strings.IndexByte("Pfd", raw[1]) >= 0
	if w.seen&sshpassCommand == 0 || !w.skipNext && !glued {
		return 0, false
	}
	q := strings.IndexAny(raw, `"'`)
	if q < 0 || !w.skipNext && q != 2 {
		return 0, false
	}
	kind := strings.IndexByte(`"'`, raw[q])
	if i+q < w.sshpassOpenQuotes[kind] {
		return 0, false
	}
	end, ok := quoteEnd(w.s, i+q)
	if !ok {
		w.sshpassOpenQuotes[kind] = end
	}
	return end + 1, ok
}

// wordStop returns the end of the word at i. A backslash keeps the next byte
// in the word.
func (w *commandScan) wordStop(i int) int {
	s := w.s
	j := i
	for j < len(s) && strings.IndexByte(" \t\r\n,;&|", s[j]) < 0 {
		if s[j] == '\\' && j+1 < len(s) && s[j+1] != '\n' && s[j+1] != '\r' {
			j++
		}
		j++
	}
	return max(j, i+1)
}

// openQuote notes the quoted argument or the $(…) of a command that starts in
// the word raw at i.
func (w *commandScan) openQuote(i int, raw string) {
	if w.seen == 0 && w.echo < 0 || i < w.quotedTo {
		return
	}
	if k := strings.Index(raw, "$("); k >= 0 && !isQuote(raw[0]) {
		if end, ok := groupEnd(w.s, i+k+1); ok {
			w.quotedTo = end + 1
		}
		return
	}
	q := strings.IndexByte(`"'`+"`", w.s[i])
	if q < 0 || i < w.unclosed[q] {
		return
	}
	if end, ok := quoteClose(w.s, i); ok {
		w.quotedTo = end + 1
	} else {
		w.unclosed[q] = end
	}
}

// groupEnd returns the ")" that closes the "(" at i on the same line, not far
// off.
func groupEnd(s string, i int) (int, bool) {
	depth := 0
	for j := i; j < min(len(s), i+maxCallLookAhead) && s[j] != '\n'; j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return j, true
			}
		}
	}
	return 0, false
}

// judge looks at the word raw at i; word is raw without quotes and brackets. A
// command may be glued to text before it: OUT=$(docker, --rsh="sshpass, @echo.
func (w *commandScan) judge(i int, raw, word string) {
	afterDocker := w.docker
	w.docker = false
	switch {
	case w.skipNext:
		w.skipNext = false
		return
	case strings.HasPrefix(word, "--password-stdin"):
		w.stdin()
		return
	case strings.HasPrefix(word, "-"):
		w.flag(i, raw, word)
		w.command(i+len(raw), commandName(word)) // -docker in a Makefile
		return
	case w.seen&registryCommand != 0 && word == "login", w.seen&twineCommand != 0 && word == "upload":
		w.seen |= loginCommand
		return
	case afterDocker && word == "run":
		w.seen &^= registryCommand | loginCommand
		w.ran = true
		return
	}
	w.seen &^= sshpassCommand // the command that sshpass runs
	name := commandName(word)
	w.docker = name == "docker" || name == "podman" || name == "nerdctl"
	w.command(i+len(raw), name)
}

// command notes the command name, whose arguments start at args. Of several
// echo, the arguments of the first cover all.
func (w *commandScan) command(args int, name string) {
	switch name {
	case "echo", "printf":
		if w.echo < 0 {
			w.echo = args
		}
	case "find":
		w.finding = true
	default:
		w.seen |= commandNames[name]
	}
}

// commandName returns the command that word ends in: without a path, the text
// it is glued to and ".exe".
func commandName(word string) string {
	name := word[strings.LastIndexAny(word, "/\\=(\"'`[{@:>+#*,")+1:]
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	if _, known := commandNames[name]; known {
		return name
	}
	return name[strings.LastIndexByte(name, '-')+1:]
}

// flag handles a flag of the running command.
func (w *commandScan) flag(i int, raw, word string) {
	sshpass := w.seen&sshpassCommand != 0
	if sshpass && (word == "-f" || word == "-d" || word == "-P") {
		w.skipNext = true
		return
	}
	if !strings.HasPrefix(word, "-p") || w.seen&(loginCommand|sshpassCommand|mysqlCommand) == 0 || w.finding && isFindFlag(word) {
		return
	}
	dash := i + strings.Index(raw, "-p")
	if len(word) > len("-p") {
		w.gluedPassword(dash+len("-p"), word[len("-p"):])
	} else {
		w.separatePassword(dash)
	}
	w.seen &^= sshpassCommand
}

// gluedPassword masks x of -px and -p=x, which starts at at.
func (w *commandScan) gluedPassword(at int, value string) {
	if w.ran && isPortMap(value) {
		return
	}
	if w.s[at] == '=' && w.seen&mysqlCommand == 0 {
		at++
	}
	w.glued(at, false)
}

// separatePassword masks x of the "-p x" whose dash is at dash. After mysql -p
// stands a database.
func (w *commandScan) separatePassword(dash int) {
	after := dash + len("-p")
	prose := after < len(w.s) && w.s[after] == '`' // "`-p`"
	if w.seen&(loginCommand|sshpassCommand) == 0 || prose {
		return
	}
	if p, ok := skipToValue(w.s, after, isListItem(w.s, dash)); ok {
		w.argument(p, false)
		w.newSide(after, p)
	}
}

func isFindFlag(word string) bool {
	switch word {
	case "-print", "-print0", "-printf", "-prune", "-path":
		return true
	}
	return false
}

// isPortMap reports whether v is host:container ports, as in -p3306:3306.
func isPortMap(v string) bool {
	v = strings.TrimSuffix(strings.TrimSuffix(v, "/tcp"), "/udp")
	return strings.Contains(v, ":") && strings.Trim(v, "0123456789.:-") == ""
}
