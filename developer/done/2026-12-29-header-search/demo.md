# Demo: header search

Run on 2026-12-29 on macOS 27.2 from `epic/header-search` at `452837b5`, three times in all while the guide took its last form. The blocks were run in order in one Bash, the last time taken from this file by a script and with the Bash 3.2 of macOS. The output shown is what they printed. Times, process IDs, the numbers of an unfinished rebuild, `added` after the crash and the MiB in section 7 differ a little on each run. **The newsreader in the browser, sections 3 and 6, awaits the operator.**

One gonn runs in a scratch directory on loopback. A small client plays a peer that sends eight articles about helmets and books, and 150,000 that only take up space. `ada` may read all groups but `demo.board`, and `bob` may read all. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. The header file follows | US-01, US-04, US-05 |
| 2. Search over all groups, and the whole thread | US-01, US-02 |
| 3. The same in the web newsreader | US-01, US-02 |
| 4. `XPAT`, and one search at a time | US-03 |
| 5. Make the file again; lose it; crash | US-04, US-05 |
| 6. Switch search off and on | US-04 |
| 7. Too little room | US-04, US-05 |

## Prerequisites

- A checkout at the revision above, with Go to build it, `python3` and `curl`.
- Two free TCP ports on loopback: 24671 and 24672. The setup says so if one is in use.
- 4 GB free below `/tmp`. If that is in memory, as on some Linux systems, set `DEMO` to a directory on a disk.
- Bash. Paste each block into the same shell, in order. A shell at a terminal also prints lines such as `[1] 4711` and `Done` for programs in the background; they are not shown here.

The shell part takes about a minute.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-header-search-demo       # scratch directory; removed at the end
NNTP=24671 WEB=24672                    # two free ports on 127.0.0.1
FILLER=150000                           # articles that only take up space
ls -d "$DEMO" 2>/dev/null
for port in $NNTP $WEB; do nc -z 127.0.0.1 $port 2>/dev/null && echo "port $port is in use"; done
```

This must not say that the directory exists or a port is in use.

Build gonn, make a site with five groups and three accounts, and start it. The passwords are random, and only for this demo:

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
start() { : >ready; "$DEMO/gonn" serve --site "$DEMO/site" >ready 2>>serve.log & PID=$!; until grep -q ready ready || ! kill -0 $PID; do sleep 0.1; done; }
stop() { kill $PID; wait $PID; }
await() { for n in $(seq 300); do g search status 2>&1 | grep -q "$1" && return; sleep 0.2; done; echo "waited in vain for $1"; }
g init >/dev/null
sed -e "s/127.0.0.1:1563/127.0.0.1:$NNTP/" -e 's/starttls: 127.0.0.1:1119/starttls: ""/' \
    -e "s/127.0.0.1:8443/127.0.0.1:$WEB/" site/site.yaml >new.yaml && cat new.yaml >site/site.yaml
start
g config set path-identity news.demo.example
g config set reader.enabled true; g config set web.enabled true; g config set web.readers true
for group in cycling family books board filler; do g group add demo.$group --description "Talk about $group"; done
for name in ada bob feeder; do python3 -c 'import secrets; print(secrets.token_hex(8))' >$name.password; done
g reader add ada --groups 'demo.*,!demo.board' --password-file ada.password
g reader add bob --groups 'demo.*' --password-file bob.password
g peer inbound set feeder.example feeder --password-file feeder.password
```

```text
updated path-identity
updated reader.enabled
updated web.enabled
updated web.readers
demo.cycling
demo.family
demo.books
demo.board
demo.filler
feeder.example
```

Write three small programs. `feed.py` is a peer that sends articles; `nntp.py` a newsreader; `hits.py` prints what a search found.

