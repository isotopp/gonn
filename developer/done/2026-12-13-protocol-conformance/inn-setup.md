# The test INN for conformance runs

This connects the scratch INN on `server.local` to a gonn on the
development Mac, so that the conformance harness can compare the two
(see [`conformance-review.md`](conformance-review.md), "Comparison plan").
Set up by Claude on 2026-12-14. Everything on the server runs as `kris`
and lives in `~/inn` and on `/var/spool/news`, the instance's own volume.
Nothing else on the server was changed.

## Access and lifecycle

```sh
ssh -i ~/.ssh/codex kris@server.local
cd ~/inn
bin/start.sh     # innd, then the stunnel tunnels (bin/tunnel.sh start)
bin/stop.sh      # the tunnels, then innd and its nnrpd children
```

The gonn counterpart on the Mac:

```sh
cd ~/gonn-conformance
./bin/gonn serve --site site >> serve.log 2>&1   # in its own tab, or in the background
./bin/gonn --site site stats
```

Rebuild `~/gonn-conformance/bin/gonn` with `go build -o ~/gonn-conformance/bin/gonn ./cmd/gonn` from the revision under test, then restart it.

## Topology

```text
 Mac 192.168.1.30                         server.local 192.168.1.10 (INN 2.8.0 prerelease)
 ┌──────────────────────────┐             ┌────────────────────────────────────────────┐
 │ gonn NNTP TLS :1563 ◄────┼──── TLS ────┼─ stunnel [inn-to-gonn] 127.0.0.1:2119 ◄── innfeed
 │ gonn NNTP STARTTLS :1119 │             │                                            │
 │   (both for peers and    │             │                                            │
 │   readers; the harness   │             │                                            │
 │   dials both)            │             │                                            │
 │ gonn outbound ───────────┼──── TLS ────┼► stunnel [gonn-to-inn] :1563 ──► innd :1119│
 │                          │             │   (connects from 127.0.0.1)                │
 │ harness ─────────────────┼─ STARTTLS ──┼► :1119 from .30 ──► nnrpd                  │
 └──────────────────────────┘             └────────────────────────────────────────────┘
```

