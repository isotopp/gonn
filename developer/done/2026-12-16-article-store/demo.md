# Demo: the article store

This guide walks an operator through the article-store epic on a scratch site: the new store and its statistics, `kill -9` under load, a damaged store, a full disk, and filing with a large history.

## Revision and results

Run on 2026-12-17 on an Apple M5 Max under macOS 27.2, with the system `python3`, at `5830271`: `epic/article-store` with T-01 to T-15, merged with `main`. All outputs below are from that run. Times, counts and file names differ on another run.

| Step | Result |
|---|---|
| 1. The article store | Shown: 20,000 articles filed, each refused when offered again, statistics and check |
| 2. `kill -9` under load | Shown: 188,007 articles acknowledged, none missing |
| 3. A damaged store | Shown: gonn refuses to start and names the file; the copy restores everything |
| 4. A full disk | Shown: `disk_full`, readers served; filing goes on without a restart; a stop on the full disk takes 0.1 s |
| 5. Filing with a large history | Shown: 89,437 articles/s without history, 80,866 with 2 million entries |

All steps were run again at `3f6b922`, with the same results.

The first run of step 4 ended in `failed`, which needs a restart. That was a fault, and T-15 fixed it. Step 4 needs T-15.

Not part of the demo: a real power loss, which nobody has tried with this store (handbook, chapter 13, "What has been tested"), and Linux, whose measurements are in `reports/T-08.md` and `reports/T-13.md`.

## Prerequisites

- A checkout of `main` at or after the revision above, and Go to build it.
- `python3` (3.8 or later) without packages, for the small NNTP client below.
- macOS for step 4, which makes a volume of 2 GB in a file. On Linux, mount any small filesystem that nothing else needs at `$DEMO/volume` instead of the two `hdiutil` lines.
- Two free TCP ports on 127.0.0.1 and about 8 GB of free space.
- Bash. Paste each block into the same shell.

## Setup

Set the values for this machine once:

```sh
REPO=$HOME/GolandProjects/gonn   # the checkout
DEMO=/tmp/gonn-demo              # scratch directory; removed at the end
TRANSIT=127.0.0.1:21764          # free ports for the transit and reader listeners
READER=127.0.0.1:21763
```

Everything else follows from them:

```sh
CA=$DEMO/cert.pem GONN=$DEMO/gonn SITE=$DEMO/site
g() { "$GONN" "$@" --site "$SITE"; }
start() { "$GONN" serve --site "$SITE" >>"$DEMO/gonn.log" 2>&1 & echo $! >"$DEMO/gonn.pid"; sleep 2; }
stop() { kill "${1:--TERM}" "$(cat "$DEMO/gonn.pid")"; while kill -0 "$(cat "$DEMO/gonn.pid")" 2>/dev/null; do sleep 0.1; done; }
feed() { python3 "$DEMO/nntp.py" feed "$TRANSIT" "$CA" feeder feed-secret "$@"; }
offer() { python3 "$DEMO/nntp.py" offer "$TRANSIT" "$CA" feeder feed-secret "$@"; }
post() { python3 "$DEMO/nntp.py" post "$READER" "$CA" reader reader-secret "$@"; }
check() { python3 "$DEMO/nntp.py" check "$READER" "$CA" reader reader-secret "$@"; }
group() { python3 "$DEMO/nntp.py" group "$READER" "$CA" reader reader-secret "$@"; }
```

```sh
mkdir -p "$DEMO" && cd "$REPO"
git log -1 --format='%h %s'
CGO_ENABLED=0 go build -mod=vendor -o "$GONN" ./cmd/gonn
```

```text
5830271 Merge the article-store epic: wait for space in a sync
```

The NNTP client:

```sh
cat >"$DEMO/nntp.py" <<'EOF'
"""A minimal NNTP client for the article store demo. Each command starts with
ADDRESS CA USER PASS.

  feed ... COUNT PREFIX FILE   sends COUNT articles with TAKETHIS, up to 200
                               unanswered at a time, and appends the
                               Message-IDs that gonn accepted to FILE
  offer ... MESSAGE-ID         offers one article with IHAVE
  post ... MESSAGE-ID          posts one article as a newsreader
  check ... FILE               asks for every article in FILE with STAT
  group ... GROUP              prints the reply to GROUP
"""
import collections, email.utils, socket, ssl, sys, threading, time


def connect(address, ca, user, password):
    host, port = address.rsplit(":", 1)
    context = ssl.create_default_context(cafile=ca)
    conn = context.wrap_socket(socket.create_connection((host, int(port))), server_hostname=host)
    reader = conn.makefile("rb")

    def command(line):
        conn.sendall(line.encode() + b"\r\n")
        return reader.readline().decode().rstrip()

    reader.readline()
    command("AUTHINFO USER " + user)
    reply = command("AUTHINFO PASS " + password)
    if not reply.startswith("281"):
        sys.exit(f"login: {reply}")
    return conn, reader, command


def article(message_id, path, body):
    path = f"Path: {path}\r\n" if path else ""
    return (f"Message-ID: {message_id}\r\nNewsgroups: local.demo\r\n"
            f"Date: {email.utils.formatdate()}\r\nFrom: Demo <demo@example.net>\r\n"
            f"{path}Subject: Article store demo\r\n\r\n{body}\r\n.\r\n").encode()


def feed(conn, reader, command, count, prefix, file):
    command("MODE STREAM")
    window, codes, began = threading.Semaphore(200), collections.Counter(), time.monotonic()

    def send():
        try:
            for n in range(int(count)):
                window.acquire()
                name = f"<{prefix}-{n}@example.net>"
                conn.sendall(f"TAKETHIS {name}\r\n".encode() + article(name, "up.example!not-for-mail", "x" * 2000))
        except OSError:
            pass

    threading.Thread(target=send, daemon=True).start()
    with open(file, "a") as accepted:
        try:
            for _ in range(int(count)):
                words = reader.readline().decode().split()
                if not words:
                    break
                codes[words[0]] += 1
                if words[0] == "239":
                    accepted.write(words[1] + "\n")
                window.release()
        except OSError:
            pass
    took = time.monotonic() - began
    print(f"{sum(codes.values())} of {count} answered in {took:.1f} s: " +
          (", ".join(f"{code} x{n}" for code, n in sorted(codes.items())) or "none"))


def offer(conn, reader, command, message_id):
    reply = command("IHAVE " + message_id)
    if reply.startswith("335"):
        conn.sendall(article(message_id, "up.example!not-for-mail", "offered"))
        reply = reader.readline().decode().rstrip()
    print(reply)


def post(conn, reader, command, message_id):
    reply = command("POST")
    if reply.startswith("340"):
        conn.sendall(article(message_id, "", "posted"))
        reply = reader.readline().decode().rstrip()
    print(reply)


def check(conn, reader, command, file):
    names = open(file).read().split()
    there = [command("STAT " + name).startswith("223") for name in names]
    missing = [n for n, found in enumerate(there, 1) if not found]
    print(f"{len(names)} accepted, {len(missing)} missing" + (f", the last of them is number {missing[-1]}" if missing else ""))


def group(conn, reader, command, name):
    print(command("GROUP " + name))


globals()[sys.argv[1]](*connect(*sys.argv[2:6]), *sys.argv[6:])
EOF
```

Create a site with an inbound peer, a newsreader and a group, and start it:

```sh
newsite() {
    (cd "$DEMO" && printf 'feed-secret\n' >feed.pass && printf 'reader-secret\n' >reader.pass && chmod 600 ./*.pass)
    "$GONN" init --site "$SITE"
    sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" \
        -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
        -e 's/starttls: .*/starttls: ""/' "$SITE/site.yaml"
    cp "$SITE/tls/cert.pem" "$CA"
    : >"$DEMO/accepted"; : >"$DEMO/gonn.log"
    start
    g config set path-identity demo.example.net
    g group add local.demo
    g config set reader.enabled true
    g reader add reader --groups 'local.*' --password-file "$DEMO/reader.pass"
    g peer inbound set upstream feeder --password-file "$DEMO/feed.pass"
}
newsite
ls "$SITE/storage"
```

