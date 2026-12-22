# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.2.3] - 2026-12-22

### Fixed

- Prompts (preview, clipboard, AI handoff) keep what the model needs readable: long test, class, job and flag names, the short or wordy value of a bare `key:`, Go code such as `keyStart := start + 1`, `sha256:` digests and `name:tag@sha256:` image references are no longer masked.
- Prompts mask secrets given on a command line: `--password x` and the like, `-p` after `docker login` (and podman, buildah, skopeo, `helm registry`) or `sshpass`, `mysql -px`, what `echo` or `printf` pipes into `--password-stdin`, npm `_authToken`, `--from-literal=password=x`, `Pwd=` and AWS access key ids.
- Prompts mask secrets in JSON written inside a JSON string (`\"password\": \"x\"`) or inside a quoted error message, in GitLab's expanded variable form (`value:` on a deeper line under `DB_PASSWORD:`), in one-line fields such as a failure reason, in Markdown code spans, after Markdown names (`**Password:** x`), in the table cell next to `password` (unless it holds only plain words), in the strings of a JSON list under a sensitive key, behind a YAML tag and in a `value` written before its `name`.
- A relative `XDG_DOWNLOAD_DIR` is ignored and downloads go to `~/Downloads`, instead of an error about a `download_dir` you never set.

## [1.2.2] - 2026-12-21

### Fixed

- Prompts (preview, clipboard, AI handoff) mask more secret forms: dotted keys (`spring.datasource.password=`, also quoted in JSON or YAML), XML elements and `key`/`value` attributes, plist `<key>`/`<string>` pairs, Dockerfile `ENV NAME value` (also in docker build logs), every form of URL userinfo and `curl -u`, Kubernetes, ECS and Terraform name/value pairs, YAML block scalars, PGP and cut-off private key blocks, and the GitLab token prefixes `glft`, `glcbt`, `glimt`, `glsoat`, `glffct`, `glagent` and `GR1348941`. Ordinary code such as `c.cfg.token = tok` and keys such as `token.ttl=60` stay readable.
- `ai.command` also refuses codex `--full-auto`, `--dangerously-bypass-approvals-and-sandbox`, `-a`/`--ask-for-approval never`, `-s`/`--sandbox danger-full-access` and the same settings through `-c`/`--config`, Copilot CLI `--allow-all-tools`, aider `--yes-always` and cursor-agent `-f`/`--force`; the docs no longer say the prompt argument is visible only to your own user.
- The top bar says `idle` instead of `API —` when no request was made in the current rate-limit window.
- A relative `XDG_STATE_HOME` or `XDG_CONFIG_HOME` is ignored, as the XDG spec says; files no longer land in the working directory.
- `recent.json` with data after a top-level `null` is reported as invalid instead of read as empty.
- The Docker image is built with Go 1.27.5: the build stage pins `golang:1.27.5-alpine` by digest.

## [1.2.1] - 2026-12-16

### Added

- `glabby telemetry off` and `glabby telemetry on` turn the anonymous usage counts off and on.

### Changed

- Anonymous usage counts are now on by default for new installs. The first start shows a notice saying so; press `n` there, or run `glabby telemetry off`, to turn them off. Nothing is sent before the next day, and an answer you gave before (on or off) is kept.

### Fixed

- Builds without a telemetry receiver (development builds) no longer count usage.

## [1.2.0] - 2026-12-16

### Added

- Merge requests: `enter` opens an overview (state, branches, approvals,
  pipeline, labels, the start of the description and the changed files with
  their `+`/`−` counts), read once when it opens and never polled; `p` still
  opens the pipeline.
- A full-screen diff of each file with old and new line numbers: `n`/`N` move
  between hunks, `]`/`[` between files. Diff text is cleaned like job logs.
- `o` opens the merge request or the file in the browser, only for an https
  link on the context's server; otherwise the link is copied.
- Labs, `ai-handoff`: `P` on a merge request's overview builds a redacted
  review prompt for your AI tool. Files that usually hold secrets are left out
  unless you choose them, and nothing is posted to GitLab.
- Labs, `play`: `:play` on a running pipeline opens Friday 17:00, a one-minute
  lane game that follows the pipeline without extra requests and stops with a
  result card when it finishes.
- Labs, `celebrate`: in December the first passed pipeline of the day also
  strings coloured lights along the rule under the header. They chase while the
  carol plays and stay lit for the rest of the day; while the carol plays they
  also run along the stage arrows of a pipeline graph.

### Changed

- Release builds can now send the anonymous daily counts described in
  PRIVACY.md, but only after you say yes when glabby asks at the first start.
  Until then nothing is sent, and `--no-telemetry` or `DO_NOT_TRACK=1` still
  turn it off.

### Security

- A link is opened in the browser only when it is an https link on the
  context's server and contains no characters a shell or `cmd` could act on;
  otherwise it is copied. This closes a way to run a command through a crafted
  link on WSL.
- More files that usually hold secrets are left out of AI review prompts
  unless you choose them.

### Fixed

- Opening the overview of a large merge request no longer freezes the screen.
- On WSL without `xdg-open`, links open in the Windows browser.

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
