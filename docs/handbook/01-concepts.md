# 1. Concepts

This chapter gives you the model you need to run gonn. It names the parts of a site, shows how an article moves through them, and explains a few ideas that the later chapters rely on. Terms in **bold** are defined in the [glossary](../reference/glossary.md).

## What gonn is

gonn is a Usenet news server in the tradition of INN. One executable does everything: it exchanges articles with other news servers, stores them, serves them to newsreaders, accepts posts, and passes articles on.

A gonn installation is a **site**. A site has its own name in the Netnews `Path` header, its own list of carried newsgroups, its own article store, and its own peers and readers.

By default all of a site's state lives in one directory, the **site directory**. You name it with `--site` on every command, or once with the `GONN_SITE` environment variable; without either, it is the current directory. It has the settings, and in it the **storage directory** has all data. You can put the storage directory elsewhere, for example on a larger filesystem ([chapter 3](03-installing.md#initialize-the-site)). One daemon process serves one site directory, and it runs as an ordinary unprivileged user, the **daemon user**.

## The services

A running site offers up to three services. Each can be switched on or off, and each listens on addresses you choose.

| Service | Who uses it | Protocol | Default |
|---|---|---|---|
| NNTP | Other news servers (peers) and people with a newsreader | NNTP over TLS: implicit TLS or mandatory STARTTLS, `AUTHINFO USER/PASS`. [Legacy peers](08-peers.md#legacy-peers) feed without both | On, loopback only (ports 1563 and 1119); reader mode off |
| Management | Peer administrators, readers through a web interface, admins of the site, anybody who reads this handbook, Prometheus | HTTPS: a welcome page, web apps for peers, readers and [admins](20-admin-interface.md), JSON interfaces for peers and for readers, the handbooks, `/metrics` | Off (port 8443) |
| Metrics | Prometheus on a trusted network | Plain HTTP, no authentication | Off (port 9564) |

**Peers and readers share the NNTP service.** Every NNTP session starts in **transit mode**, for peers. A newsreader sends `MODE READER` first, which switches its session to **reader mode**. The mode decides which accounts a login is checked against and which commands work. `reader.enabled` decides whether `MODE READER` switches at all.

Every NNTP and HTTPS service uses the same TLS certificate. gonn never accepts a password over an unencrypted connection.

There is a fourth way in: the **control socket**, a Unix socket inside the site directory. Every administrative command (`gonn stats`, `gonn peer ...`, `gonn reader ...`) talks to the running daemon through it. Only the daemon user can use it.

## How an article moves through a site

```mermaid
flowchart LR
    accDescr: Diagram of the way of an article from an upstream peer or a reader to downstream peers and readers. The numbered list below describes each step.
    U[Upstream peer] -- "offer (IHAVE / CHECK)" --> A{Admission}
    R[Reader] -- POST --> A
    A -- refused or deferred --> X[Reply to sender]
    A -- accepted --> F[Filing]
    F --> C[(Buffer:<br/>article body)]
    F --> M[(Article store:<br/>history,<br/>article numbers)]
    F --> Q[(Outbound queue,<br/>one per downstream)]
    Q --> D[Delivery] --> P[Downstream peer]
    M --> N[Reader mode] --> RR[Readers]
    C --> N
```

1. **Offer.** An upstream peer offers an article by its Message-ID. gonn answers whether it wants it. It refuses an article it already knows, and defers one that another peer is sending at that moment. It cannot judge more than that: an offer has only the Message-ID.
2. **Admission.** gonn reads the article and checks its headers. An article for no carried group goes to [`junk`](07-groups.md#unknown-groups), or is rejected if that is off (except a [signed control message](07-groups.md#control-messages)). gonn rejects one that is too old or too large, and one whose `Path` already names the site. The [spam filter](19-spam-filter.md) looks at the rest; it reports what it finds, and drops articles only if you tell it to. It adds its own name to the `Path` of an article it accepts. A reader's post goes through the same checks, plus the reader's posting rules, and gets `.POSTED` in its `Path`.
3. **Filing.** gonn chooses a storage destination with the first matching **storage rule**. It writes the body to the current **buffer** of that **metabuf**. In the **article store** it records the Message-ID in **history**, where the body is, and an article number in each carried group the article names. Cancels and the messages that create and remove groups go into the [control groups](07-groups.md#the-control-groups) instead.
4. **Queueing.** For every downstream peer whose **effective subscription** matches at least one of the article's groups, gonn adds the Message-ID to that peer's **outbound queue**. This decision is made once, at arrival.
5. **Delivery.** gonn connects to each downstream peer that has work waiting, over several connections if there is much of it, and sends queued articles, the most recent part of the queue first. It sends the article as stored and never sends an article back to a site already in its `Path`.
6. **Reading.** Readers see the groups their account allows, browse overview, and fetch article bodies from the buffers.

## Ideas you will meet again

### Feed agreements have two directions

A **peer** is another news site. What it sends you and what you send it are two separate **feed agreements**, configured with separate commands and separate credentials:

- **Inbound:** the peer connects to your NNTP service and offers articles. You give it a login.
- **Outbound:** your site connects to the peer and offers articles. The peer gives you a login.

A peer can have one direction, the other, or both. Chapter 8 covers setting them up.

### Subscriptions are an intersection

What you send a downstream peer is decided by two group patterns:

- the **requested subscription**, which the peer manages, and
- the **admin subscription limits**, which you set.

A group is sent only if it matches both. The result is the **effective subscription**. A peer can ask for more than you allow; the extra patterns wait until you widen the limit. Chapter 9 covers this.

There is no inbound subscription in gonn. What an upstream sends you is up to the upstream; gonn files nothing outside your carried groups, except in `junk`, and in `spam` what the [spam filter](19-spam-filter.md) dropped.

### Storage is circular

Article bodies live in **buffers**: files of fixed size, created at full size up front. Buffers are grouped into **metabufs**, and a metabuf writes its buffers in turn, each new article after the previous one. When the last is full, writing goes round to the first and overwrites the oldest articles. How long an article stays available depends on the metabuf's total size and how fast articles arrive, not on a configured age.

A site starts with three metabufs of one buffer each: `default` with 1 GiB, `junk` with 256 MiB for [articles that name only unknown groups](07-groups.md#unknown-groups), and `spam` with 64 MiB for copies of [what the spam filter dropped](19-spam-filter.md#the-copies-in-spam). Chapter 6 explains how to size and grow metabufs, and how storage rules send different groups to different metabufs.

### Known is not the same as available

**History** remembers every Message-ID the site does not want to see again: of each article it accepted, and of each it decided against, for example because it is too old. So gonn can refuse a second offer before the transfer. It keeps an entry for at least the **history window** (90 days by default), and up to eight days longer, because it forgets history by the week. It does so even after the body has been overwritten. An article can therefore be known to the site but no longer readable. It can also stay listed in its groups for a moment after its body has gone.

An article older than the history window is rejected when it arrives, so one whose Message-ID gonn has forgotten cannot come back.

### Changes apply to new arrivals

Many decisions are made once, when an article arrives: which metabuf it goes to, which downstream peers it is queued for. Changing a storage rule or a subscription affects articles that arrive afterwards. It does not move stored articles or rewrite queues.

### Configuration lives on disk and in the daemon

Site settings are in `site.yaml`, storage in `storage.yaml`, carried groups in `groups.yaml`, reader accounts in `nnrp/readers.yaml`, and each peer in its own directory under `peers/`. The usual way to change them is through the running daemon with `gonn config set`, `gonn storage ...`, `gonn group ...`, `gonn peer ...`, and `gonn reader ...`. The daemon validates the change, applies it, and saves the file.

You can also edit the files by hand and run `gonn reload`. If the new settings are invalid, the daemon keeps running with the old ones. Chapter 5 covers configuration.

## The site directory

After `gonn init` and a first start, a site directory looks like this:

```text
/var/lib/gonn/
├── site.yaml                 site settings
├── tls/
│   ├── cert.pem              certificate chain (self-signed by default)
│   └── key.pem               private key
├── storage/                  the storage directory: all data
│   ├── default.cycbuff       1 GiB article buffer
│   ├── junk.cycbuff          256 MiB buffer for articles for unknown groups
│   ├── spam.cycbuff          64 MiB buffer for copies of dropped articles
│   ├── articles.pebble/      article store: history, article numbers, post ownership
│   └── metadata.sqlite       control messages waiting for review, creation times of groups,
│                             counts of unknown groups and of the spam filter
├── storage.yaml              buffers and storage rules
├── control-keys.yaml         the keys that sign control messages, and their groups
├── control-keys.gpg          the keys themselves
├── peers/                    one directory per peer
├── nnrp/                     reader accounts, message of the day
│   └── moderators            where posts to moderated groups go
├── run/
│   └── control.sock          control socket
├── .control-address          where commands find the control socket
└── .serve.lock               held while the daemon runs
```

Further files appear as you configure the site: `groups.yaml` (the carried-group catalogue), `junk-groups.txt` (the unknown groups that you decided against), `spam-rules.yaml` (your rules of the spam filter), `nnrp/readers.yaml`, `storage-proposed.yaml` (staged changes of the storage), and per-peer files. In `storage/`, `queues/` gets the peers' queues and `users/` the web readers' databases. Everything in the directory is private to the daemon user.

## See also

- [Installing a server](03-installing.md)
- [Glossary](../reference/glossary.md)
