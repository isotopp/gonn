# Moderated groups and mail: tickets

Approved 2026-12-15. Derived from the [approved user stories](user-stories.md) and [ADR 0001](adr/0001-wrapped-submissions-by-default.md). Integration branch `epic/moderated-groups`, started from `main` at `6da060a`.

```mermaid
flowchart TB
    T01["T-01 Refuse unapproved articles from peers"]
    T02["T-02 Approved posts by moderators"]
    T03["T-03 Post limits per account"]
    T04["T-04 Moderators list, LIST MODERATORS"]
    T05["T-05 Mail submission and gonn mail check"]
    T06["T-06 Submission form per group"]
    T07["T-07 Forward posts to the moderator"]
    T08["T-08 Status m"]
    T09["T-09 Comparison with INN"]
    T10["T-10 Handbook and handouts"]
    T02 --> T07
    T03 --> T07
    T04 --> T07
    T05 --> T07
    T06 --> T07
    T07 --> T08
    T01 --> T09
    T08 --> T09
    T09 --> T10
```

T-01 to T-06 can start at once.

## Shared requirements

- **Definition of done.** The acceptance criteria hold, shown by the evidence in the ticket. Code tickets follow the TDD skill: a failing test for each behaviour first. `make check` passes on the ticket branch and on the merged result. Tickets marked *race* also pass `make test-race`.
- **Report.** Each ticket commits `reports/T-NN.md` on its own branch: what changed, the evidence, and what is left.
- **Docs.** A ticket that changes a command, setting, reply, file or metric updates its reference page. T-10 writes the handbook and handouts.
- **Dates in tests.** A test that fixes a clock takes every date from it. It never mixes a fixed clock with the real time. The final review scans the new tests for the pattern; there is no run with a shifted clock, and the gap is accepted (operator, 2026-12-15).
- **Test time.** The epic adds at most 5 seconds to `make check` (about a minute today), measured before the first merge and at the end. No test sleeps or waits out a real time limit: time limits are injected and set to milliseconds, and hourly limits use a test clock. Cases go into package tests; a daemon test covers only what needs the daemon. If time and coverage conflict, drop the less likely case and name the gap in the report.
- **RFC references.** Tests name the RFC section they check.
- **Test mail server.** Tests that need a mail server use the one T-05 builds. No test sends mail to a real address or leaves the machine.

## Shared-code conflicts

Merge these one at a time, in this order, and rebase the next on the result.

| Code | Tickets, in merge order |
|---|---|
| `internal/admission/post.go`, `internal/nntp/post.go` | T-02, T-03, T-07 |
| `internal/nntp/accounts.go`, `cmd/gonn/reader_commands.go`, `readers.yaml` | T-02, T-03 |
| `internal/site` settings table, `site.yaml`, `environment.md` | T-03, T-05 |
| `cmd/gonn/control.go`, `reload.go`, `docs/reference/cli.md` | T-02, T-03, T-04, T-05, T-06 |
| `internal/nntp/reader.go` (`LIST`) | T-04, T-08 |

## T-01 · Refuse unapproved articles from peers

US-01. Prerequisites: none. *Race.*

- Transit admission refuses an article that names a carried moderated group and has no `Approved` field with a mailbox list, with the codes and the reason of US-01. Cancels and group control messages are not exempt.
- The check uses the same catalogue snapshot as the rest of the filing, so a concurrent `group moderate` cannot split the decision.
- A refused article leaves no history record, as with other refusals, so an approved copy with the same Message-ID is accepted later.

**Evidence.** Package tests through `admission.File` and an NNTP session: missing, empty and invalid `Approved`; crosspost to a moderated and an unmoderated group; a moderated group the site does not carry (accepted); a cancel and a `newgroup`, each with and without the field; the approved copy after a refusal. Load check (`make load`, `make relay-load`) against `main`, three alternating rounds, in the report.

## T-02 · Approved posts by moderators

US-02. Prerequisites: none.

- `readers.yaml` gets `moderates`, group patterns in the syntax of `groups`, absent by default. `gonn reader moderates <user> <patterns>` sets it, `''` clears it, and `gonn reader add --moderates` sets it at the start. `gonn reader list` shows it as text and JSON.
- A post with `Approved` is checked against the account as US-02 says, under the same lock as the account's group policy.
- A reader's post to a moderated group without `Approved` is still refused as today; T-07 changes that.

