# Demo: throttled logins, the checkgroups script and private secret files

This guide walks an operator through the security-review epic on a scratch site: failed logins that are delayed and then locked out while another address still logs in, a `checkgroups` from its arrival over a feed to the applied catalogue, a metrics token file and a TLS key that gonn refuses while group can read them, the warning for an exposed metrics listener, the management app's content security policy, and the fail2ban filter from chapter 15 of the handbook checked against the log lines.

## Revision and results

Every step was run on 2026-12-14 on an Apple M5 Max under macOS 27.2.1, with Go 1.27.5, Python 3.15.3 and curl 8.24.0, on branch `security/T-12` at `f17afd4` (`epic/security-review` at `c37bd44`, with all other tickets merged; the T-12 commits on top change only documentation). The site was built from scratch for the run, with a fresh binary, in a temporary directory. The outputs below are from that run. Paths in them are shortened to `$DEMO`; times will differ on another run.

| Step | Result |
|---|---|
| 1. Failed logins, delay and lockout | Shown: waits of 0, 0, 1, 2 and 4 s, then a lockout; the right passwords get `481` on reader and transit and `429` on management; the same reader logs in from `::1`; the lockout ends after 30 s, logged once each way |
| 2. A `checkgroups` from receipt to the catalogue | Shown: `235` over IHAVE, listed with its serial, `approve` refused, script printed, edited and run; 2 added, 1 re-moderated, the edited-out removal kept, the entry gone |
| 3. Secret files others can read | Shown: `config set`, `reload` and `serve` refuse a `0640` token file; `/metrics` gives `503` while it is readable; `serve` refuses a `0640` key |
| 4. The metrics listener off loopback | Shown: one warning for `0.0.0.0`, none for loopback |
| 5. The management app's CSP (S12) | Passed: the policy is `default-src 'self'`, the page loads one script and one stylesheet from the listener, and neither refers to anything outside it |
| 6. The fail2ban filter | The regex matched all 11 `login failed` lines with the right address, hostile names included, checked with `grep -E` and with Python's `re`. **Awaiting operator verification** with `fail2ban-regex` and a jail |

## Prerequisites

- A checkout of the repository at the integration revision, with Go to build it.
- `python3` (3.8 or later) for the small NNTP client below, `curl` 7.84 or later (for `%header{}`), and `openssl`.
- An IPv6 loopback (`::1`), and five free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell.

## Setup

Set the values for this machine once:

```sh
REPO=$HOME/GolandProjects/gonn          # the checkout
DEMO=/tmp/gonn-security-demo            # scratch directory; removed at the end
TRANSIT=127.0.0.1:23561                 # free ports: transit, reader on IPv4 and IPv6, management
READER=127.0.0.1:23562
READER6='[::1]:23563'
MANAGEMENT=127.0.0.1:23564
```

Everything else follows from them. The helpers start and stop the daemon, log in as a newsreader or a peer, offer an article as the peer, and log in to the management API:

```sh
SITE=$DEMO/site CA=$DEMO/site/tls/cert.pem GONN=$DEMO/gonn
g() { "$GONN" "$@" --site "$SITE"; }
start() {    # start gonn serve with the given settings; wait until it is ready or has exited
    ready=$(grep -c 'gonn ready' "$DEMO/gonn.log" 2>/dev/null)
    env "$@" "$GONN" serve --site "$SITE" >>"$DEMO/gonn.log" 2>&1 & echo $! >"$DEMO/gonn.pid"
    while kill -0 "$(cat "$DEMO/gonn.pid")" 2>/dev/null && [ "$(grep -c 'gonn ready' "$DEMO/gonn.log")" -le "${ready:-0}" ]; do sleep 0.1; done
}
stop() { kill "$(cat "$DEMO/gonn.pid")"; while kill -0 "$(cat "$DEMO/gonn.pid")" 2>/dev/null; do sleep 0.1; done; }
running() { kill -0 "$(cat "$DEMO/gonn.pid")" 2>/dev/null && echo "gonn serve is running" || echo "gonn serve exited"; }
login() { python3 "$DEMO/nntp.py" login "$@"; }
offer() { python3 "$DEMO/nntp.py" offer "$TRANSIT" "$CA" feeder feed-secret "$1"; }
manage() { curl -s -o /dev/null -w '%{http_code} retry-after=%header{retry-after}\n' --cacert "$CA" -u "$1" \
    "https://$MANAGEMENT/api/v1/peers/upstream/subscription"; }
```

