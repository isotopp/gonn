# Closeout

Approved by the operator on 2026-12-16.

## Problem statement

gonn is about to take a new direction, starting with a container image for a production site. The operator wants the open list closed first, so that the next epic starts from a finished server and from documentation that is true. Three pieces of code are left: one connection per downstream limits delivery to peers that handle each connection on one thread, the reader service lacks `NEWNEWS`, and an article gonn has rejected is transferred again each time another peer offers it, because only accepted articles enter history. The documentation was written chapter by chapter beside seven epics, and nobody has read it as a whole since.

Sources: [future work](../future-work.md), the gaps list in [`docs/README.md`](../../docs/README.md#gaps-found-while-writing), the operator's decisions of 2026-12-16. [Glossary](../done/2026-11-29-gonn/GLOSSARY.md).

## Out of scope

- The container image. It is the next epic, with its own grilling.
- Everything under "Later", "Backlog" and "To go through" in [future work](../future-work.md), PGP and mutual TLS included.
- More than one inbound connection per peer: gonn already accepts them.
- Other commands listed as not provided: `XPAT`, `COMPRESS`, `OVER` by Message-ID, the remaining `LIST` keywords.
- Cancels and `Supersedes` that arrive before their target. They stay without effect on it, and the target's ID does not enter history.

## US-01 · Several outbound connections per peer

As the operator, I can let gonn deliver to a peer over several connections, so a downstream that handles each connection on one thread takes articles faster.

- An outbound agreement has a largest number of connections, 4 by default and at most 16: `gonn peer outbound set ... --connections <n>`, kept in the peer's file. A change applies without a restart, as the agreement's other settings do.
- gonn opens a further connection only while there is more waiting than the open ones have taken, and closes each after the usual 30 seconds idle. A peer with little traffic is served over one, and one with no traffic for 30 seconds has none open, as today.
- No article is offered on two connections at the same time, and none is lost or left behind when one connection breaks: what it had not settled goes back to the queue.
- Streaming and `IHAVE` peers both gain. `GONN_OUTBOUND_WINDOW` holds for each connection.
- If the peer refuses a further connection, gonn goes on with those it has, tries again later, and logs it under the limits of `outbound connection failed`.
- Pause, resume, purge, remove and a changed agreement work as with one connection, for all of them together.
- `gonn peer status` shows the open connections, and the metrics have them per peer. The other per-peer counters stay sums over all connections.

**Completion evidence.** Package tests against the scripted downstream: several connections share a queue without a repeated offer; one breaks in the middle of a transfer; a further one is refused; pause and purge with transfers on each. A measurement against a downstream that answers slowly on each connection, with 1 and 4 connections. `make relay-load` with 1 and with 4 connections against the baseline.

## US-02 · `NEWNEWS`

As a reader, or a program that fetches news for me, I can ask which articles arrived since a time in the groups I may read.

- `NEWNEWS wildmat date time [GMT]` answers `230` and the Message-IDs of the articles that arrived at or after that time in matching groups (RFC 3977 section 7.4). Date and time are read as for `NEWGROUPS`.
- Only groups the account may see count. An article filed in a visible and a hidden group is listed for the visible one. Each article is listed once, also when it is crossposted, and only while it can be retrieved.
- `CAPABILITIES` has `NEWNEWS` after login, and `HELP` lists it.
- It is always available; there is no setting for it.
- A request for a long period does not hold up filing or other readers.

**Completion evidence.** Package tests for matches, hidden groups, crossposts, expired articles and wrong arguments. A comparison with the test INN for the same spool. The time of a request over a large history, and `make load` before and after if the database changes.

## US-03 · Rejected articles enter history

As the operator, I get each article at most once: history lists every Message-ID gonn does not want to see again, whether it kept the article or not.

- When gonn has received an article and decided against it, its Message-ID enters history without a body. The next offer is refused before the transfer: `435` to `IHAVE`, `438` to `CHECK`.
- This holds for every final rejection: no carried group, no `Approved` in a moderated group, too old, dated in the future, too large, `Path` already names this site, or header fields other than `Path` that gonn does not accept.
- Not recorded, because gonn has not seen the offered article or not decided on it: a transfer that broke off or was framed wrongly, an article whose Message-ID is missing or differs from the offered one, one whose `Path` is missing or invalid (each peer's copy has its own `Path`, so another peer's may be good), and every deferral (`436`, `431`, `400`).
- A reader post that is refused, or mailed to a moderator, is not recorded either: the corrected or approved article may come back under the same ID.
- An entry for a rejected article expires one history window after its arrival, not after the article's own date.
- If the entry cannot be written, the peer still gets the rejection, and the failure is handled as for any other write to the metadata database.
- Replies and the `rejected` counter for the first transfer stay as they are; later offers count as `refused`.
- The handbook and the reference no longer say that gonn forgets rejected articles. They say that the first transfer cannot be avoided, since an offer has only the Message-ID, and that a group added later does not get the articles rejected before.

**Completion evidence.** Package tests: each kind of rejection followed by a second offer, over `IHAVE` and streaming; each case that is not recorded followed by an accepted transfer; expiry of an old and a future-dated rejected article; a moderated post that returns approved. No load check, by the operator's decision.

## US-04 · The documentation is reviewed as a whole

As an operator who was not there when gonn was built, I can run a site from `docs/` alone, and nothing in it is wrong.

- Every file under `docs/` is reviewed, the handbook, the reference, the handouts and the examples, against the finished code of this epic. Findings go into `docs-review.md`, ranked, with file and line.
- **Facts:** every command is run on a fresh site and its output compared; every setting, variable, flag, metric, log message and reply code in the reference exists in the code with the stated default, and none is missing; every link works.
- **Use:** somebody can follow the chapters in order from nothing to a running site with a peer, a reader and monitoring. Contradictions, repetition and missing steps are findings.
- **Language:** terms match the glossary, and the text is plain.
- `docs/README.md` is still the plan the documentation was written from. It becomes an index; the plan goes.
- Wrong facts, broken links and unclear sentences are fixed in this epic. A change that adds or removes a chapter or moves much text is put to the operator first.
- The gaps list holds only what is still missing, and agrees with [future work](../future-work.md).

**Completion evidence.** `docs-review.md` with the resolution of each finding, a log of the commands run, and a link check.

## Notes

- Decided by the operator on 2026-12-16: 4 outbound connections per peer by default, and `NEWNEWS` without a setting to turn it off. Rejected IDs go into history instead of a memory of their own, and US-03 needs no load check.
- The rule behind US-03: a Message-ID stands for its article, so history is what stops loops and repeats. `Path` saves offers that would be refused, and stops loops if history is lost. Checked against the code on 2026-12-16: both `Path` checks exist, on arrival and before queuing for a peer; only history lacked the rejected articles.
- Early cancels stay as decided in US-12 of the first epic. INN 2.7.3 with `docancels: auth` does the same: in the [relay comparison](../done/2026-11-29-gonn/inn-relay/README.md#t-21b-local-withdrawal-parity) the later target was available on both, and `ARTcancel` in `innd/art.c` (INN `3ae3003e8`) says why: without the target there is no `Cancel-Lock` to check. Only `docancels: all` records the target's ID.
- US-03 follows INN's `remembertrash`, on by default: `ARTpost` records the ID of an article that is unwanted, unapproved, too old, too large or has an unwanted site in `Path`, and not one with an unusable `Path` or one it could not store.
- Articles that arrive between a `newgroup` and its approval are lost to the new group. Automatic approval of signed control messages, in the PGP backlog item, closes that gap.
- Several connections change the order of delivery: newest first holds only roughly. News has no guaranteed order, so nothing depends on it, but a follow-up can arrive before its parent more often.
- US-03 lets a peer block a Message-ID with a false article under it. It gives a peer no new power: a false article in a carried group already does this.
- US-04 comes last. The three code stories are independent of each other, and only US-01, and US-02 if it changes the database, need the load check.
- The container epic adds its own handbook chapter. Reviewing the documentation before it means the installation chapters are read once more there.
- Done before this epic, on 2026-12-16: the hard-reset test of the durability epic ([results](../done/2026-12-13-durability/demo.md#results-of-2026-12-16)), log lines for expiry, failed outbound connections and unapproved articles, the metrics' help texts, and the stale passages in `docs/`. Load check for the log lines against `ba87992`, three alternating rounds, median articles/s: `load CONNS=4` 27,369 against 27,270; `relay-load` 16,553 against 16,341.
