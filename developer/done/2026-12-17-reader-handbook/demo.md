# Demo: a handbook for readers

Run on 2026-12-18 on macOS from `epic/reader-handbook`. Every block was run in order in one shell, once in Bash and once in zsh, and the output shown is what Bash printed; zsh printed the same but for the Message-ID and the time. The steps in the browser are marked; what was seen there, and how, is in the reports of [T-03](reports/T-03.md), [T-05](reports/T-05.md) and [T-06](reports/T-06.md).

One gonn runs in a scratch directory, on loopback only, with the reader service and the web interface. The stories are in [`user-stories.md`](user-stories.md).

## Setup

You need Go, `curl`, Python 3.9 or newer, and two free ports.

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-reader-demo              # scratch directory; removed at the end
PORT=23661                              # a free port for the web interface
NNTP=23662                              # a free port for readers' programs
```

Build gonn, and make a site with one reader, `alice`:

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -mod=vendor -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
export GONN_SITE="$DEMO/site"
./gonn init >/dev/null
sed -i.bak -e '/^transit:/,/^reader:/s/enabled: true/enabled: false/' site/site.yaml
./gonn serve >ready 2>serve.log & GONN=$!
until grep -q ready ready; do sleep 0.1; done
./gonn config set path-identity news.example.net >/dev/null
./gonn config set reader.implicit-tls 127.0.0.1:$NNTP >/dev/null
./gonn config set reader.enabled true >/dev/null
./gonn config set web.address 127.0.0.1:$PORT >/dev/null
./gonn config set web.readers true >/dev/null
./gonn config set web.enabled true >/dev/null
for group in comp.lang.go local.test; do ./gonn group add $group; done >/dev/null
echo demo-password >password && chmod 600 password
./gonn reader add alice --groups 'comp.*,local.*' --password-file password >/dev/null
WEB=https://localhost:$PORT
CA=site/tls/cert.pem
```

## 1. The handbook on the site (US-06)

The start page lists it, and the handouts that it replaces are gone:

```sh
curl -s --cacert $CA $WEB/ | sed -n 's/.*<a href="\([^"]*\)">\(.*\)<.*/\1 \2/p'
for page in reader/ reader/01-what-news-is reader/02-reading-with-a-program reader/03-writing reader/browser/ reader/browser/11-keys \
    operator/handouts/readers/getting-started operator/handouts/readers/posting operator/handouts/readers/cancel-and-supersede; do
  curl -s --cacert $CA -o /dev/null -w "%{http_code} /handbooks/$page\n" $WEB/handbooks/$page
done
```

```text
/readers/ Read news
/peers/ Manage your news feed
/handbooks/operator/ Operators&#39; handbook
/handbooks/peer/ Handbook for peers
/handbooks/reader/ Handbook for readers
200 /handbooks/reader/
200 /handbooks/reader/01-what-news-is
200 /handbooks/reader/02-reading-with-a-program
200 /handbooks/reader/03-writing
200 /handbooks/reader/browser/
200 /handbooks/reader/browser/11-keys
200 /handbooks/operator/handouts/readers/getting-started
404 /handbooks/operator/handouts/readers/posting
404 /handbooks/operator/handouts/readers/cancel-and-supersede
```

## 2. From the app (US-03, US-04, US-06, in the browser)

The app that the site serves has the link:

```sh
APP=$(curl -s --cacert $CA $WEB/readers/v1/ | sed -n 's/.*src="\([^"]*\.js\)".*/\1/p')
curl -s --cacert $CA $WEB$APP | grep -o '/handbooks/reader/\|More in the handbook for readers\|(opens in a new tab)' | sort -u
```

```text
(opens in a new tab)
/handbooks/reader/
More in the handbook for readers
```

In the browser:

1. Open `https://localhost:23661/readers/`, accept the certificate, and log in as `alice` with `demo-password`.
2. Choose `local.test` and `comp.lang.go`, and open `local.test`.
3. Press `?`, or choose **Keys**. Above the keys is **More in the handbook for readers**. Follow it: the handbook opens in a new tab.
4. Press `Shift`+`W`, and write half a post. Press **Keys** and follow the link again. Close the handbook, or go back: the text is still there.
5. Back in the group, with more than one page of threads, press Space for the second page, and follow the link from `?`. If the browser opened it in the same tab, go back: you are on the second page.
6. Make the window narrow, like a phone. The same link is under **More**.
7. Under the handbook's chapter [Keys](../../../docs/reader/browser/11-keys.md), try some keys of the screen you are on. `make web-test` compares that page with the app.

