# One NNTP listener pair that switches modes

Approved by the operator on 2026-12-20, with both proposals of the planning session: `nntp.enabled` replaces `transit.enabled`, and `concurrency.max-sessions` defaults to 256. US-07, the migration of old site files, was added and approved the same day.

## Problem statement

gonn has two NNTP services today, transit for peers and reader for newsreaders, and each has its own listener for implicit TLS and for STARTTLS. That makes four NNTP ports: `transit.implicit-tls`, `transit.starttls`, `reader.implicit-tls` and `reader.starttls`. A host that runs both services needs two addresses or non-standard ports, and the handbook, the container unit, the firewall chapter and the handouts all have to explain the split.

INN does this with one port and `MODE READER`. The operator wants the same: **one listener for implicit TLS and one for STARTTLS. Every session starts in transit mode, and `MODE READER` switches it to reader mode.** Peer accounts and reader accounts are different namespaces, so the mode has to be chosen before login. `MODE READER` works with or without TLS; logging in still needs TLS.

The design is recorded in [ADR 0001](adr/0001-one-service-that-switches-modes.md).

Sources: the discussion with the operator on 2026-12-20; RFC 3977 §3.4.2 and §5.3, RFC 4642 §2.1 and §2.2.2, RFC 4643 §2.2.

## Out of scope

- Reading without TLS. As today, a reader gets `483` for everything except `CAPABILITIES`, `HELP`, `QUIT`, `STARTTLS` and `MODE READER` until TLS is on.
- Telling peers by their address, as INN's `incoming.conf` does. A peer logs in as today.
- Keeping separate listeners for peers and readers as an option.
- The JSON interfaces and the web apps. The reader handouts name the NNTP ports, and they change with US-06.
- Versions for other files, such as `nnrp/readers.yaml` and `peers.yaml`. Only `site.yaml` gets one. The others can follow the same pattern when they first need it.

## US-01 · One listener pair

As the operator, I configure one listener for implicit TLS and one for STARTTLS, and peers and readers both use them.

- The new keys are `nntp.implicit-tls` (default `127.0.0.1:1563`) and `nntp.starttls` (default `127.0.0.1:1119`), with `GONN_NNTP_IMPLICIT_TLS` and `GONN_NNTP_STARTTLS`. An empty address turns that listener off, as today. A reload moves them as it moves the listeners today.
- `transit.implicit-tls`, `transit.starttls`, `reader.implicit-tls` and `reader.starttls` are gone, along with their variables. A version 1 `site.yaml` that has them is migrated (US-07). A version 2 file that has one of them is refused, and the message names the key that replaces it.
- `reader.enabled` stays, with a new meaning: whether `MODE READER` switches (US-03). It defaults to off, as today.
- `transit.enabled` is replaced by `nntp.enabled`, which turns both listeners on and off. It defaults to on. A site that wants no peers has no peer accounts.
- `gonn status` and its JSON show the two NNTP addresses instead of four.
- `gonn config` lists the new keys with their descriptions, and the old ones no longer exist.

**Completion evidence.** Tests of the settings table and of `site.yaml` with an old key. A daemon test that brings up a site with defaults, sees two NNTP ports in `gonn status`, moves one with a reload, and turns the other off.

## US-02 · A session starts in transit mode

As a peer, I connect to either listener and feed as I do today.

- The greeting is `201 gonn ready`.
- Before `MODE READER`, the session is a transit session, exactly as on the transit listener today: STARTTLS or implicit TLS, `AUTHINFO` against the peer accounts, then `IHAVE` or streaming. The commands, answers and the three-minute idle timeout stay as they are.
- `CAPABILITIES` in transit mode (RFC 3977 §3.4.2):

  | State | Advertised besides `VERSION 2` |
  |---|---|
  | No TLS | `STARTTLS`, `MODE-READER` |
  | TLS, not logged in | `AUTHINFO USER`, `MODE-READER` |
  | Logged in as a peer | `IHAVE`, `STREAMING` |

  `MODE-READER` is advertised only while `reader.enabled` is on, and not after a successful STARTTLS (RFC 4642 §2.2.2). On the implicit-TLS listener it is advertised, since TLS is on from the first byte and readers must still be able to switch there.
- A reader command in transit mode, such as `GROUP`, still gets `500 Command unavailable`, not `502` (RFC 3977 §3.2.1).

**Completion evidence.** The existing transit tests pass against the merged listener on both transports. A test of the `CAPABILITIES` table.

