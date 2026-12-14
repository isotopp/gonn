# Operator interface: user stories

Epic: `developer/2026-12-13-operator-interface/`. Planning input:
[operator-interface-review.md](operator-interface-review.md), findings
O1–O10, with its update of 2026-12-14 at `ef39c3d`. Decisions already
made are in [the improvement plan](../improvement-plan.md#operator-interface-configuration-and-command-line).

Picked by the operator on 2026-12-14: all ten findings. The commands keep
the word `buffer`, and the documentation changes to match. `gonn user`
becomes `gonn reader`. The variable-only settings get `site.yaml` keys in
themed sections.

## Problem statement

An operator configures gonn in three places that do not overlap. 21
settings exist only as `GONN_*` variables, the `site.yaml` keys have no
variable, and `serve` has no flags, so the agreed rule (a flag beats a
variable, a variable beats `site.yaml`) has nothing to act on. Nothing
says where an effective value came from, or whether `reload` applies a
change. Every command that saves a YAML file drops the operator's
comments.

The command tree is uneven (`operator` holds unrelated nouns, `user`
clashes with `peer user`). Scripts must scrape free text, every error
exits 1, destructive commands act without asking, and nothing keeps the
reference docs in step with the code. `gonn` ignores `GONN_SITE`,
although the script `controlmsg checkgroups` prints relies on it.

The operator needs one predictable shape: every setting in every form,
one precedence rule, visible sources, comments that survive, a regular
command tree, scriptable output and exit codes, and docs that a test
keeps true.

## Out of scope

- Changing the YAML file layout beyond adding sections to `site.yaml`
  (decided 2026-12-11).
- Renaming the existing `GONN_*` variables or the `*.cycbuff` files.
- Making restart-only settings reloadable. This epic records and reports
  which ones need a restart; it does not change that.
- Moving runtime state out of YAML.
- Changes to the HTTPS management API or the web app.
- JSON output for commands other than those in US-09.
- A TUI or an interactive shell.
- Variables only tests use (`GONN_LOAD_*`, `GONN_TEST_DAEMON_RACE`,
  `GONN_RECOVERY_PROBE_*`).

## Shared definition of done

- Code stories are built test-first with the TDD skill. The behaviors
  named under "Evidence" are covered by tests through the public
  interface: the `gonn` command for daemon behavior (`tests/`), the
  package API for `internal/` behavior.
- `make check` passes on the merged integration branch. `make test-race`
  passes before the epic's final review.
- The reference docs (`docs/reference/cli.md`, `environment.md`,
  `site-yaml.md`) and the handbook describe the new behavior in the same
  change.
- Each ticket's report is committed in the epic directory.

## Stories

### US-01. Every setting has a key, a variable and a flag

As an operator, I can set any runtime setting in `site.yaml`, in a
`GONN_*` variable or as a `serve` flag, and the most specific one wins.
(O1)

Acceptance criteria:

- One table in `internal/site` lists every setting with its YAML key,
  variable, flag, type, default and whether `reload` applies it. The
  flags, the variable lookup, `config show` and the doc tests (US-10)
  come from it.
- The 21 variable-only settings get `site.yaml` keys in themed sections,
  as in decision 1. Their variable names do not change.
- Every existing `site.yaml` key outside `paths` gets a variable,
  `GONN_` plus the key in upper case with `.` and `-` turned into `_`
  (`articles.max-bytes` → `GONN_ARTICLES_MAX_BYTES`), and a `serve`
  flag, the key itself (`--articles.max-bytes`).
- Precedence is flag, then variable, then `site.yaml`, then the default,
  for every setting, implemented once.
- A flag and a variable take the same syntax as the YAML key (sizes such
  as `64MiB`, Go durations).
- An invalid value is refused at start with a message that names the
  setting and its source (`--sync.interval`, `GONN_SYNC_INTERVAL` or
  `site.yaml`).
- A site with no new keys starts with the same effective values as
  before.

Evidence: daemon tests that set one setting in two and three sources
and read the effective value back through `config show`; a test that an
invalid value in each source is refused and named; a package test that
every table entry has all three forms.

### US-02. The operator can see where each value came from

As an operator, I can tell for every effective setting whether it came
from a flag, a variable, `site.yaml` or the default. (O2)

Acceptance criteria:

- The startup log line for the effective settings gives
  `source=flag|env|site.yaml|default` for each one.
- `gonn config show --sources` shows the same for the running daemon.
- After a `reload`, the sources reflect the reloaded `site.yaml`.

Evidence: a daemon test that starts with one setting from each source
and checks the log line and `config show --sources`.

### US-03. `reload` says what it did not apply

As an operator, I know whether a changed setting took effect or needs a
restart. (O3)

Acceptance criteria:

- `reload` applies every setting the table marks reloadable, as today.
- When `site.yaml` changes a restart-only setting, `reload` keeps the
  running value, applies the rest, and names each kept setting in its
  output and in the log.
- A restart-only setting whose effective value comes from a flag or a
  variable is not reported as changed when only `site.yaml` changes it,
  since the higher source still wins.
- `docs/reference/site-yaml.md` and `environment.md` mark each setting
  reloadable or restart-only, from the table.

Evidence: daemon tests for a reloadable change, a restart-only change,
and a restart-only change masked by a variable.

### US-04. Commands keep the operator's comments

As an operator, I can annotate my YAML files and keep the notes after a
command changes them. (O4)

Acceptance criteria:

- Every writer that saves an operator-edited file changes only the
  values it touches: `site.yaml`, `groups.yaml`, `readers.yaml`,
  `storage.yaml`, `storage-proposed.yaml`, and the peer files a command
  edits. The review lists the writers.
- Head, line and foot comments before, beside and after a changed key
  survive, and so does the order of keys.
- Files the operator never edits may still be rewritten whole; the
  table of writers in the ticket says which ones.
- Saving stays atomic and synced, through `sitefile.ReplaceFile`.

Evidence: one package test for the helper, and a test per file through
the command that writes it, with comments in all three positions.

### US-05. `GONN_SITE` selects the site

As an operator or packager, I can set the site directory once in the
environment. (O10)

Acceptance criteria:

- `GONN_SITE` sets the site directory for every command; `--site` beats
  it; the default stays `.`.
- The script `controlmsg checkgroups` prints and the help text that
  describes it are correct as they stand.
- An error that cannot find the site names the directory it tried and
  where that came from.

Evidence: tests that run a command with `GONN_SITE` only, with both,
and from the wrong directory.

### US-06. The command tree is regular

As an operator, I find commands under the noun they act on, and my old
scripts keep working for one release. (O5)

Acceptance criteria:

- New paths: `group …` (from `operator group`), `group control …` (from
  `operator controlmsg`, including `checkgroups`), `storage expire`
  (from `operator expire`), `config …` (from `operator config`),
  `reader …` (from `user`). `stats`, `reload`, `peer`, and `storage`
  otherwise stay.
- Each old path still works, prints a one-line deprecation notice to
  standard error naming the new path, and behaves the same otherwise.
  The old paths are hidden from `--help`.
- New commands: `version` (gonn version, commit, Go version) and
  `peer remove` (decision 3).
- The word for a cyclic buffer is `buffer` everywhere an operator reads
  it: commands, help, handbook, reference docs and glossary. The
  glossary says a buffer is stored as a `*.cycbuff` file. `metabuf`
  stays.
- The printed checkgroups script uses the new command paths.

Evidence: a test that every old path runs the same command and warns; a
test for `version`; daemon tests for `peer remove`.

### US-07. Exit codes tell failures apart

As someone writing a monitoring script, I can tell a usage error and an
unreachable daemon from a failed operation. (O7)

Acceptance criteria:

- Exit 0 on success, 1 for a failed operation, 2 for a usage error
  (unknown command or flag, wrong arguments), 3 when the daemon is not
  running or its control socket cannot be reached.
- The codes are the same for every command, and `cli.md` documents
  them.

Evidence: tests for each code through `gonn`, including a command run
against a stopped site.

### US-08. Destructive commands ask first

As an operator at a terminal, I am asked before a command deletes or
discards something. (O8)

Acceptance criteria:

- These ask for confirmation when standard input is a terminal:
  `peer purge`, `peer remove`, `peer inbound remove`,
  `peer outbound remove`, `storage buffer drain`, `storage buffer
  remove`, `reader remove`, `group remove`, and `group apply` when its
  input removes a group.
- The prompt says what will be lost (for example the number of waiting
  articles, or that post ownership goes too).
- `--yes` skips the prompt. When standard input is not a terminal, the
  command goes ahead without asking, so scripts keep working.
- A refused prompt exits 1 and changes nothing.

Evidence: tests with a pseudo-terminal that answer yes and no, and with
`--yes` and piped input.

### US-09. List and status commands have JSON output

As someone writing a script, I can read the state of the site without
scraping text. (O6)

Acceptance criteria:

- A global `--output text|json` flag, default `text`.
- `stats`, `peer list`, `peer status`, `storage buffer list`,
  `reader list` and `group list` print one JSON document with
  `--output json`. The daemon returns structured data and the client
  formats both forms from it, so text and JSON cannot disagree.
- The text form stays as it is today.
- Other commands refuse `--output json` with a usage error (exit 2).
- `cli.md` documents each JSON shape.

Evidence: tests that decode the JSON of each command and compare it with
the site's state, and that the text output is unchanged.

### US-10. The reference docs cannot drift

As an operator, I can trust that the reference docs list every command,
flag, setting and variable. (O9)

Acceptance criteria:

- A test walks the command tree and fails when a command or flag is
  missing from `cli.md`, or `cli.md` names one that does not exist.
- A test fails when a setting in the table is missing from
  `environment.md` or `site-yaml.md`, or its default or reload rule
  there differs.
- Both run in `make check`.
- `operator config set --help` (now `config set`) lists every settable
  section, `metrics` included, from the table.
- `cli.md` no longer lists `version` or `peer remove` as not provided.

Evidence: the tests themselves, shown to fail on a removed doc line.

## Decisions

Approved with the stories on 2026-12-14.


1. **Keys for the 21 variable-only settings.** Decided, grouped by what
   they control:

   | Variable | Key |
   |---|---|
   | `GONN_THREADS` | `concurrency.threads` |
   | `GONN_INGEST_WORKERS` | `concurrency.ingest-workers` |
   | `GONN_MAX_SESSIONS` | `concurrency.max-sessions` |
   | `GONN_METADATA_READERS` | `concurrency.metadata-readers` |
   | `GONN_WRITE_BATCH` | `concurrency.write-batch` |
   | `GONN_OUTBOUND_WINDOW` | `transit.outbound-window` |
   | `GONN_SYNC_INTERVAL` | `sync.interval` |
   | `GONN_SYNC_BYTES` | `sync.bytes` |
   | `GONN_SPOOL_RESERVE` | `sync.spool-reserve` |
   | `GONN_MIN_FREE` | `disk.min-free` |
   | `GONN_STORAGE_METRICS_INTERVAL` | `metrics.storage-interval` |
   | `GONN_MAX_PENDING_CONTROLS` | `controls.max-pending` |
   | `GONN_CHECKGROUPS_MAX_BYTES` | `controls.checkgroups-max-bytes` |
   | `GONN_CHECKGROUPS_MAX_LINES` | `controls.checkgroups-max-lines` |
   | `GONN_MAX_PENDING_CHECKGROUPS_BYTES` | `controls.max-pending-checkgroups-bytes` |
   | `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` | `login.max-sessions-per-address` |
   | `GONN_LOGIN_WINDOW` | `login.window` |
   | `GONN_LOGIN_DELAY_AFTER` | `login.delay-after` |
   | `GONN_LOGIN_MAX_DELAY` | `login.max-delay` |
   | `GONN_LOGIN_LOCKOUT_AFTER` | `login.lockout-after` |
   | `GONN_LOGIN_LOCKOUT` | `login.lockout` |

   `transit` and `metrics` are existing sections; the rest are new.
   `GONN_SITE` is not in this table: it selects the site rather than
   tuning it (US-05).

2. **Which of them `reload` applies.** Decided: all restart-only in
   this epic, since today they are read once at start, and making one
   reloadable is a change to the component that reads it. US-03 makes
   the rule visible; reloadable login limits can be a later item.

3. **What `peer remove` does.** Decided, revised by the operator on
   2026-12-14 after T-10 was built: news is bulk traffic, so removal
   purges by itself. It first takes the peer out of the registry, so no
   new work is queued for it and its logins are refused, then ends its
   sessions and any transfer in flight, discards its queue, and moves
   `peers/<name>/` to `peers/.removed/<name>-<UTC time>/` as a backup. It
   never refuses because work is waiting. `peer purge` stays, for
   emptying a queue while keeping the peer. US-08's confirmation names
   the articles discarded. (First decided: refuse while work waits.)

4. **How long the deprecated paths live.** Decided: until the release
   after the one that ships this epic; the notice says so. gonn has no
   release numbering yet, so the ticket for `version` defines where the
   version comes from (`-ldflags` from `git describe`, `devel` without).

5. **What `init` writes.** Decided: the new sections appear in the
   generated `site.yaml` as commented-out keys with their defaults, so an
   operator sees what exists. This also exercises US-04.

## Notes

- US-09 is the largest story: the control reply carries structured data
  next to its text. Client and daemon ship in one binary, so I propose no
  compatibility with an older running daemon beyond a clear error.
- Suggested order for the ticket plan: US-05 first (a small bug fix);
  US-01 → US-02 → US-03 on the settings table; US-04 in parallel; then
  US-06 → US-07 → US-08 in `cmd/gonn` one after another; US-09 after
  US-06 fixes the names; US-10 last, once the shape is final.
- Choosing `buffer` over `cycbuff` means more doc edits than code edits:
  the handbook, glossary and `metabuf` help say cycbuff today. Log lines
  and metric names that say `cycbuff` are operator-visible too; I propose
  keeping metric names (dashboards depend on them) and changing only
  prose and log text.
- The test review runs after this epic and will see more daemon tests
  (US-01, US-06, US-08). Where a behavior can be tested in a package
  (the settings table, the YAML helper, exit-code mapping), the tickets
  should prefer that.
