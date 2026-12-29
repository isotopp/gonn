# Demo: unknown groups

Run on 2026-12-29 on macOS from `epic/unknown-groups` at `88d0a652`, with legacy feeds merged in. The blocks were run in order in one Bash shell, and the output shown is what they printed. The times differ on each run. The review was given its answers by a small program on a pseudo-terminal.

One gonn runs in a scratch directory on loopback. A small client plays the peer that brings articles, and a reader. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Articles for unknown groups go to `junk` | US-01 |
| 2. The list of proposals | US-02, US-03 |
| 3. Go through it | US-03 |
| 4. Create all groups like one | US-03 |
| 5. The junk list | US-04 |
| 6. Switch `junk` off and on | US-01 |

The documentation, US-05, is [chapter 7](../../../docs/handbook/07-groups.md#unknown-groups) of the handbook.

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Two free TCP ports on loopback, 24563 and 24119 unless you change them, and 3 GiB free below `/tmp`.
- Bash in a terminal. Paste each block into the same shell, in order.

## Setup

A new site with one group, an inbound peer and a reader. `junk` is on, since the site is new:

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-unknown-groups-demo      # scratch directory; removed at the end
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE=$DEMO/site
./gonn init >/dev/null
sed -i.bak -e "s/127.0.0.1:1563/127.0.0.1:24563/" -e "s/127.0.0.1:1119/127.0.0.1:24119/" \
  -e '/^reader:/,/^web:/s/enabled: false/enabled: true/' site/site.yaml
./gonn serve >serve.log 2>&1 &
until ./gonn stats >/dev/null 2>&1; do sleep 0.2; done
./gonn group add alt.coffee >/dev/null
echo feeder-secret | ./gonn peer inbound set up.example feeder --password-file - >/dev/null
echo reader-secret | ./gonn reader add --groups '*' --password-file - ann >/dev/null
```

Write the client. `feed` offers articles for a group, each from another author; `newgroup` offers a control message; `groups` shows what a reader sees:

```sh
cat >news.py <<'EOF'
import itertools, os, socket, ssl, sys, time
from email.utils import formatdate
mode, args = sys.argv[1], sys.argv[2:]
ctx = ssl.create_default_context(cafile="site/tls/cert.pem")
conn = ctx.wrap_socket(socket.create_connection(("127.0.0.1", 24563)), server_hostname="localhost")
f = conn.makefile("rb")
def line():
    return f.readline().decode("utf-8", "replace").rstrip("\r\n")
def ask(cmd):
    conn.sendall(cmd.encode() + b"\r\n")
    return line()
def offer(group, subject, author, more=""):
    mid = "<%s.%d@example.net>" % (group, time.time_ns())
    reply = ask("IHAVE " + mid)
    if reply.startswith("335"):
        text = ("Path: up.example!not-for-mail\nFrom: %s@example.net\nNewsgroups: %s\nSubject: %s\n"
                "Message-ID: %s\nDate: %s\n%s\nHello.\n.") % (author, group, subject, mid, formatdate(), more)
        reply = ask(text.replace("\n", "\r\n"))
    return reply
line()
if mode == "groups":
    ask("MODE READER"), ask("AUTHINFO USER ann"), ask("AUTHINFO PASS reader-secret"), ask("LIST")
    while (text := line()) != ".":
        print(text)
    sys.exit()
ask("AUTHINFO USER feeder"), ask("AUTHINFO PASS feeder-secret")
if mode == "newgroup":
    group, description = args
    print(offer(group, "cmsg newgroup " + group, "admin",
                "Approved: admin@example.net\nControl: newgroup %s moderated\n" % group))
else:
    more = "Approved: mod@example.net\n" if mode == "approved" else ""
    for group in args:
        for author in ("ann", "bob", "carl"):
            print(group, offer(group, "About " + group, author, more))
EOF
```

## 1. Articles for unknown groups go to `junk`

The peer brings articles for groups that the site does not carry:

```sh
python3 news.py feed alt.fan.tea odd.group
python3 news.py approved uk.approved
python3 news.py newgroup alt.recipes 'Recipes for all'
sleep 2
./gonn stats | grep -E '^articles (accepted|junk|rejected):|proposals'
python3 news.py groups
```

```text
alt.fan.tea 235 Article transferred
alt.fan.tea 235 Article transferred
alt.fan.tea 235 Article transferred
odd.group 235 Article transferred
odd.group 235 Article transferred
odd.group 235 Article transferred
uk.approved 235 Article transferred
uk.approved 235 Article transferred
uk.approved 235 Article transferred
235 Article transferred
articles accepted: 0
articles rejected: 0
articles junk: 10
group proposals: 4
alt.coffee 0 1 y
control.cancel 0 1 n
control.checkgroups 0 1 n
control.newgroup 0 1 n
control.rmgroup 0 1 n
```

gonn took the articles, but a reader with the pattern `*` sees no group `junk`.

## 2. The list of proposals

```sh
./gonn group unknown list
```

```text
proposals: 4
alt.fan.tea
  default: create, since the site carries groups in alt
  articles: 3, approved: 0, authors: 3
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <alt.fan.tea.1798582907838359000@example.net> About alt.fan.tea
alt.recipes
  default: create, since a newgroup waits for review
  newgroup: <alt.recipes.1798582908054150000@example.net> moderated, unsigned
odd.group
  default: junk all of odd, since the site carries no group in odd
  articles: 3, approved: 0, authors: 3
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <odd.group.1798582907838854000@example.net> About odd.group
uk.approved
  default: junk all of uk, since the site carries no group in uk
  articles: 3, approved: 3, authors: 3
  moderation: the group may be moderated, since all articles are approved
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <uk.approved.1798582907946868000@example.net> About uk.approved
```

Each has a default and the reason for it.

## 3. Go through it

The answers here: Return creates `alt.fan.tea`, `j` puts `alt.recipes` on the junk list, `l` leaves `odd.group` for later, and `c` creates `uk.approved`, which gonn then asks about, `y`:

```sh
./gonn group unknown review
```

```text
1 of 4: alt.fan.tea
  default: create, since the site carries groups in alt
  articles: 3, approved: 0, authors: 3
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <alt.fan.tea.1798582907838359000@example.net> About alt.fan.tea
c create, a create all like it, j junk, h junk all of alt, l later, q quit [c]: 
created alt.fan.tea

2 of 4: alt.recipes
  default: create, since a newgroup waits for review
  newgroup: <alt.recipes.1798582908054150000@example.net> moderated, unsigned
c create, a create all like it, j junk, h junk all of alt, l later, q quit [c]: j
added alt.recipes
newgroups dismissed: 1

3 of 4: odd.group
  default: junk all of odd, since the site carries no group in odd
  articles: 3, approved: 0, authors: 3
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <odd.group.1798582907838854000@example.net> About odd.group
c create, a create all like it, j junk, h junk all of odd, l later, q quit [h]: l

4 of 4: uk.approved
  default: junk all of uk, since the site carries no group in uk
  articles: 3, approved: 3, authors: 3
  moderation: the group may be moderated, since all articles are approved
  first: 2026-12-29T22:21:47Z, last: 2026-12-29T22:21:47Z
  peers: up.example
  last article: <uk.approved.1798582907946868000@example.net> About uk.approved
c create, a create all like it, j junk, h junk all of uk, l later, q quit [h]: c
All articles of uk.approved are approved. Is it moderated? [y/n] y
created uk.approved, moderated
```

A reader sees the new groups at once. They are empty, since articles are never moved out of `junk`; the next one arrives in its group:

```sh
python3 news.py groups
python3 news.py feed alt.fan.tea | head -1
python3 news.py groups | grep tea
./gonn group list | grep approved
```

```text
alt.coffee 0 1 y
alt.fan.tea 0 1 y
control.cancel 0 1 n
control.checkgroups 0 1 n
control.newgroup 0 1 n
control.rmgroup 0 1 n
uk.approved 0 1 n
alt.fan.tea 235 Article transferred
alt.fan.tea 3 1 y
uk.approved	moderated (wrapped)
```

## 4. Create all groups like one

```sh
python3 news.py feed uk.railway uk.gardens >/dev/null
sleep 2
./gonn group unknown create --like uk.railway --yes
```

```text
created uk.gardens
created uk.railway
```

Without `--yes`, it shows the groups and asks once.

## 5. The junk list

Decide against all of `odd`, and against `alt.binaries.*`, although the site carries one group there:

```sh
./gonn group add alt.binaries.tea >/dev/null
./gonn group unknown junk --hierarchy odd.group
./gonn group junk add 'alt.binaries.*'
./gonn group junk list
echo; python3 news.py feed odd.group alt.binaries.movies alt.binaries.tea
./gonn group unknown list
```

```text
added odd.*
added odd
unknown groups no longer counted: 1
added alt.binaries.*
carried groups that match and stay as they are: 1, such as alt.binaries.tea
alt.recipes
odd.*
odd
alt.binaries.*

odd.group 437 Article rejected: article has no carried newsgroup
odd.group 437 Article rejected: article has no carried newsgroup
odd.group 437 Article rejected: article has no carried newsgroup
alt.binaries.movies 437 Article rejected: article has no carried newsgroup
alt.binaries.movies 437 Article rejected: article has no carried newsgroup
alt.binaries.movies 437 Article rejected: article has no carried newsgroup
alt.binaries.tea 235 Article transferred
alt.binaries.tea 235 Article transferred
alt.binaries.tea 235 Article transferred
proposals: 0
```

What names only groups on the list is rejected and not proposed again. The carried `alt.binaries.tea` is not affected. The same list for the peer, to save the transfer:

```sh
./gonn group junk list --as-subscription
./gonn group junk remove 'alt.binaries.*'
```

```text
!odd,!odd.*,!alt.binaries.*,!alt.recipes,alt.binaries.tea
removed alt.binaries.*
```

`alt.recipes` is on the list itself, `odd` and `odd.*` stand for the hierarchy, and the carried group is named last, so that the peer still sends it.

## 6. Switch `junk` off and on

```sh
./gonn group junk disable
python3 news.py feed some.group | head -1
./gonn group junk enable
python3 news.py feed other.group | head -1
```

```text
updated articles.junk
kept buffer junk of 256 MiB; to delete it and its articles:
  gonn storage buffer retire junk
  gonn storage buffer drain junk
  gonn storage buffer remove junk
some.group 437 Article rejected: article has no carried newsgroup
use buffer junk of 256 MiB
updated articles.junk
other.group 235 Article transferred
```

With `junk` off, gonn rejects the articles, as before this epic. It counts the groups all the same. A site from before starts like this, and `gonn group junk enable` makes the buffer there.

## Cleanup

```sh
kill %1; wait 2>/dev/null
cd / && rm -r /tmp/gonn-unknown-groups-demo; unset GONN_SITE
```