## US-03 · `MODE READER` switches to reader mode

As a reader, I connect to either listener, send `MODE READER`, and read and post as I do today.

| When `MODE READER` comes | Answer | Then |
|---|---|---|
| Before login, with or without TLS, `reader.enabled` on | `201 Reader mode, posting prohibited` | The session is a reader session. A pending `AUTHINFO USER` is forgotten. |
| Before login, `reader.enabled` off | `502 Transit service only` | The connection closes (RFC 3977 §5.3.2). |
| After a peer login | `502 Already logged in as a peer` | The connection closes. RFC 4643 §2.2 forbids the switch after a login. |
| In reader mode, a second time | `200` or `201`, as for a reader today | Nothing changes. RFC 3977 says a client must not send it twice, but answering costs nothing. |

- **`MODE READER` after a successful STARTTLS is accepted, though not advertised.** RFC 4642 §2.2.2 says a client must not send it then. A client that follows the RFCs sends `MODE READER` before STARTTLS; a careless one that sends it afterwards still gets through.
- A failed peer login before `MODE READER` doesn't prevent the switch. It still counts as a failed login for that address.
- In reader mode the session behaves exactly like a session on the reader listener today: the same commands, answers, limits, login against reader accounts, and TLS requirement. `STARTTLS` after `MODE READER` works, and the session stays in reader mode (RFC 4642 §2.2.2).
- `CAPABILITIES` in reader mode advertises `READER` in every state, and never `MODE-READER`, `IHAVE` or `STREAMING` (RFC 3977 §3.4.2). Without TLS it advertises `STARTTLS` too. The rest of the list is today's reader list.
- A reload that turns `reader.enabled` off ends the reader sessions, as closing the reader listener does today. Transit sessions keep running.

**Completion evidence.** The existing reader tests pass after `MODE READER` on both transports. A test for each row of the table, for STARTTLS after `MODE READER`, for the reader-mode `CAPABILITIES`, and for the reload that turns readers off.

## US-04 · Limits and logs follow the mode

As the operator, I see in the logs which mode a session was in, and the limits protect peers and readers as before.

- **The session settings are shared by both modes and belong to the one service:** `login.deadline`, `concurrency.max-sessions`, `login.max-sessions-per-address` and the login lockout keys (`login.window`, `login.delay-after`, `login.max-delay`, `login.lockout-after`, `login.lockout`). The three-minute idle timeout is the same in both modes, as today. Their descriptions in `gonn config` and the handbook say "NNTP sessions" and no longer "per service".
- The session limit is one pool for both modes. `concurrency.max-sessions` is now per site, and its default goes from 128 per service to 256, so a site has as many sessions as before. `login.max-sessions-per-address` counts every session from an address that hasn't logged in, whatever its mode. Its default stays at 8. A pool shared by both modes means a crowd of readers can crowd out peers. Reserving sessions for each mode waits until a site needs it.
- The settings that apply only to one mode keep their prefix: `transit.outbound-window`, `concurrency.ingest-workers` for transit, and `reader.posts-per-hour` and `reader.moderated-posts-per-hour` for readers.
- Log lines that name a service say `transit` until `MODE READER` and `reader` after it: `login failed`, and the session's own lines. A connection refused before its greeting has no mode yet and says `service=nntp`.
- The login deadline runs from connecting, in both modes, and `MODE READER` doesn't reset it.
- The filing limit, the peer queues and everything in `peerflow` apply only to transit sessions, as today.

**Completion evidence.** Tests that peers and readers share the session limit and the per-address login limit. A test of the `service=` field before and after `MODE READER`, and for a refusal.

## US-05 · gonn still matches INN

As the operator, I can trust that clients and peers that work with INN work with gonn.

- The conformance suite in `tests/conformance` and the comparison with INN run against the merged listener. INN is a mode-switching server too, so the comparison now compares like with like. The setup sends `MODE READER` before the reader checks.
- Wherever gonn and INN now answer differently, the comparison report says so and why.

**Completion evidence.** A comparison run with INN, saved in the epic's reports, with every difference explained.

## US-06 · The documentation tells one story

As an operator, a peer or a reader, I'm told one pair of ports and when to send `MODE READER`.

