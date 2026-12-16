# Closeout: tickets

Approved by the operator on 2026-12-16. Derived from the approved [user stories](user-stories.md).

```mermaid
flowchart TB
  T01["T-01 Connections setting in the agreement"]
  T02["T-02 Delivery over several connections"]
  T03["T-03 Connections in status and metrics"]
  T04["T-04 NEWNEWS"]
  T05["T-05 Rejected articles enter history"]
  T06["T-06 Reference checked against the code"]
  T07["T-07 Handbook, handouts and examples run through"]
  T08["T-08 Documentation read as a whole"]
  T01 --> T02
  T02 --> T03
  T03 --> T06
  T04 --> T06
  T05 --> T06
  T03 --> T07
  T04 --> T07
  T05 --> T07
  T06 --> T08
  T07 --> T08
```

## Integration

- Integration branch: `epic/closeout`, created on 2026-12-16 from `claude/open-tasks-review-5b7937`.
- Starting commit: `29e0c1c`, the approved stories. The base branch holds the work done before the epic, so the final merge to `main` brings both.
- T-01, T-04 and T-05 can run in parallel, then T-06 and T-07.
- Shared files without a dependency: T-04 and T-05 both touch `internal/metadata` and `docs/reference/nntp-responses.md`, in different places. The second to merge resolves the conflict.

| Ticket | Status | Merge commit |
|---|---|---|
| T-01 | merged, verified (the merged tree is the one the ticket checked) | `ef9abef` |
| T-02 | merged, verified (one unexplained 43 s load run in the ticket; 66 runs since were normal, 25 of them watched at the review, and so were 25 on the final code) | `207a464` |
| T-03 | merged, verified (the merged tree is the one the ticket checked) | `e466988` |
| T-04 | merged, verified; compared with a running INN 2.7.3 in a second merge | `540be1b`, `439e2a8` |
| T-05 | merged, verified | `201f095` |
| T-06 | merged, verified; two small bugs in gonn fixed; the missing list of log messages is for the operator (see reports/T-06.md) | `910e0e0` |
| T-07 | merged, verified; one small bug in gonn fixed (see reports/T-07.md for what was not run) | `44f529f` |
| T-08 | merged, verified (the merged tree is the one the ticket checked); proposals for the operator in docs-review.md | `e03d7a8` |

`make test-race` in full on `e466988`, all code tickets merged, 2026-12-16: pass, no race reported.

The [code review](code-review.md) of `29e0c1c..e1cb7be` led to fixes, merged as `3b698ef`. On that commit, 2026-12-16:

- `make check`: pass, on the identical tree before the merge.
- `make test-race` in full: pass, no race reported.
- Relay load, 100,000 articles over 4 connections, medians in articles per second, the two versions in turn:

  | Version | Runs | Into the first server | Relayed |
  |---|---|---|---|
  | `29e0c1c`, before the epic | 5 | 13,955 | 11,977 |
  | `3b698ef` | 5 | 13,245 | 12,274 |
  | `3b698ef`, one after the other | 20 | 12,567 | 11,678 |

  Every run took 10 to 12 seconds. The 43 s of one run in T-02 did not come back and stays unexplained. In an earlier round, one of 20 runs took 24 s while a full test run kept the machine busy (load average 18.7).
- The [demo](demo.md): run twice, as written.

## Definition of done, for every ticket

- The acceptance criteria hold, with the evidence the ticket names.
- Code tickets are written test first. Tests use the packages' public interfaces and injected clocks, not sleeps, and add no more than about a second to `make test`. `make check` passes on the ticket's branch and on the merged result, and the changed packages pass under `-race`.
- Code tickets update the handbook and reference for what they change. The gaps list in `docs/README.md` loses the gap they close.
- A report is committed as `reports/T-nn.md` and merged with the work.
- `make test-race` runs in full once, on the integration branch, after the last code ticket.

## T-01 · Connections setting in the agreement

**Story:** US-01. **Prerequisites:** none.

**Outcome.** An outbound agreement holds the largest number of connections to open to the peer.

