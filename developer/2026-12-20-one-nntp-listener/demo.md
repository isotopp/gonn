# Demo: one NNTP listener pair

Run on 2026-12-20 on macOS from `epic/one-nntp-listener` at `06d18c46`. The blocks were run in order in one Bash shell, and the output shown is what they printed. Times in the log lines differ on each run.

One gonn runs in a scratch directory on loopback, with a site made the way a version 1 site looked: four NNTP listeners. A small client plays a peer and a reader. The stories are in [`user-stories.md`](user-stories.md), the decision in [ADR 0001](adr/0001-one-service-that-switches-modes.md).

| Scenario | Stories |
|---|---|
| 1. An old site is migrated on start | US-01, US-07 |
| 2. A peer and a reader on the same port | US-02, US-03 |
| 3. STARTTLS, and a newsreader that forgets `MODE READER` | US-03, US-04, US-06 |
| 4. Turning readers off | US-03 |
| 5. An old variable stops the start | US-07 |

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Four free TCP ports on loopback: 23563, 23564, 23118 and 23119.
- Bash. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-one-listener-demo        # scratch directory; removed at the end
```

Build gonn, make a site, and write the client. The client runs the commands it is given, one per argument, and prints each line it sends and gets. `@file` sends an article, and `SLEEP n` waits and then sends `DATE`, to see whether the session is still there.

```sh
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
./gonn init --site site >/dev/null
CA=site/tls/cert.pem
cat >client.py <<'EOF'
import socket, ssl, sys, time
host, port = sys.argv[1].rsplit(":", 1)
ca, implicit = sys.argv[2], sys.argv[3] == "tls"
ctx = ssl.create_default_context(cafile=ca)
conn = socket.create_connection((host, int(port)))
if implicit:
    conn = ctx.wrap_socket(conn, server_hostname="localhost")
f = conn.makefile("rb")
def line():
    try:
        text = f.readline().decode("utf-8", "replace").rstrip("\r\n")
    except OSError:
        text = ""
    print("<", text if text else "(connection closed)")
    return text
line()
multi = ("100", "101", "215", "220", "221", "222", "224", "225", "230", "231")
for cmd in sys.argv[4:]:
    if cmd.startswith("SLEEP "):
        time.sleep(float(cmd.split()[1])); print("> (waits)"); cmd = "DATE"
        print(">", cmd); conn.sendall(b"DATE\r\n")
    elif cmd.startswith("@"):
        with open(cmd[1:], "rb") as a:
            conn.sendall(a.read().replace(b"\n", b"\r\n") + b".\r\n")
        print("> (article)")
    else:
        print(">", cmd if not cmd.startswith("AUTHINFO PASS") else "AUTHINFO PASS ***")
        conn.sendall(cmd.encode() + b"\r\n")
    reply = line()
    if not reply:
        break
    if cmd.upper() == "STARTTLS" and reply.startswith("382"):
        conn = ctx.wrap_socket(conn, server_hostname="localhost"); f = conn.makefile("rb")
    if reply[:3] in multi and not cmd.upper().startswith("MODE"):
        while (l := f.readline().decode().rstrip("\r\n")) != ".":
            print("<  ", l)
EOF
cat >article.txt <<'EOF'
Path: feeder.example!not-for-mail
From: Fred <fred@feeder.example>
Newsgroups: local.test
Subject: Hello on the shared port
Message-ID: <demo-1@feeder.example>
Date: Sun, 20 Dec 2026 12:00:00 +0000

Fed by a peer, read by a reader, on one port.
EOF
```

Turn the new site into a version 1 site: no `version`, a transit and a reader listener pair, readers on, and 100 sessions, which in version 1 meant 100 per service.

```sh
python3 - <<'EOF'
s = open("site/site.yaml").read()
s = s.replace("version: 2\n", "", 1)
s = s[:s.index("nntp:")] + """transit:
  enabled: true
  implicit-tls: 127.0.0.1:23564
  starttls: 127.0.0.1:23118
""" + s[s.index("reader:"):]
s = s.replace("reader:\n  enabled: false\n", "reader:\n  enabled: true\n  implicit-tls: 127.0.0.1:23563\n  starttls: 127.0.0.1:23119\n", 1)
s = s.replace("path-identity: gonn\n", "path-identity: gonn\nconcurrency:\n  max-sessions: 100\n", 1)
open("site/site.yaml", "w").write(s)
EOF
sed -n 1,13p site/site.yaml
```

```text
path-identity: gonn
concurrency:
  max-sessions: 100
