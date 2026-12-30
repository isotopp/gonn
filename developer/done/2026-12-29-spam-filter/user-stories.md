# Spam filter, stage 1: user stories

Status: approved by the operator on 2026-12-30. The tickets are approved in advance.

## Problem statement

gonn takes every well-formed article for a carried group, stores it and passes it on. If a peer sends spam, the operator cannot stop it, and does not even learn how much there is.

gonn should find repeated and unwanted articles by itself, show the operator what it found and why, and drop them once the operator trusts it to. The research is in [findings.md](findings.md).

## Decided with the operator

- gonn has a filter of its own, written in Go and built in (2026-12-29).
- Every check begins in `report`: gonn says what it would drop, and drops nothing (2026-12-30).
- **Peers are not told.** A dropped article gets the reply of an accepted one, `235` or `239`, and its Message-ID goes into history (2026-12-30).
- gonn keeps a copy of a dropped article for a while, to look at. As with `junk`, articles are never moved: a copy does not come back into its groups (2026-12-30).
- Posts of our own readers are checked too, for repeated bodies, binaries and the operator's rules (2026-12-30). Rates and crossposts have limits for them already: `reader.posts-per-hour` and `articles.crosspost-limit`.
- NoCeM comes in stage 3, and no issuer is trusted by default (2026-12-30).
- Stage 2 and stage 3 stay on the [backlog](../../future-work.md) (2026-12-30).
- The filter reports on an existing site right after the upgrade (2026-12-30).
- An `accept` rule also helps our own readers, so that a bot that posts the same text each day can be let through (2026-12-30).
- Rules apply to moderated groups like all checks, but a setting exempts moderated groups from all spam filtering, and it is on by default (2026-12-30).

## Out of scope

- **Stage 2:** floods of `Supersedes`, repeated links to one domain, and new limits from what stage 1 shows.
- **Stage 3:** texts that are similar but not equal, and NoCeM.
- Scores of words, statistical filters, language models, and blocking HTML.
- Taking back copies that were accepted before a counter reached its limit.
- A web page or a JSON interface for the filter.
- The other reasons to reject an article. They keep `437` and `439`.

## US-01: Repeated articles are found

As an operator, I want gonn to notice when the same thing comes again and again, so that a flood stops after a few articles.

| Check | Counts articles with the same | More than | Quiet for |
|---|---|---|---|
| `body` | text | 5, or 10 if they are follow-ups | 2 h |
| `sender` | sender, subject and number of lines | 20 | 30 min |
| `host` | posting host and number of lines | 20 | 1 h |

- **The count falls only when things are quiet.** Dropped articles count too, so a flood that runs stays blocked.
- **The text** is compared after decoding, without case, spaces, punctuation and quoted lines. Letters of all scripts count. A text that is too short to tell, such as "Thanks", is not counted.
- **A subject** is compared without digits at its end.
- **The posting host** is what the injecting site says about the author: the account if it names one, or else the host. The same name at two sites is two authors. If a site says nothing, `host` does not count: a whole server is never one author.
- **`sender` and `host` go by the date of the article**, `body` by its arrival. So a peer that delivers a backlog of many days does not look like a flood.
- An article counts once, however many peers offer it, and also if it was deferred and comes again.
- **Not counted:** control messages.
- The tables have a fixed limit, since a flood can invent any number of keys. They survive a restart; a crash loses only the last counts. gonn keeps no addresses in them, only hashes made with a key of the site.

Evidence: for each counter a flood, and ordinary traffic that must pass; bodies in Thai, Cyrillic, base64 and quoted-printable; a backlog of 30 days from one busy server; a flood of invented keys; a restart.

## US-02: Articles in the wrong form are found

As an operator, I want to keep binaries and mass crossposts out of text groups.

- **`crosspost`:** an article of a peer in more than 14 groups. All groups in `Newsgroups` count, also if `Followup-To` names one.
- **`binary`:** yEnc, uuencode, or more than 150 lines of base64 that is not text. A signature (PGP or S/MIME) is no binary, and neither is text in base64.
- Groups that take binaries are left out: those with `binaries` as a part of their name, and those in a pattern of the operator. If an article also names a group that does not take them, it is a hit.

Evidence: tests for each form of binary, just below and above the limits; signed articles; text in base64; crossposts between both kinds of groups.

## US-03: The operator's own rules

As an operator, I want to name what I do not want, and to know what a rule hits before I use it.

- The rules are in a file of the site. Each has a name, a field, a pattern, an action, and if wanted groups, a comment and an end date.
- **Fields:** sender, subject, body, linked addresses, posting host, `Path`. Patterns are regular expressions that take linear time, so no article can stall gonn.
- **Actions:** `report`, `drop` and `accept`. A new rule reports. `accept` wins over all checks and other rules, but not over the checks that an article must pass today, such as its date.
- Commands add, change, remove and list rules, and show how often and when each last hit. They take effect at once.
- After an edit by hand, `gonn reload` checks the file. With an error in it, the old rules stay in force, and gonn names the rule. A command does not overwrite edits that are not loaded.
- **Trying a rule** lists the stored articles that it would have hit, changes nothing, and does not hold up the peers. It looks at the articles of the last 7 days if not told otherwise.

Evidence: a test for each field and action; a pattern that stalls other engines; a broken file; a try on articles with known hits.

