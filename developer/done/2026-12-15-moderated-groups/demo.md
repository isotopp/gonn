# Demo: moderated groups

Run on 2026-12-15 on macOS from `epic/moderated-groups` at `c153fa3`. Every block was run in order in one Bash shell, and the output shown is what it printed. Times, random Message-IDs and account IDs differ on each run.

One gonn runs in a scratch directory, with a small mail server on loopback that keeps what it gets. A small client speaks NNTP as a reader (`alice`), a moderator (`mona`) and a peer (`upstream`). No mail leaves the machine. The stories are in [`user-stories.md`](user-stories.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Three free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-moderation-demo          # scratch directory; removed at the end
TRANSIT=127.0.0.1:23571                 # three free ports
READER=127.0.0.1:23572
MAILPORT=23573
```

Build gonn, and write the NNTP client and the mail server. The server offers `STARTTLS` with gonn's own certificate, takes one login, writes each mail to `mail-1.eml`, `mail-2.eml` and so on, and each recipient to `recipients.log`. While a file `hang` exists, it does not answer a mail.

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
cat >mailserver.py <<'EOF'
import base64, os, socket, ssl, sys, threading, time
LOGIN = base64.b64encode(b"\0gonn\0mail-secret").decode()
count = 0

def serve(conn):
    global count
    stream = conn.makefile("rwb")
    def say(text):
        stream.write(text.encode() + b"\r\n"); stream.flush()
    say("220 mail.demo ready")
    secure = False
    while line := stream.readline().decode().strip():
        verb = line.split()[0].upper()
        if verb == "EHLO" and not secure: say("250-mail.demo\r\n250 STARTTLS")
        elif verb == "EHLO": say("250-mail.demo\r\n250-8BITMIME\r\n250 AUTH PLAIN")
        elif verb == "STARTTLS":
            say("220 go")
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain("site/tls/cert.pem", "site/tls/key.pem")
            conn = context.wrap_socket(conn, server_side=True)
            stream, secure = conn.makefile("rwb"), True
        elif verb == "AUTH": say("235 ok" if line.split()[-1] == LOGIN else "535 5.7.8 wrong login")
        elif verb == "DATA":
            say("354 go on")
            text = b""
            while (part := stream.readline()) != b".\r\n":
                text += part[1:] if part.startswith(b".") else part
            while os.path.exists("hang"): time.sleep(0.1)
            count += 1
            with open(f"mail-{count}.eml", "wb") as out: out.write(text)
            say("250 taken")
        elif verb == "RCPT":
            with open("recipients.log", "a") as out: out.write(line + "\n")
            say("250 ok")
        elif verb == "QUIT": say("221 bye"); return
        else: say("250 ok")

listener = socket.create_server(("127.0.0.1", int(sys.argv[1])))
while True:
    threading.Thread(target=serve, args=(listener.accept()[0],), daemon=True).start()
EOF
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
start() { "$DEMO/gonn" serve --site "$DEMO/site" 2>>serve.log >serve.out & GONN=$!; until grep -q ready serve.out; do sleep 0.1; done; }
reader() { python3 nntp.py "$READER" site/tls/cert.pem "$1" "$1-secret"; }    # reader NAME, commands on stdin
feed() { python3 nntp.py "$TRANSIT" site/tls/cert.pem feeder feed-secret; }
post() {    # post FILE ID GROUPS SUBJECT [EXTRA-HEADER]
    { printf 'From: Alice <alice@example.org>\nNewsgroups: %s\nSubject: %s\nMessage-ID: %s\n' "$3" "$4" "$2"
      [ -n "$5" ] && printf '%b\n' "$5"; printf '\nHello.\n..two dots in front\n'; } >"$1"; }
```

Create the site and start it with two reader accounts and a peer. Only `mona` moderates:

```sh
g init >/dev/null
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' site/site.yaml
start
python3 mailserver.py "$MAILPORT" & MAILSERVER=$!
g config set path-identity demo.example.net
g config set reader.enabled true
for name in alice mona feed; do printf '%s-secret\n' $name >$name.pass; done
g group add demo.review --moderated --description 'Reviewed posts'
g group add demo.old --moderated --submission plain
g group add demo.general
g reader add alice --groups 'demo.*' --password-file alice.pass
g reader add mona --groups 'demo.*' --moderates 'demo.review' --password-file mona.pass
g peer inbound set upstream feeder --password-file feed.pass
g group list
g reader list
```

```text
updated path-identity
updated reader.enabled
demo.review
demo.old
demo.general
upstream
demo.general	unmoderated
demo.old	moderated (plain)
demo.review	moderated (wrapped)	Reviewed posts
alice	enabled	demo.*
mona	enabled	demo.*	moderates=demo.review
```

## 1. Peers' articles need an approval (US-01)

```sh
post none.txt '<none@example.org>' demo.general,demo.review 'Not approved' "Path: upstream!not-for-mail\nDate: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S +0000')"
post yes.txt '<yes@example.org>' demo.review 'Approved' "Path: upstream!not-for-mail\nDate: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S +0000')\nApproved: mod@example.com"
feed <<'EOF'
IHAVE <none@example.org> @none.txt
IHAVE <yes@example.org> @yes.txt
EOF
```

```text
> IHAVE <none@example.org>
335 Send article
437 Article rejected: no Approved header for moderated group demo.review
> IHAVE <yes@example.org>
335 Send article
235 Article transferred
```

## 2. Without mail, a moderated group is closed (US-04, US-05)

```sh
post first.txt '<first@example.org>' demo.review 'My post'
reader alice <<'EOF'
LIST ACTIVE
LIST MODERATORS
POST @first.txt
EOF
```

```text
> LIST ACTIVE
215 List of newsgroups follows
  demo.general 0 1 y
  demo.old 0 1 n
  demo.review 1 1 n
> LIST MODERATORS
503 No moderators list
> POST
340 Send article
441 Posting failed: this site does not send mail to moderators
```

## 3. Set up mail and the moderators list (US-03)

`mail.server` is refused while a setting it needs is missing. A wrong password is named at its step, without showing it:

```sh
g config set mail.server "localhost:$MAILPORT"
printf 'wrong-secret\n' >site/mail.password; chmod 600 site/mail.password
g config set mail.username gonn
g config set mail.password-file mail.password
g config set mail.from news@demo.example.net
g config set mail.ca-file tls/cert.pem
g config set mail.server "localhost:$MAILPORT"
g mail check
printf 'mail-secret\n' >site/mail.password; g reload
g mail check
g mail check --to operator@example.com
```

```text
gonn: mail.username is required when mail.server is set
updated mail.username
updated mail.password-file
updated mail.from
updated mail.ca-file
updated mail.server
gonn: log in to the mail server: the server replied 535 5.7.8
reloaded site configuration
logged in to localhost:23573 as gonn over verified TLS; nothing was sent
logged in to localhost:23573 as gonn over verified TLS; the server took a test message to operator@example.com
```

```sh
g moderators set <<'EOF'
demo.old:old@example.com
demo.*
EOF
g moderators set <<'EOF'
# Our own groups
demo.old:old@example.com
demo.review:%s@example.com
EOF
g moderators address demo.review
reader alice <<'EOF'
LIST ACTIVE
LIST MODERATORS
EOF
```

```text
gonn: line 2 of the moderators list: want <patterns>:<address>
demo-review@example.com
> LIST ACTIVE
215 List of newsgroups follows
  demo.general 0 1 y
  demo.old 0 1 m
  demo.review 1 1 m
> LIST MODERATORS
215 Moderators list follows
  demo.old:old@example.com
  demo.review:%s@example.com
```

## 4. A post goes to the moderator and comes back (US-02, US-04)

The post is mailed, and not stored here:

```sh
reader alice <<'EOF'
POST @first.txt
STAT <first@example.org>
EOF
sed '/^.$/q' mail-2.eml
tr -d '\r' <mail-2.eml | sed '1,/^$/d' | base64 -d | tr -d '\r' >unwrapped.txt
cat unwrapped.txt
```

```text
> POST
340 Send article
240 Article sent to the moderator for approval <first@example.org>
> STAT <first@example.org>
430 No article with that Message-ID
From: news@demo.example.net
To: demo-review@example.com
Subject: Post to demo.review: My post
Date: Tue, 15 Dec 2026 18:40:03 +0000
Message-ID: <JH3NILQZQDQBIZNEWWBL6QQKWY@demo.example.net>
MIME-Version: 1.0
Content-Type: application/news-transmission; usage=moderate
Content-Transfer-Encoding: base64

From: Alice <alice@example.org>
Newsgroups: demo.review
Subject: My post
Message-ID: <first@example.org>
Date: Tue, 15 Dec 2026 18:40:03 +0000

Hello.
..two dots in front
```

Only `mona` can approve it. She keeps the Message-ID:

```sh
{ echo 'Approved: mona@example.com'; cat unwrapped.txt; } >approved.txt
reader alice <<'EOF'
POST @approved.txt
EOF
reader mona <<'EOF'
POST @approved.txt
EOF
reader alice <<'EOF'
HDR Approved <first@example.org>
GROUP demo.review
EOF
```

```text
> POST
340 Send article
441 Posting failed: you do not moderate demo.review
> POST
340 Send article
240 Article received <first@example.org>
> HDR Approved <first@example.org>
225 Headers follow
  0 mona@example.com
> GROUP demo.review
211 2 1 2 demo.review
```

## 5. Plain mail, and the recipient is never the poster's choice (US-04)

`demo.old` gets plain mail. `Bcc` in the post adds no recipient: the mail server was given one, the address from the list.

```sh
post plain.txt '<plain@example.org>' demo.general,demo.old 'A crosspost' 'Bcc: victim@example.com'
reader alice <<'EOF'
POST @plain.txt
STAT <plain@example.org>
EOF
tail -1 recipients.log
tr -d '\r' <mail-3.eml
g group moderate demo.old true --submission wrapped
g group list
```

```text
> POST
340 Send article
240 Article sent to the moderator for approval <plain@example.org>
> STAT <plain@example.org>
430 No article with that Message-ID
RCPT TO:<old@example.com>
To: old@example.com
From: Alice <alice@example.org>
Newsgroups: demo.general,demo.old
Subject: A crosspost
Message-ID: <plain@example.org>
Bcc: victim@example.com
Date: Tue, 15 Dec 2026 18:40:03 +0000

Hello.
..two dots in front
demo.old
demo.general	unmoderated
demo.old	moderated (wrapped)
demo.review	moderated (wrapped)	Reviewed posts
```

## 6. A mail server that hangs holds up only the poster (US-04)

While Alice waits for the mail server, Mona posts and the operator reloads. Then the time limit ends the wait:

```sh
g config set mail.timeout 3s
touch hang
post slow.txt '<slow@example.org>' demo.review 'A slow one'
post other.txt '<other@example.org>' demo.general 'Not held up'
reader alice <<'EOF' >slow.out &
POST @slow.txt
EOF
SLOW=$!; sleep 1
reader mona <<'EOF'
POST @other.txt
EOF
g reload
echo "Alice has $(grep -c '^441\|^240' slow.out) replies"
wait $SLOW; cat slow.out
rm hang
```

```text
updated mail.timeout
> POST
340 Send article
240 Article received <other@example.org>
reloaded site configuration
Alice has 0 replies
> POST
340 Send article
441 Posting failed: the mail server did not confirm the post; the moderator may have got it
```

## 7. Post limits (US-06)

Alice has used three of her posts to moderators: two sent, one failed at the mail server. The post refused while mail was off did not count.

```sh
g reader limit alice --moderated-posts 4
g reader list
post a.txt '<a@example.org>' demo.review 'Fourth'
post b.txt '<b@example.org>' demo.review 'Fifth'
reader alice <<'EOF'
POST @a.txt
POST @b.txt
EOF
g reader limit alice --reset
reader alice <<'EOF'
POST @b.txt
EOF
```

```text
alice	enabled	demo.*	moderated-posts-per-hour=4
mona	enabled	demo.*	moderates=demo.review
> POST
340 Send article
240 Article sent to the moderator for approval <a@example.org>
> POST
340 Send article
441 Posting failed: posts to moderated groups per hour are limited to 4; the next is possible at 2026-12-15 19:40:04 UTC
> POST
340 Send article
240 Article sent to the moderator for approval <b@example.org>
```

## 8. What the operator sees (US-04, US-06)

```sh
g stats | grep '^reader.*posts' | grep -v ': 0$'
grep 'moderator\|post limit' serve.log | cut -d' ' -f3-
```

```text
reader moderated posts over limit: 1
reader posts forwarded: 4
reader posts forward failed prepare: 1
reader posts forward failed message: 1
WARN post not sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.review message-id=<first@example.org> step=prepare error="mail is off"
INFO post sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.review message-id=<first@example.org>
INFO post sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.old message-id=<plain@example.org>
WARN post not sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.review message-id=<slow@example.org> step=message error="hand the message to the mail server: out of time; the server may have taken the message"
INFO post sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.review message-id=<a@example.org>
WARN post limit reached account=0edc985b28d75a195e5cd6ca3c6c9ed0 limit=moderated per-hour=4 next=2026-12-15T20:40:03.056+01:00
INFO post sent to the moderator account=0edc985b28d75a195e5cd6ca3c6c9ed0 group=demo.review message-id=<b@example.org>
```

## Clean up

```sh
kill $GONN $MAILSERVER; wait $GONN $MAILSERVER 2>/dev/null
cd "$REPO" && rm -rf /tmp/gonn-moderation-demo
```
