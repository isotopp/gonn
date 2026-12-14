# Security review: tickets

Derived from the approved [user stories](user-stories.md) and [ADR 0001](adr/0001-login-throttling-and-control-review.md).

```mermaid
flowchart TB
  T01["T-01 Login failure counter"]
  T02["T-02 Slot wait and session limits"]
  T03["T-03 Uniform login cost"]
  T04["T-04 Throttled and logged logins"]
  T05["T-05 Pending controls in SQLite"]
  T06["T-06 Batch group apply"]
  T07["T-07 Checkgroups script"]
  T08["T-08 Error text, metrics, modes, dir sync"]
  T09["T-09 TLS tests"]
  T10["T-10 Header tests"]
  T11["T-11 make vulncheck"]
  T12["T-12 Docs and demo"]
  T10B["T-10B Refuse a blank before the colon"]
  T07B["T-07B Configurable checkgroups limits"]
  T02 --> T03
  T01 --> T04
  T03 --> T04
  T05 --> T07
  T06 --> T07
  T04 --> T12
  T07 --> T07B
  T07B --> T12
  T08 --> T12
  T09 --> T12
  T10 --> T10B
  T10B --> T12
  T11 --> T12
```

## Integration

**Epic complete** (2026-12-14): every ticket merged and verified, the final review resolved ([code-review.md](code-review.md)) with its fixes in R-01, the [demo](demo.md) run on this machine except `fail2ban-regex` and the `chown` upgrade step, which await the operator.

- Integration branch: `epic/security-review`.
- Starting commit: `bd27b8f` (main, 2026-12-14).

| Ticket | Status | Merge commit |
|---|---|---|
| T-06 | merged, verified (see reports/T-06.md) | `4644ffd` |
| T-01 | merged, verified (see reports/T-01.md) | `b5332c7` |
| T-09 | merged, verified (no production change; see reports/T-09.md) | `ed1a79d` |
| T-08 | merged, verified (TLS key must now be 0600; T-12 upgrade note; see reports/T-08.md) | `44ef354` |
| T-11 | merged, verified (two called stdlib findings fixed in Go 1.27.5; upgrade proposed; see reports/T-11.md) | `ec8a91b` |
| T-10 | merged, verified (fixed bare-LF parsing and blank-before-colon fields; see reports/T-10.md) | `8c0b562` |
| T-05 | merged, verified (`make test-race` pass; conflicts with T-01 and T-06 resolved at merge; see reports/T-05.md) | `1739284` |
| T-10B | merged, verified (see reports/T-10B.md; chapter 17 reasons left for T-12) | `f044af9` |
| T-07 | merged, verified (64 MiB cap on pending checkgroups; see reports/T-07.md) | `953d95e` |
| T-07B | merged, verified (see reports/T-07B.md) | `228c066` |
| T-02 | merged, verified (`make test-race` pass; load on the merged result below; see reports/T-02.md) | `6323f2e` |
| T-03 | merged, verified (make test-race pass; see reports/T-03.md) | `497b151` |
| T-04 | merged, verified (make test-race pass; NNTP delay runs past the login deadline, see reports/T-04.md) | `b930f48` |
| R-01 | merged, verified (see code-review.md) | `7cad758` |
| T-12 | merged, verified (demo run on this machine; fail2ban-regex and chown await the operator) | `02e8073` |

Load runs for T-02 and T-05, taken on the merged result `69450ed` against the starting commit `bd27b8f`, because the ticket agents shared the machine. Three rounds alternated, `CONNS=4`, Apple M5 Max, articles/s:

| Run | `bd27b8f` median (runs) | `69450ed` median (runs) | Change |
|---|---|---|---|
| `make load` | 27,721 (27,721 / 27,994 / 27,588) | 27,437 (27,437 / 27,028 / 27,578) | −1.0 % |
| `make relay-load` | 10,619 (10,764 / 10,619 / 10,610) | 10,563 (10,563 / 10,677 / 10,538) | −0.5 % |

## Shared definition of done

