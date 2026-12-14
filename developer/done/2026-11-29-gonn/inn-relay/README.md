# T-21 stock INN relay checkpoint

This fixture runs gonn, stock `innd` and `innfeed`, and stunnel on one
isolated Linux loopback network. Both sites run transit only. Gonn uses
operator-managed `local.*` subscriptions. The Debian image is pinned by
digest, and the fixture installs `inn2=2.7.3-1` and `stunnel4=3:5.74-2`.
The image build needs access to the Debian registry and package mirrors.
The checkpoint itself runs with Podman's `--network none` and uses
generated TLS certificates, synthetic credentials, and synthetic articles.

## Reproduce

On Linux with Go and Podman, run from the repository root.

```sh
binary=$(mktemp)
CGO_ENABLED=0 GOOS=linux go build -mod=vendor -o "$binary" ./cmd/gonn
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary"
rm -f "$binary"
```

On a Mac with the default Podman machine and guest file sharing, build
for the guest architecture and pass guest-visible absolute paths. The
following commands use an Apple Silicon guest.

```sh
binary=$(mktemp /private/tmp/gonn-inn-bin.XXXXXX)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -mod=vendor -o "$binary" ./cmd/gonn
fixture="$PWD/developer/done/2026-11-29-gonn/inn-relay/run.sh"
podman machine start podman-machine-default
podman machine ssh podman-machine-default "sh '$fixture' '$binary'"
rm -f "$binary"
```

The fixture prints the redacted wire observations and exits unsuccessfully
if any check fails. The runner creates an isolated VFS image store in
`/var/tmp` and removes it on exit. Allow room for the stock image, its
build layers, and gonn's preallocated 1 GiB cycbuff.

## Feed configuration

| Connection | Loopback path | Authentication |
|---|---|---|
| Gonn to stock INN | stunnel server at 8563, capture at 8119, `innd` at 2119 | Gonn verifies `inn.example.test`, then presents `AUTHINFO USER gonn`. INN selects its `gonn` peer by source address and verifies its password. |
| Stock INN to gonn | `innfeed` connects to capture at 8118, stunnel client at 8117 connects to gonn TLS at 1564 | The INN-side TLS client verifies the gonn certificate and `localhost` name. Stock `innfeed` authenticates as `inn-fixture`. |
| Unavailable downstream | Gonn dials 18563 | The fixture leaves the port closed to simulate an outage. |

