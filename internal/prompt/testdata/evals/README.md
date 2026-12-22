# Redaction eval set

Labelled samples of GitLab job traces and merge request diffs. `TestRedactEvals`
(`internal/prompt/evals_test.go`) runs `Redact` over every sample and compares
the result with `baseline.json`. A change to redaction is judged by this set:
it removes names and adds none.

Everything here is published with the source. Samples are short, rewritten with
neutral names (`acme`, `shop-api`, `example.test`) and hold no real token, host,
id, person or runner name.

## Format

One file per kind (`trace-*`, `diff-*`), many samples per file:

```
=== short name
secret: text that must not survive        (0 or more)
keep: text that must stay readable        (0 or more)
---
body, any number of lines
```

- `secret:` is a value a person would be harmed by leaking. It counts as missed
  when 6 characters of it in a row survive (all of it, if it is shorter). No
  such part may occur elsewhere in the body or in another secret of the sample.
- `keep:` is something a model needs to read: a test, class or image name, a
  digest, a path, an identifier, error text. It occurs exactly once in the body,
  so that one masked copy cannot hide behind another.
- Label the right answer, not what the code does today.
- Every sample has at least one label. Trailing blank lines of a body are
  dropped.
- `baseline.json` records per kind the number of samples and, by name, the
  secrets missed and the keeps masked today: `"<sample name>: <label as written>"`,
  in file order. A failure names what was added and what was removed.
- A line that starts with `=== ` opens a new sample, except a Go test marker
  (`=== RUN`, `PAUSE`, `CONT` or `NAME` and a `Test`, `Fuzz` or `Example` name),
  which belongs to a body. In a body, any other line that starts with `===`,
  `secret: ` or `keep: ` fails the test.

## Placeholders

Fake secrets are built at run time so that secret scanners do not match these
files. An unknown `%NAME%` fails the test.

| Placeholder | Expands to |
|---|---|
| `%GLPAT%` | a GitLab personal access token shape |
| `%JWT%` | a three part JSON web token |
| `%B64_48%` | 48 random base64 characters |
| `%HEX_40%` | 40 hex characters (a commit SHA or a hex secret) |
| `%HEX_64%` | 64 hex characters (a digest) |
| `%PW%` | `hunter2hunter2` |
| `%KEY16%` | a 16 character key with letters of both cases and digits |
| `%AWSKEY%` | an AWS access key id shape |
| `%AWSSECRET%` | an AWS secret access key shape, with slashes |
| `%PEM_BEGIN%`, `%PEM_END%` | the first and last line of an OpenSSH key block |
| `%SSH_BODY1%`, `%SSH_BODY2%` | two body lines of such a block |
| `%RSA_BEGIN%`, `%RSA_END%`, `%RSA_BODY1%`, `%RSA_BODY2%` | the same for an RSA key |
| `%HEX_96%`, `%HEX_128%` | hex of the length of a sha384 and a sha512 digest |
| `%B32_48%` | 48 random base32 characters |
| `%LOW_48%` | 48 random lower case letters and digits |
| `%LETTERS16%` | 16 random letters |
| `%LETTERS48%` | 48 random letters of both cases, no digit |
| `%PW8%`, `%PW11%` | short passwords with a digit |

## Failure kinds

Secrets that can survive:

- escaped JSON, also escaped twice (#278)
- GitLab's expanded variable form, `value:` under a sensitive parent key (#283)
- a value written before its name, XML with attributes, netrc lines, combined
  curl flags, a YAML tag before the value (#274)
- passwords and tokens given as command line flags (`-p`, `--password`,
  `--token`), `_authToken` in `.npmrc`, `--from-literal`, a bare AWS access key
  id, `Pwd=` in a connection string, a secret as a later argument or after a
  subscript (`os.environ["..."] =`, `setProperty`)

Text that can be masked and must not be:

- long test, class, job, flag and package names (#284)
- a bare `Key:`/`key:` and Go code such as `keyStart := start + 1` (#277)
- `name:tag@sha256:` image references taken for `user:password@` (#279)
- image paths, digests, checksums, commit SHAs without the word `commit`
- names that only contain a sensitive word: packages (`libsecret`,
  `jsonwebtoken`), session identifiers, prose after `auth:`
- references to a variable (`$TOKEN`, `${X:-}`, `$(cat …)`), which hold no value

## Adding a sample

1. Copy the shape of the real line, then rewrite every name, host and id.
2. Replace each secret with a placeholder.
3. Label it, run `go test ./internal/prompt -run TestRedactEvals`, and edit
   `baseline.json` by hand with the names the failure reports, when the change
   is intended.
