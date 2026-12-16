# Privacy

glabby can send a small, anonymous usage summary once a day. It is on by
default and easy to turn off. This page says exactly what is sent, what is
never sent, and what happens to it.

## On by default, easy to turn off

- The first interactive start shows a notice that anonymous usage counts are
  on. Press `n` on it to turn them off, or `enter` to continue.
- Nothing is sent before the next day, so you can turn it off right away and
  nothing will have left your machine.
- Any time later: `glabby telemetry off`, `DO_NOT_TRACK=1` or
  `--no-telemetry` (for one run).
- An answer you gave earlier, on or off, is kept: the notice is not shown
  again and nothing is changed.
- Development builds have no receiver address and count nothing.
- `DO_NOT_TRACK=1` in the environment always wins: nothing is counted or sent,
  whatever the configuration says. `--no-telemetry` does the same for one run.
- `glabby telemetry show` prints the exact data that would be sent next, and
  where it would go.

## What is sent

One JSON object per day, with these fields and nothing else:

| Field | What it is |
|---|---|
| `schema` | the format version of this object (`1`) |
| `install_id` | a random id made on your machine the first time counts are sent; it is not derived from anything about you or your machine |
| `day` | the date the counts belong to (`YYYY-MM-DD`) |
| `version` | the glabby version, e.g. `1.1.0` |
| `os`, `arch` | the platform, e.g. `linux` and `amd64` |
| `screens` | how many times each screen was opened that day, by its built-in name (`pipelines`, `jobs`, …) |
| `actions` | how many times each listed action was used that day, by its built-in name (`retry`, `cancel`, …) |
| `theme` | the name of the colour theme you use |

Screen and action names come from a fixed list inside glabby, so nothing you
type or see on screen can become a name.

## What is never sent

- Your IP address (it is not part of the data).
- GitLab tokens or any other credential.
- GitLab host names, project, group, branch, merge request or job names.
- Job logs, commit messages or any other GitLab content.
- User names or e-mail addresses.

## Where it goes and what the receiver does

The data goes to `https://glabby-insights.codevita.solutions`, a small service
run by the glabby maintainer on Cloudflare (Workers and D1, data stored in the
EU).

glabby 1.1.0 and earlier have no receiver address built in: with telemetry on,
the counts are kept on your machine (`glabby telemetry show` prints them) and
nothing is sent. Later releases send them, as their changelog says.

- **IP addresses.** The receiver does not read, log or store the IP address a
  request comes from. Like any service on the internet, Cloudflare's network
  necessarily sees the address of the connection in order to deliver it; the
  receiver's own code never looks at it, and its request logging is turned
  off.
- **Raw daily records** (one per install id and day) are deleted after one
  year.
- **Anonymous daily totals** (for example "how many installs used version
  1.1.0 on a given day") are kept. They contain no install id.

## Download counts

Release downloads linked from the README and the GitLab releases go through
`https://codevita.solutions/glabby/dl/<version>/<file>`, which redirects to
`https://glabby-insights.codevita.solutions/dl/<version>/<file>`. The receiver
adds one to that file's daily count and redirects you to the file on GitLab.
It stores no address and nothing else about the request. Downloads from GitHub
are counted from the numbers GitHub publishes for each release file.

## How to stop

- `glabby telemetry off` (or `glabby config set-telemetry off`) turns
  telemetry off. Nothing more is counted or sent, and the pending counts are
  deleted. `glabby telemetry on` turns it on again.
- `glabby telemetry reset` throws away the current counts and install id and
  starts over with a new random id.
- `DO_NOT_TRACK=1` turns it off for every run in that environment.

Data already received under an old install id cannot be linked to you; it is
deleted after one year like all raw records.

## Questions

Open an issue in the project's issue tracker.
