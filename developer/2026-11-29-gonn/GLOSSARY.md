# gonn glossary

Gonn operates a Usenet site. Its model distinguishes article identity, local availability, reader access, and the obligation to offer an article to a downstream peer.

## Language

### Site and participants

**Site** — One gonn installation participating in Netnews, with its own carried groups, history, and Path identity.

**Operator** — A person authorized to administer the local site, its peers, and its reader accounts through the gonn control interface.

**Transit** — Server-to-server receipt and onward delivery of already injected articles over NNTP.

**Peer** — Another Netnews site with an incoming feed agreement, an outgoing feed agreement, or both. Upstream and downstream describe its direction relative to this site.

**Peer login** — The primary credential pair for a configured peer identity. It can authenticate an authorized inbound transit session and manage that peer's subscription.

**Peer-management account** — A dedicated identity associated with one peer for subscription management through the API or app.

**NNRP** — The authenticated reader service. It provides group discovery, overview, and article retrieval, and later accepts posts.

**Reader account** — A local identity for NNRP with group access patterns. In the posting stage, the same patterns constrain which groups the account may post to.

**Injection** — Admission of a submitted post to Netnews as a new article with an established Message-ID and injection metadata.

### Articles and reader indexes

**Article** — One Netnews object with header fields and a body, identified by its Message-ID.

**Message-ID** — The case-sensitive identifier shared by every site, group membership, delivery reference, and withdrawal concerning an article.

**Newsgroup** — A named forum represented in the site's catalogue. A **carried group** is a group the operator includes in the site.

**Crosspost** — One article addressed to multiple groups. Each local group membership has its own article number.

**Article number** — An increasing local position assigned to one article within one newsgroup. Membership removal and expiry can leave gaps.

**Overview** — The group-indexed article summary used by readers to browse retained news efficiently. A row can temporarily outlive the article body.

**Path identity** — A site's name in the article's Path trace. Relays consult the trace to avoid sending articles back around a loop.

**Xref** — The article header carrying one site's group and article-number assignments.

### Feeds and subscriptions

**Feed agreement** — The configured relationship with one peer in one direction, covering article exchange and connection policy.

**Offer** — An NNTP proposal to transfer the article identified by a Message-ID. The receiving peer can request the body, refuse the offer, or defer it.

**Requested subscription** — The group patterns a downstream peer asks to receive, including requests currently outside its limits.

**Admin subscription limits** — The group selection boundaries that the site operator sets for a downstream's feed.

**Effective subscription** — The intersection of the requested subscription with the admin subscription limits. Its group matches govern selection when delivery work is queued.

**Outbound queue** — The time-bounded work for one downstream peer, identified by Message-ID. Delivery selection is fixed when the entry is queued, and a queued ID can outlive its article body.

### Storage and withdrawal

**Buffer** — A fixed-capacity circular article store, kept in one `*.cycbuff` file. New articles eventually overwrite the oldest records as the write position wraps around. The word *cycbuff* (from INN) names only that file and its on-disk format; operator-facing text and commands say *buffer*.

**Retired buffer** — A buffer closed to new writes whose remaining articles stay readable until they pass the ring horizon or the posting cutoff, or until an operator drain.

**Drain** — An operator action that force-expires every article in a selected buffer. Articles are never copied to another buffer.

**Metabuf** — A named, ordered group of member buffers that storage rules write to. It writes sequentially: one member at a time, moving on after one capacity of writes. [ADR](../2026-12-10-cycbuff-metabufs/adr/0001-sequential-metabufs.md)

**Current member** — The metabuf member that receives new articles. Its turn covers one capacity of writes from where it became current. An article that would exceed that goes to the next member.

**Ring horizon** — The newest article, in filing order, that a metabuf's active members have overwritten. A retired member's articles filed before it become unavailable, because the ring would already have overwritten them.

**Ready for removal** — The state of a retired buffer that no article references any longer. Its file can be deleted by hand, automatically, or by cleanup.

**Sync round** — One pass of the site-wide flusher that syncs every written buffer, then the metadata database, then every changed peer queue. A power loss leaves the stores agreeing up to the last finished round. [ADR](../2026-12-13-durability/adr/0001-consistency-not-durability.md)

**Admission state** — Whether the site takes new articles and posts: running, paused for low space or a full disk, or failed after a store could no longer be trusted. Readers are served in every state.

**Trash** — A storage outcome that accepts an article and remembers its Message-ID while discarding the body.

**Storage rule** — A group-pattern rule that selects one metabuf or trash for the entire article. The first matching rule wins.

**Storage token** — An opaque locator for a specific article record in a buffer. A token becomes stale when its record is overwritten.

**History** — The record of known Message-IDs used for duplicate suppression. A history entry can outlive the article body.

**Posting cutoff** — The maximum accepted age for a newly offered article, measured against its validated posting timestamp. The configured history window also sets this duration.

**Expiry** — Loss of article availability or removal of stale references under their respective retention policies. Buffer wraparound expires stored bodies automatically.

**Control article** — An article that requests a Netnews action such as creating a group, removing a group, or withdrawing another article.

**Withdrawal** — A cancel or supersede action that makes the entire target article unavailable under local policy. The target's group memberships do not define separate copies.

**Cancel** — A control request to withdraw a target Message-ID.

**Supersede** — A new article that requests local withdrawal of an earlier article. The replacement follows ordinary admission and relay rules under its own Message-ID.

**Cancel-Lock and Cancel-Key** — Article headers used to authorize withdrawal of a target under RFC 8315. Any one valid key and lock match satisfies the lock check.

**Owned-post withdrawal metadata** — The retained association between gonn's injected article, its authenticated poster, and the information gonn needs to generate a matching Cancel-Key. Its lifetime is configurable separately from history.

**Pending control** — A `newgroup`, `rmgroup` or `checkgroups` control message from a feed, waiting for the operator's review. At most one is pending per group, or per hierarchy scope for `checkgroups`; a newer one replaces it. [ADR](../2026-12-13-security-review/adr/0001-login-throttling-and-control-review.md)

**Checkgroups script** — The editable shell script that `gonn controlmsg checkgroups` prints for a pending `checkgroups`. Run as edited, it brings the carried groups inside the message's scope in line with the message.
