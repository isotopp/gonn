# Spam filter: final review

Reviewed on 2026-12-30: `c2bacebf..c323a0a4` (T-01 to T-08), by one reviewer for standards and defects and one for the stories. Neither had written the code. The handbook (T-09) was written beside it, for the state after the fixes. The fixes are merged as `21f172ef` and `a76ed740`.

No lost article, data race, wrong order of locks, leak at the end or terminal escape was found. The decisions of the operator hold; most were tried on a site upgraded from v0.7.0.

## Standards

| Finding | Outcome |
|---|---|
| The match of a rule's `groups` had no limit: 18,730 names in `Newsgroups` cost 0.37 s with 1,000 rules | Fixed: each pattern is matched once for an article, with a limit of its own. The same article takes 4 ms |
| `spam list` said `forwarded` for posts that the mail server had not taken, and each retry added a hit | Fixed: the hit is entered when the server has the mail |
| One unreadable article failed all of `spam list` | Fixed: it shows `(unreadable)` |
| If saving hits took effect but reported an error, no hits were saved until a restart | Fixed: saving can be repeated |
| The comment on the order of locks left out `spamstats`; a comma was missing in the CLI reference | Fixed |
| Rules decoded up to 256 KiB of each body and searched 64 KiB | Fixed: only the first 64 KiB of the body are read |
| Three places save, and log once until it works again | Left: log texts must be constant at the call, so a helper would save a line in each |
| `(count, limit, hit)` returned by all checks | Fixed: one type |

## Spec

| Finding | Outcome |
|---|---|
| US-03: a link only in the HTML part was not found, and a short plain part hid the text from `body` | Fixed. Still open: a plain part of 40 letters or more that differs each time, before the same HTML, is not counted by `body` |
| US-01: a tiny binary switched `body` off for an article | Fixed: the text around it counts |
| US-02: a false PGP marker hid 600 lines of base64 | Fixed: 120, which the largest usual signatures need |
| US-06: `spam show` did not name a drop once the hits had left the list | Fixed in the text. History keeps no mark of a drop |
| US-06: `drop` written by hand made no buffer, and said nothing | Fixed: `gonn reload` and the start warn and name the command |
| US-05: a reader's cancel skips the filter | Kept, so that readers can always take back a post. The handbook says so |
| US-05: repeated posts to a moderator are checked but not counted | Kept: the account's limit of posts holds them |

## Known limits

- `sender` and `host` count the parts of large binaries, also in groups that take binaries. The handbook says to leave the two in `report` if a site carries binaries.
- `sender` ignores a number only at the very end of a subject, so it does not see parts that are numbered `(3/25)`.
- `storage sync` and `storage buffer retire` can take the buffer of `spam` away without the warning. The log says so at the next drop.
