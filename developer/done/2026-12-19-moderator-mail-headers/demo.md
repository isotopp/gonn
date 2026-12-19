# Demo: moderator mail headers

Run on 2026-12-19 on macOS from `epic/moderator-mail-headers` at `fe33b30a`. The blocks were run in order in one Bash shell, and the output shown is what they printed; dates and the random Message-ID of the wrapped mail differ on each run.

One gonn runs in a scratch directory, with a small mail server on loopback that keeps each mail in a file. A small client posts as the reader `alice`. No mail leaves the machine. The stories are in [`user-stories.md`](user-stories.md), the decision in [ADR 0002](adr/0002-plain-submissions-from-the-site.md).

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- Two free TCP ports on loopback.
- Bash or zsh. Paste each block into the same shell, in order.

## Setup

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
DEMO=/tmp/gonn-mail-headers-demo        # scratch directory; removed at the end
READER=127.0.0.1:23582                  # two free ports
MAILPORT=23583
```

Build gonn, and write the client and the mail server. The server offers `STARTTLS` with gonn's own certificate, takes one login, writes each mail to `mail-1.eml`, `mail-2.eml` and so on, and each envelope sender to `envelope.log`.

```sh
mkdir -p "$DEMO" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
cat >post.py <<'EOF'
import socket, ssl, sys
address, ca, user, password, name = sys.argv[1:6]
host, port = address.rsplit(":", 1)
conn = ssl.create_default_context(cafile=ca).wrap_socket(socket.create_connection((host, int(port))), server_hostname=host)
replies = conn.makefile("rb")
line = lambda: replies.readline().decode("utf-8", "replace").rstrip("\r\n")
send = lambda text: conn.sendall(text.encode() + b"\r\n")
line()
send(f"AUTHINFO USER {user}"); line()
send(f"AUTHINFO PASS {password}"); line()
send("POST"); line()
with open(name, encoding="utf-8") as f:
    for text in f.read().rstrip("\n").split("\n"):
        send("." + text if text.startswith(".") else text)
send(".")
print(line())
EOF
cat >mailserver.py <<'EOF'
import base64, socket, ssl, sys, threading
LOGIN = base64.b64encode(b"\0gonn\0mail-secret").decode()
count = 0

def serve(conn):
    global count
    stream = conn.makefile("rwb")
    def say(text):
        stream.write(text.encode() + b"\r\n"); stream.flush()
    say("220 mail.demo ready")
    secure = False
    while line := stream.readline().decode().strip():
        verb = line.split()[0].upper()
        if verb == "EHLO" and not secure: say("250-mail.demo\r\n250 STARTTLS")
        elif verb == "EHLO": say("250-mail.demo\r\n250-8BITMIME\r\n250 AUTH PLAIN")
        elif verb == "STARTTLS":
            say("220 go")
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain("site/tls/cert.pem", "site/tls/key.pem")
            conn = context.wrap_socket(conn, server_side=True)
            stream, secure = conn.makefile("rwb"), True
        elif verb == "AUTH": say("235 ok" if line.split()[-1] == LOGIN else "535 5.7.8 wrong login")
        elif verb == "MAIL":
            with open("envelope.log", "a") as out: out.write(line + "\n")
            say("250 ok")
        elif verb == "DATA":
            say("354 go on")
            text = b""
            while (part := stream.readline()) != b".\r\n":
                text += part[1:] if part.startswith(b".") else part
            count += 1
            with open(f"mail-{count}.eml", "wb") as out: out.write(text)
            say("250 taken")
        elif verb == "QUIT": say("221 bye"); return
        else: say("250 ok")

listener = socket.create_server(("127.0.0.1", int(sys.argv[1])))
while True:
    threading.Thread(target=serve, args=(listener.accept()[0],), daemon=True).start()
