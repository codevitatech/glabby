<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/glabby-logotype-white.png">
    <img src="assets/brand/glabby-logotype-black.png" alt="glabby" width="300">
  </picture>
</p>

<p align="center"><b>A keyboard-first terminal UI for GitLab.</b></p>

<p align="center">
  <a href="https://gitlab.com/codevita-solutions/glabby/-/releases"><img src="https://img.shields.io/gitlab/v/release/codevita-solutions%2Fglabby?sort=semver&label=release&color=FC6D26" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License: Apache 2.0"></a>
  <img src="https://img.shields.io/badge/go-1.27-00ADD8" alt="Go 1.27">
  <img src="https://img.shields.io/badge/platform-linux%20%7C%20macOS%20%7C%20windows-555" alt="Linux, macOS and Windows">
</p>

<p align="center">
  <a href="#installation">Installation</a> ·
  <a href="#getting-started">Getting started</a> ·
  <a href="#keyboard-reference">Keys</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#privacy">Privacy</a> ·
  <a href="README.tr.md">Türkçe</a>
</p>

<p align="center"><img src="assets/screenshots/graph.png" alt="A failed pipeline in glabby: stages, the selected job, its timeline and details" width="860"></p>

glabby brings the GitLab pages you keep open all day into one terminal:
pipelines and their graph, live job logs, merge requests, deployments, packages
and container images. Read them and act on them without leaving the keyboard.

## Highlights

- **Pipelines at a glance.** Stages or the `needs` graph, what a job waits for
  and what waits for it, a timeline with queue and run time, upstream and
  downstream pipelines, and the live log one key away.
- **Act where you read.** Start, retry, cancel and play jobs; approve and merge;
  roll back a deployment. Every write asks for confirmation or opens a form
  first, and a read-only token turns writes off (`[ro]`).
- **Gentle on the API.** Only the screen on top polls, polling slows down as
  your rate limit shrinks, and one GraphQL query replaces many REST calls.
- **Many servers, one tool.** kubectl-style contexts for gitlab.com and
  self-managed instances, each with its own project and registry host.
- **Safe with untrusted text.** Job logs, names and messages are sanitised
  before they are drawn, so they cannot send escape sequences to your terminal.

## Features

| Screen | Command | What it is for |
| --- | --- | --- |
| Pipelines | `:pipelines` (`pl`) | list, search, start, retry, cancel; `enter` opens the graph, the timeline and the job logs |
| Merge requests | `:merge_requests` (`mr`) | pipeline, approvals and merge state; an overview with the changed files and a full-screen diff; approve, merge, rebase, draft |
| Environments | `:environments` (`env`) | latest deployments; approve, reject, roll back, stop |
| Jobs | `:jobs` (`j`) | the last 100 jobs by status; retry, cancel, play, download artifacts |
| Schedules | `:schedules` (`sch`) | readable cron and a countdown; run now, switch on and off |
| Runners | `:runners` (`rn`) | project and group runners and their jobs; pause and resume |
| Packages | `:packages` (`pkg`) | versions, files, checksums, install commands, downloads |
| Container images | `:registry` (`cr`) | repositories and tags; copy `docker pull` by tag or digest |
| Projects, contexts | `:projects`, `:contexts` | switch project or server |
| Themes | `:theme` | 18 colour themes with live preview, one of them colour-blind safe |
| Rate limit, about | `:ratelimit`, `:about` | API budget; version, session and diagnostics to copy |

While a pipeline graph or job log is open, glabby tells you when it finishes and
rings the terminal bell (`--no-bell` turns the bell off).

## Requirements

- gitlab.com or a self-managed GitLab (CE or EE). Fields an older server does
  not know are left out; approvals depend on the GitLab edition.
