# Running unattended

A timer can keep your request right, and tell you when the feed changes. These tasks use the [example program](README.md#the-example-program). Add two lines to its `feeds.ini`:

```ini
[news.example.net]
address = https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
login = login.netrc
ca = news.example.net.pem
request = wanted.txt
state = .
```

All file names count from the directory of `feeds.ini`, so the program works from any directory.

## The request from a file

Write the groups you want into `wanted.txt`, which you can keep under version control:

```text
# Languages we use
comp.lang.*
!comp.lang.python
# The scientists asked for these
sci.math
sci.physics
```

Then make the request what the file says:

```console
$ python3 gonn-feed.py feeds.ini apply
news.example.net: saved comp.lang.*,!comp.lang.python,sci.math,sci.physics
$ python3 gonn-feed.py feeds.ini apply
```

The second call has nothing to do, so it saves nothing and prints nothing. You can run it again and again.

The file decides alone: what a colleague changes in the app is gone after the next run. So tell everybody that the file is the place for changes. If the file is empty, the program refuses, since that is more likely an accident than a wish.

## The request from the groups you carry

Your news server knows which groups it carries. With INN, take them from the `active` file, without those that take no articles of their own (flags `x`, `j` and `=`) and without INN's internal groups:

```sh
awk '$4 !~ /^[xj=]/ && $1 !~ /^(control|junk|to)(\.|$)/ { print $1 }' /var/lib/news/active >wanted.txt
```

With gonn:

```sh
gonn group list | cut -f1 >wanted.txt
```

Take out the groups that exist only at your site, look at the result, and then `apply` it.

**A long list does not fit.** The server takes 64 KiB in one request, which is some 3,000 names. It answers a longer one with `413`. Patterns are shorter, and also bring the groups that are added to a hierarchy later. See how many groups you have in each:

```sh
sed 's/\..*//' wanted.txt | sort | uniq -c | sort -rn
```

Where you carry nearly all of a hierarchy, write a pattern such as `comp.*`, and exclude what you do not want. This command makes a pattern of every hierarchy, without exclusions:

```sh
sed 's/\..*/.*/' wanted.txt | sort -u
```

A pattern may ask for groups that you do not carry. Your server then gets their articles and throws them away, so do not ask for much more than you have.

## Tell me what changed

`watch` remembers the last answer in the directory `state`, and prints what is different now. The first run only remembers. Later, if the operator has done something:

```console
$ python3 gonn-feed.py feeds.ini watch
news.example.net: the limit was comp.*,sci.*,!comp.binaries.* and is *
news.example.net: new group comp.lang.rust
```

It compares the limit and the groups, so you learn when the operator allows you more, or when a group is gone. Groups that come or go because you changed the request are reported too, once.

## Several sites

Give each site a section. What they share goes into `[DEFAULT]`:

```ini
[DEFAULT]
login = login.netrc
request = wanted.txt
state = .

[news.example.net]
address = https://news.example.net:8443/peers/api/v1/downstream.example.com/subscription
ca = news.example.net.pem

[news.example.org]
address = https://news.example.org/peers/api/v1/downstream.example.com/subscription
request = wanted-from-org.txt
```

`login.netrc` has a line for each server. `show`, `apply` and `watch` go through all sections, and a failure at one site does not stop the others. `--feed` chooses one, and `set`, `add` and `remove` need it here:

```sh
python3 gonn-feed.py --feed news.example.net feeds.ini add sci.astro
```

## Exit status

| Status | Meaning | What to do about it |
|---|---|---|
| 0 | Done, or nothing to do | Nothing |
| 3 | `apply` has saved, or `watch` has found a difference | Read the output, if you want to know |
| 5 | Not reachable, or busy | Nothing. The next run tries again. |
| 2 | Something to correct in the call, the files or the patterns | Correct it |
| 4 | Wrong login, address or certificate | Correct it soon. Each run is a failed login. |

With several sites, the program ends with the worst of their results: 4, then 2, 5, 3, 0.

## With cron

Cron sends a mail when a command prints something. `apply` prints what it saved, and errors, and nothing otherwise, so this line is enough. It belongs in the crontab of a user who may read the login:

```text
17 */6 * * * python3 /etc/gonn-feed/gonn-feed.py /etc/gonn-feed/feeds.ini apply
```

## With systemd

`/etc/systemd/system/gonn-feed.service`:

```ini
[Unit]
Description=Ask for the news groups we want
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
User=news
ExecStart=/usr/bin/python3 /etc/gonn-feed/gonn-feed.py /etc/gonn-feed/feeds.ini apply
# Saved, and not reachable for now, are no failures.
SuccessExitStatus=3 5
```

`/etc/systemd/system/gonn-feed.timer`:

```ini
[Unit]
Description=Ask for the news groups we want, four times a day

[Timer]
OnCalendar=*-*-* 00/6:17
RandomizedDelaySec=10min
Persistent=true

[Install]
WantedBy=timers.target
```

Turn the timer on with `systemctl enable --now gonn-feed.timer`. With status 2 or 4 the service then fails, which your monitoring can see. The output is in `journalctl -u gonn-feed`.

## How often

**A few times a day is enough, and once an hour the most.** Each request makes the server check the password, which is slow on purpose, and only four of these checks run at once, for all peers and readers.

There is a second reason. If the password is changed and your program does not know, each run is a failed login. The server [forgets failures after a while](../04-when-something-does-not-work.md#failed-logins-and-the-lockout), 10 minutes with its usual settings. A run each hour never adds up to anything. With a run every five minutes, each further one waits, and so does everybody else who uses this login. Several programs that do so with different logins lock your address out.

Choose an odd minute, such as 17, since many timers start on the hour.
