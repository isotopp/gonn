# Demo: legacy feeds

Run on 2026-12-29 on macOS from `epic/legacy-feeds` at `3317ef89`. The blocks were run in order in one Bash shell, and the output shown is what they printed. The times differ on each run. The address of the machine is shown as `192.0.2.10`.

Two gonn sites, `north.example` and `south.example`, feed each other without TLS and without a login, as gonn and an INN do. They know each other by this machine's address. Loopback will not do, since gonn takes no legacy peer there. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Make legacy peers | US-01 |
| 2. A feed in each direction | US-02, US-04 |
| 3. The address opens the feed, and nothing else | US-02 |
| 4. An address that gonn does not know | US-02 |
| 5. Pause and remove | US-01, US-02 |
| 6. What gonn refuses | US-01 |
| 7. Host names | US-03 |
| 8. A real INN | US-02, US-04, US-05 |

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- A network address of this machine other than loopback, IPv4. No other machine needs to reach it.
- Two free TCP ports on that address, 24119 and 24120 unless you change them, and two on loopback, and 4 GiB free below `/tmp`.
- Bash. Paste each block into the same shell, in order.

## Setup

Set the address of this machine: on macOS `ipconfig getifaddr en0`, on Linux `hostname -I`.

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
ADDR=${ADDR:-$(ipconfig getifaddr en0)} # this machine's address
DEMO=/tmp/gonn-legacy-demo              # scratch directory; removed at the end
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
```

Make the two sites. Each has the group `local.test`, a reader, and a STARTTLS listener on the address:

```sh
site() { # name, STARTTLS port, port for implicit TLS
  ./gonn init --site "$1" >/dev/null
  sed -i.bak -e "s/^path-identity: .*/path-identity: $1.example/" \
    -e "s/127.0.0.1:1119/$ADDR:$2/" -e "s/127.0.0.1:1563/127.0.0.1:$3/" \
    -e '/^reader:/,/^web:/s/enabled: false/enabled: true/' "$1/site.yaml"
  ./gonn serve --site "$1" >"$1.log" 2>&1 &
  until ./gonn stats --site "$1" >/dev/null 2>&1; do sleep 0.2; done
  ./gonn group add --site "$1" local.test >/dev/null
  echo reader-secret | ./gonn reader add --site "$1" --groups '*' --password-file - ann >/dev/null
}
site north 24119 24563
site south 24120 24564
```

Write the client. `plain` sends commands without TLS, from the machine's address or from loopback, and shows each reply. `post` and `read` are a reader with TLS and a login:

```sh
cat >news.py <<'EOF'
import socket, ssl, sys
mode, host, port, args = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4:]
conn = socket.create_connection((host, port), timeout=20)
f = conn.makefile("rb")
def line():
    return f.readline().decode("utf-8", "replace").rstrip("\r\n")
def ask(cmd):
    conn.sendall(cmd.encode() + b"\r\n")
    return line()
def show(cmd):
    reply = ask(cmd)
    print("%-32s %s" % (cmd, reply or "(connection closed)"))
    if reply.startswith("101"):
        while (text := line()) != ".":
            print("%32s %s" % ("", text))
if mode == "plain":
    print("%-32s %s" % ("", line()))
    for cmd in args:
        show(cmd)
    sys.exit()
ctx = ssl.create_default_context()
ctx.check_hostname, ctx.verify_mode = False, ssl.CERT_NONE  # a self-signed certificate
conn = ctx.wrap_socket(conn, server_hostname="localhost")
f = conn.makefile("rb")
line(), ask("MODE READER"), ask("AUTHINFO USER ann"), ask("AUTHINFO PASS reader-secret")
if mode == "post":
    ask("POST")
    text = "From: Ann <ann@example.org>\nNewsgroups: local.test\nSubject: %s\n\nHello.\n." % args[0]
    print(ask(text.replace("\n", "\r\n")).split(" <")[0])
else:
    print(ask("GROUP local.test"))
    number = 1
    while (reply := ask("HEAD %d" % number)).startswith("221"):
        while (text := line()) != ".":
            if text.startswith(("Path:", "Subject:")):
                print("  " + text)
        number += 1
