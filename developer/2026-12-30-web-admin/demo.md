# Demo: web admin, stage 1

Run on 2026-12-30 on macOS 27.2 from `epic/web-admin` at `77537b0e`, which has the spam filter too. A script took the blocks from this file and ran them in order in one shell, in full from setup to cleanup: with the Bash 3.2 of macOS and with Bash 5.3. The output shown is what they printed. Times, `highest` in section 9 and the counts of minutes there differ a little on each run.

- **Section 10, which waits an hour, ran once,** on the site of a run at the revision before the merge of the spam filter, `17fac32f`. Its output is from there.
- **The steps in the browser were done by a script in headless Chrome 157,** at the points where they are in the guide, and what the pages said was compared with the tables. For step 30, that was in the run with the hour. Chrome was told to trust the certificate of the demo, so its warning was not seen.
- **Not tried:** Linux, other browsers, a phone, and a screen reader. No person has looked at the pages for this guide yet.

Two gonns run in a scratch directory on loopback. **The hub** has the admin interface. **The leaf** is its peer, which gets articles and is later stopped. A small script plays a second peer, `feeder.example`, that sends the articles. The guide begins with an empty site and ends with a page that shows a stopped peer, and then sees it come back. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Switch it on, and make the first account | US-01, US-08 |
| 2. Somebody guesses the password | US-02 |
| 3. Give and take access | US-01, US-02, US-06 |
| 4. A healthy site, and a decision | US-04 |
| 5. A peer stops | US-04 |
| 6. A restart | US-05, US-06 |
| 7. The peer looks at its own feed | US-09 |
| 8. Who changed what | US-03 |
| 9. The charts, and the gap of the restart | US-05 |
| 10. After an hour: the warning (may be left out) | US-04 |
| 11. The peer comes back | US-04 |

## Prerequisites

- A checkout at the revision above, with Go to build it, `python3` and `curl`.
- Three free TCP ports on loopback: 24681 to 24683. The setup says so if one is in use.
- 4 GB free below `/tmp`: gonn wants 2 GB of free space, or the page warns of too little.
- Bash. Paste each block into the same shell, in order. A shell at a terminal also prints lines such as `[1] 4711` and `Done` for programs in the background; they are not shown here.
- For the steps in the browser, a browser in which you accept the site's own certificate. **They can be left out:** the blocks do not need them, and check the same things with `curl`.

The blocks take about five minutes without section 10, which takes an hour.

`curl` uses the calls of the admin app here, since a check from the shell needs them. They are private to the app and may change with any release. Your own scripts should use the `gonn` commands.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-web-admin-demo           # scratch directory; removed at the end
NNTP=24681 WEB=24682 LEAF=24683         # three free ports on 127.0.0.1
ls -d "$DEMO" 2>/dev/null
for port in $NNTP $WEB $LEAF; do nc -z 127.0.0.1 $port 2>/dev/null && echo "port $port is in use"; done
```

This must not say that the directory exists or a port is in use.

Build gonn, and make and start both sites. The passwords are random, and only for this demo. Three settings make the lockout of section 2 short: it begins after 12 wrong passwords in place of 20, lasts 20 seconds in place of 15 minutes, and no login waits longer than a second. The check of signatures is off, since the page would warn if GnuPG 1.4 is not installed.

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_LOGIN_LOCKOUT_AFTER=12 GONN_LOGIN_LOCKOUT=20s GONN_LOGIN_MAX_DELAY=1s GONN_CONTROLS_GPG=off
hub() { "$DEMO/gonn" "$@" --site "$DEMO/hub"; }
leaf() { "$DEMO/gonn" "$@" --site "$DEMO/leaf"; }
start() { : >$1.ready; "$DEMO/gonn" serve --site "$DEMO/$1" >$1.ready 2>>$1.log & echo $! >$1.pid; until grep -q ready $1.ready || ! kill -0 $(cat $1.pid); do sleep 0.1; done; }
stop() { kill $(cat $1.pid); wait $(cat $1.pid); }
for name in kris guest ann feeder hub-login leaf-admin feeder-admin new wrong; do python3 -c 'import secrets; print(secrets.token_hex(16))' >$name.password; done
hub init >/dev/null; leaf init >/dev/null
port() { sed -e "s/127.0.0.1:1563/127.0.0.1:$2/" -e 's/starttls: 127.0.0.1:1119/starttls: ""/' -e "s/127.0.0.1:8443/127.0.0.1:$WEB/" $1/site.yaml >new.yaml && cat new.yaml >$1/site.yaml; }
port hub $NNTP; port leaf $LEAF
start hub; start leaf
hub config set path-identity news.demo.example
leaf config set path-identity leaf.example
for group in demo.general demo.books; do hub group add $group; leaf group add $group; done
```