## US-04: Report first, then drop

As an operator, I want to see what a check would do, and then switch it on by itself.

- Each check is `off`, `report` or `drop`. Its mode and its limits can be changed, and take effect at once. All begin in `report`.
- An article goes through all checks, so that the operator sees every reason. It is dropped if one of them says `drop`.
- **`report` changes nothing** for readers and peers. gonn never adds a header or marks an article.
- **A dropped article** of a peer gets `235` or `239`, goes into history, is not passed on, and changes nothing here, also if it is a control message. No other peer sends it again.
- **Moderated groups are exempt by default.** A setting takes them out of all checks, the rules included. An article is exempt if all carried groups that it names are moderated. If it also names an unmoderated one, it is checked, or a forged `Approved` and one moderated group would open all the others. With the setting off, articles in moderated groups are checked like any other.
- A peer can be set so that its articles are only reported, whatever the checks say.
- Control messages with a good signature are never dropped.
- The filter comes before `junk`: a dropped article does not count for the proposals of unknown groups.
- If the filter fails, the article is accepted, and gonn counts the failure and logs it.

Evidence: session tests for `IHAVE` and `TAKETHIS`, in which the peer cannot tell a dropped article from an accepted one by the reply; a test that two peers with the same article cause one drop; a test for a failure.

## US-05: Our own readers' posts

As an operator, I want my site not to be a source of spam.

- `body`, `binary` and the rules apply to posts of readers, by news program and in the browser, and to posts that go to a moderator, before the mail is sent. The exemption of moderated groups (US-04) holds for posts too.
- **A post that a check would drop is refused with `441` and a reason the reader understands.** Only peers are left in the dark: a reader would believe that the post is out. The reason names no rule.
- No copy is kept, since the reader still has the post. It does not go into history, so a corrected post can have the same Message-ID.
- In `report`, the post goes out, and the hit names the account.
- A refused post does not add to the count. The same text in several groups is one article if it is crossposted.

Evidence: tests with a news program's session, the web interface and a moderated group; a refused post that is corrected and sent again.

## US-06: The operator sees what was found

As an operator, I want to know what was reported or dropped and why, so that I can find errors.

- **A list of hits**, the latest first, by check, rule, peer or account: when, the Message-ID, what was done and why, with the count and the limit. The list has a fixed size and goes back 30 days at most.
- Sender and subject come from the article itself, so they are gone when it is.
- **One article:** given a Message-ID, gonn shows the article, all its hits, and whether it was dropped. This also answers a peer who asks where an article went.
- **A test:** given a file or a Message-ID, gonn says what the filter would do now, and counts nothing.
- **Dropped articles** are in the group `spam`, which gonn has by itself, like `junk`, with a buffer of 64 MiB that overwrites itself. No reader sees it unless the pattern of the account names it, nobody can post there, and it is not passed on.
- A new site gets the buffer from `gonn init`. On an existing site, gonn asks for the space when the first check is set to `drop`, and changes nothing on a no.
- If the buffer does not take a copy, the article is dropped all the same, and gonn logs it.
- All lists have `--output json`.

Evidence: a hit for each check, from the article to the list; a full buffer that leaves the others alone; a test for each way in which a reader could see `spam`.

## US-07: Metrics and the log

As an operator, I want to see a flood on my graphs, and whether the filter does its work.

- **Metrics:** hits by check and action, by peer and action, and by rule; the time the filter takes; how full the tables are, and what they had to leave out; failures.
- Dropped articles have a decision of their own, `spam`, in `gonn_articles_total`. `accepted` and `rejected` keep their meaning, although the peer gets the reply of an accepted one.
- `gonn stats` has the reported and dropped articles.
- **The log** has a line when a flood begins and one when it ends, with the check, the peer and the number. It has none for each article.

Evidence: tests for the metrics; a flood of 10,000 articles that gives a handful of log lines.

## US-08: The documentation says it

- A new chapter of the handbook goes the whole way: read the reports, find the errors, write a rule, switch a check to `drop`.
- It says plainly that nobody but the operator learns of a wrongly dropped article, and that it does not come back.
- The chapters on groups, peers, monitoring, security, upgrading and troubleshooting have their part, and the references for commands, settings, the site directory, metrics, log messages and NNTP replies are complete.
- The handbook for readers explains the two new reasons for `441`.

## Definition of done

- The criteria hold with the evidence named, and `make check` and `make web-test` pass on the merged result.
- `make load` and `make relay-load` lose at most 5 % against the start of the epic, with all checks on.
- `demo.md` takes a flood from the first article to the drop, and a rule from the try to its first hit.
- `CHANGELOG.md` has the entry.

## Notes

- **What `437` would have done:** neither reply makes a peer send the article again. gonn as the sender takes it off the queue in both cases, and only its counter differs. With `437`, the peer's operator could see that we turn articles away. Without it, we alone can know, so US-06 has to be good.
- **The first copies get through.** With a limit of 5, five copies of a flood are stored and passed on before the sixth is dropped.
- The limits are those of Cleanfeed, but for the 10 follow-ups, which is a guess. None was tried on our traffic. That is what `report` is for.
- A site that does not name the author, and a flood that changes its text each time, get past the counters. The rules are the answer until stage 3.
