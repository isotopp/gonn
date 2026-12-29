# Legacy feeds: user stories

Status: approved by the operator on 2026-12-29.

## Problem statement

INN cannot feed over TLS. To peer with gonn, an INN site has to set up stunnel, a certificate and its renewal. Many will not. gonn should exchange feeds with such a site in the way INN sites do among each other: unencrypted, on port 119, each knowing the other by its address.

This reverses an earlier decision. [ADR 0001](adr/0001-legacy-feeds-without-tls.md) has the decision, its limits and its price.

## Out of scope

- Readers (NNRP) or the web by address. Never.
- Passwords on unencrypted connections, also if the other side asks for one. Never.
- A list of addresses that restricts peers with a login.

## US-01: A legacy peer

As an operator, I want to mark a peer as legacy and say where it connects from.

- `gonn peer` commands make a peer legacy, with one or more host names, addresses or networks. A network wider than /24 or /64, and a loopback address, are refused.
- A legacy peer can have web accounts as any peer: they need HTTPS and a password, and are not part of the feed.
- A peer that has an inbound or outbound NNTP login cannot become legacy, and a legacy peer cannot get one. The message says what to remove first.
- An address belongs to one peer. Entries that overlap are refused when they are set.
- `gonn peer list`, `peer status`, `gonn stats` and their JSON show such a peer as `legacy`, with its addresses. The metrics have it as a label or value. gonn logs a warning at start for each legacy peer.

## US-02: Incoming legacy feed

As an operator, I want an INN site to feed gonn with nothing but its usual `newsfeeds` and `innfeed.conf`.

- On the STARTTLS port, a session from a legacy peer's address may send at once: `MODE STREAM`, `CHECK`, `TAKETHIS` and `IHAVE` work without TLS and login.
- All else about the peer is as with a login: the `Path` check, limits on sessions, pause, counters and log lines.
- From any other address, nothing changes. On the port for implicit TLS, addresses are never looked at.
- After `STARTTLS` or `MODE READER`, the address counts for nothing. The session needs TLS and a login like any other.
- With TLS and a login, reading and posting from that address works as from any other.
- `AUTHINFO` without TLS is refused as today, from every address.

Evidence: session tests for each rule; a feed from a real INN, with the INN fixture that the tests have.

## US-03: Host names

As an operator, I want to name a peer by its host, so that it can change its address.

- gonn looks up all IPv4 and IPv6 addresses of a name at start, on `reload`, and every 15 minutes. It never asks the DNS for the name of an address.
- If a lookup fails, the last answer holds for a day. Then the name has no address until a lookup succeeds. Changes and failures are logged once.
- If two peers get the same address through their names, neither is let in by it, and gonn logs a warning. An answer with a loopback address is ignored.
- Lookups never delay a session or the start.

Evidence: tests with a stand-in for the DNS.

## US-04: Outgoing legacy feed

As an operator, I want gonn to feed an INN site that knows us only from its `incoming.conf`.

- gonn connects to the host, on port 119 if none is given, without TLS and login, and sends as to any peer.
- If the other side asks for a login (`480`), gonn sends none. It logs that the peer wants a login and cannot be fed as legacy, and tries again later.
- Queue, limits, streaming, pause and metrics are as for any peer.

Evidence: tests with a peer that asks for a login, and with one that offers `STARTTLS`; a feed to a real INN.

## US-05: The documentation says it

- Chapter 8 has recipes for the legacy feed with INN in both directions, with the INN side in full, and says first what one gives up. The stunnel recipes stay as the secure way.
- A handout for the INN administrator, for legacy feeds.
- Chapters 5, 15, 17 and 18, the CLI, `peers` and settings references, `docs/README.md` and `developer/future-work.md` no longer say that peers are never known by address. Chapter 18 says which container networks hide the addresses.

## Definition of done

The criteria hold with the evidence named; `make check` passes on the merged result; `make load` and `make relay-load` show no loss; `demo.md` shows a feed in each direction with a real INN; `CHANGELOG.md` has the entry.

## Notes

- The epic is built after signed control messages has been merged into `main` (operator, 2026-12-29).
- gonn's own address must be fixed for the outgoing feed. On a host with IPv4 and IPv6, the INN side needs both.
