# Security review: findings

Reviewed on 2026-12-30 at `e597fcd7` (v0.10.0), by the [plan](plan.md). **This list has what was fixed, in v0.11.0 and v0.12.0.** Somebody else tried to refute each finding; ranks and proposals are those after that.

**In short:** nobody got in without a login, got at the data of somebody else, changed a group without a signature, or ran a script in a browser. What was open was mostly time and places: a stranger could keep gonn busy, or take all connections.

| ID | Finding | Attacker | Rank | Ticket |
|---|---|---|---|---|
| S-10 | The web port took connections without limit until no file was left, and then the control socket ended the daemon | outsider | **high** | [T-01](tickets.md#t-01), [T-02](tickets.md#t-02) |
| S-01 | A `checkgroups` with many hierarchies took seconds | article | **high** | [T-03](tickets.md#t-03) |
| S-02 | An article that names many groups took a second | article | **high** | [T-03](tickets.md#t-03) |
| S-04 | A stranger could make the review list too large to open | article | medium | [T-04](tickets.md#t-04) |
| S-11 | A login of one's own cleared the count of failures for the names of others | reader | medium | [T-06](tickets.md#t-06) |
| S-12 | An article could stop the browser tab of whoever opened it | article | medium | [T-05](tickets.md#t-05) |
| S-13 | The places for password checks on the web could be kept full | reader, outsider | medium | [T-07](tickets.md#t-07) |
| S-14 | One network could take all places before login | outsider | medium | [T-08](tickets.md#t-08) |
| S-15 | One reader account could take all NNTP sessions | reader | medium | [T-08](tickets.md#t-08) |
| S-16 | Long ranges of `HDR`, `OVER` and `NEWNEWS` lacked the limits of `XPAT` | reader | medium | [T-09](tickets.md#t-09) |
| S-18 | The example hook for the certificate wrote as root into a directory of gonn's | taken-over gonn | medium | [T-13](tickets.md#t-13) |
| S-33 | A post with very many marks of a quotation took memory with the square of its size | reader | medium | [T-03](tickets.md#t-03) |
| S-03 | Refused articles with a slow header were still slow | article | low | [T-03](tickets.md#t-03) |
| S-05 | Invented `checkgroups` kept real messages off the review list | article | low | [T-04](tickets.md#t-04) |
| S-06 | A post to a moderator with many blanks in the name took seconds | reader | low | [T-03](tickets.md#t-03) |
| S-07 | An answer to a hostile article in the newsreader was slow | article | low | [T-03](tickets.md#t-03) |
| S-08 | Lines in the log were as long as the article wanted | article | low | [T-10](tickets.md#t-10) |
| S-09 | The `checkgroups` script showed characters that cannot be seen | article | low | [T-04](tickets.md#t-04) |
| S-17 | A locked-out address could flood the log | outsider | low | [T-10](tickets.md#t-10) |
| S-19 | The publish job unpacked every artifact over its own scripts | supply | low | [T-14](tickets.md#t-14) |
| S-20 | An oversized article blocked a Message-ID that it did not have | peer | low | [T-11](tickets.md#t-11) |
| S-21 | A dot after a bare LF ended an article, and the rest ran as commands | article | low | [T-11](tickets.md#t-11) |
| S-22 | gonn as a client gave up a login before gonn as a server answered | outsider | low | [T-11](tickets.md#t-11) |
| S-23 | Commands without `--site` trusted `.control-address` in the current directory | local user | low | [T-12](tickets.md#t-12) |
| S-24 | A changed peer password left the sessions of the old one open | stolen password | low | [T-12](tickets.md#t-12) |
| S-25 | The workflows named their actions by tag | supply | low | [T-14](tickets.md#t-14) |
| S-27 | The container examples installed an old version, without two protections | - | low | [T-13](tickets.md#t-13) |
| S-28 | `make control-keys` could replace a key by an older copy | key server | low | [T-14](tickets.md#t-14) |
| S-29 | A mistyped setting was in the journal with its value | admin, backup | low | [T-12](tickets.md#t-12) |
| S-31 | No `Strict-Transport-Security` in the example for a proxy | on the line | low | [T-13](tickets.md#t-13) |
| S-32 | The handbook did not say what peers can do with `HEAD` and `STAT` | peer | low | [T-13](tickets.md#t-13) |
| S-34 | Each new entry of the review list cost more, the longer the list was | article | low | [T-16](tickets.md#t-16) |
| S-35 | In Safari's engine, the answer to an article with a very long run without a blank stopped the page | article | low | [T-15](tickets.md#t-15) |

## Why it was done this way

**S-10.** The accept loop of the control socket alone keeps the daemon alive, so it came first. The limit for each address sees the address of the connection. Behind a proxy that is not in `web.trusted-proxies`, all users share one. So it is generous, it is a setting, and loopback and trusted proxies are exempt.

**S-04.** A limit on hierarchies was not enough, since many entries of allowed size still add up. So the list itself gives the first 20 and their number.

**S-11.** The first proposal was that a login clears only failures of its own name. Tried: one newsreader with an old password then locks out everybody behind the same NAT. Decided instead:

- At most 5 failures of one name count for an address. A forgotten password never reaches the lockout, trying many names does.
- A login clears only its own name.
- Attempts for one name from one *address* wait one after the other. Not over all addresses, or a stranger could keep the owner out.

**S-13.** To refuse more than two at a time would break the peers' app, which sends its password with each request, and readers behind a NAT. Those who wait are served in turn by network instead.

**S-14.** When the places before login are full, the oldest waiting session of the network with the most goes, and the newcomer gets its place.

**S-15.** A limit for each reader account, as a setting, 16 by default since some newsreaders open more than 8. A quarter of all sessions for each peer with a login, as legacy peers have. A quarter of the places that readers cannot take: that is what protects the feeds.

**S-17.** Only the log changes. To end the session at once would tell a client that it is locked out, which gonn hides on purpose.

**S-21.** To close without a reply would make an honest peer send the article again for ever. gonn answers `439` and then closes.

**S-24.** The password is mostly changed because it leaked, and honest peers reconnect.

## The findings of 2026-12-13

The fixes of the [last review](../2026-12-13-security-review/security-review.md) hold. Four were complete only with this one: guessing over many connections (S-11), few connections that lock out everybody (S-10, S-13 to S-15), control messages that pile up (S-04, S-05), and the time an article takes (S-02). The nine fixes of the review of drop-gnupg are in `main`.

## Looked at and good

- **Rights:** every call of the admin and the reader interface is guarded, and a test goes through all of them. Hidden and missing groups look the same. One reader never gets the data of another.
- **Text of strangers:** no `innerHTML`, a strict CSP on all pages, safe links and attachments. Lists in the terminal show control characters as numbers. No line of the log can be forged.
- **Two readings of one article:** none found, by a fuzz test over 15 fields.
- **Control messages and cancels:** without a good signature nothing changes a group; no invented key opens a lock.
- **Before TLS and login:** no command gets past it. Nine kinds of hostile receiving servers lost no article.
- **Secrets:** passwords are never arguments, never in the log. Files have the right modes from the start.
- **Fuzzing:** eight new targets, 87 million inputs, no fault in gonn.
