# Demo: monitoring and the journal

Run on 2026-12-31 on macOS 27.2 from `work/monitoring` at `ee7fea91`. A script ran the blocks in order in one shell, and the output shown is what they printed. The stories are in [`user-stories.md`](user-stories.md).

## Prerequisites

- A checkout of `work/monitoring`, with Go, `python3` and `curl`.
- The TCP ports 24691 to 24694 free on loopback, and 4 GB free.
- Bash. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)
D=$(mktemp -d "${TMPDIR:-/tmp}/demo.XXXX")
cd "$REPO" && CGO_ENABLED=0 go build -mod=vendor -o "$D/gonn" ./cmd/gonn
gonn() { "$D/gonn" "$@" --site "$D/site"; }
gonn init > /dev/null
export GONN_NNTP_IMPLICIT_TLS=127.0.0.1:24691 GONN_NNTP_STARTTLS=127.0.0.1:24692
export GONN_READER_ENABLED=true GONN_METRICS_ENABLED=true GONN_METRICS_ADDRESS=127.0.0.1:24694
"$D/gonn" serve --site "$D/site" > "$D/log" 2>&1 &
SERVER=$!
for i in $(seq 50); do grep -q "gonn ready" "$D/log" && break; sleep 0.2; done
metric() { curl -s http://127.0.0.1:24694/metrics | grep -E "^($1)"; }
printf 'secret-of-alice\n' | gonn reader add alice --password-file - > /dev/null
```

## 1. What a change replaced, and who made it

The journal shows the old and the new value, and who used `sudo`. Of a password it says only that it changed.

```sh
gonn group add local.test --description "Tests" > /dev/null
SUDO_USER=kim gonn reader limit alice --posts 5 > /dev/null
printf 'another-secret\n' | gonn reader rotate alice --password-file - > /dev/null
gonn admin log --limit 3 | cut -f2-
```

```text
command	user.rotate	alice	new="password=changed"	done
command (kim)	user.limit	alice	posts=5 old="posts=site" new="posts=5"	done
command	group.add	local.test	moderated=false description=Tests	done
```

## 2. Logins, counted and summed up

Three wrong passwords for `alice`, and one for a name that is no account. In the journal, this name is only counted, since it can be a password that somebody typed in the wrong field.

```sh
cat > "$D/login.py" <<'PY'
import socket, ssl, sys
def login(user, password):
    s = ssl._create_unverified_context().wrap_socket(socket.create_connection(("127.0.0.1", 24691)))
    f = s.makefile("rb"); f.readline()
    for line in ("MODE READER", "AUTHINFO USER " + user, "AUTHINFO PASS " + password):
        s.sendall(line.encode() + b"\r\n"); answer = f.readline().decode().strip()
    print(user if user == "alice" else "somebody", answer[:3])
for user, password in (("alice", "x"), ("alice", "y"), ("alice", "z"), ("hunter2", "x"), ("alice", "another-secret")):
    login(user, password)
PY
python3 "$D/login.py"
metric 'gonn_logins_total.service="reader"'
sleep 61
gonn admin log --kind failed-login | cut -f2-
gonn admin log --kind failed-login | grep -c hunter2
```

```text
alice 481
alice 481
alice 481
somebody 481
alice 281
gonn_logins_total{service="reader",result="ok"} 1
gonn_logins_total{service="reader",result="failed"} 4
gonn_logins_total{service="reader",result="locked_out"} 0
gonn_logins_total{service="reader",result="busy"} 0
-	login.failed	alice	unknown-names=1 service=reader address=127.0.0.1 count=4 until=2026-12-31T00:08:05Z	failed: wrong name or password
0
```

## 3. Why a peer gets nothing

Nobody listens at the address of this peer.

```sh
printf 'feed-secret\n' | gonn peer inbound set upstream feed-login --password-file - > /dev/null
printf 'feed-secret\n' | gonn peer outbound set down 127.0.0.1:24699 down-login --password-file - > /dev/null
gonn peer subscription limit down 'local.*' > /dev/null
gonn peer subscription request down 'local.*' > /dev/null
cat > "$D/post.py" <<'PY'
import email.utils, socket, ssl
s = ssl._create_unverified_context().wrap_socket(socket.create_connection(("127.0.0.1", 24691)))
f = s.makefile("rb"); f.readline()
def say(text):
    s.sendall(text.encode()); return f.readline().decode().strip()
say("AUTHINFO USER feed-login\r\n"); say("AUTHINFO PASS feed-secret\r\n"); say("IHAVE <one@demo.example>\r\n")
print(say(f"Path: demo!not-for-mail\r\nFrom: a@demo.example\r\nNewsgroups: local.test\r\nSubject: One\r\nDate: {email.utils.formatdate()}\r\nMessage-ID: <one@demo.example>\r\n\r\nHello\r\n.\r\n")[:3])
PY
python3 "$D/post.py"
for i in $(seq 50); do metric 'gonn_outbound_failures_total.*connect' | grep -qv ' 0$' && break; sleep 0.2; done
gonn peer status down | grep -i 'failure'
grep -o 'outbound connection failed.*step=[a-z]*' "$D/log" | head -1
```

```text
235
outbound last failure: 2026-12-31T00:09:07Z, connect: dial tcp 127.0.0.1:24699: connect: connection refused
outbound last failure state: the peer has answered no offer since
outbound connection failed peer=down address=127.0.0.1:24699 step=connect
```

## 4. What ends soon

```sh
metric 'gonn_certificate_expiry|gonn_storage_min_free' | sed 's/ [0-9.e+]*$/ N/'
gonn stats | grep -E '^(certificate ends|storage minimum)' | sed 's/: .*/: .../'
```

```text
gonn_storage_min_free_bytes N
gonn_certificate_expiry_timestamp_seconds N
storage minimum free bytes: ...
certificate ends: ...
```

## Clean up

```sh
kill $SERVER; wait $SERVER
rm -r "$D"
```
