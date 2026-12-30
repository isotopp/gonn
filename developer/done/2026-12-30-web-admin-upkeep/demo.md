# Demo: the upkeep of a site in the browser

gonn has its settings, the moderators list, the keys of control messages, the storage and the maintenance jobs in its web interface now. This guide goes through them as an operator would who does at the end of the year what was put off.

Verified on 2026-12-30 on macOS 27.2.1, with gonn built from `web-admin-upkeep/demo` at `2f426938`. The whole guide ran from its start to its cleanup in Bash 3.2, in Bash 5.3 and in zsh 5.9. Each time a program pasted the blocks as they stand here into an interactive shell, and did the steps in the browser in a headless Chrome 157. All blocks printed what is shown here, and the pages had all that is quoted here. On each run these differ: the times, the passwords, the free space, and the name of the scratch directory, which is shown as `/…`.

On macOS, Bash now and then printed a line `bash: child setpgid (…): Operation not permitted` between the others, in the last run of Bash 5.3 twice. It comes from the shell and not from gonn, and the commands did their work all the same.

**Awaiting operator verification:**

- the steps in the browser by hand, with the browser's warning about the certificate, which the program had switched off
- another browser than Chrome, and Linux
- a computer with GnuPG 1.4: that the notice on **Control keys** is gone, and that a message signed with an imported key takes effect. Here only the import was seen; `TestControlKeysInTheBrowser` has the rest, without GnuPG 1.4 with a stand-in for it.
- a mail server that takes the test message

gonn runs in a scratch directory on loopback, as the site `here.example`. A small program plays its peer `up.example`, which stays connected and sends articles. The stories are in [`user-stories.md`](user-stories.md).

| Scenario | Stories |
|---|---|
| 1. Settings: live, moved, refused, and edited by hand | US-01 |
| 2. The moderators list, the mail server and the message of the day | US-02 |
| 3. The key of a hierarchy | US-03 |
| 4. Storage of its own for one group, and its end | US-04 |
| 5. Expiry, and a check that is stopped | US-05 |
| 6. A read-only account sees none of it | |
| 7. The journal has it all | |

The documentation, US-06, is mostly in [chapter 20](../../../docs/handbook/20-admin-interface.md) of the handbook.

## Prerequisites

- A checkout at the revision above or later, with Go to build it. The first block prints the revision that you have. The pages are in the repository already built.
- A browser that can open a private window, `curl`, and the program `sqlite3`, which macOS has. Only scenario 5 needs it.
- Six free TCP ports on loopback: 25843, 25844, 25563, 25564, 25119 and 25587. If one is taken, change it in the first block, and in the steps that name it.
- 4 GB of free disk space where `mktemp -d` makes its directories.
- Bash or zsh in a terminal, without variables that begin with `GONN_`: they would change the site. Paste each block into the same shell, in order.
- GnuPG 1.4 is not needed. Scenario 3 says what is different if you have it as `gpg1`.

The demo touches nothing outside its scratch directory, and it sends no mail. When a program starts in the background or ends, the shell prints a line about the job, which is left out below.

## Setup

**1. The values.** Paste this in the checkout. The passwords are made up here, only for this demo:

```sh
cd "$(git rev-parse --show-toplevel)"
REPO=$PWD
GUIDE=$REPO/$(find developer -path '*/2026-12-30-web-admin-upkeep/demo.md')
DEMO=$(mktemp -d)
WEB_PORT=25843
NNTP_PORT=25563 NEW_NNTP_PORT=25564 STARTTLS_PORT=25119
CLOSED_PORT=25587
password() { head -c 400 /dev/urandom | LC_ALL=C tr -dc a-z0-9 | head -c 12; }
KRIS_PASSWORD=$(password)
GUEST_PASSWORD=$(password)
UP_PASSWORD=$(password)
export NNTP_PORT UP_PASSWORD
git --no-pager log -1 --format=%h
```

**2. gonn,** built from this checkout. In this shell, `gonn` then stands for the new program with the site of the demo:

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
  -e 's/# storage-interval: 1m/storage-interval: 2s/' \
  -e '/^web:/,/^search:/s/: false/: true/' here/site.yaml
