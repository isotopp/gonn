# 0001 · One NNTP service that switches modes

Status: accepted by the operator on 2026-12-20, with the [user stories](../user-stories.md).

## Context

gonn serves peers and readers on separate listeners: two services, four ports. INN serves both on one port: `innd` hands a connection to `nnrpd` when it isn't from a known peer, or when it sends `MODE READER`. Peer accounts and reader accounts are separate namespaces in gonn, and peers are recognised by their login, not by their address.

## Decision

1. gonn has one NNTP service, with one listener for implicit TLS and one for STARTTLS.
2. Every session starts in transit mode. `MODE READER` switches it to reader mode, and nothing switches it back. It is a mode-switching server in the sense of RFC 3977 §3.4.2.
3. **The mode decides which accounts a login is checked against**, so it is chosen before login: `MODE READER` after a peer login is refused and closes the connection (RFC 4643 §2.2).
4. `MODE READER` works with or without TLS. Logging in, and every command but `CAPABILITIES`, `HELP`, `QUIT`, `STARTTLS` and `MODE READER`, needs TLS as before.
5. `reader.enabled` decides whether `MODE READER` switches. When it is off, gonn behaves like the transit service today.

## Consequences

- A site needs two NNTP ports instead of four, and peers and readers use the same ones.
- A reader whose newsreader never sends `MODE READER` can't log in. INN doesn't have this problem, because it recognises peers by their address.
- Peers and readers share one session pool and one per-address login limit.
- A session's mode, and so its limits, timeouts and the service in its log lines, is known only after the greeting.
