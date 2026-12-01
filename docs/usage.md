# Usage

```sh
cd your-repo
jig setup    # writes .jigz/config.yaml when missing, generates the workflow
             # files from it, writes .jigz/.gitignore, creates the labels and
             # installs the engine
jig          # run every WORKFLOW.*.md loop in the foreground (Ctrl-C stops all)
jig start    # the same run in the background
jig update   # replace the binary with the latest release and run setup here
```

`setup` detects `owner/name` from the git `origin` remote
(`--repo=owner/name` overrides). The loop re-detects it at every run, so
moving the checkout or forking needs no reconfiguration. A positional
argument selects the repository root and may sit anywhere on the line,
so `jig setup ./repo --repo owner/name` and
`jig setup --repo owner/name ./repo` do the same thing.

`jig start [options] [repo-root]` runs the same fleet in the background. It
starts this binary in its own session with the bare form and the same
options, appends its output to `<state>/jigz/<owner>-<name>.log` (the
repo directory name when the repo id has no owner), and waits up to 15 seconds
for the run to appear in the registry. It then prints the pid, the dashboard
address (unless `--no-dashboard`), the log path and the `jig status` and
`jig stop` commands. When a run already serves the repo-root it prints that
and exits 0 without starting another. When the run exits or does not register
in time, it prints the last log lines and exits non-zero. Stop the run with
`jig stop`.

`jig --help` lists every command in groups: Run, Control (`stop`, `restart`,
`status`, `wake`, `pause`, `resume`, `budget override`, `reload`, `cleanup`,
`validate`), Issue (`issue restart`), Setup (`update`, `setup`), run options
(`--host`, `--dashboard-port`, `--no-dashboard`, `--unite`) and Other
(`--version`, `--dump-version`). A positional argument selects the repo root;
the default is the current directory.

`jig update [repo-root...]` replaces the running binary with the latest
release and then runs setup on each repo root named, or on the current
directory. A root without `.jigz/config.yaml` is skipped with a note, so
an update never creates a first-time setup. Everything setup writes — the
engine, missing prompts, generated workflow documents, `.jigz/.gitignore`
and the labels — is brought up to date in the same command.

`setup` reads `.jigz/config.yaml`, generates the workflow files from its
work entries and creates the built-in labels plus any listed under
`labels:`. It writes the config, the prompts, the cleanup script and
`.jigz/.gitignore` only when they are missing and never overwrites them.
It confirms before changing a label whose colour or description differs
from the config; answer `y` to update one label, `n` to keep it, or `a`
(or `all`) to update it and every later differing label without asking
again. It loads and validates the config before it writes anything derived
from it. Importantly, it does not report a missing shipped file or an
extra one: a prompt or workflow that is present is kept as it is, and one
that is missing is written from the shipped copy.

`jig setup --skip-build` does everything except generating the workflow
files and creating or updating the labels: it still writes the missing
config, prompts, cleanup script and `.jigz/.gitignore`, creates the data
directory and `machine.yaml`, and still fails on an invalid config. It
works with `--json` too.

`jig status [--json] [repo-root]` reports the run serving the
repo-root: version, pid, state, and per workflow its state (`running`,
`draining`, `offline`, `paused`, `sleeping`, `exited`, `stopping` or
`disabled`), pid, restart count, last exit code, the agent it runs
with, its running sessions, and, when it is not running, the offline
reason and the estimated start time. `--json` prints the status document
with an added `liveness` field: `running` when the pid is alive, `stale`
when the document says running but the pid is dead, `exited` when the
run ended. The command reads the document from the repo-root and does not
need a registry entry. It exits non-zero when no document is found.

After the run's own state, `jig status` lists the other live runs in the
shared registry: repo, repo-root, pid and uptime. Entries of runs that
exited or whose pid is dead are not listed. With `--unite`, the run that
serves the shared dashboard is marked, and the dashboard address and
that run are printed. When the repo-root has no run, the list is still
printed before the error. The `--json` document has an `instances` array
with the same runs (`repo_name`, `root`, `pid`, `started_at`,
`serves_dashboard`, and `dashboard` when known).

