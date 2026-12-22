package prompt

import "strings"

// The rules of this file make harmless text readable again: long names (#284),
// bare keys and Go code (#277) and image digests (#279). Each one is an
// exception to a mask, so an unsure text stays masked. An exception holds for
// its own rule only: what another rule finds in the same text stays hidden.

// The limits of a long name. They were measured: the test of random strings
// holds them against every alphabet a token is written in.
const (
	minNameWords    = 3
	minAverageWord  = 4
	maxWord         = 20
	minVoweledWord  = 4
	maxConsonantRun = 4
	maxDigitGroup   = 4
	maxLetterDigits = 1 // digit groups that touch a letter
	shortRow        = 4 // words in a row that are judged together
	minRowLetters   = 11
)

// The limits of the value of a bare "key".
const (
	minSecretValue = 8  // GitLab's own minimum for a masked variable
	minWordedValue = 16 // from here on the words are judged
)

// maxImageTag is the longest tag a registry takes.
const maxImageTag = 128

// isLongName reports whether an encoded run is a long name, such as that of a
// test, a class or a job: at least three words that read as words. It looks at
// each byte a constant number of times.
func isLongName(run string) bool {
	if strings.ContainsAny(run, "+=") || !hasFewDigits(run) {
		return false
	}
	words, ok := readWords(run)
	return ok && words >= minNameWords && !hasShortWords(run) && !hasGluedDigitAfterSecret(run)
}

// hasShortWords reports whether shortRow words in a row hold fewer than
// minRowLetters letters, as the camel-case steps of a random tail do behind a
// real name ("production-database-password-kRtQbXmLpWzD").
func hasShortWords(run string) bool {
	var row [shortRow]int
	words, letters := 0, 0
	for i := 0; i < len(run); {
		if !isLetter(run[i]) {
			i++
			continue
		}
		end := camelWordEnd(run, i)
		letters += end - i - row[words%shortRow]
		row[words%shortRow] = end - i
		if words++; words >= shortRow && letters < minRowLetters {
			return true
		}
		i = end
	}
	return false
}

// hasGluedDigitAfterSecret reports whether a digit touches a letter behind a
// word such as "password", as in "admin-database-password-Summer2026".
func hasGluedDigitAfterSecret(run string) bool {
	secret := false
	for i := 0; i < len(run); {
		if !isLetter(run[i]) {
			end := max(i+1, skipDigits(run, i))
			if secret && isWordByte(run[i]) && run[i] != '_' &&
				(i > 0 && isLetter(run[i-1]) || end < len(run) && isLetter(run[end])) {
				return true
			}
			i = end
			continue
		}
		end := camelWordEnd(run, i)
		switch strings.ToUpper(run[i:end]) {
		case "PASSWORD", "PASSWD", "PASSPHRASE", "PASSCODE", "SECRET", "TOKEN", "PWD":
			secret = true
		}
		i = end
	}
	return false
}

// readWords splits v into letter words at everything that is not a letter and
// at camel-case steps (HTTPServer is HTTP and Server), and reports whether
// they all read as words and are long enough on average. It stops at the first
// word that does not.
func readWords(v string) (words int, ok bool) {
	letters := 0
	for i := 0; i < len(v); {
		if !isLetter(v[i]) {
			i++
			continue
		}
		end := camelWordEnd(v, i)
		if !isSpeakable(v[i:end]) {
			return 0, false
		}
		words++
		letters += end - i
		i = end
	}
	return words, letters >= minAverageWord*words
}

// camelWordEnd returns the end of the word that starts at i. It looks at most
// one byte past maxWord, where a word is too long anyway.
func camelWordEnd(v string, i int) int {
	j := i + 1
	for j < len(v) && j-i <= maxWord && isLetter(v[j]) {
		if isUpperByte(v[j]) && (!isUpperByte(v[j-1]) || j+1 < len(v) && isLetter(v[j+1]) && !isUpperByte(v[j+1])) {
			break
		}
		j++
	}
	return j
}

func isUpperByte(b byte) bool { return b >= 'A' && b <= 'Z' }

func isLetter(b byte) bool { return isUpperByte(b) || b >= 'a' && b <= 'z' }

