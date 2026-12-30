# ADR 0001: Make logins uniform and throttled, and keep feed-driven controls out of operator files

Status: accepted (2026-12-14). Decision 5 is amended by [ADR 0001 of the legacy feeds](../../2026-12-29-legacy-feeds/adr/0001-legacy-feeds-without-tls.md) (2026-12-29): a legacy peer has no login and is known by its address. Decision 4 is amended [below](#amendment-of-2026-12-30-what-a-success-clears) (2026-12-30).

## Context

The [security review](../security-review.md) found two groups of problems that an outside attacker can use.

Logins. Readers, inbound peers and management logins all skip the Argon2id hash when the name is unknown, so the response time tells an attacker which names exist (S1). Each service has 4 hashing slots, and a login that finds them busy fails at once, so four attackers sending wrong passwords lock out every reader and peer (S3). Nothing counts failures across connections, so an attacker can guess one password indefinitely at three guesses per connection, and nothing is logged for an operator to act on (S2). 128 idle connections that never log in fill a service (S3).

Control messages. Every new `newgroup` or `rmgroup` from any feed is added to the pending list in `groups.yaml`, and each one rewrites the whole file. The list has no bound, and a flood costs quadratic work (S4). gonn has no `checkgroups` handling, so an operator who wants to follow a hierarchy's group list must compare it by hand.

## Explainer: why these shapes

**Timing reveals names.** An Argon2id check with m = 64 MiB takes tens of milliseconds. A lookup that fails takes microseconds. An attacker who measures a few attempts per name can tell real names from unknown ones, and real names are what a password guess needs. The fix is to make both cases cost the same: an unknown name is checked against a dummy verifier made with the same parameters.

**Uniform cost makes the slot problem worse.** Once every attempt costs a full hash, an attacker with unknown names also holds a slot for a full hash. So the slot fix (wait instead of fail) and the session fix (bound sessions that have not logged in) have to land with S1, not after it.

**Lock out addresses, not names.** A lockout by name stops guessing at one account. But anyone who knows a reader's or a peer's login name can then keep that account locked out, which turns the defence into a denial of service against the very peer or reader it protects. A lockout by source address hurts only the address that failed. Names still get a growing delay, which slows a distributed guess without ever refusing the real owner for long.

**Address checks do not identify peers.** INN's `incoming.conf` admits transit peers by address. With cloud hosting, peers share egress addresses, move between them, and sit behind NAT. An address says little about who is connecting. A peer is identified by its login. The cloud-friendly way to strengthen that is mutual TLS, with a client certificate per peer.

**Why each control rewrote a file.** `groups.yaml` is the operator's catalogue, and YAML has no safe append or in-place update. Adding one pending entry meant reading the file, adding the entry, and replacing the whole file. With n entries pending, each new control costs O(n), and a flood of n controls costs O(n²). A table with a unique index turns each control into one indexed upsert.

**Why checkgroups becomes a script.** A `checkgroups` message lists every group in a hierarchy. Applying it can add or remove thousands of groups at once, and the operator often wants to change a few lines first. INN's `docheckgroups` writes a script that the operator reads, edits and runs. A script makes every change visible and editable, and it leaves the operator a record of what ran.

## Decision

1. **Every login costs one hash.** An unknown or disabled name is checked against a dummy verifier made at startup with the current Argon2id parameters. Management takes its hashing slot before it looks up the name.
2. **A busy slot waits.** A login waits for a hashing slot until its login deadline (20 s after accept on NNTP, 20 s on management) and fails only then.
3. **Sessions that have not logged in are bounded.** They may use at most half of `GONN_MAX_SESSIONS`, and at most `GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS` (8) per address, IPv6 grouped by /64. A refused connection gets `400` and is closed. A logged-in session never counts.
4. **Failures are counted in memory, by address and by name.** Counts are shared by transit, reader and management, and are lost on restart. Per address: a growing delay after repeated failures, then a lockout. Per name: the same delay and no lockout. A successful login clears both counts. Every threshold is a `GONN_LOGIN_*` setting. Each failure is logged once with the service, the quoted name and the address, so fail2ban can act on it.
5. **No address allowlist.** Transit and management do not admit or refuse by address. Mutual TLS for peers is recorded as possible future work, with no deadline.
6. **Pending controls live in `metadata.sqlite`.** A `pending_controls` table with a unique index replaces the list in `groups.yaml`. One pending entry per group (`newgroup`, `rmgroup`) or per scope (`checkgroups`); a newer control replaces an older one. New entries are refused once `GONN_MAX_PENDING_CONTROLS` (10,000) are pending. `groups.yaml` holds only the operator's catalogue and is no longer written by feeds.
7. **Checkgroups is applied through an editable script.** `gonn controlmsg checkgroups <id>` prints a shell script that brings the catalogue in line with the message inside its scope, through one batch command, `gonn operator group apply`, which writes `groups.yaml` once. `controlmsg approve` refuses `checkgroups` entries.

## Consequences

- Login timing no longer reveals names, and a handful of connections can no longer lock out logins. Logins that arrive in a burst wait longer instead of failing.
- A guessing attack slows to one attempt per 30 s per name and stops per address after the lockout threshold. Operators get one log line per failure for fail2ban.
- Counts are lost on restart and on a second daemon. That is acceptable: the counts slow attacks, they are not an audit record.
- A busy NAT shared by many readers can hit the per-address lockout through one reader's failures. The thresholds are settable for such sites.
- Pending controls become part of the metadata database and follow its sync round and recovery (durability ADR 0001). A metadata database restored from an older moment can bring back controls the operator already handled, which the operator can ignore again.
- Removing a group through a checkgroups script stops carrying it; its articles leave as the cycbuffs wrap, as with any removal.
- Control messages are still not PGP-verified. The handbook says so.

## Amendment of 2026-12-30: what a success clears

By decision 4, a login cleared the count of its address, whatever names had failed. So the lockout did not hold for somebody with an account, and the delay of a name did not hold for attempts sent at once, since each waited for itself. Now:

- **A login clears only its own name,** from the count of the name and from that of the address. The delay of the address still begins anew, or everybody behind a NAT would wait for one device with an old password.
- **At most 5 failures of one name count for an address.** Without this limit, one such device would lock out everybody behind its address, as no login of others clears its failures any more. Failures that do not count do not prolong the count either.
- **Attempts for one name from one address run one after the other,** once further failures would bring a delay. They do not wait for attempts from other addresses. Otherwise a stranger could keep the owner of a name waiting.
- **Over NNTP, only the latest of them waits** behind the one whose turn it is. The others get a `400` at once and are neither checked nor counted. gonn does not see when a waiting NNTP client has gone. If all waited, a device that gives up and comes back would fill the sessions before login of its address, and the right password would wait for all its old attempts. The web sees when a client has gone, so there each waits, for a limited time.
- For admins, [ADR 0005 of the admin interface](../../2026-12-30-web-admin/adr/0005-only-an-admin-clears-failed-logins-of-admins.md) stays as it is: all their failures count.

Guessing at one name from one address no longer ends in a lockout, but goes at the speed of its delay, about one attempt per 30 s for each name. It is a little more, since the count of the address ends 10 minutes after the last failure that counted, and then up to 5 attempts run side by side once: 20 to 25 in 10 minutes. Before, the lockout let through 20 per 15 minutes. fail2ban sees each attempt.
