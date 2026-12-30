# 9. Subscriptions and unsubscriptions

"Subscription" means two things for a news operator, and this chapter keeps them apart:

- **What you send to a downstream peer.** gonn controls this with a per-peer subscription, which you and the peer set together.
- **What an upstream peer sends to you.** The upstream controls this on its side. You control what you accept with your catalogue.

## What you send to a downstream peer

### Limit, request, and effective subscription

Every outbound peer has two group patterns (pattern syntax: [chapter 7](07-groups.md#group-patterns)):

| Pattern | Set by | Meaning |
|---|---|---|
| **Limit** (`allowed`) | You | The groups you are willing to send this peer. |
| **Request** (`requested`) | The peer, or you on its behalf | The groups the peer wants. |

The **effective subscription** is what both select. gonn queues an article for the peer when at least one of its newsgroups is selected by both the limit and the request. A crosspost to `comp.lang.go` and `alt.test` is sent to a peer subscribed only to `comp.*`, with its full `Newsgroups` header.

Both patterns start empty, and an empty pattern selects nothing, so a new peer receives nothing until both are set.

The request may name groups outside the limit. They stay in the request but have no effect. If you later widen the limit, those groups start flowing without the peer having to ask again.

### Setting and viewing

```sh
gonn peer subscription limit --site /var/lib/gonn downstream.example.com 'comp.*,sci.*,!comp.binaries.*'
gonn peer subscription request --site /var/lib/gonn downstream.example.com 'comp.lang.*,sci.*'
```

```console
$ gonn peer subscription show --site /var/lib/gonn downstream.example.com
allowed: comp.*,sci.*,!comp.binaries.*
requested: comp.lang.*,sci.*
effective:
    allowed: comp.*,sci.*,!comp.binaries.*
    requested: comp.lang.*,sci.*
```

The `effective` block shows the patterns in use. It differs from the lines above it only after a hand edit that was not reloaded, or that failed to reload.

Each command replaces the whole pattern. To add a hierarchy, repeat the existing pattern with the addition.

**In the browser,** both patterns are on the settings page of the peer. While you type, it counts the groups of your catalogue that the pattern matches and names the first of them. Below that, it says which groups the peer gets with both.

### Changes apply to new arrivals

gonn decides whether to queue an article for a peer when the article arrives. A subscription change applies to articles that arrive after it:

- **Widening** does not send articles you already have. The peer must get those elsewhere.
- **Narrowing** does not remove articles already queued. They are still sent. To drop them, pause the peer, change the subscription, purge its queue, and resume. Change it before the purge: articles that arrive during the pause are still queued.

```sh
gonn peer pause --site /var/lib/gonn downstream.example.com outbound
gonn peer subscription limit --site /var/lib/gonn downstream.example.com 'comp.*,sci.*'
gonn peer purge --site /var/lib/gonn downstream.example.com
gonn peer resume --site /var/lib/gonn downstream.example.com outbound
```

The purge removes everything waiting, including articles that still match. That is usually acceptable for a peer that is keeping up, because its queue is short.

### Control messages

A peer gets cancels and the messages that create and remove groups by the groups they name, like any article. gonn files them in [control groups](07-groups.md#the-control-groups), but these do not count here:

- A peer that takes `comp.*` gets the `newgroup` for `comp.lang.go`, also if you carried no group in `comp.*` before, provided the message is genuine. A peer that takes only `comp.lang.c` does not.
- A pattern such as `control.*` or `control.cancel` selects nothing.

That is different for a program that **fetches** articles with a reader account and `NEWNEWS`: it needs the control groups ([chapter 10](10-readers.md#fetching-new-articles-with-a-program)).

### Unsubscribing a peer

| To stop sending | Do this |
|---|---|
| One hierarchy, by your decision | Add an exclusion to the limit, such as `!alt.binaries.*`, or remove it from the limit. |
| One hierarchy, at the peer's wish | Have the peer change its request, or change it for them. |
| Everything, for a while | `gonn peer pause <peer> outbound` |
| Everything, for good | Pause, purge, then `gonn peer outbound remove <peer>` (chapter 8). |

An empty limit or request also stops the feed while keeping the agreement:

```sh
gonn peer subscription request --site /var/lib/gonn downstream.example.com ''
```

### Letting the peer manage its own request

A downstream peer can view its subscription and change its request without asking you, over HTTPS. It cannot change your limit.

**1. Turn on the management listener.** It serves the subscription API, a small web app for the same purpose, and optionally Prometheus metrics (chapter 11). It uses the site's TLS certificate. The subscription app is at `/peers/` and is on by default (`web.peers`).

```sh
gonn config set --site /var/lib/gonn web.address '[::]:8443'
gonn config set --site /var/lib/gonn web.enabled true
```

Open the port in your firewall to the peers that will use it. The listener answers only HTTPS.

**2. Give the peer a login.** Two kinds of login work:

- The peer's **inbound feed login**, if it feeds you. It can read and change its own subscription.
- A **dedicated management login**, which can only read and change the subscription. Use this for peers you only feed, and for staff at the peer who should not have the feed password.

```sh
gonn peer user add --site /var/lib/gonn downstream.example.com downstream-admin
gonn peer user list --site /var/lib/gonn downstream.example.com
gonn peer user rotate --site /var/lib/gonn downstream.example.com downstream-admin
gonn peer user remove --site /var/lib/gonn downstream.example.com downstream-admin
```

`add` and `rotate` prompt for the password, or take `--password-file`. In the browser, the settings page of the peer has them under **Logins of its staff**. Usernames must be unique across all peers' feed and management logins. A login can reach only its own peer's subscription and statistics.

**3. Send the peer the instructions.** Fill in and send [the feed subscription handout](../handouts/peers/feed-subscription.md), and the login through a separate channel. It has the values of your site, and leads to the [handbook for peers](../peer/README.md), which your site serves at `/handbooks/peer/`. The handbook explains the app, the patterns, the statistics and the messages, and has a [guide for programs](../peer/client/README.md).

A peer's change takes effect at once, for new arrivals, exactly as if you had run `peer subscription request`. `peer subscription show` shows it.

**The app also shows the peer how its feed is doing:** how many articles wait for it, what its server answers and how fast, and whether you have paused it. Beside that it has numbers of your whole site: how many articles all peers together send, their size, and how fast your site answers. It names no other peer. On a site that only one or two peers feed, these sums [tell something about them](../reference/management-api.md#get-peersapiv1peerstatistics).

Turning `web.peers` or `web.enabled` off rejects all management logins at once, including requests already authenticated.

### Editing subscription files by hand

Each peer directory holds the patterns in `allowed.yaml` and `requested.yaml`:

```yaml
groups: comp.*,sci.*,!comp.binaries.*
```

After editing, run `gonn reload`. An invalid pattern fails the reload with a message naming the file, and the running subscription stays as it was:

```text
gonn: peer subscriptions in /var/lib/gonn/peers/downstream.example.com: allowed groups: invalid group pattern "comp*"
```

`effective.yaml` is written by gonn. Do not edit it. See the [peer files reference](../reference/peer-files.md).

## What an upstream peer sends you

### Your catalogue is the filter

gonn files an article in your groups only if at least one of them is in your catalogue ([chapter 7](07-groups.md)). Others go to [`junk`](07-groups.md#unknown-groups), where readers do not see them, or are rejected if `junk` is off. The one exception is a [signed control message](07-groups.md#signed-messages-take-effect-at-once). Removing a group from the catalogue stops accepting it at once; adding a group starts accepting it with the next new article.

But the check happens after the article has been transferred. gonn cannot tell from a Message-ID which groups an article is in, so an upstream that sends groups you do not carry costs you bandwidth for every article. With `junk` off, it gets `437 Article rejected: article has no carried newsgroup` for each.

You pay for each article once. gonn enters the Message-ID of an article in history, also if it was rejected or went to `junk`, and refuses the next offer before the transfer, also from another peer ([which rejections it remembers](../reference/nntp-responses.md#rejected-articles)). The first transfer cannot be avoided, since an offer has only the Message-ID.

This also means that **a group you add later does not get the articles from before**, for as long as history remembers them. Add a group before you ask for it, not after its articles have started to arrive.

So ask your upstream to send only what you carry.

**But ask for whole hierarchies where you follow one.** Most hierarchies announce a new group in that group alone. If your upstream sends you `comp.*`, the `newgroup` for a new group in `comp.*` comes too, and creates the group here. If it sends a list of single groups, that message never reaches you, and neither does the new group. The same holds for a gonn and an INN upstream.

### Tell the upstream what you do not want

The [junk list](07-groups.md#the-junk-list) keeps unwanted groups out of your list of proposals. It does not save the transfer: the peer still sends the articles. To save that, give the peer the list as exclusions:

```console
$ gonn group junk list --as-subscription --site /var/lib/gonn
!odd,!odd.*,!alt.binaries.*,alt.binaries.misc
```

This goes **at the end** of what you get from the peer. Here `alt.binaries.misc` is a group that you carry. gonn names it so that the peer goes on sending it.

- **A peer that runs gonn** has it in your request. You put the whole pattern there yourself, such as `*,!odd,!odd.*,!alt.binaries.*,alt.binaries.misc`, if you have a login for it ([below](#asking-an-upstream-to-change-your-feed)). Or the peer runs `gonn peer subscription request`.
- **A peer that runs INN** appends it to the patterns of your entry in `newsfeeds`, and runs `ctlinnd reload newsfeeds 'new exclusions'`. There the last pattern that matches counts, so the order matters. gonn prints it in an order that is right for both.

**Send it again when your junk list has changed,** or when you have created a group that the peer's list excludes. The peer has a copy, and does not learn of changes.

### Asking an upstream to change your feed

Tell the upstream which groups you want, as patterns, and from when. A message such as:

```text
Subject: Feed change for news.example.net

Please change the groups you send to news.example.net (Path identity
news.example.net) to:

    comp.*,sci.*,de.*,!de.alt.binaries.*

from <date>. We no longer carry alt.*. Thank you.
```

If the upstream runs gonn and has given you a management login, change it yourself, in its web app or with a program. The [handbook for peers](../peer/README.md) says how.

### Signs that an upstream sends too much

Compare the inbound counters in `gonn stats`:

- `articles junk` and `articles rejected` together close to or above `articles accepted` mean that most transferred articles are for groups you do not carry, too old, or over `articles.max-bytes`. `articles junk` has those for unknown groups that are not on your junk list.
- `articles refused` high is normal with several upstreams: they offer the same articles, and only the first transfer is accepted. Second offers of articles you rejected count here too.

In Prometheus, `rate(gonn_articles_total{decision=~"rejected|junk"}[1h])` shows the same (chapter 11).

**`articles spam` and `articles spam reported`** show how much spam comes, whatever the groups. `gonn spam list --peer <peer>` has examples to send to the upstream ([chapter 19](19-spam-filter.md#peers)).

## Checklist

- [ ] Every outbound peer has a limit you chose and a request it asked for
- [ ] `peer subscription show` lists what you expect
- [ ] Self-service peers have a management login and the handout
- [ ] Upstreams send only groups in your catalogue; `articles rejected` and `articles junk` are low

## See also

- [Adding peers](08-peers.md)
- [Group patterns](07-groups.md#group-patterns)
- [Handbook for peers](../peer/README.md) and [feed subscription handout](../handouts/peers/feed-subscription.md)
- [Management API reference](../reference/management-api.md)
- [Peer files reference](../reference/peer-files.md)
