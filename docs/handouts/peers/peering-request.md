# Peering with \<site name>

*Operator: fill in the values in angle brackets, delete the directions you are not offering, and send this to the other site's administrator. Keep the checklist at the end for yourself. See [chapter 8 of the handbook](../../handbook/08-peers.md).*

---

We would like to exchange Usenet articles with your site. This page describes our site, what we offer, and what we need from you.

## About our site

| | |
|---|---|
| Site | `<site name>`, run by `<organisation>` |
| Path identity | `<path identity>`, the name we add to `Path` |
| News software | gonn, an NNTP server for peers and readers |
| Technical contact | `<name, email, phone>` |
| Abuse contact | `<abuse address>` |
| Groups we carry | `<hierarchies, e.g. comp.*, sci.*, de.*>` |
| Expected volume we send | `<articles or GB per day>` |

Our feeds use TLS and a login. `<Delete if you do not offer it:>` If your server can do neither, ask us about a feed without them. It can be read and changed on its way, so it is for public groups only.

## You feed us

You connect to our server and offer articles.

| | |
|---|---|
| Host | `<host name>` |
| Implicit TLS port | `<563>` |
| STARTTLS port | `<119>` (send `STARTTLS` before anything else) |
| Certificate | `<issued by a public CA / our CA certificate is attached>` |
| Login | `AUTHINFO USER` and `AUTHINFO PASS`. We will send the username and password separately. |
| Protocols | Streaming (`MODE STREAM`, `CHECK`, `TAKETHIS`) or `IHAVE` |
| `MODE READER` | Do not send it. Our newsreaders use the same ports and send it; after it, your login is checked against our readers' accounts and fails. |

Please send us only the groups we carry: `<patterns>`. We can reject articles with no carried group only after they have been transferred once, so sending them wastes bandwidth on both sides.

If your server cannot speak TLS on feeds, as INN's `innd` and `innfeed` cannot, run stunnel on your side. For INN, we send you the steps on one page: stunnel, `newsfeeds`, `innfeed.conf` and `incoming.conf`.

Our replies follow RFC 3977 and RFC 4644:

- `435` or `438`: we already have the article, or have rejected it before.
- `436` or `431`: try again later.
- `437` or `439`: we will not take the article. The `437` reply says why, for example `article is older than the posting cutoff`.
- `400 Inbound feed temporarily unavailable` after login: we have paused your feed. Retry later.

## We feed you

We connect to your server and offer articles. Please tell us:

| | |
|---|---|
| Host name and port | |
| TLS mode | implicit TLS, or STARTTLS |
| Name in your certificate | if different from the host name |
| CA certificate | only if your certificate is not from a public CA |
| Username and password | for us to log in with `AUTHINFO`, sent separately |
| Groups you want | as patterns, for example `comp.*,sci.*,!comp.binaries.*` |
| Your Path identity | exactly as it appears in `Path` |

We verify your certificate before we send the password, so the name must match. We use streaming if you advertise it, and `IHAVE` otherwise. We add `<path identity>` to `Path` and change nothing else.

We send only articles that arrive after the feed starts. If your server is unreachable we keep articles for you for `<7 days>`, and send them when you return: new articles first, then the rest in batches of up to an hour, the newest batch first.

`<Delete if you do not offer self-service:>` You can view and change the groups we send you yourself, through a web page or an API. We will send you a separate login and [the addresses](feed-subscription.md).

## Exchanging passwords

Each side creates the login for the connections it accepts and sends it to the other. Please send passwords by `<phone / encrypted email / a one-time secret link>`, not in the same email as the host details. We will do the same.

## Suggested order

1. Both sides exchange the details above.
2. Each side creates a login for the other and sends it.
3. Each side configures its outgoing feed.
4. We each post a test article to `<test group>` and confirm it arrived.

## Ending the peering

Either side can end the peering at any time. See [Ending a peering](depeering.md).

---

## Operator's checklist

Keep this part. Do not send it.

- [ ] Their Path identity: `________` (use it as the peer name, in lowercase)
- [ ] Inbound login created: `gonn peer inbound set <peer> <username>`
- [ ] Inbound login sent by a separate channel
- [ ] Their host, port, TLS mode, TLS name, and CA received
- [ ] Their login for us received
- [ ] Outbound agreement created: `gonn peer outbound set <peer> <host:port> <username> ...`
- [ ] If they can do neither TLS nor a login: a [legacy peer](../../handbook/08-peers.md#legacy-peers) instead, and [its own handout](inn-legacy-peer.md)
- [ ] Outbound limit and request set: `gonn peer subscription limit|request <peer> '<patterns>'`
- [ ] Groups they send us are in our catalogue
- [ ] `gonn peer status <peer>` checked; test article crossed both ways
- [ ] Their contacts recorded