- `gonn peer outbound set <peer> ... --connections <n>` takes 1 to 16 and refuses anything else with an error that names the range. Left out, it keeps the present value.
- The peer's file has the key `connections`. A file without it means 4. A hand-edited value outside the range is refused as other invalid values are.
- Changing only this number keeps the address, login, password and TLS settings.
- `peer status` and its JSON form show the agreed number.

**Tests.** The registry: default, range, saving and reading back. The command: set, keep, refuse. The existing doc-drift tests cover the CLI reference.

**Note.** The number has no effect until T-02, so this ticket does not go to `main` alone.

## T-02 · Delivery over several connections

**Story:** US-01. **Prerequisites:** T-01.

**Outcome.** gonn delivers one peer's queue over as many connections as the backlog needs, up to the agreed number.

- The peer keeps one link in `internal/peerflow`, so pause, resume, purge, remove and a changed agreement fence all connections together. They behave as today, including for transfers in progress on several connections.
- One owner per peer hands out queue entries. An entry is with at most one connection until it is settled or deferred.
- A connection takes a bounded number of entries at a time, small enough for an `IHAVE` peer that a backlog of a few hundred articles is spread over the connections, and large enough for a streaming peer to keep its window full.
- A further connection opens only when entries are waiting that no open connection has taken. Each closes after 30 seconds idle.
- When a connection breaks, the entries it had not settled go back to the queue with the usual retry delay. The other connections go on.
- When the peer refuses a further connection, the open ones go on, and gonn waits a minute before it tries another. With at least one connection open this is logged as its own message, under the limits of `outbound connection failed`, and never as `outbound connection restored`.
- With `--connections 1` the traffic on the wire is as today.

**Tests.** Against the scripted downstream, streaming and `IHAVE`: the articles are shared and each is offered once; a small queue uses one connection; one connection breaks in a transfer; a further connection is refused; pause, purge and remove with transfers on two connections; idle connections close. All under `-race`.

**Measurement.** Articles per second to a downstream that takes a fixed time for each command on a connection, with 1 and 4 connections. `make relay-load` with 1 and with 4 connections against the epic's starting commit, three alternating rounds on a quiet machine. A loss of more than 3 % at the default is looked into before merging.

## T-03 · Connections in status and metrics

**Story:** US-01. **Prerequisites:** T-02.

**Outcome.** The operator sees how many connections to a peer are open.

- `gonn peer status` shows the open connections beside the agreed number, and the JSON form has both.
- A gauge per peer has the open connections. It is 0 for a peer with none, and it goes away with the peer.
- The other per-peer counters are sums over all connections.
- The handbook chapters on peers, monitoring and performance say when more connections help, what to agree on with the peer, and how to see them.

**Tests.** The status and the metric with none, one and several connections open, and after the peer is removed.

## T-04 · `NEWNEWS`

**Story:** US-02. **Prerequisites:** none.

**Outcome.** A reader can ask for the Message-IDs of articles that arrived since a time.

- All criteria of US-02. Date and time use the parser of `NEWGROUPS`, which gets a name that fits both. The command leaves `loginFirst` for readers and stays there for transit.
- Articles are found by walking history back from the newest row in bounded pages, not through a new index on the arrival time, which would cost every filing. Rows are only roughly in order of arrival, so the walk goes on past the asked time by a fixed margin, and the code says why. If the measurement shows this is too slow, the index is proposed to the operator with its cost.
- No read transaction stays open while the reply is written to a slow client.
- The gap "no `NEWNEWS`" goes from the docs, and the handbook says what the command is for.

**Tests.** Wildmat and time bounds; a hidden group and a crosspost with a visible one; an article listed once; withdrawn, expired and rejected articles left out; arrival slightly out of order; wrong arguments `501`; `480` before login; `CAPABILITIES` and `HELP`.

**Measurement.** A request for one day and one for everything over a history of a million rows, and the effect of the second on filing and on another reader. A comparison with the test INN for the same articles, in the report. No load check, unless the database changes.