Each run records the dashboard address it serves, or the shared address it
joined with `--unite`, in its registry
entry (`dashboard`, and `serves_dashboard` for the run that serves it).
`jig stop` and `jig restart` act only on the run for the repo-root. They
list the other live runs afterwards. When the stopped run serves the
dashboard, they first print a warning: the dashboard stops with that
run, and the other runs keep running without it. A later `--unite` run
starts a new dashboard. Repo-roots are keyed by their absolute path with
symlinks resolved, so a run started through a link is found from the real
path.

The supervisor writes the status document (schema version 1) to
`<user cache dir>/jigz/status/<hash>.json`, where `<hash>` is the
first 16 hex digits of the SHA-256 of the absolute repo-root. The registry
entry holds the same path as `status_path`. A clean exit removes the
document. A run that ends on a loop failure leaves it with state
`exited`, and the next supervisor for the same root overwrites it. In a workflow entry,
`restart_count` counts recycles and wakes only, because a child that exits without
being asked to ends the run. `last_exit_code` is `-1` when the child was
killed by a signal. `log_path` is the absolute path of the workflow's log
file.

A workflow entry has `sessions`, the agent sessions running now, each with
`issue_id`, `identifier`, `attempt`, `started_at` and `turns`. `sessions_known`
is false while the supervisor cannot account for every session of the child,
for example before the child has logged its first poll.

The status document has a top-level `cleanup` object once a cleanup has
run: `last_run_at`, `duration_ms`, `exit_code`, `dry_run` and `paths`.
`jig status` prints it as one line.

The status document has a top-level `sleep` object: `enabled`, `awake`,
`sleeping_since` and `next_wake` (RFC 3339 or `null`), and, when sleep is
enabled, `idle_since` (RFC 3339, or `null` after a busy observation). While
the run sleeps, the workflow entries have state `sleeping`.
`jig status` prints one `sleep:` line when sleep is enabled.

A workflow entry has a `budget` object when the workflow has a budget or is
paused: `period`, `period_start`, `tokens_used`, `cap`, `warn_percent`,
`unmeasured_runs`, `paused`, `paused_by` (`budget`, `manual` or empty),
`override` and `warned`. A paused workflow has state `paused`, which takes
precedence over `sleeping`.

### When a loop exits

If one loop process exits, `jig` stops the remaining loops, removes the run
from the registry and exits. Nothing restarts a loop on its own. Read
`.jigz/logs/<workflow>.log` for the cause, fix it, and start again with
`jig` or `jig start`. Items that were mid-run keep their trigger label, so the
next run picks them up again.

### Child logs

The stdout and stderr of each engine child are written to
`<repo-root>/.jigz/logs/<workflow>.log`, interleaved in arrival order and
unchanged. They are still printed to the terminal of `jig`. The file
is opened for appending, so it keeps its content across child recycles and
supervisor restarts. When a write would take the file over 10 MiB, it is
renamed to `<workflow>.log.1`, `.1` becomes `.2`, `.2` becomes `.3`, and the
old `.3` is deleted. A file that is already over 10 MiB when a child starts
is rotated first. The limit and the 3 rotated files are fixed in the code.
If the log file cannot be opened or written, one warning is printed and the
child keeps running. The per-run agent transcript is not part of these logs.

