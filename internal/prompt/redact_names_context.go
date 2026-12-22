package prompt

import "strings"

// The exceptions of redact_names.go hold only when the text around them does
// not make them a secret: these judgements look a bounded distance back.

// maxNameLookBack bounds how far in front of a key or a run its name is
// searched. Where the search ends before the answer, the text stays masked.
const maxNameLookBack = 64

// markup is what may stand between two words of a name: quotes, the backslashes
// of escaped quotes and Markdown emphasis.
const markup = "\"'`\\*_~"

// isFlagName reports whether the name at k is that of a flag (--key, -key): a
// dash is glued to it that is not the marker of a removed line in a diff.
func isFlagName(s string, k credKey) bool {
	i := k.start
	if k.quoted {
		i--
	}
	return i > 0 && s[i-1] == '-' && (k.sep == '=' || i > 1 && s[i-2] != '\n')
}

// isSecretKey reports whether what stands in front of a bare "key" makes it
// hold a secret: it is a flag, a part of a connection string or a query
// ("Id=1;Key=…", "&key=…"), or a qualified name.
func isSecretKey(s string, k credKey) bool {
	part := k.sep == '=' && k.start > 0 && strings.IndexByte(";&?", s[k.start-1]) >= 0
	return part || isFlagName(s, k) || isQualifiedKey(s, k.start)
}

// isQualifiedKey reports whether the word in front of the bare "key" at start,
// on the same line and apart by blanks, makes it the name of a secret: "API key"
// is API_KEY written out. "cache key" and "Project key" are not.
func isQualifiedKey(s string, start int) bool {
	limit := max(0, start-maxNameLookBack)
	i := backOver(s, start, limit, markup) // the key's own quotes
	blanks := i
	i = backOver(s, i, limit, " \t")
	if i == blanks {
		return false
	}
	if i == limit && limit > 0 {
		return true // blanks as far as the search goes: unsure
	}
	end := backOver(s, i, limit, markup+"()[]:")
	word := strings.Trim(s[backOverName(s, end, limit):end], "-_.")
	switch strings.ToLower(word) {
	case "api", "secret", "access", "private", "auth", "encryption", "signing", "master",
		"ssh", "license", "account", "service", "client", "deploy", "webhook",
		"pre-shared", "tls", "ssl", "gpg", "pgp", "rsa", "aes", "hmac", "decryption", "shared", "root", "admin",
		"aws", "azure", "stripe", "openai", "storage", "recovery", "activation", "vault", "wifi", "wpa":
		return true
	}
	return isSecretName(word)
}

// backOver returns where the bytes of set in front of i begin, not before limit.
func backOver(s string, i, limit int, set string) int {
	for i > limit && strings.IndexByte(set, s[i-1]) >= 0 {
		i--
	}
	return i
}

// backOverName returns where the name that ends at i begins, not before limit.
func backOverName(s string, i, limit int) int {
	for i > limit && (isIdentifierByte(s[i-1]) || s[i-1] == '.') {
		i--
	}
	return i
}

// isReadableRun reports whether the encoded run at start is shown: a public
// digest or a long name, unless it is the value of a sensitive name.
func isReadableRun(s string, start int, run string) bool {
	if isPublicDigest(s[:start], run) {
		at := start - len("sha256:")
		// "name:tag@sha256:…" pins an image, whatever the image is called.
		return at > 0 && s[at-1] == '@' || !followsSecretName(s, at, run)
	}
	return isLongName(run) && !followsSecretName(s, start, run) && !isBesideSecretName(s, start) &&
		!isUnderSecretName(s, start) && !isPathOfPassword(s, start, run)
}

// isPasswordWord reports whether word is one that only ever names a password.
func isPasswordWord(word string) bool {
	switch strings.ToLower(word) {
	case "password", "passwd", "passphrase", "passcode", "pwd":
		return true
	}
	return false
}

// isPathOfPassword reports whether the run is under a password in a path or a
// dotted name, as in "password/…" and "db_password.…". "reset-password/…" is a
// route, not a secret.
func isPathOfPassword(s string, start int, run string) bool {
	for {
		segment, rest, found := strings.Cut(run, "/")
		if !found {
			break
		}
		if isPasswordWord(segment) {
			return true
		}
		run = rest
	}
	if start == 0 || s[start-1] != '.' {
		return false
	}
	words := nameWords(s[backOverName(s, start-1, max(0, start-maxNameLookBack)) : start-1])
	return len(words) > 0 && isPasswordWord(words[len(words)-1])
}

