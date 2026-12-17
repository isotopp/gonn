# Demo: the web newsreader

From an empty site to a visit, for US-02 to US-08. The shell part takes a minute, the visit about ten. Everything stays on loopback and in one scratch directory. [The end](#how-it-was-run) says when and how this was run.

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
g config set reader.enabled true; g config set web.enabled true; g config set web.readers true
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
| 3 | Press Space | The menu of `demo.cooking`. `demo.books` has nothing new and was passed over |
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

## 4. The end

Close the page. Stop gonn and remove the demo:

```sh
kill $PID; wait $PID
cd "$REPO" && rm -r "$DEMO"
```

## What this demo does not show

- Posting, rules, search, keeping for later, and phones. They are the second half of the epic.
- A screen reader. [The report of T-07](reports/T-07.md#awaiting-the-operator) has the steps.

## How it was run

On 2026-12-17 on macOS 27.2.1, from the tree of T-09. The shell blocks went to one Bash in their order, and the output is theirs. The visit was done in the Chromium of Claude's desktop app, with the mouse and with key events, some of them made by a script.

That browser refuses a certificate it does not know and has no way to go on. So it talked to a small proxy on `localhost` that passed everything to gonn unchanged, security policy included. Opening the address of step 2 directly, and going on past the warning, is for the operator to try.
