# Demo: the sync round, synced posts and failing disks

This guide walks an operator through the durability epic on a scratch site: watching sync rounds under a feed, a reader post that waits for its round, the free-space pause, a failed database sync, and a failed cycbuff write. A last section describes a hard reset of a Linux VM under load, which shows what a power loss costs; it was run on 2026-12-16.

## Revision and results

Every step up to the VM section was run on 2026-12-14 on an Apple M5 Max under macOS 27.2.1, with Go 1.27.4 and the system `python3`, on branch `durability/T-10` at `14e892b` (`epic/durability` with T-08B merged; the T-10 commits on top change only documentation). The outputs below are from that run. Paths in them are shortened to `$DEMO`, and times, counts and free space will differ on another run.

| Step | Result |
|---|---|
| 1. Sync rounds under a feed | Shown: 11 rounds and 10 syncs of each store for 5,000 articles in 10 s; idle rounds sync nothing |
| 2. A synced post with `GONN_SYNC_INTERVAL=1h` | Shown: `240` in 35 ms after one round that synced the cycbuff, metadata and the queue |
| 3. Free-space pause through `GONN_MIN_FREE` | Shown: `low_space`, `436` and `441`, readers served; resumed after a restart with the default |
| 4. Free-space pause through the `space` fault | Shown: paused and resumed without a restart, one log line each way |
| 5. A failed metadata sync | Shown: `failed`, `436`, `441`, expiry refused, readers served; `running` after a restart |
| 6. A failed cycbuff write | Shown: the buffer failed with the state `running`; back after a restart; `ENOSPC` defers only one filing |
| 7. Hard reset of a Linux VM under load | Shown on 2026-12-16: four resets, all 946 posts answered with `240` retrievable, `running` without a repair command ([results](#results-of-2026-12-16)) |

## Prerequisites

- A checkout of the repository at the integration revision, with Go to build it.
- `python3` (3.8 or later) for the small NNTP client below. It needs no packages.
- Two free TCP ports on 127.0.0.1, and about 1 GiB free for the site's cycbuff. More than 1 GiB must be free for steps 1 and 2, or the free-space pause starts at once.
- Bash or zsh. Paste each block into the same shell.

## Setup

Set the values for this machine once:

```sh
REPO=$HOME/GolandProjects/gonn   # the checkout
DEMO=/tmp/gonn-demo              # scratch directory; removed at the end
TRANSIT=127.0.0.1:21564          # free ports for the transit and reader listeners
READER=127.0.0.1:21563
```

Everything else follows from them. The helpers start and stop the daemon, talk to it as a feeding peer or as a newsreader, and write the fault file:

```sh
SITE=$DEMO/site CA=$DEMO/site/tls/cert.pem GONN=$DEMO/gonn FAULTS=$DEMO/gonn-faults
g() { "$GONN" "$@" --site "$SITE"; }
start() { "$1" serve --site "$SITE" >>"$DEMO/gonn.log" 2>&1 & echo $! >"$DEMO/gonn.pid"; sleep 1; }
stop() { kill "$(cat "$DEMO/gonn.pid")"; while kill -0 "$(cat "$DEMO/gonn.pid")" 2>/dev/null; do sleep 0.1; done; }
feed() { python3 "$DEMO/nntp.py" feed "$TRANSIT" "$CA" feeder feed-secret "$@"; }
offer() { python3 "$DEMO/nntp.py" offer "$TRANSIT" "$CA" feeder feed-secret "$@"; }
post() { python3 "$DEMO/nntp.py" post "$READER" "$CA" reader reader-secret "$@"; }
article() { python3 "$DEMO/nntp.py" stat "$READER" "$CA" reader reader-secret "$@"; }
faults() { printf '%s\n' "$@" >"$SITE/gonnfaults.new" && mv "$SITE/gonnfaults.new" "$SITE/gonnfaults"; }
rounds() { g stats | grep -E '^(admission|articles accepted:|sync round|database|spool default sync)'; }
```

Build the normal binary and the `gonnfaults` binary, whose fault hooks the later steps use:

```sh
mkdir -p "$DEMO" && cd "$REPO"
git log -1 --format='%h %s'
go build -mod=vendor -o "$GONN" ./cmd/gonn
go build -mod=vendor -tags gonnfaults -o "$FAULTS" ./cmd/gonn
```

```text
14e892b durability: Record T-08B as merged
```

Write the NNTP client. `feed` sends articles one at a time with `TAKETHIS`, `offer` sends one with `IHAVE`, `stat` asks for one as a newsreader, and `post` posts one and times the reply:

```sh
cat >"$DEMO/nntp.py" <<'EOF'
"""A minimal NNTP client for the durability demo.

  nntp.py feed ADDRESS CA USER PASS SECONDS RATE PREFIX
      Sends articles to local.demo with TAKETHIS, one at a time, for
      SECONDS at about RATE articles a second, and prints the replies
      counted by code.
  nntp.py offer ADDRESS CA USER PASS MESSAGE-ID
      Offers one article with IHAVE and prints gonn's replies.
  nntp.py stat ADDRESS CA USER PASS MESSAGE-ID
      Asks for an article with STAT, as a newsreader, and prints the reply.
  nntp.py post ADDRESS CA USER PASS MESSAGE-ID
      Posts one article to local.demo and prints the reply and how long
      gonn took to answer it.
"""
import collections
import email.utils
import socket
import ssl
import sys
import time


def connect(address, ca, user, password):
    host, port = address.rsplit(":", 1)
    context = ssl.create_default_context(cafile=ca)
    conn = context.wrap_socket(socket.create_connection((host, int(port))), server_hostname=host)
    reader = conn.makefile("rb")

    def command(line, want):
        conn.sendall(line.encode() + b"\r\n")
        reply = reader.readline().decode().rstrip()
        if not reply.startswith(want):
            sys.exit(f"{line.split()[0]}: {reply}")
        return reply

    greeting = reader.readline().decode()
    if not greeting.startswith("20"):
        sys.exit(f"greeting: {greeting}")
    command("AUTHINFO USER " + user, "381")
    command("AUTHINFO PASS " + password, "281")
    return conn, reader, command


def article(message_id, path, body):
    path = f"Path: {path}\r\n" if path else ""
    return (f"Message-ID: {message_id}\r\nNewsgroups: local.demo\r\n"
            f"Date: {email.utils.formatdate()}\r\nFrom: Demo <demo@example.net>\r\n"
            f"{path}Subject: Durability demo\r\n\r\n{body}\r\n.\r\n").encode()


def feed(address, ca, user, password, seconds, rate, prefix):
    conn, reader, command = connect(address, ca, user, password)
    command("MODE STREAM", "203")
    replies = collections.Counter()
    sent = 0
    began = time.monotonic()
    while time.monotonic() - began < float(seconds):
        message_id = f"<{prefix}-{sent}@example.net>"
        conn.sendall(f"TAKETHIS {message_id}\r\n".encode() +
                     article(message_id, "upstream.example!not-for-mail", "x" * 2000))
        replies[reader.readline().decode()[:3]] += 1
        sent += 1
        time.sleep(max(0, began + sent / float(rate) - time.monotonic()))
    print(f"sent {sent}: " + ", ".join(f"{code} x{n}" for code, n in sorted(replies.items())))


def offer(address, ca, user, password, message_id):
    conn, reader, command = connect(address, ca, user, password)
    conn.sendall(f"IHAVE {message_id}\r\n".encode())
    reply = reader.readline().decode().rstrip()
    if reply.startswith("335"):
        conn.sendall(article(message_id, "upstream.example!not-for-mail", "offered in the demo"))
        reply = reader.readline().decode().rstrip()
    print(reply)


def stat(address, ca, user, password, message_id):
    conn, reader, command = connect(address, ca, user, password)
    conn.sendall(f"STAT {message_id}\r\n".encode())
    print(reader.readline().decode().rstrip())


def post(address, ca, user, password, message_id):
    conn, reader, command = connect(address, ca, user, password)
    command("POST", "340")
    began = time.monotonic()
    conn.sendall(article(message_id, "", "posted in the durability demo"))
    reply = reader.readline().decode().rstrip()
    print(f"{reply} ({(time.monotonic() - began) * 1000:.0f} ms)")


if __name__ == "__main__":
    {"feed": feed, "offer": offer, "stat": stat, "post": post}[sys.argv[1]](*sys.argv[2:])
EOF
```

Create the site on the chosen ports, start it, and configure an inbound peer `upstream` (login `feeder`), a newsreader `reader`, a group `local.demo`, and a downstream `down` that takes every article but is paused, so its queue fills and is synced:

```sh
cd "$DEMO"
printf 'feed-secret\n' >feed.pass; printf 'reader-secret\n' >reader.pass; printf 'down-secret\n' >down.pass
chmod 600 ./*.pass
"$GONN" init --site "$SITE"
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" \
    -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e 's/starttls: .*/starttls: ""/' "$SITE/site.yaml"
start "$GONN"
g operator config set path-identity demo.example.net
g operator group add local.demo
g operator config set reader.enabled true
g user add reader --groups 'local.*' --password-file "$DEMO/reader.pass"
g peer inbound set upstream feeder --password-file "$DEMO/feed.pass"
g peer outbound set down 127.0.0.1:9 remote-login --password-file "$DEMO/down.pass"
g peer subscription limit down '*'
g peer subscription request down '*'
g peer pause down outbound
head -1 "$DEMO/gonn.log"
```

**Checkpoint.** The first log line lists the runtime settings, with the 1 s interval and the 1 GiB free-space minimum:

```text
updated path-identity
local.demo
updated reader.enabled
upstream
down
down
down
down
2026/12/14 01:46:44 INFO runtime settings threads=18 ingest-workers=144 max-sessions=128 metadata-readers=18 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864 storage-metrics-interval=1m0s min-free=1073741824
```

## 1. Watch the sync rounds under a feed

Read the sync lines, feed 500 articles a second for ten seconds, and read them again:

```sh
rounds
feed 10 500 steady
rounds
```

**Checkpoint.** Before the feed, one round has synced the metadata database once (the site's setup). After it, about one round has run per second, not one per article: 10 more rounds, and the cycbuff, `metadata.sqlite` and the queue of `down` each synced once per round for 5,000 articles. A round takes longer than its three syncs added up, because it also checkpoints the databases.

```text
admission: running
articles accepted: 0
spool default syncs: 0
spool default sync time: 0s
spool default sync p50: none
spool default sync p99: none
sync rounds: 1
sync round p50: 7.5ms
sync round p99: 9.95ms
database metadata syncs: 1
database metadata sync p50: 3.5ms
database metadata sync p99: 4.97ms
sent 5000: 239 x5000
admission: running
articles accepted: 5000
spool default syncs: 10
spool default sync time: 46ms
spool default sync p50: 3.88ms
spool default sync p99: 9.75ms
sync rounds: 11
sync round p50: 31.7ms
sync round p99: 49.6ms
database metadata syncs: 11
database metadata sync p50: 4.36ms
database metadata sync p99: 46.7ms
database queue down syncs: 10
database queue down sync p50: 5.83ms
database queue down sync p99: 9.92ms
```

Wait without feeding:

```sh
sleep 5
rounds
```

**Checkpoint.** Five more rounds ran, but the syncs rose by one each, for the round that wrote out the end of the feed. An idle round syncs no file.

```text
admission: running
articles accepted: 5000
spool default syncs: 11
spool default sync time: 52ms
spool default sync p50: 4.06ms
spool default sync p99: 9.82ms
sync rounds: 16
sync round p50: 26ms
sync round p99: 49.5ms
database metadata syncs: 12
database metadata sync p50: 4.57ms
database metadata sync p99: 46.4ms
database queue down syncs: 11
database queue down sync p50: 5.42ms
database queue down sync p99: 9.91ms
```

## 2. A synced post with a long interval

Restart with an hour between rounds, so that no round runs on its own, and post:

```sh
stop
GONN_SYNC_INTERVAL=1h start "$GONN"
rounds
post '<synced-1@demo.example.net>'
rounds
article '<synced-1@demo.example.net>'
g stats | grep '^reader post'
```

**Checkpoint.** No round has run before the post. The post is answered with `240` within milliseconds, not an hour, and by then one round has synced the cycbuff, `metadata.sqlite` and the queue. `articles accepted` counts transit articles only, so it stays at 0.

```text
admission: running
articles accepted: 0
spool default syncs: 0
spool default sync time: 0s
spool default sync p50: none
spool default sync p99: none
sync rounds: 0
sync round p50: none
sync round p99: none
database metadata syncs: 0
database metadata sync p50: none
database metadata sync p99: none
database queue down syncs: 0
database queue down sync p50: none
database queue down sync p99: none
240 Article received <synced-1@demo.example.net> (35 ms)
admission: running
articles accepted: 0
spool default syncs: 1
spool default sync time: 4ms
spool default sync p50: 3.5ms
spool default sync p99: 4.97ms
sync rounds: 1
sync round p50: 15ms
sync round p99: 19.9ms
database metadata syncs: 1
database metadata sync p50: 3.5ms
database metadata sync p99: 4.97ms
database queue down syncs: 1
database queue down sync p50: 3.5ms
database queue down sync p99: 4.97ms
223 0 <synced-1@demo.example.net> Article exists
reader post p50: 35ms
reader post p99: 49.7ms
```

## 3. The free-space pause through `GONN_MIN_FREE`

Restart with a minimum far above the free space of any disk:

```sh
stop
GONN_MIN_FREE=100000GiB start "$GONN"
sleep 1
g stats | grep '^admission'
offer '<paused-1@example.net>'
post '<paused-post@demo.example.net>'
article '<synced-1@demo.example.net>'
grep 'state=low_space' "$DEMO/gonn.log" | tail -1
```

**Checkpoint.** The first round finds too little space. The state is `low_space` with the filesystem and its free space, the offer is deferred with `436`, the post gets `441`, and the newsreader still reads. The change is logged once:

```text
admission: low_space; reason: low free space: $DEMO/site/storage has 779.1 GiB free, below 97.7 TiB
436 Article transfer deferred
441 Posting temporarily unavailable (5 ms)
223 0 <synced-1@demo.example.net> Article exists
2026/12/14 01:47:03 WARN admission state changed state=low_space reason="low free space: $DEMO/site/storage has 779.1 GiB free, below 97.7 TiB" from=running
```

Restart with the default minimum:

```sh
stop
start "$GONN"
g stats | grep '^admission'
offer '<paused-1@example.net>'
```

**Checkpoint.** The deferred article is taken now:

```text
admission: running
235 Article transferred
```

## 4. The free-space pause without a restart: the `space` fault

`GONN_MIN_FREE` is read at start, so step 3 needed restarts. The `gonnfaults` binary reads `$SITE/gonnfaults` on each round and write instead, so a fault can change while the daemon runs. Its format is in `reports/T-04.md`; `faults` writes it through a rename. Make the metadata filesystem report 1 MiB free, then 2 GiB:

```sh
stop
start "$FAULTS"
grep 'fault hooks enabled' "$DEMO/gonn.log" | tail -1
faults 'space metadata 1048576'
sleep 2
g stats | grep '^admission'
offer '<space-1@example.net>'
faults 'space metadata 2147483648'
sleep 2
g stats | grep '^admission'
offer '<space-1@example.net>'
grep -E 'state=(low_space|running)' "$DEMO/gonn.log" | tail -2
```

**Checkpoint.** The binary warns that its hooks are on. Admission pauses within a round of the first fault and resumes within a round of the second, with one log line each way:

```text
2026/12/14 01:47:06 WARN fault hooks enabled file=$DEMO/site/gonnfaults
admission: low_space; reason: low free space: $DEMO/site/storage has 1 MiB free, below 1 GiB
436 Article transfer deferred
admission: running
235 Article transferred
2026/12/14 01:47:07 WARN admission state changed state=low_space reason="low free space: $DEMO/site/storage has 1 MiB free, below 1 GiB" from=running
2026/12/14 01:47:09 INFO admission state changed state=running reason="enough free space: $DEMO/site/storage has 2 GiB free, minimum 1 GiB" from=low_space
```

## 5. A failed metadata sync

Make every sync of `metadata.sqlite` fail with `EIO`, and give the round something to sync:

```sh
faults 'sync metadata fail'
offer '<sync-fail-1@example.net>'
sleep 2
g stats | grep '^admission'
grep -E 'sync failed|state=failed' "$DEMO/gonn.log" | tail -2
offer '<sync-fail-2@example.net>'
post '<sync-fail-post@demo.example.net>'
article '<synced-1@demo.example.net>'
g operator expire
```

**Checkpoint.** The offer is accepted, because replies do not wait for a round. The next round's metadata sync fails, and the state becomes `failed`, with the store and the error, each logged once. Then offers get `436`, posts `441`, and expiry refuses its writes, while the newsreader still reads:

```text
235 Article transferred
admission: failed; reason: metadata database failed; failed: metadata (database sync failed: sync $DEMO/site/storage/metadata.sqlite-wal: input/output error)
2026/12/14 01:47:12 ERROR sync failed store=metadata error="database sync failed: sync $DEMO/site/storage/metadata.sqlite-wal: input/output error"
2026/12/14 01:47:12 ERROR admission state changed state=failed reason="metadata database failed" from=running store=metadata error="database sync failed: sync $DEMO/site/storage/metadata.sqlite-wal: input/output error"
436 Article transfer deferred
441 Posting temporarily unavailable (4 ms)
223 0 <synced-1@demo.example.net> Article exists
gonn: expiry incomplete (cleared 0 body references, 0 history entries, 0 queued deliveries, and 0 ownership records): metadata database failed: expiry skips its writes until a restart
```

Lifting the fault does not end `failed`; a restart does:

```sh
faults
stop
start "$FAULTS"
g stats | grep '^admission'
offer '<sync-fail-2@example.net>'
```

```text
admission: running
235 Article transferred
```

## 6. A failed cycbuff write

Make the next article write to the cycbuff `default` fail with `EIO`, then lift the fault:

```sh
faults 'write cycbuff:default EIO'
offer '<write-fail-1@example.net>'
faults
sleep 2
g stats | grep '^admission'
grep 'sync failed store=cycbuff' "$DEMO/gonn.log" | tail -1
offer '<write-fail-2@example.net>'
article '<synced-1@demo.example.net>'
```

**Checkpoint.** The filing is deferred, and the buffer is marked failed within a round, reported through the round as `sync failed` with `cycbuff write failed` in the error. The admission state stays `running`, but with no other cycbuff, the next offer is deferred too, although the fault is gone. Earlier articles stay readable:

```text
436 Article transfer deferred
admission: running; failed: cycbuff:default (cycbuff write failed: write cycbuff article: write $DEMO/site/storage/default.cycbuff: input/output error)
2026/12/14 01:47:15 ERROR sync failed store=cycbuff:default error="cycbuff write failed: write cycbuff article: write $DEMO/site/storage/default.cycbuff: input/output error"
436 Article transfer deferred
223 0 <synced-1@demo.example.net> Article exists
```

A restart returns the buffer to service, and the article that failed is taken:

```sh
stop
start "$FAULTS"
g stats | grep '^admission'
offer '<write-fail-1@example.net>'
article '<write-fail-1@example.net>'
```

```text
admission: running
235 Article transferred
223 0 <write-fail-1@example.net> Article exists
```

A write that fails for lack of space only defers that one filing:

```sh
faults 'write cycbuff:default ENOSPC'
offer '<enospc-1@example.net>'
faults
offer '<enospc-1@example.net>'
sleep 2
g stats | grep '^admission'
```

```text
436 Article transfer deferred
235 Article transferred
admission: running
```

## Cleanup

Stop the daemon and remove the scratch directory:

```sh
stop
rm -rf "${DEMO:?}"
```

To reset instead, for another run, stop the daemon, remove `$DEMO/site` and `$DEMO/gonn.log`, and repeat the setup from `"$GONN" init`.

## 7. Hard reset of a Linux VM under load

This step needs a hard reset of a virtual machine, which no daemon test can do: the tests kill the process (T-06), and a process crash keeps the kernel's page cache. Here the page cache goes too, as in a power loss. The expected result follows from ADR 0001 and the daemon tests:

- every reader post answered with `240` before the reset is retrievable afterwards;
- gonn starts on the site without a repair command, with `admission: running`;
- transit articles from about the last second before the reset may be missing, and the stores recover from any disagreement as chapter 13 of the handbook describes.

### Results of 2026-12-16

Run on the closeout branch (`ba87992` plus the log lines for expiry and outbound connections), in a throwaway Lima VM instead of the Podman machine described below: Ubuntu 26.04 on ext4, 4 CPUs, 4 GiB, with the VM's own `python3`. The reset was `kill -9` on the VM's host process. One connection fed about 500 articles a second and a second one posted in a loop, with the replies recorded on the host.

| Reset | Seconds under load | Confirmed posts | Retrievable afterwards | State after the start | References to lost transit articles cleared by expiry |
|---|---|---|---|---|---|
| 1 | 60 | 59 | 59 | `running` | 407 |
| 2 | 45 | 405 | 405 | `running` | 0 |
| 3 | 20 | 181 | 181 | `running` | 1 |
| 4 | 33 | 301 | 301 | `running` | 1 |

In reset 1 the last post was about 30 seconds before the kill: the limit of 60 posts an hour, which is newer than this guide, stopped the loop. For the others it was lifted with `gonn config set reader.posts-per-hour 0`, and posts ran up to the kill. After each reset gonn started with no other command, `gonn storage check` found the metadata database sound, and a new post was accepted and read.

The reset loses the guest's page cache, not the host's: a write the VM had handed to its virtual disk survives. A power loss of the host itself, or a disk that ignores flushes, is not shown.

### Steps

It uses the Linux VM and container image of the INN fixture, `developer/done/2026-11-29-gonn/inn-relay/` (on a Mac, the Podman machine `podman-machine-default`; see that README for starting it and for building a Linux binary). The site must live on the VM's own disk, not on a folder shared from the host, and the record of confirmed posts must live outside the VM, so that the reset loses the one and not the other.

Values, in addition to the setup above, on the host:

```sh
MACHINE=podman-machine-default
VMDEMO=/var/tmp/gonn-reset                  # on the VM's disk; /var survives a reboot
SHARED=$(cd "$DEMO" && pwd -P)             # $DEMO by its real path, which the VM sees too (/private/tmp on a Mac)
GUESTARCH=arm64                             # the VM's architecture
```

1. Build a Linux binary into the shared directory, copy the demo client next to it, and build the fixture's image in the VM's default image store, which has `python3`:

   ```sh
   cd "$REPO"
   CGO_ENABLED=0 GOOS=linux GOARCH=$GUESTARCH go build -mod=vendor -o "$SHARED/gonn-linux" ./cmd/gonn
   podman machine start "$MACHINE"
   podman machine ssh "$MACHINE" "podman build --target relay --tag gonn-demo-client \
     --file '$REPO/developer/done/2026-11-29-gonn/inn-relay/Containerfile' '$REPO/developer/done/2026-11-29-gonn/inn-relay'"
   ```

2. (Since the operator-interface and moderated-groups epics, the setup block's commands are `gonn config set`, `gonn group add` and `gonn reader add`, and the post limit must be lifted with `gonn config set reader.posts-per-hour 0`.) In the VM (`podman machine ssh "$MACHINE"`), set `DEMO=$VMDEMO`, `GONN=$VMDEMO/gonn` and the other values of the setup above, copy `$SHARED/gonn-linux` to `$GONN` and `$SHARED/nntp.py` to `$VMDEMO/nntp.py`, and run the site setup block. Then redefine the client helpers to run in the image, on the VM's network:

   ```sh
   py() { podman run --rm --network host -v "$VMDEMO:$VMDEMO" --entrypoint python3 gonn-demo-client "$VMDEMO/nntp.py" "$@"; }
   feed() { py feed "$TRANSIT" "$CA" feeder feed-secret "$@"; }
   post() { py post "$READER" "$CA" reader reader-secret "$@"; }
   article() { py stat "$READER" "$CA" reader reader-secret "$@"; }
   ```

3. From a host terminal, feed the VM for ten minutes, and from a second one post in a loop, recording the replies on the host:

   ```sh
   podman machine ssh "$MACHINE" "cd $VMDEMO && . ./helpers.sh && feed 600 500 reset" &
   podman machine ssh "$MACHINE" "cd $VMDEMO && . ./helpers.sh && \
     i=0; while :; do i=\$((i+1)); post \"<reset-\$i@demo.example.net>\"; done" | tee "$DEMO/posts.txt"
   ```

   (`helpers.sh` is the setup's variables and helpers, with the redefinitions of step 2, saved in `$VMDEMO`.)

4. After a minute, reset the VM hard from the host, without shutting it down. On a Mac, kill the hypervisor process of the machine (`vfkit` for the `applehv` provider): `pkill -9 -f "vfkit.*$MACHINE"`. On a Linux host, use the hypervisor's reset (`virsh reset <domain>`). Both loops on the host end with connection errors.

5. Start the VM again (`podman machine start "$MACHINE"`), log in, load `helpers.sh`, and start gonn on the same site, with no other command first: `start "$GONN"`, then `g stats | grep '^admission'`.

6. Check every confirmed post:

   ```sh
   grep -o '^240 Article received <[^>]*>' "$DEMO/posts.txt" | grep -o '<[^>]*>' >"$DEMO/confirmed.txt"
   wc -l <"$DEMO/confirmed.txt"
   podman machine ssh "$MACHINE" "cd $VMDEMO && . ./helpers.sh && \
     while read -r id; do article \"\$id\"; done" <"$DEMO/confirmed.txt" | grep -vc '^223 '
   ```

**Expected.** `admission: running`, and the last command prints `0`: no post answered with `240` is missing. `gonn operator expire` may log `cleared references to damaged cycbuff records` once for transit articles of the last moments. To clean up, stop gonn in the VM, remove `$VMDEMO`, `podman rmi gonn-demo-client`, and stop the machine.
