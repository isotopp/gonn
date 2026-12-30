# Demo: the spam filter in the browser

Verified on 2026-12-30 on macOS 27.2.1, with gonn built from `epic/web-admin-spam` at `fce45e92`. The whole guide ran from setup to cleanup in Bash 3.2, in Bash 5.3 and in zsh 5.9, each time with a new site. A script took the blocks from this file and gave them to one shell in order, and did the clicks in a headless Chrome 157 at the points where they stand here. All blocks printed what is shown, and the pages said what is written here. On each run these differ: the times, the passwords, the number of articles at the stop in section 4, the last day of the rule `casino`, and the name of the scratch directory, which is shown as `/…`.

**Awaiting operator verification:** a real phone and VoiceOver, for which [the end](#checks-that-need-a-person) says what to do; the clicks by hand; blocks pasted into a terminal; the browser's warning about the certificate, which the script had switched off; another browser than Chrome for this guide; and Linux.

A gonn runs in a scratch directory on loopback. It is a site from before the spam filter: the filter only reports, and there is no buffer for copies of dropped articles. A small program plays two peers, `up.example` and `second.example`, that send articles. You begin with the first reports, and end with a filter that drops a flood, lets a good robot through, and only reports what a trusted peer sends. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Read the reports | US-01, US-02 |
| 2. A hit that is wrong: a rule that lets it through | US-02, US-04 |
| 3. Switch a check to `drop` | US-03 |
| 4. From a hit to a rule that drops | US-02, US-04 |
| 5. Another limit, and somebody else at work | US-03, US-04 |
| 6. A peer that is only reported | US-03 |
| 7. A read-only account | US-01 |
| 8. The way back, and the journal | US-03 |

The documentation, US-05, is in chapters [19](../../../docs/handbook/19-spam-filter.md) and [20](../../../docs/handbook/20-admin-interface.md#spam-filter-what-does-it-find) of the handbook.

## Prerequisites

- A checkout at the revision above or later, with Go to build it. The first block prints the revision that you have. The pages are in the repository already built.
- A browser that can open a private window.
- Three free TCP ports on loopback: 24763, 24764 and 24765. If one is taken, change it in the first block.
- 5 GB of free disk space where `mktemp -d` makes its directories.
- Bash or zsh in a terminal, without variables that begin with `GONN_`: they would change the site. Paste each block into the same shell, in order.

The demo touches nothing outside its scratch directory. Do it in one go: a flood is over when it was quiet for two hours. When gonn starts in the background or ends, the shell prints a line about the job, which is left out below.

## Setup

**1. The values.** Paste this in the checkout. The passwords are made up here, only for this demo:

```sh
cd "$(git rev-parse --show-toplevel)"
REPO=$PWD
GUIDE=$REPO/$(find developer -path '*/2026-12-30-web-admin-spam/demo.md')
DEMO=$(mktemp -d)
WEB_PORT=24763 NNTP_PORT=24764 STARTTLS_PORT=24765
password() { head -c 400 /dev/urandom | LC_ALL=C tr -dc a-z0-9 | head -c 12; }
KRIS_PASSWORD=$(password)
GUEST_PASSWORD=$(password)
PEER_PASSWORD=$(password)
export NNTP_PORT PEER_PASSWORD
git --no-pager log -1 --format=%h
```

**2. gonn,** built from this checkout, and the program that plays the peers. That one is at the [end of this guide](#the-program-that-sends-articles):

```sh
go build -o "$DEMO/gonn" ./cmd/gonn && cd "$DEMO"
sed -n '/^```go$/,/^```$/p' "$GUIDE" | sed '1d;$d' >send.go
go build -o send send.go && ls gonn send
```

```text
gonn
send
```

**3. The site.** In this shell, `gonn` then stands for the new program with this site. The first `sed` takes the buffer for the group `spam` away, which a site from before the filter does not have. The second one switches on the web port with `/admin/`:

```sh
gonn() { "$DEMO/gonn" --site "$DEMO/site" "$@"; }
gonn init >init.log
sed -i.bak -E '/- name: spam$/,/(64 MiB|- spam$)/d' site/storage.yaml
rm site/storage/spam.cycbuff
sed -i.bak -e 's/^path-identity: .*/path-identity: here.example/' \
  -e "s/127.0.0.1:1563/127.0.0.1:$NNTP_PORT/" \
  -e "s/127.0.0.1:1119/127.0.0.1:$STARTTLS_PORT/" \
  -e "s/127.0.0.1:8443/127.0.0.1:$WEB_PORT/" \
  -e '/^web:/,/^search:/s/: false/: true/' site/site.yaml
printf 'controls:\n  gpg: "off"\n' >>site/site.yaml
"$DEMO/gonn" serve --site "$DEMO/site" >gonn.log 2>&1 &
GONN_PID=$!
while kill -0 $GONN_PID && ! grep -q '^gonn ready' gonn.log; do sleep 0.2; done
grep '^gonn ready' gonn.log || tail -n 5 gonn.log
```

```text
gonn ready
```

If other lines stand there, the last one says what is wrong, for example a port that is taken.

**4. Groups, peers and accounts.** `kris` has full access, and `guest` read-only access:

```sh
for name in archive books films gardens music talk test travel; do gonn group add local.$name; done
printf '%s\n' "$PEER_PASSWORD" | gonn peer inbound set up.example up --password-file -
printf '%s\n' "$PEER_PASSWORD" | gonn peer inbound set second.example second --password-file -
printf '%s\n' "$KRIS_PASSWORD" | gonn admin add kris --password-file -
printf '%s\n' "$GUEST_PASSWORD" | gonn admin add guest --read-only --password-file -
gonn admin list
```

```text
local.archive
local.books
local.films
local.gardens
local.music
local.talk
local.test
local.travel
up.example
second.example
guest	enabled	read-only
kris	enabled	full
```

**5. What came in so far.** First a large archive, so that a search through all articles takes some seconds. This takes about 15 seconds:

```sh
./send -many 800000 -groups local.archive
```

```text
800000 articles taken
```

Then what the filter reports: the same advertisement eight times, a FAQ that a robot posts to seven groups, and two articles in very many groups:

```sh
n=0
for group in books films gardens music talk test travel talk; do
  n=$((n + 1))
  echo 'Win a thousand every day with us. The first ten games are free! Only today: www.casino.example/win' |
    ./send -id win$n -groups local.$group -from "Joe <joe$n@mail.example>" -subject "Offer $n for you"
done
n=0
for group in books films gardens music talk test travel; do
  n=$((n + 1))
  echo 'These are the answers to the questions that new readers ask most. Please read them before your first post.' |
    ./send -id faq$n -groups local.$group -from 'FAQ Robot <faq@faq.example>' -subject "Welcome to local.$group"
done
clubs() { printf local.talk; for club in $(seq 2 $1); do printf ,club.no$club; done; }
echo 'All clubs meet at the lake in June. Bring something to eat.' |
  ./send -id fair -groups "$(clubs 16)" -from 'Eva <eva@club.example>' -subject 'The summer fair of all clubs'
echo '<p>Your invoice is ready.</p><script>alert("Hello")</script><img src="http://track.example/you.png"><a href="http://evil.example/">www.bank.example</a>' |
  ./send -id invoice -html -groups "$(clubs 30)" -from 'Your bank <bank@mail.example>' -subject "$(printf 'Invoice \342\200\256fdp.exe')"
```

This prints 17 lines with `235 Article transferred`: gonn took all of them.

## 1. Read the reports

This prints the address and the passwords for the browser. They are throwaway values:

```sh
echo "Open:  https://localhost:$WEB_PORT/admin/"
echo "kris:  $KRIS_PASSWORD"
echo "guest: $GUEST_PASSWORD"
```

1. Open the address. The browser warns, since gonn made the certificate itself. Go on all the same: in Chrome with **Advanced** and **Proceed to localhost**. Log in as `kris`.

   **You see** the page **Overview**. The large line says "Nothing is wrong", and below it "1 thing waits for your decision": "2 floods of spam run." Their articles get into the groups.
2. In the menu, press **Spam filter**.

   **You see** the two floods at the top: 3 articles over the limit and 2, both found by the check `body`, and "they get through". In the table **Checks**, all five are in the mode `report`. `body` has "5 reported" and `crosspost` "2 reported". The charts below begin two minutes after the start.
3. In the table **Checks**, press **body**.

   **You see** the page **Spam hits**, with the filter **Check** on `body`: "2 rows with 5 hits". Each flood is one row.
4. In the row "Offer 8 for you", press **3 hits since …**.

   **You see** the three hits, with 6, 7 and 8 articles against the limit of 5. gonn let the first five through without a hit, since it cannot know that more come.
5. Press **Clear filters**.

   **You see** two rows more. One is called "Invoice [U+202E]fdp.exe". The hidden character in it would turn the rest around, so that it reads as a PDF.
6. Press that row's subject.

   **You see** what became of the article, "Accepted, and is in local.talk.", and its text. No script ran, and no picture was loaded. Beside `www.bank.example` stands where it really leads, `http://evil.example/`. Neither is a link.

Nothing was changed yet, and the command says the same as the page:

```sh
gonn spam status
```

```text
CHECK      MODE    LAST DAY  LAST WEEK  LIMITS
crosspost  report  2         2          spam.crosspost-limit 14
binary     report  0         0          none
body       report  5         5          spam.body-limit 5, spam.body-followup-limit 10
sender     report  0         0          spam.sender-limit 20
host       report  0         0          spam.host-limit 20
hits of your rules: 0 in the last day, 0 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
flood since 2026-12-30 15:16:57: check body, from peer up.example, 3 articles, 0 dropped
flood since 2026-12-30 15:16:58: check body, from peer up.example, 2 articles, 0 dropped
```

## 2. A hit that is wrong: a rule that lets it through

The FAQ is no spam. With `drop`, two of its groups would not have got it.

**From the hit to the form:**

1. Press **All hits**, and then **Welcome to local.travel**.

   **You see** the FAQ, and below it **Make a rule** with the sender's address, the whole sender and the subject.
2. Leave **The sender's address** chosen, and press **A rule that lets them through…**.

   **You see** the form for a new rule, filled in: it looks at the sender, the pattern is `<faq@faq\.example>`, the action is **Accept**, and it is only for `local.travel`, the group of this article.
3. Type the name `faq`. In **Only in these groups**, type `local.*`, since the robot posts to all of them.

   **You see** that 8 groups match, with the first of their names.

**A wrong pattern:**

4. In **Pattern**, type a `(` in front of what is there.

   **You see** at once what is wrong, and the pattern once more with the place marked. **Go to the place** selects it in the field. Take the `(` away again.

**Try it before it counts:**

5. At the end of the page, under **Try it on one article**, type the Message-ID `<win8@up.example>`.

   **You see** "The rule does not fit", and the sender that it looked at. Type `<faq7@up.example>` in its place: "The rule fits", and the part that does is marked.
6. Press **Add the rule**.

   **You see** the question "Save it as “accept” now?", since this form of the rule was not tried on the stored articles. Press **Cancel**. Nothing was added.
7. Under **Try it on the stored articles**, press **Try the rule**.

   **You see** the seven articles of the FAQ at once, and the count of articles while gonn searches the rest. After some seconds it says "The rule fits 7 of 800,017 articles", and "This form of the rule counts as tried."
8. Press **Add the rule** again.

   **You see** no question this time, but "The rule faq is there".

```sh
gonn spam rule list
gonn spam test '<faq7@up.example>'
```

```text
NAME  ACTION  HITS  LAST HIT  UNTIL  GROUPS   FIELD  PATTERN             COMMENT
faq   accept  0     never     -      local.*  from   <faq@faq\.example>  like <faq7@up.example>
would pass: the rule faq accepts it
```

## 3. Switch a check to `drop`

**A no changes nothing:**

1. In the menu, press **Checks and limits**. Under **body**, choose **drop**, and press **Set the mode…**.

   **You see** the question "Set body to drop?". It says that the peers and the authors of dropped articles are not told, shows the latest hits, and asks "Make a buffer of 64 MiB on the disk for copies of dropped articles?" The FAQ is among the hits, since they are from before the rule.
2. Press **Cancel**.

   **You see** the mode at **report** again.

The site has the old mode, and no buffer, so `ls` finds nothing:

```sh
gonn config show | grep '^  body:'
ls site/storage | grep spam
```

```text
  body: report
```

**Somebody else sets a check to `drop` by hand,** so nobody is asked about the buffer:

```sh
sed -i.bak 's/^  crosspost: report/  crosspost: drop/' site/site.yaml
gonn reload
```

```text
reloaded site configuration
warning: gonn keeps no copies of dropped articles: article storage has no metabuf spam with an active buffer; use gonn spam mode crosspost drop, which makes the buffer
```

3. In the menu, press **Spam filter**.

   **You see** "gonn drops articles and keeps no copies of them." Press **Make the buffer for the copies** beside it.

   **You see** the page **Checks and limits**, with a notice that names the check `crosspost`.
4. Press **Make the buffer…**, and in the question **Make the buffer**.

   **You see** "gonn keeps copies now", and "made buffer spam of 64 MiB".
5. That check should only report. Under **crosspost**, choose **report**, and press **Set the mode**.

   **You see** "Saved. It holds from the next article on."

**Now drop the flood:**

6. Under **body**, choose **drop** again, and press **Set the mode…**.

   **You see** the same question, but nothing about a buffer: "The group spam keeps a copy of each for a while, which only you see."
7. Press **Set to drop**.

   **You see** "body drops articles now", and what to do tomorrow.

Both senders go on. The peer gets the same reply for each, so it does not learn what was dropped:

```sh
echo 'Win a thousand every day with us. The first ten games are free! Only today: www.casino.example/win' |
  ./send -id win9 -groups local.books -from 'Joe <joe9@mail.example>' -subject 'Offer 9 for you'
echo 'These are the answers to the questions that new readers ask most. Please read them before your first post.' |
  ./send -id faq8 -groups local.archive -from 'FAQ Robot <faq@faq.example>' -subject 'Welcome to local.archive'
gonn spam show '<win9@up.example>' | head -n 1
gonn spam show '<faq8@up.example>' | head -n 1
```

```text
<win9@up.example> 235 Article transferred
<faq8@up.example> 235 Article transferred
<win9@up.example>: dropped, with a copy in the group spam
<faq8@up.example>: accepted, and is in local.archive
```

8. In the menu, press **Spam hits**.

   **You see** "Offer 9 for you" on top, with "1 of 4 dropped". Press it.

   **You see** "Dropped, with a copy in the group spam.", and the text of the copy.

## 4. From a hit to a rule that drops

The sender of the flood writes another text each time now. Only the address stays:

```sh
n=0
while read -r text; do
  n=$((n + 1))
  echo "$text" | ./send -id wave$n -groups local.talk -from "Max <max$n@mail.example>" -subject "Hi, number $n"
done <<'EOF'
My neighbour stopped working last month, and she told me why: www.casino.example/win
Did you know that nobody here has to be poor? Read this today: www.casino.example/win
I was not sure at first, but the money really came on Friday. www.casino.example/win
Before you pay your next bill, take one minute for this page: www.casino.example/win
The best evening of my whole year began with one small click. www.casino.example/win
EOF
```

This prints five lines with `235 Article transferred`.

1. In the menu, press **Spam hits**. In **What became of an article?**, type `wave3@up.example`, and press **Look it up**.

   **You see** "Accepted, and is in local.talk.", and that the filter has no hits for it. The check cannot see that these belong together. A rule can.
2. Press **All hits**, and then **Offer 9 for you**. This hit of the first wave names the same address.
3. Under **Make a rule**, choose **An address in the text: www.casino.example/win**, and press **A rule that drops them…**.

   **You see** the form with the pattern for exactly this address, and the action **Drop**.
4. Type the name `casino`. In **Last day**, choose a day next month, since floods end and nobody remembers such a rule.

**A try that you stop.** Perhaps a simpler pattern would do:

5. In **Looks at**, choose **The text**, and in **Pattern**, type `win`. Press **Try the rule**, and as soon as you see hits, press **Stop** below it. You have about five seconds.

   **You see** "Stopped by kris", how many articles gonn had looked at, and that this does not count as tried. The pattern is no good: it hits more than half of the archive. If gonn was faster than you, press **Try the rule** once more.
6. Press **Add the rule**.

   **You see** the question "Save it as “drop” now?", since the try did not come to its end. Press **Cancel**.

**The right pattern:**

7. In **Looks at**, choose **Each web address in the text**, and in **Pattern**, type `casino\.example`. Press **Try the rule**, and wait for the end.

   **You see** "The rule fits 13 of 800,023 articles": the first eight of one wave and the five of the other, and nothing else. The ninth was dropped, and copies are left out.
8. Press **Add the rule**.

   **You see** no question, but "The rule casino is there".

The next one does not get in, though its text is new:

```sh
echo 'Only for friends, and only this week, so do not tell anybody: www.casino.example/win' |
  ./send -id wave6 -groups local.talk -from 'Max <max6@mail.example>' -subject 'Hi, number 6'
gonn spam show '<wave6@up.example>' | head -n 3
```

```text
<wave6@up.example> 235 Article transferred
<wave6@up.example>: dropped, with a copy in the group spam
TIME                 CHECK        COUNT  ACTION  ARTICLE  FROM
2026-12-30 15:17:54  rule casino  -      drop    dropped  peer up.example
```

9. In the menu, press **Spam rules**.

   **You see** both rules. `casino` has 1 hit, and so has `faq`: the article for `local.archive` in section 3.

## 5. Another limit, and somebody else at work

**What another limit would have meant.** The fair of all clubs was no spam, and was in 16 groups:

1. In the menu, press **Checks and limits**. Look at **Groups in one article** under **crosspost**. The limit is 14, and below it stands "gonn remembers 2 hits above it."
2. Type `20`.

   **You see** "Of the 2 hits that gonn remembers, 1 is above 20 and would still be one." The fair would pass, and the false invoice in 30 groups would not.
3. Type `10`.

   **You see** that gonn has no numbers for a lower limit. Type `20` again, and do not save it yet.

**The form is out of date now,** since somebody edits another limit by hand and loads it:

```sh
sed -i.bak 's/^  host-limit: 20/  host-limit: 40/' site/site.yaml
gonn reload && echo loaded
```

```text
reloaded site configuration
loaded
```

4. In the browser, press **Set the limit** below your `20`.

   **You see** "This was changed meanwhile", with the limit of `host` before, 20, and now, 40. Nothing was saved, and your `20` is still in the field.
5. That does not touch yours, so press **Set the limit** again.

   **You see** "Saved. It holds from the next article on."

**An edit by hand that is not loaded.** Somebody adds a rule to the file, and forgets the reload:

```sh
printf '  - name: poker\n    field: subject\n    pattern: poker\n    action: report\n' >>site/spam-rules.yaml
```

6. In the menu, press **Spam rules**, and then **faq**. In **Comment**, type `The robot of the FAQ`, and press **Save the rule**.

   **You see** that gonn refuses it: `spam-rules.yaml` "has changes that are not loaded yet; run gonn reload, or undo them". Otherwise your save would lose the new rule. What you typed is still there.
7. Load the edit:

   ```sh
   gonn reload
   ```

   ```text
   reloaded site configuration
   ```

8. In the browser, press **Save the rule** again.

   **You see** "The rule is saved". The rule finds the same as before, so there is no question, and it keeps its count of hits.

Nobody's change is lost, and an article in 16 groups is no hit any more:

```sh
gonn config show | grep -E '^  (crosspost|host)-limit: [24]0'
gonn spam rule list | cut -c 1-20
echo 'The clubs meet again in July, at the same place.' |
  ./send -id fair2 -groups "$(clubs 16)" -from 'Eva <eva@club.example>' -subject 'The next fair'
gonn spam show '<fair2@up.example>' | head -n 2
```

```text
  crosspost-limit: 20
  host-limit: 40
NAME    ACTION  HITS
faq     accept  1
casino  drop    1
poker   report  0
<fair2@up.example> 235 Article transferred
<fair2@up.example>: accepted, and is in local.talk
the spam filter has no hits for it in its list
```

## 6. A peer that is only reported

You trust `second.example`, and want all that it sends.

1. In the menu, press **Checks and limits**. At the end, under **Peers**, press **Only report** beside `second.example`.

   **You see** "The articles of second.example are only reported from now on."

The advertisement comes from there too. gonn takes it, although the rule `casino` drops such articles:

```sh
echo 'You asked for a tip, and here it is, from me to you alone: www.casino.example/win' |
  ./send -peer second -id tip1 -groups local.test -from 'Tom <tom@second.example>' -subject 'A tip'
gonn spam show '<tip1@second.example>' | head -n 1
```

```text
<tip1@second.example> 235 Article transferred
<tip1@second.example>: accepted, and is in local.test
```

2. In the menu, press **Spam hits**, and choose **second.example** in the filter **Peer**.

   **You see** the hit of the rule `casino`: "let in", and below it "says report". For this peer gonn takes each `drop` as a `report`.
3. In the menu, press **Checks and limits**, and press **Check** beside `second.example`.

   **You see** "The checks and rules hold for second.example again."

```sh
echo 'And here is another tip, which nobody else has got from me: www.casino.example/win' |
  ./send -peer second -id tip2 -groups local.test -from 'Tom <tom@second.example>' -subject 'Another tip'
gonn spam show '<tip2@second.example>' | head -n 1
```

```text
<tip2@second.example> 235 Article transferred
<tip2@second.example>: dropped, with a copy in the group spam
```

## 7. A read-only account

1. Open a private window, go to the address of the admin interface, and log in as `guest`.

   **You see** `guest, read-only` at the top. The menu has **Spam filter**, but not **Spam hits**, **Spam rules** or **Checks and limits**.
2. Press **Spam filter**.

   **You see** the numbers of each check, and for the rules "3 in all" and their hits. There is no link to a hit and no name of a rule, since a name can say whom the rule is about.
3. In the address, put `#/spam/rules` in place of the `#` and what follows it, and press Enter.

   **You see** "This page is for accounts with full access."

Close the private window.

## 8. The way back, and the journal

1. In the window of `kris`, under **body** on the page **Checks and limits**, press **Fill in the default: report**, and then **Set the mode**.

   **You see** "Saved. It holds from the next article on." This way needs no question.
2. In the menu, press **Journal**.

   **You see** all changes of this demo, the latest first, by `kris` in the browser and by a command. The save of the rule `faq` before the reload is there as **Failed**, with the reason. The tries are not there, since they changed nothing. To make the buffer is there as "Set the spam filter to drop", for the check `crosspost`.

```sh
gonn spam status | grep -E '^(CHECK|body|crosspost|hits)'
gonn admin log --by kris | cut -f 3-
```

```text
CHECK      MODE    LAST DAY       LAST WEEK      LIMITS
crosspost  report  2              2              spam.crosspost-limit 20
body       report  6 (1 dropped)  6 (1 dropped)  spam.body-limit 5, spam.body-followup-limit 10
hits of your rules: 3 (2 dropped) in the last day, 3 (2 dropped) in the last week
config.set	spam.body	value=report	done
peer.spam	second.example	spam-filter=check	done
peer.spam	second.example	spam-filter=report	done
spam.rule.set	faq	comment="The robot of the FAQ"	done
spam.rule.set	faq	comment="The robot of the FAQ"	failed: /…/site/spam-rules.yaml has changes that are not loaded yet; run gonn reload, or undo them
config.set	spam.crosspost-limit	value=20	done
spam.drop	casino	field=url pattern=casino\.example action=drop comment="like <win9@up.example>" until=2027-01-29	done
spam.drop	spam.body	value=drop	done
config.set	spam.crosspost	value=report	done
spam.drop	spam.crosspost	value=drop	done
spam.rule.add	faq	field=from pattern=<faq@faq\.example> action=accept groups=local.* comment="like <faq7@up.example>"	done
```

## Checks that need a person

These were not done yet. Do them on the way through a run of this guide:

- **A real phone.** The site listens on loopback only. In setup 3, write `0.0.0.0:$WEB_PORT` in place of `127.0.0.1:$WEB_PORT`, and open `https://<address of the computer>:24763/admin/` on the phone. Others in your network can then reach the login too. Go through sections 1 and 3. **You should see** each table and question without a scroll sideways, and all its buttons.
- **VoiceOver,** in Safari on the Mac. Do steps 1 to 8 of section 2 and the first two of section 3 with the keyboard. **You should hear** the error in the pattern while you type, that the rule fits or does not, the end of the try, and the title and text of each question.

## Cleanup

Log out. Then stop gonn, and remove the scratch directory:

```sh
kill $GONN_PID
wait $GONN_PID
cd "$REPO" && rm -r "${DEMO:?}"
unset -f gonn password clubs
unset NNTP_PORT KRIS_PASSWORD GUEST_PASSWORD PEER_PASSWORD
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
	"math/rand/v2"
	"os"
	"strings"
	"time"
)

func main() {
	peer := flag.String("peer", "up", "who sends it: up or second")
	groups := flag.String("groups", "local.talk", "the header Newsgroups")
	from := flag.String("from", "Ann <ann@example.org>", "the header From")
	subject := flag.String("subject", "Hello", "the header Subject")
	id := flag.String("id", "", "the left part of the Message-ID")
	html := flag.Bool("html", false, "the text is HTML")
	many := flag.Int("many", 0, "send so many articles, each with a long text of its own")
	flag.Parse()
	certificate, err := os.ReadFile("site/tls/cert.pem")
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
	ask := func(line string) string {
		fmt.Fprint(conn, line, "\r\n")
		return answer()
	}
	article := func(name, from, subject, text string) string {
		kind := "text/plain"
		if *html {
			kind = "text/html"
		}
		return strings.ReplaceAll(fmt.Sprintf("Path: %s.example!not-for-mail\nMessage-ID: %s\nFrom: %s\nNewsgroups: %s\nSubject: %s\nDate: %s\n"+
			"MIME-Version: 1.0\nContent-Type: %s; charset=utf-8\n\n%s\n.\n",
			*peer, name, from, *groups, subject, time.Now().UTC().Format(time.RFC1123Z), kind, strings.TrimSpace(text)), "\n", "\r\n")
	}
	answer()
	ask("AUTHINFO USER " + *peer)
	if login := ask("AUTHINFO PASS " + os.Getenv("PEER_PASSWORD")); !strings.HasPrefix(login, "281") {
		check(fmt.Errorf("%s", login))
	}
	if *many == 0 {
		text, err := io.ReadAll(os.Stdin)
		check(err)
		name := "<" + *id + "@" + *peer + ".example>"
		reply := ask("IHAVE " + name)
		if strings.HasPrefix(reply, "335") {
			fmt.Fprint(conn, article(name, *from, *subject, string(text)))
			reply = answer()
		}
		fmt.Println(name, reply)
		return
	}
	// They go out without a wait for each answer.
	start := time.Now().UnixNano()
	go func() {
		out := bufio.NewWriterSize(conn, 1<<16)
		for n := range *many {
			name := fmt.Sprintf("<%d.%d@%s.example>", start, n, *peer)
			var text strings.Builder
			for word := range 50 {
				fmt.Fprintf(&text, "%s%c", words[rand.IntN(len(words))], " \n"[(word+1)%12/11])
			}
			_, err := fmt.Fprintf(out, "TAKETHIS %s\r\n%s", name, article(name, fmt.Sprintf("Author %d <author%d@example.org>", n, n), fmt.Sprintf("Note %d", n), text.String()))
			check(err)
		}
		check(out.Flush())
	}()
	taken := 0
	for range *many {
		if strings.HasPrefix(answer(), "239") {
			taken++
		}
	}
	fmt.Println(taken, "articles taken")
}

var words = strings.Fields("a about after again all and at bread but by come day every find for from garden get give go good great have help here " +
	"home house in is it know letter like line little long look make many more morning new night no not now of old on one or other our out " +
	"people place read river say see she small some street summer take tell than that the their them then there they thing this time to " +
	"today train tree two under up use very walk want was water way we week well what when which who will win winter with word work write year you")

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```