// isSpeakable reports whether a letter word can be one of a language: not too
// long, a vowel unless it is short, and no long row of consonants.
func isSpeakable(word string) bool {
	if len(word) > maxWord {
		return false
	}
	vowel, consonants := false, 0
	for i := range len(word) {
		if strings.IndexByte("aeiouyAEIOUY", word[i]) >= 0 {
			vowel, consonants = true, 0
			continue
		}
		if consonants++; consonants > maxConsonantRun {
			return false
		}
	}
	return vowel || len(word) < minVoweledWord
}

// hasFewDigits reports whether the digits of run are those of a name: short
// groups, and only one of them glued to letters.
func hasFewDigits(run string) bool {
	glued := 0
	for i := 0; i < len(run); i++ {
		end := skipDigits(run, i)
		if end == i {
			continue
		}
		if end-i > maxDigitGroup {
			return false
		}
		if i > 0 && isLetter(run[i-1]) || end < len(run) && isLetter(run[end]) {
			glued++
		}
		i = end - 1
	}
	return glued <= maxLetterDigits
}

// isPublicDigest reports whether run is the digest of "sha256:…", "sha384:…"
// or "sha512:…", where before is the text in front of it.
func isPublicDigest(before, run string) bool {
	var length int
	switch {
	case strings.HasSuffix(before, "sha256:"):
		length = 64
	case strings.HasSuffix(before, "sha384:"):
		length = 96
	case strings.HasSuffix(before, "sha512:"):
		length = 128
	}
	return len(run) == length && hexLength(run) == length && length > 0
}

// hexLength returns how many hex digits v starts with.
func hexLength(v string) int {
	n := 0
	for n < len(v) && isHex(rune(v[n])) {
		n++
	}
	return n
}

// isImageReference reports whether "name:tag@sha256:…", which reads like
// "user:password@host", is an image pinned by its digest. userinfo ends with
// the "@" and host is what follows. With a scheme, what follows the first ":"
// holds "//", which no tag does, so only text without one is a reference.
func isImageReference(userinfo, host string) bool {
	_, tag, _ := strings.Cut(strings.TrimSuffix(userinfo, "@"), ":")
	if len(tag) > maxImageTag {
		return false
	}
	for i := range len(tag) {
		if !isIdentifierByte(tag[i]) && tag[i] != '.' {
			return false
		}
	}
	algorithm, rest, _ := strings.Cut(host, ":")
	if len(algorithm) != len("sha256") {
		return false
	}
	n := hexLength(rest)
	return isPublicDigest(algorithm+":", rest[:n]) && (n == len(rest) || !isIdentifierByte(rest[n]))
}

// isPlainKeyValue reports whether value, without quotes, cannot be a secret
// under the bare name "key", which names a cache, an environment or a field far
// more often than it holds a credential: it is too short for a masked
// variable, reads as words, or names a variable.
func isPlainKeyValue(name, value string) bool {
	switch name {
	case "key", "Key", "keys", "Keys":
	default:
		return false
	}
	switch {
	case len(value) < minSecretValue:
		return true
	case value[0] == '$':
		return isUpperVariable(value[1:])
	case !isWordText(value):
		return false
	case len(value) < minWordedValue:
		return isShortWords(value)
	}
	_, ok := readWords(value)
	return ok
}

// isShortWords judges a value of 8 to 15 letters: it may be of abbreviations
// (vpc-id-gw), but not of unspeakable words or of the many short camel-case
// steps of random letters (kRtQbXmLp).
func isShortWords(v string) bool {
	words, letters, camel := 0, 0, false
	for i := 0; i < len(v); {
		if !isLetter(v[i]) {
			i++
			continue
		}
		end := camelWordEnd(v, i)
		if !isSpeakable(v[i:end]) {
			return false
		}
		camel = camel || i > 0 && isUpperByte(v[i]) && v[i-1] >= 'a' && v[i-1] <= 'z'
		words++
		letters += end - i
		i = end
	}
	return !camel || words < 3 || letters >= 3*words
}

