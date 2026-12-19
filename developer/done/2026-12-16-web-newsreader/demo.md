# Demo: the web newsreader

From an empty site to a visit, for US-02 to US-08, and then the second half, US-09 to US-15. The shell part takes a minute, each of the two visits about ten. Everything stays on loopback and in one scratch directory. [The end](#how-it-was-run) says when and how this was run.

You need a checkout of this branch, Go, `python3`, `curl`, `openssl`, and a browser on the same machine. Paste the blocks into one shell, Bash or zsh, in order.

## 1. A site with news

Run this in the checkout. It must not say that the directory exists or a port is in use:

```sh
REPO=$(git rev-parse --show-toplevel)
DEMO=/tmp/gonn-newsreader-demo
ls -d "$DEMO" 2>/dev/null
for port in 24571 24572 24573; do nc -z 127.0.0.1 $port 2>/dev/null && echo "port $port is in use"; done
```

Build gonn, make a site, and start it:

```sh
mkdir -m 700 "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
start() { : >ready; "$DEMO/gonn" serve --site "$DEMO/site" >ready 2>>serve.log & PID=$!; until grep -q ready ready; do sleep 0.1; done; }
g init >/dev/null
sed -e 's/127.0.0.1:1564/127.0.0.1:24571/' -e 's/127.0.0.1:1563/127.0.0.1:24572/' -e 's/starttls: 127.0.0.1:111[89]/starttls: ""/' \
    -e 's/127.0.0.1:8443/127.0.0.1:24573/' site/site.yaml >new.yaml && cat new.yaml >site/site.yaml
start
g config set path-identity news.demo.example
g config set reader.enabled true; g config set web.enabled true; g config set web.readers true
g config set reader.posts-per-hour 0
for group in books cooking cycling; do g group add demo.$group --description "Talk about $group"; done
for name in ada bob; do openssl rand -hex 8 >$name.password; g reader add $name --groups 'demo.*' --password-file $name.password; done
echo 'Welcome to the demo.' | g motd set
```

`ada` is the reader. `bob` posts 52 articles: 30 threads about cooking, of which every third has answers, one article that is meant to do harm, and one with a long quotation and a picture:

```sh
cat >post.py <<'EOF'
import base64, socket, ssl, struct, sys, zlib
context = ssl.create_default_context(); context.check_hostname = False; context.verify_mode = ssl.CERT_NONE
conn = context.wrap_socket(socket.create_connection(("127.0.0.1", 24572))); replies = conn.makefile("rb")
def say(text): conn.sendall(text.encode() + b"\r\n"); return replies.readline().decode().strip()
count = 0
def post(group, subject, body, answers="", author="Bob <bob@example.org>", more=""):
    global count
    count += 1
    say("POST")
    reply = say("\r\n".join([f"From: {author}", f"Newsgroups: {group}", f"Subject: {subject}", f"Message-ID: <{count}@demo.example>"]
        + ([f"References: {answers}"] if answers else []) + (more.split("\n") if more else ["Content-Type: text/plain; charset=utf-8"]) + [""] + body.split("\n") + ["."]))
    if not reply.startswith("240"): sys.exit(reply)
    return f"<{count}@demo.example>"
def picture():
    rows = b"".join(b"\0" + bytes(v for x in range(120) for v in (x * 2, y * 3, 120)) for y in range(80))
    chunk = lambda kind, data: struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return base64.encodebytes(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 120, 80, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b"")).decode().strip()
replies.readline(); say("AUTHINFO USER bob"); say("AUTHINFO PASS " + open("bob.password").read().strip())
long = "\n\n".join(f"Paragraph {n}. " + "It worked for two days, and then it was as before. " * 4 for n in range(1, 16))
for n in range(1, 31):
    first = post("demo.cooking", f"Recipe number {n}", long if n == 3 else f"This is recipe {n}.")
    if n % 3 == 0:
        second = post("demo.cooking", f"Re: Recipe number {n}", f"> This is recipe {n}.\n\nToo much salt.", first, "Cem <cem@example.org>")
        post("demo.cooking", f"Re: Recipe number {n}", "> Too much salt.\n\nNot at all.", f"{first} {second}")
post("demo.cycling", "<img src=x onerror=alert(1)>", "<script>alert(2)</script> https://bank.example@evil.example/ javascript:alert(3)")
quote = "\n".join(f"> Line {n} of what somebody wrote." for n in range(1, 21))
post("demo.cycling", "A long quotation and a picture", "--x\nContent-Type: text/plain; charset=utf-8\n\n" + quote + "\n\nI agree.\n--x\nContent-Type: image/png\nContent-Disposition: attachment; filename=\"colours.png\"\nContent-Transfer-Encoding: base64\n\n" + picture() + "\n--x--",
     more="MIME-Version: 1.0\nContent-Type: multipart/mixed; boundary=x")
print(count, "articles")
EOF
python3 post.py
```

```text
52 articles
```

## 2. The visit

Open this address. The certificate is the site's own, so the browser warns; go on for this demo. Log in as `ada` with the password that the second command shows:

```sh
echo https://127.0.0.1:24573/readers/
cat ada.password
```

| | Do | See |
|---|---|---|
| 1 | Log in | The message of the day, and the list of all groups, since there are none of your own yet (US-02) |
| 2 | Click all three groups, then **My groups** | They are in your list with 0, 50 and 2 unread articles |
| 3 | Press Space | The menu of `demo.cooking`. `demo.books` has nothing new and was passed over. Above the menu is the first of three short steps; they go on with what you do (US-15) |
| 4 | Press `b`, then `c` | "Recipe number 2" and the whole thread "Recipe number 3" are selected, and the button says what Space does next (US-03) |
| 5 | Press Space until an article shows | Each page passes by once; then "Recipe number 2", and "thread 1 of 2 · article 1 of 4" (US-04) |
| 6 | Press Space again and again | "Recipe number 3" goes on screen by screen, then the two answers (US-05) |
| 7 | Press Space after the last answer | The menu of `demo.cycling`, and "demo.cooking: 47 articles marked read" |
| 8 | Click **Undo**, or press `Ctrl`/`Cmd`+`Z` | The last article of `demo.cooking` is back, with the selection (US-06) |
| 9 | Press Space | `demo.cycling` again |
| 10 | Press `a`, `b`, Space | The first article shows its tags as text, and the link names its real host, `evil.example` |
| 11 | Press `n`, then `q`, then click **Show image** | The long quotation opens, and then the picture shows |
| 12 | Press `?` | The keys of this screen, each also a button (US-07). Close it with Esc |
| 13 | Leave the page open and go on with section 3 | |

## 3. Without a connection

Stop gonn:

```sh
kill $PID; wait $PID
```

Press Space until the group is done. The article still goes on, the list of groups says that you are done, and a line at the top says that there is no connection (US-08). Start gonn again:

```sh
start
```

Within 30 seconds the line disappears. Then gonn has everything, as a login with `curl` shows:

```sh
curl -sk -c cookie -H 'Content-Type: application/json' -o /dev/null \
    -d "{\"username\":\"ada\",\"password\":\"$(cat ada.password)\"}" https://127.0.0.1:24573/readers/api/v1/session
curl -sk -b cookie https://127.0.0.1:24573/readers/api/v1/groups |
    python3 -c 'import json, sys; [print(group["name"], group["unread"]) for group in json.load(sys.stdin)["groups"]]'
```

```text
demo.books 0
demo.cooking 0
demo.cycling 0
```

## 4. The second half

`bob` posts 600 articles to `demo.books`, and some to the other groups:

```sh
sed '/^long = /,$d' post.py >more.py
cat >>more.py <<'EOF'
count = 100
for n in range(1, 601): post("demo.books", f"Book {n}", f"This is book {n}.")
for n in range(1, 9): post("demo.cooking", f"Soup {n}", f"This is soup {n}.")
post("demo.cycling", "Answers elsewhere", "Please answer in demo.cooking.", more="Followup-To: demo.cooking")
print(count - 100, "articles")
EOF
python3 more.py
```

```text
609 articles
```

Reload the page, and click **Groups**:

| | Do | See |
|---|---|---|
| 14 | Press Space | A question instead of the menu: `demo.books` has 600 unread articles (US-13) |
| 15 | Press the arrow down, then Space | The newest 100, and "demo.books: 500 articles marked read" |
| 16 | Click **Undo** | The question again |
| 17 | Choose **Mark all as read**, then press Space | The menu of `demo.cooking` with eight soups |
| 18 | Press `/` and type `soup 7` | One thread is left (US-12). Press Esc: all are back |
| 19 | Press `Shift`+`K`, then Enter | "Soup 1" is hidden by a rule for 30 days, and its row says so (US-11). Click **Undo** |
| 20 | Press `b`, `c`, then Space until an article shows | "Soup 2" |
| 21 | Press `l` | It is kept for later, and "Soup 3" shows (US-10) |
| 22 | Press `Shift`+`F` | A form with the text quoted. It asks for your name and address, and says who sees them (US-14) |
| 23 | Enter `Ada` and `ada@example.net`, and write a line below the quotation. Reload the page | The text is still there |
| 24 | Click **Post** | "Posted to demo.cooking" |
| 25 | Click **Groups**, then press `Shift`+`L` | The list of what you kept, with "Soup 2" |
| 26 | Go to `demo.cycling`, select "Answers elsewhere", read it, and press `Shift`+`F` | The form says that the answer goes to `demo.cooking`. Click **Discard** |
| 27 | Make the window as narrow as a phone | Rows of two lines, and the buttons at the bottom (US-09) |
| 28 | Click **Groups**, then **Catch up**. Choose **Mark all as read** for all groups, and press the button at the bottom | Only "Soup 2" is still unread, since you keep it for later. **Undo** brings the others back at once |

What `ada` wrote is an ordinary article, as `bob` sees over NNTP:

```sh
cat >last.py <<'EOF'
import socket, ssl
context = ssl.create_default_context(); context.check_hostname = False; context.verify_mode = ssl.CERT_NONE
conn = context.wrap_socket(socket.create_connection(("127.0.0.1", 24572))); replies = conn.makefile("rb")
def say(text): conn.sendall(text.encode() + b"\r\n"); return replies.readline().decode().strip()
replies.readline(); say("AUTHINFO USER bob"); say("AUTHINFO PASS " + open("bob.password").read().strip())
say("ARTICLE " + say("GROUP demo.cooking").split()[3])
while (line := replies.readline()) != b".\r\n": print(line.decode().rstrip())
EOF
python3 last.py | grep -E '^(From|Subject|Newsgroups|References|>)'
```

```text
From: Ada <ada@example.net>
Newsgroups: demo.cooking
Subject: Re: Soup 3
References: <703@demo.example>
> This is soup 3.
```

## 5. The end

Close the page. Stop gonn and remove the demo:

```sh
kill $PID; wait $PID
cd "$REPO" && rm -r "$DEMO"
```

## What this demo does not show

- A real phone, a lost answer to a post, and a group with a moderator. The [report of T-15](reports/T-15.md) says how the last two were tried.
- A screen reader. [The report of T-07](reports/T-07.md#awaiting-the-operator) has the steps.

## How it was run

On 2026-12-17 on macOS 27.2.1, from the tree of T-16, with another directory and other ports, since a demo of the operator was on these. The shell blocks went to Bash in their order, and the output is theirs. The visits were done in the Chromium of Claude's desktop app, nearly all of it by a script that clicked and sent key events.

The first runs found mistakes in the demo: the limit of 60 posts an hour, and the missing `path-identity`, without which gonn refuses the post of step 24. After the last correction, section 1, the posts of section 4, steps 20 to 24 and 26, and the last check were run again; the rest is from the run before it.

That browser refuses a certificate it does not know and has no way to go on. So it talked to a small proxy on `localhost` that passed everything to gonn unchanged, security policy included. Opening the address of step 2 directly, and going on past the warning, is for the operator to try.