```text
updated path-identity
updated path-identity
demo.general
demo.general
demo.books
demo.books
```

Three small helpers. `feed.py` is the peer that sends articles. `show.py` prints the answers of the admin app in short. `past.py` asks for the history of a value.

```sh
cat >feed.py <<'EOF'
import collections, os, socket, ssl, sys, time
from email.utils import formatdate
group, count = sys.argv[1], int(sys.argv[2])
conn = ssl.create_default_context(cafile="hub/tls/cert.pem").wrap_socket(
    socket.create_connection(("127.0.0.1", int(os.environ["NNTP"]))), server_hostname="localhost")
replies = conn.makefile("rb"); replies.readline()
for command in "AUTHINFO USER feeder", "AUTHINFO PASS " + open("feeder.password").read().strip():
    conn.sendall(command.encode() + b"\r\n"); reply = replies.readline()
assert reply.startswith(b"281"), reply
codes = collections.Counter()
for n in range(count):
    name = f"<{time.time_ns()}.{n}@feeder.example>"
    lines = ["Path: feeder.example!not-for-mail", f"From: Author {n % 7} <author{n % 7}@example.org>", f"Newsgroups: {group}",
             f"Subject: Article {n} for {group}", f"Message-ID: {name}", f"Date: {formatdate()}", "", "A line of text.", ".", ""]
    conn.sendall((f"TAKETHIS {name}\r\n" + "\r\n".join(lines)).encode()); codes[replies.readline()[:3].decode()] += 1
print(", ".join(f"{n} times {code}" for code, n in codes.items()))
EOF
cat >show.py <<'EOF'
import json, sys
body, status = sys.stdin.read().rsplit("\n", 1)
try: answer = json.loads(body)
except ValueError: sys.exit(print(status, body.strip()))
if "error" in answer: print(status, answer["error"]["code"] + ":", answer["error"]["text"])
elif "access" in answer: print(status, answer["name"], answer["access"])
elif "items" in answer:
    for item in answer["items"]: print(item["severity"] + ":", item["text"])
    if not answer["items"]: print("nothing needs attention")
elif "articles" in answer:
    for peer in answer["peers"]:
        out, come = peer["outbound"], peer["inbound"]
        print(peer["name"] + ":", f"to it: {out['connections']} connections, {out['waiting']} waiting" if out else "to it: no feed",
              "| from it:", "active" if come else "no feed")
elif "entries" in answer:
    for entry in answer["entries"]: print(status, entry["by"], entry["action"], *entry["about"])
else: print(status, *(f"{key}: {answer[key]}" for key in ("name", "version") if key in answer))
EOF
cat >past.py <<'EOF'
import json, sys
answer = json.load(sys.stdin)
for line in answer["series"]:
    values = line["values"]
    while values and values[0] is None: values.pop(0)
    while values and values[-1] is None: values.pop()
    known = [value for value in values if value is not None]
    if not known: print(line["name"], "  no values yet", sep="\n"); continue
    more = f"highest: {max(known):.1f} in a second" if line["kind"] == "rate" else f"latest: {known[-1]:.0f}"
    print(line["name"], f"  minutes with a value: {len(known)}, without: {len(values) - len(known)}; lowest: {min(known):.0f}, {more}", sep="\n")
EOF
export NNTP CURL_CA_BUNDLE=$DEMO/hub/tls/cert.pem
SITE=https://localhost:$WEB
welcome() { curl -sS $SITE/ | sed -nE 's/.*<h2[^>]*>(.*)<\/h2>.*/\1/p; s/.*<a href="(\/[a-z]+\/[^"]*)">(.*)<\/a>.*/  \1 \2/p'; }
call() { local who=$1 path=$2; shift 2; curl -sS -b $who.cookie -H "Gonn-Build: $BUILD" -w '\n%{http_code}' "$@" "$SITE/admin/api$path" | python3 show.py; }
past() { curl -sS -G -b guest.cookie -H "Gonn-Build: $BUILD" --data-urlencode "series=$1" -d from=-3600 -d step=60 $SITE/admin/api/metrics/history | python3 past.py; }
login() { printf '{"name": "%s", "password": "%s"}' $1 $(cat ${2:-$1}.password) | call $1 /session -c $1.cookie -H 'Content-Type: application/json' --data @-; }
```