Steps 1 to 4 and 6 were run on this site, with the same commands on other ports, in the browser of the epic. It opened the link in the same tab, and Back loaded the app anew. At first only the group, what was selected, and the half-written post came back; the page of the menu and the article being read did not. Since the review they do. Step 5 needs more threads than this site has; it was tried on the test site of [T-06](reports/T-06.md#after-the-review), on page 3 of a menu and in the middle of reading.

**Please have somebody who does not know news read [What news is](../../../docs/reader/01-what-news-is.md)**, and then read and post with the browser or a program. US-01 asks for it.

## 3. From a handout (US-07)

The epic has a filled-in handout [for a site with the web interface](handouts/with-web.md), and [one for a site without](handouts/without-web.md). Every link of the first is on the site; every link of the second is a file of the branch `main`, which `TestPublished` checks for the empty handout too:

```sh
for handout in with-web without-web; do
  grep -o 'https://[^>)` ]*' "$REPO/developer/done/2026-12-17-reader-handbook/handouts/$handout.md" | while read -r link; do
    case $link in
      https://news.example.net:8443/*) page=${link#https://news.example.net:8443}
        curl -sL --cacert $CA -o /dev/null -w "%{http_code} $link\n" "$WEB$page" ;;
      https://github.com/isotopp/gonn/blob/main/*) file=${link#https://github.com/isotopp/gonn/blob/main/}
        test -f "$REPO/$file" && echo "in main $link" ;;
    esac
  done
done
```

```text
200 https://news.example.net:8443/readers/
200 https://news.example.net:8443/handbooks/reader/01-what-news-is
200 https://news.example.net:8443/handbooks/reader/02-reading-with-a-program
200 https://news.example.net:8443/handbooks/reader/03-writing
200 https://news.example.net:8443/handbooks/reader/browser/
in main https://github.com/isotopp/gonn/blob/main/docs/reader/01-what-news-is.md
in main https://github.com/isotopp/gonn/blob/main/docs/reader/02-reading-with-a-program.md
in main https://github.com/isotopp/gonn/blob/main/docs/reader/03-writing.md
```

The address of the newsreader answers with a redirect to its version; `curl -L` follows it.

## 4. What a post shows (US-05)

Post as `alice` with a small program over TLS, and look at what the site added:

```sh
cat >post.py <<'PY'
import socket, ssl, sys
port, user, password = int(sys.argv[1]), sys.argv[2], open(sys.argv[3]).read().strip()
context = ssl.create_default_context(cafile="site/tls/cert.pem")
connection = context.wrap_socket(socket.create_connection(("localhost", port)), server_hostname="localhost")
stream = connection.makefile("rwb")
def say(*lines):
    for line in lines:
        stream.write(line.encode() + b"\r\n")
    stream.flush()
    return stream.readline().decode().rstrip()
print(stream.readline().decode().rstrip())
print(say("AUTHINFO USER " + user)); print(say("AUTHINFO PASS " + password))
print(say("POST"))
print(say("From: Alice <alice@example.net>", "Newsgroups: local.test", "Subject: Hello", "", "A first post.", "."))
print(say("GROUP local.test"))
print(say("HEAD 1"))
for line in iter(lambda: stream.readline().decode().rstrip(), "."):
    print(line)
say("QUIT")
PY
python3 post.py $NNTP alice password | sed 's/[A-Za-z0-9+\/]\{43\}=/…/'
```

```text
201 gonn reader ready
381 Password required
281 Authentication accepted
340 Send article
240 Article received <34nsccx2lu5zyj4twfwx4fqlji@news.example.net>
211 1 1 1 local.test
221 1 <34nsccx2lu5zyj4twfwx4fqlji@news.example.net> Headers follow
From: Alice <alice@example.net>
Newsgroups: local.test
Subject: Hello
Message-ID: <34nsccx2lu5zyj4twfwx4fqlji@news.example.net>
Date: Fri, 18 Dec 2026 05:05:56 +0000
Path: news.example.net!.POSTED.127.0.0.1!not-for-mail
Injection-Info: news.example.net; posting-host="127.0.0.1"
Injection-Date: Fri, 18 Dec 2026 05:05:56 +0000
Cancel-Lock: sha256:…
Xref: news.example.net local.test:1
```

These are the headers that [What a post shows](../../../docs/reader/03-writing.md#what-a-post-shows) lists: `Path` and `Injection-Info` with the internet address, `Injection-Date`, `Cancel-Lock`, and a `Message-ID` with the site's name. `mail-complaints-to` is missing because this site has no `mail-complaints-to`. The `Cancel-Lock` is shortened here.

## Cleanup

```sh
cd / && kill $GONN && wait $GONN; rm -rf "$DEMO"
```
