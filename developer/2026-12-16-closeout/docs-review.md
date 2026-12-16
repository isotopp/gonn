# Review of the documentation

All of `docs/` was reviewed on 2026-12-16 against the finished code of this epic, for US-04, in three passes:

| Pass | What was done | Base | Report |
|---|---|---|---|
| T-06 | The reference compared with the code in both directions, with lists extracted by script and a running site | `937ced7` | [T-06](reports/T-06.md) |
| T-07 | The handbook, handouts and examples run through on three fresh sites; the log of commands is there | `fb66feb` | [T-07](reports/T-07.md) |
| T-08 | Everything read from front to back by one reader, for contradictions, repetition, missing steps, terms and language | `e1cb7be` | [T-08](reports/T-08.md) |

**Result.** 111 findings: 5 high, 40 medium, 66 low. 107 are fixed. Two cosmetic ones in gonn are only reported (7-35, 7-38), and two wait for the operator, because the fix removes or moves much text (8-41, 8-42). The [proposals](#proposals-for-the-operator) and [what was not checked](#not-checked) are at the end.

**High** means that an operator could lose data or draw a wrong conclusion about the feed, **medium** a wrong fact or missing step with a smaller effect, **low** an inexact, incomplete or unclear passage.

The first digit of a number is the ticket, the rest its number in that ticket's report, where the details are. Line numbers are those before the ticket. Files are in `docs/`: chapters by number (`13` is `handbook/13-backup-and-recovery.md`), the others by name.

## High

| # | File, line | Finding | Resolution |
|---|---|---|---|
| 6-1 | `metrics.md` 71 | `deferred` was said to count deferred offers; it stays at 0 while admission is stopped | Fixed |
| 7-1 | `07` 279 | The `checkgroups` script was said to ask before it removes groups; it never does | Fixed, with a warning |
| 7-2 | `12`, `13`, `17` | Nothing on a damaged `metadata.sqlite` | Section in 13, entries in 12 and 17 |
| 7-3 | `13` 46 | "Restore both or neither" left no way back from a damaged database | Fixed: which case is safe, which is dangerous |
| 8-1 | `13` 18, 80, 195 | Told operators to back up `metadata.sqlite` only if they back up the buffers too. Without that copy, a damaged database costs all stored articles, as the same chapter says | Fixed: always back it up |

## Medium

| # | File, line | Finding | Resolution |
|---|---|---|---|
| 6-2 | `metrics.md` 70 | `rejected` does not count articles refused while read, such as oversized ones | Fixed; see proposal 9 |
| 6-3 | `nntp-responses.md` 161 | Wrong reason for a NUL, bare CR or bare LF | Fixed |
| 6-4 | `nntp-responses.md` 162 | Too many bytes allowed in field names | Fixed |
| 6-5 | `nntp-responses.md` 84 | An idle session on a paused feed is closed without `400` | Fixed |
| 6-6 | `nntp-responses.md` 293 | Nine replies of a downstream missing | Added |
| 6-7 | `nntp-responses.md` 90, 198 | Reasons of `437` and `441` missing | Added |
| 6-8 | `site-directory.md` 101 | A key outside the site directory must be private too | Fixed |
| 6-9 | `environment.md` 3 | The runtime variables are not named like their keys | Fixed |
| 6-10 | `site-yaml.md` 301, `cli.md` 187 | A changed `paths` key makes `reload` fail | Fixed |
| 6-11 | `site-yaml.md` 3, `cli.md` 193 | `config show` leaves out optional keys that are not set | Fixed |
| 6-12 | `metrics.md` 124 | `TAKETHIS` gets `400` while admission is stopped | Fixed |
| 6-13 | `cli.md` 389 | `reader disable` ends a session at its next command, not at once | Fixed |
| 6-B1 | gonn, `storage check` | Gave up after 5 seconds, so a large database could not be checked | Bug fixed, with a test |
| 7-4 | gonn, `config show --sources` | `0s` for three durations in use at their default | Bug fixed by T-06, with a test |
| 7-5 | `09` 34 | `peer subscription show` does not print the name | Fixed |
| 7-6 | `06` 184 | No step created the metabuf `bin` | Step added |
| 7-7 | `07` 308 | Showed a question that lines from a pipe never get | Fixed |
| 7-8 | `07` 331 | Error for a wrong `moderate` line | Fixed |
| 7-9 | `08` 431 | An agreement removed while paused starts paused when added again | Text fixed; see proposal 8 |
| 7-10 | `11` 10 | `admission:` missing from the sample of `gonn stats`, and not explained | Fixed |
| 7-11 | `11` 93, 153 | `GonnDown` never fires with the HTTPS job alone | Said so |
| 7-12 | `13` 60 | The archive command failed on a site without readers or groups | Fixed |
| 7-13 | `17` 121 | When a post with an old `Date` is refused | Fixed |
| 7-14 | `05` 116 | `metadata` missing from the sections that need a restart | Fixed |
| 7-15 | gonn, expiry log line | Ended with a literal `\n` | Bug fixed, with a test |
| 7-36 | `11` 56, 130, `17` 74 | As 6-1, in the handbook | Fixed |
| 7-37 | `17` 107 | Five reasons for a refused post missing | Added |
| 7-39 | `alerts.yml` | No alert fired when admission stopped | Alert added, with a test |
| 8-2 | `docs/README.md` | Was the plan the pages were written from | Now an index by reader and by task |
| 8-3 | `handbook/README.md` 5 | Said that chapters 1 to 5 are enough before service. A site then has no groups, no peers and 1 GiB of storage | Fixed: 1 to 8, then 10, 11, 13, 15 |
| 8-4 | `01` 44, 45, 83 | gonn was said to refuse an *offer* for its group, age or size. An offer has only the Message-ID (chapter 9) | Fixed |
| 8-5 | `06` 123 | Not carrying a group was said to save the transfer; contradicts chapter 9 | Fixed |
| 8-6 | `05` 12 | Control messages waiting for review were said to be in `groups.yaml`; they are in `metadata.sqlite` (chapter 7) | Fixed |
| 8-7 | `08` 61, `15` 18 | A peer login was said to work on transit only. It also manages the subscription (chapter 9; seen on a site) | Fixed |
| 8-8 | `09` 50 | Purge before the change of the subscription: articles that arrive between the two are queued under the old one | Order changed |
| 8-9 | `13` 185, 187 | Moving a site: did not say to leave out `gonn init`, nor what to do if the user's number differs | Added |
| 8-10 | `08` 95, `09` 160, `17` 73, `alerts.yml` 43 | Articles over `articles.max-bytes` were said to count as `rejected`; contradicts 6-2 (seen on a site) | Fixed |
| 8-11 | `11` 167, `17` 77, `metrics.md` 71, `alerts.yml` 62 | "No matching storage rule" as a cause of `deferred`. gonn takes no rules without a final `*` (chapter 6) | Removed |
| 8-12 | `nntp-responses.md` 142, 150 | Refusals "logged at `DEBUG`". Debug logging cannot be turned on (chapter 11; raised by T-07) | Fixed: not logged |
| 8-13 | `14` 15 | Relay figures "with the default window" were for one connection, while the default is now 4 | Said so |

## Low

| # | File, line | Finding | Resolution |
|---|---|---|---|
| 6-14 | `management-api.md` 86 | Text of the reply to plain HTTP | Fixed |
| 6-15 | `metrics.md` 102 | `400` to a `TAKETHIS` is timed | Fixed |
| 6-16 | `metrics.md` 114 | `peer remove` ends a queue's series | Fixed |
| 6-17 | `metrics.md` 51 | Retired buffers have the sync series too | Fixed |
| 6-18 | `metrics.md` 73, 94 | Posts to moderators are neither counted as `refused` nor timed | Fixed |
| 6-19 | `metrics.md` 204 | `open connections` missing from the sample | Added |
| 6-20 | `metrics.md` 13 | A missing token gets `401` too | Added |
| 6-21 | `environment.md` 51, `site-yaml.md` 193, `glossary.md` 115 | `Injection-Date` comes before `Date` | Fixed |
| 6-22 | `nntp-responses.md` 28, 201 | Texts of `501`, and the limits of a line | Added |
| 6-23 | `nntp-responses.md` 125, 178 | `TAKETHIS` on the reader service; `412` | Added |
| 6-24 | `cli.md` 18 | Error after a crash | Added |
| 6-25 | `cli.md` 244 | `newgroup` with a MIME body that cannot be read | Added |
| 6-26 | `storage-yaml.md` 3 | `cleanup` writes the file too | Added |
| 6-27 | `site-directory.md` 42, 55, 99 | Keys of `readers.yaml`, `.cycbuff.removing`, secret files | Added |
| 6-28 | `management-api.md` 10, 91 | `management.login-wait`, text of `404` | Added |
| 6-29 | `glossary.md` 111 | What the metadata database holds | Added |
| 7-16 | `03` 172 | `admission: running` missing from the sample | Fixed |
| 7-17 | `04` 150 | The first certificate names the loopback addresses too | Fixed |
| 7-18 | `07` 93 | What a catalogue from an `active` file loses | Said so |
| 7-19 | `07` 305 | `moderate <name> true plain\|wrapped` missing | Added |
| 7-20 | `07` 320 | The batch added a group that is already carried | Fixed |
| 7-21 | `08` 198 | More lines of output than shown | Dots added |
| 7-22 | `08` 126 | `peer inbound set --path-identity` needs the login again | Said so |
| 7-23 | `08` 259 | `accepted` is in `gonn stats`, not in `peer status` | Fixed |
| 7-24 | `10` 92 | `LIST MODERATORS` missing | Added |
| 7-25 | `10` 106 | Which commands need a login | Fixed |
| 7-26 | `10` 188 | When `Injection-Date` is added | Fixed |
| 7-27 | `10` 281, `posting.md` 30 | The `240` for a moderator ends with the Message-ID | Fixed |
| 7-28 | `11` 203 | Sample of the log at start | Fixed |
| 7-29 | `11` 206 | `connection refused` is `INFO` | Fixed |
| 7-30 | `14` 77 | Sample of the load test | Replaced |
| 7-31 | `15` 34 | The certificate is `0644` | Said so |
| 7-32 | `15` 43 | A missing token file does not stop the start | Fixed |
| 7-33 | `15` 103, `getting-started.md` 47, `depeering.md` 50 | Login settings in `site.yaml`; tin without TLS; logins after `peer remove` | Fixed |
| 7-34 | `17` 19, 40 | Two error texts | Fixed |
| 7-35 | gonn, `streaming article transfer deferred` | Ends with `error=<nil>` while admission is stopped | Reported only |
| 7-38 | gonn, `config set` | Indents a comment twice after a hand edit | Reported only |
| 8-14 | `02` 12 | A "reader only" site had only an inbound feed, but an upstream that takes its posts | Fixed: the posts stay |
| 8-15 | `04` 3 | "Every service uses TLS"; the plain metrics listener does not | Fixed |
| 8-16 | `05` 14, 89, 241 | `motd.txt` missing from the table of files, and with `moderators` and the mail password from what `reload` reads | Added |
| 8-17 | `05` 15 | A `\|` in a code span broke the table row | Fixed |
| 8-18 | `05` 169, 175 | "Larger offers are refused"; only `Date` named for the age | Fixed, as 8-4 and 6-21 |
| 8-19 | `01` 91 | `gonn group` missing from the commands that change a site | Added |
| 8-20 | `06` 23 | How a file of an old release loads. History, and already in `storage-yaml.md` | Removed here |
| 8-21 | `06` 43 | Measure the volume for "a day or two"; chapter 2 says a week | A week in both |
| 8-22 | `06` 201 | The example removed a rule that the next sample still shows | Fixed |
| 8-23 | `07` 59 | *Refused* for articles that are *rejected* | Fixed |
| 8-24 | `11` 72 | Reader posts are in no `articles` line; a duplicate counts as `refused` (`metrics.md`) | Fixed |
| 8-25 | `11` 221 | One long sentence said that everything not listed is a warning | Rewritten |
| 8-26 | `13` 42, 46 | The database is "useless" without the buffers; two sentences on restoring read as "both or neither" again | Reworded |
| 8-27 | `13` 190 | "Outbound peers" verify your certificate. It is the peers that feed you | Fixed |
| 8-28 | `14` 29, 42 | Path of a report that moves; measurements told as "before" and "after" a commit | Final path; reworded |
| 8-29 | `14` 115 | Settings only as variables; chapter 5 starts with `site.yaml` | Both named |
| 8-30 | `15` 18, 57, 62, 195 | `HELP` works without TLS; an odd port in a sample; "not yet"; a cancel without target is not "discarded", since it is still relayed | Fixed |
| 8-31 | `10` 71, 317, `11` 258, `15` 218, `16` 28 | "(gap: ...)" markers for the authors | Plain sentences |
| 8-32 | `17` 93, 262 | A sentence without its subject; `go version -m` where `gonn version` does it | Fixed |
| 8-33 | `depeering.md` 28 | Queued articles are "discarded at once", although step 3 offers to wait | Fixed |
| 8-34 | `feed-subscription.md` 43 | "Selects `comp`", which `comp.*` does not | Fixed |
| 8-35 | `cli.md` 464 | Sent the reader to the gaps list for things that are not in it | Reworded |
| 8-36 | `cli.md` 3, `site-yaml.md` 125, `environment.md` 10, `glossary.md` 3 | Notes for the authors, such as which test checks the page | Moved to one sentence in the index |
| 8-37 | `environment.md` 22, 28 | "Are unchanged, so filters still match"; a "them" without a noun | Removed; reworded |
| 8-38 | `glossary.md` | Used in the pages but missing: refused, rejected and deferred, filing, posting cutoff, spool. *Management login* was listed only as "peer-management account"; "Path identity" was only this site's | Added and fixed |
| 8-39 | `handbook/README.md` 38 | Third copy of the list of all pages, beside the top-level README and the index | Replaced with a link |
| 8-40 | `scrape.yml` 2, `gonn.service` 14, top-level `README.md` 58 | "Use one of the two jobs", while chapter 11 says either or both; a path to documentation that no step installs; "the documentation plan" | Fixed; path removed |
| 8-41 | `16` 78, 83 to 140, 161; `cli.md` 444; `site-yaml.md` 315; `storage-yaml.md` 67 | Notes on upgrades from releases that no site runs | Open: proposal 2 |
| 8-42 | `06` 373, `environment.md` 103, `13` 98; `15` 85, `environment.md` 146; `06` 422, `metrics.md` 116, `17` 226; `07` 244, `cli.md` 293 | The sync round, the login limits, the admission states and the `checkgroups` script are each explained in full in two or three places. They agree today | Open: proposal 3 |

## Proposals for the operator

None of these is made. They add, remove or move much text, or change gonn.

About the pages:

1. **Add a page with the log messages** (from T-06), `reference/log-messages.md`. *Why:* US-04 asks that no log message is missing, and no page lists them. Chapter 11 has the ones to look at; about 20 of the 74 log calls are in no page at all, among them errors such as `final sync round failed`. *What it would hold:* one row for each message: level, text, its fields, what it means, and what to do, grouped by area (start and stop, transit, posting and mail, outbound, storage, control messages, logins). The debug messages stay out, since nobody can see them. Chapter 11 keeps its short table and links there. *Effort:* one small ticket of about 60 rows, with a test that compares the texts with the `slog` calls; about a quarter of an hour for an agent, plus your reading. *Otherwise:* narrow US-04 to the messages the pages quote.
2. **Remove the notes on old releases** (8-41): "Notes for particular upgrades" in chapter 16, the table of deprecated command paths, the retired keys. *Why:* there is no installed base, and the notes tell the history of the project. About 80 lines. The old command paths are still in gonn and announced to go in the next release; take them out at the same time, since a test compares the table with the commands.
3. **Give each repeated explanation one home** (8-42). *Why:* they agree today and will drift. Suggested: the handbook explains and the reference keeps the table, except the admission states, whose full table is in `metrics.md`. Roughly 60 lines go.
4. **Split the command reference.** *Why:* `cli.md` starts with 130 lines of JSON fields, and 75 lines on `checkgroups` separate the commands for groups from those for storage. Two pages, `json-output.md` and `checkgroups.md`, would leave a list of commands.
5. **Shorten the figures in chapter 14.** *Why:* what the sync round costs against a build without it helps nobody choose a setting; the reports have it. The latencies and the table of rates stay. About 15 lines go.
6. **Add tests for the metrics table and the reply texts** (from T-06). *Why:* both lists can be taken from the code, and the replies had the most gaps. Today only `cli.md`, the settings and the capabilities are tested.

About gonn. The repository does not record a decision on these three:

7. **Count deferred offers** (from T-06), as a series of their own. *Why:* while admission is stopped, no article counter moves.
8. **Clear a direction's pause when its agreement is removed** (from T-07). *Why:* the depeering handout pauses first, so every peer that comes back starts paused and gets nothing until somebody runs `peer resume`.
9. **Count every transferred article that gonn refuses as `rejected`** (from T-06). *Why:* a peer that sends only oversized articles costs bandwidth, and `rejected` stays at 0.

## Not checked

- **Not run, for lack of the platform or of root:** the systemd units, `useradd`, `runuser`, `chown`, ports below 1024, `nft`, certbot and Apache with a public certificate, fail2ban, the blackbox exporter, ZFS, Btrfs, and a full or failing disk. [T-07](reports/T-07.md#not-run) has the list with the reasons.
- **No real newsreader:** Thunderbird, and tin over TLS. The web page was not opened in a browser.
- **INN:** the peering example of chapter 8 was not run again. It was tested when it was written, and T-04 compared `NEWNEWS` with a running INN.
- **Moving a site to another host, a snapshot, and going back to an older release.** The steps that T-08 added to the move follow from the text and the code; they were not tried.
- **Seen only in the code:** the states `failed` and `disk_full`, `403` and `503` on NNTP, `429`, `500` and `503` of the API ([T-06](reports/T-06.md#not-checked)).
- **The figures of chapter 14** other than the load test were not measured again.
- **The containers section of chapter 3** was read and not tried. The container epic replaces it.
- **Links to other web sites** were not followed.
