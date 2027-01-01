# 2. Planning a site

Some decisions are hard to change once a site exchanges articles. Make them before you install. This chapter is a checklist with the reasoning behind each item.

## The site's role

| Role | Transit | Readers | Typical peers |
|---|---|---|---|
| **Leaf** | Inbound from one or two upstreams; outbound only for local posts | Yes | Upstreams only |
| **Hub** | Many peers in both directions | Maybe | Several, both directions |
| **Transit only** | Both directions | No | Several |
| **Reader only** | Inbound only | Yes, to read; their posts stay on your site | One upstream |

gonn handles all of these with the same binary; the role decides whether you turn on reader mode, how much storage you need, and how many peers you manage. A leaf is the simplest start. A site can grow into a hub later.

## Names

### Path identity

Your **Path identity** is the name gonn adds to `Path` on every article it relays and the domain of the Message-IDs it generates. Choose a fully qualified domain name you control, such as `news.example.net`, and keep it for the life of the site:

- peers name you after it, and gonn uses peer names to avoid loops (chapter 8);
- other sites see it in every article's `Path`;
- reader posts fail until it is fully qualified (chapter 10).

### Host names and DNS

| Name | Used for |
|---|---|
| The server's host name, usually the same as the Path identity | Peers' and readers' connections; must be in the TLS certificate |
| Reverse DNS of the server's addresses | Some peers check it before accepting a feed |
| Reverse DNS of your readers' addresses | Appears in `Injection-Info` and `Path` of their posts |

Get a certificate for every name peers and readers will connect to (chapter 4). That usually means a certificate for `news.example.net`, and ideally using Let's Encrypt.

### Abuse contact

Decide on an address for complaints, set it as `mail-complaints-to` (chapter 10), and make sure someone reads it. Peers expect it, and it appears in every local post. Typically it is something like `abuse@news.example.net` or `news@example.net`.

## Listeners and ports

gonn's defaults are on loopback with non-standard ports, so a new site exposes nothing. This assumes gonn running in a container and then using `pasta` or similar things to connect these ports to outside addresses. 

Plan which listeners face the network:

| Service | Standard ports | gonn defaults | Faces |
|---|---|---|---|
| NNTP, for peers and readers | 563 (TLS), 119 (STARTTLS) | `127.0.0.1:1563`, `127.0.0.1:1119` | Peers and readers |
| Management HTTPS | any, e.g. 8443 | `127.0.0.1:8443` (off) | Peers who manage their subscriptions; readers, if you offer the [web interface](10-readers.md#the-web-interface-for-readers); Prometheus |
| Metrics HTTP | any, e.g. 9564 | `127.0.0.1:9564` (off) | Prometheus only, never the internet |

**Peers and readers use the same two ports.** A session starts in transit mode, for peers, and a newsreader switches it to reader mode with `MODE READER`, as with INN. So one host name and the standard ports serve both. Readers are off until you turn on `reader.enabled` (chapter 10).

NNTP requires TLS. Offer implicit TLS (563) to everyone, and STARTTLS (119) for peers and newsreaders that need it. The one exception are the feeds of [legacy peers](08-peers.md#legacy-peers), whom you allow one by one; they use port 119.

## Hardware

### Disk

Disk is the main cost. Plan for:

- **Buffers.** Retention × daily volume, plus 20 % (chapter 6). Text-only feeds are modest; feeds with binaries are orders of magnitude larger. Ask your upstream what it sends per day. If you do not know your volume, start a site with a modest buffer, measure `gonn_accepted_bytes_total` for a week, then size properly.
- **Metadata.** The article store, `articles.pebble`, grows with the number of articles in history (90 days by default), including those gonn rejected. Plan 100 MB for each million articles, and 1 GB more for its logs and the tables it is rewriting ([measurements](14-performance.md#size-of-the-article-store)).
- **The file for searches.** About 130 MB for each million articles in the buffers, and twice that while gonn makes it again. Plan 300 MB for each million. It can be [switched off](12-maintenance.md#the-header-file-for-searches).
- **Headroom** for one more buffer while you replace another (chapter 6).
- **Spare room.** Keep the filesystem **below 80 % full, buffers included**. The article store rewrites its files in the background, and writes the new ones before it deletes the old. So choose the filesystem at least a quarter larger than everything on it.

Use SSD or NVMe. gonn syncs the buffers, the article store and the peer queues about once a second, and files no article while the article store syncs its log. Spinning disks should do for small feeds, but nobody has measured them. All data lives in one directory, `paths.storage`, which can be on another filesystem than the settings ([chapter 3](03-installing.md#initialize-the-site)). Individual buffers cannot be placed on different filesystems: use one large volume, or a RAID or LVM volume across disks.

### CPU and memory

gonn is light. On a recent 18-core laptop it filed over 50,000 small articles per second from one connection, and relayed over 24,000 per second to another gonn over loopback ([chapter 14](14-performance.md#reference-figures)). A few cores and a few GB of RAM carry a full text feed. The article store takes 256 MiB to 1 GiB of memory for its cache, depending on the number of cores, and up to 128 MiB more ([chapter 6](06-storage.md#the-article-store)). The spam filter takes about 30 MB. Memory also grows with the number of sessions and the outbound window: each outbound connection, of which a peer has up to 4 by default, can hold up to `GONN_OUTBOUND_WINDOW` (256) articles in memory. Chapter 14 covers tuning.

### Operating system

Linux or macOS. Linux is the production target. [NetBSD](03-installing.md#netbsd) is a best effort, without tests. Use a filesystem that supports `fallocate` (ext4, XFS) so buffers are allocated up front.

## Groups and peers

- **Which hierarchies** will you carry? Build the catalogue from your upstream's `active` file (chapter 7).
- **Local groups** (`local.*`, or your organisation's hierarchy): who may post, and should they leave the site? Keep them out of outbound subscriptions if not.
- **Upstreams**: who will feed you, and can you get a full feed of the groups you want? Two upstreams give resilience.
- **Downstreams**: who will you feed, and will they manage their own subscriptions (chapter 9)?
- **Retention targets** per kind of group, which decide the buffer layout (chapter 6).

## Policies

Write these down before you turn on reader mode:

- who can have an account, and how you hand out passwords;
- acceptable use, and what you do about abuse (chapter 10);
- what your readers' posts reveal (their IP address), and whether that is acceptable for your users;
- how long you keep logs;
- whether you drop spam, and who looks at what was dropped ([chapter 19](19-spam-filter.md)).

## Checklist

- [ ] Role chosen
- [ ] Path identity chosen (fully qualified, permanent)
- [ ] DNS and reverse DNS in place; certificate covers every name
- [ ] Abuse address set up and read
- [ ] Port plan: which listeners face which network
- [ ] Disk sized from measured or estimated volume, on SSD
- [ ] Hierarchies and local groups decided
- [ ] Upstreams and downstreams contacted
- [ ] Reader policies written

## See also

- [Concepts](01-concepts.md)
- [Installing a server](03-installing.md)
- [Setting up storage](06-storage.md)
- [Adding peers](08-peers.md)