## T-05 · Rejected articles enter history

**Story:** US-03. **Prerequisites:** none.

**Outcome.** An article gonn has decided against is not transferred again.

- All criteria of US-03. The decision is made in one place in `internal/admission`, which knows for each rejection whether it is final, so a later rejection cannot forget to say.
- An oversized article is rejected while it is read, so its offered Message-ID is recorded. For any other article the Message-ID in its header must be the offered one.
- The parser's errors tell apart an unusable `Path`, a missing or invalid Message-ID, and other invalid fields.
- The entry is written before the Message-ID is released, so a second offer during the transfer cannot slip in between.
- Writes share the batches of ordinary filings.
- The entry has the arrival time also as its posting time, so the existing pruning expires it one history window after arrival. The database schema does not change.

**Tests.** As in the story's completion evidence, over `IHAVE` and `TAKETHIS`. Also a failing metadata database: the peer gets the rejection, and the admission state changes as for a failed filing.

**Note.** No load check, by the operator's decision.

## T-06 · Reference checked against the code

**Story:** US-04. **Prerequisites:** T-03, T-04, T-05.

**Outcome.** Everything in `docs/reference/` is true and complete.

- Each command, flag, setting, variable, default, metric, log message, reply code, file key and API field is compared with the code in both directions: what the reference has and the code does not, and the reverse. Where the doc-drift tests already do this, the report says so.
- `docs/reference/glossary.md` agrees with the epic glossary.
- Wrong facts are fixed. Each finding is in the report with file, line, rank and resolution.

**Verification.** The method and the lists compared are in the report. Every relative link and anchor in `docs/reference/` works.

## T-07 · Handbook, handouts and examples run through

**Story:** US-04. **Prerequisites:** T-03, T-04, T-05.

**Outcome.** Somebody who follows the handbook in order gets a running site, and the handouts and examples work.

- The chapters are followed in order on a fresh site with two local gonn sites as peers, a reader and the example monitoring rules. Every command is run as printed and its output compared.
- The handouts for readers, moderators and peers are tried against that site, as far as no real newsreader is needed. What needs one, or systemd, a public certificate or a real upstream, is listed as not run.
- Wrong commands, wrong output and missing steps are fixed. Each finding is in the report with file, line, rank and resolution. A bug in gonn is reported, and fixed here only if it is small.

**Verification.** The log of commands is in the report. Every relative link and anchor in the handbook, handouts and examples works.

## T-08 · Documentation read as a whole

**Story:** US-04. **Prerequisites:** T-06, T-07.

**Outcome.** The documentation reads as one work, and `docs-review.md` has the findings of the whole review.

- `docs/` is read from front to back for contradictions, repetition, missing steps, terms that differ from the glossary, and unclear sentences. What T-06 and T-07 fixed is not checked again.
- `docs/README.md` becomes an index of what there is and for whom. The plan goes. The gaps list holds only what is still missing and agrees with `developer/future-work.md`.
- A change that adds or removes a chapter or moves much text is listed as a proposal for the operator and not made.
- `docs-review.md` joins the findings of T-06, T-07 and this ticket, ranked, each with its resolution.

**Verification.** A link check over all of `docs/`, and `make check` for the doc-drift tests.

## After the tickets

Code review of the whole epic from the starting commit into `code-review.md`, then `demo.md`: delivery to a slow peer with 1 and 4 connections, `NEWNEWS`, and a rejected article refused at its second offer. The closeout then leaves `developer/future-work.md`, and the epic moves to `developer/done/`.

## Notes

- T-02 is the risky ticket: it changes how a queue is worked off. It is one ticket because handing out entries and using them on several connections cannot be tested apart in a useful way.
- Default 4 applies to peers that exist already. A peer that allows fewer connections refuses the further ones, which costs one log line and one attempt a minute while there is a backlog. `--connections` with the right number stops it.
- T-07 runs scratch sites on this machine on free local ports, and does not touch an existing site or the Podman machine beyond the test INN that T-04 uses.
