# gonn future work

This is the one list of work that is not done. It replaces `developer/improvement-plan.md` and the future-work list of the first epic (both last at `ba87992`), sorted with the operator on 2026-12-16. Finished epics are in `developer/done/`, each with its reviews, reports and measurements.

## Next

### Web newsreader

A newsreader in the browser with the flow of nn, served by gonn. The [research](done/2026-12-16-web-newsreader/research.md) is done (2026-12-16). The app talks to its own gonn over a JSON interface, and gonn keeps each user's data in a SQLite file of their own; the [proposal](done/2026-12-16-web-newsreader/interface-proposal.md) has the details. What gonn needs for it is in [`gonn-demands.md`](done/2026-12-16-web-newsreader/gonn-demands.md), G-01 to G-14, for later sessions. The work is two epics, the [reader interface](done/2026-12-16-reader-interface/user-stories.md) in gonn and the [web newsreader](done/2026-12-16-web-newsreader/user-stories.md); the [plan](done/2026-12-16-web-newsreader/plan.md) has the order. The newsreader is built (2026-12-17, [US-01 to US-15](done/2026-12-16-web-newsreader/tickets.md)). Open are the operator's fine tuning after some use, a check in Firefox, Safari, on phones and with a screen reader, and the gaps in the interface that the [reports](done/2026-12-16-web-newsreader/reports/) name.

### Accessible pages that work on phones

