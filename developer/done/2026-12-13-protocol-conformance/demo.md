# Demo: protocol conformance

Run on 2026-12-15 on macOS from `epic/protocol-conformance` at `966bdad`. Every block was run in order in one Bash shell, and the output shown is what it printed. Times and creation dates differ on each run.

One gonn runs in a scratch directory. A small client speaks NNTP to it as a newsreader (`alice`) and as a peer (`upstream`). The stories are in [`user-stories.md`](user-stories.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Two free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

Set the values for this machine once:

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-conformance-demo         # scratch directory; removed at the end
TRANSIT=127.0.0.1:23571                 # two free ports
READER=127.0.0.1:23572
```

Build gonn and write the client. It logs in, sends each line of its input as a command, and prints the replies. `@file` at the end of a line sends that article after the command.

```sh
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
cat >nntp.py <<'EOF'
import socket, ssl, sys
MULTI = {"100", "101", "215", "220", "221", "222", "224", "225", "230", "231"}
address, ca, user, password = sys.argv[1:5]
host, port = address.rsplit(":", 1)
raw = socket.create_connection((host, int(port)))
conn = ssl.create_default_context(cafile=ca).wrap_socket(raw, server_hostname=host)
replies = conn.makefile("rb")

def line():
    return replies.readline().decode("utf-8", "replace").rstrip("\r\n")

def send(text):
    conn.sendall(text.encode() + b"\r\n")

def article(name):
    with open(name, encoding="utf-8") as f:
        for text in f.read().rstrip("\n").split("\n"):
            send("." + text if text.startswith(".") else text)
    send(".")

greeting = line()
if greeting.startswith("400"):
    print(greeting)
    print("(closed)" if line() == "" else "(still open)")
    sys.exit()
if user != "-":
    send(f"AUTHINFO USER {user}"); line()
    send(f"AUTHINFO PASS {password}"); line()
for command in sys.stdin.read().splitlines():
    text, _, name = command.partition(" @")
    print("> " + text)
    send(text)
    if name and text.startswith("TAKETHIS"):
        article(name)
    reply = line()
    print(reply or "(connection closed)")
    if name and reply[:1] == "3":
        article(name)
        print(line())
    if reply[:3] in MULTI or (text.startswith("LISTGROUP") and reply.startswith("211")):
        while (data := line()) != ".":
            print("  " + data)
EOF
```

The helpers: `g` runs gonn on the demo site, `reader` and `peer` send commands from standard input, and `article` writes an article file.

```sh
export GONN_SITE=$DEMO/site GONN=$DEMO/gonn
CA=$GONN_SITE/tls/cert.pem
g() { "$GONN" "$@"; }
start() { : >"$DEMO/ready"; env "$@" "$GONN" serve >"$DEMO/ready" 2>>"$DEMO/gonn.log" & PID=$!
    until grep -q ready "$DEMO/ready" "$DEMO/gonn.log" 2>/dev/null && g stats >/dev/null 2>&1; do sleep 0.1; done; }
stop() { kill "$PID"; wait "$PID" 2>/dev/null; }
reader() { python3 nntp.py "$READER" "$CA" alice alice-secret; }
peer() { python3 nntp.py "$TRANSIT" "$CA" feeder feed-secret; }
day() { python3 -c 'import sys,time,email.utils as u; print(u.formatdate(time.time()+86400*float(sys.argv[1])))' "$1"; }
article() {    # article FILE ID PATH SUBJECT [DAYS-AHEAD] [EXTRA-HEADER]
    { printf 'Path: %s\nFrom: Ann <ann@example.org>\nNewsgroups: demo.general\nSubject: %s\n' "$3" "$4"
      printf 'Message-ID: %s\nDate: %s\n' "$2" "$(day "${5:-0}")"
      [ -n "$6" ] && printf '%b\n' "$6"; printf '\nHello.\n'; } >"$1"; }
```

Create the site, start it, and add a reader and a peer. The peer is called `upstream` but writes `news.upstream.example` in `Path`, so it gets a Path identity (US-05):

```sh
g init >/dev/null
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' site/site.yaml
start
g config set path-identity demo.example.net
g config set reader.enabled true
printf 'alice-secret\n' >alice.pass; printf 'feed-secret\n' >feed.pass; chmod 600 *.pass
g reader add alice --groups 'demo.*' --password-file alice.pass
g peer inbound set upstream feeder --password-file feed.pass --path-identity news.upstream.example
```

```text
updated path-identity
updated reader.enabled
upstream
```

## 1. Groups with descriptions and creation times (US-02, US-07, US-10)

```sh
g group add demo.general --description 'General talk'
g group add demo.moderated --moderated --description 'Announcements'
g group add demo.plain
g group describe demo.plain 'Set later'
g group list
```

```text
demo.general
demo.moderated
demo.plain
demo.plain
demo.general	unmoderated	General talk
demo.moderated	moderated	Announcements
demo.plain	unmoderated	Set later
```

```sh
reader <<'EOF'
LIST NEWSGROUPS
LIST ACTIVE.TIMES
LIST COUNTS
NEWGROUPS 20260101 000000 GMT
NEWGROUPS 20991231 000000 GMT
EOF
```

```text
> LIST NEWSGROUPS
215 Group descriptions follow
  demo.general	General talk
  demo.moderated	Announcements (Moderated)
  demo.plain	Set later
> LIST ACTIVE.TIMES
215 Group creation times follow
  demo.general 1797327867 operator
  demo.moderated 1797327867 operator
  demo.plain 1797327867 operator
> LIST COUNTS
215 List of newsgroups follows
  demo.general 0 1 0 y
  demo.moderated 0 1 0 n
  demo.plain 0 1 0 y
> NEWGROUPS 20260101 000000 GMT
231 List of new newsgroups follows
  demo.general 0 1 y
  demo.moderated 0 1 n
  demo.plain 0 1 y
> NEWGROUPS 20991231 000000 GMT
231 List of new newsgroups follows
```

`demo.moderated` gets ` (Moderated)` in `LIST NEWSGROUPS`, and all three groups are new since 1 January 2026.

A `describe` line whose text starts with `#` would look like a comment, so it is refused instead of clearing the description:

```sh
echo 'describe demo.plain #1 fan club' | g group apply
```

```text
gonn: 1 invalid lines, nothing applied:
line 1: describe text cannot start with #; set such a description with gonn group describe
```

## 2. The message of the day (US-10)

```sh
echo 'LIST MOTD' | reader
printf 'Maintenance on Sunday.\n.dots are fine\n' | g motd set
printf 'LIST MOTD\nLIST MOTD now\n' | reader
printf 'bad \001 text\n' | g motd set
g motd show
g motd clear
echo 'LIST MOTD' | reader
```

```text
> LIST MOTD
503 No message of the day
> LIST MOTD
215 Message of the day follows
  Maintenance on Sunday.
  ..dots are fine
> LIST MOTD now
501 LIST MOTD takes no argument
gonn: line 1 of the message of the day has the control character U+0001
Maintenance on Sunday.
.dots are fine
> LIST MOTD
503 No message of the day
```

The client shows raw lines, so the line that starts with a dot has the extra dot NNTP adds. The text with a control character is refused, and the old message stays.

## 3. Each service says what it can do (US-03)

```sh
printf 'HELP\nDATE\n' | reader
printf 'HELP\nMODE READER\n' | peer
```

```text
> HELP
100 Help text follows
    ARTICLE [message-id|number]
    BODY [message-id|number]
    CAPABILITIES [keyword]
    DATE
    GROUP group
    HDR field [message-id|range]
    HEAD [message-id|number]
    HELP
    LAST
    LIST ACTIVE [wildmat]
    LIST ACTIVE.TIMES [wildmat]
    LIST COUNTS [wildmat]
    LIST NEWSGROUPS [wildmat]
    LIST HEADERS [MSGID|RANGE]
    LIST OVERVIEW.FMT
    LIST MOTD
    LISTGROUP [group [range]]
    MODE READER
    NEWGROUPS date time [GMT]
    NEXT
    OVER [message-id|range]
    POST
    QUIT
    STAT [message-id|number]
    XHDR field [message-id|range]
    XOVER [range]
> DATE
111 20261215094428
> HELP
100 Help text follows
    CAPABILITIES [keyword]
    CHECK message-id
    HEAD message-id
    HELP
    IHAVE message-id
    MODE STREAM
    QUIT
    STAT message-id
    TAKETHIS message-id
> MODE READER
502 Transit service only
```

The transit service is no reader, so `MODE READER` gets `502` and the connection closes (RFC 3977 section 5.3.2).

## 4. What transit accepts, and the Path it stores (US-05, US-11, US-12)

Two good articles: one names the peer's identity first, the other does not.

```sh
article a1 '<a1@example.org>' 'news.upstream.example!origin.example!not-for-mail' 'First article' 0 'X-Folded: one\n\t  two'
article a2 '<a2@example.org>' 'someone.else.example!not-for-mail' 'Second article' 0 'Keywords: demo'
article a3 '<a3@example.org>' 'news.upstream.example!not-for-mail' 'Third article'
peer <<'EOF'
TAKETHIS <a1@example.org> @a1
TAKETHIS <a2@example.org> @a2
TAKETHIS <a3@example.org> @a3
EOF
printf 'HDR Path <a1@example.org>\nHDR Path <a2@example.org>\n' | reader
```

```text
> TAKETHIS <a1@example.org>
239 <a1@example.org>
> TAKETHIS <a2@example.org>
239 <a2@example.org>
> TAKETHIS <a3@example.org>
239 <a3@example.org>
> HDR Path <a1@example.org>
225 Headers follow
  0 demo.example.net!!news.upstream.example!origin.example!not-for-mail
> HDR Path <a2@example.org>
225 Headers follow
  0 demo.example.net!.MISMATCH.news.upstream.example!someone.else.example!not-for-mail
```

gonn puts itself first. `!!` says that the peer was the one the article named, `.MISMATCH.` that it was not.

Now what it refuses: a loop, a date two days ahead, and a Message-ID that no article may have.

```sh
article loop '<loop@example.org>' 'news.upstream.example!demo.example.net!not-for-mail' 'Seen here before'
article future '<future@example.org>' 'news.upstream.example!not-for-mail' 'From the future' 2
article noat '<x.y>' 'news.upstream.example!not-for-mail' 'No at sign'
peer <<'EOF'
IHAVE <loop@example.org> @loop
IHAVE <future@example.org> @future
TAKETHIS <future@example.org> @future
CHECK <x.y>
TAKETHIS <x.y> @noat
CHECK x.y
STAT <x.y>
STAT <a1@example.org>
HEAD <nothing@example.org>
EOF
```

```text
> IHAVE <loop@example.org>
335 Send article
437 Article rejected: Path already names this site
> IHAVE <future@example.org>
335 Send article
437 Article rejected: article date is more than 24 hours in the future
> TAKETHIS <future@example.org>
439 <future@example.org>
> CHECK <x.y>
438 <x.y>
> TAKETHIS <x.y>
439 <x.y>
> CHECK x.y
501 Expected a Message-ID
> STAT <x.y>
430 No article with that Message-ID
> STAT <a1@example.org>
223 0 <a1@example.org> Article exists
> HEAD <nothing@example.org>
430 No article with that Message-ID
```

`<x.y>` is a Message-ID in NNTP terms, so it gets a proper refusal. `x.y` is not, so it gets `501`.

## 5. A newsreader moves around (US-02, US-06, US-15)

```sh
reader <<'EOF'
GROUP demo.general
LAST
NEXT
NEXT
NEXT
HDR Subject 1-
HDR X-Folded 1
HDR Keywords 1-3
HDR :lines <a1@example.org>
XHDR Subject <a1@example.org>
LIST HEADERS
HDR Subject 900
OVER 900
XHDR Subject 900
XOVER 900
EOF
```

```text
> GROUP demo.general
211 3 1 3 demo.general
> LAST
422 No previous article in this group
> NEXT
223 2 <a2@example.org> Article found
> NEXT
223 3 <a3@example.org> Article found
> NEXT
421 No next article in this group
> HDR Subject 1-
225 Headers follow
  1 First article
  2 Second article
  3 Third article
> HDR X-Folded 1
225 Headers follow
  1 one   two
> HDR Keywords 1-3
225 Headers follow
  1 
  2 demo
  3 
> HDR :lines <a1@example.org>
225 Headers follow
  0 1
> XHDR Subject <a1@example.org>
221 Headers follow
  <a1@example.org> First article
> LIST HEADERS
215 Fields follow
  :
  :bytes
  :lines
> HDR Subject 900
423 No articles in that range
> OVER 900
423 No articles in that range
> XHDR Subject 900
420 No articles in that range
> XOVER 900
420 No articles in that range
```

`HDR` keeps every blank of the folded header. An empty range gets `423` from the RFC 3977 commands and `420` from the older RFC 2980 ones.

## 6. Descriptions and serials from control messages (US-07, US-13)

A `newgroup` brings its own description:

```sh
control() {    # control FILE ID CONTROL BODY
    { printf 'Path: news.upstream.example!not-for-mail\nFrom: Admin <admin@example.org>\nApproved: admin@example.org\n'
      printf 'Newsgroups: demo.general\nSubject: cmsg %s\nControl: %s\nMessage-ID: %s\nDate: %s\n\n%b\n' "$3" "$3" "$2" "$(day 0)" "$4"; } >"$1"; }
control ng '<ng@example.org>' 'newgroup demo.new' 'For your newsgroups file:\ndemo.new\tFrom the control message'
echo 'TAKETHIS <ng@example.org> @ng' | peer
g group control list
g group control approve '<ng@example.org>'
printf 'LIST NEWSGROUPS demo.new\nLIST ACTIVE.TIMES demo.new\n' | reader
```

```text
> TAKETHIS <ng@example.org>
239 <ng@example.org>
pending: 1 of at most 10000
<ng@example.org>	newgroup demo.new	From the control message
<ng@example.org>
> LIST NEWSGROUPS demo.new
215 Group descriptions follow
  demo.new	From the control message
> LIST ACTIVE.TIMES demo.new
215 Group creation times follow
  demo.new 1797327869 admin@example.org
```

A `checkgroups` lists a whole hierarchy. Its serial here is larger than a 64-bit number. Approving it by hand is refused, because only its script changes the groups:

```sh
LIST='demo.general\tGeneral talk\ndemo.moderated\tAnnouncements (Moderated)\ndemo.plain\tReworded\ndemo.new\tFrom the control message\ndemo.extra\tAn extra group'
control cg '<cg@example.org>' 'checkgroups demo #20261215000000000000002' "$LIST"
echo 'TAKETHIS <cg@example.org> @cg' | peer
g group control approve '<cg@example.org>'
g group control checkgroups '<cg@example.org>' | tee cg.sh | sed '1,/^# Scope/d'
sh cg.sh
g group control list
```

```text
> TAKETHIS <cg@example.org>
239 <cg@example.org>
gonn: approving a checkgroups changes no group; print its script with gonn group control checkgroups <cg@example.org>, review it and run it
# Serial: 20261215000000000000002
# Date: Tue, 15 Dec 2026 09:44:29 +0000
# Sender: Admin <admin@example.org>
# Message-ID: <cg@example.org>
# Skipped lines: 0 (invalid group names, repeats, or groups outside the scope)
# Changes: 1 to add, 0 to remove, 0 to re-moderate, 1 to describe

"$GONN" group apply --site "$SITE" <<'EOF'
add demo.extra unmoderated An extra group
describe demo.plain Reworded
EOF
"$GONN" group control approve --applied --site "$SITE" '<cg@example.org>'
applied 2 changes: 1 added, 0 removed, 0 moderation set, 1 descriptions set
<cg@example.org>
pending: 0 of at most 10000
applied checkgroups demo #20261215000000000000002
```

An older `checkgroups` for the same scope is accepted as an article but not listed, also after a restart:

```sh
stop; start
control old '<old@example.org>' 'checkgroups demo #20261215000000000000001' 'demo.general\tOld'
echo 'TAKETHIS <old@example.org> @old' | peer
g group control list
grep -o 'checkgroups older.*' gonn.log
```

```text
> TAKETHIS <old@example.org>
239 <old@example.org>
pending: 0 of at most 10000
applied checkgroups demo #20261215000000000000002
checkgroups older than the applied one, not listed message-id=<old@example.org> scope=demo serial=20261215000000000000001 applied-serial=20261215000000000000002
```

One with a malformed `Content-Type` is still listed:

```sh
control odd '<odd@example.org>' 'checkgroups demo #20261215000000000000003' "$LIST"
sed -i.orig 's/^Control:/MIME-Version: 1.0\nContent-Type: text\/plain; charset\nControl:/' odd
echo 'TAKETHIS <odd@example.org> @odd' | peer
g group control list
```

```text
> TAKETHIS <odd@example.org>
239 <odd@example.org>
pending: 1 of at most 10000
<odd@example.org>	checkgroups demo #20261215000000000000003
applied checkgroups demo #20261215000000000000002
```

## 7. A full server says so (US-04)

Allow one session per service, hold it, and try a second one:

```sh
stop; start GONN_MAX_SESSIONS=1
(sleep 3; echo DATE) | reader >held.txt &
sleep 1
echo DATE | reader
sleep 3; cat held.txt
grep -o 'connection refused.*' gonn.log
```

```text
400 Too many connections
(closed)
> DATE
111 20261215094433
connection refused service=reader addr=127.0.0.1 reason="Too many connections"
```

## 8. Compare with INN (US-01, US-08)

This step needs the test INN of [`inn-setup.md`](inn-setup.md) and its secrets in `~/gonn-conformance`, with a gonn of this revision running there. With them, from the checkout:

```sh
GONN_CONFORMANCE_DIR=$HOME/gonn-conformance go test -count=1 -tags conformance ./tests/conformance/...
```

Run on 2026-12-15 at `966bdad`: 235 passed, 0 failed, 194 the same at both sites, 25 differ. The report is [`reports/final-run.md`](reports/final-run.md), and [`conformance-review.md`](conformance-review.md) explains each difference.

## Clean up

```sh
stop
cd "$REPO" && rm -rf "$DEMO"
```