Every ticket meets the [shared acceptance criteria and definition of done](user-stories.md#shared-acceptance-criteria-and-definition-of-done). In particular:

- **Test first** with the project's TDD skill, through the public surface named in the ticket: exported package APIs for package tests, or the `gonn` binary through the `tests/` helpers for daemon tests. No test reaches into private helpers. Slow hashes and clocks are controlled through narrow seams; storage faults through the `gonnfaults` hooks.
- **Checks on the ticket branch:** `make check`. Also `make test-race` on T-02, T-03, T-04 and T-05. Also `make load` and `make relay-load` on T-02 and T-05, against the starting commit, within 10 %.
- **Report:** each ticket commits `reports/T-NN.md` in the epic directory, with what was built, the evidence, the check results and any decision taken. It merges with the work.
- **Reference docs** change in the same ticket as the behaviour (`environment.md`, `cli.md`, `metrics.md`, `nntp-responses.md`). The handbook pass is T-12.
- **Merged** into the integration branch one ticket at a time, and the merged result passes `make check` before dependents start.

## Shared-code conflicts

These are not dependencies, but the tickets edit the same code, so they merge one after another:

- The NNTP login and session code (`internal/nntp/access.go`, `session.go`, `service.go`) and the management login (`internal/management/management.go`), and `internal/peers/registry.go`: T-02, T-03, T-04, in that order (already forced by the dependencies).
- `internal/site/runtime.go` and `docs/reference/environment.md`, for new settings: T-01, T-02, T-05, T-07B.
- `internal/admission/control_message.go`: T-05, T-07.
- `cmd/gonn/groups.go` and the control-socket actions in `cmd/gonn/control.go`: T-05, T-06, T-07.
- Certificate loading and `reload` (`cmd/gonn/certificate.go`, `reload.go`): T-08 (key-file mode), T-09 (reload test; changes only if it finds a fault).
- `tests/layering_test.go`: T-01 adds its package.

T-01, T-02, T-05, T-06, T-08, T-09, T-10 and T-11 can start at once. T-01 and T-02 both add runtime settings, and T-05 and T-06 both touch `cmd/gonn`; such pairs may run in parallel and merge one after the other.

## T-01 · Login failure counter

**Stories** US-03. **Prerequisites** none.

**Outcome.** A new leaf package counts failed logins per source address and per name and answers, for an attempt, how long to delay it and whether its address is locked out. It knows nothing about NNTP or HTTP.

**Acceptance criteria.**
- Address keys group IPv6 by /64 and keep IPv4 whole. Names are counted as given.
- After `DelayAfter` failures within `Window`, an attempt for that address or name is delayed. The delay starts at 1 s and doubles per further failure up to `MaxDelay`. The larger of the two delays applies.
- After `LockoutAfter` failures within the window, the address is locked out for `Lockout`. A name is never locked out. `LockoutAfter = 0` turns the lockout off.
- A success clears the address's and the name's counts.
- Entries expire after the window. Each table holds at most 100,000 entries, dropping the oldest when full.
- The counter reports when an address enters and leaves a lockout, so the caller can log each once.
- The settings `GONN_LOGIN_WINDOW` (10m), `GONN_LOGIN_DELAY_AFTER` (5), `GONN_LOGIN_MAX_DELAY` (30s), `GONN_LOGIN_LOCKOUT_AFTER` (20) and `GONN_LOGIN_LOCKOUT` (15m) are parsed with the existing runtime-setting rules, appear in the runtime-settings log line, and are listed in `environment.md`. The daemon does not use them yet.

**Evidence.** Package tests with a fake clock: no delay below the threshold, then 1 s doubling to the cap; lockout at the threshold and its end after the lockout time; the enter and leave reports; success clearing both counts; a name failing from many addresses is delayed but never locked out; /64 grouping; window expiry; the size bound. A package test parses the settings. `make check`.

## T-02 · Slot wait and limits on sessions that have not logged in

**Stories** US-02. **Prerequisites** none.

**Outcome.** A login waits for a hashing slot instead of failing, and connections that have not logged in cannot fill a service.

**Acceptance criteria.**
- NNTP: a login that finds all 4 slots busy waits until the session's login deadline and gets `400` only then. Management: waits up to 20 s for its slot, then `503`.
- Sessions that have not logged in may use at most half of `GONN_MAX_SESSIONS` per service, and at most `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` (default 8) per address per service, IPv6 by /64. A session stops counting against both when it logs in.
- A connection refused by `GONN_MAX_SESSIONS` or either new limit gets `400` with a reason and is closed.
- The setting is in `environment.md` and the runtime-settings line. `nntp-responses.md` describes the `400` greetings.
- A test seam slows the password hash for daemon tests. It is compiled only with the `gonnfaults` tag, as a new fault line.

**Evidence.** Daemon tests: with all slots held by slowed wrong-password logins, another login waits and then succeeds once a slot frees; past the deadline it gets `400`. Management waits and then gets `503`. Past the per-address limit one address gets `400` while another still connects. Past half the limit unauthenticated connections get `400`, while sessions that log in are still admitted up to the full limit. A logged-in session frees its unauthenticated place. `make test-race`, `make load`, `make relay-load`.

## T-03 · Every login costs one hash

**Stories** US-01. **Prerequisites** T-02 (with uniform cost, unknown names hold slots; the slot wait and session limits must already be in).

**Outcome.** Unknown and disabled names cost the same as a wrong password on a real name, on all three login paths.

**Acceptance criteria.**
- One helper, used by readers, inbound peers and management, checks a password against the account's verifier, or against a dummy verifier made at startup with the current parameters when the name is unknown or disabled.
- Management takes its slot before the lookup.
- The replies for unknown, disabled and wrong-password cases are identical on each path.

**Evidence.** Daemon tests on transit, reader and management: unknown, disabled and wrong-password logins each perform one hash, counted through the T-02 hash seam, and get the same reply. A package test of the helper. `make test-race`.

## T-04 · Throttled and logged logins

**Stories** US-03. **Prerequisites** T-01, T-03.

**Outcome.** Every login path consults one shared counter, delays or refuses attempts as it says, and logs every failure.

**Acceptance criteria.**
- One counter from T-01 is shared by transit, reader and management, built from the `GONN_LOGIN_*` settings.
- Before verifying, an attempt waits the counter's delay, without holding a hashing slot. An attempt from a locked-out address gets `481` on NNTP and `429` on management, without a hash.
- Each failure logs `WARN login failed service=<transit|reader|management> user=<name> addr=<ip>`, with the name quoted and cut to 64 bytes. Lockouts starting and ending are logged once each.
- A success clears the counts.
- `nntp-responses.md` and the management API reference describe the lockout replies.

**Evidence.** Daemon tests with short settings: repeated failures from one address are delayed, then refused with `481`; another address still logs in; the lockout ends after its time. Failures for one name from several addresses are delayed but never refused. Management gets `429`. A hostile name with newlines and quotes is logged on one line. The log has one line per failure and one each for lockout start and end. `make test-race`.

## T-05 · Pending controls in `metadata.sqlite`

**Stories** US-04. **Prerequisites** none.

**Outcome.** Pending `newgroup` and `rmgroup` controls live in an indexed table, bounded and replaceable, and `groups.yaml` is never written by a feed.

**Acceptance criteria.**
- A `pending_controls` table in `metadata.sqlite`, added by the schema migration, with a unique key per (kind, group), ready for (kind, scope) used by T-07. Each new control is one upsert, and a newer control for the same key replaces the older.
- `GONN_MAX_PENDING_CONTROLS` (default 10,000): beyond it new controls are not listed, the article is still filed and relayed, and one WARN is logged per minute while full. In `environment.md` and the runtime-settings line.
- The first start after the upgrade moves pending entries from `groups.yaml` into the table and rewrites `groups.yaml` once without them. `groups.yaml` loses its `pending:` key afterwards; a file that still has one after migration is migrated again, not refused.
- `controlmsg list` prints a count line and takes `--limit`. `approve` and `ignore` keep working for `newgroup` and `rmgroup`.
- The rest of the existing control review behaviour does not change: which controls are listed, and what `approve` does.
- `cli.md` is updated.

**Evidence.** Daemon tests: many distinct controls are listed and `groups.yaml` is unchanged; a second control for the same group replaces the first; past the limit controls are filed and relayed but not listed, with the warning once per minute; an old `groups.yaml` with pending entries migrates on start, and `approve` and `ignore` work on migrated entries. A package test shows one write per control regardless of how many are pending. `make test-race`, `make load`, `make relay-load`.

## T-06 · Batch `group apply`

**Stories** US-05. **Prerequisites** none.

**Outcome.** `gonn operator group apply --site <dir>` applies many catalogue changes with one write.

**Acceptance criteria.**
- Reads lines `add <name> [moderated]`, `remove <name>`, `moderate <name> true|false` from stdin. Blank lines and `#` comments are ignored.
- Validates every line first (syntax, group-name rules, `add` of a carried group, `remove` or `moderate` of an uncarried one) and applies nothing if any line fails, naming every failing line.
- Otherwise writes `groups.yaml` once and reloads the catalogue once, with the same effect as the single-group commands.
- Works through the control socket like the other group commands. `cli.md` is updated.

**Evidence.** Daemon tests: a batch of adds, removes and moderation changes leaves the catalogue as if each single command had run, with one write to `groups.yaml` (shown by its modification count or a write seam); a batch with one invalid line changes nothing and reports the line. `make check`.

## T-07 · `checkgroups` and its script

**Stories** US-05. **Prerequisites** T-05, T-06.

**Outcome.** A `checkgroups` from a feed becomes a pending entry, and `gonn controlmsg checkgroups <id>` prints the script that applies it.

**Acceptance criteria.** As US-05 lists them, in summary:
- Admission like `newgroup`, one pending entry per scope, scope from the Control header or the listed groups' top-level hierarchies, serial and `Date` replacement rules, the 1 MiB and 20,000-line limits, invalid names skipped and counted, moderation from the ` (Moderated)` suffix.
- A scope with no carried group is marked as new in `list` and in the script.
- The script: `set -eu`, `SITE=${GONN_SITE:-<site>}`, the comment header, one `gonn operator group apply --site "$SITE"` heredoc with one line per difference inside the scope (removing every carried group the message no longer lists), then `gonn operator controlmsg ignore --site "$SITE" <id>`. Every value quoted. Nothing changes when the script is printed.
- `controlmsg approve` refuses a `checkgroups` entry and names the command.
- `cli.md` documents the command and the script.

**Evidence.** Package tests: body parsing, scope rules, serial and `Date` rules, limits, invalid names. Daemon tests: a `checkgroups` from a feed is listed; a newer serial replaces it, an older is ignored; the script, run with `sh` against the test site, makes the catalogue match the message inside the scope, leaves groups outside it alone and removes the entry; an edited script applies only its remaining lines; a crafted group name or Message-ID cannot inject shell commands; `approve` refuses. `make check`.

## T-07B · Configurable checkgroups limits

**Stories** US-05. **Prerequisites** T-07. Added 2026-12-14 by the operator: the limits stay at their defaults, but an operator can change them. With the defaults an alt-wide `checkgroups` (about 20,500 lines and 1.07 MB in the ISC list) is not listed, which is intended.

**Acceptance criteria.**
- `GONN_CHECKGROUPS_MAX_BYTES` (default `1MiB`, size syntax) and `GONN_CHECKGROUPS_MAX_LINES` (default `20000`) bound one `checkgroups` body. `GONN_MAX_PENDING_CHECKGROUPS_BYTES` (default `64MiB`, size syntax) bounds the stored group lists of all pending `checkgroups`.
- Each is parsed with the existing runtime-setting rules, shown in the runtime-settings log line and listed in `environment.md`, which also says that an alt-wide `checkgroups` exceeds the defaults.

**Evidence.** A package test parses the settings. A daemon test with small values shows a `checkgroups` over each per-message limit is not listed and one under it is. `make check`.

## T-08 · Error text, metrics exposure, file modes and directory syncs

**Stories** US-06. **Prerequisites** none.

**Outcome.** S5 is pinned by a test, the plain metrics listener warns when exposed, secret files with loose modes are refused, and replaced site files survive a power loss.

**Acceptance criteria.** As US-06 lists them: the S5 daemon test; a WARN at start and on reload for a non-loopback plain metrics address, and the exposure list in `metrics.md`; `metrics.token-file` and TLS private key files readable by group or others refused at start and on reload, with the peer-file rule and message style; `sitefile` syncs the directory after each rename, with a test seam for the directory sync.

**Evidence.** As US-06 lists it. `make check`.

## T-09 · TLS tests

**Stories** US-07 (TLS). **Prerequisites** none.

**Outcome.** Tests pin the TLS behaviour of every listener and of outbound connections.

**Acceptance criteria.** On transit, reader and management: TLS 1.0 and 1.1 refused, TLS 1.2 limited to Go's default suites, TLS 1.3 working. `reload` with a replaced certificate serves it on the next handshake. An outbound peer with an untrusted certificate is refused, and `tls-name` cannot turn verification off. A deviation found is fixed here or, without a sensible fix, returned to the operator.

**Evidence.** The tests pass; the report lists each check with its test name and any fix. `make check`.

## T-10 · Header tests

**Stories** US-07 (article handling). **Prerequisites** none.

**Outcome.** Tests pin how header bytes and continuation lines are handled for posts and transit articles.

**Acceptance criteria.** NUL, 8-bit and control bytes in header names refused; CR, NUL and control bytes in values refused, 8-bit kept; a continuation line cannot start a new `Path`, `Xref` or `Control` field. Package tests in `internal/article`, and one daemon test each for a post and a transit article. A deviation is fixed here or returned to the operator.

**Evidence.** The tests pass; the report lists each case. `make check`.

## T-10B · Refuse a blank before the colon

**Stories** US-07. **Prerequisites** T-10. Added 2026-12-14 by the operator after T-10: RFC 5536 §2.1 makes an article with RFC 5322's obsolete syntax non-conformant, and a field name followed by blanks before the colon (`Path : x`) is that syntax (RFC 5322 §4.5.8). T-10 read such a field as the field it names, to keep the transit exception for `Xref :` decided in the first epic (`2fd4a83`). The operator decided to refuse it instead and drop the exception.

**Outcome.** A header field with any blank between its name and the colon is refused, on transit and on posts.

**Acceptance criteria.**
- `Path : x`, `Control : x`, `Xref : x` and any other field with a blank before the colon makes the article malformed: `437` for IHAVE, `439` for TAKETHIS, `441` for POST. Nothing is filed or relayed.
- The `Xref :` transit exception and the handling T-10 added for `Path :` in `EncodedHeader` are removed.
- The two daemon tests that pinned the exception (`TestOutboundIHAVEVerifiesTLSAndPreservesMIME`, `TestReaderRetrievalUsesFiledGroupAccessAndCurrentArticle`) and `TestEncodedHeader` change to the new rule; the first epic's code review records that the decision was reversed, and why.
- `nntp-responses.md` names the blank before the colon among the malformed-header reasons.

**Evidence.** Package tests through `Parse` and `InjectPost`; daemon tests showing `437`, `439` and `441` with no history entry. `make check`.

## T-11 · `make vulncheck`

**Stories** US-08. **Prerequisites** none.

**Outcome.** A manual dependency scan exists and has been run once.

**Acceptance criteria.** `make vulncheck` runs `go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...`. The ticket runs it and records the revision and the result in its report. Every reported vulnerability in a called code path becomes a proposed ticket for the operator; others are recorded with the reason they do not apply. This is configuration and a scan: no tests.

**Verification.** The target works from a clean checkout with network access; the recorded output is real.

## T-12 · Docs and demo

**Stories** US-09. **Prerequisites** T-04, T-07B, T-08, T-09, T-10B, T-11.

**Outcome.** The handbook describes the defences and their limits, and `demo.md` walks through them. Documentation only: no tests.

**Acceptance criteria.** As US-09 lists them: chapter 15 (login defences, settings, fail2ban filter, Argon2id reasons and rehash note, metrics exposure, file modes, no PGP, no transit crosspost limit, identity by login), chapter 7 and chapter 12 (pending controls, the limit, the `checkgroups` workflow with an example), the S12 CSP check recorded, closed "(gap: …)" notes removed. `demo.md` covers login throttling and lockout, a `checkgroups` from receipt to applied catalogue, and a refused group-readable token file.

**Verification.** Every statement checked against the merged code and tests; commands and outputs in the docs and demo come from real runs on the integrated branch.

## Notes

- **S1 waits for S3.** T-03 depends on T-02 because uniform hash cost lets unknown names hold slots; merging it first would make the slot lockout easier.
- **The hash seam.** T-02 adds a `gonnfaults` fault that slows the password hash. T-03 and T-04 reuse it to count and time hashes. Without the tag it compiles to nothing, as the durability fault hooks do.
- **Pending controls and the durability ADR.** The table lives in `metadata.sqlite`, so it is synced by the sync round, and a metadata database restored from an older moment can bring back controls the operator already handled. That is accepted (ADR 0001, Consequences).
- **Pending checkgroups have a byte cap (decided 2026-12-14 during T-07).** Each pending `checkgroups` stores up to about 1 MiB of group names, so 10,000 entries with distinct scopes could grow `metadata.sqlite` by about 10 GB. T-07 caps the total stored group lists at 64 MiB; beyond it a `checkgroups` is not listed, as when the list is full. This keeps US-04's bound.
- **Load runs on T-05.** The load tests send no control messages, so T-05's runs only show that the schema change costs nothing on the filing path.
