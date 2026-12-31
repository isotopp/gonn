# gonn future work

This is the one list of work that is not done. It replaces `developer/improvement-plan.md` and the future-work list of the first epic (both last at `ba87992`), sorted with the operator on 2026-12-16. Finished epics are in `developer/done/`, each with its reviews, reports and measurements.

## Next

### Reviews of security, structure and tests

High priority (operator, 2026-12-30). Three reviews of the whole code, not of one branch. The last ones of [security](done/2026-12-13-security-review/security-review.md) and [tests](done/2026-12-13-test-review/test-review.md) are from 2026-12-13, before the reader interface, the newsreader, the article store, signed control messages and legacy feeds. Each gives ranked findings with file and line, and the operator picks from them, as under [Decisions](#decisions).

- **Security review.** What an outsider, a reader, a peer and a stolen session can reach: the web port with all that it serves from strangers, NNTP, control messages and their signatures, legacy feeds, stored secrets, and what the log gives away. It also checks that the fixes of the first review still hold.
- **Refactoring review.** Where the structure makes changes hard: duplicated logic, shallow or tangled packages, code that nobody uses. It proposes no change of behaviour. The [last one](done/2026-12-11-package-split/refactoring-review.md) led to the package split.
- **Test review.** Behaviour without a test, tests that say the same twice or test the implementation, flaky tests, and the run time. The suite must not get slower.

Proposed order: security first, since `v0.7.0` is in use; then refactoring, once the epics in progress are merged; tests last, since a refactoring moves them.

### Passwords and a second factor in the web

High priority (operator, 2026-12-30). Peers, readers and admins change their own password in their web app, and can switch on a second factor with one-time codes (TOTP). It builds on the accounts of the [web admin interface](done/2026-12-30-web-admin/user-stories.md), and replaces "no second factor" in its plan.

What holds in any case:

- A change of the password or the second factor asks for the present password, and for a code if the factor is on. It ends all other sessions of the account.
- A code works once, and wrong codes count as failed logins.
- The secret of a second factor cannot be hashed, unlike a password. It is in a private file, and never in a log, an answer after the setup, or the audit log.
- Who loses the device has recovery codes, and otherwise the operator, who switches the factor off with a command.

Open questions:

- **Readers:** newsreaders log in over NNTP with name and password, and cannot send a code. Does a second factor protect the web only, or does NNTP then need a password of its own? Suggested: a generated one for NNTP, since the web password would otherwise still work there alone.
- **Peers:** their app sends name and password with each request and has no session. A second factor needs one. What happens to scripts that use `/peers/api/v1/` with a login that has a second factor? See [Versions of the JSON interfaces](#decisions).
- **Peers:** only the management login, or the login of the feed too? That one is in the configuration of the peer's server, and a change stops the feed until it is changed there. Suggested: only the management login.
- Can the operator demand a second factor, for example of admins with full access? Suggested: optional, with a setting that demands it.

### Audit log

High priority (operator, 2026-12-30). A lasting record of logins, logouts, changes of passwords and second factors, and of each change an admin makes in the web, with the old and the new setting.

The web admin interface has a [journal](../docs/handbook/20-admin-interface.md#the-journal) with who changed what, by command or in the browser. This extends it and builds no second one. Missing there:

- the old and the new value. For a secret, only that it changed;
- logins and logouts of admins (logins are in the log already), readers and peers in the web, with the address, and failed ones;
- changes that readers and peers make to their own accounts and subscriptions.

Open questions:

- Do logins over NNTP count? Newsreaders and feeds connect all the time. Suggested: no; failed ones are in the log already.
- How long are entries kept? Logins need a limit of their own, or a flood of failed ones pushes out the changes. Addresses of readers are personal data (see the review of privacy and retention below). Suggested: 90 days for logins.

### Web newsreader

A newsreader in the browser with the flow of nn, served by gonn. The [research](done/2026-12-16-web-newsreader/research.md) is done (2026-12-16). The app talks to its own gonn over a JSON interface, and gonn keeps each user's data in a SQLite file of their own; the [proposal](done/2026-12-16-web-newsreader/interface-proposal.md) has the details. What gonn needs for it is in [`gonn-demands.md`](done/2026-12-16-web-newsreader/gonn-demands.md), G-01 to G-14, for later sessions. The work is two epics, the [reader interface](done/2026-12-16-reader-interface/user-stories.md) in gonn and the [web newsreader](done/2026-12-16-web-newsreader/user-stories.md); the [plan](done/2026-12-16-web-newsreader/plan.md) has the order. The newsreader is built (2026-12-17, [US-01 to US-15](done/2026-12-16-web-newsreader/tickets.md)). Open are the operator's fine tuning after some use, a check in Firefox, Safari, on phones and with a screen reader, and the gaps in the interface that the [reports](done/2026-12-16-web-newsreader/reports/) name.

**The older articles of a thread as a tree** (operator, 2026-12-30). `o` in an article lists the older articles of its thread one below the other, with much space between them. In a long thread you cannot see who answers whom, nor where you are. Wanted:

- a tree by `References`, with the article you read in its place and marked, for example in bold;
- the unread articles too, marked as unread, since the tree would have gaps without them;
- denser lines, so that a long thread fits on a screen;
- `[+]` and `[-]` where the thread branches, to fold and unfold what is below.

The interface needs no change for it: the menu, from which the list is made today, has the articles in the order of the tree, with their `depth`. The app does not show the depth, and leaves out the present article and those still unread (`loadOlder` in `web/readers/src/logic/app.ts`).

### Web admin interface: what was left

The four epics are [done](done/2026-12-30-web-admin/plan.md). Small things that were found and left, with the reasons in their reviews:

- Text that is not saved is lost when you leave a page.
- A port cannot pass from one service to another in one reload.
- A flood on the page of the spam filter leads to all hits of its check, not to its own.
- Nobody has tried it with VoiceOver, in Safari itself, or on a real phone. The demo guides say what to look at.

### Accessible pages that work on phones

All pages gonn serves (welcome page, handbooks, the peers' app, the newsreader) have ARIA labels where they apply and work on a phone (operator, 2026-12-17). The stories of the handbooks, the welcome page and the newsreader ask for phones and screen readers already. What no story covers is the peers' app. For all of them:

- Use the HTML element that says what it is, and an ARIA label only where no visible text names a thing: several `nav` on one page, buttons with only an icon, tables that scroll.
- Check each page at the width of a phone and with a screen reader.

## Later

Small, kept on the list without a date:

- **Mutation testing** with [Gremlins](https://github.com/go-gremlins/gremlins). Run it once on `internal/peerflow` (installed with `go install`, not vendored; `GOFLAGS=-mod=vendor`; package tests only, never `tests/`), record the score and the run time, then decide on a `make mutate PKG=...` target.
- **A flaky daemon test.** `TestOverwritesInARetiredMemberRaiseRingHorizon/wrap_sweep` failed once in five runs on 2026-12-16: the daemon found `default.cycbuff` still locked just after the test had closed it. Probably another test running in parallel started a process at that moment, which inherits the lock until it runs its program; `ringFixture.sweep` opens the buffers inside the test process.
- **Read the body only after the peer has asked for it.** On a relaying site, delivery is the next limit. With one peer on a Linux server, gonn accepted 48,684 articles/s and the peer had all of them at 35,781 articles/s ([T-07](done/2026-12-17-append-queue/reports/T-07.md)). Today gonn reads each article from its buffer before it offers it. A peer with another feed refuses many offers, so these reads are wasted. Measure first how much of the time they take.
- **Legacy feeds, what was not tried.** They were tested with INN 2.8.0 (prerelease) over IPv4 ([T-05](done/2026-12-29-legacy-feeds/reports/T-05.md)). Not tried: IPv6 between two hosts, port 119 itself on both sides, and INN 2.6 and 2.7.
- **Mutual TLS for peers:** a client certificate per peer, as a stronger identity than a login where addresses say nothing (cloud hosting). One possible way: export a public peer identity, import it under a configured peer name, and support rotation and revocation, with private keys staying local.
- **`go install`** ([issue 3](https://github.com/isotopp/gonn/issues/3), 2026-12-30). It fails, since `go.mod` calls the module `gonn`; the documented way is `make build` in a checkout. A trial with the module renamed to `github.com/isotopp/gonn` could be installed with `go install github.com/isotopp/gonn/cmd/gonn@latest`, and ran. What it takes:
  - the new name in `go.mod`, in the imports of about 665 Go files, and in the strings of a few tests. This conflicts with every open branch, so do it when few are open;
  - `gonn version` takes the version from the build info if the Makefile has set none. Else it says `devel`;
  - the command in [chapter 3](../docs/handbook/03-installing.md#build-the-executable), and a release, since `v0.10.0` stays as it is.

- **Unknown groups, what is left** ([epic](done/2026-12-29-unknown-groups/user-stories.md), 2026-12-29). None of it is urgent:
  - A `newgroup` keeps its place in a full review list if its hierarchy comes to be carried later ([T-05](done/2026-12-29-unknown-groups/reports/T-05.md#not-covered)).
  - A test for a metadata write that fails after the group file or the junk list was saved ([T-06](done/2026-12-29-unknown-groups/reports/T-06.md#not-covered)).
  - The exclusions for peers are tested against a model of the rules of INN, not against a real INN ([T-04](done/2026-12-29-unknown-groups/reports/T-04.md)).
  - Writing `groups.yaml` holds the groups lock, and so the filing of articles: about 0.5 s with 50,000 groups. `group add` always did ([review](done/2026-12-29-unknown-groups/code-review.md)).
  - `gonn stats` and `/metrics` wait for a `reload` that runs. They did before.

## Backlog

Larger, each an epic or more:

- **Spam filter, stage 2** (operator, 2026-12-30). [Stage 1](done/2026-12-29-spam-filter/user-stories.md) comes first, and its reports show what is worth doing:
  - a limit for floods of `Supersedes`. One with a valid cancel lock does not count. If the replaced article is not here, gonn puts its Message-ID into history, as INN does, and does not count the replacement;
  - a counter for the same linked domain from many senders in many groups, which only reports;
  - new limits for the counters, from what was reported.
- **Spam filter, stage 3** (operator, 2026-12-30), if spam still gets through:
  - texts that are similar but not equal, for floods that change their text each time. It only reports;
  - NoCeM: signed lists of spam by others. Trust is set for each issuer and hierarchy, and nobody is trusted by default. Articles on a list that are stored already have to go, and those not here yet go into history. The [findings](done/2026-12-29-spam-filter/findings.md#nocem) have the issuers that were active in December 2026.
- **Metrics for each peer that feeds us** (operator, 2026-12-30). gonn counts for each peer what it sends to it, but what comes in only for the whole site. Count the articles accepted, refused, rejected and deferred, the bytes and the reply times by peer, in `/metrics`, `gonn stats` and `gonn peer status`. The operator then sees which peer is worth having, and [the statistics for peers](done/2026-12-30-web-admin/user-stories.md#us-09-peers-see-how-their-feed-does) show a peer its own numbers in place of the site's. This is work on the path of every article, so it needs the load check. Questions: which peer counts for an article that several offer; and how many series that makes on a site with many peers.
- **PGP support.** Probably two epics, on one vendored OpenPGP library:
  - sign the articles readers post here. What is signed is the body as gonn writes it: with the user's signature below `-- `, folded and encoded. Injection then changes only the header. A cleartext signature would turn `-- ` into `- -- ` and leave blanks at the end of lines unprotected, so take PGP/MIME or a signature in the header;
  - verify signed articles in general, optional; PGP Moose signatures on approved articles may belong here.

  The signatures of control messages are checked since 2026-12-29, and since 2026-12-30 by gonn itself, in `internal/pgpcontrol`: RSA and DSA signatures in the old formats, without encryption or signing. Questions: where the keys of other signers come from and who trusts them; which signature formats are in use; whether that package grows or a library takes over.
- **Review: failure and operations.** Disk full, a corrupt SQLite file, and restore: does the code do what the handbook says?
- **Review: privacy and retention.** What logs, reader accounts and posting identities keep, and for how long.
- **Registration of readers.** Nobody reads without an account (2026-12-16), but people could create one themselves in the web app. Questions: who may, how an operator approves or limits it, and how to keep out abuse.
- **Bulk reader creation.** The handbook shows a shell loop.
- **Operator cancel:** a command to withdraw a reader's post without acting as the account.
- **Grafana dashboard.** The handbook suggests a layout.

## When the need arises

The operator went through the unsorted list on 2026-12-29. These wait for somebody who needs them:

- **Subscription coverage explorer.** The peers' app shows the groups that a subscription gives. It does not say why a group is not among them.
- **A tool for moderators.**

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
- No list of addresses that restricts peers with a login: rejected in the security review (2026-12-14). The rejection of peers known by address alone was reversed for [legacy feeds](done/2026-12-29-legacy-feeds/adr/0001-legacy-feeds-without-tls.md) (2026-12-29).
- **No full-text search** (the operator, 2026-12-29). A search covers subject and author, in the web newsreader over all groups and with `XPAT` over one, and not the text of articles. The [stories](done/2026-12-29-header-search/user-stories.md) of the header search have the decision and US-01 to US-03 what it covers. This closes demand [G-07](done/2026-12-16-web-newsreader/gonn-demands.md#g-07--full-text-search). The draft `SEARCH` command for NNTP is out too, since no current client was found to use it.
- **No index for the header search** (2026-12-29). Brute force over a compact file of subjects and authors is fast enough: 5 million made-up rows in the file cache take 34 ms if nothing is found ([numbers](done/2026-12-29-header-search/reports/T-02.md#evidence)). Threads have no index either.
- **A reply to an article that is missing here is not always found** in a whole thread. The header file has only the hash of the parent, so gonn finds such a reply only if the article asked for, or one above it, names the missing one (2026-12-29, [T-05](done/2026-12-29-header-search/reports/T-05.md#known-limits)).
- Dropped on 2026-12-29:
  - Expiry of active buffers by age, and `Expires`: the buffers limit the disk space, and old articles do no harm.
  - External identity providers: a site of this size does not need them.
  - Replicated article storage: a second gonn as a peer has a second copy.
  - Exact lookup of long headers: the header search finds articles by subject and author.
  - A load test on another disk than that of `/tmp`.
