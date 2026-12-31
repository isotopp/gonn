# Security advisories: user stories

Status: made on 2026-12-30. The operator approved [T-01 and T-02](tickets.md) on the same day; and the rest on 2026-12-31. Planning input: [findings](findings.md).

## Problem statement

An outsider has reported 16 findings on v0.10.0. About half of what matters is fixed by the [security review](../2026-12-30-security-review/findings.md). What is left lets an altered control message remove groups, and lets a single peer use up memory or stop the feeds.

## Out of scope

- What is done already: F-05 to F-07, F-10 and a part of F-02.
- Any change to `/peers/api/v1/` or `/readers/api/v1/` that needs a new version.

## Open questions

**Answered on 2026-12-31, all three as suggested.**

1. **F-08: may a peer read the header of an article in a group that it does not get?** Today yes, if it knows the Message-ID, as with INN. The handbook says so since the security review. *Suggested:* leave it. INN does the same, and only a login as a peer and a Message-ID that cannot be guessed get there.
2. **F-16.2: which fields of a post go to a moderator who wants plain mail?** Today all but three, by ADR 0002. *Suggested:* leave out `Bcc`, `Sender`, `Return-Path`, `Authentication-Results`, `DKIM-Signature` and `Resent-*`, which no article needs, and keep `To` and `Cc`. It needs an amendment of ADR 0002 (T-08).
3. **F-15: should gonn warn about a short metrics token?** *Suggested:* yes, one line at the start for fewer than 32 characters, and no refusal (T-07).

## US-01: A signed message means what its author signed

As an operator, I want gonn to apply a control message only if it reads as its author wrote it, so that nobody on the way can take groups from me.

- A signed `checkgroups` whose unsigned MIME headers were taken away or replaced waits for review. The list says why.
- Real messages that gonn applies rightly today still take effect by themselves.
- A revocation is seen also if it names its key only in the newer way. A refresh says plainly that a key may be revoked.

Evidence: each way to alter such a message as a test; the real messages in the tests; real ones from the archive of the ISC, looked at by hand.

## US-02: One peer or reader cannot use up the server

As an operator, I want the memory and the time that one peer or reader can take to have a limit, so that the others are served.

- 64 sessions of one peer that send large articles as fast as they can add less than 0.3 GB, also with `max-bytes` at 1 MiB.
- An article costs the same however many patterns a peer has asked for.
- Searches with `XPAT` over very long headers stay below 0.3 GB. `LISTGROUP` takes turns as other large requests do.
- An ordinary feed is no slower: `make load`, `make relay-load`.

Evidence: the trials of the review repeated.

## US-03: No input ends or slows the daemon

As an operator, I want a wrong value in the web interface to give an error and nothing else.

- A very long size is refused with 422, and the daemon goes on.
- Showing an article to an admin takes memory for what is shown and not for what it could become.

Evidence: a daemon test with the text that ends it today.

## US-04: The spam filter is not passed by with filler

As an operator, I want simple tricks not to get past the filter, so that its rules are worth writing.

- A flood behind an attachment, a comment or a style block is counted.
- Costly rules do not keep cheap ones from being tried.
- Base64 with short lines or blanks counts as binary; a long name does not hide an address.
- The handbook says what still gets past.

Evidence: the trials as tests, and a run over a day of real articles without new hits on honest ones.

## US-05: Small things are put right

As an operator, I want what the report found on the edges to be closed, so that the next one finds less.

- Wrong tokens for `/metrics` are in the log, at most once a minute with their number.
- All answers of the web have the same headers for safety.
- Addresses in mail to moderators are quoted rightly. A broken `Cancel-Lock` header hides no other.