// maxNameLine bounds a line that isUnderSecretName reads.
const maxNameLine = 128

// lineBefore returns where the line that holds i starts, when it is short.
func lineBefore(s string, i int) (int, bool) {
	low := max(0, i-maxNameLine)
	n := strings.LastIndexByte(s[low:i], '\n')
	return low + n + 1, n >= 0 || low == 0
}

// isUnderSecretName reports whether the run at at is the first of its line,
// under a line that holds nothing but the name of a secret, perhaps with one
// comment line between them.
func isUnderSecretName(s string, at int) bool {
	start, ok := lineBefore(s, at)
	if !ok || strings.Trim(s[start+traceStampLen(s[start:at]):at], " \t+-"+markup) != "" {
		return false
	}
	for skipped := false; start > 0; skipped = true {
		end := start - 1
		if start, ok = lineBefore(s, end); !ok {
			return false
		}
		line := strings.Trim(s[start+traceStampLen(s[start:end]):end], " \t\r+-")
		if !skipped && (strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//")) {
			continue
		}
		name := strings.Trim(line, " \t:=|>"+markup)
		// "PASS" is the result of a test.
		return name != "PASS" && !isPlainKeyValue(name, "") && backOverName(name, len(name), 0) == 0 && isSecretName(name)
	}
	return false
}

// isBesideSecretName reports whether one of the three words in front of at, on
// the same line, names a secret: "password is …", "PASSWORD '…'" and
// "| password | … |" have no ":" or "=" in front of the value. A bare "key" does not
// count, nor does a part of a path or of a dotted name.
func isBesideSecretName(s string, at int) bool {
	limit := max(0, at-maxNameLookBack)
	i := at
	for range 3 {
		for i > limit && s[i-1] != '\n' && s[i-1] != '.' && !isIdentifierByte(s[i-1]) {
			i--
		}
		start := backOverName(s, i, limit)
		if start == i {
			return false
		}
		word := strings.Trim(s[start:i], "-_")
		switch strings.ToLower(word) {
		case "value": // the pair of a name that is not looked for here: unsure
			return true
		case "bearer", "identified": // "Bearer …", "IDENTIFIED BY '…'"
			return true
		}
		// "PASS" is the result of a test.
		if word != "PASS" && !strings.EqualFold(word, "key") && !strings.EqualFold(word, "keys") && isSecretName(word) {
			return true
		}
		i = start
	}
	return false
}

// followsSecretName reports whether the text at at is the value of a sensitive
// name that the passes before did not take whole, as in "password=(…" or
// "password: Bearer …": a name, ":" or "=", and at most two words with
// punctuation around them.
func followsSecretName(s string, at int, run string) bool {
	limit := max(0, at-maxNameLookBack)
	i, ok := backToSeparator(s, at, limit)
	if !ok {
		return i == limit && limit > 0 // no answer within reach: unsure
	}
	i = backOver(s, i, limit, ":=")
	end := backOver(s, i, limit, " \t"+markup+")]?")
	start := backOverName(s, end, limit)
	k := credKey{start: start, name: s[start:end]}
	if !isSecretName(k.name) {
		return false
	}
	// A bare "key" keeps its own rule.
	k.sep = s[i] // the separator, for a flag or a query
	return !isPlainKeyValue(k.name, run) || isSecretKey(s, k)
}

// backToSeparator walks back from the value at i to behind the ":" or "=" in
// front of it. A line break counts as punctuation only between the separator
// and the first word, as in a YAML list under a key.
func backToSeparator(s string, i, limit int) (int, bool) {
	const punctuation = " \t()[]{}<>\"'`\\!&*|-+~$\x00"
	set := punctuation + "\r\n"
	for words := 0; ; words++ {
		i = backOver(s, i, limit, set)
		if i == limit {
			return i, false
		}
		if s[i-1] == ':' || s[i-1] == '=' {
			return i, true
		}
		start := backOverName(s, i, limit)
		if start == i || words == 2 {
			return i, false
		}
		i, set = start, punctuation
	}
}
