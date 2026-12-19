# Reader interface in gonn

Approved by the operator on 2026-12-16.

## Problem statement

The [web newsreader](../2026-12-16-web-newsreader/user-stories.md) runs in the browser, which cannot speak NNTP, and it must find a user's read articles again on every device, which NNTP does not offer. gonn has neither an interface for it nor a place for a user's data. Its one web listener gives `/` to the peers' app.

This epic gives gonn what the newsreader needs: a JSON interface for reading and posting, a database for each user, decoded articles, and a path for each web app. At its end, a whole visit to the news works with `curl`. The app itself is the other epic.

Sources: the [demands G-01 to G-14](../2026-12-16-web-newsreader/gonn-demands.md), the [interface proposal](../2026-12-16-web-newsreader/interface-proposal.md) with the calls and the tables, the operator's decisions of 2026-12-16 ([list](../2026-12-16-web-newsreader/research.md#decided)). [Glossary](../../done/2026-11-29-gonn/GLOSSARY.md), and the [words of the newsreader](../2026-12-16-web-newsreader/user-stories.md#words). The [plan](../2026-12-16-web-newsreader/plan.md) says in which order the two epics run.

## Out of scope

- The newsreader app. `/readers/` serves what `web/` holds, at first a placeholder.
- Full-text search and registration of readers: epics of their own.
- Other news servers, NNTP over a WebSocket, import and export of `.newsrc`: dropped.
- A change in what NNRP or transit clients see.
- A store for overview lines in the ingest path. US-14 finds out whether one is needed.
- Migration of existing sites. There is no installed base.

## Definition of done

A story is done when its criteria hold, shown through a public way in: HTTPS, NNTP or the `gonn` command. Also:

- `make check` passes, and `make test-race` at the end. The epic adds at most 5 seconds to `make check`; if time and coverage conflict, the less likely case is dropped and named.
- `make load` and `make relay-load` show no loss against the baseline at the end, and before the merge of anything that touches filing.
- The layering test covers each new package. New behaviour is built test first.
- A story that changes a command, setting, path or reply changes its reference page in the same commit.

## US-01 · The reader service has its own directory

As the operator, I find everything about readers in one directory.

- The site directory has `nnrp/` (mode `0700`) with `readers.yaml`, `motd.txt` and `moderators`, and `nnrp/users/` for US-05. `paths.nnrp` moves it, like the other paths.
- All commands, `reload`, and the checks of file modes work with the new places as with the old ones. gonn does not look at the old places and does not migrate.
- The site directory reference, the handbook and the backup chapter name the new places.

**Completion evidence.** The existing tests for accounts, message of the day and moderators pass with the new paths. A daemon test with `paths.nnrp` outside the site directory.

## US-02 · Each web app has its own path

As the operator, I can offer peers and readers a web app each, on one address.