- The operator's handbook: planning (02), installing (03), configuration (05), peers (08), readers (10), security (15) and containers (18). They describe the one listener pair and the modes, and no longer explain giving readers another address or port.
- The container unit in `docs/examples/quadlet` publishes two NNTP ports instead of four. The firewall chapter redirects only 563 and 119.
- The reference pages: `cli.md` (the keys, `gonn status`), `nntp-responses.md` (the new `502` texts, the greeting, `MODE READER` in transit mode) and the capability lists.
- The handouts and the peer and reader handbooks name the same ports for everyone. The reader handbook says that a newsreader has to send `MODE READER`, which almost all of them do on their own.
- `README.md` and the INN peer handout, whose stunnel setup only changes its port.

**Completion evidence.** No documentation or example mentions the old keys or the four ports (`grep`). `TestTheCodeKeepsTheRecord` and the documentation tests pass. Reading the readers chapter and the reader handout once from start to finish.

## US-07 · Old site files are migrated

As the operator, I replace the binary or image and the site keeps running, with its `site.yaml` moved to the new keys.

- **`site.yaml` has a version**, a whole number in a top-level key `version`. A file without one is version 1. This epic's format is version 2. `gonn init` writes `version: 2`, and every save keeps it. The version describes the file's format, not gonn's release number.
- **A newer version is refused.** A file whose version gonn doesn't know is refused, and the message names it. gonn changes nothing in that case.
- **On start, `gonn serve` migrates an older file**, as chapter 16 says gonn does with its other files. It applies each step from the file's version to the current one, writes the result atomically, and keeps the original next to it as `site.yaml.v1`. If an older copy is already there, it is never overwritten. It logs each change as one line, key by key. A migration step that can't decide something stops the start, changes nothing, and says what the operator has to choose.
- Commands that only read the site, such as `gonn config get` and `gonn status`, read a version 1 file as if it had been migrated, without writing it. `gonn config set` migrates and writes it, like `serve`.
- **The step from version 1 to 2:**

  | Version 1 | Version 2 |
  |---|---|
  | `transit.implicit-tls`, `reader.implicit-tls` | `nntp.implicit-tls`: the one that is set. If both are set and differ, the reader's address. The address that isn't used is logged. |
  | `transit.starttls`, `reader.starttls` | `nntp.starttls`, by the same rule |
  | `transit.enabled` | `nntp.enabled`: on if `transit.enabled` or `reader.enabled` is on, since readers need the listeners too |
  | `concurrency.max-sessions` | Twice the old value, since there used to be one pool per service. Unset stays unset. |
  | Anything else | Unchanged |

  Readers keep their address because there are many of them and few peers, and a peer is told about a new port in one message. Version 2's defaults, `1563` and `1119`, are version 1's reader defaults for the same reason.
- **Removed variables stop the start.** Variables can't be migrated, so `gonn serve` refuses to start while `GONN_TRANSIT_ENABLED`, `GONN_TRANSIT_IMPLICIT_TLS`, `GONN_TRANSIT_STARTTLS`, `GONN_READER_IMPLICIT_TLS` or `GONN_READER_STARTTLS` is set. The message names the variable that replaces it. Otherwise a site with an old unit would come up on the default ports without a word.
- Chapter 16 describes the version, the migration on start, `site.yaml.v1`, and how to go back: an older binary refuses `version`, so going back means restoring `site.yaml.v1` too. Chapter 05 describes the `version` key.

**Completion evidence.** Tests in `internal/site` for each row of the migration table, for the case where both addresses differ, for a missing version, version 1, version 2 and an unknown version, and for keeping an existing `site.yaml.v1`. A daemon test that starts on a version 1 file with four listener keys, comes up on the expected two ports, and leaves a version 2 `site.yaml` and the original as `site.yaml.v1`. A daemon test with a removed variable set.

## Notes

- **Correction found in T-05:** Python's `nntplib` sends `MODE READER` only with `readermode=True`, and it left the standard library in Python 3.13. The notes below and the ADR are wrong on this point; the handbooks give the right answer.

- **Readers whose newsreader never sends `MODE READER` can't log in.** Their login is checked against the peer accounts and fails. INN avoids this by sending every address not listed in `incoming.conf` straight to `nnrpd`. RFC 3977 §3.4.2 says a client should send `MODE READER` when `MODE-READER` is advertised, and Thunderbird, slrn, tin, Pan and Python's `nntplib` do. The reader handbook will say so (US-06), and the `481` a reader gets for this is logged with `service=transit`, which points the operator to the cause.
- Reader sessions start with transit's larger read buffer. Whether they keep it or switch to the smaller one is for ticket planning; either way it doesn't change behaviour.
- The many tests in `tests/` that dial the reader port need a `MODE READER` first. A helper in the test harness can do that once for all of them.