GONN_MAIL_TIMEOUT=5s "$DEMO/gonn" serve --site "$DEMO/here" >here.log 2>&1 &
HERE_PID=$!
while kill -0 $HERE_PID && ! grep -q '^gonn ready' here.log; do sleep 0.2; done
grep '^gonn ready' here.log || tail -n 5 here.log
```

```text
gonn ready
```

If other lines stand there, the last one says what is wrong, for example a port that is taken. The edit of `site.yaml` switches on the web port, with `/admin/`. It also makes gonn count the articles in each buffer every 2 seconds in place of every minute, so that you need not wait in scenario 4. The variable `GONN_MAIL_TIMEOUT` is there for scenario 1.

**3. The program that plays `up.example`.** It is at the [end of this guide](#the-program-that-plays-upexample), and this block takes it from there:

```sh
sed -n '/^```go$/,/^```$/p' "$GUIDE" | sed '1d;$d' >news.go
go build -o news news.go && ls news
```

```text
news
```

**4. The site.** It has three groups, one of them moderated, a login for `up.example`, an admin `kris` with full access, and an admin `guest` with read-only access:

```sh
gonn group add local.test
gonn group add local.books
gonn group add local.review
gonn group moderate local.review true
printf '%s\n' "$UP_PASSWORD" | gonn peer inbound set up.example upstream --password-file -
printf '%s\n' "$KRIS_PASSWORD" | gonn admin add kris --password-file -
printf '%s\n' "$GUEST_PASSWORD" | gonn admin add guest --read-only --password-file -
gonn admin list
```

```text
local.test
local.books
local.review
local.review
up.example
guest	enabled	read-only
kris	enabled	full
```

**5. The peer.** It logs in, and stays connected in the background:

```sh
./news -stay &
UP_PID=$!
sleep 1
```

```text
up.example: 281 Authentication accepted
```

## 1. Settings

This prints the address and the passwords for the browser. They are throwaway values:

```sh
echo "Open:  https://localhost:$WEB_PORT/admin/"
echo "kris:  $KRIS_PASSWORD"
echo "guest: $GUEST_PASSWORD"
```

Open the address. The browser warns, since gonn made the certificate itself. Go on all the same: in Chrome with **Advanced** and **Proceed to localhost**. Log in as `kris`.

### A change that is live at once

| Do | See |
|---|---|
| In the menu, press **Settings**. | "74 settings" by section. Each has its value and where that comes from. `nntp.implicit-tls` says "from site.yaml; the default is 127.0.0.1:1563". |
| In **Search**, type `mail.timeout`. | "5 seconds", "from a variable; the default is 30 seconds", and "GONN_MAIL_TIMEOUT gives this value when gonn starts." |
| In **Search**, type `posts` in place of it. | "3 of 74" |
| Next to `reader.posts-per-hour`, press **Change**. Type `many`, and press **Save**. | gonn's reason at the field: "must be a positive integer, or 0 to turn it off". Nothing is saved. |
| Type `30`, and press **Save**. | "Saved.", and "from site.yaml; the default is 60" |

The running gonn has it, without a restart:

```sh
gonn config show --sources | grep -E 'reader.posts-per-hour|mail.timeout'
```

```text
reader.posts-per-hour                   30               site.yaml
mail.timeout                            5s               env
```

### A listener that somebody uses

`up.example` is connected to the port that you move now.

| Do | See |
|---|---|
| Search for `nntp.implicit`, press **Change**, type `127.0.0.1:25564`, and press **Save**. | A question. It says "Nobody can connect to 127.0.0.1:25563 any more.", and who would be hit: "Connected now: 1 peer that feeds gonn, and 0 readers over NNTP." |
| Press **Change it**. | "Saved." |

`up.example` still has its old connection, but a new one needs the new port:

```sh
kill -0 $UP_PID && echo 'up.example is still connected'
echo Hello | ./news -groups local.test
NNTP_PORT=$NEW_NNTP_PORT
echo Hello | ./news -groups local.test -id hello
```

```text
up.example is still connected
dial tcp 127.0.0.1:25563: connect: connection refused
<hello@up.example> 235 Article transferred
```

```sh
kill $UP_PID
```

### The listener that you use yourself

| Do | See |
|---|---|
| Search for `web.address`, press **Change**, type `127.0.0.1:25844`, and press **Save**. | The question says "You lose this page.", where it should then be, and the command that undoes it: "gonn config set web.address 127.0.0.1:25843" |
| Press **Change it and lose this page**. | "This page is cut off now", with the new address and the same command |
| Press the link `https://localhost:25844/admin/`. | The **Overview** at the new port. You are still logged in. |

