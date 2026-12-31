# Monitoring review: findings

Reviewed on 2026-12-30 at `e597fcd7`, by the [plan](plan.md). This is the list with the decisions. The [report of the reviewer](reports/review.md) has both tables (RED by service, USE by resource) complete, all trials, the proposed metrics with their number of series, and the proposal for the audit log. The [cross-check](../2026-12-30-refactoring-review/reports/cross-check.md#monitoring) is by somebody else; ranks and proposals here are those after it.

**The operator approved the choice in advance (2026-12-30), so the decisions are Claude's and can be changed until the work starts.**

| ID | Finding | Rank | Size | Decision |
|---|---|---|---|---|
| M-01 | A failed buffer raises no alert, and the admin interface says that all is well | high | small | **do** |
| M-02 | A sync that never ends stops the rounds, and nothing says so | high | small | **do** |
| M-03 | Free space around the limit keeps the alert from firing | medium | small | **do** |
| M-04 | Why a peer gets nothing is only in the debug log | medium | small to medium | **do**, without `gonn_outbound_in_flight` |
| M-05 | Logins have no numbers, and guessing raises no alert | medium | small | **do** |
| M-06 | NNTP sessions and refused connections have no numbers, and a failed accept is silent | medium | small | **do**, with the number of open files, without the workers |
| M-07 | Articles dropped from the queue of a peer are not counted | medium | small | **do** |
| M-08 | What comes in cannot be told apart by peer | medium | medium | **later**, stays in the backlog: an epic of its own, on the path of every article |
| M-09 | That the daily expiry failed is only in the log | medium | small | **do** |
| M-10 | A journal that cannot be written shows only if a control message comes | medium | small | **do**; a decision, see below |
| M-11 | The journal lacks logins, changes by peers, old values and who used a command | medium | medium to large | **do**, as the audit log |
| M-12 | The first page of the admin interface has the same gaps | - | - | part of the others: each rule comes with its item |
| M-13 | What waits for the filing writer is not visible | low | small | **no**: busy time and reply times answer the question |
| M-14 | The alerts for a full disk and the certificate need other exporters | low | small | **do**, T-12 |
| M-15 | Services without numbers, and small errors | low | small | **do**: the history and the handbook first, the rest in T-13 |
| M-16 | gonn says nothing about its own process | low | small | **do**: open files with M-06, the rest in T-12 |

**On 2026-12-30 the operator took all that is marked "do", and of the later ones those that are not too large.** These are M-14 and the rest of M-15 and M-16. M-08 stays: it changes the path of every article, needs its own load checks, and has more than half of all new series.

## What was picked, and why

**M-01.** `internal/attention/attention.go:337` looks only at the admission state, which a failed buffer leaves alone. Confirmed twice: each article for the buffer got `436`, `gonn_store_failed` was 1, and the first page had nothing. The articles are lost once the peers give up. The rule names buffers (page) and queues (ticket) only, since the article store and the metadata have an alert already.

**M-02.** `cmd/gonn/sync_round.go:111`. Confirmed twice with a sync that is held: gonn went on accepting, the state was `running`, and there was no line in the log. The cross-check found a bound: filing stops once the reserved 64 MiB of a buffer are used up. On a busy site that is minutes, on a small one it can be a day. No new number is needed: `gonn_sync_rounds_total` stands still, and idle rounds count too.

**M-03.** `cmd/gonn/free_space.go:59`. Confirmed that the state follows each reading. That real sites do this is suspected. The first page and `GonnDiskFilling` do show low space. The rule in the report would page after an outage of two minutes; it gets `for: 5m`.

**M-04.** `internal/outbound/delivery.go:176`, `connections.go:354`. Four kinds of broken peers were tried, and gonn logged nothing about any of them in two minutes.

**M-05 and M-06** belong to limits that the security epic changes. They come after it. With 12 of 12 sessions in use, 50 of 50 connections were refused and no number moved. With too few open files, two thirds of the connections hung, without a line in the log.

**M-10. A decision.** If the journal reports that it cannot be written, gonn takes no articles until a restart, as with every other failed write to `metadata.sqlite`. So a command of an admin could stop the feed on a broken disk. Decided: **yes**, since the same disk stops it with the next control message anyway, and a record that silently stops is worse. A slow database does not count as broken.

**M-15.** The history has no `decision="spam"` (`internal/management/history.go:61`), although the reference says so. The handbook calls the articles that were never queued all "articles lost to a peer".

## Audit log

The proposal in the [report](reports/review.md#audit-log-proposal) is taken: one journal, with a limit for each kind of entry. The open questions of the backlog are answered so:

| Question | Answer | Reason |
|---|---|---|
| Do logins over NNTP count? | No | Newsreaders and feeds connect all the time. A number counts them (M-05) |
| How long? | Changes and what gonn does itself: the last 10,000 each. Logins and failed logins: 90 days, at most 20,000 and 10,000 | Each kind deletes only its own, so failed logins cannot push out changes |
| How is a flood kept out? | One entry for each service, address and hour, at most 20 addresses an hour, the rest together; written once a minute. IPv6 by /64 | A stranger must not decide how often gonn writes its database |
| Personal data? | Addresses of readers go after 30 days. If an account is removed, its logins go too | They name a household. The review of privacy may change the numbers |
| Who may read it? | Admins with full access and `gonn admin log`, as today | It has addresses |
| What readers change in their own subscriptions? | **Not entered**, unlike the backlog says | That is what a person reads, and not the operator's business. Changes to their account are entered, once there are any |

## Not looked at

A really full disk (fault hooks were used), a slow disk that does not hang, Linux, any load check, a Prometheus that runs for hours, and the first page in a browser. M-04 to M-11 were read by the cross-check and not tried again.
