# Demo: the daily work in the browser

gonn has the control messages, unknown groups, groups, readers and peers in its web interface now, so the jobs of every week need no shell. This guide goes through them.

Verified on 2026-12-30 on macOS 27.2.1, with gonn built from `web-admin-daily/demo` at `966b2006`. The whole guide ran from its start in Bash 3.2, in Bash 5.3 and in zsh 5.9. Each time a program pasted the blocks as they stand here into an interactive shell, and did the clicks in a headless Chrome 157. All blocks printed what is shown here, and the pages said what is written here. On each run these differ: the times, the passwords, the numbers in the Message-IDs of the articles, and the name of the scratch directory, which is shown as `/…`.

**Awaiting operator verification:** the clicks by hand, the browser's warning about the certificate, which the program had switched off, another browser than Chrome, and Linux.

Two gonns run in a scratch directory on loopback. The first, `here.example`, is the site that you administer in the browser. The second, `down.example`, is a peer that gets a feed from it. A small program plays a third site, `up.example`, that sends control messages and articles. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Log in, and see what waits | |
| 2. Control messages, and one that somebody else decided on | US-01 |
| 3. A checkgroups, with only some of its changes | US-02 |
| 4. Unknown groups | US-03 |
| 5. A group: changed meanwhile, and a file that is not loaded | US-04 |
| 6. A reader | US-05 |
| 7. A peer | US-06 |
| 8. A read-only account sees none of it | |
| 9. The journal has it all | |

The documentation, US-07, is [chapter 20](../../../docs/handbook/20-admin-interface.md) of the handbook.

## Prerequisites

- A checkout at the revision above or later, with Go to build it. The first block prints the revision that you have. The pages are in the repository already built.
- A browser that can open a private window, and `curl`.
- Five free TCP ports on loopback: 24843, 24563, 24119, 24564 and 24120. If one is taken, change it in the first block.
- 5 GB of free disk space where `mktemp -d` makes its directories.
- Bash or zsh in a terminal, without variables that begin with `GONN_`: they would change both sites. Paste each block into the same shell, in order.

The demo touches nothing outside its scratch directory. When a gonn starts in the background or ends, the shell prints a line about the job, which is left out below.

## Setup

**1. The values.** Paste this in the checkout. The passwords are made up here, only for this demo:

```sh
cd "$(git rev-parse --show-toplevel)"
REPO=$PWD
GUIDE=$REPO/$(find developer -path '*/2026-12-30-web-admin-daily/demo.md')
DEMO=$(mktemp -d)
WEB_PORT=24843 NNTP_PORT=24563 STARTTLS_PORT=24119
DOWN_PORT=24564 DOWN_STARTTLS_PORT=24120
password() { head -c 400 /dev/urandom | LC_ALL=C tr -dc a-z0-9 | head -c 12; }
KRIS_PASSWORD=$(password)
GUEST_PASSWORD=$(password)
UP_PASSWORD=$(password)
DOWN_PASSWORD=$(password)
export NNTP_PORT UP_PASSWORD
git --no-pager log -1 --format=%h
```

**2. gonn,** built from this checkout. In this shell, `gonn` then stands for the new program with the site `here`:

```sh
go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
```

```sh
gonn() { "$DEMO/gonn" --site "$DEMO/here" "$@"; }
gonn init >init.log
sed -i.bak -e 's/^path-identity: .*/path-identity: here.example/' \
  -e "s/127.0.0.1:1563/127.0.0.1:$NNTP_PORT/" \
  -e "s/127.0.0.1:1119/127.0.0.1:$STARTTLS_PORT/" \
  -e "s/127.0.0.1:8443/127.0.0.1:$WEB_PORT/" \
  -e '/^web:/,/^search:/s/: false/: true/' here/site.yaml
printf 'controls:\n  gpg: "off"\n' >>here/site.yaml
"$DEMO/gonn" serve --site "$DEMO/here" >here.log 2>&1 &
HERE_PID=$!
while kill -0 $HERE_PID && ! grep -q '^gonn ready' here.log; do sleep 0.2; done
grep '^gonn ready' here.log || tail -n 5 here.log
```

