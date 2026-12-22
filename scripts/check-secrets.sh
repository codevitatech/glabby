#!/bin/sh
# Fails when a secret file is tracked or a tracked text file holds something
# shaped like a credential. Prints the path, or path:line, never the value.
# Exit status: 0 clean, 1 findings, 2 the check could not run.
# Not seen: files that were never added (git add first) and UTF-16 text.
# Plain POSIX sh: it also runs under busybox ash.

LC_ALL=C
export LC_ALL

die() {
	echo "check-secrets: $1" >&2
	exit 2
}

top=$(git -c safe.directory="$PWD" rev-parse --show-toplevel) || die "not a git checkout"
cd "$top" || die "cannot enter the checkout"
errors=$(mktemp) || die "mktemp failed"
trap 'rm -f "$errors"' EXIT

repo() {
	git -c safe.directory="$top" -c core.quotePath=false -c grep.column=false "$@"
}

# Secret files by name, at any depth and in any case (.ENV is .env on macOS).
files=$(repo ls-files -- \
	':(glob,icase)**/.env' ':(glob,icase)**/.env/**' ':(glob,icase)**/.env.*' \
	':(glob,exclude)**/.env.example' \
	':(glob,icase)**/*.pem' ':(glob,icase)**/*.key' \
	':(glob,icase)**/*.p12' ':(glob,icase)**/*.pfx' \
	':(glob,icase)**/id_rsa*' ':(glob,icase)**/id_dsa*' \
	':(glob,icase)**/id_ecdsa*' ':(glob,icase)**/id_ed25519*' \
	':(glob,icase)**/.netrc' ':(glob,icase)**/*.tfstate*' \
	':(glob,icase)**/kubeconfig*' 2>"$errors")
status=$?
[ "$status" -eq 0 ] && [ ! -s "$errors" ] || {
	cat "$errors" >&2
	die "git ls-files failed ($status)"
}

# Token prefixes, cloud access key ids and private key blocks. The patterns are
# written so that no line of this script matches them. -a: with -I one
# .gitattributes line or NUL byte would turn the scan off without a word.
scan() {
	repo grep "$@" --no-color -naE \
		-e '(glpat|gldt|glptt|glrt|glcbt|gloas|glft|glimt|glsoat|glffct|glagent|gh[opsur]|github_pat)[-_][A-Za-z0-9_-]{20,}' \
		-e 'GR1348941[A-Za-z0-9_-]{20,}' \
		-e 'A(KIA|SIA)[0-9A-Z]{16}' \
		-e 'BEGIN [A-Z ]*PRIVATE KEY' 2>"$errors"
	status=$?
	# git grep reports 1 for "no match", also after a file it could not read.
	[ "$status" -le 1 ] && [ ! -s "$errors" ] || {
		cat "$errors" >&2
		die "git grep failed ($status)"
	}
}

# The files on disk and the index: a commit takes the index.
hits=$(scan) || exit 2
staged=$(scan --cached) || exit 2
hits=$(printf '%s\n%s\n' "$hits" "$staged")

# The allow list: two test fixtures, each matched by file and whole line. The
# empty line comes from joining the two scans.
if [ -n "$hits" ]; then
	hits=$(printf '%s\n' "$hits" | grep -avE -e '^$' \
		-e '^internal/prompt/redact_test\.go:[0-9]+:[[:space:]]+\{"private key block", "before -----BEGIN RSA PRIVATE[ ]KEY-----\\nabc\\n-----END RSA PRIVATE[ ]KEY----- after", "before \[MASKED\] after", 1\},$' \
		-e '^internal/prompt/masked_test\.go:[0-9]+:[[:space:]]+lines\[5\] = "-----BEGIN RSA PRIVATE[ ]KEY-----"$')
	status=$?
	[ "$status" -le 1 ] || die "filtering the matches failed ($status)"
fi

[ -n "$files$hits" ] || exit 0

if [ -n "$files" ]; then
	echo "check-secrets: secret files are tracked:" >&2
	printf '%s\n' "$files" >&2
fi
if [ -n "$hits" ]; then
	echo "check-secrets: possible credentials (value not shown):" >&2
	# Keep only path:line (cut early when the path itself holds ":12:").
	printf '%s\n' "$hits" |
		awk '{ if (match($0, /:[0-9]+:/)) print substr($0, 1, RSTART + RLENGTH - 2) }' |
		sort -u >&2
fi
exit 1
