# InterNetNews system stories

## Problem statement

A news administrator wants to operate a Usenet site. Other sites offer articles, readers browse a local collection and submit posts, and subscribing peers receive selected articles. A replacement in another programming language must interoperate with existing NNTP clients, peers, site configuration and package tools. A successful transfer, a successful post and successful delivery to every peer are three distinct events. A site can run transit alone, or add overview and reader service to the same article collection.

## Out of scope

This specification covers the three daemons and their package contracts. It treats companion tools, moderation mailers, hook programs and maintenance jobs as external participants with observable inputs and outputs. Choosing a language, internal data structures, scheduling model and work breakdown belongs to implementation planning.

## Who starts what

| Participant | Activation and responsibility | Handoff |
|---|---|---|
| innd | Normally rc.news starts the long-running master as the news user. It owns the shared NNTP listener (usually TCP 119), local injection stream and local administrative endpoint. A service manager can supply listening sockets on supported installations. | First matching incoming peer gets transit service. An unlisted client normally gets nnrpd on its existing connection. A peer may request MODE READER. Reader admission can be disabled. |
| nnrpd | Normally serves one connected reader handed over by innd. inetd can supply a connected socket too. In standalone mode (-D), nnrpd listens on its own endpoint and serves independent sessions. | Reads group, overview, history and article data. An eligible post goes to the local injection socket, a configured posting host, a moderator or the incoming spool according to policy. |
| innfeed | Typically innd starts it as a newsfeeds channel program. A funnel supplies an article reference, Message-ID and destination site names on standard input. An operator can also start it on a funnel file or existing backlog. | Initiates outbound NNTP connections, retrieves each referenced article and records delivery outcomes per peer. It needs no public NNTP listening port. |

A split deployment commonly assigns port 119 to nnrpd and 433 to innd. A dedicated implicit-TLS reader endpoint commonly uses 563. The service bound to the endpoint and its configuration determine its role. The TCP port alone does not grant peer or reader privileges.

## Follow one article

Suppose a peer sends an article addressed to two local groups. innd consults history, checks the article, files it and assigns a number in each group. History associates the Message-ID with a storage token. Overview, when enabled for those groups, makes both numbers browsable. The newsfeeds rules may select zero, one or several destinations. innfeed can send the article to one peer while retaining a backlog entry for another. When the body expires, history may still suppress another offer. A reader posting locally enters this same filing and routing path after injection. The glossary defines the identities at each step. [Shared glossary](../GLOSSARY.md)

## Reading order for ticket authors

| Contract | Owning stories | Evidence to carry into a ticket |
|---|---|---|
| Site layout, defaults, policy selection and reload | [Configuration](configuration.md) | File name, selection order, consumer and activation boundary |
| Inbound admission, transfer, filing, fan-out and control | [innd](innd.md) | Peer or local command, resulting state, emitted feed record |
| Delivery, replies, retry and backlog | [innfeed](innfeed.md) | Input record, peer transcript, eventual disposition |
| Identity, reading, article submission and moderation | [nnrpd](nnrpd.md) | Session permissions, command reply and article or mail visible afterwards |

The reference is this checkout at `29fe8001b7c51666a655f4d3d5634fb9da5a807b`. Use its linked manuals and configuration samples for the full option names, defaults, command variants and build-dependent features. For compatibility questions, run the same public-interface scenario against that revision and the replacement. Normalize generated IDs, host names, clocks and installation paths while preserving their relationships. A story is done when its suggested check passes through the integrated service and the affected system journey still passes. The checks below are proposed acceptance tests.

## Common acceptance fixture

Use an isolated site with a valid global configuration, the shipped minimal active catalogue (including control, control.cancel and junk), and two additional writable groups, example.one and example.two. Add a moderated or private group only for stories that require it. Configure a catch-all retaining storage class, a history method, reader overview, a listed incoming peer, an unlisted reader identity and two independently observable downstream peers. Use a unique Message-ID for each article unless the test deliberately reoffers one. Record replies, retrieved articles and delivery records. For feature-dependent checks, record which backend, hook or protocol extension was enabled. [Minimal active file](../../samples/active.minimal) · [Storage sample](../../samples/storage.conf)

## System acceptance stories