## 1. Switch it on, and make the first account

The welcome page of a site without any web interface has only the documentation. `/admin/` does not exist:

```sh
hub config set web.peers false; hub config set web.enabled true
welcome
curl -sS -o /dev/null -w '/admin/: %{http_code}\n' $SITE/admin/
```

```text
updated web.peers
updated web.enabled
Documentation
  /handbooks/operator/ Operators&#39; handbook
  /handbooks/peer/ Handbook for peers
  /handbooks/reader/ Handbook for readers
/admin/: 404
```

Switch on all three interfaces. They come before the documentation, in a part of their own. `web.admin` works at once, without a restart:

```sh
for app in peers readers admin; do hub config set web.$app true; done
welcome
BUILD=$(curl -sS $SITE/admin/v1/ | sed -nE 's/.*assets\/(.*)\.js.*/\1/p')
```

```text
updated web.peers
updated web.readers
updated web.admin
Web interfaces
  /readers/ Read news
  /peers/ Manage your news feed
  /admin/ Administer this site
Documentation
  /handbooks/operator/ Operators&#39; handbook
  /handbooks/peer/ Handbook for peers
  /handbooks/reader/ Handbook for readers
```

There is no account yet, so nobody can log in. The answer says what to do:

```sh
login kris
```

```text
401 no_accounts: There is no admin account yet. Make one on the server with: gonn admin add <name>
```

In the browser, which asks you to accept the certificate:

```sh
echo $SITE/
```

```text
https://localhost:24682/
```

| | Do | See |
|---|---|---|
| 1 | Open the address | "Welcome". The part **Web interfaces** has three large coloured boxes, "Read news", "Manage your news feed" and "Administer this site", each with whom it is for and which login it wants. Below a line is **Documentation**, with plain links to three handbooks |
| 2 | Choose **Administer this site** | "Log in", and above the fields: "There is no admin account yet. Make one on the server with: gonn admin add <name>" |

Make one account with full access, and one that only sees the statistics. Without `--password-file`, gonn asks for the password:

```sh
hub admin add kris --password-file kris.password
hub admin add guest --read-only --password-file guest.password
hub admin list
login kris
login guest
```

```text
guest	enabled	read-only
kris	enabled	full
200 kris full
200 guest read-only
```

## 2. Somebody guesses the password

`ann` reads news here. Somebody at the same address guesses at the password of `kris`, eleven times. After the fifth, each guess waits a second. Then `ann` logs in to the newsreader, which clears her own failed logins but not the guesses at an admin. So the next guess is the twelfth, and the address is locked out:

```sh
hub config set reader.enabled true
hub reader add ann --groups 'demo.*' --password-file ann.password
ann() { printf '{"username": "ann", "password": "%s"}' $(cat ann.password) | curl -sS -c ann.cookie -H 'Content-Type: application/json' --data @- -o /dev/null -w 'ann at the newsreader: %{http_code}\n' $SITE/readers/api/v1/session; }
for n in 1 2 3 4 5 6 7 8 9 10 11; do login kris wrong 2>&1; done | uniq -c
ann
login kris wrong
login kris
ann
```

```text
updated reader.enabled
  11 401 login_failed: Wrong name or password.
ann at the newsreader: 200
401 login_failed: Wrong name or password.
429 locked_out: Too many failed logins from your address. Try again later.
ann at the newsreader: 429
```

