# Setting up the test INN for conformance runs

This connects the operator's test INN to a gonn that runs on the
development Mac, so that the conformance harness can compare the two
(see [`conformance-review.md`](conformance-review.md), "Comparison plan").
The INN steps are for the operator, on the INN server. The gonn steps
run on the Mac, and Claude can do them.

## What is there today

Probed from the Mac on 2026-12-13:

- `192.168.1.10:1119` is INN's only open port. Since the Mac is not a
  peer, `innd` hands the connection to `nnrpd`, which greets with
  `200 server.home.koehntopp.de InterNetNews NNRP server INN 2.8.0
  (20261127 prerelease) ready (no posting)`.
- `nnrpd` advertises `READER`, `POST`, `OVER`, `HDR`, `NEWNEWS`, `XPAT`,
  `STARTTLS`, `AUTHINFO`, `COMPRESS DEFLATE`, and twelve `LIST` variants.
  `DATE` and `HELP` work.
- Ports 119, 433, 563, 1118, 1120, 1433, 1563, 1564, 2119 and 8119 are
  closed.
- The Mac is `192.168.1.30` (and `.31`).

## Topology

```text
 Mac 192.168.1.30                         INN server 192.168.1.10
 ┌──────────────────────────┐             ┌───────────────────────────────────┐
 │ gonn transit TLS :1564 ◄─┼──── TLS ────┼─ stunnel client 127.0.0.1:2119 ◄── innfeed
 │                          │             │                                   │
 │ gonn outbound ───────────┼──── TLS ────┼► stunnel server :1563 ──► innd :1119
 │                          │             │   (connects from 127.0.0.1)       │
 │ gonn reader 127.0.0.1:1563│            │                                   │
 │ compare.py ──────────────┼─── plain ───┼► :1119 from .30 ──► nnrpd         │
 └──────────────────────────┘             └───────────────────────────────────┘
```

Why this shape:

- **Gonn runs on the Mac.** Gonn changes during the epic. On the Mac,
  Claude can rebuild and restart it without touching the server. The
  INN configuration is set up once.
- **Stunnel runs on the INN server.** Gonn speaks NNTP only over TLS
  (conformance finding C6). Stock `innfeed` has no TLS, and `innd` does
  not use TLS for feeds as far as I know (an open question for 2.8).
  With stunnel on the server, no plain-text feed crosses the LAN.
- **Peer and reader traffic come from different addresses.** `innd`
  picks the peer by source address. The gonn feed arrives from
  `127.0.0.1` through stunnel. The harness's reader sessions arrive
  from `192.168.1.30`, which is not a peer, so they always reach
  `nnrpd`.
- **Gonn's peer for INN is named after INN's `pathhost`**, and INN's
  newsfeeds entry for gonn is named after gonn's Path identity, so each
  side's loop check sees the other (conformance finding C4).

## Values used below

Fill these in once. Keep the secrets out of the repository: Claude keeps
them in `~/gonn-conformance/secrets` on the Mac.

```sh
INN_HOST=192.168.1.10
INN_PATHHOST=server.home.koehntopp.de   # check: innconfval pathhost
MAC_HOST=192.168.1.30
GONN_IDENTITY=gonn-conformance
GONN_TO_INN=$(openssl rand -hex 16)      # gonn's password at INN
INN_TO_GONN=$(openssl rand -hex 16)      # innfeed's password at gonn
```

Test groups: `local.one`, `local.two`, `local.blocked` (carried by both
sites but not fed, for the subscription cases) and `local.moderated`.

## On the INN server (operator)

Paths are INN's own: `<pathetc>` and `<pathbin>` from
`innconfval pathetc pathbin`.

### 1. Groups

```sh
ctlinnd newgroup local.one y
ctlinnd newgroup local.two y
ctlinnd newgroup local.blocked y
ctlinnd newgroup local.moderated m
```

### 2. `inn.conf`

Keep the current settings, and check these:

```text
enableoverview: true     # needed to compare OVER and HDR
docancels: auth          # as in the T-21B parity fixture; check the name in 2.8
```

### 3. `readers.conf`: let the harness read and post from the Mac

Append this. The last matching block wins.

```text
auth "conformance" {
    hosts: "192.168.1.30"
    default: "<conformance>"
}

access "conformance" {
    users: "<conformance>"
    newsgroups: "local.*"
    access: RP
}
```

### 4. `incoming.conf`: gonn's feed, arriving through stunnel

```text
peer gonn-conformance {
    hostname: "127.0.0.1"
    password: "<GONN_TO_INN>"
    patterns: "local.*,control,control.*"
    streaming: true
}
```

If anything else on the server already connects to `innd` from
`127.0.0.1` (`inews`, `rnews`, a local feed), tell Claude. Then the
stunnel side uses `127.0.0.2` instead.

### 5. `newsfeeds` and `innfeed.conf`: INN's feed to gonn