**Checkpoint.** `articles.pebble` is the article store. `metadata.sqlite` keeps only pending control messages, applied `checkgroups` and the creation times of groups.

```text
updated path-identity
local.demo
updated reader.enabled
upstream
articles.pebble
default.cycbuff
metadata.sqlite
metadata.sqlite-shm
metadata.sqlite-wal
```

## 1. The article store

Send 20,000 articles, then the same ones again:

```sh
feed 20000 first "$DEMO/accepted"
feed 20000 first "$DEMO/again"
group local.demo
g stats | grep -E '^(admission|article store|database articles|articles accepted:)'
g storage check
```

**Checkpoint.** All are accepted (`239`) once and refused (`439`) the second time. The group has each article exactly once. `flush` and `compaction` are 0, because gonn writes the first table only after about 150,000 articles; until then everything is in the store's log.

```text
20000 of 20000 answered in 0.4 s: 239 x20000
20000 of 20000 answered in 0.2 s: 439 x20000
211 20000 1 20000 local.demo
admission: running
articles accepted: 20000
database articles syncs: 1
database articles sync p50: 3.5ms
database articles sync p99: 4.97ms
article store size bytes: 5211944
article store log written bytes: 5208961
article store flush written bytes: 0
article store compaction written bytes: 0
article store compaction debt bytes: 0
metadata database ok, checked in 0s
article store ok, checked in 0s
```

## 2. `kill -9` under load

Kill gonn while it files at full speed, start it again, and ask for every article that it had acknowledged:

```sh
feed 200000 crash "$DEMO/accepted" &
sleep 3
stop -KILL
wait
start
grep 'article store checked' "$DEMO/gonn.log" | tail -1
check "$DEMO/accepted"
g stats | grep '^admission'
```

**Checkpoint.** gonn recovers without a repair command, and `0 missing`. The first line says how many of the 200,000 articles were answered before the kill.

```text
168007 of 200000 answered in 2.9 s: 239 x168007
2026/12/17 04:50:20 INFO article store checked took=78ms
188007 accepted, 0 missing
admission: running
```

## 3. A damaged store

Stop gonn, copy the article store as a backup, and overwrite six bytes in its largest table:

```sh
stop
table=$(ls -S "$SITE"/storage/articles.pebble/*.sst | head -1)
cp -Rp "$SITE/storage/articles.pebble" "$DEMO/backup"
printf 'damage' | dd of="$table" bs=1 seek=20000 conv=notrunc 2>/dev/null
"$GONN" serve --site "$SITE" 2>&1 | grep -v INFO
```

**Checkpoint.** gonn does not start, names the damaged file, and changes nothing:

```text
gonn: check article store "$DEMO/site/storage/articles.pebble": damaged: 000026.sst: pebble: file 000000: block 19650/1433: crc32c checksum mismatch 42efb764 != a3a42fcc
```

Restore the copy, as chapter 13 says:

```sh
mv "$SITE/storage/articles.pebble" "$DEMO/damaged"
cp -Rp "$DEMO/backup" "$SITE/storage/articles.pebble"
start
check "$DEMO/accepted"
```

```text
188007 accepted, 0 missing
```

A second gonn on the same site is refused:

```sh
"$GONN" serve --site "$SITE" 2>&1 | grep -v INFO
stop
```

```text
gonn: lock $DEMO/site/.serve.lock: resource temporarily unavailable
```

## 4. A full disk

Make a site on a small volume. `GONN_MIN_FREE=0` turns off the pause at 1 GiB, so that the volume really fills up:

```sh
hdiutil create -quiet -size 2g -fs APFS -volname gonn-demo "$DEMO/volume.dmg"
hdiutil attach -quiet -mountpoint "$DEMO/volume" "$DEMO/volume.dmg"
SITE=$DEMO/volume/site
export GONN_MIN_FREE=0
newsite
feed 20000 before "$DEMO/accepted"
head -1000 "$DEMO/accepted" >"$DEMO/old"
```

Fill the volume while articles arrive:

```sh
feed 300000 full "$DEMO/accepted" >"$DEMO/feed.out" &
sleep 1
cat /dev/zero >"$DEMO/volume/ballast" 2>/dev/null
sleep 2
df -m "$DEMO/volume" | awk 'NR==2 {print $4 " MB free"}'
g stats | grep '^admission'
offer '<while-full@example.net>'
post '<post-while-full@demo.example.net>'
check "$DEMO/old"
```

**Checkpoint.** gonn pauses filing, defers offers (`436`) and posts (`441`), and still serves readers. `df` still shows some free space, because APFS refuses writes before it reports 0.

```text
32 MB free
admission: disk_full; reason: out of space: article store: no space left on device
436 Article transfer deferred
441 Posting temporarily unavailable
1000 accepted, 0 missing
```

Make room again:

```sh
rm "$DEMO/volume/ballast"
sleep 5
g stats | grep '^admission'
offer '<while-full@example.net>'
post '<post-while-full@demo.example.net>'
check "$DEMO/accepted"
grep -E 'admission state|waits for space' "$DEMO/gonn.log"
```

**Checkpoint.** Filing goes on by itself, without a restart. The offer and the post that were put off are accepted, and every acknowledged article is there. The log has one line for the beginning and one for the end.

```text
admission: running
235 Article transferred
240 Article received <post-while-full@demo.example.net>
68287 accepted, 0 missing
2026/12/17 04:50:41 WARN admission state changed state=disk_full reason="out of space: article store: no space left on device" from=running error="article store: no space left on device"
2026/12/17 04:50:42 WARN sync waits for space store=articles error="article store: no space left on device"
2026/12/17 04:50:45 INFO admission state changed state=running reason="the article store has space again" from=disk_full
```

Fill it again, and stop gonn while articles wait for space:

```sh
feed 300000 again "$DEMO/accepted" >"$DEMO/feed.out" &
sleep 1
cat /dev/zero >"$DEMO/volume/ballast" 2>/dev/null
sleep 2
g stats | grep '^admission'
time stop
rm "$DEMO/volume/ballast"
start
check "$DEMO/accepted"
g stats | grep '^admission'
stop
```

**Checkpoint.** The stop does not wait for space. After the start, every acknowledged article is there.

```text
admission: disk_full; reason: out of space: article store: no space left on device

real	0m0.116s
user	0m7.394s
sys	0m3.054s
118788 accepted, 0 missing
admission: running
```

A start needs a little free space. With not one block free it ends with `open metadata database … disk I/O error`; then free some and start again.

## 5. Filing with a large history

Make a site that remembers 2 million articles, and compare the load test on an empty site and on this one. Use `ENTRIES=10000000` for the size that the epic is about; that takes about 40 seconds and 0.8 GB of memory.

```sh
cd "$REPO"
make prefill PREFILL="$DEMO/history" ENTRIES=2000000
```

```sh
make load ARTICLES=300000 CONNS=4 RANDOM_IDS=1 GROUPS=500 2>&1 | grep -E 'articles/s|accepted|^(ok|FAIL|---)'
make load ARTICLES=300000 CONNS=4 RANDOM_IDS=1 GROUPS=500 PREFILL="$DEMO/history" 2>&1 | grep -E 'articles/s|accepted|^(ok|FAIL|---)'
```

**Checkpoint.** The first result is without history, the second with it. Before this epic, gonn took about 10,900 articles/s on this Mac with 10 million entries; now it takes about 79,000 (`reports/T-13.md`).

```text
    load_test.go:65: 300000 of 300000 articles accepted over 4 connections in 3.354s: 89437 articles/s, 180.3 MB/s
--- PASS: TestTransitLoad (5.78s)
ok  	gonn/tests	6.112s
    load_test.go:65: 300000 of 300000 articles accepted over 4 connections in 3.71s: 80866 articles/s, 163.0 MB/s
--- PASS: TestTransitLoad (6.02s)
ok  	gonn/tests	6.239s
```

## Cleanup

```sh
unset GONN_MIN_FREE
hdiutil detach -quiet "$DEMO/volume"
rm -rf "${DEMO:?}"
```

To repeat the demo, begin again at [Setup](#setup).