Build the binary:

```sh
mkdir -p "$DEMO" && cd "$REPO"
git log -1 --format='%h %s'
go build -mod=vendor -o "$GONN" ./cmd/gonn
```

```text
f17afd4 improvement-plan: List make vulncheck among the manual checks
```

Write the NNTP client. `login` logs in once and times the reply, over implicit TLS or STARTTLS; `offer` sends one article with `IHAVE`:

```sh
cat >"$DEMO/nntp.py" <<'EOF'
"""A minimal NNTP client for the security demo.

  nntp.py login ADDRESS CA USER PASS [starttls]
      Connects with implicit TLS, or in plain text and then STARTTLS,
      logs in once, and prints the reply to AUTHINFO PASS and how long
      gonn took to send it.
  nntp.py offer ADDRESS CA USER PASS FILE
      Logs in and offers the article in FILE with IHAVE, and prints
      gonn's replies. FILE has LF line ends and a Message-ID header.
"""
import socket
import ssl
import sys
import time


def connect(address, ca, starttls=False):
    host, port = address.rsplit(":", 1)
    host = host.strip("[]")
    context = ssl.create_default_context(cafile=ca)
    raw = socket.create_connection((host, int(port)))
    if starttls:
        plain = raw.makefile("rb")
        greeting = plain.readline().decode().rstrip()
        if not greeting.startswith("20"):
            sys.exit(f"greeting: {greeting}")
        raw.sendall(b"STARTTLS\r\n")
        reply = plain.readline().decode().rstrip()
        if not reply.startswith("382"):
            sys.exit(f"STARTTLS: {reply}")
    conn = context.wrap_socket(raw, server_hostname=host)
    reader = conn.makefile("rb")
    if not starttls:
        greeting = reader.readline().decode().rstrip()
        if not greeting.startswith("20"):
            sys.exit(f"greeting: {greeting}")
    return conn, reader


def authinfo(conn, reader, user, password):
    conn.sendall(f"AUTHINFO USER {user}\r\n".encode())
    reply = reader.readline().decode().rstrip()
    if not reply.startswith("381"):
        sys.exit(f"AUTHINFO USER: {reply}")
    began = time.monotonic()
    conn.sendall(f"AUTHINFO PASS {password}\r\n".encode())
    reply = reader.readline().decode().rstrip()
    return reply, time.monotonic() - began


def login(address, ca, user, password, mode=""):
    conn, reader = connect(address, ca, mode == "starttls")
    reply, took = authinfo(conn, reader, user, password)
    print(f"{reply} ({took:.1f} s)")


def offer(address, ca, user, password, path):
    conn, reader = connect(address, ca)
    reply, _ = authinfo(conn, reader, user, password)
    if not reply.startswith("281"):
        sys.exit(f"AUTHINFO PASS: {reply}")
    with open(path, encoding="utf-8") as f:
        lines = f.read().rstrip("\n").split("\n")
    message_id = next(line.split(":", 1)[1].strip() for line in lines
                      if line.lower().startswith("message-id:"))
    conn.sendall(f"IHAVE {message_id}\r\n".encode())
    reply = reader.readline().decode().rstrip()
    print(reply)
    if reply.startswith("335"):
        body = "".join(("." + line if line.startswith(".") else line) + "\r\n" for line in lines)
        conn.sendall(body.encode() + b".\r\n")
        print(reader.readline().decode().rstrip())


if __name__ == "__main__":
    {"login": login, "offer": offer}[sys.argv[1]](*sys.argv[2:])
EOF
```

Create the site on the chosen ports, with the reader's STARTTLS listener on `::1`, start it with short login settings (a wait after 2 failures, at most 4 s, a lockout after 5 failures for 30 s), and configure a reader `alice`, an inbound peer `upstream` (login `feeder`) and a management login `manager` for it:

```sh
cd "$DEMO"
printf 'feed-secret\n' >feed.pass; printf 'alice-secret\n' >alice.pass; printf 'manager-secret\n' >manager.pass
chmod 600 ./*.pass
"$GONN" init --site "$SITE"
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1564/implicit-tls: $TRANSIT/" \
    -e 's/starttls: 127.0.0.1:1118/starttls: ""/' \
    -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" \
    -e "s/starttls: 127.0.0.1:1119/starttls: \"$READER6\"/" \
    -e "s/address: 127.0.0.1:8443/address: $MANAGEMENT/" "$SITE/site.yaml"
start GONN_LOGIN_DELAY_AFTER=2 GONN_LOGIN_MAX_DELAY=4s GONN_LOGIN_LOCKOUT_AFTER=5 GONN_LOGIN_LOCKOUT=30s
g operator config set path-identity demo.example.net
g operator config set reader.enabled true
g operator config set management.enabled true
g user add alice --groups '*' --password-file "$DEMO/alice.pass"
g peer inbound set upstream feeder --password-file "$DEMO/feed.pass"
g peer user add upstream manager --password-file "$DEMO/manager.pass"
head -1 "$DEMO/gonn.log"
```

**Checkpoint.** The runtime-settings line shows the login settings:

```text
updated path-identity
updated reader.enabled
updated management.enabled
upstream
upstream
2026/12/14 15:17:25 INFO runtime settings threads=18 ingest-workers=144 max-sessions=128 max-login-sessions-per-address=8 metadata-readers=18 write-batch=256 outbound-window=256 sync-interval=1s sync-bytes=67108864 spool-reserve=67108864 storage-metrics-interval=1m0s min-free=1073741824 login-window=10m0s login-delay-after=2 login-max-delay=4s login-lockout-after=5 login-lockout=30s max-pending-controls=10000 checkgroups-max-bytes=1048576 checkgroups-max-lines=20000 max-pending-checkgroups-bytes=67108864
```

## 1. Failed logins, delay and lockout

From 127.0.0.1, five wrong passwords for an unknown name, `mallory`. Then the right passwords for `alice` on the reader, for the peer on transit and for `manager` on management, all from the same address. Then `alice` from `::1`, over the reader's STARTTLS listener:

```sh
for i in 1 2 3 4 5; do login "$READER" "$CA" mallory "guess-$i"; done
login "$READER" "$CA" alice alice-secret
login "$TRANSIT" "$CA" feeder feed-secret
manage manager:manager-secret
login "$READER6" "$CA" alice alice-secret starttls
grep ' login ' "$DEMO/gonn.log"
```

**Checkpoint.** Every failure costs a password check and gets the same `481`. The third waits 1 s, the fourth 2 s, the fifth the 4 s maximum, and the fifth locks the address out. From then on 127.0.0.1 is refused on every service, at once and without a password check: `481` on NNTP, `429` with `Retry-After: 30` on management. Another address is not affected: `alice` logs in from `::1` without a wait, because she has no failures of her own. Each attempt logs a `login failed` line, the refused ones included, and the lockout logs its start:

```text
481 Authentication rejected (0.1 s)
481 Authentication rejected (0.1 s)
481 Authentication rejected (1.1 s)
481 Authentication rejected (2.1 s)
481 Authentication rejected (4.1 s)
481 Authentication rejected (0.0 s)
481 Authentication rejected (0.0 s)
429 retry-after=30
281 Authentication accepted (0.1 s)
2026/12/14 15:17:26 WARN login failed service=reader user=mallory addr=127.0.0.1
2026/12/14 15:17:26 WARN login failed service=reader user=mallory addr=127.0.0.1
2026/12/14 15:17:27 WARN login failed service=reader user=mallory addr=127.0.0.1
2026/12/14 15:17:29 WARN login failed service=reader user=mallory addr=127.0.0.1
2026/12/14 15:17:33 WARN login failed service=reader user=mallory addr=127.0.0.1
2026/12/14 15:17:33 WARN login lockout started addr=127.0.0.1 until=2026-12-14T15:18:03.908+01:00
2026/12/14 15:17:33 WARN login failed service=reader user=alice addr=127.0.0.1
2026/12/14 15:17:33 WARN login failed service=transit user=feeder addr=127.0.0.1
2026/12/14 15:17:33 WARN login failed service=management user=manager addr=127.0.0.1
```