- A UTF-8 terminal. The themes are designed for a dark background.
- glabby does not replace or need [`glab`](https://gitlab.com/gitlab-org/cli),
  but it can use its login.

## Installation

### Prebuilt binaries

Download the archive for your system (Linux, macOS or Windows; amd64 or arm64),
verify it against `checksums.txt` and put `glabby` on your `PATH`. From v1.1.0
on, the links below count the download (no address or other data is stored,
see [PRIVACY.md](PRIVACY.md)) and then redirect to the file on GitLab:

```bash
VERSION=1.2.3   # the release you want, without the leading v
BASE=https://codevita.solutions/glabby/dl/$VERSION
curl -LO "$BASE/glabby_${VERSION}_linux_amd64.tar.gz"
curl -LO "$BASE/checksums.txt"
sha256sum --ignore-missing -c checksums.txt
tar xzf "glabby_${VERSION}_linux_amd64.tar.gz" glabby
sudo install glabby /usr/local/bin/
```

The files of a release are `glabby_<version>_linux_{amd64,arm64}.tar.gz`,
`glabby_<version>_darwin_{amd64,arm64}.tar.gz`,
`glabby_<version>_windows_{amd64,arm64}.zip` and `checksums.txt`. They are
also on the [releases page](https://gitlab.com/codevita-solutions/glabby/-/releases)
(direct links there are not counted).

The binaries are not signed. On macOS, remove the quarantine flag with
`xattr -d com.apple.quarantine glabby`.

### With Go

Requires Go 1.27. `go install` builds with your own Go, so use Go 1.27.5 or
newer: it fixes standard-library vulnerabilities that glabby can reach. The
release binaries are built with it.

```bash
go install gitlab.com/codevita-solutions/glabby/cmd/glabby@latest
```

### From source

```bash
git clone https://gitlab.com/codevita-solutions/glabby.git
cd glabby
make build        # writes bin/glabby
```

### Docker

```bash
docker build -t glabby .
docker run -it --rm -e GITLAB_TOKEN -e GITLAB_HOST \
  -v ~/.config/glabby:/home/app/.config/glabby:ro \
  glabby --no-telemetry
```

Create a context on the host first (see below); the container reads it and has
no keyring. Set `GITLAB_HOST` for a self-managed server. If the mounted
directory does not exist, Docker creates it as root and glabby cannot read it.

## Getting started

```bash
glabby config set-context work --host gitlab.com --project group/project
printf '%s\n' "$TOKEN" | glabby config set-token work
glabby config use-context work
glabby
```

Without a project (from `--project`, the context or the git remote of the
working directory) glabby opens the project picker. Press `:` for the command
palette; the bottom line of every screen lists its keys.

### Token

Create a personal access token (avatar → **Edit profile** → **Access Tokens**)
with one of these scopes:

| Scope | Access |
| --- | --- |
| `read_api` | read only, shown as `[ro]` in the top bar |
| `api` | read and write |

The token is read from standard input, never from the command line. glabby looks
for it in this order:

1. `GITLAB_TOKEN`, when `GITLAB_HOST` matches the context's host (an empty
   `GITLAB_HOST` counts as gitlab.com);
2. the system keyring (`config set-token`), bound to the context's host;
3. the `glab` configuration, after `glab auth login`. Its web login creates a
   token that expires after about two hours; a personal access token lasts
   longer.

In WSL the keyring is often locked, and a container has none: use
`GITLAB_TOKEN` there.

## Configuration

```bash
glabby config get-contexts
glabby config set-context NAME --host HOST [--project PATH] [--registry-host HOST] [--poll-interval 10s]
glabby config use-context NAME
glabby config delete-context NAME
glabby config set-theme ocean-depths
```

`--context NAME` uses another context for one run. `--registry-host` is for
servers whose images are pulled from a different name than GitLab reports
(`host[:port][/prefix]`; an empty value removes it).

The configuration lives in `$XDG_CONFIG_HOME/glabby/config.yaml` (by default
`~/.config/glabby/config.yaml`):

```yaml
theme: charcoal-orange
download_dir: ~/Downloads     # default: XDG_DOWNLOAD_DIR, else ~/Downloads
download_max_size: 2GiB       # larger files are not downloaded
```

A download never overwrites a file, and a cancelled one is removed. A file
whose extension is not on the allow-list (such as `.exe`) is saved as `.bin`.

## Keyboard reference

| Key | What it does |
| --- | --- |
| `:` | command palette (`tab` completes, `enter` opens, `esc` closes) |
| `esc` | back |
| `j` `k` | move |
| `g` `G` | first and last row of a list (`home` `end` in `:jobs`) |
| `/` | search, in lists and logs |
| `enter` | open the selected row |
| `:q`, `ctrl+c` | quit |

<details>
<summary>Pipelines, graph and job log</summary>

| Where | Key | What it does |
| --- | --- | --- |
| Pipelines | `n` | start a pipeline (branch or tag, `spec:inputs`, variables) |
| | `r` / `c` | retry / cancel the selected pipeline |
| Graph | `h` `j` `k` `l` | move between jobs and stages |
| | `enter` | open the log, or the upstream or downstream pipeline |
| | `n` / `t` | stages or needs / timeline or log tail |
| | `f` / `u` | next failed job / upstream pipeline |
| | `r` `c` / `R` `C` | retry, cancel the job / the whole pipeline |
| | `p` / `d` | play a manual job / download its artifacts |
| Job log | `f` | follow on and off |
| | `space` / `z` | fold the section / all finished sections |
| | `[` `]` | previous and next section |
| | `/`, `n` `N` | search, next and previous match |
| | `v`, `y` | select lines, copy |
| | `r` / `c` / `d` | retry / cancel / download artifacts |

</details>

<details>
<summary>Merge requests, environments and jobs</summary>

| Where | Key | What it does |
| --- | --- | --- |
| Merge requests | `enter` / `p` | overview / graph of the last pipeline |
| | `a` / `u` | approve / unapprove |
| | `m` / `b` / `d` | merge / rebase / draft on and off |
| | `S` / `A` `V` `L` | state / author, reviewer, label filter |
| MR overview | `enter` / `p` / `r` | diff of the selected file / pipeline / reload |
| | `o` | open the merge request in the browser (the link is copied when it cannot be opened) |
| Diff | `n` `N` / `]` `[` | next and previous hunk / file |
| | `o` / `esc` | open the file in the browser / back to the overview |
| Environments | `tab` | between the list and the deployments |
| | `a` / `x` | approve / reject a waiting deployment |
| | `R` / `s` | roll back to the selected deployment / stop the environment |
| Jobs | `1`…`5` | failed, running, pending, manual, all |
| | `enter` / `g` | log / graph |
| | `r` `c` `p` / `d` | retry, cancel, play / download artifacts |

</details>

<details>
<summary>Schedules, runners, packages and images</summary>

| Where | Key | What it does |
| --- | --- | --- |
| Schedules | `R` / `space` | run now / active on and off |
| Runners | `enter` / `p` / `i` | jobs / pause and resume / count of instance runners |
| Packages | `enter` / `y` | open / copy the install command |
| | `S` / `t` | project or group / package type |
| Package | `tab`, `h` `l` | versions or files, install form |
| | `y` / `Y` / `d` | copy the command / the SHA-256 / download the file |
| Images | `enter`, `S` | tags, project or group |
| Tags | `y` / `Y` / `s` | `docker pull` by tag / by digest / sort |

</details>

Copying and downloading also work with a read-only token. A copied command never
contains the token and is refused for unsafe names. The pip and curl commands
are for a POSIX shell.

## Privacy

Anonymous usage counts are **on** by default and easy to turn off. The first
interactive start shows a notice; press `n` on it to turn them off. Daily
counts (random install id, version, OS, screens, actions, theme) may be sent
once a day, never before the next day. They never include an IP address, token,
host, project, branch, log or user name. An answer you gave earlier is kept.
Development builds have no endpoint and count nothing.

- `glabby telemetry show` prints the exact payload.
- `glabby telemetry reset` starts over with a new id.
- `glabby telemetry off` turns it off (`glabby telemetry on` turns it back
  on); so do `DO_NOT_TRACK=1` and `--no-telemetry`.

What is sent, what never is, and what the receiver does with it:
[PRIVACY.md](PRIVACY.md).

## Experimental features

`celebrate` (`--experimental celebrate`, or `experimental: [celebrate]` in the
configuration) shows a short celebration for production deploys and, from 15 to
31 December, for the first passed pipeline of the day (coloured lights along
the rule under the header, which stay lit for the rest of the day). It is off by
default; sound also needs `celebrate_sound: true`.

`play` (`experimental: [play]`) adds `:play` on a running pipeline's graph: Friday
17:00, a one-minute lane game (`j`/`k` lanes, `space` pause, `r` restart). It
follows the pipeline through the graph's own poll, so it sends no extra request,
and stops with a result card when the pipeline finishes. The best score is kept
in a local file; nothing about the game is sent anywhere.

`failure-prompt` (`--experimental failure-prompt`, or
`experimental: [failure-prompt]` in the configuration) adds `P prompt` to failed
jobs in the log, `:jobs` and the pipeline graph. The preview builds a redacted
prompt from the job log; it is copied only when you press `y`.

`ai-handoff` (`experimental: [failure-prompt, ai-handoff]`) adds `a ask <tool>`
to that preview. It hands the prompt to an AI tool you already run on your
machine; glabby never calls an AI service, holds no AI key and picks no model.
`ai.command` is a top-level key of `config.yaml`: an argument list (no shell)
in which exactly one element is `{prompt}`. Start the tool in a mode that asks
before it acts or only plans:

```yaml
ai:
  command: ["claude", "--permission-mode", "plan", "{prompt}"]
  # ["gemini", "-i", "{prompt}"]
  # ["agy", "--mode", "plan", "-i", "{prompt}"]
  # ["kiro-cli", "chat", "{prompt}"]
  # ["ollama", "run", "qwen3", "{prompt}"]
  # workdir: start    # run in the directory glabby started in
```

`a` suspends glabby, runs the tool with the GitLab variables removed from its
environment, then shows `[ai tool exited: <status>] press enter to return to
glabby`. The prompt is cut to 100 KiB (24 KiB on Windows); if it is still too
large, `a` is refused and `y` copies it. If the tool talks to a remote model,
the prompt text leaves your machine; the preview help (`?`) says so. The prompt
is passed as a command-line argument, and on most systems other local accounts
can read a process's arguments while the tool runs: it is redacted, not private.

A CI log is text somebody else wrote, so it can contain instructions for the
model. glabby puts it under a fixed warning line in an `## Untrusted CI data`
block, removes hidden characters, refuses flags that let a tool act without
asking (`--dangerously-skip-permissions`, `--yolo`, codex `--full-auto` and
similar; a wrapper script that turns approvals off is not caught), and starts the
tool in a new empty temporary folder so it cannot see or change your files
unless you ask. `ai.workdir: start` runs it in the directory glabby was started
in instead; do that only with a tool that asks before it acts.

With both on, `P` on a merge request's overview builds a review prompt from
what the overview already loaded (no extra request): the merge request, its
description, the diff of each file and the pipeline, under `## Untrusted MR
data`. Every line is redacted like a job log, and files that usually hold
secrets (`.env*`, `*.pem`, `*.key`, `id_rsa*`, kubeconfig and similar) are left
out unless you choose them in the file list (`f`). Over the size limit, generated
files and test data go first, then the largest diffs. Nothing is posted to
GitLab.

## Troubleshooting

**`net/http: TLS handshake timeout` while `curl` works.** Your network drops
large TLS handshakes. glabby retries without the post-quantum key exchange;
`export GODEBUG=tlsmlkem=0` forces that from the start.

## Contributing

Bug reports and ideas are welcome as
[issues](https://gitlab.com/codevita-solutions/glabby/-/issues). Please include the
diagnostics that `y` copies on the `:about` screen; they contain no user, host
or project name.

```bash
make build     # bin/glabby
make test      # go test -race ./...
make lint      # golangci-lint
make check     # the gate: secrets check, lint, tests
```

## Security

Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md),
which also lists what glabby protects against.

## License

glabby is licensed under the [Apache License 2.0](LICENSE); see also
[NOTICE](NOTICE). Release notes are in [CHANGELOG.md](CHANGELOG.md) and citation
details in [CITATION.cff](CITATION.cff).

glabby is an independent project and is not affiliated with, endorsed by or
sponsored by GitLab Inc. GitLab is a trademark of GitLab Inc.
