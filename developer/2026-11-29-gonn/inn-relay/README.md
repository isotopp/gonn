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
CGO_ENABLED=0 GOOS=linux go build -mod=vendor -o "$binary" .
sh developer/2026-11-29-gonn/inn-relay/run.sh "$binary"
rm -f "$binary"
```

On a Mac with the default Podman machine and guest file sharing, build
for the guest architecture and pass guest-visible absolute paths. The
following commands use an Apple Silicon guest.

```sh
binary=$(mktemp /private/tmp/gonn-inn-bin.XXXXXX)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -mod=vendor -o "$binary" .
fixture="$PWD/developer/2026-11-29-gonn/inn-relay/run.sh"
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
| Unknown-target `Supersedes` | Stock INN accepted it with `235` and relayed it. Gonn returned `239` and held it outside its retained articles and outbound queue. |
| Same target, mismatched group set | Gonn returned `437` and kept the original. |
| Known, authorized `Supersedes` | Gonn returned `235`, withdrew the original locally, and relayed the replacement with its original `Supersedes` header. Stock INN returned `239`. |

The crosspost carried `Distribution: checkpoint`. Both operator-managed
subscriptions matched the newsgroups, and gonn forwarded the header
unchanged. This exercises gonn's policy of selecting routes by newsgroup
without using Distribution. RFC 5537 recommends honoring downstream
distribution policies when they are known. Its general relaying rule
also calls for relaying a Supersedes article independently of local
withdrawal. The checkpoint observed that behavior from stock INN and
gonn's stricter admission rule, which requires withdrawal authorization
before publishing a replacement. [RFC 5537 relay behavior](https://www.rfc-editor.org/rfc/rfc5537.html#section-3.6), [RFC 5537 Supersedes behavior](https://www.rfc-editor.org/rfc/rfc5537.html#section-5.4)