EOF
g() { "$DEMO/gonn" "$@" --site "$DEMO/site"; }
header() { sed '/^\r$/q' "$1" | tr -d '\r'; }
```

Create the site with mail, a moderators list, one wrapped and one plain group, and a reader:

```sh
g init >/dev/null
sed -i.orig -e "s/implicit-tls: 127.0.0.1:1563/implicit-tls: $READER/" -e 's/starttls: 127.0.0.1:1119/starttls: ""/' site/site.yaml
"$DEMO/gonn" serve --site "$DEMO/site" 2>>serve.log >serve.out & GONN=$!
until grep -q ready serve.out; do sleep 0.1; done
python3 mailserver.py "$MAILPORT" & MAILSERVER=$!
g config set path-identity ourside.example.net
g config set reader.enabled true
printf 'mail-secret\n' >site/mail.password; chmod 600 site/mail.password
printf 'alice-secret\n' >alice.pass
g config set mail.username gonn
g config set mail.password-file mail.password
g config set mail.from news@ourside.example.net
g config set mail.ca-file tls/cert.pem
g config set mail.server "localhost:$MAILPORT"
printf 'demo.*:%%s@moderators.example.net\n' | g moderators set
g group add demo.review --moderated
g group add demo.old --moderated --submission plain
g reader add alice --groups 'demo.*' --password-file alice.pass
g group list
```

```text
updated path-identity
updated reader.enabled
updated mail.username
updated mail.password-file
updated mail.from
updated mail.ca-file
updated mail.server
demo.review
demo.old
demo.old	moderated (plain)
demo.review	moderated (wrapped)
```

## 1. A wrapped mail answers the poster (US-01)

Alice posts with a `Reply-To` of her own. The mail comes from the site, and its `Reply-To` is hers, written by gonn:

```sh
printf 'From: Alice Example <alice@example.org>\nReply-To: Alice at home <alice@home.example.org>\nNewsgroups: demo.review\nSubject: Green tea\nMessage-ID: <tea@example.org>\n\nHow long should it steep?\n' >wrapped.txt
python3 post.py "$READER" site/tls/cert.pem alice alice-secret wrapped.txt
header mail-1.eml
```

```text
240 Article sent to the moderator for approval <tea@example.org>
From: news@ourside.example.net
To: demo-review@moderators.example.net
Subject: Post to demo.review: Green tea
Date: Sat, 19 Dec 2026 20:50:10 +0000
Message-ID: <RJPBSZFFB4YG7U2U3IUVCJMWLP@ourside.example.net>
Reply-To: "Alice at home" <alice@home.example.org>
MIME-Version: 1.0
Content-Type: application/news-transmission; usage=moderate
Content-Transfer-Encoding: base64

```

Without her `Reply-To`, the field would hold her `From`.

## 2. A plain mail comes from the site (US-02)

A post with a folded `From` outside ASCII, and an `X-Original-From` of its own that tries to name somebody else:

```sh
printf 'From: =?utf-8?q?J=C3=BCrgen?=\n <juergen@example.org>\nX-Original-From: Mallory <mallory@example.org>\nNewsgroups: demo.old\nSubject: Coffee\nMessage-ID: <coffee@example.org>\n\nAnd coffee?\n' >plain.txt
python3 post.py "$READER" site/tls/cert.pem alice alice-secret plain.txt
tr -d '\r' < mail-2.eml
cat envelope.log
grep -c Mallory mail-2.eml
```

```text
240 Article sent to the moderator for approval <coffee@example.org>
To: demo-old@moderators.example.net
From: =?utf-8?b?SsO8cmdlbiB2aWEgb3Vyc2lkZS5leGFtcGxlLm5ldA==?=
 <news@ourside.example.net>
Reply-To: =?utf-8?q?J=C3=BCrgen?= <juergen@example.org>
X-Original-From: =?utf-8?q?J=C3=BCrgen?= <juergen@example.org>
Newsgroups: demo.old
Subject: Coffee
Message-ID: <coffee@example.org>
Date: Sat, 19 Dec 2026 20:50:10 +0000

And coffee?
MAIL FROM:<news@ourside.example.net>
MAIL FROM:<news@ourside.example.net>
0
```

- `From` decodes to `Jürgen via ourside.example.net`, at `mail.from`; the site's mail server signs it as its own.
- `Reply-To` and `X-Original-From` hold the poster, and the post's own `X-Original-From` is gone (`grep` counts 0).
- `Newsgroups`, `Subject`, `Message-ID`, `Date` and the body are the post's. The envelope sender is `mail.from` for both mails.

The moderator publishes the post after making `X-Original-From` its `From` again, as the [handout](../../../docs/handouts/moderators/approving.md) says.

## 3. What the DMARC check sees (awaiting operator verification)

Whether the moderator's mail server takes the plain mail needs a real mail server that signs for `mail.from`, and a moderator address at a provider that checks DMARC, such as Gmail. Send a plain post from a poster at a domain with `p=reject`, such as `yahoo.com`, to a group whose moderators list line points at that address. The mail should arrive with `dmarc=pass` in its `Authentication-Results`. Not run here: it needs the site's real mail server and such an account.

## Cleanup

```sh
kill $GONN $MAILSERVER; wait $GONN
cd / && rm -rf "$DEMO"
```
