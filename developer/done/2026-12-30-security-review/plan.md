# Security review: plan

One of four reviews of the whole code that the operator asked for on 2026-12-30. The others are the [refactoring review](../2026-12-30-refactoring-review/plan.md), the [monitoring review](../2026-12-30-monitoring-review/plan.md) and the [test review](../2026-12-30-test-review/plan.md). What holds for all four is in the [plan of the refactoring review](../2026-12-30-refactoring-review/plan.md#all-four-reviews).

## This review

**Question:** what can somebody reach or break who should not? The [last security review](../2026-12-13-security-review/security-review.md) is from 2026-12-13. The reader interface, the newsreader, the article store, signed control messages, legacy feeds, the spam filter and the web admin interface came later.

**Rank:** by what an attacker gains and what they need for it. High: from outside without an account, or from one account to the rights of another. Medium: needs an account or a peering, or stops the service. Low: needs the operator's help or gives little away.

### Who attacks

Three of them are hostile by assumption, and each is a part of the review of its own: **the article, the reader and the peer.** None is trusted because it has an account or came through somebody who has one.

| Attacker | Has | Wants, for example |
|---|---|---|
| **Hostile article** | Anybody on Usenet can write one. It arrives through an honest peer, or as a post | To crash gonn, to keep it busy, to be read differently in two places, to run in the browser of a reader or admin, to remove articles or groups |
| **Hostile reader** | An account for NNTP and the newsreader | The data or the rights of others, to post as somebody else, to get past limits, to use up memory, disk and connections, to have gonn send mail |
| **Hostile peer, sending** | A login or, for a legacy feed, an address | To get past the checks, to claim another path or origin, to block Message-IDs before the real article comes, to occupy sessions and workers, to change the subscription of others |
| **Hostile peer, receiving** | gonn connects to it | To answer wrongly, slowly, endlessly or not at all, so that gonn loses articles, fills its queue or stops |
| Outsider | The open ports: NNTP, the web port, metrics | To get in, to find names, to use up what is there before a login |
| Admin, read-only | A login that may see statistics only | To see or change more |
| Stolen session | A cookie or a browser with a session, of a reader or an admin | To stay in, to change the password |
| Local user | An account on the host, without the rights of gonn | Secrets, the control socket |

### Every place that parses an article

The hostile article is followed from the first byte to the screen. One place that reads it more loosely than another is a finding too, since a check can then be passed by.

| Step | Code |
|---|---|
| Read from the line, dot-stuffing, sizes | `nntpwire`, `nntp` |
| Headers, dates, addresses, `Path`, Message-IDs, MIME parts | `article` |
| Filing, moderation, `Control`, `Supersedes`, cancel locks | `admission`, `withdrawal`, `moderators` |
| Signatures and group control messages | `pgpcontrol`, `controlkeys`, `checkgroups` |
| Spam checks and rules, with patterns that the operator writes and text that strangers write | `spamfilter`, `spamrules` |
| Unknown groups and what is proposed from them | `unknowngroups`, `junklist`, `proposals` |
| Header file, search, threads | `headerfile`, `headerfollow`, `threads` |
| Text for reading: character sets, encoded words, quotes, links | `articletext`, `readerapi`, `reader` |
| Passing on to peers, and to moderators by mail | `outbound`, `moderators` |
| Names and texts of strangers in the log, the metrics and the output of commands | `cmd/gonn`, `management` |
| The browser, of readers and of admins | `web/readers`, `web/admin` |

For each: what is the largest input, how do time and memory grow with it, what happens with a broken one, and is there a fuzz target? At `f0375395` there are eight, in `articletext`, `headerfile`, `nntp`, `pgpcontrol`, `spamfilter` and `spamrules`. **None is in `article`, `checkgroups`, `withdrawal` or `nntpwire`**, which see the article first.

### Areas

| Area | Code | Questions |
|---|---|---|
| A. Web | `webserver`, `weblogin`, `adminapi`, `readerapi`, `management`, `publicdocs`, `web/` | Does each call check who asks and what they may? Sessions, CSRF, CSP and other headers. Text of strangers in the page: subjects, bodies, HTML and MIME parts, links |
| B. NNTP | `nntp`, `nntpwire`, `outbound`, `peers`, `peerqueue`, `legacyaddr`, `listen` | Hostile readers and peers, in both directions: limits before and after login, smuggled commands, TLS, what an address alone allows, connections to hosts that others name |
| C. Articles | All in the table above | Parsers that take quadratic time or much memory, cancels and `Supersedes` of others, patterns in rules, floods |
| D. Secrets and rights | `password`, `userdb`, `admins`, `loginguard`, `control`, `sitefile` | Files and their modes, the control socket, secrets in logs, answers, the journal and backups, rights after a change |
| E. Supply and build | `go.mod`, `package-lock.json`, `Containerfile`, `.github/`, keys that gonn fetches | `make vulncheck` and `npm audit`, rights of the workflows, pinned images, what the container may do |

- **The earlier fixes:** each fix for S1 to S12 of the last review is checked again, with the test that holds it or the lack of one.
- **Signature check:** drop-gnupg had a security review of its own. This one checks that its findings are fixed in `main`, and looks at what came after it: the switch, the refresh of keys and its downloads. It does not repeat the rest.

### How

- Read each path from the port to the store. Try a suspicion on a site made for it on this machine, never on the operator's.
- Write fuzz targets for the parsers of area C that have none, and run each for some minutes.
- Play the hostile reader and the hostile peer with a program that speaks NNTP wrongly on purpose: as client, and as the server that gonn delivers to.
- Inputs that find something are kept as fixtures.
- Measure time and memory with the largest input that the limits allow.

### Out of scope

- Floods that fill the line. That is for the network.
- Privacy and retention, and failure and operations. Both are reviews of their own in [future work](../../future-work.md#backlog).
- The planned second factor. What it needs is noted, not designed. The audit log is part of the [monitoring review](../2026-12-30-monitoring-review/plan.md#audit-log).

### Done when

- All areas, all attackers and every step of the article are covered, or `findings.md` says what was left out and why.
- S1 to S12 have a result each.
- Each high finding is confirmed by a trial.