All pages gonn serves (welcome page, handbooks, the peers' app, the newsreader) have ARIA labels where they apply and work on a phone (operator, 2026-12-17). The stories of the handbooks, the welcome page and the newsreader ask for phones and screen readers already. What no story covers is the peers' app. For all of them:

- Use the HTML element that says what it is, and an ARIA label only where no visible text names a thing: several `nav` on one page, buttons with only an icon, tables that scroll.
- Check each page at the width of a phone and with a screen reader.

## Later

Small, kept on the list without a date:

- **Mutation testing** with [Gremlins](https://github.com/go-gremlins/gremlins). Run it once on `internal/peerflow` (installed with `go install`, not vendored; `GOFLAGS=-mod=vendor`; package tests only, never `tests/`), record the score and the run time, then decide on a `make mutate PKG=...` target.
- **A flaky daemon test.** `TestOverwritesInARetiredMemberRaiseRingHorizon/wrap_sweep` failed once in five runs on 2026-12-16: the daemon found `default.cycbuff` still locked just after the test had closed it. Probably another test running in parallel started a process at that moment, which inherits the lock until it runs its program; `ringFixture.sweep` opens the buffers inside the test process.
- **Read the body only after the peer has asked for it.** On a relaying site, delivery is the next limit. With one peer on a Linux server, gonn accepted 48,684 articles/s and the peer had all of them at 35,781 articles/s ([T-07](done/2026-12-17-append-queue/reports/T-07.md)). Today gonn reads each article from its buffer before it offers it. A peer with another feed refuses many offers, so these reads are wasted. Measure first how much of the time they take.
- **Mutual TLS for peers:** a client certificate per peer, as a stronger identity than a login where addresses say nothing (cloud hosting). One possible way: export a public peer identity, import it under a configured peer name, and support rotation and revocation, with private keys staying local.

## Backlog

Larger, each an epic or more:

- **PGP support.** Probably three epics, on one vendored OpenPGP library and a store for keys:
  - sign the articles readers post here;
  - verify signed articles in general, optional; PGP Moose signatures on approved articles may belong here;
  - verify signed control messages (`X-PGP-Sig`, as INN's `pgpverify` does); one that checks out skips the approval queue.

  Questions: where keys come from and who trusts them; which signature formats are still in use (some hierarchies signed with old MD5-based keys, which current GnuPG rejects); which library is pure Go and maintained.
- **Review: failure and operations.** Disk full, a corrupt SQLite file, and restore: does the code do what the handbook says?
- **Review: privacy and retention.** What logs, reader accounts and posting identities keep, and for how long.
- **Registration of readers.** Nobody reads without an account (2026-12-16), but people could create one themselves in the web app. Questions: who may, how an operator approves or limits it, and how to keep out abuse.
- **Bulk reader creation.** The handbook shows a shell loop.
- **Operator cancel:** a command to withdraw a reader's post without acting as the account.
- **Grafana dashboard.** The handbook suggests a layout.
- **Changelog** and release notes.

## To go through

Not sorted yet. The operator goes through these later.

From the first epic's list of 2026-11-29:

- **Subscription coverage explorer.** Show which groups match the requested and effective patterns, and let a peer look up whether a group qualifies.
- **Web review of group control messages:** a site-operator view of the pending `newgroup`, `rmgroup` and `checkgroups`.
- **Age-based expiry for active cycbuffs.** Whether to honor `Expires`, and whether active buffers should have age limits beside wraparound.
- **External identity providers.** When a deployment needs federation; peer management, transit and NNRP keep separate permissions.
- **Replicated article storage.** Only if one site needs its storage on several machines. NATS JetStream was examined and not adopted; the [ADR](done/2026-12-13-nats-jetstream-storage/adr/0001-no-jetstream-article-storage.md) records why, and when to try it.
- **Exact lookup of long indexed headers.** A full-value digest, if exact subject or author lookups justify it; first settle whether comparisons are byte-exact or on decoded values.

From the list of what gonn does not have in [`docs/README.md`](../docs/README.md#what-gonn-does-not-have):

- gonn has no tool for moderators.
- The load test always creates its site under `/tmp`, so it cannot measure another disk.

From the closeout epic:

- **Control messages in the groups they name.** gonn files a cancel in the group it was posted to, where readers see it. INN files it only in `control.cancel`, and RFC 5537 section 3.7 advises against the named groups. Decide whether readers should still see them there, and what feeds that select by group would then get.
- **Proposals from the review of `docs/`**, with reasons in [`docs-review.md`](done/2026-12-16-closeout/docs-review.md#proposals-for-the-operator): a page with the log messages, removing the notes on old releases and the deprecated command paths, one home for each repeated explanation, splitting `cli.md`, shortening chapter 14, and tests for the metrics table and the reply texts.
- **Counters.** Count articles that are refused while they are read (too large, badly framed) as `rejected`, and count deferred offers. Today neither shows in the metrics.
- **A pause outlives its agreement.** A peer that is paused, removed and set up again starts paused and gets nothing. Removing the agreement could clear the pause.

## Decisions

These hold for all work on gonn.

- **No cgo.** gonn stays on `modernc.org/sqlite`, although SQLite is the ingest bottleneck and `mattn/go-sqlite3` would be faster (2026-12-11). The one exception is `make test-race` on Linux, where Go's race detector needs cgo and a C compiler (2026-12-14).
- **CI is minimal.** It runs `make check` and `make web-test` on Linux, and publishes the container image for version tags (2026-12-17, replaces "no CI" of 2026-12-11). Nothing for macOS runs there, since GitHub has too few such machines; run `make check` on the Mac yourself. The other checks stay manual. The `Makefile` holds them all: `make check` before a merge, `make test-race`, `make load` and `make relay-load` (2026-12-11), and `make vulncheck` by hand before a release and after a dependency or Go update, since it needs network access (2026-12-14).
- **Load check before an ingest change.** Before merging a change to the ingest path (NNTP transit, admission, filing, the spool, the metadata writes or the sync round), run `make load` and `make relay-load`, compare with the [baseline](done/2026-12-13-latency-percentiles/baseline.md) on the same machine, and record the numbers in the epic (2026-12-14).
- **Tests run without disk syncs**, through the tag `gonnnosync` (`internal/disksync`); release builds never have it. Real syncs stay covered by `internal/disksync`, `internal/spool` and `internal/walsync`, by `make test-race` and the load tests, and by `make check SYNC=1` (2026-12-15).
- **No `src/` tree.** Unit tests stay next to their code; black-box tests that build and run the daemon live in `tests/` (2026-12-11).
- **Settings:** a flag beats an environment variable, and a variable beats `site.yaml`. Commands that save a YAML file keep the operator's comments (2026-12-11).
- **Versions of the JSON interfaces.** An additive change keeps `v1` of `/peers/api/` and `/readers/api/`. Any other change needs a new version, and a new version needs the operator's approval before it is built. The [ADR](done/2026-12-17-web-versions-and-handbooks/adr/0001-versions-of-interfaces-and-apps.md) has the table of what is additive. `internal/apirecord` has the record of what `v1` promises, which `make check` compares with the code (2026-12-17).
- **Reviews become epics.** A review lists ranked findings with file and line. The operator picks from them, and the picks become `user-stories.md`, then `tickets.md`, then worktrees, under the specialization workflow.

## Accepted or dropped

Not open any more; listed so they are not raised again.

- A deferral caused by an error on `TAKETHIS` closes the session, since RFC 4644 has no "retry later" reply for it. Accepted (2026-12-16).
- `make test-daemon` may take about 40 s; the 30 s target is dropped (2026-12-16).
- The `gonn` command's control timeout stays at 5 s (`internal/control.Timeout`), although more than about 50 daemon tests at once run into it (2026-12-16).
- No backup command, no `active` file import (a `checkgroups` script does it), no placing of buffers on different filesystems, no command to recreate an empty buffer, no log level or format setting (2026-12-16).
- No moderator addresses from control messages (2026-12-29). `de.*` has them in the descriptions of its `checkgroups` and `newgroup` messages (`<address> (Moderated)`), but `de.*:%s@moderators.dana.de`, which its administration [recommends](https://www.dana.de/tech-info.html), covers the whole hierarchy. The line is in the list that `gonn init` writes.
- No admission of peers by address: rejected in the security review (2026-12-14).
- **No full-text search** (the operator, 2026-12-29). A search covers subject and author, in the web newsreader over all groups and with `XPAT` over one, and not the text of articles. The [stories](2026-12-29-header-search/user-stories.md) of the header search have the decision and US-01 to US-03 what it covers. This closes demand [G-07](done/2026-12-16-web-newsreader/gonn-demands.md#g-07--full-text-search). The draft `SEARCH` command for NNTP is out too, since no current client was found to use it.
- **No index for the header search** (2026-12-29). Brute force over a compact file of subjects and authors is fast enough: 5 million made-up rows in the file cache take 34 ms if nothing is found ([numbers](2026-12-29-header-search/reports/T-02.md#evidence)). Threads have no index either.
- **A reply to an article that is missing here is not always found** in a whole thread. The header file has only the hash of the parent, so gonn finds such a reply only if the article asked for, or one above it, names the missing one (2026-12-29, [T-05](2026-12-29-header-search/reports/T-05.md#known-limits)).
