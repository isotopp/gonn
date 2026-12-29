# Demo: loose ends

Run on 2026-12-29 on macOS from `epic/loose-ends` at `753ef4d4`. The blocks were run in order in one Bash shell, and the output shown is what they printed. Times differ on each run.

| Scenario | Stories |
|---|---|
| 1. Refused and deferred transfers are counted | US-01 |
| 2. A pause ends with its agreement | US-02 |
| 3. The old command paths are gone | US-03 |
| 4. Look up a log message | US-04 |

US-05 is about the documents: see the [list of references](../../../docs/README.md).

## Setup

You need Go, `python3`, 3 GiB below `/tmp` and two free ports on loopback, 24563 and 24119. Paste each block into the same shell.

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-loose-ends-demo          # scratch directory; removed at the end
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE=$DEMO/site
./gonn init >/dev/null
sed -i.bak -e "s/127.0.0.1:1563/127.0.0.1:24563/" -e "s/127.0.0.1:1119/127.0.0.1:24119/" site/site.yaml
./gonn serve >serve.log 2>&1 &
until ./gonn stats >/dev/null 2>&1; do sleep 0.2; done
./gonn config set articles.max-bytes 2000 >/dev/null
./gonn group add local.test >/dev/null
echo feeder-secret | ./gonn peer inbound set up.example feeder --password-file - >/dev/null
cat >feed.py <<'EOF'
import socket, ssl, sys
from email.utils import formatdate
size, mid = int(sys.argv[1]), sys.argv[2]
ctx = ssl.create_default_context(cafile="site/tls/cert.pem")
conn = ctx.wrap_socket(socket.create_connection(("127.0.0.1", 24563)), server_hostname="localhost")
f = conn.makefile("rb")
def ask(text):
    conn.sendall(text.encode() + b"\r\n")
    return f.readline().decode().strip()
f.readline()
ask("AUTHINFO USER feeder")
reply = ask("AUTHINFO PASS " + (sys.argv[3] if len(sys.argv) > 3 else "feeder-secret"))
if not reply.startswith("281"):
    sys.exit(reply)
reply = ask("IHAVE " + mid)
if reply.startswith("335"):
    reply = ask(("Path: up.example!not-for-mail\r\nFrom: ann@example.net\r\nNewsgroups: local.test\r\nSubject: Hello\r\n"
                 "Message-ID: %s\r\nDate: %s\r\n\r\n%s\r\n.") % (mid, formatdate(), "x" * size))
print(reply)
EOF
```

## 1. Refused and deferred transfers are counted

The site takes articles of up to 2,000 bytes:

```sh
python3 feed.py 10 '<small@example.net>'
python3 feed.py 5000 '<large@example.net>'
./gonn stats | grep -E '^articles (accepted|rejected|deferred):|^offers deferred'
```

```text
235 Article transferred
437 Article rejected: article exceeds the size limit
articles accepted: 1
articles rejected: 1
articles deferred: 0
offers deferred in transfer: 0
offers deferred admission stopped: 0
offers deferred store error: 0
```

The article that is too large counts as `rejected`. The three reasons for which gonn puts an offer off have a line each.

## 2. A pause ends with its agreement

```sh
./gonn peer pause up.example inbound
python3 feed.py 10 '<paused@example.net>'
./gonn peer inbound remove up.example --yes
echo feeder-secret | ./gonn peer inbound set up.example feeder --password-file -
python3 feed.py 10 '<again@example.net>'
./gonn peer pause up.example outbound
```

```text
up.example
400 Inbound feed temporarily unavailable
up.example
up.example
235 Article transferred
gonn: peer "up.example" has no outbound agreement to pause
```

Set up again, the peer feeds at once, without `gonn peer resume`. There is no outbound agreement to pause.

## 3. The old command paths are gone

```sh
./gonn operator group list; echo "exit code $?"
./gonn user list; echo "exit code $?"
```

```text
gonn: unknown command "operator" for "gonn"
exit code 2
gonn: unknown command "user" for "gonn"

Did you mean this?
	peer

exit code 2
```

## 4. Look up a log message

```sh
python3 feed.py 10 '<x@example.net>' wrong-password
grep -o 'WARN login failed.*' serve.log
grep '^| `login failed` ' "$REPO/docs/reference/log-messages.md"
```

```text
481 Authentication rejected
WARN login failed service=transit user=feeder addr=127.0.0.1
| `login failed` | `WARN` | `service`, `user`, `addr` | A wrong name or password, or a login from an address that is locked out. With `service=transit` and a reader's name, the password may be right: the newsreader did not send [`MODE READER`](../handbook/10-readers.md#newsreaders-must-send-mode-reader). A few are normal. With many, see [chapter 17](../handbook/17-troubleshooting.md#logins-are-refused-or-slow). |
```

## Cleanup

```sh
kill %1; wait 2>/dev/null
cd / && rm -r /tmp/gonn-loose-ends-demo; unset GONN_SITE
```
