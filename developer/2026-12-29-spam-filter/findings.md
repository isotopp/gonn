# Spam filter: findings

Status: research of 2026-12-29, set aside by the operator for later. There are no stories yet. What gonn's filter does is still to be decided.

**Decided by the operator (2026-12-29):** gonn gets a filter of its own, written in Go and built in. It does not run Cleanfeed or another filter program.

**Own readers have their limits already (operator, 2026-12-29):** `articles.crosspost-limit`, `reader.posts-per-hour` and `reader.moderated-posts-per-hour`. So the checks of crossposts and of posting frequency are for articles from peers.

**`Supersedes` with a valid cancel lock does not count (operator, 2026-12-29):** if a limit for it is built, an article whose `Cancel-Key` fits the `Cancel-Lock` of the article it replaces is left out. If that article is not here, there is no lock to check. gonn then does as INN: it puts the Message-ID of the replaced article into history, so that it is refused if it comes later, and does not count the replacement.

How far to trust this: the sources were read, and nothing was run. The defaults of Cleanfeed's counters and limits were checked in its source a second time. Rows and sections marked "judgement" are opinions.

## Cleanfeed

A Perl filter that INN calls for each article. It accepts the article or rejects it with a reason.

- **History:** begun by Jeremy Nixon in 1997, after an earlier filter against repeated articles; then Marco d'Itri; then [Steve Crook](https://github.com/crooks/cleanfeed), last changed in March 2020.
- **Today:** [cleanfeed-ng](https://github.com/infybofh/cleanfeed-ng), stable since October 2026. [INN's documentation](https://github.com/InterNetNews/inn/blob/main/doc/pod/hook-perl.pod) names it as the successor. A [fork](https://github.com/go-while/cleanfeed-ng) of December 2026 collects fixes, one of them for a crafted article that kept a regular expression busy for 16.7 s.
- **In INN:** the filter gets the known headers, the body and the number of lines, after the check for duplicates and before that of the groups. A rejected article is refused to the peer, and its Message-ID is remembered.

### Counters for repeated articles

The core. An article is rejected when the count for its key is above the limit.

| Counter | Key | Limit | Counts up to | Interval |
|---|---|---|---|---|
| MD5 | body, normalised | 5 | 85 | 7200 s |
| PHL | posting host and number of lines | 20 | 80 | 3600 s |
| PHN | posting host and sorted groups | 150 | 200 | 1800 s |
| FSL | `Sender` or `From`, `Subject`, number of lines | 20 | 40 | 1800 s |
| PHR | posting host, only in groups set by the operator | 10 | 80 | 3600 s |

- **Normalising the body** (under 700 lines, no binary): lower case; without lines that are one word of 7 to 70 characters, unless they begin with `http`; without quoted lines; without the last line if there are more than 5; then only a–z and 0–9. Bodies of 2,000 lines or more are not hashed.
- FSL leaves out digits at the end of the subject.
- **Fading:** every 900 s a count falls by one if its key was quiet for `interval × (1 − (count / (highest + 1))²)`. So a high count fades sooner step by step, but rejected copies count too, and a running flood stays blocked.
- **Gap:** articles with `References` skip the check of the body by default.
- **Restart:** the counts are lost, unless a file is set for them. Even then they are not saved at an ordinary stop.

### Other checks

| Check | Default |
|---|---|
| Crossposts | At most 14 groups, 6 in groups for tests, jobs and sales. They count `Followup-To` instead if there is one, so an article in 30 groups with one follow-up group passes |
| Binaries | yEnc, uuencode, or more than 150 lines of base64, outside groups that allow them |
| HTML | Articles in HTML, multipart with HTML, and images in HTML are rejected |
| Score | Words, telephone numbers, forms of URLs, patterns for headers; above 7 is rejected. `References` and moderated groups lower it |
| Lists of the operator | Patterns for sender, subject, body, URL, host and `Path` |
| `Supersedes` | 6 for each host; more in moderated and FAQ groups |
| Control messages | Known patterns of forged cancels; `newgroup` and `rmgroup` without `Approved`; old commands such as `sendsys` |

There is no special detector for floods, only the counters.

### Known errors in judgement

- PHN hits busy groups.
- Without a posting host, the older version counts a whole server as one author.
- PGP/MIME signatures were taken for binaries (corrected in the fork).

## Other solutions

| Solution | Acts on | Decides by | Licence | State |
|---|---|---|---|---|
| [PyClean](https://github.com/crooks/pyclean) | the feed | similar counters, lists of patterns | GPLv3 | quiet |
| [Diablo](https://github.com/jrehmer/diablo-nntp), built in | the feed | repeated body; posts of a host; each with the number of lines | BSD style, with extra clauses | maintained |
| [Postfilter-NG](https://github.com/infybofh/postfilter-ng) | posts of own readers | limits, blocklists in the DNS, MIME rules | BSD style | maintained, tied to INN |
| [SpamAssassin](https://spamassassin.apache.org/) | what it is given | rules, statistics | Apache 2.0 | maintained |
| [rspamd](https://github.com/rspamd/rspamd) | what it is given | rules, statistics, similar text | Apache 2.0 | maintained |
| NoCeM ([perl-nocem](https://www.eyrie.org/~eagle/software/inn/docs/perl-nocem.html)) | stored articles | signed lists of others | open format | few issuers |

- **Diablo's filter** is off by default. Its sample setting allows 6 equal bodies and 16 posts of a host. It has 65,536 fixed places, counts fall by one a minute, and entries end after an hour.
- They do three different jobs: a filter on the feed, lists of others afterwards, and a check on the site's own readers.

### NoCeM

Somebody who finds spam posts a signed list of Message-IDs in `news.lists.filters`. Sites that trust the issuer remove these articles.

Seen on one server from 28 November to 29 December 2026: pasdenom.info daily, about 2,060 articles; eternal-september.org, about 8,100 articles, all misplaced binaries. Nothing from chmurka.net, usenet.ovh and others that lists still name. That is one server's view, and no proof that they stopped.

- The [monthly FAQ](https://csiph.com/group/news.admin.net-abuse.usenet/a/faqbot-fr.46357.8314473958@usenet.ovh) warns of errors by pasdenom.
- In a study of an archive, the notices of Eternal September for `de.*` were mostly wrong (31 of 536 in the sample were spam), but good elsewhere. So trust would have to be set for each issuer and hierarchy.

## Spam today

- Google Groups [left Usenet on 22 February 2024](https://support.google.com/groups/answer/11036538?hl=en), and with it most of the spam.
- [One study](https://csiph.com/group/news.software.nntp/t/11a1hj7%2461i%241@nnrp.usenet.blueworldhosting.com) of an archive of 1.15 billion articles marked 2.0 million from Google's wave in 2023, 0.6 million in 2024, and about 140,000 for 2025 and 2026 together. Language models did much of the marking.
- One site [reported](https://csiph.com/search?q=nocem&group=news.admin.peering&sort=date_desc) 199 rejected of about 5,700 articles (September 2026).
- Cleanfeed [could not handle](http://news.chmurka.net/nocem.php) the Thai flood of 2023, says one administrator, and SpamAssassin did poorly. Fixed patterns worked.

## What gonn could take from this (judgement)

**Likely worth it, in this order:**

1. A counter for the normalised body, for follow-ups too, with a higher limit.
2. Counters for the posting host with the number of lines, and for sender, subject and number of lines. They must never count a whole server as one author.
3. A limit on crossposts that looks at `Newsgroups` and `Followup-To`.
4. Binaries in text groups.
5. Lists of the operator for sender, subject, body, URL, host and `Path`. Go's regular expressions take linear time, so an article cannot stall them as it did Cleanfeed.
6. NoCeM. The check of signatures from the signed-control-messages epic is a base for it.

**Likely not:** the score of words, signatures of old programs, and rules from the cancel wars.

**From the start:** a mode that only reports, a fixed code for each reason, and a way to look at what was rejected.

**Cost (estimates, not measured):** about 100 bytes for a key, so 10 MB for 100,000 keys; one pass over the body and one hash for an article. The tables need a fixed limit and must survive a restart.

**Licence:** ideas, keys and limits can be built anew. Copying code, patterns or lists would bring in their licences: Artistic for Cleanfeed, GPL for PyClean and perl-nocem.

## To be decided

- Which checks gonn gets, and with which limits.
- Whether the filter rejects from the start, or only reports until the operator switches it on.
- What happens to a rejected article: gone as today, or kept for a while to look at.
- Whether posts of the site's own readers go through the checks of content, such as repeated bodies and binaries.
- Whether NoCeM belongs to this epic, and whose lists gonn trusts by default, if any.
- Whether spam counts for the proposals of the unknown-groups epic (branch `epic/unknown-groups`), or is filtered before.

## Not known

- How much spam reaches this site. A mode that only reports would tell.
- How often Cleanfeed is right or wrong: no independent measurement was found.
- How many sites run which filter.
