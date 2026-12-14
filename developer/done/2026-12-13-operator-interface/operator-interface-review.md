# Operator interface review: configuration and command line

Review date: 2026-12-13, at commit `524d0e6`. Scope and the decisions
already made come from the "Operator interface" section of
[the improvement plan](../improvement-plan.md#operator-interface-configuration-and-command-line).

This is the planning input for the epic. The operator picks which
findings to act on, and those become `user-stories.md`.

Already decided (2026-12-11), so not up for discussion here:

- Precedence: a flag beats a `GONN_*` variable, and a variable beats
  `site.yaml`.
- The YAML file structure stays: `site.yaml`, `groups.yaml`,
  `storage.yaml` with `storage-proposed.yaml`, `readers.yaml`, and one
  directory per peer. New settings go into `site.yaml`.
- Commands that save YAML keep the operator's comments.
- A renamed command keeps its old name as a deprecated alias for one
  release.

## Update, 2026-12-14, at `ef39c3d`

The durability and security-review epics merged after this review. What
they changed for the findings below:

- **O1 grew from 10 to 21 variables.** New, all variable-only and read
  at start (`internal/site/runtime.go:20-56`): `GONN_MIN_FREE`,
  `GONN_MAX_PENDING_CONTROLS`, `GONN_CHECKGROUPS_MAX_BYTES`,
  `GONN_CHECKGROUPS_MAX_LINES`, `GONN_MAX_PENDING_CHECKGROUPS_BYTES`,
  `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS`, and the login counter
  `GONN_LOGIN_WINDOW`, `GONN_LOGIN_DELAY_AFTER`, `GONN_LOGIN_MAX_DELAY`,
  `GONN_LOGIN_LOCKOUT_AFTER`, `GONN_LOGIN_LOCKOUT`. A flat `runtime:`
  section no longer fits them; they fall into themes (concurrency,
  sync, disk, controls, login).
- **O4 is unchanged.** No writer uses `yaml.Node` yet. The writers now
  go through `sitefile.ReplaceFile`, which syncs the directory, so the
  comment-keeping helper has one place to hook in.
- **O5 has two more commands to place:** `operator group apply` (stdin
  batch) and `operator controlmsg checkgroups` (prints a shell script).
  Both move with their parents.
- **O8:** `operator group apply` can remove many groups at once and
  belongs on the confirmation list.
- **O10 is now a bug, not a nicety.** The script that
  `controlmsg checkgroups` prints sets `SITE=${GONN_SITE:-…}`
  (`internal/checkgroups/checkgroups.go:348`), and its help says
  `GONN_SITE` overrides the site (`cmd/gonn/groups.go:117`), but `gonn`
  itself ignores `GONN_SITE`.
- **O9:** `cli.md` still lists `version` and `peer remove` as not
  provided; it does document `group apply` and `checkgroups`.

## Findings

### O1. Three disjoint sets of settings, so nothing overrides anything

- Ten runtime settings exist only as variables:
  `internal/site/runtime.go:19-30` (`GONN_THREADS`, `GONN_INGEST_WORKERS`,
  `GONN_MAX_SESSIONS`, `GONN_METADATA_READERS`, `GONN_WRITE_BATCH`,
  `GONN_SYNC_INTERVAL`, `GONN_SYNC_BYTES`, `GONN_SPOOL_RESERVE`,
  `GONN_OUTBOUND_WINDOW`, `GONN_STORAGE_METRICS_INTERVAL`). They are read
  once, in `cmd/gonn/daemon.go:108`.
- The `site.yaml` keys (`internal/site/site.go:39-103`) have no
  variables and no flags.
- `serve` has no flags of its own (`cmd/gonn/main.go:46-53`); `--site` is
  the only global flag.

Proposal: one table of settings, each entry with its YAML key, variable,
flag, type, default, and whether `reload` applies it. Parse it once in
`internal/site`, and generate the `serve` flags, the variable lookup,
`config show` and the reference docs from it. Proposed names: the YAML
key with dots as the flag (`--articles.max-bytes`), and the variable as
`GONN_` plus the key in upper case with `.` and `-` turned into `_`
(`GONN_ARTICLES_MAX_BYTES`). The existing ten variables keep their names.
They get new keys under a `runtime:` section in `site.yaml`
(`runtime.threads` and so on).

### O2. The startup log does not say where a value came from

`daemon.go:113` logs the effective runtime values but not their source.
With three sources, the operator needs `source=flag|env|site.yaml|default`
for each value. `operator config show` should be able to show the same.
Proposal: `config show --sources`.

### O3. `reload` versus restart is not stated anywhere a command can see

`reload` applies `site.yaml` apart from `paths`
(`internal/site/site.go:98-103`). The runtime variables need a restart.
Once the variables have YAML keys, an operator will expect `reload` to
apply them. Proposal: the settings table records the rule for each
setting. When `reload` sees a changed restart-only value, it keeps the
old one and says so in its output, rather than staying silent.

### O4. Saving YAML drops comments, in eight writers

Every writer marshals a Go struct and replaces the file:
`cmd/gonn/reload.go:150` and `cmd/gonn/operator.go:48` (`site.yaml`),
`internal/admission/control_message.go:256` (`groups.yaml`),
`internal/nntp/accounts.go:222` (`readers.yaml`),
`internal/storage/proposal.go:287`, `storage.go:168` and `lifecycle.go:190`
(`storage*.yaml`), `internal/management/peers.go:193` and
`subscription.go:122`, `:240`, `:275` and `:298` (peer files).

Proposal: one helper in `internal/sitefile` that decodes the existing
file into a `yaml.Node` tree, changes only the nodes that changed, and
encodes the tree again. Use it in every writer. Generated files that an
operator never edits (the peer's effective subscription) can stay as
they are. A test per file: comments before, beside and after the
changed key survive a command.

### O5. The command tree is uneven

The current tree (from `--help`, 2026-12-13):

```text
init, serve, stats, reload
operator config {show,set}
operator controlmsg {list,approve,ignore}
operator expire
operator group {list,add,moderate,remove}
peer {list,status,pause,resume,purge}
peer inbound {set,remove}
peer outbound {set,remove}
peer subscription {show,limit,request}
peer user {list,add,rotate,remove}
storage sync
storage buffer {list,add,retire,drain,remove,cleanup}
storage metabuf {add,remove}
storage rule {list,set,remove}
user {list,add,rotate,groups,enable,disable,remove}
```

Proposed shape, with an alias for each old name:

| Today | Proposed | Why |
|---|---|---|
| `operator group …` | `group …` | Groups are a top-level noun, like `peer` and `storage`. |
| `operator controlmsg …` | `group control …` | Pending controls are about groups. |
| `operator expire` | `storage expire` | Expiry acts on stored articles. |
| `operator config …` | `config …` | Then `operator` is empty and goes away. |
| `user …` | `reader …` | Keeps it distinct from `peer user`, which is a management login. |
| `storage buffer …` | `storage cycbuff …` | Matches the handbook and the glossary. Or the other way round: decide which word wins and use it everywhere. |
| `stats`, `reload` | unchanged | Common verbs; top-level is fine. |

Missing commands named in `docs/reference/cli.md` ("Not provided"):
`version`, `peer remove`. Proposal: add `version`, printing the
version, commit and Go version, and `peer remove`. Leave the others out.

### O6. No machine-readable output

All control commands return free text (`cmd/gonn/control.go:35-38`
carries only an `Output` string). Scripts must scrape `stats`,
`peer status` and `storage buffer list`. Proposal: a global
`--output json` for the list and status commands. The daemon returns
structured data and the client formats it. Start with `stats`,
`peer list`, `peer status`, `storage buffer list`, `user list` and
`group list`.

### O7. Exit codes say nothing

`cmd/gonn/main.go:18-21` exits 1 for every error. Proposal: 1 for a
failed operation, 2 for a usage error (cobra's argument checks), and 3
when the daemon is not running or can't be reached. That third case is
what a monitoring script needs to tell apart. Document the codes in
`cli.md`.

### O8. Destructive commands do not ask

`peer purge`, `storage buffer drain` and `remove`, `user remove`
(which also deletes post ownership), `peer inbound` and `outbound remove`,
and `group remove` all act at once. Proposal: on a terminal, ask for
confirmation. With `--yes`, or when standard input is not a terminal,
go ahead. Scripts keep working, and an operator at the keyboard is
protected.

### O9. Help text and reference docs drift

- `operator config set --help` lists the settable sections as
  `articles, transit, reader, management, or tls`, but `metrics` is
  settable too (`internal/site/settings.go:50-58`).
- `docs/reference/cli.md` says it "was written from that output;
  regenerate it when commands change", but nothing regenerates it or
  checks it.

Proposal: a test that walks the cobra tree and fails when a command or
flag is missing from `cli.md`. Do the same for `environment.md` and
`site-yaml.md`, from the settings table in O1. This makes the docs part
of `make check`.

### O10. `--site` defaults to the current directory

Running any command from the wrong directory gives
`find the running site: …`. Proposal: `GONN_SITE` as the variable form
of `--site`, following the O1 rule. Check: should the default become
a fixed path such as `/var/lib/gonn`? Probably not. Keep `.` and let
packagers set `GONN_SITE`.

## Proposed order

1. O1 and O2: the settings table and precedence, with `serve` flags.
2. O3: reload and restart semantics, from the same table.
3. O4: comment-preserving writers. This is independent of 1 and 2 and
   can run in parallel.
4. O5, O7, O8: the command-tree reshape with aliases, exit codes and
   confirmation. They touch the same files in `cmd/gonn`, so they run one
   after another.
5. O6: JSON output, after O5 fixes the command names.
6. O9 and O10: doc tests and `GONN_SITE`, last, once the shape is final.

## Out of scope

- Changing the YAML file layout (decided).
- Moving runtime state out of YAML.
- A TUI or an interactive shell.