Not even the right password helps now, and `ann` is locked out too. The session that `guest` has goes on, and so do the commands. The log has each guess and the lockout. The 14 are the twelve guesses, the right password during the lockout, and the login of section 1, before there was an account:

```sh
call guest /session
hub admin list
grep -c 'login failed service=admin user=kris addr=127.0.0.1' hub.log
grep 'lockout started' hub.log
```

```text
200 guest read-only
guest	enabled	read-only
kris	enabled	full
14
2026/12/30 13:53:49 WARN login lockout started addr=127.0.0.1 until=2026-12-30T13:54:09.484+01:00
```

After 20 seconds, `kris` gets in again:

```sh
sleep 21
login kris
```

```text
200 kris full
```

## 3. Give and take access

What a read-only account may see, and what it may not. `kris` may see both. Of the journal, this shows the latest entry. Without a login there is nothing, and a page of another site gets nothing either:

```sh
for who in guest kris nobody; do for path in /site /journal?limit=1; do echo "- $who, $path"; call $who $path; done; done 2>/dev/null
echo '- kris, sent by a page of another site'; call kris /site -H 'Origin: https://evil.example'
echo '- ann, a reader, at the admin login'; login ann
```

```text
- guest, /site
200 name: news.demo.example version: devel
- guest, /journal?limit=1
403 read_only: Your account can only see the statistics.
- kris, /site
200 name: news.demo.example version: devel
- kris, /journal?limit=1
200 command user.add ann
- nobody, /site
401 no_session: Log in first.
- nobody, /journal?limit=1
401 no_session: Log in first.
- kris, sent by a page of another site
403 other_site: The request came from another site.
- ann, a reader, at the admin login
401 login_failed: Wrong name or password.
```

In the browser. Use a second, private window for `guest`, so that both stay logged in. The passwords:

```sh
echo $SITE/admin/; cat kris.password guest.password
```

| | Do | See |
|---|---|---|
| 3 | Open the address, and log in as `kris` with a wrong password | "Wrong name or password." The name stays, and the password field is empty |
| 4 | Log in with the first of the two passwords | **Overview**. The menu has Overview, Feed, Peers, Storage, Readers, Searches and Journal. The site's name, `news.demo.example`, is at the top |
| 5 | In a private window, open the address and log in as `guest` with the second password | The same page. At the top is "guest, read-only", and the menu has no Journal |
| 6 | There, add `#/journal` to the end of the address | "This page is for accounts with full access. Yours, guest, is read-only: it sees the statistics." |

`guest` gets full access, and loses it again. Both apply to the open session at once:

```sh
hub admin access guest full; call guest '/journal?limit=1'
hub admin access guest read-only; call guest '/journal?limit=1'
```

```text
200 command admin.access guest
403 read_only: Your account can only see the statistics.
```

Lock the account. The session ends at once, and does not come back when the account is unlocked:

```sh
hub admin disable guest; hub admin list
call guest /session; login guest
hub admin enable guest
call guest /session; login guest
```

```text
guest	disabled	read-only
kris	enabled	full
401 no_session: Log in first.
401 login_failed: Wrong name or password.
401 no_session: Log in first.
200 guest read-only
```

A new password ends the session too, and the old one no longer works. A removed account is gone:

```sh
hub admin rotate guest --password-file new.password
call guest /session; login guest; login guest new
hub admin remove guest --yes
call guest /session
hub admin list
```

```text
401 no_session: Log in first.
401 login_failed: Wrong name or password.
200 guest read-only
401 no_session: Log in first.
kris	enabled	full
```

| | Do | See |
|---|---|---|
| 7 | In the private window, choose **Feed** | "Log in", with "Your session has ended. Log in again to go on where you were." |

Make the account again. It is needed below:

```sh
hub admin add guest --read-only --password-file guest.password; login guest
```

```text
200 guest read-only
```

## 4. A healthy site, and a decision

The hub feeds the leaf, with a login that the leaf gave it. `feeder.example` only sends, and gets a login at the hub:

```sh
hub peer inbound set feeder.example feeder --password-file feeder.password
leaf peer inbound set news.demo.example hub --password-file hub-login.password
hub peer outbound set leaf.example 127.0.0.1:$LEAF hub --password-file hub-login.password --tls-ca "$DEMO/leaf/tls/cert.pem"
hub peer subscription limit leaf.example 'demo.*'
hub peer subscription request leaf.example 'demo.*'
python3 feed.py demo.general 200
sleep 6; call guest /attention; call guest /overview
```

```text
feeder.example
news.demo.example
leaf.example
leaf.example
leaf.example
200 times 239
nothing needs attention
feeder.example: to it: no feed | from it: active
leaf.example: to it: 1 connections, 0 waiting | from it: no feed
```

All 200 are with the leaf:

```sh
leaf stats | grep -E '^articles accepted:'
```

```text
articles accepted: 200
```

| | Do | See |
|---|---|---|
| 8 | In the window of `kris`, choose **Overview** | "All is well. Nothing needs your attention." Below are the site with its version, uptime and listeners, "Articles of the last 24 hours", which needs a minute or two for its first numbers, and the peers: `feeder.example` with "active" under **Feed from it**, and `leaf.example` with 0 waiting |

The feeder sends articles in a group that the site does not carry. gonn asks what to do. The page has it within 10 seconds:

```sh
python3 feed.py demo.recipes 3
sleep 6; call guest /attention
```

```text
3 times 239
notice: 1 group that the site does not carry waits for your decision.
```

| | Do | See |
|---|---|---|
| 9 | Wait on **Overview** for up to 10 seconds | "Nothing is wrong. 1 thing waits for your decision." The entry has the mark "To decide" and the link **What to do** |
| 10 | Choose **What to do** | The handbook opens in a new tab, at "From the list to the decision" |

Decide with a command, since the pages change nothing:

```sh
hub group unknown create demo.recipes
sleep 6; call guest /attention
```

```text
created demo.recipes
nothing needs attention
```

On **Overview**, "All is well" is back within 10 seconds.

## 5. A peer stops

Stop the leaf, and let 300 more articles arrive:

```sh
stop leaf; STOPPED=$(date +%s)
python3 feed.py demo.books 300
sleep 6; call guest /attention; call guest /overview
```

```text
300 times 239
nothing needs attention
feeder.example: to it: no feed | from it: active
leaf.example: to it: 0 connections, 300 waiting | from it: no feed
```

The list is empty: a peer can be away for a moment, so a warning comes only after an hour (section 10). The page says so and does not claim that all is well:

| | Do | See |
|---|---|---|
| 11 | Look at **Overview** | "No warnings. But articles wait for a peer that is not connected. After an hour, that is a warning." In the table, `leaf.example` has "not connected" and 300 waiting. The number of accepted articles comes from the history and is only near the real one: in one run it was 226 for 200, and in another 334 for 500 |
| 12 | Choose `leaf.example` | Its page: **Feed to it** is "on", and **Waiting now** is 300. The charts have few values yet |

The log says why nothing goes out:

```sh
grep 'outbound connection failed' hub.log | tail -1
```

```text
2026/12/30 13:54:31 WARN outbound connection failed peer=leaf.example address=127.0.0.1:24683 error="dial tcp 127.0.0.1:24683: connect: connection refused"
```

## 6. A restart

gonn takes a sample of its metrics each minute. Wait until it has the 300 articles, two minutes at most:

```sh
until past 'gonn_outbound_waiting{peer="leaf.example"}' | grep -q 'latest: 300'; do sleep 2; done
past 'gonn_outbound_waiting{peer="leaf.example"}'
```

```text
gonn_outbound_waiting{peer="leaf.example"}
  minutes with a value: 2, without: 0; lowest: 0, latest: 300
```

Stop the hub for 65 seconds, and start it again. The sessions end, but accounts, journal and history are kept:

```sh
hub admin log --limit 1
stop hub; sleep 65
start hub
call kris /session; login kris; login guest
call guest /overview
hub admin log --limit 1
```