**Evidence.** Package tests: match, partial match of a crosspost, no moderated group, invalid mailbox list, an account without the list. A daemon test: grant, post, revoke, refused, without a restart, and the peer gets the article with the moderator's `Approved` unchanged.

## T-03 · Post limits per account

US-06. Prerequisites: none. *Race.*

- Settings `reader.posts-per-hour` (60) and `reader.moderated-posts-per-hour` (10), live on `reload`. `readers.yaml` gets the account's own values; `gonn reader limit <user> [--posts <n>] [--moderated-posts <n>] [--reset]` sets them and `gonn reader list` shows them.
- Counting is by account ID in a rolling hour, in memory, bounded by the limit for each account. A slot is reserved before filing and given back if the post is refused, so parallel sessions cannot pass the limit together.
- All posts are counted here. The limit for moderated posts is built and tested here and used by T-07.
- The `441` text, the metric and the log line of US-06.

**Evidence.** Package tests with a test clock: the 61st post, the first free moment, a refused post that gives its slot back, 20 parallel reservations against a limit of 10, own values, `0`, and a changed limit. A daemon test over two sessions.

## T-04 · Moderators list and `LIST MODERATORS`

US-03, US-05. Prerequisites: none.

- The list is the file `moderators` in the site directory, in INN's format with `#` comments and blank lines. `gonn moderators set|show|clear|address` manage it as US-03 says, and `reload` reads it. An invalid file stops `reload` and the start, naming the line.
- Addresses follow RFC 6048 section 2.4: first match, `%s` at most once, `%%`, dots to dashes. The result must be a valid address (RFC 5322 `addr-spec`) with no blanks or control characters, so nothing from a group name can add a recipient or a header.
- `LIST MODERATORS` and its place in `CAPABILITIES` and `HELP` as in US-05.

**Evidence.** Package tests with the RFC's four examples, INN's sample file, order, invalid lines and each reply code. A daemon test for the commands and `reload`.

## T-05 · Mail submission and `gonn mail check`

US-03. Prerequisites: none. *Race.*

- A new package `internal/submission` sends one message to one recipient: connect, `EHLO`, `STARTTLS` (required, certificate and name verified), `EHLO`, `AUTH PLAIN`, `MAIL`, `RCPT`, `DATA`. One time limit covers everything, and cancelling the context ends it at once. Its errors say which step failed, and whether the message may have been taken. It uses Go's `net/smtp`; no new dependency.
- The settings of US-03. The password file is checked like other secret files and read again on `reload`. Setting `mail.server` without the others is refused, naming the missing one.
- At most four submissions run at once; waiting for a place counts towards the time limit.
- `gonn mail check [--to <address>]` as in US-03.
- A test mail server in its own test-only package, inside the test process, with one shared certificate and few faults: no STARTTLS, a wrong certificate, a refused login, a refused recipient, a hang, and a broken connection after the text.

**Evidence.** Package tests for these faults, run in parallel and together under a second, showing that without verified TLS neither password nor message was sent, and that the password is in no error or log line. A daemon test for `gonn mail check`.

## T-06 · Submission form per group

US-04 (the group option). Prerequisites: none.

- `groups.yaml` gets `submission: plain` on a moderated group; absent means wrapped. The options and the `group apply` syntax are those of US-04. `--submission` on an unmoderated group is refused.
- `moderate <name> true` without a form keeps the one the group has. An approved `newgroup` and a `checkgroups` script keep it as well.
- `gonn group list` shows the form of moderated groups as text and JSON.

**Evidence.** Package tests for each way to set, keep and lose the form, and for a description that starts with the word `plain`. A daemon test: the form survives a restart and a `checkgroups` script that changes the description.

## T-07 · Forward posts to the moderator

US-04, US-06 (moderated limit). Prerequisites: T-02, T-03, T-04, T-05, T-06. *Race.*

- A post without `Approved` to a moderated group is checked, completed and mailed as US-04 says, in the form of the leftmost moderated group.
- The checks run under the post policy lock, **the mail does not**. `internal/nntp/post.go` holds that lock while a post is filed, and `reload` waits for it, which in turn would stop every other post. The decision and everything the mail needs are taken under the lock; it is released before the submission.
- The submission gets its own time limit. The session's deadline is extended, so a slow upload does not use up the time for the mail.
- The forwarded post has no `Path`, `Injection-Date`, `Injection-Info` or `Cancel-Lock` of this site. Its Message-ID is not reserved or recorded.
- The wrapped body is base64, so every byte of the post arrives as it was. The plain form changes no article line.
- Replies, log lines and counters (forwarded, failed by step) as in US-04.