The captures read the plaintext loopback connections inside the container
on the INN side of the tunnels. They forward each line unchanged and
redact password values in the transcript. INN's transit peer configuration
uses its normal password validation. The peer name is selected by source
address, and INN uses the password supplied with AUTHINFO to authenticate
the connection. [INN incoming.conf](https://www.eyrie.org/~eagle/software/inn/docs-2.7/incoming.conf.html#PARAMETERS), [INN innfeed.conf](https://www.eyrie.org/~eagle/software/inn/docs-2.7/innfeed.conf.html#GLOBAL_PEER_DEFAULTS)

## Observed results

The Linux arm64 checkpoint ran on 2026-11-29 with INN 2.7.3 and stunnel 5.74.
Both feed logins returned `381` and then `281`. Each authenticated feed
used streaming. INN's reverse feed used `MODE STREAM` and received `203`.
The fixture verified that gonn's reader ports stayed closed, gonn rejected
a reader command on its transit listener, and INN rejected an unlisted
reader connection with `502`.

| Fixture article | Observed result |
|---|---|
| Two-group MIME crosspost | Gonn intake returned `235` and reoffering the exact ID returned `435`. Gonn's cycbuff listed one retained ID. Stock INN returned `238` and `239`, stored the article under one history token, and recovered its body with `sm`. The forwarding capture matched the original byte for byte after prepending `gonn` to `Path`. |
| Independently injected stock INN article | `innd` accepted the article with `235`. Stock `innfeed` received `238` and `239` from gonn, and the article appeared in gonn's cycbuff. |
| Offline and healthy targets | The healthy INN queue reached zero waiting IDs while the offline peer retained the crosspost. |

The crosspost carried `Distribution: checkpoint`. Both operator-managed
subscriptions matched the newsgroups, and gonn forwarded the header
unchanged. This exercises gonn's policy of selecting routes by newsgroup
without using Distribution. [RFC 5537 relay behavior](https://www.rfc-editor.org/rfc/rfc5537.html#section-3.6)

## T-21B local withdrawal parity

The runner sets INN's `docancels` to `auth`. It feeds matching sequences
with distinct Message-IDs directly to gonn's TLS transit listener at 1564
and INN's transit listener at 2119. It checks retained bodies through
gonn's cycbuff listing and INN's history and storage tools.

On 2026-11-30, Linux arm64 with INN 2.7.3 and stunnel 5.74 produced the
same local result on both sites for each of the two mechanisms.

| Target and request | `Control: cancel` | `Supersedes` |
|---|---|---|
| Request arrives before the target | Later target available | Later target available |
| Unlocked target filed in a different group set | Target withdrawn | Target withdrawn |
| One supplied key matches one of two target locks | Target withdrawn | Target withdrawn |
| Locked target, key missing | Target available | Target available |
| Locked target, key fails to match | Target available | Target available |

Both sites returned `235` to every request offered by `IHAVE` and filed
all five superseding articles under their own Message-IDs. Gonn relayed
all ten request articles with the withdrawal header intact, and INN
acknowledged each streamed transfer with `239`. In the early cases,
the fixture verified gonn's relay before offering the target.
[Supersedes in RFC 5537](https://www.rfc-editor.org/rfc/rfc5537.html#section-5.4)

The `release` run also passed the T-25 HTTPS and Chromium subscription
checks after the withdrawal cases.

## T-25 complete transit release

Run the same fixture with the `release` argument to add certificate-verified
REST and an actual Chromium session after the stock INN baseline.

```sh
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary" release
```

On macOS, pass `release` after the binary path in the guest command above.
The release image installs Chromium and the matching Debian WebDriver for
the fixture. The checkpoint uses a fresh install directory with the
executable and runtime site files. The app comes from the binary, so the
install directory needs no web build tools or source tree.

The Linux arm64 run on 2026-11-29 used Chromium 156.0.8078.114 and stock INN
2.7.3. The operator limited the stock INN peer to `local.one,local.two`.
A dedicated management login changed the request to
`local.two,local.blocked` over REST with an exact `If-Match` tag. Chromium
loaded that request and saved `local.one,local.blocked` through the embedded
editor. A direct GET observed the browser save. Both requests retained the
denied expression for the peer to see.

Before each edit, the fixture paused the stock outbound peer and queued
one article under the old policy. After each edit, it injected a matching
crosspost, an article matching only the previous request, and an article
matching only the denied group. The crosspost's sole qualifying group
followed more than 512 bytes of `Newsgroups`. After resume, stock INN
returned `238` and `239` for both the pre-edit queued ID and the new
crosspost. The other two accepted articles remained local. A new stock INN
reverse transfer received `238` and `239` after each edit. The stock peer
settled its queue while the offline peer retained its backlog.

## Manual Linux load and restart smoke

On Linux with local SSD-backed storage, run the following as an operator.
Supply the CGO-free Linux build shown earlier. The last argument sets the
ingest duration in seconds and defaults to 15. This procedure runs separately
from the automated Go and web suites.

```sh
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary" load 15
```

The isolated fixture uses one authenticated streaming producer and three
configured TLS peers. Two receivers run throughout the sample and the third
port stays closed until after restart. The producer offers text MIME articles
with an 8,448-byte payload at up to 150 articles per second. While it is still
running, the fixture sends SIGKILL to its gonn process and restarts using the
same site directory. Restart time is measured from starting the process
to a successful local `stats` request. The procedure inventories retained
articles and waiting rows before accepting a fresh article. It then starts
the third receiver and compares its exact captured sequence with the
available queue in newest-first order. The metrics distinguish IDs the
producer saw acknowledged from an in-flight ID whose final reply it may
never have received.

### Observed load and recovery

The 2026-11-29 run used a six-vCPU Linux arm64 Podman guest with kernel
`6.18.5-200.fc43.aarch64`. Its local XFS filesystem on `/dev/vda4` used
the VM's raw virtual disk on the Mac's internal SSD. These measurements
describe that VM and its capped text workload.

| Measurement | Observed |
|---|---:|
| Sample duration | 15.006 s |
| Ingest acknowledgments | 2,250 |
| Ingest rate | 149.9 articles/s, 1.25 MiB/s |
| Healthy peers' receipts during ingest | 1,227 and 1,003 |
| Time from process start to successful control request | 9.1 ms |
| Offline queue entries after restart | 2,250 |
| Available bodies in the recovered offline backlog | 2,250 |
| Restored peer deliveries, including the fresh article | 2,251 |
| Restored peer catch-up time | 28.526 s |
| Missing acknowledged bodies or deliveries after catch-up | 0 |

The SIGKILL interrupted one unacknowledged transfer. Its body was present
after restart and no corresponding offline queue entry survived. Each
healthy peer ended with every acknowledged ID. The restored peer received
the fresh ID first, then `load-002250` through `load-000001` in descending
order.

## T-32 ordinary posting release

Use the same CGO-free Linux binary with the `posting` fixture mode.

```sh
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary" posting
```

This mode installs stock Debian tin `1:2.6.5~20250409-1` in the isolated
fixture alongside stock INN. The runner seeds an ordinary MIME draft and
a MIME crosspost in a fresh tin postponed mailbox. It uses tin's built-in
NNTP posting in a real terminal session, with a dedicated `.newsauth` login
and a `tinrc` that trusts the site certificate. The equivalent client
command for that disposable profile is

```sh
TIN_HOMEDIR="$profile" tin -r -g 127.0.0.1 -p 1563 -A -T -n \
    -f "$profile/.newsrc" -o
```

The reader and both TLS transit directions remain active during this
checkpoint. The runner first relays a test article in each direction to
establish different starting numbers in the two carried groups. It
then submits the two drafts, checks the reader and stock INN storage
and wire, and submits the negative cases over direct NNRP.

### Observed posting results

The 2026-11-30 Linux arm64 run used tin 2.6.5, INN 2.7.3, and stunnel 5.74.
Tin authenticated as `fixture-poster` over trusted implicit TLS. The two
ordinary submissions each received `340` and `240`. Stock INN accepted
each once with `239` and assigned each a storage token. The ordinary
one-group post was article 3 in `local.one`.

The crosspost retained a single gonn Message-ID and body. It was article
4 in `local.one` and article 1 in `local.two`. Numeric and direct
Message-ID reads returned matching articles and the local
`Xref: gonn local.one:4 local.two:1`. The gonn-to-INN wire body matched
the reader body, including the quoted-printable UTF-8 text and its
leading-dot line. A stock INN `sm -R` read of the crosspost confirmed the
same body and both newsgroups. A regular relay article and a stock INN
reverse article also reached their destinations while posting was enabled.

| Negative case | Observed |
|---|---|
| Unauthenticated `POST` | `480` before the article transfer. |
| Denied destination in a crosspost | `340` then `441` for the full post. |
| Six allowed groups with the default limit of five | `340` then `441` for the full post. |
| Moderated destination with a supplied Approved header | `340` then `441` for the full post. |
| Reader Control or Supersedes header | `340` then `441`. These remain outside ordinary posting. |

For every rejected ID, the reader returned `430`, the transit offer
check returned `238`, and the stock INN wire showed no offer. Retained
articles, local numbers, and the offline queue count remained
the same.

### Recheck earlier gates on the same binary

```sh
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary" release
sh developer/done/2026-11-29-gonn/inn-relay/run.sh "$binary" load 15
sh developer/done/2026-11-29-gonn/reader-smoke/run.sh "$binary"
```

The posting release candidate also passed the stock INN relay after both
REST and Chromium subscription edits. In the 15-second manual load and
restart rerun on the Linux arm64 SSD-backed VM, the producer observed
2,250 acknowledgments at 150.0 articles/s (1.25 MiB/s). The daemon answered
control requests 9.4 ms after restart. All 2,250 offline backlog bodies
were available, and the restored peer received those bodies plus the
fresh arrival in newest-first order in 27.613 seconds. No acknowledged
article was lost. One interrupted transfer had received no acknowledgment
and did not survive.

The stock tin reader rerun completed login, discovery, overview, and
retrieval of transit-era articles. It displayed `Article unavailable`
for the expired selection. The direct transcript also reproduced the
hidden group and Message-ID denials and the stable article numbers
after expiry.
