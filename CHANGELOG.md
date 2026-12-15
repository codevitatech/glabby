# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.1.3] - 2026-12-15

### Security

- Labs, failure prompt: credentials on added diff lines (`+API_KEY=...`) are now
  masked, and very long runs of whitespace in a job log no longer slow redaction down.

### Fixed

- Labs, failure prompt: code that only looks like a secret stays readable.
  Import paths, diff headers and lines such as `session := helperSession(ctx)`
  or `if token == nil` are no longer masked; tokens, passwords (also in
  `SSHPASS=`, `API_KEY2=`, `NAME := value` forms) and long encoded values still are.
- Labs, failure prompt: logs with many commit hashes (for example `git log`
  output) no longer slow redaction down.

### Changed

- Labs, failure prompt: the project's CI configuration path is read once per
  10 minutes instead of on every open.
- Download links go through `https://codevita.solutions/glabby/dl/<version>/<file>`;
  the old links keep working.

## [1.1.2] - 2026-12-14

### Fixed

- Saving the config (`config set-context`, `use-context`, theme and other
  changes) keeps your comments and keys glabby does not know, such as those
  written by a newer version. If a merged file would not load back exactly, the
  plain file is written as before.
- Labs, failure prompt: the CI job definition is read from the project's CI
  configuration path. When that path is in another project, the prompt says so
  instead of showing an HTTP error; anything that is not a plain file path is
  not read.
- Labs, failure prompt: the "secrets masked" count covers only the lines that
  are in the prompt, and the job line no longer shows empty fields.

## [1.1.1] - 2026-12-14

### Changed

- The copyright holder is CodeVita Solutions (NOTICE and the about screen).
- The README says that `go install` builds with your own Go and recommends
  Go 1.27.5 or newer; the release binaries are built with it.

## [1.1.0] - 2026-12-13

### Changed

- The project moved to gitlab.com/codevita-solutions/glabby (GitHub:
  codevitatech/glabby; site: https://codevita.solutions/glabby/). Install with
  `go install gitlab.com/codevita-solutions/glabby/cmd/glabby@latest`; the old
  path stays at v1.0.0.
- Release binaries are built with Go 1.27.5, which fixes standard-library
  vulnerabilities in `net/http` and `encoding/json` that glabby can reach.
- The download links in the README count each download and then redirect to
  the file on GitLab. No address or other data is stored; see
  [PRIVACY.md](PRIVACY.md).

### Added

- `:runners` lists the instance runners on demand.
- Environments show when a refresh fails instead of keeping old data silently.
- PRIVACY.md: what telemetry and download counting send and keep, and what they
  never do.

### Fixed

- A write whose answer is very large is no longer reported as failed after it
  succeeded.
- A project group that fails to load is shown even when other rows exist.
- The instance section of `:runners` scrolls instead of sticking to the bottom.
- No blank terminal while the token is checked at start-up; the number of
  entries read from the config and recent-projects files is capped.
- A recent-projects file holding `null` no longer stops glabby.
- On older GitLab servers, a field found missing for one kind of list is no
  longer dropped from the others.

### Security

- The pip install command no longer lets a direct-URL dependency of a wheel
  see the token.
- State and config files are opened without following links, and the opened
  file is checked; syncing a directory after a write cannot hang on a FIFO.
- Control characters in host, context and config file names are cleaned before
  they are drawn or reported.
- The telemetry question says exactly what the payload holds.
- More fuzz tests with independent checks: write errors, downloads, redirects,
  state files and glab host matching.

### Experimental (opt-in)

- `failure-prompt`: `P` on a failed job (log, `:jobs`, pipeline graph) opens a
  preview of a prompt built from the job log, the CI job definition and the
  changed files, with secrets masked and CI text fenced as untrusted; `y` copies
  it.
- `ai-handoff`: `a` in that preview hands the prompt to an AI tool you already
  use, set in `ai.command` (an argument list, no shell). glabby calls no AI
  service and holds no AI key; the tool runs in a new empty folder by default.

## [1.0.0] - 2026-12-02

First public release.

### Added

- Pipelines with their stage and needs graph, timeline, upstream and downstream
  pipelines, and live job logs with sections, search and copy.
- Run, retry, cancel and play; new pipelines with `spec:inputs` and variables.
  Every write asks first; a read-only token shows `[ro]`.
- Merge requests (approve, merge, rebase, draft), environments (approvals,
  rollback, stop), jobs, schedules and runners.
- Packages with install commands, files and checksums; container images with
  `docker pull` by tag or digest; artifact downloads with progress.
- Contexts in the style of kubectl, a project picker, and tokens from
  `GITLAB_TOKEN`, the system keyring or `glab`.
- An API budget view, polling that slows down with the budget, 18 themes, an
  about screen, and notifications when a watched pipeline or job finishes.
- Opt-in anonymous telemetry: off until you say yes, and nothing is sent while
  no endpoint is configured.

### Experimental (opt-in)

- `celebrate`: a short celebration for production deploys and, 15-31 December,
  for the first passed pipeline of the day.

### Security

- glabby never puts the token in argv, logs, errors or the config file. A keyring
  token is bound to its host, and no token is sent after a redirect to another
  host. [SECURITY.md](SECURITY.md) lists the known limits.
- Server text is cleaned before it is drawn; API answers are bounded in size,
  items and time; copied commands are built from strictly checked names only.

[1.1.3]: https://gitlab.com/codevita-solutions/glabby/-/releases/v1.1.3
[1.1.2]: https://gitlab.com/codevita-solutions/glabby/-/releases/v1.1.2
[1.1.1]: https://gitlab.com/codevita-solutions/glabby/-/releases/v1.1.1
[1.1.0]: https://gitlab.com/codevita-solutions/glabby/-/releases/v1.1.0
[1.0.0]: https://gitlab.com/codevita-solutions/glabby/-/releases/v1.0.0