// isWordText reports whether v holds only letters and what joins words. It
// stops at the first other byte, so that a value that holds further keys is not
// read again at each of them.
func isWordText(v string) bool {
	for i := range len(v) {
		if !isLetter(v[i]) && strings.IndexByte("_./+-", v[i]) < 0 {
			return false
		}
	}
	// "+" is base64, never part of the words of a long value.
	return len(v) < minWordedValue || strings.IndexByte(v, '+') < 0
}

// isUpperVariable reports whether v is NAME or {NAME} in upper case.
func isUpperVariable(v string) bool {
	if inner, ok := strings.CutPrefix(v, "{"); ok {
		if v, ok = strings.CutSuffix(inner, "}"); !ok {
			return false
		}
	}
	return isUpperName(v)
}

// isReadable reports whether the value of k, which ends at end, is shown though
// its name is a sensitive one: it is Go code, or the harmless value of a bare
// "key".
func isReadable(s string, k credKey, end int) bool {
	start := k.valueStart
	// An earlier pass cut the value off: what is left is only a part of it.
	if strings.HasPrefix(s[end:], sentinel) || strings.HasPrefix(s[end:], maskToken) {
		return false
	}
	if isCodeValue(s, k, end) {
		return true
	}
	if isQuote(s[start]) {
		// A quote that is escaped does not close the value: it goes on.
		if end-start < 2 || s[end-1] != s[start] || escapedAt(s, end-1) {
			return false
		}
		start, end = start+1, end-1
	}
	return isPlainKeyValue(k.name, s[start:end]) && !isSecretKey(s, k)
}

// isReadableSpanKey is isReadable for a bare "key" that a rule parsed in
// s[from:].
func isReadableSpanKey(s string, k credKey, from int) bool {
	if !isPlainKeyValue(k.name, "") {
		return false
	}
	k.start, k.end, k.valueStart = k.start+from, k.end+from, k.valueStart+from
	end := credentialValueEnd(s, k.valueStart)
	return end > k.valueStart && isReadable(s, k, end)
}

// isCodeValue reports whether the unquoted value of k is code: a name or a call
// after ":=" of a local variable, a function literal, or the bounds of a slice.
func isCodeValue(s string, k credKey, end int) bool {
	start := k.valueStart
	if isQuote(s[start]) {
		return false
	}
	value, called := s[start:end], end < len(s) && s[end] == '('
	declared := strings.HasPrefix(s[skipSpaces(s, k.end):], ":=")
	switch {
	case called && value == "func" && (declared || k.sep == '='):
		return true
	case declared:
		// Go code has no "_" or "-" in a local name: db_password := x is a Makefile.
		local := k.name != "" && k.name[0] >= 'a' && k.name[0] <= 'z' && !strings.ContainsAny(k.name, "_-")
		return local && (isNameOf(value, "_.") || called && isNameOf(value, "_.0123456789"))
	}
	return isSliceBounds(s, k, end)
}

// isNameOf reports whether v starts with a letter or "_" and holds only letters
// and the bytes of extra.
func isNameOf(v, extra string) bool {
	if v == "" || !isLetter(v[0]) && v[0] != '_' {
		return false
	}
	for i := range len(v) {
		if !isLetter(v[i]) && strings.IndexByte(extra, v[i]) < 0 {
			return false
		}
	}
	return true
}

// isSliceBounds reports whether the key and its value are the a[low:high] of
// code, written without blanks: after a name, ")" or "]", with two names
// without digits. "[token:abc]" on its own is not.
func isSliceBounds(s string, k credKey, end int) bool {
	open := k.start - 1
	if k.quoted || open < 1 || s[open] != '[' || end >= len(s) || s[end] != ']' {
		return false
	}
	if before := s[open-1]; !isIdentifierByte(before) && before != ')' && before != ']' {
		return false
	}
	// "[INFO][password:hunter]" is a field of a log line: a bound is a longer name.
	field := sensitiveWords[strings.ToUpper(k.name)] || isShortName(k.name) || strings.Contains(k.name, "_") && isSensitiveName(k.name)
	return s[k.end] == ':' && k.valueStart == k.end+1 && !field &&
		isNameOf(k.name, "_") && isNameOf(s[k.valueStart:end], "_")
}
