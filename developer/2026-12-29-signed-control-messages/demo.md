# Demo: signed control messages

Run on 2026-12-29 on macOS from `ticket/scm-demo` at `d21b9cb3`, with GnuPG 1.4.23. The blocks were run in order in one Bash shell, and the output shown is what they printed. On each run these differ: the fingerprint of the key that the demo makes itself, the times, and the job lines that Bash prints when gonn starts and stops, which are left out here.

The guide ran twice from the start: once to record the output, and once pasted block by block from this file into an interactive Bash 3.2. The output was the same but for that fingerprint. **Awaiting operator verification:** scenario 8, and a run on Linux, which needs a machine with GnuPG 1.4.

One gonn runs in a scratch directory on loopback. A small client plays the peer that brings the control messages, and two readers. The messages are real ones of the Big 8 and `de.*`, from the archive of the ISC; [their list](../../internal/pgpcontrol/testdata/README.md) says where each comes from. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. The keys of a new site, and of an existing one | US-01, US-04, US-05 |
| 2. A genuine `newgroup` for a group that nobody carries | US-01, US-02, US-03 |
| 3. A genuine `checkgroups` | US-02, US-04 |
| 4. Altered, unsigned, and signed with the wrong key | US-01, US-02, US-03, US-04 |
| 5. A revoked key, and one past its expiry date | US-01, US-04 |
| 6. Cancels are in `control.cancel` | US-03 |
| 7. Without GnuPG | US-01, US-05 |
| 8. The container image (awaiting operator verification) | US-05 |