| ID | User story and acceptance criterion | Definition of done |
|---|---|---|
| SYS-01 | As an operator, I can start and stop the site as a unit, including helpers required by my chosen overview method. | Start with rc.news and ovsqlite enabled. Observe a functioning overview query, invoke start again and verify a single active master. Stop and confirm the endpoints and overview service close. |
| SYS-02 | As an operator sharing one port, I can serve readers and accept transfers under independent policies. | Connect from one listed address and one unlisted address. Transfer a fresh article from the first and retrieve it with GROUP and ARTICLE from the second. Repeat with noreader enabled and verify only the transfer succeeds. |
| SYS-03 | As a split-site operator, I can expose reader service independently of the transit endpoint. | Start a feed-only innd and standalone nnrpd on separate ports. Offer on the former, read on the latter, then stop the reader listener and transfer another article successfully. |
| SYS-04 | As a poster, I can submit one crosspost that readers in both groups and a subscribed downstream peer recognize as the same article. | Post to two writable groups with different high marks. Retrieve both group/number pairs and inspect the downstream article. Expect one Message-ID, both local numbers in Xref, the submitted body and one delivery to that peer. |
| SYS-05 | As a transit operator, I can propagate accepted news without maintaining reader overview. | Disable overview and reader handoff. Transfer a fresh article and verify its ID and body at the selected downstream peer. |
| SYS-06 | As a site operator, I can retain duplicate suppression longer than article availability. | Set retention shorter than the history remember interval, expire a dated article, and verify reader lookup fails while a repeat peer offer is refused. After the remember window and maintenance, verify the ID can be offered again. |
| SYS-07 | As an existing site, I can resume use of my groups, article numbers, tokens and remembered IDs across a daemon replacement. | Stop a reference site cleanly, start the replacement on a copy of its configured state, retrieve a crosspost by its previous numbers and token, refuse its duplicate, then accept a new article above both old high marks. Repeat for each supported backend combination in scope for the installation. |
| SYS-08 | As an operator, I can choose independent storage, history and overview methods. | For each configured profile, inject an article, find its token with grephistory, retrieve it with sm, and read its overview through NNTP. Repeat after restart. Include hisv6 and hissqlite and each installed overview method. |
| SYS-09 | As an operator, I can run expiration and rebuild group indexes with the package tools. | Seed one retained and one expired article. Run the configured daily expiry, then rebuild overview with makehistory on a copy. Retrieve the survivor by its original number and confirm the expired number is absent from LISTGROUP. |
| SYS-10 | As a batch operator, I can submit news without an online peer session. | Give rnews a batch containing two distinct articles. Verify both become readable and that replay leaves one local copy of each. |
| SYS-11 | As an operator using cancellation tombstones, I can remove an article while an existing reader continues to browse the group. | Enable expiretombstone and nnrpdcheckart on a non-self-expiring store. Browse two articles, remove one with sm -r and repeat OVER on the same connection. Only the survivor appears. Run expiry and verify the survivor is still retrievable. |
| SYS-12 | As a reader-site operator, I can delegate overview generation to overchan. | Enable useoverchan with its documented newsfeeds channel. Feed one crosspost and verify OVER eventually returns its ID at both assigned numbers. Run the same check with direct overview generation. |
| SYS-13 | As a storage operator, I can use a cyclic spool with bounded capacity. | File a known article into a small configured CNFS buffer. Fill it until it wraps. Verify the oldest token no longer retrieves its article and a recent token still retrieves the correct body. |
| SYS-14 | As an operator, I can apply class-based retention to articles filed under different policies. | Configure two retaining classes with different lifetimes and groupbaseexpiry disabled. Run expiry with articles of the same age in both classes. Verify only the short-lived article disappears and its remembered ID remains subject to the configured history interval. |
| SYS-15 | As an administrator, I can bootstrap a site with a coherent group catalogue. | Start from the shipped minimal active and newsgroups files, initialize the selected history and overview stores as documented for that method, and start the site. Create example.one via ctlinnd, submit its first article and retrieve it by number 1. |

Reference material for service boundaries and maintenance: [startup and shutdown](../../doc/pod/rc.news.pod), [installation](../../doc/pod/install.pod), [daily maintenance](../../doc/pod/news.daily.pod), [history](../../doc/pod/history.pod), [rebuilding indexes](../../doc/pod/makehistory.pod), [repository verification inventory](../../tests/TESTS).
