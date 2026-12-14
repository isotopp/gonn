# Security review: logins, control messages and hardening

## Problem statement

gonn is an internet-facing Usenet server, and the [security review](security-review.md) of 2026-12-13 found ways an outside attacker can harm it. Login names can be told apart by timing. Passwords can be guessed without limit across connections, and nothing is logged. Four busy logins, or 128 idle connections, lock out every peer and reader. Any feed can grow the list of pending group controls without bound, at quadratic cost, inside the operator's own `groups.yaml`. Smaller gaps remain in file modes, the plain metrics listener and directory syncs. Several properties have never been checked by a test: the TLS settings actually offered, header-byte handling, and the dependencies' known vulnerabilities.

Operators need logins that reveal nothing, resist guessing, and cannot be locked out by a few connections, with log lines a tool like fail2ban can act on. They need feed-driven control messages to stay cheap, bounded and out of their configuration, and a practical way to follow a hierarchy's `checkgroups`. The checks should end as tests or recorded scans. [Design decision](adr/0001-login-throttling-and-control-review.md) · [Glossary](../2026-11-29-gonn/GLOSSARY.md)

## Out of scope

- Denial of service by bandwidth. That is a job for the network.
- PGP verification of control messages. The handbook says they are not verified.
- Admitting or refusing peers or readers by address (INN's `incoming.conf`). Rejected in ADR 0001: addresses do not identify peers in the cloud.
- Mutual TLS for peers. Recorded in the improvement plan as possible future work, with no deadline.
- Group descriptions, from `newgroup` and `checkgroups` bodies to `LIST NEWSGROUPS`. They belong to the protocol-conformance epic.
- `GONN_SITE`, and `site.yaml` keys or flags for the new settings. They belong to the operator-interface epic (O10, and the runtime settings). This epic uses environment variables.
- Rehashing reader passwords on login. Needed only if the Argon2id parameters change; the handbook records that.
- A crosspost limit on transit. INN has none either; the handbook says why.
- Privacy and retention of logs and posting identities. A separate later review.

## US-01 · A login takes as long whether or not the name exists

As a site operator, I know an attacker cannot learn which reader, peer or management names exist by timing login attempts. (S1)

- An `AUTHINFO` login on transit or reader, and a management login, with an unknown or disabled name is checked against a dummy verifier made at startup with the same Argon2id parameters as real verifiers. The reply is the same as for a wrong password on a real name.
- Management takes its hashing slot before it looks up the name.

**Completion evidence.** Daemon tests on each of the three login paths: an unknown name, a disabled name and a wrong password on a real name all take a full hash. This is shown through a hash counter or timing, using a test seam on the verifier, not a fragile wall-clock comparison. The replies are identical.

## US-02 · A few connections cannot lock out logins

As a peer or reader, I can log in even while an attacker holds many connections or sends many wrong passwords. (S3)

- When all hashing slots of a service are busy, a login waits for one until its login deadline (20 s after accept on NNTP). It fails with `400` only when the deadline passes. Management waits up to 20 s, then returns `503`. Slots stay at 4 per service.
- Sessions that have not logged in may use at most half of `GONN_MAX_SESSIONS` per service.
- Each address may hold at most `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` (default 8) sessions that have not logged in, per service. IPv6 addresses are grouped by /64.
- A connection refused by any of these limits gets a `400` greeting with a reason and is closed, instead of a close without a greeting.
- A session stops counting against these limits once it has logged in. Logged-in sessions count only against `GONN_MAX_SESSIONS`.

**Completion evidence.** Daemon tests: with the slots held by slow wrong-password logins (a test seam slows the hash), a fifth login waits and succeeds once a slot frees. Connections from one address beyond the per-address limit get `400`, while another address still connects. Unauthenticated sessions beyond half the limit get `400`, while a peer that logs in is still admitted below the full limit. `make test-race`.

## US-03 · Repeated failures are slowed, blocked and logged

As a site operator, password guessing across many connections slows to a crawl, an address that keeps failing is shut out for a while, and every failure is in the log for fail2ban. (S2)

- Failed logins are counted in memory, shared by transit, reader and management, per source address (IPv6 by /64) and per login name. The counts are lost on restart.
- After `GONN_LOGIN_DELAY_AFTER` (5) failures within `GONN_LOGIN_WINDOW` (10m), each further attempt by that address or for that name waits before its answer. The wait starts at 1 s and doubles per failure up to `GONN_LOGIN_MAX_DELAY` (30s).
- After `GONN_LOGIN_LOCKOUT_AFTER` (20) failures within the window, logins from that address are refused for `GONN_LOGIN_LOCKOUT` (15m). On NNTP the reply is `481`; on management, `429`. A name is never locked out. `GONN_LOGIN_LOCKOUT_AFTER=0` turns the address lockout off.
- A successful login clears the counts of its address and its name.
- Memory is bounded. Entries expire after the window, and the tables hold at most 100,000 addresses and 100,000 names. When full, the oldest entries are dropped.
- Each failure logs one line, `WARN login failed service=<transit|reader|management> user=<name> addr=<ip>`. The name is quoted and cut to 64 bytes. Entering and leaving an address lockout are logged once each.
- The settings follow the existing runtime-setting rules. They are listed in `environment.md` and in the runtime-settings log line.

**Completion evidence.** Package tests of the counter with a fake clock: delays, doubling, the cap, lockout and its expiry, clearing on success, no lockout by name, and the size bound. Daemon tests: repeated failures from one address are delayed and then refused with `481`, while another address still logs in. Repeated failures for one name from many addresses are delayed but never refused. The log has one line per failure and one each for the lockout starting and ending. A package test parses the settings.

## US-04 · Pending control messages stay cheap, bounded and out of `groups.yaml`

As a site operator, a feed that sends many `newgroup` or `rmgroup` messages cannot rewrite my catalogue file or make gonn slow, and my review list stays usable. (S4)

- Pending controls are kept in a `pending_controls` table in `metadata.sqlite`. Each new control is one indexed write. `groups.yaml` holds only the catalogue, and feeds never write it.
- At most one entry is pending per group for `newgroup`/`rmgroup`, and per scope for `checkgroups`. A newer control for the same key replaces the older entry.
- Once `GONN_MAX_PENDING_CONTROLS` (default 10,000) entries are pending, new ones are not listed. The control article is still filed and relayed. One WARN is logged per minute while the list is full.
- On the first start after the upgrade, entries pending in `groups.yaml` move into the table, and `groups.yaml` is rewritten once without them.
- `gonn controlmsg list` prints a count line and takes `--limit`. `approve` and `ignore` work as before for `newgroup` and `rmgroup`.

**Completion evidence.** Daemon tests: many distinct controls are listed without `groups.yaml` changing. A second control for the same group replaces the first. Past the limit, controls are filed but not listed, and the warning is logged once per minute. An old `groups.yaml` with pending entries is migrated on start, and `approve` and `ignore` work on the migrated entries. A package test shows a control costs one write regardless of how many are pending. `make test-race`.

## US-05 · `checkgroups` produces a script the operator edits and runs

As a site operator, I can bring a hierarchy in line with its `checkgroups` message by reviewing and editing a script, as with INN's `docheckgroups`, and applying it with one write to my catalogue.

- A `checkgroups` control (RFC 5537 §5.2.4, `Control: checkgroups [scope…] [#serial]`) is admitted like `newgroup`. It becomes one pending entry per scope:
  - The scope is the hierarchies the Control header names. Without them, it is the top-level hierarchies of the listed groups. A group is inside the scope if its name equals a scope hierarchy or starts with it followed by a dot.
  - A newer serial for the same scope replaces the entry; an older or equal one is ignored. Without serials, the newer `Date` wins.
  - A body over 1 MiB or 20,000 lines is not listed. Lines whose group name fails gonn's group-name rules are skipped and counted.
  - A group's moderation comes from the ` (Moderated)` suffix of its line. Descriptions are not otherwise used.
- A `checkgroups` entry for a hierarchy the site carries no group in is listed, and marked as new to the site in `list` and in the script.
- `gonn controlmsg checkgroups <id>` prints a POSIX shell script to stdout and changes nothing. The script:
  - starts with `set -eu` and `SITE=${GONN_SITE:-<the site directory>}`;
  - has a comment header with the scope, serial, sender, Message-ID, the number of skipped lines, a new-hierarchy warning where it applies, and the counts to add, remove and re-moderate;
  - applies every change through one `gonn operator group apply --site "$SITE"` command, fed by a heredoc with one line per change: `add <name> [moderated]`, `remove <name>`, `moderate <name> true|false`. Carried groups inside the scope that the message no longer lists are removed, articles or not;
  - ends with `gonn operator controlmsg ignore --site "$SITE" <id>`;
  - quotes every value it puts on a command line.
- `gonn operator group apply` reads change lines from stdin, validates them all first, and applies none if any is invalid. Otherwise it writes `groups.yaml` once and reloads the catalogue once.
- `controlmsg approve` refuses a `checkgroups` entry and names the `checkgroups` command.

**Completion evidence.** Package tests for parsing a `checkgroups` body and for the scope and serial rules. Daemon tests: a `checkgroups` from a feed is listed, and a newer serial replaces it. The generated script adds, removes and re-moderates exactly the differences inside the scope, never touches groups outside it, and, when run with `sh` against the test site, leaves the catalogue matching the message and the entry gone. An edited script applies only its remaining lines. A hostile group name cannot reach the shell. `group apply` with one invalid line changes nothing, and with valid lines writes `groups.yaml` once.

## US-06 · Small hardening: error text, metrics exposure, file modes and directory syncs

As a site operator, gonn reveals no internals to readers, warns me when I expose metrics, refuses secret files others can read, and doesn't lose a configuration change to a power cut. (S5, S6, S7)

- **S5.** A reader post that fails in storage gets the fixed `441 Posting temporarily unavailable` text. No error text with a path or SQLite detail reaches a reader. The durability epic made this so; this story adds the test.
- **S6.** gonn logs a WARN at start and on reload when the plain metrics listener is bound to an address other than loopback. `metrics.md` lists what that listener reveals: peer names, queue depths, reply counts, sync and round-trip series.
- **S7, modes.** gonn refuses to start, and a reload is refused, when `metrics.token-file` or a TLS private key file is readable by group or others, with the same rule and message style as for peer files. `tls-ca` is not checked, because it holds public certificates.
- **S7, directory sync.** After `sitefile` renames a replaced file into place, it syncs the directory. This covers `groups.yaml`, `readers.yaml`, peer files, subscriptions, storage files and the site config.

**Completion evidence.** Daemon tests: a reader post under a storage fault from the `gonnfaults` hooks gets the fixed `441` text and no path. A non-loopback metrics address logs the warning once, and loopback logs nothing. A group-readable token file and key file are refused at start and on reload. A package test with a sync seam shows the directory is synced after the rename.

## US-07 · TLS and article handling are pinned by tests

As a site operator, I know which TLS versions and suites gonn offers, that certificate reload works, and that malformed headers cannot smuggle in fields, because tests say so. (S8, S9)

- On each listener (transit, reader, management), TLS 1.0 and 1.1 are refused, TLS 1.2 offers only Go's default suites, and TLS 1.3 works.
- After `reload` with a replaced certificate, a new handshake gets the new certificate.
- An outbound peer whose certificate is not trusted by `tls-ca` or the system roots is refused. `tls-name` changes only the expected name and cannot turn verification off.
- In header names, NUL, 8-bit and control bytes are refused. In header values, CR, NUL and control bytes are refused, and 8-bit bytes are kept. A continuation line is joined to its field and cannot start a new `Path`, `Xref` or `Control` field. These hold for posts and for transit articles.
- If a test finds behaviour that differs from this, the fix is part of this story, or the finding returns to the operator if no sensible fix exists.

**Completion evidence.** The daemon and package tests above pass, and the story's report lists each check with its test name.

## US-08 · Dependencies are scanned for known vulnerabilities

As a site operator, I can check gonn's dependencies against the Go vulnerability database with one command. (S11)

- `make vulncheck` runs `go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...`. It needs network access and stays manual, since there is no CI.
- The epic runs it once and records the result. Each reported vulnerability that affects gonn's code paths becomes a ticket.

**Completion evidence.** The target exists, the recorded run names the revision and the result, and any finding is either fixed or recorded with the reason it does not apply.

## US-09 · The documentation describes the defences and their limits

As a site operator, the handbook tells me how gonn defends logins, how to use fail2ban, how control messages and `checkgroups` are reviewed, and what gonn does not protect against. (S10, S12, and the docs of US-01 to US-08)

- Handbook chapter 15 (security):
  - login cost and throttling, the settings, the lockout and why names are not locked out;
  - a fail2ban filter for the log line;
  - the Argon2id parameters and why they were chosen, and that changing them needs rehash-on-login;
  - the metrics listener's exposure;
  - the file-mode rules;
  - that control messages are not PGP-verified;
  - that transit has no crosspost limit, and why;
  - that peers are identified by login, not address, and why.
- Chapter 7 (groups) describes pending controls in the database, the limit, and the `checkgroups` script workflow with an example. Chapter 12 (maintenance) is updated to match.
- The management app's CSP check is recorded as passed (S12): the built app loads nothing outside `'self'`.
- The handbook's "(gap: …)" notes for failed-login logging and the other closed gaps are removed or reworded.
- `demo.md` covers login throttling and lockout, the `checkgroups` script from receipt to applied catalogue, and a refused group-readable token file.

**Verification.** Every statement is checked against the merged code and its tests. Commands and outputs in the docs and the demo come from real runs.

## Shared acceptance criteria and definition of done

- **Test first.** Code stories are built test-first with the project's TDD skill, through public surfaces: daemon behaviour through the `tests/` helpers, or exported package APIs. Slow hashes, storage faults and clocks are controlled through narrow seams or the `gonnfaults` hooks.
- **Checks.** `make check` on every ticket branch and after every merge. `make test-race` on tickets that change session admission, login throttling or pending controls.
- **Throughput.** Tickets that change session admission or the filing path for control messages run `make load` and `make relay-load`, within 10 % of the starting commit.
- **Docs follow behaviour.** A story that changes what an operator sees updates the reference docs (`environment.md`, `cli.md`, `metrics.md`, `nntp-responses.md`) in the same ticket. US-09 does the handbook pass.
- **Glossary.** New terms (pending control, checkgroups script) go into the shared glossary.
- **Done** means: the acceptance criteria hold, the completion evidence exists and passes, the ticket is merged into the integration branch, and the merged result passes the checks. The epic is done after the final code review and after `demo.md` is written and run.

## Notes

- **The S1 and S3 fixes land together.** With uniform hash cost, unknown names hold a slot for a full hash, so ticket planning must not merge S1 before the slot wait and the session limits.
- **Bounds on the counter tables.** The 100,000-entry bounds and dropping the oldest entries are my proposal, not settled in the grilling. They stop an attacker with many addresses from growing memory without limit. Dropping the oldest favours the attacker only for entries already idle.
- **Lockout reply codes.** `481` on NNTP keeps the client in the normal failed-login path, and `429` is the standard HTTP code. A client cannot tell a lockout from a wrong password on NNTP, which is intended.
- **Management login deadline.** The 20 s wait for a management hashing slot reuses the NNTP login time. The management API has no login deadline today.
- **Protocol-conformance overlap.** The `400` greeting on refused connections also answers a conformance finding (closing without a greeting). That epic should mark it done once this merges.