**Evidence.** Package tests for both forms, each failure's reply, crossposts with the moderated group first and last, a cancel, and a post over the limit that sends nothing. Package test for the lock: while the test mail server holds a submission, another post and `reload`'s lock go through; the test then releases the server, so nothing waits for a time limit. One daemon test: the whole way of US-04, wrapped.

## T-08 · Status `m`

US-05. Prerequisites: T-07.

- `LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` show `m` or `n` as US-05 says, from one function. The status follows a change of the settings or the list without a restart.

**Evidence.** Package tests for the three commands with mail off, no matching address, and both present. A daemon test for the change at run time.

## T-09 · Comparison with INN

US-01, US-05. Prerequisites: T-01, T-08.

- The harness gives the conformance gonn a mail server on loopback and a moderators list. It compares status `m`, `LIST MODERATORS`, the unapproved article from a peer, and a reader's post to a moderated group.
- A run against the test INN, its report committed, and every remaining difference named in "Differences from INN". Wrapped submissions are listed there with ADR 0001.
- INN's configuration is not changed without need; a needed change is made in `~/inn` only and noted in `inn-setup.md`. Mail that INN creates for `local.*` goes to its own host, as it does today.

**Evidence.** The committed report with 0 failed. Rows `moderated-unapproved`, `LIST`, `LIST ACTIVE`, `LIST COUNTS` and `NEWGROUPS` are the same at both sites.

## T-10 · Handbook and handouts

US-07. Prerequisites: T-09. Documentation, no tests.

- Chapters 7 (groups), 10 (readers), 11 (monitoring), 15 (security) and 17 (troubleshooting), the posting handout, and a new handout for moderators: what the wrapped form looks like, how to read it, and how to post an approved article under its original Message-ID.
- All that US-07 names.

**Evidence.** Every command shown was run on a fresh site, with its real output. Links and the cli reference check pass.

## Notes

- **`AUTH PLAIN` only.** It is what submission servers on port 587 commonly offer over TLS. A server that offers only `LOGIN` or OAuth fails with a clear message.
- **Wrapped body in base64.** A mail server may otherwise change line ends, trailing blanks or long lines. Mail software decodes it.
- **Final steps.** After T-10: the code review, the scan for mixed dates, the test time against the budget, `make test-race`, the load check and the demo.

## Status

| Ticket | State | Merge |
|---|---|---|
| T-01 | merged, `make check` passed | `cf98ad8` |
| T-02 | merged, `make check` passed | `6b8e222` |
| T-03 | merged, `make check` passed | `978daec` |
| T-04 | merged, `make check` passed | `6af4be5` |
| T-05 | merged, `make check` passed | `8c1c89c` |
| T-06 | merged, checked together with T-04 | `2053174` |
| T-07 | merged, `make check` passed | `2bed4a7` |
| T-08 | done on the integration branch, `make check` passed | `2cc59ac` |
| T-09 | done on the integration branch, run with 0 failed | `5dc1918` |
| T-10 | merged | `2856029` |

## Final checks

| Check | Result |
|---|---|
| Code review | [`code-review.md`](code-review.md): no security problem; fixes in `f36abcd` |
| `make check`, `make test-race` | Both passed on `6ba92b7`, in 22 s and 4 minutes. An earlier `make check` failed once in `TestOutboundRetryIsolationAndRetention`: a race in the test's own clock, also in `main`, fixed in `6ba92b7`. |
| INN comparison | 0 failed, 17 differences instead of 25 ([`reports/T-09-run.md`](reports/T-09-run.md)) |
| Demo | [`demo.md`](demo.md), run in full |
| Test time | `make check` from an empty test cache, `main` against the epic: 24.5 and 23.1 s, then 33.2 and 33.4 s. No measurable difference; the budget was 5 s. |

**Load check** of `f36abcd` against `main` at `207f477`, 20,000 articles, three alternating rounds on the Apple M5 Max (articles/s):

| Run | `main` | Epic | Mean |
|---|---|---|---|
| `make load CONNS=1` | 22,200, 22,476, 22,936 | 22,373, 22,154, 22,811 | −0.4 % |
| `make load CONNS=4` | 27,206, 27,097, 27,725 | 26,899, 27,572, 27,584 | 0.0 % |
| `make relay-load CONNS=4`, relayed | 10,849, 10,660, 10,800 | 10,671, 10,744, 10,845 | −0.2 % |

The differences are smaller than those between rounds.
