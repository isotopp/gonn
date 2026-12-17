# 8. Adding peers

A **peer** is another news site you exchange articles with. Each peer relationship has two directions, and gonn configures them separately:

- **Inbound**: the peer connects to you and offers articles. You give it a login.
- **Outbound**: you connect to the peer and offer articles. It gives you a login.

A peer that only feeds you is inbound-only (an upstream). A peer you only feed is outbound-only (a downstream). Most peerings go both ways and need both. This chapter covers setting up each direction, testing, day-to-day control, and removing a peer. Chapter 9 covers which groups flow in each direction.

## Before you start

Agree on the following with the other site's administrator. [The peering request handout](../handouts/peers/peering-request.md) is a form you can send them.

| Item | Why it matters |
|---|---|
| Both sites' Path identities | gonn looks for the peer's in `Path` to avoid sending articles back where they came from; the peer looks for yours. |
| Directions | Inbound, outbound, or both. |
| Addresses and ports | Where each side connects, and whether it uses implicit TLS or STARTTLS. |
| Certificates | Whether each side's certificate is from a public CA or needs a CA file. |
| Logins | One per direction. Each side creates the login for connections it accepts. |
| Groups | Which hierarchies each side wants to receive. |
| Volume | So the receiving side can size its storage (chapter 6). |
| Contacts | Who to call when the feed stops. |

Make sure your own site is ready first:

- `path-identity` is set to your fully qualified Netnews name (chapter 5). The placeholder `gonn` must not reach other sites.
- The transit listener is reachable from the peer, if it will connect to you (chapter 3).
- Your certificate is valid for the name the peer will connect to (chapter 4).
- The groups you want to exchange are in your catalogue (chapter 7).

## Naming peers

**Name each peer after its Path identity, exactly as it appears in `Path`, in lowercase.** For a peer whose articles carry `Path: upstream.example.org!...`, the peer is `upstream.example.org`.

gonn uses the name for loop avoidance. When an article arrives, gonn queues it for every outbound peer whose subscription matches, except the peer it came from and any peer whose name appears in the article's `Path`. If the name does not match the Path identity, gonn sends articles back to the site that already has them. The peer refuses them as duplicates, but the traffic is wasted.

