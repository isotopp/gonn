# Peering with ourside.example.com from INN, without TLS

*Operator: read [what a legacy feed costs](../../handbook/08-peers.md#what-a-legacy-peer-costs) first, and send [the steps with stunnel](inn-peer.md) if the other side can take them. Replace `ourside.example.com` with your Path identity and host name, `theirside.example.com` with the INN site's, and the groups with those you agreed on. Delete the direction you are not setting up, and send this to the INN site's administrator. The steps for your side are in [chapter 8 of the handbook](../../handbook/08-peers.md#legacy-peers).*

---

We run gonn at `ourside.example.com`. This page sets up a feed with your INN in the classic way: plain NNTP on port 119, in which each side knows the other by its address. There is no password and nothing to install.

**The feed is not encrypted.** Anybody on the way between us can read the articles and change them. So we exchange only public groups this way. If you can run stunnel, tell us: we have the steps for an encrypted feed, and prefer it.

The steps assume Debian's or Ubuntu's package `inn2`: INN's files in `/etc/news/`, its programs in `/usr/lib/news/bin/`, its logs in `/var/log/news/`. An INN built from source has them under `/usr/local/news/`. Run them as root.

## What we need from each other

| | We | You |
|---|---|---|
| Path identity | `ourside.example.com` | Your `pathhost` in `/etc/news/inn.conf`. Tell us if it is not `theirside.example.com`. |
| Host that accepts the feed | `ourside.example.com`, port 119 | Host name and port of `innd` |
| Host that connects to the other | `ourside.example.com` | **Every address your server connects from**, IPv4 and IPv6, or a host name that has them all in the DNS |

Tell us before one of these addresses changes. We tell you before ours do.

If a firewall protects your port 119, open it to our host.

## 1. You feed us

1. Check from your INN host that we know its address:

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

   If `IHAVE` and `STREAMING` are missing, we do not know the address you come from. Tell us which it is.

2. Add us to `/etc/news/newsfeeds`:

   ```text
   ourside.example.com:comp.*,sci.*,local.test:Tm:innfeed!
   ```

   It needs an `innfeed!` entry, which most installations have. Keep yours; add this one only if there is none:

   ```text
   innfeed!:!*:Tc,Wnm*:/usr/lib/news/bin/innfeed
   ```

3. Add us to `/etc/news/innfeed.conf`:

   ```text
   peer ourside.example.com {
       ip-name: ourside.example.com
       port-number: 119
   }
   ```

   Leave out `username` and `password`. We refuse a login on an unencrypted connection.

4. Check the files and load them:

   ```sh
   inncheck
   ctlinnd reload newsfeeds 'add ourside.example.com'
   ctlinnd flush innfeed!
   ```

5. Post an article to `local.test` and tell us; we check that it arrived. `/var/log/news/innfeed.status` shows the peer `ourside.example.com` and its connection.

## 2. We feed you

1. Add us to `/etc/news/incoming.conf`:

   ```text
   peer ourside {
       hostname: "ourside.example.com"
       patterns: "comp.*,sci.*,local.test"
   }
   ```

   Leave out `password`. We send none on an unencrypted connection, and with one here your server refuses our articles.

2. Load it:

   ```sh
   inncheck
   ctlinnd reload incoming.conf 'add ourside.example.com'
   ```

3. Tell us. We post an article to `local.test`; check that it arrived.

`innd` looks our host name up when it reads the file. If we tell you that our address has changed, load the file again.

## When it does not work

| What you see | Cause |
|---|---|
| No connection to our port 119 | A firewall on your side or ours |
| We answer `483 Encryption required` | We do not know the address you come from, or `innfeed.conf` has a `username` and `password` for us |
| We answer `400 Inbound feed temporarily unavailable` | We have paused your feed. Your articles wait in innfeed. |
| All is corrected, and still nothing goes out | innfeed waits longer after each failure, up to an hour. `ctlinnd flush innfeed!` starts a new one, which tries at once. Nothing is lost. |
| We tell you that your server answers us `480` | There is a `password` in our entry in `incoming.conf`. Take it out and load the file again. |
| We tell you that your server answers us `502` | No entry in `incoming.conf` has our address. Check `hostname`, and load the file again. |

## To end the feed

Take us out of `newsfeeds`, `innfeed.conf` and `incoming.conf`, and load them as above. Please do this also if you give up the address you feed us from: its next owner could otherwise feed us in your name, so tell us as well.
