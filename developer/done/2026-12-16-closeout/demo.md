# Demo: closeout

Run on 2026-12-16 on macOS from `epic/closeout` at `3b698ef`. Every block was run in order in one Bash shell, and the output shown is what it printed. Times differ on each run; the times in section 1 leave out the second before the status.

One gonn runs in a scratch directory. A small client speaks NNTP as a feeding peer (`upstream`) and as a reader (`alice`), and a small server plays a slow peer that gonn feeds. Everything stays on loopback. The stories are in [`user-stories.md`](user-stories.md); US-04 is the documentation itself, reviewed in [`docs-review.md`](docs-review.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Three free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-closeout-demo            # scratch directory; removed at the end
TRANSIT=127.0.0.1:23581                 # three free ports
READER=127.0.0.1:23582
SLOWPORT=23583
```

Build gonn, and write the NNTP client and the slow peer. The peer takes every article by `IHAVE` but needs 10 ms for each command, one at a time on each connection, as a server with one thread per connection does. It refuses connections beyond the number in the file `limit`, and the file `break` makes it drop one.

```sh
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
cat >nntp.py <<'EOF'
import socket, ssl, sys
MULTI = {"101", "230"}
address, user = sys.argv[1:3]
host, port = address.rsplit(":", 1)
raw = socket.create_connection((host, int(port)))
conn = ssl.create_default_context(cafile="site/tls/cert.pem").wrap_socket(raw, server_hostname=host)
replies = conn.makefile("rb")

def line():
    return replies.readline().decode("utf-8", "replace").rstrip("\r\n")

def send(text):
    conn.sendall(text.encode() + b"\r\n")

line()
send(f"AUTHINFO USER {user}"); line()
send(f"AUTHINFO PASS {user}-secret"); line()
for command in sys.stdin.read().splitlines():
    text, _, name = command.partition(" @")
    quiet = text.startswith("-")
    text = text.lstrip("-")
    send(text)
    if name and text.startswith("TAKETHIS"):
        send(open(name).read().replace("\n", "\r\n") + ".")
    reply = line()
    if quiet: continue
    print("> " + text); print(reply)
    if name and reply[:1] == "3":
        send(open(name).read().replace("\n", "\r\n") + ".")
        print(line())
    if reply[:3] in MULTI:
        while (data := line()) != ".":
            print("  " + data)
EOF
cat >slowpeer.py <<'EOF'
import os, socket, ssl, sys, threading, time
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("site/tls/cert.pem", "site/tls/key.pem")
open_now, lock = 0, threading.Lock()

def serve(conn):
    global open_now
    with lock: open_now += 1; number = open_now
    try:
        stream = context.wrap_socket(conn, server_side=True).makefile("rwb")
        def say(text): stream.write(text.encode() + b"\r\n"); stream.flush()
        if number > int(open("limit").read()): say("400 Too many connections"); return
        say("200 slow peer")
        while line := stream.readline().decode().strip():
            verb = line.split()[0].upper()
            if verb == "AUTHINFO": say("381 password" if "USER" in line.upper() else "281 ok")
            elif verb == "CAPABILITIES": say("101 list\r\nVERSION 2\r\nIHAVE\r\n.")
            elif verb == "IHAVE":
                try: os.remove("break"); return
                except FileNotFoundError: pass
                time.sleep(0.01); say("335 send")
                while stream.readline() != b".\r\n": pass
                say("235 ok")
            else: say("500 what")
    except (OSError, ssl.SSLError): pass
    finally:
        conn.close()
        with lock: open_now -= 1

listener = socket.create_server(("127.0.0.1", int(sys.argv[1])))
while True:
    threading.Thread(target=serve, args=(listener.accept()[0],), daemon=True).start()
EOF
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
client() { python3 nntp.py "$@"; }     # client ADDRESS ACCOUNT, commands on stdin
now() { LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S +0000'; }
article() {    # article ID GROUPS [DATE] [EXTRA-HEADER]
    printf 'Path: upstream!not-for-mail\nFrom: Alice <alice@example.org>\nNewsgroups: %s\nSubject: Demo\nMessage-ID: %s\nDate: %s\n%s\nHello.\n' \
        "$2" "$1" "${3:-$(now)}" "$4"; }
fill() {       # fill PREFIX COUNT: send COUNT articles, without showing the replies
    article '<ID>' demo.general >many.txt
    for i in $(seq "$2"); do sed "s/<ID>/<$1-$i@example.org>/" many.txt >"many/$1-$i"; echo "-TAKETHIS <$1-$i@example.org> @many/$1-$i"; done |
        client "$TRANSIT" feeder; }
waiting() { g peer status slow | sed -n 's/outbound queue: \([0-9]*\) waiting/\1/p'; }
drain() {      # time until the queue is empty
    python3 -c 'import time; print(time.time())' >begin
    until [ "$(waiting)" = 0 ] && g peer status slow | grep -q 'in flight: 0'; do sleep 0.1; done
    python3 -c 'import time; print(f"queue empty after {time.time() - float(open("begin").read()):.0f} s")'; }
```

Create the site, with a feeding peer, the slow peer and a reader account:

```sh
g init >/dev/null
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' site/site.yaml
mkdir -p many; echo 100 >limit
"$DEMO/gonn" serve --site "$DEMO/site" 2>>serve.log >serve.out & GONN=$!
until grep -q ready serve.out; do sleep 0.1; done
python3 slowpeer.py "$SLOWPORT" & SLOWPEER=$!
g config set path-identity demo.example.net
g config set reader.enabled true
for name in alice feeder gonn; do echo "$name-secret" >$name.pass; done
g group add demo.general
g group add demo.moderated --moderated
g group add demo.hidden
g reader add alice --groups 'demo.*,!demo.hidden' --password-file alice.pass
g peer inbound set upstream feeder --password-file feeder.pass
g peer outbound set slow "127.0.0.1:$SLOWPORT" gonn --password-file gonn.pass --tls-ca tls/cert.pem --connections 1
g peer subscription limit slow 'demo.*'
g peer subscription request slow 'demo.*'
g peer status slow
```

```text
updated path-identity
updated reader.enabled
demo.general
demo.moderated
demo.hidden
upstream
slow
slow
slow
slow
path identities: slow
inbound: disabled
outbound: active (127.0.0.1:23583 as gonn)
outbound connections: 0 open, at most 1
outbound queue: 0 waiting
outbound in flight: 0
```

## 1. One connection, then four (US-01)

Queue 1,000 articles while the peer is paused, and time the delivery over one connection:

```sh
g peer pause slow outbound
fill one 1000
g peer resume slow outbound; drain
```

```text
slow
slow
queue empty after 13 s
```

The short form of `peer outbound set` changes the number and keeps the rest of the agreement. The same again over four:

```sh
g peer outbound set slow --connections 4
g peer pause slow outbound
fill four 1000
g peer resume slow outbound; sleep 1
g peer status slow | grep connections
drain
g stats | grep 'slow.*\(accepted\|open\)'
```

```text
slow
slow
slow
outbound connections: 4 open, at most 4
queue empty after 3 s
outbound slow accepted: 2000
outbound slow open connections: 4
```

Numbers outside 1 to 16 are refused:

```sh
g peer outbound set slow --connections 17
```

```text
gonn: outbound connections must be in the range 1–16
```

## 2. A peer that allows fewer (US-01)

The peer now takes two connections. gonn goes on with two, logs the refusal once, and tries another only after a minute. The pause closes the old connections first:

```sh
echo 2 >limit
g peer pause slow outbound
fill two 2000
g peer resume slow outbound; sleep 2
g peer status slow | grep connections
grep 'outbound connection' serve.log | cut -d' ' -f3-
```

```text
slow
slow
outbound connections: 2 open, at most 4
WARN additional outbound connection failed peer=slow address=127.0.0.1:23583 open=2 error="downstream greeting refused (status 400)"
```

One of the two breaks. gonn replaces it after two seconds and loses nothing:

```sh
touch break; sleep 0.5; g peer status slow | grep connections
sleep 3; g peer status slow | grep connections
drain
g stats | grep 'slow.*accepted'
grep -c 'additional outbound connection failed' serve.log
```

```text
outbound connections: 1 open, at most 4
outbound connections: 2 open, at most 4
queue empty after 8 s
outbound slow accepted: 4000
1
```

## 3. Ask for new articles (US-02)

One article in a visible group, one crossposted to a hidden group as well, and one in the hidden group alone. `NEWNEWS` shows what the account may read, each article once, and goes by the time of arrival:

```sh
sleep 1; SINCE=$(date -u '+%Y%m%d %H%M%S'); sleep 1
article '<plain@example.org>' demo.general >plain.txt
article '<cross@example.org>' demo.general,demo.hidden >cross.txt
article '<hidden@example.org>' demo.hidden >hidden.txt
client "$TRANSIT" feeder <<'EOF'
IHAVE <plain@example.org> @plain.txt
IHAVE <cross@example.org> @cross.txt
IHAVE <hidden@example.org> @hidden.txt
EOF
client "$READER" alice <<EOF
NEWNEWS * $SINCE GMT
NEWNEWS demo.*,!demo.general $SINCE GMT
NEWNEWS * 20990101 000000 GMT
NEWNEWS * yesterday
EOF
```

```text
> IHAVE <plain@example.org>
335 Send article
235 Article transferred
> IHAVE <cross@example.org>
335 Send article
235 Article transferred
> IHAVE <hidden@example.org>
335 Send article
235 Article transferred
> NEWNEWS * 20261216 175856 GMT
230 List of new articles follows
  <cross@example.org>
  <plain@example.org>
> NEWNEWS demo.*,!demo.general 20261216 175856 GMT
230 List of new articles follows
> NEWNEWS * 20990101 000000 GMT
230 List of new articles follows
> NEWNEWS * yesterday
501 Invalid date or time
```

## 4. A rejected article is transferred once (US-03)

gonn can judge these only after the transfer. The second offer is refused before it, also with `CHECK`. The article with a bad `Path` is the exception: another peer's copy may be good, and is taken.

```sh
article '<other@example.org>' other.group >other.txt
article '<unapproved@example.org>' demo.moderated >unapproved.txt
article '<old@example.org>' demo.general 'Wed, 01 Jan 2020 00:00:00 +0000' >old.txt
article '<path@example.org>' demo.general | sed 's/^Path: .*/Path: upstream!bad.tail/' >badpath.txt
article '<path@example.org>' demo.general >goodpath.txt
client "$TRANSIT" feeder <<'EOF'
IHAVE <other@example.org> @other.txt
IHAVE <unapproved@example.org> @unapproved.txt
IHAVE <old@example.org> @old.txt
IHAVE <other@example.org>
CHECK <unapproved@example.org>
CHECK <old@example.org>
IHAVE <path@example.org> @badpath.txt
IHAVE <path@example.org> @goodpath.txt
EOF
g stats | grep '^articles \(refused\|rejected\)'
```

```text
> IHAVE <other@example.org>
335 Send article
437 Article rejected: article has no carried newsgroup
> IHAVE <unapproved@example.org>
335 Send article
437 Article rejected: no Approved header for moderated group demo.moderated
> IHAVE <old@example.org>
335 Send article
437 Article rejected: article is older than the posting cutoff
> IHAVE <other@example.org>
435 Article not wanted
> CHECK <unapproved@example.org>
438 <unapproved@example.org>
> CHECK <old@example.org>
438 <old@example.org>
> IHAVE <path@example.org>
335 Send article
437 Article rejected: invalid Path tail
> IHAVE <path@example.org>
335 Send article
235 Article transferred
articles refused: 3
articles rejected: 4
```

## Clean up

```sh
kill $GONN $SLOWPEER; wait $GONN $SLOWPEER 2>/dev/null
cd "$REPO" && rm -rf "$DEMO"
```