EOF
```

## 1. Make legacy peers

Say on each side where the other connects from, and where to feed it. No password is asked for, on either side:

```sh
./gonn peer legacy inbound set --site north south.example "$ADDR"
./gonn peer legacy outbound set --site north south.example "$ADDR:24120"
./gonn peer subscription limit --site north south.example '*'
./gonn peer subscription request --site north south.example '*'
./gonn peer legacy inbound set --site south north.example "$ADDR"
./gonn peer legacy outbound set --site south north.example "$ADDR:24119"
./gonn peer subscription limit --site south north.example '*'
./gonn peer subscription request --site south north.example '*'
./gonn peer list --site north
./gonn peer status --site north south.example
./gonn stats --site north | grep legacy
```

```text
south.example
south.example
south.example
south.example
north.example
north.example
north.example
north.example
south.example	legacy,inbound,outbound	192.0.2.10
south.example
path identities: south.example
inbound: active (legacy, from 192.0.2.10)
outbound: active (192.0.2.10:24120 legacy)
outbound connections: 0 open, at most 4
outbound queue: 0 waiting
outbound in flight: 0
legacy peer south.example inbound: from 192.0.2.10
legacy peer south.example outbound: 192.0.2.10:24120
```

`legacy` stands in all three.

## 2. A feed in each direction

A reader posts on north, and another on south. Each article crosses without TLS:

```sh
python3 news.py post 127.0.0.1 24563 'From north'
python3 news.py post 127.0.0.1 24564 'From south'
sleep 3
echo north; python3 news.py read 127.0.0.1 24563
echo south; python3 news.py read 127.0.0.1 24564
```

```text
240 Article received
240 Article received
north
211 2 1 2 local.test
  Subject: From north
  Path: north.example!.POSTED.127.0.0.1!not-for-mail
  Subject: From south
  Path: north.example!!south.example!.POSTED.127.0.0.1!not-for-mail
south
211 2 1 2 local.test
  Subject: From north
  Path: south.example!!north.example!.POSTED.127.0.0.1!not-for-mail
  Subject: From south
  Path: south.example!.POSTED.127.0.0.1!not-for-mail
```

Both sites have both articles, each once. `Path` names the peer that an article came from.

## 3. The address opens the feed, and nothing else

A connection from the peer's address may feed at once. It cannot read, and no login is accepted without TLS:

```sh
python3 news.py plain "$ADDR" 24119 CAPABILITIES 'MODE STREAM' 'CHECK <new@south.example>' \
  'AUTHINFO USER ann' 'GROUP local.test' 'ARTICLE <new@south.example>'
```

```text
                                 201 gonn ready
CAPABILITIES                     101 Capability list follows
                                 VERSION 2
                                 STARTTLS
                                 IHAVE
                                 STREAMING
                                 MODE-READER
MODE STREAM                      203 Streaming permitted
CHECK <new@south.example>        238 <new@south.example>
AUTHINFO USER ann                483 Encryption required
GROUP local.test                 483 Encryption required
ARTICLE <new@south.example>      483 Encryption required
```

`MODE READER` ends the feed for this connection. Now the address counts for nothing, and reading needs TLS and a login:

```sh
python3 news.py plain "$ADDR" 24119 'MODE READER' 'IHAVE <new@south.example>' 'GROUP local.test' 'AUTHINFO USER ann'
```

```text
                                 201 gonn ready
MODE READER                      201 Reader mode, posting prohibited
IHAVE <new@south.example>        483 Encryption required
GROUP local.test                 483 Encryption required
AUTHINFO USER ann                483 Encryption required
```

With TLS and a login, reading from the same address works. Scenario 2 did that from loopback; `openssl s_client -connect $ADDR:24119 -starttls nntp` does it from here.

## 4. An address that gonn does not know

Tell north that south comes from somewhere else:

```sh
./gonn peer legacy inbound set --site north south.example 192.0.2.25
python3 news.py plain "$ADDR" 24119 CAPABILITIES 'MODE STREAM' 'IHAVE <new@south.example>'
```

```text
south.example
                                 201 gonn ready
CAPABILITIES                     101 Capability list follows
                                 VERSION 2
                                 STARTTLS
                                 MODE-READER