`jig cleanup [--dry-run] [--json] [repo-root]` runs the configured
cleanup command once (see [Workspace cleanup](configuration.md#workspace-cleanup)).

`jig wake [--json] [repo-root]` starts the engine loops of a run
that is sleeping (see [Idle sleep](configuration.md#idle-sleep)). `--json` prints `woke`,
`was_sleeping` and `error`. When the run is awake or sleep is disabled it
does nothing, prints `was_sleeping: false` and exits 0. It exits non-zero
when no supervisor is running for the repo-root, or when the supervisor is
not awake 5 seconds after the request.

`jig pause <workflow> [--json] [repo-root]` stops the engine loop of
one workflow and keeps it stopped, also across a supervisor restart.
`resume <workflow>` clears a manual or budget pause and starts the loop.
`budget override <workflow>` clears a budget pause, turns the cap off for
the rest of the current period and starts the loop. `<workflow>` is the
loop name, the `WORKFLOW.<name>.md` stem. `resume` of a budget pause also
turns the cap off for the rest of the period when the workflow is at or
over its cap, because the loop would be paused again at the next poll
otherwise. `pause` of a workflow that is paused by its budget turns it into
a manual pause, which is kept across periods and restarts. `--json` prints `workflow`,
`changed`, `paused`, `override` and `error`. A command that finds the
workflow already in the requested state does nothing, prints
`changed: false` and exits 0. It exits non-zero when no supervisor is
running, the workflow is unknown, `budget override` is used on a workflow
without a budget, or the status document does not show the change after
5 seconds. Each command writes its own request file next to the status
document (`<hash>.budget.request.<time>-<pid>`), which the supervisor reads
and deletes at its next 2-second tick, whatever the sleep settings are.

### Restarting a stuck issue

`jig issue restart <number> [--json] [repo-root]` restarts a stuck issue
in one action: it releases the issue's claim (`in-progress`), makes sure
its trigger label is present, records a restart event with the tracker
login and the timestamp, and wakes the loop so the engine re-polls the
issue. It also clears the issue's parked state after a non-retryable
failure (see [Failure classes](workflows.md#failure-classes)), so a parked
item runs again; clearing is across every workflow of the project and is
a no-op when nothing is parked. `--json` prints `issue`, `restarted`,
`loop`, `trigger`, `released_claim`, `applied_trigger`, `woke`, `actor`,
`at` and `effects`;
the run page shows the same actor and timestamp as a restart event. The
action is idempotent: running it twice leaves the issue restartable,
not double-claimed, and it succeeds whether the trigger label is present
without a claim or a claim remnant is present without the trigger label.

It refuses with a one-line reason, changing nothing, when the issue is
mid-run, claimed by a live session, belongs to another loop, is a pull
request, or does not exist. It exits non-zero when no tracker token
resolves. When no supervisor serves the repo-root, the restart is stored
next to the status document
(`<hash>.restart.request.<issue>`) and applied once on the next
start; a second run while it is pending reports the request as already
recorded instead of queuing it twice. A crash between the label change
and the request cleanup may record the restart event twice; the
duplicate is accepted because the labels stay correct.

Each failed attempt is classified before it is retried:

| Class | Retryable | What happens | Fix |
|---|---|---|---|
| `agent-unauthenticated` | no | the item is parked with one notice | log the agent back in (run /login), or fix the credential the error names |
| `agent-cli-unusable` | no | the item is parked with one notice | upgrade the agent CLI to a supported version |
| `missing-model` | no | the item is parked with one notice | configure a valid model |
| `usage-limit` | yes | the item hands over to the next pool account and resumes at the reset time | none needed |
| `engine-crash` | yes | the item retries under the attempt limit and backoff | none needed |
| `transient-network` | yes | the item retries under the attempt limit and backoff | none needed |
| `unknown` | yes | the item retries under the attempt limit and backoff | none needed |

### Selecting loops

`JIG_ONLY` is a comma-separated list of `WORKFLOW.*.md` stems. It applies to
`jig` and `jig start`. Unset runs every installed loop; a name that matches no installed workflow is fatal,
so a typo cannot leave that loop's work unwatched.

```sh
JIG_ONLY=issues jig            # only the issues loop (plan, build, docs)
JIG_ONLY=prs jig start         # only the PR loop, in the background
JIG_ONLY=issues,prs jig        # both shipped loops, same as unset
JIG_ONLY=triage jig            # a custom WORKFLOW.triage.md loop only
```

### Dashboard flags

```sh
jig --unite                    # join the shared dashboard, or start it on 7677
jig --dashboard-port=8080      # force the dashboard onto port 8080 (fatal if busy)
jig --no-dashboard             # no dashboard page (also disables the question scanner)
jig --host=0.0.0.0             # listen on all interfaces; anyone who can reach it can view it
```

With `--unite`, the first run serves the dashboard (default
`http://127.0.0.1:7677`, bound to loopback) and later runs detect it and
join instead of starting a second page, so every registered repository
appears in one place. Without `--unite` the page shows only its own
repository. The dashboard is read-only and has no authentication: use it
locally, on a private network, or behind your own secure proxy. See
[Dashboard](dashboard.md#dashboard).
