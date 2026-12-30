# Demo: spam filter

Run on 2026-12-30 on macOS from `epic/spam-filter` at `7d1957ab`. The blocks were run in order in one Bash shell, and the output shown is what they printed. Times differ on each run.

| Scenario | Stories |
|---|---|
| 1. The filter only reports | US-01, US-02, US-06 |
| 2. A rule of your own, tried first | US-03 |
| 3. Drop: the peer is not told, and a copy stays | US-01, US-06 |
| 4. Moderated groups are exempt, mixed crossposts are not | US-04 |
| 5. A reader's post is refused with a reason | US-05 |
| 6. Floods and counters | US-07 |

US-08 is about the documents: see [chapter 19 of the handbook](../../../docs/handbook/19-spam-filter.md).

## Setup

You need Go, `python3`, 3 GiB below `/tmp` and two free ports on loopback, 24563 and 24119. Paste each block into the same Bash shell.

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-spam-filter-demo         # scratch directory; removed at the end
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE=$DEMO/site
./gonn init >/dev/null
sed -i.bak -e "s/127.0.0.1:1563/127.0.0.1:24563/" -e "s/127.0.0.1:1119/127.0.0.1:24119/" \
  -e "s/^path-identity:.*/path-identity: news.example.net/" site/site.yaml
./gonn serve >serve.log 2>&1 &
until ./gonn stats >/dev/null 2>&1; do sleep 0.2; done
./gonn config set reader.enabled true >/dev/null
./gonn group add local.test >/dev/null
./gonn group add local.talk >/dev/null
./gonn group add local.moderated --moderated >/dev/null
echo feeder-secret | ./gonn peer inbound set up.example feeder --password-file - >/dev/null
echo reader-secret | ./gonn reader add alice --groups 'local.*' --password-file - >/dev/null
cat >news.py <<'EOF'
# news.py feed <groups> <id> <subject> <text> [header] : a peer offers an article
# news.py post <groups> <subject> <text>               : alice posts one
import socket, ssl, sys
from email.utils import formatdate
ctx = ssl.create_default_context(cafile="site/tls/cert.pem")
conn = ctx.wrap_socket(socket.create_connection(("127.0.0.1", 24563)), server_hostname="localhost")
f = conn.makefile("rb")
def ask(text):
    conn.sendall(text.encode() + b"\r\n")
    return f.readline().decode().strip()
f.readline()
feed = sys.argv[1] == "feed"
user = "feeder" if feed else "alice"
if not feed:
    ask("MODE READER")
ask("AUTHINFO USER " + user)
login = ask("AUTHINFO PASS " + ("feeder-secret" if feed else "reader-secret"))
if login[:3] != "281":
    sys.exit(login)
if feed:
    groups, mid, subject, text = sys.argv[2:6]
    head = "Path: up.example!not-for-mail\r\nMessage-ID: %s\r\nDate: %s\r\n" % (mid, formatdate())
    head += "".join(h + "\r\n" for h in sys.argv[6:])
    reply = ask("IHAVE " + mid)
else:
    groups, subject, text = sys.argv[2:5]
    head = ""
    reply = ask("POST")
if reply[0] == "3":
    head += "From: Ann <ann@example.net>\r\nNewsgroups: %s\r\nSubject: %s\r\n" % (groups, subject)
    reply = ask(head + "\r\n" + text + "\r\n.")
print(reply)
EOF
```

## 1. The filter only reports

A new site has every check on, and each only reports.

```sh
./gonn spam status
```

```text
CHECK      MODE    LAST DAY  LAST WEEK  LIMITS
crosspost  report  0         0          spam.crosspost-limit 14
binary     report  0         0          none
body       report  0         0          spam.body-limit 5, spam.body-followup-limit 10
sender     report  0         0          spam.sender-limit 20
host       report  0         0          spam.host-limit 20
hits of your rules: 0 in the last day, 0 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
```

A peer sends the same text seven times, with another subject each time. All are taken. The sixth and the seventh are hits, since the limit is 5.

```sh
for n in 1 2 3 4 5 6 7; do
  python3 news.py feed local.test "<win$n@example.net>" "Offer $n" "Win a thousand every day, only at www.casino.example/win"
