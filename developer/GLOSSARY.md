# InterNetNews terminology

## Participants and traffic

**News site** — An installation participating in the exchange of news. In a newsfeeds entry, a **site name** is the local label for an article destination, which may also be a file or program.

**Peer** — Another server with which a site exchanges articles. An incoming peer has permission to offer articles. An outgoing peer is a destination for selected articles. Each direction has its own agreement.

**Reader** — A client using the reading service to browse groups, retrieve articles or submit a post. Its assigned identity and access policy determine which actions it can take.

**Posting, injection and relaying** — Posting is a user's submission. Injection prepares a post for its first entry into the news system. Relaying transfers an already injected article between sites.

**Feed** — A selection of articles for a destination. A channel feed sends a continuing stream of records to a program. A funnel combines the selections of named sites into one output.

**Offer** — A peer's proposal to transfer an article identified by Message-ID. A refusal settles the offer before the article body is transferred. A rejection can follow submission of the body. A deferral invites a later attempt.

**Backlog** — Work retained for later delivery to a particular outgoing peer. It can outlive the article it references.

## Articles and their addresses

**Article** — A news message with header fields and a body. A crosspost is one article addressed to multiple newsgroups.

**Message-ID** — The identifier carried by an article across sites. A reader can use it independently of the group currently selected.

**Article number** — A number assigned within a particular newsgroup at a site. Gaps survive cancellation and expiry.

**Xref** — The article header naming a site and the group/number pairs assigned there. **Path** names the sites traversed and informs loop suppression.

**Distribution** — An article header used to limit propagation to a configured audience. A distribution and a newsgroup are independent routing inputs.

**Storage token** — An opaque reference by which package consumers request a stored article. A token may cease to resolve after cancellation or expiry.

## Site records and policy

**Active file** — The local group catalogue with each group's high and low article numbers and status, including moderation and aliases.

**History** — The site's record of known Message-IDs. An ID can remain known after its article disappears.

**Overview** — A group-indexed summary of an article for browsing. A crosspost can have an overview entry at each of its local group/number pairs.

**Storage class** — The identifier of the storage rule applied on arrival. It can determine retention after the operator changes rules for future arrivals.

**TimeCAF** (`timecaf`) — An article storage method in which articles arriving in the same time interval and storage class share a CAF file. Periodic expiration governs retention.

**Cyclic buffer (cycbuff)** — A fixed-capacity article store used by CNFS (Cyclic News File System). New arrivals eventually overwrite the oldest articles, so the time an article remains available depends on traffic.

**Metacycbuff** — A named pool of one or more cyclic buffers. A CNFS storage rule selects this pool for incoming articles in its class.

**Wildmat** — The pattern language used to match names. In a newsfeeds subscription, an exclusion removes a matching group from consideration and a poison pattern can veto the whole crosspost.

**Control article** — An article carrying a Control header that requests an action such as cancellation or group creation. Local administrative commands are issued separately through ctlinnd.

**Auth group and access group** — Reader policy blocks that respectively establish an identity and grant it privileges. A group block in peer configuration groups defaults. A newsgroup is the named forum that carries articles.