```text
2026-12-30T12:54:25Z	command	group.unknown.create	demo.recipes	-	done
401 no_session: Log in first.
200 kris full
200 guest read-only
feeder.example: to it: no feed | from it: active
leaf.example: to it: 0 connections, 300 waiting | from it: no feed
2026-12-30T12:54:25Z	command	group.unknown.create	demo.recipes	-	done
```

| | Do | See |
|---|---|---|
| 13 | Choose **Overview**, paste the block, and look at the page | Within 10 seconds, a line at the top: "gonn has not answered since …". The large line is "Not known now. Before gonn stopped answering: no warnings." |
| 14 | Wait until gonn is back | "Log in", with "Your session has ended. Log in again to go on where you were." |
| 15 | Log in as `kris` | **Overview**, the page where you were |

The history has its first value about two minutes after the restart. Sections 7 and 8 do not wait for it.

## 7. The peer looks at its own feed

The leaf and the feeder each get a login for the peers' app. Each sees the numbers of its own feed and those of the whole site, but not the name of the other. A login that asks for another peer is refused:

```sh
hub peer user add leaf.example leaf-admin --password-file leaf-admin.password
hub peer user add feeder.example feeder-admin --password-file feeder-admin.password
cat >own.py <<'EOF'
import json, sys
body, status = sys.stdin.read().rsplit("\n", 1)
if status != "200": sys.exit(print(status, body.strip()))
answer = json.loads(body); feed = answer["peer"]
out, come = feed["outbound"], feed["inbound"]
state = lambda direction: "no agreement" if direction is None else "paused" if direction["paused"] else "on"
print(status, "from the site to you:", state(out) + (f", {out['waiting']['now']} waiting, {out['connections']['now']} connections" if out else ""))
print("  from you to the site:", state(come))
print("  the whole site:", ", ".join(answer["site"]))
print("  names another peer:", any(name in body for name in sys.argv[1:]))
EOF
own() { local login=$1 peer=$2; printf 'user = "%s:%s"\n' $login $(cat $login.password) | curl -sS -K - -w '\n%{http_code}' "$SITE/peers/api/v1/$peer/statistics?period=hour"; }
own leaf-admin leaf.example | python3 own.py feeder
own feeder-admin feeder.example | python3 own.py leaf
own leaf-admin feeder.example | python3 own.py
```

```text
leaf.example
feeder.example
200 from the site to you: on, 300 waiting, 0 connections
  from you to the site: no agreement
  the whole site: accepted, acceptedBytes, refused, rejected, deferred, replyTime
  names another peer: False
200 from the site to you: no agreement
  from you to the site: on
  the whole site: accepted, acceptedBytes, refused, rejected, deferred, replyTime
  names another peer: False
403 Forbidden
```

Pause the feed. The leaf sees that too:

```sh
hub peer pause leaf.example outbound
own leaf-admin leaf.example | python3 own.py feeder
hub peer resume leaf.example outbound
```

```text
leaf.example
200 from the site to you: paused, 300 waiting, 0 connections
  from you to the site: no agreement
  the whole site: accepted, acceptedBytes, refused, rejected, deferred, replyTime
  names another peer: False
leaf.example
```

In the browser:

```sh
echo $SITE/peers/; cat leaf-admin.password feeder-admin.password
```

| | Do | See |
|---|---|---|
| 16 | Open the address. Sign in with the peer name `leaf.example`, the username `leaf-admin` and the first password | The subscription, `demo.*` |
| 17 | Choose **Statistics**, then **Hour** | **Your feed**: "On" from the site to you, "No agreement" from you to the site, 300 articles that wait, 0 connections, and charts. **The whole site**: "These are not your numbers, but those of all peers that send articles to the site." |
| 18 | Sign out. Sign in as `feeder.example`, `feeder-admin`, with the second password, and choose **Statistics** | "No agreement" from the site to you, "On" from you to the site, and "The site has no agreement to send you articles. With one, you would see here …" |

## 8. Who changed what

The journal has every change, the latest first. Showing something is no change, so the logins and `admin list` are not there:

```sh
hub admin log --limit 6
echo '- about guest'; hub admin log --about guest
echo '- settings of the web'; hub admin log --action config.set --about web.admin
echo '- by kris in the browser'; hub admin log --by kris
```

