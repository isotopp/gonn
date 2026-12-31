# Review of the security advisories: findings

Checked on 2026-12-30 against v0.10.0 and `work/security` at `4d9ec1bf`, by the [plan](plan.md). **This list has what was fixed, in v0.11.0 and v0.12.0, and two points that stay as they are on purpose.** The numbers are the reporter's.

**In short:** the reports are good. Nearly every claim is true, and about half of what matters had been found by our own [review](../2026-12-30-security-review/findings.md) and was fixed. **Nothing is high by our measure:** no stranger gets in, and what stopped gonn needed a peering, an account or several conditions at once.

| ID | Finding | Compared with ours | Rank | Result |
|---|---|---|---|---|
| F-01 | A header taken from a signed `checkgroups` could remove groups, or make a moderated group unmoderated | new | medium | [T-02](tickets.md#t-02) |
| F-02 | One account or peer could take all sessions; large requests of readers had no limit; one peer could make gonn hold gigabytes of articles sent ahead | the first two were S-15 and S-16; the memory was new | medium | [T-03](tickets.md#t-03), [T-05](tickets.md#t-05) |
| F-03 | Very many patterns in a subscription, with an article that names many groups, stopped the feeds | new; S-02 by another way | medium | [T-04](tickets.md#t-04) |
| F-04 | Filler kept a flood from being counted by the spam filter | the limits are documented, this was new | low | [T-06](tickets.md#t-06) |
| F-05 | A login of one's own cleared the failures of the address; a reader and a peer of one name shared a count | the first was S-11; the second was new | low | [security T-06](../2026-12-30-security-review/tickets.md#t-06) |
| F-06 | Many logins at once got round the wait, and kept others from logging in | S-11 and S-13 | low | [security T-07](../2026-12-30-security-review/tickets.md#t-07) |
| F-07 | An article could stop the browser | S-07, S-12 and S-35 | medium | [security T-05](../2026-12-30-security-review/tickets.md#t-05), [T-15](../2026-12-30-security-review/tickets.md#t-15) |
| F-08 | A peer can read the header of any article by its Message-ID | S-32 | low | **stays:** INN does the same, and [chapter 15](../../../docs/handbook/15-security.md) says so |
| F-09 | A revocation by another key that names itself only in the newer way was passed over; a refresh did not say plainly that a key may be revoked; MD5 counted for every key | new | low | [T-10](tickets.md#t-10) |
| F-10 | Anybody can cancel an article without a lock | on purpose | medium | **stays,** as INN with `docancels: auth`; for the stricter mode there is `articles.strict-cancels` |
| F-11 | `IHAVE` took no ingest worker | new | low | [T-03](tickets.md#t-03) |
| F-13 | Costly rules kept later ones from being tried; odd base64 got past `binary`; a long name hid an address from rules | new in part | low | [T-06](tickets.md#t-06) |
| F-14 | `XPAT` held very many long headers at once; the views of an article for admins grew with nested quotations | new | medium with a raised `max-bytes`, else low | [T-05](tickets.md#t-05), [T-07](tickets.md#t-07) |
| F-15 | `/metrics` did not log wrong tokens | new | low | [T-07](tickets.md#t-07), without a lockout |
| F-16 | A very long size ended the daemon, from an admin with full access; some HTTP headers were missing; an address in mail to moderators was not quoted; a broken `Cancel-Lock` header hid the next one | new | medium for the size, else low | [T-01](tickets.md#t-01), [T-07](tickets.md#t-07), [T-08](tickets.md#t-08) |

## Why it was done this way

**F-01.** Such a message waits for review. The check must not ask whether the header is *missing*, since another one in its place does the same. **Not taken:** to hold every message that removes many groups. Chapter 7 promises that those take effect, with a warning.

**F-02.** The limit for articles that are not filed yet is for each session. A global one is not taken: one peer could use it up.

**F-03.** A tree of the parts of the names makes the number of patterns irrelevant. **No limit on that number:** it would change `/peers/api/v1/`.

**F-09.** gonn does not switch a key off by itself when its published copy may be revoked. Whoever controls the key server could switch keys off. SHA-1 stays, since `us.*` signs with it.

**F-10.** Compared with INN's source, and with a running INN. INN's own default is `require-auth`, which `articles.strict-cancels` gives; it is `false` by default (the operator, 2026-12-30).

**F-13.** A limit for each header in all articles is not taken: it refuses articles that other servers pass on.

**F-15.** No lockout: after a change of the token, Prometheus would get its address locked out of all logins.
