# ADR 0001: Legacy feeds without TLS and login

Status: accepted (2026-12-29). Amends decision 5, "No address allowlist", of [ADR 0001 of the security review](../../done/2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md).

## Context

gonn takes and sends feeds only over TLS, and knows a peer by its login. The reasons still hold: an address says little about who connects, and an unencrypted feed can be read and changed on its way.

INN is the most common peer, and its `innd` and `innfeed` have no TLS for feeds. A feed with INN needs stunnel on the INN host, with a certificate, a renewal hook and an open port. For many INN sites that is too much to ask, and so there is no feed at all.

## Decision

The operator reverses the earlier decision for feeds, for practical reasons, and knows that it makes them less secure.

1. A peer can be marked **legacy**. Its feeds, in and out, run without TLS and without a login. gonn knows it by its address, and it knows gonn by gonn's address.
2. The mark is for the whole peer. A legacy peer has no NNTP login, and a peer with a login is never let in by its address. So no feed falls back from one to the other.
3. A legacy peer is named by host names, addresses or small networks: at most a /24 for IPv4 and a /64 for IPv6. Names are allowed because INN sites are used to them, although whoever controls the DNS then decides who the peer is.
4. Legacy peers use the same port as everyone else, the STARTTLS one.
5. **No password ever crosses an unencrypted connection**, in either direction.
6. **Only feeds.** Readers over NNTP and everything on the web need a password, and so TLS. They never get in by address, also not from the address of a legacy peer. The other way round, the address takes nothing away: with TLS and a login, a reader or a web user from there is treated like any other. A legacy peer keeps its web account.

TLS with a login stays the default and what the handbook recommends.

## Alternatives

- **stunnel on the INN host,** as now. It stays, as the secure way.
- **A script that sets up the INN side.** Less work for the other side, but it still needs a certificate, stunnel and the other operator's trust in a script.
- **A port of its own for legacy peers.** A firewall could then tell them apart. Rejected: INN expects port 119, and peers and readers have just moved to one pair of ports.

## Consequences

- Anyone on the way can read a legacy feed, and change, drop or add articles in it. gonn cannot notice. Signed control messages are the exception.
- Whoever sends from the peer's address is the peer: another user of the same host or NAT, a later owner of the address, or whoever controls the DNS name.
- Groups that are not public must not go to a legacy peer. gonn cannot know which these are; the handbook says it.
- gonn must see the real addresses of its clients. Behind a proxy or a container network that hides them, legacy peers cannot be used.