- **gonn runs on the Mac**, so it can be rebuilt and restarted without touching the server.
- **stunnel runs on the server, as kris.** gonn speaks NNTP only over TLS (finding C6); `innd` and `innfeed` have none. `innd` 2.8 has no TLS for feeds: its TLS strings come from the shared configuration code, and only `nnrpd` offers `STARTTLS`.
- **gonn has one listener pair for peers and readers** (since the one-nntp-listener epic, 2026-12-20): `nntp.implicit-tls` on `192.168.1.30:1563` and `nntp.starttls` on `192.168.1.30:1119`. Every session starts in transit mode; innfeed and the harness's peer sessions log in there, and the harness's reader sessions send `MODE READER` first. The harness reaches both listeners on the Mac's LAN address, and INN reaches the implicit-TLS one through its stunnel.
- **Peer and reader traffic come from different addresses at INN.** `innd` picks the peer by source address. gonn's feed arrives from `127.0.0.1` through stunnel; the harness's reader sessions arrive from `192.168.1.30`, which is not a peer, so `innd` hands them to `nnrpd`. Nothing else connects to `innd` from `127.0.0.1`, since `innd` listens only on `192.168.1.10`.
- **Names follow each other's Path identity** (finding C4): gonn's peer for INN is `server.home.koehntopp.de` (INN's `pathhost`), and INN's newsfeeds entry for gonn is `gonn-conformance.test` (gonn's `path-identity`).

## Values

| Value | Where |
|---|---|
| INN `pathhost` | `server.home.koehntopp.de` |
| gonn `path-identity` | `gonn-conformance.test` |
| Test groups | `local.one`, `local.two`, `local.blocked` (carried by both, not fed), `local.moderated`, plus the older `local.test` and `local.admin` |
| Secrets | `~/gonn-conformance/*.secret` on the Mac, mode 600: `gonn-to-inn` (gonn's login at `innd`), `inn-to-gonn` (innfeed's login at gonn), `harness` (the harness's transit login at gonn), `compare-gonn` and `compare-inn` (the reader account `compare` at each site) |
| Certificates | gonn's `site/tls/cert.pem` (CN `localhost`) is on the server as `etc/gonn-conformance.pem`. INN's `etc/cert.pem` (CN `server.local`, IP `192.168.1.10`) is on the Mac as `~/gonn-conformance/inn.pem`. Both are self-signed. |

## What was changed on the server

A copy of `etc/`, `db/`, `bin/start.sh` and `bin/stop.sh` as they were is in `~/inn/backup/2026-12-14/`.

| File | Change |
|---|---|
| `etc/inn.conf` | `mta` is `bin/log-mta`, so mail from INN (moderated posts, reports) goes to `log/mail.log` and never leaves the machine. |
| `bin/log-mta` | New: the stand-in mailer. |
| `etc/moderators` | `local.*:%s@localhost` first, so moderated test groups never map to `moderators.isc.org`. |
| `db/active`, `active.times`, `newsgroups`, `history*` | Reset: the test groups above with descriptions, and an empty history (`makedbz -i -o`). The old overview is in `/var/spool/news/overview.old-2026-12-14`. The CNFS buffers were kept. |
| `etc/incoming.conf` | Peer `gonn-conformance`, host `127.0.0.1`, password `gonn-to-inn`, patterns `local.*,control,control.*`, streaming. |
| `etc/newsfeeds` | `gonn-conformance.test:local.*,!local.blocked,control,control.*:Tm:innfeed!` and the `innfeed!` entry. |
| `etc/innfeed.conf` | Peer `gonn-conformance.test` at `127.0.0.1:2119`, user `inn-conformance`, password `inn-to-gonn`. |
| `etc/readers.conf`, `etc/conformance.passwd` | Account `compare` (SHA-512 crypt) for `192.168.1.30` and `.31`, TLS required, read and post `local.*`. |
| `etc/stunnel.conf`, `bin/tunnel.sh` | The two tunnels, with pid in `run/` and log in `log/stunnel.log`. |
| `bin/start.sh`, `bin/stop.sh` | Start the tunnels after `innd` is ready; stop them before `innd`. |

`inncheck` reports `not a valid auth name: test LAN` and `not a valid access name: test user` in `readers.conf`. Both are from before this setup, and `nnrpd` works with them.

## On the Mac

```sh
SITE=~/gonn-conformance/site
g() { ~/gonn-conformance/bin/gonn --site "$SITE" "$@"; }
gonn init --site "$SITE"
# site.yaml: path-identity gonn-conformance.test, reader.enabled true,
#            nntp.implicit-tls 192.168.1.30:1563, nntp.starttls 192.168.1.30:1119
for group in local.admin local.blocked local.one local.test local.two; do g group add "$group"; done
g group add local.moderated --moderated
P=server.home.koehntopp.de
g peer inbound set $P inn-conformance --password-file ~/gonn-conformance/inn-to-gonn.secret
g peer outbound set $P 192.168.1.10:1563 gonn-conformance --password-file ~/gonn-conformance/gonn-to-inn.secret \
    --tls-mode implicit --tls-ca ~/gonn-conformance/inn.pem --tls-name server.local
g peer subscription limit $P 'local.*,!local.blocked'
g peer subscription request $P 'local.*,!local.blocked'
g peer inbound set harness harness --password-file ~/gonn-conformance/harness.secret
g reader add compare --groups 'local.*' --password-file ~/gonn-conformance/compare-gonn.secret
```

Since the moderated-groups epic (2026-12-15), the account `compare` has no post limits, so that repeated runs do not reach them:

```sh
g reader limit compare --posts 0 --moderated-posts 0
```

A harness run also gives this gonn a mail server inside the harness and INN's own moderators list, and takes both away at its end. It needs `bin/gonn` in the directory. No mail leaves either machine.

The Mac's application firewall is off, so no prompt appears for ports 1563 and 1119.

## Moving to one listener pair (2026-12-20)

Until the one-nntp-listener epic, gonn had a transit listener on `192.168.1.30:1564` and a reader listener on `127.0.0.1:1563`. A gonn built from that epic refuses `transit.enabled`, `transit.implicit-tls`, `transit.starttls`, `reader.implicit-tls` and `reader.starttls` in `site.yaml`, naming the key that replaces each. Once `site.yaml` has a format version, gonn migrates the old keys itself, but where the transit and reader addresses differ, as here, the reader's address wins, and that is `127.0.0.1`, which INN can't reach. So set the addresses by hand. Once, before the first run of the new suite:

1. On the Mac, stop gonn, and in `~/gonn-conformance/site/site.yaml` replace the `transit` listener keys and the `reader` listener keys with

   ```yaml
   nntp:
     enabled: true
     implicit-tls: 192.168.1.30:1563
     starttls: 192.168.1.30:1119
   ```

   Keep `reader.enabled: true`, and keep `transit.outbound-window` if it is set. Rebuild `bin/gonn` and start it; `g stats` shows `NNTP implicit TLS: 192.168.1.30:1563` and `NNTP STARTTLS: 192.168.1.30:1119`.
2. On the server, in `~/inn/etc/stunnel.conf`, change the `connect` of `[inn-to-gonn]` from `192.168.1.30:1564` to `192.168.1.30:1563`, and restart the tunnels with `bin/tunnel.sh stop` and `bin/tunnel.sh start`. Nothing else on the server changes: gonn's outbound feed, `incoming.conf`, `innfeed.conf` and `readers.conf` stay as they are.
3. Check both directions with the smoke checks:

   ```sh
   GONN_CONFORMANCE_DIR=$HOME/gonn-conformance go test -tags conformance -run 'TestSmoke' ./tests/conformance/...
   ```

   `TestSmokeINNToGonn` fails if innfeed can't reach gonn's new port; `log/stunnel.log` on the server then names the address it tried.

## Smoke check

Run 2026-12-14 at commit `4a93e85`, run id `05ceafeeb2`, with a throwaway Python client. Every check passed.

| Check | Result |
|---|---|
| `TAKETHIS` from the harness to gonn's transit listener, `local.one` | `239`; gonn relays it, and INN's `nnrpd` answers `STAT` with `223` |
| `POST` to INN through `nnrpd` (STARTTLS, `compare`), `local.two` | `240`; innfeed relays it, and gonn's reader answers `STAT` with `223` |
| Article to `local.blocked` at either end | Accepted locally, not relayed: `430` at the other site after 10 s, and not in INN's history for the gonn one |
| The `local.one` article offered to gonn again | `TAKETHIS` gets `439`, `CHECK` gets `438` |

INN's history (`grephistory`) has the relayed and the locally posted articles. `gonn stats` shows 3 accepted and 2 refused, with no deferrals.

## Notes

- `log/news`, INN's article log, was not updated by these articles (last change 2026-11-30). The harness should read INN's decisions from `grephistory` and the `nnrpd` and `innd` replies until that is understood.
- The INN instance is a scratch one: its history can be reset at any time with the commands in "What was changed". Each harness run uses its own Message-IDs, so no reset is needed between runs.