```text
2026-12-30T12:56:37Z	command	peer.resume	leaf.example	direction=outbound	done
2026-12-30T12:56:37Z	command	peer.pause	leaf.example	direction=outbound	done
2026-12-30T12:56:36Z	command	peer.user.add	feeder.example	username=feeder-admin	done
2026-12-30T12:56:36Z	command	peer.user.add	leaf.example	username=leaf-admin	done
2026-12-30T12:54:25Z	command	group.unknown.create	demo.recipes	-	done
2026-12-30T12:54:13Z	command	peer.subscription.request	leaf.example	patterns=demo.*	done
- about guest
2026-12-30T12:54:12Z	command	admin.add	guest	access=read-only	done
2026-12-30T12:54:12Z	command	admin.remove	guest	-	done
2026-12-30T12:54:12Z	command	admin.rotate	guest	-	done
2026-12-30T12:54:12Z	command	admin.enable	guest	-	done
2026-12-30T12:54:11Z	command	admin.disable	guest	-	done
2026-12-30T12:54:11Z	command	admin.access	guest	access=read-only	done
2026-12-30T12:54:11Z	command	admin.access	guest	access=full	done
2026-12-30T12:53:39Z	command	admin.add	guest	access=read-only	done
- settings of the web
2026-12-30T12:53:39Z	command	config.set	web.admin	value=true	done
- by kris in the browser
no entries
```

A change that fails is entered too. `guest` may not see the journal. The last lines count the nine passwords in the journal and in the log: each is there 0 times.

```sh
hub group remove demo.nowhere
hub admin log --limit 1
call kris '/journal?limit=1'; call guest '/journal?limit=1'
hub admin log --limit 1000 --output json >journal.json
for file in *.password; do grep -c -f $file journal.json hub.log; done | sort | uniq -c
```

```text
gonn: group "demo.nowhere" is not carried
2026-12-30T12:56:37Z	command	group.remove	demo.nowhere	-	failed: group "demo.nowhere" is not carried
200 command group.remove demo.nowhere
403 read_only: Your account can only see the statistics.
   9 hub.log:0
   9 journal.json:0
```

| | Do | See |
|---|---|---|
| 19 | In the window of `kris`, choose **Journal** | The same changes. The first is "Remove a group: demo.nowhere", marked **Failed**, with the reason |
| 20 | Type `guest` into **About** and press Enter | Only the changes of that account. The address has the filter, so it can be sent to a colleague |
| 21 | Choose **Clear filters** | All again |

## 9. The charts, and the gap of the restart

Wait until gonn has values from after the restart too. That is two or three minutes after it. The last line is about the free space:

```sh
until past 'gonn_articles_total{decision="accepted"}' | grep -q 'without: [1-9]'; do sleep 2; done
past 'gonn_articles_total{decision="accepted"}'
past 'gonn_outbound_waiting{peer="leaf.example"}'
past gonn_storage_free_bytes | tail -1 | sed 's/; .*//'
```

```text
gonn_articles_total{decision="accepted"}
  minutes with a value: 3, without: 1; lowest: 0, highest: 5.0 in a second
gonn_outbound_waiting{peer="leaf.example"}
  minutes with a value: 3, without: 1; lowest: 0, latest: 300
  minutes with a value: 3, without: 1
```

The restart is a gap, here of one minute. No value is below zero, and the highest is from before the restart: a few hundred articles in a minute are some in a second. The number depends on when in the minute they came. The queue was 300 before the restart and is 300 after it.

| | Do | See |
|---|---|---|
| 22 | Choose **Feed**, then **Hour** | "Articles by decision" has a peak of some articles in a second. Then comes a narrow grey field, the restart, and after it nothing arrives. The time before the demo is grey too. The address ends in `#/feed?period=hour` |
| 23 | Point at the first chart. Or go to it with Tab and press the arrow keys | The values of one moment |
| 24 | Choose **Table** in a chart | The same values as numbers, with a row for each minute that has some |
| 25 | Choose the name behind **Metric** below a chart | The reference of the metrics, in a new tab |
| 26 | Choose **Peers**, then **Hour** | "Queues" goes up to 300 and stays there. The table has 300 for `leaf.example` under **Waiting now** |
| 27 | Choose `leaf.example` | Still **Hour**. "Articles that wait for it" with 300, and "Its answers" at zero. The answers to the first 200 articles are missing: a new peer has its first values two minutes after it was made |
| 28 | Choose **Storage**, **Readers** and **Searches** | Charts of the disk, of posts and web readers, and of searches, for the last day. Most are at zero here |
| 29 | Press the back button of the browser | Each step goes back one page |

