# Operator interface: tickets

Derived from the approved [user stories](user-stories.md) (2026-12-14) and the [review](operator-interface-review.md).

```mermaid
flowchart TB
  T01["T-01 GONN_SITE"]
  T02["T-02 Comment-keeping YAML saves"]
  T03["T-03 Keep comments in every writer"]
  T04["T-04 Settings table, runtime settings"]
  T05["T-05 Variables and flags for site.yaml keys"]
  T06["T-06 init writes commented defaults"]
  T07["T-07 Sources of effective values"]
  T08["T-08 reload reports restart-only changes"]
  T09["T-09 Command tree and aliases"]
  T10["T-10 version and peer remove"]
  T11["T-11 The word buffer"]
  T12["T-12 Exit codes"]
  T13["T-13 Confirmations"]
  T14["T-14 JSON output: protocol, stats, peers"]
  T15["T-15 JSON output: buffers, readers, groups"]
  T16["T-16 Doc drift tests"]
  T02 --> T03
  T04 --> T05
  T02 --> T06
  T05 --> T06
  T05 --> T07
  T09 --> T07
  T02 --> T08
  T05 --> T08
  T09 --> T10
  T09 --> T11
  T09 --> T12
  T10 --> T13
  T12 --> T13
  T12 --> T14
  T14 --> T15
  T01 --> T16
  T03 --> T16
  T06 --> T16
  T07 --> T16
  T08 --> T16
  T11 --> T16
  T13 --> T16
  T15 --> T16
```

## Integration

