# Demo: append queue

Run on 2026-12-17 on macOS from `epic/append-queue` at `101a778`. Every block was run in order in one Bash shell, and the output shown is what it printed. Times, process IDs and buffer identities differ on each run, and so do the counts in sections 3 and 4.

One gonn runs in a scratch directory and gets articles from a small client. A small server plays the peer `down`, which gonn feeds over one streaming connection. Everything stays on loopback. The stories are in [`user-stories.md`](user-stories.md), and the files are described in [`peer-files.md`](../../../docs/reference/peer-files.md#the-queue).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Two free TCP ports on loopback.
- Bash, as a normal user: root can read every file, so section 5 would differ. Paste each block into the same shell, in order.
- macOS for section 8. The others also fit Linux.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-append-queue-demo        # scratch directory; removed at the end
TRANSIT=127.0.0.1:23591                 # two free ports
PEERPORT=23592
QUEUES=$DEMO/data/queues                # in the storage directory
QUEUE=$QUEUES/down
```

Build gonn, and write the client and the peer. The peer writes each offer to the file `offers` and each article it takes to `got`. It refuses what it has. It breaks the connection when it is offered an article whose name starts with `bad`.

```sh
mkdir "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
cat >feed.py <<'EOF'
import socket, ssl, sys, time
address, prefix, count = sys.argv[1], sys.argv[2], int(sys.argv[3])
host, port = address.rsplit(":", 1)
context = ssl.create_default_context(cafile="site/tls/cert.pem")
conn = context.wrap_socket(socket.create_connection((host, int(port))), server_hostname=host)
replies = conn.makefile("rb")

def ask(text):
    conn.sendall(text.replace("\n", "\r\n").encode() + b"\r\n")
    return replies.readline().decode()

replies.readline()
ask("AUTHINFO USER feeder")
ask("AUTHINFO PASS feeder-secret")
date = time.strftime("%a, %d %b %Y %H:%M:%S +0000", time.gmtime())
for i in range(1, count + 1):
    name = f"<{prefix}-{i}@example.org>"
    reply = ask(f"TAKETHIS {name}\nPath: up!not-for-mail\nFrom: Alice <alice@example.org>\n"
                f"Newsgroups: demo.general\nSubject: Demo\nMessage-ID: {name}\nDate: {date}\n\nHello.\n.")
    if reply[:3] != "239": print(reply)
EOF
cat >peer.py <<'EOF'
import pathlib, socket, ssl, sys, time
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("site/tls/cert.pem", "site/tls/key.pem")
got = set(pathlib.Path("got").read_text().split())

def note(file, name):
    with open(file, "a") as f: f.write(name + "\n")

def serve(conn):
    stream = conn.makefile("rb")
    def say(text): conn.sendall(text.encode() + b"\r\n")
    say("200 demo peer")
    while words := stream.readline().decode().split():
        verb, name = words[0].upper(), words[-1]
        if verb == "AUTHINFO": say("381 password" if words[1].upper() == "USER" else "281 ok")
        elif verb == "CAPABILITIES": say("101 list\r\nVERSION 2\r\nIHAVE\r\nSTREAMING\r\n.")
        elif verb == "MODE": say("203 streaming")
        elif verb == "CHECK":
            note("offers", name)
            if name.startswith("<bad"): return
            say(("438 " if name in got else "238 ") + name)
        elif verb == "TAKETHIS":
            while stream.readline() != b".\r\n": pass
            time.sleep(0.005)   # so that section 4 can stop gonn in the middle
            got.add(name); note("got", name); say("239 " + name)
        else: say("500 what")

listener = socket.create_server(("127.0.0.1", int(sys.argv[1])))
while True:
    try:
        with context.wrap_socket(listener.accept()[0], server_side=True) as conn: serve(conn)
    except OSError: pass   # gonn was killed
EOF
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
feed() { python3 feed.py "$TRANSIT" "$@"; }     # feed PREFIX COUNT: <PREFIX-1@example.org>, ...
start() {
    >serve.out; LOGGED=$(wc -l <serve.log)
    "$DEMO/gonn" serve --site "$DEMO/site" 2>>serve.log >serve.out & GONN=$!
    until grep -q ready serve.out; do sleep 0.1; done; }
stop() { kill "$@" $GONN; wait $GONN 2>/dev/null; }
logged() {     # what gonn logged about its queues since the last start
    tail -n "+$((LOGGED + 1))" serve.log | grep 'outbound queue' | cut -d' ' -f3-; }
waiting() { g peer status down | sed -n 's/outbound queue: \([0-9]*\) waiting/\1/p'; }
until_waiting() { until [ "$(waiting)" = "$1" ] && g peer status down | grep -q 'in flight: 0'; do sleep 0.2; done; }
older() {      # older HOURS: give the only segment, and its articles, an earlier time
    python3 - "$QUEUE" "$1" <<'EOF'
import datetime, pathlib, sys
[old] = pathlib.Path(sys.argv[1]).glob("*.segment")
hours = int(sys.argv[2])
def earlier(line):
    at, rest = line.split(" ", 1)
    hour = datetime.datetime.fromisoformat(at[:13] + ":00:00") - datetime.timedelta(hours=hours)
    return hour.isoformat()[:13] + at[13:] + " " + rest
new = old.with_name(f"{int(old.stem) - hours * 3600 * 10**9:019}.segment")
new.write_text("".join(map(earlier, old.read_text().splitlines(True))))
old.unlink()
EOF
}
agree() {
    g peer outbound set down "127.0.0.1:$PEERPORT" gonn --password-file gonn.pass --tls-ca tls/cert.pem --connections 1
    g peer subscription limit down 'demo.*'
    g peer subscription request down 'demo.*'; }
```

Create the site, with a feeding peer `up` and the peer `down`. Nothing listens on the port of `down` yet:

```sh
g init --storage "$DEMO/data" >/dev/null
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" \
    -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' site/site.yaml
for name in feeder gonn; do echo "$name-secret" >$name.pass; done; chmod 600 *.pass
touch serve.log offers got
start
g config set path-identity demo.example.net
g group add demo.general
g peer inbound set up feeder --password-file feeder.pass
agree
```

```text
updated path-identity
demo.general
up
down
down
down
```

## 1. The files of a queue (US-06)

Five articles for a peer that is down:

```sh
feed first 5
g peer status down
ls "$QUEUE"
head -n 2 "$QUEUE"/*.segment
wc -l <"$QUEUE"/*.segment
```

```text
down
path identities: down
inbound: disabled
outbound: active (127.0.0.1:23592 as gonn)
outbound connections: 0 open, at most 1
outbound queue: 5 waiting
outbound in flight: 0
1797531351687560000.segment
2026-12-17T18:15:51.68756Z 34948dce40a3e4873b95be330bd58090 0 199 <first-1@example.org>
2026-12-17T18:15:51.695765Z 34948dce40a3e4873b95be330bd58090 227 199 <first-2@example.org>
       5
```

There is one line for each article: when it was queued, the identity of its buffer, its position and length there, and its Message-ID. There is no `.progress` file, as the peer has not answered anything.

## 2. The newest segment goes first (US-02)

gonn starts a new segment after an hour. To get an older one without waiting, stop gonn and move the segment two hours back, its name and the times in it. Then queue three more articles:

```sh
stop; older 2; start
feed second 3
for f in "$QUEUE"/*.segment; do echo "${f##*/}: $(cut -d' ' -f5 "$f" | paste -sd' ' -)"; done
```

```text
1797524151687560000.segment: <first-1@example.org> <first-2@example.org> <first-3@example.org> <first-4@example.org> <first-5@example.org>
1797531351996235000.segment: <second-1@example.org> <second-2@example.org> <second-3@example.org>
```

The peer comes up. gonn tries every two seconds. It offers the newer segment first, and within each the articles in order of arrival:

```sh
python3 "$DEMO/peer.py" "$PEERPORT" & PEER=$!
until_waiting 0; cat offers
sleep 2; ls "$QUEUE"
```

```text
<second-1@example.org>
<second-2@example.org>
<second-3@example.org>
<first-1@example.org>
<first-2@example.org>
<first-3@example.org>
<first-4@example.org>
<first-5@example.org>
1797531351996235000.progress
1797531351996235000.segment
```

The older segment is done and deleted. The newest stays until an hour has passed, with its progress beside it.

## 3. An article that breaks each connection (US-02)

`bad-1` is first in line, with five good articles behind it:

```sh
>offers
g peer pause down outbound
feed bad 1; feed good 5
g peer resume down outbound
until_waiting 1; sleep 1; cat offers
```

```text
down
down
<bad-1@example.org>
<bad-1@example.org>
<good-1@example.org>
<good-2@example.org>
<good-3@example.org>
<good-4@example.org>
<good-5@example.org>
<bad-1@example.org>
```

The connection broke at `bad-1`, with all six offers unanswered. Any of them could be the cause, so gonn offers them one at a time from then on. It connects again after two seconds. All six have waited equally long, so `bad-1` can come first once more, as it was queued first. Then it goes behind the others, and they arrive.

New articles do not wait for it either. It stays in the queue, and gonn tries it again about every two seconds, after all others:

```sh
feed later 2; sleep 5
grep -c good got; grep -c later got; grep -c bad offers
g peer status down | grep queue
```

```text
5
2
5
outbound queue: 1 waiting
```

It leaves when it is older than the queue window, seven days by default. `peer purge` removes it at once:

```sh
g peer pause down outbound; until g peer status down | grep -q 'in flight: 0'; do sleep 0.1; done
g peer purge down --yes
g peer resume down outbound
```

```text
down
Purged 1 waiting deliveries
down
```

## 4. Killed in the middle of a delivery (US-03)

400 articles. `kill -9` hits gonn when the peer has some of them:

```sh
>offers
g peer pause down outbound
feed kill 400
g peer resume down outbound
until [ "$(grep -c kill got)" -ge 150 ]; do sleep 0.05; done
stop -9; grep -c kill got
start; g peer status down | grep 'queue\|flight'
until_waiting 0; grep -c kill got
sort got | uniq -d | wc -l
g stats | grep 'down \(accepted\|refused\)'
```

```text
down
down
156
outbound queue: 0 waiting
outbound in flight: 239
400
       0