# Abuse address added to Injection-Info on local posts; empty for none.
# mail-complaints-to: ""
transit:
  enabled: true
  implicit-tls: 127.0.0.1:23564
  starttls: 127.0.0.1:23118
reader:
  enabled: true
  implicit-tls: 127.0.0.1:23563
  starttls: 127.0.0.1:23119
```

## 1. An old site is migrated on start

Start gonn. It migrates `site.yaml`, logs each change, and keeps the original.

```sh
./gonn serve --site site >serve.log 2>&1 &
sleep 3; grep migrated serve.log | cut -c21-
```

```text
INFO site.yaml migrated from=1 to=2 change="nntp.enabled: true, from transit.enabled true and reader.enabled true; the listeners serve peers and readers"
INFO site.yaml migrated from=1 to=2 change="nntp.implicit-tls: 127.0.0.1:23563, from reader.implicit-tls; transit.implicit-tls 127.0.0.1:23564 is no longer used, and peers that connected there must use 127.0.0.1:23563"
INFO site.yaml migrated from=1 to=2 change="nntp.starttls: 127.0.0.1:23119, from reader.starttls; transit.starttls 127.0.0.1:23118 is no longer used, and peers that connected there must use 127.0.0.1:23119"
INFO site.yaml migrated from=1 to=2 change="concurrency.max-sessions: 200, twice 100, since peers and readers now share one pool of sessions"
INFO site.yaml migrated from=1 to=2 change="version: 2, added; a file without a version is version 1"
INFO site.yaml migrated; the original is kept copy=site/site.yaml.v1
```

The new file keeps the comments and the order. The `nntp` section is where `transit` was:

```sh
sed -n 1,14p site/site.yaml; ls site/site.yaml.v1
./gonn stats --site site | sed -n 1,3p
```

```text
version: 2
path-identity: gonn
concurrency:
  max-sessions: 200
# Abuse address added to Injection-Info on local posts; empty for none.
# mail-complaints-to: ""
nntp:
  enabled: true
  implicit-tls: 127.0.0.1:23563
  starttls: 127.0.0.1:23119
reader:
  enabled: true
  posts-per-hour: 60
  moderated-posts-per-hour: 10
site/site.yaml.v1
gonn is running
NNTP implicit TLS: 127.0.0.1:23563
NNTP STARTTLS: 127.0.0.1:23119
```

## 2. A peer and a reader on the same port

Make a peer login, a reader and a group:

```sh
echo feeder-secret >feeder.pw
./gonn peer inbound set --site site feeder.example feeder --password-file feeder.pw
./gonn reader add --site site alice --groups 'local.*' --password-file - <<<'alice-secret'
./gonn group add --site site local.test
```

The peer connects to the implicit-TLS port, sees `MODE-READER` before it logs in and `IHAVE` after, and feeds an article. `MODE READER` after a peer login is refused, and the connection closes:

```sh
python3 client.py 127.0.0.1:23563 $CA tls CAPABILITIES "AUTHINFO USER feeder" "AUTHINFO PASS feeder-secret" \
  CAPABILITIES "IHAVE <demo-1@feeder.example>" @article.txt "MODE READER"
```

```text
< 201 gonn ready
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   AUTHINFO USER
<   MODE-READER
> AUTHINFO USER feeder
< 381 Password required
> AUTHINFO PASS ***
< 281 Authentication accepted
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   IHAVE
<   STREAMING
> IHAVE <demo-1@feeder.example>
< 335 Send article
> (article)
< 235 Article transferred
> MODE READER
< 502 Already logged in as a peer
```

The reader connects to the same port, switches, logs in and reads the article:

```sh
python3 client.py 127.0.0.1:23563 $CA tls "MODE READER" CAPABILITIES "AUTHINFO USER alice" "AUTHINFO PASS alice-secret" \
  "GROUP local.test" "ARTICLE <demo-1@feeder.example>" QUIT
