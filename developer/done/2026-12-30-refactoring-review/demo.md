# Demo: refactoring, what one can see

Run on 2026-12-30 on macOS 27.2 from `work/refactoring` at `29d1c34a`. A script ran the blocks in order in one shell, and the output shown is what they printed. The rest of the epic changes nothing that one can see: the [review](code-review.md) says how that was compared. The stories are in [`user-stories.md`](user-stories.md), US-01 and US-02.

## Prerequisites

- A checkout of `work/refactoring`, with Go, Node.js 22 or later and `python3`.
- The TCP ports 24691 and 24692 free on loopback, and 4 GB free.
- Bash. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)
D=$(mktemp -d "${TMPDIR:-/tmp}/demo.XXXX")
cd "$REPO" && CGO_ENABLED=0 go build -mod=vendor -o "$D/gonn" ./cmd/gonn
gonn() { "$D/gonn" "$@" --site "$D/site"; }
gonn init > /dev/null
export GONN_NNTP_IMPLICIT_TLS=127.0.0.1:24691 GONN_NNTP_STARTTLS=127.0.0.1:24692
"$D/gonn" serve --site "$D/site" > "$D/log" 2>&1 &
SERVER=$!
for i in $(seq 50); do grep -q "gonn ready" "$D/log" && break; sleep 0.2; done
gonn group add local.test > /dev/null
printf 'feed-secret\n' | gonn peer inbound set upstream feed-login --password-file - > /dev/null
```

## 1. Hidden characters in the terminal (US-02)

A sender turns the reading direction round, so that a name looks like another. A rule finds the article.

```sh
gonn spam rule add casino --field subject --pattern casino --action report > /dev/null
cat > "$D/post.py" <<'PY'
import email.utils, socket, ssl
s = ssl._create_unverified_context().wrap_socket(socket.create_connection(("127.0.0.1", 24691)))
f = s.makefile("rb"); f.readline()
def say(text):
    s.sendall(text.encode()); return f.readline().decode().strip()
say("AUTHINFO USER feed-login\r\n"); say("AUTHINFO PASS feed-secret\r\n")
say("IHAVE <hidden@demo.example>\r\n")
print(say(f"Path: demo!not-for-mail\r\nFrom: a@demo.example\r\nNewsgroups: local.test\r\nSubject: \u202eonisac\u202c casino\r\n"
          f"Date: {email.utils.formatdate()}\r\nMessage-ID: <hidden@demo.example>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPlay\u200b here\r\n.\r\n")[:3])
PY
python3 "$D/post.py"
gonn spam show '<hidden@demo.example>' | grep -E 'Subject|Play'
```

```text
235
Subject: [U+202E]onisac[U+202C] casino
Play[U+200B] here
```

## 2. Addresses in the newsreader (US-01)

```sh
(cd web && npm ci > /dev/null 2>&1 && npx vitest run write settings 2>&1 | grep -E '^ +Tests')
grep -o '"joe@intranet"' internal/readerapi/testdata/rules/addresses.json
```

```text
      Tests  129 passed (129)
"joe@intranet"
```

## 3. An old list in groups.yaml

gonn refuses the file, says why, and leaves it alone.

```sh
printf 'pending: []\n' >> "$D/site/groups.yaml"
gonn reload 2>&1 | grep -o 'gonn no longer reads.*'
tail -1 "$D/site/groups.yaml"
```

```text
gonn no longer reads the control messages under pending: in this file; start gonn v0.10.0 once, which moves them to metadata.sqlite, or delete pending: and the lines under it
pending: []
```

## Clean up

```sh
kill $SERVER; wait $SERVER
rm -r "$D"
```