done
./gonn spam list --check body
```

```text
235 Article transferred
235 Article transferred
235 Article transferred
235 Article transferred
235 Article transferred
235 Article transferred
235 Article transferred
TIME                 CHECK  COUNT  ACTION  ARTICLE   FROM             MESSAGE-ID          SENDER                 SUBJECT
2026-12-30 13:18:04  body   7 > 5  report  accepted  peer up.example  <win7@example.net>  Ann <ann@example.net>  Offer 7
2026-12-30 13:18:03  body   6 > 5  report  accepted  peer up.example  <win6@example.net>  Ann <ann@example.net>  Offer 6
```

## 2. A rule of your own, tried first

The try finds all seven. The rule then only reports, until you say `drop`.

```sh
./gonn spam rule try --field url --pattern 'casino\.example'
./gonn spam rule add casino --field url --pattern 'casino\.example' --until 2027-03-31
./gonn spam rule set casino --action drop
```

```text
TIME                 SENDER                          SUBJECT                                             GROUPS                          MESSAGE-ID
2026-12-30 13:18:04  Ann <ann@example.net>           Offer 7                                             local.test                      <win7@example.net>
2026-12-30 13:18:03  Ann <ann@example.net>           Offer 6                                             local.test                      <win6@example.net>
2026-12-30 13:18:03  Ann <ann@example.net>           Offer 5                                             local.test                      <win5@example.net>
2026-12-30 13:18:03  Ann <ann@example.net>           Offer 4                                             local.test                      <win4@example.net>
2026-12-30 13:18:03  Ann <ann@example.net>           Offer 3                                             local.test                      <win3@example.net>
2026-12-30 13:18:03  Ann <ann@example.net>           Offer 2                                             local.test                      <win2@example.net>
2026-12-30 13:18:02  Ann <ann@example.net>           Offer 1                                             local.test                      <win1@example.net>
hits: 7; looked at 7 articles that arrived since 2026-12-23 13:18:04
added rule casino: report
changed rule casino: drop
```

## 3. Drop: the peer is not told, and a copy stays

The peer gets the same `235` as before. The article is not in its group, and a second offer is refused.

```sh
python3 news.py feed local.test "<drop@example.net>" "News for you" "A new text, for www.casino.example/win and nothing else"
python3 news.py feed local.test "<drop@example.net>" "News for you" "A new text, for www.casino.example/win and nothing else"
./gonn spam show "<drop@example.net>"
```

```text
235 Article transferred
435 Article not wanted
<drop@example.net>: dropped, with a copy in the group spam
TIME                 CHECK        COUNT  ACTION  ARTICLE  FROM
2026-12-30 13:18:04  rule casino  -      drop    dropped  peer up.example

Path: news.example.net!!up.example!not-for-mail
Message-ID: <drop@example.net>
Date: Wed, 30 Dec 2026 12:18:04 -0000
From: Ann <ann@example.net>
Newsgroups: local.test
Subject: News for you

A new text, for www.casino.example/win and nothing else
```

The link is also found if it is only in the HTML part of an article.

```sh
HTML=$(printf -- '--b\r\nContent-Type: text/plain\r\n\r\nhello\r\n--b\r\nContent-Type: text/html\r\n\r\n<a href="http://www.casino.example/">here</a>\r\n--b--')
python3 news.py feed local.test "<html@example.net>" "Hello" "$HTML" "MIME-Version: 1.0" "Content-Type: multipart/alternative; boundary=b"
./gonn spam show "<html@example.net>" | head -1
```

```text
235 Article transferred
<html@example.net>: dropped, with a copy in the group spam
```

An `accept` rule beats the others. `spam test` says what would happen now.

```sh
./gonn spam test "<drop@example.net>"
./gonn spam rule add ann --field from --pattern 'ann@example\.net' --groups 'local.test' --action accept
./gonn spam test "<drop@example.net>"
./gonn spam rule remove ann
```

```text
would be dropped
CHECK        COUNT  ACTION
rule casino  -      drop
added rule ann: accept
would pass: the rule ann accepts it
removed rule ann
```

## 4. Moderated groups are exempt, mixed crossposts are not

The rule still drops. The article for the moderated group alone passes; the one that also names an ordinary group does not.

```sh
python3 news.py feed local.moderated "<mod@example.net>" "Approved" "The moderator likes www.casino.example" "Approved: mod@example.net"
python3 news.py feed local.moderated,local.talk "<mixed@example.net>" "Approved" "Nobody likes www.casino.example" "Approved: mod@example.net"
./gonn spam show "<mod@example.net>" | head -1
./gonn spam show "<mixed@example.net>" | head -1
```

```text
235 Article transferred
235 Article transferred
<mod@example.net>: accepted, and is in local.moderated
<mixed@example.net>: dropped, with a copy in the group spam
```

## 5. A reader's post is refused with a reason

```sh
python3 news.py post local.talk "A tip" "Have a look at www.casino.example"
python3 news.py post local.talk "A tip" "Have a look at the weather"
./gonn spam list --account alice
```

```text
441 Posting failed: this site does not accept the post
240 Article received <2o4hr5jcg4nabzluu6rnjtaise@news.example.net>
TIME                 CHECK        COUNT  ACTION  ARTICLE  FROM           MESSAGE-ID                                     SENDER  SUBJECT
2026-12-30 13:18:05  rule casino  -      drop    refused  account alice  <vbaeqbxzktkfuozzw2u6zn6xrc@news.example.net>  (gone)  (gone)
```

## 6. Floods and counters

The log has one line for the flood of scenario 1, not one for each article. A `drop` set by hand on a site without a buffer gets a warning; this site has one.

```sh
grep 'spam flood' serve.log | cut -d' ' -f2-
./gonn spam status
./gonn stats | grep -E '^(articles spam|spam filter (failures|p))'
```

```text
13:18:03 WARN a spam flood begins check=body peer=up.example count=6 limit=5 message-id=<win6@example.net>
CHECK      MODE    LAST DAY  LAST WEEK  LIMITS
crosspost  report  0         0          spam.crosspost-limit 14
binary     report  0         0          none
body       report  2         2          spam.body-limit 5, spam.body-followup-limit 10
sender     report  0         0          spam.sender-limit 20
host       report  0         0          spam.host-limit 20
hits of your rules: 4 in the last day, 4 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
articles spam: 3
articles spam reported: 2
spam filter failures: 0
spam filter p50: 16.4µs
spam filter p99: 93.5µs
```

## Clean up

```sh
kill %1; wait %1 2>/dev/null
cd "$REPO"; rm -rf "$DEMO"
```