Now undo it with that command:

```sh
gonn config set web.address 127.0.0.1:25843
```

```text
updated web.address
```

Open the first address again. You are still logged in there too.

### A setting that only the command changes

In **Settings**, search for `controls.gpg`. **You see** no button. In its place stands "Change it with gonn config set controls.gpg …" and why: "it names a file that gonn reads or a program that it runs".

The page is not what protects it. This logs in with `curl` as `kris`, with full access, and sends the change in the way of the page:

```sh
ADMIN=https://localhost:$WEB_PORT/admin
BUILD=$(curl -sSL --cacert here/tls/cert.pem "$ADMIN/" | sed -n 's|.*/assets/\([^"]*\)\.js".*|\1|p')
call() {
  curl -sS --cacert here/tls/cert.pem -b $1.txt -c $1.txt -o answer.txt -w "%{http_code} $2\n" \
    -H "Gonn-Build: $BUILD" -H 'Content-Type: application/json' "$ADMIN/api/${@:2}"
}
call kris session --data "{\"name\":\"kris\",\"password\":\"$KRIS_PASSWORD\"}"
```

```text
200 session
```

```sh
call kris settings/controls.gpg
MARK=$(sed 's/.*"mark":"\([^"]*\)".*/\1/' answer.txt)
call kris settings/controls.gpg -X PUT -H "Gonn-Mark: $MARK" --data '{"value":"/tmp/evil"}'
cat answer.txt; echo
gonn config show --sources | grep controls.gpg
gonn admin log --about controls.gpg
```

```text
200 settings/controls.gpg
422 settings/controls.gpg
{"error":{"code":"refused","text":"the web may not change controls.gpg: it names a file that gonn reads or a program that it runs"}}
controls.gpg                            gpg1             default
2026-12-30T13:00:04Z	kris	config.set	controls.gpg	value=/tmp/evil	failed: the web may not change controls.gpg: it names a file that gonn reads or a program that it runs
```

gonn refuses it with `422`, the setting is as it was, and the try is in the journal under the name of `kris`.

### An edit by hand

Somebody edits `site.yaml` with an editor, here with `sed`, and forgets to load it:

```sh
sed -i.bak 's/  crosspost-limit: 5$/  crosspost-limit: 3/' here/site.yaml
gonn config show --sources | grep articles.crosspost
```

```text
articles.crosspost-limit                5                site.yaml
```

| Do | See |
|---|---|
| Load the page again in the browser, and search for `articles.crosspost`. | The value in use is 5, and "site.yaml has 3. It takes effect with the next reload." |
| Search for `articles.max-bytes`, press **Change**, type `200000`, and press **Save**. | gonn refuses it, or the edit would be lost: "site.yaml has changes that are not loaded yet; run gonn reload, or undo them" |
| Press **Reload the files…**. | The question lists what changes: "articles.crosspost-limit from 5 to 3" |
| Press **Reload**. | "reloaded site configuration" |
| Press **Save** again. | "Saved." |

**An edit with a mistake** does no harm to the running site:

```sh
cp -p here/site.yaml good.yaml
echo 'webb: true' >>here/site.yaml
```

| Do | See |
|---|---|
| Load the page again. | "gonn cannot read site.yaml as it is now, so a reload fails and the settings here stay in use", with the line and "field webb is not known" |

```sh
mv good.yaml here/site.yaml
gonn reload
```

```text
reloaded site configuration
```

### The paths

Load the page again, and search for `paths`. **You see** the three directories of the site and its control socket, no button, and what moving one takes: "gonn does not move the files: stop it, move them, change the path in site.yaml and start it again."

## 2. Moderators, mail, and the message of the day

`local.review` is moderated, and its moderator should get the posts.

| Do | See |
|---|---|
| In the menu, press **Moderators**. Under **Where does a group's post go?**, type the group `local.review`. | "With the list in use": "local-review@moderators.isc.org", which is wrong for a local group |
| Put a new first line into **List**: `local.review reviews@here.example`. Press **Save the list**. | The mistake, with its line: "line 1 of the moderators list: want <patterns>:<address>" |
| Put a colon in place of the blank in that line. | Next to the address in use now "With what you typed": "reviews@here.example" |
| Press **Save the list**. | "Saved. It holds for the next post." |

