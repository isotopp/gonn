# Demo: versions, handbooks and a welcome page

Run on 2026-12-17 on macOS from `epic/web-versions-and-handbooks` at `98219cb`. Every block was run in order in one shell, once in Bash and once in zsh, and the output shown is what it printed. The times of the tests differ on each run. The steps in the browser were done in Chrome during T-06 and T-07.

One gonn runs in a scratch directory, on loopback only. The last two sections try changes to the code in a copy of the repository, so your checkout stays as it is. The stories are in [`user-stories.md`](user-stories.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `curl`.
- One free TCP port on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-web-demo                 # scratch directory; removed at the end
WEB=127.0.0.1:23643                     # a free port
```

Build gonn, make a site with the web listener and both apps on, and start it. `look` shows the status of an address and where it leads.

```sh
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE="$DEMO/site"
./gonn init >/dev/null
sed -i.bak -e '/^transit:/,/^reader:/s/enabled: true/enabled: false/' \
  -e '/^web:/,/^metrics:/{s/enabled: false/enabled: true/;s/readers: false/readers: true/;s/127.0.0.1:8443/'$WEB'/;}' site/site.yaml
./gonn serve 2>serve.log & GONN=$!
sleep 2
look() { for p; do printf '%-46s %s\n' "$p" "$(curl -sk --path-as-is -o /dev/null -w '%{http_code} %{redirect_url}' "https://$WEB$p")"; done; }
```

```text
gonn ready
```

## 1. The welcome page (US-06)

Open `https://127.0.0.1:23643/` in a browser and accept the certificate. The page offers **Read news**, **Manage your news feed** and **Operators' handbook**, and says who each is for and whether it needs a login. Then look at the links while you switch the apps off, one after the other:

```sh
links() { curl -sk "https://$WEB/" | sed -n 's/.*<a href="\([^"]*\)".*/\1/p' | tr '\n' ' '; echo; }
links
./gonn config set web.readers false; links
./gonn config set web.peers false; links
./gonn config set web.readers true; ./gonn config set web.peers true; links
```

```text
/ /readers/ /peers/ /handbooks/operator/
updated web.readers
/ /peers/ /handbooks/operator/
updated web.peers
/ /handbooks/operator/
updated web.readers
updated web.peers
/ /readers/ /peers/ /handbooks/operator/
```

The first `/` is the link in the head of the page. The handbook is always there.

## 2. Apps with a version (US-02)

```sh
look /peers/ /peers/v1/ /readers/ /readers/v1/ /peers/v2/
curl -skI "https://$WEB/peers/" | grep -i '^cache-control'
```

```text
/peers/                                        307 https://127.0.0.1:23643/peers/v1/
/peers/v1/                                     200
/readers/                                      307 https://127.0.0.1:23643/readers/v1/
/readers/v1/                                   200
/peers/v2/                                     404
cache-control: no-cache
```

`/peers/` leads to the current version, and `no-cache` makes browsers ask again each time. The JSON interfaces have not moved: without a login they answer `401`, not `404`.

```sh
look /peers/api/v1/upstream/subscription /readers/api/v1/groups
```

```text
/peers/api/v1/upstream/subscription            401
/readers/api/v1/groups                         401
```

## 3. The handbook without a login (US-03, US-05)

Open `https://127.0.0.1:23643/handbooks/`, choose the operators' handbook, and read a chapter. Try a link to another page, a narrow window, and dark mode. Chapter 1 has the diagram. Then the paths that must not work:

```sh
look /handbooks/ /handbooks/operator/ /handbooks/operator/handbook/05-configuration \
  /handbooks/reader/ /handbooks/../site.yaml /handbooks/operator/%2e%2e/%2e%2e/site.yaml /handbooks/operator/embed.go
```

```text
/handbooks/                                    200
/handbooks/operator/                           200
/handbooks/operator/handbook/05-configuration  200
/handbooks/reader/                             404
/handbooks/../site.yaml                        404
/handbooks/operator/%2e%2e/%2e%2e/site.yaml    404
/handbooks/operator/embed.go                   404
```

`/handbooks/reader/` is where a handbook for readers will be. The program contains the handbooks, so no file of the site can be reached through them.

## 4. `make check` refuses a break of `v1` (US-01)

Rename a field that clients use, in a copy of the repository, and run the test that is part of `make check`:

```sh
git -C "$REPO" worktree add -q --detach "$DEMO/copy" && cd "$DEMO/copy"
sed -i.bak 's/json:"subscribed"/json:"isSubscribed"/' internal/readerapi/groups.go
go test -tags gonnnosync -run TestTheCodeKeepsTheRecord ./internal/readerapi 2>&1 | cut -c1-200 | head -12
mv internal/readerapi/groups.go.bak internal/readerapi/groups.go
```

```text
--- FAIL: TestTheCodeKeepsTheRecord (0.23s)
    record_test.go:101: breaks the version: gone: GET /readers/api/v1/groups | answer with all=1.groups[].subscribed: true or false
        	Authors of clients rely on this. By ADR 0001 (versions of interfaces and apps; see AGENTS.md) the change needs a new version of the interface, and the operator's approval before it is built.
    record_test.go:101: not recorded: GET /readers/api/v1/groups | answer with all=1.groups[].isSubscribed: true or false
        	An addition keeps the version, but is a promise from now on. If it is meant, describe it in the reference page and add to internal/apirecord/readers-v1.txt
        	  answer with all=1.groups[].isSubscribed: true or false
        	below GET /readers/api/v1/groups
FAIL
FAIL	gonn/internal/readerapi	0.429s
FAIL
```

## 5. `make check` finds a secret in the pages (US-04)

```sh
cp docs/README.md README.bak
printf '%s\n' '-----BEGIN PRIVATE KEY-----' 'Our server is news.mycompany.me.' >>docs/README.md
go test -tags gonnnosync -run TestDocs ./internal/publicdocs 2>&1 | head -6
mv README.bak docs/README.md
go test -tags gonnnosync -run TestDocs ./internal/publicdocs | cut -f1,2
```

```text
--- FAIL: TestDocsHaveNothingThatMustNotBePublic (0.06s)
    docs_test.go:44: docs/README.md:105: private key
    docs_test.go:44: docs/README.md:106: host name news.mycompany.me
FAIL
FAIL	gonn/internal/publicdocs	0.112s
FAIL
ok  	gonn/internal/publicdocs
```

## Cleanup

```sh
kill $GONN; cd "$REPO"
git worktree remove --force "$DEMO/copy"
rm -rf "$DEMO"; unset GONN_SITE
```

## For you to look at

Safari, a screen reader and a real phone. They were not at hand, and Firefox was only tried in light mode.