## 10. After an hour: the warning

**This block takes the rest of an hour, and can be left out.** gonn warns once a peer has taken nothing for about an hour while articles wait. It is enough if gonn knows nine tenths of that time. If you skip it, go on with section 11.

```sh
# takes an hour
until call guest /attention | grep -q 'Nothing could be delivered'; do sleep 10; done
echo "$(( ($(date +%s) - STOPPED) / 60 )) minutes after the stop"
call guest /attention
```

```text
56 minutes after the stop
warning: Nothing could be delivered to leaf.example for an hour, and 300 articles wait. The peer is down, refuses the connection, or is too slow.
```

| | Do | See |
|---|---|---|
| 30 | Choose **Overview**, and log in again if an hour without use has ended your session | "1 warning", with the text above. **What to do** leads to "A downstream does not receive articles" in the handbook, and the other link to the page of `leaf.example` |

## 11. The peer comes back

Start the leaf. The hub tries again every two seconds, and delivers what waited. The leaf counts from its start, so it says 300:

```sh
start leaf
until call guest /overview | grep -q '^leaf.example.* 0 waiting'; do sleep 0.5; done
leaf stats | grep -E '^articles accepted:'
sleep 6; call guest /attention
```

```text
articles accepted: 300
nothing needs attention
```

Two minutes later at most, its 300 answers are in the history, as about 5 in a second for one minute:

```sh
answers='gonn_outbound_replies_total{peer="leaf.example",result="accepted"}'
until past "$answers" | grep -q 'highest: [1-9]'; do sleep 2; done; past "$answers" | tail -1 | sed 's/.*highest/highest/'
```

```text
highest: 5.0 in a second
```

| | Do | See |
|---|---|---|
| 31 | Look at **Overview** | "All is well", and 0 waiting for `leaf.example`. On its page, with **Hour**, the queue falls to 0 and "Its answers" has a peak |
| 32 | Choose **Log out** | "Log in". The back button does not bring the page back |

Switch the interface off. Its paths are gone, its sessions have ended, and the welcome page no longer has it. The accounts stay:

```sh
hub config set web.admin false
curl -sS -o /dev/null -w '/admin/: %{http_code}\n' $SITE/admin/
call guest /session
welcome | head -3
hub admin list
```

```text
updated web.admin
/admin/: 404
404 404 page not found
Web interfaces
  /readers/ Read news
  /peers/ Manage your news feed
guest	enabled	read-only
kris	enabled	full
```

## Cleanup

```sh
stop leaf; stop hub
cd "$REPO" && rm -r "$DEMO"
unset CURL_CA_BUNDLE NNTP GONN_LOGIN_LOCKOUT_AFTER GONN_LOGIN_LOCKOUT GONN_LOGIN_MAX_DELAY GONN_CONTROLS_GPG
```

The guide can then be run again from the start. If a run was broken off, end its gonns with `kill $(cat "$DEMO"/*.pid)` first.

## Not covered here

- **For the operator to look at:** the steps in Firefox and Safari, on a phone, in the dark, and with a screen reader. Whether the pages are pleasant to use and say what one wants to know is for a person to judge. A run on Linux is also open; the commands are meant for both systems.
- The other warnings of the list, such as a full disk, a certificate that ends, or slow syncs. Tests have each on both sides of its limit.
- Charts of a week and of 90 days with values. They need that much past.
- The end of a session after an hour without use or after 12 hours, `gonn reload` after an edit of `admins.yaml`, and the page after an upgrade of gonn. Tests have these.
- A reverse proxy before gonn that limits `/admin/` to some addresses, and fail2ban. Chapters 20 and 15 of the handbook have both.
