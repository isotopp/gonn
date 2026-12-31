# 8. Adding peers

A **peer** is another news site you exchange articles with. A peering has two directions, and gonn sets them up separately. A direction is named after who connects:

- **Inbound**: the peer connects to you and offers articles. You give it a login.
- **Outbound**: you connect to the peer and offer articles. It gives you a login.

**The side that accepts the connections creates the login.** The exception is a [legacy peer](#legacy-peers), whose feeds have neither login nor TLS. A peer that only feeds you is inbound-only (an upstream), and one you only feed is outbound-only (a downstream). Most peerings go both ways and need both.

This chapter has six recipes, step by step. In all of them your site is `ourside.example.com`, running gonn, and the peer is `theirside.example.com`, running gonn or INN:

| Recipe | Who connects | The peer runs |
|---|---|---|
| [A: they feed us](#recipe-a-theirside-feeds-ourside) | theirside → ourside | gonn |
| [B: we feed them](#recipe-b-ourside-feeds-theirside) | ourside → theirside | gonn |
| [C: INN feeds us](#recipe-c-inn-feeds-ourside) | theirside → ourside, through stunnel | INN |
| [D: we feed INN](#recipe-d-ourside-feeds-inn) | ourside → theirside, through stunnel | INN |
| [E: INN feeds us, not encrypted](#recipe-e-inn-feeds-ourside-without-tls) | theirside → ourside | INN |
| [F: we feed INN, not encrypted](#recipe-f-ourside-feeds-inn-without-tls) | ourside → theirside | INN |

**With INN, take C and D if you can.** E and F need less work on the INN side, but anybody on the way can read and change the articles. [Legacy peers](#legacy-peers) says what else they cost.

Each step says on which side it runs. Steps for theirside are what you send its administrator; for INN, the [INN peer handout](../handouts/peers/inn-peer.md) has those of C and D on one page, and the [handout for legacy feeds](../handouts/peers/inn-legacy-peer.md) those of E and F. In A to D, both sites have certificates from a public CA, ideally from Let's Encrypt (chapter 4). After the recipes come the details of an outbound agreement, the control of a running feed, and removing a peer. Chapter 9 covers which groups flow in each direction.

**In the browser,** the [admin interface](20-admin-interface.md) does what the `gonn peer` commands of these recipes do. **Peers**, **Add a peer** sets up the first direction, and the page of its settings has the other one, the groups and the rest. gonn can make up the password for a feed to you. It shows it once, so copy it before you leave the page. Two things are not there: [`--tls-ca`](#options) needs the command, since it names a file on the server, and the [queue window](#the-queue-window) is an edit of `identity.yaml` and a reload.

## Before you start

Agree on the following with the other site's administrator. [The peering request handout](../handouts/peers/peering-request.md) is a form you can send them.

| Item | Why it matters |
|---|---|
| Both sites' Path identities | Each side names the other after it, to avoid sending articles back where they came from ([Names](#names)). |
| Directions | Inbound, outbound, or both. |
| Host names and ports | Where each side connects. The recipes use implicit TLS on port 563. |
| Logins | One per direction. Each side creates the login for the connections it accepts. |
| Groups | Which hierarchies each side wants to receive. |
| Volume | So the receiving side can size its storage (chapter 6). |
| Contacts | Who to call when the feed stops. |

On ourside, before the first recipe:

1. `path-identity` is `ourside.example.com`, your fully qualified Netnews name ([chapter 3](03-installing.md#set-the-sites-name)). The placeholder `gonn` must not reach other sites.
2. The NNTP service listens on `[::]:563`, and the firewall lets the peer in ([chapter 3](03-installing.md#open-the-nntp-service-to-the-network)). Readers use the same port, so nothing changes here when you add them. Only needed if the peer connects to you.
3. The certificate is from a public CA and valid for `ourside.example.com` ([chapter 4](04-tls.md#lets-encrypt-with-certbot)).
4. The groups you want to exchange are in your catalogue (chapter 7). The recipes use `comp.*` and `sci.*`, and `local.test` for a test article.

A peer running gonn needs the same on its side, with its own name.

## Names

**Name each peer after its Path identity, exactly as it appears in `Path`, in lowercase.** For a peer whose articles carry `Path: theirside.example.com!...`, the peer is `theirside.example.com`.

gonn uses the name for loop avoidance. It queues an article for every outbound peer whose subscription matches, except the peer it came from and any peer whose name appears in the article's `Path`. If the name does not match the Path identity, gonn sends articles back to the site that already has them. The peer refuses them as duplicates, but the traffic is wasted.

If you cannot name the peer that way, or it uses several names in `Path`, list them with `--path-identity` ([options](#options)). They then replace the peer's name in this check.

Peer names are 1 to 128 characters: lowercase letters, digits, dots, dashes, and underscores, starting with a letter or digit.

## Recipe A: theirside feeds ourside

theirside runs gonn and connects to ourside.

**1. On ourside: create theirside's login.** Make a password and create the inbound agreement, with the username `theirside`:

```sh
umask 077
pwgen -s 32 1 > theirside-inbound.pw
gonn peer inbound set --site /var/lib/gonn theirside.example.com theirside --password-file theirside-inbound.pw
```

Without `--password-file`, gonn prompts for the password without echoing it. `umask 077` keeps other users of the machine from reading the file. gonn stores only an Argon2id verifier of the password. Usernames must be unique across all peers, and are separate from reader accounts.

**2. On ourside: send theirside the details.**

- host `ourside.example.com`, port `563`, implicit TLS;
- username `theirside`;
- the password, through a channel other than the email with the rest, such as a phone call or a message in another app.

**3. On theirside: create the outbound agreement and choose the groups.** With the password in `ourside-outbound.pw`:

```sh
gonn peer outbound set --site /var/lib/gonn ourside.example.com ourside.example.com:563 theirside \
    --password-file ourside-outbound.pw
gonn peer subscription limit --site /var/lib/gonn ourside.example.com 'comp.*,sci.*,local.test'
gonn peer subscription request --site /var/lib/gonn ourside.example.com 'comp.*,sci.*,local.test'
```

**A new outbound agreement sends nothing** until both the limit and the request are set; chapter 9 explains them.

**4. On theirside: check the connection.** Post an article to `local.test`, then:

```console
$ gonn peer status --site /var/lib/gonn ourside.example.com
ourside.example.com
path identities: ourside.example.com
spam filter: check
inbound: disabled
outbound: active (ourside.example.com:563 as theirside)
outbound connections: 1 open, at most 4
outbound queue: 0 waiting
outbound in flight: 0
```

`outbound connection failed` in theirside's log names the reason if nothing connects ([log messages](#log-messages)).

**5. On ourside: watch the articles arrive.**

```sh
gonn stats --site /var/lib/gonn | grep '^articles'
```

`articles accepted` rises as the feed runs, and the test article is in `local.test`. [What the inbound counters mean](#what-the-inbound-counters-mean) explains the others.

## Recipe B: ourside feeds theirside

ourside connects to theirside, which runs gonn. This is recipe A with the sides swapped.

**1. On theirside: create ourside's login**, with the username `ourside`:

```sh
umask 077
pwgen -s 32 1 > ourside-inbound.pw
gonn peer inbound set --site /var/lib/gonn ourside.example.com ourside --password-file ourside-inbound.pw
```

**2. On theirside: send ourside the details**: host `theirside.example.com`, port `563`, implicit TLS, username `ourside`, and the password by another channel.

**3. On ourside: create the outbound agreement and choose the groups.** With the password in `theirside-outbound.pw`:

```sh
gonn peer outbound set --site /var/lib/gonn theirside.example.com theirside.example.com:563 ourside \
    --password-file theirside-outbound.pw
gonn peer subscription limit --site /var/lib/gonn theirside.example.com 'comp.*,sci.*,local.test'
gonn peer subscription request --site /var/lib/gonn theirside.example.com 'comp.*,sci.*,local.test'
```

**4. On ourside: check the connection.** Post an article to `local.test`, then run `gonn peer status --site /var/lib/gonn theirside.example.com` and compare the counters:

```console
$ gonn stats --site /var/lib/gonn | grep theirside
outbound theirside.example.com accepted: 1
outbound theirside.example.com refused: 0
outbound theirside.example.com deferred: 0
outbound theirside.example.com not queued: 0
...
outbound theirside.example.com waiting: 0
outbound theirside.example.com open connections: 1
```

`accepted` counts articles the peer took, `refused` those it already had or did not want, and `deferred` those it asked you to send later. `not queued` counts articles gonn accepted for the peer but could not put in its queue; it should stay at 0 (chapter 17).

**5. On theirside: check that the test article arrived** in `local.test`, with `ourside.example.com` in its `Path`.

## Both directions between two gonn sites

Run recipe A and recipe B. In this order, neither side loses articles it means to send:

1. Both sides set `path-identity` and add the groups to their catalogues.
2. Each side creates the inbound login for the other and sends it over (step 1 and 2 of both recipes).
3. Each side creates its outbound agreement and subscription (step 3).
4. Each side posts a test article to `local.test` and reads the other's.

Articles accepted before step 3 are not queued for the new peer, so they are not sent. The peer gets them from its other feeds, or not at all; gonn does not backfill. Each side's own article does not come back to it: the other side sees its name in `Path` and does not offer it.

## Peering with INN

INN's `innd` and `innfeed` have no TLS for feeds, and gonn takes and sends feeds only over TLS, except for a [legacy peer](#legacy-peers). stunnel on the INN host closes the gap, one service for each direction:

```text
ourside.example.com (gonn)                theirside.example.com (INN)
┌─────────────────────┐                   ┌─────────────────────────────────────────────┐
│ transit :563 ◄──────┼────── TLS ────────┼── stunnel [innfeed-to-gonn] ◄── innfeed     │
│                     │                   │     127.0.0.1:10563                         │
│ outbound ───────────┼────── TLS ────────┼─► stunnel [gonn-to-innd] :563 ──► innd :119 │
└─────────────────────┘                   └─────────────────────────────────────────────┘
```

The INN steps assume Debian's or Ubuntu's packages `inn2` and `stunnel4`: INN's files in `/etc/news/`, its programs in `/usr/lib/news/bin/`, its logs in `/var/log/news/`, and stunnel's files in `/etc/stunnel/`. An INN built from source has them under `/usr/local/news/` instead. The steps were worked out with INN 2.7.3 and stunnel 5.74, and with a prerelease of INN 2.8.0. Run them as root; INN's files belong to the user `news`.

### Names on both sides

Each server skips a peer whose name is already in an article's `Path`, so each names the other the way it appears there:

| On | Set | To |
|---|---|---|
| ourside (gonn) | The peer's name | `theirside.example.com`, INN's `pathhost` in `/etc/news/inn.conf` |
| theirside (INN) | The site in `newsfeeds`, and the `peer` in `innfeed.conf` | `ourside.example.com`, gonn's `path-identity` |

If INN's `pathhost` is not `theirside.example.com`, use `--path-identity` on ourside ([options](#options)).

### On theirside: set up stunnel

Both recipes need this once.

1. **Install stunnel.**

   ```sh
   apt install stunnel4
   ```

2. **Get a certificate** for `theirside.example.com` from Let's Encrypt, with any certbot method that suits the host, for example:

   ```sh
   certbot certonly --standalone -d theirside.example.com
   ```

   stunnel reads it from `/etc/letsencrypt/live/theirside.example.com/`. It runs as root, so the files can stay where certbot keeps them.

3. **Write `/etc/stunnel/gonn.conf`:**

   ```ini
   ; Tunnels between INN and the gonn site ourside.example.com.
   ; systemd starts stunnel and expects it to stay in the foreground.
   foreground = yes
   pid =

   ; innfeed -> gonn's implicit-TLS port, with ourside's certificate checked
   [innfeed-to-gonn]
   client = yes
   accept = 127.0.0.1:10563
   connect = ourside.example.com:563
   verifyChain = yes
   CAfile = /etc/ssl/certs/ca-certificates.crt
   checkHost = ourside.example.com

   ; gonn -> innd
   [gonn-to-innd]
   accept = 563
   connect = 127.0.0.1:119
   cert = /etc/letsencrypt/live/theirside.example.com/fullchain.pem
   key = /etc/letsencrypt/live/theirside.example.com/privkey.pem
   ```

   Recipe C needs only the first service and recipe D only the second; keep both if you peer both ways. If `nnrpd` already serves readers with TLS on port 563, give `[gonn-to-innd]` another port, such as `1563`, and tell ourside. If `innd` listens only on one address (`bindaddress` in `inn.conf`), connect to that address instead of `127.0.0.1`.

4. **Start it**, now and at every boot:

   ```sh
   systemctl enable --now stunnel@gonn
   ```

   `stunnel@gonn` reads `/etc/stunnel/gonn.conf`. `journalctl -u stunnel@gonn` has its log.

5. **Restart it after each renewal**, so it uses the new certificate. Create `/etc/letsencrypt/renewal-hooks/deploy/stunnel-gonn`:

   ```sh
   #!/bin/sh
   systemctl restart stunnel@gonn
   ```

   ```sh
   chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/stunnel-gonn
   ```

   A restart breaks the tunnel's connections for a moment; innfeed and gonn connect again by themselves.

6. **Let ourside in.** For recipe D, open port 563 to ourside, for example with nftables:

   ```sh
   nft add rule inet filter input ip saddr <ourside's address> tcp dport 563 accept
   ```

7. **Check both services.** From theirside, the first one reaches gonn:

   ```console
   $ printf 'QUIT\r\n' | nc 127.0.0.1 10563
   201 gonn ready
   205 Connection closing
   ```

   gonn's greeting means the tunnel and ourside's certificate work. If nothing comes back, `journalctl -u stunnel@gonn` names the reason, such as a failed certificate check. ourside checks the second one with `openssl s_client -connect theirside.example.com:563 -verify_return_error </dev/null`, which ends in INN's greeting.

### Recipe C: INN feeds ourside

**1. On ourside: create theirside's login and send the details**, as in [recipe A](#recipe-a-theirside-feeds-ourside), steps 1 and 2. innfeed connects through the tunnel, so theirside needs only the username and the password.

**2. On theirside: add ourside to `/etc/news/newsfeeds`:**

```text
ourside.example.com:comp.*,sci.*,local.test:Tm:innfeed!
```

The feed goes to innfeed, which most INN installations already have an entry for:

```text
innfeed!:!*:Tc,Wnm*:/usr/lib/news/bin/innfeed
```

Keep the existing `innfeed!` entry; add this one only if there is none.

**3. On theirside: add ourside to `/etc/news/innfeed.conf`**, pointing at the tunnel:

```text
peer ourside.example.com {
    ip-name: 127.0.0.1
    port-number: 10563
    username: theirside
    password: "<password>"
}
```

innfeed uses streaming by default, and gonn takes it.

**4. On theirside: check the files and load them.**

```sh
inncheck
ctlinnd reload newsfeeds 'add ourside.example.com'
ctlinnd flush innfeed!
```

`ctlinnd flush innfeed!` starts a new innfeed that reads `innfeed.conf`, while the old one finishes.

**5. Check the feed.** Post an article to `local.test` on theirside. On ourside, `gonn stats --site /var/lib/gonn | grep '^articles'` shows it accepted, and it is in `local.test`. On theirside, `/var/log/news/innfeed.status` shows the peer `ourside.example.com` and its connection.

### Recipe D: ourside feeds INN

**1. On theirside: add ourside to `/etc/news/incoming.conf`.** innd picks a peer by its source address. Everything that comes through the tunnel comes from `127.0.0.1`:

```text
peer ourside {
    hostname: "127.0.0.1"
    password: "<password>"
    patterns: "comp.*,sci.*,local.test"
}
```

Make a password with `pwgen -s 32 1`. innd asks for it with `AUTHINFO`, and takes any username with it; tell ourside to use `ourside`.

**2. On theirside: load it, and send ourside the details.**

```sh
inncheck
ctlinnd reload incoming.conf 'add ourside.example.com'
```

Send ourside: host `theirside.example.com`, port `563` (or the one chosen in [stunnel's setup](#on-theirside-set-up-stunnel)), implicit TLS, username `ourside`, and the password by another channel.

**3. On ourside: create the outbound agreement and choose the groups**, exactly as in [recipe B](#recipe-b-ourside-feeds-theirside), step 3.

**4. Check the feed.** Post an article to `local.test` on ourside, and see it counted as in recipe B, step 4. On theirside it is in `local.test`; `grep ourside /var/log/news/news.notice` shows innd's connections from the peer.

**Anything else that connects to innd from `127.0.0.1` is taken for ourside too.** Newsreaders on the INN host should connect to its host name, not to `localhost`. If several gonn sites feed this INN, give each its own stunnel service, port and source address (stunnel's `local` option), and its own `hostname` in `incoming.conf`.

### Both directions with INN

Run [the stunnel setup](#on-theirside-set-up-stunnel) once, then recipe C and recipe D, in the order of [both directions between two gonn sites](#both-directions-between-two-gonn-sites).

### When it does not work

| What you see | Where to look |
|---|---|
| ourside: `outbound connection failed`, connection refused or timed out | stunnel on theirside is not running, or the firewall blocks 563: `systemctl status stunnel@gonn` |
| ourside: `outbound connection failed` with a certificate error | theirside's certificate is not valid for `theirside.example.com`, or has expired. Check it with `openssl s_client` from ourside. |
| ourside: `outbound connection failed`, `authentication rejected (status 481)` | The password in `incoming.conf` differs, or its `hostname` is not `127.0.0.1`. innd logs the refusal in `/var/log/news/news.notice`. |
| ourside gets nothing from theirside, and `innfeed.status` shows no connection | `journalctl -u stunnel@gonn` on theirside: a failed check of ourside's certificate shows there. Then innfeed's messages in `/var/log/news/news.notice` and `news.err`, such as a refused login. |
| ourside: many `articles rejected` | ourside does not carry the groups; see [the inbound counters](#what-the-inbound-counters-mean). |

### What the two do differently

- **`Path` at INN has no `!!`.** gonn marks an article from a peer it recognises with `!!` (`ourside.example.com!!theirside.example.com!...`). INN 2.8.0 adds only its own name: `theirside.example.com!ourside.example.com!...`. Nothing is wrong with the feed.
- **Articles that name the receiver.** gonn refuses an article whose `Path` already names it. INN accepts one that names INN.
- **A dot in the last `Path` entry.** gonn refuses an article whose `Path` ends in a host name or other entry with a dot, such as `...!host.example`, which RFC 5536 does not allow; INN accepts and relays it. Old posting software may still write one. Such articles count as `rejected` in `gonn stats`, and gonn does not log them.
- **Moderated groups.** Both refuse an article from a peer to a moderated group they carry if it has no `Approved` header. Neither can tell whether an approval is genuine.
- **The greeting.** gonn greets a peer with `201`; innfeed does not mind.

The [NNTP responses reference](../reference/nntp-responses.md#differences-from-inn) compares the replies, for readers too.

## Legacy peers

A **legacy peer** feeds you, or gets its feed from you, without TLS and without a login. gonn knows it by its address, and it knows you by yours. This is how INN sites have always fed each other.

Use it only if the other side can do neither TLS nor a login, for example because nobody there can run stunnel. Otherwise take the recipes A to D.

### What a legacy peer costs

- **Everybody on the way can read the articles, and change, drop or add some.** gonn cannot notice. The exception is a [signed control message](07-groups.md#control-messages), whose signature gonn checks.
- **Whoever has the address is the peer.** That can be another user of the same host, any host behind the same router with NAT, or a later owner of the address. If you give a host name, it is also whoever controls that name in the DNS.
- **Groups that are not public must not go there.** gonn cannot know which these are. Leave them out of the peer's [limit](09-subscriptions.md).

What it does not change:

- Only the feed goes by address. Readers and the web always need TLS and a login, also from the address of a legacy peer.
- No password crosses an unencrypted connection. gonn sends none to a legacy peer, and refuses one from it.
- The peer can still choose its groups in the web app, with a [management login](09-subscriptions.md#letting-the-peer-manage-its-own-request) over HTTPS.

The mark is for the whole peer: its feeds are legacy in both directions, or in neither. One with a login is never let in by its address.

### Before a legacy feed

1. **Agree on the hosts.** Each side needs the host names or the fixed addresses from which the other connects. That can be another address than the one it listens on. If a host has IPv4 and IPv6, the other side needs both.
2. **Open the STARTTLS listener**, if the peer feeds you. Legacy peers use the same port as everybody else, 119, never the one for implicit TLS ([chapter 3](03-installing.md#open-the-nntp-service-to-the-network)):

   ```sh
   gonn config set --site /var/lib/gonn nntp.starttls '[::]:119'
   ```

3. **Let the peer through the firewall.** If port 119 serves nobody else, open it to the peer's addresses only, and to everybody just port 563:

   ```sh
   nft add rule inet filter input ip saddr <theirside's address> tcp dport 119 accept
   ```

4. **Make sure that gonn sees the real addresses.** Before gonn there must be no proxy, and no container network that hides them ([chapter 18](18-containers.md#legacy-peers-and-the-network)). [The check in recipe E](#recipe-e-inn-feeds-ourside-without-tls) shows it.

The recipes are for INN. The files for its side are also in [`docs/examples/inn/`](../examples/inn/), and the [handout for legacy feeds](../handouts/peers/inn-legacy-peer.md) has its steps on one page. The paths and the [names](#names-on-both-sides) are those of [Peering with INN](#peering-with-inn).

### Recipe E: INN feeds ourside without TLS

**1. On ourside: say where theirside connects from.**

```sh
gonn peer legacy inbound set --site /var/lib/gonn theirside.example.com theirside.example.com
```

The first name is the peer, named after its Path identity. After it come one or more [host names, addresses or networks](#host-names-addresses-and-networks). If INN's `pathhost` is not the peer's name, add `--path-identity <pathhost>`.

**2. On theirside: check that ourside knows the address.** On the host that runs INN:

```console
$ printf 'CAPABILITIES\r\nQUIT\r\n' | nc ourside.example.com 119
201 gonn ready
101 Capability list follows
VERSION 2
STARTTLS
IHAVE
STREAMING
.
205 Connection closing
```

`IHAVE` and `STREAMING` are there only if gonn takes the address for a legacy peer's. Without them, see [below](#when-a-legacy-feed-does-not-work).

**3. On theirside: add ourside to `/etc/news/newsfeeds`:**

```text
ourside.example.com:comp.*,sci.*,local.test:Tm:innfeed!
```

Most INN installations have an entry for innfeed already. Keep it, and add this one only if there is none:

```text
innfeed!:!*:Tc,Wnm*:/usr/lib/news/bin/innfeed
```

**4. On theirside: add ourside to `/etc/news/innfeed.conf`**, without `username` and `password`:

```text
peer ourside.example.com {
    ip-name: ourside.example.com
    port-number: 119
}
```

**5. On theirside: check the files and load them.**

```sh
inncheck
ctlinnd reload newsfeeds 'add ourside.example.com'
ctlinnd flush innfeed!
```

**6. Check the feed.** Post an article to `local.test` on theirside. On ourside, `gonn stats --site /var/lib/gonn | grep '^articles'` shows it accepted. On theirside, `/var/log/news/innfeed.status` shows the peer and its connection.

### Recipe F: ourside feeds INN without TLS

**1. On theirside: add ourside to `/etc/news/incoming.conf`**, without `password`:

```text
peer ourside {
    hostname: "ourside.example.com"
    patterns: "comp.*,sci.*,local.test"
}
```

`hostname` is the host that ourside connects from. It can also be an address, or several of either with commas between them. If the entry has a password, INN asks gonn for it, and nothing is transferred.

**2. On theirside: load it.**

```sh
inncheck
ctlinnd reload incoming.conf 'add ourside.example.com'
```

innd's port, 119, must be open to ourside.

**3. On ourside: create the feed and choose the groups.**

```sh
gonn peer legacy outbound set --site /var/lib/gonn theirside.example.com theirside.example.com
gonn peer subscription limit --site /var/lib/gonn theirside.example.com 'comp.*,sci.*,local.test'
gonn peer subscription request --site /var/lib/gonn theirside.example.com 'comp.*,sci.*,local.test'
```

The second name is the host to connect to. Another port than 119 goes after it, as in `theirside.example.com:1119`. `--connections` and `--path-identity` mean the same as [for other peers](#options).

**4. Check the feed.** Post an article to `local.test` on ourside, and see it counted as in [recipe B](#recipe-b-ourside-feeds-theirside), step 4.

### Host names, addresses and networks

| Entry | Example | Limits |
|---|---|---|
| Host name | `news.example.org` | gonn takes all its IPv4 and IPv6 addresses. Not `localhost`. |
| Address | `192.0.2.25`, `2001:db8:25::25` | Not a loopback, link-local, multicast or broadcast address |
| Network | `192.0.2.0/28`, `2001:db8:25::/64` | Written with its first address. At most a /24 for IPv4 and a /64 for IPv6 |

`peer legacy inbound set` replaces the whole list, so give all entries each time. Two legacy peers cannot have the same address: gonn refuses an entry that overlaps another peer's.

**An address is the safer choice** if it does not change, as the DNS then has no say in who may feed you. A host name saves work if it does change:

- gonn looks a name up when you enter it, at the start, on `gonn reload`, and every 15 minutes. So after a move it can take 15 minutes until gonn knows the new address; `gonn reload` is faster.
- If the lookup fails, the last answer holds for a day. After that the name stands for no address, and the peer cannot feed you until the DNS works again.
- If the names of two legacy peers lead to the same address, it belongs to neither of them, and gonn logs `legacy peers share an address`. If one of them has the address as an address or network, it keeps it, and the name of the other does not get it.
- An answer with more than 32 IPv4 or 32 IPv6 addresses counts as a failed lookup.
- gonn never asks which name belongs to an address, so reverse DNS does not matter.

gonn connects to the address that the DNS gives at that moment. INN does not follow a change at once. If your address changes, theirside must load `incoming.conf` again, and flush innfeed.

### See which peers are legacy

```console
$ gonn peer list --site /var/lib/gonn
downstream.example.com	outbound
theirside.example.com	legacy,inbound,outbound	theirside.example.com
$ gonn peer status --site /var/lib/gonn theirside.example.com
theirside.example.com
path identities: theirside.example.com
spam filter: check
inbound: active (legacy, from theirside.example.com)
outbound: active (theirside.example.com:119 legacy)
outbound connections: 0 open, at most 4
outbound queue: 0 waiting
outbound in flight: 0
```

`gonn stats` has a line `legacy peer <peer>` for each direction, and the metric `gonn_legacy_peer` is 1 for it. At each start gonn warns of every such peer:

```text
WARN legacy peer: its feeds run without TLS and login peer=theirside.example.com inbound-from=theirside.example.com outbound=theirside.example.com:119
```

### When a legacy feed does not work

theirside to ourside:

| What theirside sees | Cause |
|---|---|
| No connection to port 119 | `nntp.starttls` is still on loopback, or a firewall is in the way |
| `483 Encryption required` | gonn does not know the address. theirside connects from another one than you entered, perhaps from its IPv6 address; the DNS has not answered yet; or something hides the address. Look for `lookup of a legacy peer's host failed` and `legacy peers share an address` in gonn's log. Also: innfeed sends a login. Take it out of `innfeed.conf`. |
| `400 Inbound feed temporarily unavailable` | You have paused the peer |
| `400 Too many connections of this peer` | It has a quarter of `GONN_MAX_SESSIONS` open, 64 of 256 |
| Nothing is wrong any more, and still nothing comes | innfeed waits longer after each failure: half a minute at first, then twice as long each time, up to an hour (`max-reconnect-time` in `innfeed.conf`). It keeps the articles meanwhile. `ctlinnd flush innfeed!` starts a new one, which tries at once. |

ourside to theirside: the articles wait in the queue, and gonn tries again every two seconds. `outbound connection failed` in its log has the reason:

| Error in the log | Cause |
|---|---|
| `status 480` … `the peer wants a login, which a legacy feed never sends` | There is a `password` in ourside's entry in `incoming.conf`. theirside must take it out and load the file again. |
| `status 483` … `the peer wants TLS` | theirside takes feeds only over TLS. Make it [a normal peer](#change-a-legacy-peer-to-a-normal-one). |
| `status 502` … `the peer takes no feed from the address of this site` | No entry in `incoming.conf` has your address. Compare it with the one from which your server really connects, IPv4 and IPv6, and let theirside load the file again. |
| `connection refused`, `i/o timeout` | innd is not running, it listens on another port, or a firewall is in the way |

### Change a legacy peer to a normal one

Once the other side has TLS and a login, change the peer. Prepare the logins as in recipes A to D, then on ourside:

```sh
gonn peer legacy inbound remove --site /var/lib/gonn theirside.example.com --yes
gonn peer legacy outbound remove --site /var/lib/gonn theirside.example.com --yes
gonn peer inbound set --site /var/lib/gonn theirside.example.com theirside --password-file theirside-inbound.pw
gonn peer outbound set --site /var/lib/gonn theirside.example.com theirside.example.com:563 ourside \
    --password-file theirside-outbound.pw
```

Leave out the direction you do not have. The subscription and the waiting articles stay. Articles that arrive between `legacy outbound remove` and `outbound set` are not queued for the peer, so run the commands one right after the other.

In the browser, the settings page of the peer has a button for the change, both ways. It ends the feeds, and then has the forms for the new ones.

The way back is the same with the commands exchanged: `peer inbound remove` and `peer outbound remove`, then the `legacy` ones. gonn refuses to mix the two kinds, and names what to remove first.

To end the feed altogether, remove both directions, or the whole peer with [`gonn peer remove`](#removing-a-peer). theirside takes ourside out of its three files and loads them as in the recipes.

## Details of an agreement

### Options

`gonn peer outbound set` takes these options:

| Option | Meaning |
|---|---|
| `--tls-mode implicit` | Start TLS on connect. The default. |
| `--tls-mode starttls` | Connect in plain text, then send `STARTTLS` before anything else; usually on port 119. |
| `--tls-ca <file>` | PEM file of CA certificates to trust for this peer instead of the system's. A relative path is relative to the site directory. Not needed for a certificate from a public CA. |
| `--tls-name <name>` | The name to verify in the peer's certificate. Defaults to the host in the address. Use it when you connect by IP address. |
| `--connections <n>` | The largest number of connections to open to the peer, 1 to 16. A new agreement has 4. |
| `--password-file <file>` | Read the password from a file, or `-` for standard input. |
| `--paused` | Pause the feed with this change. A new one then sends nothing until you run [`gonn peer resume`](#pausing-and-resuming), so you can choose its groups first. |
| `--path-identity <name>` | A name the peer puts in `Path`, such as INN's `pathhost`, when it differs from the peer's name. Repeat it for several. It replaces the list; `--path-identity ''` clears it. `peer inbound set` takes it too, but needs the username and the password again; give the same ones to keep the login. |

`set` replaces the address, username, and password. Options you leave out keep their previous values; pass an empty value, such as `--tls-name ''`, to clear one. To change options alone, give only the peer and the options. The address, username, and password then stay as they are, and gonn does not ask for the password:

```sh
gonn peer outbound set --site /var/lib/gonn theirside.example.com --connections 8
```

**In the browser,** the page of a peer leads to its settings. If you change the host, the port, the TLS mode, the name in the certificate or the login name there, you have to type the password again. **The web never sends a stored password to another place:** otherwise somebody with an open browser of yours could have it sent to a server of their own. The command does not ask, since whoever may run it can read the file.

gonn uses TLS for every feed that has a login, and verifies the peer's certificate before it sends the password. There is no plain-text mode for these. A feed without TLS is that of a [legacy peer](#legacy-peers), and has no password. The outbound password is stored in plain text in the peer's `identity.yaml`, because gonn must send it. The file and its directory are readable only by the daemon user.

### What gonn expects of a peer

A peer's session stays in transit mode: it never sends `MODE READER`. gonn's NNTP service requires TLS, also on the STARTTLS port: a peer that sends commands before `STARTTLS` gets `483 Encryption required`, unless it is a [legacy peer](#legacy-peers). After TLS, the peer must log in with `AUTHINFO USER` and `AUTHINFO PASS` within 20 seconds (`login.deadline`). Three failed logins close the connection.

Once logged in, the peer can use `IHAVE` or streaming (`MODE STREAM`, `CHECK`, `TAKETHIS`). Transit mode offers no reading commands; a logged-in peer that tries `GROUP` gets `500 Command unavailable`. `MODE READER` after a peer login gets `502 Already logged in as a peer`, and the connection closes. An idle session is closed after three minutes.

**A malformed `TAKETHIS` command ends the session.** The article follows the command at once, so when gonn cannot read the command line, for example because it is too long, it would take the lines of the article for commands. It answers `501` and closes the connection. A `TAKETHIS` before TLS or before login ends the session too ([details](../reference/nntp-responses.md#refused-takethis-commands)).

A peer login works in transit mode, and on the management service to manage the peer's own subscription ([chapter 9](09-subscriptions.md#letting-the-peer-manage-its-own-request)). A reader login works only in reader mode, after `MODE READER`; in transit mode it gets `481`.

### What the inbound counters mean

`articles accepted` in `gonn stats` rises as a feed runs. A high `articles refused` count is normal at first: the peer offers articles you already have from other feeds. Articles whose `Path` already names your Path identity are refused too: they have been here before. `articles rejected` counts articles gonn will not take at all, because it is too old or malformed, or because no group is carried and [`junk`](07-groups.md#unknown-groups) is off or its junk list has the groups. `articles junk` counts those in `junk`. `articles spam` counts what the [spam filter](19-spam-filter.md) dropped, and `articles spam reported` what it only reported; the second kind is in `accepted` too, or in `junk`. The peer counts a dropped article as accepted, so its numbers can be higher than yours. Articles over `articles.max-bytes` are rejected too, but not counted. A rejected article is transferred only once: gonn [remembers its Message-ID](09-subscriptions.md#your-catalogue-is-the-filter), and later offers count as `refused`. See chapter 17 if most articles are rejected.

### What gonn does with an outbound feed

- Every article accepted after the subscription is set is queued for the peer if it matches, and none of the peer's Path identities (its name, unless set with `--path-identity`) is already in its `Path`. The tail entry and the entries after `.POSTED` do not count.
- gonn connects as soon as there is work, logs in, and offers articles. It uses streaming if the peer advertises it and `IHAVE` otherwise. A streaming connection keeps up to `GONN_OUTBOUND_WINDOW` (default 256) offers outstanding.
- gonn adds your Path identity to `Path` when it accepts an article, not when it sends one: `your-identity!!peer-identity!...` when the article's leftmost Path identity is one of the sending peer's, else `your-identity!.MISMATCH.peer-identity!...`. Readers see that `Path`, and outgoing articles keep it; they only lose your local `Xref`. Nothing else changes. A `.MISMATCH.` in `Path` from one of your peers usually means its `--path-identity` is not set to the name it puts in `Path`.
- gonn refuses an incoming article whose `Path` already names your Path identity, so an article that comes back around a loop is not stored again ([NNTP responses](../reference/nntp-responses.md#path)).
- One connection serves a peer with little traffic. While articles wait that no open connection has taken, gonn opens further ones, one after the other, up to the agreed number (`--connections`). Each article is offered on one connection at a time.
- A queue is kept in segments, each with the articles of up to an hour. gonn sends the newest segment first, and within a segment in order of arrival. So after an outage the peer gets recent news first and the backlog later. The [peer files reference](../reference/peer-files.md#the-queue) describes the files.
- A connection stays open while it has work and closes after 30 seconds idle.
- If a connection breaks, the others go on. The articles it had offered without a final reply are offered again after two seconds or later, one at a time and after all others, as one of them may have broken it.
- If the peer refuses a further connection, gonn goes on with those it has and tries another after a minute.
- If the peer is down, refuses the login, or fails TLS verification, gonn retries every two seconds. It waits up to a minute for the answer to a login, since the peer may [delay it after failures](15-security.md#failed-logins-and-the-lockout). Queued articles wait for up to the peer's queue window, seven days by default.
- An article the peer defers (`431`, `436`) is offered again after two seconds or later. The others go first. But once [10,000 articles](../reference/peer-files.md#the-queue) wait for another try, the peer is offered only those, until it has taken or refused some.

### Log messages

**gonn logs an outbound connection that fails**, whether the peer is unreachable, fails TLS verification, or refuses the login, and the first one that works again:

```text
WARN outbound connection failed peer=theirside.example.com address=theirside.example.com:563 step=login error="downstream authentication rejected (status 481)"
INFO outbound connection restored peer=theirside.example.com address=theirside.example.com:563
```

The second line comes when the peer has answered an offer, not already when it takes the login. After a session that failed, it comes when the peer has answered offers and no session has failed for half a minute.

A peer that takes the login and then hangs, or closes the connection in the middle, has a message of its own:

```text
WARN outbound session failed peer=theirside.example.com address=theirside.example.com:563 step=timeout error="downstream streaming replies timed out"
```

`step` says [where it failed](../reference/metrics.md#failed-connections-to-a-peer). `gonn peer status` and the page of the peer in the admin interface show the latest failure, also those that are not in the log.

A further connection that fails while others are open has a message of its own, with the number of open ones:

```text
WARN additional outbound connection failed peer=theirside.example.com address=theirside.example.com:563 open=2 step=connect error="downstream greeting refused (status 400)"
```

[Choosing the number of connections](#choosing-the-number-of-connections) says what to do about it.

gonn retries every two seconds, but logs the same failure only once an hour, and a different one at most once a minute. The limits hold for the failures of the peer and for those of further connections apart. For a session that fails, they hold also when the peer has worked in between: some peers break off at one article and take all others. After you change the outbound agreement, the next failure is logged at once. A peer that takes some articles each time before it breaks off is logged at most once an hour. One that defers every article is not logged: `deferred` in `gonn stats` grows, while `accepted` stays still.

To find the cause of a stuck feed, test the connection by hand from the gonn host. For a legacy peer, see [its own table](#when-a-legacy-feed-does-not-work).

```sh
openssl s_client -connect theirside.example.com:563 -servername theirside.example.com -verify_return_error </dev/null
openssl s_client -connect theirside.example.com:119 -starttls nntp -verify_return_error </dev/null
```

### Choosing the number of connections

The default of 4 suits most peers. gonn opens a second connection only under a backlog, so a small feed stays on one whatever the number. More connections help in two cases:

- **The peer handles each connection on one thread and is slow to answer.** Several connections give it work for several threads.
- **The round trip is long.** Each connection has its own offers outstanding, so together they carry more per round trip.

They help little when the peer is near and fast, or when its disk or one shared lock sets the pace. [Chapter 14](14-performance.md#several-connections-to-a-peer) has measurements.

**Agree on the number with the peer.** Ask how many connections it accepts from you, and set that number or a lower one. Count every connection you make to it, also those of other programs. gonn never opens more than the agreed number. **As the receiver, gonn takes at most a quarter of its `GONN_MAX_SESSIONS` from one peer:** 64 by default, which is enough for every gonn site. Tell a peer with another program that number if it opens many (`max-connections` in `innfeed.conf`), and with a lower `GONN_MAX_SESSIONS` tell every peer. A login over it gets `400 Too many connections of this peer`; the other connections go on.

```sh
gonn peer outbound set --site /var/lib/gonn theirside.example.com --connections 2
```

**See what is open.** `gonn peer status` shows the open connections beside the agreed number; `gonn stats` and the metric `gonn_outbound_connections` have the open number too. What it tells you:

| Open connections | Meaning |
|---|---|
| 0, nothing waiting | Normal: the last one closed after 30 seconds without work. |
| 0, articles waiting | The direction is paused, or gonn cannot connect or log in. Look for `outbound connection failed`. |
| Fewer than agreed | Normal, as long as the number of waiting articles stays small. If it grows, look for `additional outbound connection failed`. |
| The agreed number for hours, and more and more articles waiting | The peer does not keep up. Agree on more connections, or look for the limit at the peer (chapter 14). |

**`additional outbound connection failed`** means that the peer serves the open connections but another could not be opened. The `error` gives the reason. Most often the peer refused it because you have reached its limit. No article is lost or delayed by that, but the feed is slower than you agreed. If it is the limit, ask the peer to raise it, or set `--connections` to the number it allows, and the message stops.

### The spam filter and a peer

`spam filter: check` in `gonn peer status` means that the modes of the [spam filter](19-spam-filter.md) hold for what the peer sends. For a peer that you trust, let gonn only report:

```sh
gonn peer spam --site /var/lib/gonn theirside.example.com report
```

The status then says `spam filter: report`. `gonn peer spam <peer> check` goes back. In the browser, the page of the peer has a button for it. **gonn does not tell the peer about a dropped article:** the reply is that of an accepted one. If a peer asks where an article went, `gonn spam show <message-id>` knows, and so does the page **Spam hits** ([chapter 19](19-spam-filter.md#peers)).

## Controlling a running feed

### Listing peers

```console
$ gonn peer list --site /var/lib/gonn
downstream.example.com	outbound
theirside.example.com	inbound,outbound
```

The page **Peers** in the browser has the same list, with what waits for each. A peer with neither direction is listed as `inactive`. A [legacy peer](#see-which-peers-are-legacy) has `legacy` before its directions, and a third column with where it connects from.

### Pausing and resuming

Pause one direction, or both. In the browser, the page of the peer has a button for each direction, and one that [empties the queue](#discarding-queued-articles).

```sh
gonn peer pause --site /var/lib/gonn theirside.example.com inbound
gonn peer pause --site /var/lib/gonn theirside.example.com outbound
gonn peer pause --site /var/lib/gonn theirside.example.com
gonn peer resume --site /var/lib/gonn theirside.example.com
```

- **Inbound pause**: open sessions finish the transfers in progress and close. New logins get `400 Inbound feed temporarily unavailable`. Peers treat this as temporary and retry later.
- **Outbound pause**: gonn stops sending after transfers in progress finish. New articles are still queued, so nothing is lost while the pause lasts less than the queue window.

The pause state is saved in `identity.yaml` and survives a restart. It belongs to the agreement: it stays when you change the agreement, for example its password, and ends when you [remove it](#removing-a-peer). A direction without an agreement cannot be paused, and `peer pause` says so.

### Discarding queued articles

```console
$ gonn peer purge --site /var/lib/gonn theirside.example.com
Discard the 2 articles waiting for peer theirside.example.com (transfers in progress finish)? [y/N] y
Purged 2 waiting deliveries
```

`purge` deletes every article waiting for the peer. Transfers in progress finish. Use it after a long outage when the peer will catch up from elsewhere, or after narrowing a subscription (chapter 9). Pause the peer first if you want nothing sent while you decide.

### The queue window

Each outbound peer keeps queued articles for seven days by default. Older ones are not sent. `waiting` can count them [for a while longer](../reference/peer-files.md#the-queue). To change it, add `queue-window` to the `outbound` section of the peer's `identity.yaml` and reload:

```yaml
outbound:
  address: theirside.example.com:563
  username: ourside
  password: ...
  queue-window: 48h
```

```sh
gonn reload --site /var/lib/gonn
```

Use a Go duration, in hours for anything longer than a day. A short window suits a peer with other feeds; a long one suits a leaf that depends on you.

### Rotating credentials

Run `set` again with the new password. For inbound, the old name and password stop working at once, and open sessions of the peer finish the transfers in progress and close, also if you set the same password again. The peer logs in again with the new one, so agree a time with it. Other changes of the peer, and a `reload` that changes nothing, leave its sessions alone.

If the password has leaked, do not wait for the peer: change it at once, and tell the peer then.

```sh
gonn peer inbound set --site /var/lib/gonn theirside.example.com theirside --password-file theirside-inbound.pw
gonn peer outbound set --site /var/lib/gonn theirside.example.com theirside.example.com:563 ourside --password-file theirside-outbound.pw
```

An INN peer changes the password in `incoming.conf` or `innfeed.conf` and loads it again, as in recipe C or D.

## Removing a peer

In the browser, **End the feed to it…** and **End the feed from it…** are on the page of the peer's settings, and **Remove the peer…** is on its own page. All three ask for the name of the peer.

Remove one direction:

```sh
gonn peer outbound remove --site /var/lib/gonn theirside.example.com
gonn peer inbound remove --site /var/lib/gonn theirside.example.com
```

Removing the inbound agreement closes the peer's sessions after their transfers finish and rejects its login. Removing the outbound agreement stops delivery. Neither deletes the queue or the subscription: if you add the outbound agreement again, the old subscription applies and queued articles still inside the window are sent. Purge first if you do not want that. A pause ends with the agreement of its direction: if you add the agreement again, the feed starts at once, without `gonn peer resume`. The other direction stays as it is. On a terminal, both ask first.

A peer with neither direction stays in `peer list` as `inactive`, with its directory. Its dedicated management logins (chapter 9) still work until you remove them or the peer.

Remove the whole peer with `peer remove`. It discards the articles waiting for the peer itself, so there is no need to purge first:

```console
$ gonn peer remove --site /var/lib/gonn theirside.example.com
Remove peer theirside.example.com, discard its 12 waiting articles and 0 in transfer, and move peers/theirside.example.com/ to peers/.removed/? [y/N] y
removed peer theirside.example.com: discarded 12 waiting articles and 0 in transfer; its directory is now /var/lib/gonn/peers/.removed/theirside.example.com-20261214T093000Z
```

The daemon first drops the peer from the registry, so nothing more is queued for it and its inbound and management logins are refused. Then it closes the peer's sessions and stops delivery to it at once, cutting off transfers in progress, deletes its queue, and moves its directory, with its identity and subscription files, to `peers/.removed/<peer>-<UTC time>/`. gonn never loads that directory. The discarded articles are gone. On a terminal, `peer remove` and `peer purge` ask first and give the numbers `peer status` shows; `--yes`, or input that is not a terminal, skips the question ([confirmations](../reference/cli.md#confirmations)). You can add a peer of the same name again at once; it starts with an empty queue and the default subscription.

The backup keeps the agreements and subscription, not the queue. To bring a peer back as it was configured, move its directory back and reload:

```sh
mv /var/lib/gonn/peers/.removed/theirside.example.com-20261214T093000Z /var/lib/gonn/peers/theirside.example.com
gonn reload --site /var/lib/gonn
```

Delete old directories under `peers/.removed/` yourself once you are sure. Use `peer purge` instead when you want to empty a queue and keep the peer.

An INN peer removes ourside from `newsfeeds`, `innfeed.conf` and `incoming.conf`, loads them as in recipe C and D, and stops stunnel with `systemctl disable --now stunnel@gonn`. [The depeering handout](../handouts/peers/depeering.md) describes the order of steps for both sites.

## Checklist

- [ ] `path-identity` set on both sides; each peer named after the other's Path identity
- [ ] A legacy peer only where the other side can do no better, and no group in its limit that is not public
- [ ] Both certificates from a public CA, renewed automatically; on an INN peer, stunnel restarted by the renewal hook
- [ ] Each login created by the side that accepts it, and its password sent apart from the other details
- [ ] Each outbound subscription's limit and request set; `peer subscription show` lists the groups you expect
- [ ] `gonn peer status` shows nothing stuck waiting
- [ ] A test article crossed in each direction
- [ ] The peer's contacts recorded

## See also

- [Subscriptions and unsubscriptions](09-subscriptions.md)
- [Peering request handout](../handouts/peers/peering-request.md), [INN peer handout](../handouts/peers/inn-peer.md), [handout for legacy feeds](../handouts/peers/inn-legacy-peer.md) and [depeering handout](../handouts/peers/depeering.md)
- [Peer files reference](../reference/peer-files.md)
- [Monitoring](11-monitoring.md), for alerting on stuck queues