```sh
cat >session.py <<'EOF'
import os, socket, ssl
def connect(user, *first, buffer=None):
    raw = socket.socket()
    if buffer: raw.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, buffer)
    raw.connect(("127.0.0.1", int(os.environ["NNTP"])))
    conn = ssl.create_default_context(cafile="site/tls/cert.pem").wrap_socket(raw, server_hostname="localhost")
    replies = conn.makefile("rb"); replies.readline()
    for command in (*first, f"AUTHINFO USER {user}", "AUTHINFO PASS " + open(user + ".password").read().strip()):
        conn.sendall(command.encode() + b"\r\n"); reply = replies.readline().decode().strip()
    assert reply.startswith("281"), reply
    return conn, replies
EOF
cat >feed.py <<'EOF'
import collections, sys, time
from email.utils import formatdate
from session import connect
conn, replies = connect("feeder")
def article(name, group, author, subject, days=0, answers="", text="A line of text."):
    lines = ["Path: feeder.example!not-for-mail", f"From: {author}", f"Newsgroups: {group}", f"Subject: {subject}",
        f"Message-ID: <{name}@feeder.example>", f"Date: {formatdate(time.time() - days * 86400)}"]
    if answers: lines.append("References: " + " ".join(f"<{a}@feeder.example>" for a in answers.split()))
    return f"TAKETHIS <{name}@feeder.example>\r\n".encode() + "\r\n".join([*lines, "", text, ".", ""]).encode()
def feed(articles, at_once=1):
    count = collections.Counter()
    for at in range(0, len(articles), at_once):
        part = articles[at:at + at_once]; conn.sendall(b"".join(part))
        count.update(replies.readline()[:3].decode() for _ in part)
    print(", ".join(f"{n} times {code}" for code, n in count.items()))
jurgen, anna, cem = "=?ISO-8859-1?Q?J=FCrgen_M=FCller?= <jm@example.org>", "Anna Sample <anna@example.net>", "Cem <cem@example.com>"
if sys.argv[1] == "news":
    feed([
        article("helmet-1", "demo.cycling", jurgen, "=?ISO-8859-1?Q?Fahrradhelm_f=FCr_Kinder?=", 12),
        article("helmet-2", "demo.cycling", anna, "=?UTF-8?B?UmU6IEZhaHJyYWRoZWxtIGbDvHIgS2luZGVy?=", 11, "helmet-1"),
        article("helmet-3", "demo.family", cem, "Re: Fahrradhelm für Kinder", 10, "helmet-1 helmet-2"),
        article("red-1", "demo.cycling", cem, "My red helmet", 6),
        article("red-2", "demo.cycling", anna, "A helmet, and not a red one", 5),
        article("book-1", "demo.books", "Zoë <zoe@example.org>", "Müller's Café, a novel", 3),
        article("book-2", "demo.books", anna, "What I read in December", 2, text="Nothing about a helmet."),
        article("board-1", "demo.board", "Bob <bob@example.org>", "Who pays for the helmets?", 1)])
elif sys.argv[1] == "filler":
    feed([article(f"filler-{n}", "demo.filler", f"Filler {n % 1000} <filler@example.org>", f"Filler {n} " + "to take up some space " * 5) for n in range(1, int(sys.argv[2]) + 1)], 500)
else:
    feed([article(sys.argv[2], "demo.cycling", anna, sys.argv[3])])
EOF
cat >nntp.py <<'EOF'
import sys
from session import connect
conn, replies = connect(sys.argv[1], "MODE READER")
for command in sys.argv[2:]:
    print(">", command); conn.sendall(command.encode() + b"\r\n")
    reply = replies.readline().decode("utf-8", "replace").rstrip(); print("<", reply)
    if reply.startswith("221"):
        while (line := replies.readline()) != b".\r\n": print("<  ", line.decode("utf-8", "replace").rstrip())
EOF
cat >hits.py <<'EOF'
import json, sys
answer = json.load(sys.stdin)
if "error" in answer: sys.exit(print("error:", answer["error"]["code"]))
rows = answer["thread"]["articles"] if "thread" in answer else answer["hits"]
for row in rows:
    print(f"{row['group']}:{row['number']}", "  " * row.get("depth", 0) + row["from"], row.get("subject", ""), sep=" | ")
print(len(rows), "found" + (", only in " + answer["onlyGroup"] if answer.get("onlyGroup") else ""))
EOF
export NNTP
```