- Integration branch: `epic/operator-interface`, created 2026-12-14 from `main` at `e3d69e1` (Go 1.27.5), with the plan merged in at `7c79bff`.
- Starting commit: `e3d69e1`.

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified (see reports/T-01.md) | `e47ae46` |
| T-09 | merged, verified (T-01's checkgroups test moved to the new path at merge, `517b691`; see reports/T-09.md) | `0e77bd1` |
| T-02 | merged, verified (cli.md conflict and two old command paths fixed at merge; see reports/T-02.md) | `8437ffc` |
| T-12 | merged, verified (third make check passed on a quiet machine; the first two failed under load and another session's daemon kills; see reports/T-12.md) | `e463dab` |
| T-03 | merged, verified (two-space YAML everywhere; readers matched by username; see reports/T-03.md) | `7278785` |
| T-04 | merged, verified (two doc conflicts with T-01 and T-09 resolved at merge; full make test-race left to the integration branch after T-05; see reports/T-04.md) | `c18de93` |
| T-11 | merged, verified (doc conflicts resolved and two T-04 descriptions reworded at merge; upgrade note added; see reports/T-11.md) | `74268f6` |
| T-10 | merged, verified (peer remove reworked to purge itself per revised decision 3; main.go conflict with T-04 resolved at merge; see reports/T-10.md) | `990e51d` |
| T-14 | merged, verified (conflicts with T-04, T-10 and T-11 resolved at merge, including T-11's wording in T-14's goldens; second make check passed; see reports/T-14.md) | `aef2c53` |
| T-05 | merged, verified (table and cli.md conflicts with T-11 and T-14 resolved at merge; see reports/T-05.md) | `e2736cf` |
| T-13 | merged, verified (merged T-14 into its branch and reads peer counts from the structured reply; see reports/T-13.md) | `00dae31` |
| T-06 | merged, verified (third make check passed; the first two failed under another session's parallel test run, and the failed tests passed alone; see reports/T-06.md) | `959c813` |
| T-07 | merged, verified (T-06's init test compared runtime structs; changed at merge to compare effective values; see reports/T-07.md) | `b982272` |
| T-15 | merged, verified (merged T-13 into its branch and moved the drain prompt to the structured buffer list; see reports/T-15.md) | `6c7a26e` |
| main | merged twice, verified: the test review's first phases (`b3c309c`; control protocol now in internal/control, with Data and Exchange) and its T-04 parallel daemon tests (`270feed`; the epic's 18 daemon tests made parallel). make check 55 s, daemon suite 51 s, down from about 260 s | `270feed` |
| T-08 | merged, verified (its daemon test made parallel at merge; see reports/T-08.md) | `8addb5e` |
| T-16 | merged, verified (see reports/T-16.md) | `2346f5b` |
| race | `make test-race` passed on `7f53892` (after the T-04 merge of main): 5 min, daemon suite 287 s | |
| review | Final review in code-review.md, findings fixed or recorded; demo.md run; final make check passed on `c2949b3` | |

## Shared definition of done

Every ticket meets the [shared definition of done](user-stories.md#shared-definition-of-done). In particular:

- **Test first** with the project's TDD skill, through the public surface the ticket names: exported package APIs for package tests, or the `gonn` binary through the `tests/` helpers for daemon tests. Prefer package tests where the behaviour lives in a package (the settings table, the YAML merge, the exit-code mapping), because the test review that follows this epic aims to make the daemon tests ten times faster.
- **Checks on the ticket branch:** `make fmt-check` (or `gofmt -l`), `go vet`, the tests of every package the ticket changes, and the daemon tests in `tests/` the ticket adds or changes (`go test ./tests -run '…'`). Not the whole daemon suite. T-04, T-05 and T-14, which change daemon start or the control protocol, also run their own package and daemon tests with `-race`.
- **Checks on the integration branch:** the full `make check` after each merge, one run at a time, before dependents start. `make test-race` on the integration branch once, before the final review, after `main` with the test review's race speedup is merged in (decided by the operator on 2026-12-14; it replaces the runs after T-05 and T-14). Until then each ticket's own tests run with `-race` on its branch. Changed by the operator on 2026-12-14: up to six full daemon suites ran at once (this epic's agents and the test review), timed out at the 10-minute package limit, and another session killed daemons it did not own, so no ticket-branch run could pass.
- **Report:** each ticket commits `reports/T-NN.md` in the epic directory: what was built, the evidence, the check results and any decision taken. It merges with the work.
- **Docs:** the reference docs (`cli.md`, `environment.md`, `site-yaml.md`) and the handbook chapters that show the changed commands or settings change in the same ticket.
- **Merged** into the integration branch one ticket at a time, and the merged result passes `make check` before dependents start.

## Shared-code conflicts

Not dependencies, but these tickets change the same functions, so they run one after another in the order given. Tickets that only touch the same file in separate places (adding a command or a flag) may run in parallel and resolve the overlap at merge.

- The settings table in `internal/site` (`runtime.go`, `settings.go`, `site.go`) and `environment.md`, `site-yaml.md`: T-04, then T-05, then T-06 and T-07 in parallel (T-06 changes `site.Init`, T-07 how `site.yaml` is read and `config show`), then T-08 after T-07. Changed 2026-12-14 at integration.
- The `config` commands and `showConfig` (`cmd/gonn/operator.go`): T-09 moves them, then T-07 adds `--sources` (forced).
- The `reload` path (`cmd/gonn/reload.go`): T-02 changes how it saves, T-08 how it applies.
- The control client and protocol (`cmd/gonn/control.go`, `tests/cmd_copies_test.go`): T-12, then T-14 (forced). The copies in `tests/` change with the protocol; replacing them with a shared package stays with the test review.
- Command definitions in `cmd/gonn/*_commands.go`, `groups.go`: T-09, then T-10, T-11, T-12; T-13 and T-14 touch different commands in the same files and may run in parallel.
- `cmd/gonn/main.go`: T-01 (root flag), T-04 (`serve` flags), T-09 (tree), T-12 (exit). Separate places; merge in any order.
- `docs/reference/cli.md`: nearly every ticket; T-16 makes it checked.

Ready at once: T-01, T-02, T-04, T-09.

## T-01 · `GONN_SITE`

**Stories** US-05. **Prerequisites** none.

**Outcome.** The site directory comes from `--site`, else `GONN_SITE`, else `.`, for every command.

**Acceptance criteria.**
- `GONN_SITE` is read once at the root; `--site` beats it.
- A command that cannot find the running site names the directory and its source (`--site`, `GONN_SITE` or the default).
- The printed `checkgroups` script and the help of `controlmsg checkgroups` need no change; a test shows the script works with `GONN_SITE` set and run from another directory.
- `environment.md` and `cli.md` document `GONN_SITE`.

**Evidence.** Daemon tests: a command with only `GONN_SITE`; both set, `--site` wins; from a wrong directory, the error names it. `make check`.

## T-02 · Comment-keeping YAML saves

**Stories** US-04. **Prerequisites** none.

**Outcome.** `internal/sitefile` saves a value into an existing YAML file by changing only the nodes whose values differ, and `site.yaml` uses it.

**Acceptance criteria.**
- A new `sitefile.UpdateYAML(path, value)` (name up to the ticket) decodes the existing file into a `yaml.Node` tree, encodes `value` into a second tree, and merges: mapping keys that exist keep their key node, comments and position; changed scalars take the new value and keep their comments; new keys are appended; removed keys go with their comments. Sequence items of mappings match by their `name` key when every item has one, otherwise by position. A missing or empty file is written as `ReplaceYAML` writes it today.
- The result is staged, synced and published as `ReplaceYAML` does.
- The `site.yaml` save of `config set` (`cmd/gonn/reload.go`) uses it. `site.Init` writes a new file and keeps `ReplaceFile`.
- A file that does not parse is refused, not overwritten.

**Evidence.** Package tests on the merge: head, line and foot comments before, beside and after a changed key survive; key order kept; an added and a removed key; a list item matched by name added, changed and removed; a list without names; a missing file; an unparsable file refused. A daemon test: `config set` on a commented `site.yaml` keeps every comment. `make check`.

## T-03 · Keep comments in every writer

**Stories** US-04. **Prerequisites** T-02.

**Outcome.** Every save of an operator-edited file keeps its comments.

**Acceptance criteria.**
- These callers of `sitefile.ReplaceYAML`/`StageYAML` move to the T-02 helper: `groups.yaml` (`internal/admission/control_message.go`), `readers.yaml` (`internal/nntp/accounts.go`), `storage.yaml` and `storage-proposed.yaml` (`internal/storage/proposal.go`, `storage.go`, `lifecycle.go`), the peer identity file (`internal/management/peers.go`) and the peer subscription files an operator edits (`internal/management/subscription.go`).
- The peer's effective subscription (`PeerEffectiveFile`), which gonn generates and no operator edits, keeps `ReplaceYAML`. The report lists every writer and which way it went.
- The staged two-file save in `subscription.go` stays atomic in the same order.
- Every YAML file gonn writes through `sitefile` (merged saves, new files, and `ReplaceYAML`) is indented with two spaces. Files written earlier at four spaces are re-indented once on their next save. Decided by the operator on 2026-12-14: indentation is not kept, it is fixed at two.

**Evidence.** A test per file through the command that writes it (`group add`, `user add`, `storage buffer add` and `storage sync`, `peer outbound set`, `peer subscription limit`), each with comments in all three positions. `make check`.

## T-04 · Settings table and the runtime settings

**Stories** US-01. **Prerequisites** none.

**Outcome.** One table in `internal/site` describes every runtime setting, and the 21 variable-only settings get the `site.yaml` keys and `serve` flags of [decision 1](user-stories.md#decisions), with flag over variable over `site.yaml` over default.

**Acceptance criteria.**
- Each entry has its YAML key, variable, flag, type (int, size, duration, fraction as today), default, a one-line description and whether `reload` applies it. All 21 are restart-only ([decision 2](user-stories.md#decisions)).
- `site.yaml` accepts the new sections `concurrency`, `sync`, `disk`, `controls`, `login`, and the new keys in `transit` and `metrics`. Unknown keys are refused as today.
- `serve` has one flag per entry, generated from the table, taking the YAML syntax.
- Precedence is resolved once, in one function, and the existing parsers and limits (such as the spool-reserve cap) apply to every source.
- An invalid value is refused at start, naming the setting and its source.
- A site without the new keys starts with the same effective values as before; the runtime-settings log line is unchanged apart from new names.

**Evidence.** Package tests on the table: every entry has a key, variable and flag; precedence for each of the four sources; an invalid value from each source names it; a parsed `site.yaml` with every new key. Daemon tests: one setting from a flag over a variable over `site.yaml`, read back in the runtime-settings log line. `make check`, `make test-race`.

## T-05 · Variables and flags for the `site.yaml` keys

**Stories** US-01. **Prerequisites** T-04.

**Outcome.** Every existing `site.yaml` key outside `paths` joins the table, with a variable and a `serve` flag.

**Acceptance criteria.**
- Names follow the rule in US-01: flag `--articles.max-bytes`, variable `GONN_ARTICLES_MAX_BYTES`.
- These keys keep their reload behaviour; a value from a flag or variable holds across `reload` (it still beats `site.yaml`).
- `config set` refuses a key that is not in the table, and `config set --help` lists the settable sections from it, `metrics` included.
- `config show` shows the effective values from all sources.

**Evidence.** Package test that every key outside `paths` is in the table. Daemon tests: a key from a variable beats `site.yaml` and survives a `reload` that changes `site.yaml`; `config set --help` lists every section. `make check`, `make test-race`.

## T-06 · `init` writes commented defaults

**Stories** US-01, US-04 ([decision 5](user-stories.md#decisions)). **Prerequisites** T-02, T-05.

**Outcome.** A new site's `site.yaml` shows every table setting that `init` does not set, as a commented-out line with its default and description.

**Acceptance criteria.**
- The commented lines come from the table, under their sections.
- The generated file parses to the same effective values as today.
- A later `config set` of one of these keys keeps the other commented lines (through T-02).

**Evidence.** Package test: the generated file names every table key; parsed, it gives the defaults. Daemon test: `init`, then `config set` on a commented key, then the other comments are still there. `make check`.

## T-07 · Sources of effective values

**Stories** US-02. **Prerequisites** T-05, T-09.

**Outcome.** The operator sees where each effective value came from.

**Acceptance criteria.**
- The startup log line for effective settings gives `source=flag|env|site.yaml|default` for each.
- `gonn config show --sources` shows each effective value with its source; plain `config show` is unchanged.
- After `reload`, sources reflect the reloaded `site.yaml`.

**Evidence.** Daemon test: one setting from each source, checked in the log line and in `config show --sources`, before and after a `reload`. `make check`.

## T-08 · `reload` reports restart-only changes

**Stories** US-03. **Prerequisites** T-02, T-05.

**Outcome.** `reload` applies what it can and names what needs a restart.

**Acceptance criteria.**
- A changed restart-only key in `site.yaml` keeps its running value; `reload` applies the rest and names each kept key in its output and in one log line.
- A restart-only key whose effective value comes from a flag or variable is not reported when only `site.yaml` changes.
- `environment.md` and `site-yaml.md` mark each setting reloadable or restart-only.

**Evidence.** Daemon tests: a reloadable change applies silently; a restart-only change is kept and reported; the same change masked by a variable is not reported. `make check`.

## T-09 · Command tree and deprecated aliases

**Stories** US-06. **Prerequisites** none.

**Outcome.** The commands sit under their nouns, and every old path still works for one release.

**Acceptance criteria.**
- `group …` (from `operator group`, including `apply`), `group control …` (from `operator controlmsg`, including `checkgroups`), `storage expire` (from `operator expire`), `config …` (from `operator config`), `reader …` (from `user`).
- Each old path runs the same action, prints one line to standard error naming the new path and saying it goes in the next release, and is hidden from `--help`. `operator` itself is hidden.
- Control-socket action names may stay as they are; they are not operator-visible.
- The printed `checkgroups` script uses the new paths.
- `cli.md` and the handbook use the new paths; `cli.md` lists the deprecated ones in one table.

**Evidence.** A package test in `cmd/gonn` that walks the old paths and checks each resolves to the same action as its new path and warns; `--help` lists only new paths. The existing daemon tests move to the new paths, and one daemon test runs an old path end to end. `make check`.

## T-10 · `version` and `peer remove`

**Stories** US-06 ([decisions 3 and 4](user-stories.md#decisions)). **Prerequisites** T-09.

**Outcome.** `gonn version` prints the version, commit and Go version; `gonn peer remove` removes a peer safely.

**Acceptance criteria.**
- The version comes from `-ldflags`, which the `Makefile`'s build targets gain, from `git describe`; without it, `version` prints `devel` and the commit from the build info. It needs no running daemon.
- `peer remove <name>` takes the peer out of the registry first (no new work is queued, logins are refused), then ends its sessions and any transfer in flight, discards its queue and moves `peers/<name>/` to `peers/.removed/<name>-<UTC time>/`. It does not refuse because work is waiting (decision 3 as revised 2026-12-14); its output names the articles discarded. A removed peer can be re-added under the same name with an empty queue. `peer purge` is unchanged.
- `cli.md` no longer lists `version` or `peer remove` as not provided.

**Evidence.** A test of `version` with and without the linker value. Daemon tests: remove with work waiting and an inbound session open succeeds, the session ends, the queued work is gone and the count is reported, the directory is under `.removed`, no sessions are accepted for it, and the name is usable again with an empty queue. `make check`.

## T-11 · The word *buffer*

**Stories** US-06. **Prerequisites** T-09.

**Outcome.** An operator reads *buffer* for a cyclic buffer everywhere: commands, help, log text, handbook, reference docs and glossary.

**Acceptance criteria.**
- Help strings and log messages that say *cycbuff* for the concept say *buffer*; `metabuf` help says "ordered groups of buffers".
- `docs/reference/glossary.md` and `developer/2026-11-29-gonn/GLOSSARY.md` define *buffer* and say it is stored as a `*.cycbuff` file; *cycbuff* remains only for the file and its format.
- Metric names, file names and on-disk formats keep `cycbuff`; their descriptions say *buffer*.
- The report lists the log lines whose text changed, since a log filter could match them.

**Evidence.** Documentation and wording ticket: no new tests. Verification: a `grep -ri cycbuff` over `docs/`, `cmd/` and `internal/` whose remaining hits are each a file name, format, metric name or code identifier, listed in the report; tests that match changed log text are updated; `make check`.

## T-12 · Exit codes

**Stories** US-07. **Prerequisites** T-09.

**Outcome.** `gonn` exits 0, 1 (failed operation), 2 (usage error) or 3 (daemon not running or unreachable) for every command.

**Acceptance criteria.**
- One typed error for usage and one for an unreachable daemon, mapped to codes in `main`; cobra's argument and flag errors count as usage errors.
- An unreachable daemon is a missing `.control-address`, a missing socket, or a refused or timed-out connection. An error the daemon returns is 1.
- `cli.md` documents the codes.

**Evidence.** A package test of the error-to-code mapping. Daemon tests: an unknown flag (2), a refused operation (1), a command against a stopped site (3). `make check`.

## T-13 · Confirmations

**Stories** US-08. **Prerequisites** T-10, T-12.

**Outcome.** Destructive commands ask on a terminal.

**Acceptance criteria.**
- `peer purge`, `peer remove`, `peer inbound remove`, `peer outbound remove`, `storage buffer drain`, `storage buffer remove`, `reader remove`, `group remove`, and `group apply` when its input removes a group, ask when standard input is a terminal.
- The prompt says what goes: the count of waiting articles for `purge`, that post ownership goes with `reader remove`, the groups `group apply` would remove. The daemon answers a read-only query for that count before the prompt.
- `--yes` skips the prompt; with standard input not a terminal, the command goes ahead.
- Anything but `y` or `yes` refuses, exits 1 and changes nothing.

**Evidence.** Tests with a pseudo-terminal answering yes and no for one command of each kind (peer, storage, reader, group, apply); `--yes` on a terminal; piped input. A package test lists the commands that ask, so a new destructive command shows up in review. `make check`.

## T-14 · JSON output: protocol, `stats` and peers

**Stories** US-09. **Prerequisites** T-12.

**Outcome.** The control reply can carry structured data, a global `--output text|json` flag selects the form, and `stats`, `peer list` and `peer status` support JSON.

**Acceptance criteria.**
- The control response gains a structured field next to `Output`. For a command that supports JSON, the daemon fills only the structured field and the client formats text or JSON from it, so the text form is the same as today, byte for byte.
- A command without JSON support refuses `--output json` with a usage error (exit 2) before contacting the daemon.
- A client facing a daemon from an older binary that sends no structured field reports a clear error, not empty output.
- `cli.md` documents each JSON shape, with field names in snake case and sizes and times as numbers (bytes, seconds) plus RFC 3339 times.
- The copies of the protocol in `tests/cmd_copies_test.go` follow.

**Evidence.** Daemon tests: each of the three commands decodes as JSON and matches the site's state; their text output equals a golden copy taken before the change; an unsupported command refuses `--output json` with exit 2. `make check`, `make test-race`.

## T-15 · JSON output: buffers, readers and groups

**Stories** US-09. **Prerequisites** T-14.

**Outcome.** `storage buffer list`, `reader list` and `group list` support `--output json` on the T-14 pattern.

**Acceptance criteria.** As T-14 for these three commands; reader password hashes never appear in either form.

**Evidence.** Daemon tests as in T-14 for each command, and one that `reader list --output json` holds no hash. `make check`.

## T-16 · Doc drift tests

**Stories** US-10. **Prerequisites** T-01, T-03, T-06, T-07, T-08, T-11, T-13, T-15.

**Outcome.** `make check` fails when the reference docs and the code disagree.

**Acceptance criteria.**
- A test walks the cobra tree (new paths, flags, hidden aliases in the deprecated table) and fails when `cli.md` misses one or names one that does not exist.
- A test fails when a table setting is missing from `environment.md` or `site-yaml.md`, or its default or reload rule there differs, and when either names a setting that is not in the table.
- The parsing of the docs is documented in the test, so a writer knows which tables it reads.
- Both run in `make check`.

**Evidence.** The tests, shown in the report to fail on a deleted doc line and on an extra one, then pass. `make check`.

## Notes

- `TestVersionWithAndWithoutLinkerValue` (T-10) compared the binary's commit with `git rev-parse HEAD` read during the run, so a commit made while the suite ran failed it, and it built two extra binaries to check constants the Go toolchain writes. Replaced on 2026-12-14, by the operator's decision, with the package test `TestVersionNeedsNoSite`: `gonn --site /nonexistent/site version` exits 0 and prints three lines. The commit, Go-version and stamping checks are dropped; a build that stops stamping the version shows `devel`.
- After T-16 the epic ends with the final code review and `demo.md`, which covers precedence and sources, a restart-only reload, a commented file surviving a command, an old command path, a refused and a confirmed removal, `--output json` and the exit codes.
- T-11 changes log text. The handbook's fail2ban chapter matches login log lines, which T-11 does not touch; the report confirms that.
- Deprecated aliases are removed in a later release. That is not a ticket here; the next epic after a release picks it up from `cli.md`'s deprecated table.