MODE STREAM                      483 Encryption required
IHAVE <new@south.example>        483 Encryption required
```

`IHAVE` and `STREAMING` are gone from the list. An article from south waits in its queue, and arrives once the address is right again:

```sh
python3 news.py post 127.0.0.1 24564 'Has to wait'
sleep 3
./gonn peer status --site south north.example | grep waiting
grep 'connection failed' south.log | tail -1 | grep -o 'error=.*'
./gonn peer legacy inbound set --site north south.example "$ADDR" >/dev/null
until ./gonn peer status --site south north.example | grep -q '0 waiting'; do sleep 1; done
python3 news.py read 127.0.0.1 24563 | tail -1
```

```text
240 Article received
outbound queue: 1 waiting
error="unexpected downstream IHAVE response (status 483): the peer wants TLS, which a legacy feed does not have, so it cannot be fed as legacy"
  Path: north.example!!south.example!.POSTED.127.0.0.1!not-for-mail
```

## 5. Pause and remove

```sh
./gonn peer pause --site north south.example inbound
python3 news.py plain "$ADDR" 24119 'MODE STREAM'
./gonn peer resume --site north south.example inbound
python3 news.py plain "$ADDR" 24119 'MODE STREAM'
./gonn peer legacy inbound remove --site north south.example --yes
python3 news.py plain "$ADDR" 24119 'MODE STREAM'
./gonn peer legacy inbound set --site north south.example "$ADDR"
```

```text
south.example
                                 201 gonn ready
MODE STREAM                      400 Inbound feed temporarily unavailable
south.example
                                 201 gonn ready
MODE STREAM                      203 Streaming permitted
south.example
                                 201 gonn ready
MODE STREAM                      483 Encryption required
south.example
```

## 6. What gonn refuses

A network that is too wide, loopback, the address of another peer, and a login for a legacy peer:

```sh
./gonn peer legacy inbound set --site north other.example 10.0.0.0/8
./gonn peer legacy inbound set --site north other.example 127.0.0.1
./gonn peer legacy inbound set --site north other.example "$ADDR"
echo some-secret | ./gonn peer inbound set --site north south.example south --password-file -
```

```text
gonn: legacy source "10.0.0.0/8" is too wide: a network may be at most a /24 for IPv4 and a /64 for IPv6
gonn: legacy source "127.0.0.1" has a loopback address
gonn: legacy source "192.0.2.10" of peer "other.example" overlaps "192.0.2.10" of peer "south.example"
gonn: peer "south.example" is legacy and cannot have an NNTP login; first remove its legacy feeds: gonn peer legacy inbound remove south.example and gonn peer legacy outbound remove south.example
```

## 7. Host names

A name is looked up at once and every 15 minutes. One that has no address lets nobody in, and gonn says so once:

```sh
./gonn peer legacy inbound set --site north other.example news.other.invalid
sleep 2
grep 'legacy peer.s host' north.log | cut -d' ' -f2-
```

```text
other.example
23:12:22 WARN lookup of a legacy peer's host failed, its last addresses hold for a day peer=other.example host=news.other.invalid addresses="" error="lookup news.other.invalid.: no such host"
```

At each start, gonn warns of every legacy peer:

```sh
kill %1; wait %1 2>/dev/null
./gonn serve --site north >north.log 2>&1 &
until ./gonn stats --site north >/dev/null 2>&1; do sleep 0.2; done
grep 'legacy peer:' north.log | cut -d' ' -f2-
```

```text
23:12:25 WARN legacy peer: its feeds run without TLS and login peer=other.example inbound-from=news.other.invalid outbound=""
23:12:25 WARN legacy peer: its feeds run without TLS and login peer=south.example inbound-from=192.0.2.10 outbound=192.0.2.10:24120
```

## 8. A real INN

**Awaiting operator verification** in this form, as it needs a host with INN. The same was run on 2026-12-29 between this gonn and INN 2.8.0 on two machines, on port 1119 instead of 119: [T-05](reports/T-05.md) has the results of ten cases and a transcript, [T-06](reports/T-06.md) the run of the recipes. To repeat it, follow [recipe E and recipe F](../../../docs/handbook/08-peers.md#recipe-e-inn-feeds-ourside-without-tls) of chapter 8.

## Cleanup

```sh
kill %2 %3; wait 2>/dev/null
cd / && rm -r /tmp/gonn-legacy-demo
```