Wait for the lockout to end, and log in from 127.0.0.1 again:

```sh
sleep 30
login "$READER" "$CA" alice alice-secret
manage manager:manager-secret
grep ' login ' "$DEMO/gonn.log" | tail -1
```

**Checkpoint.** Both logins succeed, and the end is logged once:

```text
281 Authentication accepted (0.1 s)
200 retry-after=
2026/12/14 15:18:04 INFO login lockout ended addr=127.0.0.1
```

## 2. A `checkgroups` from receipt to the catalogue

Carry a control group and four groups below `de`, then let the peer send a `checkgroups` for `de.comp` with `IHAVE`. The message lists `de.comp.lang.c` as moderated, two groups the site does not carry, a group outside the scope and an invalid name, and leaves out `de.comp.os.os2`:

```sh
for group in de.admin.news.announce de.comp.lang.c de.comp.lang.go de.comp.os.os2 de.rec.misc; do
    g operator group add "$group"
done
cat >"$DEMO/checkgroups.txt" <<'EOF'
Path: upstream.example!not-for-mail
From: de.admin <moderator@example.org>
Newsgroups: de.admin.news.announce
Subject: cmsg checkgroups de.comp #2026121401
Control: checkgroups de.comp #2026121401
Approved: moderator@example.org
Message-ID: <cg-de.comp-2026121401@example.org>
Date: Mon, 14 Dec 2026 06:00:00 +0000

de.comp.lang.c		Die Programmiersprache C. (Moderated)
de.comp.lang.go		Die Programmiersprache Go.
de.comp.os.linux	Linux.
de.comp.os.unix		Unix.
de.rec.misc		Outside the scope.
de.comp..broken		An invalid name.
EOF
offer "$DEMO/checkgroups.txt"
g operator controlmsg list
g operator controlmsg approve '<cg-de.comp-2026121401@example.org>'
```

**Checkpoint.** The article is accepted and listed under its scope and serial. `approve` refuses it and names the command to use:

```text
de.admin.news.announce
de.comp.lang.c
de.comp.lang.go
de.comp.os.os2
de.rec.misc
335 Send article
235 Article transferred
pending: 1 of at most 10000
<cg-de.comp-2026121401@example.org>	checkgroups de.comp #2026121401
gonn: a checkgroups is not approved; print its script with gonn operator controlmsg checkgroups <cg-de.comp-2026121401@example.org>, review it and run it
```

Print the script. This changes nothing; the entry stays pending:

```sh
g operator controlmsg checkgroups '<cg-de.comp-2026121401@example.org>' >"$DEMO/de.comp.sh"
g operator controlmsg list
cat "$DEMO/de.comp.sh"
```

**Checkpoint.** The script adds the two new groups, removes `de.comp.os.os2`, which the message no longer lists, and makes `de.comp.lang.c` moderated. `de.rec.misc` (outside the scope) and the invalid name are the two skipped lines:

```text
pending: 1 of at most 10000
<cg-de.comp-2026121401@example.org>	checkgroups de.comp #2026121401
set -eu
SITE=${GONN_SITE:-'$DEMO/site'}
GONN=${GONN:-'$DEMO/gonn'}

# gonn checkgroups script: brings the carried groups inside the scope in line
# with the message. Edit the change lines between <<'EOF' and EOF as needed,
# then run it with sh. The last command dismisses the pending entry.
#
# Scope: de.comp
# Serial: 2026121401
# Date: Mon, 14 Dec 2026 06:00:00 +0000
# Sender: de.admin <moderator@example.org>
# Message-ID: <cg-de.comp-2026121401@example.org>
# Skipped lines: 2 (invalid group names, repeats, or groups outside the scope)
# Changes: 2 to add, 1 to remove, 1 to re-moderate

"$GONN" operator group apply --site "$SITE" <<'EOF'
add de.comp.os.linux
add de.comp.os.unix
remove de.comp.os.os2
moderate de.comp.lang.c true
EOF
"$GONN" operator controlmsg ignore --site "$SITE" '<cg-de.comp-2026121401@example.org>'
```