## 1. The header file follows

The peer sends its articles. Some have names and subjects with umlauts, encoded in two ways or as plain UTF-8:

```sh
python3 feed.py news
python3 feed.py filler $FILLER
```

```text
8 times 239
150000 times 239
```

A moment later the header file has them all:

```sh
sleep 2; g search status | head -14
```

```text
search: on
state: following
complete: yes
rows: 150008
size bytes: 30146560
segments: 1
oldest arrived: 2026-12-29T20:19:05Z
newest arrived: 2026-12-29T20:19:08Z
behind articles: 0
lag: 0s
damaged blocks: 0
missing segments: 0
unreadable articles: 0
rebuild: none
```

## 2. Search over all groups, and the whole thread

Log in as both, and define `search`, which asks the reader API and prints group, number, author and subject. `helm` is found inside `Fahrradhelm` and `helmet`, the newest article first. The text of "What I read in December" has the word too, but the text is not searched:

```sh
API=https://localhost:$WEB/readers/api/v1
export CURL_CA_BUNDLE=$DEMO/site/tls/cert.pem
for name in ada bob; do
    printf '{"username": "%s", "password": "%s"}' $name "$(cat $name.password)" |
        curl -sS -c $name.cookie -H 'Content-Type: application/json' --data @- -o /dev/null -w "$name: %{http_code}\n" $API/session
done
search() { local who=$1 word; shift; local words=(); for word in "$@"; do words+=(--data-urlencode "$word"); done
    curl -sS -G -b $who.cookie "${words[@]}" $API/search | python3 hits.py; }
search ada subject=helm
```

```text
ada: 200
bob: 200
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:3 | Cem | My red helmet
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
5 found
```

`ada` got no hint of an article in `demo.board`. For `bob` it is there:

```sh
search bob subject=helm
```

```text
demo.board:1 | Bob | Who pays for the helmets?
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:3 | Cem | My red helmet
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
6 found
```

Without accents, by author, by address, a phrase, and one group. The hidden group looks like one without hits:

```sh
echo '- fur';                      search ada subject=fur
echo '- cafe muller';              search ada 'subject=cafe muller'
echo '- author muller';            search ada author=muller
echo '- author example.net, helm'; search ada author=example.net subject=helm
echo '- red helmet';               search ada 'subject=red helmet'
echo '- "red helmet"';             search ada 'subject="red helmet"'
echo '- helm in demo.family';      search ada subject=helm groups=demo.family
echo '- helm in demo.board';       search ada subject=helm groups=demo.board
```

```text
- fur
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
3 found
- cafe muller
demo.books:1 | Zoë | Müller's Café, a novel
1 found
- author muller
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
1 found
- author example.net, helm
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
2 found
- red helmet
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:3 | Cem | My red helmet
2 found
- "red helmet"
demo.cycling:3 | Cem | My red helmet
1 found
- helm in demo.family
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
1 found
- helm in demo.board
0 found
```

Days: from 11 days ago to 6 days ago. The first helmet is 12 days old, and the last one 5:

```sh
day() { python3 -c 'import sys, time; print(time.strftime("%Y-%m-%d", time.gmtime(time.time() - int(sys.argv[1]) * 86400)))' $1; }
search ada subject=helm first=$(day 11) last=$(day 6)
```

```text
demo.cycling:3 | Cem | My red helmet
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
3 found
```

The whole thread of the second article: the one above it, and the answer, which is in another group:

```sh
curl -sS -b ada.cookie $API/groups/demo.cycling/articles/2/thread | python3 hits.py
```