Where gonn sends mail is a thing that only the commands change. This names a mail server on a port of this computer where nothing listens:

```sh
echo not-a-real-password >mail.pw && chmod 600 mail.pw
gonn config set mail.from news@here.example
gonn config set mail.username news
gonn config set mail.password-file "$DEMO/mail.pw"
gonn config set mail.server 127.0.0.1:$CLOSED_PORT
```

```text
updated mail.from
updated mail.username
updated mail.password-file
updated mail.server
```

| Do | See |
|---|---|
| In **Send a test message to**, type `reviews@here.example`, and press **Check the mail server**. | "Failed", and at which step and why: "connect to the mail server: dial tcp 127.0.0.1:25587: connect: connection refused" |
| In the menu, press **Message of the day**. Type `On 2 January gonn is down from 9 to 10.` | "As readers will see it", with the text |
| Press **Save the message**. | "Saved. Readers get it from now on." |

The commands say the same:

```sh
gonn moderators address local.review
gonn motd show
gonn mail check
```

```text
reviews@here.example
On 2 January gonn is down from 9 to 10.
gonn: connect to the mail server: dial tcp 127.0.0.1:25587: connect: connection refused
```

## 3. The key of a hierarchy

You have agreed with the keeper of `books.*` that signed control messages may change these groups. The key was made for this demo, and its secret half was thrown away. It is at the [end of this guide](#the-key-of-books). This prints it, so that you can copy it:

```sh
sed -n '/^-----BEGIN PGP/,/^-----END PGP/p' "$GUIDE"
```

| Do | See |
|---|---|
| In the menu, press **Control keys**. | Without `gpg1` on this computer, the page says "gonn cannot check signatures now, so no message takes effect by itself", and why: "executable file not found in $PATH". With it, that notice is not there. Below are the two keys that each new site has. |
| Press **Import a key…**. Paste the key into **Or its text**. In **Groups that the key is good for**, type `*`, and press **Look at the key**. | gonn refuses that: the pattern "is for all groups, also your local ones; name the hierarchies of the key" |
| Type `books.*,local.books` in place of `*`. | "1 group matches": `local.books` |
| Press **Look at the key**. | "Is this the right key?", with its fingerprint, "RSA 2048" and "Keeper of books.* (gonn demo)". Nothing is imported yet. The fingerprint should be `8358F53FCAC32F66F0CF6F3037D65182452B9F74`. |
| Press **Import this key**. | "Imported, and switched on:" |
| The keeper is away in January. In the box of this key, press **Switch off**. | "Off", and what that means: "It changes nothing by itself. The message waits for you, if it could change your groups." |

```sh
gonn group control key list
```

```text
5BB05288BF55194F667DC2AE16262825	on	de.*	RSA 1024	1996-05-18	de.admin.news.announce, <moderator@dana.de>
8358F53FCAC32F66F0CF6F3037D65182452B9F74	off	books.*,local.books	RSA 2048	2026-12-30	Keeper of books.* (gonn demo) <keeper@books.example>
8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7	on	comp.*,humanities.*,misc.*,news.*,rec.*,sci.*,soc.*,talk.*	RSA 4096	2021-03-14	news.announce.newgroups
```

## 4. Storage for one group

The articles of `local.books` should stay longer than the others. So they get a buffer of their own.

### Too little space

First somebody stages a buffer with a command, and mistypes the size:

```sh
gonn storage buffer add books1 --size 1000000GiB
```

```text
books1	1000000 GiB	member of metabuf books1	awaiting sync
```

| Do | See |
|---|---|
| In the menu, press **Storage**. | The browser has what the command staged: "Staged, not in effect yet", "New metabuf books" and "New buffer books1 of 977 TiB in metabuf books" |
| Press **Apply…**. | "gonn cannot apply this", with "too little space", and below it "Free now" and "Has to stay free". Nothing was changed. |
| Press **Close**. | |

The command refuses it too. A new command drops what is staged:

```sh
gonn storage sync
gonn storage discard
```

```text
gonn: too little space: the new buffers take 976.6 TiB, and the disk has room for 378.4 GiB above disk.min-free (GONN_MIN_FREE)
dropped the staged changes
```

Load the page again: the box is gone from there too.

### Metabuf, buffer, rule

| Do | See |
|---|---|
| Press **New metabuf…**. Type the name `books`, and press **Stage it**. | "Metabuf books is staged. It needs a buffer before a rule can send articles to it." |
| Next to `books`, press **Add a buffer…**. Type the name `books1` and the size `64`, choose **MiB**, and press **Stage it**. | "Buffer books1 is staged." |
| Press **New rule…**. Type the name `books`, and in **Takes** `local.books`. In **Goes to**, choose `books`. Press **Stage it**. | "Rule books is staged.", and "New rule books, at place 1: local.books to books" |

The command sees the staged rule as well. Nothing is in effect yet, and the directory of the buffers has no `books1`:

```sh
gonn storage rule list
ls here/storage | grep -c books1
```

```text
active
default	*	default
proposed (awaiting sync)
books	local.books	books
default	*	default
0
```

| Do | See |
|---|---|
| Press **Apply…**. | What gonn will do: "Makes buffer books1 of 64 MiB in metabuf books", "Space it takes", "Free now" and "Has to stay free" |
| Press **Apply**. | "Activate the planned storage", and soon "Done" and "synced storage configuration" |

`up.example` sends three articles for `local.books`, and one for `local.test`. Only the three are in the new buffer:

```sh
for title in Emma Ulysses Walden; do
  echo 'Worth reading.' | ./news -groups local.books -subject $title -id $title
done
echo Hello | ./news -groups local.test -id other
gonn storage buffer list books1
```

```text
<Emma@up.example> 235 Article transferred
<Ulysses@up.example> 235 Article transferred
<Walden@up.example> 235 Article transferred
<other@up.example> 235 Article transferred
Message-ID	Posted	Posting cutoff
<Emma@up.example>	2026-12-30T13:00:30Z	2027-03-30T13:00:30Z
<Ulysses@up.example>	2026-12-30T13:00:31Z	2027-03-30T13:00:31Z
<Walden@up.example>	2026-12-30T13:00:31Z	2027-03-30T13:00:31Z
```

Load the page again, and it has 3 articles in `books1` too.

### The end of a buffer

A year later, nobody reads `local.books` any more, and you want the space back.

| Do | See |
|---|---|
| Next to `books1`, press **Change…**, then **Retire…** and **Retire it**. | gonn refuses, since the rule still sends articles there: "redirect active storage rule "books" before retiring buffer "books1"" |
| Press **Cancel**, and then **Close**. Next to the rule `books`, press **Change…**, and then **Stage its removal**. | "Rule books goes: local.books to books" |
| Press **Apply…** and **Apply**. | "Done". New articles go to `default` from now on. |
| Next to `books1`, press **Change…**, **Retire…** and **Retire it**. | "Buffer books1 is retired. It takes no new articles." |
| Again **Change…**, and then **Drain…**. | "3 articles in it are lost at once. Nobody can bring them back." The button **Throw its articles away** does nothing yet. |
| Type `books1`, and press **Throw its articles away**. | "Drain a buffer: books1", "Done", "expired 3 article(s) in buffer books1", and the buffer is "ready for removal" |
| Again **Change…**, and then **Delete…**. Type `books1`, and press **Delete the buffer**. | "removed buffer books1" |
| Next to `books`, press **Remove…**, and then **Stage its removal**. | "The removal of metabuf books is staged." |
| Press **Apply…** and **Apply**. | `books` is gone. |

```sh
gonn storage buffer list
gonn storage rule list
ls here/storage | grep -c books1
```

```text
Metabuf	Member	Capacity	Write state	Retained articles
default	default	1 GiB	active	2
junk	junk	256 MiB	active	0
spam	spam	64 MiB	active	0
active
default	*	default
0
```

## 5. Maintenance and jobs

| Do | See |
|---|---|
| In the menu, press **Maintenance**, and then **Run expiry**. | "Done", and "Last run by hand:" with the time and what it cleared |
| Press **Check the stores**. | "metadata database ok" and "article store ok" |

The check of this small site takes no time, so there is nothing to watch. This makes the next one take a minute or more. It adds a table to the database with 4,000 rows, and a rule for them that takes long to check. It keeps one processor busy until the check ends or is stopped. **Never do that to a real site.**

```sh
ROWS="WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM c WHERE n<4000)"
sqlite3 here/storage/metadata.sqlite \
  "CREATE TABLE slow(n INTEGER CHECK(length(hex(randomblob(2000000)))>n))" \
  "PRAGMA ignore_check_constraints=ON" "$ROWS INSERT INTO slow SELECT n FROM c"
```

| Do | See |
|---|---|
| Press **Check the stores** again. | "Running", and at the top of the page "1 job is running" |
| In the menu, press **Overview**. | The line at the top is there too: the job goes on without the page. |
| Press **1 job is running**. | The page **Jobs**: the check runs, and the two jobs before it are "Done" |
| Press **Stop**. | "Stopped by kris", and how long it ran |
| In the menu, press **Maintenance**. | "Last run: Stopped", with "stopped by kris" |

Take the table away again. The stores are sound, and the journal has all three checks:

```sh
sqlite3 here/storage/metadata.sqlite 'DROP TABLE slow'
gonn storage check
gonn admin log --action storage.check
```

```text
metadata database ok, checked in 0s
article store ok, checked in 0s
2026-12-30T13:01:00Z	command	storage.check	-	metadata database ok, checked in 0s; article store ok, checked in 0s	done
2026-12-30T13:00:58Z	kris	storage.check	-	-	"stopped by kris: check metadata database \"/…/here/storage/metadata.sqlite\"\ncheck article store \"/…/here/storage/articles.pebble\": stopped by kris"
2026-12-30T13:00:51Z	kris	storage.check	-	metadata database ok, checked in 0s; article store ok, checked in 0s	done
```

## 6. A read-only account sees none of it

Open a private window, go to the address of the admin interface, and log in as `guest`.

| Do | See |
|---|---|
| Look at the menu. | Only **Overview**, **Feed**, **Peers**, **Storage**, **Readers** and **Searches** |
| Press **Storage**. | The charts, but no metabufs, no rules and no buttons |
| Put `#/settings` in place of what follows `/admin/v1/` in the address, and press Enter. | "This page is for accounts with full access." |

gonn refuses the calls too, those that show something and those that change something:

```sh
call guest session --data "{\"name\":\"guest\",\"password\":\"$GUEST_PASSWORD\"}"
for page in stats settings connected moderators motd control-keys storage storage/plan maintenance jobs journal; do
  call guest $page
done
```

```text
200 session
200 stats
403 settings
403 connected
403 moderators
403 motd
403 control-keys
403 storage
403 storage/plan
403 maintenance
403 jobs
403 journal
```

```sh
call guest reload --data '{}'
call guest settings/reader.posts-per-hour -X PUT --data '{"value":"1"}'
call guest motd/clear --data '{}'
call guest storage/discard --data '{"shown":""}'
call guest storage/buffers/default/drain --data '{}'
call guest maintenance/check --data '{}'
cat answer.txt; echo
```

```text
403 reload
403 settings/reader.posts-per-hour
403 motd/clear
403 storage/discard
403 storage/buffers/default/drain
403 maintenance/check
{"error":{"code":"read_only","text":"Your account can only see the statistics."}}
```

## 7. The journal has it all

In the window of `kris`, press **Journal** in the menu. **You see** each change of this demo, the latest first, by `kris` or by a command, with the ones that gonn refused as "Failed". The command has the same:

```sh
gonn admin log --by kris --limit 100 | cut -f 3,4,6 | sed 's/: .*//' | tr -d '"'
```

```text
storage.check	-	stopped by kris
storage.check	-	done
operator.expire	-	done
storage.sync	-	done
storage.metabuf.remove	books	done
storage.buffer.remove	books1	done
storage.buffer.drain	books1	done
storage.buffer.retire	books1	done
storage.sync	-	done
storage.rule.remove	books	done
storage.buffer.retire	books1	failed
storage.sync	-	done
storage.rule.set	books	done
storage.buffer.add	books1	done
storage.metabuf.add	books	done
controlkey.disable	8358F53FCAC32F66F0CF6F3037D65182452B9F74	done
controlkey.import	8358F53FCAC32F66F0CF6F3037D65182452B9F74	done
motd.set	-	done
mail.check	-	failed
moderators.set	-	done
moderators.set	-	failed
config.set	articles.max-bytes	done
reload	-	done
config.set	articles.max-bytes	failed
config.set	controls.gpg	failed
config.set	web.address	done
config.set	nntp.implicit-tls	done
config.set	reader.posts-per-hour	done
config.set	reader.posts-per-hour	failed
```

The password of the mail server and those of the accounts are not in it, nor in the log:

```sh
gonn admin log --limit 100 >journal.txt
grep -c -e not-a-real-password -e "$KRIS_PASSWORD" -e "$GUEST_PASSWORD" -e "$UP_PASSWORD" journal.txt here.log
```

```text
journal.txt:0
here.log:0
```

## Cleanup

Close the private window, and log out in the other one. Then stop gonn and remove the scratch directory:

```sh
kill $HERE_PID
wait $HERE_PID
cd "$REPO" && rm -r "${DEMO:?}"
unset -f gonn password call
unset NNTP_PORT KRIS_PASSWORD GUEST_PASSWORD UP_PASSWORD
ls "$DEMO"
```

`ls` says that there is no such directory. If the browser asked whether it should save a password, remove that too.

## The key of books

```text
-----BEGIN PGP PUBLIC KEY BLOCK-----

mQENBGs0/goBCADJ6gU/8PKr9Cdb7NeAsyGfnv1Ir+wYD8Gxa4qCSlGqewAKW9ap
O8BLlZP4pIZ2kaM93rLEtnL6yEn+01n0fe4nK1eELAC21FDNWMn1qGZKuC+Y1+5j
qbxRf9NNlCI4cD1UG6SF1iu1QM/3lwwd3YfYy7ZH708CFyqAZcRq+CFUBWigyS3E
e4mVNZNTaMmvfHr5bfstjOmuCbhAAbyvlIYZc3DGsTFkUMTG+uJwFXLRkOvvADll
P2yn3UHOPKAQ3RCvKP03bxhl6WOsnwri0IB6kTAlLFu3ULoNbmkZYlYRnJU5MOqo
oi354Z34aty8FcJuQT3fmwJx1A7rwU7lV6rbABEBAAG0NEtlZXBlciBvZiBib29r
cy4qIChnb25uIGRlbW8pIDxrZWVwZXJAYm9va3MuZXhhbXBsZT6JAW0EEwEIAFcW
IQSDWPU/ysMvZvDPbzA31lGCRSufdAUCazT+ChsUgAAAAAAEAA5tYW51MiwyLjUr
MS4xMiwwLDMCGwMFCwkIBwICIgIGFQoJCAsCBBYCAwECHgcCF4AACgkQN9ZRgkUr
n3Q5lgf/b6tyPWkqet7TqNr12nqd0dsadFkDwR6Pc2CE5oATyRhJNLLrQqVxt9ZD
a0gMzlf5Ci+YOpMRTX06vOWHzCNROHUn60MwR4R9sFO1PWsCARLM6mTmE0MYdUFM
R3A36WOSoetPA9RHD5bQpV/QM6jUzzz2dOQ2fuH6277QVYEudtbO7Dr0ylMedS7O
PpvCfutOVJSDGE95BJWaaQfMYklotejaFLwfZQdfFUnvxogQ6jHz04DALvK57WWy
drFwFxuSaZbN7sBB3C6KQff/k3FdaWzoj52FQ2KPVfW+cIbUbNRo9+lhKt9H1MCJ
Z97BTI0Zr0JtzudL0mft7rT9E10rDQ==
=Xv+A
-----END PGP PUBLIC KEY BLOCK-----
```

## The program that plays up.example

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
	subject := flag.String("subject", "Hello", "the header Subject")
	id := flag.String("id", fmt.Sprint(time.Now().UnixNano()), "the left part of the Message-ID")
	stay := flag.Bool("stay", false, "only log in, and stay connected")
	flag.Parse()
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
	login := ask("AUTHINFO PASS " + os.Getenv("UP_PASSWORD"))
	if *stay {
		fmt.Println("up.example:", login)
		answer()
	}
	text, err := io.ReadAll(os.Stdin)
	check(err)
	name := "<" + *id + "@up.example>"
	reply := ask("IHAVE " + name)
	if strings.HasPrefix(reply, "335") {
		head := "Path: up.example!not-for-mail\nMessage-ID: " + name +
			"\nFrom: ann@up.example\nNewsgroups: " + *groups + "\nSubject: " + *subject +
			"\nDate: " + time.Now().UTC().Format(time.RFC1123Z)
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