`newsfeeds` (add the `innfeed!` entry only if it isn't there yet):

```text
gonn-conformance:local.*,!local.blocked,control,control.*:Tm:innfeed!
innfeed!:!*:Tc,Wnm*:<pathbin>/innfeed
```

`innfeed.conf`:

```text
peer gonn-conformance {
    ip-name: 127.0.0.1
    port-number: 2119
    username: inn-conformance
    password: <INN_TO_GONN>
    initial-connections: 1
    max-connections: 2
}
```

### 6. Stunnel

Make a certificate for the INN end of the tunnel, and copy `inn.pem`
(not the key) to the Mac:

```sh
openssl req -x509 -newkey rsa:2048 -nodes -days 365 \
    -subj /CN=inn-conformance.test -addext subjectAltName=DNS:inn-conformance.test \
    -keyout inn.key -out inn.pem
chmod 600 inn.key
```

Claude sends `gonn.pem`, gonn's site certificate (issued for `localhost`),
to go next to it.

`stunnel.conf`:

```text
sslVersionMin = TLSv1.2

[gonn-to-inn]
accept  = 192.168.1.10:1563
connect = 192.168.1.10:1119
local   = 127.0.0.1
cert    = /path/to/inn.pem
key     = /path/to/inn.key

[inn-to-gonn]
client  = yes
accept  = 127.0.0.1:2119
connect = 192.168.1.30:1564
CAfile  = /path/to/gonn.pem
verifyChain = yes
checkHost = localhost
```

### 7. Apply

```sh
ctlinnd reload readers.conf 'gonn conformance'
ctlinnd reload incoming.conf 'gonn conformance'
ctlinnd reload newsfeeds 'gonn conformance'
ctlinnd flush innfeed!
```

## On the Mac (Claude)

```sh
SITE=~/gonn-conformance/site
gonn init --site "$SITE"
gonn serve --site "$SITE"                    # in its own terminal tab
g() { gonn --site "$SITE" "$@"; }
g operator config set path-identity "$GONN_IDENTITY"
g operator config set transit.implicit-tls "$MAC_HOST:1564"
g operator config set reader.enabled true    # reader stays on 127.0.0.1:1563
for group in local.one local.two local.blocked local.moderated; do
    g operator group add "$group"
done
g operator group moderate local.moderated true

# INN's feed to gonn
printf '%s\n' "$INN_TO_GONN" | g peer inbound set "$INN_PATHHOST" inn-conformance --password-file -
# gonn's feed to INN
printf '%s\n' "$GONN_TO_INN" | g peer outbound set "$INN_PATHHOST" "$INN_HOST:1563" gonn-conformance \
    --tls-ca ~/gonn-conformance/inn.pem --tls-name inn-conformance.test --password-file -
g peer subscription limit "$INN_PATHHOST" 'local.*,!local.blocked'
g peer subscription request "$INN_PATHHOST" 'local.*,!local.blocked'

# The harness: an inbound peer to inject the corpus, and a reader account
g peer inbound set harness harness --password-file ~/gonn-conformance/harness.secret
g user add compare --groups 'local.*' --password-file ~/gonn-conformance/compare.secret
```

macOS will ask whether `gonn` may accept incoming connections on port
1564. Allow it.

## Smoke check

When every step below passes, the setup is done. Claude runs them and
records the results at the end of this file.

| Check | Expected |
|---|---|
| `gonn stats` | Outbound peer `server.home.koehntopp.de` connected, no deferrals |
| Harness offers one article to gonn's transit listener with `TAKETHIS` | gonn `239`; INN has it (`grephistory '<id>'` on the server, or `STAT <id>` through `nnrpd`) |
| Harness posts one article to INN through `nnrpd` from the Mac | `340`, then `240`; it appears in gonn (`STAT <id>` on gonn's reader) |
| Article to `local.blocked` posted at either end | Not relayed |
| The same article offered to gonn again | `438` from gonn, and no second offer reaches INN |

## Open questions

Each has a proposed answer. Please confirm or correct it.

1. **INN's `pathhost`.** Proposed: `server.home.koehntopp.de`, from the
   greeting. Please check it with `innconfval pathhost`, since gonn's
   peer name must match it.
2. **Is stunnel installed on the server?** Proposed: install it from the
   distribution's packages. If you would rather not, stunnel runs on the
   Mac instead, and the feed connections use the Mac's second address
   (`192.168.1.31`) so that `innd` can tell them apart from the
   harness's reader sessions.
3. **Does `innd` 2.8 use TLS for incoming feeds?** If it does, the
   `gonn-to-inn` tunnel goes away and gonn connects directly. Proposed:
   assume not, and keep the tunnel.
4. **Can Claude get a shell on the server** (for example, ssh as the news
   user) to run `ctlinnd`, `grephistory` and `sm` during comparison
   runs? Proposed: yes, read-only commands only. Without a shell, the
   harness checks INN only through `nnrpd`, which can't see why `innd`
   refused an article. INN's logs would then come from you.
5. **Is the Mac's address stable?** Proposed: `192.168.1.30` is
   reserved in DHCP. If it isn't, use a name in stunnel's `connect`
   instead.