Decide to keep `de.comp.os.os2`: delete its line, and run the script:

```sh
sed -i.orig '/^remove de\.comp\.os\.os2$/d' "$DEMO/de.comp.sh"
sh "$DEMO/de.comp.sh"
g operator group list
g operator controlmsg list
```

**Checkpoint.** One `group apply` applied the remaining three lines, the last command dismissed the entry, `de.comp.os.os2` and `de.rec.misc` are untouched, and nothing is pending:

```text
applied 3 changes: 2 added, 0 removed, 1 moderation set
<cg-de.comp-2026121401@example.org>
de.admin.news.announce	unmoderated
de.comp.lang.c	moderated
de.comp.lang.go	unmoderated
de.comp.os.linux	unmoderated
de.comp.os.os2	unmoderated
de.comp.os.unix	unmoderated
de.rec.misc	unmoderated
pending: 0 of at most 10000
```

## 3. Secret files others can read

Write a metrics token readable by group and try to use it, then make it private and use it, then loosen it while gonn runs:

```sh
openssl rand -hex 32 >"$SITE/metrics.token"
chmod 0640 "$SITE/metrics.token"
g operator config set metrics.token-file metrics.token
chmod 0600 "$SITE/metrics.token"
g operator config set metrics.token-file metrics.token
scrape() { curl -s -o /dev/null -w '%{http_code}\n' --cacert "$CA" \
    -H "Authorization: Bearer $(cat "$SITE/metrics.token")" "https://$MANAGEMENT/metrics"; }
scrape
chmod 0640 "$SITE/metrics.token"
scrape
g reload
```

**Checkpoint.** `config set` refuses the group-readable file and saves nothing. At `0600` it is accepted and `/metrics` answers `200`. Loosened while gonn runs, `/metrics` answers `503` and `reload` refuses:

```text
gonn: $DEMO/site/metrics.token must be a private regular file
updated metrics.token-file
200
503
gonn: $DEMO/site/metrics.token must be a private regular file
```

Restart with the token still group-readable, then with the token fixed and the TLS key group-readable, as an older site set up by the old TLS advice has it, then with both private:

```sh
stop
start
running
tail -1 "$DEMO/gonn.log"
chmod 0600 "$SITE/metrics.token"
chmod 0640 "$SITE/tls/key.pem"
start
running
tail -1 "$DEMO/gonn.log"
chmod 0600 "$SITE/tls/key.pem"
start
running
```

**Checkpoint.** `gonn serve` refuses to start for either file, and starts once both are `0600`:

```text
gonn serve exited
gonn: $DEMO/site/metrics.token must be a private regular file
gonn serve exited
gonn: $DEMO/site/tls/key.pem must be a private regular file
gonn serve is running
```

## 4. The metrics listener off loopback

Turn on the plain metrics listener on loopback, move it to every address, and back:

```sh
g operator config set metrics.address 127.0.0.1:23565
g operator config set metrics.enabled true
g operator config set metrics.address 0.0.0.0:23565
g operator config set metrics.address 127.0.0.1:23565
grep 'not on loopback' "$DEMO/gonn.log"
```

**Checkpoint.** Only the address that is not loopback logs the warning, with the address as bound:

```text
updated metrics.address
updated metrics.enabled
updated metrics.address
updated metrics.address
2026/12/14 15:18:05 WARN plain metrics listener is not on loopback; it serves peer names and traffic without authentication address=[::]:23565
```

## 5. The management app's content security policy

Fetch the subscription app's page, list every element on it that loads something, and look in each asset for references outside the listener:

```sh
curl -s -D - -o "$DEMO/index.html" --cacert "$CA" "https://$MANAGEMENT/" | grep -i '^content-security-policy'
grep -oE '<(script|link|img|iframe|style)[^>]*>|style="' "$DEMO/index.html"
for asset in $(grep -oE '/assets/[^"]+' "$DEMO/index.html"); do
    curl -s --cacert "$CA" "https://$MANAGEMENT$asset" | grep -oE 'https?://|url\(|@import|eval\(|new Function|data:' | sort | uniq -c
    echo "$asset checked"
done
```

**Checkpoint.** The policy is `default-src 'self'` with no exceptions. The page loads one script and one stylesheet, both from the listener, has no inline style attributes, and the assets contain no URL, `url(`, `@import`, `data:`, `eval(` or `new Function` (no counts are printed before each `checked` line). Reading the script shows that its only requests, apart from preloading its own module, go to `/api/v1/peers/<peer>/subscription` on the same listener. This is the S12 check: the built app needs nothing outside `'self'`.

```text
content-security-policy: default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'
<script type="module" crossorigin src="/assets/index-9kGXp8O1.js">
<link rel="stylesheet" crossorigin href="/assets/index-B6GkfrD8.css">
/assets/index-9kGXp8O1.js checked
/assets/index-B6GkfrD8.css checked
```

## 6. The fail2ban filter

Add two management logins with hostile names, one that holds `addr=` and a quote, one that forges a whole `login failed` line, and one failure from `::1`. Then write the filter from chapter 15 and check it against every `login failed` line in the log:

```sh
manage 'evil addr=192.0.2.1 "x:wrong'
manage 'a WARN login failed service=reader user=q" addr=192.0.2.9:wrong'
login "$READER6" "$CA" alice wrong starttls
cat >"$DEMO/gonn.conf" <<'EOF'
[Definition]
failregex = WARN login failed service=(?:transit|reader|management) user=(?:"(?:[^"\\]|\\.)*"|[^"\s]+) addr=<ADDR>$
datepattern = ^%%Y/%%m/%%d %%H:%%M:%%S
journalmatch = _SYSTEMD_UNIT=gonn.service
EOF
grep -c 'login failed' "$DEMO/gonn.log"
grep -oE 'WARN login failed service=(transit|reader|management) user=("([^"\\]|\\.)*"|[^"[:space:]]+) addr=[0-9A-Fa-f.:]+$' "$DEMO/gonn.log" |
    grep -oE 'addr=[0-9A-Fa-f.:]+$' | sort | uniq -c
python3 -I - "$DEMO/gonn.conf" "$DEMO/gonn.log" <<'EOF'
import collections, configparser, re, sys
conf = configparser.RawConfigParser()
conf.read(sys.argv[1])
rx = re.compile(conf.get("Definition", "failregex").replace("<ADDR>", r"(?P<addr>[0-9A-Fa-f.:]+)"))
lines = [line.rstrip("\n") for line in open(sys.argv[2]) if " login failed " in line]
found = collections.Counter(m.group("addr") for m in map(rx.search, lines) if m)
print(f"{sum(found.values())} of {len(lines)} lines match:", dict(found))
EOF
```

**Checkpoint.** All 11 failure lines match, and the address taken from each is the client's own: none of the addresses inside the hostile names (`192.0.2.1`, `192.0.2.9`) is taken. The `grep -E` form of the regex and Python's `re`, which fail2ban uses, agree:

```text
401 retry-after=
401 retry-after=
481 Authentication rejected (0.1 s)
11
  10 addr=127.0.0.1
   1 addr=::1
11 of 11 lines match: {'127.0.0.1': 10, '::1': 1}
```

**Awaiting operator verification.** `fail2ban-regex` is not installed on this machine, so the filter itself was not loaded by fail2ban. On a Linux host with fail2ban and gonn under systemd, install the filter and jail from chapter 15 of the handbook, cause a few failed logins, and run:

```sh
fail2ban-regex systemd-journal /etc/fail2ban/filter.d/gonn.conf
```

**Expected.** One match per `login failed` line, with the client's address, and no missed lines; with the jail enabled, an address is banned after `maxretry` failures within `findtime`.

## Cleanup

Stop the daemon and remove the scratch directory:

```sh
stop
rm -rf "${DEMO:?}"
```
