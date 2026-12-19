# Demo: a handbook for peers

Run on 2026-12-17 on macOS from `epic/peer-handbook`. Every block was run in order in one shell, once in Bash and once in zsh, and the output shown is what it printed. The steps in the browser are marked; what was seen there, and how, is in the reports of [T-02](reports/T-02.md) and [T-05](reports/T-05.md).

One gonn runs in a scratch directory, on loopback only. The stories are in [`user-stories.md`](user-stories.md).

## Setup

You need Go, `curl`, Python 3.9 or newer, and a free port.

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-peer-demo                # scratch directory; removed at the end
PORT=23653                              # a free port
```

Build gonn, and make a site that feeds one peer:

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -mod=vendor -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE="$DEMO/site"
./gonn init >/dev/null
sed -i.bak -e '/^transit:/,/^reader:/s/enabled: true/enabled: false/' \
  -e '/^web:/,/^metrics:/{s/enabled: false/enabled: true/;s/127.0.0.1:8443/127.0.0.1:'$PORT'/;}' site/site.yaml
./gonn serve >ready 2>serve.log & GONN=$!
until grep -q ready ready; do sleep 0.1; done
for group in comp.lang.c comp.lang.go comp.lang.python comp.binaries.misc sci.math sci.physics; do ./gonn group add $group; done >/dev/null
echo demo-password >password && chmod 600 password
PEER=downstream.example.com
./gonn peer outbound set $PEER 127.0.0.1:1 demo --password-file password >/dev/null
./gonn peer subscription limit $PEER 'comp.*,sci.*,!comp.binaries.*' >/dev/null
./gonn peer subscription request $PEER 'comp.lang.*' >/dev/null
./gonn peer user add $PEER downstream-admin --password-file password >/dev/null
WEB=https://localhost:$PORT
CA=site/tls/cert.pem
```

## 1. Two handbooks side by side (US-01)

```sh
curl -s --cacert $CA $WEB/ | sed -n 's/.*<a href="\([^"]*\)">\(.*\)<.*/\1 \2/p'
for page in operator/ peer/ peer/client/ peer/examples/gonn-feed.py operator/peer/; do
  curl -s --cacert $CA -o /dev/null -w "%{http_code} %{content_type} /handbooks/$page\n" $WEB/handbooks/$page
done
```

```text
/peers/ Manage your news feed
/handbooks/operator/ Operators&#39; handbook
/handbooks/peer/ Handbook for peers
200 text/html; charset=utf-8 /handbooks/operator/
200 text/html; charset=utf-8 /handbooks/peer/
200 text/html; charset=utf-8 /handbooks/peer/client/
200 text/plain; charset=utf-8 /handbooks/peer/examples/gonn-feed.py
404 text/plain; charset=utf-8 /handbooks/operator/peer/
```

Nothing of the peers' handbook is below the operators'.

## 2. The app and its help (US-02 to US-04, in the browser)

1. Open `https://localhost:23653/peers/` and accept the certificate.
2. Choose **Help**. It opens the handbook in a new tab.
3. Sign in as peer `downstream.example.com`, user `downstream-admin`, password `demo-password`.
4. Type half a change into **Requested groups**, and choose **Help** again. **Look whether your text is still there** when you come back: the browser of the epic opened links of this kind in the same tab, so nobody has seen this step work yet.
5. Follow [Using the app](../../../docs/peer/03-using-the-app.md) to add `sci.math`.

**Please have somebody who does not know gonn read these pages,** and change the feed with nothing else. US-02 asks for it.

## 3. The example program (US-05, US-06, US-09)

Fetch it from the site, and give it a login:

```sh
curl -s --cacert $CA -O $WEB/handbooks/peer/examples/gonn-feed.py
(umask 077; echo "machine localhost login downstream-admin password demo-password" >login.netrc)
cat >feeds.ini <<EOF
[demo]
address = $WEB/peers/api/v1/$PEER/subscription
login = login.netrc
ca = $CA
request = wanted.txt
state = .
EOF
feed() { python3 gonn-feed.py feeds.ini "$@"; }
./gonn peer subscription request $PEER 'comp.lang.*' >/dev/null
feed show
```

```text
demo
  limit:   comp.*,sci.*,!comp.binaries.*
  request: comp.lang.*
    comp.lang.c
    comp.lang.go
    comp.lang.python
```

Two programs save at the same time, and both changes are in the result:

```sh
(feed add sci.math & feed add sci.physics & wait) >/dev/null
feed show --request | tr ',' '\n' | sort
```

```text
comp.lang.*
sci.math
sci.physics
```

## 4. Unattended (US-07)

The second `apply` has nothing to do. `watch` tells what the operator changed:

```sh
printf '# ours\ncomp.lang.*\n!comp.lang.c\n' >wanted.txt
feed apply; echo "status $?"
feed apply; echo "status $?"
feed watch; echo "status $?"
./gonn peer subscription limit $PEER 'comp.*' >/dev/null; ./gonn group add comp.lang.rust >/dev/null
feed watch; echo "status $?"
```

```text
demo: saved comp.lang.*,!comp.lang.c
status 3
status 0
status 0
demo: the limit was comp.*,sci.*,!comp.binaries.* and is comp.*
demo: new group comp.lang.rust
status 3
```

## 5. Errors (US-08, US-10)

An invalid pattern, and then a wrong password, which the server sees once:

```sh
feed set 'comp*'; echo "status $?"
sed -i.bak 's/demo-password/wrong/' login.netrc
feed show; echo "status $?"
grep -c 'login failed' serve.log
```

```text
demo: 400 requested groups: invalid group pattern "comp*"
status 2
demo: 401 Authentication required
status 4
1
```

Twenty failures lock the address out. The waits after the first five make this last more than five minutes, so start gonn again with a higher number:

```sh
kill $GONN; wait $GONN
GONN_LOGIN_DELAY_AFTER=100 ./gonn serve >ready 2>>serve.log & GONN=$!
until grep -q ready ready; do sleep 0.1; done
for i in $(seq 20); do curl -s -o /dev/null --cacert $CA -u x:y $WEB/peers/api/v1/$PEER/subscription; done
feed show; echo "status $?"
```

```text
demo: 429 Too many failed logins: try again in 900 seconds
status 5
```

**In the browser,** sign in now, with the right password. The app says that your address is locked out for at most 15 minutes.

## 6. The tests

```sh
cd "$REPO"
go test -mod=vendor ./docs ./internal/handbooks | sed 's/\t[0-9.(].*//'
go test -mod=vendor ./tests -run TestPeerExampleProgram | sed 's/\t[0-9.(].*//'
```

```text
ok  	gonn/docs
ok  	gonn/internal/handbooks
ok  	gonn/tests
```

## Cleanup

```sh
kill $GONN; wait $GONN
cd /tmp && rm -rf "$DEMO"
```