The documentation, US-06, is [chapter 7](../../docs/handbook/07-groups.md#control-messages) of the handbook.

## Prerequisites

- A checkout at the revision above, with Go to build it, and `python3`.
- **GnuPG 1.4.** No later version will do, since they cannot check `de.*`. [Chapter 5](../../docs/handbook/05-configuration.md#gnupg-for-signed-control-messages) says where to get it: `apt install gnupg1` on Debian, `dnf install gnupg1` from EPEL on Enterprise Linux 8 and 9, and otherwise out of gonn's container image. The image has a program for Linux only. For macOS, build it from the [source of 1.4.23](https://gnupg.org/ftp/gcrypt/gnupg/gnupg-1.4.23.tar.bz2). It can stay beside the `gpg` you have.
- Two free TCP ports on loopback, 24563 and 24119 unless you change them, and 3 GiB free below `/tmp`: the buffer takes one, and gonn takes no articles while less than one is free.
- Bash. Paste each block into the same shell, in order.

The demo has a GnuPG home directory of its own and does not touch `~/.gnupg`.

## Setup

These values depend on your machine. If GnuPG 1.4 is not in your `PATH` as `gpg1`, set `GPG1` to its full path first, for example `GPG1=/opt/gnupg1/bin/gpg`:

```sh
REPO=$(git rev-parse --show-toplevel)   # run this in the checkout
GPG1=$(command -v "${GPG1:-gpg1}")      # GnuPG 1.4
DEMO=/tmp/gonn-signed-control-demo      # scratch directory; removed at the end
PORT=24563 STARTTLS_PORT=24119          # free ports on loopback
"$GPG1" --version | head -1
```

```text
gpg (GnuPG) 1.4.23
```

The line must say 1.4. Build gonn and make a site. The site finds GnuPG by a link in the scratch directory, so that scenario 7 can take it away:

```sh
mkdir -p "$DEMO/bin" && cd "$REPO" && go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
MESSAGES=$REPO/internal/pgpcontrol/testdata
ln -s "$GPG1" bin/gpg1
export GONN_SITE=$DEMO/site
./gonn init >/dev/null
sed -i.bak -e "s/127.0.0.1:1563/127.0.0.1:$PORT/" -e "s/127.0.0.1:1119/127.0.0.1:$STARTTLS_PORT/" site/site.yaml
printf 'controls:\n  gpg: %s\n' "$DEMO/bin/gpg1" >>site/site.yaml
```

Write the client. `feed` offers articles as a peer with `IHAVE` and prints the last reply to each; `read` logs in as a reader and shows each command with its reply:

```sh
cat >news.py <<'EOF'
import re, socket, ssl, sys
port, mode, args = int(sys.argv[1]), sys.argv[2], sys.argv[3:]
ctx = ssl.create_default_context(cafile="site/tls/cert.pem")
conn = ctx.wrap_socket(socket.create_connection(("127.0.0.1", port)), server_hostname="localhost")
f = conn.makefile("rb")
def line():
    return f.readline().decode("utf-8", "replace").rstrip("\r\n")
def ask(cmd):
    conn.sendall(cmd.encode() + b"\r\n")
    return line()
def login(user, password):
    ask("AUTHINFO USER " + user)
    reply = ask("AUTHINFO PASS " + password)
    if not reply.startswith("281"):
        sys.exit(reply)
line()
if mode == "feed":
    login("feeder", "feeder-secret")
    for name in args:
        raw = open(name, "rb").read()
        mid = re.search(rb"(?mi)^Message-ID: (<.*>)$", raw).group(1).decode()
        reply = ask("IHAVE " + mid)
        if reply.startswith("335"):
            raw = re.sub(rb"(?m)^\.", b"..", raw)
            conn.sendall(raw.replace(b"\n", b"\r\n") + b".\r\n")
            reply = line()
        print(mid, reply, sep="\n    ")
else:
    ask("MODE READER")
    login(args[0], args[0] + "-secret")
    for cmd in args[1:]:
        reply = ask(cmd)
        print(">", cmd)
        print("<", reply)
        if reply[:3] in ("215", "220", "221", "225"):
            while (l := line()) != ".":
                print("<  ", l)
EOF
feed() { python3 news.py "$PORT" feed "$@"; }
read_as() { python3 news.py "$PORT" read "$@"; }
```

And three helpers: one starts gonn and waits until it has said whether it checks signatures, one stops it, and one shows lines of its log without the time:

```sh
start_gonn() {
  ./gonn serve >serve.log 2>&1 &
  GONN_PID=$!
  while kill -0 "$GONN_PID" && ! grep -q 'signatures of control messages' serve.log; do sleep 0.2; done
}
stop_gonn() { kill "$GONN_PID"; wait "$GONN_PID"; }
logged() { grep "$@" serve.log | cut -c21-; }
```

## 1. The keys of a new site, and of an existing one

A new site has the keys of the Big 8 and of `de.*`, switched on. gonn finds GnuPG and says so in the log and in `gonn stats`:

```sh
start_gonn
./gonn group control key list | tr '\t' '\n'
logged 'signatures of control'
./gonn stats | grep 'control message check'
```

```text
5BB05288BF55194F667DC2AE16262825
on
de.*
RSA 1024
1996-05-18
de.admin.news.announce, <moderator@dana.de>
8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7
on
comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*
RSA 4096
2021-03-14
news.announce.newgroups
INFO signatures of control messages are checked gnupg=1.4.23
control message check: ready; GnuPG 1.4.23
```

Compare the two fingerprints with those in INN's sample [`control.ctl`](https://github.com/InterNetNews/inn/blob/main/samples/control.ctl).

A site made by gonn 0.6.0 or older has no keys. Make this one look like that: without the two files, nothing is checked. One command installs the keys, and takes effect at once:

```sh
stop_gonn; rm site/control-keys.yaml site/control-keys.gpg; start_gonn
./gonn stats | grep 'control message check'
./gonn group control key defaults
sleep 1; ./gonn stats | grep 'control message check'
```

```text
control message check: not ready; reason: no key is switched on
installed 8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7 (news.announce.newgroups) for comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*, on
installed 5BB05288BF55194F667DC2AE16262825 (de.admin.news.announce, <moderator@dana.de>) for de.*, on
control message check: ready; GnuPG 1.4.23
```

## 2. A genuine `newgroup` for a group that nobody carries

Make the peer's login and two readers. `bob` may read everything, `alice` everything but the control groups:

```sh
echo feeder-secret >feeder.pw
./gonn peer inbound set feeder.example feeder --password-file feeder.pw
./gonn config set reader.enabled true
./gonn reader add bob --groups '*' --password-file - <<<'bob-secret'
./gonn reader add alice --groups '*,!control.*' --password-file - <<<'alice-secret'
```

```text
feeder.example
updated reader.enabled
```

**Only for the demo,** let gonn take old articles. The messages have the dates of their time, one of them 2023, and the dates are signed. A site with the default of 90 days refuses an article that old:

```sh
./gonn config set articles.history-window 876000h
```

```text
updated articles.history-window
```

The site carries no group at all. The peer offers the message that created `comp.lang.go`, whose `Newsgroups` header names only that group. gonn accepts it and creates the group, with its description:

```sh
./gonn group list | wc -l | tr -d ' '
grep -E '^(Newsgroups|Control|Date):' "$MESSAGES/big8-newgroup.article"
feed "$MESSAGES/big8-newgroup.article"
./gonn group list
logged 'group control'
```

```text
0
Newsgroups: comp.lang.go
Control: newgroup comp.lang.go
Date: Tue, 10 Oct 2023 13:00:02 -0700
<cmsg-20231010200002$0960@isc.org>
    235 Article transferred
comp.lang.go	unmoderated	The Go programming language (Golang).
INFO genuine group control message applied command=newgroup group=comp.lang.go added=comp.lang.go message-id=<cmsg-20231010200002$0960@isc.org> key=8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7
```

The message is in `control.newgroup`, and not in the group it created:

```sh
read_as bob 'GROUP control.newgroup' 'HDR Subject 1'
```

```text
> GROUP control.newgroup
< 211 1 1 1 control.newgroup
> HDR Subject 1
< 225 Headers follow
<   1 cmsg newgroup comp.lang.go
```

**A fault found by this run:** readers do not see the new group yet. gonn takes articles for it, but the readers see it only after the next `group` command, `gonn reload` or start. In the same way they go on seeing a group that a genuine message removed. Once this is mended, the first answer is `211` too:

```sh
read_as bob 'GROUP comp.lang.go'
./gonn reload
read_as bob 'GROUP comp.lang.go'
```

```text
> GROUP comp.lang.go
< 411 No such newsgroup
reloaded site configuration
> GROUP comp.lang.go
< 211 0 1 0 comp.lang.go
```

The same message again changes nothing. gonn knows its Message-ID and does not want it:

```sh
cp site/groups.yaml before.yaml
feed "$MESSAGES/big8-newgroup.article"
cmp before.yaml site/groups.yaml && echo unchanged
```

```text
<cmsg-20231010200002$0960@isc.org>
    435 Article not wanted
unchanged
```

## 3. A genuine `checkgroups`

The site now also carries a part of `de.*`, a group `de.gone` that the hierarchy does not have, and a local group. The `checkgroups` of `de.*` of December 2026 brings `de.*` in line. It adds what is missing, corrects moderation and descriptions, and removes `de.gone`:

```sh
for group in de.admin.news.announce de.alt.admin de.gone local.talk; do ./gonn group add "$group"; done
./gonn group list
feed "$MESSAGES/de-checkgroups.article"
logged 'command=checkgroups'
```

```text
de.admin.news.announce
de.alt.admin
de.gone
local.talk
comp.lang.go	unmoderated	The Go programming language (Golang).
de.admin.news.announce	unmoderated
de.alt.admin	unmoderated
de.gone	unmoderated
local.talk	unmoderated
<checkgroups-2026-12@dana.de>
    235 Article transferred
INFO genuine group control message applied command=checkgroups scope=de added=231 changed=de.admin.news.announce,de.alt.admin removed=de.gone message-id=<checkgroups-2026-12@dana.de> key=5BB05288BF55194F667DC2AE16262825
```

There are 233 groups of `de.*` now. Those outside it are as they were:

```sh
./gonn group list | grep -c '^de\.'
./gonn group list | grep -E '^de\.(admin\.news\.announce|alt\.admin|gone)'
./gonn group list | grep -v '^de\.'
```

```text
233
de.admin.news.announce	moderated (wrapped)	RFDs, CFVs, Zwischen- und Endergebnisse. <moderator@dana.de>
de.alt.admin	unmoderated	Neue de.alt-Newsgroups und deren Verbreitung.
comp.lang.go	unmoderated	The Go programming language (Golang).
local.talk	unmoderated
```

An older message does not undo a newer one, nor what you do yourself. Remove a group, and let the `newgroup` that created it in June arrive late. It is genuine, and it has no effect:

```sh
./gonn group remove --yes de.comp.hardware.massenspeicher
feed "$MESSAGES/de-newgroup.article"
logged 'a newer one was'
./gonn group list | grep -c massenspeicher
```

```text
de.comp.hardware.massenspeicher
<newgroup-de.comp.hardware.massenspeicher-20260618@dana.de>
    235 Article transferred
INFO genuine group control message not applied, a newer one was message-id=<newgroup-de.comp.hardware.massenspeicher-20260618@dana.de> command=newgroup group=de.comp.hardware.massenspeicher signed=2026-06-18T05:33:09Z key=5BB05288BF55194F667DC2AE16262825
0
```

## 4. Altered, unsigned, and signed with the wrong key

**Altered.** Change one letter in the body of a genuine `rmgroup`, and one digit in a header of a genuine `newgroup`, its Message-ID. Both name `de.admin.news.announce`, which the site carries, so gonn takes the articles. It logs the bad signatures, changes nothing and lists nothing:

```sh
sed 's/^Please remove/Please remave/' "$MESSAGES/de-rmgroup.article" >altered-body
sed 's/-20260618@dana.de>$/-20260619@dana.de>/' "$MESSAGES/de-newgroup.article" >altered-header
diff "$MESSAGES/de-rmgroup.article" altered-body; diff "$MESSAGES/de-newgroup.article" altered-header
cp site/groups.yaml before.yaml
feed altered-body altered-header
logged 'bad signature'
cmp before.yaml site/groups.yaml && echo unchanged
./gonn group control list
```

```text
27c27
< Please remove de.admin.net-abuse.announce.
---
> Please remave de.admin.net-abuse.announce.
11c11
< Message-ID: <newgroup-de.comp.hardware.massenspeicher-20260618@dana.de>
---
> Message-ID: <newgroup-de.comp.hardware.massenspeicher-20260619@dana.de>
<rmgroup-de.admin.net-abuse.announce-20260627@dana.de>
    235 Article transferred
<newgroup-de.comp.hardware.massenspeicher-20260619@dana.de>
    235 Article transferred
WARN group control message with a bad signature, not listed message-id=<rmgroup-de.admin.net-abuse.announce-20260627@dana.de> command=rmgroup group=de.admin.net-abuse.announce reason="the signature does not fit the article"
WARN group control message with a bad signature, not listed message-id=<newgroup-de.comp.hardware.massenspeicher-20260619@dana.de> command=newgroup group=de.comp.hardware.massenspeicher reason="the signature does not fit the article"
unchanged
pending: 0 of at most 10000
applied checkgroups de signed 2026-12-04T19:53:52Z
```

The last line is what gonn remembers of scenario 3.

**Unsigned.** For a group beside one you carry, the message waits for review. If it names no group you carry, gonn refuses it:

```sh
unsigned() {   # name of the new group, other groups in Newsgroups
  cat <<EOF
Path: feeder.example!not-for-mail
From: Fred <fred@feeder.example>
Newsgroups: $1$2
Subject: cmsg newgroup $1
Control: newgroup $1
Message-ID: <unsigned-$1@feeder.example>
Date: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S +0000')

For your newsgroups file:
$1  A group for the demo.
EOF
}
unsigned de.alt.demo ,de.alt.admin >unsigned-carried
unsigned alt.demo '' >unsigned-uncarried
feed unsigned-carried unsigned-uncarried
./gonn group control list
```

```text
<unsigned-de.alt.demo@feeder.example>
    235 Article transferred
<unsigned-alt.demo@feeder.example>
    437 Article rejected: article has no carried newsgroup
pending: 1 of at most 10000
<unsigned-de.alt.demo@feeder.example>	newgroup de.alt.demo	unsigned	A group for the demo.
applied checkgroups de signed 2026-12-04T19:53:52Z
```

You decide about it, as before:

```sh
./gonn group control approve '<unsigned-de.alt.demo@feeder.example>'
./gonn group list | grep demo
```

```text
<unsigned-de.alt.demo@feeder.example>
de.alt.demo	unmoderated	A group for the demo.
```

**A key of your own.** For the next steps no real message will do. Make a key with GnuPG 1.4, for an invented hierarchy `example.*`, and a program that signs a `newgroup` with it as the administrations do:

```sh
mkdir -m 700 gnupg
"$GPG1" --homedir "$DEMO/gnupg" --quiet --batch --gen-key 2>/dev/null <<'EOF'
Key-Type: RSA
Key-Length: 2048
Name-Real: example.admin
Expire-Date: 0
EOF
"$GPG1" --homedir "$DEMO/gnupg" --quiet --batch --armor --export example.admin >example.asc
cat >sign.py <<'EOF'
import email.utils, os, subprocess, sys
group = sys.argv[1]
signed = [("Subject", "cmsg newgroup " + group), ("Control", "newgroup " + group),
          ("Message-ID", f"<signed-{group}@example.net>"), ("Date", email.utils.formatdate()),
          ("From", "admin@example.net")]
body = f"For your newsgroups file:\n{group}\tA group for the demo.\n"
names = ",".join(name for name, _ in signed)
head = "".join(f"{name}: {value}\n" for name, value in signed)
text = f"X-Signed-Headers: {names}\n{head}\n{body}"
armor = subprocess.run([os.environ["GPG1"], "--homedir", "gnupg", "--quiet", "--batch", "--textmode", "--armor",
                        "--detach-sign", "-u", "example.admin"], input=text.encode(), stdout=subprocess.PIPE, check=True)
lines = armor.stdout.decode().split("\n\n", 1)[1].splitlines()[:-1]
print("Path: feeder.example!not-for-mail")
print("Newsgroups: " + ",".join([group] + sys.argv[2:]))
print(f"{head}X-PGP-Sig: GnuPG {names}\n\t" + "\n\t".join(lines) + f"\n\n{body}", end="")
EOF
export GPG1
./gonn group control key import example.asc --pattern 'example.*' --yes
```

```text
imported 7EAED72EC1E2DD7FFEDE5B4AFF2B4C7570FFFB0C (example.admin) for example.*, on
```

Without `--yes`, gonn asks on a terminal before it installs the key.

**A key that is switched off, and a hierarchy that is not the key's.** Both signatures are good, and neither message takes effect. They also name `local.talk`, so that they wait for review:

```sh
python3 sign.py example.off local.talk >signed-off
python3 sign.py comp.demo local.talk >signed-comp
KEY=$(./gonn group control key list | grep example.admin | cut -f1)
./gonn group control key disable "$KEY"
feed signed-off
./gonn group control key enable "$KEY"
feed signed-comp
./gonn group control list
```

```text
disabled 7EAED72EC1E2DD7FFEDE5B4AFF2B4C7570FFFB0C (example.admin) for example.*, off
<signed-example.off@example.net>
    235 Article transferred
enabled 7EAED72EC1E2DD7FFEDE5B4AFF2B4C7570FFFB0C (example.admin) for example.*, on
<signed-comp.demo@example.net>
    235 Article transferred
pending: 2 of at most 10000
<signed-example.off@example.net>	newgroup example.off	key switched off: key 7EAED72EC1E2DD7FFEDE5B4AFF2B4C7570FFFB0C is switched off	A group for the demo.
<signed-comp.demo@example.net>	newgroup comp.demo	wrong hierarchy: key 7EAED72EC1E2DD7FFEDE5B4AFF2B4C7570FFFB0C is only for example.*	A group for the demo.
applied checkgroups de signed 2026-12-04T19:53:52Z
```

With the key on again, and for a group of its hierarchy, a message takes effect at once:

```sh
python3 sign.py example.talk >signed-talk
feed signed-talk
./gonn group list | grep demo
./gonn group control ignore '<signed-example.off@example.net>'
./gonn group control ignore '<signed-comp.demo@example.net>'
```

```text
<signed-example.talk@example.net>
    235 Article transferred
de.alt.demo	unmoderated	A group for the demo.
example.talk	unmoderated	A group for the demo.
<signed-example.off@example.net>
<signed-comp.demo@example.net>
```

## 5. A revoked key, and one past its expiry date

The repository has two small keys made for the tests, one that was revoked and one that expired three seconds after it was made, with a message signed by each. Import both. The list says what is wrong with them:

```sh
./gonn group control key import "$MESSAGES/made/revoked.gpg" --pattern 'example.*' --yes
./gonn group control key import "$MESSAGES/made/expired.gpg" --pattern 'example.*' --yes
sleep 1; ./gonn group control key list | grep -E 'revoked$|expired$'
```

```text
imported AD857BDEA64B22FE2FC8FBFEFC958C8589BE4341 (Stays) for example.*, on
imported 590BEDF7F3E81D727DCB66F7585178861116736B (Expires) for example.*, on
590BEDF7F3E81D727DCB66F7585178861116736B	on	example.*	RSA 1024	2026-12-29	Expires	expired
AD857BDEA64B22FE2FC8FBFEFC958C8589BE4341	on	example.*	RSA 1024	2026-12-29	Stays	revoked
```

Both messages want to create `example.test`. The one signed with the revoked key counts as forged:

```sh
as_article() { printf 'Path: feeder.example!not-for-mail\nNewsgroups: local.talk\n'; cat "$1"; }
as_article "$MESSAGES/made/lasting.article" >signed-revoked
as_article "$MESSAGES/made/primary.article" >signed-expired
feed signed-revoked
logged revoked
./gonn group list | grep -c '^example.test'
```

```text
<lasting@example.net>
    235 Article transferred
WARN group control message with a bad signature, not listed message-id=<lasting@example.net> command=newgroup group=example.test reason="the key is revoked"
0
```

The one signed with the expired key takes effect, with a warning:

```sh
feed signed-expired
logged -A1 'past its expiry date'
./gonn group list | grep '^example.test'
```

```text
<primary@example.net>
    235 Article transferred
WARN group control message signed with a key past its expiry date, which is used all the same message-id=<primary@example.net> command=newgroup group=example.test key=590BEDF7F3E81D727DCB66F7585178861116736B
INFO genuine group control message applied command=newgroup group=example.test added=example.test message-id=<primary@example.net> key=590BEDF7F3E81D727DCB66F7585178861116736B
example.test	unmoderated
```

## 6. Cancels are in `control.cancel`

Two articles in `local.talk`, and a cancel for the first:

```sh
article() {   # Message-ID, Subject, further headers
  printf '%s\n' 'Path: feeder.example!not-for-mail' 'From: Fred <fred@feeder.example>' 'Newsgroups: local.talk' \
    "Subject: $2" "Message-ID: <$1@feeder.example>" "Date: $(LC_ALL=C date -u '+%a, %d %b %Y %H:%M:%S +0000')" "${@:3}" '' 'Text.'
}
article talk-1 'Hello' >talk-1
article talk-2 'Hello again' >talk-2
article cancel-1 'cmsg cancel <talk-1@feeder.example>' 'Control: cancel <talk-1@feeder.example>' >cancel-1
feed talk-1 talk-2 cancel-1
```

```text
<talk-1@feeder.example>
    235 Article transferred
<talk-2@feeder.example>
    235 Article transferred
<cancel-1@feeder.example>
    235 Article transferred
```

`bob` finds the cancel in `control.cancel`. It took effect, so `local.talk` has only the second article. The cancel is not there, nor are the four messages of scenarios 4 and 5 that name this group:

```sh
read_as bob 'LIST ACTIVE control.*' 'GROUP control.cancel' 'HDR Newsgroups 1' 'GROUP local.talk'
```

```text
> LIST ACTIVE control.*
< 215 List of newsgroups follows
<   control.cancel 1 1 n
<   control.checkgroups 1 1 n
<   control.newgroup 9 1 n
<   control.rmgroup 1 1 n
> GROUP control.cancel
< 211 1 1 1 control.cancel
> HDR Newsgroups 1
< 225 Headers follow
<   1 local.talk
> GROUP local.talk
< 211 1 2 2 local.talk
```

`alice`, whose pattern leaves out `control.*`, does not see the control groups:

```sh
read_as alice 'LIST ACTIVE control.*' 'GROUP control.cancel' 'GROUP local.talk'
```

```text
> LIST ACTIVE control.*
< 215 List of newsgroups follows
> GROUP control.cancel
< 411 No such newsgroup
> GROUP local.talk
< 211 1 2 2 local.talk
```

## 7. Without GnuPG

Before that, what gonn counted until now:

```sh
./gonn stats | grep -E '^(genuine )?control messages? '
```

```text
control message check: ready; GnuPG 1.4.23
control messages good signature: 5
control messages key switched off: 1
control messages wrong hierarchy: 1
control messages unknown key: 0
control messages cannot be checked: 0
control messages unsigned: 1
control messages bad signature: 3
genuine control messages applied: 4
genuine control messages older than the last one applied: 1
control messages not checked, queue full: 0
```

Take GnuPG away and start gonn again. It runs, and says that it checks nothing:

```sh
stop_gonn; mv bin/gpg1 bin/away; start_gonn
logged 'signatures of control'
./gonn stats | grep 'control message check'
```

```text
WARN signatures of control messages are not checked reason="fork/exec /tmp/gonn-signed-control-demo/bin/gpg1: no such file or directory"
control message check: not ready; reason: fork/exec /tmp/gonn-signed-control-demo/bin/gpg1: no such file or directory
```

A signed message that names a carried group waits for review, and one that names none is refused, as before this epic. All else works:

```sh
python3 sign.py example.waits local.talk >signed-waits
python3 sign.py example.refused >signed-refused
feed signed-waits signed-refused
./gonn group control list
read_as bob 'GROUP local.talk'
```

```text
<signed-example.waits@example.net>
    235 Article transferred
<signed-example.refused@example.net>
    437 Article rejected: article has no carried newsgroup
pending: 1 of at most 10000
<signed-example.waits@example.net>	newgroup example.waits	cannot be checked: fork/exec /tmp/gonn-signed-control-demo/bin/gpg1: no such file or directory	A group for the demo.
applied checkgroups de signed 2026-12-04T19:53:52Z
> GROUP local.talk
< 211 1 2 2 local.talk
```

Put GnuPG back, and do nothing else. gonn looks every minute, so this takes up to a minute:

```sh
mv bin/away bin/gpg1
for i in $(seq 75); do ./gonn stats | grep -q 'check: ready' && break; sleep 1; done
logged 'signatures of control'
./gonn stats | grep 'control message check'
```

```text
WARN signatures of control messages are not checked reason="fork/exec /tmp/gonn-signed-control-demo/bin/gpg1: no such file or directory"
INFO signatures of control messages are checked gnupg=1.4.23
control message check: ready; GnuPG 1.4.23
```

From then on, messages count again. Those from before are not checked a second time: the one that waits is yours to decide, and the refused one does not come again.

```sh
python3 sign.py example.back >signed-back
feed signed-back signed-refused
./gonn group list | grep '^example'
```

```text
<signed-example.back@example.net>
    235 Article transferred
<signed-example.refused@example.net>
    435 Article not wanted
example.back	unmoderated	A group for the demo.
example.talk	unmoderated	A group for the demo.
example.test	unmoderated
```

## 8. The container image

**Awaiting operator verification.** This needs Podman, network access for the build, a little over 1 GiB in `TMPDIR`, and some minutes. It was not run for this guide. The image brings its own GnuPG 1.4.23; the test runs a site from the image, and has this GnuPG check a real `rmgroup` of `de.*`, which must pass, and an altered one, which must not:

```console
$ make -C "$REPO" image image-test
```

## Cleanup

```sh
stop_gonn; cd "$REPO" && rm -rf "$DEMO"
unset GONN_SITE
```

After that, the guide can be run again from the setup.

## Not covered here

- That a genuine message for a group nobody carries goes on to other peers: `TestRealNewgroupForAGroupNobodyCarries` has a downstream peer.
- The load of many forged messages: [T-07's report](reports/T-07.md).
