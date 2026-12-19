# Demo: the reader interface

Run on 2026-12-16 on macOS 27.2.1 from the branch `reader-interface/T-19` at `a6baac8`, with the Apache 2.4.67 of macOS. A script gave the blocks of this page to one shell in their order, once to zsh and once to Bash. The output shown is from zsh; Bash gave the same, but for the random Message-IDs and the cookie. Times in the statistics differ too from run to run.

Run again in Bash on 2026-12-17 at `70c5157`, with the article store in Pebble: the same output. Section 16 was changed afterwards for [D-47](decisions.md), and the whole guide run again.

It takes about two minutes. [The end](#what-this-demo-does-not-show) lists what it leaves to the operator.

One gonn runs in a scratch directory. `curl` is the browser: there is no web page for readers yet, and this is the interface that the newsreader app will use. A small client posts over NNTP as a newsreader does, a small mail server plays the moderator's mailbox, and Apache is the reverse proxy. Everything stays on loopback. The stories are in [`user-stories.md`](user-stories.md), the calls in the [reader API reference](../../../docs/reference/reader-api.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`, `jq`, `openssl` (3 or later), `sqlite3` and `curl`.
- For [section 11](#11-behind-a-reverse-proxy-us-06-us-15), Apache httpd 2.4 as macOS has it. Elsewhere set `HTTPD` and `MODULES`, or leave the section out; nothing later needs it.
- Five free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

Run this in the checkout. It sets the scratch directory, which the end removes, the five ports, and where Apache and its modules are:

```sh
REPO=$(git rev-parse --show-toplevel)
DEMO=/tmp/gonn-reader-demo
TRANSIT=127.0.0.1:24571
READER=127.0.0.1:24572
WEBPORT=24573
MAILPORT=24574
PROXYPORT=24575
HTTPD=/usr/sbin/httpd
MODULES=/usr/libexec/apache2
```

This must print nothing. Otherwise choose another directory or other ports:

```sh
ls -d "$DEMO" 2>/dev/null
python3 - ${TRANSIT##*:} ${READER##*:} $WEBPORT $MAILPORT $PROXYPORT <<'EOF'
import socket, sys
for port in sys.argv[1:]:
    for family, address in (socket.AF_INET, "127.0.0.1"), (socket.AF_INET6, "::1"):
        if socket.socket(family).connect_ex((address, int(port))) == 0: print("port", port, "is in use on", address)
EOF
```

Build gonn, and write the newsreader and the mail server. The newsreader posts the files it is given, or sends the commands on its input. The mail server takes everything and keeps each mail as `mail-1.eml`, `mail-2.eml` and so on:

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
cat >newsreader.py <<'EOF'
import socket, ssl, sys
address, user, password, *posts = sys.argv[1:]
host, port = address.rsplit(":", 1)
conn = ssl.create_default_context(cafile="ca.pem").wrap_socket(socket.create_connection((host, int(port))), server_hostname="news.demo.test")
replies = conn.makefile("rb")
def say(text):
    conn.sendall(text.encode() + b"\r\n")
    return replies.readline().decode().strip()
replies.readline()
say("AUTHINFO USER " + user)
reply = say("AUTHINFO PASS " + password)
if not reply.startswith("281"): sys.exit(reply)
for name in posts:
    say("POST")
    print(say(open(name, encoding="utf-8").read().replace("\n", "\r\n") + "."))
for command in [] if posts else sys.stdin.read().splitlines():
    reply = say(command)
    print(reply)
    while reply[:3] in ("221", "225") and (line := replies.readline().decode().strip()) != ".": print("  " + line)
EOF
cat >mailserver.py <<'EOF'
import socket, ssl, sys, threading
count = 0
def serve(conn):
    global count
    stream = conn.makefile("rwb")
    def say(text): stream.write(text.encode() + b"\r\n"); stream.flush()
    say("220 mail.demo")
    secure = False
    while line := stream.readline().decode().strip():
        verb = line.split()[0].upper()
        if verb == "EHLO": say("250-mail.demo\r\n250 " + ("AUTH PLAIN" if secure else "STARTTLS"))
        elif verb == "STARTTLS":
            say("220 go")
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); context.load_cert_chain("site.pem", "site.key")
            conn = context.wrap_socket(conn, server_side=True); stream, secure = conn.makefile("rwb"), True
        elif verb == "AUTH": say("235 ok")
        elif verb == "DATA":
            say("354 go on"); text = b""
            while (part := stream.readline()) != b".\r\n": text += part[1:] if part.startswith(b".") else part
            count += 1
            with open(f"mail-{count}.eml", "wb") as out: out.write(text)
            say("250 taken")
        elif verb == "QUIT": say("221 bye"); return
        else: say("250 ok")
listener = socket.create_server(("127.0.0.1", int(sys.argv[1])))
while True: threading.Thread(target=serve, args=(listener.accept()[0],), daemon=True).start()
EOF
```

Make a small certificate authority, and a certificate for `news.demo.test` from it, as a site has one for its own name:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj '/CN=Demo CA' -addext 'keyUsage=critical,keyCertSign' -keyout ca.key -out ca.pem 2>/dev/null
openssl req -x509 -CA ca.pem -CAkey ca.key -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj '/CN=news.demo.test' \
    -addext 'subjectAltName=DNS:news.demo.test,DNS:localhost' -addext 'basicConstraints=critical,CA:FALSE' -keyout site.key -out site.pem 2>/dev/null
chmod 600 site.key ca.key
```

The shell functions: `g` runs a `gonn` command, `start` the daemon. Failed logins slow down and lock out early here, so that the demo need not wait long. `login DEVICE ACCOUNT PASSWORD` logs a device in, `web DEVICE ...` calls the interface with its cookie, and `status` prints only the status of a reply:

```sh
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
start() {
    GONN_LOGIN_DELAY_AFTER=3 GONN_LOGIN_MAX_DELAY=1s GONN_LOGIN_LOCKOUT_AFTER=6 GONN_LOGIN_LOCKOUT=10s \
        "$DEMO/gonn" serve --site "$DEMO/site" >serve.out 2>>serve.log & GONN=$!
    until grep -q ready serve.out; do sleep 0.1; done; }
newsreader() { name=$1; shift; python3 newsreader.py "$READER" $name $name-secret "$@"; }
api=https://news.demo.test:$WEBPORT/readers/api/v1
browser() { curl -sS --cacert ca.pem --resolve "news.demo.test:$WEBPORT:127.0.0.1" "$@"; }
web() { device=$1; shift; browser -b "$device.cookies" -H 'Content-Type: application/json' "$@"; }
login() { printf '{"username": "%s", "password": "%s"}' "$2" "$3" | browser -c "$1.cookies" -H 'Content-Type: application/json' --data @- "$api/session"; }
status() { "$@" -o /dev/null -w '%{http_code}\n'; }
```

Create the site and start it. It offers newsreaders NNTP, but nothing on the web yet:

```sh
g init >/dev/null
cp site.pem site/tls/cert.pem; cp site.key site/tls/key.pem
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' -e "s/address: 127.0.0.1:8443/address: 127.0.0.1:$WEBPORT/" site/site.yaml
start
g config set path-identity news.demo.test
g config set reader.enabled true
g group add demo.talk --description 'Anything at all'
g group add demo.other
g group add demo.staff
g group add demo.review --moderated --description 'Reviewed posts'
for name in alice bob mona; do printf '%s-secret\n' $name >$name.pass; done
g reader add alice --groups 'demo.*,!demo.staff' --password-file alice.pass
g reader add bob --groups 'demo.*' --password-file bob.pass
g reader add mona --groups 'demo.*' --moderates demo.review --password-file mona.pass
ls -l site/nnrp | awk 'NR > 1 {print $1, $NF}' | tr -d @
```

```text
updated path-identity
updated reader.enabled
demo.talk
demo.other
demo.staff
demo.review
-rw------- readers.yaml
```

`article FROM GROUPS SUBJECT ID REST` writes an article. Bob posts some of them with his newsreader: a question and a crossposted answer with ISO 8859-1 text and two attachments, a long story, something that nobody wants to read, and one for the staff:

```sh
article() { printf 'From: %s\nNewsgroups: %s\nSubject: %s\nMessage-ID: %s\n%b\n' "$1" "$2" "$3" "$4" "$5"; }
article 'Bob <bob@example.org>' demo.talk 'Which tea?' '<tea/1@example.org>' '\nWhich tea do you drink?' >1.txt
article '=?iso-8859-1?Q?J=FCrgen?= <j@example.org>' demo.talk,demo.other 'Re: Which tea?' '<tea/2@example.org>' 'References: <tea/1@example.org>\nMIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain; charset=iso-8859-1\nContent-Transfer-Encoding: quoted-printable\n\n> Which tea do you drink?\nGr=FCner.\n--=20\nJ=FCrgen\n--b\nContent-Type: image/png\nContent-Transfer-Encoding: base64\nContent-Disposition: attachment; filename=tea.png\n\niVBORw0KGgo=\n--b\nContent-Type: text/html\nContent-Disposition: attachment; filename=tea.html\n\n<script>alert(1)</script>\n--b--' >2.txt
article 'Bob <bob@example.org>' demo.talk 'A long story' '<long@example.org>' '\nOnce upon a time.' >3.txt
article 'Max Loud <loud@example.com>' demo.talk 'Make money fast' '<loud@example.com>' '\nBuy now.' >4.txt
article 'Bob <bob@example.org>' demo.staff 'Salaries' '<staff@example.org>' '\nSecret.' >5.txt
newsreader bob 1.txt 2.txt 3.txt 4.txt 5.txt
```

```text
240 Article received <tea/1@example.org>
240 Article received <tea/2@example.org>
240 Article received <long@example.org>
240 Article received <loud@example.com>
240 Article received <staff@example.org>
```

## 1. Switch it on (US-01, US-02)

```sh
status browser "https://news.demo.test:$WEBPORT/readers/"
g config set web.enabled true
status browser "https://news.demo.test:$WEBPORT/readers/"
g config set web.readers true
browser "https://news.demo.test:$WEBPORT/" | grep 'href=./[pr]'
browser "https://news.demo.test:$WEBPORT/readers/" | grep '<p>'
status browser "$api/session"
```

```text
curl: (7) Failed to connect to news.demo.test:24573 after 0 ms: Could not connect to server
000
updated web.enabled
404
updated web.readers
      <p><a href="/readers/">Read news</a></p>
      <p><a href="/peers/">Manage your feed</a>, for peers of this site</p>
      <p>The newsreader is not ready yet. Until then, read news with a newsreader program.</p>
401
```

`web.enabled` opens the listener with the peers' app alone, so `/readers/` is `404` until `web.readers` is on. Its page is a placeholder; the interface below it wants a login.

## 2. Log in (US-06)

```sh
login phone alice wrong; login phone nobody wrong
login phone alice alice-secret
awk '/gonn/ {print $1, $3, $4, $6, substr($7, 1, 8) "..."}' phone.cookies
web phone "$api/session"
grep 'login failed' serve.log | cut -d' ' -f3-
ls site/nnrp/users | sed 's/^[0-9a-f]*/<account-id>/'
```

```text
{"error":{"code":"login_failed","text":"Wrong user name or password."}}
{"error":{"code":"login_failed","text":"Wrong user name or password."}}
{"username":"alice","postIdentity":null,"motd":null}
#HttpOnly_news.demo.test /readers TRUE __Secure-gonn-session 643d3453...
{"username":"alice","postIdentity":null,"motd":null}
WARN login failed service=web-reader user=alice addr=127.0.0.1
WARN login failed service=web-reader user=nobody addr=127.0.0.1
<account-id>.sqlite
<account-id>.sqlite-shm
<account-id>.sqlite-wal
```

An unknown name and a wrong password get the same answer. The cookie belongs to `/readers/` only, goes over HTTPS only, and scripts cannot read it (`curl` notes that as `#HttpOnly_`). The first login made the account's database.

A second device logs in and out again:

```sh
login tablet alice alice-secret >/dev/null
web tablet -X DELETE -w '%{http_code}\n' "$api/session"
status web tablet "$api/session"
status web phone "$api/session"
status web phone -X PUT -H 'Origin: https://evil.example' --data '{"theme": "dark"}' "$api/settings"
```

```text
204
401
200
403
```

A logout ends one session and not the others. A change that another site asks for is refused.

## 3. Groups and subscriptions (US-07)

```sh
web phone "$api/groups?all=1" | jq -c '.groups[]'
version=$(web phone "$api/groups" | jq -r .version)
web phone -X PUT --data "{\"version\": \"$version\", \"groups\": [\"demo.talk\", \"demo.other\"]}" "$api/subscriptions" | jq -c .groups
web phone -X PUT --data "{\"version\": \"$version\", \"groups\": [\"demo.other\"]}" "$api/subscriptions" | jq -c '.error.code, .present.groups'
web phone -X PUT --data "{\"version\": \"$version\", \"groups\": [\"demo.staff\"]}" "$api/subscriptions" | jq -c .error
web phone "$api/groups" | jq -c '.groups[]'
```

```text
{"name":"demo.other","description":"","posting":"open","subscribed":false}
{"name":"demo.review","description":"Reviewed posts","posting":"closed","subscribed":false}
{"name":"demo.talk","description":"Anything at all","posting":"open","subscribed":false}
["demo.talk","demo.other"]
"changed"
["demo.talk","demo.other"]
{"code":"changed","text":"The subscriptions were changed since."}
{"name":"demo.talk","description":"Anything at all","posting":"open","unread":4}
{"name":"demo.other","description":"","posting":"open","unread":1}
```

`demo.staff` is in no answer, and asking for it tells Alice nothing. The second change is based on an old version, as from another device, and changes nothing. `demo.review` is `closed`, since gonn cannot mail posts yet.

## 4. The menu (US-08)

```sh
web phone "$api/groups/demo.talk/menu" | jq -c '{through, olderUnread}, (.threads[] | .subject, (.articles[] | [.number, .from, .depth, .state]))'
status web phone "$api/groups/demo.staff/menu"
```

```text
{"through":4,"olderUnread":0}
"Which tea?"
[1,"Bob",0,"unread"]
[2,"Jürgen",1,"unread"]
"A long story"
[3,"Bob",0,"unread"]
"Make money fast"
[4,"Max Loud",0,"unread"]
404
```

## 5. Read (US-04, US-09)

The Message-ID has a `/`, which is `%2F` in a path:

```sh
web phone "$api/articles/%3Ctea%2F2%40example.org%3E" >article.json
jq -c '.groups, .answers.messageId, .canCancel, (.headers[] | select(.name == "From")), .parts[]' article.json
web phone "$api/groups/demo.talk/articles/2/parts/3" | xxd
web phone -D - -o /dev/null "$api/groups/demo.talk/articles/2/parts/4" | grep -i '^content'
web phone "$api/groups/demo.talk/articles/2/parts/4?inline=1"
web phone "$api/groups/demo.talk/articles/2/source" | grep Gr=
web phone "$api/articles/%3Cstaff%40example.org%3E"
```

```text
[{"group":"demo.talk","number":2},{"group":"demo.other","number":1}]
"<tea/1@example.org>"
false
{"name":"From","value":"Jürgen <j@example.org>"}
{"kind":"quote","level":1,"text":"Which tea do you drink?"}
{"kind":"text","text":"Grüner."}
{"kind":"signature","text":"Jürgen"}
{"kind":"attachment","number":3,"name":"tea.png","type":"image/png","size":8}
{"kind":"attachment","number":4,"name":"tea.html","type":"text/html","size":25}
00000000: 8950 4e47 0d0a 1a0a                      .PNG....
content-disposition: attachment; filename="tea.html"
content-security-policy: default-src 'none'; sandbox; frame-ancestors 'none'
content-type: application/octet-stream
content-length: 25
{"error":{"code":"not_an_image","text":"Only a PNG, JPEG, GIF or WebP image can be shown. Get the attachment without inline."}}
Gr=FCner.
{"error":{"code":"not_found","text":"Not found."}}
```

The HTML goes out only as a download that a browser does not open as a page. The article in the hidden group is not there for Alice.

## 6. Mark, and go on with another device (US-10)

```sh
web phone --data '{"group": "demo.talk", "read": [[1, 2]], "later": [3]}' "$api/marks"
login laptop alice alice-secret >/dev/null
web laptop "$api/groups" | jq -c '.groups[] | [.name, .unread]'
web laptop "$api/groups/demo.talk/menu" | jq -c '.threads[] | [.subject, (.articles[] | .number, .state)]'
web laptop "$api/later" | jq -c '.articles[] | [.group, .number, .subject]'
web laptop --data '{"group": "demo.talk", "unread": [1]}' "$api/marks"
web phone "$api/groups/demo.talk/menu" | jq -c '.threads[] | [.subject, (.articles[] | .number, .state)]'
web phone --data '{"group": "demo.talk", "read": [[3, 1]]}' "$api/marks"
```

```text
{"groups":[{"name":"demo.talk","unread":2},{"name":"demo.other","unread":0}]}
["demo.talk",2]
["demo.other",0]
["A long story",3,"later"]
["Make money fast",4,"unread"]
["demo.talk",3,"A long story"]
{"groups":[{"name":"demo.talk","unread":3}]}
["Which tea?",1,"unread"]
["A long story",3,"later"]
["Make money fast",4,"unread"]
{"error":{"code":"bad_request","text":"\"read\" can only have article numbers, and ranges such as [4813, 4821]."}}
```

Article 2 is a crosspost, so it is read in `demo.other` too. What the laptop undoes, the phone shows.

## 7. Rules (US-11)

```sh
web phone --data '{"effect": "hide", "field": "author", "value": "Max Loud <loud@example.com>", "groups": "demo.*"}' "$api/rules" | jq -c .
web phone --data '{"effect": "select", "field": "thread", "value": "<tea/1@example.org>", "groups": "demo.talk"}' "$api/rules" | jq -c .
web laptop "$api/groups/demo.talk/menu" | jq -c '{hidden, hiddenArticles}, (.threads[] | [.subject, .why, .articles[0].state])'
web laptop "$api/groups/demo.talk/menu?show=hidden" | jq -c '.threads[] | select(.articles[0].hidden) | [.subject, .why]'
web phone -X DELETE -w '%{http_code}\n' "$api/rules/1"
web phone --data '{"effect": "hide", "field": "author", "value": "Max Loud", "groups": "*"}' "$api/rules" | jq -c .error
```

```text
{"id":1,"effect":"hide","field":"author","value":"loud@example.com","groups":"demo.*","expires":null}
{"id":2,"effect":"select","field":"thread","value":"<tea/1@example.org>","groups":"demo.talk","expires":null}
{"hidden":1,"hiddenArticles":[[4,4]]}
["Which tea?",{"rule":2},"selected"]
["A long story",null,"later"]
["Make money fast",{"rule":1}]
204
{"code":"bad_request","text":"For an author, \"value\" must be or have an address such as alice@example.net."}
```

## 8. Post and answer (US-12)

Alice answers Jürgen. Without a name and address it is refused; then the answer goes to the groups of his article. Sent again with the same key, as after a lost connection, it is still one article:

```sh
answer='{"key": "'$(openssl rand -hex 16)'", "answers": "<tea/2@example.org>", "subject": "Re: Which tea?", "text": "> Grüner.\nFür mich auch, und zwar jeden Tag, denn nichts ist so gut gegen die Müdigkeit am Nachmittag.\n-- \nAlice"}'
web phone --data "$answer" "$api/articles"
web phone -X PUT --data '{"post-identity": {"name": "Alice Grün", "address": "alice@example.net"}}' -w '%{http_code}\n' "$api/settings"
web phone --data "$answer" "$api/articles" | tee posted.json
web phone --data "$answer" "$api/articles" | cmp - posted.json && echo 'the same answer'
web phone --data "${answer/jeden/keinen}" "$api/articles"
newsreader bob <<'EOF'
GROUP demo.talk
HDR From 5
HDR References 5
HDR Injection-Info 5
EOF
web phone "$api/groups/demo.talk/articles/5" | jq -c '.canCancel, .groups, .parts[]'
```

```text
{"error":{"code":"no_post_identity","text":"Set your name and address for posts first."}}
204
{"messageId":"\u003cq7qfb7liqjovdtqkswl4ashwauqemdqo@news.demo.test\u003e","result":"filed"}
the same answer
{"error":{"code":"key_used","text":"Another post was already sent with this key. To send this one as well, use a new key."}}
211 5 1 5 demo.talk
225 Headers follow
  5 =?UTF-8?Q?Alice_Gr=C3=BCn?= <alice@example.net>
225 Headers follow
  5 <tea/1@example.org> <tea/2@example.org>
225 Headers follow
  5 news.demo.test; posting-host="127.0.0.1"
true
[{"group":"demo.talk","number":5},{"group":"demo.other","number":2}]
{"kind":"quote","level":1,"text":"Grüner."}
{"kind":"text","text":"Für mich auch, und zwar jeden Tag, denn nichts ist so gut gegen die Müdigkeit am Nachmittag."}
{"kind":"signature","text":"Alice"}
```

Bob's newsreader sees the article. It names the address it was posted from, like every post.

Bob answers her, and the answer is selected for her without a rule:

```sh
article 'Bob <bob@example.org>' demo.talk 'Re: Which tea?' '<tea/4@example.org>' "References: <tea/1@example.org> $(jq -r .messageId posted.json)\n\nGood." >6.txt
newsreader bob 6.txt
web laptop "$api/groups/demo.talk/menu" | jq -c '.threads[] | .articles[] | select(.why.answersOwn) | [.number, .state, .why]'
```

```text
240 Article received <tea/4@example.org>
[6,"selected",{"rule":2,"answersOwn":true}]
```

## 9. Post to a moderated group (US-12)

Turn on mail as in [chapter 10](../../../docs/handbook/10-readers.md#set-up-moderated-groups), with the mail server of the demo:

```sh
python3 mailserver.py "$MAILPORT" & MAILSERVER=$!
(umask 077; echo mail-secret >site/mail.password); cp ca.pem site/ca.pem; sleep 1
g config set mail.username gonn
g config set mail.password-file mail.password
g config set mail.from news@demo.test
g config set mail.ca-file ca.pem
g config set mail.server "localhost:$MAILPORT"
echo 'demo.review:mona@example.com' | g moderators set
review='{"key": "'$(openssl rand -hex 16)'", "groups": ["demo.review"], "subject": "Please review", "text": "Is this good?"}'
web phone --data "$review" "$api/articles" | tee mailed.json
web phone --data "$review" "$api/articles" | cmp - mailed.json && ls mail-*.eml
web phone "$api/groups/demo.review/menu" | jq -c .threads
```

```text
updated mail.username
updated mail.password-file
updated mail.from
updated mail.ca-file
updated mail.server
{"messageId":"\u003csrhvzewayiraecgesh7333duolijex7m@news.demo.test\u003e","result":"mailed"}
mail-1.eml
[]
```

`mailed` means sent, not published, and the repeated post made no second mail. Mona approves it with her newsreader, and it appears under the Message-ID that Alice was told:

```sh
{ echo 'Approved: mona@example.com'; tr -d '\r' <mail-1.eml | sed '1,/^$/d' | base64 -d | tr -d '\r'; } >approved.txt
newsreader mona approved.txt | sed 's/<.*>/<...>/'
web phone "$api/groups/demo.review/menu" | jq -c '.threads[] | [.subject, .articles[0].number]'
web phone "$api/groups/demo.review/articles/1" | jq -c --slurpfile m mailed.json '.messageId == $m[0].messageId, .canCancel'
```

```text
240 Article received <...>
["Please review",1]
true
false
```

The article now belongs to Mona's account, which posted it, so Alice cannot cancel it here.

## 10. Cancel, and a restart (US-06, US-12)

```sh
jq -c '{messageId}' posted.json >cancel.json
web phone --data '{"messageId": "<long@example.org>"}' "$api/articles/cancel"
web phone --data @cancel.json -w '%{http_code}\n' "$api/articles/cancel"
status web phone "$api/groups/demo.talk/articles/5"
newsreader bob <<'EOF'
GROUP demo.talk
STAT 5
EOF
kill $GONN; wait $GONN; start
web phone "$api/session" | jq -c .
web phone "$api/groups" | jq -c '.groups[] | [.name, .unread]'
```

```text
{"error":{"code":"not_found","text":"You have no article with this Message-ID that can be cancelled."}}
204
404
211 6 1 7 demo.talk
423 No article with that number
{"username":"alice","postIdentity":{"name":"Alice Grün","address":"alice@example.net"},"motd":null}
["demo.talk",6]
["demo.other",2]
```

Bob's article is not Alice's to cancel. An article number that is gone still counts as unread, and the cancel itself took number 7, so the count is higher than the number of articles to read. After the restart both devices are still logged in, without a password, and the marks are there.

## 11. Behind a reverse proxy (US-06, US-15)

The virtual host is the one of [chapter 5](../../../docs/handbook/05-configuration.md#behind-a-reverse-proxy), with the demo's addresses and files. The lines before it start an Apache of its own, as you and without root. It listens on `::1`, so that its clients have another address than the proxy:

```sh
cat >httpd.conf <<EOF
ServerRoot "$DEMO"
PidFile "$DEMO/httpd.pid"
ErrorLog "$DEMO/proxy-error.log"
Mutex sem
Listen [::1]:$PROXYPORT
LoadModule mpm_event_module $MODULES/mod_mpm_event.so
LoadModule unixd_module $MODULES/mod_unixd.so
LoadModule authz_core_module $MODULES/mod_authz_core.so
EOF
for module in ssl http2 proxy proxy_http setenvif log_config; do echo "LoadModule ${module}_module $MODULES/mod_$module.so" >>httpd.conf; done
echo 'LogFormat "%h \"%r\" %>s" combined' >>httpd.conf
sed -n '/^<VirtualHost/,/^<.VirtualHost/p' "$REPO/docs/examples/proxy/apache.conf" |
    sed -e "s#\*:443#*:$PROXYPORT#" -e "s#127.0.0.1:8443#127.0.0.1:$WEBPORT#" -e 's#news.example.net$#news.demo.test#' \
        -e "s#/etc/ssl/news.example.net/fullchain.pem#$DEMO/site.pem#" -e "s#/etc/ssl/news.example.net/key.pem#$DEMO/site.key#" \
        -e "s#/etc/ssl/certs/ca-certificates.crt#$DEMO/ca.pem#" -e "s#/var/log/apache2/news.example.net.log#$DEMO/proxy-access.log#" >>httpd.conf
"$HTTPD" -t -f "$DEMO/httpd.conf"
"$HTTPD" -f "$DEMO/httpd.conf" -DFOREGROUND & PROXY=$!
proxy=https://news.demo.test:$PROXYPORT/readers/api/v1
through() { curl -sS --tls-max 1.2 --cacert ca.pem --resolve "news.demo.test:$PROXYPORT:[::1]" -H 'Content-Type: application/json' "$@"; }
until through -o /dev/null "$proxy/session" 2>/dev/null; do sleep 0.1; done
login_by_proxy() { printf '{"username": "bob", "password": "%s"}' "$1" | through -c proxy.cookies --data @- -o /dev/null -w "%{http_code} " "$proxy/session"; }
login_by_proxy bob-secret
through -b proxy.cookies -o /dev/null -w 'HTTP/%{http_version} %{http_code}\n' "$proxy/articles/%3Ctea%2F2%40example.org%3E"
through -b proxy.cookies -X PUT -H "Origin: https://news.demo.test:$PROXYPORT" --data '{"theme": "dark"}' -w '%{http_code}\n' "$proxy/settings"
through -o /dev/null "https://news.demo.test:$PROXYPORT/"
cat proxy-access.log
```

```text
Syntax OK
200 HTTP/2 200
204
::1 "GET / HTTP/2.0" 200
```

The three answers are from the interface: a login, an article with `%2F` in its path, and a change that a browser says comes from this site. The log of the proxy has the start page, and nothing of what Bob read.

`--tls-max 1.2` is for Apple's Apache, whose old LibreSSL does not get along with the TLS 1.3 of a new `curl`.

Without `web.trusted-proxies`, gonn takes all clients for the proxy. Somebody who guesses passwords locks out everybody, also Alice, who comes from another address:

```sh
guess() { for i in 1 2 3 4 5 6 7; do login_by_proxy wrong; done; echo; }
guess
login phone2 alice alice-secret
sleep 11
g config set web.trusted-proxies 127.0.0.1
guess
login phone2 alice alice-secret
grep 'login lockout' serve.log | cut -d' ' -f3- | sed 's/until=.*/until=.../'
```

```text
401 401 401 401 401 401 429 
{"error":{"code":"locked_out","text":"Too many failed logins from your address. Try again later."}}
updated web.trusted-proxies
401 401 401 401 401 401 429 
{"username":"alice","postIdentity":{"name":"Alice Grün","address":"alice@example.net"},"motd":null}
WARN login lockout started addr=127.0.0.1 until=...
WARN login lockout started addr=::/64 until=...
INFO login lockout ended addr=127.0.0.1
```

Now only the guesser is out, `::1` with its `/64`. He cannot hide behind a header of his own:

```sh
printf '{"username": "bob", "password": "bob-secret"}' | through -H 'X-Forwarded-For: 198.51.100.7' --data @- "$proxy/session"
kill $PROXY; wait $PROXY 2>/dev/null
sleep 11
```

```text
{"error":{"code":"locked_out","text":"Too many failed logins from your address. Try again later."}}
```

## 12. Failed logins count together (US-06)

Two wrong passwords over each way in, as Alice from one address, and then the right one:

```sh
for i in 1 2; do
    login phone2 alice wrong >/dev/null
    python3 newsreader.py "$READER" alice wrong </dev/null
    curl -sS --cacert ca.pem -o /dev/null -w '%{http_code}\n' -u alice:wrong "https://localhost:$WEBPORT/peers/api/v1/somebody/subscription"
done
login phone2 alice alice-secret
newsreader alice </dev/null
status web phone "$api/session"
grep 'login' serve.log | tail -9 | cut -d' ' -f3- | sed 's/until=.*/until=.../'
sleep 11
```

```text
481 Authentication rejected
401
481 Authentication rejected
401
{"error":{"code":"locked_out","text":"Too many failed logins from your address. Try again later."}}
481 Authentication rejected
200
WARN login failed service=web-reader user=alice addr=127.0.0.1
WARN login failed service=reader user=alice addr=127.0.0.1
WARN login failed service=management user=alice addr=127.0.0.1
WARN login failed service=web-reader user=alice addr=127.0.0.1
WARN login failed service=reader user=alice addr=127.0.0.1
WARN login failed service=management user=alice addr=127.0.0.1
WARN login lockout started addr=127.0.0.1 until=...
WARN login failed service=web-reader user=alice addr=127.0.0.1
WARN login failed service=reader user=alice addr=127.0.0.1
```

Who is logged in already reads on: a lockout stops logins and not sessions.

## 13. Limits (US-13)

Nine requests of Alice's at once, each with a body that takes three seconds to arrive. gonn takes eight and refuses the ninth at once. A body over 1 MiB is refused too:

```sh
for i in 1 2 3 4 5 6 7 8 9; do
    { printf '{'; sleep 3; printf '}'; } | web phone -X PUT -T - -o /dev/null -w '%{http_code}\n' "$api/settings" &
    [ $i = 8 ] && sleep 1
done | sort | uniq -c
python3 -c 'print("{\"big\": \"" + "x" * 1100000 + "\"}")' | web phone -X PUT --data @- "$api/settings"
```

```text
   8 204
   1 429
{"error":{"code":"too_large","text":"The request is too large."}}
```

## 14. What the operator sees (US-13)

```sh
status web phone "$api/groups/demo.talk/menu"
g stats | grep '^web reader'
(umask 077; openssl rand -hex 32 >site/metrics.token)
g config set metrics.token-file metrics.token
browser -H "Authorization: Bearer $(cat site/metrics.token)" "https://news.demo.test:$WEBPORT/metrics" >metrics.txt
grep -E '^gonn_web_reader_(requests_total.*POST /(session|articles)"|over_limit|requests_running|databases)' metrics.txt
grep -c -E 'alice|demo\.' metrics.txt
```

```text
200
web reader requests ok: 16
web reader requests refused: 22
web reader requests failed: 0
web reader requests aborted: 0
web reader requests running: 0
web reader requests over user limit: 1
web reader requests over site limit: 0
web reader menu p50: 750µs
web reader menu p99: 995µs
web reader sessions active: 2
web reader databases open: 2
updated metrics.token-file
gonn_web_reader_requests_total{call="POST /session",result="ok"} 2
gonn_web_reader_requests_total{call="POST /session",result="refused"} 19
gonn_web_reader_requests_total{call="POST /session",result="failed"} 0
gonn_web_reader_requests_total{call="POST /session",result="aborted"} 0
gonn_web_reader_requests_total{call="POST /articles",result="ok"} 0
gonn_web_reader_requests_total{call="POST /articles",result="refused"} 0
gonn_web_reader_requests_total{call="POST /articles",result="failed"} 0
gonn_web_reader_requests_total{call="POST /articles",result="aborted"} 0
gonn_web_reader_requests_running 0
gonn_web_reader_over_limit_total{limit="user"} 1
gonn_web_reader_over_limit_total{limit="site"} 0
gonn_web_reader_databases_open 2
0
```

`refused` counts the wrong passwords, lockouts and refused calls above. No line names a user or a group. The database does, and whoever runs the site can read it:

```sh
id=$(grep -A1 'username: alice' site/nnrp/readers.yaml | sed -n 's/.*account-id: //p')
db=site/nnrp/users/$id.sqlite
sqlite3 "$db" "select 'reads', name, first, last from read_ranges; select 'later', name, number from marks; select 'rule', effect, field, value from rules; select 'posts', count(*) from own_posts"
```

```text
reads|demo.other|1|1
reads|demo.talk|2|2
later|demo.talk|3
rule|select|thread|<tea/1@example.org>
posts|3
```

## 15. Back up and restore a user database (US-05)

The command of [chapter 13](../../../docs/handbook/13-backup-and-recovery.md#the-readers-databases-while-running), while gonn runs. After it, Alice reads everything and logs the laptop out:

```sh
copies=$DEMO/backup
mkdir -m 0700 "$copies" &&
(cd site/nnrp/users && for db in *.sqlite; do [ -e "$db" ] && sqlite3 "$db" ".backup $copies/$db"; done)
sqlite3 "$copies/$id.sqlite" 'pragma integrity_check'
web phone --data '{"group": "demo.talk", "read": [[1, 100]]}' "$api/marks"
status web laptop -X DELETE "$api/session"
```

```text
ok
{"groups":[{"name":"demo.talk","unread":0},{"name":"demo.other","unread":1}]}
204
```

The file gets damaged. Alice gets an error, the others do not, and the log names the file:

```sh
kill $GONN; wait $GONN
echo 'no database at all, only some text' >"$db"; rm -f "$db-wal" "$db-shm"
start
web phone "$api/groups"
login bobs bob bob-secret | jq -c .username
grep 'user database failed' serve.log | tail -1 | cut -d' ' -f3- | sed "s#$DEMO#...#; s/$id/<account-id>/g"
```

```text
{"error":{"code":"internal","text":"Something went wrong on the server."}}
"bob"
ERROR user database failed account=<account-id> file=.../site/nnrp/users/<account-id>.sqlite error="file is not a database (26)"
```

Put the copy in its place:

```sh
kill $GONN; wait $GONN
mkdir aside; mv "$db"* aside/
install -m 600 "$copies/$id.sqlite" "$db"
start
web phone "$api/groups" | jq -c '.groups[] | [.name, .unread]'
status web laptop "$api/session"
```

```text
["demo.talk",6]
["demo.other",2]
200
```

Everything is as it was at the time of the copy: the last marks are gone, **and the laptop is logged in again**. A new password ends old sessions for good, as the next section shows.

## 16. Disable, change the password, remove (US-05, US-06)

```sh
g reader disable alice
status web phone "$api/session"
login phone alice alice-secret
g reader enable alice
status web phone "$api/session"
status web laptop "$api/session"
login laptop alice alice-secret | jq -c .username
printf 'new-secret\n' >alice.pass; g reader rotate alice --password-file alice.pass
status web laptop "$api/session"
login phone alice new-secret | jq -c .username
web phone "$api/groups" | jq -c '.groups[] | [.name, .unread]'
```

```text
401
{"error":{"code":"login_failed","text":"Wrong user name or password."}}
401
401
"alice"
401
"alice"
["demo.talk",6]
["demo.other",2]
```

Disabling the account ended both sessions for good, also the laptop's, which asked for nothing in that time. The laptop logged in again, and the new password ended that session too. The data stays through all of this, and goes only with the account:

```sh
g reader remove alice --yes
ls site/nnrp/users | grep -c "$id"
g reader add alice --groups 'demo.*' --password-file alice.pass
login phone alice new-secret | jq -c .
web phone "$api/groups" | jq -c .groups
```

```text
0
{"username":"alice","postIdentity":null,"motd":null}
[]
```

## 17. Switch it off (US-02)

```sh
g config set web.readers false
status web phone "$api/session"
status browser "https://news.demo.test:$WEBPORT/peers/"
echo 'GROUP demo.talk' | newsreader bob
g config set web.readers true
status web phone "$api/session"
g config set web.enabled false
status web phone "$api/session"
```

```text
updated web.readers
404
200
211 6 1 7 demo.talk
updated web.readers
200
updated web.enabled
curl: (7) Failed to connect to news.demo.test:24573 after 0 ms: Could not connect to server
000
```

NNTP does not depend on it. Switching off ends no session: when it is on again, the phone is still logged in.

## Clean up

```sh
kill $GONN $MAILSERVER; wait $GONN $MAILSERVER 2>/dev/null
cd "$REPO" && rm -rf "$DEMO"
```

## What this demo does not show

These are for the operator, and were not run:

- **A browser or a phone.** There is no app to open. The app's epic has to show that a browser keeps the cookie and takes the attachments as it should.
- **A public certificate and a real proxy**, on Linux, with clients from outside. Follow [chapter 5](../../../docs/handbook/05-configuration.md#behind-a-reverse-proxy) and make its check with a wrong password. No example for nginx exists.
- **A real mail server** for the moderated group. `gonn mail check` tests it.
- **Speed and load (US-14).** The groups here have seven articles. `make menu-load` measures the menu of large groups, with results in [`menu-load.md`](menu-load.md). What web readers cost the feed is measured in T-18.
- **The default times of a lockout.** The demo shortens them. The defaults are in the [environment reference](../../../docs/reference/environment.md#login-failures).