- The listener serves `/peers/` and `/readers/`, each with its assets and its interface below it, and `/` with a page that offers what is switched on ([paths](../2026-12-16-web-newsreader/interface-proposal.md#paths)). `/metrics` stays.
- The subscription API is at `/peers/api/v1/{peer}/subscription`, otherwise unchanged. The old paths answer `404`.
- The settings are `web.enabled`, `web.address` and `web.login-wait` in place of `management.*`, and `web.peers` and `web.readers` switch each app. An app that is off answers `404` for its page and its interface.
- `web/` holds both apps, built and embedded separately. `make web` and `make web-test` cover both.
- Both apps keep the strict content security policy: no inline scripts or styles, nothing from other addresses.

**Completion evidence.** Package tests for each switch and path. The peers' app saves a subscription at its new place in a browser. No document names an old path or setting.

## US-03 · One set of rules for NNRP and the web

As the operator, I set a reader's rights once, and they hold for a newsreader and for the browser alike.

- Accounts, login, group access, reading an article and posting are in one package that both services use. No access rule exists twice.
- NNRP does not change: the same replies, limits and logs.
- `reader.enabled` switches NNRP and `web.readers` the web interface; an account works for the one that is on.

**Completion evidence.** The existing NNTP, daemon and conformance tests pass without a change in what they expect. The layering test has the new package.

## US-04 · Articles are decoded

As a reader, I get readable text, whatever character set and encoding the poster used.

- An article becomes decoded headers and a list of parts: text, quotation with its level, signature, attachment with name, type and size. The [list of what is decoded](../2026-12-16-web-newsreader/research.md#mime) is in the research.
- All text is valid UTF-8. Without a declared character set, 8-bit text is read as UTF-8, else as Windows-1252, or as the set the request names.
- HTML alone becomes plain text. No markup is passed on.
- A broken or hostile article gives what can be read and never an error. Depth, number of parts and size of the result are limited.
- yEnc, uuencode and `message/partial` are not decoded; they appear as text.
- `golang.org/x/text` is vendored for the character sets.

**Completion evidence.** A collection of articles with the expected result, kept in the repository: each encoding, several character sets, nested and broken MIME, flowed text. A fuzz test without a crash.

## US-05 · A database for each user

As a reader, I find my data on every device, and other readers do not slow me down.

- Each account has one SQLite file, `nnrp/users/<account-id>.sqlite`, with the [tables of the proposal](../2026-12-16-web-newsreader/interface-proposal.md#the-tables), created at the first web login.
- Only the daemon opens it, at the first request, and closes it after ten idle minutes. The number of open files has a limit; beyond it the longest unused one is closed.
- Two users never wait for each other's database. Filing articles never waits for any of them, and they are not in the sync round.
- `gonn reader remove` deletes the file. A new account with the same name starts empty. `disable` and `rotate` keep the data.
- The app's settings, such as the name for posts or "passed over becomes read", are kept there. One call reads and one changes them; gonn checks only their size and the few it uses itself.
- A damaged file affects only its user, who gets an error; gonn logs the file and serves the others.

**Completion evidence.** Package tests for opening, closing, the limit and a damaged file. A test that holds one user's database locked while another marks articles. A daemon test for `remove` and a new account of the same name.

## US-06 · Log in once

As a reader, I type my password once and stay logged in.

- `POST /readers/api/v1/session` logs in with a reader account and sets a cookie (`HttpOnly`, `Secure`, `SameSite=Strict`, `Path=/readers/`). The user's database keeps only a hash of its secret.
- A session survives a restart of gonn. It ends on logout, after 30 days without use, and with the next request after the account is disabled, removed or gets a new password.
- Failed logins count in the existing guard, together with NNTP and the peers' logins, with the same delays and lockouts. The reply does not tell an unknown user from a wrong password.
- A request that would change something and comes from another site is refused.
- The browser's address counts for the guard and appears in posts. Behind a reverse proxy gonn takes it from `X-Forwarded-For`, but only from proxies listed in `web.trusted-proxies`, which is empty by default.
- `GET session` gives the user name, the post identity and the message of the day.

**Completion evidence.** Package tests for each way a session ends, requests from other sites, and forged proxy headers. A daemon test over a restart.

## US-07 · Groups and subscriptions

As a reader, I see my groups in my order, with the number of unread articles.

- I can list all groups I may see, with descriptions and whether I can post, and set which ones I subscribe to and in which order.
- My subscriptions come with the number of unread articles. The number may be too high by articles that are gone, as nn's was, but is never zero when something is unread.
- A group I may no longer see disappears from all answers. If I get the right back, my read articles are still known.

**Completion evidence.** Package tests for order, counts with gaps and a change of the account's patterns. No answer names a hidden group.

## US-08 · The menu of a group

As a reader, I get all unread threads of a group in one answer, so that I can choose without waiting.

- The answer has the threads with subject, and for each unread article number, author, date, lines and depth, and the state of the thread ([form](../2026-12-16-web-newsreader/interface-proposal.md#the-menu)).
- Threads follow `References`, also when the first article of the thread is gone or already read. Articles without usable references join by subject, as in RFC 5256.
- Threads come in the order of their oldest unread article. The same articles always give the same order.
- `through` says up to which number the answer goes. Articles that arrive later are in none of its parts.
- The answer has at most the newest 5,000 articles and says how many older ones there are. The request can ask for fewer, for articles since a time, or include read ones.
- Asking changes nothing.

**Completion evidence.** Package tests for threads: lost parents, changed subjects, equal subjects of different threads, crossposts, encoded subjects. Articles that arrive between two calls.

## US-09 · Read an article

As a reader, I get an article ready to show, with its attachments.

- One call gives the decoded article of US-04, with the groups I may see, the number of the article it answers, if that is here, and whether it is my own and can be cancelled. Others give an attachment, or the raw article.
- An attachment goes out as a download with `nosniff`, whatever type it claims. Only PNG, JPEG, GIF and WebP can be asked for as an image to show.
- An article that expired or was cancelled gives `404` and not an error of the server.
- An article only in hidden groups is not found by any call.

**Completion evidence.** Package tests for access, attachments that claim to be HTML or SVG, and an article that disappears.

## US-10 · Mark articles

As a reader, I finish with many articles in one step, and it holds on all my devices.

- One call marks articles of a group read, unread, selected or later, as lists and ranges ([form](../2026-12-16-web-newsreader/interface-proposal.md#marks)). It applies as a whole or not at all.
- Sending it twice does no harm. Ranges that meet are joined.
- An article that becomes read loses *selected* and *later*. Marking one *later* or *selected* makes it unread.
- A crosspost gets the read mark in all its groups that the account may see.
- Ranges beyond the group's highest number are cut off there, so nothing is read before it arrived.
- One call lists all articles kept for later, over all groups.
- Marks of articles that are gone are cleaned up without an action of the user.

**Completion evidence.** Package tests for joining, splitting and repeating, for crossposts, and for two devices at once. A property test compares the ranges with a plain set of numbers.

## US-11 · Rules

As a reader, I have threads and authors selected or hidden for me.

- A rule selects or hides, by thread, subject or author, in groups given by a pattern, until a date or for ever. I can list, add, change and delete rules.
- The menu applies them. It names the rule for each thread it selected, and gives the number of hidden threads, and the threads themselves on request. It has the numbers of the hidden articles, so that finishing the group marks them read too.
- Selecting beats hiding. Replies to my own articles are selected without a rule, except those of an author I have hidden (changed on 2026-12-17, [D-38](decisions.md)).
- A rule for a thread holds for articles that arrive later. An expired rule has no effect and is deleted after some time.
- The number of rules has a limit, so that a menu stays fast.

**Completion evidence.** Package tests for each kind, for both effects on one article, for expiry with a test clock, and for encoded names and subjects.

## US-12 · Post and cancel

As a reader, I can take part from the browser under the same rules as with a newsreader.

- A call posts an article or a follow-up from its text, subject, groups and the article it answers. gonn writes the headers: `References`, MIME in UTF-8 with lines that other newsreaders can show, and encoded words.
- The checks, limits, moderation and owner's rights are those of NNRP. A refusal has the reason in the same words. A post to a moderator is answered as such.
- `Followup-To` of the answered article is followed, and the user sees it before posting.
- The name and address for `From` are in the user's settings. Without them posting is refused with that reason.
- I can cancel my own article.
- A post that was sent twice because the connection broke appears once.

**Completion evidence.** Package tests that read the stored article back with the decoder of US-04. A daemon test: a post from the web reaches an NNRP reader and a peer, and can be cancelled.

## US-13 · The web interface has limits

As the operator, I can open the web interface without one user or client slowing the site down.

- Limits on requests at once, for a user and for the site, and on the size of a request. Beyond them the answer is `429` or `503`, at once.
- A slow or broken client does not hold a lock or a database open.
- Metrics and `gonn stats` show requests, refusals, time for a menu, sessions, and open databases. No label names a user or a group.

**Completion evidence.** Package tests for each limit. `make load` against the baseline while 50 simulated users read and mark; the numbers go into the epic.

## US-14 · The menu is fast

As a reader, I do not wait for a menu, also in a busy group.

- A menu of 1,000 unread articles takes at most 100 ms on the development machine, and one of 5,000 at most 500 ms.
- If decoded overview rows of recently used groups have to be kept in memory for that, all users share them, their size has a limit, and cancelled articles leave them at once.
- The same is measured with a cold file cache. The operator then decides whether an overview store is worth an epic.

**Completion evidence.** An opt-in measurement in the repository, like the one for `NEWNEWS`, and its numbers in the epic.

## US-15 · The documentation covers it

As the operator, I find out how to offer the newsreader, and what that means.

- The handbook covers the paths and switches, a reverse proxy, the users' databases in the backup, and what to do with a damaged one.
- It says that the operator can see what people read, and the handout for readers says so too.
- A reference page lists every call, its errors and an example. The examples are the ones the tests use, so the page, gonn and the app cannot drift apart.

**Completion evidence.** The demo follows the handbook on a fresh site and goes through a whole visit with `curl`.

## Demands and stories

| Demand | Story |
|---|---|
| G-01 Serve the app, G-14 Paths | US-02 |
| G-03 Login | US-06 |
| G-05 User databases | US-05, US-10 |
| G-08 Limits | US-13 |
| G-09 Overview speed | US-14 |
| G-10 Reader core | US-03 |
| G-11 Interface | US-07 to US-12 |
| G-12 MIME | US-04 |
| G-13 Directory | US-01 |

## Questions answered

The proposals below were approved with the stories.

1. **Names of the settings:** `web.*` in place of `management.*`? *Decided: yes.* The listener is no longer only for managing feeds, and nobody has to change anything.
2. **How long a session lasts:** *decided: 30 days without use.* A phone that is used weekly then never asks.
3. **At most 5,000 articles in a menu:** *decided: yes.* Nobody chooses from more. Older ones can be marked read in one step.
4. **Reverse proxies:** is `web.trusted-proxies` needed now? *Decided: yes.* Without it, the login guard sees one address for all users behind a proxy and would lock all of them out.
5. **The times in US-14** are estimates from one measurement of `OVER` (35 ms for 1,000 articles). *Decided: keep them as the target and correct them after the first measurement.*

## Notes

- **US-03 comes early.** It moves code that everything later builds on. US-01 touches the same files, so the two run one after the other.
- **US-04 stands alone** and can be built at any time.
- **One origin for both apps** was decided knowingly. It makes US-04 (no markup) and US-02 (content security policy) safety matters, not matters of looks.
- **Size.** This is about as large as the first epic's reader stage. After US-10 there is a natural stop: reading works, and the app can start on it.