```text
gonn ready
```

If other lines stand there, the last one says what is wrong, for example a port that is taken. The edit of `site.yaml` switches on the web port, with `/admin/` and the newsreader. It switches off the check of signatures, so that the demo is the same with and without GnuPG.

**3. The program that plays `up.example`.** It sends one article, whose text it reads from standard input. It is at the [end of this guide](#the-program-that-sends-articles), and this block takes it from there:

```sh
sed -n '/^```go$/,/^```$/p' "$GUIDE" | sed '1d;$d' >news.go
go build -o news news.go && ls news
```

```text
news
```

**4. The site.** It has four groups, a login for `up.example`, an admin `kris` with full access, and an admin `guest` with read-only access:

```sh
gonn group add local.test
gonn group add local.talk
gonn group add local.old
gonn group add alt.coffee
printf '%s\n' "$UP_PASSWORD" | gonn peer inbound set up.example upstream --password-file -
printf '%s\n' "$KRIS_PASSWORD" | gonn admin add kris --password-file -
printf '%s\n' "$GUEST_PASSWORD" | gonn admin add guest --read-only --password-file -
gonn admin list
```

```text
local.test
local.talk
local.old
alt.coffee
up.example
guest	enabled	read-only
kris	enabled	full
```

**5. What waits for you.** `up.example` sends three `newgroup` messages, a `checkgroups`, and articles for three groups that the site does not carry:

```sh
./news -groups local.test,local.recipes -control 'newgroup local.recipes' -id recipes <<'EOF'
For your newsgroups file:
local.recipes  What to cook.
EOF
./news -groups local.test,local.garden -control 'newgroup local.garden' -id garden </dev/null
./news -groups local.test,local.films -control 'newgroup local.films' -id films </dev/null
./news -groups local.test -control 'checkgroups local #2026123001' -id checkgroups <<'EOF'
local.garden  Plants.
local.music  Songs.
local.recipes  What to cook.
local.talk  Talk. (Moderated)
local.test  Tests.
local.trains  Trains.
EOF
```

```sh
for group in alt.tea odd.first odd.second; do
  for author in ann bob carl; do
    echo Hello | ./news -groups $group -from $author -subject "About $group"
  done
done
sleep 2; gonn group control list; gonn stats | grep proposals
```

Both blocks together print 13 lines with `235 Article transferred`. Then there are 4 messages and 6 proposals: the 3 groups of the `newgroup` messages, and those 3 of the articles.

```text
pending: 4 of at most 10000
<checkgroups@up.example>	checkgroups local #2026123001	unsigned
<recipes@up.example>	newgroup local.recipes	unsigned	What to cook.
<garden@up.example>	newgroup local.garden	unsigned
<films@up.example>	newgroup local.films	unsigned
group proposals: 6
```

## 1. Log in, and see what waits

This prints the address and the passwords for the browser. They are throwaway values:

```sh
echo "Open:  https://localhost:$WEB_PORT/admin/"
echo "kris:  $KRIS_PASSWORD"
echo "guest: $GUEST_PASSWORD"
```

1. Open the address. The browser warns, since gonn made the certificate itself. Go on all the same: in Chrome with **Advanced** and **Proceed to localhost**.
2. Log in as `kris`.

**You see** the page **Overview**. The large line says "Nothing is wrong", and below it "2 things wait for your decision": 4 control messages, and 6 groups that the site does not carry. The site at the top is `here.example`.

New in the menu are **Groups**, **Control messages**, **Unknown groups** and **Reader accounts**.

## 2. Control messages, and one that somebody else decided on

1. In the menu, press **Control messages**.

   **You see** four messages. Each is marked "Unsigned", and the column **Approving it** says what it would do.
2. Press **newgroup local.recipes**.

   **You see** that it has no signature, that approving it adds `local.recipes` with the description "What to cook.", who sent it, and its text.
3. Press **Approve without proof**.

   **You see** "Approved. You carry local.recipes now."
4. Press **All messages**. Tick **newgroup local.garden** and **newgroup local.films**. The page says "2 selected". Leave it as it is.
5. Now another operator decides on one of the two with a command:

   ```sh
   gonn group control ignore '<films@up.example>'
   ```

6. Back in the browser, press **Approve…**. The question names both groups. Press **Approve**.

   **You see** "1 message approved, 1 not", and why: `newgroup local.films` "no longer waits. Somebody else decided on it", or one of two other reasons. gonn decided on each by itself, and did not act on the old view.

The catalogue has the two groups that you approved, and not the third:

```sh
gonn group list
```

```text
alt.coffee	unmoderated
local.garden	unmoderated
local.old	unmoderated
local.recipes	unmoderated	What to cook.
local.talk	unmoderated
local.test	unmoderated
```

## 3. A checkgroups, with only some of its changes

1. In the list, press **checkgroups local #2026123001**.

   **You see** how many groups gonn would add, remove and change: add 2, remove 1, change the moderation of 1, and the descriptions of 3.
2. Press **Choose the changes**.

   **You see** the changes in four parts. All are ticked but the removal of `local.old`.
3. Under **Groups to add**, untick **local.trains**.
4. Under **Groups to remove**, tick **local.old**. The line at the end now says "6 of 7 changes ticked, 1 left out" and "1 group will be removed".
5. Press **Apply 6 changes…**.

   **You see** a question. It says that the message is not proven to be genuine, names `local.old` as removed, says what removing means, and that 1 of 2 groups to add is left out. gonn records the serial, so what you left out comes up again only with a newer checkgroups.
6. Press **Apply 6 changes**.

   **You see** "6 changes made", and that 1 change was left out.

The catalogue is as you chose, and the journal says who removed `local.old`. The entry of the checkgroups names the removed groups first:

```sh
gonn group list
gonn group control list
gonn admin log --about local.old
```

```text
alt.coffee	unmoderated
local.garden	unmoderated	Plants.
local.music	unmoderated	Songs.
local.recipes	unmoderated	What to cook.
local.talk	moderated (wrapped)	Talk.
local.test	unmoderated	Tests.
pending: 0 of at most 10000
applied checkgroups local #2026123001
2026-12-30T12:23:03Z	kris	controlmsg.apply-checkgroups	<checkgroups@up.example>, local.old, local.music, local.garden, local.talk, local.test	add=1 remove=1 moderate=1 describe=3 left-out=1	done
2026-12-30T12:22:51Z	command	group.add	local.old	moderated=false	done
```

## 4. Unknown groups

1. In the menu, press **Unknown groups**.

   **You see** `alt.tea`, with its 3 articles, 3 authors and the peer `up.example`. gonn proposes to create it, since the site carries groups in `alt`.
2. Press the Enter key. It takes what gonn proposes.

   **You see** "created alt.tea", and the next group, `odd.first`. gonn proposes to junk all of `odd`, and the page names the two groups that this covers: `odd.first` and `odd.second`.
3. Press the Enter key again.

   **You see** "added odd.*; added odd", and "No group waits for your decision": one answer was enough for both groups.
4. At the top of the page, press **The junk list**.

   **You see** the patterns `odd.*` and `odd`, and below them the exclusions to send to your upstream.
5. Next to `odd.*`, press **Remove**, and then next to `odd` too.

   **You see** "The junk list is empty." gonn can propose these groups again when new articles for them come.

```sh
gonn group show alt.tea
gonn group junk list
gonn admin log --by kris --limit 4
```

```text
alt.tea
description: none
moderation: unmoderated
articles: by rule default to metabuf default
peers that get it: none
the junk list is empty
2026-12-30T12:25:13Z	kris	group.junk.remove	odd	-	done
2026-12-30T12:25:12Z	kris	group.junk.remove	odd.*	-	done
2026-12-30T12:25:11Z	kris	group.unknown.junk	odd.first	what=hierarchy	done
2026-12-30T12:25:10Z	kris	group.unknown.create	alt.tea	-	done
```

## 5. A group: changed meanwhile, and a file that is not loaded

**Somebody else changes the group while you look at it:**

1. In the menu, press **Groups**. Type `music` in the filter, and press **local.music**.

   **You see** where its articles are stored, and which peers get it.
2. In **Description**, type `Songs and scores.` in place of what is there. Do not save it yet.
3. In the shell, change the same thing:

   ```sh
   gonn group describe local.music 'All about music.'
   ```

4. In the browser, press **Save the description**.

   **You see** "This was changed meanwhile", with the description before, "Songs.", and now, "All about music." Nothing was saved, and your text is still in the field.
5. You still want yours, so press **Save the description** again.

   **You see** "Saved."

**Somebody edits `groups.yaml` by hand and does not load it:**

6. In the shell, add a group with an editor, here with `printf`:

   ```sh
   printf '  - name: local.byhand\n    moderated: false\n' >>here/groups.yaml
   ```

7. In the browser, press **Groups** in the menu, and then **Add a group…**. Type the name `local.chess`, and press **Add the group**.

   **You see** that gonn refuses it: `groups.yaml` "has changes that are not loaded yet; run gonn reload, or undo them". Otherwise your edit would be lost. The name is still in the field.
8. A command is refused in the same way. Then load the edit:

   ```sh
   gonn group add local.chess
   gonn reload
   ```

   ```text
   gonn: /…/here/groups.yaml has changes that are not loaded yet; run gonn reload, or undo them
   reloaded site configuration
   ```

9. In the browser, press **Add the group** again.

   **You see** the page of `local.chess`.

Both groups are there, and so is your description:

```sh
gonn group list
```

```text
alt.coffee	unmoderated
alt.tea	unmoderated
local.byhand	unmoderated
local.chess	unmoderated
local.garden	unmoderated	Plants.
local.music	unmoderated	Songs and scores.
local.recipes	unmoderated	What to cook.
local.talk	moderated (wrapped)	Talk.
local.test	unmoderated	Tests.
```

## 6. A reader

1. In the menu, press **Reader accounts**, and then **Add a reader**.
2. Type the name `ann`. In **May read and post to**, type `local.*,!local.talk`.

   **You see** while you type how many groups match, at the end 6, with their names.
3. Leave **Make up a strong one, and show it once** as it is, and press **Add the reader**.

   **You see** the new password. gonn shows it only this once. Press **Copy**.
4. Open a private window, and in it the newsreader. This prints its address:

   ```sh
   echo "https://localhost:$WEB_PORT/readers/"
   ```

   Log in there as `ann`, with the password that you copied.

   **You see** the 6 groups to choose from. `local.talk` is not among them. Leave the window open.
5. In the window of `kris`, press **The account of ann**, then **Disable…**, and in the question **Disable the reader**.

   **You see** the state "Disabled: cannot log in".
6. In the window of `ann`, load the page again.

   **You see** the login: the session has ended. The right password is refused too.
7. In the window of `kris`, press **Remove…**.

   **You see** what would be lost, and that you have to type the name. Press **Cancel**. Then press **Enable**.

```sh
gonn reader list
gonn admin log --about ann
```

```text
ann	enabled	local.*,!local.talk
2026-12-30T12:25:38Z	kris	user.enable	ann	-	done
2026-12-30T12:25:34Z	kris	user.disable	ann	-	done
2026-12-30T12:25:20Z	kris	user.add	ann	groups=local.*,!local.talk	done
```

## 7. A peer

**1. The other site.** It takes a feed from `here.example`, with a login for it:

```sh
gonn_down() { "$DEMO/gonn" --site "$DEMO/down" "$@"; }
gonn_down init >init-down.log
sed -i.bak -e 's/^path-identity: .*/path-identity: down.example/' \
  -e "s/127.0.0.1:1563/127.0.0.1:$DOWN_PORT/" \
  -e "s/127.0.0.1:1119/127.0.0.1:$DOWN_STARTTLS_PORT/" down/site.yaml
"$DEMO/gonn" serve --site "$DEMO/down" >down.log 2>&1 &
DOWN_PID=$!
while kill -0 $DOWN_PID && ! grep -q '^gonn ready' down.log; do sleep 0.2; done
grep '^gonn ready' down.log || tail -n 5 down.log
```

```sh
gonn_down group add local.recipes
printf '%s\n' "$DOWN_PASSWORD" | gonn_down peer inbound set here.example here --password-file -
echo "Host and port: localhost:$DOWN_PORT"
echo "Login name:    here"
echo "Password:      $DOWN_PASSWORD"
```

The last three lines are what the other operator would send you.

**2. Set up the feed.** In the browser:

1. In the menu, press **Peers**, and then **Add a peer**. Leave the two choices at the top.
2. Type the name `down.example`, and **Host and port**, **Login name** and **Password** from the shell.
3. Tick **Begin paused**, and press **Set up the feed**.

   **You see** "The peer down.example is there", and that gonn sends it nothing until you have chosen its groups.
4. Press **Choose its groups**. In **Limit**, type `local.*`, and press **Save the limit**. In **Request**, type `local.recipes`, and press **Save the request**.

   **You see** under **Groups that it gets** that 1 group matches: `local.recipes`.

**3. The certificate.** The other gonn has made its own, which nothing trusts yet. This is one of the few things that need a command, since gonn reads a file. A certificate from a public CA would not need it:

```sh
gonn peer outbound set down.example --tls-ca "$DEMO/down/tls/cert.pem"
```

**4. An article.** `up.example` sends one for `local.recipes`:

```sh
echo 'Boil water.' | ./news -groups local.recipes -subject Tea -id tea
```

5. In the browser, press **State and charts of down.example** at the top of the page.

   **You see** within 10 seconds "1 article waiting", and that the feed to it is paused.
6. Press **Resume** next to **Feed to it**.

   **You see** "The feed to it goes on." Within 10 seconds, the queue has "0 articles waiting".

The article is at the other site:

```sh
gonn_down stats | grep '^articles accepted:'
```

```text
articles accepted: 1
```

**5. The stored password goes nowhere else.**

7. Press **Change the settings**. In **Host and port**, change the port to `9`, so that it says `localhost:9`. Press **Save the feed**.

   **You see** that nothing was saved, and at **Password** "Type the password again. gonn does not send the stored one to another place."

**6. Pause and remove it.**

8. Press **State and charts of down.example**, and then **Pause** next to **Feed to it**.

   **You see** that the feed is paused, and that new articles wait in the queue.
9. `up.example` sends another article:

   ```sh
   echo 'Boil an egg.' | ./news -groups local.recipes -subject Eggs -id eggs
   ```

10. When the page says "1 article waiting", press **Remove the peer…**.

    **You see** what is lost: its 1 waiting article. The button **Remove the peer** does nothing yet.
11. Type `down.example`, and press **Remove the peer**.

    **You see** "This peer was removed", and where its directory is now.

```sh
gonn peer list
gonn admin log --about down.example
```

```text
up.example	inbound
2026-12-30T12:28:15Z	kris	peer.remove	down.example	-	done
2026-12-30T12:28:04Z	kris	peer.pause	down.example	direction=outbound	done
2026-12-30T12:27:42Z	kris	peer.resume	down.example	direction=outbound	done
2026-12-30T12:27:41Z	command	peer.outbound.set	down.example	tls-ca=/…/down/tls/cert.pem	done
2026-12-30T12:27:39Z	kris	peer.subscription.request	down.example	patterns=local.recipes	done
2026-12-30T12:27:39Z	kris	peer.subscription.limit	down.example	patterns=local.*	done
2026-12-30T12:27:38Z	kris	peer.outbound.set	down.example	address=localhost:24564 username=here tls-mode=implicit tls-name="" connections=4 paused=true	done
```

## 8. A read-only account sees none of it

1. Close the private window of `ann`. Open a new one, go to the address of the admin interface, and log in as `guest`.

   **You see** `guest, read-only` at the top. The menu has only **Overview**, **Feed**, **Peers**, **Storage**, **Readers** and **Searches**.
2. Press **Peers**, and then **up.example**.

   **You see** that its feed to this site is on, but no login, no settings and no button to pause or remove it.
3. Put `#/groups` in place of what follows `/admin/v1/` in the address, and press Enter.

   **You see** "This page is for accounts with full access."

gonn refuses the calls too, not only the pages. This logs in as `guest` with `curl` and asks for the data behind each page, and tries to remove a group:

```sh
ADMIN=https://localhost:$WEB_PORT/admin
BUILD=$(curl -sSL --cacert here/tls/cert.pem "$ADMIN/" | sed -n 's|.*/assets/\([^"]*\)\.js".*|\1|p')
as_guest() {
  curl -sS --cacert here/tls/cert.pem -b guest.txt -c guest.txt -o answer.txt -w "%{http_code} $1\n" \
    -H "Gonn-Build: $BUILD" -H 'Content-Type: application/json' "$ADMIN/api/$@"
}
as_guest session --data "{\"name\":\"guest\",\"password\":\"$GUEST_PASSWORD\"}"
```

```text
200 session
```

```sh
for page in stats groups control-messages unknown junk-list reader-accounts peers journal; do
  as_guest $page
done
as_guest groups/local.test -X DELETE
cat answer.txt; echo
gonn group list | grep local.test
```

```text
200 stats
403 groups
403 control-messages
403 unknown
403 junk-list
403 reader-accounts
403 peers
403 journal
403 groups/local.test
{"error":{"code":"read_only","text":"Your account can only see the statistics."}}

local.test	unmoderated	Tests.
```

## 9. The journal has it all

In the window of `kris`, press **Journal** in the menu.

**You see** all that was done here, the latest first, by `kris` in the browser or by a command. The two tries to add `local.chess` before the reload are there as **Failed**, with the reason. No password is in it.

## Cleanup

Close the private window, and log out in the other one. Then stop both gonns and remove the scratch directory:

```sh
kill $HERE_PID $DOWN_PID
wait $HERE_PID $DOWN_PID
cd "$REPO" && rm -r "${DEMO:?}"
unset -f gonn gonn_down password as_guest
unset NNTP_PORT KRIS_PASSWORD GUEST_PASSWORD UP_PASSWORD DOWN_PASSWORD
ls "$DEMO"
```

`ls` says that there is no such directory. If the browser asked whether it should save a password, remove that too.

## The program that sends articles

```go
package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

func main() {
	groups := flag.String("groups", "", "the header Newsgroups")
	from := flag.String("from", "admin", "the name of the sender")
	subject := flag.String("subject", "Hello", "the header Subject")
	control := flag.String("control", "", "the header Control")
	id := flag.String("id", fmt.Sprint(time.Now().UnixNano()), "the left part of the Message-ID")
	flag.Parse()
	text, err := io.ReadAll(os.Stdin)
	check(err)
	certificate, err := os.ReadFile("here/tls/cert.pem")
	check(err)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(certificate)
	conn, err := tls.Dial("tcp", "127.0.0.1:"+os.Getenv("NNTP_PORT"), &tls.Config{RootCAs: roots, ServerName: "localhost"})
	check(err)
	in := bufio.NewReader(conn)
	answer := func() string {
		line, err := in.ReadString('\n')
		check(err)
		return strings.TrimSpace(line)
	}
	ask := func(text string) string {
		fmt.Fprint(conn, strings.ReplaceAll(text, "\n", "\r\n")+"\r\n")
		return answer()
	}
	answer()
	ask("AUTHINFO USER upstream")
	ask("AUTHINFO PASS " + os.Getenv("UP_PASSWORD"))
	name := "<" + *id + "@up.example>"
	reply := ask("IHAVE " + name)
	if strings.HasPrefix(reply, "335") {
		head := "Path: up.example!not-for-mail\nMessage-ID: " + name +
			"\nFrom: " + *from + "@up.example\nNewsgroups: " + *groups + "\nSubject: " + *subject +
			"\nDate: " + time.Now().UTC().Format(time.RFC1123Z)
		if *control != "" {
			head += "\nControl: " + *control
		}
		reply = ask(head + "\n\n" + strings.TrimSpace(string(text)) + "\n.")
	}
	fmt.Println(name, reply)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```