If you cannot name the peer that way, or it uses several names in `Path`, list them with `--path-identity` ([options](#2-create-the-agreement)). They then replace the peer's name in this check.

Peer names are 1 to 128 characters: lowercase letters, digits, dots, dashes, and underscores, starting with a letter or digit.

## Inbound: the peer feeds you

### 1. Create the login

Choose a username for the peer and create the inbound agreement. gonn prompts for the password without echoing it:

```sh
gonn peer inbound set --site /var/lib/gonn upstream.example.org upstream-feed
```

For a script, read the password from a file or from standard input:

```sh
umask 077
pwgen -s 32 1 > upstream.pw
gonn peer inbound set --site /var/lib/gonn upstream.example.org upstream-feed --password-file upstream.pw
```

`umask 077` keeps other users of the machine from reading the file.

gonn stores only an Argon2id verifier of the password. Usernames must be unique across all peers.

Inbound usernames and passwords are separate from reader accounts. A peer login works on the transit service, and on the management service to manage the peer's own subscription ([chapter 9](09-subscriptions.md#letting-the-peer-manage-its-own-request)). A reader login works only on the reader service.

### 2. Tell the peer how to connect

Send the peer:

- your host name and the transit port, with its TLS mode: implicit TLS (usually port 563) or STARTTLS (usually port 119);
- the username and password, through a channel other than the email that carries the rest;
- your CA certificate, if your certificate is not from a public CA.

gonn's transit service requires TLS in both modes. A peer that sends commands before STARTTLS gets `483 Encryption required`. After TLS, the peer must log in with `AUTHINFO USER` and `AUTHINFO PASS` within 20 seconds (`login.deadline`). Three failed logins close the connection.

Once logged in, the peer can use `IHAVE` or streaming (`MODE STREAM`, `CHECK`, `TAKETHIS`). The transit service offers no reading commands; a peer that tries `GROUP` gets `500 Command unavailable`, and one that tries `MODE READER` gets `502 Transit service only` and is disconnected. An idle session is closed after three minutes.

**A malformed `TAKETHIS` command ends the session.** The article follows the command at once, so when gonn cannot read the command line, for example because it is too long, it would take the lines of the article for commands. It answers `501` and closes the connection. A `TAKETHIS` before TLS or before login ends the session too ([details](../reference/nntp-responses.md#refused-takethis-commands)).

### 3. The peer configures its side

**Another gonn site** adds you as an outbound peer:

```sh
gonn peer outbound set --site /var/lib/gonn news.example.net news.example.net:563 upstream-feed
gonn peer subscription limit --site /var/lib/gonn news.example.net 'comp.*,sci.*'
gonn peer subscription request --site /var/lib/gonn news.example.net 'comp.*,sci.*'
```

**INN** needs a TLS tunnel: see [Peering with INN](#peering-with-inn).

### 4. Watch the first articles arrive

```sh
gonn stats --site /var/lib/gonn | grep '^articles'
```

`articles accepted` rises as the feed runs. A high `articles refused` count is normal at first: the peer offers articles you already have from other feeds. Articles whose `Path` already names your Path identity are refused too: they have been here before. `articles rejected` counts articles gonn will not take at all, usually because no group is carried, or because the article is too old or malformed. Articles over `articles.max-bytes` are rejected too, but not counted. A rejected article is transferred only once: gonn [remembers its Message-ID](09-subscriptions.md#your-catalogue-is-the-filter), and later offers count as `refused`. See chapter 17 if most articles are rejected.

## Outbound: you feed the peer

### 1. Get what you need from the peer

- Its host name, port, and TLS mode (implicit TLS or STARTTLS).
- A username and password it has created for you.
- Its CA certificate, if its certificate is not from a public CA.
- The groups it wants.

gonn always uses TLS for outbound feeds and verifies the peer's certificate before it sends the password. There is no plain-text mode.

### 2. Create the agreement

For a peer with a public certificate and implicit TLS:

```sh
gonn peer outbound set --site /var/lib/gonn downstream.example.com downstream.example.com:563 news-example-net
```

The options:

| Option | Meaning |
|---|---|
| `--tls-mode implicit` | Start TLS on connect. The default. |
| `--tls-mode starttls` | Connect in plain text, then send `STARTTLS` before anything else. |
| `--tls-ca <file>` | PEM file of CA certificates to trust for this peer instead of the system's. A relative path is relative to the site directory. |
| `--tls-name <name>` | The name to verify in the peer's certificate. Defaults to the host in the address. Use it when you connect by IP address or through a tunnel. |
| `--connections <n>` | The largest number of connections to open to the peer, 1 to 16. A new agreement has 4. |
| `--password-file <file>` | Read the password from a file, or `-` for standard input. |
| `--path-identity <name>` | A name the peer puts in `Path`, such as INN's `pathhost`, when it differs from the peer's name. Repeat it for several. It replaces the list; `--path-identity ''` clears it. `peer inbound set` takes it too, but needs the username and the password again; give the same ones to keep the login. |

For example, a peer with a private CA reached by address:

```sh
install -m 0600 -o gonn -g gonn downstream-ca.pem /var/lib/gonn/peers/downstream-ca.pem
gonn peer outbound set --site /var/lib/gonn downstream.example.com 192.0.2.10:563 news-example-net \
    --tls-ca peers/downstream-ca.pem --tls-name news.downstream.example.com
```

`set` replaces the address, username, and password. Options you leave out keep their previous values; pass an empty value, such as `--tls-name ''`, to clear one. To change options alone, give only the peer and the options. The address, username, and password then stay as they are, and gonn does not ask for the password:

```sh
gonn peer outbound set --site /var/lib/gonn downstream.example.com --connections 8
```

The outbound password is stored in plain text in the peer's `identity.yaml`, because gonn must send it. The file and its directory are readable only by the daemon user.

### 3. Choose the groups

**A new outbound agreement sends nothing.** Its subscription starts empty, and an empty pattern selects no groups. Set both the limit (what you allow) and the request (what the peer wants):

```sh
gonn peer subscription limit --site /var/lib/gonn downstream.example.com 'comp.*,sci.*,!comp.binaries.*'
gonn peer subscription request --site /var/lib/gonn downstream.example.com 'comp.*,sci.*'
```

gonn sends a peer the articles that match both. Chapter 9 explains limits and requests, and how a peer can manage its own request.

### 4. What gonn does

- Every article accepted after the subscription is set is queued for the peer if it matches, and none of the peer's Path identities (its name, unless set with `--path-identity`) is already in its `Path`. The tail entry and the entries after `.POSTED` do not count.
- gonn connects as soon as there is work, logs in, and offers articles. It uses streaming if the peer advertises it and `IHAVE` otherwise. A streaming connection keeps up to `GONN_OUTBOUND_WINDOW` (default 256) offers outstanding.
- gonn adds your Path identity to `Path` when it accepts an article, not when it sends one: `your-identity!!peer-identity!...` when the article's leftmost Path identity is one of the sending peer's, else `your-identity!.MISMATCH.peer-identity!...`. Readers see that `Path`, and outgoing articles keep it; they only lose your local `Xref`. Nothing else changes. A `.MISMATCH.` in `Path` from one of your peers usually means its `--path-identity` is not set to the name it puts in `Path`.
- gonn refuses an incoming article whose `Path` already names your Path identity, so an article that comes back around a loop is not stored again ([NNTP responses](../reference/nntp-responses.md#path)).
- One connection serves a peer with little traffic. While articles wait that no open connection has taken, gonn opens further ones, one after the other, up to the agreed number (`--connections`). Each article is offered on one connection at a time.
- A queue is kept in segments, each with the articles of up to an hour. gonn sends the newest segment first, and within a segment in order of arrival. So after an outage the peer gets recent news first and the backlog later. The [peer files reference](../reference/peer-files.md#the-queue) describes the files.
- A connection stays open while it has work and closes after 30 seconds idle.
- If a connection breaks, the others go on. The articles it had offered without a final reply are offered again after two seconds or later, one at a time and after all others, as one of them may have broken it.
- If the peer refuses a further connection, gonn goes on with those it has and tries another after a minute.
- If the peer is down, refuses the login, or fails TLS verification, gonn retries every two seconds. Queued articles wait for up to the peer's queue window, seven days by default.
- An article the peer defers (`431`, `436`) is offered again after two seconds or later. The others go first. But once [10,000 articles](../reference/peer-files.md#the-queue) wait for another try, the peer is offered only those, until it has taken or refused some.

**gonn logs an outbound connection that fails**, whether the peer is unreachable, fails TLS verification, or refuses the login, and the first one that works again:

```text
WARN outbound connection failed peer=downstream.example.com address=downstream.example.com:563 error="downstream authentication rejected (status 481)"
INFO outbound connection restored peer=downstream.example.com address=downstream.example.com:563
```

A further connection that fails while others are open has a message of its own, with the number of open ones:

```text
WARN additional outbound connection failed peer=downstream.example.com address=downstream.example.com:563 open=2 error="downstream greeting refused (status 400)"
```

[Choose the number of connections](#5-choose-the-number-of-connections) says what to do about it.

gonn retries every two seconds, but logs the same failure only once an hour, and a different one at most once a minute. The limits hold for each of the two messages. After you change the outbound agreement, the next failure is logged at once. A peer that takes the login but then breaks off or defers every article is not logged; it shows as a waiting count that grows while `accepted` stays still. Check the status after setting up a peer:

```console
$ gonn peer status --site /var/lib/gonn downstream.example.com
downstream.example.com
path identities: downstream.example.com
inbound: disabled
outbound: active (downstream.example.com:563 as news-example-net)
outbound connections: 1 open, at most 4
outbound queue: 0 waiting
outbound in flight: 0
```

Then compare the per-peer counters in `gonn stats`:

```console
$ gonn stats --site /var/lib/gonn | grep downstream
outbound downstream.example.com accepted: 1812
outbound downstream.example.com refused: 97
outbound downstream.example.com deferred: 0
outbound downstream.example.com not queued: 0
outbound downstream.example.com waiting: 0
outbound downstream.example.com open connections: 1
...
```

`accepted` counts articles the peer took, `refused` those it already had or did not want, and `deferred` those it asked you to send later. `not queued` counts articles gonn accepted for the peer but could not put in its queue, so the peer will not get them from you; it should stay at 0 (chapter 17).

To find the cause of a stuck feed, test the connection by hand from the gonn host with the same name and CA:

```sh
openssl s_client -connect downstream.example.com:563 -servername downstream.example.com -verify_return_error </dev/null
openssl s_client -connect downstream.example.com:119 -starttls nntp -verify_return_error </dev/null
```

If the peer runs INN, see [Peering with INN](#peering-with-inn).

### 5. Choose the number of connections

The default of 4 suits most peers. gonn opens a second connection only under a backlog, so a small feed stays on one whatever the number. More connections help in two cases:

- **The peer handles each connection on one thread and is slow to answer.** Several connections give it work for several threads.
- **The round trip is long.** Each connection has its own offers outstanding, so together they carry more per round trip.

They help little when the peer is near and fast, or when its disk or one shared lock sets the pace. [Chapter 14](14-performance.md#several-connections-to-a-peer) has measurements.

**Agree on the number with the peer.** Ask how many connections it accepts from you, and set that number or a lower one. Count every connection you make to it, also those of other programs. gonn never opens more than the agreed number.

```sh
gonn peer outbound set --site /var/lib/gonn downstream.example.com --connections 2
```

**See what is open.** `gonn peer status` shows the open connections beside the agreed number; `gonn stats` and the metric `gonn_outbound_connections` have the open number too. What it tells you:

| Open connections | Meaning |
|---|---|
| 0, nothing waiting | Normal: the last one closed after 30 seconds without work. |
| 0, articles waiting | The direction is paused, or gonn cannot connect or log in. Look for `outbound connection failed`. |
| Fewer than agreed | Normal, as long as the number of waiting articles stays small. If it grows, look for `additional outbound connection failed`. |
| The agreed number for hours, and more and more articles waiting | The peer does not keep up. Agree on more connections, or look for the limit at the peer (chapter 14). |

**`additional outbound connection failed`** means that the peer serves the open connections but another could not be opened. The `error` gives the reason. Most often the peer refused it because you have reached its limit. No article is lost or delayed by that, but the feed is slower than you agreed. If it is the limit, ask the peer to raise it, or set `--connections` to the number it allows, and the message stops.

## Setting up both directions

Each side creates the login for the connections it accepts. A safe order, with neither side losing articles:

1. Both sides set `path-identity` and add the groups to their catalogues.
2. Each side creates the **inbound** agreement for the other and sends over the login.
3. Each side creates the **outbound** agreement with the login it received, and sets the outbound subscription.
4. Each side checks `gonn peer status` and the `outbound` counters in `gonn stats`.
5. Post a test article in a test group on each side and read it on the other.

Articles accepted before step 3 are not queued for the new peer, so they are not sent. The peer gets them from its other feeds, or not at all; gonn does not backfill.

A quick end-to-end test, with `local.test` carried on both sides and in both subscriptions:

1. Post an article to `local.test` on your site (chapter 10, or any newsreader).
2. On your site, `gonn peer status` may show it waiting briefly; then `outbound <peer> accepted` in `gonn stats` goes up by one.
3. On the peer, the article is in `local.test`, with your Path identity in `Path`, after the peer's own.
4. Your site does not get it back: the peer's outbound counters for you do not change.

## Peering with INN

INN's `innd` and `innfeed` do not speak TLS for feeds, and gonn accepts and sends feeds only over TLS. Run stunnel on the INN host, once for both directions. In this example your gonn is `news.example.net`, and the INN site is `upstream.example.org`.

### Names on both sides

Each server skips a peer whose name is already in an article's `Path`, so the names must be the ones that appear there:

| On | Set | To |
|---|---|---|
| gonn | The peer's name, or its `--path-identity` | `pathhost` in INN's `inn.conf` |
| INN | The site name in `newsfeeds`, and the same `peer` name in `innfeed.conf` | gonn's `path-identity` |

### The tunnel

```ini
; stunnel.conf on the INN host

; innfeed -> gonn's implicit TLS port
[inn-to-gonn]
client = yes
accept = 127.0.0.1:10563
connect = news.example.net:563
verifyChain = yes
CAfile = /etc/ssl/certs/ca-certificates.crt
checkHost = news.example.net

; gonn -> innd
[gonn-to-inn]
accept = 563
connect = 127.0.0.1:119
cert = /etc/ssl/private/upstream.example.org.pem
```

If gonn's certificate is not from a public CA, put a copy of it, or of its CA's, in `CAfile`. `cert` holds INN's certificate and its private key.

### INN feeds gonn

Create the login on gonn (`gonn peer inbound set`, above) and give it to INN:

```text
# newsfeeds
news.example.net:comp.*,sci.*:Tm:innfeed!
innfeed!:!*:Tc,Wnm*:/usr/lib/news/bin/innfeed
```

```text
# innfeed.conf
peer news.example.net {
    ip-name: 127.0.0.1
    port-number: 10563
    username: upstream-feed
    password: <password>
}
```

Most INN installations already have an `innfeed!` line; keep theirs. `innfeed` uses streaming, and does not mind that gonn greets with `201`.

### gonn feeds INN

```text
# incoming.conf
peer news.example.net {
    hostname: "127.0.0.1"
    password: "<password>"
    patterns: "comp.*,sci.*"
}
```

`innd` picks the peer by its source address and then checks the password. Everything that comes through stunnel comes from `127.0.0.1`, so:

- anything else that connects to `innd` from `127.0.0.1` is taken for this peer too;
- if more than one peer uses the tunnel, give each its own stunnel service and source address (stunnel's `local` option).

On gonn, use the same password, and INN's certificate or its CA's if it is not from a public CA:

```sh
gonn peer outbound set --site /var/lib/gonn upstream.example.org upstream.example.org:563 news-example-net \
    --tls-ca peers/upstream-ca.pem
gonn peer subscription limit --site /var/lib/gonn upstream.example.org 'comp.*,sci.*'
gonn peer subscription request --site /var/lib/gonn upstream.example.org 'comp.*,sci.*'
```

Both directions were tested with INN 2.7.3 and stunnel 5.74, and with a prerelease of INN 2.8.0.

### What the two do differently

- **`Path` at INN has no `!!`.** gonn marks an article from a peer it recognises with `!!` (`news.example.net!!upstream.example.org!...`). INN 2.8.0 adds only its own name: `upstream.example.org!news.example.net!...`. Nothing is wrong with the feed.
- **Articles that name the receiver.** gonn refuses an article whose `Path` already names it. INN accepts one that names INN.
- **A dot in the last `Path` entry.** gonn refuses an article whose `Path` ends in a host name or other entry with a dot, such as `...!host.example`, which RFC 5536 does not allow; INN accepts and relays it. Old posting software may still write one. Such articles count as `rejected` in `gonn stats`, and gonn does not log them.
- **Moderated groups.** Both refuse an article from a peer to a moderated group they carry if it has no `Approved` header. Neither can tell whether an approval is genuine.

The [NNTP responses reference](../reference/nntp-responses.md#differences-from-inn) compares the replies, for readers too.

## Controlling a running feed

### Listing peers

```console
$ gonn peer list --site /var/lib/gonn
downstream.example.com	outbound
upstream.example.org	inbound,outbound
```

A peer with neither direction is listed as `inactive`.

### Pausing and resuming

Pause one direction, or both:

```sh
gonn peer pause --site /var/lib/gonn upstream.example.org inbound
gonn peer pause --site /var/lib/gonn downstream.example.com outbound
gonn peer pause --site /var/lib/gonn upstream.example.org
gonn peer resume --site /var/lib/gonn upstream.example.org
```

- **Inbound pause**: open sessions finish the transfers in progress and close. New logins get `400 Inbound feed temporarily unavailable`. Peers treat this as temporary and retry later.
- **Outbound pause**: gonn stops sending after transfers in progress finish. New articles are still queued, so nothing is lost while the pause lasts less than the queue window.

The pause state is saved in `identity.yaml` and survives a restart.

### Discarding queued articles

```console
$ gonn peer purge --site /var/lib/gonn downstream.example.com
Discard the 2 articles waiting for peer downstream.example.com (transfers in progress finish)? [y/N] y
Purged 2 waiting deliveries
```

`purge` deletes every article waiting for the peer. Transfers in progress finish. Use it after a long outage when the peer will catch up from elsewhere, or after narrowing a subscription (chapter 9). Pause the peer first if you want nothing sent while you decide.

### The queue window

Each outbound peer keeps queued articles for seven days by default. Older ones are not sent. `waiting` can count them [for a while longer](../reference/peer-files.md#the-queue). To change it, add `queue-window` to the `outbound` section of the peer's `identity.yaml` and reload:

```yaml
outbound:
  address: downstream.example.com:563
  username: news-example-net
  password: ...
  queue-window: 48h
```

```sh
gonn reload --site /var/lib/gonn
```

Use a Go duration, in hours for anything longer than a day. A short window suits a peer with other feeds; a long one suits a leaf that depends on you.

### Rotating credentials

Run `set` again with the new password. For inbound, the old password stops working at once; open sessions continue. Agree a time with the peer.

```sh
gonn peer inbound set --site /var/lib/gonn upstream.example.org upstream-feed
gonn peer outbound set --site /var/lib/gonn downstream.example.com downstream.example.com:563 news-example-net
```

## Removing a peer

Remove one direction:

```sh
gonn peer outbound remove --site /var/lib/gonn downstream.example.com
gonn peer inbound remove --site /var/lib/gonn upstream.example.org
```

Removing the inbound agreement closes the peer's sessions after their transfers finish and rejects its login. Removing the outbound agreement stops delivery. Neither deletes the queue or the subscription: if you add the outbound agreement again, the old subscription applies and queued articles still inside the window are sent. Purge first if you do not want that. A pause outlasts the removal too: if the direction was paused, the new agreement starts paused, and `gonn peer resume` starts it. On a terminal, both ask first.

A peer with neither direction stays in `peer list` as `inactive`, with its directory. Its dedicated management logins (chapter 9) still work until you remove them or the peer.

Remove the whole peer with `peer remove`. It discards the articles waiting for the peer itself, so there is no need to purge first:

```console
$ gonn peer remove --site /var/lib/gonn downstream.example.com
Remove peer downstream.example.com, discard its 12 waiting articles and 0 in transfer, and move peers/downstream.example.com/ to peers/.removed/? [y/N] y
removed peer downstream.example.com: discarded 12 waiting articles and 0 in transfer; its directory is now /var/lib/gonn/peers/.removed/downstream.example.com-20261214T093000Z
```

The daemon first drops the peer from the registry, so nothing more is queued for it and its inbound and management logins are refused. Then it closes the peer's sessions and stops delivery to it at once, cutting off transfers in progress, deletes its queue, and moves its directory, with its identity and subscription files, to `peers/.removed/<peer>-<UTC time>/`. gonn never loads that directory. The discarded articles are gone. On a terminal, `peer remove` and `peer purge` ask first and give the numbers `peer status` shows; `--yes`, or input that is not a terminal, skips the question ([confirmations](../reference/cli.md#confirmations)). You can add a peer of the same name again at once; it starts with an empty queue and the default subscription.

The backup keeps the agreements and subscription, not the queue. To bring a peer back as it was configured, move its directory back and reload:

```sh
mv /var/lib/gonn/peers/.removed/downstream.example.com-20261214T093000Z /var/lib/gonn/peers/downstream.example.com
gonn reload --site /var/lib/gonn
```

Delete old directories under `peers/.removed/` yourself once you are sure. Use `peer purge` instead when you want to empty a queue and keep the peer.

[The depeering handout](../handouts/peers/depeering.md) describes the order of steps for both sites.

## Checklist

- [ ] `path-identity` set; peer named after its Path identity
- [ ] Inbound: login created and sent separately from the connection details
- [ ] Outbound: agreement created with the right TLS mode, name, and CA
- [ ] Outbound subscription limit and request set; `peer subscription show` lists the groups you expect
- [ ] `gonn peer status` shows nothing stuck waiting
- [ ] Test article crossed in each direction
- [ ] Peer's contacts recorded

## See also

- [Subscriptions and unsubscriptions](09-subscriptions.md)
- [Peering request handout](../handouts/peers/peering-request.md) and [depeering handout](../handouts/peers/depeering.md)
- [Peer files reference](../reference/peer-files.md)
- [Monitoring](11-monitoring.md), for alerting on stuck queues