```

```text
< 201 gonn ready
> MODE READER
< 201 Reader mode, posting prohibited
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   AUTHINFO USER
<   READER
<   HDR
<   NEWNEWS
<   OVER
<   LIST ACTIVE ACTIVE.TIMES COUNTS NEWSGROUPS HEADERS OVERVIEW.FMT MODERATORS MOTD
> AUTHINFO USER alice
< 381 Password required
> AUTHINFO PASS ***
< 281 Authentication accepted
> GROUP local.test
< 211 1 1 1 local.test
> ARTICLE <demo-1@feeder.example>
< 220 0 <demo-1@feeder.example> Article follows
<   Path: gonn!!feeder.example!not-for-mail
<   From: Fred <fred@feeder.example>
<   Newsgroups: local.test
<   Subject: Hello on the shared port
<   Message-ID: <demo-1@feeder.example>
<   Date: Sun, 20 Dec 2026 12:00:00 +0000
<   Xref: gonn local.test:1
<   
<   Fed by a peer, read by a reader, on one port.
> QUIT
< 205 Connection closing
```

## 3. STARTTLS, and a newsreader that forgets `MODE READER`

On the STARTTLS port, `MODE READER` works before TLS, and the session stays in reader mode after STARTTLS (RFC 4642 §2.2.2):

```sh
python3 client.py 127.0.0.1:23119 $CA plain CAPABILITIES "MODE READER" STARTTLS CAPABILITIES \
  "AUTHINFO USER alice" "AUTHINFO PASS alice-secret" "GROUP local.test" QUIT
```

```text
< 201 gonn ready
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   STARTTLS
<   MODE-READER
> MODE READER
< 201 Reader mode, posting prohibited
> STARTTLS
< 382 Continue with TLS negotiation
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   AUTHINFO USER
<   READER
<   HDR
<   NEWNEWS
<   OVER
<   LIST ACTIVE ACTIVE.TIMES COUNTS NEWSGROUPS HEADERS OVERVIEW.FMT MODERATORS MOTD
> AUTHINFO USER alice
< 381 Password required
> AUTHINFO PASS ***
< 281 Authentication accepted
> GROUP local.test
< 211 1 1 1 local.test
> QUIT
< 205 Connection closing
```

A reader whose program doesn't send `MODE READER` is checked against the peer accounts. The log says `service=transit`, which points to the cause:

```sh
python3 client.py 127.0.0.1:23563 $CA tls "AUTHINFO USER alice" "AUTHINFO PASS alice-secret" QUIT
grep 'login failed' serve.log | tail -1 | cut -c21-
```

```text
< 201 gonn ready
> AUTHINFO USER alice
< 381 Password required
> AUTHINFO PASS ***
< 481 Authentication rejected
> QUIT
< 205 Connection closing
WARN login failed service=transit user=alice addr=127.0.0.1
```

## 4. Turning readers off

Hold one reader session and one peer session open, and turn readers off. The reader's session ends, and the peer's goes on. A new session can no longer switch:

```sh
python3 client.py 127.0.0.1:23563 $CA tls "MODE READER" "AUTHINFO USER alice" "AUTHINFO PASS alice-secret" "SLEEP 3" >reader-held.txt &
python3 client.py 127.0.0.1:23563 $CA tls "AUTHINFO USER feeder" "AUTHINFO PASS feeder-secret" "SLEEP 4" >peer-held.txt &
sleep 1; ./gonn config set --site site reader.enabled false; sleep 4
tail -2 reader-held.txt; tail -2 peer-held.txt
python3 client.py 127.0.0.1:23563 $CA tls CAPABILITIES "MODE READER"
```

```text
updated reader.enabled
> DATE
< (connection closed)
> DATE
< 500 Command unavailable
< 201 gonn ready
> CAPABILITIES
< 101 Capability list follows
<   VERSION 2
<   AUTHINFO USER
> MODE READER
< 502 Transit service only
```

The peer's `DATE` gets `500` because `DATE` is a reader command, but its session is still open.

## 5. An old variable stops the start

Stop gonn, and start it with a variable of version 1. It refuses, and names the variable that replaces it:

```sh
kill -INT %1; wait %1
GONN_READER_IMPLICIT_TLS='[::]:1563' ./gonn serve --site site; echo "exit $?"
```

```text
gonn: GONN_READER_IMPLICIT_TLS is no longer read, since reader.implicit-tls is no longer a setting; set GONN_NNTP_IMPLICIT_TLS instead
exit 1
```

## Cleanup

```sh
cd / && rm -rf "$DEMO"
```

## Not covered here

- The comparison with INN (US-05) needs the lab with INN. [T-04's report](reports/T-04.md) has the steps; the run awaits the operator.
- The container image with the new variables ran in `make image-test` on 2026-12-20, at `5ce472bc`.