outbound down accepted: 242
outbound down refused: 27
```

The first number is what the peer had at the kill. After the restart the articles that gonn has not settled wait or are in flight. At the end the peer has all 400, and none twice. gonn had to offer again what the peer answered just before the kill; these are the refused ones.

## 5. Damaged files (US-03)

Three segments of three articles each: `old` from five hours ago, `mid` from two hours ago, and `new`. First remove the segment of the last section, so that each starts in a file of its own:

```sh
>offers
g peer pause down outbound
stop; rm "$QUEUE"/*; start; feed old 3
stop; older 3; mv "$QUEUE"/*.segment aside; start; feed mid 3
stop; older 2; mv aside "$QUEUE/$(($(date +%s) - 5 * 3600))000000000.segment"; start; feed new 3
stop; ls "$QUEUE"
```

```text
down
1797513372000000000.segment
1797524172324667000.segment
1797531372609320000.segment
```

Now make `old` unreadable, change the second line of `mid`, and cut the last line of `new` in half:

```sh
set -- "$QUEUE"/*.segment
chmod 000 "$1"
sed -i.orig '2s/^..../XXXX/' "$2"; rm "$2.orig"
python3 -c 'import os, sys; os.truncate(sys.argv[1], os.path.getsize(sys.argv[1]) - 40)' "$3"
start; logged; waiting
g peer resume down outbound; until_waiting 0; cat offers
```

```text
ERROR outbound queue cannot read a file, its articles wait there until a restart file=/tmp/gonn-append-queue-demo/data/queues/down/1797513372000000000.segment error="open /tmp/gonn-append-queue-demo/data/queues/down/1797513372000000000.segment: permission denied"
WARN outbound queue has lines that cannot be read, they are skipped file=/tmp/gonn-append-queue-demo/data/queues/down/1797524172324667000.segment offset=94
4
down
<new-1@example.org>
<new-2@example.org>
<mid-1@example.org>
<mid-3@example.org>
```

gonn logs the unreadable file as an error and the changed line as a warning. It cuts the half line off without a word, as a crash leaves one often. `mid-2` and `new-3` are lost for this peer. The other four went out. The articles in the unreadable file do not count as waiting.

Correct the mode. gonn reads the file again after a restart:

```sh
>offers
stop; chmod 600 "$1"; start; logged
until_waiting 0; cat offers
ls "$QUEUE"
```

```text
<old-1@example.org>
<old-2@example.org>
<old-3@example.org>
1797531372609320000.progress
1797531372609320000.segment
```

Without its progress file, a segment is offered again. The peer refuses what it has:

```sh
>offers
stop; rm "$QUEUE"/*.progress; start
until_waiting 0; sleep 1; cat offers
g stats | grep 'down \(accepted\|refused\)'
```

```text
<new-1@example.org>
<new-2@example.org>
outbound down accepted: 0
outbound down refused: 2
```

## 6. Pause, resume, purge, remove (US-05)

A paused peer still collects articles. `peer purge` deletes what waits:

```sh
g peer pause down outbound
feed pause 2; g peer status down | grep outbound:\\\|queue
g peer resume down outbound; until_waiting 0; grep pause got
g peer pause down outbound
feed purge 4; g peer purge down --yes; waiting
```

```text
down
outbound: paused (127.0.0.1:23592 as gonn)
outbound queue: 2 waiting
down
<pause-1@example.org>
<pause-2@example.org>
down
Purged 4 waiting deliveries
0
```

`peer remove` deletes the queue with the peer. Added again, the peer starts with an empty one:

```sh
feed remove 3
g peer remove down --yes
ls "$QUEUES"
agree; waiting; ls "$QUEUES"
```

```text
removed peer down: discarded 3 waiting articles and 0 in transfer; its directory is now /tmp/gonn-append-queue-demo/site/peers/.removed/down-20261217T181615Z
down
down
down
0
```

## 7. Expiry (US-05)

Articles past the queue window are not sent. Give the peer a window of three seconds:

```sh
g peer pause down outbound
feed expire 3; waiting
sed -i.orig 's/^\( *\)username: gonn$/&\
\1queue-window: 3s/' site/peers/down/identity.yaml; rm site/peers/down/identity.yaml.orig
g reload; sleep 4
waiting; ls "$QUEUE"
g storage expire
ls "$QUEUE" | wc -l
```

```text
down
3
reloaded site configuration
0
1797531375560989000.segment
cleared 0 body references, 0 weeks of history, 3 queued deliveries, and 0 ownership records
       0
```

They no longer count as waiting once their whole segment is past the window. Expiry then deletes the file.

## 8. A full disk (US-04)

macOS only. The queues get a small disk of their own, an image of 4 MB. `GONN_MIN_FREE=0` turns off the check that would pause gonn before the disk is full:

```sh
sed -i.orig '/queue-window/d' site/peers/down/identity.yaml; rm site/peers/down/identity.yaml.orig
stop; rm -r "$QUEUES"; mkdir "$QUEUES"
hdiutil create -quiet -size 4m -fs HFS+ -volname gonn-demo disk.dmg
hdiutil attach -quiet -nobrowse -mountpoint "$QUEUES" disk.dmg
export GONN_MIN_FREE=0; start
feed space 1
dd if=/dev/zero of="$QUEUES/filler" bs=512 2>/dev/null
feed full 100
g stats | grep '^admission\|down \(not queued\|waiting\)'
logged
```

```text
admission: running
outbound down not queued: 59
outbound down waiting: 42
WARN append outbound queue after article acceptance peer=down message-id=<full-42@example.org> error="append to peer queue: write /tmp/gonn-append-queue-demo/data/queues/down/1797531381143007000.segment: no space left on device"
```

All articles are accepted. The queue took what still fitted into the last block of its file, and the rest are not queued for this peer. One warning stands for all of them. What is queued is delivered although the disk is still full:

```sh
g peer resume down outbound; until_waiting 0; grep -c 'space\|full' got
```

```text
down
42
```

With space again, queuing goes on by itself:

```sh
rm "$QUEUES/filler"
feed again 2; until_waiting 0; grep again got
logged | tail -n 1
```

```text
<again-1@example.org>
<again-2@example.org>
INFO outbound queue appends resumed peer=down
```

On any system, tests cover this with injected faults: `TestDeliveryOnAFullDisk` and `TestFaultFailsQueueWrites` in `tests/`, `TestDeliveryWithAFullQueue` in `internal/outbound`, and `TestFullDisk` in `internal/peerqueue`.

## Clean up

```sh
stop; kill $PEER; wait $PEER 2>/dev/null
unset GONN_MIN_FREE
hdiutil detach -quiet "$QUEUES"
cd "$REPO" && rm -rf "${DEMO:?}"
```

Nothing is left: no process, no disk and no directory.

```sh
pgrep -f "$DEMO"; mount | grep "$DEMO"; ls "$DEMO" 2>&1; git status --short
```

```text
ls: /tmp/gonn-append-queue-demo: No such file or directory
```
