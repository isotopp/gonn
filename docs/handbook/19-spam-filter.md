# 19. The spam filter

gonn has a filter that finds repeated and unwanted articles. It is built in, and there is nothing to install. On a new site and after an upgrade it only reports: it tells you what it would drop, and drops nothing. This chapter takes you from the first report to the first drop: read the reports, find the errors, write rules of your own, and switch the checks to `drop` one by one.

You can do all this with commands or in the browser. The [admin interface](20-admin-interface.md) has four pages for it: **Spam filter**, **Spam hits**, **Spam rules** and **Checks and limits**. Each step below names the page beside the command.

**Take your time with the last step. Nobody but you learns of an article that was dropped by mistake, and it does not come back** ([below](#when-a-good-article-was-dropped)).

The exact definitions are in the [NNTP reference](../reference/nntp-responses.md#the-spam-filter), the commands in the [CLI reference](../reference/cli.md#gonn-spam), and the settings in the [`site.yaml` reference](../reference/site-yaml.md#spam).

## What it does with an article

The filter looks at each article of a peer that gonn would otherwise take, also one that would go to [`junk`](07-groups.md#the-group-junk). What gonn rejects for other reasons, such as its age, does not get this far. The article goes through five checks and through your own rules. A check has one of three modes, and a rule has an action:

| Mode or action | What happens to an article that is hit |
|---|---|
| `off` (checks only) | Nothing. The check does not run. |
| `report` | Nothing. The article is stored and passed on. gonn enters a **hit** in its list, for you. |
| `drop` | The article is dropped, and gonn enters the hit. |
| `accept` (rules only) | The article passes, whatever the checks and the other rules say. |

An article goes through all checks, so you see every reason. One `drop` is enough to drop it.

**A dropped article is gone for your site.** It is not filed in its groups and not passed on, and a control message in it does nothing. gonn remembers its Message-ID and refuses it from every other peer. [For a while](#the-copies-in-spam) there is a copy that only you can see.

## The checks

| Check | Finds | Limit |
|---|---|---|
| `body` | The same text again and again | More than 5 articles, or 10 if they are follow-ups |
| `sender` | The same sender, subject and number of lines | More than 20 articles |
| `host` | The same author, as the injecting site names it, and number of lines | More than 20 articles |
| `crosspost` | An article in too many groups | More than 14 groups |
| `binary` | yEnc, uuencode, or many lines of base64 in a group that takes no binaries | Any yEnc or uuencode; more than 150 lines of base64 |

- **The first copies of a flood get through.** With a limit of 5, five copies are stored and passed on before the sixth is a hit. gonn does not take them back.
- **`body`, `sender` and `host` count until it is quiet:** 2 hours without another article for `body`, 30 minutes for `sender`, an hour for `host`. Dropped articles count too, so a flood stays blocked while it runs.
- **`sender` and `host` go by the date of the articles,** so a peer that delivers the backlog of a month does not look like a flood. `body` goes by the time of arrival.
- **`binary` leaves out the groups that have `binaries` as a part of their name.** Name others that take binaries in `spam.binary-groups`. An article that also names a group for text is a hit.
- **`sender` and `host` do not leave these groups out.** The parts of a large file have the same author and number of lines, so `host` reports them, and `sender` does too if the subject ends in the number of the part. If you carry binaries, leave these two in `report`.

The limits come from Cleanfeed, a filter for INN, except the 10 for follow-ups, which is a guess. None was tried on your feed. That is what `report` is for. Change one like any setting; it takes effect at once:

```sh
gonn config set --site /var/lib/gonn spam.crosspost-limit 20
```

**In the browser,** all limits are on the page **Checks and limits**. Type a number, and the page says how many of the hits that gonn remembers are above it, and so would still be hits. Then press **Set the limit**. For a lower limit the page cannot say it, since gonn does not remember what stayed below the old one. **Fill in the default** gives you the number from the table above.

## Read the reports

Leave everything in `report` for a week or two. Then see how much each check found:

```console
$ gonn spam status --site /var/lib/gonn
CHECK      MODE    LAST DAY  LAST WEEK  LIMITS
crosspost  report  1         1          spam.crosspost-limit 14
binary     report  1         1          none
body       report  6         6          spam.body-limit 5, spam.body-followup-limit 10
sender     report  0         0          spam.sender-limit 20
host       report  0         0          spam.host-limit 20
hits of your rules: 0 in the last day, 0 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
flood since 2026-12-30 12:25:01: check body, from peer upstream.example.org, 3 articles, 0 dropped
flood since 2026-12-30 12:25:01: check body, from peer upstream.example.org, 3 articles, 0 dropped
```

**In the browser,** the page **Spam filter** has the same, with charts of the last hour, day, week and 90 days. [Floods](#floods) that run now are at the top.

The list has each hit, the latest first:

```console
$ gonn spam list --site /var/lib/gonn
TIME                 CHECK      COUNT    ACTION  ARTICLE   FROM                       MESSAGE-ID           SENDER                       SUBJECT
2026-12-30 12:25:01  binary     -        report  accepted  peer upstream.example.org  <cat@example.org>    Eva <eva@example.org>        My cat
2026-12-30 12:25:01  crosspost  16 > 14  report  accepted  peer upstream.example.org  <many@example.org>   Max <max@example.org>        Look at my page
2026-12-30 12:25:01  body       8 > 5    report  accepted  peer upstream.example.org  <c8@example.net>     Joe <joe7@example.net>       Win today
2026-12-30 12:25:01  body       7 > 5    report  accepted  peer upstream.example.org  <c7@example.net>     Joe <joe6@example.net>       A tip for you
2026-12-30 12:25:01  body       6 > 5    report  accepted  peer upstream.example.org  <c6@example.net>     Joe <joe5@example.net>       Easy money
2026-12-30 12:25:01  body       8 > 5    report  accepted  peer upstream.example.org  <faq-8@example.org>  FAQ Robot <faq@example.org>  Welcome to sci.misc
2026-12-30 12:25:01  body       7 > 5    report  accepted  peer upstream.example.org  <faq-7@example.org>  FAQ Robot <faq@example.org>  Welcome to comp.misc
2026-12-30 12:25:01  body       6 > 5    report  accepted  peer upstream.example.org  <faq-6@example.org>  FAQ Robot <faq@example.org>  Welcome to local.test
```

`COUNT` is what was counted and the limit. `ACTION` is what the check says, and `ARTICLE` what became of the article. `--check`, `--rule`, `--peer` and `--account` show only a part, and `--limit 0` shows all. Without it, you get the latest 50. gonn keeps 10,000 hits, for 30 days at most. If many are alike, it keeps the latest 100: of one text, sender or author, of one rule, and of `crosspost` or `binary` from one peer or account.

**In the browser,** the page **Spam hits** has the list. The hits of one flood are one row, which opens. You can filter by check, rule, peer, reader, and by what the check says. Nothing moves while you read: **Look for new ones** gets what came since.

**Look at the article itself** before you judge a hit:

```console
$ gonn spam show --site /var/lib/gonn '<faq-6@example.org>'
<faq-6@example.org>: accepted, and is in local.test
TIME                 CHECK  COUNT  ACTION  ARTICLE   FROM
2026-12-30 12:25:01  body   6 > 5  report  accepted  peer upstream.example.org

Path: news.example.net!!upstream.example.org!not-for-mail
From: FAQ Robot <faq@example.org>
Newsgroups: local.test
Subject: Welcome to local.test
Date: Wed, 30 Dec 2026 11:25:01 -0000
Message-ID: <faq-6@example.org>

This is the list of frequently asked questions for new readers.
It comes once a month to every group of the hierarchy.
Please read it before you ask your first question.
```

**In the browser,** the subject of a hit leads to its article: what became of it, all its hits, its text and its header. **It is safe to open the worst of them there.** The page shows text only. It loads no picture, its addresses are no links, and it names attachments but does not open them.

**Characters that would hide something stand there as numbers,** such as `[U+202E]`, in the browser and in the output of `gonn spam show`, `gonn spam list` and `gonn spam rule try`. So you see the same text in both. A few stay unmarked, since some languages and emoji need them. A pattern that gonn [makes from the article](#let-something-through) shows these too.

In this list, the check `body` was right about the casino, and wrong about the FAQ, which somebody posts to each group by itself. With `drop`, the groups at the end of the round would not have got it.

**For each check, ask how often it was wrong.** If it was, there are three ways out:

- an `accept` rule for the sender, if it is one sender who posts regularly;
- a higher limit, if it is many;
- leave the check in `report`, or switch it `off`.

## Rules of your own

A rule names what you do not want, or what you want in any case. It looks at one field of the article: `from`, `subject`, `body`, `url` (the addresses in the text), `host` (what the injecting site says of the author) or `path`. The pattern is a regular expression, and case makes no difference. [Site directory](../reference/site-directory.md#the-spam-rules) has the details.

In the browser, the page **Spam rules** has the list, with how often and when each rule last hit. **Add a rule** opens the form for a new one, and the name of a rule its own form. The form says while you type what is wrong with a pattern, and where.

### Let something through

This rule lets the FAQ from above pass:

```console
$ gonn spam rule add --site /var/lib/gonn faq --field from --pattern 'faq@example\.org' --action accept --comment 'monthly FAQ'
added rule faq: accept
$ gonn spam test --site /var/lib/gonn '<faq-8@example.org>'
would pass: the rule faq accepts it
```

`spam test` says what the filter would do with an article now, and counts nothing. It takes a Message-ID, or a file with a complete article, which must have a `Path`.

**An `accept` rule beats everything else in the filter,** and anybody can write any `From`. So make it as narrow as you can, for example with `--groups 'local.*'`, and tell nobody.

**In the browser,** begin with the article. Below it, **Make a rule** lists what a rule can go by: the sender, the subject, the addresses in the text, and the host that it was posted from, as far as the article has them. Choose one and press **A rule that lets them through…**. That fills in the form, with a pattern that means exactly this text, and with the groups of the article. Look at it, give it a name, and press **Add the rule**.

### Keep something out

**Try a rule before you use it.** `rule try` lists the stored articles of the last 7 days that it would have hit:

```console
$ gonn spam rule try --site /var/lib/gonn --field subject --pattern casino
TIME                 SENDER                          SUBJECT                                             GROUPS                          MESSAGE-ID
2026-12-30 12:25:01  Joe <joe4@example.net>          Our casino                                          sci.misc                        <c5@example.net>
2026-12-30 12:25:01  Joe <joe0@example.net>          Our casino                                          comp.misc                       <c1@example.net>
2026-12-30 12:25:01  Ann <ann@example.org>           Re: The casino in Monte Carlo                       rec.travel.europe               <mc3@example.org>
hits: 3; looked at 21 articles that arrived since 2026-12-23 12:25:01
```

This pattern is no good. It hits a traveller, and misses most of the flood, which changes its subject. All these articles advertise the same address, so look for that:

```console
$ gonn spam rule try --site /var/lib/gonn --field url --pattern 'casino\.example' --limit 3
TIME                 SENDER                          SUBJECT                                             GROUPS                          MESSAGE-ID
2026-12-30 12:25:01  Joe <joe7@example.net>          Win today                                           sci.misc                        <c8@example.net>
2026-12-30 12:25:01  Joe <joe6@example.net>          A tip for you                                       comp.misc                       <c7@example.net>
2026-12-30 12:25:01  Joe <joe5@example.net>          Easy money                                          comp.lang.go                    <c6@example.net>
hits: 3; looked at 6 articles that arrived since 2026-12-30 12:25:01
stopped there; the try was to go back to 2026-12-23 12:25:01
```

A try gives way to the feed, so on a busy site it takes a while. Ctrl-C ends it.

**In the browser,** the form of the rule has two parts for this:

- **Try it on the stored articles** does what `rule try` does. The hits come in while it runs, and each leads to its article. The try goes on if you leave the page, and you can [stop it](20-admin-interface.md#jobs-what-runs-in-the-background). gonn tries one rule at a time, whoever started it.
- **Try it on one article** says at once whether the rule fits, and marks the part that does. Give it a Message-ID, or paste a text.

**If you save a rule as `drop` or `accept` that was not tried in this form, the page asks first.** A try that you stopped does not count, since it saw only the latest articles. If a week is too much, try one day.

Then add the rule. Without `--action` it only reports:

```console
$ gonn spam rule add --site /var/lib/gonn casino --field url --pattern 'casino\.example' --comment 'since December' --until 2027-03-31
added rule casino: report
```

**Give a rule against a flood a last day** with `--until`. Floods end, and nobody remembers what the rule was for. After that day it does nothing. It stays in the file, and the list marks it `(over)`.

When its hits are right, set it to `drop`:

```console
$ gonn spam rule set --site /var/lib/gonn casino --action drop
changed rule casino: drop
```

`spam rule list` shows how often and when each rule last hit:

```console
$ gonn spam rule list --site /var/lib/gonn
NAME    ACTION  HITS  LAST HIT          UNTIL       GROUPS  FIELD  PATTERN           COMMENT
faq     accept  0     never             -           -       from   faq@example\.org  monthly FAQ
casino  drop    2     2026-12-30 12:25  2027-03-31  -       url    casino\.example   since December
```

The rules are in `spam-rules.yaml`. You can also edit that file and run `gonn reload`. If there is an error in it, gonn names the rule, and the old rules stay in force. While the file has edits that are not loaded, neither the commands nor the browser change anything.

## Switch a check to `drop`

Do it one check at a time, and look at its hits again after a day:

```console
$ gonn spam mode --site /var/lib/gonn body drop
updated spam.body
```

It takes effect at once. The way back is the same command with `report`.

**In the browser,** choose **drop** for the check on the page **Checks and limits**, and press **Set the mode…**. Before anything changes, the page shows the latest hits of the check. **Read them once more: these are the articles that would not have got in.**

**On a site from before the filter,** the first `drop` of a check or a rule makes the buffer for the [copies](#the-copies-in-spam), and asks first:

```console
$ gonn spam mode --site /var/lib/gonn body drop
Make a buffer of 64 MiB on the disk for copies of dropped articles? [y/N] y
made buffer spam of 64 MiB
updated spam.body
```

If you answer `n`, nothing changes. The browser asks the same, and makes the buffer if you agree. In a script, where nobody can answer, gonn does not ask and makes the buffer.

**Use the commands or the browser for `drop`, not an editor.** `drop` written into `site.yaml` or `spam-rules.yaml` by hand works, but makes no buffer. Without it, dropped articles leave no copy, and you cannot see what you have lost. gonn warns of it at the start and at `gonn reload`, and names the command that makes the buffer. `gonn spam status` and the overview in the browser say it too. `gonn config set` refuses `drop` while there is no buffer. To repair it, run the command from above, or press **Make the buffer…** on the page **Checks and limits**.

## When a good article was dropped

**You have to look for these errors yourself.** The peer got the reply of an accepted article. Its operator, the author and your readers learn nothing. The list and the group `spam` are the only places where the error shows, and both forget.

**How to notice one:**

- **Go through what was dropped once a week,** and each day after you have switched something to `drop`. `spam list` shows it with everything else. With `jq` you get the dropped ones alone:

  ```console
  $ gonn spam list --site /var/lib/gonn --limit 0 --output json |
      jq -r '.hits[] | select(.result == "dropped") | [.check + " " + .rule, .sender, .subject, .message_id] | @tsv'
  rule casino	Ann <ann@example.org>	Warning: a new casino flood	<note1@example.org>
  rule casino	Joe <joe8@example.net>	Win today	<c9@example.net>
  body 	Joe <joe8@example.net>	Win today	<c9@example.net>
  ```

  In the browser, set **Says** to **drop** on the page **Spam hits**. Hits of a [peer that is only reported](#peers) say **report**, so they are not in this list.

- **Read the group [`spam`](#the-copies-in-spam)** with a newsreader.
- **Take complaints seriously.** If a reader misses an article, or a peer asks where one went, `gonn spam show <message-id>` knows. So does the field **What became of an article?** on the page **Spam hits**. The Message-ID of a missing article is often in the `References` of an answer.

Here the rule has dropped a warning about the casino, which names its address too:

```console
$ gonn spam show --site /var/lib/gonn '<note1@example.org>'
<note1@example.org>: dropped, with a copy in the group spam
TIME                 CHECK        COUNT  ACTION  ARTICLE  FROM
2026-12-30 12:25:02  rule casino  -      drop    dropped  peer upstream.example.org

Path: news.example.net!!upstream.example.org!not-for-mail
From: Ann <ann@example.org>
Newsgroups: misc.test
Subject: Warning: a new casino flood
Date: Wed, 30 Dec 2026 11:25:02 -0000
Message-ID: <note1@example.org>

Do not click on casino.example, they only want your card.
It was sent to all groups today: www.casino.example/win
```

**Correct the cause first.** Make the rule narrower, add an `accept` rule, raise the limit, or go back to `report`. Test with the article:

```console
$ gonn spam rule set --site /var/lib/gonn casino --field body --pattern 'win a thousand every day'
changed rule casino: drop
$ gonn spam test --site /var/lib/gonn '<note1@example.org>'
would pass: no check or rule hits
$ gonn spam test --site /var/lib/gonn '<c9@example.net>'
would be dropped
CHECK        COUNT   ACTION
body         10 > 5  drop
rule casino  -       drop
```

**In the browser,** the page of the article names the rule and leads to it. Change the pattern there, and enter the Message-ID under **Try it on one article**. That tests this one rule. What the whole filter says of an article, only `gonn spam test` knows.

**The article itself does not come back.** gonn has no command that moves a copy into its groups, and refuses the Message-ID from every peer until history forgets it, 90 days by default. The sites that you feed did not get the article from you either. If it matters, ask the author to post it again, which gives it a new Message-ID. Or post the text yourself, and say whose it is.

## The copies in `spam`

gonn has a group `spam` by itself, like `junk`. A dropped article of a peer is there, and nowhere else.

- **Its buffer has 64 MiB** and overwrites itself, so a large flood can push out what came before it. If that is too little for you to look at, [add a member](06-storage.md#the-buffer-for-spam).
- **No reader sees it,** also not with the pattern `*`. Name it for your own account, and read it like any group:

  ```sh
  gonn reader groups --site /var/lib/gonn operator '*,spam'
  ```

- Nobody can post there, and it is not passed on.
- If you carry an ordinary group with the name `spam`, it stays yours, and there are no copies.

## Moderated groups

**Moderated groups are exempt.** A moderator has looked at these articles already. So an article passes without any check or rule if all of its groups that you carry are moderated.

**A crosspost to a moderated and an unmoderated group is checked** like any other. Otherwise one moderated group and a forged `Approved`, which [anybody can write](15-security.md#moderated-groups), would open all your groups.

If forged approvals bring spam into your moderated groups, switch the exemption off. The rules and the checks then hold there too:

```sh
gonn config set --site /var/lib/gonn spam.exempt-moderated false
```

In the browser, that is **Moderated groups** on the page **Checks and limits**.

## Peers

**The peer is not told.** It gets `235` or `239`, as for an accepted article, and counts it as accepted. So nobody can try out what gets past your filter. But it also means that a peer can wonder where its articles are. `gonn spam show` has the answer.

**If you trust a peer,** let gonn only report its articles, whatever the checks and rules say:

```console
$ gonn peer spam --site /var/lib/gonn second.example.org report
second.example.org
$ gonn peer status --site /var/lib/gonn second.example.org
second.example.org
path identities: second.example.org
spam filter: report
inbound: active (up2)
outbound: disabled
outbound queue: 0 waiting
outbound in flight: 0
```

`gonn peer spam <peer> check` ends that. In the browser, press **Only report** or **Check** beside the peer, at the end of the page **Checks and limits** or on the page of the peer.

An article counts once, whichever peer brings it, and the first peer decides: if an article comes first from a peer that is only reported, it is accepted.

**If most of the spam comes from one peer,** tell its operator. `gonn spam list --peer <peer>` has examples, and so has the page **Spam hits** with the filter **Peer**. Its site or one behind it lets the spam in.

A `newgroup`, `rmgroup` or `checkgroups` with a [good signature](07-groups.md#signed-messages-take-effect-at-once) is never dropped.

## Posts of your own readers

`body`, `binary` and your rules also look at the posts of your readers, by program and in the browser. The other checks do not, since readers have [limits of their own](10-readers.md#posting).

**A reader is told.** A post that would be dropped is refused with `441` and a reason, and the reader still has the text:

| Reason after `441 Posting failed:` | Cause |
|---|---|
| `the same text was posted too often` | `body` |
| `binaries are not accepted in one or more of the groups` | `binary` |
| `this site does not accept the post` | One of your rules |

- **The list has these hits too,** with the name of the account. There is no copy of a refused post, so its sender and subject are `(gone)`:

  ```console
  $ gonn spam list --site /var/lib/gonn --account alice --limit 2
  TIME                 CHECK   COUNT  ACTION  ARTICLE   FROM           MESSAGE-ID                                     SENDER                     SUBJECT
  2026-12-30 12:27:13  binary  -      report  accepted  account alice  <nsz3mlnf4grkuhpjnphxjrdjez@news.example.net>  Alice <alice@example.net>  Cat
  2026-12-30 12:27:13  body    6 > 5  drop    refused   account alice  <sswil23ui3kv4wq4xdymjsb25l@news.example.net>  (gone)                     (gone)
  1 more hits; --limit 0 lists all
  ```

- **A bot that posts the same text again and again** needs an `accept` rule if more than five of its posts follow each other with less than two hours in between. One post a day is no hit.
- **Somebody who posts one text to six groups, one after the other,** is refused at the sixth. One crosspost counts once.
- **A post for a moderator** goes through the filter before the mail, unless all its groups are moderated and exempt. If it is a hit and only reported, the list has it as `forwarded` once the mail server took it. A post that could not be mailed is only in the log.
- **A cancel always skips the filter,** so that readers can take back what they wrote. gonn does not look at the text of the cancel, and passes it on. If somebody misuses that, [disable the account](10-readers.md#handling-abuse).

## Floods

A flood is many hits of the same kind: the same text, the same sender and subject, or the same author. The log has one line when a flood begins and one when it ends, and none for the single articles:

```text
WARN a spam flood begins check=body peer=upstream.example.org count=6 limit=5 message-id=<c6@example.net>
```

The peer is the one whose article passed the limit; others may send the same. For `crosspost`, `binary` and your rules, a flood begins with more than 20 hits of one check from one peer or account within an hour. The line `a spam flood ended` comes when it was quiet for as long as [above](#the-checks), with the number of articles and the time from the first to the last.

**What to do when one begins:**

1. Look at the article: `gonn spam show` with the Message-ID from the line. In the browser, the page **Spam filter** has the flood at the top, and its check leads to the hits.
2. If the check drops, there is nothing to do.
3. If it only reports, the flood gets through. Set the check to `drop` if you trust it. Or add a rule for this flood, which does not touch other articles.
4. If the flood gets past the counters because its text changes each time, only a rule helps. Look for what stays the same: an address, a phrase, a host.

[Chapter 11](11-monitoring.md#the-spam-filter) has the metrics.

## What it does not find

- **A text that changes a little each time.** `body` compares letters and digits, not the meaning. Case, spaces and punctuation make no difference.
- **An author whom the injecting site does not name,** or names differently for each post. Then `host` has nothing to count.
- **Short texts.** `body` does not count a text with fewer than 40 letters and digits. If an article has the text in several forms, plain and HTML, it adds the others only when the plain one is that short.
- **What is far down in a long article.** Rules read what is in the first 64 KiB of the body as it was sent, in all its forms: about 48 KiB of a text in base64, and nothing behind a large attachment. Rules for `subject` and `path` read the first 4 KiB of the field.
- **Differences far down in a long article.** `body` compares the first 8 KiB and the length. If these 8 KiB have too little text of their own, such as an attachment or the styles of a page, they are compared as they were sent. It does not count such an article if the 8 KiB are mostly quoted text, or if all its groups take binaries.
- **A binary in another form.** `binary` knows yEnc, uuencode and base64 by their lines. It does not decode MIME, so it does not see a file in quoted-printable. Base64 in very short or uneven lines does not count either, since lists of names and checksums look like it.
- **A single unwanted article.** The filter does not judge contents. It has no scores of words and no blocklists from the net, and does not learn. It does not read NoCeM messages.
- **Spam in moderated groups,** while they are exempt.

## Memory, restarts and failures

- **The filter takes about 30 MB of memory,** whether there is much spam or little, and gonn about 80 MB more at the peak of a fast feed. Its three tables have room for 100,000 keys each. If a table is full, a new key takes the place of one with a low count, so a running flood stays blocked. [Chapter 14](14-performance.md#the-spam-filter) has the time it takes.
- **The tables hold no addresses,** only [hashes](15-security.md#the-spam-filter).
- **Counts, hits and the list survive a restart.** gonn writes them to `metadata.sqlite` once a minute and when it stops, so a crash loses the last minute. A flood that goes on after a restart is still blocked, and begins again in the log.
- **If the filter fails, the article passes.** gonn logs `the spam filter failed, the article goes past it`, and `spam filter failures` in `gonn stats` counts it. It should stay 0. Report it if not.

## Checklist

- [ ] Reports read for a week or two before the first `drop`
- [ ] Senders who post the same text regularly have a narrow `accept` rule
- [ ] Each rule tried before it was added, and each rule against a flood with a last day
- [ ] Checks set to `drop` one at a time, with the command or in the browser
- [ ] What was dropped looked through once a week
- [ ] `spam-rules.yaml` in the backup

## See also

- [NNTP reference: the spam filter](../reference/nntp-responses.md#the-spam-filter)
- [Commands: `gonn spam`](../reference/cli.md#gonn-spam)
- [The pages of the filter in the browser](20-admin-interface.md#spam-filter-what-does-it-find)
- [Maintenance jobs](12-maintenance.md#the-spam-filter)
- [Troubleshooting](17-troubleshooting.md#the-spam-filter)