```text
demo.cycling:1 | Jürgen Müller | 
demo.cycling:2 |   Anna Sample | 
demo.family:1 |     Cem | 
3 found
```

## 3. The same in the web newsreader

**Awaiting operator verification.** It needs a browser in which you accept the site's own certificate. The browser that Claude could use refused it, and to accept it is up to you. The steps and texts are from the app's source and [the readers' handbook](../../../docs/reader/browser/06-finding.md). [T-06](reports/T-06.md) tried the same views on another site.

```sh
echo https://localhost:$WEB/readers/
cat ada.password
```

Open the first line, and log in as `ada` with the second as password.

| | Do | See |
|---|---|---|
| 1 | Press `Shift`+`S` | The search, with fields for subject, author, groups and days |
| 2 | Type `helm` into **Subject**, and press Enter | The five hits of `ada` above, the newest first, each with a dot for unread. None is from `demo.board` |
| 3 | Press `↓` until "Re: Fahrradhelm für Kinder" in `demo.cycling`, then Space | The article opens |
| 4 | Press `t` | "Whole thread": three articles, the first by Jürgen Müller, and the last from `demo.family` |
| 5 | Press Esc until the results are back | The same row; it is paler and has no dot, since the article is read |
| 6 | Press `/`, change the subject to `"red helmet"`, and press Enter | One hit, "My red helmet" |
| 7 | Leave the page open for section 6 | |

## 4. XPAT, and one search at a time

A newsreader sends both cases of each letter. The pattern matches the decoded header, and the reply has it as it is in the article. slrn looks for the answers to an article in `References`:

```sh
python3 nntp.py ada "GROUP demo.cycling" "XPAT Subject 1- *[Hh][Ee][Ll][Mm]*" "XPAT From 1- *[Mm][üÜ][Ll][Ll][Ee][Rr]*" \
    "XPAT References 1- *<helmet-1@feeder.example>*" "XPAT Subject <red-1@feeder.example> *red*" QUIT
```

```text
> GROUP demo.cycling
< 211 4 1 4 demo.cycling
> XPAT Subject 1- *[Hh][Ee][Ll][Mm]*
< 221 Headers follow
<   1 =?ISO-8859-1?Q?Fahrradhelm_f=FCr_Kinder?=
<   2 =?UTF-8?B?UmU6IEZhaHJyYWRoZWxtIGbDvHIgS2luZGVy?=
<   3 My red helmet
<   4 A helmet, and not a red one
> XPAT From 1- *[Mm][üÜ][Ll][Ll][Ee][Rr]*
< 221 Headers follow
<   1 =?ISO-8859-1?Q?J=FCrgen_M=FCller?= <jm@example.org>
> XPAT References 1- *<helmet-1@feeder.example>*
< 221 Headers follow
<   2 <helmet-1@feeder.example>
> XPAT Subject <red-1@feeder.example> *red*
< 221 Headers follow
<   <red-1@feeder.example> My red helmet
> QUIT
< 205 Connection closing
```

`greedy.py` asks for 150,000 lines as `ada` and does not take them. Another search of `ada` waits 10 seconds, then gets `403`, and its session goes on. `bob` can search meanwhile, and `ada` again once the first one is gone:

```sh
cat >greedy.py <<'EOF'
import time
from session import connect
conn, replies = connect("ada", "MODE READER", buffer=4096)
conn.sendall(b"GROUP demo.filler\r\nXPAT Subject 1- *\r\n")
replies.readline(); print(replies.readline().decode().strip(), flush=True); time.sleep(15)
EOF
python3 greedy.py >greedy.txt & GREEDY=$!
until grep -q 221 greedy.txt; do sleep 0.1; done
python3 nntp.py ada "GROUP demo.cycling" "XPAT Subject 1- *helm*" DATE | sed 's/^< 111 .*/< 111 (the time)/'
python3 nntp.py bob "GROUP demo.board" "XPAT Subject 1- *helm*"
wait $GREEDY
python3 nntp.py ada "GROUP demo.cycling" "XPAT Subject 1- *helm*"
```

```text
> GROUP demo.cycling
< 211 4 1 4 demo.cycling
> XPAT Subject 1- *helm*
< 403 Too many searches at once; try again later
> DATE
< 111 (the time)
> GROUP demo.board
< 211 1 1 1 demo.board
> XPAT Subject 1- *helm*
< 221 Headers follow
<   1 Who pays for the helmets?
> GROUP demo.cycling
< 211 4 1 4 demo.cycling
> XPAT Subject 1- *helm*
< 221 Headers follow
<   1 =?ISO-8859-1?Q?Fahrradhelm_f=FCr_Kinder?=
<   2 =?UTF-8?B?UmU6IEZhaHJyYWRoZWxtIGbDvHIgS2luZGVy?=
<   3 My red helmet
<   4 A helmet, and not a red one
```

## 5. Make the file again; lose it; crash

While gonn makes a new file, searches use the old one. That takes about a second here, so on a faster machine it may be over before the status shows it:

```sh
g search rebuild; search ada 'subject="red helmet"'
g search status | grep -E '^(state|complete|rows|rebuild)'
await 'rebuild: none'
g search status | grep -E '^(state|complete|rows|rebuild)'
```

```text
gonn makes the header file again; gonn search status shows how far it is
demo.cycling:3 | Cem | My red helmet
1 found
state: following
complete: yes
rows: 150008
rebuild: running
rebuild started: 2026-12-29T20:19:26Z
rebuild rows: 3550
rebuild size bytes: 524288
rebuild behind articles: 146508
state: following
complete: yes
rows: 150008
rebuild: none
```

Delete the file while gonn is stopped. gonn makes it again beside its other work:

```sh
stop; rm -r site/storage/headers; start
g search status | grep -E '^(state|complete|rows)'
await 'complete: yes'
g search status | grep -E '^(state|complete|rows)'
grep 'header file' serve.log | tail -4
search ada 'subject="red helmet"'
```

```text
state: rebuilding
complete: no
rows: 17136
state: following
complete: yes
rows: 150008
2026/12/29 21:19:05 INFO the header file is complete rows=0 added=0 took=0s
2026/12/29 21:19:26 INFO the header file is made again, as asked
2026/12/29 21:19:27 INFO the new header file is complete and replaces the old one rows=150008 before=150008 took=923ms
2026/12/29 21:19:28 INFO the header file is complete rows=150008 added=150008 took=952ms
demo.cycling:3 | Cem | My red helmet
1 found
```

Take an article, and kill gonn at once. The newest rows were only in memory; the next start adds them from the articles (`added`), and none is missing. Linux words the line about the kill differently:

```sh
python3 feed.py one kill-1 'A blue helmet, just before the crash'
kill -9 $PID; wait $PID; start
g search status | grep -E '^(state|complete|rows|damaged|missing)'
search ada subject=blue
grep 'header file' serve.log | tail -1
```

```text
1 times 239
bash: line 156: 69941 Killed: 9                  "$DEMO/gonn" serve --site "$DEMO/site" > ready 2>> serve.log
state: following
complete: yes
rows: 150009
damaged blocks: 0
missing segments: 0
demo.cycling:5 | Anna Sample | A blue helmet, just before the crash
1 found
2026/12/29 21:19:28 INFO the header file is complete rows=150009 added=120 took=1ms
```

## 6. Switch search off and on

Switching it off deletes the file. A search over all groups then answers `group_needed`. One over one group reads the articles, and `XPAT` works as before:

```sh
du -sh site/storage/headers; ls site/storage
g search disable --yes; sleep 2; ls -d site/storage/headers
g search status | grep -E '^(search|state|complete|rows|size bytes):'
search ada subject=helm
search ada subject=helm groups=demo.cycling
python3 nntp.py ada "GROUP demo.cycling" "XPAT Subject 1- *blue*"
```

```text
 29M	site/storage/headers
articles.pebble
default.cycbuff
headers
metadata.sqlite
metadata.sqlite-shm
metadata.sqlite-wal
users
updated search.enabled
ls: site/storage/headers: No such file or directory
search: off
state: off
complete: no
rows: 0
size bytes: 0
error: group_needed
demo.cycling:5 | Anna Sample | A blue helmet, just before the crash
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:3 | Cem | My red helmet
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
5 found, only in demo.cycling
> GROUP demo.cycling
< 211 5 1 5 demo.cycling
> XPAT Subject 1- *blue*
< 221 Headers follow
<   5 A blue helmet, just before the crash
```

In the web newsreader (awaiting operator verification, as section 3): press `/`, set the subject to `helm`, leave **Groups** empty, and press Enter. It says "The server can search only one group at a time now. Enter the name of one group." Enter `demo.cycling`: the hits come with "Only demo.cycling was searched."

Switch it on again, and gonn makes the file:

```sh
g search enable
await 'complete: yes'
g search status | grep -E '^(search|state|complete|rows):'
search ada subject=helm
```

```text
updated search.enabled
search: on
state: following
complete: yes
rows: 150009
demo.cycling:5 | Anna Sample | A blue helmet, just before the crash
demo.cycling:4 | Anna Sample | A helmet, and not a red one
demo.cycling:3 | Cem | My red helmet
demo.family:1 | Cem | Re: Fahrradhelm für Kinder
demo.cycling:2 | Anna Sample | Re: Fahrradhelm für Kinder
demo.cycling:1 | Jürgen Müller | Fahrradhelm für Kinder
6 found
```

## 7. Too little room

This does not fill the disk. The block makes a file of 300 MB, the ballast, and starts gonn with a `GONN_MIN_FREE` of 30 MB less than what is free then. For 150,000 articles it wants 58 MB, so it does not begin to make the file, says why, and goes on taking articles.

If other programs write or free more than about 25 MB on this disk meanwhile, the state or the admission differs. Then paste the block again.

```sh
dd if=/dev/urandom of=ballast bs=1048576 count=300 2>/dev/null
stop; rm -r site/storage/headers; sync
room() { python3 -c 'import os; s = os.statvfs("site/storage"); print(s.f_bavail * s.f_frsize)'; }
export GONN_MIN_FREE=$(( $(room) / 1048576 - 30 ))MiB
start; sleep 2
g search status | grep -E '^(search|state|complete|rows|behind articles):'
g stats | grep admission
python3 feed.py one full-1 'A green helmet, while there is no room'
search ada subject=green groups=demo.cycling
```

```text
search: on
state: paused; reason: there is no room for the header file: it needs 58 MiB, and gonn can write 30 MiB before it takes no more articles
complete: no
rows: 0
behind articles: 150009
admission: running
offers deferred admission stopped: 0
1 times 239
demo.cycling:6 | Anna Sample | A green helmet, while there is no room
1 found, only in demo.cycling
```

Remove the ballast. gonn goes on by itself, without a restart:

```sh
rm ballast
await 'complete: yes'
g search status | grep -E '^(state|complete|rows)'
search ada subject=green
unset GONN_MIN_FREE
```

```text
state: following
complete: yes
rows: 150010
demo.cycling:6 | Anna Sample | A green helmet, while there is no room
1 found
```

## Cleanup

```sh
stop
cd "$REPO" && rm -r "$DEMO"
```

The guide can then be run again from the start. If a run was broken off, end its gonn with `kill $PID` first.

## Not covered here

- **Awaiting operator verification:** the web newsreader (sections 3 and 6), and a run on Linux. The commands are meant for both, but only macOS was tried.
- Thunderbird and slrn themselves. The patterns are of the kind they send ([T-07](reports/T-07.md)).
- The load of a feed (US-05). The numbers are in [`measurements.md`](measurements.md).
