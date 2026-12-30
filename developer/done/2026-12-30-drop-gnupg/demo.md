# Demo: control messages without GnuPG

Run on 2026-12-30 on macOS 27.2 from `work/drop-gnupg` at `f5b0045a`. A script ran the blocks in order in one shell, and the output shown is what they printed. The steps in the browser are covered by tests and were not tried by hand.

A gonn runs in a scratch directory on loopback. A small script plays the peer that sends real control messages of `de.*`. The stories are in [`user-stories.md`](user-stories.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- The TCP ports 24691 and 24692 free on loopback, and 4 GB free below `/tmp`.
- For section 4, a way to `ftp.isc.org` and `www.dana.de` over HTTPS.
- Bash. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)
D=$(mktemp -d /tmp/gonn-demo.XXXXXX)
cd "$REPO" && CGO_ENABLED=0 go build -mod=vendor -o "$D/gonn" ./cmd/gonn
gonn() { "$D/gonn" "$@" --site "$D/site"; }
gonn init > /dev/null
export GONN_NNTP_IMPLICIT_TLS=127.0.0.1:24691 GONN_NNTP_STARTTLS=127.0.0.1:24692
"$D/gonn" serve --site "$D/site" > "$D/log" 2>&1 &
SERVER=$!
for i in $(seq 50); do grep -q "gonn ready" "$D/log" && break; sleep 0.2; done
```

## 1. A new site checks signatures (US-03, US-06)

Nothing but gonn is installed. Six keys are there, two of them on.

```sh
gonn stats | grep 'control message check'
gonn group control key list | cut -f1-5
```

```text
control message check: ready
45200BD5A121EA7CEFB2956C25754D27	off	nl.*	RSA 1024	1997-01-08
55A1EAA843E0E904FBE50572003A99CC	off	at.*	RSA 1024	1997-04-10
5BB05288BF55194F667DC2AE16262825	on	de.*	RSA 1024	1996-05-18
8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7	on	comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*	RSA 4096	2021-03-14
BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B	off	us.*	DSA 1024	2008-08-29
D5F369B297573622015354E7FA423E89970EB10B	off	fr.*	RSA 4096	2020-11-20
```

## 2. A forged message (US-01)

One word of a real `newgroup` is changed. The peer gets `235` all the same, no group is made, and the counter has a bad signature.

```sh
printf 'feed-secret\n' | gonn peer inbound set upstream feed-login --password-file -
gonn config set articles.history-window 876000h
gonn group list | grep -c massenspeicher
cat > "$D/send.py" <<'PY'
import socket, ssl, sys
raw = open(sys.argv[1], "rb").read().replace(b"\n", b"\r\n")
if len(sys.argv) > 2:
    raw = raw.replace(sys.argv[2].encode(), sys.argv[3].encode())
mid = [l for l in raw.split(b"\r\n") if l.startswith(b"Message-ID: ")][0][12:]
tls = ssl._create_unverified_context().wrap_socket(socket.create_connection(("127.0.0.1", 24691)))
f = tls.makefile("rb")
f.readline()
def say(line):
    tls.sendall(line + b"\r\n")
    return f.readline().decode().strip()
say(b"AUTHINFO USER feed-login"); say(b"AUTHINFO PASS feed-secret")
say(b"IHAVE " + mid)
print(say(b"".join(b"." + l if l.startswith(b".") else l for l in raw.splitlines(True)) + b"."))
PY
python3 "$D/send.py" internal/pgpcontrol/testdata/de-newgroup.article massenspeicher massenspeichex | cut -c1-3
gonn group list | grep -c massenspeiche
gonn stats | grep 'control messages'
```

```text
upstream
updated articles.history-window
0
235
0
control messages good signature: 0
control messages key switched off: 0
control messages wrong hierarchy: 0
control messages unknown key: 0
control messages cannot be checked: 0
control messages unsigned: 0
control messages bad signature: 1
genuine control messages applied: 0
genuine control messages older than the last one applied: 0
```

## 3. The real message (US-01)

It takes effect at once.

```sh
python3 "$D/send.py" internal/pgpcontrol/testdata/de-newgroup.article | cut -c1-3
gonn group list | grep massenspeicher
```

```text
235
de.comp.hardware.massenspeicher	unmoderated	Massenspeicher.
```

## 4. Refresh the keys (US-07)

This asks the two real servers. If a hierarchy has changed its key since, the output differs. The second command names a key that nobody publishes, and changes nothing. In the browser, it is **Refresh the keys…** on the page **Control keys**.

```sh
gonn group control key refresh
gonn group control key refresh --accept 0123456789ABCDEF0123456789ABCDEF01234567 | tail -1
```

```text
45200BD5A121EA7CEFB2956C25754D27 (nl.newsgroups) for nl.*, off: unchanged
55A1EAA843E0E904FBE50572003A99CC (austrian usenet coordinator <control@usenet.backbone.at>) for at.*, off: unchanged
5BB05288BF55194F667DC2AE16262825 (de.admin.news.announce, <moderator@dana.de>) for de.*, on: unchanged
8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7 (news.announce.newgroups) for comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*, on: unchanged
BB96EB2CCFD075C8E9DEC2C21DA29D87B73CAF1B (us-control@lists.killfile.org) for us.*, off: unchanged
D5F369B297573622015354E7FA423E89970EB10B (control@usenet-fr.news.eu.org) for fr.*, off: unchanged
D5F369B297573622015354E7FA423E89970EB10B (control@usenet-fr.news.eu.org) for fr.*, off: unchanged
```

## 5. The switch (US-03)

In the browser, it is `controls.check-signatures` on the page **Settings**, which asks first.

```sh
gonn config set controls.check-signatures false
gonn stats | grep 'control message check'
gonn config set controls.check-signatures true
```

```text
updated controls.check-signatures
control message check: not ready; reason: the check of signatures is switched off
updated controls.check-signatures
```

## 6. An upgrade (US-03)

The file gets the form of v0.9.1, with the check off. The start migrates it and keeps the original.

```sh
kill $SERVER; wait $SERVER
sed -i.bak -e 's/^version: 3/version: 2/' -e 's/check-signatures: true/gpg: "off"/' "$D/site/site.yaml"
grep -A1 '^controls' "$D/site/site.yaml"
"$D/gonn" serve --site "$D/site" > "$D/log" 2>&1 &
SERVER=$!
for i in $(seq 50); do grep -q "gonn ready" "$D/log" && break; sleep 0.2; done
grep -A1 '^controls' "$D/site/site.yaml"; ls "$D/site" | grep site.yaml.v2
```

```text
controls:
  gpg: "off"
controls:
  check-signatures: false
site.yaml.v2
```

## Clean up

```sh
kill $SERVER; wait $SERVER
rm -r "$D"
```
